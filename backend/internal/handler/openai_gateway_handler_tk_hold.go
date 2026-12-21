package handler

import (
	"bytes"
	"context"
	"strconv"
	"strings"

	middleware2 "github.com/Wei-Shaw/sub2api/internal/server/middleware"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
	"github.com/tidwall/gjson"
)

// TK: pre-flight balance HOLD injection for OpenAI-compatible routes.
//
// Reserves a pre-flight amount on the user balance BEFORE forwarding so
// concurrent requests cannot freely overdraw it (the post-hoc deduct has no
// floor — see service/usage_billing_hold_tk.go). Balance users only:
// subscription requests have no balance to overdraw and are skipped.
//
// Hold lifecycle (the release-before-settle rule): the reservation must outlive
// the handler whenever a usage-record task was submitted, because the actual
// balance deduction runs in that async task — refunding at handler return would
// re-expose the funds to concurrent admission until the bill lands. So the
// handler defers ReleaseUnlessSettling() and, at each usage-task submit site,
// synchronously calls HandOffToSettlement(); settlement then consumes the hold
// in the same transaction as the deduction (usage_billing_repo_tk_hold.go).
// Crash after hand-off is repaid by the hold reconciler.
//
// tkInsufficientBalanceForHoldMsg is the client-facing reason when the balance
// cannot cover the reservation (rejected 403, matching billingErrorDetails'
// insufficient-balance mapping).
const tkInsufficientBalanceForHoldMsg = "Insufficient account balance to reserve this request"

const tkHoldLifecycleKey = "tk_balance_hold_lifecycle"

// tkHoldDefaultOutputReserveTokens is the UX-friendly output-token reserve used
// when a request omits max_tokens / max_completion_tokens / max_output_tokens.
// Explicit client ceilings are still honored as hard reserve inputs; only the
// omitted-ceiling path uses this lower estimate so a short-lived auth/balance
// cache snapshot does not reject hundreds of ordinary requests.
const tkHoldDefaultOutputReserveTokens = 256

// tkHoldPerImageTokenEstimate is the conservative per-image token estimate used
// in place of an inline Base64 image's raw encoded byte length when sizing the
// pre-flight balance hold. The forwarded request body is never modified.
const tkHoldPerImageTokenEstimate = 4096

// tkHoldMinBase64ImageBytes avoids discounting short prose mentions such as
// "data:image/png;base64,abc" that are not real inline image payloads.
const tkHoldMinBase64ImageBytes = 256

// tkEstimatePromptTokensForHold returns a read-only upper-bound estimate of
// prompt tokens for pre-flight balance reservation without mutating body.
//
// Plain JSON/text bytes stay at 1 byte = 1 token. Verified inline Base64 image
// payloads (data:image/<subtype>;base64,... URIs and Anthropic structured
// {"type":"base64","media_type":"image/...","data":"..."} blocks) contribute at
// most tkHoldPerImageTokenEstimate tokens each instead of their raw byte count.
// Non-image payloads (e.g. application/pdf) are left untouched.
func tkEstimatePromptTokensForHold(body []byte) int {
	if len(body) == 0 {
		return 0
	}
	if !bytes.Contains(body, []byte("base64")) {
		return len(body)
	}
	root := gjson.ParseBytes(body)
	if !root.IsObject() && !root.IsArray() {
		return len(body)
	}
	savings := tkBase64ImageHoldSavings(root)
	if savings <= 0 {
		return len(body)
	}
	est := len(body) - savings
	if est < 0 {
		return 0
	}
	if est > len(body) {
		return len(body)
	}
	return est
}

func tkBase64ImageHoldSavings(v gjson.Result) int {
	switch v.Type {
	case gjson.String:
		if n := tkBase64ImageDataURIPayloadLen(v.Raw); n > tkHoldPerImageTokenEstimate {
			return n - tkHoldPerImageTokenEstimate
		}
		return 0
	case gjson.JSON:
		if v.IsArray() {
			savings := 0
			v.ForEach(func(_, item gjson.Result) bool {
				savings += tkBase64ImageHoldSavings(item)
				return true
			})
			return savings
		}
		if !v.IsObject() {
			return 0
		}
		var (
			isBase64Type bool
			isImageMedia bool
			hasDataField bool
			dataRaw      string
			otherSavings int
		)
		v.ForEach(func(key, val gjson.Result) bool {
			switch key.Str {
			case "type":
				if val.Type == gjson.String && strings.EqualFold(val.Str, "base64") {
					isBase64Type = true
				}
			case "media_type":
				if val.Type == gjson.String && len(val.Str) >= 6 && strings.EqualFold(val.Str[:6], "image/") {
					isImageMedia = true
				}
			case "data":
				if val.Type == gjson.String {
					hasDataField = true
					dataRaw = val.Raw
					return true
				}
				otherSavings += tkBase64ImageHoldSavings(val)
			default:
				otherSavings += tkBase64ImageHoldSavings(val)
			}
			return true
		})
		if hasDataField {
			if isBase64Type && isImageMedia {
				if n := tkBase64ImageRawDataLen(dataRaw); n > tkHoldPerImageTokenEstimate {
					otherSavings += n - tkHoldPerImageTokenEstimate
				}
			} else if n := tkBase64ImageDataURIPayloadLen(dataRaw); n > tkHoldPerImageTokenEstimate {
				otherSavings += n - tkHoldPerImageTokenEstimate
			}
		}
		return otherSavings
	default:
		return 0
	}
}

func tkBase64ImageDataURIPayloadLen(raw string) int {
	if len(raw) < 2 || raw[0] != '"' || raw[len(raw)-1] != '"' {
		return 0
	}
	s := raw[1 : len(raw)-1]
	const prefix = "data:image"
	if len(s) <= len(prefix)+10 || !strings.EqualFold(s[:len(prefix)], prefix) {
		return 0
	}
	rest := s[len(prefix):]
	switch {
	case strings.HasPrefix(rest, "/"):
		rest = rest[1:]
	case strings.HasPrefix(rest, `\/`):
		rest = rest[2:]
	default:
		return 0
	}
	semi := strings.IndexByte(rest, ';')
	if semi <= 0 {
		return 0
	}
	subtype := rest[:semi]
	for i := 0; i < len(subtype); i++ {
		c := subtype[i]
		if (c < 'a' || c > 'z') && (c < 'A' || c > 'Z') && (c < '0' || c > '9') && c != '.' && c != '+' && c != '-' {
			return 0
		}
	}
	afterSemi := rest[semi:]
	const base64Marker = ";base64,"
	if len(afterSemi) <= len(base64Marker) || !strings.EqualFold(afterSemi[:len(base64Marker)], base64Marker) {
		return 0
	}
	payload := afterSemi[len(base64Marker):]
	if !tkIsBase64ImagePayload(payload) {
		return 0
	}
	return len(payload)
}

func tkBase64ImageRawDataLen(raw string) int {
	if n := tkBase64ImageDataURIPayloadLen(raw); n > 0 {
		return n
	}
	if len(raw) < 2 || raw[0] != '"' || raw[len(raw)-1] != '"' {
		return 0
	}
	payload := raw[1 : len(raw)-1]
	if !tkIsBase64ImagePayload(payload) {
		return 0
	}
	return len(payload)
}

func tkIsBase64ImagePayload(payload string) bool {
	if len(payload) < tkHoldMinBase64ImageBytes {
		return false
	}
	for i := 0; i < len(payload); i++ {
		c := payload[i]
		switch {
		case (c >= 'A' && c <= 'Z') || (c >= 'a' && c <= 'z') || (c >= '0' && c <= '9'):
		case c == '+', c == '/', c == '=', c == '_', c == '-':
		case c == ' ', c == '\t', c == '\r', c == '\n':
		case c == '\\' && i+1 < len(payload) && payload[i+1] == '/':
			i++
		default:
			return false
		}
	}
	return true
}

// tkParseMaxOutputTokens extracts the output-token ceiling from the request,
// falling back to a low default reserve when the client omits it. Field names
// per surface: max_tokens (chat, anthropic messages), max_completion_tokens
// (chat), max_output_tokens (responses) — max() of whatever is present.
func tkParseMaxOutputTokens(body []byte) int {
	m := int(gjson.GetBytes(body, "max_tokens").Int())
	if mc := int(gjson.GetBytes(body, "max_completion_tokens").Int()); mc > m {
		m = mc
	}
	if mo := int(gjson.GetBytes(body, "max_output_tokens").Int()); mo > m {
		m = mo
	}
	if m <= 0 {
		m = tkHoldDefaultOutputReserveTokens
	}
	return m
}

// tkHoldHandle owns one reservation's release. Nil-safe: a nil handle (request
// not gated) makes every method a no-op, so call sites need no nil checks. Not
// goroutine-safe — HandOffToSettlement must be called from the handler
// goroutine BEFORE the deferred ReleaseUnlessSettling can run (i.e. before the
// handler returns), which every submit site satisfies by construction.
type tkHoldHandle struct {
	h         *OpenAIGatewayHandler
	ctx       context.Context
	requestID string
	settling  bool
}

// ReleaseUnlessSettling refunds the hold at handler return — the error-path
// cleanup. Once handed off to settlement it is a no-op: the settlement
// transaction (or, after a crash, the reconciler) owns the refund.
func (hh *tkHoldHandle) ReleaseUnlessSettling() {
	if hh == nil || hh.settling || hh.requestID == "" {
		return
	}
	hh.h.gatewayService.TkReleaseHold(hh.ctx, hh.requestID)
	hh.requestID = ""
	service.SetCandidateBalanceReserved(hh.ctx, false)
}

// HandOffToSettlement transfers refund ownership to the usage-record task and
// returns the hold key to stamp into OpenAIRecordUsageInput.TkHoldRequestID.
// MUST be called synchronously at the submit site (not inside the async task
// closure), or the deferred release races the hand-off.
func (hh *tkHoldHandle) HandOffToSettlement() string {
	if hh == nil {
		return ""
	}
	hh.settling = true
	service.SetCandidateBalanceReserved(hh.ctx, false)
	return hh.requestID
}

// tkReleaseHoldOnDroppedTask returns the drop compensation for a hold already
// handed off to settlement: when the usage-record task is dropped on pool
// overflow the bill never runs, so nothing will consume the hold and it would
// pin the user's balance until the reconciler TTL. Pass the result as the
// submit site's onDropped hook. Nil-safe and no-op for an empty hold key.
func (h *OpenAIGatewayHandler) tkReleaseHoldOnDroppedTask(ctx context.Context, holdRequestID string) func() {
	if h == nil || h.gatewayService == nil || holdRequestID == "" {
		return nil
	}
	return func() {
		h.gatewayService.TkReleaseHoldIfUnconsumed(ctx, holdRequestID)
	}
}

// tkApplyHold is the shared reserve-or-skip shell: skips subscription requests
// (no balance to overdraw), resolves the usage-billing request id (plus an
// optional suffix for sub-request holds, e.g. WS turns), runs the
// route-specific reserve, and wraps the handle. Returns:
//   - hold != nil → lifecycle handle; caller MUST defer hold.ReleaseUnlessSettling().
//     Candidate subscription paths retain a dormant handle for balance fallback.
//   - reject == true → balance insufficient; caller returns its 403 and stops.
//   - both zero → no lifecycle handle is required.
func (h *OpenAIGatewayHandler) tkApplyHold(c *gin.Context, apiKey *service.APIKey, requestIDSuffix string, reserve func(requestID string) (held bool, reject bool)) (hold *tkHoldHandle, reject bool) {
	if h == nil || h.gatewayService == nil || apiKey == nil || apiKey.User == nil {
		return nil, false
	}
	requestID := service.TkResolveUsageBillingRequestID(c.Request.Context())
	if requestID == "" {
		return nil, false
	}
	requestID += requestIDSuffix
	if service.CandidateRequestFromContext(c.Request.Context()) != nil {
		// Keep a dormant handle for an initial subscription path: reselection
		// can switch to balance before the request reaches its upstream.
		handle := &tkHoldHandle{h: h, ctx: c.Request.Context()}
		refresh := func() error {
			return handle.rebind(requestID, service.CandidateSubscription(c.Request.Context(), nil) != nil, reserve)
		}
		if err := refresh(); err != nil {
			return nil, true
		}
		service.SetCandidateBillingHook(c.Request.Context(), refresh)
		c.Set(tkHoldLifecycleKey, true)
		return handle, false
	}
	if subscription, _ := middleware2.GetSubscriptionFromContext(c); subscription != nil {
		return nil, false
	}
	held, rej := reserve(requestID)
	if rej {
		return nil, true
	}
	if held {
		c.Set(tkHoldLifecycleKey, true)
		return &tkHoldHandle{h: h, ctx: c.Request.Context(), requestID: requestID}, false
	}
	return nil, false
}

func (hh *tkHoldHandle) rebind(requestID string, subscription bool, reserve func(string) (bool, bool)) error {
	if hh.settling {
		return service.ErrUsageBillingRequestConflict
	}
	if hh.requestID != "" {
		if err := hh.h.gatewayService.TkReleaseHoldChecked(hh.ctx, hh.requestID); err != nil {
			return service.ErrBillingServiceUnavailable.WithCause(err)
		}
		hh.requestID = ""
	}
	service.SetCandidateBalanceReserved(hh.ctx, false)
	if subscription {
		return nil
	}
	held, rejected := reserve(requestID)
	if rejected {
		return service.ErrInsufficientBalance
	}
	if held {
		hh.requestID = requestID
		service.SetCandidateBalanceReserved(hh.ctx, true)
	}
	return nil
}

// tkApplyBalanceHold reserves a pre-flight token hold for the output-bearing
// token routes (chat / responses / messages).
//
// promptTokens upper bound = len(body): a BPE token spans ≥ 1 body byte, so the
// byte count is a safe (loose) upper bound on input tokens without a tokenizer.
func (h *OpenAIGatewayHandler) tkApplyBalanceHold(c *gin.Context, apiKey *service.APIKey, reqModel string, body []byte) (hold *tkHoldHandle, reject bool) {
	return h.tkApplyTokenHold(c, apiKey, reqModel, body, tkParseMaxOutputTokens(body), "")
}

// tkApplyBalanceHoldNoOutput is tkApplyBalanceHold for routes that produce no
// output tokens (embeddings): the output side of the estimate is zero instead
// of the default reserve, so an embeddings call is not blocked by a hold three
// orders of magnitude above its real cost.
func (h *OpenAIGatewayHandler) tkApplyBalanceHoldNoOutput(c *gin.Context, apiKey *service.APIKey, reqModel string, body []byte) (hold *tkHoldHandle, reject bool) {
	return h.tkApplyTokenHold(c, apiKey, reqModel, body, 0, "")
}

// tkApplyWSTurnHold reserves a per-turn token hold on the Responses WebSocket
// ingress. Each turn is billed separately (per-turn RecordUsage with an
// upstream-derived request id), so each turn gets its own hold, keyed by the
// connection's billing request id + the turn ordinal.
func (h *OpenAIGatewayHandler) tkApplyWSTurnHold(c *gin.Context, apiKey *service.APIKey, reqModel string, payload []byte, turn int) (hold *tkHoldHandle, reject bool) {
	return h.tkApplyTokenHold(c, apiKey, reqModel, payload, tkParseMaxOutputTokens(payload), ":wsturn:"+strconv.Itoa(turn))
}

func (h *OpenAIGatewayHandler) tkApplyTokenHold(c *gin.Context, apiKey *service.APIKey, reqModel string, body []byte, maxOutputTokens int, requestIDSuffix string) (hold *tkHoldHandle, reject bool) {
	return h.tkApplyHold(c, apiKey, requestIDSuffix, func(requestID string) (bool, bool) {
		return h.gatewayService.TkReserveTokenHold(
			c.Request.Context(),
			requestID,
			reqModel,
			gjson.GetBytes(body, "service_tier").String(),
			tkRequestedReasoningEffortForHold(c, body, reqModel),
			apiKey.User,
			apiKey,
			tkEstimatePromptTokensForHold(body),
			maxOutputTokens,
		)
	})
}

// tkRequestedReasoningEffortForHold resolves the effort settlement will price
// this request at, so the reserve carries the same premium. Settlement bills
// result.ReasoningEffort — the effort finally forwarded — so this reads the body
// AFTER the group reasoning-effort policy has capped/mapped it (the hold runs
// downstream of applyOpenAIReasoningEffortPolicyForRequest), preferring the
// canonical value already bound on the request context.
//
// The thinking-enabled fallback is mirrored too: a body with thinking enabled
// and no explicit effort is forwarded as `high` on passback-required models, so
// the reserve must price it the same way. An effort that stays absent reserves
// 1x, exactly as settlement bills it.
func tkRequestedReasoningEffortForHold(c *gin.Context, body []byte, model string) string {
	if c != nil && c.Request != nil {
		if bound := service.RequestedReasoningEffortFromContext(c.Request.Context()); bound != nil {
			return *bound
		}
	}
	if effort := service.CanonicalRequestedReasoningEffort(body, model); effort != nil {
		return *effort
	}
	if effort := service.ApplyThinkingEnabledFallback(nil, body, model); effort != nil {
		return *effort
	}
	return ""
}

// tkApplyImageHold reserves a pre-flight hold for an image-generation request
// (n = requested image count; actual delivers ≤ n).
func (h *OpenAIGatewayHandler) tkApplyImageHold(c *gin.Context, apiKey *service.APIKey, reqModel string, n int) (hold *tkHoldHandle, reject bool) {
	return h.tkApplyHold(c, apiKey, "", func(requestID string) (bool, bool) {
		return h.gatewayService.TkReserveImageHold(c.Request.Context(), requestID, reqModel, apiKey.User, apiKey, n)
	})
}

// tkApplyVideoHold reserves a pre-flight hold for an async video submit
// (seconds = the same request-derived duration the submit path bills).
func (h *OpenAIGatewayHandler) tkApplyVideoHold(c *gin.Context, apiKey *service.APIKey, reqModel string, seconds int64, billing service.VideoSubmitBillingParams) (hold *tkHoldHandle, reject bool) {
	return h.tkApplyHold(c, apiKey, "", func(requestID string) (bool, bool) {
		return h.gatewayService.TkReserveVideoHold(c.Request.Context(), requestID, reqModel, apiKey.User, apiKey, seconds, billing.Resolution, billing.Options())
	})
}

// tkApplyTTSHold reserves a pre-flight hold for character-priced TTS
// (characterCount = utf8 rune count of request input; settlement uses the same
// unit via AudioUsage.DurationOrUnits = chars/1e6).
func (h *OpenAIGatewayHandler) tkApplyTTSHold(c *gin.Context, apiKey *service.APIKey, reqModel string, characterCount int) (hold *tkHoldHandle, reject bool) {
	return h.tkApplyHold(c, apiKey, "", func(requestID string) (bool, bool) {
		return h.gatewayService.TkReserveTTSHold(c.Request.Context(), requestID, reqModel, apiKey.User, apiKey, characterCount)
	})
}
