//go:build unit

package middleware

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

func TestAPIKeyAuth_EmailVerificationGate(t *testing.T) {
	gin.SetMode(gin.TestMode)
	now := time.Date(2026, 12, 16, 6, 0, 0, 0, time.UTC)

	cases := []struct {
		name       string
		user       *service.User
		wantStatus int
		wantCode   string
	}{
		{
			name: "existing B2B user (email_verification_required=false, verified=nil) passes untouched",
			user: &service.User{
				ID:                        101,
				Email:                     "existing-b2b@acme.com",
				Role:                      service.RoleUser,
				Status:                    service.StatusActive,
				Balance:                   50.0,
				EmailVerificationRequired: false,
				EmailVerifiedAt:           nil,
			},
			wantStatus: http.StatusOK,
		},
		{
			name: "locked unverified user (email_verification_required=true, verified=nil) gets 403 EMAIL_VERIFICATION_REQUIRED",
			user: &service.User{
				ID:                        102,
				Email:                     "pending@client.com",
				Role:                      service.RoleUser,
				Status:                    service.StatusActive,
				Balance:                   50.0,
				EmailVerificationRequired: true,
				EmailVerifiedAt:           nil,
			},
			wantStatus: http.StatusForbidden,
			wantCode:   service.UserEmailVerificationRequiredCode,
		},
		{
			name: "verified user (email_verification_required=true, verified=non-nil) passes gateway auth",
			user: &service.User{
				ID:                        103,
				Email:                     "verified@client.com",
				Role:                      service.RoleUser,
				Status:                    service.StatusActive,
				Balance:                   50.0,
				EmailVerificationRequired: true,
				EmailVerifiedAt:           &now,
			},
			wantStatus: http.StatusOK,
		},
		{
			name: "admin user is never blocked even if email_verification_required=true",
			user: &service.User{
				ID:                        1,
				Email:                     "admin@tokenkey.dev",
				Role:                      service.RoleAdmin,
				Status:                    service.StatusActive,
				Balance:                   50.0,
				EmailVerificationRequired: true,
				EmailVerifiedAt:           nil,
			},
			wantStatus: http.StatusOK,
		},
	}

	for _, tc := range cases {
		t.Run("standard_"+tc.name, func(t *testing.T) {
			repo := &stubApiKeyRepo{
				getByKey: func(_ context.Context, key string) (*service.APIKey, error) {
					return &service.APIKey{
						ID:     10,
						UserID: tc.user.ID,
						Key:    key,
						Status: service.StatusActive,
						User:   tc.user,
					}, nil
				},
			}
			cfg := &config.Config{RunMode: config.RunModeStandard}
			svc := service.NewAPIKeyService(repo, nil, nil, nil, nil, nil, cfg)

			r := gin.New()
			r.Use(gin.HandlerFunc(NewAPIKeyAuthMiddleware(svc, nil, nil, cfg)))
			r.POST("/v1/chat/completions", func(c *gin.Context) {
				c.Status(http.StatusOK)
			})

			w := httptest.NewRecorder()
			req := httptest.NewRequest(http.MethodPost, "/v1/chat/completions", nil)
			req.Header.Set("Authorization", "Bearer sk-test-email-verify")
			r.ServeHTTP(w, req)

			require.Equal(t, tc.wantStatus, w.Code)
			if tc.wantCode != "" {
				var body ErrorResponse
				require.NoError(t, json.Unmarshal(w.Body.Bytes(), &body))
				require.Equal(t, tc.wantCode, body.Code)
				require.Contains(t, body.Message, "账户需先完成邮箱验证")
			}
		})

		t.Run("google_"+tc.name, func(t *testing.T) {
			repo := &stubApiKeyRepo{
				getByKey: func(_ context.Context, key string) (*service.APIKey, error) {
					return &service.APIKey{
						ID:     11,
						UserID: tc.user.ID,
						Key:    key,
						Status: service.StatusActive,
						User:   tc.user,
					}, nil
				},
			}
			cfg := &config.Config{RunMode: config.RunModeStandard}
			svc := service.NewAPIKeyService(repo, nil, nil, nil, nil, nil, cfg)

			r := gin.New()
			r.Use(APIKeyAuthWithSubscriptionGoogle(svc, nil, nil, cfg))
			r.POST("/v1beta/models/gemini-2.5-pro:generateContent", func(c *gin.Context) {
				c.Status(http.StatusOK)
			})

			w := httptest.NewRecorder()
			req := httptest.NewRequest(http.MethodPost, "/v1beta/models/gemini-2.5-pro:generateContent", nil)
			req.Header.Set("x-goog-api-key", "sk-test-google-email-verify")
			r.ServeHTTP(w, req)

			require.Equal(t, tc.wantStatus, w.Code)
			if tc.wantStatus == http.StatusForbidden {
				require.Contains(t, w.Body.String(), "账户需先完成邮箱验证")
			}
		})
	}
}

func TestBackendModeAllowsVerifyEmailLink(t *testing.T) {
	require.True(t, backendModeAllowsAuthPath("/api/v1/auth/verify-email-link"))
}
