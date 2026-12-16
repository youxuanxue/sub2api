package service

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

type capacityRetryAfterCall struct {
	accountID int64
	scope     string
	resetAt   time.Time
	reason    string
}

type capacityRetryAfterRepo struct {
	stubOpenAIAccountRepo
	modelCalls       []capacityRetryAfterCall
	overloadCalls    int
	tempUnschedCalls int
}

func (r *capacityRetryAfterRepo) SetModelRateLimit(_ context.Context, id int64, scope string, resetAt time.Time, reason ...string) error {
	call := capacityRetryAfterCall{accountID: id, scope: scope, resetAt: resetAt}
	if len(reason) > 0 {
		call.reason = reason[0]
	}
	r.modelCalls = append(r.modelCalls, call)
	return nil
}

func (r *capacityRetryAfterRepo) SetOverloaded(context.Context, int64, time.Time) error {
	r.overloadCalls++
	return nil
}

func (r *capacityRetryAfterRepo) SetTempUnschedulable(context.Context, int64, time.Time, string) error {
	r.tempUnschedCalls++
	return nil
}

func capacityRetryAfterService(repo *capacityRetryAfterRepo) *OpenAIGatewayService {
	return &OpenAIGatewayService{
		cfg: &config.Config{},
		rateLimitService: &RateLimitService{
			accountRepo: repo,
			cfg:         &config.Config{},
		},
	}
}

func capacityRetryAfterAccount(enabled bool) *Account {
	if !enabled {
		return capacityRetryAfterAccountWithRuleDuration(0)
	}
	return capacityRetryAfterAccountWithRuleDuration(2)
}

func capacityRetryAfterAccountWithRuleDuration(durationMinutes float64) *Account {
	credentials := map[string]any{}
	if durationMinutes > 0 {
		credentials["temp_unschedulable_enabled"] = true
		credentials["temp_unschedulable_rules"] = []any{map[string]any{
			"error_code":       float64(503),
			"keywords":         []any{"server_is_overloaded"},
			"duration_minutes": durationMinutes,
		}}
	}
	return &Account{
		ID:          71,
		Platform:    PlatformOpenAI,
		Type:        AccountTypeAPIKey,
		Status:      StatusActive,
		Schedulable: true,
		Concurrency: 1,
		Credentials: credentials,
	}
}

func capacityOverloadedPayload(retryAfter string) []byte {
	if retryAfter == "" {
		return []byte(`{"type":"response.failed","response":{"error":{"code":"server_is_overloaded","message":"Our servers are currently overloaded. Please try again later."}}}`)
	}
	return []byte(`{"type":"response.failed","response":{"error":{"code":"server_is_overloaded","message":"Our servers are currently overloaded. Please try again later.","headers":{"retry-after":"` + retryAfter + `"}}}}`)
}

func TestOpenAICapacityRetryAfter_CoolsAccountModelWithoutSleeping(t *testing.T) {
	gin.SetMode(gin.TestMode)
	repo := &capacityRetryAfterRepo{}
	svc := capacityRetryAfterService(repo)
	account := capacityRetryAfterAccount(false)
	c, _ := gin.CreateTestContext(httptest.NewRecorder())
	c.Request = httptest.NewRequest(http.MethodPost, "/v1/responses", nil)

	start := time.Now()
	err := svc.newOpenAIStreamFailoverErrorWithModel(
		c, account, false, "upstream-id", capacityOverloadedPayload("309"),
		"Our servers are currently overloaded. Please try again later.", "gpt-5.4",
	)

	require.Equal(t, http.StatusServiceUnavailable, err.StatusCode)
	require.True(t, err.RequestScopedTransient, "in-request retry stays request-scoped")
	require.False(t, err.RetryableOnSameAccount)
	require.Zero(t, err.SameAccountRetryDelay, "the request must not adopt the 309s Retry-After as its sleep")
	require.Len(t, repo.modelCalls, 1)
	call := repo.modelCalls[0]
	require.Equal(t, account.ID, call.accountID)
	require.Equal(t, "gpt-5.4", call.scope)
	require.Equal(t, openAICapacityRetryAfterModelCooldownReason, call.reason)
	require.Equal(t, 6*time.Minute, openAICapacityRetryAfterModelCooldownCap)
	require.WithinDuration(t, start.Add(309*time.Second), call.resetAt, 2*time.Second)
	require.Less(t, call.resetAt.Sub(start), openAICapacityRetryAfterModelCooldownCap)
	require.Zero(t, repo.overloadCalls)
	require.Zero(t, repo.tempUnschedCalls)
	require.True(t, account.IsSchedulable(), "the account itself stays schedulable")
	require.Nil(t, account.OverloadUntil)
	require.Nil(t, account.TempUnschedulableUntil)
	require.False(t, account.IsSchedulableForModel("gpt-5.4"))
	require.True(t, account.IsSchedulableForModel("gpt-5.1"), "a sibling model is not cooled")

	svc.accountRepo = schedulerTestOpenAIAccountRepo{accounts: []Account{*account}}
	cooled, cooledErr := svc.SelectAccountForModelWithExclusions(context.Background(), nil, "", "gpt-5.4", nil)
	require.Error(t, cooledErr)
	require.Nil(t, cooled)
	other, otherErr := svc.SelectAccountForModelWithExclusions(context.Background(), nil, "", "gpt-5.1", nil)
	require.NoError(t, otherErr)
	require.NotNil(t, other)
	require.Equal(t, account.ID, other.ID)
}

func TestOpenAICapacityRetryAfter_ClampsAboveCapAndSupportsRetryAfterMs(t *testing.T) {
	gin.SetMode(gin.TestMode)
	for _, tc := range []struct {
		name    string
		headers http.Header
		payload []byte
		want    time.Duration
	}{
		{
			name:    "envelope retry-after over 6m cap clamps to 6m",
			payload: capacityOverloadedPayload("600"),
			want:    openAICapacityRetryAfterModelCooldownCap,
		},
		{
			name:    "envelope retry-after-ms honored when retry-after absent",
			payload: []byte(`{"type":"error","error":{"code":"server_is_overloaded","message":"Our servers are currently overloaded. Please try again later.","headers":{"retry-after-ms":"344000"}}}`),
			want:    344 * time.Second,
		},
		{
			name:    "http Retry-After-Ms over cap clamps to 6m",
			headers: http.Header{"Retry-After-Ms": []string{"420000"}},
			payload: capacityOverloadedPayload(""),
			want:    openAICapacityRetryAfterModelCooldownCap,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			repo := &capacityRetryAfterRepo{}
			svc := capacityRetryAfterService(repo)
			account := capacityRetryAfterAccount(false)
			c, _ := gin.CreateTestContext(httptest.NewRecorder())
			c.Request = httptest.NewRequest(http.MethodPost, "/v1/responses", nil)

			start := time.Now()
			_ = svc.newOpenAIStreamFailoverErrorWithModel(
				c, account, false, "upstream-id", tc.payload,
				"Our servers are currently overloaded. Please try again later.", "gpt-5.4", tc.headers,
			)

			require.Len(t, repo.modelCalls, 1)
			require.WithinDuration(t, start.Add(tc.want), repo.modelCalls[0].resetAt, 2*time.Second)
		})
	}
}

func TestOpenAICapacityRetryAfter_ShortDelayIsNotPaddedToCap(t *testing.T) {
	gin.SetMode(gin.TestMode)
	repo := &capacityRetryAfterRepo{}
	svc := capacityRetryAfterService(repo)
	account := capacityRetryAfterAccount(false)
	c, _ := gin.CreateTestContext(httptest.NewRecorder())
	c.Request = httptest.NewRequest(http.MethodPost, "/v1/responses", nil)

	start := time.Now()
	_ = svc.newOpenAIStreamFailoverErrorWithModel(
		c, account, false, "upstream-id", capacityOverloadedPayload("30"),
		"Our servers are currently overloaded. Please try again later.", "gpt-5.4",
	)

	require.Len(t, repo.modelCalls, 1)
	require.WithinDuration(t, start.Add(30*time.Second), repo.modelCalls[0].resetAt, 2*time.Second)
	require.Less(t, repo.modelCalls[0].resetAt.Sub(start), openAICapacityRetryAfterModelCooldownCap)
}

func TestOpenAICapacityRetryAfter_MissingOrUnparseableKeepsCurrentBehavior(t *testing.T) {
	gin.SetMode(gin.TestMode)
	for _, tc := range []struct {
		name       string
		retryAfter string
	}{
		{name: "missing", retryAfter: ""},
		{name: "unparseable", retryAfter: "later"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			repo := &capacityRetryAfterRepo{}
			svc := capacityRetryAfterService(repo)
			account := capacityRetryAfterAccount(false)
			c, _ := gin.CreateTestContext(httptest.NewRecorder())
			c.Request = httptest.NewRequest(http.MethodPost, "/v1/responses", nil)

			err := svc.newOpenAIStreamFailoverErrorWithModel(
				c, account, false, "upstream-id", capacityOverloadedPayload(tc.retryAfter),
				"Our servers are currently overloaded. Please try again later.", "gpt-5.4",
			)

			require.Empty(t, repo.modelCalls)
			require.Zero(t, repo.overloadCalls)
			require.Zero(t, repo.tempUnschedCalls)
			require.True(t, err.RequestScopedTransient)
			require.True(t, err.RetryableOnSameAccount)
			require.True(t, account.IsSchedulableForModel("gpt-5.4"))
			require.True(t, account.IsSchedulable())
		})
	}
}

func TestOpenAICapacityRetryAfter_EnabledRuleKeepsItsOwnCooldown(t *testing.T) {
	gin.SetMode(gin.TestMode)
	for _, tc := range []struct {
		name            string
		durationMinutes float64
		want            time.Duration
	}{
		{name: "shorter_rule_not_extended", durationMinutes: 2, want: 2 * time.Minute},
		{name: "longer_rule_not_truncated", durationMinutes: 10, want: 10 * time.Minute},
	} {
		t.Run(tc.name, func(t *testing.T) {
			repo := &capacityRetryAfterRepo{}
			svc := capacityRetryAfterService(repo)
			account := capacityRetryAfterAccountWithRuleDuration(tc.durationMinutes)
			c, _ := gin.CreateTestContext(httptest.NewRecorder())
			c.Request = httptest.NewRequest(http.MethodPost, "/v1/responses", nil)

			start := time.Now()
			err := svc.newOpenAIStreamFailoverErrorWithModel(
				c, account, false, "upstream-id", capacityOverloadedPayload("309"),
				"Our servers are currently overloaded. Please try again later.", "gpt-5.4",
			)

			require.False(t, err.RetryableOnSameAccount, "the matched model rule still switches accounts immediately")
			require.True(t, err.RequestScopedTransient, "model cooldown must not trigger outer account penalties")
			require.Len(t, repo.modelCalls, 1, "retry-after must not add a second, longer cooldown")
			require.Equal(t, "gpt-5.4", repo.modelCalls[0].scope)
			require.NotEqual(t, openAICapacityRetryAfterModelCooldownReason, repo.modelCalls[0].reason)
			require.WithinDuration(t, start.Add(tc.want), repo.modelCalls[0].resetAt, 2*time.Second)
			if tc.want > openAICapacityRetryAfterModelCooldownCap {
				require.Greater(t, repo.modelCalls[0].resetAt.Sub(start), openAICapacityRetryAfterModelCooldownCap, "a longer model rule is not truncated to the capacity cap")
			}
			require.Zero(t, repo.overloadCalls)
			require.Zero(t, repo.tempUnschedCalls)
			require.True(t, account.Schedulable)
		})
	}
}

func TestOpenAICapacityRetryAfter_529DoesNotOverloadWholeAccount(t *testing.T) {
	for _, tc := range []struct {
		name       string
		retryAfter string
		want       time.Duration
	}{
		{name: "within_cap", retryAfter: "309", want: 309 * time.Second},
		{name: "over_cap", retryAfter: "600", want: openAICapacityRetryAfterModelCooldownCap},
	} {
		t.Run(tc.name, func(t *testing.T) {
			repo := &capacityRetryAfterRepo{}
			svc := capacityRetryAfterService(repo)
			account := capacityRetryAfterAccount(false)
			body := []byte(`{"error":{"message":"server overloaded","type":"server_error"}}`)
			headers := http.Header{"Retry-After": []string{tc.retryAfter}}

			start := time.Now()
			disabled := svc.handleOpenAIAccountUpstreamError(context.Background(), account, 529, headers, body, "gpt-5.4")

			require.False(t, disabled)
			require.Zero(t, repo.overloadCalls, "529 Retry-After must not bench the whole account")
			require.Zero(t, repo.tempUnschedCalls)
			require.Len(t, repo.modelCalls, 1)
			require.Equal(t, "gpt-5.4", repo.modelCalls[0].scope)
			require.WithinDuration(t, start.Add(tc.want), repo.modelCalls[0].resetAt, 2*time.Second)
			require.True(t, account.IsSchedulable())
			require.False(t, account.IsSchedulableForModel("gpt-5.4"))
			require.True(t, account.IsSchedulableForModel("gpt-5.1"))
		})
	}
}

func TestOpenAICapacityRetryAfter_MidStreamCodexBareErrorBeforeResponseFailedPreservesRetryAfter(t *testing.T) {
	gin.SetMode(gin.TestMode)
	readers := []struct {
		name string
		run  func(*OpenAIGatewayService, *gin.Context, *http.Response, *Account) error
	}{
		{
			name: "stream",
			run: func(s *OpenAIGatewayService, c *gin.Context, resp *http.Response, acc *Account) error {
				_, err := s.handleStreamingResponse(c.Request.Context(), resp, c, acc, time.Now(), "gpt-6.3-astra", "gpt-6.3-astra")
				return err
			},
		},
		{
			name: "passthrough",
			run: func(s *OpenAIGatewayService, c *gin.Context, resp *http.Response, acc *Account) error {
				_, err := s.handleStreamingResponsePassthrough(c.Request.Context(), resp, c, acc, time.Now(), "gpt-6.3-astra", "gpt-6.3-astra")
				return err
			},
		},
	}

	for _, reader := range readers {
		t.Run(reader.name+"/preserves_bare_error_retry_after_on_response_failed", func(t *testing.T) {
			repo := &capacityRetryAfterRepo{}
			svc := capacityRetryAfterService(repo)
			account := capacityRetryAfterAccount(false)
			account.Type = AccountTypeOAuth

			sse := strings.Join([]string{
				`event: response.created`,
				`data: {"type":"response.created","sequence_number":0,"response":{"id":"resp_1","status":"in_progress"}}`,
				``,
				`event: response.output_text.delta`,
				`data: {"type":"response.output_text.delta","sequence_number":1,"delta":"Hello"}`,
				``,
				`event: error`,
				`data: {"type":"error","sequence_number":2,"error":{"type":"service_unavailable_error","code":"server_is_overloaded","message":"Our servers are currently overloaded. Please try again later.","headers":{"retry-after":"348","retry-after-ms":"348000"}}}`,
				``,
				`event: response.failed`,
				`data: {"type":"response.failed","sequence_number":3,"response":{"id":"resp_1","status":"failed","error":{"code":"server_is_overloaded","message":"Our servers are currently overloaded. Please try again later."}}}`,
				``,
				``,
			}, "\n")

			rec := httptest.NewRecorder()
			c, _ := gin.CreateTestContext(rec)
			c.Request = httptest.NewRequest(http.MethodPost, "/v1/responses", nil)
			resp := &http.Response{
				StatusCode: http.StatusOK,
				Header:     http.Header{"Content-Type": {"text/event-stream"}},
				Body:       io.NopCloser(strings.NewReader(sse)),
			}

			start := time.Now()
			_ = reader.run(svc, c, resp, account)

			require.Len(t, repo.modelCalls, 1, "mid-stream bare error Retry-After must survive response.failed header stripping")
			call := repo.modelCalls[0]
			require.Equal(t, account.ID, call.accountID)
			require.Equal(t, "gpt-6.3-astra", call.scope)
			require.Equal(t, openAICapacityRetryAfterModelCooldownReason, call.reason)
			require.WithinDuration(t, start.Add(348*time.Second), call.resetAt, 2*time.Second)
			require.False(t, account.IsSchedulableForModel("gpt-6.3-astra"))
			require.True(t, account.IsSchedulableForModel("gpt-5.4"))
		})

		t.Run(reader.name+"/superseded_by_response_completed_does_not_cool", func(t *testing.T) {
			repo := &capacityRetryAfterRepo{}
			svc := capacityRetryAfterService(repo)
			account := capacityRetryAfterAccount(false)
			account.Type = AccountTypeOAuth

			sse := strings.Join([]string{
				`event: response.output_text.delta`,
				`data: {"type":"response.output_text.delta","sequence_number":1,"delta":"Hello"}`,
				``,
				`event: error`,
				`data: {"type":"error","sequence_number":2,"error":{"type":"service_unavailable_error","code":"server_is_overloaded","message":"Our servers are currently overloaded. Please try again later.","headers":{"retry-after":"348"}}}`,
				``,
				`event: response.completed`,
				`data: {"type":"response.completed","sequence_number":3,"response":{"id":"resp_1","status":"completed","usage":{"input_tokens":10,"output_tokens":5}}}`,
				``,
				``,
			}, "\n")

			rec := httptest.NewRecorder()
			c, _ := gin.CreateTestContext(rec)
			c.Request = httptest.NewRequest(http.MethodPost, "/v1/responses", nil)
			resp := &http.Response{
				StatusCode: http.StatusOK,
				Header:     http.Header{"Content-Type": {"text/event-stream"}},
				Body:       io.NopCloser(strings.NewReader(sse)),
			}

			err := reader.run(svc, c, resp, account)
			require.NoError(t, err)
			require.Empty(t, repo.modelCalls)
			require.True(t, account.IsSchedulableForModel("gpt-6.3-astra"))
		})
	}
}

func TestOpenAICapacityRetryAfter_WSHTTPBridgePreservesBareErrorRetryAfter(t *testing.T) {
	gin.SetMode(gin.TestMode)

	t.Run("mid_stream_bare_error_before_response_failed_cools_model", func(t *testing.T) {
		sse := strings.Join([]string{
			`data: {"type":"response.output_text.delta","response_id":"resp_ws_1","delta":"Hello"}`,
			``,
			`data: {"type":"error","sequence_number":2,"error":{"type":"service_unavailable_error","code":"server_is_overloaded","message":"Our servers are currently overloaded. Please try again later.","headers":{"retry-after":"later","retry-after-ms":"348000"}}}`,
			``,
			`data: {"type":"response.failed","sequence_number":3,"response":{"id":"resp_ws_1","status":"failed","error":{"code":"server_is_overloaded","message":"Our servers are currently overloaded. Please try again later."}}}`,
			``,
		}, "\n")
		respHeader := http.Header{"Content-Type": {"text/event-stream"}}
		upstream := &httpUpstreamRecorder{resp: &http.Response{
			StatusCode: http.StatusOK,
			Header:     respHeader,
			Body:       io.NopCloser(strings.NewReader(sse)),
		}}
		repo := &capacityRetryAfterRepo{}
		svc := capacityRetryAfterService(repo)
		svc.httpUpstream = upstream
		account := capacityRetryAfterAccount(false)
		account.Type = AccountTypeOAuth
		c, _ := gin.CreateTestContext(httptest.NewRecorder())
		c.Request = httptest.NewRequest(http.MethodGet, "/v1/responses", nil)
		payload := []byte(`{"type":"response.create","model":"gpt-6.3-astra","input":"hi"}`)

		start := time.Now()
		_, err := svc.proxyOpenAIWSHTTPBridgeTurn(
			context.Background(), c, account, "sk-test", payload, len(payload),
			"gpt-6.3-astra", "", "", "", "", 2, nil,
			func([]byte) error { return nil },
		)
		require.NoError(t, err)
		require.Empty(t, respHeader.Get("Retry-After"), "caller resp.Header must not be mutated")
		require.Empty(t, respHeader.Get("Retry-After-Ms"), "caller resp.Header must not be mutated")
		require.Len(t, repo.modelCalls, 1)
		call := repo.modelCalls[0]
		require.Equal(t, account.ID, call.accountID)
		require.Equal(t, "gpt-6.3-astra", call.scope)
		require.Equal(t, openAICapacityRetryAfterModelCooldownReason, call.reason)
		require.WithinDuration(t, start.Add(348*time.Second), call.resetAt, 2*time.Second)
	})

	t.Run("superseded_by_response_completed_does_not_cool", func(t *testing.T) {
		sse := strings.Join([]string{
			`data: {"type":"response.output_text.delta","response_id":"resp_ws_2","delta":"Hello"}`,
			``,
			`data: {"type":"error","sequence_number":2,"error":{"type":"service_unavailable_error","code":"server_is_overloaded","message":"Our servers are currently overloaded. Please try again later.","headers":{"retry-after":"348"}}}`,
			``,
			`data: {"type":"response.completed","sequence_number":3,"response":{"id":"resp_ws_2","status":"completed","usage":{"input_tokens":8,"output_tokens":3}}}`,
			``,
		}, "\n")
		upstream := &httpUpstreamRecorder{resp: &http.Response{
			StatusCode: http.StatusOK,
			Header:     http.Header{"Content-Type": {"text/event-stream"}},
			Body:       io.NopCloser(strings.NewReader(sse)),
		}}
		repo := &capacityRetryAfterRepo{}
		svc := capacityRetryAfterService(repo)
		svc.httpUpstream = upstream
		account := capacityRetryAfterAccount(false)
		account.Type = AccountTypeOAuth
		c, _ := gin.CreateTestContext(httptest.NewRecorder())
		c.Request = httptest.NewRequest(http.MethodGet, "/v1/responses", nil)
		payload := []byte(`{"type":"response.create","model":"gpt-6.3-astra","input":"hi"}`)

		_, err := svc.proxyOpenAIWSHTTPBridgeTurn(
			context.Background(), c, account, "sk-test", payload, len(payload),
			"gpt-6.3-astra", "", "", "", "", 2, nil,
			func([]byte) error { return nil },
		)
		require.NoError(t, err)
		require.Empty(t, repo.modelCalls)
	})
}

func TestOpenAICapacityRetryAfter_GuardsNonCapacityAndMillisBounds(t *testing.T) {
	orig := http.Header{"X-Request-Id": {"req_1"}}
	nonCapTerminal := []byte(`{"type":"response.failed","response":{"error":{"code":"rate_limit_exceeded","message":"Rate limit exceeded"}}}`)
	capBare := []byte(`{"type":"error","error":{"code":"server_is_overloaded","headers":{"retry-after":"348"}}}`)
	merged := mergeBareErrorCapacityHeaders(true, capBare, nonCapTerminal, "Rate limit exceeded", orig)
	require.Empty(t, merged.Get("Retry-After"), "capacity Retry-After must not leak onto non-capacity terminal frames")

	for _, bad := range []string{"", "0", "-5", "NaN", "Inf", "+Inf", "-Inf", "not-a-number"} {
		delay, ok := parseOpenAICapacityRetryAfterMillis(bad)
		require.False(t, ok, "expected %q to fail millis parse", bad)
		require.Zero(t, delay)
	}
	delay, ok := parseOpenAICapacityRetryAfterMillis("99999999999999999999")
	require.True(t, ok)
	require.Equal(t, openAICapacityRetryAfterModelCooldownCap, delay)
}
