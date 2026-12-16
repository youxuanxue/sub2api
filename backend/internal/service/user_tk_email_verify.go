package service

import "strings"

const (
	// UserEmailVerificationRequiredCode is returned on HTTP 403 when an unverified
	// account with email_verification_required=true calls any API Key gateway endpoint.
	UserEmailVerificationRequiredCode = "EMAIL_VERIFICATION_REQUIRED"

	// UserEmailVerificationRequiredMessage is the bilingual 403 client message.
	// Note: ops_repo_user_visible_failure_tk.go anchors on the Chinese prefix
	// "账户需先完成邮箱验证" to exclude pre-verification test calls from client failure alerts.
	UserEmailVerificationRequiredMessage = "账户需先完成邮箱验证后才能调用 API，请查收验证邮件或登录控制台完成验证。Please verify your account email before using the API."
)

// IsEmailVerified reports whether the user has completed email verification.
func (u *User) IsEmailVerified() bool {
	return u != nil && u.EmailVerifiedAt != nil
}

// NeedsEmailVerificationGate reports whether gateway API calls for this user
// must be blocked until email verification is completed.
// Admins and existing users with EmailVerificationRequired=false are never blocked.
func (u *User) NeedsEmailVerificationGate() bool {
	if u == nil || u.Role == RoleAdmin {
		return false
	}
	return u.EmailVerificationRequired && u.EmailVerifiedAt == nil
}

// IsPlaceholderOrInternalUserEmail reports whether an email address uses a known
// internal/synthetic placeholder domain (e.g. @tk.com, @2fa.vc, @example.*, *.invalid, *.local)
// that cannot receive real external customer verification mail.
func IsPlaceholderOrInternalUserEmail(raw string) bool {
	normalized := strings.ToLower(strings.TrimSpace(raw))
	if normalized == "" {
		return true
	}
	if isReservedEmail(normalized) {
		return true
	}
	at := strings.LastIndex(normalized, "@")
	if at <= 0 || at == len(normalized)-1 {
		return true
	}
	domain := strings.TrimSuffix(normalized[at+1:], ".")
	if domain == "" {
		return true
	}
	if _, ok := modelLaunchBuiltInPlaceholderDomains[domain]; ok {
		return true
	}
	for _, suffix := range []string{".invalid", ".local", ".localhost", ".test", ".example"} {
		if strings.HasSuffix(domain, suffix) {
			return true
		}
	}
	return false
}
