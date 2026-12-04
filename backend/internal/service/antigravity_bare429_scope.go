package service

import (
	"context"
	"net/http"

	"github.com/Wei-Shaw/sub2api/internal/pkg/logger"
	"github.com/gin-gonic/gin"
)

// Apply account cooldowns only when Google corroborates an account limit.
func (s *AntigravityGatewayService) handleUpstreamErrorAfterRetryLoop(
	ctx context.Context, c *gin.Context, prefix string, account *Account,
	statusCode int, headers http.Header, body []byte,
	requestedModel string,
	groupID int64, sessionHash string, isStickySession bool,
) *handleModelRateLimitResult {
	if statusCode == http.StatusTooManyRequests && !tkGoogle429CorroboratesAccountLimit(body) {
		logger.LegacyPrintf("service.antigravity_gateway", "%s status=%d bare_429_cooldown_skipped account=%d (after retry loop)", prefix, statusCode, account.ID)
		return nil
	}
	return s.handleUpstreamError(ctx, prefix, account, statusCode, headers, body, requestedModel, groupID, sessionHash, isStickySession)
}
