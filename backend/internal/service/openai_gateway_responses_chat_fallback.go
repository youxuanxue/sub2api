package service

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/pkg/apicompat"
	"github.com/Wei-Shaw/sub2api/internal/pkg/logger"
	"github.com/Wei-Shaw/sub2api/internal/pkg/openai"
	"github.com/Wei-Shaw/sub2api/internal/util/responseheaders"
	"github.com/gin-gonic/gin"
	"github.com/tidwall/gjson"
	"github.com/tidwall/sjson"
	"go.uber.org/zap"
)

const OpenAIResponsesToolsUnsupportedReason GatewayFailureReason = "openai_responses_tools_unsupported"

// forwardResponsesViaRawChatCompletions serves /v1/responses clients through an
// upstream that only supports /v1/chat/completions.
func (s *OpenAIGatewayService) forwardResponsesViaRawChatCompletions(
	ctx context.Context,
	c *gin.Context,
	account *Account,
	body []byte,
) (*OpenAIForwardResult, error) {
	startTime := time.Now()

	var responsesReq apicompat.ResponsesRequest
	if err := json.Unmarshal(body, &responsesReq); err != nil {
		writeOpenAIResponsesFallbackError(c, http.StatusBadRequest, "invalid_request_error", "Failed to parse request body")
		return nil, fmt.Errorf("parse responses request: %w", err)
	}
	originalModel := strings.TrimSpace(responsesReq.Model)
	if originalModel == "" {
		writeOpenAIResponsesFallbackError(c, http.StatusBadRequest, "invalid_request_error", "model is required")
		return nil, fmt.Errorf("missing model in request")
	}

	clientStream := responsesReq.Stream
	// custom 工具（如 codex 的 exec）降级为 function 工具转发，回程需按名字还原为
	// custom_tool_call 项，先记下名字集合；tool_search 工具同理，回程还原为
	// tool_search_call 项；namespace 子工具（如 MCP 工具）摊平转发，回程按映射还原
	// 为带 namespace 字段的 function_call 项。
	effectiveTools, err := apicompat.EffectiveResponsesTools(&responsesReq)
	if err != nil {
		writeOpenAIResponsesFallbackError(c, http.StatusBadRequest, "invalid_request_error", err.Error())
		return nil, fmt.Errorf("resolve responses tools: %w", err)
	}
	billingModel, upstreamModel := resolveOpenAICompatForwardModels(account, originalModel, "")
	upstreamModel = protocolExecutionResolvedModel(ctx, upstreamModel)
	billingModel = settleOpenAIBillingFromUpstream(billingModel, upstreamModel)
	if cappedBody, changed, policyErr := enforceOpenAIGPT63PersistentCeilingFromContext(ctx, account, upstreamModel, body); policyErr != nil {
		if IsReasoningEffortPolicyDenied(policyErr) {
			writeOpenAIReasoningEffortPolicyDeniedResponse(c, policyErr)
		}
		return nil, policyErr
	} else if changed {
		body = cappedBody
		if responsesReq.Reasoning != nil {
			responsesReq.Reasoning.Effort = gjson.GetBytes(body, "reasoning.effort").String()
		}
	}
	// Codex CLI 0.177/0.178 sends reasoning.effort=none to disable reasoning.
	// On GPT-6.1/6.2/6.3 the Responses->Chat fallback validator rejects none
	// when the request carries no function tools, even though a tool-free
	// reasoning-only call has legitimate reason to ask for disabled reasoning.
	// Native Responses ingress already downgrades none/minimal to low before
	// validation (forward.go), but that block is scoped to account.IsOpenAI(),
	// so a NewAPI account (e.g. prod 139) reaches this validator untouched.
	// Downgrade here for tool-free requests only: requests with function tools
	// must keep none so shapeResponsesToChatToolsReasoningEffort can pin it.
	if !chatBodyHasFunctionTools(body) {
		if downgraded, changed, downgradeErr := downgradeResponsesReasoningNoneToLow(body, upstreamModel); downgradeErr != nil {
			return nil, downgradeErr
		} else if changed {
			body = downgraded
			// Re-parse so the Responses->Chat conversion below sees the
			// downgraded effort regardless of which field carried it
			// (reasoning.effort / reasoning_effort / output_config.effort).
			if err := json.Unmarshal(body, &responsesReq); err != nil {
				return nil, fmt.Errorf("reparse downgraded responses request: %w", err)
			}
		}
	}
	if err := validateGPT61CompatRequest(body, upstreamModel); err != nil {
		writeOpenAIResponsesFallbackError(c, http.StatusBadRequest, "invalid_request_error", err.Error())
		return nil, err
	}
	if openai.RequiresResponsesForToolCalls(upstreamModel) && len(effectiveTools) > 0 {
		err := fmt.Errorf("%s requires Responses for tool calls; this account only supports Chat Completions", normalizeKnownOpenAICodexModel(upstreamModel))
		// A managed gateway can select another account. Do not commit an error or
		// attempt a lossy Chat conversion before the existing failover loop runs.
		// Direct/single-account callers have no selector and keep their JSON 400.
		if s.accountRepo != nil {
			return nil, applyGatewayFailoverSemantic(&UpstreamFailoverError{
				StatusCode:       http.StatusBadRequest,
				Stage:            GatewayFailureStageRequestCompatibility,
				Scope:            GatewayFailureScopeRequest,
				Reason:           OpenAIResponsesToolsUnsupportedReason,
				ClientStatusCode: http.StatusBadRequest,
				ClientMessage:    err.Error(),
			}, gatewayFailoverProfileOpenAI, gatewayFailureSemanticAccountIncompatible)
		}
		writeOpenAIResponsesFallbackError(c, http.StatusBadRequest, "invalid_request_error", err.Error())
		return nil, err
	}
	customTools := apicompat.CustomToolNames(effectiveTools)
	functionTools := apicompat.FunctionToolNames(effectiveTools)
	toolSearch := apicompat.HasToolSearchTool(effectiveTools)
	namespaceTools := apicompat.NamespaceToolNames(effectiveTools)
	s.recacheReasoningItemsFromInput(responsesReq.Input)

	chatReq, err := apicompat.ResponsesToChatCompletionsRequestWithOptions(&responsesReq, &apicompat.ResponsesToChatOptions{
		ReasoningContentByID: s.reasoningContentByID,
	})
	if err != nil {
		writeOpenAIResponsesFallbackError(c, http.StatusBadRequest, "invalid_request_error", err.Error())
		return nil, fmt.Errorf("convert responses to chat completions: %w", err)
	}

	reasoningEffort := extractOpenAIReasoningEffortFromBody(body, upstreamModel, billingModel, originalModel)
	chatReq.Model = upstreamModel
	if openai.GPT62ModelID(upstreamModel) != "" || openai.GPT63ModelID(upstreamModel) != "" {
		chatReq.Temperature = nil
		chatReq.TopP = nil
	}
	carryKimiResponsesCacheOptions(account, upstreamModel, &responsesReq, chatReq)
	if clientStream {
		chatReq.StreamOptions = &apicompat.ChatStreamOptions{IncludeUsage: true}
	}

	chatBody, err := json.Marshal(chatReq)
	if err != nil {
		return nil, fmt.Errorf("marshal chat completions fallback request: %w", err)
	}
	shapedBody, shapedErr := shapeResponsesToChatToolsReasoningEffort(chatBody, upstreamModel)
	if shapedErr != nil {
		return nil, shapedErr
	}
	if !bytes.Equal(shapedBody, chatBody) {
		chatBody = shapedBody
		// Meter the pinned none effort rather than the client's original level.
		reasoningEffort = extractOpenAIReasoningEffortFromBody(chatBody, upstreamModel)
	}
	chatBody, err = s.applyOpenAIFastPolicyToBody(ctx, account, upstreamModel, chatBody)
	if err != nil {
		var blocked *OpenAIFastBlockedError
		if errors.As(err, &blocked) {
			writeOpenAIFastPolicyBlockedResponse(c, blocked)
		}
		return nil, err
	}
	// /v1/responses 降级到 raw CC 的出站与 forwardAsRawChatCompletions 共用同一个
	// 独立 Ollama Cloud token 钩子；chatReq.Model 已是模型映射后的 upstreamModel。
	// reasoning 归一化与 raw 路径同序：先归一化 request（历史 assistant 消息的
	// reasoning_content → reasoning）再 clamp max_tokens。
	chatBody = applyRawChatCompletionsReasoningCompatRequest(account, upstreamModel, chatBody)
	chatBody = clampOllamaCloudUpstreamMaxTokens(account, chatBody)
	chatBody = ensureDeepSeekChatReasoningPlaceholders(account, chatBody)
	// Chat completions and the bridge already reject KVV-illegal kimi-* shapes.
	// This raw /v1/responses fallback has to do the same for every kimi-* id,
	// not only the K3 family. Non-kimi models stay on the previous path.
	if isKimiModel(upstreamModel) {
		chatBody, err = applyMoonshotK3DynamicToolsShape(upstreamModel, chatBody)
		if err != nil {
			return nil, rejectOpenAIInvalidParameter(c, err)
		}
		chatBody, err = applyMoonshotThinkingShape(c, account, upstreamModel, chatBody)
		if err != nil {
			return nil, err
		}
	}
	// Keep the final outbound tier for usage-time reconciliation. A policy
	// filter that removes the field therefore leaves this nil.
	serviceTier := extractOpenAIServiceTierFromBody(chatBody)

	logger.L().Debug("openai responses: forwarding via raw chat completions",
		zap.Int64("account_id", account.ID),
		zap.String("original_model", originalModel),
		zap.String("billing_model", billingModel),
		zap.String("upstream_model", upstreamModel),
		zap.Bool("stream", clientStream),
	)
	SetOpsUpstreamModel(c, upstreamModel)

	// Build and send upstream request via the shared CC pipeline
	apiKey, targetURL, err := s.resolveCCFallbackTarget(ctx, account)
	if err != nil {
		return nil, err
	}
	chatBody, err = normalizeChatProviderRequest(account, targetURL, chatBody)
	if err != nil {
		writeOpenAIResponsesFallbackError(c, http.StatusBadRequest, "invalid_request_error", err.Error())
		return nil, err
	}
	// Meter the selected Kimi wire effort, after supplier normalization.
	if resolveMoonshotThinkingFamily(upstreamModel) == moonshotThinkingK3 {
		reasoningEffort = extractOpenAIReasoningEffortFromBody(chatBody, upstreamModel)
	}
	resp, err := s.sendCCUpstreamRequest(ctx, c, account, targetURL, chatBody, clientStream, apiKey, account.GetOpenAIUserAgent(), "")
	if err != nil {
		return nil, err
	}
	defer func() { _ = resp.Body.Close() }()

	if resp.StatusCode >= 400 {
		respBody, upstreamMsg := s.readOpenAIUpstreamError(resp)
		if foErr := s.failoverOpenAIUpstreamHTTPError(ctx, c, account, resp, respBody, upstreamMsg, upstreamModel); foErr != nil {
			return nil, foErr
		}
		return s.handleErrorResponse(ctx, resp, c, account, chatBody, billingModel)
	}

	if clientStream {
		return s.streamChatCompletionsAsResponses(c, resp, account, originalModel, customTools, functionTools, toolSearch, namespaceTools, billingModel, upstreamModel, reasoningEffort, serviceTier, startTime)
	}
	return s.bufferChatCompletionsAsResponses(c, resp, account, originalModel, customTools, functionTools, toolSearch, namespaceTools, billingModel, upstreamModel, reasoningEffort, serviceTier, startTime)
}

func (s *OpenAIGatewayService) bufferChatCompletionsAsResponses(
	c *gin.Context,
	resp *http.Response,
	account *Account,
	originalModel string,
	customTools map[string]bool,
	functionTools map[string]bool,
	toolSearch bool,
	namespaceTools map[string]apicompat.NamespacedToolName,
	billingModel string,
	upstreamModel string,
	reasoningEffort *string,
	serviceTier *string,
	startTime time.Time,
) (*OpenAIForwardResult, error) {
	requestID := resp.Header.Get("x-request-id")
	ccResp, usage, cacheMeter, err := s.readCCUpstreamJSONResponse(c, resp, account, upstreamModel, writeOpenAIResponsesFallbackError)
	if err != nil {
		return nil, err
	}
	responsesResp := apicompat.ChatCompletionsResponseToResponses(ccResp, originalModel, customTools, functionTools, toolSearch, namespaceTools)
	s.cacheReasoningItemsFromOutput(responsesResp.Output)

	if s.responseHeaderFilter != nil {
		responseheaders.WriteFilteredHeaders(c.Writer.Header(), resp.Header, s.responseHeaderFilter)
	}
	if cacheMeter != nil {
		cacheMeter.writeResponseHeaders()
		cacheMeter.officialResponsesUsage(responsesResp.Usage)
	}
	// Wei-Shaw/sub2api#1311: WriteFilteredHeaders may have propagated the
	// upstream SSE Content-Type; override before c.JSON so OpenAI SDK clients
	// branching on Content-Type don't misroute the JSON body through an SSE
	// parser.
	c.Writer.Header().Set("Content-Type", "application/json; charset=utf-8")
	if body, ok := cacheMeter.officialResponsesJSON(responsesResp); ok {
		c.Data(http.StatusOK, "application/json; charset=utf-8", body)
	} else {
		c.JSON(http.StatusOK, responsesResp)
	}

	return &OpenAIForwardResult{
		RequestID:                     requestID,
		UpstreamHeaders:               resp.Header,
		Usage:                         usage,
		Model:                         originalModel,
		BillingModel:                  billingModel,
		UpstreamModel:                 upstreamModel,
		ReasoningEffort:               reasoningEffort,
		UpstreamResponseModel:         observedUpstreamResponseModel(c),
		UpstreamResponseModelConflict: observedUpstreamResponseModelConflict(c),
		UpstreamResponseServiceTier:   observedUpstreamResponseServiceTier(c),
		ServiceTier:                   resolvedOpenAIUpstreamServiceTier(c, serviceTier),
		Stream:                        false,
		Duration:                      time.Since(startTime),
	}, nil
}

func (s *OpenAIGatewayService) bufferStreamChatCompletionsAsResponses(
	c *gin.Context,
	resp *http.Response,
	account *Account,
	originalModel string,
	billingModel string,
	upstreamModel string,
	reasoningEffort *string,
	serviceTier *string,
	startTime time.Time,
) (*OpenAIForwardResult, error) {
	requestID := resp.Header.Get("x-request-id")
	state := apicompat.NewChatCompletionsToResponsesStreamState(originalModel)
	scan := s.scanCCStream(c, resp, account, upstreamModel, "openai buffered responses chat fallback", requestID, startTime, func(chunk *apicompat.ChatCompletionsChunk) {
		_ = apicompat.ChatCompletionsChunkToResponsesEvents(chunk, state)
	})
	usage := scan.Usage
	if scan.Err != nil {
		result := &OpenAIForwardResult{RequestID: requestID, UpstreamHeaders: resp.Header, Usage: usage, Model: originalModel, BillingModel: billingModel, UpstreamModel: upstreamModel, Duration: time.Since(startTime)}
		var inBand *chatStreamInBandError
		if errors.As(scan.Err, &inBand) {
			err := s.handleChatStreamFailure(c, resp, account, inBand.payload, false, upstreamModel)
			var failover *UpstreamFailoverError
			if !errors.As(err, &failover) {
				status, kind := openAIStreamFailedClientResponse(inBand.payload, extractOpenAISSEErrorMessage(inBand.payload), "upstream_error")
				writeOpenAIResponsesFallbackErrorWithSource(c, status, kind, extractOpenAISSEErrorMessage(inBand.payload), inBand.payload)
			}
			return result, err
		}
		if !errors.Is(scan.Err, context.Canceled) {
			writeOpenAIResponsesFallbackError(c, http.StatusBadGateway, "upstream_error", "Incomplete upstream stream response")
		}
		return result, scan.Err
	}

	var responsesResp *apicompat.ResponsesResponse
	for _, event := range apicompat.FinalizeChatCompletionsResponsesStream(state) {
		if event.Type == "response.completed" && event.Response != nil {
			responsesResp = event.Response
			break
		}
	}
	if responsesResp == nil {
		c.JSON(http.StatusBadGateway, gin.H{
			"error": gin.H{
				"type":    "api_error",
				"message": "Failed to assemble upstream stream response",
			},
		})
		return nil, fmt.Errorf("assemble responses from chat stream")
	}
	if responsesResp.Model == "" {
		responsesResp.Model = originalModel
	}
	if parsed := copyOpenAIUsageFromResponsesUsage(responsesResp.Usage); usage.InputTokens == 0 && usage.OutputTokens == 0 && (parsed.InputTokens > 0 || parsed.OutputTokens > 0) {
		usage = parsed
	}

	if s.responseHeaderFilter != nil {
		responseheaders.WriteFilteredHeaders(c.Writer.Header(), resp.Header, s.responseHeaderFilter)
	}
	if scan.CacheMeter != nil {
		scan.CacheMeter.ensureHeaders()
		scan.CacheMeter.writeResponseHeaders()
		scan.CacheMeter.officialResponsesUsage(responsesResp.Usage)
	}
	c.Writer.Header().Set("Content-Type", "application/json; charset=utf-8")
	if body, ok := scan.CacheMeter.officialResponsesJSON(responsesResp); ok {
		c.Data(http.StatusOK, "application/json; charset=utf-8", body)
	} else {
		c.JSON(http.StatusOK, responsesResp)
	}

	return &OpenAIForwardResult{
		RequestID:                     requestID,
		UpstreamHeaders:               resp.Header,
		Usage:                         usage,
		Model:                         originalModel,
		BillingModel:                  billingModel,
		UpstreamModel:                 upstreamModel,
		ReasoningEffort:               reasoningEffort,
		UpstreamResponseModel:         observedUpstreamResponseModel(c),
		UpstreamResponseModelConflict: observedUpstreamResponseModelConflict(c),
		UpstreamResponseServiceTier:   observedUpstreamResponseServiceTier(c),
		ServiceTier:                   resolvedOpenAIUpstreamServiceTier(c, serviceTier),
		Stream:                        false,
		Duration:                      time.Since(startTime),
	}, nil
}

func (s *OpenAIGatewayService) streamChatCompletionsAsResponses(
	c *gin.Context,
	resp *http.Response,
	account *Account,
	originalModel string,
	customTools map[string]bool,
	functionTools map[string]bool,
	toolSearch bool,
	namespaceTools map[string]apicompat.NamespacedToolName,
	billingModel string,
	upstreamModel string,
	reasoningEffort *string,
	serviceTier *string,
	startTime time.Time,
) (*OpenAIForwardResult, error) {
	requestID := resp.Header.Get("x-request-id")
	writeStreamHeaders := s.newStreamHeaderWriter(c, resp.Header)
	cacheMeter := newKimiCacheWriteMeter(c, account, upstreamModel)

	state := apicompat.NewChatCompletionsToResponsesStreamState(originalModel)
	state.CustomTools = customTools
	state.FunctionTools = functionTools
	state.ToolSearchDeclared = toolSearch
	state.NamespaceTools = namespaceTools
	clientDisconnected := false
	outputStarted := false
	var pendingEvents []apicompat.ResponsesStreamEvent
	pendingBytes := 0
	var stagingErr error

	writeEvents := func(events []apicompat.ResponsesStreamEvent) {
		if clientDisconnected {
			return
		}
		if cacheMeter != nil && !cacheMeter.ready {
			pendingEvents = append(pendingEvents, events...)
			return
		}
		if len(pendingEvents) > 0 {
			events = append(append([]apicompat.ResponsesStreamEvent{}, pendingEvents...), events...)
			pendingEvents = nil
		}
		if len(events) == 0 {
			return
		}
		if cacheMeter != nil {
			cacheMeter.ensureHeaders()
		}
		writeStreamHeaders()
		for _, event := range events {
			sse, err := apicompat.ResponsesEventToSSE(event)
			if err == nil {
				sse = cacheMeter.officialResponsesEventSSE(event, sse)
			}
			if err != nil {
				logger.L().Warn("openai responses chat fallback: failed to marshal stream event",
					zap.Error(err),
					zap.String("request_id", requestID),
				)
				continue
			}
			if _, err := fmt.Fprint(c.Writer, sse); err != nil {
				clientDisconnected = true
				logger.L().Debug("openai responses chat fallback: client disconnected, continuing to drain upstream for billing",
					zap.Error(err),
					zap.String("request_id", requestID),
				)
				return
			}
		}
		c.Writer.Flush()
	}

	scan := s.scanCCStream(c, resp, account, upstreamModel, "openai responses chat fallback", requestID, startTime, func(chunk *apicompat.ChatCompletionsChunk) {
		if stagingErr != nil {
			return
		}
		events := apicompat.ChatCompletionsChunkToResponsesEvents(chunk, state)
		s.cacheReasoningItemsFromEvents(events)
		if !outputStarted {
			encoded, err := json.Marshal(events)
			if err != nil || (!chatChunkStartsResponsesOutput(chunk) && pendingBytes+len(encoded) > 64*1024) {
				stagingErr = fmt.Errorf("upstream chat preamble exceeds staging limit")
				pendingEvents = nil
				return
			}
			pendingBytes += len(encoded)
			pendingEvents = append(pendingEvents, events...)
			if !chatChunkStartsResponsesOutput(chunk) {
				return
			}
			outputStarted = true
			held := pendingEvents
			pendingEvents = nil
			writeEvents(held)
			return
		}
		writeEvents(events)
	}, cacheMeter)
	if stagingErr != nil {
		scan.Err = stagingErr
	}
	if cacheMeter != nil {
		cacheMeter.ensureHeaders()
	}

	if scan.Err != nil {
		origErr := scan.Err
		var inBand *chatStreamInBandError
		synthesized := false
		if !errors.As(scan.Err, &inBand) && !errors.Is(scan.Err, context.Canceled) && !errors.Is(scan.Err, context.DeadlineExceeded) {
			inBand = &chatStreamInBandError{payload: []byte(`{"error":{"type":"server_error","code":"incomplete_response","message":"Incomplete upstream response"}}`)}
			synthesized = true
		}
		if inBand != nil {
			scan.Err = s.handleChatStreamFailure(c, resp, account, inBand.payload, outputStarted, upstreamModel)
			var failover *UpstreamFailoverError
			if !errors.As(scan.Err, &failover) {
				if !clientDisconnected {
					if outputStarted {
						_, _ = fmt.Fprint(c.Writer, buildOpenAIResponseFailedSSE("", originalModel, 0, inBand.payload, "Upstream response failed"))
						c.Writer.Flush()
					} else {
						status, kind := openAIStreamFailedClientResponse(inBand.payload, extractOpenAISSEErrorMessage(inBand.payload), "upstream_error")
						writeOpenAIResponsesFallbackErrorWithSource(c, status, kind, extractOpenAISSEErrorMessage(inBand.payload), inBand.payload)
					}
				}
				if synthesized && origErr != nil {
					scan.Err = fmt.Errorf("%w: %w", scan.Err, origErr)
				}
			}
		} else if outputStarted && !clientDisconnected && !errors.Is(scan.Err, context.Canceled) {
			_, _ = fmt.Fprint(c.Writer, buildOpenAIResponseFailedSSE("", originalModel, 0, nil, "Incomplete upstream response"))
			c.Writer.Flush()
		}
		return &OpenAIForwardResult{
			RequestID:                     requestID,
			UpstreamHeaders:               resp.Header,
			Usage:                         scan.Usage,
			Model:                         originalModel,
			BillingModel:                  billingModel,
			UpstreamModel:                 upstreamModel,
			ReasoningEffort:               reasoningEffort,
			UpstreamResponseModel:         observedUpstreamResponseModel(c),
			UpstreamResponseModelConflict: observedUpstreamResponseModelConflict(c),
			UpstreamResponseServiceTier:   observedUpstreamResponseServiceTier(c),
			ServiceTier:                   resolvedOpenAIUpstreamServiceTier(c, serviceTier),
			Stream:                        true,
			Duration:                      time.Since(startTime),
			FirstTokenMs:                  scan.FirstTokenMs,
		}, fmt.Errorf("stream usage incomplete: %w", scan.Err)
	}
	if err := state.ValidateToolCallArguments(); err != nil {
		return &OpenAIForwardResult{
			RequestID:                     requestID,
			UpstreamHeaders:               resp.Header,
			Usage:                         scan.Usage,
			Model:                         originalModel,
			BillingModel:                  billingModel,
			UpstreamModel:                 upstreamModel,
			ReasoningEffort:               reasoningEffort,
			UpstreamResponseModel:         observedUpstreamResponseModel(c),
			UpstreamResponseModelConflict: observedUpstreamResponseModelConflict(c),
			UpstreamResponseServiceTier:   observedUpstreamResponseServiceTier(c),
			ServiceTier:                   resolvedOpenAIUpstreamServiceTier(c, serviceTier),
			Stream:                        true,
			Duration:                      time.Since(startTime),
			FirstTokenMs:                  scan.FirstTokenMs,
		}, fmt.Errorf("invalid tool call arguments from upstream: %w", err)
	}

	finalEvents := apicompat.FinalizeChatCompletionsResponsesStream(state)
	for _, event := range finalEvents {
		if event.Response != nil {
			cacheMeter.officialResponsesUsage(event.Response.Usage)
		}
	}
	s.cacheReasoningItemsFromEvents(finalEvents)
	writeEvents(pendingEvents)
	writeEvents(finalEvents)
	if !clientDisconnected {
		writeStreamHeaders()
		if _, err := fmt.Fprint(c.Writer, "data: [DONE]\n\n"); err != nil {
			clientDisconnected = true
		}
		if !clientDisconnected {
			c.Writer.Flush()
		}
	}
	if !scan.SawDone {
		logCCStreamMissingDoneSentinel("openai responses chat fallback", requestID)
	}

	return &OpenAIForwardResult{
		RequestID:                     requestID,
		UpstreamHeaders:               resp.Header,
		Usage:                         scan.Usage,
		Model:                         originalModel,
		BillingModel:                  billingModel,
		UpstreamModel:                 upstreamModel,
		ReasoningEffort:               reasoningEffort,
		UpstreamResponseModel:         observedUpstreamResponseModel(c),
		UpstreamResponseModelConflict: observedUpstreamResponseModelConflict(c),
		UpstreamResponseServiceTier:   observedUpstreamResponseServiceTier(c),
		ServiceTier:                   resolvedOpenAIUpstreamServiceTier(c, serviceTier),
		Stream:                        true,
		Duration:                      time.Since(startTime),
		FirstTokenMs:                  scan.FirstTokenMs,
	}, nil
}

func chatChunkStartsResponsesOutput(chunk *apicompat.ChatCompletionsChunk) bool {
	if chunk == nil {
		return false
	}
	for _, choice := range chunk.Choices {
		if (choice.Delta.Content != nil && *choice.Delta.Content != "") || (choice.Delta.ReasoningContent != nil && *choice.Delta.ReasoningContent != "") || len(choice.Delta.ToolCalls) > 0 {
			return true
		}
	}
	return false
}

const responsesReasoningCacheTTL = 7 * 24 * time.Hour

func (s *OpenAIGatewayService) reasoningContentByID(itemID string) string {
	if s == nil || s.cache == nil {
		return ""
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	content, err := s.cache.GetReasoningContent(ctx, itemID)
	if err != nil {
		return ""
	}
	return content
}

func (s *OpenAIGatewayService) recacheReasoningItemsFromInput(inputRaw json.RawMessage) {
	if s == nil || s.cache == nil {
		return
	}
	inputRaw = bytes.TrimSpace(inputRaw)
	if len(inputRaw) == 0 || inputRaw[0] != '[' {
		return
	}
	var items []json.RawMessage
	if err := json.Unmarshal(inputRaw, &items); err != nil {
		return
	}
	for _, raw := range items {
		id, content, ok := apicompat.ExtractResponsesReasoningItem(raw)
		if ok && id != "" && content != "" {
			s.setReasoningContent(id, content)
		}
	}
}

func (s *OpenAIGatewayService) cacheReasoningItemsFromEvents(events []apicompat.ResponsesStreamEvent) {
	for _, event := range events {
		if event.Type == "response.output_item.done" && event.Item != nil {
			s.cacheReasoningItem(event.Item)
		}
	}
}

func (s *OpenAIGatewayService) cacheReasoningItemsFromOutput(output []apicompat.ResponsesOutput) {
	for i := range output {
		s.cacheReasoningItem(&output[i])
	}
}

func (s *OpenAIGatewayService) cacheReasoningItem(item *apicompat.ResponsesOutput) {
	if item == nil || item.Type != "reasoning" || item.ID == "" {
		return
	}
	parts := make([]string, 0, len(item.Summary))
	for _, summary := range item.Summary {
		if content := strings.TrimSpace(summary.Text); content != "" {
			parts = append(parts, content)
		}
	}
	if len(parts) > 0 {
		s.setReasoningContent(item.ID, strings.Join(parts, "\n"))
	}
}

func (s *OpenAIGatewayService) setReasoningContent(itemID, content string) {
	if s == nil || s.cache == nil {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	if err := s.cache.SetReasoningContent(ctx, itemID, content, responsesReasoningCacheTTL); err != nil {
		logger.L().Warn("openai responses chat fallback: cache reasoning content failed",
			zap.Error(err),
			zap.String("item_id", itemID),
		)
	}
}

// deepSeekChatReasoningPlaceholderText 是 Chat Completions 侧 thinking-mode
// 占位明文。必须是单个空格：DeepSeek 拒绝空串，非空即可通过；LiteLLM 同样注入
// 单个空格。
const deepSeekChatReasoningPlaceholderText = " "

// targetsDeepSeekAPIHost 报告该账号实际上游是否是 DeepSeek 官方 API。
// platform=deepseek 直接命中；platform=openai 但 base_url 指向
// api.deepseek.com 的映射账号同样命中（Codex 把 GPT 模型名映射到 DeepSeek
// 时的典型接入方式）。
func targetsDeepSeekAPIHost(account *Account) bool {
	if account == nil {
		return false
	}
	if account.Platform == PlatformDeepseek {
		return true
	}
	u, err := url.Parse(strings.TrimSpace(account.GetOpenAIBaseURL()))
	if err != nil {
		return false
	}
	ds, err := url.Parse(DefaultDeepseekBaseURL)
	if err != nil {
		return false
	}
	return strings.EqualFold(u.Hostname(), ds.Hostname())
}

// targetsOpenCodeZenUpstream 报告该账号上游是否是官方 OpenCode Zen / Go 网关。
// platform=opencode_go 直接命中；其他平台按 base_url 主机判定，覆盖用 API Key
// 直接把 openai 平台账号指向 opencode.ai 的接入方式。
func targetsOpenCodeZenUpstream(account *Account) bool {
	if account == nil {
		return false
	}
	if account.IsOpenCodeGo() {
		return true
	}
	return isOfficialOpenCodeHost(account.GetOpenAIBaseURL())
}

// isDeepSeekCatalogModel 判定（剥掉 opencode 前缀后的）模型 ID 是否属于
// DeepSeek 系列，例如 deepseek-v4-flash / deepseek-v4.1-flash / deepseek-chat。
func isDeepSeekCatalogModel(model string) bool {
	return strings.HasPrefix(normalizeOpenCodeGoModelID(model), "deepseek")
}

// requiresDeepSeekChatReasoning 报告该 Chat Completions 请求的上游是否按
// DeepSeek thinking mode 语义校验 reasoning_content。
//
// DeepSeek 官方 API 直接命中。OpenCode Zen / Go 是转发型订阅网关：deepseek-*
// 模型由 DeepSeek 实际承载，同一条 400 原文会被一字不差地回吐，所以按
// 「官方 OpenCode 上游 + deepseek-* 模型」补一条判定。
//
// 不放宽成「任意上游的 deepseek-* 模型名」：占位符是写进请求体的额外字段，
// 对没有这条约束的上游属于无谓改写，且可能触发未知字段校验。
func requiresDeepSeekChatReasoning(account *Account, body []byte) bool {
	if targetsDeepSeekAPIHost(account) {
		return true
	}
	if !targetsOpenCodeZenUpstream(account) {
		return false
	}
	return isDeepSeekCatalogModel(gjson.GetBytes(body, "model").String())
}

// ensureDeepSeekChatReasoningPlaceholders 给缺 reasoning_content 的 assistant
// 消息补单个空格占位。DeepSeek thinking mode 要求历史里每条产生过思维的
// assistant 消息都回传该字段，否则 400
// "The `reasoning_content` in the thinking mode must be passed back to the API"。
//
// 桥接会从 summary / 缓存回注真实明文；这里只填仍为空的缺口，不覆盖已有内容。
// 判定见 requiresDeepSeekChatReasoning，不命中的上游原样返回（字节不变）。
func ensureDeepSeekChatReasoningPlaceholders(account *Account, body []byte) []byte {
	if !requiresDeepSeekChatReasoning(account, body) {
		return body
	}
	messages := gjson.GetBytes(body, "messages")
	if !messages.IsArray() {
		return body
	}
	var edits []jsonObjectStringFieldEdit
	var indexes []int
	for i, msg := range messages.Array() {
		if strings.TrimSpace(msg.Get("role").String()) != "assistant" {
			continue
		}
		if msg.Get("reasoning_content").String() != "" {
			continue
		}
		edits = append(edits, jsonObjectStringFieldEdit{object: msg, value: deepSeekChatReasoningPlaceholderText})
		indexes = append(indexes, i)
	}
	if len(edits) == 0 {
		return body
	}
	if updated, ok := setStringFieldInJSONObjects(body, "reasoning_content", edits); ok {
		return updated
	}
	// 无法可靠定位时逐条改写（输出相同，只是每条都复制一次请求体）。
	updated := body
	for _, i := range indexes {
		next, err := sjson.SetBytes(updated, "messages."+strconv.Itoa(i)+".reasoning_content", deepSeekChatReasoningPlaceholderText)
		if err != nil {
			return body
		}
		updated = next
	}
	return updated
}
