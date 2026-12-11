package routes

import (
	"github.com/Wei-Shaw/sub2api/internal/handler"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
)

// RegisterTKTrustReportPublicRoutes registers the unauthenticated public trust & eval
// report HTML page at GET/HEAD /trust and GET/HEAD /trust/. Kept in a companion file so
// router.go stays close to upstream shape.
func RegisterTKTrustReportPublicRoutes(r *gin.Engine, settingService *service.SettingService) {
	if r == nil {
		return
	}
	var store handler.TrustReportStore
	if settingService != nil {
		store = settingService
	}
	h := handler.NewTrustReportHandler(store)
	r.GET("/trust", h.ServePublic)
	r.GET("/trust/", h.ServePublic)
	r.HEAD("/trust", h.ServePublic)
	r.HEAD("/trust/", h.ServePublic)
}
