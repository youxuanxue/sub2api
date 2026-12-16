//go:build unit

package routes

import (
	"net/http"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

func TestRegisterTKModelLaunchEmailAdminRoutes(t *testing.T) {
	gin.SetMode(gin.TestMode)
	r := gin.New()
	admin := r.Group("/api/v1/admin")
	settingSvc := service.NewSettingService(nil, &config.Config{})

	require.NotPanics(t, func() {
		registerTKModelLaunchEmailAdminRoutes(nil, nil, nil)
		registerTKModelLaunchEmailAdminRoutes(admin, nil, settingSvc)
	})

	registered := map[string]bool{}
	for _, rt := range r.Routes() {
		registered[rt.Method+" "+rt.Path] = true
	}

	for _, want := range []string{
		http.MethodGet + " /api/v1/admin/model-launch-emails/state",
		http.MethodPost + " /api/v1/admin/model-launch-emails/drafts",
		http.MethodDelete + " /api/v1/admin/model-launch-emails/drafts/:id",
		http.MethodPost + " /api/v1/admin/model-launch-emails/preview",
		http.MethodPost + " /api/v1/admin/model-launch-emails/recipients-preview",
		http.MethodPost + " /api/v1/admin/model-launch-emails/send-test",
		http.MethodPost + " /api/v1/admin/model-launch-emails/send",
	} {
		require.True(t, registered[want], "expected route %s to be registered", want)
	}
}
