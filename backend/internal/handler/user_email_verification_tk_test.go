//go:build unit

package handler

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/config"
	middleware2 "github.com/Wei-Shaw/sub2api/internal/server/middleware"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

type handlerEmailVerifyRepoStub struct {
	service.UserRepository
	user *service.User
}

func (r *handlerEmailVerifyRepoStub) GetByID(_ context.Context, id int64) (*service.User, error) {
	if r.user != nil && r.user.ID == id {
		cp := *r.user
		return &cp, nil
	}
	return nil, service.ErrUserNotFound
}

func (r *handlerEmailVerifyRepoStub) GetByEmail(_ context.Context, email string) (*service.User, error) {
	if r.user != nil && r.user.Email == email {
		cp := *r.user
		return &cp, nil
	}
	return nil, service.ErrUserNotFound
}

func (r *handlerEmailVerifyRepoStub) ExistsByEmailAlias(context.Context, string) (bool, error) {
	return false, nil
}

func (r *handlerEmailVerifyRepoStub) Update(_ context.Context, u *service.User, fields service.UserUpdateFields) error {
	if r.user == nil || r.user.ID != u.ID {
		return service.ErrUserNotFound
	}
	if fields.Email {
		r.user.Email = u.Email
	}
	if fields.EmailVerifiedAt {
		r.user.EmailVerifiedAt = u.EmailVerifiedAt
	}
	if fields.EmailVerificationRequired {
		r.user.EmailVerificationRequired = u.EmailVerificationRequired
	}
	return nil
}

func TestAuthHandler_VerifyEmailLink_HTMLAndJSON(t *testing.T) {
	gin.SetMode(gin.TestMode)

	cfg := &config.Config{}
	cfg.JWT.Secret = "0123456789abcdef0123456789abcdef"

	repo := &handlerEmailVerifyRepoStub{
		user: &service.User{
			ID:                        55,
			Email:                     "customer@acme.com",
			Role:                      service.RoleUser,
			Status:                    service.StatusActive,
			EmailVerificationRequired: true,
		},
	}
	authSvc := service.NewAuthService(nil, repo, nil, nil, cfg, nil, nil, nil, nil, nil, nil, nil, nil)
	userSvc := service.NewUserService(repo, nil, nil, nil)
	ah := NewAuthHandler(cfg, authSvc, userSvc, nil, nil, nil, nil, nil)

	r := gin.New()
	r.GET("/api/v1/auth/verify-email-link", ah.VerifyEmailLink)
	r.POST("/api/v1/auth/verify-email-link", ah.VerifyEmailLink)

	tok, err := service.SignUserEmailVerifyToken(cfg.JWT.Secret, 55, "customer@acme.com", time.Now().UTC().Add(24*time.Hour))
	require.NoError(t, err)

	// 1) Browser click GET -> HTML confirmation page
	reqHTML := httptest.NewRequest(http.MethodGet, "/api/v1/auth/verify-email-link?token="+tok, nil)
	reqHTML.Header.Set("Accept", "text/html")
	recHTML := httptest.NewRecorder()
	r.ServeHTTP(recHTML, reqHTML)
	require.Equal(t, http.StatusOK, recHTML.Code)
	require.Contains(t, recHTML.Header().Get("Content-Type"), "text/html")
	require.Contains(t, recHTML.Body.String(), "邮箱验证成功，您的账户与 API 调用权限已激活")
	require.NotNil(t, repo.user.EmailVerifiedAt)

	// 2) JSON Accept GET -> JSON payload
	reqJSON := httptest.NewRequest(http.MethodGet, "/api/v1/auth/verify-email-link?token="+tok, nil)
	reqJSON.Header.Set("Accept", "application/json")
	recJSON := httptest.NewRecorder()
	r.ServeHTTP(recJSON, reqJSON)
	require.Equal(t, http.StatusOK, recJSON.Code)
	var parsed struct {
		Data struct {
			Verified bool   `json:"verified"`
			Email    string `json:"email"`
		} `json:"data"`
	}
	require.NoError(t, json.Unmarshal(recJSON.Body.Bytes(), &parsed))
	require.True(t, parsed.Data.Verified)
	require.Equal(t, "customer@acme.com", parsed.Data.Email)
}

func TestUserHandler_ConfirmUserEmailVerification_RequiresAuth(t *testing.T) {
	gin.SetMode(gin.TestMode)
	uh := NewUserHandler(nil, nil, nil, nil, nil, nil)

	r := gin.New()
	r.POST("/api/v1/user/email-verification/confirm", func(c *gin.Context) {
		uh.ConfirmUserEmailVerification(c)
	})
	req := httptest.NewRequest(http.MethodPost, "/api/v1/user/email-verification/confirm", bytes.NewBufferString(`{"code":"123456"}`))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, req)
	require.Equal(t, http.StatusUnauthorized, rec.Code)

	// Authenticated without authService returns 500 cleanly
	rAuth := gin.New()
	rAuth.POST("/api/v1/user/email-verification/confirm", func(c *gin.Context) {
		c.Set(string(middleware2.ContextKeyUser), middleware2.AuthSubject{UserID: 55})
		uh.ConfirmUserEmailVerification(c)
	})
	req2 := httptest.NewRequest(http.MethodPost, "/api/v1/user/email-verification/confirm", bytes.NewBufferString(`{"code":"123456"}`))
	req2.Header.Set("Content-Type", "application/json")
	rec2 := httptest.NewRecorder()
	rAuth.ServeHTTP(rec2, req2)
	require.Equal(t, http.StatusInternalServerError, rec2.Code)
}
