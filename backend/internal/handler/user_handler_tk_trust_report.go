package handler

import (
	"github.com/Wei-Shaw/sub2api/internal/pkg/response"
	middleware2 "github.com/Wei-Shaw/sub2api/internal/server/middleware"
	"github.com/gin-gonic/gin"
)

// TrustReportUserResponse is the payload returned by GET /api/v1/user/trust-report
// to authenticated customers when global trust_report_customer_enabled=true and
// users.trust_report_enabled=true (or admins).
type TrustReportUserResponse struct {
	Configured      bool   `json:"configured"`
	PublicEnabled   bool   `json:"public_enabled"`
	CustomerEnabled bool   `json:"customer_enabled"`
	Title           string `json:"title"`
	UpdatedAt       string `json:"updated_at"`
	HTML            string `json:"html,omitempty"`
}

// GetMyTrustReport handles GET /api/v1/user/trust-report.
// Non-admin customers require BOTH the global customer-console switch
// (store.IsTrustReportCustomerEnabled) AND per-user users.trust_report_enabled=true,
// while admins can always preview the report.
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
		if !u.IsAdmin() {
			if store == nil || !store.IsTrustReportCustomerEnabled(ctx) || !u.TrustReportEnabled {
				response.Forbidden(c, "Trust report access is not enabled for this account")
				return
			}
		}

		if store == nil {
			response.Success(c, TrustReportUserResponse{Configured: false, PublicEnabled: false, CustomerEnabled: false})
			return
		}

		publicEnabled := store.IsTrustReportPublicEnabled(ctx)
		customerEnabled := store.IsTrustReportCustomerEnabled(ctx)
		html, meta, configured, err := store.GetTrustReport(ctx)
		if err != nil {
			response.InternalError(c, "Failed to load trust report")
			return
		}
		if !configured || meta == nil {
			response.Success(c, TrustReportUserResponse{
				Configured:      false,
				PublicEnabled:   publicEnabled,
				CustomerEnabled: customerEnabled,
			})
			return
		}

		response.Success(c, TrustReportUserResponse{
			Configured:      true,
			PublicEnabled:   publicEnabled,
			CustomerEnabled: customerEnabled,
			Title:           meta.Title,
			UpdatedAt:       meta.UpdatedAt,
			HTML:            html,
		})
	}
}
