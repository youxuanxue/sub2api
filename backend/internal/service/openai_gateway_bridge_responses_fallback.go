package service

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"runtime/debug"
	"strings"
	"time"

	newapitypes "github.com/QuantumNous/new-api/types"
	"github.com/Wei-Shaw/sub2api/internal/apipath"
	newapiintegration "github.com/Wei-Shaw/sub2api/internal/integration/newapi"
	"github.com/Wei-Shaw/sub2api/internal/pkg/apicompat"
	"github.com/Wei-Shaw/sub2api/internal/pkg/logger"
	"github.com/Wei-Shaw/sub2api/internal/pkg/openai"
	"github.com/Wei-Shaw/sub2api/internal/relay/bridge"
	"github.com/gin-gonic/gin"
	"github.com/tidwall/gjson"
	"github.com/tidwall/sjson"
	"go.uber.org/zap"
)

var newAPIResponsesChatFallbackErrorPatterns = []string{
	"not supported",
	"unsupported model",
	"stream mode",
	"enable_thinking",
	"invalid model",
	"convert request failed",
}

func isNewAPIResponsesConvertNotImplemented(apiErr *newapitypes.NewAPIError) bool {
	if apiErr == nil || apiErr.GetErrorCode() != newapitypes.ErrorCodeConvertRequestFailed {
		return false
	}
	msg := strings.ToLower(strings.TrimSpace(apiErr.Error()))
	return strings.Contains(msg, "not implemented")
}

func shouldFallbackNewAPIResponsesToChat(apiErr *newapitypes.NewAPIError) bool {
	if isNewAPIResponsesConvertNotImplemented(apiErr) {
		return true
	}
	if apiErr == nil {
		return false
	}
	msg := strings.ToLower(strings.TrimSpace(apiErr.Error()))
	if msg == "" {
		return false
	}
	has4xxHint := strings.Contains(msg, "400") || strings.Contains(msg, "404") || strings.Contains(msg, "status code: 4")
	for _, pat := range newAPIResponsesChatFallbackErrorPatterns {
		if !strings.Contains(msg, pat) {
			continue
		}
		if has4xxHint || pat == "convert request failed" || isNewAPIResponsesChatFallbackSemanticPattern(pat) {
			return true
		}
	}
	return false
}

func isNewAPIResponsesChatFallbackSemanticPattern(pat string) bool {
	switch pat {
	case "unsupported model", "not supported", "stream mode", "enable_thinking", "invalid model":
		return true
	default:
		return false
	}
}

func isNewAPIResponsesProactiveChatFallbackModel(model string) bool {
	model = strings.TrimSpace(strings.ToLower(model))
	if model == "" {
		return false
	}
	if isNewAPIResponsesChatFallbackStreamModel(model) {
		return true
	}
	if strings.HasPrefix(model, "glm-") {
		return true
	}
	if strings.HasPrefix(model, "qwen") || strings.HasPrefix(model, "doubao-") {
		return true
	}
	// Moonshot/Kimi K3 supplies (incl. Volc-compatible aliases) speak Chat
	// Completions; proactive fallback avoids adaptor Responses attempts that
	// surface as missing-messages 400s.
	if strings.HasPrefix(model, "kimi") || strings.HasPrefix(model, "moonshot") ||
		model == "k3" || strings.HasPrefix(model, "k3-") {
		return true
	}
	return false
}

func isNewAPIQwen3Model(model string) bool {
	model = strings.TrimSpace(strings.ToLower(model))
	return !isNewAPIResponsesQwen37PreviewVariant(model) &&
		(strings.HasPrefix(model, "qwen3-") || strings.HasPrefix(model, "qwen3."))
}

func normalizeNewAPIQwenNonStreamingPayload(model string, payload map[string]any) {
	if payload == nil {
		return
	}
	model = strings.TrimSpace(strings.ToLower(model))
	// Thinking-required variants must keep enable_thinking=true (and stream);
	// never coerce them to the generic Qwen3 non-streaming false default.
	if isNewAPIResponsesQwenStreamThinkingVariant(model) {
		return
	}
	if !isNewAPIQwen3Model(model) {
		return
	}
	if stream, _ := payload["stream"].(bool); stream {
		return
	}
	payload["enable_thinking"] = false
}

// applyNewAPIQwenNonStreamingShape normalizes Qwen chat bodies for DashScope:
// thinking-required variants force stream=true + enable_thinking=true; other
// Qwen3 non-streaming calls force enable_thinking=false (upstream 400 otherwise).
func applyNewAPIQwenNonStreamingShape(model string, body []byte) []byte {
	if len(body) == 0 {
		return body
	}
	model = strings.TrimSpace(strings.ToLower(model))
	if isNewAPIResponsesQwenStreamThinkingVariant(model) {
		return applyNewAPIQwenStreamThinkingShape(body)
	}
	if !isNewAPIQwen3Model(model) || gjson.GetBytes(body, "stream").Bool() {
		return body
	}
	shaped, err := sjson.SetBytes(body, "enable_thinking", false)
	if err != nil {
		return body
	}
	return shaped
}

func applyNewAPIQwenStreamThinkingShape(body []byte) []byte {
	shaped, err := sjson.SetBytes(body, "stream", true)
	if err != nil {
		return body
	}
	shaped, err = sjson.SetBytes(shaped, "enable_thinking", true)
	if err != nil {
		return body
	}
	return shaped
}

func applyNewAPIResponsesChatFallbackShape(model string, chatBody []byte) []byte {
	trimmedModel := strings.TrimSpace(strings.ToLower(model))
	if trimmedModel == "" || len(chatBody) == 0 {
		return chatBody
	}

	requiresStream := isNewAPIResponsesChatFallbackStreamModel(trimmedModel)
	requiresThinking := isNewAPIResponsesQwenStreamThinkingVariant(trimmedModel)
	isQwen3 := isNewAPIQwen3Model(trimmedModel)
	if !requiresStream && !requiresThinking && !isQwen3 {
		return chatBody
	}

	var payload map[string]any
	if err := json.Unmarshal(chatBody, &payload); err != nil {
		return chatBody
	}

	if requiresStream {
		payload["stream"] = true
	}
	if requiresThinking {
		payload["enable_thinking"] = true
	}
	normalizeNewAPIQwenNonStreamingPayload(trimmedModel, payload)

	shaped, err := json.Marshal(payload)
	if err != nil {
		return chatBody
	}
	return shaped
}

func chatFallbackUpstreamRequiresStream(chatBody []byte) bool {
	if len(chatBody) == 0 {
		return false
	}
	return gjson.GetBytes(chatBody, "stream").Bool()
}

func ensureNewAPIChatFallbackStreamOptions(chatBody []byte) []byte {
	if !chatFallbackUpstreamRequiresStream(chatBody) {
		return chatBody
	}
	if gjson.GetBytes(chatBody, "stream_options.include_usage").Bool() {
		return chatBody
	}

	var payload map[string]any
	if err := json.Unmarshal(chatBody, &payload); err != nil {
		return chatBody
	}
	payload["stream_options"] = map[string]any{"include_usage": true}
	shaped, err := json.Marshal(payload)
	if err != nil {
		return chatBody
	}
	return shaped
}

func isNewAPIResponsesChatFallbackStreamModel(model string) bool {
	return model == "glm-4.5" ||
		model == "glm-4.5-air" ||
		isNewAPIResponsesQwenStreamThinkingVariant(model)
}

func isNewAPIResponsesQwenStreamThinkingVariant(model string) bool {
	return isNewAPIResponsesQwen37PreviewVariant(model) || model == "qwen3.8-2.4t-a95b"
}

func isNewAPIResponsesQwen37PreviewVariant(model string) bool {
	return model == "qwen3.7-max-preview" || model == "qwen3.7-max-2026-05-17"
}

func (s *OpenAIGatewayService) forwardResponsesViaNewAPIBridgeChatCompletions(
	ctx context.Context,
	c *gin.Context,
	account *Account,
	body []byte,
	in bridge.ChannelContextInput,
) (*OpenAIForwardResult, error) {
	startTime := time.Now()
	if c == nil {
		return nil, fmt.Errorf("nil gin context")
	}

	var responsesReq apicompat.ResponsesRequest
	if err := json.Unmarshal(body, &responsesReq); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{
			"error": gin.H{
				"type":    "invalid_request_error",
				"message": "Failed to parse request body",
			},
		})
		return nil, fmt.Errorf("parse responses request: %w", err)
	}

	originalModel := strings.TrimSpace(responsesReq.Model)
	if originalModel == "" {
		c.JSON(http.StatusBadRequest, gin.H{
			"error": gin.H{
				"type":    "invalid_request_error",
				"message": "model is required",
			},
		})
		return nil, fmt.Errorf("missing model in request")
	}

	billingModel, upstreamModel := resolveOpenAICompatForwardModels(account, originalModel, "")
	if openai.RequiresResponsesForToolCalls(upstreamModel) {
		effectiveTools, toolErr := apicompat.EffectiveResponsesTools(&responsesReq)
		if toolErr == nil && len(effectiveTools) > 0 {
			return nil, s.rejectChatOnlyToolsRequiringResponses(upstreamModel, func(msg string) {
				writeOpenAIResponsesFallbackError(c, http.StatusBadRequest, "invalid_request_error", msg)
			})
		}
	}
	// When protocolrouter plans ProtocolChatCompletions directly on a NewAPI
	// account (e.g. account 139 tokensea), ForwardAsResponsesDispatched delegates
	// to Forward (skipping its ingress downgrade) and Forward skips account.IsOpenAI().
	// Apply the explicit none/minimal -> low downgrade here before conversion so
	// Codex CLI 0.177/0.178 reasoning=none requests on GPT-6.1/6.2/6.3 never leak
	// an unsupported "none" effort to the upstream.
	if downgraded, changed, downgradeErr := downgradeResponsesReasoningNoneToLow(body, upstreamModel); downgradeErr != nil {
		return nil, downgradeErr
	} else if changed {
		body = downgraded
		if err := json.Unmarshal(body, &responsesReq); err != nil {
			return nil, fmt.Errorf("parse downgraded responses request: %w", err)
		}
	}

	clientStream := responsesReq.Stream
	reasoningEffort := extractOpenAIReasoningEffortFromBody(body, originalModel)
	serviceTier := extractOpenAIServiceTierFromBody(body)

	chatReq, err := apicompat.ResponsesToChatCompletionsRequest(&responsesReq)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{
			"error": gin.H{
				"type":    "invalid_request_error",
				"message": err.Error(),
			},
		})
		return nil, fmt.Errorf("convert responses to chat completions: %w", err)
	}

	reasoningEffort = ApplyThinkingEnabledFallback(reasoningEffort, body, billingModel)
	chatReq.Model = upstreamModel
	if openai.GPT62ModelID(upstreamModel) != "" || openai.GPT63ModelID(upstreamModel) != "" {
		chatReq.Temperature = nil
		chatReq.TopP = nil
	}
	if clientStream {
		chatReq.StreamOptions = &apicompat.ChatStreamOptions{IncludeUsage: true}
	}

	chatBody, err := marshalOpenAIUpstreamJSON(chatReq)
	if err != nil {
		return nil, fmt.Errorf("marshal bridge chat fallback request: %w", err)
	}
	// Responses clients send reasoning.effort=<level> together with function
	// tools. After converting to Chat Completions, OpenAI rejects that combo on
	// the Sol/Luna families unless effort is none. The raw-Chat and
	// Messages-chat fallback paths already pin this; this NewAPI bridge path
	// must do the same (prod 2026-12-16 account 139 gpt-6.1-sol 400s).
	var shapedErr error
	shapedBody, shapedErr := shapeResponsesToChatToolsReasoningEffort(chatBody, upstreamModel)
	if shapedErr != nil {
		return nil, shapedErr
	}
	if !bytes.Equal(shapedBody, chatBody) {
		chatBody = shapedBody
		// Re-read the final outbound effort so usage logs and billing reflect
		// the none we just pinned rather than the client's original level.
		reasoningEffort = extractOpenAIReasoningEffortFromBody(chatBody, upstreamModel)
	}
	chatBody = applyNewAPIResponsesChatFallbackShape(upstreamModel, chatBody)
	chatBody = applyNewAPIAliFixedSamplingShape(upstreamModel, chatBody)
	var shapeErr error
	chatBody, shapeErr = applyMoonshotK3DynamicToolsShape(upstreamModel, chatBody)
	if shapeErr != nil {
		return nil, rejectOpenAIInvalidParameter(c, shapeErr)
	}
	chatBody, shapeErr = applyMoonshotThinkingShape(c, account, upstreamModel, chatBody)
	if shapeErr != nil {
		return nil, shapeErr
	}
	chatBody = ensureNewAPIChatFallbackStreamOptions(chatBody)
	upstreamStream := chatFallbackUpstreamRequiresStream(chatBody)
	chatBody = applyStickyToNewAPIBridge(ctx, c, s.settingService, account, chatBody, upstreamModel)
	chatBody, err = normalizeBridgeChatProviderRequest(account, in, chatBody)
	if err != nil {
		if !writeChatProviderRequestError(c, err) {
			writeChatCompletionsError(c, http.StatusBadRequest, "invalid_request_error", err.Error())
		}
		return nil, err
	}
	if resolveMoonshotThinkingFamily(upstreamModel) == moonshotThinkingK3 {
		reasoningEffort = extractOpenAIReasoningEffortFromBody(chatBody, upstreamModel)
	}
	if serviceTier == nil {
		serviceTier = extractOpenAIServiceTierFromBody(chatBody)
	}

	logger.L().Debug("openai responses: forwarding newapi bridge via chat completions",
		zap.Int64("account_id", account.ID),
		zap.Int("channel_type", account.ChannelType),
		zap.String("original_model", originalModel),
		zap.String("billing_model", billingModel),
		zap.String("upstream_model", upstreamModel),
		zap.Bool("stream", clientStream),
	)
	var buf bytes.Buffer
	captureWriter := newBridgeCaptureWriter(&buf)
	origWriter := c.Writer
	origPath := ""
	if c.Request != nil && c.Request.URL != nil {
		origPath = c.Request.URL.Path
	}

	var dispatchPanic any
	var out *bridge.DispatchOutcome
	var apiErr *newapitypes.NewAPIError
	func() {
		defer func() {
			c.Writer = origWriter
			if c.Request != nil && c.Request.URL != nil {
				c.Request.URL.Path = origPath
			}
			if r := recover(); r != nil {
				dispatchPanic = r
				logger.L().Error("openai_gateway.bridge_responses_chat_fallback_panic",
					zap.Int64("account_id", account.ID),
					zap.Int("channel_type", account.ChannelType),
					zap.String("panic", fmt.Sprintf("%v", r)),
					zap.String("stack", string(debug.Stack())),
				)
			}
		}()
		c.Writer = captureWriter
		if c.Request != nil && c.Request.URL != nil {
			c.Request.URL.Path = apipath.ChatCompletions
		}
		out, apiErr = dispatchNewAPIChatCompletions(ctx, c, in, chatBody)
	}()

	if dispatchPanic != nil {
		c.JSON(http.StatusBadGateway, gin.H{"error": gin.H{"type": "api_error", "message": "Bridge dispatch panicked"}})
		return nil, fmt.Errorf("bridge chat fallback dispatch panic: %v", dispatchPanic)
	}
	if apiErr != nil {
		logger.L().Info("openai_gateway.newapi_bridge_dispatch",
			zap.String("endpoint", "responses_via_chat_completions"),
			zap.Int("channel_type", account.ChannelType),
			zap.String("bridge_path", "newapi_adaptor_error"),
			zap.Int64("account_id", account.ID),
		)
		ctx = tkWithBridgePenaltyBodyModel(ctx, chatBody)
		return nil, s.tkWrapBridgeRelayErrorWithPenalty(ctx, c, account, apiErr)
	}
	if captureWriter.statusCode >= 400 {
		statusCode := captureWriter.statusCode
		if statusCode < 400 || statusCode > 599 {
			statusCode = http.StatusBadGateway
		}
		contentType := strings.TrimSpace(captureWriter.header.Get("Content-Type"))
		if contentType != "" && buf.Len() > 0 {
			c.Data(statusCode, contentType, buf.Bytes())
		} else {
			c.JSON(statusCode, gin.H{"error": gin.H{"type": "api_error", "message": "Bridge fallback upstream returned error"}})
		}
		return nil, fmt.Errorf("bridge chat fallback upstream error (status %d)", captureWriter.statusCode)
	}
	if out == nil {
		c.JSON(http.StatusBadGateway, gin.H{"error": gin.H{"type": "api_error", "message": "Bridge fallback returned no result"}})
		return nil, fmt.Errorf("bridge chat fallback returned nil outcome")
	}

	bridgeUpstream := strings.TrimSpace(out.UpstreamModel)
	if bridgeUpstream == "" {
		bridgeUpstream = out.Model
	}
	resp := &http.Response{
		StatusCode: captureWriter.statusCode,
		Header:     captureWriter.header.Clone(),
		Body:       io.NopCloser(bytes.NewReader(buf.Bytes())),
	}
	customTools := map[string]bool(nil)
	functionTools := map[string]bool(nil)
	toolSearch := false
	namespaceTools := map[string]apicompat.NamespacedToolName(nil)
	if effectiveTools, toolsErr := apicompat.EffectiveResponsesTools(&responsesReq); toolsErr == nil {
		customTools = apicompat.CustomToolNames(effectiveTools)
		functionTools = apicompat.FunctionToolNames(effectiveTools)
		toolSearch = apicompat.HasToolSearchTool(effectiveTools)
		namespaceTools = apicompat.NamespaceToolNames(effectiveTools)
	}

	var result *OpenAIForwardResult
	var handleErr error
	switch {
	case clientStream:
		result, handleErr = s.streamChatCompletionsAsResponses(
			c, resp, account, originalModel, customTools, functionTools, toolSearch, namespaceTools, billingModel, bridgeUpstream, reasoningEffort, serviceTier, startTime)
	case upstreamStream && (out.Stream || strings.Contains(resp.Header.Get("Content-Type"), "text/event-stream")):
		result, handleErr = s.bufferStreamChatCompletionsAsResponses(
			c, resp, account, originalModel, billingModel, bridgeUpstream, reasoningEffort, serviceTier, startTime)
	default:
		result, handleErr = s.bufferChatCompletionsAsResponses(
			c, resp, account, originalModel, customTools, functionTools, toolSearch, namespaceTools, billingModel, bridgeUpstream, reasoningEffort, serviceTier, startTime)
	}
	if handleErr == nil && result != nil {
		if out.Usage != nil || out.ImageUsage != nil {
			forwardUsage := openAIUsageFromNewAPIDTO(out.Usage)
			mergeBridgeImageUsage(&forwardUsage, out.ImageUsage)
			result.Usage = forwardUsage
		}
		result.EnableThinking = tkThinkingModeActiveFromBody(body)
	}
	return result, handleErr
}

// Token Plan supports buffered thinking. DashScope's historical non-streaming
// workaround must not disable an explicitly requested reasoning effort there.
func applyNewAPIQwenAccountShape(account *Account, model string, body []byte) []byte {
	if account == nil || !newapiintegration.IsAliTokenPlanBaseURL(account.ChannelType, account.GetBaseURL()) || !isNewAPIQwen3Model(model) {
		return applyNewAPIQwenNonStreamingShape(model, body)
	}
	if gjson.GetBytes(body, "enable_thinking").Exists() {
		return body // Explicit provider settings retain the client's semantics.
	}
	effort := strings.TrimSpace(gjson.GetBytes(body, "reasoning_effort").String())
	if effort != "" {
		shaped, err := sjson.SetBytes(body, "enable_thinking", effort != "none")
		if err == nil {
			return shaped
		}
		return body
	}
	choice := gjson.GetBytes(body, "tool_choice")
	if choice.String() == "required" || choice.Get("type").String() == "function" {
		// No thinking was requested: honor the forced tool instead of implicitly
		// enabling the upstream default that cannot coexist with forced choice.
		shaped, err := sjson.SetBytes(body, "enable_thinking", false)
		if err == nil {
			return shaped
		}
	}
	return body
}
