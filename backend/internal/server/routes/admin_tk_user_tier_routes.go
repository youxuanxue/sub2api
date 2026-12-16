package routes

import (
	"github.com/Wei-Shaw/sub2api/internal/handler"
	"github.com/gin-gonic/gin"
)

// registerTKUserTierRoutes registers TokenKey admin user tier counts and 1-click bulk
// status update endpoints under /api/v1/admin/users/*.
func registerTKUserTierRoutes(users *gin.RouterGroup, h *handler.Handlers) {
	if users == nil || h == nil || h.Admin == nil || h.Admin.User == nil {
		return
	}
	users.GET("/tier-counts", h.Admin.User.GetTierCounts)
	users.POST("/bulk-status", h.Admin.User.BulkUpdateStatus)
}
