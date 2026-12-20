package service

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"errors"
	"io"
	"net"
	"strings"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/pkg/logger"
	"go.uber.org/zap"
)

const tkUsageBillingMaxApplyAttempts = 3

// tkUsageBillingRetryBackoff holds the delay before retry attempt i (0-indexed).
// Unexported so unit tests can override it to avoid sleeping.
var tkUsageBillingRetryBackoff = []time.Duration{
	100 * time.Millisecond,
	300 * time.Millisecond,
}

// tkApplyUsageBillingWithRetry executes the idempotent UsageBillingRepository.Apply
// call with bounded retries for transient database/connection errors.
//
// Because usage_billing_dedup(request_id, api_key_id) makes Apply transactionally
// idempotent, retrying transient Postgres blips (deadlocks, serialization failures,
// connection resets, per-attempt timeouts) recovers billable requests that would
// otherwise write usage_logs.actual_cost = 0 while total_cost > 0.
func tkApplyUsageBillingWithRetry(
	ctx context.Context,
	repo UsageBillingRepository,
	cmd *UsageBillingCommand,
) (*UsageBillingApplyResult, error) {
	var lastErr error
	for attempt := 0; attempt < tkUsageBillingMaxApplyAttempts; attempt++ {
		if attempt > 0 {
			backoff := tkUsageBillingRetryDelay(attempt - 1)
			if backoff > 0 {
				time.Sleep(backoff)
			}
		}
		applyCtx, cancelApply := detachedBillingContext(ctx)
		result, err := repo.Apply(applyCtx, cmd)
		cancelApply()
		if err == nil {
			if attempt > 0 {
				logger.L().Info("gateway_usage.billing_apply_retry_recovered",
					zap.String("component", "service.gateway"),
					zap.String("request_id", cmd.RequestID),
					zap.Int64("user_id", cmd.UserID),
					zap.String("model", cmd.Model),
					zap.Int("attempts", attempt+1),
				)
			}
			return result, nil
		}
		lastErr = err
		if !tkIsRetryableUsageBillingApplyError(err) {
			return nil, err
		}
	}
	logger.L().Warn("gateway_usage.billing_apply_failed_zero_actual_cost",
		zap.String("component", "service.gateway"),
		zap.String("request_id", cmd.RequestID),
		zap.Int64("user_id", cmd.UserID),
		zap.String("model", cmd.Model),
		zap.Float64("balance_cost", cmd.BalanceCost),
		zap.Float64("subscription_cost", cmd.SubscriptionCost),
		zap.Int("attempts", tkUsageBillingMaxApplyAttempts),
		zap.Error(lastErr),
	)
	return nil, lastErr
}

func tkUsageBillingRetryDelay(retryIndex int) time.Duration {
	if retryIndex < 0 || retryIndex >= len(tkUsageBillingRetryBackoff) {
		return 0
	}
	return tkUsageBillingRetryBackoff[retryIndex]
}

// tkIsRetryableUsageBillingApplyError reports whether a repo.Apply failure is a
// transient DB/network/concurrency error safe to retry against the idempotent
// usage_billing_dedup ledger. Domain/validation/conflict errors return false.
func tkIsRetryableUsageBillingApplyError(err error) bool {
	if err == nil {
		return false
	}
	if errors.Is(err, ErrUsageBillingRequestConflict) ||
		errors.Is(err, ErrUsageBillingRequestIDRequired) ||
		errors.Is(err, ErrSimpleModeKeyRateLimitBillingUnavailable) ||
		errors.Is(err, sql.ErrNoRows) {
		return false
	}
	if errors.Is(err, context.DeadlineExceeded) ||
		errors.Is(err, driver.ErrBadConn) ||
		errors.Is(err, io.EOF) ||
		errors.Is(err, io.ErrUnexpectedEOF) {
		return true
	}
	var netErr net.Error
	if errors.As(err, &netErr) {
		return true
	}
	msg := strings.ToLower(err.Error())
	for _, needle := range []string{
		"deadlock detected",
		"sqlstate 40p01",
		"could not serialize access",
		"sqlstate 40001",
		"canceling statement due to lock timeout",
		"sqlstate 55p03",
		"connection reset by peer",
		"connection refused",
		"broken pipe",
		"bad connection",
		"unexpected eof",
		"server closed the connection",
		"too many clients",
		"remaining connection slots",
		"sqlstate 57p01",
		"sqlstate 57p03",
	} {
		if strings.Contains(msg, needle) {
			return true
		}
	}
	return false
}
