package routes

import (
	"net/http"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/handler"
	adminhandler "github.com/Wei-Shaw/sub2api/internal/handler/admin"
	servermiddleware "github.com/Wei-Shaw/sub2api/internal/server/middleware"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

func TestAdminUserTierRoutesAreRegistered(t *testing.T) {
	gin.SetMode(gin.TestMode)
	router := gin.New()
	v1 := router.Group("/api/v1")

	RegisterAdminRoutes(
		v1,
		&handler.Handlers{
			Admin: &handler.AdminHandlers{
				User:           adminhandler.NewUserHandler(nil, nil, nil, nil, nil, nil, nil),
				Channel:        &adminhandler.ChannelHandler{},
				TKChannel:      &adminhandler.TKChannelAdminHandler{},
				SupplierSource: &adminhandler.SupplierSourceHandler{},
			},
		},
		servermiddleware.AdminAuthMiddleware(func(c *gin.Context) { c.Next() }),
		servermiddleware.AuditLogMiddleware(func(c *gin.Context) { c.Next() }),
		servermiddleware.StepUpAuthMiddleware(func(c *gin.Context) { c.Next() }),
		nil,
		nil,
	)

	registered := map[string]bool{}
	for _, route := range router.Routes() {
		registered[route.Method+" "+route.Path] = true
	}
	require.True(t, registered[http.MethodGet+" /api/v1/admin/users/tier-counts"])
	require.True(t, registered[http.MethodPost+" /api/v1/admin/users/bulk-status"])
	require.True(t, registered[http.MethodGet+" /api/v1/admin/users/:id"])
}
