package routes

import (
	"net/http"
	"strings"

	"github.com/Wei-Shaw/sub2api/internal/handler"
	"github.com/Wei-Shaw/sub2api/internal/server/middleware"
	"github.com/Wei-Shaw/sub2api/internal/service"

	"github.com/gin-gonic/gin"
)

// isOpenAICompatPlatform delegates to the canonical service-layer helper so
// that adding a sixth compat platform only requires updating
// service.OpenAICompatPlatforms(). Kept as a thin local wrapper to keep the
// route-table call sites concise.
func isOpenAICompatPlatform(platform string) bool {
	return service.IsOpenAICompatPlatform(platform)
}

// isOpenAICompatibleGatewayFamilyPlatform 报告单个平台是否经 OpenAI 网关转发
// （openai、grok 与多协议 API Key 供应商，见平台清单）。
func isOpenAICompatibleGatewayFamilyPlatform(platform string) bool {
	return isOpenAICompatPlatform(platform)
}

// compositePoolCandidatePlatforms 返回 composite 账号池请求的候选平台集合；
// 非池请求（未写池候选）返回 false。与 service pool 语义一致：已有明确
// resolved endpoint pin（如 Gemini fallback、显式 single 决策）时按 single
// 处理——候选数据保留在 ctx 但不作为活跃池。
func compositePoolCandidatePlatforms(c *gin.Context) ([]string, bool) {
	if c == nil || c.Request == nil {
		return nil, false
	}
	if _, resolved := service.ResolvedTargetPlatformFromContext(c.Request.Context()); resolved {
		return nil, false
	}
	candidates := service.CompositeCandidatePlatformsFromContext(c.Request.Context())
	if len(candidates) == 0 {
		return nil, false
	}
	return candidates, true
}

// writeCompositeRouteAdmissionError 按实际入站 endpoint 选择错误信封：
// messages 系列（Anthropic 协议入口）沿用 {"type":"error","error":{...}}，
// 其余 OpenAI 端点沿用 {"error":{...}}，随后 Abort。
func writeCompositeRouteAdmissionError(c *gin.Context, status int, message string) {
	service.MarkOpsClientBusinessLimited(c, service.OpsClientBusinessLimitedReasonLocalModelConfiguration)
	envelope := gin.H{"error": gin.H{"type": "invalid_request_error", "message": message}}
	if c.Request != nil && c.Request.URL != nil && strings.Contains(c.Request.URL.Path, "/messages") {
		envelope = gin.H{"type": "error", "error": gin.H{"type": "invalid_request_error", "message": message}}
	}
	c.JSON(status, envelope)
	c.Abort()
}

// isCompositeOpenAIFamilyPool 报告账号池候选是否全部属于 OpenAI 兼容族。
// 池的 handler 家族只由族归属决定，与池大小无关。
func isCompositeOpenAIFamilyPool(candidates []string) bool {
	if len(candidates) == 0 {
		return false
	}
	for _, platform := range candidates {
		if !isOpenAICompatibleGatewayFamilyPlatform(platform) {
			return false
		}
	}
	return true
}

// isOpenAIResponsesCompatibleGatewayPlatform 报告请求是否应进入 OpenAI 兼容族
// handler。账号池请求没有单一目标平台：池候选全部属于兼容族才进入，混入其他
// 族的池返回 false 落通用网关（generic handler 按选中账号的协议能力分发，
// 不再显式拒绝），不允许按池大小或猜测选族。
func isOpenAIResponsesCompatibleGatewayPlatform(c *gin.Context) bool {
	if candidates, ok := compositePoolCandidatePlatforms(c); ok {
		return isCompositeOpenAIFamilyPool(candidates)
	}
	return isOpenAICompatibleGatewayFamilyPlatform(getGroupPlatform(c))
}

// dispatchOpenAICompatibleGateway 把文本端点（messages/responses/chat
// completions）路由进 OpenAI 兼容族：账号池候选全部属于兼容族 → OpenAI 网关；
// 其余（跨族池 / 全原生协议族池）落通用网关——generic handler 在池激活时按
// 选中账号的协议能力分发转发，不信任「一定有 anthropic 能力」；单目标沿用
// 既有族判断落通用网关。
func dispatchOpenAICompatibleGateway(c *gin.Context, openAIHandler, genericHandler gin.HandlerFunc) {
	if candidates, ok := compositePoolCandidatePlatforms(c); ok {
		if isCompositeOpenAIFamilyPool(candidates) {
			openAIHandler(c)
			return
		}
		genericHandler(c)
		return
	}
	if isOpenAICompatibleGatewayFamilyPlatform(getGroupPlatform(c)) {
		openAIHandler(c)
		return
	}
	genericHandler(c)
}

// dispatchOpenAICompatibleCountTokens 沿用 count_tokens 的既有语义：openai 与
// 国产兼容供应商走 OpenAI CountTokens，grok 走本地估算；账号池候选全部属于
// 兼容族时进入 OpenAI CountTokens（沿用其原有端点能力/不支持语义），其余池落
// 通用 CountTokens（generic 链路对不可计数账号按排除重选处理）。
func dispatchOpenAICompatibleCountTokens(c *gin.Context, compatibleHandler, grokHandler, genericHandler gin.HandlerFunc) {
	if candidates, ok := compositePoolCandidatePlatforms(c); ok {
		if isCompositeOpenAIFamilyPool(candidates) {
			compatibleHandler(c)
			return
		}
		genericHandler(c)
		return
	}
	switch platform := getGroupPlatform(c); {
	case platform == service.PlatformGrok:
		grokHandler(c)
	case isOpenAICompatibleGatewayFamilyPlatform(platform):
		compatibleHandler(c)
	default:
		genericHandler(c)
	}
}

func tkOpenAICompatMessagesPOST(h *handler.Handlers) gin.HandlerFunc {
	return tkWrapToolDLPFirewall("/v1/messages", func(c *gin.Context) { dispatchOpenAICompatibleGateway(c, h.OpenAIGateway.Messages, h.Gateway.Messages) })
}

func tkOpenAICompatCountTokensPOST(h *handler.Handlers) gin.HandlerFunc {
	return func(c *gin.Context) {
		dispatchOpenAICompatibleCountTokens(c, h.OpenAIGateway.CountTokens, h.OpenAIGateway.GrokCountTokens, h.Gateway.CountTokens)
	}
}

func tkModelsHandler(h *handler.Handlers) gin.HandlerFunc {
	return func(c *gin.Context) {
		if c.Query("format") == "codex" {
			h.Gateway.CodexModels(c)
			return
		}
		if c.Query("client_version") != "" {
			dispatchCodexModelsGateway(c, h.OpenAIGateway.CodexModels, h.Gateway.CodexModels)
			return
		}
		h.Gateway.Models(c)
	}
}

func dispatchCodexModelsGateway(c *gin.Context, openAI, generated gin.HandlerFunc) {
	key, _ := middleware.GetAPIKeyFromContext(c)
	platform := getGroupPlatform(c)
	if platform == service.PlatformOpenAI || platform == service.PlatformComposite || (key != nil && key.IsUniversal()) {
		openAI(c)
		return
	}
	generated(c)
}

// tkGuardResponsesSubpath rejects non-forwardable /responses/*subpath requests
// before scheduling. Forwardable paths: service.IsForwardableOpenAIResponsesRequestPath.
func tkGuardResponsesSubpath(h *handler.Handlers) func(gin.HandlerFunc) gin.HandlerFunc {
	return func(next gin.HandlerFunc) gin.HandlerFunc {
		return func(c *gin.Context) {
			if !service.IsForwardableOpenAIResponsesRequestPath(c) {
				service.MarkOpsClientBusinessLimited(c, service.OpsClientBusinessLimitedReasonLocalPolicyDenied)
				c.AbortWithStatusJSON(http.StatusNotFound, gin.H{
					"error": gin.H{
						"type":    "not_found_error",
						"message": "Unsupported responses subpath",
					},
				})
				return
			}
			if service.IsOpenAIResponsesInputTokensRequestPath(c) {
				if isOpenAIResponsesCompatibleGatewayPlatform(c) {
					h.OpenAIGateway.ResponsesInputTokens(c)
					return
				}
				service.MarkOpsClientBusinessLimited(c, service.OpsClientBusinessLimitedReasonLocalFeatureGate)
				c.AbortWithStatusJSON(http.StatusNotFound, gin.H{"error": gin.H{
					"type": "not_found_error", "message": "Responses input_tokens is not supported for this platform",
				}})
				return
			}
			next(c)
		}
	}
}

func tkOpenAICompatResponsesPOST(h *handler.Handlers) gin.HandlerFunc {
	return tkWrapToolDLPFirewall("/v1/responses", tkWrapHostedToolsLoop(hostedToolProtocolResponses, func(c *gin.Context) {
		dispatchOpenAICompatibleGateway(c, h.OpenAIGateway.Responses, h.Gateway.Responses)
	}))
}

func tkOpenAICompatResponsesWebSocketGET(h *handler.Handlers) gin.HandlerFunc {
	return func(c *gin.Context) {
		h.OpenAIGateway.ResponsesWebSocket(c)
	}
}

func tkOpenAICompatChatCompletionsPOST(h *handler.Handlers) gin.HandlerFunc {
	return tkWrapToolDLPFirewall("/v1/chat/completions", tkWrapHostedToolsLoop(hostedToolProtocolChat, func(c *gin.Context) {
		if getGroupPlatform(c) == service.PlatformComposite && !service.GenericCompositePoolActive(c.Request.Context()) {
			h.OpenAIGateway.ChatCompletions(c)
			return
		}
		dispatchOpenAICompatibleGateway(c, h.OpenAIGateway.ChatCompletions, h.Gateway.ChatCompletions)
	}))
}

func isGrokNativeVideoGenerationRoute(c *gin.Context) bool {
	switch c.FullPath() {
	case "/v1/videos", "/videos", "/v1/videos/generations", "/videos/generations":
		return true
	default:
		return false
	}
}

func isGrokNativeVideoStatusRoute(c *gin.Context) bool {
	switch c.FullPath() {
	case "/v1/videos/:task_id", "/videos/:task_id",
		"/v1/videos/:request_id", "/videos/:request_id",
		"/v1/videos/generations/:request_id", "/videos/generations/:request_id",
		"/v1/videos/edits/:request_id", "/videos/edits/:request_id",
		"/v1/videos/extensions/:request_id", "/videos/extensions/:request_id":
		return true
	default:
		return false
	}
}

func videoTaskRouteID(c *gin.Context) string {
	if c == nil {
		return ""
	}
	if taskID := strings.TrimSpace(c.Param("task_id")); taskID != "" {
		return taskID
	}
	return strings.TrimSpace(c.Param("request_id"))
}

func isGrokNativeVideoContentRoute(c *gin.Context) bool {
	switch c.FullPath() {
	case "/v1/videos/:task_id/content", "/videos/:task_id/content",
		"/v1/videos/:request_id/content", "/videos/:request_id/content",
		"/v1/videos/generations/:request_id/content", "/videos/generations/:request_id/content",
		"/v1/videos/edits/:request_id/content", "/videos/edits/:request_id/content",
		"/v1/videos/extensions/:request_id/content", "/videos/extensions/:request_id/content":
		return true
	default:
		return false
	}
}

// tkOpenAICompatEmbeddingsHandler routes POST /embeddings for OpenAI-compat (incl. newapi) platform groups only.
func tkOpenAICompatEmbeddingsHandler(h *handler.Handlers) gin.HandlerFunc {
	return func(c *gin.Context) {
		if !isOpenAICompatPlatform(getGroupPlatform(c)) {
			c.JSON(http.StatusNotFound, gin.H{
				"error": gin.H{
					"type":    "invalid_request_error",
					"message": "The embeddings API is only available for OpenAI-compatible platform groups",
				},
			})
			return
		}
		h.OpenAIGateway.Embeddings(c)
	}
}

// tkOpenAIImageGenerationsDispatch selects the OpenAI-compat /images/generations
// handler branch. Native OpenAI must use Images (OAuth Codex Image Bridge +
// APIKey relay); Grok uses GrokImages; remaining OpenAI-compat pool members
// keep the APIKey-oriented ImageGenerations forwarder.
func tkOpenAIImageGenerationsDispatch(platform string) string {
	switch platform {
	case service.PlatformAntigravity, service.PlatformGemini:
		return "gemini_images"
	case service.PlatformGrok:
		return "grok_images"
	case service.PlatformOpenAI:
		return "images"
	default:
		if isOpenAICompatPlatform(platform) {
			return "image_generations"
		}
		return "not_found"
	}
}

// tkOpenAICompatImageGenerationsHandler routes POST /images/generations for OpenAI-compat platform groups only.
func tkOpenAICompatImageGenerationsHandler(h *handler.Handlers) gin.HandlerFunc {
	return func(c *gin.Context) {
		c.Request = c.Request.WithContext(service.WithGeminiImagesExecution(c.Request.Context()))
		if service.CandidateUsesNativeGeminiImages(c.Request.Context()) {
			h.Gateway.GeminiImageGenerations(c)
			return
		}
		switch tkOpenAIImageGenerationsDispatch(getGroupPlatform(c)) {
		case "gemini_images":
			h.Gateway.GeminiImageGenerations(c)
			return
		case "grok_images":
			h.OpenAIGateway.GrokImages(c)
			return
		case "images":
			h.OpenAIGateway.Images(c)
			return
		case "image_generations":
			h.OpenAIGateway.ImageGenerations(c)
			return
		default:
			service.MarkOpsClientPolicyDenied(c, service.OpsClientPolicyDeniedReasonLocalFeatureGate)
			c.JSON(http.StatusNotFound, gin.H{
				"error": gin.H{
					"type":    "invalid_request_error",
					"message": "The images API is only available for OpenAI-compatible platform groups",
				},
			})
		}
	}
}

// tkOpenAICompatAudioSpeechHandler routes POST /audio/speech for OpenAI-compat
// platform groups (Ali Token Plan TTS and future character-priced owners).
func tkOpenAICompatAudioSpeechHandler(h *handler.Handlers) gin.HandlerFunc {
	return func(c *gin.Context) {
		if !isOpenAICompatPlatform(getGroupPlatform(c)) {
			service.MarkOpsClientPolicyDenied(c, service.OpsClientPolicyDeniedReasonLocalFeatureGate)
			c.JSON(http.StatusNotFound, gin.H{
				"error": gin.H{
					"type":    "not_found_error",
					"message": "The audio speech API is only available for OpenAI-compatible platform groups",
				},
			})
			return
		}
		h.OpenAIGateway.AudioSpeech(c)
	}
}

func tkOpenAICompatAudioTranscriptionHandler(h *handler.Handlers) gin.HandlerFunc {
	return func(c *gin.Context) {
		if !isOpenAICompatPlatform(getGroupPlatform(c)) {
			service.MarkOpsClientPolicyDenied(c, service.OpsClientPolicyDeniedReasonLocalFeatureGate)
			c.JSON(http.StatusNotFound, gin.H{"error": gin.H{"type": "not_found_error", "message": "The audio transcription API is only available for OpenAI-compatible platform groups"}})
			return
		}
		h.OpenAIGateway.AudioTranscriptions(c)
	}
}

// tkOpenAIImageEditsDispatch selects the /images/edits handler branch.
// Native OpenAI and Grok keep their existing forwarders. A newapi account is
// admitted only when it is an OpenAI-channel relay with its own base URL;
// other newapi channels stay gated because they do not share this edit protocol.
func tkOpenAIImageEditsDispatch(platform string, newAPIOpenAIRelay bool) string {
	switch platform {
	case service.PlatformOpenAI:
		return "images"
	case service.PlatformGrok:
		return "grok_images"
	case service.PlatformNewAPI:
		if newAPIOpenAIRelay {
			return "images"
		}
		return "not_found"
	default:
		return "not_found"
	}
}

// tkOpenAICompatImageEditsHandler routes POST /images/edits.
func tkOpenAICompatImageEditsHandler(h *handler.Handlers) gin.HandlerFunc {
	return func(c *gin.Context) {
		relay := false
		if c.Request != nil {
			relay = service.CandidateNewAPIOpenAIImageEditsAccount(c.Request.Context()) != nil
		}
		switch tkOpenAIImageEditsDispatch(getGroupPlatform(c), relay) {
		case "images":
			h.OpenAIGateway.Images(c)
			return
		case "grok_images":
			h.OpenAIGateway.GrokImages(c)
			return
		default:
			service.MarkOpsClientPolicyDenied(c, service.OpsClientPolicyDeniedReasonLocalFeatureGate)
			c.JSON(http.StatusNotFound, gin.H{
				"error": gin.H{
					"type":    "invalid_request_error",
					"message": "The image edits API is only available for OpenAI platform groups",
				},
			})
		}
	}
}

// tkOpenAICompatVideoSubmitHandler routes POST /video/generations and POST
// /videos for OpenAI-compat (incl. newapi) platform groups only. The async
// video task pipeline is bridge-only (no native sub2api implementation), so
// non-compat groups always 404 here regardless of the underlying platform's
// capabilities. Inlined for consistency with the embeddings / images handlers
// directly above.
func tkOpenAICompatVideoSubmitHandler(h *handler.Handlers) gin.HandlerFunc {
	return func(c *gin.Context) {
		platform := getGroupPlatform(c)
		if platform == service.PlatformGrok && isGrokNativeVideoGenerationRoute(c) {
			h.OpenAIGateway.GrokVideoGeneration(c)
			return
		}
		if platform == service.PlatformOpenAI || platform == service.PlatformNewAPI {
			h.OpenAIGateway.VideoSubmit(c)
			return
		}
		service.MarkOpsClientBusinessLimited(c, service.OpsClientBusinessLimitedReasonLocalFeatureGate)
		c.JSON(http.StatusNotFound, gin.H{
			"error": gin.H{
				"type":    "not_found_error",
				"message": "Videos API is not supported for this platform",
			},
		})
	}
}

func tkOpenAICompatVideoFetchHandler(h *handler.Handlers) gin.HandlerFunc {
	return func(c *gin.Context) {
		platform := getGroupPlatform(c)
		// TokenKey task IDs are resolved and authorized by VideoFetch's registry
		// lookup. A status GET has no request model, so its temporary group cannot
		// identify the submit platform. Route vt_ first even for Grok/composite
		// callers; non-TokenKey IDs retain their platform-specific handlers.
		if strings.HasPrefix(videoTaskRouteID(c), "vt_") {
			h.OpenAIGateway.VideoFetch(c)
			return
		}
		if (platform == service.PlatformGrok || platform == service.PlatformComposite) && isGrokNativeVideoStatusRoute(c) {
			h.OpenAIGateway.GrokVideoStatus(c)
			return
		}
		if platform == service.PlatformNewAPI {
			h.OpenAIGateway.VideoFetch(c)
			return
		}
		service.MarkOpsClientBusinessLimited(c, service.OpsClientBusinessLimitedReasonLocalFeatureGate)
		c.JSON(http.StatusNotFound, gin.H{
			"error": gin.H{
				"type":    "not_found_error",
				"message": "Videos API is not supported for this platform",
			},
		})
	}
}

// tkOpenAICompatGrokVideoEditHandler routes POST /videos/edits for Grok groups only.
func tkOpenAICompatGrokVideoEditHandler(h *handler.Handlers) gin.HandlerFunc {
	return func(c *gin.Context) {
		platform := getGroupPlatform(c)
		if platform == service.PlatformGrok || platform == service.PlatformComposite {
			h.OpenAIGateway.GrokVideoEdit(c)
			return
		}
		service.MarkOpsClientBusinessLimited(c, service.OpsClientBusinessLimitedReasonLocalFeatureGate)
		c.JSON(http.StatusNotFound, gin.H{
			"error": gin.H{
				"type":    "not_found_error",
				"message": "Videos API is not supported for this platform",
			},
		})
	}
}

// tkOpenAICompatGrokVideoExtensionHandler routes POST /videos/extensions for Grok groups only.
func tkOpenAICompatGrokVideoExtensionHandler(h *handler.Handlers) gin.HandlerFunc {
	return func(c *gin.Context) {
		platform := getGroupPlatform(c)
		if platform == service.PlatformGrok || platform == service.PlatformComposite {
			h.OpenAIGateway.GrokVideoExtension(c)
			return
		}
		service.MarkOpsClientBusinessLimited(c, service.OpsClientBusinessLimitedReasonLocalFeatureGate)
		c.JSON(http.StatusNotFound, gin.H{
			"error": gin.H{
				"type":    "not_found_error",
				"message": "Videos API is not supported for this platform",
			},
		})
	}
}

// tkOpenAICompatVideoContentHandler routes GET /videos/:task_id/content for Grok
// native video downloads. Composite groups follow the same path because video
// content requests do not carry a model for composite resolution.
func tkOpenAICompatVideoContentHandler(h *handler.Handlers) gin.HandlerFunc {
	return func(c *gin.Context) {
		if (getGroupPlatform(c) == service.PlatformGrok || getGroupPlatform(c) == service.PlatformComposite) && isGrokNativeVideoContentRoute(c) {
			h.OpenAIGateway.GrokVideoContent(c)
			return
		}
		service.MarkOpsClientBusinessLimited(c, service.OpsClientBusinessLimitedReasonLocalFeatureGate)
		c.JSON(http.StatusNotFound, gin.H{
			"error": gin.H{
				"type":    "not_found_error",
				"message": "Videos API is not supported for this platform",
			},
		})
	}
}

// registerTKOpenAICompatImagePresignRoutes wires the Studio reload path that
// re-mints a short-lived presigned URL for an already-offloaded image.
func registerTKOpenAICompatImagePresignRoutes(routes terminalRouteRegistrar, h *handler.Handlers) {
	routes.Register(http.MethodPost, "/images/presign", Excluded("presign"), h.OpenAIGateway.ImagesPresign)
}

// registerTKOpenAICompatImagePresignRoutesNoPrefix mirrors the above for the
// no-/v1-prefix aliases registered directly on *gin.Engine.
func registerTKOpenAICompatImagePresignRoutesNoPrefix(routes terminalRouteRegistrar, h *handler.Handlers, mw ...gin.HandlerFunc) {
	chain := append(append([]gin.HandlerFunc{}, mw...), h.OpenAIGateway.ImagesPresign)
	routes.Register(http.MethodPost, "/images/presign", Excluded("presign"), chain...)
}

func registerTKOpenAICompatVideoRoutes(routes terminalRouteRegistrar, h *handler.Handlers) {
	submit := tkOpenAICompatVideoSubmitHandler(h)
	fetch := tkOpenAICompatVideoFetchHandler(h)
	routes.Register(http.MethodPost, "/video/generations", AsyncSubmission, submit)
	routes.Register(http.MethodGet, "/video/generations/:task_id", Excluded("status"), fetch)
	routes.Register(http.MethodPost, "/videos", AsyncSubmission, submit)
	routes.Register(http.MethodGet, "/videos/:task_id", Excluded("status"), fetch)
	routes.Register(http.MethodGet, "/videos/:task_id/content", Excluded("content_fetch"), tkOpenAICompatVideoContentHandler(h))
	routes.Register(http.MethodPost, "/videos/generations", AsyncSubmission, submit)
	routes.Register(http.MethodPost, "/videos/edits", AsyncSubmission, tkOpenAICompatGrokVideoEditHandler(h))
	routes.Register(http.MethodPost, "/videos/extensions", AsyncSubmission, tkOpenAICompatGrokVideoExtensionHandler(h))
	routes.Register(http.MethodGet, "/videos/generations/:request_id", Excluded("status"), fetch)
	routes.Register(http.MethodGet, "/videos/edits/:request_id", Excluded("status"), fetch)
	routes.Register(http.MethodGet, "/videos/extensions/:request_id", Excluded("status"), fetch)
	routes.Register(http.MethodGet, "/videos/generations/:request_id/content", Excluded("content_fetch"), tkOpenAICompatVideoContentHandler(h))
	routes.Register(http.MethodGet, "/videos/edits/:request_id/content", Excluded("content_fetch"), tkOpenAICompatVideoContentHandler(h))
	routes.Register(http.MethodGet, "/videos/extensions/:request_id/content", Excluded("content_fetch"), tkOpenAICompatVideoContentHandler(h))
}

// registerTKOpenAICompatVideoRoutesNoPrefix mirrors the above for the
// no-/v1-prefix aliases registered directly on *gin.Engine. Same handler
// pair, same middleware chain as the sibling unprefixed routes
// (chat/completions, embeddings, images/generations).
func registerTKOpenAICompatVideoRoutesNoPrefix(routes terminalRouteRegistrar, h *handler.Handlers, mw ...gin.HandlerFunc) {
	submit := tkOpenAICompatVideoSubmitHandler(h)
	fetch := tkOpenAICompatVideoFetchHandler(h)
	chain := func(handler gin.HandlerFunc) []gin.HandlerFunc {
		out := make([]gin.HandlerFunc, 0, len(mw)+1)
		out = append(out, mw...)
		out = append(out, handler)
		return out
	}
	routes.Register(http.MethodPost, "/video/generations", AsyncSubmission, chain(submit)...)
	routes.Register(http.MethodGet, "/video/generations/:task_id", Excluded("status"), chain(fetch)...)
	routes.Register(http.MethodPost, "/videos", AsyncSubmission, chain(submit)...)
	routes.Register(http.MethodGet, "/videos/:task_id", Excluded("status"), chain(fetch)...)
	routes.Register(http.MethodGet, "/videos/:task_id/content", Excluded("content_fetch"), chain(tkOpenAICompatVideoContentHandler(h))...)
	routes.Register(http.MethodPost, "/videos/generations", AsyncSubmission, chain(submit)...)
	routes.Register(http.MethodPost, "/videos/edits", AsyncSubmission, chain(tkOpenAICompatGrokVideoEditHandler(h))...)
	routes.Register(http.MethodPost, "/videos/extensions", AsyncSubmission, chain(tkOpenAICompatGrokVideoExtensionHandler(h))...)
	routes.Register(http.MethodGet, "/videos/generations/:request_id", Excluded("status"), chain(fetch)...)
	routes.Register(http.MethodGet, "/videos/edits/:request_id", Excluded("status"), chain(fetch)...)
	routes.Register(http.MethodGet, "/videos/extensions/:request_id", Excluded("status"), chain(fetch)...)
	routes.Register(http.MethodGet, "/videos/generations/:request_id/content", Excluded("content_fetch"), chain(tkOpenAICompatVideoContentHandler(h))...)
	routes.Register(http.MethodGet, "/videos/edits/:request_id/content", Excluded("content_fetch"), chain(tkOpenAICompatVideoContentHandler(h))...)
	routes.Register(http.MethodGet, "/videos/extensions/:request_id/content", Excluded("content_fetch"), chain(tkOpenAICompatVideoContentHandler(h))...)
}
