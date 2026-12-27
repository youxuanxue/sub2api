package admin

import (
	"context"
	"strconv"

	"github.com/Wei-Shaw/sub2api/internal/handler/dto"
	"github.com/Wei-Shaw/sub2api/internal/pkg/response"
	"github.com/Wei-Shaw/sub2api/internal/service"

	"github.com/gin-gonic/gin"
)

type adminUserAPIKeyCreator interface {
	CreateAsAdmin(ctx context.Context, userID int64, req service.CreateAPIKeyRequest) (*service.APIKey, error)
}

type adminAPIKeyUpdater interface {
	Update(ctx context.Context, id int64, userID int64, req service.UpdateAPIKeyRequest) (*service.APIKey, error)
}

// AdminAPIKeyHandler handles admin API key management
type AdminAPIKeyHandler struct {
	adminService  service.AdminService
	apiKeyCreator adminUserAPIKeyCreator
	apiKeyUpdater adminAPIKeyUpdater
}

// NewAdminAPIKeyHandler creates a new admin API key handler
func NewAdminAPIKeyHandler(adminService service.AdminService, apiKeyService *service.APIKeyService) *AdminAPIKeyHandler {
	return &AdminAPIKeyHandler{
		adminService:  adminService,
		apiKeyCreator: apiKeyService,
		apiKeyUpdater: apiKeyService,
	}
}

// AdminCreateUserAPIKeyRequest is the admin payload for issuing a user API key.
type AdminCreateUserAPIKeyRequest struct {
	Name                    string                       `json:"name" binding:"required"`
	GroupID                 *int64                       `json:"group_id"`
	RoutingMode             *string                      `json:"routing_mode" binding:"omitempty,oneof=direct universal"`
	CustomKey               *string                      `json:"custom_key"`
	IPWhitelist             []string                     `json:"ip_whitelist"`
	IPBlacklist             []string                     `json:"ip_blacklist"`
	Quota                   *float64                     `json:"quota"`
	ExpiresInDays           *int                         `json:"expires_in_days"`
	RateLimit5h             *float64                     `json:"rate_limit_5h"`
	RateLimit1d             *float64                     `json:"rate_limit_1d"`
	RateLimit7d             *float64                     `json:"rate_limit_7d"`
	RoutingPreference       *string                      `json:"routing_preference" binding:"omitempty,oneof=default tokensea_first"`
	QuotaNotifyEnabled      *bool                        `json:"quota_notify_enabled"`
	QuotaNotifyEmail        *string                      `json:"quota_notify_email"`
	QuotaNotifyWebhookURL   *string                      `json:"quota_notify_webhook_url"`
	QuotaNotifyThresholdPct *int                         `json:"quota_notify_threshold_pct"`
	AutoRouteMode           *string                      `json:"auto_route_mode"`
	ModelAllowlist          *service.GroupModelAllowlist `json:"model_allowlist,omitempty"`
	ToolDLPPolicy           *service.APIKeyToolDLPPolicy `json:"tool_dlp_policy,omitempty"`
}

// AdminUpdateAPIKeyGroupRequest represents the request to update an API key.
type AdminUpdateAPIKeyGroupRequest struct {
	GroupID                 *int64                       `json:"group_id"`               // nil=不修改, 0=解绑, >0=绑定到目标分组
	ResetRateLimitUsage     *bool                        `json:"reset_rate_limit_usage"` // true=重置 5h/1d/7d 限速用量
	RoutingPreference       *string                      `json:"routing_preference" binding:"omitempty,oneof=default tokensea_first"`
	QuotaNotifyEnabled      *bool                        `json:"quota_notify_enabled"`
	QuotaNotifyEmail        *string                      `json:"quota_notify_email"`
	QuotaNotifyWebhookURL   *string                      `json:"quota_notify_webhook_url"`
	QuotaNotifyThresholdPct *int                         `json:"quota_notify_threshold_pct"`
	AutoRouteMode           *string                      `json:"auto_route_mode"`
	ModelAllowlist          *service.GroupModelAllowlist `json:"model_allowlist,omitempty"`
	ToolDLPPolicy           *service.APIKeyToolDLPPolicy `json:"tool_dlp_policy,omitempty"`
}

// UpdateGroup handles updating an API key's admin-managed fields.
// PUT /api/v1/admin/api-keys/:id
func (h *AdminAPIKeyHandler) UpdateGroup(c *gin.Context) {
	keyID, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil {
		response.BadRequest(c, "Invalid API key ID")
		return
	}

	var req AdminUpdateAPIKeyGroupRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		response.InvalidRequest(c)
		return
	}

	var resetKey *service.APIKey
	if req.ResetRateLimitUsage != nil && *req.ResetRateLimitUsage {
		resetKey, err = h.adminService.AdminResetAPIKeyRateLimitUsage(c.Request.Context(), keyID)
		if err != nil {
			response.ErrorFrom(c, err)
			return
		}
	}

	result, err := h.adminService.AdminUpdateAPIKeyGroupID(c.Request.Context(), keyID, req.GroupID)
	if err != nil {
		response.ErrorFrom(c, err)
		return
	}
	if resetKey != nil && req.GroupID == nil {
		result.APIKey = resetKey
	}
	if req.RoutingPreference != nil ||
		req.QuotaNotifyEnabled != nil ||
		req.QuotaNotifyEmail != nil ||
		req.QuotaNotifyWebhookURL != nil ||
		req.QuotaNotifyThresholdPct != nil ||
		req.AutoRouteMode != nil ||
		req.ModelAllowlist != nil ||
		req.ToolDLPPolicy != nil {
		if h.apiKeyUpdater == nil || result.APIKey == nil {
			response.InternalError(c, "API key updater is not configured")
			return
		}
		updated, updateErr := h.apiKeyUpdater.Update(c.Request.Context(), keyID, result.APIKey.UserID, service.UpdateAPIKeyRequest{
			RoutingPreference:       req.RoutingPreference,
			QuotaNotifyEnabled:      req.QuotaNotifyEnabled,
			QuotaNotifyEmail:        req.QuotaNotifyEmail,
			QuotaNotifyWebhookURL:   req.QuotaNotifyWebhookURL,
			QuotaNotifyThresholdPct: req.QuotaNotifyThresholdPct,
			AutoRouteMode:           req.AutoRouteMode,
			ModelAllowlist:          req.ModelAllowlist,
			ToolDLPPolicy:           req.ToolDLPPolicy,
		})
		if updateErr != nil {
			response.ErrorFrom(c, updateErr)
			return
		}
		result.APIKey = updated
	}

	resp := struct {
		APIKey                 *dto.APIKey `json:"api_key"`
		AutoGrantedGroupAccess bool        `json:"auto_granted_group_access"`
		GrantedGroupID         *int64      `json:"granted_group_id,omitempty"`
		GrantedGroupName       string      `json:"granted_group_name,omitempty"`
	}{
		APIKey:                 dto.APIKeyFromService(result.APIKey),
		AutoGrantedGroupAccess: result.AutoGrantedGroupAccess,
		GrantedGroupID:         result.GrantedGroupID,
		GrantedGroupName:       result.GrantedGroupName,
	}
	response.Success(c, resp)
}

// CreateForUser issues a new API key for the target user.
// POST /api/v1/admin/users/:id/api-keys
func (h *AdminAPIKeyHandler) CreateForUser(c *gin.Context) {
	userID, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil {
		response.BadRequest(c, "Invalid user ID")
		return
	}

	var req AdminCreateUserAPIKeyRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		response.InvalidRequest(c)
		return
	}

	svcReq := service.CreateAPIKeyRequest{
		Name:                    req.Name,
		GroupID:                 req.GroupID,
		RoutingMode:             req.RoutingMode,
		RoutingPreference:       req.RoutingPreference,
		CustomKey:               req.CustomKey,
		IPWhitelist:             req.IPWhitelist,
		IPBlacklist:             req.IPBlacklist,
		ExpiresInDays:           req.ExpiresInDays,
		QuotaNotifyEnabled:      req.QuotaNotifyEnabled,
		QuotaNotifyEmail:        req.QuotaNotifyEmail,
		QuotaNotifyWebhookURL:   req.QuotaNotifyWebhookURL,
		QuotaNotifyThresholdPct: req.QuotaNotifyThresholdPct,
		AutoRouteMode:           req.AutoRouteMode,
		ModelAllowlist:          req.ModelAllowlist,
		ToolDLPPolicy:           req.ToolDLPPolicy,
	}
	if req.Quota != nil {
		svcReq.Quota = *req.Quota
	}
	if req.RateLimit5h != nil {
		svcReq.RateLimit5h = *req.RateLimit5h
	}
	if req.RateLimit1d != nil {
		svcReq.RateLimit1d = *req.RateLimit1d
	}
	if req.RateLimit7d != nil {
		svcReq.RateLimit7d = *req.RateLimit7d
	}

	idempotencyPayload := map[string]any{
		"user_id":            userID,
		"name":               req.Name,
		"group_id":           req.GroupID,
		"routing_mode":       req.RoutingMode,
		"routing_preference": req.RoutingPreference,
		"auto_route_mode":    req.AutoRouteMode,
		"model_allowlist":    req.ModelAllowlist,
		"tool_dlp_policy":    req.ToolDLPPolicy,
	}

	executeAdminIdempotentJSON(c, "admin.users.api_keys.create", idempotencyPayload, service.DefaultWriteIdempotencyTTL(), func(ctx context.Context) (any, error) {
		if _, err := h.adminService.GetUser(ctx, userID); err != nil {
			return nil, err
		}
		key, err := h.apiKeyCreator.CreateAsAdmin(ctx, userID, svcReq)
		if err != nil {
			return nil, err
		}
		return dto.APIKeyFromService(key), nil
	})
}
