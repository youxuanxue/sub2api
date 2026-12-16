//go:build unit

package handler

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	middleware2 "github.com/Wei-Shaw/sub2api/internal/server/middleware"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

type stubUserTrustReportStore struct {
	publicEnabled   bool
	customerEnabled bool
	html            string
	meta            *service.TrustReportMeta
	configured      bool
}

func (s *stubUserTrustReportStore) IsTrustReportPublicEnabled(_ context.Context) bool {
	return s.publicEnabled
}

func (s *stubUserTrustReportStore) IsTrustReportCustomerEnabled(_ context.Context) bool {
	return s.customerEnabled
}

func (s *stubUserTrustReportStore) GetTrustReportHTML(_ context.Context) (string, error) {
	return s.html, nil
}

func (s *stubUserTrustReportStore) GetTrustReport(_ context.Context) (string, *service.TrustReportMeta, bool, error) {
	return s.html, s.meta, s.configured, nil
}

func (s *stubUserTrustReportStore) SaveTrustReport(_ context.Context, _, _ string) (*service.TrustReportMeta, error) {
	return s.meta, nil
}

func TestUserHandler_GetMyTrustReport_GlobalAndPerUserGate(t *testing.T) {
	gin.SetMode(gin.TestMode)

	repo := &userHandlerRepoStub{}
	userSvc := service.NewUserService(repo, nil, nil, nil)
	uh := NewUserHandler(userSvc, nil, nil, nil, nil, nil)

	store := &stubUserTrustReportStore{
		publicEnabled:   false,
		customerEnabled: false,
		configured:      true,
		html:            "<!doctype html><html><body>Verified Report</body></html>",
		meta: &service.TrustReportMeta{
			Title:     "5D Report",
			UpdatedAt: "2026-12-12T06:00:00Z",
			Bytes:     58,
			SHA256:    "abc123",
		},
	}

	callForUser := func(u *service.User, authenticated bool) *httptest.ResponseRecorder {
		repo.user = u
		r := gin.New()
		r.GET("/api/v1/user/trust-report", func(c *gin.Context) {
			if authenticated && u != nil {
				c.Set(string(middleware2.ContextKeyUser), middleware2.AuthSubject{UserID: u.ID})
			}
			uh.GetMyTrustReport(store)(c)
		})
		req := httptest.NewRequest(http.MethodGet, "/api/v1/user/trust-report", nil)
		rec := httptest.NewRecorder()
		r.ServeHTTP(rec, req)
		return rec
	}

	// 1) Unauthenticated -> 401
	recUnauth := callForUser(nil, false)
	require.Equal(t, http.StatusUnauthorized, recUnauth.Code)

	// 2) Global customer switch OFF -> 403 even for terminal customer with TrustReportEnabled=true
	store.customerEnabled = false
	store.publicEnabled = true
	recGlobalOff := callForUser(&service.User{
		ID:                 20,
		Email:              "enduser@example.com",
		Role:               service.RoleUser,
		Status:             service.StatusActive,
		TrustReportEnabled: true,
	}, true)
	require.Equal(t, http.StatusForbidden, recGlobalOff.Code)

	// 3) Global customer switch ON, but Relay reseller (TrustReportEnabled=false) -> 403
	store.customerEnabled = true
	store.publicEnabled = true
	recRelay := callForUser(&service.User{
		ID:                 10,
		Email:              "relay@example.com",
		Role:               service.RoleUser,
		Status:             service.StatusActive,
		TrustReportEnabled: false,
	}, true)
	require.Equal(t, http.StatusForbidden, recRelay.Code)

	// 4) Global customer switch ON + terminal customer (TrustReportEnabled=true) -> 200 even when public link is OFF
	store.customerEnabled = true
	store.publicEnabled = false
	recEnd := callForUser(&service.User{
		ID:                 20,
		Email:              "enduser@example.com",
		Role:               service.RoleUser,
		Status:             service.StatusActive,
		TrustReportEnabled: true,
	}, true)
	require.Equal(t, http.StatusOK, recEnd.Code)
	var env struct {
		Code int                     `json:"code"`
		Data TrustReportUserResponse `json:"data"`
	}
	require.NoError(t, json.Unmarshal(recEnd.Body.Bytes(), &env))
	require.True(t, env.Data.Configured)
	require.False(t, env.Data.PublicEnabled)
	require.True(t, env.Data.CustomerEnabled)
	require.Equal(t, "5D Report", env.Data.Title)
	require.Contains(t, env.Data.HTML, "Verified Report")

	// 5) Admin -> 200 regardless of global customer switch or per-user TrustReportEnabled
	store.customerEnabled = false
	recAdmin := callForUser(&service.User{
		ID:                 30,
		Email:              "admin@example.com",
		Role:               service.RoleAdmin,
		Status:             service.StatusActive,
		TrustReportEnabled: false,
	}, true)
	require.Equal(t, http.StatusOK, recAdmin.Code)
}
