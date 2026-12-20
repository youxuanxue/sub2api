package handler

import (
	"encoding/json"
	"net/http"

	"github.com/Wei-Shaw/sub2api/internal/pkg/antigravity"
	"github.com/Wei-Shaw/sub2api/internal/pkg/gemini"
	"github.com/Wei-Shaw/sub2api/internal/server/middleware"
	"github.com/Wei-Shaw/sub2api/internal/service"

	"github.com/gin-gonic/gin"
)

// tkGeminiV1BetaWriteCompositeAntigravityModel 处理 composite 分组已经解析到
// Antigravity 的 GET /v1beta/models/{model}。Gemini 上游模型直接回静态目录；
// Claude 等非 Gemini 模型拒绝。未解析到 Antigravity 时返回 false，由调用方报错。
func tkGeminiV1BetaWriteCompositeAntigravityModel(c *gin.Context, apiKey *service.APIKey, modelName string) bool {
	if c == nil || c.Request == nil || apiKey == nil || apiKey.Group == nil || apiKey.Group.Platform != service.PlatformComposite {
		return false
	}
	platform, ok := service.ResolvedTargetPlatformFromContext(c.Request.Context())
	if !ok || platform != service.PlatformAntigravity {
		return false
	}
	upstream := modelName
	if resolved, ok := service.ResolvedUpstreamModelFromContext(c.Request.Context()); ok && resolved != "" {
		upstream = resolved
	}
	if !isAntigravityGeminiModel(upstream) {
		googleError(c, http.StatusBadRequest, "API key group cannot serve native Gemini requests")
		return true
	}
	c.JSON(http.StatusOK, antigravity.FallbackGeminiModel(upstream))
	return true
}

func geminiV1BetaGroupPlatformAllowed(apiKey *service.APIKey) bool {
	if apiKey == nil || apiKey.Group == nil {
		return false
	}
	switch apiKey.Group.Platform {
	case service.PlatformGemini, service.PlatformAntigravity:
		return true
	case service.PlatformNewAPI:
		// Direct newapi keys remain outside the native Gemini surface. Universal
		// routing has already proved exact Vertex account/model serviceability
		// before replacing the key's backing group.
		return apiKey.IsUniversal()
	default:
		return false
	}
}

// tkGeminiV1BetaTryForceAntigravityListModels serves the static Antigravity
// model list when the request is on a force-platform Antigravity route.
func (h *GatewayHandler) tkGeminiV1BetaTryForceAntigravityListModels(c *gin.Context, forcePlatform string, models []gemini.Model) bool {
	if forcePlatform != service.PlatformAntigravity {
		return false
	}
	writeGroupGeminiModels(c, gemini.ModelsListResponse{Models: models})
	return true
}

// tkGeminiV1BetaListModelsCatalogFallback writes the CatalogPolicy-projected
// Gemini models list used when Gemini accounts are absent or upstream falls back.
func (h *GatewayHandler) tkGeminiV1BetaListModelsCatalogFallback(c *gin.Context) {
	writeGroupGeminiModels(c, h.tkGeminiFallbackModelsList(c.Request.Context()))
}

func writeGroupGeminiModels(c *gin.Context, models any) {
	key, _ := middleware.GetAPIKeyFromContext(c)
	groupFilter := key != nil && !key.IsUniversal() && key.Group != nil && key.Group.ModelAllowlistEnabled()
	keyFilter := key != nil && key.ModelAllowlistEnabled()
	if groupFilter || keyFilter {
		body, err := json.Marshal(models)
		if err != nil {
			googleError(c, http.StatusInternalServerError, "Failed to build model list")
			return
		}
		if groupFilter {
			filtered, _, ok := filterUpstreamGeminiModelsBody(body, key.Group.ModelAllowlist)
			if !ok {
				googleError(c, http.StatusInternalServerError, "Failed to filter model list")
				return
			}
			body = filtered
		}
		if keyFilter {
			filtered, _, ok := filterUpstreamGeminiModelsBody(body, key.ModelAllowlist)
			if !ok {
				googleError(c, http.StatusInternalServerError, "Failed to filter model list")
				return
			}
			body = filtered
		}
		c.Data(http.StatusOK, "application/json", body)
		return
	}
	c.JSON(http.StatusOK, models)
}

// tkGeminiV1BetaTryForceAntigravityGetModel serves Antigravity static model
// metadata for force-platform Antigravity routes.
func (h *GatewayHandler) tkGeminiV1BetaTryForceAntigravityGetModel(c *gin.Context, forcePlatform, modelName string) bool {
	if forcePlatform != service.PlatformAntigravity {
		return false
	}
	c.JSON(http.StatusOK, antigravity.FallbackGeminiModel(modelName))
	return true
}

// tkGeminiV1BetaGetModelAntigravityFallback writes static Gemini model metadata
// when only Antigravity accounts are available for the group.
func (h *GatewayHandler) tkGeminiV1BetaGetModelAntigravityFallback(c *gin.Context, modelName string) {
	c.JSON(http.StatusOK, gemini.FallbackModel(modelName))
}

// Candidate ingress already bounds authorization; the actual account and Plan
// decide protocol compatibility. A backing billing group is not an execution gate.
func geminiV1BetaRequestPlatformAllowed(c *gin.Context, key *service.APIKey) bool {
	return key != nil && ((c != nil && c.Request != nil && service.CandidateRequestFromContext(c.Request.Context()) != nil) || geminiV1BetaGroupPlatformAllowed(key))
}
