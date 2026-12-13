package handler

import (
	"github.com/Wei-Shaw/sub2api/internal/pkg/response"
	"github.com/gin-gonic/gin"
)

// ensureUserAffiliateConsoleAccess enforces the per-user users.affiliate_enabled
// gate on customer console affiliate endpoints (/api/v1/user/aff and
// /api/v1/user/aff/transfer). Admins always retain access; when userService is
// nil (legacy unit test wiring), the check falls through without failing.
func (h *UserHandler) ensureUserAffiliateConsoleAccess(c *gin.Context, userID int64) bool {
	if h == nil || h.userService == nil {
		return true
	}
	u, err := h.userService.GetByID(c.Request.Context(), userID)
	if err != nil {
		response.ErrorFrom(c, err)
		return false
	}
	if !u.IsAdmin() && !u.AffiliateEnabled {
		response.Forbidden(c, "Affiliate access is not enabled for this account")
		return false
	}
	return true
}
