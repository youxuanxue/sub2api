package service

import (
	"context"
	"net/http"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/pkg/logger"
	"github.com/gin-gonic/gin"
)

func isRequestScopedAntigravity429(status int, body []byte) bool {
	return status == http.StatusTooManyRequests && !tkGoogle429CorroboratesAccountLimit(body)
}

// antigravity429RetryAt uses an explicit Retry-After and a later reset from
// the response body when present. A response without a usable header follows
// the existing body-only retry rules.
func antigravity429RetryAt(statusCode int, headers http.Header, body []byte) time.Time {
	if statusCode != http.StatusTooManyRequests {
		return time.Time{}
	}
	now := time.Now()
	retryAt := parseRetryAfterResetTime(headers, now)
	if retryAt == nil || !retryAt.After(now) {
		return time.Time{}
	}
	if bodyReset := ParseGeminiRateLimitResetTime(body); bodyReset != nil {
		if bodyDeadline := time.Unix(*bodyReset, 0); bodyDeadline.After(*retryAt) {
			return bodyDeadline
		}
	}
	// Model cooldowns are stored at second precision. Preserve the full delay.
	if retryAt.Nanosecond() != 0 {
		return retryAt.Truncate(time.Second).Add(time.Second)
	}
	return *retryAt
}

func (s *AntigravityGatewayService) handleUpstreamErrorAfterRetryLoop(
	ctx context.Context, c *gin.Context, prefix string, account *Account,
	statusCode int, headers http.Header, body []byte,
	requestedModel string,
	groupID int64, sessionHash string, isStickySession bool,
) *handleModelRateLimitResult {
	if isRequestScopedAntigravity429(statusCode, body) {
		logger.LegacyPrintf("service.antigravity_gateway", "%s status=%d bare_429_cooldown_skipped account=%d (after retry loop)", prefix, statusCode, account.ID)
		return nil
	}
	return s.handleUpstreamError(ctx, prefix, account, statusCode, headers, body, requestedModel, groupID, sessionHash, isStickySession)
}
