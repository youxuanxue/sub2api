package service

import (
	"context"
	"fmt"
	"strings"

	newapitypes "github.com/QuantumNous/new-api/types"
	"github.com/Wei-Shaw/sub2api/internal/engine/protocolrouter"
	"github.com/Wei-Shaw/sub2api/internal/pkg/openai_compat"
	"github.com/gin-gonic/gin"
)

// tkTryRouteOpenAIForwardProtocol handles TokenKey early protocol routing after
// the Grok early-return and OpenCode model-protocol switch, and before the main
// /v1/responses path.
//
// When an API-key body normalization mutates the payload, outBody carries the
// updated bytes so Forward can refresh requestView / originalBody. Callers must
// treat outBody as authoritative whenever handled is false.
func (s *OpenAIGatewayService) tkTryRouteOpenAIForwardProtocol(
	ctx context.Context,
	c *gin.Context,
	account *Account,
	body []byte,
	reqModel string,
) (result *OpenAIForwardResult, outBody []byte, handled bool, err error) {
	outBody = body

	if target, planned := protocolExecutionTarget(ctx); planned {
		switch target {
		case protocolrouter.ProtocolMessages:
			result, err = s.forwardResponsesViaNativeAnthropic(ctx, c, account, outBody, reqModel)
			return result, outBody, true, err
		case protocolrouter.ProtocolChatCompletions:
			result, err = s.forwardResponsesViaChatCompletionsFallback(ctx, c, account, outBody)
			return result, outBody, true, err
		case protocolrouter.ProtocolResponses:
			// Continue through the native Responses transport below.
		default:
			return nil, outBody, true, fmt.Errorf("unsupported selected protocol target %q", target)
		}
	}

	// CN 供应商 anthropic 协议账号：/v1/responses 入站是交叉协议组合
	// （Responses 客户端 × Anthropic 上游），转成 Anthropic 请求走原生端点。
	// 不能落到下面的 raw-CC 分支——其 URL 构造会把 anthropic base 当 CC base 用。
	if account.IsAnthropicProtocol() {
		result, err = s.forwardResponsesViaNativeAnthropic(ctx, c, account, outBody, reqModel)
		return result, outBody, true, err
	}
	if account.IsOpenAIApiKey() {
		responsesLite := c != nil && isOpenAIResponsesLiteHeader(c.GetHeader(responsesLiteHeader))
		if normalized, changed, normalizeErr := normalizeOpenAIParallelToolCallsWithoutTools(outBody, responsesLite); normalizeErr != nil {
			return nil, outBody, true, normalizeErr
		} else if changed {
			outBody = normalized
		}
		if normalized, changed, normalizeErr := normalizeOpenAIAPIKeyStoreFalseReasoningReplay(outBody, isOpenAIResponsesCompactPath(c)); normalizeErr != nil {
			return nil, outBody, true, normalizeErr
		} else if changed {
			outBody = normalized
		}
	}

	if shouldForwardOpenAIResponsesViaRawChatCompletions(account) {
		result, err = s.forwardResponsesViaChatCompletionsFallback(ctx, c, account, outBody)
		return result, outBody, true, err
	}
	return nil, outBody, false, nil
}

// forwardResponsesViaChatCompletionsFallback serves /v1/responses through Chat
// Completions. NewAPI bridge accounts (Gemini channel_type=24, etc.) must use
// the in-process adaptor — raw HTTP to the supplier /v1/chat/completions skips
// generateContent conversion and returns "contents is required" (prod 2026-12-09
// gemini-4-neon /v1/responses on account 644).
func (s *OpenAIGatewayService) forwardResponsesViaChatCompletionsFallback(
	ctx context.Context,
	c *gin.Context,
	account *Account,
	body []byte,
) (*OpenAIForwardResult, error) {
	if s != nil && s.ShouldDispatchToNewAPIBridge(account, BridgeEndpointChatCompletions) {
		return s.forwardResponsesViaNewAPIBridgeChatCompletionsPrepared(ctx, c, account, body)
	}
	return s.forwardResponsesViaRawChatCompletions(ctx, c, account, body)
}

func (s *OpenAIGatewayService) forwardResponsesViaNewAPIBridgeChatCompletionsPrepared(
	ctx context.Context,
	c *gin.Context,
	account *Account,
	body []byte,
) (*OpenAIForwardResult, error) {
	body = applyStickyToNewAPIBridge(ctx, c, s.settingService, account, body, "")
	if !protocolExecutionBound(ctx) {
		body = rewriteNewAPIBridgeBodyModel(account, body, "")
	}
	auth := bridgeAuthFromGin(c)
	// Responses→Chat plans and unplanned force-chat both bind as OpenAI Chat so
	// Gemini/other NewAPI adaptors share the same generateContent path as
	// /v1/chat/completions ingress.
	body, in, err := bindProtocolPlanToNewAPIBridge(ctx, account, body, auth.UserID, auth.GroupName, newapitypes.RelayFormatOpenAI)
	if err != nil {
		return nil, err
	}
	if strings.TrimSpace(in.APIKey) == "" {
		return nil, &NewAPIRelayError{Err: errBridgeMissingCredential("api_key")}
	}
	return s.forwardResponsesViaNewAPIBridgeChatCompletions(ctx, c, account, body, in)
}

func shouldForwardOpenAIResponsesViaRawChatCompletions(account *Account) bool {
	if account == nil || account.Type != AccountTypeAPIKey {
		return false
	}
	// Volc Agent Plan text is Chat Completions only. Probe Extra can mark
	// /responses as present (HTML or soft 400), but native Responses is not
	// usable for kimi-k3 — cn-prod 2026-10-26 customer batch saw
	// missing-messages 400s and HTML JSON-parse 500s when Messages/Responses
	// stayed on the Responses transport.
	if isNewAPIVolcEngineAgentPlanAccount(account) {
		return true
	}
	if account.routesByModel() {
		// Model protocol_rules are the authority. Probe Extra must not collapse
		// Grok/GPT/Muse into Chat Completions.
		return false
	}
	if account.RoutesProtocolByInbound() {
		// 按入站协议分流的供应商（国产厂商等）：显式协议配置优先于异步探针
		// Extra；adaptive 仅在供应商有原生 Responses 端点时直转，否则回退
		// Chat Completions（如 GLM）。
		switch account.GetAPIProtocol() {
		case APIProtocolChatCompletions:
			return true
		case APIProtocolAdaptive:
			return !account.SupportsNativeCNResponses()
		default:
			return false
		}
	}
	// Dual-stack MaaS relays advertise /v1/responses (probe treats 400 as
	// "endpoint exists") but only implement Chat + Anthropic Messages.
	if account.IsOpenAICloudwiseRelay() {
		return true
	}
	return !openai_compat.ShouldUseResponsesAPI(account.Extra)
}
