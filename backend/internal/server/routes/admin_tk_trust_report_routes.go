package routes

import (
	"github.com/Wei-Shaw/sub2api/internal/handler"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
)

// registerTKTrustReportAdminRoutes wires the admin trust report status & publish
// endpoints under /api/v1/admin (GET/PUT /api/v1/admin/trust-report).
func registerTKTrustReportAdminRoutes(admin *gin.RouterGroup, settingService *service.SettingService) {
	if admin == nil || settingService == nil {
		return
	}
	h := handler.NewTrustReportHandler(settingService)
	admin.GET("/trust-report", h.AdminGet)
	admin.PUT("/trust-report", h.AdminPut)
	admin.PUT("/trust-report/promo", h.AdminPutPromo)
	admin.GET("/trust-report/promo/pdf", h.AdminDownloadPromoPDF)
	admin.GET("/trust-report/promo/long-image", h.AdminDownloadPromoLongImage)
	admin.GET("/trust-report/promo/table-image", h.AdminDownloadPromoTableImage)
	admin.GET("/trust-report/promo/moments", h.AdminGetPromoMoments)
}
