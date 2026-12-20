package service

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/pkg/apicompat"
	"github.com/Wei-Shaw/sub2api/internal/pkg/logger"
	"github.com/Wei-Shaw/sub2api/internal/pkg/openai"
	"github.com/Wei-Shaw/sub2api/internal/util/responseheaders"
	"github.com/gin-gonic/gin"
	"go.uber.org/zap"
)

// forwardAnthropicViaRawChatCompletions serves /v1/messages clients through
// an OpenAI-compatible upstream that only supports /v1/chat/completions.
//
// Conversion chain (direct, no Responses intermediary):
//
//	Request:  Anthropic Messages → Chat Completions (AnthropicToChatCompletionsRequest)
//	Response: CC chunk/response → Anthropic events/response (direct bridge)
//
// This is the /v1/messages counterpart of forwardResponsesViaRawChatCompletions
// (which serves /v1/responses clients). Unlike the Responses path, the direct
// bridge skips the Responses API intermediate representation entirely — every
// streaming token runs through a single state machine instead of two.
func (s *OpenAIGatewayService) forwardAnthropicViaRawChatCompletions(
	ctx context.Context,
	c *gin.Context,
	account *Account,
	body []byte,
	defaultMappedModel string,
) (*OpenAIForwardResult, error) {
	startTime := time.Now()

	// 1. Parse Anthropic request
	var anthropicReq apicompat.AnthropicRequest
	if err := json.Unmarshal(body, &anthropicReq); err != nil {
		writeAnthropicError(c, http.StatusBadRequest, "invalid_request_error", "Failed to parse request body")
		return nil, fmt.Errorf("parse anthropic request: %w", err)
	}
	originalModel := anthropicReq.Model
	if strings.TrimSpace(originalModel) == "" {
		writeAnthropicError(c, http.StatusBadRequest, "invalid_request_error", "model is required")
		return nil, fmt.Errorf("missing model in request")
	}
	applyOpenAICompatModelNormalization(&anthropicReq)
	clientStream := anthropicReq.Stream

	// 2. Anthropic → Chat Completions (direct, no Responses intermediary).
	// Moonshot-shaped video blocks become Chat video_url here; Volc Kimi
	// reachability / data: gates still run via applyMoonshotThinkingShape.
	chatReq, err := apicompat.AnthropicToChatCompletionsRequest(&anthropicReq)
	if err != nil {
		writeAnthropicError(c, http.StatusBadRequest, "invalid_request_error", err.Error())
		return nil, fmt.Errorf("convert anthropic to chat completions: %w", err)
	}

	billingModel, upstreamModel := resolveOpenAICompatForwardModels(account, anthropicReq.Model, defaultMappedModel)
	upstreamModel = protocolExecutionResolvedModel(ctx, upstreamModel)
	billingModel = settleOpenAIBillingFromUpstream(billingModel, upstreamModel)
	if err := validateGPT61RawEffort(body, upstreamModel); err != nil {
		writeAnthropicError(c, http.StatusBadRequest, "invalid_request_error", err.Error())
		return nil, err
	}
	if openai.RequiresResponsesForToolCalls(upstreamModel) && len(anthropicReq.Tools) > 0 {
		return nil, s.rejectChatOnlyToolsRequiringResponses(upstreamModel, func(msg string) {
			writeAnthropicError(c, http.StatusBadRequest, "invalid_request_error", msg)
		})
	}
	chatReq.Model = upstreamModel
	if openai.IsGPT61SolModelSpelling(upstreamModel) || openai.GPT62ModelID(upstreamModel) != "" || openai.GPT63ModelID(upstreamModel) != "" {
		chatReq.Temperature = nil
		chatReq.TopP = nil
	}
	if err := applyKimiMessagesCacheTTL(c, account, upstreamModel, &anthropicReq, chatReq); err != nil {
		return nil, err
	}
	chatReq.ReasoningEffort = openAICompatAnthropicReasoningEffort(&anthropicReq, upstreamModel, chatReq.ReasoningEffort)
	chatReq.Stream = clientStream
	if clientStream {
		chatReq.StreamOptions = &apicompat.ChatStreamOptions{IncludeUsage: true}
	}

	chatBody, err := json.Marshal(chatReq)
	if err != nil {
		return nil, fmt.Errorf("marshal chat completions request: %w", err)
	}
	chatBody, err = shapeResponsesToChatToolsReasoningEffort(chatBody, upstreamModel)
	if err != nil {
		return nil, err
	}
	if normalizedBody, normalized := NormalizeGLMOpenAIReasoningEffort(chatBody, upstreamModel); normalized {
		chatBody = normalizedBody
	}
	var moonshotErr error
	chatBody, moonshotErr = applyMoonshotK3DynamicToolsShape(upstreamModel, chatBody)
	if moonshotErr != nil {
		return nil, rejectOpenAIInvalidParameter(c, moonshotErr)
	}
	chatBody, moonshotErr = applyMoonshotThinkingShape(c, account, upstreamModel, chatBody)
	if moonshotErr != nil {
		return nil, moonshotErr
	}
	if account.Platform == PlatformOpenAI {
		policyBody, changed, policyErr := ApplyOpenAIReasoningEffortPolicyFromContext(ctx, chatBody)
		if policyErr != nil {
			if IsReasoningEffortPolicyDenied(policyErr) {
				MarkOpsClientBusinessLimited(c, OpsClientBusinessLimitedReasonLocalPolicyDenied)
				writeAnthropicError(c, http.StatusForbidden, "forbidden_error", policyErr.Error())
			}
			return nil, policyErr
		}
		if changed {
			chatBody = policyBody
		}
	}
	if err := validateGPT61CompatRequest(chatBody, upstreamModel); err != nil {
		writeAnthropicError(c, http.StatusBadRequest, "invalid_request_error", err.Error())
		return nil, err
	}
	// Provider normalization and policy caps can both change the converted effort.
	// Use the final outbound value for usage logs and billing.
	reasoningEffort := extractOpenAIReasoningEffortFromBody(chatBody, upstreamModel, billingModel, originalModel)
	reasoningEffort = ApplyThinkingEnabledFallback(reasoningEffort, chatBody, upstreamModel)
	// Unlike forwardResponsesViaRawChatCompletions, applyOpenAIFastPolicyToBody
	// is intentionally skipped: Anthropic Messages bodies carry no OpenAI
	// service_tier, so the converted Chat Completions body never contains one
	// and the policy would always be a no-op on this path.

	// Ollama Cloud → DeepSeek 出站（chatReq.Model 已是模型映射后的 upstreamModel）：
	// 与 raw 路径同序——先归一化 request（历史 assistant 消息
	// reasoning_content → reasoning）、再 clamp max_tokens（>65535 → 65535）。
	// 官方 DeepSeek/glm 等未命中时字节级透传。
	chatBody = applyRawChatCompletionsReasoningCompatRequest(account, upstreamModel, chatBody)
	chatBody = clampOllamaCloudUpstreamMaxTokens(account, chatBody)
	// Keep the final outbound tier for usage-time reconciliation, matching
	// forwardResponsesViaRawChatCompletions.
	serviceTier := extractOpenAIServiceTierFromBody(chatBody)

	logger.L().Debug("openai messages: forwarding via raw chat completions",
		zap.Int64("account_id", account.ID),
		zap.String("original_model", originalModel),
		zap.String("billing_model", billingModel),
		zap.String("upstream_model", upstreamModel),
		zap.Bool("stream", clientStream),
	)

	// 3. Build and send upstream request via the shared CC pipeline
	apiKey, targetURL, err := s.resolveCCFallbackTarget(ctx, account)
	if err != nil {
		return nil, err
	}
	// 发送前记录最终映射模型（端点由 sendCCUpstreamRequest 统一记录），
	// 失败路径的错误日志才能带上真实的 account-mapped model。
	SetOpsUpstreamModel(c, upstreamModel)
	hwka := s.beginAnthropicClientHeaderWaitKeepalive(c, clientStream)
	resp, err := s.sendCCUpstreamRequest(ctx, c, account, targetURL, chatBody, clientStream, apiKey, account.GetOpenAIUserAgent(), "")
	hwka.stop()
	if err != nil {
		return nil, err
	}
	defer func() { _ = resp.Body.Close() }()

	// 4. Handle error responses
	if resp.StatusCode >= 400 {
		respBody, upstreamMsg := s.readOpenAIUpstreamError(resp)
		if foErr := s.failoverOpenAIUpstreamHTTPError(ctx, c, account, resp, respBody, upstreamMsg, upstreamModel); foErr != nil {
			return nil, foErr
		}
		// Non-failover error: return Anthropic-formatted error to client via the
		// shared compat handler (passthrough rules, ops recording, cyber_policy).
		return s.handleAnthropicErrorResponse(resp, c, account, billingModel)
	}

	// 5. Convert response
	if clientStream {
		return s.streamChatCompletionsAsAnthropic(c, resp, account, originalModel, billingModel, upstreamModel, reasoningEffort, serviceTier, startTime)
	}
	return s.bufferChatCompletionsAsAnthropic(c, resp, account, originalModel, billingModel, upstreamModel, reasoningEffort, serviceTier, startTime)
}

func (s *OpenAIGatewayService) bufferChatCompletionsAsAnthropic(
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
	ccResp, usage, cacheMeter, err := s.readCCUpstreamJSONResponse(c, resp, account, upstreamModel, writeAnthropicError)
	if err != nil {
		return nil, err
	}
	anthropicResp := apicompat.ChatCompletionsResponseToAnthropic(ccResp, compositeClientModel(c.Request.Context(), originalModel))
	if cc := cacheMeter.anthropicCacheCreation(); cc != nil && anthropicResp != nil {
		anthropicResp.Usage.CacheCreation = cc
	}

	if s.responseHeaderFilter != nil {
		responseheaders.WriteFilteredHeaders(c.Writer.Header(), resp.Header, s.responseHeaderFilter)
	}
	if cacheMeter != nil {
		cacheMeter.writeResponseHeaders()
	}
	c.Writer.Header().Set("Content-Type", "application/json")
	c.JSON(http.StatusOK, anthropicResp)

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

func (s *OpenAIGatewayService) streamChatCompletionsAsAnthropic(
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

	anthropicState := apicompat.NewChatCompletionsToAnthropicStreamState(compositeClientModel(c.Request.Context(), originalModel))
	cacheMeter := newKimiCacheWriteMeter(c, account, upstreamModel)
	outputStage := newMessagesChatAnthropicOutputStage(s, c, resp.Header, cacheMeter)

	// 与 responses 兄弟不同：客户端断开后仍继续做事件转换（喂 anthropicState），
	// 仅跳过写出，保证 finalize 阶段的 usage 汇总不受断开影响。
	emitChunk := func(chunk *apicompat.ChatCompletionsChunk) {
		// CC chunk → Anthropic events (direct, single state machine)
		anthropicEvents := apicompat.ChatCompletionsChunkToAnthropicEvents(chunk, anthropicState)
		outputStage.Emit(anthropicEvents)
	}

	scan := s.scanCCStream(c, resp, account, upstreamModel, "openai messages chat fallback", requestID, startTime, emitChunk, cacheMeter)
	usage := scan.Usage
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
			scan.Err = s.handleChatStreamFailure(c, resp, account, inBand.payload, outputStage.semanticOutputReleased, upstreamModel)
			var failover *UpstreamFailoverError
			if !errors.As(scan.Err, &failover) {
				if !outputStage.ClientDisconnected() {
					message := extractOpenAISSEErrorMessage(inBand.payload)
					status, kind := openAIStreamFailedClientResponse(inBand.payload, message, "api_error")
					if outputStage.semanticOutputReleased {
						_, _ = fmt.Fprint(c.Writer, buildAnthropicStreamErrorSSE(kind, message, inBand.payload))
						c.Writer.Flush()
					} else {
						payload, _ := json.Marshal(gin.H{"type": "error", "error": openAIClientErrorBody(kind, message, inBand.payload)})
						tkWriteAnthropicErrorResponse(c, status, kind, message, payload)
					}
				}
				if synthesized && origErr != nil {
					scan.Err = fmt.Errorf("%w: %w", scan.Err, origErr)
				}
			}
		}
		// Broken upstream read: skip finalization so no synthetic message_stop
		// masks the truncation, and surface the error to flag usage incomplete
		// (mirrors forwardResponsesViaRawChatCompletions).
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
			Stream:                        true,
			Duration:                      time.Since(startTime),
			FirstTokenMs:                  scan.FirstTokenMs,
			ClientDisconnect:              outputStage.ClientDisconnected(),
		}, fmt.Errorf("stream usage incomplete: %w", scan.Err)
	}

	if failoverErr := outputStage.Finalize(anthropicState, usage, account, requestID); failoverErr != nil {
		return nil, failoverErr
	}
	if !scan.SawDone {
		logCCStreamMissingDoneSentinel("openai messages chat fallback", requestID)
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
		Stream:                        true,
		Duration:                      time.Since(startTime),
		FirstTokenMs:                  scan.FirstTokenMs,
		ClientDisconnect:              outputStage.ClientDisconnected(),
	}, nil
}
