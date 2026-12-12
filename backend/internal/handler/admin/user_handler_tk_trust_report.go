package admin

import (
	"github.com/Wei-Shaw/sub2api/internal/pkg/response"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
)

// BatchUpdateTrustReportRequest represents POST /api/v1/admin/users/batch-trust-report.
type BatchUpdateTrustReportRequest struct {
	UserIDs            []int64 `json:"user_ids"`
	TrustReportEnabled *bool   `json:"trust_report_enabled"`
}

// BatchUpdateTrustReport toggles users.trust_report_enabled for up to 500 selected users.
func (h *UserHandler) BatchUpdateTrustReport(c *gin.Context) {
	var req BatchUpdateTrustReportRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		response.BadRequest(c, "Invalid request: "+err.Error())
		return
	}
	if req.TrustReportEnabled == nil {
		response.BadRequest(c, "trust_report_enabled is required")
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
	if batchSvc, ok := h.adminService.(service.UserTrustReportBatchService); ok {
		affected, err := batchSvc.BatchUpdateTrustReportEnabled(ctx, req.UserIDs, *req.TrustReportEnabled)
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
			TrustReportEnabled: req.TrustReportEnabled,
			ActorAdminID:       actorID,
		}); err != nil {
			response.ErrorFrom(c, err)
			return
		}
		affected++
	}
	response.Success(c, gin.H{"affected": affected})
}
