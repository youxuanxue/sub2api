package handler

import (
	"fmt"
	"html"
	"net/http"
	"strings"

	"github.com/Wei-Shaw/sub2api/internal/pkg/response"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
)

// VerifyEmailLinkRequest accepts token via JSON body for POST /api/v1/auth/verify-email-link.
type VerifyEmailLinkRequest struct {
	Token string `json:"token"`
}

func extractRequestOrigin(c *gin.Context) string {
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

func wantsJSONVerifyEmailResponse(c *gin.Context) bool {
	if c == nil || c.Request == nil {
		return false
	}
	if c.Request.Method == http.MethodPost {
		return true
	}
	accept := strings.ToLower(c.GetHeader("Accept"))
	return strings.Contains(accept, "application/json") && !strings.Contains(accept, "text/html")
}

// VerifyEmailLink handles 1-click email verification without requiring a prior console session.
// GET  /api/v1/auth/verify-email-link?token=... (returns responsive HTML page or JSON when Accept: application/json)
// POST /api/v1/auth/verify-email-link            (returns JSON)
func (h *AuthHandler) VerifyEmailLink(c *gin.Context) {
	if h == nil || h.authService == nil {
		response.InternalError(c, "Auth service not configured")
		return
	}
	token := strings.TrimSpace(c.Query("token"))
	if token == "" && c.Request.Method == http.MethodPost {
		var req VerifyEmailLinkRequest
		_ = c.ShouldBindJSON(&req)
		token = strings.TrimSpace(req.Token)
	}

	_, brandName := service.ResolveVerificationPublicOrigin(c.Request.Context(), h.settingSvc, h.cfg, extractRequestOrigin(c))
	wantsJSON := wantsJSONVerifyEmailResponse(c)

	user, err := h.authService.VerifyUserEmailBySignedToken(c.Request.Context(), token)
	if err != nil {
		if wantsJSON {
			response.ErrorFrom(c, err)
			return
		}
		c.Header("Cache-Control", "no-store")
		c.Data(http.StatusBadRequest, "text/html; charset=utf-8", []byte(renderEmailVerificationResultHTML(brandName, false, "", err.Error())))
		return
	}

	if wantsJSON {
		response.Success(c, gin.H{
			"verified":          true,
			"email":             user.Email,
			"email_verified_at": user.EmailVerifiedAt,
		})
		return
	}

	c.Header("Cache-Control", "no-store")
	c.Data(http.StatusOK, "text/html; charset=utf-8", []byte(renderEmailVerificationResultHTML(brandName, true, user.Email, "")))
}

func renderEmailVerificationResultHTML(brandName string, ok bool, verifiedEmail, errMsg string) string {
	brand := strings.TrimSpace(brandName)
	if brand == "" {
		brand = "TokenKey"
	}
	escapedBrand := html.EscapeString(brand)
	if ok {
		escapedEmail := html.EscapeString(verifiedEmail)
		return fmt.Sprintf(`<!DOCTYPE html>
<html lang="zh-CN">
<head>
  <meta charset="UTF-8">
  <meta name="viewport" content="width=device-width, initial-scale=1.0">
  <title>%s - 邮箱验证成功</title>
</head>
<body style="margin:0;padding:32px 16px;background:#f8fafc;font-family:-apple-system,BlinkMacSystemFont,'Segoe UI',Roboto,sans-serif;color:#0f172a;">
  <div style="max-width:520px;margin:40px auto;background:#ffffff;border:1px solid #e2e8f0;border-radius:16px;padding:36px 28px;text-align:center;box-shadow:0 4px 20px rgba(15,23,42,0.05);">
    <div style="width:56px;height:56px;margin:0 auto 18px;border-radius:9999px;background:#ecfdf5;color:#059669;display:flex;align-items:center;justify-content:center;font-size:28px;line-height:56px;">✅</div>
    <h1 style="margin:0 0 10px;font-size:21px;font-weight:700;color:#0f172a;">✅ 邮箱验证成功，您的账户与 API 调用权限已激活！</h1>
    <p style="margin:0 0 18px;font-size:14px;color:#475569;line-height:1.6;">
      Email Verified — Your <strong>%s</strong> account and API access are now unlocked.
    </p>
    <div style="display:inline-block;padding:6px 14px;background:#f1f5f9;border-radius:9999px;font-size:13px;color:#334155;font-family:ui-monospace,SFMono-Regular,Menlo,monospace;margin-bottom:26px;">
      %s
    </div>
    <div>
      <a href="/dashboard" style="display:inline-block;background:#0d9488;color:#ffffff;text-decoration:none;font-weight:600;font-size:15px;padding:12px 28px;border-radius:10px;">
        前往控制台 / Go to Dashboard
      </a>
    </div>
  </div>
</body>
</html>`, escapedBrand, escapedBrand, escapedEmail)
	}

	escapedErr := html.EscapeString(errMsg)
	return fmt.Sprintf(`<!DOCTYPE html>
<html lang="zh-CN">
<head>
  <meta charset="UTF-8">
  <meta name="viewport" content="width=device-width, initial-scale=1.0">
  <title>%s - 邮箱验证失败</title>
</head>
<body style="margin:0;padding:32px 16px;background:#f8fafc;font-family:-apple-system,BlinkMacSystemFont,'Segoe UI',Roboto,sans-serif;color:#0f172a;">
  <div style="max-width:520px;margin:40px auto;background:#ffffff;border:1px solid #fecaca;border-radius:16px;padding:36px 28px;text-align:center;box-shadow:0 4px 20px rgba(15,23,42,0.05);">
    <div style="width:56px;height:56px;margin:0 auto 18px;border-radius:9999px;background:#fef2f2;color:#dc2626;display:flex;align-items:center;justify-content:center;font-size:26px;line-height:56px;">⚠️</div>
    <h1 style="margin:0 0 10px;font-size:20px;font-weight:700;color:#0f172a;">验证链接无效或已过期</h1>
    <p style="margin:0 0 22px;font-size:14px;color:#64748b;line-height:1.6;">
      %s
    </p>
    <div>
      <a href="/dashboard" style="display:inline-block;background:#0f172a;color:#ffffff;text-decoration:none;font-weight:600;font-size:14px;padding:11px 24px;border-radius:10px;">
        前往控制台重新验证 / Open Console
      </a>
    </div>
  </div>
</body>
</html>`, escapedBrand, escapedErr)
}
