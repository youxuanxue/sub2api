//go:build unit

package handler

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/handler/dto"
	middleware2 "github.com/Wei-Shaw/sub2api/internal/server/middleware"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

func TestSubAccountHandler_AuthAndValidation(t *testing.T) {
	gin.SetMode(gin.TestMode)

	r := gin.New()
	h := NewSubAccountHandler(nil)
	r.GET("/api/v1/sub-accounts", h.List)
	r.POST("/api/v1/sub-accounts", func(c *gin.Context) {
		c.Set(string(middleware2.ContextKeyUser), middleware2.AuthSubject{UserID: 10})
		c.Next()
	}, h.Create)
	r.GET("/api/v1/sub-accounts/:id", func(c *gin.Context) {
		c.Set(string(middleware2.ContextKeyUser), middleware2.AuthSubject{UserID: 10})
		c.Next()
	}, h.Get)
	r.POST("/api/v1/sub-accounts/:id/transfer", func(c *gin.Context) {
		c.Set(string(middleware2.ContextKeyUser), middleware2.AuthSubject{UserID: 10})
		c.Next()
	}, h.Transfer)

	// Unauthenticated -> 401.
	w := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/api/v1/sub-accounts", nil)
	r.ServeHTTP(w, req)
	require.Equal(t, http.StatusUnauthorized, w.Code)

	// Authenticated but nil service -> 403 SUB_ACCOUNT_MANAGEMENT_DISABLED.
	w = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodGet, "/api/v1/sub-accounts/123", nil)
	r.ServeHTTP(w, req)
	require.Equal(t, http.StatusForbidden, w.Code)
	var body struct {
		Code int    `json:"code"`
		Msg  string `json:"message"`
	}
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &body))
	require.Contains(t, w.Body.String(), service.ErrSubAccountManagementDisabled.Message)

	// Invalid ID or payload when service is present.
	svc := service.NewSubAccountService(nil, nil, nil, nil, nil, nil)
	r2 := gin.New()
	h2 := NewSubAccountHandler(svc)
	r2.Use(func(c *gin.Context) {
		c.Set(string(middleware2.ContextKeyUser), middleware2.AuthSubject{UserID: 10})
		c.Next()
	})
	r2.GET("/api/v1/sub-accounts/:id", h2.Get)
	r2.POST("/api/v1/sub-accounts/:id/transfer", h2.Transfer)

	w = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodGet, "/api/v1/sub-accounts/not-an-id", nil)
	r2.ServeHTTP(w, req)
	require.Equal(t, http.StatusBadRequest, w.Code)

	w = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodPost, "/api/v1/sub-accounts/101/transfer", bytes.NewBufferString(`{"amount":0}`))
	req.Header.Set("Content-Type", "application/json")
	r2.ServeHTTP(w, req)
	require.Equal(t, http.StatusBadRequest, w.Code)
}

func TestSubAccountUserDTO_ExposesFlagsAndParentID(t *testing.T) {
	parentID := int64(10)
	master := dto.UserFromService(&service.User{
		ID:                          parentID,
		Email:                       "master@corp.test",
		SubAccountManagementEnabled: true,
	})
	require.NotNil(t, master)
	require.Nil(t, master.ParentUserID)
	require.True(t, master.SubAccountManagementEnabled)

	child := dto.UserFromService(&service.User{
		ID:                          101,
		Email:                       "child@corp.test",
		ParentUserID:                &parentID,
		SubAccountManagementEnabled: false,
	})
	require.NotNil(t, child)
	require.NotNil(t, child.ParentUserID)
	require.Equal(t, parentID, *child.ParentUserID)
	require.False(t, child.SubAccountManagementEnabled)

	raw, err := json.Marshal(child)
	require.NoError(t, err)
	require.Contains(t, string(raw), `"parent_user_id":10`)
	require.Contains(t, string(raw), `"sub_account_management_enabled":false`)
}
