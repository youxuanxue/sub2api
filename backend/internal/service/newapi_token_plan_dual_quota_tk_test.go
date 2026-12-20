//go:build unit

package service

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	newapiconstant "github.com/QuantumNous/new-api/constant"
	newapiintegration "github.com/Wei-Shaw/sub2api/internal/integration/newapi"
	"github.com/Wei-Shaw/sub2api/internal/pkg/usagestats"
	"github.com/stretchr/testify/require"
)

type dualQuotaTestAccountRepo struct {
	AccountRepository
	accounts       map[int64]*Account
	peers          []Account
	updateExtraN   atomic.Int64
	peerListCalls  atomic.Int64
	setErrorCalls  atomic.Int64
	rateLimitCalls atomic.Int64
	modelLimitN    atomic.Int64
}

func newDualQuotaTestAccountRepo(accounts ...*Account) *dualQuotaTestAccountRepo {
	m := make(map[int64]*Account, len(accounts))
	for _, a := range accounts {
		if a != nil {
			m[a.ID] = a
		}
	}
	return &dualQuotaTestAccountRepo{accounts: m}
}

func (r *dualQuotaTestAccountRepo) GetByID(_ context.Context, id int64) (*Account, error) {
	if acc, ok := r.accounts[id]; ok {
		cp := *acc
		return &cp, nil
	}
	return nil, ErrAccountNotFound
}

func (r *dualQuotaTestAccountRepo) GetByIDs(_ context.Context, ids []int64) ([]*Account, error) {
	out := make([]*Account, 0, len(ids))
	for _, id := range ids {
		if acc, ok := r.accounts[id]; ok {
			cp := *acc
			out = append(out, &cp)
		}
	}
	return out, nil
}

func (r *dualQuotaTestAccountRepo) UpdateExtra(_ context.Context, id int64, updates map[string]any) error {
	r.updateExtraN.Add(1)
	if acc, ok := r.accounts[id]; ok {
		applyExtraUpdatesInMemory(acc, updates)
	}
	return nil
}

func (r *dualQuotaTestAccountRepo) ListNewAPIPeerAccountsForCalibration(_ context.Context) ([]Account, error) {
	r.peerListCalls.Add(1)
	if len(r.peers) > 0 {
		return append([]Account(nil), r.peers...), nil
	}
	out := make([]Account, 0, len(r.accounts))
	for _, acc := range r.accounts {
		if acc != nil && acc.Platform == PlatformNewAPI {
			out = append(out, *acc)
		}
	}
	return out, nil
}

func (r *dualQuotaTestAccountRepo) SetError(_ context.Context, _ int64, _ string) error {
	r.setErrorCalls.Add(1)
	return nil
}

func (r *dualQuotaTestAccountRepo) SetRateLimited(_ context.Context, id int64, resetAt time.Time) error {
	r.rateLimitCalls.Add(1)
	if acc, ok := r.accounts[id]; ok {
		acc.RateLimitResetAt = &resetAt
	}
	return nil
}

func (r *dualQuotaTestAccountRepo) SetModelRateLimit(_ context.Context, _ int64, _ string, _ time.Time, _ ...string) error {
	r.modelLimitN.Add(1)
	return nil
}

type dualQuotaTestUsageLogRepo struct {
	UsageLogRepository
	fiveHourByID map[int64]int64
	sevenDayByID map[int64]int64
	monthlyByID  map[int64]int64
	requestsByID map[int64]int64
	singleCalls  atomic.Int64
	batchCalls   atomic.Int64
	dualWinCalls atomic.Int64
}

func (r *dualQuotaTestUsageLogRepo) statsForWindow(id int64, startTime time.Time) *usagestats.AccountStats {
	now := time.Now()
	req := r.requestsByID[id]
	if req == 0 {
		req = 10
	}
	age := now.Sub(startTime)
	var tok int64
	switch {
	case age <= 6*time.Hour:
		tok = r.fiveHourByID[id]
	case age <= 8*24*time.Hour && !startTime.Equal(tkCurrentMonthWindowStart(now)):
		tok = r.sevenDayByID[id]
	default:
		tok = r.monthlyByID[id]
	}
	return &usagestats.AccountStats{
		Requests: req,
		Tokens:   tok,
	}
}

func (r *dualQuotaTestUsageLogRepo) GetAccountWindowStats(_ context.Context, accountID int64, startTime time.Time) (*usagestats.AccountStats, error) {
	r.singleCalls.Add(1)
	return r.statsForWindow(accountID, startTime), nil
}

func (r *dualQuotaTestUsageLogRepo) GetAccountWindowStatsBatch(_ context.Context, accountIDs []int64, startTime time.Time) (map[int64]*usagestats.AccountStats, error) {
	r.batchCalls.Add(1)
	out := make(map[int64]*usagestats.AccountStats, len(accountIDs))
	for _, id := range accountIDs {
		out[id] = r.statsForWindow(id, startTime)
	}
	return out, nil
}

func (r *dualQuotaTestUsageLogRepo) GetAccountWindowStatsDualWindow(_ context.Context, accountIDs []int64, earlierStart, laterStart time.Time) (map[int64]*usagestats.AccountStats, map[int64]*usagestats.AccountStats, error) {
	r.dualWinCalls.Add(1)
	seven := make(map[int64]*usagestats.AccountStats, len(accountIDs))
	five := make(map[int64]*usagestats.AccountStats, len(accountIDs))
	for _, id := range accountIDs {
		seven[id] = &usagestats.AccountStats{Requests: 20, Tokens: r.sevenDayByID[id]}
		five[id] = &usagestats.AccountStats{Requests: 5, Tokens: r.fiveHourByID[id]}
	}
	return seven, five, nil
}

func TestSignVolcengineOpenAPIV4Request_DeterministicSignature(t *testing.T) {
	fixedTime := time.Date(2026, 12, 16, 3, 15, 30, 0, time.UTC)
	body := []byte("{}")
	req, err := http.NewRequest(
		http.MethodPost,
		"https://open.volcengineapi.com/?Action=GetAFPUsage&Region=cn-beijing&Version=2024-01-01",
		bytes.NewReader(body),
	)
	require.NoError(t, err)
	req.Header.Set("Content-Type", "application/json; charset=utf-8")

	ak := "AKLTMmZjODc2testkey"
	sk := "volc_test_secret_key_for_v4_sig"
	signVolcengineOpenAPIV4Request(req, body, ak, sk, "cn-beijing", "ark", fixedTime)

	require.Equal(t, "20261216T031530Z", req.Header.Get("X-Date"))
	bodySum := sha256.Sum256(body)
	wantBodyHex := hex.EncodeToString(bodySum[:])
	require.Equal(t, wantBodyHex, req.Header.Get("X-Content-Sha256"))

	auth := req.Header.Get("Authorization")
	require.Contains(t, auth, "HMAC-SHA256 Credential="+ak+"/20261216/cn-beijing/ark/request")
	require.Contains(t, auth, "SignedHeaders=content-type;host;x-content-sha256;x-date")

	// Independently verify signature derivation against Volcengine V4 spec.
	canonicalReq := strings.Join([]string{
		"POST",
		"/",
		"Action=GetAFPUsage&Region=cn-beijing&Version=2024-01-01",
		"content-type:application/json; charset=utf-8\nhost:open.volcengineapi.com\nx-content-sha256:" + wantBodyHex + "\nx-date:20261216T031530Z\n",
		"content-type;host;x-content-sha256;x-date",
		wantBodyHex,
	}, "\n")
	creqHash := sha256.Sum256([]byte(canonicalReq))
	strToSign := "HMAC-SHA256\n20261216T031530Z\n20261216/cn-beijing/ark/request\n" + hex.EncodeToString(creqHash[:])
	hm := func(k []byte, s string) []byte {
		m := hmac.New(sha256.New, k)
		_, _ = m.Write([]byte(s))
		return m.Sum(nil)
	}
	kSigning := hm(hm(hm(hm([]byte(sk), "20261216"), "cn-beijing"), "ark"), "request")
	wantSig := hex.EncodeToString(hm(kSigning, strToSign))
	require.Contains(t, auth, "Signature="+wantSig)
}

func TestVolcControlPlaneQuota_TrackASuccessFallbackAndThrottle(t *testing.T) {
	now := time.Now().UTC()
	reset5h := now.Add(3 * time.Hour).Truncate(time.Second)
	reset7d := now.Add(4 * 24 * time.Hour).Truncate(time.Second)
	resetMo := now.Add(15 * 24 * time.Hour).Truncate(time.Second)

	var afpCalls, codingCalls atomic.Int64
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		require.Equal(t, http.MethodPost, r.Method)
		require.Equal(t, "2024-01-01", r.URL.Query().Get("Version"))
		require.Equal(t, "cn-beijing", r.URL.Query().Get("Region"))
		require.Contains(t, r.Header.Get("Authorization"), "HMAC-SHA256 Credential=AKLT_CODING/")
		_, _ = io.ReadAll(r.Body)

		switch r.URL.Query().Get("Action") {
		case "GetAFPUsage":
			afpCalls.Add(1)
			// Simulate Coding Plan account where GetAFPUsage returns InvalidAction so fallback runs.
			_ = json.NewEncoder(w).Encode(map[string]any{
				"ResponseMetadata": map[string]any{
					"Action": "GetAFPUsage",
					"Error": map[string]any{
						"Code":    "InvalidActionOrVersion",
						"Message": "GetAFPUsage is not enabled for Coding Plan",
					},
				},
			})
		case "GetCodingPlanUsage":
			codingCalls.Add(1)
			_ = json.NewEncoder(w).Encode(map[string]any{
				"ResponseMetadata": map[string]any{"Action": "GetCodingPlanUsage"},
				"Result": map[string]any{
					"Windows": []map[string]any{
						{
							"Window":     "5h",
							"UsedTokens": 1250000,
							"TotalQuota": 5000000,
							"ResetAt":    reset5h.Unix(),
						},
						{
							"Period":      "weekly",
							"UsedPercent": 40.5,
							"ResetTime":   reset7d.Format(time.RFC3339),
						},
						{
							"Cycle":     "monthly",
							"UsedRatio": 0.62,
							"EndTime":   resetMo.UnixMilli(),
						},
					},
				},
			})
		default:
			w.WriteHeader(http.StatusBadRequest)
		}
	}))
	defer srv.Close()

	acc := &Account{
		ID:          501,
		Name:        "volc-coding-plan-1",
		Platform:    PlatformNewAPI,
		Type:        AccountTypeAPIKey,
		ChannelType: newapiconstant.ChannelTypeVolcEngine,
		Status:      StatusActive,
		Schedulable: true,
		Credentials: map[string]any{
			"base_url": "https://ark.cn-beijing.volces.com/api/coding/v3",
			"api_key":  "ark-data-key",
			"volc_ak":  "AKLT_CODING",
			"volc_sk":  "SK_SUPER_SECRET_READONLY",
		},
		Extra: map[string]any{},
	}
	repo := newDualQuotaTestAccountRepo(acc)
	logRepo := &dualQuotaTestUsageLogRepo{
		fiveHourByID: map[int64]int64{501: 999999},
		sevenDayByID: map[int64]int64{501: 999999},
		monthlyByID:  map[int64]int64{501: 999999},
	}
	svc := &AccountUsageService{
		accountRepo:         repo,
		usageLogRepo:        logRepo,
		cache:               NewUsageCache(),
		volcOpenAPIClient:   srv.Client(),
		volcOpenAPIEndpoint: srv.URL,
	}

	usage, err := svc.GetUsage(context.Background(), 501)
	require.NoError(t, err)
	require.Equal(t, int64(1), afpCalls.Load())
	require.Equal(t, int64(1), codingCalls.Load())

	// Verify persisted Extra fields (0..1 scale + source = "official").
	stored := repo.accounts[501]
	require.Equal(t, QuotaSourceOfficial, stored.Extra[newAPIQuotaSourceExtraKey])
	require.InDelta(t, 0.25, parseExtraFloat64(stored.Extra[newAPIFiveHourUtilExtraKey]), 1e-6)
	require.InDelta(t, 0.405, parseExtraFloat64(stored.Extra[newAPISevenDayUtilExtraKey]), 1e-6)
	require.InDelta(t, 0.62, parseExtraFloat64(stored.Extra[newAPIMonthlyUtilExtraKey]), 1e-6)
	require.Equal(t, float64(reset5h.Unix()), parseExtraFloat64(stored.Extra[newAPIFiveHourResetExtraKey]))
	require.Equal(t, float64(reset7d.Unix()), parseExtraFloat64(stored.Extra[newAPISevenDayResetExtraKey]))
	require.Equal(t, float64(resetMo.Unix()), parseExtraFloat64(stored.Extra[newAPIMonthlyResetExtraKey]))
	require.NotEmpty(t, stored.Extra[newAPIFiveHourSampledExtraKey])
	require.NotEmpty(t, stored.Extra[newAPISevenDaySampledExtraKey])
	require.NotEmpty(t, stored.Extra[newAPIMonthlySampledExtraKey])

	// Verify UsageInfo & UpstreamQuota carry exact official percentages + source="official".
	require.NotNil(t, usage.FiveHour)
	require.False(t, usage.FiveHour.UtilizationUnknown)
	require.InDelta(t, 25.0, usage.FiveHour.Utilization, 0.01)
	require.Equal(t, QuotaSourceOfficial, usage.FiveHour.Source)

	require.NotNil(t, usage.SevenDay)
	require.InDelta(t, 40.5, usage.SevenDay.Utilization, 0.01)
	require.Equal(t, QuotaSourceOfficial, usage.SevenDay.Source)

	require.NotNil(t, usage.UpstreamQuota)
	require.Equal(t, "observed", usage.UpstreamQuota.State)
	require.Equal(t, QuotaSourceOfficial, usage.UpstreamQuota.Source)
	dimByKey := make(map[string]UpstreamQuotaDimension)
	for _, d := range usage.UpstreamQuota.Dimensions {
		dimByKey[d.Key] = d
	}
	require.Equal(t, QuotaSourceOfficial, dimByKey[newAPIUpstreamFiveHourKey].Source)
	require.Equal(t, QuotaSourceOfficial, dimByKey[newAPIUpstreamSevenDayKey].Source)
	require.Equal(t, QuotaSourceOfficial, dimByKey[newAPIUpstreamMonthlyKey].Source)
	require.InDelta(t, 62.0, *dimByKey[newAPIUpstreamMonthlyKey].Utilization, 0.01)

	// Second unforced call within 10-minute TTL is throttled (no extra HTTP requests).
	usage2, err := svc.GetUsage(context.Background(), 501)
	require.NoError(t, err)
	require.Equal(t, int64(1), afpCalls.Load(), "10m TTL must throttle repeat probes")
	require.Equal(t, int64(1), codingCalls.Load())
	require.InDelta(t, 25.0, usage2.FiveHour.Utilization, 0.01)

	// Forced query bypasses positive TTL and re-probes immediately.
	_, err = svc.GetUsage(context.Background(), 501, true)
	require.NoError(t, err)
	require.Equal(t, int64(2), afpCalls.Load())
	require.Equal(t, int64(2), codingCalls.Load())
}

func TestVolcControlPlaneQuota_FailsOpenWithoutLeakingSecretsAndFallsBackToTrackB(t *testing.T) {
	secretSK := "VOLC_SK_MUST_NEVER_APPEAR_IN_LOGS_987654"
	var httpHits atomic.Int64
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		httpHits.Add(1)
		w.WriteHeader(http.StatusUnauthorized)
		_ = json.NewEncoder(w).Encode(map[string]any{
			"ResponseMetadata": map[string]any{
				"Error": map[string]any{
					"Code":    "SignatureDoesNotMatch",
					"Message": "invalid credential " + secretSK,
				},
			},
		})
	}))
	defer srv.Close()

	var logBuf bytes.Buffer
	origLogger := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&logBuf, nil)))
	defer slog.SetDefault(origLogger)

	acc := &Account{
		ID:          502,
		Name:        "volc-agent-plan-failopen",
		Platform:    PlatformNewAPI,
		Type:        AccountTypeAPIKey,
		ChannelType: newapiconstant.ChannelTypeVolcEngine,
		Status:      StatusActive,
		Schedulable: true,
		Credentials: map[string]any{
			"base_url": newapiintegration.VolcEngineAgentPlanBaseURL,
			"api_key":  "ark-key",
			"volc_ak":  "AKLT_BAD_KEY",
			"volc_sk":  secretSK,
		},
		Extra: map[string]any{},
	}
	repo := newDualQuotaTestAccountRepo(acc)
	logRepo := &dualQuotaTestUsageLogRepo{
		fiveHourByID: map[int64]int64{502: 3_900_000},   // 3.9M / 13M baseline = 30%
		sevenDayByID: map[int64]int64{502: 20_000_000},  // 20M / 100M baseline = 20%
		monthlyByID:  map[int64]int64{502: 146_250_000}, // 146.25M / 325M baseline = 45%
	}
	svc := &AccountUsageService{
		accountRepo:         repo,
		usageLogRepo:        logRepo,
		cache:               NewUsageCache(),
		volcOpenAPIClient:   srv.Client(),
		volcOpenAPIEndpoint: srv.URL,
	}

	usage, err := svc.GetUsage(context.Background(), 502)
	require.NoError(t, err)
	// Auth failure on GetAFPUsage must short-circuit without calling GetCodingPlanUsage.
	require.Equal(t, int64(1), httpHits.Load())

	// FAIL OPEN invariants: account stays active & schedulable, zero SetError/SetRateLimited, no usage.Error.
	require.Zero(t, repo.setErrorCalls.Load())
	require.Zero(t, repo.rateLimitCalls.Load())
	require.Equal(t, StatusActive, repo.accounts[502].Status)
	require.True(t, repo.accounts[502].Schedulable)
	require.Empty(t, usage.Error)
	require.Empty(t, usage.ErrorCode)

	// Log warning emitted without leaking raw volc_sk.
	logged := logBuf.String()
	require.Contains(t, logged, "volc_control_plane_quota_probe_failed")
	require.NotContains(t, logged, secretSK)

	// Seamlessly fell back to Track B estimation!
	require.NotNil(t, usage.FiveHour)
	require.Equal(t, QuotaSourceEstimated, usage.FiveHour.Source)
	require.InDelta(t, 30.0, usage.FiveHour.Utilization, 0.01)
	require.InDelta(t, 20.0, usage.SevenDay.Utilization, 0.01)
	require.Equal(t, QuotaSourceEstimated, usage.UpstreamQuota.Source)
}

func TestVolcSKRedactionAndPreservationOnUpdate(t *testing.T) {
	require.True(t, IsSensitiveCredentialKey("volc_sk"))
	require.False(t, IsSensitiveCredentialKey("volc_ak"))

	rawCreds := map[string]any{
		"base_url": newapiintegration.VolcEngineAgentPlanBaseURL,
		"api_key":  "ark-secret",
		"volc_ak":  "AKLT_VISIBLE",
		"volc_sk":  "SK_REDACTED_SECRET",
	}

	// Omitted, blank, or masked volc_sk preserves existing secret.
	for _, incoming := range []map[string]any{
		{"base_url": newapiintegration.VolcEngineAgentPlanBaseURL, "volc_ak": "AKLT_VISIBLE"},
		{"base_url": newapiintegration.VolcEngineAgentPlanBaseURL, "volc_ak": "AKLT_VISIBLE", "volc_sk": ""},
		{"base_url": newapiintegration.VolcEngineAgentPlanBaseURL, "volc_ak": "AKLT_VISIBLE", "volc_sk": "********"},
		{"base_url": newapiintegration.VolcEngineAgentPlanBaseURL, "volc_ak": "AKLT_VISIBLE", "volc_sk": "••••••••"},
	} {
		merged := MergePreservingSensitiveCreds(rawCreds, incoming)
		require.Equal(t, "SK_REDACTED_SECRET", merged["volc_sk"])
	}

	// Explicit new volc_sk rotates the secret.
	rotated := MergePreservingSensitiveCreds(rawCreds, map[string]any{
		"base_url": newapiintegration.VolcEngineAgentPlanBaseURL,
		"volc_ak":  "AKLT_VISIBLE",
		"volc_sk":  "SK_NEW_ROTATED",
	})
	require.Equal(t, "SK_NEW_ROTATED", rotated["volc_sk"])

	// Explicitly clearing volc_ak to "" without a new SK clears both volc_ak and volc_sk.
	cleared := MergePreservingSensitiveCreds(rawCreds, map[string]any{
		"base_url": newapiintegration.VolcEngineAgentPlanBaseURL,
		"volc_ak":  "",
	})
	require.NotContains(t, cleared, "volc_ak")
	require.NotContains(t, cleared, "volc_sk")
}

func TestDomesticTokenPlanFamilyClassification(t *testing.T) {
	cases := []struct {
		name string
		acc  *Account
		want string
	}{
		{
			name: "volc agent plan",
			acc:  &Account{Platform: PlatformNewAPI, ChannelType: newapiconstant.ChannelTypeVolcEngine, Credentials: map[string]any{"base_url": newapiintegration.VolcEngineAgentPlanBaseURL}},
			want: tokenPlanFamilyVolcEngine,
		},
		{
			name: "volc coding plan",
			acc:  &Account{Platform: PlatformNewAPI, ChannelType: newapiconstant.ChannelTypeVolcEngine, Credentials: map[string]any{"base_url": "https://ark.cn-beijing.volces.com/api/coding/v3"}},
			want: tokenPlanFamilyVolcEngine,
		},
		{
			name: "aliyun bailian token plan",
			acc:  &Account{Platform: PlatformNewAPI, ChannelType: newapiconstant.ChannelTypeAli, Credentials: map[string]any{"base_url": newapiintegration.AliTokenPlanBaseURL}},
			want: tokenPlanFamilyAliBailian,
		},
		{
			name: "baidu qianfan token plan",
			acc:  &Account{Platform: PlatformNewAPI, ChannelType: newapiconstant.ChannelTypeBaiduV2, Credentials: map[string]any{"base_url": newapiintegration.QianfanTokenPlanBaseURL}},
			want: tokenPlanFamilyBaiduQianfan,
		},
		{
			name: "minimax token plan",
			acc:  &Account{Platform: PlatformNewAPI, ChannelType: newapiconstant.ChannelTypeOpenAI, Credentials: map[string]any{"base_url": "https://api.minimaxi.com/v1"}},
			want: tokenPlanFamilyMiniMax,
		},
		{
			name: "volc payg excluded",
			acc:  &Account{Platform: PlatformNewAPI, ChannelType: newapiconstant.ChannelTypeVolcEngine, Credentials: map[string]any{"base_url": "https://ark.cn-beijing.volces.com/api/v3"}},
			want: "",
		},
		{
			name: "vertex sa excluded",
			acc:  &Account{Platform: PlatformNewAPI, Type: AccountTypeServiceAccount, ChannelType: newapiconstant.ChannelTypeVertexAi},
			want: "",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			require.Equal(t, tc.want, domesticTokenPlanFamily(tc.acc))
		})
	}
}

func TestTrackB_429CalibrationEMAAndPeerMedianCascade(t *testing.T) {
	aliAcc1 := &Account{
		ID:          601,
		Platform:    PlatformNewAPI,
		Type:        AccountTypeAPIKey,
		ChannelType: newapiconstant.ChannelTypeAli,
		Status:      StatusActive,
		Schedulable: true,
		Credentials: map[string]any{"base_url": newapiintegration.AliTokenPlanBaseURL},
		Extra:       map[string]any{},
	}
	// Peer account without its own 429 yet — should inherit peer median cap from aliAcc1 & aliAcc3!
	aliPeerUnseen := &Account{
		ID:          602,
		Platform:    PlatformNewAPI,
		Type:        AccountTypeAPIKey,
		ChannelType: newapiconstant.ChannelTypeAli,
		Status:      StatusActive,
		Schedulable: true,
		Credentials: map[string]any{"base_url": newapiintegration.AliTokenPlanBaseURL},
		Extra:       map[string]any{},
	}
	aliAcc3 := &Account{
		ID:          603,
		Platform:    PlatformNewAPI,
		Type:        AccountTypeAPIKey,
		ChannelType: newapiconstant.ChannelTypeAli,
		Status:      StatusActive,
		Schedulable: true,
		Credentials: map[string]any{"base_url": newapiintegration.AliTokenPlanBaseURL},
		Extra: map[string]any{
			newAPICalibrated5hTokensExtraKey: 12_000_000.0,
		},
	}

	repo := newDualQuotaTestAccountRepo(aliAcc1, aliPeerUnseen, aliAcc3)
	logRepo := &dualQuotaTestUsageLogRepo{
		fiveHourByID: map[int64]int64{
			601: 8_000_000, // observed at 429
			602: 5_000_000, // active traffic on unseen peer
		},
		sevenDayByID: map[int64]int64{602: 500_000_000},
		monthlyByID:  map[int64]int64{602: 1_600_000_000}, // > 1.5B baseline -> must cap at 99%!
	}

	rls := NewRateLimitService(repo, logRepo, nil, nil, nil)
	reset5h := time.Now().Add(2 * time.Hour).UTC().Truncate(time.Second)
	body5h := []byte(`{"error":{"message":"Your token-plan 5-hour quota has been exhausted. The quota will reset at ` + reset5h.Format("01-02 15:04:05") + ` UTC."}}`)

	// First 429 on aliAcc1 calibrates newapi_calibrated_5h_tokens = 8,000,000.
	rls.HandleUpstreamError(context.Background(), aliAcc1, http.StatusTooManyRequests, nil, body5h, "qwen3.6-flash")
	require.Equal(t, 8_000_000.0, aliAcc1.Extra[newAPICalibrated5hTokensExtraKey])
	require.NotEmpty(t, aliAcc1.Extra[newAPICalibratedAtExtraKey])

	// Second 429 with 10,000,000 observed tokens updates via EMA: 0.7*10M + 0.3*8M = 9,400,000.
	logRepo.fiveHourByID[601] = 10_000_000
	rls.HandleUpstreamError(context.Background(), aliAcc1, http.StatusTooManyRequests, nil, body5h, "qwen3.6-flash")
	require.Equal(t, 9_400_000.0, aliAcc1.Extra[newAPICalibrated5hTokensExtraKey])

	usageSvc := &AccountUsageService{
		accountRepo:  repo,
		usageLogRepo: logRepo,
		cache:        NewUsageCache(),
	}

	// 1) Locked 429 account (601) keeps 5h at 100% until reset_at, while 7d/monthly estimate normally.
	u1, err := usageSvc.GetPassiveUsage(context.Background(), 601)
	require.NoError(t, err)
	require.Equal(t, 100.0, u1.FiveHour.Utilization)
	require.NotNil(t, u1.FiveHour.ResetsAt)
	require.Equal(t, QuotaSourceEstimated, u1.FiveHour.Source)
	require.Equal(t, "degraded", u1.UpstreamQuota.State)

	// 2) Unseen peer (602) uses peer median of (9,400,000 and 12,000,000) = 10,700,000 for 5h!
	// 5,000,000 / 10,700,000 = 46.73% (instead of 100% on 5M baseline).
	// And monthly 1.6B / 1.5B baseline caps at 99% before 429!
	u2, err := usageSvc.GetPassiveUsage(context.Background(), 602)
	require.NoError(t, err)
	require.Equal(t, QuotaSourceEstimated, u2.FiveHour.Source)
	require.InDelta(t, 46.73, u2.FiveHour.Utilization, 0.02)
	require.InDelta(t, 50.0, u2.SevenDay.Utilization, 0.02) // 500M / 1.0B baseline = 50%

	dimByKey := make(map[string]UpstreamQuotaDimension)
	for _, d := range u2.UpstreamQuota.Dimensions {
		dimByKey[d.Key] = d
	}
	require.InDelta(t, 99.0, *dimByKey[newAPIUpstreamMonthlyKey].Utilization, 0.01, "pre-429 estimated utilization must cap at 99%")
	require.Equal(t, QuotaSourceEstimated, dimByKey[newAPIUpstreamMonthlyKey].Source)
	require.Equal(t, "observed", u2.UpstreamQuota.State)
}

func TestGetPassiveUsageBatch_100DomesticTokenPlanAccounts_O1BatchNoNPlus1(t *testing.T) {
	accounts := make([]*Account, 0, 100)
	ids := make([]int64, 0, 100)
	fiveMap := make(map[int64]int64, 100)
	sevenMap := make(map[int64]int64, 100)
	monthMap := make(map[int64]int64, 100)

	bases := []struct {
		ct   int
		base string
	}{
		{newapiconstant.ChannelTypeVolcEngine, newapiintegration.VolcEngineAgentPlanBaseURL},
		{newapiconstant.ChannelTypeAli, newapiintegration.AliTokenPlanBaseURL},
		{newapiconstant.ChannelTypeBaiduV2, newapiintegration.QianfanTokenPlanBaseURL},
		{newapiconstant.ChannelTypeOpenAI, "https://api.minimaxi.com/v1"},
	}

	for i := 1; i <= 100; i++ {
		id := int64(700 + i)
		spec := bases[i%len(bases)]
		ids = append(ids, id)
		fiveMap[id] = int64(i) * 20_000
		sevenMap[id] = int64(i) * 150_000
		monthMap[id] = int64(i) * 400_000
		accounts = append(accounts, &Account{
			ID:          id,
			Platform:    PlatformNewAPI,
			Type:        AccountTypeAPIKey,
			ChannelType: spec.ct,
			Status:      StatusActive,
			Schedulable: true,
			Credentials: map[string]any{"base_url": spec.base},
			Extra:       map[string]any{},
		})
	}

	repo := newDualQuotaTestAccountRepo(accounts...)
	logRepo := &dualQuotaTestUsageLogRepo{
		fiveHourByID: fiveMap,
		sevenDayByID: sevenMap,
		monthlyByID:  monthMap,
	}
	svc := &AccountUsageService{
		accountRepo:  repo,
		usageLogRepo: logRepo,
		cache:        NewUsageCache(),
	}

	batch := svc.GetPassiveUsageBatch(context.Background(), ids)
	require.Len(t, batch, 100)

	// Strict O(1) SQL proof: zero per-account single queries!
	require.Zero(t, logRepo.singleCalls.Load(), "100 accounts must never trigger N+1 GetAccountWindowStats")
	require.Equal(t, int64(1), logRepo.dualWinCalls.Load(), "5h + 7d loaded in 1 dual-window batch scan")
	require.Equal(t, int64(1), logRepo.batchCalls.Load(), "monthly loaded in 1 batch scan")
	require.Equal(t, int64(1), repo.peerListCalls.Load(), "peer caps loaded in 1 lightweight query")

	sample := batch[750]
	require.NotNil(t, sample)
	require.Equal(t, QuotaSourceEstimated, sample.FiveHour.Source)
	require.Greater(t, sample.FiveHour.Utilization, 0.0)
	require.NotNil(t, sample.UpstreamQuota)
	require.Len(t, sample.UpstreamQuota.Dimensions, 3)

	// Warm cache second call skips monthly batch SQL and peer cap SQL within TTL!
	batch2 := svc.GetPassiveUsageBatch(context.Background(), ids)
	require.Len(t, batch2, 100)
	require.Zero(t, logRepo.singleCalls.Load())
	require.Equal(t, int64(1), logRepo.batchCalls.Load(), "90s monthly cache must eliminate repeat monthly SQL")
	require.Equal(t, int64(1), repo.peerListCalls.Load(), "120s peer cap cache must eliminate repeat peer SQL")
}
