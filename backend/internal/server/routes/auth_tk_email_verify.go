package routes

import (
	"time"

	"github.com/Wei-Shaw/sub2api/internal/handler"
	"github.com/Wei-Shaw/sub2api/internal/middleware"
	"github.com/gin-gonic/gin"
)

// registerTKAuthEmailVerifyRoutes registers the public 1-click signed email verification
// endpoints under /api/v1/auth so customers can verify from mobile/desktop mail clients
// without logging into the console first (works even when backend_mode_enabled=true).
func registerTKAuthEmailVerifyRoutes(auth *gin.RouterGroup, h *handler.Handlers, rateLimiter *middleware.RateLimiter) {
	if auth == nil || h == nil || h.Auth == nil {
		return
	}
	if rateLimiter != nil {
		limit := rateLimiter.LimitWithOptions("auth-verify-email-link", 20, time.Minute, middleware.RateLimitOptions{
			FailureMode: middleware.RateLimitFailOpen,
		})
		auth.GET("/verify-email-link", limit, h.Auth.VerifyEmailLink)
		auth.POST("/verify-email-link", limit, h.Auth.VerifyEmailLink)
		return
	}
	auth.GET("/verify-email-link", h.Auth.VerifyEmailLink)
	auth.POST("/verify-email-link", h.Auth.VerifyEmailLink)
}
