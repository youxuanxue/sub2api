package admin

import (
	"github.com/Wei-Shaw/sub2api/internal/pkg/response"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
)

// BatchUpdateAffiliateRequest represents POST /api/v1/admin/users/batch-affiliate.
type BatchUpdateAffiliateRequest struct {
	UserIDs          []int64 `json:"user_ids"`
	AffiliateEnabled *bool   `json:"affiliate_enabled"`
}

// BatchUpdateAffiliate toggles users.affiliate_enabled for up to 500 selected users.
func (h *UserHandler) BatchUpdateAffiliate(c *gin.Context) {
	var req BatchUpdateAffiliateRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		response.BadRequest(c, "Invalid request: "+err.Error())
		return
	}
	if req.AffiliateEnabled == nil {
		response.BadRequest(c, "affiliate_enabled is required")
		return
	}
	if len(req.UserIDs) == 0 {
		response.BadRequest(c, "user_ids is required")
		return
	}
	if len(req.UserIDs) > 500 {
		response.BadRequest(c, "user_ids cannot exceed 500")
		return
	}

	ctx := c.Request.Context()
	if batchSvc, ok := h.adminService.(service.UserAffiliateBatchService); ok {
		affected, err := batchSvc.BatchUpdateAffiliateEnabled(ctx, req.UserIDs, *req.AffiliateEnabled)
		if err != nil {
			response.ErrorFrom(c, err)
			return
		}
		response.Success(c, gin.H{"affected": affected})
		return
	}

	actorID := getAdminIDFromContext(c)
	affected := 0
	for _, uid := range req.UserIDs {
		if uid <= 0 {
			continue
		}
		if _, err := h.adminService.UpdateUser(ctx, uid, &service.UpdateUserInput{
			AffiliateEnabled: req.AffiliateEnabled,
			ActorAdminID:     actorID,
		}); err != nil {
			response.ErrorFrom(c, err)
			return
		}
		affected++
	}
	response.Success(c, gin.H{"affected": affected})
}
