package admin

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/Wei-Shaw/sub2api/internal/pkg/response"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
)

// BulkUpdateUserStatusRequest represents POST /api/v1/admin/users/bulk-status.
type BulkUpdateUserStatusRequest struct {
	UserIDs []int64 `json:"user_ids"`
	Status  string  `json:"status"`
}

func parseAdminUserTierQuery(c *gin.Context) (string, error) {
	if c == nil {
		return service.UserTierAll, nil
	}
	return service.NormalizeUserTier(c.Query("tier"))
}

func parseAdminUserTierBaseFilters(c *gin.Context) service.UserListFilters {
	search := strings.TrimSpace(c.Query("search"))
	if runes := []rune(search); len(runes) > 100 {
		search = string(runes[:100])
	}
	filters := service.UserListFilters{
		Status:     c.Query("status"),
		Role:       c.Query("role"),
		Search:     search,
		GroupName:  strings.TrimSpace(c.Query("group_name")),
		Attributes: parseAttributeFilters(c),
	}
	if raw := strings.TrimSpace(c.Query("api_key_group_id")); raw != "" {
		if id, parseErr := strconv.ParseInt(raw, 10, 64); parseErr == nil && id > 0 {
			filters.APIKeyGroupID = id
		}
	}
	return filters
}

// GetTierCounts returns { all, active_paid, trial_watch, dormant } counts over the filtered user base query.
// GET /api/v1/admin/users/tier-counts
func (h *UserHandler) GetTierCounts(c *gin.Context) {
	tierSvc, ok := h.adminService.(service.AdminUserTierService)
	if !ok {
		response.InternalError(c, "User tier service is not available")
		return
	}
	filters := parseAdminUserTierBaseFilters(c)
	counts, err := tierSvc.GetUserTierCounts(c.Request.Context(), filters)
	if err != nil {
		response.ErrorFrom(c, err)
		return
	}
	response.Success(c, counts)
}

// BulkUpdateStatus bulk-disables or bulk-enables selected non-admin users in 1 click.
// POST /api/v1/admin/users/bulk-status
func (h *UserHandler) BulkUpdateStatus(c *gin.Context) {
	var req BulkUpdateUserStatusRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		response.BadRequest(c, "Invalid request: "+err.Error())
		return
	}
	if len(req.UserIDs) == 0 {
		response.BadRequest(c, "user_ids is required")
		return
	}
	if len(req.UserIDs) > service.MaxBulkUpdateUserStatus {
		response.BadRequest(c, fmt.Sprintf("user_ids cannot exceed %d", service.MaxBulkUpdateUserStatus))
		return
	}
	status := strings.ToLower(strings.TrimSpace(req.Status))
	if status != service.StatusActive && status != service.StatusDisabled {
		response.BadRequest(c, "status must be active or disabled")
		return
	}

	ctx := c.Request.Context()
	actorID := getAdminIDFromContext(c)
	if tierSvc, ok := h.adminService.(service.AdminUserTierService); ok {
		res, err := tierSvc.BulkUpdateUserStatus(ctx, req.UserIDs, status, actorID)
		if err != nil {
			response.ErrorFrom(c, err)
			return
		}
		response.Success(c, res)
		return
	}

	// Fallback for lightweight AdminService stubs in handler tests.
	seen := make(map[int64]struct{}, len(req.UserIDs))
	updatedIDs := make([]int64, 0, len(req.UserIDs))
	skippedAdmin := 0
	requested := 0
	for _, uid := range req.UserIDs {
		if uid <= 0 {
			continue
		}
		if _, dup := seen[uid]; dup {
			continue
		}
		seen[uid] = struct{}{}
		requested++
		target, err := h.adminService.GetUser(ctx, uid)
		if err != nil || target == nil {
			continue
		}
		if target.Role == service.RoleAdmin {
			skippedAdmin++
			continue
		}
		if target.Status == status {
			continue
		}
		if _, err := h.adminService.UpdateUser(ctx, uid, &service.UpdateUserInput{
			Status:       status,
			ActorAdminID: actorID,
		}); err != nil {
			response.ErrorFrom(c, err)
			return
		}
		updatedIDs = append(updatedIDs, uid)
	}
	response.Success(c, &service.BulkUpdateUserStatusResult{
		Status:       status,
		Requested:    requested,
		Affected:     len(updatedIDs),
		SkippedAdmin: skippedAdmin,
		UpdatedIDs:   updatedIDs,
	})
}
