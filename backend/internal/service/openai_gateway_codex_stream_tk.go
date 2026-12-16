package service

import (
	"context"
	"fmt"
	"net/http"
	"strings"

	"github.com/gin-gonic/gin"
)

// tkCodexFailureStreamState tracks Codex failure-terminal semantics for Responses
// SSE streams (bare error before authoritative response.failed).
type tkCodexFailureStreamState struct {
	afterOutputFailureRecorded         bool
	enabled                            bool
	sawBareError                       bool
	sawResponseFailed                  bool
	bareErrorPayload                   []byte
	suppressCurrentEvent               bool
	bareErrorAccountSideEffectsPending bool
	terminalFailurePending             bool
}

func newTkCodexFailureStreamStateForReasoning(account *Account) *tkCodexFailureStreamState {
	return &tkCodexFailureStreamState{
		enabled: account != nil && account.IsOpenAIOAuthLike(),
	}
}

func newTkCodexFailureStreamStateForPassthrough(account *Account) *tkCodexFailureStreamState {
	return &tkCodexFailureStreamState{
		enabled: account != nil && account.Platform == PlatformOpenAI,
	}
}

func (st *tkCodexFailureStreamState) onSSEEventLine(eventType string) {
	if !st.enabled {
		return
	}
	eventType = strings.TrimSpace(eventType)
	st.suppressCurrentEvent = eventType == "error" ||
		(st.sawBareError && !st.sawResponseFailed && eventType != "response.failed")
}

func (st *tkCodexFailureStreamState) onSuccessfulTerminalWhileBareError(eventType string) bool {
	if !st.enabled || !st.sawBareError || st.sawResponseFailed {
		return false
	}
	if eventType != "response.completed" && eventType != "response.done" {
		return false
	}
	st.sawBareError = false
	st.terminalFailurePending = false
	st.suppressCurrentEvent = false
	st.bareErrorPayload = nil
	st.bareErrorAccountSideEffectsPending = false
	return true
}

func (st *tkCodexFailureStreamState) afterPayloadRestore(eventType string) {
	if st.enabled && st.sawBareError && !st.sawResponseFailed && eventType != "response.failed" {
		st.suppressCurrentEvent = true
	}
}

func (st *tkCodexFailureStreamState) onFailureEvent(eventType string, dataBytes []byte) {
	if !st.enabled {
		return
	}
	switch eventType {
	case "error":
		st.sawBareError = true
		st.bareErrorPayload = append(st.bareErrorPayload[:0], dataBytes...)
		st.suppressCurrentEvent = true
	case "response.failed":
		st.sawResponseFailed = true
		st.suppressCurrentEvent = false
	}
}

func (st *tkCodexFailureStreamState) terminalFailurePendingFor(eventType string) bool {
	return !st.enabled || eventType == "response.failed"
}

func (st *tkCodexFailureStreamState) onOutputStartedFailureSideEffects(
	s *OpenAIGatewayService,
	c *gin.Context,
	account *Account,
	eventType string,
	dataBytes []byte,
	failedMessage string,
	respHeader http.Header,
	canonicalModel string,
) {
	if st.enabled && eventType == "error" {
		st.bareErrorAccountSideEffectsPending = true
		return
	}
	effectHeader := st.mergePendingBareErrorCapacityHeaders(dataBytes, failedMessage, respHeader)
	s.handleOpenAIStreamTerminalAccountSideEffects(c, account, dataBytes, failedMessage, effectHeader, canonicalModel)
	st.bareErrorAccountSideEffectsPending = false
}

// mergePendingBareErrorCapacityHeaders preserves Retry-After / Retry-After-Ms
// from a suppressed Codex bare error frame when the authoritative
// response.failed frame that follows strips error.headers.
func (st *tkCodexFailureStreamState) mergePendingBareErrorCapacityHeaders(dataBytes []byte, failedMessage string, respHeader http.Header) http.Header {
	return mergeBareErrorCapacityHeaders(st.bareErrorAccountSideEffectsPending, st.bareErrorPayload, dataBytes, failedMessage, respHeader)
}

// mergeBareErrorCapacityHeaders is the shared SSOT helper for Codex SSE bare
// error -> response.failed state machines (HTTP /v1/responses and WS HTTP
// bridge). Both frames must classify as capacity signals before any retry hint
// is forwarded, and caller respHeader is never mutated.
func mergeBareErrorCapacityHeaders(pending bool, bareErrorPayload, terminalPayload []byte, terminalMessage string, respHeader http.Header) http.Header {
	if !pending || len(bareErrorPayload) == 0 {
		return respHeader
	}
	if !openAICapacityErrorHonorsRetryAfter(http.StatusServiceUnavailable, "", bareErrorPayload) {
		return respHeader
	}
	if !openAICapacityErrorHonorsRetryAfter(http.StatusServiceUnavailable, terminalMessage, terminalPayload) {
		return respHeader
	}
	if openAIErrorEnvelopeHeader(terminalPayload, "retry-after") != "" || openAIErrorEnvelopeHeader(terminalPayload, "retry-after-ms") != "" {
		return respHeader
	}
	if respHeader != nil && (strings.TrimSpace(respHeader.Get("Retry-After")) != "" || strings.TrimSpace(respHeader.Get("Retry-After-Ms")) != "") {
		return respHeader
	}
	raw := openAIErrorEnvelopeHeader(bareErrorPayload, "retry-after")
	rawMs := openAIErrorEnvelopeHeader(bareErrorPayload, "retry-after-ms")
	if raw == "" && rawMs == "" {
		return respHeader
	}
	var merged http.Header
	if respHeader != nil {
		merged = respHeader.Clone()
	} else {
		merged = make(http.Header, 2)
	}
	if raw != "" {
		merged.Set("Retry-After", raw)
	}
	if rawMs != "" {
		merged.Set("Retry-After-Ms", rawMs)
	}
	return merged
}

func (st *tkCodexFailureStreamState) shouldFinalizeBareError(eventsLen int) bool {
	return st.enabled && st.sawBareError && !st.sawResponseFailed && eventsLen == 0
}

func (st *tkCodexFailureStreamState) finalizeBareErrorAtStreamEnd(
	s *OpenAIGatewayService,
	c *gin.Context,
	account *Account,
	respHeader http.Header,
	failedMessage string,
	canonicalModel, requestID string,
	passthrough bool,
) {
	if st.enabled && st.sawBareError && !st.sawResponseFailed && st.bareErrorAccountSideEffectsPending {
		s.handleOpenAIStreamTerminalAccountSideEffects(c, account, st.bareErrorPayload, failedMessage, respHeader, canonicalModel)
		st.bareErrorAccountSideEffectsPending = false
		if !st.afterOutputFailureRecorded {
			s.recordOpenAIStreamUpstreamError(c, account, passthrough, requestID, openAIStreamFailedAfterOutputKind, st.bareErrorPayload, failedMessage)
			st.afterOutputFailureRecorded = true
		}
	}
}

type tkCodexStreamFailureInput struct {
	s                        *OpenAIGatewayService
	c                        *gin.Context
	account                  *Account
	codex                    *tkCodexFailureStreamState
	ctx                      context.Context
	upstreamRequestID        string
	canonicalModel           string
	respHeader               http.Header
	usage                    *OpenAIUsage
	clientOutputStarted      bool
	dataBytes                []byte
	eventType                string
	passthrough              bool
	failoverOnlyBeforeOutput bool
}

type tkCodexStreamFailureResult struct {
	cyberHit                    bool
	forceFlushFailedEvent       bool
	sawFailedEvent              bool
	failedMessage               string
	streamEarlyErr              error
	logCapacityFailoverSuppress bool
}

func (in tkCodexStreamFailureInput) handleFailureEvent(
	capacityFailoverSuppressedLogged bool,
) (tkCodexStreamFailureResult, bool) {
	var out tkCodexStreamFailureResult
	if in.eventType != "response.failed" && in.eventType != "error" {
		return out, false
	}
	in.codex.onFailureEvent(in.eventType, in.dataBytes)
	out.failedMessage = extractOpenAISSEErrorMessage(in.dataBytes)
	if out.failedMessage == "" {
		out.failedMessage = "Upstream response failed"
	}
	in.s.parseSSEUsageBytesWithType(in.dataBytes, in.eventType, in.usage)
	if kind := markOpenAISafetyPolicyEvent(in.c, in.dataBytes, http.StatusOK, in.usage); kind != "" {
		out.cyberHit = true
	}
	outputStarted := openAIStreamClientOutputStarted(in.c, in.clientOutputStarted)
	if !outputStarted && !out.cyberHit {
		if compactErr := newOpenAICompactFallbackSignal(in.c, in.dataBytes, out.failedMessage); compactErr != nil {
			out.sawFailedEvent = true
			out.streamEarlyErr = compactErr
			return out, true
		}
	}
	recordedUpstream := false
	if outputStarted && !out.cyberHit {
		in.codex.onOutputStartedFailureSideEffects(in.s, in.c, in.account, in.eventType, in.dataBytes, out.failedMessage, in.respHeader, in.canonicalModel)
		if in.eventType == "response.failed" || !in.codex.enabled {
			if !in.codex.afterOutputFailureRecorded {
				in.s.recordOpenAIStreamUpstreamError(in.c, in.account, in.passthrough, in.upstreamRequestID, openAIStreamFailedAfterOutputKind, in.dataBytes, out.failedMessage)
				in.codex.afterOutputFailureRecorded = true
			}
			recordedUpstream = true
		} else {
			// A later successful terminal event can supersede this bare error.
			recordedUpstream = true
		}
	}
	considerFailover := !outputStarted || (!in.failoverOnlyBeforeOutput && in.eventType == "response.failed")
	if considerFailover {
		shouldFailover := false
		if !out.cyberHit {
			if in.eventType == "error" {
				shouldFailover = openAIStreamErrorEventShouldFailover(in.dataBytes, out.failedMessage)
			} else {
				shouldFailover = openAIStreamFailedEventShouldFailover(in.dataBytes, out.failedMessage)
			}
		}
		// TTFT may count an empty reasoning event before any bytes are committed.
		// Retry eligibility follows actual output, independently of the metric mode.
		if !outputStarted && shouldFailover {
			out.sawFailedEvent = true
			out.streamEarlyErr = in.s.newOpenAIStreamFailoverErrorWithModel(in.c, in.account, in.passthrough, in.upstreamRequestID, in.dataBytes, out.failedMessage, in.canonicalModel, in.respHeader)
			return out, true
		}
		if !out.cyberHit && !in.codex.sawBareError {
			if status, errType, errMsg, matched := applyOpenAIStreamFailedErrorPassthroughRule(in.c, in.account.Platform, in.dataBytes, out.failedMessage); matched {
				out.sawFailedEvent = true
				in.s.recordOpenAIStreamUpstreamError(in.c, in.account, in.passthrough, in.upstreamRequestID, "http_error", in.dataBytes, out.failedMessage)
				MarkResponseCommitted(in.c)
				in.c.Writer.Header().Set("Content-Type", "application/json; charset=utf-8")
				in.c.JSON(status, gin.H{
					"error": gin.H{
						"type":    errType,
						"message": errMsg,
					},
				})
				out.streamEarlyErr = fmt.Errorf("upstream response failed: passthrough rule matched message=%s", errMsg)
				return out, true
			}
		}
	}
	if !capacityFailoverSuppressedLogged && in.account != nil && in.account.Platform == PlatformOpenAI &&
		(in.eventType == "error" || in.eventType == "response.failed") &&
		openAIStreamClientOutputStarted(in.c, in.clientOutputStarted) &&
		isOpenAIUpstreamCapacityShedEvent(in.dataBytes) {
		out.logCapacityFailoverSuppress = true
	}
	// Non-retryable terminal flush (SharedFault such as "response protection is
	// unavailable"): the event is forwarded with no account switch. Failover and
	// output-started paths already record ops upstream context; this fallthrough
	// historically did not. Without a verdict, middleware StreamFailure parsing
	// sees nested type=internal_error → api_error → phase=internal /
	// owner=platform and daily_error_report treats it as code_owned (#2587).
	// Attribution only — failover decision is unchanged.
	if !out.cyberHit && !recordedUpstream {
		in.s.recordOpenAIStreamUpstreamError(in.c, in.account, in.passthrough, in.upstreamRequestID, "stream_failed", in.dataBytes, out.failedMessage)
	}
	out.forceFlushFailedEvent = true
	out.sawFailedEvent = true
	in.codex.terminalFailurePending = in.codex.terminalFailurePendingFor(in.eventType)
	return out, true
}

func newTkReasoningCodexStreamState(account *Account) *tkCodexFailureStreamState {
	return newTkCodexFailureStreamStateForReasoning(account)
}
