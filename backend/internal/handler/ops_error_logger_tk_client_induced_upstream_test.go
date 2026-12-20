package handler

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"

	"github.com/Wei-Shaw/sub2api/internal/service"
)

// Prod P0 2026-06-05T14:21Z: a client looping models the Codex / ChatGPT-OAuth
// backend cannot serve drove upstream_error_rate to 40.32% (overall) because the
// upstream 400 invalid_request_error rejections were classified as
// error_owner=provider and counted as upstream/provider health failures.
//
// These tests pin the corrected classification: client-induced upstream 4xx are
// owned by the client (phase=request, error_owner=client) so they drop out of the
// upstream_excl filter behind upstream_error_rate, while genuine provider failures
// and account-level 4xx keep counting.
func TestClassifyOpsUpstreamClientInducedRejectionOwnedByClient(t *testing.T) {
	gin.SetMode(gin.TestMode)

	t.Run("local Anthropic tool context guard is request/client owned", func(t *testing.T) {
		rec := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(rec)
		c.Set(service.OpsUpstreamErrorsKey, []*service.OpsUpstreamErrorEvent{{
			Kind:    service.OpsUpstreamKindClientToolContextCorrupt,
			Message: "Invalid Anthropic tool continuation: tool_result must be immediately preceded by the assistant tool_use message.",
		}})

		phase, _, errorOwner, errorSource := classifyOpsErrorLog(c, "invalid_request_error", "Invalid Anthropic tool continuation", "", http.StatusBadRequest)

		require.Equal(t, "request", phase)
		require.Equal(t, "client", errorOwner)
		require.Equal(t, "client_request", errorSource)
	})

	t.Run("openai chat/completions unsupported-model 400 (structured invalid_request_error body)", func(t *testing.T) {
		rec := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(rec)
		c.Set(service.OpsUpstreamErrorsKey, []*service.OpsUpstreamErrorEvent{{
			UpstreamStatusCode:   http.StatusBadRequest,
			UpstreamResponseBody: `{"error":{"message":"The 'gpt-5.4-nano' model is not supported when using Codex with a ChatGPT account.","type":"invalid_request_error"}}`,
		}})

		errType := normalizeOpsErrorType("api_error", "")
		phase, _, errorOwner, errorSource := classifyOpsErrorLog(c, errType, "Upstream request failed", "", http.StatusBadRequest)

		require.Equal(t, "request", phase)
		require.Equal(t, "client", errorOwner, "must NOT be provider — otherwise it feeds upstream_error_rate")
		require.Equal(t, "client_request", errorSource)
	})

	t.Run("openai context window exceeded surfaced as upstream_error 502 owned by client", func(t *testing.T) {
		// Prod P0 2026-07-21: gpt-5.5 /v1/messages buffered_response_failed with
		// upstream_status=502 and the canonical context-window message. Gateway skips
		// failover; ops must classify client-owned so upstream_error_rate is not flooded.
		rec := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(rec)
		contextWindowMsg := "Your input exceeds the context window of this model. Please adjust your input and try again."
		service.SetOpsUpstreamError(c, http.StatusBadGateway, contextWindowMsg, "")

		phase, _, errorOwner, _ := classifyOpsErrorLog(c, "upstream_error", contextWindowMsg, "", http.StatusBadGateway)

		require.Equal(t, "request", phase)
		require.Equal(t, "client", errorOwner)
	})

	t.Run("openai /v1/responses unsupported-model surfaced as wrapped upstream_error (msg-only signal)", func(t *testing.T) {
		// On /v1/responses the surfaced envelope type is upstream_error and the
		// final status is 502; the only client-induced signal is the upstream
		// message. The upstream status on the context is still 400.
		rec := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(rec)
		service.SetOpsUpstreamError(c, http.StatusBadRequest,
			"The 'codex-mini-latest' model is not supported when using Codex with a ChatGPT account.", "")

		phase, _, errorOwner, _ := classifyOpsErrorLog(c, "upstream_error", "Upstream request failed", "", http.StatusBadGateway)

		require.Equal(t, "request", phase)
		require.Equal(t, "client", errorOwner)
	})

	t.Run("newapi/volcengine upstream 404 model-not-found (InvalidEndpointOrModel.NotFound) owned by client", func(t *testing.T) {
		// 2026-06-10 false P0: account 7 (volcengine) advertised an un-activated model;
		// every request 404'd on ark and — swallowed into a generic 502 — counted toward
		// upstream_error_rate. The bridge dispatch now records the real upstream 404 via
		// TkRecordBridgeUpstreamError (code prefixed into the message, since the ops
		// classifier reads only the single-field message key), so this must be client-owned.
		rec := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(rec)
		service.SetOpsUpstreamError(c, http.StatusNotFound,
			"InvalidEndpointOrModel.NotFound: The model `doubao-lite-32k-240828` does not exist or you do not have access to it.",
			"InvalidEndpointOrModel.NotFound")

		phase, _, errorOwner, _ := classifyOpsErrorLog(c, "upstream_error", "Upstream request failed", "", http.StatusBadGateway)

		require.Equal(t, "request", phase, "newapi 404 model-not-found must be client-owned, out of upstream_error_rate")
		require.Equal(t, "client", errorOwner)
	})

	t.Run("newapi/dashscope upstream 404 model_not_found (Qwen ct=17) owned by client", func(t *testing.T) {
		// Direct probe 2026-06-10: DashScope (Qwen extension-engine channel) returns the
		// OpenAI-standard 404 model_not_found envelope for a retired/unknown model. The
		// bridge records it code-prefixed; it must be client-owned so a future Qwen model
		// drift cannot re-fire the upstream_error_rate P0 (same class as the volcengine case).
		rec := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(rec)
		service.SetOpsUpstreamError(c, http.StatusNotFound,
			"model_not_found: The model `qwen3.7-max-retired` does not exist or you do not have access to it.",
			"model_not_found")

		phase, _, errorOwner, _ := classifyOpsErrorLog(c, "upstream_error", "Upstream request failed", "", http.StatusBadGateway)

		require.Equal(t, "request", phase, "dashscope 404 model_not_found must be client-owned")
		require.Equal(t, "client", errorOwner)
	})

	t.Run("newapi/deepseek upstream 400 invalid_request_error (DeepSeek ct=43) owned by client", func(t *testing.T) {
		// Direct probe 2026-06-10: DeepSeek (extension-engine channel) returns HTTP 400
		// invalid_request_error for an unknown model ("The supported API model names are
		// deepseek-v4-pro or deepseek-v4-flash, but you passed X."). It rides the existing
		// 400 invalid_request_error branch (not the 404 helper), so model drift on the
		// DeepSeek channel is likewise out of upstream_error_rate.
		rec := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(rec)
		service.SetOpsUpstreamError(c, http.StatusBadRequest,
			"invalid_request_error: The supported API model names are deepseek-v4-pro or deepseek-v4-flash, but you passed deepseek-v4-retired.",
			"invalid_request_error")

		phase, _, errorOwner, _ := classifyOpsErrorLog(c, "upstream_error", "Upstream request failed", "", http.StatusBadGateway)

		require.Equal(t, "request", phase, "deepseek 400 invalid_request_error must be client-owned")
		require.Equal(t, "client", errorOwner)
	})

	t.Run("genuine newapi upstream 503 stays provider-owned (must keep counting)", func(t *testing.T) {
		rec := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(rec)
		service.SetOpsUpstreamError(c, http.StatusServiceUnavailable, "upstream service temporarily unavailable", "")

		phase, _, errorOwner, _ := classifyOpsErrorLog(c, "upstream_error", "Upstream request failed", "", http.StatusBadGateway)

		require.Equal(t, "upstream", phase, "a real 5xx must stay provider-owned")
		require.Equal(t, "provider", errorOwner)
	})

	t.Run("upstream 413 request_too_large is always client-induced", func(t *testing.T) {
		rec := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(rec)
		service.SetOpsUpstreamError(c, http.StatusRequestEntityTooLarge, "request too large", "")

		phase, _, errorOwner, _ := classifyOpsErrorLog(c, "upstream_error", "request too large", "", http.StatusRequestEntityTooLarge)

		require.Equal(t, "request", phase)
		require.Equal(t, "client", errorOwner)
	})

	t.Run("upstream 410 model EOL is client-induced", func(t *testing.T) {
		rec := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(rec)
		eolMsg := "The model 'deepseek-ai/deepseek-v4-pro-0813' has reached its end of life on 2026-09-14T08:00:00Z and is no longer available."
		service.SetOpsUpstreamError(c, http.StatusGone, eolMsg, "bad_response_status_code")

		phase, _, errorOwner, _ := classifyOpsErrorLog(c, "api_error", eolMsg, "", http.StatusGone)

		require.Equal(t, "request", phase)
		require.Equal(t, "client", errorOwner)
	})

	t.Run("upstream 400 invalid_request_error via message substring", func(t *testing.T) {
		rec := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(rec)
		service.SetOpsUpstreamError(c, http.StatusBadRequest,
			`{"type":"error","error":{"type":"invalid_request_error","message":"messages: at least one message is required"}}`, "")

		phase, _, errorOwner, _ := classifyOpsErrorLog(c, "api_error", "invalid request", "", http.StatusBadRequest)

		require.Equal(t, "request", phase)
		require.Equal(t, "client", errorOwner)
	})

	t.Run("newapi qwen non-streaming thinking validation is client-owned", func(t *testing.T) {
		rec := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(rec)
		service.SetOpsUpstreamError(c, http.StatusBadRequest,
			"parameter.enable_thinking must be set to false for non-streaming calls", "")

		phase, _, errorOwner, _ := classifyOpsErrorLog(c, "invalid_request_error",
			"parameter.enable_thinking must be set to false for non-streaming calls", "", http.StatusBadRequest)

		require.Equal(t, "request", phase)
		require.Equal(t, "client", errorOwner)
	})

	t.Run("anthropic upstream 404 model-not-found is client-induced", func(t *testing.T) {
		rec := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(rec)
		c.Set(service.OpsUpstreamErrorsKey, []*service.OpsUpstreamErrorEvent{{
			UpstreamStatusCode:   http.StatusNotFound,
			UpstreamResponseBody: `{"type":"error","error":{"type":"not_found_error","message":"model: opus"}}`,
		}})

		phase, _, errorOwner, _ := classifyOpsErrorLog(c, "api_error", "Unsupported model: opus", "", http.StatusBadRequest)

		require.Equal(t, "request", phase)
		require.Equal(t, "client", errorOwner, "must NOT be provider — otherwise it feeds upstream_error_rate")
	})

	// TK (us7 P0 2026-06-13, upstream_error_rate=48.57% false page): the REAL
	// production shape, distinct from the case above. A client hardcoded
	// claude-fable-5; Anthropic access-gates Fable 5 and answers 404
	// not_found_error with the human message "Claude Fable 5 is not available.
	// Please use Opus 4.8". The forward path records the upstream body in Detail
	// (NOT UpstreamResponseBody) and the human message in Message. The case above
	// passed because it (wrongly) put the body in UpstreamResponseBody — a field
	// production never populates on this path — so it never exercised the leak.
	// This case pins the Detail fallback: the not_found_error envelope must be
	// recognized from Detail so the 404 stays client-owned and drops out of
	// upstream_error_rate.
	t.Run("anthropic availability-gating 404 with body only in Detail (real us7 prod shape)", func(t *testing.T) {
		rec := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(rec)
		c.Set(service.OpsUpstreamErrorMessageKey,
			"Claude Fable 5 is not available. Please use Opus 4.8. Learn more: https://www.anthropic.com/news/fable-mythos-access")
		c.Set(service.OpsUpstreamErrorsKey, []*service.OpsUpstreamErrorEvent{{
			UpstreamStatusCode: http.StatusNotFound,
			Message:            "Claude Fable 5 is not available. Please use Opus 4.8. Learn more: https://www.anthropic.com/news/fable-mythos-access",
			// Body lives in Detail, NOT UpstreamResponseBody — the gateway forward
			// path populates Detail (gateway.log_upstream_error_body, default on).
			Detail: `{"error":{"message":"Claude Fable 5 is not available. Please use Opus 4.8. Learn more: https://www.anthropic.com/news/fable-mythos-access","type":"not_found_error"},"request_id":"req_011CbzedV3jWa6rNy"}`,
		}})

		phase, _, errorOwner, _ := classifyOpsErrorLog(c, "api_error", "Unsupported model: claude-fable-5", "", http.StatusBadRequest)

		require.Equal(t, "request", phase, "availability-gating 404 must be client-owned, out of upstream_error_rate")
		require.Equal(t, "client", errorOwner, "must NOT be provider — otherwise it re-fires the us7 false P0")
	})

	// TK (prod us3 P0 2026-06-17, upstream_error_rate=97% false page): a client
	// hammered gpt-5.5-pro on /v1/responses (1604× in 5 min) against a
	// ChatGPT-OAuth (Codex) account that cannot serve that model. The ChatGPT
	// backend answered a bare 404 with an EMPTY error body, so the upstream
	// message/body captured on the context is "". The gateway still passed it
	// through to the caller as not_found_error (handleErrorResponse case 404), but
	// the empty body meant the IsAnthropicModelNotFound404 / IsOpenAICompatModelNotFound404
	// predicates saw "" and — under the old `combined=="" -> return false` — the
	// 404 defaulted to phase=upstream / error_owner=provider, flooding
	// upstream_error_rate. The client-facing not_found_error type is the
	// drift-proof signal: a 404 the gateway owned as not-found is caller-fault even
	// with no upstream body to re-confirm.
	t.Run("openai /v1/responses 404 with EMPTY upstream body but client-facing not_found_error is client-induced", func(t *testing.T) {
		rec := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(rec)
		// Production shape: only the upstream STATUS is captured; no message, no body.
		c.Set(service.OpsUpstreamErrorsKey, []*service.OpsUpstreamErrorEvent{{
			UpstreamStatusCode: http.StatusNotFound,
		}})

		phase, _, errorOwner, _ := classifyOpsErrorLog(c, "not_found_error", "Upstream rejected the request", "", http.StatusNotFound)

		require.Equal(t, "request", phase, "empty-body 404 owned as not_found_error must be client-owned, out of upstream_error_rate")
		require.Equal(t, "client", errorOwner, "must NOT be provider — otherwise it re-fires the us3 false P0")
	})

	// Guard the boundary: a 404 the gateway did NOT own as not-found (masked to a
	// generic upstream_error via ShouldHandleErrorCode=false or a passthrough rule)
	// with an empty upstream body stays provider — the empty-body default must only
	// flip on the positive not_found_error signal, preserving the existing
	// "generic 404 stays provider" contract for the masked path.
	t.Run("openai 404 masked as upstream_error with empty body stays provider", func(t *testing.T) {
		rec := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(rec)
		c.Set(service.OpsUpstreamErrorsKey, []*service.OpsUpstreamErrorEvent{{
			UpstreamStatusCode: http.StatusNotFound,
		}})

		phase, _, errorOwner, _ := classifyOpsErrorLog(c, "upstream_error", "Upstream gateway error", "", http.StatusInternalServerError)

		require.Equal(t, "upstream", phase, "a masked 404 (upstream_error) with no not-found signal stays provider-owned")
		require.Equal(t, "provider", errorOwner)
	})
}

func TestClassifyOpsGenuineUpstreamErrorsStayProvider(t *testing.T) {
	gin.SetMode(gin.TestMode)

	cases := []struct {
		name    string
		status  int
		message string
		errType string
		final   int
	}{
		{"upstream 500 internal", http.StatusInternalServerError, "internal server error", "upstream_error", http.StatusBadGateway},
		{"upstream 401 account auth", http.StatusUnauthorized, "unauthorized", "authentication_error", http.StatusUnauthorized},
		{"upstream 403 forbidden", http.StatusForbidden, "forbidden", "upstream_error", http.StatusForbidden},
		{"account-level 400 organization disabled", http.StatusBadRequest, "This organization has been disabled.", "api_error", http.StatusBadRequest},
		{"account-level 400 credit balance", http.StatusBadRequest, "Your credit balance is too low to access the API.", "api_error", http.StatusBadRequest},
		{"account-level invalid request credit balance", http.StatusBadRequest, "Your credit balance is too low to access the API.", "invalid_request_error", http.StatusBadRequest},
		// A generic 404 that is NOT a model-not-found (no "model" signal) stays provider.
		{"generic upstream 404 not model-not-found", http.StatusNotFound, "resource not found", "upstream_error", http.StatusBadGateway},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			rec := httptest.NewRecorder()
			c, _ := gin.CreateTestContext(rec)
			service.SetOpsUpstreamError(c, tc.status, tc.message, "")

			phase, _, errorOwner, _ := classifyOpsErrorLog(c, tc.errType, tc.message, "", tc.final)

			require.Equal(t, "upstream", phase, "genuine provider/account-health errors must stay upstream")
			require.Equal(t, "provider", errorOwner, "must keep counting toward upstream_error_rate")
		})
	}
}

// Routing capacity ("no available accounts") must still win over the
// client-induced branch so the existing SLA-exclusion behaviour is preserved.
func TestClassifyOpsRoutingCapacityWinsOverClientInduced(t *testing.T) {
	gin.SetMode(gin.TestMode)
	rec := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(rec)
	markOpsRoutingCapacityLimited(c)
	service.SetOpsUpstreamError(c, http.StatusBadRequest,
		"The 'gpt-4o' model is not supported when using Codex with a ChatGPT account.", "")

	phase, _, errorOwner, _ := classifyOpsErrorLog(c, "api_error",
		"No available accounts", "", http.StatusServiceUnavailable)

	require.Equal(t, "routing", phase)
	require.Equal(t, "platform", errorOwner)
}

func TestClassifyOpsBurstProtection429OwnedByClient(t *testing.T) {
	gin.SetMode(gin.TestMode)
	burstMsg := "System protection triggered by request burst. Please slow down traffic growth and increase requests gradually before retrying."

	t.Run("final 429 with burst upstream text is client-owned and outside SLA", func(t *testing.T) {
		rec := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(rec)
		service.SetOpsUpstreamError(c, http.StatusTooManyRequests, burstMsg, "")

		phase, _, errorOwner, errorSource := classifyOpsErrorLog(
			c, "api_error", burstMsg, "", http.StatusTooManyRequests)

		require.Equal(t, "request", phase)
		require.Equal(t, "client", errorOwner)
		require.Equal(t, "client_request", errorSource)
		require.False(t, service.IsOpsSLAFaultOwner(errorOwner))
	})

	t.Run("final 499 after burst upstream 429 stays client-owned", func(t *testing.T) {
		rec := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(rec)
		c.Set(service.OpsUpstreamErrorsKey, []*service.OpsUpstreamErrorEvent{{
			UpstreamStatusCode: http.StatusTooManyRequests,
			Message:            burstMsg,
		}})

		phase, _, errorOwner, _ := classifyOpsErrorLog(
			c, "api_error", burstMsg, "", statusClientClosedRequest)

		require.Equal(t, "request", phase)
		require.Equal(t, "client", errorOwner)
		require.False(t, service.IsOpsSLAFaultOwner(errorOwner))
	})
}

func TestModelRetirementOpsAttributionRequiresDiagnostic(t *testing.T) {
	for _, tc := range []struct {
		name           string
		status         int
		message, owner string
	}{
		{"model gone", 410, "The model has reached its end of life", "client"},
		{"model retired 400", 400, "The model has been retired", "client"},
		{"file gone", 410, "The file is no longer available", "provider"},
		{"bare gone", 410, "", "provider"},
		{"account disabled", 410, "The model has been retired; organization has been disabled", "provider"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c, _ := gin.CreateTestContext(httptest.NewRecorder())
			service.SetOpsUpstreamError(c, tc.status, tc.message, "bad_response_status_code")
			_, _, owner, _ := classifyOpsErrorLog(c, "api_error", tc.message, "", tc.status)
			require.Equal(t, tc.owner, owner)
		})
	}
}

func TestClassifyOpsAzureContentFilterRejection(t *testing.T) {
	gin.SetMode(gin.TestMode)

	const prodAzureMsg = "content_filter: Provider API error: The response was filtered due to the prompt triggering Azure OpenAI's content management policy. Please modify your prompt and retry. To learn more about our content filtering policies please read our documentation"

	cases := []struct {
		name     string
		status   int
		errType  string
		message  string
		detail   string
		client   bool
		severity string
	}{
		{
			name:     "prod TokenSea Azure content_filter 400",
			status:   http.StatusBadRequest,
			errType:  "upstream_error",
			message:  prodAzureMsg,
			detail:   "content_filter",
			client:   true,
			severity: "P3",
		},
		{
			name:     "structured Azure JSON content_filter with innererror",
			status:   http.StatusBadRequest,
			errType:  "upstream_error",
			message:  "The response was filtered due to the prompt triggering Azure OpenAI's content management policy.",
			detail:   `{"error":{"code":"content_filter","message":"The response was filtered due to the prompt triggering Azure OpenAI's content management policy.","innererror":{"code":"ResponsibleAIPolicyViolation"}}}`,
			client:   true,
			severity: "P3",
		},
		{
			name:     "structured Azure innererror ResponsibleAIPolicyViolation only",
			status:   http.StatusBadRequest,
			errType:  "upstream_error",
			message:  "Request blocked",
			detail:   `{"error":{"message":"Request blocked","innererror":{"code":"ResponsibleAIPolicyViolation"}}}`,
			client:   true,
			severity: "P3",
		},
		{
			name:     "responsible AI policy text without code prefix",
			status:   http.StatusBadRequest,
			errType:  "api_error",
			message:  "The prompt violated the Responsible AI policy and was rejected.",
			client:   true,
			severity: "P3",
		},
		{
			name:     "non-JSON detail content_filter with filtered message",
			status:   http.StatusBadRequest,
			errType:  "upstream_error",
			message:  "Provider API error: prompt blocked",
			detail:   "content_filter",
			client:   true,
			severity: "P3",
		},
		{
			name:     "content filter backend service outage stays provider",
			status:   http.StatusBadRequest,
			errType:  "upstream_error",
			message:  "content_filter: content filter service unavailable, please retry",
			detail:   "content_filter",
			client:   false,
			severity: "P2",
		},
		{
			name:     "account health credit balance wins over content_filter",
			status:   http.StatusBadRequest,
			errType:  "upstream_error",
			message:  "content_filter: credit balance is too low",
			detail:   "content_filter",
			client:   false,
			severity: "P2",
		},
		{
			name:     "genuine upstream 400 bridge error stays provider",
			status:   http.StatusBadRequest,
			errType:  "api_error",
			message:  "bad_response_status_code: Either 'text' or 'image' must be provided",
			detail:   "bad_response_status_code",
			client:   false,
			severity: "P2",
		},
		{
			name:     "upstream 503 with content_filter wording stays provider P1",
			status:   http.StatusServiceUnavailable,
			errType:  "upstream_error",
			message:  prodAzureMsg,
			detail:   "content_filter",
			client:   false,
			severity: "P1",
		},
		{
			name:     "echoed prompt in JSON input field must not match",
			status:   http.StatusBadRequest,
			errType:  "upstream_error",
			message:  "upstream gateway rejected payload",
			detail:   `{"error":{"message":"upstream gateway rejected payload"},"input":"content_filter: Azure OpenAI's content management policy"}`,
			client:   false,
			severity: "P2",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			c, _ := gin.CreateTestContext(httptest.NewRecorder())
			service.SetOpsUpstreamError(c, tc.status, tc.message, tc.detail)
			c.Set(service.OpsUpstreamErrorsKey, []*service.OpsUpstreamErrorEvent{{
				UpstreamStatusCode: tc.status,
				Message:            tc.message,
				Detail:             tc.detail,
			}})

			phase, _, owner, source := classifyOpsErrorLog(c, tc.errType, tc.message, "", tc.status)
			severity := classifyOpsErrorSeverity(tc.errType, tc.status, owner)

			if tc.client {
				require.Equal(t, "request", phase)
				require.Equal(t, "client", owner)
				require.Equal(t, "client_request", source)
			} else {
				require.Equal(t, "upstream", phase)
				require.Equal(t, "provider", owner)
			}
			require.Equal(t, tc.severity, severity)
		})
	}
}
