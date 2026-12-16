package service

import (
	"fmt"
	"html"
	"strings"
	"unicode"

	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
)

const (
	apiKeyQuotaBaseMessage   = "API key 额度已用完"
	apiKeyQuota5hBaseMessage = "API key 5小时限额已用完"
	apiKeyQuota1dBaseMessage = "API key 日限额已用完"
	apiKeyQuota7dBaseMessage = "API key 7天限额已用完"

	apiKeyQuotaContactAdminGuidance    = "Please contact your workspace/team administrator to increase this API key's quota limit."
	apiKeyRateLimitContactAdminGuide   = "Please wait for the rolling window to reset or contact your workspace/team administrator to increase this API key's quota limit."
	maxClientFacingAPIKeyDisplayLength = 64
)

// sanitizeClientFacingAPIKeyName normalizes an API key's display name for
// client-facing error messages. It never includes the secret key material and
// strips control characters so headers/logs cannot be injected.
func sanitizeClientFacingAPIKeyName(raw string) string {
	unescaped := html.UnescapeString(strings.TrimSpace(raw))
	if unescaped == "" {
		return ""
	}
	var b strings.Builder
	b.Grow(len(unescaped))
	count := 0
	for _, r := range unescaped {
		if unicode.IsControl(r) {
			continue
		}
		if r == '"' {
			r = '\''
		}
		_, _ = b.WriteRune(r)
		count++
		if count >= maxClientFacingAPIKeyDisplayLength {
			break
		}
	}
	return strings.TrimSpace(b.String())
}

// FormatAPIKeyQuotaExhaustedMessage returns an actionable 429 message for
// API key total-quota exhaustion while preserving the leading Chinese phrase
// used by ops error classification and coalescing.
func FormatAPIKeyQuotaExhaustedMessage(apiKey *APIKey) string {
	var used, limit float64
	var name string
	if apiKey != nil {
		name = sanitizeClientFacingAPIKeyName(apiKey.Name)
		used = apiKey.QuotaUsed
		limit = apiKey.Quota
	}
	return formatAPIKeyQuotaWindowMessage(apiKeyQuotaBaseMessage, name, "total quota", used, limit, apiKeyQuotaContactAdminGuidance)
}

// NewAPIKeyQuotaExhaustedError builds a 429 ApplicationError carrying the
// enriched message while keeping errors.Is(err, ErrAPIKeyQuotaExhausted) true.
func NewAPIKeyQuotaExhaustedError(apiKey *APIKey) *infraerrors.ApplicationError {
	return infraerrors.TooManyRequests("API_KEY_QUOTA_EXHAUSTED", FormatAPIKeyQuotaExhaustedMessage(apiKey))
}

// FormatAPIKeyRateLimitExceededMessage formats a clear, actionable 429 message
// when a rolling API key spending window (5h / 1d / 7d) is exceeded.
func FormatAPIKeyRateLimitExceededMessage(apiKey *APIKey, dimension string, used, limit float64) string {
	var name string
	if apiKey != nil {
		name = sanitizeClientFacingAPIKeyName(apiKey.Name)
	}
	base, label := apiKeyQuotaDimensionLabels(dimension)
	return formatAPIKeyQuotaWindowMessage(base, name, label, used, limit, apiKeyRateLimitContactAdminGuide)
}

// NewAPIKeyRateLimitExceededError builds a 429 ApplicationError matching
// ErrAPIKeyRateLimit5hExceeded / 1d / 7d via errors.Is while carrying the
// enriched display name, window label, usage vs limit, and guidance.
func NewAPIKeyRateLimitExceededError(apiKey *APIKey, dimension string, used, limit float64) *infraerrors.ApplicationError {
	msg := FormatAPIKeyRateLimitExceededMessage(apiKey, dimension, used, limit)
	switch dimension {
	case APIKeyQuotaDim5h:
		return infraerrors.TooManyRequests("API_KEY_RATE_5H_EXCEEDED", msg)
	case APIKeyQuotaDim1d:
		return infraerrors.TooManyRequests("API_KEY_RATE_1D_EXCEEDED", msg)
	case APIKeyQuotaDim7d:
		return infraerrors.TooManyRequests("API_KEY_RATE_7D_EXCEEDED", msg)
	default:
		return infraerrors.TooManyRequests("API_KEY_QUOTA_EXHAUSTED", msg)
	}
}

func apiKeyQuotaDimensionLabels(dimension string) (baseMsg string, windowLabel string) {
	switch dimension {
	case APIKeyQuotaDim5h:
		return apiKeyQuota5hBaseMessage, "5h limit"
	case APIKeyQuotaDim1d:
		return apiKeyQuota1dBaseMessage, "daily limit"
	case APIKeyQuotaDim7d:
		return apiKeyQuota7dBaseMessage, "weekly limit"
	case APIKeyQuotaDimMonthly:
		return apiKeyQuotaBaseMessage, "monthly limit"
	default:
		return apiKeyQuotaBaseMessage, "total quota"
	}
}

func formatAPIKeyQuotaWindowMessage(base, keyName, windowLabel string, used, limit float64, guidance string) string {
	if used < 0 {
		used = 0
	}
	var parts []string
	if keyName != "" {
		parts = append(parts, fmt.Sprintf(`Key: "%s"`, keyName))
	}
	if limit > 0 {
		parts = append(parts, fmt.Sprintf("%s: $%.2f / $%.2f", windowLabel, used, limit))
	} else {
		parts = append(parts, windowLabel)
	}
	return fmt.Sprintf("%s (%s). %s", base, strings.Join(parts, ", "), guidance)
}
