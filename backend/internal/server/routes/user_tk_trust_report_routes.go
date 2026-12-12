package routes

import (
	"github.com/Wei-Shaw/sub2api/internal/handler"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
)

// registerTKUserTrustReportRoutes registers GET /api/v1/user/trust-report for
// authenticated customers who have users.trust_report_enabled=true (or admins).
func registerTKUserTrustReportRoutes(user *gin.RouterGroup, h *handler.Handlers, settingService *service.SettingService) {
	if user == nil || h == nil || h.User == nil {
		return
	}
	var store handler.TrustReportStore
	if settingService != nil {
		store = settingService
	}
	user.GET("/trust-report", h.User.GetMyTrustReport(store))
}
