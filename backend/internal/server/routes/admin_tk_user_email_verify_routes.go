package routes

import (
	"github.com/Wei-Shaw/sub2api/internal/handler"
	"github.com/gin-gonic/gin"
)

// registerTKUserEmailVerificationRoutes registers TokenKey admin user email verification
// controls under /api/v1/admin/users/:id/email-verification/*.
func registerTKUserEmailVerificationRoutes(users *gin.RouterGroup, h *handler.Handlers) {
	if users == nil || h == nil || h.Admin == nil || h.Admin.User == nil {
		return
	}
	users.POST("/:id/email-verification/send", h.Admin.User.SendEmailVerification)
	users.POST("/:id/email-verification/mark-verified", h.Admin.User.MarkEmailVerified)
}
