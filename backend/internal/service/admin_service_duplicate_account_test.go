//go:build unit

package service

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	newapiconstant "github.com/QuantumNous/new-api/constant"
	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
	"github.com/stretchr/testify/require"
)

type duplicateAccountRepoStub struct {
	*sparkShadowRepoStub
	atomicCreateErr error
	accountGroupsOf map[int64][]AccountGroup
}

func newDuplicateAccountRepoStub() *duplicateAccountRepoStub {
	return &duplicateAccountRepoStub{
		sparkShadowRepoStub: newSparkShadowRepoStub(),
		accountGroupsOf:     make(map[int64][]AccountGroup),
	}
}

func (s *duplicateAccountRepoStub) CreateWithAccountGroups(ctx context.Context, account *Account, groups []AccountGroup) error {
	if s.atomicCreateErr != nil {
		return s.atomicCreateErr
	}
	groupIDs := make([]int64, 0, len(groups))
	for _, group := range groups {
		groupIDs = append(groupIDs, group.GroupID)
	}
	account.GroupIDs = groupIDs
	if err := s.Create(ctx, account); err != nil {
		return err
	}
	clonedGroups := make([]AccountGroup, len(groups))
	copy(clonedGroups, groups)
	for i := range clonedGroups {
		clonedGroups[i].AccountID = account.ID
	}
	account.AccountGroups = clonedGroups
	s.accountGroupsOf[account.ID] = clonedGroups
	if len(groupIDs) > 0 {
		s.groupsOf[account.ID] = append([]int64(nil), groupIDs...)
	}
	stored := *account
	s.accounts[account.ID] = &stored
	s.mockAccountRepoForGemini.accountsByID[account.ID] = &stored
	return nil
}

func (s *duplicateAccountRepoStub) FindByExtraField(_ context.Context, key string, value any) ([]Account, error) {
	wanted, ok := value.(string)
	if !ok {
		return nil, nil
	}
	var matches []Account
	for _, account := range s.accounts {
		if actual, ok := account.Extra[key].(string); ok && actual == wanted {
			matches = append(matches, *account)
		}
	}
	return matches, nil
}

func TestDuplicateAccountCopiesConfigurationAndResetsRuntimeState(t *testing.T) {
	ctx := context.Background()
	repo := newDuplicateAccountRepoStub()
	svc := &adminServiceImpl{accountRepo: repo, accountDuplicateRepo: repo}

	notes := "keep this note"
	proxyID := int64(17)
	originalProxyID := int64(11)
	rateMultiplier := 1.25
	loadFactor := 9
	expiresAt := time.Date(2027, time.March, 4, 5, 6, 7, 0, time.UTC)
	rateLimitedAt := time.Now().Add(-time.Minute)
	rateLimitResetAt := time.Now().Add(time.Hour)
	overloadUntil := time.Now().Add(2 * time.Hour)
	tempUnschedulableUntil := time.Now().Add(3 * time.Hour)
	sessionWindowStart := time.Now().Add(-2 * time.Hour)
	sessionWindowEnd := time.Now().Add(2 * time.Hour)

	source := &Account{
		Name:                  "primary",
		Notes:                 &notes,
		Platform:              PlatformAnthropic,
		Type:                  AccountTypeAPIKey,
		ChannelType:           17, // non-zero must survive duplicate so edit forms keep the selection
		ProxyID:               &proxyID,
		ProxyFallbackOriginID: &originalProxyID,
		Concurrency:           6,
		Priority:              40,
		RateMultiplier:        &rateMultiplier,
		LoadFactor:            &loadFactor,
		Status:                StatusError,
		Schedulable:           true,
		ErrorMessage:          "upstream unavailable",
		ExpiresAt:             &expiresAt,
		AutoPauseOnExpired:    false,
		Credentials: map[string]any{
			"api_key": "secret",
			"nested":  map[string]any{"token": "source-token"},
		},
		Extra: map[string]any{
			SupportedProtocolsExtraKey:        []any{"messages"},
			"config":                          map[string]any{"region": "us-east-1"},
			"items":                           []any{map[string]any{"enabled": true}},
			"quota_limit":                     1000,
			"quota_used":                      450,
			"quota_daily_used":                25,
			"quota_daily_start":               "2026-07-15T00:00:00Z",
			"model_rate_limits":               map[string]any{"gpt-5": "2099-01-01T00:00:00Z"},
			"codex_5h_used_percent":           80,
			"codex_cli_only":                  true,
			"grok_usage_snapshot":             map[string]any{"status_code": 429},
			"openai_responses_supported":      false,
			"openai_compact_checked_at":       "2026-07-15T00:00:00Z",
			"session_window_utilization":      0.8,
			"passive_usage_sampled_at":        "2026-07-15T00:00:00Z",
			"antigravity_force_token_refresh": true,
			"antigravity_credits_overages":    map[string]any{"enabled": true},
			"crs_account_id":                  "remote-42",
			"crs_kind":                        "openai-api-key",
			"crs_synced_at":                   "2026-07-15T00:00:00Z",
		},
		GroupIDs:                []int64{7, 3},
		AccountGroups:           []AccountGroup{{GroupID: 7, Priority: 50}, {GroupID: 3, Priority: 7}},
		RateLimitedAt:           &rateLimitedAt,
		RateLimitResetAt:        &rateLimitResetAt,
		OverloadUntil:           &overloadUntil,
		TempUnschedulableUntil:  &tempUnschedulableUntil,
		TempUnschedulableReason: "maintenance",
		SessionWindowStart:      &sessionWindowStart,
		SessionWindowEnd:        &sessionWindowEnd,
		SessionWindowStatus:     "active",
	}
	source.Extra[UpstreamBillingProbeEnabledExtraKey] = true
	source.Extra[UpstreamBillingRateSyncEnabledExtraKey] = true
	source.Extra[UpstreamBillingProbeExtraKey] = map[string]any{"status": "ok"}
	require.NoError(t, repo.Create(ctx, source))

	duplicate, err := svc.DuplicateAccount(ctx, source.ID, "admin:1", "")

	require.NoError(t, err)
	require.NotEqual(t, source.ID, duplicate.ID)
	require.Equal(t, "primary-1", duplicate.Name)
	require.Equal(t, source.Platform, duplicate.Platform)
	require.Equal(t, source.Type, duplicate.Type)
	require.Equal(t, source.ChannelType, duplicate.ChannelType)
	require.Equal(t, source.Concurrency, duplicate.Concurrency)
	require.Equal(t, source.Priority, duplicate.Priority)
	require.Equal(t, source.AutoPauseOnExpired, duplicate.AutoPauseOnExpired)
	require.Equal(t, source.GroupIDs, duplicate.GroupIDs)
	require.Equal(t, source.Credentials, duplicate.Credentials)
	require.Equal(t, map[string]any{
		"config":         map[string]any{"region": "us-east-1"},
		"items":          []any{map[string]any{"enabled": true}},
		"quota_limit":    float64(1000),
		"codex_cli_only": true,
	}, duplicate.Extra)
	require.NotContains(t, duplicate.Extra, UpstreamBillingRateSyncEnabledExtraKey)
	require.NotNil(t, duplicate.ExpiresAt)
	require.True(t, source.ExpiresAt.Equal(*duplicate.ExpiresAt))
	require.Equal(t, source.Notes, duplicate.Notes)
	require.Equal(t, source.ProxyFallbackOriginID, duplicate.ProxyID)
	require.Equal(t, source.RateMultiplier, duplicate.RateMultiplier)
	require.Equal(t, source.LoadFactor, duplicate.LoadFactor)
	require.Equal(t, source.GroupIDs, repo.groupsOf[duplicate.ID])
	require.Equal(t, []AccountGroup{
		{AccountID: duplicate.ID, GroupID: 7, Priority: 50},
		{AccountID: duplicate.ID, GroupID: 3, Priority: 7},
	}, repo.accountGroupsOf[duplicate.ID])

	require.Equal(t, StatusActive, duplicate.Status)
	require.False(t, duplicate.Schedulable)
	require.Empty(t, duplicate.ErrorMessage)
	require.Nil(t, duplicate.LastUsedAt)
	require.Nil(t, duplicate.RateLimitedAt)
	require.Nil(t, duplicate.RateLimitResetAt)
	require.Nil(t, duplicate.OverloadUntil)
	require.Nil(t, duplicate.TempUnschedulableUntil)
	require.Empty(t, duplicate.TempUnschedulableReason)
	require.Nil(t, duplicate.SessionWindowStart)
	require.Nil(t, duplicate.SessionWindowEnd)
	require.Empty(t, duplicate.SessionWindowStatus)

	duplicate.Credentials["nested"].(map[string]any)["token"] = "changed"
	duplicate.Extra["config"].(map[string]any)["region"] = "changed"
	duplicate.Extra["items"].([]any)[0].(map[string]any)["enabled"] = false
	storedSource, getErr := repo.GetByID(ctx, source.ID)
	require.NoError(t, getErr)
	require.Equal(t, "source-token", storedSource.Credentials["nested"].(map[string]any)["token"])
	require.Equal(t, "us-east-1", storedSource.Extra["config"].(map[string]any)["region"])
	require.Equal(t, true, storedSource.Extra["items"].([]any)[0].(map[string]any)["enabled"])
	require.Equal(t, "remote-42", storedSource.Extra["crs_account_id"])
}

func TestDuplicateAccountShadowBecomesIndependentPausedAccount(t *testing.T) {
	ctx := context.Background()
	repo := newDuplicateAccountRepoStub()
	svc := &adminServiceImpl{accountRepo: repo, accountDuplicateRepo: repo}
	parentID := int64(99)
	shadow := &Account{
		Name:            "shadow",
		Platform:        PlatformOpenAI,
		Type:            AccountTypeOAuth,
		ParentAccountID: &parentID,
		QuotaDimension:  QuotaDimensionSpark,
	}
	require.NoError(t, repo.Create(ctx, shadow))

	copy, err := svc.DuplicateAccount(ctx, shadow.ID, "admin:1", "")

	require.NoError(t, err)
	require.Nil(t, copy.ParentAccountID)
	require.False(t, copy.Schedulable)
	require.Empty(t, copy.Credentials)
	require.Equal(t, "shadow-1", copy.Name)
}

func TestDuplicateAccountRejectsUnknownCredentialTypes(t *testing.T) {
	for _, accountType := range []string{"legacy-cookie"} {
		t.Run(accountType, func(t *testing.T) {
			ctx := context.Background()
			repo := newDuplicateAccountRepoStub()
			svc := &adminServiceImpl{accountRepo: repo, accountDuplicateRepo: repo}
			source := &Account{
				Name:        "rotating-credential-account",
				Platform:    PlatformOpenAI,
				Type:        accountType,
				Credentials: map[string]any{"refresh_token": "shared-token"},
			}
			require.NoError(t, repo.Create(ctx, source))

			_, err := svc.DuplicateAccount(ctx, source.ID, "admin:1", "")

			require.Error(t, err)
			require.Equal(t, http.StatusBadRequest, infraerrors.Code(err))
			require.Equal(t, "ACCOUNT_DUPLICATE_CREDENTIAL_TYPE_UNSUPPORTED", infraerrors.Reason(err))
			require.Len(t, repo.accounts, 1)
		})
	}
}

func TestDuplicateAccountPreservesUngroupedState(t *testing.T) {
	ctx := context.Background()
	repo := newDuplicateAccountRepoStub()
	svc := &adminServiceImpl{accountRepo: repo, accountDuplicateRepo: repo}
	source := &Account{
		Name:        "ungrouped",
		Platform:    PlatformAnthropic,
		Type:        AccountTypeAPIKey,
		Credentials: map[string]any{"api_key": "secret"},
		GroupIDs:    nil,
	}
	require.NoError(t, repo.Create(ctx, source))

	duplicate, err := svc.DuplicateAccount(ctx, source.ID, "admin:1", "")

	require.NoError(t, err)
	require.Empty(t, duplicate.GroupIDs)
	require.NotContains(t, repo.groupsOf, duplicate.ID)
}

func TestDuplicateAccountIdentityHeadersRequireNewOptIn(t *testing.T) {
	ctx := context.Background()
	repo := newDuplicateAccountRepoStub()
	svc := &adminServiceImpl{accountRepo: repo, accountDuplicateRepo: repo}
	source := headerOverrideVarsAccount(PlatformAnthropic, AccountTypeAPIKey, map[string]any{"x-user": "{{user_id}}", "x-region": "west"})
	require.NoError(t, repo.Create(ctx, source))
	duplicate, err := svc.DuplicateAccount(ctx, source.ID, "admin:1", "")
	require.NoError(t, err)
	headers := http.Header{}
	duplicate.ApplyHeaderOverrides(headerOverrideUserContext(), headers)
	require.Equal(t, []string{"west"}, headerValuesFold(headers, "x-region"))
	require.Empty(t, headerValuesFold(headers, "x-user"))
	sourceHeaders := http.Header{}
	source.ApplyHeaderOverrides(headerOverrideUserContext(), sourceHeaders)
	require.Equal(t, []string{"7"}, headerValuesFold(sourceHeaders, "x-user"))
}

func TestDuplicateAccountRemovesGeminiWebSession(t *testing.T) {
	ctx := context.Background()
	repo := newDuplicateAccountRepoStub()
	svc := &adminServiceImpl{accountRepo: repo, accountDuplicateRepo: repo}
	source := &Account{Name: "web", Platform: PlatformGemini, Type: AccountTypeAPIKey,
		Credentials: map[string]any{"api_key": "worker-key", "gemini_web": map[string]any{
			"runtime": map[string]any{"version": 1, "cookies": "secret"},
			"lease":   map[string]any{"owner": "busy"}}}}
	require.NoError(t, repo.Create(ctx, source))
	duplicate, err := svc.DuplicateAccount(ctx, source.ID, "admin:1", "")
	require.NoError(t, err)
	require.Equal(t, map[string]any{}, duplicate.Credentials["gemini_web"])
	require.True(t, CanImportGeminiWebSession(duplicate))
	require.Equal(t, "worker-key", duplicate.Credentials["api_key"])
	require.False(t, duplicate.Schedulable)
	require.Contains(t, source.Credentials, "gemini_web")
	require.NotContains(t, RedactAuditBody([]byte(`{"credentials":{"gemini_web":{"runtime":{"cookies":"secret-cookie"}}}}`), "application/json"), "secret-cookie")
	source.Credentials["gemini_web"] = "malformed-secret"
	invalidCopy, _, err := svc.buildDuplicateAccount(ctx, source, "")
	require.NoError(t, err)
	require.NotContains(t, invalidCopy.Credentials, "gemini_web", "malformed legacy credential must not be copied")
}

// Regression: copying a newapi/VolcEngine account dropped channel_type (defaulted to 0),
// so the admin edit form showed an empty channel selector until the operator re-selected it.
func TestDuplicateAccountPreservesNewAPIChannelType(t *testing.T) {
	ctx := context.Background()
	repo := newDuplicateAccountRepoStub()
	svc := &adminServiceImpl{accountRepo: repo, accountDuplicateRepo: repo}
	reset := time.Now().Add(12 * 24 * time.Hour).UTC().Truncate(time.Second)
	const volcEngineChannelType = newapiconstant.ChannelTypeVolcEngine
	source := &Account{
		Name:        "volcengine-agent-plan",
		Platform:    PlatformNewAPI,
		Type:        AccountTypeAPIKey,
		ChannelType: volcEngineChannelType,
		Credentials: map[string]any{
			"api_key":  "ark-test",
			"base_url": "https://ark.cn-beijing.volces.com/api/plan/v3",
		},
		RateLimitResetAt: &reset,
		Extra: map[string]any{
			newAPIMonthlyUtilExtraKey:    1.0,
			newAPIMonthlyResetExtraKey:   float64(reset.Unix()),
			newAPIMonthlySampledExtraKey: time.Now().UTC().Format(time.RFC3339Nano),
		},
		Concurrency: 100,
		Priority:    1,
		GroupIDs:    []int64{5, 19},
	}
	require.NoError(t, repo.Create(ctx, source))

	duplicate, err := svc.DuplicateAccount(ctx, source.ID, "admin:1", "")

	require.NoError(t, err)
	require.Equal(t, PlatformNewAPI, duplicate.Platform)
	require.Equal(t, volcEngineChannelType, duplicate.ChannelType,
		"duplicate must keep channel_type so edit UI does not force re-selection")
	stored, getErr := repo.GetByID(ctx, duplicate.ID)
	require.NoError(t, getErr)
	require.Equal(t, volcEngineChannelType, stored.ChannelType)
	require.Nil(t, stored.RateLimitResetAt)
	for _, key := range []string{newAPIMonthlyUtilExtraKey, newAPIMonthlyResetExtraKey, newAPIMonthlySampledExtraKey} {
		require.NotContains(t, stored.Extra, key, "copy must not inherit source quota observations")
		require.Contains(t, source.Extra, key, "copy must preserve source observations")
	}
	usage := &UsageInfo{}
	applyNewAPIUsageWindowSnapshot(stored, usage)
	require.Nil(t, usage.UpstreamQuota, "a fresh copy must not display monthly quota exhaustion")
}

func TestDuplicateAccountAtomicCreateFailureLeavesNoOrphan(t *testing.T) {
	ctx := context.Background()
	repo := newDuplicateAccountRepoStub()
	svc := &adminServiceImpl{accountRepo: repo, accountDuplicateRepo: repo}
	source := &Account{
		Name:          "source",
		Platform:      PlatformAnthropic,
		Type:          AccountTypeAPIKey,
		Credentials:   map[string]any{"api_key": "secret"},
		GroupIDs:      []int64{7},
		AccountGroups: []AccountGroup{{GroupID: 7, Priority: 25}},
	}
	require.NoError(t, repo.Create(ctx, source))
	repo.atomicCreateErr = errors.New("group binding failed")

	_, err := svc.DuplicateAccount(ctx, source.ID, "admin:1", "")

	require.ErrorContains(t, err, "group binding failed")
	require.Len(t, repo.accounts, 1)
}

func TestDuplicateAccountNamePreservesSuffixWithinSchemaLimit(t *testing.T) {
	name := duplicateAccountName(strings.Repeat("界", 100))

	require.Equal(t, 100, utf8.RuneCountInString(name))
	require.True(t, strings.HasSuffix(name, "-1"))
}

func TestDuplicateAccountReturnsExistingCopyForSameOperationKey(t *testing.T) {
	ctx := context.Background()
	repo := newDuplicateAccountRepoStub()
	svc := &adminServiceImpl{accountRepo: repo, accountDuplicateRepo: repo}
	source := &Account{
		Name:        "source",
		Platform:    PlatformAnthropic,
		Type:        AccountTypeAPIKey,
		Credentials: map[string]any{"api_key": "secret"},
	}
	require.NoError(t, repo.Create(ctx, source))

	first, err := svc.DuplicateAccount(ctx, source.ID, "admin:7", "stable-operation-key")
	require.NoError(t, err)
	second, err := svc.DuplicateAccount(ctx, source.ID, "admin:7", "stable-operation-key")
	require.NoError(t, err)
	recovered, err := svc.RecoverDuplicateAccount(ctx, source.ID, "admin:7", "stable-operation-key")
	require.NoError(t, err)
	otherAdminRecovery, err := svc.RecoverDuplicateAccount(ctx, source.ID, "admin:8", "stable-operation-key")
	require.NoError(t, err)
	otherAdminCopy, err := svc.DuplicateAccount(ctx, source.ID, "admin:8", "stable-operation-key")
	require.NoError(t, err)

	require.Equal(t, first.ID, second.ID)
	require.Equal(t, first.ID, recovered.ID)
	require.Nil(t, otherAdminRecovery, "durable recovery identity must remain scoped to the initiating admin")
	require.NotEqual(t, first.ID, otherAdminCopy.ID)
	require.Len(t, repo.accounts, 3)
	require.NotEmpty(t, first.Extra[duplicateAccountOperationIDExtraKey])
}

func (r *duplicateAccountRepoStub) CreateCopiesWithAccountGroups(ctx context.Context, accounts []*Account, groups []AccountGroup) error {
	for _, account := range accounts {
		if err := r.CreateWithAccountGroups(ctx, account, groups); err != nil {
			return err
		}
	}
	return nil
}

func TestDuplicateAccountsOAuthBatchAndRetry(t *testing.T) {
	for _, platform := range []string{PlatformAnthropic, PlatformOpenAI, PlatformGemini, PlatformAntigravity, PlatformGrok, PlatformKiro} {
		t.Run(platform, func(t *testing.T) {
			ctx := context.Background()
			repo := newDuplicateAccountRepoStub()
			svc := &adminServiceImpl{accountRepo: repo, accountDuplicateRepo: repo}
			source := &Account{Name: "original-9", Platform: platform, Type: AccountTypeOAuth, Credentials: map[string]any{"access_token": "a", "refresh_token": "r"}, GroupIDs: []int64{3}}
			require.NoError(t, repo.Create(ctx, source))
			copies, err := svc.DuplicateAccounts(ctx, source.ID, "admin:1", "batch-op", 3)
			require.NoError(t, err)
			for i, copy := range copies {
				require.Equal(t, fmt.Sprintf("original-%d", 10+i), copy.Name)
				require.Equal(t, source.Credentials, copy.Credentials)
				require.False(t, copy.Schedulable)
				require.Equal(t, source.GroupIDs, copy.GroupIDs)
			}
			retry, err := svc.DuplicateAccounts(ctx, source.ID, "admin:1", "batch-op", 3)
			require.NoError(t, err)
			for i := range copies {
				require.Equal(t, copies[i].ID, retry[i].ID)
			}
			require.Equal(t, "original-9", source.Name)
		})
	}
}
func TestDuplicateAccountsInvalidCountDoesNotWrite(t *testing.T) {
	for _, count := range []int{0, -1, 101} {
		repo := newDuplicateAccountRepoStub()
		svc := &adminServiceImpl{accountRepo: repo, accountDuplicateRepo: repo}
		_, err := svc.DuplicateAccounts(context.Background(), 1, "admin:1", "key", count)
		require.Equal(t, "ACCOUNT_DUPLICATE_COUNT_INVALID", infraerrors.Reason(err))
		require.Empty(t, repo.accounts)
	}
}
func TestDuplicateNameProgression(t *testing.T) {
	for _, tc := range []struct{ source, want string }{{"acc", "acc-1"}, {"acc-9", "acc-10"}, {"acc-0009", "acc-10"}, {"acc12", "acc12-1"}, {"账号-99", "账号-100"}, {"acc-9223372036854775807", "acc-9223372036854775808"}} {
		require.Equal(t, tc.want, duplicateAccountName(tc.source))
	}
}
