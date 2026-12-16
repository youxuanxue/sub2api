package routes

import (
	"github.com/Wei-Shaw/sub2api/internal/handler"
	adminhandler "github.com/Wei-Shaw/sub2api/internal/handler/admin"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
)

// registerTKModelLaunchEmailAdminRoutes wires the Admin Model Launch Email Studio
// endpoints under /api/v1/admin/model-launch-emails without altering Wire DI graphs.
func registerTKModelLaunchEmailAdminRoutes(
	admin *gin.RouterGroup,
	h *handler.Handlers,
	settingService *service.SettingService,
) {
	if admin == nil {
		return
	}
	var (
		settingH      *adminhandler.SettingHandler
		userH         *adminhandler.UserHandler
		announcementH *adminhandler.AnnouncementHandler
	)
	if h != nil && h.Admin != nil {
		settingH = h.Admin.Setting
		userH = h.Admin.User
		announcementH = h.Admin.Announcement
	}
	studio := adminhandler.NewModelLaunchEmailHandlerFromAdminHandlers(settingH, userH, announcementH, settingService)
	group := admin.Group("/model-launch-emails")
	{
		group.GET("/state", studio.GetState)
		group.POST("/drafts", studio.SaveDraft)
		group.DELETE("/drafts/:id", studio.DeleteDraft)
		group.POST("/preview", studio.Preview)
		group.POST("/recipients-preview", studio.PreviewRecipients)
		group.POST("/send-test", studio.SendTest)
		group.POST("/send", studio.SendBroadcast)
	}
}
