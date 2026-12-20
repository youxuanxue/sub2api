package service

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/pkg/apicompat"
	"github.com/gin-gonic/gin"
	"github.com/tidwall/sjson"
)

// forwardAsResponsesViaKiro routes OpenAI Responses → Anthropic converted bodies
// through the Kiro gateway (EventStream upstream), then converts the captured
// Anthropic SSE response back to OpenAI Responses format.
func (s *GatewayService) forwardAsResponsesViaKiro(
	ctx context.Context,
	c *gin.Context,
	account *Account,
	responsesBody []byte,
	originalModel, mappedModel string,
	anthropicBody []byte,
	clientStream bool,
	startTime time.Time,
	clientToolMapping apicompat.ResponsesClientToolMapping,
) (*ForwardResult, error) {
	if s.kiroGateway == nil {
		return nil, fmt.Errorf("kiro gateway service not configured")
	}

	// Both handleResponsesStreamingResponse and handleResponsesBufferedStreamingResponse
	// consume Anthropic SSE events, so force stream=true against the Kiro bridge.
	var err error
	anthropicBody, err = sjson.SetBytes(anthropicBody, "stream", true)
	if err != nil {
		return nil, fmt.Errorf("set anthropic stream for kiro responses bridge: %w", err)
	}
	anthropicBody = applyKiroChatCompletionsReasoningEffort(responsesBody, anthropicBody)

	kiroParsed := &ParsedRequest{
		Body:   NewRequestBodyRef(anthropicBody),
		Model:  mappedModel,
		Stream: true,
	}
	if kiroParsed.Model == "" {
		kiroParsed.Model = originalModel
	}

	var captureBuf bytes.Buffer
	captureWriter := newBridgeCaptureWriter(&captureBuf)
	origWriter := c.Writer
	origCommitted := IsResponseCommitted(c)
	c.Writer = captureWriter

	fwdResult, err := s.kiroGateway.Forward(ctx, c, account, kiroParsed, startTime)
	c.Writer = origWriter
	// Errors written into the capture have not reached the real client.
	c.Set(ResponseCommittedKey, origCommitted)
	if err != nil {
		var contentFilteredErr *KiroContentFilteredError
		if errors.As(err, &contentFilteredErr) {
			MarkOpsClientContentFiltered(c)
			writeResponsesError(c, http.StatusBadRequest, "content_filter_error", KiroContentFilteredClientMessage())
			return nil, contentFilteredErr
		}
		var invalidRequestErr *KiroInvalidRequestError
		if errors.As(err, &invalidRequestErr) {
			writeResponsesError(
				c,
				invalidRequestErr.ClientStatusCode(),
				invalidRequestErr.ClientErrorType(),
				invalidRequestErr.ClientMessage(),
			)
			return nil, invalidRequestErr
		}
		if s.rateLimitService != nil {
			var failoverErr *UpstreamFailoverError
			if errors.As(err, &failoverErr) && failoverErr.Scope != GatewayFailureScopeRequest {
				var restrictedErr *KiroModelTemporarilyRestrictedError
				if errors.As(err, &restrictedErr) && strings.TrimSpace(restrictedErr.Model) != "" {
					s.rateLimitService.HandleUpstreamError(ctx, account, failoverErr.StatusCode, failoverErr.ResponseHeaders, failoverErr.ResponseBody, restrictedErr.Model)
				} else {
					s.rateLimitService.HandleUpstreamError(ctx, account, failoverErr.StatusCode, failoverErr.ResponseHeaders, failoverErr.ResponseBody)
				}
			}
		}
		return nil, err
	}

	upstreamResp := &http.Response{
		StatusCode: captureWriter.statusCode,
		Header:     captureWriter.header.Clone(),
		Body:       io.NopCloser(bytes.NewReader(captureBuf.Bytes())),
	}
	if upstreamResp.StatusCode == 0 {
		upstreamResp.StatusCode = http.StatusOK
	}

	reasoningEffort := extractCCReasoningEffortFromBody(responsesBody)
	reasoningEffort = ApplyThinkingEnabledFallback(reasoningEffort, responsesBody, mappedModel)

	var result *ForwardResult
	if clientStream {
		result, err = s.handleResponsesStreamingResponse(upstreamResp, c, originalModel, mappedModel, reasoningEffort, startTime, clientToolMapping)
	} else {
		result, err = s.handleResponsesBufferedStreamingResponse(upstreamResp, c, account, originalModel, mappedModel, reasoningEffort, startTime, clientToolMapping)
	}
	if err != nil {
		return nil, err
	}
	if result != nil && fwdResult != nil {
		if fwdResult.BillingTier != "" {
			result.BillingTier = fwdResult.BillingTier
		}
		if fwdResult.RequestID != "" {
			result.RequestID = fwdResult.RequestID
		}
		if fwdResult.Usage.InputTokens > 0 || fwdResult.Usage.OutputTokens > 0 {
			result.Usage = fwdResult.Usage
		}
		if fwdResult.UpstreamModel != "" {
			result.UpstreamModel = fwdResult.UpstreamModel
		}
	}
	return result, nil
}
