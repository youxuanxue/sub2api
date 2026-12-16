package admin

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

type emailVerifyAdminServiceStub struct {
	stubAdminService
	lastCreateInput *service.CreateUserInput
	lastSendInput   service.AdminSendUserEmailVerificationInput
	sendEmailSent   bool
	sendEmailError  string
	markedUserID    int64
}

func (s *emailVerifyAdminServiceStub) CreateUser(_ context.Context, input *service.CreateUserInput) (*service.User, error) {
	s.lastCreateInput = input
	return &service.User{
		ID:                        88,
		Email:                     input.Email,
		Role:                      service.RoleUser,
		Status:                    service.StatusActive,
		EmailVerificationRequired: input.EmailVerificationRequired,
	}, nil
}

func (s *emailVerifyAdminServiceStub) SendUserEmailVerification(
	_ context.Context,
	userID int64,
	input service.AdminSendUserEmailVerificationInput,
) (*service.AdminSendUserEmailVerificationResult, error) {
	s.lastSendInput = input
	email := input.Email
	if email == "" {
		email = "client@acme.com"
	}
	return &service.AdminSendUserEmailVerificationResult{
		User: &service.User{
			ID:                        userID,
			Email:                     email,
			Role:                      service.RoleUser,
			Status:                    service.StatusActive,
			EmailVerificationRequired: input.RequireVerification,
		},
		EmailSent:  s.sendEmailSent,
		EmailError: s.sendEmailError,
	}, nil
}

func (s *emailVerifyAdminServiceStub) MarkUserEmailVerified(_ context.Context, userID int64, _ int64) (*service.User, error) {
	s.markedUserID = userID
	now := time.Date(2026, 12, 16, 7, 0, 0, 0, time.UTC)
	return &service.User{
		ID:                        userID,
		Email:                     "client@acme.com",
		Role:                      service.RoleUser,
		Status:                    service.StatusActive,
		EmailVerificationRequired: true,
		EmailVerifiedAt:           &now,
	}, nil
}

func TestAdminUserHandler_EmailVerificationFlows(t *testing.T) {
	gin.SetMode(gin.TestMode)

	stub := &emailVerifyAdminServiceStub{
		sendEmailSent: true,
	}
	h := NewUserHandler(stub, nil, nil, nil, nil, nil, nil)
	r := gin.New()
	r.POST("/api/v1/admin/users", h.Create)
	r.POST("/api/v1/admin/users/:id/email-verification/send", h.SendEmailVerification)
	r.POST("/api/v1/admin/users/:id/email-verification/mark-verified", h.MarkEmailVerified)

	// 1) Create user with email_verification_required + send_verification_email
	createBody := `{"email":"buyer@acme.com","password":"Password123!","email_verification_required":true,"send_verification_email":true}`
	reqCreate := httptest.NewRequest(http.MethodPost, "/api/v1/admin/users", bytes.NewBufferString(createBody))
	reqCreate.Header.Set("Content-Type", "application/json")
	recCreate := httptest.NewRecorder()
	r.ServeHTTP(recCreate, reqCreate)
	require.Equal(t, http.StatusOK, recCreate.Code)
	require.NotNil(t, stub.lastCreateInput)
	require.True(t, stub.lastCreateInput.EmailVerificationRequired)

	var createResp struct {
		Data struct {
			EmailVerificationRequired bool  `json:"email_verification_required"`
			EmailVerified             bool  `json:"email_verified"`
			VerificationEmailSent     *bool `json:"verification_email_sent"`
		} `json:"data"`
	}
	require.NoError(t, json.Unmarshal(recCreate.Body.Bytes(), &createResp))
	require.True(t, createResp.Data.EmailVerificationRequired)
	require.False(t, createResp.Data.EmailVerified)
	require.NotNil(t, createResp.Data.VerificationEmailSent)
	require.True(t, *createResp.Data.VerificationEmailSent)

	// 2) SendEmailVerification with SMTP error still returns 200 with email_sent=false & email_error
	stub.sendEmailSent = false
	stub.sendEmailError = "email service not configured"
	reqSend := httptest.NewRequest(
		http.MethodPost,
		"/api/v1/admin/users/88/email-verification/send",
		bytes.NewBufferString(`{"email":"real@acme.com","require_verification":true}`),
	)
	reqSend.Header.Set("Content-Type", "application/json")
	recSend := httptest.NewRecorder()
	r.ServeHTTP(recSend, reqSend)
	require.Equal(t, http.StatusOK, recSend.Code)
	var sendResp struct {
		Data struct {
			EmailSent  bool   `json:"email_sent"`
			EmailError string `json:"email_error"`
			User       struct {
				Email                     string `json:"email"`
				EmailVerificationRequired bool   `json:"email_verification_required"`
			} `json:"user"`
		} `json:"data"`
	}
	require.NoError(t, json.Unmarshal(recSend.Body.Bytes(), &sendResp))
	require.False(t, sendResp.Data.EmailSent)
	require.Equal(t, "email service not configured", sendResp.Data.EmailError)
	require.Equal(t, "real@acme.com", sendResp.Data.User.Email)
	require.True(t, sendResp.Data.User.EmailVerificationRequired)

	// 3) MarkEmailVerified
	reqMark := httptest.NewRequest(http.MethodPost, "/api/v1/admin/users/88/email-verification/mark-verified", nil)
	recMark := httptest.NewRecorder()
	r.ServeHTTP(recMark, reqMark)
	require.Equal(t, http.StatusOK, recMark.Code)
	require.Equal(t, int64(88), stub.markedUserID)
	var markResp struct {
		Data struct {
			EmailVerified bool `json:"email_verified"`
		} `json:"data"`
	}
	require.NoError(t, json.Unmarshal(recMark.Body.Bytes(), &markResp))
	require.True(t, markResp.Data.EmailVerified)
}
