package admin

import (
	"strconv"
	"strings"

	"github.com/Wei-Shaw/sub2api/internal/handler/dto"
	"github.com/Wei-Shaw/sub2api/internal/pkg/response"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
)

// AdminSendEmailVerificationRequest represents POST /api/v1/admin/users/:id/email-verification/send.
type AdminSendEmailVerificationRequest struct {
	Email               string `json:"email"`
	RequireVerification *bool  `json:"require_verification"`
}

// AdminSendEmailVerificationResponse returns the updated AdminUser plus SMTP delivery outcome.
type AdminSendEmailVerificationResponse struct {
	User       *dto.AdminUser `json:"user"`
	EmailSent  bool           `json:"email_sent"`
	EmailError string         `json:"email_error,omitempty"`
}

func extractAdminRequestOrigin(c *gin.Context) string {
	if c == nil || c.Request == nil {
		return ""
	}
	if origin := strings.TrimSpace(c.GetHeader("Origin")); origin != "" {
		return origin
	}
	host := strings.TrimSpace(c.Request.Host)
	if host == "" {
		return ""
	}
	scheme := "https"
	if proto := strings.ToLower(strings.TrimSpace(c.GetHeader("X-Forwarded-Proto"))); proto == "http" || proto == "https" {
		scheme = proto
	} else if c.Request.TLS == nil && (strings.HasPrefix(host, "localhost") || strings.HasPrefix(host, "127.0.0.1")) {
		scheme = "http"
	}
	return scheme + "://" + host
}

func (h *UserHandler) maybeSendPostCreateVerificationEmail(c *gin.Context, user *service.User, out *dto.AdminUser) {
	if h == nil || user == nil || out == nil || user.Role == service.RoleAdmin {
		return
	}
	verifySvc, ok := h.adminService.(service.AdminUserEmailVerificationService)
	if !ok {
		sent := false
		out.VerificationEmailSent = &sent
		out.VerificationEmailError = "email verification service is not configured"
		return
	}
	res, err := verifySvc.SendUserEmailVerification(c.Request.Context(), user.ID, service.AdminSendUserEmailVerificationInput{
		Email:               user.Email,
		RequireVerification: user.EmailVerificationRequired,
		RequestOrigin:       extractAdminRequestOrigin(c),
		Locale:              c.GetHeader("Accept-Language"),
		ActorAdminID:        getAdminIDFromContext(c),
	})
	if err != nil {
		sent := false
		out.VerificationEmailSent = &sent
		out.VerificationEmailError = err.Error()
		return
	}
	sent := res.EmailSent
	out.VerificationEmailSent = &sent
	out.VerificationEmailError = res.EmailError
}

// SendEmailVerification sends a verification email to a user and optionally locks API gateway usage until verified.
// POST /api/v1/admin/users/:id/email-verification/send
func (h *UserHandler) SendEmailVerification(c *gin.Context) {
	userID, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil || userID <= 0 {
		response.BadRequest(c, "Invalid user ID")
		return
	}
	verifySvc, ok := h.adminService.(service.AdminUserEmailVerificationService)
	if !ok {
		response.InternalError(c, "Email verification service is not available")
		return
	}

	var req AdminSendEmailVerificationRequest
	_ = c.ShouldBindJSON(&req)

	requireVerify := true
	if req.RequireVerification != nil {
		requireVerify = *req.RequireVerification
	}

	res, err := verifySvc.SendUserEmailVerification(c.Request.Context(), userID, service.AdminSendUserEmailVerificationInput{
		Email:               req.Email,
		RequireVerification: requireVerify,
		RequestOrigin:       extractAdminRequestOrigin(c),
		Locale:              c.GetHeader("Accept-Language"),
		ActorAdminID:        getAdminIDFromContext(c),
	})
	if err != nil {
		response.ErrorFrom(c, err)
		return
	}

	dtoUser := dto.UserFromServiceAdmin(res.User)
	if dtoUser != nil {
		sent := res.EmailSent
		dtoUser.VerificationEmailSent = &sent
		dtoUser.VerificationEmailError = res.EmailError
	}
	response.Success(c, AdminSendEmailVerificationResponse{
		User:       dtoUser,
		EmailSent:  res.EmailSent,
		EmailError: res.EmailError,
	})
}

// MarkEmailVerified manually marks a user's email as verified (direct admin override).
// POST /api/v1/admin/users/:id/email-verification/mark-verified
func (h *UserHandler) MarkEmailVerified(c *gin.Context) {
	userID, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil || userID <= 0 {
		response.BadRequest(c, "Invalid user ID")
		return
	}
	verifySvc, ok := h.adminService.(service.AdminUserEmailVerificationService)
	if !ok {
		response.InternalError(c, "Email verification service is not available")
		return
	}

	user, err := verifySvc.MarkUserEmailVerified(c.Request.Context(), userID, getAdminIDFromContext(c))
	if err != nil {
		response.ErrorFrom(c, err)
		return
	}
	response.Success(c, dto.UserFromServiceAdmin(user))
}
