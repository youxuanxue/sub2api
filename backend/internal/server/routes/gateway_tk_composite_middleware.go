package routes

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"

	pkghttputil "github.com/Wei-Shaw/sub2api/internal/pkg/httputil"
	"github.com/Wei-Shaw/sub2api/internal/pkg/requestmodel"
	"github.com/Wei-Shaw/sub2api/internal/server/middleware"
	"github.com/Wei-Shaw/sub2api/internal/service"

	"github.com/gin-gonic/gin"
	"github.com/tidwall/gjson"
)

// getGroupPlatform extracts the group platform from the API Key stored in context.
func getGroupPlatform(c *gin.Context) string {
	if platform, ok := service.CandidateExecutionPlatform(c.Request.Context()); ok {
		return platform
	}
	apiKey, ok := middleware.GetAPIKeyFromContext(c)
	if !ok || apiKey.Group == nil {
		return ""
	}
	if apiKey.Group.Platform == service.PlatformComposite {
		if platform, ok := service.ResolvedTargetPlatformFromContext(c.Request.Context()); ok {
			return platform
		}
	}
	return apiKey.Group.Platform
}

func compositeTargetPlatformMiddleware(resolver *service.CompositeRouteResolver) gin.HandlerFunc {
	if resolver == nil {
		resolver = service.NewCompositeRouteResolver(nil)
	}
	return func(c *gin.Context) {
		if service.CandidateRequestFromContext(c.Request.Context()) != nil {
			c.Next()
			return
		}
		apiKey, ok := middleware.GetAPIKeyFromContext(c)
		if !ok || apiKey == nil || apiKey.Group == nil || apiKey.Group.Platform != service.PlatformComposite {
			c.Next()
			return
		}
		if c.Request == nil || c.Request.Method == http.MethodGet {
			c.Next()
			return
		}

		body, err := pkghttputil.ReadRequestBodyWithPrealloc(c.Request)
		if err != nil {
			status := http.StatusBadRequest
			message := "Failed to read request body"
			var maxErr *http.MaxBytesError
			if errors.As(err, &maxErr) {
				status = http.StatusRequestEntityTooLarge
				message = "Request body is too large"
			}
			c.JSON(status, gin.H{"error": gin.H{"type": "invalid_request_error", "message": message}})
			c.Abort()
			return
		}

		model := requestmodel.FromBodyForRoute(c.FullPath(), c.GetHeader("Content-Type"), body)
		if model != "" {
			decision, err := resolver.Resolve(c.Request.Context(), apiKey.Group.ID, model, compositeRouteEndpointForPath(c.Request.URL.Path))
			if err != nil {
				c.JSON(http.StatusInternalServerError, gin.H{"error": gin.H{"type": "server_error", "message": "Failed to resolve composite model route"}})
				c.Abort()
				return
			}
			// 含 OAuth 账号的跨平台歧义是分组配置错误：拒绝而不是放行。否则未解析的
			// 请求落到默认 Anthropic handler，handler 再按模型名前缀另猜平台，
			// OAuth 凭据被送进不匹配的协议管线（如 ChatGPT token 发往 Anthropic）。
			if decision.OAuthAmbiguous() {
				service.MarkOpsClientBusinessLimited(c, service.OpsClientBusinessLimitedReasonLocalModelConfiguration)
				c.AbortWithStatusJSON(http.StatusBadRequest, gin.H{"error": gin.H{"type": "invalid_request_error", "message": decision.AmbiguousMessage()}})
				return
			}
			if !decision.Matched {
				if !compositeRouteResolutionRequired(c.Request.URL.Path) {
					// 非文本端点（Seedance 任务、媒体等）由 handler 按自身平台语义处理。
					resetRequestBody(c, body)
					c.Next()
					return
				}
				// 文本端点的模型既无显式路由、也无账号映射/候选池可归入具体平台：
				// 继续放行只会落到通用网关并按通用协议报错。对 composite 在入口明确
				// 以请求错误拒绝（带模型名与原因），信封按入站 endpoint 协议选择。
				writeCompositeRouteAdmissionError(c, http.StatusBadRequest, fmt.Sprintf("Model %q cannot be resolved to any platform in this composite group (%s)", model, decision.Reason))
				return
			}
			if isCompositePoolResponsesContinuation(c, decision, body) {
				// 续链绑定只由 OpenAI 网关链创建，归属账号必然属于 OpenAI 兼容族：候选池收窄到
				// 兼容族后由 OpenAI handler 按归属账号钉住与守卫，避免跨族池选到无该响应状态的
				// 账号（静默丢失上下文或跨租户续链）。
				decision.CandidatePlatforms = openAICompatibleCandidatePlatforms(decision.CandidatePlatforms)
				if len(decision.CandidatePlatforms) == 0 {
					writeCompositeRouteAdmissionError(c, http.StatusBadRequest, fmt.Sprintf("Model %q has no OpenAI-compatible account in this composite group to continue previous_response_id; resend the full conversation without previous_response_id", model))
					return
				}
			} else if isCompositePoolResponsesCompact(c, decision, body) {
				// /responses/compact（含裸 /responses 的 compaction_trigger v1/v2）仅由 OpenAI 网关链
				// 支持（含 compact 归一化、渠道限制与心跳）：跨族候选池收窄到 OpenAI 兼容族，
				// 避免落入通用网关按普通 Responses 误转协议。
				decision.CandidatePlatforms = openAICompatibleCandidatePlatforms(decision.CandidatePlatforms)
				if len(decision.CandidatePlatforms) == 0 {
					writeCompositeRouteAdmissionError(c, http.StatusBadRequest, fmt.Sprintf("Model %q has no OpenAI-compatible account in this composite group to support /responses/compact", model))
					return
				}
			} else if isCompositePoolResponsesInputTokens(c, decision) {
				// /responses/input_tokens 为免计费 token 预检端点，仅由 OpenAI 网关链支持：
				// 跨族候选池收窄到 OpenAI 兼容族，防止落入通用网关触发真实推理并扣费。
				decision.CandidatePlatforms = openAICompatibleCandidatePlatforms(decision.CandidatePlatforms)
				if len(decision.CandidatePlatforms) == 0 {
					writeCompositeRouteAdmissionError(c, http.StatusBadRequest, fmt.Sprintf("Model %q has no OpenAI-compatible account in this composite group to support /responses/input_tokens", model))
					return
				}
			}
			if decision.Matched {
				c.Request = c.Request.WithContext(service.WithCompositeRouteDecision(c.Request.Context(), decision))
				if upstreamModel := strings.TrimSpace(decision.UpstreamModel); upstreamModel != "" && upstreamModel != model && gjson.ValidBytes(body) {
					if _, modelPath := requestmodel.JSONModelPathForRoute(c.FullPath(), body); modelPath != "" {
						body = service.RewriteCompositeRequestModel(body, modelPath, upstreamModel)
					}
				}
			}
		}
		resetRequestBody(c, body)
		c.Next()
	}
}

func compositeGeminiTargetPlatformMiddleware(resolver *service.CompositeRouteResolver) gin.HandlerFunc {
	if resolver == nil {
		resolver = service.NewCompositeRouteResolver(nil)
	}
	return func(c *gin.Context) {
		if service.CandidateRequestFromContext(c.Request.Context()) != nil {
			c.Next()
			return
		}
		apiKey, ok := middleware.GetAPIKeyFromContext(c)
		if ok && apiKey != nil && apiKey.Group != nil && apiKey.Group.Platform == service.PlatformComposite {
			model := compositeGeminiModelFromParams(c)
			if model != "" {
				decision, err := resolver.Resolve(c.Request.Context(), apiKey.Group.ID, model, service.CompositeRouteEndpointGemini)
				if err != nil {
					c.JSON(http.StatusInternalServerError, gin.H{"error": gin.H{"type": "server_error", "message": "Failed to resolve composite model route"}})
					c.Abort()
					return
				}
				if decision.Matched {
					if narrowed, ok := narrowCompositeDecisionForGeminiEndpoint(decision); ok {
						c.Request = c.Request.WithContext(service.WithCompositeRouteDecision(c.Request.Context(), narrowed))
					}
				}
			}
			if _, resolved := service.ResolvedTargetPlatformFromContext(c.Request.Context()); !resolved {
				c.Request = c.Request.WithContext(service.WithResolvedTargetPlatform(c.Request.Context(), service.PlatformGemini))
			}
		}
		c.Next()
	}
}

// grokCustomVoiceEndpoint derives the upstream Voice endpoint for the
// /custom-voices/:voice_id[/audio] routes.
//
// The /audio suffix must be decided from the matched route template, not from
// the raw URL path: a voice literally named "audio" makes GET
// /custom-voices/audio match /custom-voices/:voice_id, and a raw-path suffix
// check would rewrite it to custom-voices/audio/audio — turning a profile
// lookup into an audio download.
func grokCustomVoiceEndpoint(c *gin.Context) string {
	endpoint := "custom-voices/" + c.Param("voice_id")
	if strings.HasSuffix(c.FullPath(), "/:voice_id/audio") {
		endpoint += "/audio"
	}
	return endpoint
}

func compositeGeminiModelFromParams(c *gin.Context) string {
	if c == nil {
		return ""
	}
	if model := strings.TrimSpace(c.Param("model")); model != "" {
		return model
	}
	modelAction := strings.TrimPrefix(strings.TrimSpace(c.Param("modelAction")), "/")
	if modelAction == "" {
		return ""
	}
	if idx := strings.LastIndex(modelAction, ":"); idx >= 0 {
		return strings.TrimSpace(modelAction[:idx])
	}
	return modelAction
}

func resetRequestBody(c *gin.Context, body []byte) {
	c.Request.Body = io.NopCloser(bytes.NewReader(body))
	c.Request.ContentLength = int64(len(body))
	c.Request.Header.Set("Content-Length", strconv.Itoa(len(body)))
}

func compositeRouteEndpointForPath(path string) string {
	return service.CompositeRouteEndpointForPath(path)
}

func narrowCompositeDecisionForGeminiEndpoint(decision service.CompositeRouteDecision) (service.CompositeRouteDecision, bool) {
	if decision.Source != service.CompositeRouteSourceAccount && decision.Source != service.CompositeRouteSourceAccountPool {
		return decision, true
	}
	isGeminiCapable := func(platform string) bool {
		return platform == service.PlatformGemini || platform == service.PlatformAntigravity
	}
	if target := strings.TrimSpace(decision.TargetPlatform); target != "" {
		if !isGeminiCapable(target) {
			return service.CompositeRouteDecision{}, false
		}
		return decision, true
	}
	narrowed := make([]string, 0, len(decision.CandidatePlatforms))
	for _, p := range decision.CandidatePlatforms {
		if isGeminiCapable(p) {
			narrowed = append(narrowed, p)
		}
	}
	if len(narrowed) == 0 {
		return service.CompositeRouteDecision{}, false
	}
	decision.Source = service.CompositeRouteSourceAccount
	if len(narrowed) == 1 {
		decision.TargetPlatform = narrowed[0]
	} else {
		decision.TargetPlatform = service.PlatformGemini
	}
	decision.CandidatePlatforms = nil
	if strings.TrimSpace(decision.UpstreamModel) == "" {
		decision.UpstreamModel = decision.PublicModel
	}
	return decision, true
}

func isCompositePoolResponsesContinuation(c *gin.Context, decision service.CompositeRouteDecision, body []byte) bool {
	if c == nil || c.Request == nil || c.Request.URL == nil || !strings.Contains(c.Request.URL.Path, "/responses") {
		return false
	}
	if strings.TrimSpace(decision.TargetPlatform) != "" || len(decision.CandidatePlatforms) == 0 {
		return false
	}
	return strings.TrimSpace(gjson.GetBytes(body, "previous_response_id").String()) != ""
}

func isCompositePoolResponsesCompact(c *gin.Context, decision service.CompositeRouteDecision, body []byte) bool {
	if c == nil || c.Request == nil || c.Request.URL == nil {
		return false
	}
	if strings.TrimSpace(decision.TargetPlatform) != "" || len(decision.CandidatePlatforms) == 0 {
		return false
	}
	path := strings.TrimRight(c.Request.URL.Path, "/")
	if strings.HasSuffix(path, "/responses/compact") {
		return true
	}
	if path == "/v1/responses" || path == "/responses" || path == "/backend-api/codex/responses" {
		return service.HasCompactionTriggerInInput(body)
	}
	return false
}

func isCompositePoolResponsesInputTokens(c *gin.Context, decision service.CompositeRouteDecision) bool {
	if c == nil || c.Request == nil || c.Request.URL == nil {
		return false
	}
	if strings.TrimSpace(decision.TargetPlatform) != "" || len(decision.CandidatePlatforms) == 0 {
		return false
	}
	return service.IsOpenAIResponsesInputTokensRequestPath(c)
}

func openAICompatibleCandidatePlatforms(candidates []string) []string {
	out := make([]string, 0, len(candidates))
	for _, platform := range candidates {
		if isOpenAICompatibleGatewayFamilyPlatform(platform) {
			out = append(out, platform)
		}
	}
	return out
}

func compositeRouteResolutionRequired(path string) bool {
	return strings.Contains(path, "/messages") ||
		strings.Contains(path, "/responses") ||
		strings.Contains(path, "/chat/completions")
}
