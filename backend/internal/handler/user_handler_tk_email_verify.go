package handler

import (
	"github.com/Wei-Shaw/sub2api/internal/pkg/response"
	middleware2 "github.com/Wei-Shaw/sub2api/internal/server/middleware"
	"github.com/gin-gonic/gin"
)

// SendUserEmailVerificationCodeRequest represents POST /api/v1/user/email-verification/send-code.
type SendUserEmailVerificationCodeRequest struct {
	Email string `json:"email"`
}

// ConfirmUserEmailVerificationRequest represents POST /api/v1/user/email-verification/confirm.
type ConfirmUserEmailVerificationRequest struct {
	Code  string `json:"code" binding:"required"`
	Email string `json:"email"`
}

// SendUserEmailVerificationCode sends a 6-digit OTP + 1-click verification link to the current user.
// POST /api/v1/user/email-verification/send-code
func (h *UserHandler) SendUserEmailVerificationCode(c *gin.Context) {
	subject, ok := middleware2.GetAuthSubjectFromContext(c)
	if !ok {
		response.Unauthorized(c, "User not authenticated")
		return
	}
	if h == nil || h.authService == nil {
		response.InternalError(c, "Auth service not configured")
		return
	}

	var req SendUserEmailVerificationCodeRequest
	_ = c.ShouldBindJSON(&req)

	res, err := h.authService.SendUserAccountEmailVerification(
		c.Request.Context(),
		subject.UserID,
		req.Email,
		extractRequestOrigin(c),
		c.GetHeader("Accept-Language"),
	)
	if err != nil {
		response.ErrorFrom(c, err)
		return
	}

	response.Success(c, gin.H{
		"message":   "Verification email sent successfully",
		"email":     res.Email,
		"countdown": res.Countdown,
	})
}

// ConfirmUserEmailVerification verifies the 6-digit console code and unlocks API gateway access.
// POST /api/v1/user/email-verification/confirm
func (h *UserHandler) ConfirmUserEmailVerification(c *gin.Context) {
	subject, ok := middleware2.GetAuthSubjectFromContext(c)
	if !ok {
		response.Unauthorized(c, "User not authenticated")
		return
	}
	if h == nil || h.authService == nil {
		response.InternalError(c, "Auth service not configured")
		return
	}

	var req ConfirmUserEmailVerificationRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		response.InvalidRequest(c)
		return
	}

	updatedUser, err := h.authService.ConfirmUserAccountEmailVerificationCode(
		c.Request.Context(),
		subject.UserID,
		req.Email,
		req.Code,
	)
	if err != nil {
		response.ErrorFrom(c, err)
		return
	}

	profileResp, err := h.buildUserProfileResponse(c.Request.Context(), subject.UserID, updatedUser)
	if err != nil {
		response.ErrorFrom(c, err)
		return
	}
	response.Success(c, profileResp)
}
