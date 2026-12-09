package handler

import (
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
	"go.uber.org/zap"
)

// Validate the configured scheduling group before admitting OpenAI-compatible requests.
func tkCCOnlyFallbackGroupValid(fallback *service.Group) bool {
	if fallback == nil {
		return false
	}
	// Loop guard: a CC-only fallback would re-trigger the same 403.
	if fallback.ClaudeCodeOnly {
		return false
	}
	// Composite groups select an executor after resolving the requested model.
	if fallback.Platform != service.PlatformAnthropic && fallback.Platform != service.PlatformComposite {
		return false
	}
	return fallback.IsActive()
}

// tkResolveCCOnlyFallback validates the scheduling group. The caller bills the authenticated key.
func (h *GatewayHandler) tkResolveCCOnlyFallback(
	c *gin.Context,
	apiKey *service.APIKey,
	reqLog *zap.Logger,
	writeForbidden func(),
	writeBillingError func(status int, code, message string),
) (fallbackAPIKey *service.APIKey, handled bool) {
	if service.CandidateRequestFromContext(c.Request.Context()) != nil {
		writeForbidden()
		return nil, true
	}
	const ccOnlyForbiddenLog = "gateway.cc_only_fallback"

	if apiKey == nil || apiKey.Group == nil || apiKey.Group.FallbackGroupID == nil || *apiKey.Group.FallbackGroupID <= 0 {
		// No fallback configured — keep the existing 403.
		writeForbidden()
		return nil, true
	}

	fallbackGroupID := *apiKey.Group.FallbackGroupID
	fallbackGroup, err := h.gatewayService.ResolveGroupByID(c.Request.Context(), fallbackGroupID)
	if err != nil || fallbackGroup == nil {
		reqLog.Warn(ccOnlyForbiddenLog+".resolve_failed",
			zap.Int64("fallback_group_id", fallbackGroupID), zap.Error(err))
		writeForbidden()
		return nil, true
	}

	if !tkCCOnlyFallbackGroupValid(fallbackGroup) {
		reqLog.Warn(ccOnlyForbiddenLog+".invalid",
			zap.Int64("fallback_group_id", fallbackGroup.ID),
			zap.String("fallback_platform", fallbackGroup.Platform),
			zap.Bool("fallback_claude_code_only", fallbackGroup.ClaudeCodeOnly),
			zap.String("fallback_status", fallbackGroup.Status),
		)
		writeForbidden()
		return nil, true
	}

	clonedAPIKey := cloneAPIKeyWithGroup(apiKey, fallbackGroup)
	reqLog.Info(ccOnlyForbiddenLog+".routed",
		zap.Any("from_group_id", apiKey.GroupID),
		zap.Int64("fallback_group_id", fallbackGroup.ID),
	)
	return clonedAPIKey, false
}

// tkCCOnlyForbiddenMessage is the canonical CC-only rejection message, shared by
// both OpenAI-compat handlers so the 403 text stays identical to upstream.
const tkCCOnlyForbiddenMessage = "This group is restricted to Claude Code clients (/v1/messages only)"
