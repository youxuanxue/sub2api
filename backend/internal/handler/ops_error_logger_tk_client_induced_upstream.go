package handler

import (
	"net/http"
	"strings"

	"github.com/gin-gonic/gin"
	"github.com/tidwall/gjson"

	"github.com/Wei-Shaw/sub2api/internal/service"
)

// tkUpstreamClientInducedRejection reports whether the upstream error captured on
// the request context is a CLIENT-induced request rejection — the caller asked
// for something the upstream refuses on request-validation grounds (bad model,
// malformed params, oversized body) — rather than an upstream/account-health
// failure.
//
// Why this exists (prod P0 2026-06-05T14:21Z, upstream_error_rate=40.32% overall):
// Codex / ChatGPT-OAuth OpenAI accounts answer HTTP 400 invalid_request_error
// ("The 'gpt-4o' model is not supported when using Codex with a ChatGPT account.")
// whenever a client requests a model that account *type* cannot serve. Those are
// caller-fault request rejections, not provider outages — yet classifyOpsErrorLog
// blindly relabels every error carrying an upstream status code as phase=upstream
// / error_owner=provider, so a single client looping unsupported models floods
// upstream_error_rate (the provider-health P0 capacity alert) and pages on-call.
// The structured columns cannot disambiguate after the fact (provider_error_type
// is NULL and error_type is the api_error wrapper), so the fix has to live at the
// classification (write) layer where the upstream status + message are still on
// the context.
//
// This deliberately mirrors the amplifier-side boundary in
// ratelimit_service_tk_client_induced_400.go (#602 / upstream Wei-Shaw/sub2api#2608):
// invalid_request_error + request_too_large (and the 413 status) are client-induced;
// the account-level 4xx signals (organization disabled / credit balance exhausted /
// identity verification required) are NOT — they stay provider-owned because they
// genuinely report account health and SHOULD keep counting toward upstream_error_rate.
func tkUpstreamClientInducedRejection(c *gin.Context, clientErrType string) bool {
	if tkOpsHasUpstreamEventKind(c, service.OpsUpstreamKindClientToolContextCorrupt) {
		return true
	}
	// Prod P0 2026-07-21 (upstream_error_rate=25%): user 6 hammered gpt-5.5 on
	// /v1/messages with prompts over the model window. OpenAI answers with
	// upstream_error + "Your input exceeds the context window…"; the gateway maps
	// that to final 502 and skips failover (isOpenAIContextWindowError), but
	// classifyOpsErrorLog still owned it to provider because tkUpstreamClientInducedRejection
	// only treated 400/422/404/413 as caller-fault. Reuse the SAME predicate as
	// the gateway so context-window rejections drop out of upstream_error_rate.
	if body, msg := tkOpsUpstreamErrorText(c); service.IsOpenAIContextWindowError(msg, []byte(body)) {
		return true
	}
	status := tkOpsUpstreamStatusCode(c)
	// 413 request_too_large is always caller-fault: the body cleared TokenKey's
	// local body-limit middleware (handler.request_body_limit) but exceeded the
	// upstream's own cap, so reaching the account at all is a caller mistake.
	if status == 413 {
		return true
	}
	// 410 Gone / model end-of-life: upstream reports the model has reached its end of
	// life and is no longer available. When failover is exhausted, requesting a retired
	// model is caller-fault.
	if body, msg := tkOpsUpstreamErrorText(c); service.IsUpstreamModelRetiredError(status, []byte(body), msg) {
		combined := strings.ToLower(strings.TrimSpace(msg + "\n" + body))
		return !tkOpsIsAccountLevel4xx(combined)
	}
	if status == 404 {
		body, msg := tkOpsUpstreamErrorText(c)
		combined := strings.ToLower(strings.TrimSpace(msg + "\n" + body))
		// Account-health 4xx phrases (org disabled / credit balance / identity)
		// keep provider ownership even when wrapped in a 404 envelope.
		if tkOpsIsAccountLevel4xx(combined) {
			return false
		}
		// Positive client-facing signal: the gateway already translated this
		// upstream 404 into a not_found_error for the caller (openai
		// service.handleErrorResponse case 404). A 404 is structurally
		// model/endpoint-not-found — the caller asked for something that does not
		// exist — so own it to the client even when the upstream returned NO error
		// body for the predicates below to re-confirm. (The anthropic
		// Unsupported-model path emits invalid_request_error, NOT not_found_error,
		// and is already owned via the IsAnthropicModelNotFound404 body predicate
		// below — it does not use this branch; this branch is the openai
		// /v1/responses empty-body case where that predicate sees "".)
		// Prod us3 2026-06-17 (upstream_error_rate=97% false P0): a
		// client hammered gpt-5.5-pro on /v1/responses against a ChatGPT-OAuth
		// (Codex) account that cannot serve it; the ChatGPT backend answered a bare
		// 404 with an empty body, so combined=="" and — under the old
		// `combined=="" -> return false` — every one of the 1604 requests defaulted
		// to phase=upstream / error_owner=provider. The client-facing type is the
		// drift-proof signal here: a masked 404 (ShouldHandleErrorCode=false ->
		// "upstream_error", or a passthrough rule) is NOT not_found_error and stays
		// provider, preserving the "generic 404 stays provider" contract.
		if clientErrType == "not_found_error" {
			return true
		}
		if combined == "" {
			return false
		}
		// Reuse the SAME predicates the gateway uses so this metric classification
		// can never drift from the client-facing decision: anthropic 404 (B-2,
		// service.handleErrorResponse "Unsupported model"); newapi/openai-compat 404
		// model-not-found (VolcEngine InvalidEndpointOrModel.NotFound — an
		// un-activated / retired model on a fifth-platform channel; 2026-06-10 false
		// P0). The newapi upstream status now reaches here via the bridge's
		// service.TkRecordBridgeUpstreamError (text/embedding/image/responses relays).
		return service.IsAnthropicModelNotFound404([]byte(body), msg) ||
			service.IsOpenAICompatModelNotFound404([]byte(body), msg)
	}
	// Only request-validation 4xx are caller-fault. 401 (and non-TK 403) and any
	// 5xx stay provider-owned (account auth / availability / genuine upstream
	// failure); 404 model-not-found is handled as caller-fault just above.
	//
	// Upstream 429 "System protection triggered by request burst" is also
	// caller-fault: the client ramped QPS too fast. Final 499 already lands as
	// phase=request/client via statusClientClosedRequest; this branch covers the
	// case where the gateway surfaces the same burst rejection as a final 429
	// so it still drops out of SLA / upstream_error_rate.
	if status == http.StatusTooManyRequests {
		body, msg := tkOpsUpstreamErrorText(c)
		combined := strings.ToLower(strings.TrimSpace(msg + "\n" + body))
		return strings.Contains(combined, "system protection triggered by request burst")
	}
	if status != 400 && status != 422 {
		return false
	}
	body, msg := tkOpsUpstreamErrorText(c)
	combined := strings.ToLower(strings.TrimSpace(msg + "\n" + body))
	if combined == "" {
		return false
	}
	if tkOpsIsAccountLevel4xx(combined) {
		return false
	}
	if tkOpsDashScopeRequestRejection(body, msg) {
		return true
	}
	if tkOpsAzureContentFilterRejection(body, msg) {
		return true
	}
	if strings.EqualFold(strings.TrimSpace(clientErrType), "invalid_request_error") {
		return true
	}
	// Structured signal first: the upstream error envelope type.
	if et := strings.ToLower(strings.TrimSpace(gjson.Get(body, "error.type").String())); et == "invalid_request_error" || et == "request_too_large" {
		return true
	}
	// Substring fallback for shapes where the structured type is wrapped or lost
	// (e.g. OpenAI /v1/responses surfaces an "upstream_error" envelope while the
	// real invalid_request_error message survives only in the upstream message).
	return strings.Contains(combined, "invalid_request_error") ||
		strings.Contains(combined, "request_too_large") ||
		strings.Contains(combined, "request too large") ||
		strings.Contains(combined, "is not supported when using")
}

// DashScope's bridge preserves provider codes in the message while exposing an
// api_error wrapper. Match explicit request rejection reasons, not the generic
// InvalidParameter code, which can also describe an adapter/provider fault.
func tkOpsDashScopeRequestRejection(body, message string) bool {
	message = strings.ToLower(strings.TrimSpace(message))
	code, typ := "", ""
	if gjson.Valid(body) {
		code = strings.ToLower(strings.TrimSpace(gjson.Get(body, "error.code").String()))
		typ = strings.ToLower(strings.TrimSpace(gjson.Get(body, "error.type").String()))
		message += "\n" + code + ": " + strings.ToLower(gjson.Get(body, "error.message").String())
	}
	if strings.Contains(message, "invalidparameter:") &&
		strings.Contains(message, "batch size is invalid, it should not be larger than") {
		return true
	}
	// Content-policy: data_inspection_failed is caller-fault by default.
	// Prefer structured error.code/type so Input/Output/(text) data and future
	// wording variants do not re-open P0 false pages. Message "code:" prefix is
	// a fallback when the bridge only preserved text. Carve out inspection
	// *service* failures — those are provider health, not caller content.
	isInspection := code == "data_inspection_failed" ||
		typ == "data_inspection_failed" ||
		strings.Contains(message, "data_inspection_failed:")
	if !isInspection {
		return false
	}
	return !tkOpsDashScopeInspectionServiceFailure(message)
}

func tkOpsDashScopeInspectionServiceFailure(lower string) bool {
	return strings.Contains(lower, "inspection service unavailable") ||
		strings.Contains(lower, "inspection service timeout") ||
		strings.Contains(lower, "inspection timed out")
}

// tkOpsAzureContentFilterRejection matches Azure OpenAI 400/422 content-policy
// rejections (including TokenSea/newapi bridge wrappers whose upstream message
// starts with "content_filter: Provider API error: The response was filtered
// due to the prompt triggering Azure OpenAI's content management policy...").
// Only structured error.* fields (when body is JSON) and the upstream message /
// non-JSON detail code are inspected so echoed prompt text cannot false-match.
// Content-filter backend service outages stay provider-owned.
func tkOpsAzureContentFilterRejection(body, message string) bool {
	msgLower := strings.ToLower(strings.TrimSpace(message))
	code, typ, innerCode, errMsg := "", "", "", ""
	bodyTrimmed := strings.TrimSpace(body)
	isJSONBody := bodyTrimmed != "" && gjson.Valid(bodyTrimmed)
	if isJSONBody {
		code = strings.ToLower(strings.TrimSpace(gjson.Get(bodyTrimmed, "error.code").String()))
		typ = strings.ToLower(strings.TrimSpace(gjson.Get(bodyTrimmed, "error.type").String()))
		innerCode = strings.ToLower(strings.TrimSpace(gjson.Get(bodyTrimmed, "error.innererror.code").String()))
		errMsg = strings.ToLower(strings.TrimSpace(gjson.Get(bodyTrimmed, "error.message").String()))
	}

	combinedErrText := msgLower
	if errMsg != "" {
		combinedErrText += "\n" + errMsg
	}
	if !isJSONBody && bodyTrimmed != "" {
		combinedErrText += "\n" + strings.ToLower(bodyTrimmed)
	}
	if tkOpsAzureContentFilterServiceFailure(combinedErrText) {
		return false
	}

	if code == "content_filter" || typ == "content_filter" || typ == "content_filter_error" ||
		innerCode == "responsibleaipolicyviolation" {
		return true
	}
	if tkOpsAzureContentFilterText(errMsg) {
		return true
	}
	if tkOpsAzureContentFilterText(msgLower) {
		return true
	}
	if !isJSONBody && strings.EqualFold(bodyTrimmed, "content_filter") {
		return true
	}
	return false
}

func tkOpsAzureContentFilterText(lower string) bool {
	if lower == "" {
		return false
	}
	if strings.Contains(lower, "content_filter:") ||
		strings.Contains(lower, "azure openai's content management policy") ||
		strings.Contains(lower, "responsible ai policy") ||
		strings.Contains(lower, "responsibleaipolicyviolation") {
		return true
	}
	return strings.Contains(lower, "content management policy") &&
		(strings.Contains(lower, "filtered") || strings.Contains(lower, "prompt") || strings.Contains(lower, "azure"))
}

func tkOpsAzureContentFilterServiceFailure(lower string) bool {
	return strings.Contains(lower, "content filter service unavailable") ||
		strings.Contains(lower, "content filter service timeout") ||
		strings.Contains(lower, "content filtering service unavailable") ||
		strings.Contains(lower, "content management service unavailable") ||
		strings.Contains(lower, "content filter timed out") ||
		strings.Contains(lower, "filter service timed out")
}

func tkOpsHasUpstreamEventKind(c *gin.Context, kind string) bool {
	if c == nil || strings.TrimSpace(kind) == "" {
		return false
	}
	if v, ok := c.Get(service.OpsUpstreamErrorsKey); ok {
		if events, ok := v.([]*service.OpsUpstreamErrorEvent); ok {
			for _, ev := range events {
				if ev != nil && strings.TrimSpace(ev.Kind) == kind {
					return true
				}
			}
		}
	}
	return false
}

// tkOpsIsAccountLevel4xx matches the upstream 4xx phrases that report account
// health rather than a caller mistake. These keep error_owner=provider so they
// still drive upstream_error_rate / the capacity alert.
func tkOpsIsAccountLevel4xx(lower string) bool {
	return strings.Contains(lower, "organization has been disabled") ||
		strings.Contains(lower, "organization disabled") ||
		strings.Contains(lower, "credit balance") ||
		strings.Contains(lower, "identity verification") ||
		strings.Contains(lower, "verify your identity")
}

// tkOpsUpstreamStatusCode returns the upstream HTTP status captured on the
// context (single-field key first, then the most recent upstream error event),
// or 0 when none is present.
func tkOpsUpstreamStatusCode(c *gin.Context) int {
	if c == nil {
		return 0
	}
	if v, ok := c.Get(service.OpsUpstreamStatusCodeKey); ok {
		switch t := v.(type) {
		case int:
			if t > 0 {
				return t
			}
		case int64:
			if t > 0 {
				return int(t)
			}
		}
	}
	if v, ok := c.Get(service.OpsUpstreamErrorsKey); ok {
		if events, ok := v.([]*service.OpsUpstreamErrorEvent); ok {
			for i := len(events) - 1; i >= 0; i-- {
				if events[i] != nil && events[i].UpstreamStatusCode > 0 {
					return events[i].UpstreamStatusCode
				}
			}
		}
	}
	return 0
}

// tkOpsUpstreamErrorText gathers the upstream error body and message captured on
// the context. The single-field message key is preferred for msg; the most recent
// upstream error event supplies the response body (and a message fallback).
func tkOpsUpstreamErrorText(c *gin.Context) (body string, msg string) {
	if c == nil {
		return "", ""
	}
	if v, ok := c.Get(service.OpsUpstreamErrorMessageKey); ok {
		if s, ok := v.(string); ok {
			msg = s
		}
	}
	if v, ok := c.Get(service.OpsUpstreamErrorsKey); ok {
		if events, ok := v.([]*service.OpsUpstreamErrorEvent); ok {
			for i := len(events) - 1; i >= 0; i-- {
				if events[i] == nil {
					continue
				}
				if body == "" && strings.TrimSpace(events[i].UpstreamResponseBody) != "" {
					body = events[i].UpstreamResponseBody
				}
				// TK (us7 P0 2026-06-13, upstream_error_rate=48.57% false page): the
				// Anthropic forward path (gateway_service.handleErrorResponse /
				// handleRetryExhaustedError) records the upstream error body in
				// Detail, NOT UpstreamResponseBody. Anthropic's availability-gating
				// 404 ("Claude Fable 5 is not available. Please use Opus 4.8",
				// envelope error.type=not_found_error) therefore reached this
				// classifier with only the human Message — no error.type signal — so
				// IsAnthropicModelNotFound404 returned false, the 404 was owned to the
				// provider, and it counted toward upstream_error_rate. The gateway
				// RESPONSE path matched fine because it holds the full body locally;
				// this is the metric-layer half of the same predicate, and it must
				// read the same body to "never drift". Detail carries the identical
				// truncated body (gateway.log_upstream_error_body, default on), so
				// fall back to it when the dedicated field was not populated.
				if body == "" && strings.TrimSpace(events[i].Detail) != "" {
					body = events[i].Detail
				}
				if msg == "" && strings.TrimSpace(events[i].Message) != "" {
					msg = events[i].Message
				}
				if body != "" && msg != "" {
					break
				}
			}
		}
	}
	return body, msg
}
