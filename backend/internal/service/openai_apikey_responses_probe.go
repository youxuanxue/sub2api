package service

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/engine/protocolrouter"
	"github.com/Wei-Shaw/sub2api/internal/pkg/logger"
	"github.com/Wei-Shaw/sub2api/internal/pkg/openai"
	"github.com/Wei-Shaw/sub2api/internal/pkg/openai_compat"
	"github.com/tidwall/gjson"
)

// openaiResponsesProbeTimeout 是探测请求的超时时长。
// 探测在后台 goroutine 中异步执行,不阻塞账号创建/更新;留出余量给推理型模型
// 先思考再产出 function_call 的往返。超时属于 inconclusive，保留既有能力事实。
const openaiResponsesProbeTimeout = 15 * time.Second

// responsesProbeMaxBodyBytes 限制读取探测响应体的字节数,够判定 output 项类型即可。
const responsesProbeMaxBodyBytes = 256 * 1024

// openaiResponsesProbeMaxOutputTokens 是探测请求的输出预算。
// 推理型模型可能把预算全烧在 reasoning 上,还没轮到 function_call 就被截断——
// 那种响应不能用来判定工具能力,见 responsesProbeVerdictIsConclusive。
const openaiResponsesProbeMaxOutputTokens = 512

// openaiResponsesProbePayload 构造探测用的 Responses 请求体。
//
// 关键设计:请求携带一个工具并以 tool_choice=required 强制模型调用它。这样
// 一个真正支持 Responses 工具调用的上游必须在响应里产出 function_call 输出项;
// 而"端点存在、基础补全可用、但工具调用坏掉"的上游(如火山方舟 coding/v3 ×
// kimi-k2.6,只回 reasoning、不产出 function_call)会被这一步暴露出来。
//
// Stream=false 便于一次性读取 output 数组判定;不带 instructions 以免干扰。
func openaiResponsesProbePayload(modelID string) []byte {
	if strings.TrimSpace(modelID) == "" {
		modelID = openai.DefaultTestModel
	}
	body, _ := json.Marshal(map[string]any{
		"model": modelID,
		"input": []map[string]any{
			{
				"role": "user",
				"content": []map[string]any{
					{"type": "input_text", "text": "Call the probe_ping function with ok=true to acknowledge readiness. You must use the tool."},
				},
			},
		},
		"tools": []map[string]any{
			{
				"type":        "function",
				"name":        "probe_ping",
				"description": "Capability probe. Call to acknowledge.",
				"parameters": map[string]any{
					"type": "object",
					"properties": map[string]any{
						"ok": map[string]any{"type": "boolean"},
					},
					"required": []string{"ok"},
				},
			},
		},
		"tool_choice":       "required",
		"max_output_tokens": openaiResponsesProbeMaxOutputTokens,
		"stream":            false,
	})
	return body
}

func (s *AccountTestService) probeOpenAIAPIKeyResponsesSupport(
	ctx context.Context,
	account *Account,
) (protocolProbeObservation, bool) {
	accountID := account.ID
	if !protocolProbeSupports(account, protocolrouter.ProtocolResponses) {
		return protocolProbeObservation{}, false
	}

	// force_responses / force_chat_completions 下 ResolveResponsesSupport 优先读 mode，探测标记不可达，探测只会白跑一次上游调用，直接跳过。
	if mode, _ := account.Extra[openai_compat.ExtraKeyResponsesMode].(string); openai_compat.NormalizeResponsesSupportMode(mode) != openai_compat.ResponsesSupportModeAuto {
		return protocolProbeObservation{}, false
	}

	apiKey := protocolAuthorizationToken(account)
	if apiKey == "" {
		logger.LegacyPrintf("service.openai_probe", "probe_skip_no_apikey: account_id=%d", accountID)
		return protocolProbeObservation{}, false
	}
	baseURL := protocolProbeBaseURL(account, protocolrouter.ProtocolResponses)
	if baseURL == "" {
		logger.LegacyPrintf("service.openai_probe", "probe_skip_no_explicit_baseurl: account_id=%d", accountID)
		return protocolProbeObservation{}, false
	}
	normalizedBaseURL, err := s.validateUpstreamBaseURL(baseURL)
	if err != nil {
		logger.LegacyPrintf("service.openai_probe", "probe_invalid_baseurl: account_id=%d base_url=%q err=%v", accountID, baseURL, err)
		return protocolProbeObservation{}, false
	}

	probeCtx, cancel := context.WithTimeout(ctx, openaiResponsesProbeTimeout)
	defer cancel()

	proxyURL := ""
	if account.ProxyID != nil && account.Proxy != nil {
		proxyURL = account.Proxy.URL()
	}
	probeModels := protocolProbeModelCandidates(account)
	for index, probeModel := range probeModels {
		probeURL := buildOpenAIResponsesURLForPlatform(account.Platform, normalizedBaseURL)
		if exactEndpoint, exactErr := protocolExactEndpoint(account, protocolrouter.ProtocolResponses, probeModel); exactErr != nil {
			logger.LegacyPrintf("service.openai_probe", "probe_resolve_endpoint_failed: account_id=%d err=%v", accountID, exactErr)
			return protocolProbeObservation{}, false
		} else if exactEndpoint != "" {
			probeURL, err = s.validateUpstreamBaseURL(exactEndpoint)
			if err != nil {
				logger.LegacyPrintf("service.openai_probe", "probe_invalid_endpoint: account_id=%d endpoint=%q err=%v", accountID, exactEndpoint, err)
				return protocolProbeObservation{}, false
			}
		}

		req, requestErr := http.NewRequestWithContext(probeCtx, http.MethodPost, probeURL, bytes.NewReader(openaiResponsesProbePayload(probeModel)))
		if requestErr != nil {
			logger.LegacyPrintf("service.openai_probe", "probe_build_request_failed: account_id=%d err=%v", accountID, requestErr)
			return protocolProbeObservation{}, false
		}
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Authorization", "Bearer "+apiKey)
		req.Header.Set("Accept", "application/json")
		req = applyProtocolProbeRequestIdentity(req, account, protocolrouter.ProtocolResponses)

		resp, requestErr := s.httpUpstream.DoWithTLS(req, proxyURL, account.ID, account.Concurrency, s.tlsFPProfileService.ResolveTLSProfile(account))
		if requestErr != nil {
			// 网络层失败：不写标记，保留既有能力事实。
			logger.LegacyPrintf("service.openai_probe", "probe_request_failed: account_id=%d url=%s err=%v", accountID, probeURL, requestErr)
			return protocolProbeObservation{}, false
		}
		bodyBytes, readErr := io.ReadAll(io.LimitReader(resp.Body, responsesProbeMaxBodyBytes))
		// 有界排空剩余响应体:既帮助连接复用,又避免行为异常的上游用超大响应体拖住探测。
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, responsesProbeMaxBodyBytes))
		_ = resp.Body.Close()
		if readErr != nil {
			// 响应体读取失败(部分读取/传输错误):按网络层失败处理并保留既有能力事实，
			// 不写标记——否则可能给一个 2xx 响应误写 supported=false。
			logger.LegacyPrintf("service.openai_probe", "probe_read_body_failed: account_id=%d url=%s err=%v", accountID, probeURL, readErr)
			return protocolProbeObservation{}, false
		}

		// 本次响应不足以下结论时保留既有能力事实，与网络层失败、响应体读取失败一致。
		if !responsesProbeVerdictIsConclusive(resp.StatusCode, bodyBytes) && !isResponsesProbeModelUnavailable(resp.StatusCode, bodyBytes) {
			logger.LegacyPrintf("service.openai_probe",
				"probe_inconclusive_preserve_prior: account_id=%d base_url=%s probe_model=%s status=%d response_status=%s reason=%s",
				accountID, normalizedBaseURL, probeModel, resp.StatusCode,
				gjson.GetBytes(bodyBytes, "status").String(),
				gjson.GetBytes(bodyBytes, "incomplete_details.reason").String(),
			)
			return protocolProbeObservation{}, false
		}

		endpointSupported := openai_compat.ResponsesEndpointSupportedByStatus(resp.StatusCode)
		supported := decideResponsesProbeSupport(endpointSupported, resp.StatusCode, bodyBytes)
		capacityVerdict, knownCapacity := protocolProbeRelayCapacityVerdict(account, resp.StatusCode, bodyBytes)
		verdict := ProtocolProbeInconclusive
		switch {
		case knownCapacity:
			verdict = capacityVerdict
		case supported && resp.StatusCode >= 200 && resp.StatusCode < 300 && responsesProbeBodyHasFunctionCall(bodyBytes):
			verdict = ProtocolProbePositive
		case protocolProbeModelSpecificHTTPFailure(resp.StatusCode, bodyBytes) || isResponsesProbeModelUnavailable(resp.StatusCode, bodyBytes):
			verdict = ProtocolProbeModelSpecific
		case !endpointSupported || responsesProbeBodyIndicatesNotImplemented(bodyBytes):
			verdict = ProtocolProbeEndpointNegative
		case resp.StatusCode >= 200 && resp.StatusCode < 300:
			verdict = ProtocolProbeModelSpecific
		}
		if verdict == ProtocolProbeEndpointNegative {
			// 落标为不支持等于把该账号长期钉在 /v1/chat/completions 上，成本与缓存命中率
			// 都会变化，且不会自动恢复。这条必须能被运维看到（#5371）。
			slog.Warn(
				"openai_responses_probe_marked_unsupported",
				"account_id", accountID,
				"account_name", account.Name,
				"base_url", normalizedBaseURL,
				"probe_model", probeModel,
				"upstream_status", resp.StatusCode,
			)
		}

		logger.LegacyPrintf("service.openai_probe",
			"probe_done: account_id=%d base_url=%s probe_model=%s status=%d supported=%v verdict=%s",
			accountID, normalizedBaseURL, probeModel, resp.StatusCode, supported, verdict,
		)
		if protocolProbeShouldTryNextModel(account, protocolrouter.ProtocolResponses, probeModel, resp.StatusCode, bodyBytes, verdict, index+1 < len(probeModels)) {
			continue
		}
		return protocolProbeObservation{
			protocol: protocolrouter.ProtocolResponses,
			verdict:  verdict,
		}, true
	}
	return protocolProbeObservation{}, false
}

// responsesProbeVerdictIsConclusive 判断本次探测响应是否足以对「上游是否支持带工具的
// Responses 调用」下结论。
//
// 2xx 分支靠「output 里有没有 function_call」下结论，但这只在响应真的跑完时成立：
//
//   - status=incomplete 且 incomplete_details.reason=max_output_tokens：探测请求自己
//     只给了 openaiResponsesProbeMaxOutputTokens 的预算，推理型模型可能把预算全烧在
//     reasoning 上，还没轮到 function_call 就被截断。此时「没有 function_call」是探测
//     预算不足造成的，不是上游能力缺失。
//   - status=failed：HTTP 200 携带的失败响应（上游瞬时故障）同样不构成能力证据。
//
// 其余 2xx 一律可下结论——尤其 status=completed 却只回 reasoning 的上游（火山方舟
// coding/v3 × kimi-k2.6），仍按原逻辑判为不支持。
//
// 明确指向探测模型不可用的 400/404(model_not_found 等)只说明模型不存在,不说明端点
// 能力,不下结论;其余非 2xx 的结论只看状态码、不依赖响应内容，恒可下结论。
// 缺少 status 字段的响应体（含非 JSON）也按可下结论处理，保持既有行为。
func responsesProbeVerdictIsConclusive(status int, body []byte) bool {
	if isResponsesProbeModelUnavailable(status, body) {
		return false
	}
	if status < 200 || status >= 300 {
		return true
	}
	switch strings.TrimSpace(gjson.GetBytes(body, "status").String()) {
	case "failed":
		return false
	case "incomplete":
		return strings.TrimSpace(gjson.GetBytes(body, "incomplete_details.reason").String()) != "max_output_tokens"
	default:
		return true
	}
}

// decideResponsesProbeSupport 依据探测响应判定上游 /v1/responses 是否真正可用于
// 携带工具的请求。
//
//   - 探测模型不可用的 400/404：与端点能力无关 → true(调用方同时不下结论,不写入)
//   - 其他 404 / 405：端点不存在 → false
//   - 其他非 2xx（401/403/422/5xx 等）：端点存在,但本次无法判定工具能力
//     （鉴权/校验/瞬时故障）→ 保守按 true,保持既有"端点存在即支持"行为
//   - 2xx：探测以 tool_choice=required 强制工具调用,响应必须含 function_call
//     输出项才算真正可用;否则(如火山方舟 coding/v3 × kimi-k2.6 仅回 reasoning)
//     判为 false,使网关改走 /v1/chat/completions 直转路径。
func decideResponsesProbeSupport(endpointSupported bool, status int, body []byte) bool {
	if isResponsesProbeModelUnavailable(status, body) {
		return true
	}
	if !endpointSupported {
		return false
	}
	if responsesProbeBodyIndicatesNotImplemented(body) {
		return false
	}
	if status < 200 || status >= 300 {
		return true
	}
	return responsesProbeBodyHasFunctionCall(body)
}

func responsesProbeBodyIndicatesNotImplemented(body []byte) bool {
	if len(body) == 0 {
		return false
	}
	lower := strings.ToLower(string(body))
	if strings.Contains(lower, "not implemented") {
		return true
	}
	code := strings.ToLower(strings.TrimSpace(gjson.GetBytes(body, "error.code").String()))
	return code == "convert_request_failed"
}

// isResponsesProbeModelUnavailable 判断 400/404 是否只是在说探测模型不可用
// (错误码/类型为 model_not_found 等,或错误文案明确说模型不存在/不可用)。
func isResponsesProbeModelUnavailable(status int, body []byte) bool {
	if status != http.StatusBadRequest && status != http.StatusNotFound {
		return false
	}
	for _, path := range []string{"error.code", "error.type", "response.error.code", "response.error.type"} {
		switch strings.ToLower(strings.TrimSpace(gjson.GetBytes(body, path).String())) {
		case "model_not_found", "model_not_available", "unsupported_model", "invalid_model":
			return true
		}
	}
	return isExplicitOpenAIModelAvailabilityMessage(extractUpstreamErrorMessage(body))
}

// responsesProbeBodyHasFunctionCall 判断非流式 Responses 响应体的 output 数组里
// 是否存在 function_call 输出项。
func responsesProbeBodyHasFunctionCall(body []byte) bool {
	output := gjson.GetBytes(body, "output")
	if !output.IsArray() {
		return false
	}
	for _, item := range output.Array() {
		if strings.TrimSpace(item.Get("type").String()) == "function_call" {
			return true
		}
	}
	return false
}

// ProbeOpenAIAPIKeyResponsesSupport 供管理面创建/更新账号后异步触发 Responses 能力探测。
// 实现委托给内部 probeOpenAIAPIKeyResponsesSupport（按账号对象探测）；加载失败仅记日志。
func (s *AccountTestService) ProbeOpenAIAPIKeyResponsesSupport(ctx context.Context, accountID int64) {
	account, err := s.accountRepo.GetByID(ctx, accountID)
	if err != nil {
		logger.LegacyPrintf("service.openai_probe", "probe_load_account_failed: account_id=%d err=%v", accountID, err)
		return
	}
	if account == nil {
		return
	}
	if account.IsOllamaCloud() && account.Type == AccountTypeAPIKey {
		supported := account.UsesNativeCNResponses()
		mode := openai_compat.ResponsesSupportModeAuto
		if supported {
			mode = openai_compat.ResponsesSupportModeForceResponses
		}
		if err := s.accountRepo.UpdateExtra(ctx, account.ID, map[string]any{
			openai_compat.ExtraKeyResponsesSupported: supported,
			openai_compat.ExtraKeyResponsesMode:      string(mode),
		}); err != nil {
			slog.Warn("openai_responses_probe_marker_persist_failed", "account_id", account.ID, "platform", account.Platform, "responses_mode", string(mode), "err", err)
		}
		return
	}
	_, _ = s.probeOpenAIAPIKeyResponsesSupport(ctx, account)
}
