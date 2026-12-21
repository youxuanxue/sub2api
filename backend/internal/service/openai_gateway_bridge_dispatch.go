package service

import (
	"context"
	"fmt"
	"net/http"
	"strings"

	newapitypes "github.com/QuantumNous/new-api/types"
	"github.com/Wei-Shaw/sub2api/internal/engine/protocolrouter"
	"github.com/Wei-Shaw/sub2api/internal/pkg/logger"
	"github.com/Wei-Shaw/sub2api/internal/pkg/openai"
	"github.com/Wei-Shaw/sub2api/internal/relay/bridge"
	"github.com/gin-gonic/gin"
	"github.com/tidwall/gjson"
	"go.uber.org/zap"
)

var (
	dispatchNewAPIChatCompletions = bridge.DispatchChatCompletions
	dispatchNewAPIResponses       = bridge.DispatchResponses
)

// ShouldDispatchToNewAPIBridge reports whether this OpenAI-gateway request should use the New API adaptor path.
func (s *OpenAIGatewayService) ShouldDispatchToNewAPIBridge(account *Account, endpoint string) bool {
	// Agent Plan uses its own API root for text and media. The new-api adaptor
	// appends a PAYG suffix and drops multimodal embedding usage details.
	if isNewAPIVolcEngineAgentPlanAccount(account) &&
		(endpoint == BridgeEndpointChatCompletions || endpoint == BridgeEndpointResponses ||
			endpoint == BridgeEndpointEmbeddings || endpoint == BridgeEndpointImages) {
		return false
	}
	// Qianfan Token Plan Person uses /v2/tokenplan/personal/* — the BaiduV2
	// adaptor would append /v2/chat/completions and miss the plan root.
	if isNewAPIQianfanTokenPlanAccount(account) &&
		(endpoint == BridgeEndpointChatCompletions || endpoint == BridgeEndpointResponses) {
		return false
	}
	var st *SettingService
	if s != nil {
		st = s.settingService
	}
	return accountUsesNewAPIAdaptorBridge(st, account, endpoint)
}

// ForwardAsChatCompletionsDispatched is the Tier1 bridge boundary for /chat/completions in OpenAI gateway.
func (s *OpenAIGatewayService) ForwardAsChatCompletionsDispatched(
	ctx context.Context,
	c *gin.Context,
	account *Account,
	body []byte,
	promptCacheKey string,
	defaultMappedModel string,
) (result *OpenAIForwardResult, resultErr error) {
	ctx, finishAttempt, beginErr := s.beginCandidateChatAttempt(ctx, c, account, body)
	if beginErr != nil {
		return nil, beginErr
	}
	if finishAttempt != nil {
		defer func() { result, resultErr = finishAttempt(result, resultErr) }()
	}
	if target, planned := protocolExecutionTarget(ctx); planned && target != protocolrouter.ProtocolChatCompletions {
		return s.ForwardAsChatCompletions(ctx, c, account, body, promptCacheKey, defaultMappedModel)
	}
	if !s.ShouldDispatchToNewAPIBridge(account, BridgeEndpointChatCompletions) {
		return s.ForwardAsChatCompletions(ctx, c, account, body, promptCacheKey, defaultMappedModel)
	}
	// Clients may POST Responses-shaped bodies (`input`, no `messages`) to
	// /v1/chat/completions. Convert before the Chat Completions adaptor so
	// upstreams that only accept `messages` do not 400.
	if isResponsesShapedChatBody(body) {
		converted, convertErr := s.convertResponsesShapedChatBody(body)
		if convertErr != nil {
			return nil, convertErr
		}
		body = converted
	}
	// Sticky routing for newapi bridge: derive a key (or accept client-sent one),
	// inject prompt_cache_key into body AND set X-Session-Id header on the gin
	// request so GLM-style adaptors can pick it up. See docs/approved/sticky-routing.md.
	body = applyStickyToNewAPIBridge(ctx, c, s.settingService, account, body, "")
	if !protocolExecutionBound(ctx) {
		body = rewriteNewAPIBridgeBodyModel(account, body, defaultMappedModel)
	}
	auth := bridgeAuthFromGin(c)
	body, in, err := bindProtocolPlanToNewAPIBridge(ctx, account, body, auth.UserID, auth.GroupName, newapitypes.RelayFormatOpenAI)
	if err != nil {
		return nil, err
	}
	body = applyNewAPIQwenAccountShape(account, gjson.GetBytes(body, "model").String(), body)
	bridgeModel := gjson.GetBytes(body, "model").String()
	body = applyNewAPIAliFixedSamplingShape(bridgeModel, body)
	var shapeErr error
	body, shapeErr = applyMoonshotK3DynamicToolsShape(bridgeModel, body)
	if shapeErr != nil {
		return nil, rejectOpenAIInvalidParameter(c, shapeErr)
	}
	body, shapeErr = applyMoonshotThinkingShape(c, account, bridgeModel, body)
	if shapeErr != nil {
		return nil, shapeErr
	}
	body = applyNVIDIABuildChatTokenLimit(account, body)
	body, err = normalizeBridgeChatProviderRequest(account, in, body)
	if err != nil {
		if !writeChatProviderRequestError(c, err) {
			writeChatCompletionsError(c, http.StatusBadRequest, "invalid_request_error", err.Error())
		}
		return nil, err
	}
	bridgeModel = gjson.GetBytes(body, "model").String()
	body, err = shapeOpenAIChatToolsReasoningEffort(body, bridgeModel)
	if err != nil {
		return nil, err
	}
	if openai.RequiresResponsesForToolCalls(bridgeModel) && chatBodyHasFunctionTools(body) {
		return nil, s.rejectChatOnlyToolsRequiringResponses(bridgeModel, func(msg string) {
			writeChatCompletionsError(c, http.StatusBadRequest, "invalid_request_error", msg)
		})
	}
	// Normalize thinking/Opus 5.5 temperature here; do not validateClaude55Request
	// first — that would reject Sonnet/Haiku non-1 temperature before the pin.
	body = applyNewAPIAnthropicThinkingTemperature(account, bridgeModel, body)
	if strings.TrimSpace(in.APIKey) == "" {
		return nil, &NewAPIRelayError{Err: errBridgeMissingCredential("api_key")}
	}
	in.BoundedChatAttempt = finishAttempt != nil
	originalWriter := c.Writer
	costWriter := &bridgeUsageCostWriter{ResponseWriter: originalWriter, stream: gjson.GetBytes(body, "stream").Bool()}
	c.Writer = costWriter
	defer func() {
		// Errors/panics must not strand bytes held for successful settlement.
		_, _ = costWriter.finish(nil)
		c.Writer = originalWriter
	}()
	out, apiErr := dispatchNewAPIChatCompletions(ctx, c, in, body)
	if apiErr != nil {
		if attempt, _ := ctx.Value(candidateChatAttemptKey{}).(*candidateChatAttempt); attempt != nil {
			if cause := context.Cause(attempt.ctx); cause != nil {
				return nil, cause
			}
			if !attempt.started && (apiErr.GetErrorCode() == newapitypes.ErrorCodeDoRequestFailed || apiErr.GetErrorCode() == newapitypes.ErrorCodeReadResponseBodyFailed) {
				return nil, &UpstreamFailoverError{StatusCode: http.StatusBadGateway, Scope: GatewayFailureScopeAccount, Reason: "upstream_transport_failure"}
			}
		}
		logger.L().Info("openai_gateway.newapi_bridge_dispatch",
			zap.String("endpoint", BridgeEndpointChatCompletions),
			zap.Int("channel_type", account.ChannelType),
			zap.String("bridge_path", "newapi_adaptor_error"),
			zap.Int64("account_id", account.ID),
		)
		ctx = withTempUnschedulableModel(ctx, []string{bridgeModel})
		return nil, s.tkWrapBridgeRelayErrorWithPenalty(ctx, c, account, apiErr)
	}
	logger.L().Info("openai_gateway.newapi_bridge_dispatch",
		zap.String("endpoint", BridgeEndpointChatCompletions),
		zap.Int("channel_type", account.ChannelType),
		zap.String("bridge_path", "newapi_adaptor"),
		zap.String("adaptor_relay_format", bridge.DescribeRelayFormat(out.AdaptorRelayFmt)),
		zap.Int("adaptor_api_type", out.AdaptorAPIType),
		zap.Int64("account_id", account.ID),
	)
	upstreamModel := strings.TrimSpace(out.UpstreamModel)
	if upstreamModel == "" {
		upstreamModel = out.Model
	}
	forwardUsage := openAIUsageFromNewAPIDTO(out.Usage)
	mergeBridgeImageUsage(&forwardUsage, out.ImageUsage)
	result = &OpenAIForwardResult{
		Model:                out.Model,
		UpstreamModel:        upstreamModel,
		Stream:               out.Stream,
		Duration:             out.Duration,
		FirstTokenMs:         out.FirstTokenMs,
		bridgeTTFTShadowOnly: true,
		Usage:                forwardUsage,
		ImageCount:           out.ImageCount,
		EnableThinking:       tkThinkingModeActiveFromBody(body),
	}
	result.UpstreamHeaders = out.UpstreamHeaders
	result.PrecomputedCost, err = costWriter.finish(func() *CostBreakdown {
		if out.Usage == nil && out.ImageUsage == nil {
			return nil
		}
		return s.previewOpenAIClientUsageCost(ctx, c, account, result)
	})
	return result, err
}

// dispatchNewAPIAccountTestChatCompletions is the admin account-test probe for newapi; it must
// stay in this file so preflight’s bridge.Dispatch* boundary rule remains satisfied.
func dispatchNewAPIAccountTestChatCompletions(
	ctx context.Context,
	c *gin.Context,
	account *Account,
	body []byte,
) error {
	body = rewriteNewAPIBridgeBodyModel(account, body, "")
	bridgeModel := gjson.GetBytes(body, "model").String()
	body = applyNewAPIAliFixedSamplingShape(bridgeModel, body)
	var shapeErr error
	body, shapeErr = applyMoonshotK3DynamicToolsShape(bridgeModel, body)
	if shapeErr != nil {
		return rejectOpenAIInvalidParameter(c, shapeErr)
	}
	body, shapeErr = applyMoonshotThinkingShape(c, account, bridgeModel, body)
	if shapeErr != nil {
		return shapeErr
	}
	body = applyNVIDIABuildChatTokenLimit(account, body)
	in := newAPIBridgeChannelInputForBody(account, 0, "", body)
	var err error
	body, err = normalizeBridgeChatProviderRequest(account, in, body)
	if err != nil {
		return err
	}
	if strings.TrimSpace(in.APIKey) == "" {
		return &NewAPIRelayError{Err: errBridgeMissingCredential("api_key")}
	}
	_, apiErr := dispatchNewAPIChatCompletions(ctx, c, in, body)
	if apiErr != nil {
		return &NewAPIRelayError{Err: apiErr}
	}
	return nil
}

// ForwardAsResponsesDispatched is the Tier1 bridge boundary for /responses in OpenAI gateway.
func (s *OpenAIGatewayService) ForwardAsResponsesDispatched(
	ctx context.Context,
	c *gin.Context,
	account *Account,
	body []byte,
) (*OpenAIForwardResult, error) {
	if target, planned := protocolExecutionTarget(ctx); planned && target != protocolrouter.ProtocolResponses {
		return s.Forward(ctx, c, account, body)
	}
	if !s.ShouldDispatchToNewAPIBridge(account, BridgeEndpointResponses) {
		return s.Forward(ctx, c, account, body)
	}
	body = applyStickyToNewAPIBridge(ctx, c, s.settingService, account, body, "")
	if !protocolExecutionBound(ctx) {
		body = rewriteNewAPIBridgeBodyModel(account, body, "")
	}
	auth := bridgeAuthFromGin(c)
	body, in, err := bindProtocolPlanToNewAPIBridge(ctx, account, body, auth.UserID, auth.GroupName, newapitypes.RelayFormatOpenAIResponses)
	if err != nil {
		return nil, err
	}
	if strings.TrimSpace(in.APIKey) == "" {
		return nil, &NewAPIRelayError{Err: errBridgeMissingCredential("api_key")}
	}
	requestedModel := strings.TrimSpace(gjson.GetBytes(body, "model").String())
	// NewAPI Responses bridge: a Codex client sending reasoning.effort=none on a
	// model whose Responses endpoint rejects it (GPT-6.1/6.2-sol, 6.2/6.3-astra)
	// gets a 400 upstream (prod 2026-12-16). Downgrade to low before dispatch.
	// The Chat fallback below re-pins none when function tools are present.
	if downgraded, changed, downgradeErr := downgradeResponsesReasoningNoneToLow(body, requestedModel); downgradeErr != nil {
		return nil, downgradeErr
	} else if changed {
		body = downgraded
	}
	if !protocolExecutionBound(ctx) && isNewAPIResponsesProactiveChatFallbackModel(requestedModel) {
		logger.L().Info("openai_gateway.newapi_bridge_dispatch",
			zap.String("endpoint", BridgeEndpointResponses),
			zap.Int("channel_type", account.ChannelType),
			zap.String("bridge_path", "newapi_responses_chat_fallback_proactive"),
			zap.String("model", requestedModel),
			zap.Int64("account_id", account.ID),
		)
		return s.forwardResponsesViaNewAPIBridgeChatCompletions(ctx, c, account, body, in)
	}
	out, apiErr := dispatchNewAPIResponses(ctx, c, in, body)
	if apiErr != nil {
		if !protocolExecutionBound(ctx) && shouldFallbackNewAPIResponsesToChat(apiErr) {
			logger.L().Info("openai_gateway.newapi_bridge_dispatch",
				zap.String("endpoint", BridgeEndpointResponses),
				zap.Int("channel_type", account.ChannelType),
				zap.String("bridge_path", "newapi_responses_chat_fallback"),
				zap.Int64("account_id", account.ID),
			)
			return s.forwardResponsesViaNewAPIBridgeChatCompletions(ctx, c, account, body, in)
		}
		logger.L().Info("openai_gateway.newapi_bridge_dispatch",
			zap.String("endpoint", BridgeEndpointResponses),
			zap.Int("channel_type", account.ChannelType),
			zap.String("bridge_path", "newapi_adaptor_error"),
			zap.Int64("account_id", account.ID),
		)
		ctx = withTempUnschedulableModel(ctx, []string{requestedModel})
		return nil, s.tkWrapBridgeRelayErrorWithPenalty(ctx, c, account, apiErr)
	}
	logger.L().Info("openai_gateway.newapi_bridge_dispatch",
		zap.String("endpoint", BridgeEndpointResponses),
		zap.Int("channel_type", account.ChannelType),
		zap.String("bridge_path", "newapi_adaptor"),
		zap.String("adaptor_relay_format", bridge.DescribeRelayFormat(out.AdaptorRelayFmt)),
		zap.Int("adaptor_api_type", out.AdaptorAPIType),
		zap.Int64("account_id", account.ID),
	)
	upstreamModel := strings.TrimSpace(out.UpstreamModel)
	if upstreamModel == "" {
		upstreamModel = out.Model
	}
	forwardUsage := openAIUsageFromNewAPIDTO(out.Usage)
	mergeBridgeImageUsage(&forwardUsage, out.ImageUsage)
	result := &OpenAIForwardResult{
		Model:          out.Model,
		UpstreamModel:  upstreamModel,
		Stream:         out.Stream,
		Duration:       out.Duration,
		Usage:          forwardUsage,
		EnableThinking: tkThinkingModeActiveFromBody(body),
	}
	result.UpstreamHeaders = out.UpstreamHeaders
	return result, nil
}

// ForwardAsEmbeddingsDispatched is the Tier1 bridge boundary for /v1/embeddings in OpenAI gateway.
func (s *OpenAIGatewayService) ForwardAsEmbeddingsDispatched(
	ctx context.Context,
	c *gin.Context,
	account *Account,
	body []byte,
	defaultMappedModel string,
) (*OpenAIForwardResult, error) {
	if isNewAPIVolcEngineAgentPlanAccount(account) {
		return s.ForwardAsEmbeddings(ctx, c, account, body, defaultMappedModel)
	}
	if !s.ShouldDispatchToNewAPIBridge(account, BridgeEndpointEmbeddings) {
		if account != nil && account.Platform == PlatformNewAPI {
			return nil, fmt.Errorf("newapi embeddings adaptor unavailable for account %d", account.ID)
		}
		return s.ForwardEmbeddings(ctx, c, account, body, defaultMappedModel)
	}
	body = applyStickyToNewAPIBridge(ctx, c, s.settingService, account, body, "")
	body = rewriteNewAPIBridgeBodyModel(account, body, defaultMappedModel)
	auth := bridgeAuthFromGin(c)
	in := newAPIBridgeChannelInputForBody(account, auth.UserID, auth.GroupName, body)
	if strings.TrimSpace(in.APIKey) == "" {
		return nil, &NewAPIRelayError{Err: errBridgeMissingCredential("api_key")}
	}
	out, apiErr := bridge.DispatchEmbeddings(ctx, c, in, body)
	if apiErr != nil {
		logger.L().Info("openai_gateway.newapi_bridge_dispatch",
			zap.String("endpoint", BridgeEndpointEmbeddings),
			zap.Int("channel_type", account.ChannelType),
			zap.String("bridge_path", "newapi_adaptor_error"),
			zap.Int64("account_id", account.ID),
		)
		ctx = tkWithBridgePenaltyBodyModel(ctx, body)
		return nil, s.tkWrapBridgeRelayErrorWithPenalty(ctx, c, account, apiErr)
	}
	logger.L().Info("openai_gateway.newapi_bridge_dispatch",
		zap.String("endpoint", BridgeEndpointEmbeddings),
		zap.Int("channel_type", account.ChannelType),
		zap.String("bridge_path", "newapi_adaptor"),
		zap.String("adaptor_relay_format", bridge.DescribeRelayFormat(out.AdaptorRelayFmt)),
		zap.Int("adaptor_api_type", out.AdaptorAPIType),
		zap.Int64("account_id", account.ID),
	)
	upstreamModel := strings.TrimSpace(out.UpstreamModel)
	if upstreamModel == "" {
		upstreamModel = out.Model
	}
	result := &OpenAIForwardResult{
		Model:         out.Model,
		UpstreamModel: upstreamModel,
		Stream:        false,
		Duration:      out.Duration,
		Usage:         openAIUsageFromNewAPIDTO(out.Usage),
	}
	result.UpstreamHeaders = out.UpstreamHeaders
	return result, nil
}

// ForwardAsImageGenerationsDispatched is the Tier1 bridge boundary for /v1/images/generations in OpenAI gateway.
func (s *OpenAIGatewayService) ForwardAsImageGenerationsDispatched(
	ctx context.Context,
	c *gin.Context,
	account *Account,
	body []byte,
	defaultMappedModel string,
) (*OpenAIForwardResult, error) {
	if !s.ShouldDispatchToNewAPIBridge(account, BridgeEndpointImages) {
		return s.ForwardAsImageGenerations(ctx, c, account, body, defaultMappedModel)
	}
	body = applyStickyToNewAPIBridge(ctx, c, s.settingService, account, body, "")
	body = rewriteNewAPIBridgeBodyModel(account, body, defaultMappedModel)
	auth := bridgeAuthFromGin(c)
	in := newAPIBridgeChannelInputForBody(account, auth.UserID, auth.GroupName, body)
	if strings.TrimSpace(in.APIKey) == "" {
		return nil, &NewAPIRelayError{Err: errBridgeMissingCredential("api_key")}
	}
	out, apiErr := bridge.DispatchImageGenerations(ctx, c, in, body)
	if apiErr != nil {
		logger.L().Info("openai_gateway.newapi_bridge_dispatch",
			zap.String("endpoint", BridgeEndpointImages),
			zap.Int("channel_type", account.ChannelType),
			zap.String("bridge_path", "newapi_adaptor_error"),
			zap.Int64("account_id", account.ID),
		)
		ctx = tkWithBridgePenaltyBodyModel(ctx, body)
		return nil, s.tkWrapBridgeRelayErrorWithPenalty(ctx, c, account, apiErr)
	}
	logger.L().Info("openai_gateway.newapi_bridge_dispatch",
		zap.String("endpoint", BridgeEndpointImages),
		zap.Int("channel_type", account.ChannelType),
		zap.String("bridge_path", "newapi_adaptor"),
		zap.String("adaptor_relay_format", bridge.DescribeRelayFormat(out.AdaptorRelayFmt)),
		zap.Int("adaptor_api_type", out.AdaptorAPIType),
		zap.Int64("account_id", account.ID),
	)
	upstreamModel := strings.TrimSpace(out.UpstreamModel)
	if upstreamModel == "" {
		upstreamModel = out.Model
	}
	forwardUsage := openAIUsageFromNewAPIDTO(out.Usage)
	mergeBridgeImageUsage(&forwardUsage, out.ImageUsage)
	result := &OpenAIForwardResult{
		Model:         out.Model,
		UpstreamModel: upstreamModel,
		Stream:        false,
		Duration:      out.Duration,
		Usage:         forwardUsage,
		// Drives per-image billing (output_cost_per_image); without it imagen via the
		// bridge silently bills by tokens. See bridge.DispatchOutcome.ImageCount.
		ImageCount: out.ImageCount,
	}
	result.UpstreamHeaders = out.UpstreamHeaders
	return result, nil
}

// mergeBridgeImageUsage folds the image token breakdown observed on the
// client-facing response into the adaptor usage. New API's dto.Usage carries no
// output_tokens_details, so without this a token-priced image owner fails
// closed (ErrImageUsageTokensUnavailable) and the request is served unbilled.
// Observed values never overwrite a positive adaptor value.
func mergeBridgeImageUsage(usage *OpenAIUsage, observed *bridge.ImageUsageDetails) {
	if usage == nil || observed == nil {
		return
	}
	if observed.ImageOutputTokens > 0 {
		usage.ImageOutputTokens = observed.ImageOutputTokens
	}
	if observed.ImageInputTokens > 0 {
		usage.ImageInputTokens = observed.ImageInputTokens
	}
	if observed.TextOutputTokens > 0 && usage.OutputTokens == 0 {
		usage.OutputTokens = observed.TextOutputTokens
	}
}
