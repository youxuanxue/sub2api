package handler

import (
	"context"
	"net/http"
	"strings"

	"github.com/Wei-Shaw/sub2api/internal/pkg/typesafe"
	middleware2 "github.com/Wei-Shaw/sub2api/internal/server/middleware"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
)

func (h *GatewayHandler) CodexModels(c *gin.Context) {
	if isDiscoveryClientCanceled(c, nil) {
		return
	}
	apiKey, ok := middleware2.GetAPIKeyFromContext(c)
	if !ok || apiKey == nil || apiKey.Group == nil {
		h.errorResponse(c, http.StatusUnauthorized, "invalid_request_error", "API key group is required")
		return
	}

	forcedPlatform := ""
	if value, exists := middleware2.GetForcePlatformFromContext(c); exists {
		forcedPlatform = strings.TrimSpace(value)
	}
	modelIDs := h.codexModelIDsForGroup(c.Request.Context(), apiKey.Group, forcedPlatform)
	if useCandidateModelDiscovery(h.tkCapabilities, apiKey) {
		capabilities, err := h.universalCapabilities(c.Request.Context(), apiKey, service.UniversalProtocolCodex)
		if err != nil {
			if isDiscoveryClientCanceled(c, err) {
				return
			}
			h.errorResponse(c, http.StatusInternalServerError, "api_error", "Codex model discovery unavailable")
			return
		}
		modelIDs = directCustomCapabilityIDs(apiKey, capabilityModelIDs(capabilities, service.UniversalModalityChat))
	}
	if apiKey.Group.CustomModelsListEnabled() {
		modelIDs = filterModelsByCustomList(modelIDs, nil, apiKey.Group.ModelsListConfig.Models)
	}
	modelIDs = service.FilterCodexModelIDsForGroup(modelIDs, apiKey.Group)
	if apiKey.ModelAllowlistEnabled() {
		modelIDs = apiKey.ModelAllowlist.FilterForListing(modelIDs)
	}
	modelIDs = omitTypeSafeFromChatCatalog(modelIDs)
	body, err := h.gatewayService.BuildCodexModelsManifestForGroup(
		c.Request.Context(),
		apiKey.Group,
		forcedPlatform,
		modelIDs,
	)
	if err != nil {
		if isDiscoveryClientCanceled(c, err) {
			return
		}
		h.errorResponse(c, http.StatusInternalServerError, "api_error", "Failed to build Codex models manifest")
		return
	}
	etag := service.CodexModelsManifestETag(body)
	c.Header("ETag", etag)
	if service.CodexModelsManifestETagMatches(c.GetHeader("If-None-Match"), etag) {
		c.Status(http.StatusNotModified)
		c.Writer.WriteHeaderNow()
		return
	}
	c.Data(http.StatusOK, "application/json", body)
}

func (h *GatewayHandler) codexModelIDsForGroup(ctx context.Context, group *service.Group, platformOverride string) []string {
	if h == nil || h.gatewayService == nil || group == nil {
		return nil
	}

	groupID := &group.ID
	platform := strings.TrimSpace(platformOverride)
	if platform == "" {
		platform = group.Platform
	}
	if platform == service.PlatformComposite {
		availableModels := omitTypeSafeFromChatCatalog(h.compositeAvailableModels(ctx, groupID, service.CompositeRouteEndpointResponses, false))
		fallbackModels := omitTypeSafeFromChatCatalog(defaultCodexModelIDsForPlatform(service.PlatformComposite))
		models := availableModels
		if len(models) == 0 {
			models = fallbackModels
		}
		if group.ModelAllowlistEnabled() {
			models = group.ModelAllowlist.FilterForListing(models)
		}
		if filtered, err := h.gatewayService.FilterCompositeCodexModels(ctx, group.ID, models); err == nil {
			return filtered
		}
		return models
	}

	availableModels := h.gatewayService.GetAvailableModels(ctx, groupID, platform)
	fallbackModels := defaultCodexModelIDsForPlatform(platform)
	availableModels = h.tkFilterModelIDs(ctx, platform, availableModels)
	if h.tkModelListFilter != nil {
		fallbackModels = h.servableIDs(ctx, platform)
	}
	if group.ModelAllowlistEnabled() {
		return group.ModelAllowlist.FilterForListing(modelListingSource(platform, availableModels, fallbackModels))
	}
	if len(availableModels) > 0 {
		return availableModels
	}
	return fallbackModels
}

func omitTypeSafeFromChatCatalog(models []string) []string {
	if len(models) == 0 {
		return models
	}
	filtered := make([]string, 0, len(models))
	for _, model := range models {
		if strings.TrimSpace(model) == typesafe.JevLatestModel {
			continue
		}
		filtered = append(filtered, model)
	}
	return filtered
}
