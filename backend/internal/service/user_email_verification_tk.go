package service

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"net/url"
	"strings"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/config"
	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
)

const (
	userEmailVerifyTokenPurpose = "user_email_verify"
	userEmailVerifyLinkTTL      = 72 * time.Hour
	maxEmailVerifyLinkTokenLen  = 2048
)

var (
	ErrEmailVerifyTokenInvalid = infraerrors.BadRequest(
		"INVALID_EMAIL_VERIFY_TOKEN",
		"验证链接无效或邮箱已变更，请重新获取验证邮件。Invalid email verification link.",
	)
	ErrEmailVerifyTokenExpired = infraerrors.BadRequest(
		"EXPIRED_EMAIL_VERIFY_TOKEN",
		"验证链接已过期（有效期 72 小时），请登录控制台或联系管理员重新发送验证邮件。Email verification link has expired.",
	)
	ErrPlaceholderEmailReplaceRequired = infraerrors.BadRequest(
		"PLACEHOLDER_EMAIL_REPLACE_REQUIRED",
		"当前账户使用的是内部占位邮箱，请先输入真实邮箱地址后再发送验证邮件。Please enter a real email address before sending verification mail.",
	)
	ErrEmailAlreadyVerifiedChangeDenied = infraerrors.BadRequest(
		"EMAIL_ALREADY_VERIFIED",
		"当前邮箱已完成验证；如需更换主邮箱，请前往个人资料页通过密码确认换绑。Email is already verified.",
	)
)

// UserEmailVerifyClaims holds the signed payload for 1-click email verification links.
type UserEmailVerifyClaims struct {
	Purpose   string `json:"p"`
	UserID    int64  `json:"uid"`
	Email     string `json:"em"`
	ExpiresAt int64  `json:"exp"`
}

// UserAccountEmailVerificationSendResult is returned when sending a console verification code + link.
type UserAccountEmailVerificationSendResult struct {
	Email     string `json:"email"`
	Countdown int    `json:"countdown"`
}

// SetAuthCacheInvalidator wires APIKeyService post-construction so user email verification
// updates invalidate L1/L2 API Key auth cache immediately without constructor cycles.
func (s *AuthService) SetAuthCacheInvalidator(inv APIKeyAuthCacheInvalidator) {
	if s == nil {
		return
	}
	s.authCacheInvalidator = inv
}

func invalidateUserAuthCacheDetached(inv APIKeyAuthCacheInvalidator, userID int64) {
	if inv == nil || userID <= 0 {
		return
	}
	detachCtx, cancel := context.WithTimeout(context.WithoutCancel(context.Background()), 5*time.Second)
	defer cancel()
	inv.InvalidateAuthCacheByUserID(detachCtx, userID)
}

func deriveUserEmailVerifyHMACKey(jwtSecret string) ([32]byte, error) {
	secret := strings.TrimSpace(jwtSecret)
	if secret == "" {
		return [32]byte{}, errors.New("jwt secret is not configured")
	}
	return sha256.Sum256([]byte("tokenkey/user-email-verify/v1\x00" + secret)), nil
}

// SignUserEmailVerifyToken issues a stateless 72h HMAC-SHA256 verification token
// bound to (userID, normalizedEmail, purpose="user_email_verify").
func SignUserEmailVerifyToken(jwtSecret string, userID int64, email string, expiresAt time.Time) (string, error) {
	if userID <= 0 {
		return "", errors.New("invalid user id")
	}
	normalizedEmail, err := normalizeEmailForIdentityBinding(email)
	if err != nil {
		return "", err
	}
	key, err := deriveUserEmailVerifyHMACKey(jwtSecret)
	if err != nil {
		return "", err
	}
	claims := UserEmailVerifyClaims{
		Purpose:   userEmailVerifyTokenPurpose,
		UserID:    userID,
		Email:     normalizedEmail,
		ExpiresAt: expiresAt.UTC().Unix(),
	}
	payloadBytes, err := json.Marshal(claims)
	if err != nil {
		return "", fmt.Errorf("marshal claims: %w", err)
	}
	encodedPayload := base64.RawURLEncoding.EncodeToString(payloadBytes)
	mac := hmac.New(sha256.New, key[:])
	_, _ = mac.Write([]byte(encodedPayload))
	encodedSig := base64.RawURLEncoding.EncodeToString(mac.Sum(nil))
	return encodedPayload + "." + encodedSig, nil
}

// ParseUserEmailVerifyToken validates the HMAC-SHA256 signature, purpose, and expiry.
func ParseUserEmailVerifyToken(jwtSecret, rawToken string, now time.Time) (*UserEmailVerifyClaims, error) {
	trimmed := strings.TrimSpace(rawToken)
	if trimmed == "" || len(trimmed) > maxEmailVerifyLinkTokenLen {
		return nil, ErrEmailVerifyTokenInvalid
	}
	key, err := deriveUserEmailVerifyHMACKey(jwtSecret)
	if err != nil {
		return nil, ErrServiceUnavailable
	}
	dot := strings.IndexByte(trimmed, '.')
	if dot <= 0 || dot == len(trimmed)-1 || strings.IndexByte(trimmed[dot+1:], '.') >= 0 {
		return nil, ErrEmailVerifyTokenInvalid
	}
	encodedPayload := trimmed[:dot]
	encodedSig := trimmed[dot+1:]
	gotSig, err := base64.RawURLEncoding.DecodeString(encodedSig)
	if err != nil {
		return nil, ErrEmailVerifyTokenInvalid
	}
	mac := hmac.New(sha256.New, key[:])
	_, _ = mac.Write([]byte(encodedPayload))
	wantSig := mac.Sum(nil)
	if !hmac.Equal(gotSig, wantSig) {
		return nil, ErrEmailVerifyTokenInvalid
	}

	payloadBytes, err := base64.RawURLEncoding.DecodeString(encodedPayload)
	if err != nil {
		return nil, ErrEmailVerifyTokenInvalid
	}
	var claims UserEmailVerifyClaims
	if err := json.Unmarshal(payloadBytes, &claims); err != nil {
		return nil, ErrEmailVerifyTokenInvalid
	}
	if claims.Purpose != userEmailVerifyTokenPurpose || claims.UserID <= 0 {
		return nil, ErrEmailVerifyTokenInvalid
	}
	normalizedEmail, err := normalizeEmailForIdentityBinding(claims.Email)
	if err != nil {
		return nil, ErrEmailVerifyTokenInvalid
	}
	claims.Email = normalizedEmail
	if now.UTC().Unix() > claims.ExpiresAt {
		return nil, ErrEmailVerifyTokenExpired
	}
	return &claims, nil
}

func userAccountVerifyCodeCacheKey(userID int64, email string) string {
	return fmt.Sprintf("tk_uverify:%d:%s", userID, strings.ToLower(strings.TrimSpace(email)))
}

// ResolveVerificationPublicOrigin resolves a safe, Host-poisoning-resistant external origin
// and brand name ("TokenKey" vs "CallModel") for verification links and emails.
func ResolveVerificationPublicOrigin(ctx context.Context, settingSvc *SettingService, cfg *config.Config, requestOrigin string) (origin, brandName string) {
	configuredSiteName := "TokenKey"
	trustedOrigin := ""
	if settingSvc != nil {
		configuredSiteName, trustedOrigin = settingSvc.ResolveModelLaunchSiteInfo(ctx)
	}
	if trustedOrigin == "" && cfg != nil {
		trustedOrigin = sanitizeHTTPOrigin(cfg.Server.FrontendURL)
	}

	candidateOrigin := sanitizeHTTPOrigin(requestOrigin)
	chosenOrigin := trustedOrigin
	if candidateOrigin != "" && isAllowedVerificationOrigin(candidateOrigin, trustedOrigin) {
		chosenOrigin = candidateOrigin
	}
	brand := ResolveBrandDisplayName("", configuredSiteName, chosenOrigin)
	return chosenOrigin, brand
}

func isAllowedVerificationOrigin(candidateOrigin, trustedOrigin string) bool {
	u, err := url.Parse(candidateOrigin)
	if err != nil || u.Host == "" {
		return false
	}
	host := strings.ToLower(u.Hostname())
	if host == "" {
		return false
	}
	if trustedOrigin != "" {
		if tu, err := url.Parse(trustedOrigin); err == nil && strings.EqualFold(tu.Hostname(), host) {
			return true
		}
	}
	for _, allowedRoot := range []string{"tokenkey.dev", "callmodel.io", "galaxywaveai.com"} {
		if host == allowedRoot || strings.HasSuffix(host, "."+allowedRoot) {
			return true
		}
	}
	if trustedOrigin == "" && (host == "localhost" || host == "127.0.0.1") {
		return true
	}
	return false
}

// BuildUserEmailVerifyLink formats the public 1-click verification URL.
func BuildUserEmailVerifyLink(publicOrigin, signedToken string) string {
	base := strings.TrimRight(strings.TrimSpace(publicOrigin), "/")
	path := "/api/v1/auth/verify-email-link?token=" + url.QueryEscape(signedToken)
	if base == "" {
		return path
	}
	return base + path
}

func issueAndSendAccountVerificationEmail(
	ctx context.Context,
	emailSvc *EmailService,
	jwtSecret string,
	publicOrigin string,
	brandName string,
	userID int64,
	targetEmail string,
	enforceCooldown bool,
	locale string,
) error {
	if emailSvc == nil {
		return ErrEmailNotConfigured
	}
	normalizedEmail, err := normalizeEmailForIdentityBinding(targetEmail)
	if err != nil {
		return err
	}
	cacheKey := userAccountVerifyCodeCacheKey(userID, normalizedEmail)
	if enforceCooldown && emailSvc.cache != nil {
		if existing, err := emailSvc.cache.GetVerificationCode(ctx, cacheKey); err == nil && existing != nil {
			if time.Since(existing.CreatedAt) < verifyCodeCooldown {
				return ErrVerifyCodeTooFrequent
			}
		}
	}

	var code string
	if emailSvc.cache != nil {
		generated, err := emailSvc.GenerateVerifyCode()
		if err != nil {
			return fmt.Errorf("generate verify code: %w", err)
		}
		code = generated
		now := time.Now()
		if err := emailSvc.cache.SetVerificationCode(ctx, cacheKey, &VerificationCodeData{
			Code:      code,
			Attempts:  0,
			CreatedAt: now,
			ExpiresAt: now.Add(verifyCodeTTL),
		}, verifyCodeTTL); err != nil {
			return fmt.Errorf("save verify code: %w", err)
		}
	}

	var verifyLink string
	if strings.TrimSpace(jwtSecret) != "" {
		signedToken, err := SignUserEmailVerifyToken(jwtSecret, userID, normalizedEmail, time.Now().UTC().Add(userEmailVerifyLinkTTL))
		if err != nil {
			return fmt.Errorf("sign email verify token: %w", err)
		}
		verifyLink = BuildUserEmailVerifyLink(publicOrigin, signedToken)
	}
	if code == "" && verifyLink == "" {
		return ErrServiceUnavailable
	}

	subject, body := BuildUserAccountVerificationEmail(brandName, normalizedEmail, code, verifyLink, locale)
	if err := emailSvc.SendEmail(ctx, normalizedEmail, subject, body); err != nil {
		return fmt.Errorf("send verification email: %w", err)
	}
	return nil
}

// BuildUserAccountVerificationEmail renders a clean, responsive HTML verification email
// carrying BOTH the 1-click signed activation link AND the 6-digit console verification code.
func BuildUserAccountVerificationEmail(brandName, targetEmail, code, verifyLink, locale string) (subject, body string) {
	brand := strings.TrimSpace(brandName)
	if brand == "" {
		brand = "TokenKey"
	}
	isEn := strings.HasPrefix(strings.ToLower(strings.TrimSpace(locale)), "en")
	if isEn {
		subject = fmt.Sprintf("[%s] Verify Your Email to Activate API Access", brand)
	} else {
		subject = fmt.Sprintf("[%s] 请验证您的邮箱以激活账户与 API 调用权限", brand)
	}

	escapedBrand := html.EscapeString(brand)
	escapedEmail := html.EscapeString(targetEmail)
	escapedLink := html.EscapeString(verifyLink)
	escapedCode := html.EscapeString(code)

	var linkSection string
	if verifyLink != "" {
		linkSection = fmt.Sprintf(`
      <div style="margin: 28px 0 24px; text-align: center;">
        <a href="%s" style="display: inline-block; background-color: #0d9488; color: #ffffff; text-decoration: none; font-weight: 600; font-size: 16px; padding: 14px 32px; border-radius: 10px;">
          一键验证并解锁 API 调用 / Verify Email Now
        </a>
        <p style="margin: 12px 0 0; font-size: 12px; color: #64748b;">
          无需先登录控制台，手机或电脑点击上方按钮即可直接完成激活（链接 72 小时内有效）。
        </p>
      </div>`, escapedLink)
	}

	var codeSection string
	if code != "" {
		codeSection = fmt.Sprintf(`
      <div style="margin: 24px 0; padding: 20px; background-color: #f8fafc; border: 1px solid #e2e8f0; border-radius: 10px; text-align: center;">
        <div style="font-size: 13px; color: #475569; margin-bottom: 8px;">
          或者登录控制台输入以下 6 位验证码（15 分钟内有效）/ Or enter this 6-digit code in the console:
        </div>
        <div style="font-family: ui-monospace, SFMono-Regular, Menlo, Monaco, Consolas, monospace; font-size: 30px; font-weight: 700; letter-spacing: 6px; color: #0f172a;">
          %s
        </div>
      </div>`, escapedCode)
	}

	var fallbackSection string
	if verifyLink != "" {
		fallbackSection = fmt.Sprintf(`
      <div style="margin-top: 20px; padding: 12px 14px; background-color: #f8fafc; border-radius: 8px; font-size: 12px; color: #64748b; word-break: break-all;">
        如果按钮无法点击，请复制以下链接到浏览器打开 / If the button doesn't work, open this link:<br/>
        <span style="color: #0d9488;">%s</span>
      </div>`, escapedLink)
	}

	body = fmt.Sprintf(`<!DOCTYPE html>
<html>
<head><meta charset="UTF-8"><meta name="viewport" content="width=device-width, initial-scale=1.0"></head>
<body style="margin: 0; padding: 24px 12px; background-color: #f1f5f9; font-family: -apple-system, BlinkMacSystemFont, 'Segoe UI', Roboto, sans-serif;">
  <div style="max-width: 580px; margin: 0 auto; background-color: #ffffff; border-radius: 14px; border: 1px solid #e2e8f0; overflow: hidden;">
    <div style="padding: 24px 28px; background: linear-gradient(135deg, #0f766e 0%%, #0d9488 100%%); color: #ffffff;">
      <div style="font-size: 20px; font-weight: 700;">%s</div>
      <div style="font-size: 13px; opacity: 0.92; margin-top: 4px;">邮箱验证与 API 访问激活 · Email Verification</div>
    </div>
    <div style="padding: 28px; color: #1e293b; font-size: 14px; line-height: 1.65;">
      <p style="margin: 0 0 12px;">您好，</p>
      <p style="margin: 0 0 16px;">
        您的 <strong>%s</strong> 账户（<code>%s</code>）需完成邮箱验证后才可调用 API。请使用以下任一方式完成验证：
      </p>
      %s
      %s
      %s
      <p style="margin: 22px 0 0; font-size: 12px; color: #94a3b8;">
        如果这不是您本人的操作，请忽略此邮件。If you did not request this verification, you may safely ignore this email.
      </p>
    </div>
  </div>
</body>
</html>`, escapedBrand, escapedBrand, escapedEmail, linkSection, codeSection, fallbackSection)

	return subject, body
}

func ensureVerificationTargetEmailAvailable(ctx context.Context, userRepo UserRepository, currentUser *User, normalizedEmail string) error {
	if userRepo == nil || currentUser == nil {
		return ErrServiceUnavailable
	}
	existingUser, err := userRepo.GetByEmail(ctx, normalizedEmail)
	switch {
	case err == nil:
		if existingUser != nil && existingUser.ID != currentUser.ID {
			return ErrEmailExists
		}
	case errors.Is(err, ErrUserNotFound):
	default:
		return ErrServiceUnavailable
	}

	if NormalizeEmailForAliasDedup(currentUser.Email) == NormalizeEmailForAliasDedup(normalizedEmail) {
		return nil
	}
	if aliasChecker, ok := userRepo.(interface {
		ExistsByEmailAlias(ctx context.Context, email string) (bool, error)
	}); ok {
		aliasExists, err := aliasChecker.ExistsByEmailAlias(ctx, normalizedEmail)
		if err != nil {
			return ErrServiceUnavailable
		}
		if aliasExists {
			return ErrEmailExists
		}
	}
	return nil
}

// VerifyUserEmailBySignedToken validates a 1-click signed email verification token,
// marks users.email_verified_at = NOW(), and invalidates API key auth cache immediately.
func (s *AuthService) VerifyUserEmailBySignedToken(ctx context.Context, rawToken string) (*User, error) {
	if s == nil || s.userRepo == nil || s.cfg == nil {
		return nil, ErrServiceUnavailable
	}
	now := time.Now().UTC()
	claims, err := ParseUserEmailVerifyToken(s.cfg.JWT.Secret, rawToken, now)
	if err != nil {
		return nil, err
	}

	user, err := s.userRepo.GetByID(ctx, claims.UserID)
	if err != nil {
		if errors.Is(err, ErrUserNotFound) {
			return nil, ErrEmailVerifyTokenInvalid
		}
		return nil, ErrServiceUnavailable
	}

	currentEmail := strings.ToLower(strings.TrimSpace(user.Email))
	fields := UserUpdateFields{}
	if currentEmail != claims.Email {
		// Allow 1-click replacement ONLY when the user is still unverified and currently
		// holds an internal placeholder email (e.g. @tk.com) that requested verification of claims.Email.
		if user.IsEmailVerified() || !IsPlaceholderOrInternalUserEmail(currentEmail) {
			return nil, ErrEmailVerifyTokenInvalid
		}
		if IsPlaceholderOrInternalUserEmail(claims.Email) {
			return nil, ErrEmailVerifyTokenInvalid
		}
		if err := ensureVerificationTargetEmailAvailable(ctx, s.userRepo, user, claims.Email); err != nil {
			return nil, err
		}
		user.Email = claims.Email
		fields.Email = true
	}

	if user.EmailVerifiedAt == nil || fields.Email {
		user.EmailVerifiedAt = &now
		fields.EmailVerifiedAt = true
		if err := s.userRepo.Update(ctx, user, fields); err != nil {
			if errors.Is(err, ErrEmailExists) {
				return nil, ErrEmailExists
			}
			return nil, fmt.Errorf("update verified user: %w", err)
		}
	}
	invalidateUserAuthCacheDetached(s.authCacheInvalidator, user.ID)
	return user, nil
}

// SendUserAccountEmailVerification sends a 6-digit OTP + 1-click verification link
// to the logged-in user's email (or to a new external email replacing an unverified/@tk.com address).
func (s *AuthService) SendUserAccountEmailVerification(
	ctx context.Context,
	userID int64,
	requestedEmail string,
	requestOrigin string,
	locale string,
) (*UserAccountEmailVerificationSendResult, error) {
	if s == nil || s.userRepo == nil {
		return nil, ErrServiceUnavailable
	}
	if s.emailService == nil {
		return nil, ErrEmailNotConfigured
	}
	currentUser, err := s.userRepo.GetByID(ctx, userID)
	if err != nil {
		return nil, err
	}

	targetEmail := strings.ToLower(strings.TrimSpace(requestedEmail))
	currentEmail := strings.ToLower(strings.TrimSpace(currentUser.Email))
	if targetEmail == "" {
		targetEmail = currentEmail
	}
	normalizedEmail, err := normalizeEmailForIdentityBinding(targetEmail)
	if err != nil {
		return nil, err
	}
	if IsPlaceholderOrInternalUserEmail(normalizedEmail) {
		return nil, ErrPlaceholderEmailReplaceRequired
	}
	if normalizedEmail != currentEmail {
		if currentUser.IsEmailVerified() && !IsPlaceholderOrInternalUserEmail(currentEmail) {
			return nil, ErrEmailAlreadyVerifiedChangeDenied
		}
		if err := ensureVerificationTargetEmailAvailable(ctx, s.userRepo, currentUser, normalizedEmail); err != nil {
			return nil, err
		}
	}

	var jwtSecret string
	if s.cfg != nil {
		jwtSecret = s.cfg.JWT.Secret
	}
	publicOrigin, brandName := ResolveVerificationPublicOrigin(ctx, s.settingService, s.cfg, requestOrigin)
	if err := issueAndSendAccountVerificationEmail(
		ctx,
		s.emailService,
		jwtSecret,
		publicOrigin,
		brandName,
		currentUser.ID,
		normalizedEmail,
		true,
		locale,
	); err != nil {
		return nil, err
	}

	return &UserAccountEmailVerificationSendResult{
		Email:     normalizedEmail,
		Countdown: int(verifyCodeCooldown / time.Second),
	}, nil
}

// ConfirmUserAccountEmailVerificationCode verifies the 6-digit console OTP, optionally
// replaces an unverified/@tk.com placeholder email, sets email_verified_at = NOW(),
// and invalidates API key auth cache immediately.
func (s *AuthService) ConfirmUserAccountEmailVerificationCode(
	ctx context.Context,
	userID int64,
	requestedEmail string,
	code string,
) (*User, error) {
	if s == nil || s.userRepo == nil {
		return nil, ErrServiceUnavailable
	}
	if s.emailService == nil || s.emailService.cache == nil {
		return nil, ErrEmailNotConfigured
	}
	trimmedCode := strings.TrimSpace(code)
	if len(trimmedCode) != 6 {
		return nil, ErrInvalidVerifyCode
	}

	currentUser, err := s.userRepo.GetByID(ctx, userID)
	if err != nil {
		return nil, err
	}
	targetEmail := strings.ToLower(strings.TrimSpace(requestedEmail))
	currentEmail := strings.ToLower(strings.TrimSpace(currentUser.Email))
	if targetEmail == "" {
		targetEmail = currentEmail
	}
	normalizedEmail, err := normalizeEmailForIdentityBinding(targetEmail)
	if err != nil {
		return nil, err
	}
	if IsPlaceholderOrInternalUserEmail(normalizedEmail) {
		return nil, ErrPlaceholderEmailReplaceRequired
	}
	if normalizedEmail != currentEmail {
		if currentUser.IsEmailVerified() && !IsPlaceholderOrInternalUserEmail(currentEmail) {
			return nil, ErrEmailAlreadyVerifiedChangeDenied
		}
		if err := ensureVerificationTargetEmailAvailable(ctx, s.userRepo, currentUser, normalizedEmail); err != nil {
			return nil, err
		}
	}

	cacheKey := userAccountVerifyCodeCacheKey(currentUser.ID, normalizedEmail)
	if err := verifyCodeWithAttempts(
		ctx,
		cacheKey,
		trimmedCode,
		s.emailService.cache.GetVerificationCode,
		s.emailService.cache.IncrVerificationCodeAttempts,
		func() {
			_ = s.emailService.cache.DeleteVerificationCode(ctx, cacheKey)
		},
	); err != nil {
		return nil, err
	}

	now := time.Now().UTC()
	fields := UserUpdateFields{
		EmailVerifiedAt: true,
	}
	currentUser.EmailVerifiedAt = &now
	if normalizedEmail != currentEmail {
		currentUser.Email = normalizedEmail
		fields.Email = true
	}
	if err := s.userRepo.Update(ctx, currentUser, fields); err != nil {
		if errors.Is(err, ErrEmailExists) {
			return nil, ErrEmailExists
		}
		return nil, fmt.Errorf("confirm user email verification: %w", err)
	}
	invalidateUserAuthCacheDetached(s.authCacheInvalidator, currentUser.ID)
	return currentUser, nil
}
