package service

import (
	"context"
	"fmt"
	"net/http"
	"strings"

	newapitypes "github.com/QuantumNous/new-api/types"
	"github.com/Wei-Shaw/sub2api/internal/engine"
	"github.com/Wei-Shaw/sub2api/internal/engine/protocolrouter"
	"github.com/Wei-Shaw/sub2api/internal/pkg/logger"
	"github.com/Wei-Shaw/sub2api/internal/relay/bridge"
	"github.com/gin-gonic/gin"
	"github.com/tidwall/gjson"
	"go.uber.org/zap"
)

const (
	BridgeEndpointChatCompletions = engine.BridgeEndpointChatCompletions
	BridgeEndpointResponses       = engine.BridgeEndpointResponses
	BridgeEndpointEmbeddings      = engine.BridgeEndpointEmbeddings
	BridgeEndpointImages          = engine.BridgeEndpointImages
)

// accountUsesNewAPIAdaptorBridge is the single gate for Tier1 New API adaptor dispatch.
// True when the account has a channel type (channel_type > 0)—required for the fifth
// platform `newapi` and optional on legacy four-platform accounts—and the endpoint is
// supported, and the runtime kill switch allows it.
func accountUsesNewAPIAdaptorBridge(settings *SettingService, account *Account, endpoint string) bool {
	bridgeEnabled := true
	if settings != nil {
		bridgeEnabled = settings.IsNewAPIBridgeEnabled(context.Background())
	}
	channelType := 0
	accountPlatform := ""
	if account != nil {
		channelType = account.ChannelType
		accountPlatform = account.Platform
	}
	plan := engine.BuildDispatchPlan(engine.BridgeDispatchInput{
		AccountPlatform: accountPlatform,
		ChannelType:     channelType,
		Endpoint:        endpoint,
		BridgeEnabled:   bridgeEnabled,
	})
	return plan.UsesNewAPIBridge()
}

// ShouldDispatchToNewAPIBridge reports whether this request should enter the New API adaptor path.
func (s *GatewayService) ShouldDispatchToNewAPIBridge(account *Account, endpoint string) bool {
	var st *SettingService
	if s != nil {
		st = s.settingService
	}
	return accountUsesNewAPIAdaptorBridge(st, account, endpoint)
}

func errBridgeMissingCredential(field string) *newapitypes.NewAPIError {
	return newapitypes.NewErrorWithStatusCode(
		fmt.Errorf("account is missing %s for New API adaptor relay", field),
		newapitypes.ErrorCodeInvalidRequest,
		http.StatusBadRequest,
		newapitypes.ErrOptionWithSkipRetry(),
	)
}

// ForwardAsChatCompletionsDispatched is the Tier1 bridge boundary for chat/completions.
func (s *GatewayService) ForwardAsChatCompletionsDispatched(
	ctx context.Context,
	c *gin.Context,
	account *Account,
	body []byte,
	parsed *ParsedRequest,
) (*ForwardResult, error) {
	if target, planned := protocolExecutionTarget(ctx); planned && target != protocolrouter.ProtocolChatCompletions {
		return s.ForwardAsChatCompletions(ctx, c, account, body, parsed)
	}
	if !s.ShouldDispatchToNewAPIBridge(account, BridgeEndpointChatCompletions) {
		return s.ForwardAsChatCompletions(ctx, c, account, body, parsed)
	}
	body = applyStickyToNewAPIBridge(ctx, c, s.settingService, account, body, "")
	if !protocolExecutionBound(ctx) {
		body = rewriteNewAPIBridgeBodyModel(account, body, "")
	}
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
	auth := bridgeAuthFromGin(c)
	body, in, err := bindProtocolPlanToNewAPIBridge(ctx, account, body, auth.UserID, auth.GroupName, newapitypes.RelayFormatOpenAI)
	if err != nil {
		return nil, err
	}
	bridgeModel = gjson.GetBytes(body, "model").String()
	// Normalize thinking/Opus 5.5 temperature here; do not validateClaude55Request
	// first — that would reject Sonnet/Haiku non-1 temperature before the pin.
	body = applyNewAPIAnthropicThinkingTemperature(account, bridgeModel, body)
	if strings.TrimSpace(in.APIKey) == "" {
		return nil, &NewAPIRelayError{Err: errBridgeMissingCredential("api_key")}
	}
	out, apiErr := bridge.DispatchChatCompletions(ctx, c, in, body)
	if apiErr != nil {
		logger.L().Info("gateway.newapi_bridge_dispatch",
			zap.String("endpoint", BridgeEndpointChatCompletions),
			zap.Int("channel_type", account.ChannelType),
			zap.String("bridge_path", "newapi_adaptor_error"),
			zap.Int64("account_id", account.ID),
		)
		ctx = withTempUnschedulableModel(ctx, []string{bridgeModel})
		return nil, s.tkWrapBridgeRelayErrorWithPenalty(ctx, c, account, apiErr)
	}
	logger.L().Info("gateway.newapi_bridge_dispatch",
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
	forwardUsage := claudeUsageFromNewAPIDTO(out.Usage)
	mergeBridgeImageUsageClaude(&forwardUsage, out.ImageUsage)
	return &ForwardResult{
		Model:           out.Model,
		UpstreamModel:   upstreamModel,
		Stream:          out.Stream,
		Duration:        out.Duration,
		Usage:           forwardUsage,
		ImageCount:      out.ImageCount,
		UpstreamHeaders: out.UpstreamHeaders,
	}, nil
}

// ForwardAsResponsesDispatched is the Tier1 bridge boundary for /responses.
func (s *GatewayService) ForwardAsResponsesDispatched(
	ctx context.Context,
	c *gin.Context,
	account *Account,
	body []byte,
	parsed *ParsedRequest,
) (*ForwardResult, error) {
	if target, planned := protocolExecutionTarget(ctx); planned && target != protocolrouter.ProtocolResponses {
		return s.ForwardAsResponses(ctx, c, account, body, parsed)
	}
	if !s.ShouldDispatchToNewAPIBridge(account, BridgeEndpointResponses) {
		return s.ForwardAsResponses(ctx, c, account, body, parsed)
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
	out, apiErr := bridge.DispatchResponses(ctx, c, in, body)
	if apiErr != nil {
		logger.L().Info("gateway.newapi_bridge_dispatch",
			zap.String("endpoint", BridgeEndpointResponses),
			zap.Int("channel_type", account.ChannelType),
			zap.String("bridge_path", "newapi_adaptor_error"),
			zap.Int64("account_id", account.ID),
		)
		ctx = tkWithBridgePenaltyBodyModel(ctx, body)
		return nil, s.tkWrapBridgeRelayErrorWithPenalty(ctx, c, account, apiErr)
	}
	logger.L().Info("gateway.newapi_bridge_dispatch",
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
	forwardUsage := claudeUsageFromNewAPIDTO(out.Usage)
	mergeBridgeImageUsageClaude(&forwardUsage, out.ImageUsage)
	return &ForwardResult{
		Model:           out.Model,
		UpstreamModel:   upstreamModel,
		Stream:          out.Stream,
		Duration:        out.Duration,
		Usage:           forwardUsage,
		UpstreamHeaders: out.UpstreamHeaders,
	}, nil
}

func mergeBridgeImageUsageClaude(usage *ClaudeUsage, observed *bridge.ImageUsageDetails) {
	if usage == nil || observed == nil {
		return
	}
	if observed.ImageOutputTokens > 0 {
		usage.ImageOutputTokens = observed.ImageOutputTokens
	}
	if observed.TextOutputTokens > 0 && usage.OutputTokens == 0 {
		usage.OutputTokens = observed.TextOutputTokens
	}
}
