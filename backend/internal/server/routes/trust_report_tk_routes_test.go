package routes

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

func TestRegisterTKTrustReportRoutes(t *testing.T) {
	gin.SetMode(gin.TestMode)
	r := gin.New()
	settingSvc := service.NewSettingService(nil, &config.Config{})

	RegisterTKTrustReportPublicRoutes(r, settingSvc)
	admin := r.Group("/api/v1/admin")
	registerTKTrustReportAdminRoutes(admin, settingSvc)

	registered := map[string]bool{}
	for _, route := range r.Routes() {
		registered[route.Method+" "+route.Path] = true
	}

	for _, want := range []string{
		http.MethodGet + " /trust",
		http.MethodGet + " /trust/",
		http.MethodHead + " /trust",
		http.MethodHead + " /trust/",
		http.MethodGet + " /api/v1/admin/trust-report",
		http.MethodPut + " /api/v1/admin/trust-report",
		http.MethodPut + " /api/v1/admin/trust-report/promo",
		http.MethodGet + " /api/v1/admin/trust-report/promo/pdf",
		http.MethodGet + " /api/v1/admin/trust-report/promo/long-image",
		http.MethodGet + " /api/v1/admin/trust-report/promo/table-image",
		http.MethodGet + " /api/v1/admin/trust-report/promo/moments",
	} {
		require.True(t, registered[want], "route %s should be registered", want)
	}

	// Verify GET & HEAD /trust/ serve directly without 301 redirect.
	w := httptest.NewRecorder()
	r.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/trust/", nil))
	require.Equal(t, http.StatusNotFound, w.Code)
	require.Equal(t, "SAMEORIGIN", w.Header().Get("X-Frame-Options"))

	wHead := httptest.NewRecorder()
	r.ServeHTTP(wHead, httptest.NewRequest(http.MethodHead, "/trust", nil))
	require.Equal(t, http.StatusNotFound, wHead.Code)
	require.Equal(t, "SAMEORIGIN", wHead.Header().Get("X-Frame-Options"))
	require.Empty(t, wHead.Body.String())
}

func TestRegisterTKTrustReportRoutes_NilSafe(t *testing.T) {
	gin.SetMode(gin.TestMode)
	r := gin.New()
	admin := r.Group("/api/v1/admin")

	require.NotPanics(t, func() {
		RegisterTKTrustReportPublicRoutes(nil, nil)
		RegisterTKTrustReportPublicRoutes(r, nil)
		registerTKTrustReportAdminRoutes(nil, nil)
		registerTKTrustReportAdminRoutes(admin, nil)
	})
}
