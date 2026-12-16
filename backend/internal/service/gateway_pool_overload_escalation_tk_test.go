//go:build unit

package service

import (
	"context"
	"net/http"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestAccountSupplierPoolKey_GroupsSameSupplierAndSeparatesHeterogeneousPools(t *testing.T) {
	t.Parallel()

	oauthA := &Account{ID: 1, Platform: PlatformOpenAI, Type: AccountTypeOAuth}
	oauthB := &Account{ID: 2, Platform: PlatformOpenAI, Type: AccountTypeOAuth}
	officialAPIImplicit := &Account{ID: 3, Platform: PlatformOpenAI, Type: AccountTypeAPIKey}
	officialAPIExplicit := &Account{
		ID:          4,
		Platform:    PlatformOpenAI,
		Type:        AccountTypeAPIKey,
		Credentials: map[string]any{"base_url": "https://api.openai.com/v1"},
	}
	tokenseaTier1 := &Account{
		ID:          136,
		Platform:    PlatformNewAPI,
		Type:        AccountTypeAPIKey,
		Credentials: map[string]any{"base_url": "https://api.tokensea.io/v1"},
	}
	tokenseaTier2 := &Account{
		ID:          218,
		Platform:    PlatformNewAPI,
		Type:        AccountTypeAPIKey,
		Credentials: map[string]any{"base_url": "https://API.TOKENSEA.IO:443/v1/"},
	}
	backupRelay := &Account{
		ID:          901,
		Platform:    PlatformNewAPI,
		Type:        AccountTypeAPIKey,
		Credentials: map[string]any{"base_url": "https://openrouter.ai/api/v1"},
	}

	require.Equal(t, "openai/oauth/official", AccountSupplierPoolKey(oauthA))
	require.Equal(t, AccountSupplierPoolKey(oauthA), AccountSupplierPoolKey(oauthB))
	require.Equal(t, "openai/apikey/official", AccountSupplierPoolKey(officialAPIImplicit))
	require.Equal(t, AccountSupplierPoolKey(officialAPIImplicit), AccountSupplierPoolKey(officialAPIExplicit))
	require.NotEqual(t, AccountSupplierPoolKey(oauthA), AccountSupplierPoolKey(officialAPIImplicit))

	require.Equal(t, "newapi/apikey/api.tokensea.io", AccountSupplierPoolKey(tokenseaTier1))
	require.Equal(t, AccountSupplierPoolKey(tokenseaTier1), AccountSupplierPoolKey(tokenseaTier2))
	require.Equal(t, "newapi/apikey/openrouter.ai", AccountSupplierPoolKey(backupRelay))
	require.NotEqual(t, AccountSupplierPoolKey(tokenseaTier1), AccountSupplierPoolKey(backupRelay))

	// Upstream, custom_base_url, api_base_urls-only, and malformed secret paste hardening.
	upstreamA := &Account{
		ID:          910,
		Platform:    PlatformAnthropic,
		Type:        AccountTypeUpstream,
		Credentials: map[string]any{"base_url": "https://relay-a.example.com/v1"},
	}
	upstreamB := &Account{
		ID:          911,
		Platform:    PlatformAnthropic,
		Type:        AccountTypeUpstream,
		Credentials: map[string]any{"base_url": "https://relay-b.example.com/v1"},
	}
	customOAuth := &Account{
		ID:       912,
		Platform: PlatformAnthropic,
		Type:     AccountTypeSetupToken,
		Extra: map[string]any{
			"custom_base_url_enabled": true,
			"custom_base_url":         "https://custom-claude.example.org/api",
		},
	}
	multiProto := &Account{
		ID:       913,
		Platform: PlatformNewAPI,
		Type:     AccountTypeAPIKey,
		Credentials: map[string]any{
			"api_base_urls": map[string]any{
				"responses": "https://gateway.supplier-x.io/v1",
			},
		},
	}
	misconfiguredSecretInBaseURL := &Account{
		ID:          914,
		Platform:    PlatformOpenAI,
		Type:        AccountTypeAPIKey,
		Credentials: map[string]any{"base_url": "sk-proj- accidentally-pasted-secret"},
	}
	misconfiguredSchemelessToken := &Account{
		ID:          915,
		Platform:    PlatformOpenAI,
		Type:        AccountTypeAPIKey,
		Credentials: map[string]any{"base_url": "sk-proj-1234567890abcdef"},
	}

	require.Equal(t, "anthropic/upstream/relay-a.example.com", AccountSupplierPoolKey(upstreamA))
	require.Equal(t, "anthropic/upstream/relay-b.example.com", AccountSupplierPoolKey(upstreamB))
	require.NotEqual(t, AccountSupplierPoolKey(upstreamA), AccountSupplierPoolKey(upstreamB))
	require.Equal(t, "anthropic/setup-token/custom-claude.example.org", AccountSupplierPoolKey(customOAuth))
	require.Equal(t, "newapi/apikey/gateway.supplier-x.io", AccountSupplierPoolKey(multiProto))
	require.Equal(t, "openai/apikey/official", AccountSupplierPoolKey(misconfiguredSecretInBaseURL))
	require.Equal(t, "openai/apikey/official", AccountSupplierPoolKey(misconfiguredSchemelessToken))
}

func TestShouldBypassOAuth429StormForPoolEscalation_HybridVsPureOAuth(t *testing.T) {
	t.Parallel()

	oauth1 := &Account{ID: 1, Platform: PlatformOpenAI, Type: AccountTypeOAuth}
	oauth2 := &Account{ID: 2, Platform: PlatformOpenAI, Type: AccountTypeOAuth}
	oauth3 := &Account{ID: 3, Platform: PlatformOpenAI, Type: AccountTypeOAuth}
	apiBackup := &Account{ID: 4, Platform: PlatformOpenAI, Type: AccountTypeAPIKey}
	err429 := &UpstreamFailoverError{StatusCode: http.StatusTooManyRequests}

	// Case 1: Hybrid group (OAuth + APIKey observed in candidate set) -> bypasses storm stop once on escalation!
	hybridCtx := WithFreshPoolOverloadTracker(context.Background())
	_ = tkFilterCandidatesByDegradedPools(hybridCtx, []*Account{oauth1, oauth2, oauth3, apiBackup})
	newly1 := RecordPoolOverloadAccountSwitch(hybridCtx, oauth1, err429, 1)
	require.False(t, newly1)
	require.False(t, ShouldBypassOAuth429StormForPoolEscalation(hybridCtx, newly1))

	newly2 := RecordPoolOverloadAccountSwitch(hybridCtx, oauth2, err429, 2)
	require.True(t, newly2)
	require.True(t, ShouldBypassOAuth429StormForPoolEscalation(hybridCtx, newly2))

	// Subsequent OAuth 429 switches (newlyDegraded == false) do NOT keep bypassing storm stop.
	newly3 := RecordPoolOverloadAccountSwitch(hybridCtx, oauth3, err429, 3)
	require.False(t, newly3)
	require.False(t, ShouldBypassOAuth429StormForPoolEscalation(hybridCtx, newly3))

	// Case 2: Pure OAuth group (no heterogeneous backup pool observed) -> NEVER bypasses storm stop!
	pureCtx := WithFreshPoolOverloadTracker(context.Background())
	_ = tkFilterCandidatesByDegradedPools(pureCtx, []*Account{oauth1, oauth2, oauth3})
	_ = RecordPoolOverloadAccountSwitch(pureCtx, oauth1, err429, 1)
	pureNewly2 := RecordPoolOverloadAccountSwitch(pureCtx, oauth2, err429, 2)
	require.True(t, pureNewly2)
	require.False(t, ShouldBypassOAuth429StormForPoolEscalation(pureCtx, pureNewly2))
}

func TestPoolOverloadTracker_EscalatesAfterTwoDistinctOverloadSwitchesOnly(t *testing.T) {
	t.Parallel()

	ctx := WithFreshPoolOverloadTracker(context.Background())
	oauth1 := &Account{ID: 226, Platform: PlatformOpenAI, Type: AccountTypeOAuth}
	oauth2 := &Account{ID: 237, Platform: PlatformOpenAI, Type: AccountTypeOAuth}
	oauth3 := &Account{ID: 239, Platform: PlatformOpenAI, Type: AccountTypeOAuth}
	apiBackup := &Account{ID: 646, Platform: PlatformOpenAI, Type: AccountTypeAPIKey}
	newapiBackup := &Account{
		ID:          139,
		Platform:    PlatformNewAPI,
		Type:        AccountTypeAPIKey,
		Credentials: map[string]any{"base_url": "https://api.tokensea.io"},
	}

	ObserveSelectedAccountPool(ctx, oauth1)
	ObserveSelectedAccountPool(ctx, oauth2)

	// Single-account auth failure (401) must NOT count toward pool overload degradation.
	authErr := &UpstreamFailoverError{StatusCode: http.StatusUnauthorized}
	require.False(t, RecordPoolOverloadSwitch(ctx, oauth1.ID, oauth1.Platform, authErr, 1))
	require.False(t, RecordPoolOverloadSwitch(ctx, oauth2.ID, oauth2.Platform, authErr, 2))
	require.False(t, IsAccountPoolDegraded(ctx, oauth3))

	// First 503 overload switch in openai/oauth: still below threshold (1 < 2).
	overloadErr := &UpstreamFailoverError{StatusCode: http.StatusServiceUnavailable}
	require.False(t, RecordPoolOverloadSwitch(ctx, oauth1.ID, oauth1.Platform, overloadErr, 1))
	require.False(t, IsAccountPoolDegraded(ctx, oauth3))

	// Duplicate recording of the same account ID must NOT trigger escalation.
	require.False(t, RecordPoolOverloadSwitch(ctx, oauth1.ID, oauth1.Platform, overloadErr, 1))
	require.False(t, IsAccountPoolDegraded(ctx, oauth3))

	// Second distinct account in openai/oauth failing with 529 overloaded triggers escalation!
	overload529 := &UpstreamFailoverError{StatusCode: 529}
	require.True(t, RecordPoolOverloadSwitch(ctx, oauth2.ID, oauth2.Platform, overload529, 2))
	require.True(t, IsAccountPoolDegraded(ctx, oauth3))
	require.False(t, IsAccountPoolDegraded(ctx, apiBackup))
	require.False(t, IsAccountPoolDegraded(ctx, newapiBackup))

	// Direct candidate filtering escalates immediately past remaining 18 OAuth accounts to heterogeneous backups.
	filtered := tkFilterCandidatesByTrafficProfile(ctx, []*Account{oauth3, apiBackup, newapiBackup})
	require.Equal(t, []*Account{apiBackup, newapiBackup}, filtered)

	// Candidate execution path filtering also escalates across heterogeneous pools.
	paths := []*candidateExecutionPath{
		{account: oauth3},
		{account: apiBackup},
		{account: newapiBackup},
	}
	filteredPaths := tkFilterCandidatePathsByTrafficProfile(ctx, paths)
	require.Len(t, filteredPaths, 2)
	require.Equal(t, apiBackup.ID, filteredPaths[0].account.ID)
	require.Equal(t, newapiBackup.ID, filteredPaths[1].account.ID)
}

func TestPoolOverloadTracker_FailsOpenInPureSinglePoolGroup(t *testing.T) {
	t.Parallel()

	ctx := WithFreshPoolOverloadTracker(context.Background())
	oauth1 := &Account{ID: 101, Platform: PlatformOpenAI, Type: AccountTypeOAuth}
	oauth2 := &Account{ID: 102, Platform: PlatformOpenAI, Type: AccountTypeOAuth}
	oauth3 := &Account{ID: 103, Platform: PlatformOpenAI, Type: AccountTypeOAuth}
	oauth4 := &Account{ID: 104, Platform: PlatformOpenAI, Type: AccountTypeOAuth}

	ObserveSelectedAccountPool(ctx, oauth1)
	ObserveSelectedAccountPool(ctx, oauth2)

	err502 := &UpstreamFailoverError{StatusCode: http.StatusBadGateway}
	RecordPoolOverloadSwitch(ctx, oauth1.ID, oauth1.Platform, err502, 1)
	require.True(t, RecordPoolOverloadSwitch(ctx, oauth2.ID, oauth2.Platform, err502, 2))

	// Pure homogeneous group (no heterogeneous backup pool): must fail-open so
	// remaining accounts in the only available pool can still be tried.
	pureCandidates := []*Account{oauth3, oauth4}
	require.Equal(t, pureCandidates, tkFilterCandidatesByTrafficProfile(ctx, pureCandidates))

	purePaths := []*candidateExecutionPath{{account: oauth3}, {account: oauth4}}
	require.Equal(t, purePaths, tkFilterCandidatePathsByTrafficProfile(ctx, purePaths))
}

func TestPoolOverloadTracker_SeparatesIndependentNewAPISuppliersAndRespectsKiroBypass(t *testing.T) {
	t.Parallel()

	ctx := WithFreshPoolOverloadTracker(context.Background())
	kiro := &Account{ID: 301, Platform: PlatformKiro, Type: AccountTypeOAuth}
	tokensea1 := &Account{
		ID:          136,
		Platform:    PlatformNewAPI,
		Type:        AccountTypeAPIKey,
		Credentials: map[string]any{"base_url": "https://api.tokensea.io/v1"},
	}
	tokensea2 := &Account{
		ID:          218,
		Platform:    PlatformNewAPI,
		Type:        AccountTypeAPIKey,
		Credentials: map[string]any{"base_url": "https://api.tokensea.io/v1"},
	}
	secondSupplier := &Account{
		ID:          999,
		Platform:    PlatformNewAPI,
		Type:        AccountTypeAPIKey,
		Credentials: map[string]any{"base_url": "https://openrouter.ai/api/v1"},
	}

	ObserveSelectedAccountPool(ctx, tokensea1)
	ObserveSelectedAccountPool(ctx, tokensea2)

	err429 := &UpstreamFailoverError{StatusCode: http.StatusTooManyRequests}
	RecordPoolOverloadSwitch(ctx, tokensea1.ID, tokensea1.Platform, err429, 1)
	require.True(t, RecordPoolOverloadSwitch(ctx, tokensea2.ID, tokensea2.Platform, err429, 2))

	// Kiro content-filter bypass NEVER fails open back to Kiro, while degraded
	// TokenSea pool escalates cleanly to the independent second NewAPI supplier.
	cfCtx := WithKiroContentFilterBypass(ctx)
	got := tkFilterCandidatesByTrafficProfile(cfCtx, []*Account{kiro, tokensea2, secondSupplier})
	require.Equal(t, []*Account{secondSupplier}, got)
}
