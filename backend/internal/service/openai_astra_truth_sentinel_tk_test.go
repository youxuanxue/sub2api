package service

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/pkg/logger"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
	"go.uber.org/zap"
	"go.uber.org/zap/zapcore"
	"go.uber.org/zap/zaptest/observer"
)

const testAstraSilentDowngradeBody = `{"error":{"code":"invalid_value","message":"Audio input is not supported by this model.","param":"input","type":"invalid_request_error"}}`

type astraSentinelModelRateLimitCall struct {
	id      int64
	scope   string
	resetAt time.Time
	reason  []string
}

type astraSentinelAccountRepoStub struct {
	AccountRepository
	calls []astraSentinelModelRateLimitCall
	err   error
}

func (r *astraSentinelAccountRepoStub) SetModelRateLimit(_ context.Context, id int64, scope string, resetAt time.Time, reason ...string) error {
	r.calls = append(r.calls, astraSentinelModelRateLimitCall{
		id:      id,
		scope:   scope,
		resetAt: resetAt,
		reason:  append([]string(nil), reason...),
	})
	return r.err
}

func newTestAstraOAuthAccount(id int64) *Account {
	return &Account{
		ID:          id,
		Name:        "oauth-astra-seat",
		Platform:    PlatformOpenAI,
		Type:        AccountTypeOAuth,
		Status:      StatusActive,
		Schedulable: true,
		Extra:       map[string]any{},
	}
}

func TestIsOpenAIAstraSilentDowngrade400(t *testing.T) {
	t.Parallel()

	oauth := newTestAstraOAuthAccount(682)
	apikey := &Account{
		ID:       901,
		Platform: PlatformOpenAI,
		Type:     AccountTypeAPIKey,
		Status:   StatusActive,
	}
	anthropicOAuth := &Account{
		ID:       902,
		Platform: PlatformAnthropic,
		Type:     AccountTypeOAuth,
		Status:   StatusActive,
	}

	cases := []struct {
		name    string
		account *Account
		model   string
		status  int
		body    string
		want    bool
	}{
		{
			name:    "exact prod confession on canonical gpt-6.3-astra",
			account: oauth,
			model:   "gpt-6.3-astra",
			status:  http.StatusBadRequest,
			body:    testAstraSilentDowngradeBody,
			want:    true,
		},
		{
			name:    "dated snapshot and prefix",
			account: oauth,
			model:   "openai/gpt-6.3-astra-2026-12-11",
			status:  http.StatusBadRequest,
			body:    testAstraSilentDowngradeBody,
			want:    true,
		},
		{
			name:    "response error envelope case-insensitive",
			account: oauth,
			model:   "gpt-6.3-astra-max",
			status:  http.StatusBadRequest,
			body:    `{"response":{"error":{"message":"AUDIO INPUT IS NOT SUPPORTED BY THIS MODEL."}}}`,
			want:    true,
		},
		{
			name:    "plain text non-json error body",
			account: oauth,
			model:   "gpt-6.3-astra",
			status:  http.StatusBadRequest,
			body:    `Audio input is not supported by this model.`,
			want:    true,
		},
		{
			name:    "ignore echoed user text outside json error fields",
			account: oauth,
			model:   "gpt-6.3-astra",
			status:  http.StatusBadRequest,
			body:    `{"error":{"message":"invalid parameter"},"echo":"Audio input is not supported by this model."}`,
			want:    false,
		},
		{
			name:    "ignore apikey account",
			account: apikey,
			model:   "gpt-6.3-astra",
			status:  http.StatusBadRequest,
			body:    testAstraSilentDowngradeBody,
			want:    false,
		},
		{
			name:    "ignore non-openai account",
			account: anthropicOAuth,
			model:   "gpt-6.3-astra",
			status:  http.StatusBadRequest,
			body:    testAstraSilentDowngradeBody,
			want:    false,
		},
		{
			name:    "ignore non-astra model gpt-5.6-luna",
			account: oauth,
			model:   "gpt-5.6-luna",
			status:  http.StatusBadRequest,
			body:    testAstraSilentDowngradeBody,
			want:    false,
		},
		{
			name:    "ignore non-astra model gpt-6-sol",
			account: oauth,
			model:   "gpt-6-sol",
			status:  http.StatusBadRequest,
			body:    testAstraSilentDowngradeBody,
			want:    false,
		},
		{
			name:    "ignore gpt-6.2-astra",
			account: oauth,
			model:   "gpt-6.2-astra",
			status:  http.StatusBadRequest,
			body:    testAstraSilentDowngradeBody,
			want:    false,
		},
		{
			name:    "ignore non-400 status",
			account: oauth,
			model:   "gpt-6.3-astra",
			status:  http.StatusTooManyRequests,
			body:    testAstraSilentDowngradeBody,
			want:    false,
		},
		{
			name:    "ignore unrelated 400 message",
			account: oauth,
			model:   "gpt-6.3-astra",
			status:  http.StatusBadRequest,
			body:    `{"error":{"message":"Invalid value for reasoning.effort"}}`,
			want:    false,
		},
		{
			name:    "ignore nil account",
			account: nil,
			model:   "gpt-6.3-astra",
			status:  http.StatusBadRequest,
			body:    testAstraSilentDowngradeBody,
			want:    false,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			got := isOpenAIAstraSilentDowngrade400(tc.account, tc.model, tc.status, []byte(tc.body))
			require.Equal(t, tc.want, got)
		})
	}
}

func TestOpenAIAstraSilentDowngradeQuarantineAndFailover(t *testing.T) {
	t.Parallel()
	gin.SetMode(gin.TestMode)

	core, logs := observer.New(zapcore.InfoLevel)
	ctx := logger.IntoContext(context.Background(), zap.New(core))

	repo := &astraSentinelAccountRepoStub{}
	svc := &OpenAIGatewayService{
		rateLimitService: &RateLimitService{
			accountRepo: repo,
		},
	}
	account := newTestAstraOAuthAccount(711)
	body := []byte(testAstraSilentDowngradeBody)

	require.True(t, svc.shouldFailoverOpenAIUpstreamResponseForModel(account, "gpt-6.3-astra-2026-12-11", http.StatusBadRequest, "Audio input is not supported by this model.", body))
	require.False(t, svc.shouldFailoverOpenAIUpstreamResponseForModel(account, "gpt-5.6-luna", http.StatusBadRequest, "Audio input is not supported by this model.", body))
	require.True(t, shouldFailoverOpenAIPassthroughResponseForModel(account, "gpt-6.3-astra", http.StatusBadRequest, body))
	require.False(t, shouldFailoverOpenAIPassthroughResponseForModel(account, "gpt-5.6-luna", http.StatusBadRequest, body))

	rec := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(rec)
	c.Request = httptest.NewRequest(http.MethodPost, "/v1/responses", strings.NewReader(`{"model":"gpt-6.3-astra"}`))
	resp := &http.Response{
		StatusCode: http.StatusBadRequest,
		Header:     http.Header{"Content-Type": []string{"application/json"}},
		Body:       io.NopCloser(strings.NewReader(testAstraSilentDowngradeBody)),
	}

	before := time.Now()
	_, err := svc.handleErrorResponse(ctx, resp, c, account, []byte(`{"model":"gpt-6.3-astra"}`), "gpt-6.3-astra-2026-12-11")
	require.Error(t, err)

	var failoverErr *UpstreamFailoverError
	require.True(t, errors.As(err, &failoverErr), "expected UpstreamFailoverError, got %T: %v", err, err)
	require.Equal(t, http.StatusBadRequest, failoverErr.StatusCode)
	require.False(t, failoverErr.RetryableOnSameAccount)
	require.False(t, failoverErr.RequestScopedTransient)
	require.Equal(t, GatewayFailureScopeAccount, failoverErr.Scope)
	require.Equal(t, GatewayFailureReason(openAIAstraSilentDowngradeReason), failoverErr.Reason)
	require.True(t, failoverErr.ShouldRetryNextAccount())

	require.Len(t, repo.calls, 1)
	require.Equal(t, account.ID, repo.calls[0].id)
	require.Equal(t, "gpt-6.3-astra", repo.calls[0].scope)
	require.Equal(t, []string{openAIAstraSilentDowngradeReason}, repo.calls[0].reason)
	require.WithinDuration(t, before.Add(24*time.Hour), repo.calls[0].resetAt, 30*time.Second)

	// Quarantined only for gpt-6.3-astra (including dated/prefixed variants).
	require.False(t, account.IsSchedulableForModel("gpt-6.3-astra"))
	require.False(t, account.IsSchedulableForModel("gpt-6.3-astra-2026-12-11"))
	require.False(t, account.IsSchedulableForModel("openai/gpt-6.3-astra-max"))
	require.True(t, account.IsSchedulableForModel("gpt-5.6-luna"))
	require.True(t, account.IsSchedulableForModel("gpt-6-sol"))
	require.True(t, account.IsSchedulableForModel("gpt-6.2-astra"))
	require.Equal(t, openAIAstraSilentDowngradeReason, normalizeModelRateLimitDiagnosticReason(openAIAstraSilentDowngradeReason))

	warnEntries := logs.FilterMessage("openai_oauth.silent_downgrade_quarantined").All()
	require.Len(t, warnEntries, 1)
	require.Equal(t, zapcore.WarnLevel, warnEntries[0].Level)
	fields := warnEntries[0].ContextMap()
	require.Equal(t, account.ID, fields["account_id"])
	require.Equal(t, "gpt-6.3-astra", fields["model"])
	require.Equal(t, "audio_modality_rejected", fields["reason"])
	require.NotNil(t, fields["quarantine_until"])
}

func TestOpenAIAstraSilentDowngradePreservesLongerExistingQuarantine(t *testing.T) {
	t.Parallel()

	repo := &astraSentinelAccountRepoStub{}
	svc := &OpenAIGatewayService{
		rateLimitService: &RateLimitService{
			accountRepo: repo,
		},
	}
	account := newTestAstraOAuthAccount(712)
	existingUntil := time.Now().Add(36 * time.Hour).UTC().Truncate(time.Second)
	setAccountModelRateLimitSnapshot(account, openAIAstraSilentDowngradeModel, existingUntil, openAIAstraSilentDowngradeReason, time.Now())

	handled := svc.handleOpenAIAccountUpstreamError(
		context.Background(),
		account,
		http.StatusBadRequest,
		http.Header{},
		[]byte(testAstraSilentDowngradeBody),
		"gpt-6.3-astra",
	)
	require.True(t, handled)
	require.Empty(t, repo.calls, "must not overwrite an active longer quarantine")
	require.False(t, account.IsSchedulableForModel("gpt-6.3-astra"))
	require.True(t, account.IsSchedulableForModel("gpt-5.6-luna"))
}

func TestOpenAIAstraSilentDowngradeIgnoresAPIKeyAndPersistsFallbackOnRepoError(t *testing.T) {
	t.Parallel()

	repo := &astraSentinelAccountRepoStub{err: errors.New("db unavailable")}
	svc := &OpenAIGatewayService{
		rateLimitService: &RateLimitService{
			accountRepo: repo,
		},
	}
	apikey := &Account{
		ID:          801,
		Platform:    PlatformOpenAI,
		Type:        AccountTypeAPIKey,
		Status:      StatusActive,
		Schedulable: true,
	}
	require.False(t, svc.handleOpenAIAccountUpstreamError(
		context.Background(),
		apikey,
		http.StatusBadRequest,
		http.Header{},
		[]byte(testAstraSilentDowngradeBody),
		"gpt-6.3-astra",
	))
	require.Empty(t, repo.calls)
	require.True(t, apikey.IsSchedulableForModel("gpt-6.3-astra"))

	oauth := newTestAstraOAuthAccount(802)
	require.True(t, svc.handleOpenAIAccountUpstreamError(
		context.Background(),
		oauth,
		http.StatusBadRequest,
		http.Header{},
		[]byte(testAstraSilentDowngradeBody),
		"gpt-6.3-astra",
	))
	require.Len(t, repo.calls, 1)
	require.False(t, oauth.IsSchedulableForModel("gpt-6.3-astra"))
}

func TestLogOpenAIAstraSafetyBufferingHeader(t *testing.T) {
	t.Parallel()

	core, logs := observer.New(zapcore.InfoLevel)
	ctx := logger.IntoContext(context.Background(), zap.New(core))
	oauth := newTestAstraOAuthAccount(682)
	apikey := &Account{
		ID:       901,
		Platform: PlatformOpenAI,
		Type:     AccountTypeAPIKey,
		Status:   StatusActive,
	}

	respTrue := &http.Response{
		StatusCode: http.StatusOK,
		Header:     http.Header{"X-Codex-Safety-Buffering-Enabled": []string{"true"}},
	}
	respAbsent := &http.Response{
		StatusCode: http.StatusOK,
		Header:     http.Header{},
	}

	logOpenAIAstraSafetyBufferingHeader(ctx, oauth, "gpt-6.3-astra", respTrue)
	logOpenAIAstraSafetyBufferingHeader(ctx, oauth, "gpt-6.3-astra-2026-12-11", respAbsent)
	// Non-matching cases must not emit logs.
	logOpenAIAstraSafetyBufferingHeader(ctx, apikey, "gpt-6.3-astra", respTrue)
	logOpenAIAstraSafetyBufferingHeader(ctx, oauth, "gpt-5.6-luna", respTrue)
	logOpenAIAstraSafetyBufferingHeader(ctx, oauth, "gpt-6.3-astra", nil)

	entries := logs.FilterMessage("openai_oauth.astra_safety_buffering_header").All()
	require.Len(t, entries, 2)

	first := entries[0].ContextMap()
	require.Equal(t, int64(682), first["account_id"])
	require.Equal(t, "gpt-6.3-astra", first["model"])
	require.Equal(t, true, first["has_safety_buffering_header"])
	require.Equal(t, "true", first["safety_buffering_enabled"])
	require.Equal(t, "true", respTrue.Header.Get("x-codex-safety-buffering-enabled"))

	second := entries[1].ContextMap()
	require.Equal(t, false, second["has_safety_buffering_header"])
	require.Equal(t, "", second["safety_buffering_enabled"])
}
