package handler

import (
	"github.com/Wei-Shaw/sub2api/internal/pkg/response"
	middleware2 "github.com/Wei-Shaw/sub2api/internal/server/middleware"
	"github.com/gin-gonic/gin"
)

// TrustReportUserResponse is the payload returned by GET /api/v1/user/trust-report
// to authenticated customers whose account has trust_report_enabled=true (or admins).
type TrustReportUserResponse struct {
	Configured    bool   `json:"configured"`
	PublicEnabled bool   `json:"public_enabled"`
	Title         string `json:"title"`
	UpdatedAt     string `json:"updated_at"`
	HTML          string `json:"html,omitempty"`
}

// GetMyTrustReport handles GET /api/v1/user/trust-report.
// Only users with users.trust_report_enabled=true (or role=admin) may read the report,
// decoupling customer console access from the unauthenticated /trust link toggle.
func (h *UserHandler) GetMyTrustReport(store TrustReportStore) gin.HandlerFunc {
	return func(c *gin.Context) {
		subject, ok := middleware2.GetAuthSubjectFromContext(c)
		if !ok || subject.UserID <= 0 {
			response.Unauthorized(c, "User not authenticated")
			return
		}
		if h == nil || h.userService == nil {
			response.InternalError(c, "User service is not configured")
			return
		}

		ctx := c.Request.Context()
		u, err := h.userService.GetByID(ctx, subject.UserID)
		if err != nil {
			response.ErrorFrom(c, err)
			return
		}
		if !u.IsAdmin() && !u.TrustReportEnabled {
			response.Forbidden(c, "Trust report access is not enabled for this account")
			return
		}

		if store == nil {
			response.Success(c, TrustReportUserResponse{Configured: false, PublicEnabled: false})
			return
		}

		publicEnabled := store.IsTrustReportPublicEnabled(ctx)
		html, meta, configured, err := store.GetTrustReport(ctx)
		if err != nil {
			response.InternalError(c, "Failed to load trust report")
			return
		}
		if !configured || meta == nil {
			response.Success(c, TrustReportUserResponse{
				Configured:    false,
				PublicEnabled: publicEnabled,
			})
			return
		}

		response.Success(c, TrustReportUserResponse{
			Configured:    true,
			PublicEnabled: publicEnabled,
			Title:         meta.Title,
			UpdatedAt:     meta.UpdatedAt,
			HTML:          html,
		})
	}
}
