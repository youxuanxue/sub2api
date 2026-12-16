package middleware

import (
	"errors"
	"fmt"
	"net/http"
	"strings"

	"github.com/Wei-Shaw/sub2api/internal/config"
	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
	"github.com/Wei-Shaw/sub2api/internal/pkg/googleapi"
	"github.com/Wei-Shaw/sub2api/internal/pkg/ip"
	"github.com/Wei-Shaw/sub2api/internal/service"

	"github.com/gin-gonic/gin"
)

// APIKeyAuthGoogle is a Google-style error wrapper for API key auth.
func APIKeyAuthGoogle(apiKeyService *service.APIKeyService, settingService *service.SettingService, cfg *config.Config) gin.HandlerFunc {
	return APIKeyAuthWithSubscriptionGoogle(apiKeyService, nil, settingService, cfg)
}

// APIKeyAuthWithSubscriptionGoogle behaves like ApiKeyAuthWithSubscription but returns Google-style errors:
// {"error":{"code":401,"message":"...","status":"UNAUTHENTICATED"}}
//
// It is intended for Gemini native endpoints (/v1beta) to match Gemini SDK expectations.
func APIKeyAuthWithSubscriptionGoogle(apiKeyService *service.APIKeyService, subscriptionService *service.SubscriptionService, settingService *service.SettingService, cfg *config.Config) gin.HandlerFunc {
	universalResolver := apiKeyService.UniversalResolver()
	return func(c *gin.Context) {
		if rejectInvalidAuthAbuse(c, apiKeyService) {
			abortWithGoogleError(c, 429, "Too many invalid authentication attempts; retry later")
			return
		}
		if apiKeyHeadersTooLarge(c) {
			recordInvalidAuthFailure(c, apiKeyService)
			MarkIngressRejected(c, IngressRejectInvalidAPIKey)
			abortWithGoogleError(c, http.StatusUnauthorized, "Invalid API key")
			return
		}
		if v := strings.TrimSpace(c.Query("api_key")); v != "" {
			recordInvalidAuthFailure(c, apiKeyService)
			MarkIngressRejected(c, IngressRejectQueryAPIKeyDeprecated)
			abortWithGoogleError(c, 400, "Query parameter api_key is deprecated. Use Authorization header or key instead.")
			return
		}
		apiKeyString := extractAPIKeyForGoogle(c)
		if apiKeyString == "" {
			recordInvalidAuthFailure(c, apiKeyService)
			if hasAPIKeyCredentialInput(c) {
				MarkIngressRejected(c, IngressRejectInvalidAPIKey)
			} else {
				MarkIngressRejected(c, IngressRejectAPIKeyRequired)
			}
			abortWithGoogleError(c, 401, "API key is required")
			return
		}
		if len(apiKeyString) > service.MaxAPIKeyCredentialBytes {
			recordInvalidAuthFailure(c, apiKeyService)
			MarkIngressRejected(c, IngressRejectInvalidAPIKey)
			abortWithGoogleError(c, http.StatusUnauthorized, "Invalid API key")
			return
		}

		apiKey, err := apiKeyService.GetByKey(c.Request.Context(), apiKeyString)
		if err != nil {
			if errors.Is(err, service.ErrAPIKeyNotFound) {
				recordInvalidAuthFailure(c, apiKeyService)
				MarkIngressRejected(c, IngressRejectInvalidAPIKey)
				abortWithGoogleError(c, 401, "Invalid API key")
				return
			}
			if errors.Is(err, service.ErrAPIKeyAuthOverloaded) {
				MarkIngressRejected(c, IngressRejectAPIKeyAuthOverloaded)
				abortWithGoogleError(c, http.StatusServiceUnavailable, "API key authentication is temporarily unavailable")
				return
			}
			if IsClientClosedRequestError(c, err) {
				abortWithGoogleClientClosedRequest(c, err)
				return
			}
			abortWithGoogleErrorDetail(c, 500, "Failed to validate API key", err)
			return
		}

		apiKey = requestLocalCandidateKey(c, apiKey)

		// 同 api_key_auth.go：早退中断前也写入 Ops 回退 key，便于错误日志展示
		// user/group/platform。
		SetOpsFallbackAPIKey(c, apiKey)

		// disabled / 未知状态 → 无条件拦截（expired 和 quota_exhausted 留给计费阶段，
		// 与主中间件 api_key_auth.go 保持一致）。
		if !apiKey.IsActive() &&
			apiKey.Status != service.StatusAPIKeyExpired &&
			apiKey.Status != service.StatusAPIKeyQuotaExhausted {
			abortWithGoogleError(c, 401, "API key is disabled")
			return
		}

		// 检查 IP 限制（白名单/黑名单）。与主中间件保持一致，避免 Gemini 端点绕过 Key 的 IP ACL。
		if len(apiKey.IPWhitelist) > 0 || len(apiKey.IPBlacklist) > 0 {
			clientIP := ip.GetTrustedClientIP(c)
			if cfg.TrustForwardedIPForAPIKeyACL() {
				clientIP = ip.GetClientIP(c)
			}
			allowed, _ := ip.CheckIPRestrictionWithCompiledRules(clientIP, apiKey.CompiledIPWhitelist, apiKey.CompiledIPBlacklist)
			if !allowed {
				if clientIP == "" {
					clientIP = "unknown"
				}
				service.MarkOpsClientPolicyDenied(c, service.OpsClientPolicyDeniedReasonIPRestriction)
				abortWithGoogleError(c, 403, fmt.Sprintf("Access denied. Your IP is %s", clientIP))
				return
			}
		}

		if apiKey.User == nil {
			abortWithGoogleError(c, 401, "User associated with API key not found")
			return
		}
		if !apiKey.User.IsActive() {
			abortWithGoogleError(c, 401, "User account is not active")
			return
		}
		if abortIfUserEmailVerificationRequiredGoogle(c, apiKey) {
			return
		}

		// Same exhausted-quota early exit as the main middleware: identical
		// decision (shared apiKeyQuotaRejected predicate, same skipBilling
		// exemption), just before the body read and candidate scheduling. The
		// Google error envelope and status below are unchanged.
		if !skipsBillingEnforcement(c.Request.Method, c.Request.URL.Path) &&
			cfg.RunMode != config.RunModeSimple &&
			apiKeyQuotaRejected(apiKey) {
			apiKeyService.NotifyQuotaExhaustedOnReject(apiKey, service.APIKeyQuotaDimTotal, apiKey.QuotaUsed, apiKey.Quota, nil)
			quotaErr := service.NewAPIKeyQuotaExhaustedError(apiKey)
			setAPIKeyQuotaRetryAfter(c)
			abortWithGoogleError(c, infraerrors.Code(quotaErr), clientFacingAppErrorMessage(quotaErr))
			return
		}

		MaybeRewriteOpenRouterProviderChatBody(c, apiKey, settingService)

		// Google ingress uses the same authorized candidates and billing binding;
		// failures retain the Google error envelope.
		if MaybeResolveUniversal(c, apiKey, universalResolver) {
			return
		}

		// 请求头覆写变量（{{user_id}} 等）的取值来源，与 APIKeyAuth 保持一致。
		c.Request = c.Request.WithContext(service.WithHeaderOverrideRequestScope(
			c.Request.Context(), apiKey.User.ID, apiKey.ID, apiKey.GroupID))
		if code, message, ok := validateAPIKeyGroupAvailable(apiKey); !ok {
			service.MarkOpsClientPolicyDenied(c, service.OpsClientPolicyDeniedReasonAPIKeyGroupUnavailable)
			service.MarkOpsClientBusinessLimited(c, service.OpsClientBusinessLimitedReasonAPIKeyGroupUnavailable)
			if code == "GROUP_DELETED" {
				MarkIngressRejected(c, IngressRejectGroupDeleted)
			} else {
				MarkIngressRejected(c, IngressRejectGroupDisabled)
			}
			abortWithGoogleError(c, 403, message)
			return
		}
		// 专属分组授权校验：用户对该专属分组的授权被撤销后应拒绝（与主中间件一致，防止越权）。
		if !validateAPIKeyGroupAllowed(apiKey) {
			service.MarkOpsClientPolicyDenied(c, service.OpsClientPolicyDeniedReasonAPIKeyGroupUnavailable)
			service.MarkOpsClientBusinessLimited(c, service.OpsClientBusinessLimitedReasonAPIKeyGroupUnavailable)
			MarkIngressRejected(c, IngressRejectGroupNotAllowed)
			abortWithGoogleError(c, 403, "API Key 所属专属分组不再允许当前用户使用")
			return
		}

		// 简易模式：跳过余额和订阅检查
		if cfg.RunMode == config.RunModeSimple {
			c.Set(string(ContextKeyAPIKey), apiKey)
			c.Set(string(ContextKeyUser), AuthSubject{
				UserID:      apiKey.User.ID,
				Concurrency: apiKey.User.Concurrency,
			})
			c.Set(string(ContextKeyUserRole), apiKey.User.Role)
			setGroupContext(c, apiKey.Group)
			_ = apiKeyService.TouchLastUsed(c.Request.Context(), apiKey.ID)
			c.Next()
			return
		}

		skipBilling := skipsBillingEnforcement(c.Request.Method, c.Request.URL.Path)
		if !skipBilling {
			var keyErr error
			switch apiKey.Status {
			case service.StatusAPIKeyQuotaExhausted:
				keyErr = service.NewAPIKeyQuotaExhaustedError(apiKey)
			case service.StatusAPIKeyExpired:
				keyErr = service.ErrAPIKeyExpired
			default:
				keyErr = apiKeyService.CheckAPIKeyQuotaAndExpiry(apiKey)
			}
			if keyErr != nil {
				if errors.Is(keyErr, service.ErrAPIKeyQuotaExhausted) {
					apiKeyService.NotifyQuotaExhaustedOnReject(apiKey, service.APIKeyQuotaDimTotal, apiKey.QuotaUsed, apiKey.Quota, nil)
					setAPIKeyQuotaRetryAfter(c)
				}
				abortWithGoogleError(c, infraerrors.Code(keyErr), clientFacingAppErrorMessage(keyErr))
				return
			}
		}
		isSubscriptionType := apiKey.Group != nil && apiKey.Group.IsSubscriptionType()
		hasCandidate := service.CandidateRequestFromContext(c.Request.Context()) != nil
		if !skipBilling && !hasCandidate && isSubscriptionType && subscriptionService != nil {
			subscription, err := subscriptionService.GetActiveSubscription(c.Request.Context(), apiKey.User.ID, apiKey.Group.ID)
			if err != nil {
				abortWithGoogleError(c, 403, "No active subscription found for this group")
				return
			}

			needsMaintenance, err := subscriptionService.ValidateAndCheckLimits(subscription, apiKey.Group)
			if needsMaintenance {
				refreshed, maintenanceErr := subscriptionService.EnsureWindowMaintenance(c.Request.Context(), subscription)
				if maintenanceErr != nil {
					abortWithGoogleError(c, 500, "Failed to maintain subscription usage windows")
					return
				}
				subscription = refreshed
				_, err = subscriptionService.ValidateAndCheckLimits(subscription, apiKey.Group)
			}
			if err != nil {
				status := 403
				if errors.Is(err, service.ErrDailyLimitExceeded) ||
					errors.Is(err, service.ErrWeeklyLimitExceeded) ||
					errors.Is(err, service.ErrMonthlyLimitExceeded) {
					status = 429
				}
				abortWithGoogleError(c, status, clientFacingAppErrorMessage(err))
				return
			}

			c.Set(string(ContextKeySubscription), subscription)

			if needsMaintenance {
				maintenanceCopy := *subscription
				subscriptionService.DoWindowMaintenance(&maintenanceCopy)
			}
		} else if !skipBilling && !hasCandidate {
			if apiKeyBalanceBelowAuthThreshold(apiKey.User.Balance, cfg) {
				abortWithGoogleError(c, 403, "Insufficient account balance")
				return
			}
		}

		c.Set(string(ContextKeyAPIKey), apiKey)
		c.Set(string(ContextKeyUser), AuthSubject{
			UserID:      apiKey.User.ID,
			Concurrency: apiKey.User.Concurrency,
		})
		c.Set(string(ContextKeyUserRole), apiKey.User.Role)
		setGroupContext(c, apiKey.Group)
		_ = apiKeyService.TouchLastUsed(c.Request.Context(), apiKey.ID)
		c.Next()
	}
}

// extractAPIKeyForGoogle extracts API key for Google/Gemini endpoints.
// Priority: x-goog-api-key > Authorization: Bearer > x-api-key > query key
// This allows OpenClaw and other clients using Bearer auth to work with Gemini endpoints.
func extractAPIKeyForGoogle(c *gin.Context) string {
	// 1) preferred: Gemini native header
	if k := strings.TrimSpace(c.GetHeader("x-goog-api-key")); k != "" {
		return k
	}

	// 2) fallback: Authorization: Bearer <key>
	auth := strings.TrimSpace(c.GetHeader("Authorization"))
	if auth != "" {
		parts := strings.SplitN(auth, " ", 2)
		if len(parts) == 2 && strings.EqualFold(parts[0], "Bearer") {
			if k := strings.TrimSpace(parts[1]); k != "" {
				return k
			}
		}
	}

	// 3) x-api-key header (backward compatibility)
	if k := strings.TrimSpace(c.GetHeader("x-api-key")); k != "" {
		return k
	}

	// 4) query parameter key (for specific paths)
	if allowGoogleQueryKey(c.Request.URL.Path) {
		if v := strings.TrimSpace(c.Query("key")); v != "" {
			return v
		}
	}

	return ""
}

func allowGoogleQueryKey(path string) bool {
	return strings.HasPrefix(path, "/v1beta") || strings.HasPrefix(path, "/antigravity/v1beta")
}

func abortWithGoogleError(c *gin.Context, status int, message string) {
	c.JSON(status, gin.H{
		"error": gin.H{
			"code":    status,
			"message": message,
			"status":  googleapi.HTTPStatusToGoogleStatus(status),
		},
	})
	c.Abort()
}

// abortWithGoogleErrorDetail mirrors AbortWithErrorDetail but writes a
// Google-style error payload. The internalErr is sanitized and stashed on the
// gin context via service.OpsInternalErrorDetailKey for ops_error_logger to
// fold into ops_error_logs.error_body; it is NOT leaked into the client
// response.
func abortWithGoogleErrorDetail(c *gin.Context, status int, message string, internalErr error) {
	if c != nil && internalErr != nil {
		if detail := sanitizeMiddlewareInternalErrorDetail(internalErr); detail != "" {
			c.Set(service.OpsInternalErrorDetailKey, detail)
		}
	}
	abortWithGoogleError(c, status, message)
}

func abortWithGoogleClientClosedRequest(c *gin.Context, internalErr error) {
	if c != nil {
		service.MarkOpsClientClosedRequest(c)
		if detail := sanitizeMiddlewareInternalErrorDetail(internalErr); detail != "" {
			c.Set(service.OpsInternalErrorDetailKey, detail)
		}
	}
	abortWithGoogleError(c, StatusClientClosedRequest, "context canceled")
}
