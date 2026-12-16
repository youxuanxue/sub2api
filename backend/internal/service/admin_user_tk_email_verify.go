package service

import (
	"context"
	"errors"
	"log/slog"
	"strings"
	"time"

	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
)

// AdminSendUserEmailVerificationInput configures POST /api/v1/admin/users/:id/email-verification/send.
type AdminSendUserEmailVerificationInput struct {
	Email               string
	RequireVerification bool
	RequestOrigin       string
	Locale              string
	ActorAdminID        int64
}

// AdminSendUserEmailVerificationResult reports the updated user row plus SMTP delivery status.
// When RequireVerification is saved in DB but SMTP fails/is unconfigured, EmailSent is false and
// EmailError carries the exact reason so Admin UI can refresh the row AND alert the operator.
type AdminSendUserEmailVerificationResult struct {
	User       *User
	EmailSent  bool
	EmailError string
}

// AdminUserEmailVerificationService is the optional TokenKey companion interface on AdminService
// (same pattern as UserAffiliateBatchService) so existing AdminService test doubles remain unaffected.
type AdminUserEmailVerificationService interface {
	SendUserEmailVerification(ctx context.Context, userID int64, input AdminSendUserEmailVerificationInput) (*AdminSendUserEmailVerificationResult, error)
	MarkUserEmailVerified(ctx context.Context, userID int64, actorAdminID int64) (*User, error)
}

// SetEmailService wires EmailService onto adminServiceImpl post-construction via wire_tk.go.
func (s *adminServiceImpl) SetEmailService(emailSvc *EmailService) {
	if s == nil {
		return
	}
	s.emailService = emailSvc
}

func sameOptionalTime(a, b *time.Time) bool {
	if a == nil && b == nil {
		return true
	}
	if a == nil || b == nil {
		return false
	}
	return a.Equal(*b)
}

// SendUserEmailVerification optionally updates a user's placeholder email, enables
// email_verification_required, invalidates API key auth cache, and sends the verification email.
func (s *adminServiceImpl) SendUserEmailVerification(
	ctx context.Context,
	userID int64,
	input AdminSendUserEmailVerificationInput,
) (*AdminSendUserEmailVerificationResult, error) {
	if s == nil || s.userRepo == nil {
		return nil, ErrServiceUnavailable
	}
	user, err := s.GetUser(ctx, userID)
	if err != nil {
		return nil, err
	}
	if user.Role == RoleAdmin {
		return nil, infraerrors.BadRequest("ADMIN_EMAIL_VERIFY_FORBIDDEN", "admin accounts do not use customer email verification gate")
	}

	targetRaw := strings.TrimSpace(input.Email)
	if targetRaw == "" {
		targetRaw = user.Email
	}
	normalizedEmail, err := normalizeEmailForIdentityBinding(targetRaw)
	if err != nil {
		return nil, err
	}
	if IsPlaceholderOrInternalUserEmail(normalizedEmail) {
		return nil, ErrPlaceholderEmailReplaceRequired
	}

	currentEmail := strings.ToLower(strings.TrimSpace(user.Email))
	var fields UserUpdateFields
	if normalizedEmail != currentEmail {
		if err := ensureVerificationTargetEmailAvailable(ctx, s.userRepo, user, normalizedEmail); err != nil {
			return nil, err
		}
		user.Email = normalizedEmail
		user.EmailVerifiedAt = nil
		fields.Email = true
		fields.EmailVerifiedAt = true
	}
	if user.EmailVerificationRequired != input.RequireVerification {
		user.EmailVerificationRequired = input.RequireVerification
		fields.EmailVerificationRequired = true
	}

	if !fields.IsEmpty() {
		if err := s.userRepo.Update(ctx, user, fields); err != nil {
			if errors.Is(err, ErrEmailExists) {
				return nil, ErrEmailExists
			}
			return nil, err
		}
		invalidateUserAuthCacheDetached(s.authCacheInvalidator, user.ID)
	}

	var jwtSecret string
	if s.cfg != nil {
		jwtSecret = s.cfg.JWT.Secret
	}
	publicOrigin, brandName := ResolveVerificationPublicOrigin(ctx, s.settingService, s.cfg, input.RequestOrigin)
	sendErr := issueAndSendAccountVerificationEmail(
		ctx,
		s.emailService,
		jwtSecret,
		publicOrigin,
		brandName,
		user.ID,
		normalizedEmail,
		false, // Admin explicit action bypasses customer 60s resend cooldown
		input.Locale,
	)

	result := &AdminSendUserEmailVerificationResult{
		User:      user,
		EmailSent: sendErr == nil,
	}
	if sendErr != nil {
		result.EmailError = sendErr.Error()
		slog.Warn("admin.user_email_verification_send_failed",
			"actor_admin_id", input.ActorAdminID,
			"target_user_id", user.ID,
			"require_verification", user.EmailVerificationRequired,
			"error", sendErr,
		)
	} else {
		slog.Info("admin.user_email_verification_sent",
			"actor_admin_id", input.ActorAdminID,
			"target_user_id", user.ID,
			"require_verification", user.EmailVerificationRequired,
		)
	}
	return result, nil
}

// MarkUserEmailVerified manually marks a user's email as verified (email_verified_at = NOW())
// and immediately invalidates their API key auth cache so API calls unlock within milliseconds.
func (s *adminServiceImpl) MarkUserEmailVerified(ctx context.Context, userID int64, actorAdminID int64) (*User, error) {
	if s == nil || s.userRepo == nil {
		return nil, ErrServiceUnavailable
	}
	user, err := s.GetUser(ctx, userID)
	if err != nil {
		return nil, err
	}
	now := time.Now().UTC()
	user.EmailVerifiedAt = &now
	if err := s.userRepo.Update(ctx, user, UserUpdateFields{EmailVerifiedAt: true}); err != nil {
		return nil, err
	}
	invalidateUserAuthCacheDetached(s.authCacheInvalidator, user.ID)
	slog.Info("admin.user_email_marked_verified",
		"actor_admin_id", actorAdminID,
		"target_user_id", user.ID,
	)
	return user, nil
}
