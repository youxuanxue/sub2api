package handler

import (
	"context"
	"errors"
	"net/http"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/service"

	"github.com/gin-gonic/gin"
	"go.uber.org/zap"
)

func (h *GatewayHandler) handleKiroContentFilteredError(c *gin.Context, err error) bool {
	var contentFilteredErr *service.KiroContentFilteredError
	if !errors.As(err, &contentFilteredErr) {
		return false
	}
	service.MarkOpsClientContentFiltered(c)
	h.errorResponse(c, http.StatusBadRequest, "invalid_request_error", service.KiroContentFilteredClientMessage())
	return true
}

// tkReleaseStickyAfterKiroContentFilter unpins the session after a content-filter
// outcome so the next request can select a different account. Other errors are
// ignored. The current request has already chosen its account and still returns
// without failover.
func (h *GatewayHandler) tkReleaseStickyAfterKiroContentFilter(c *gin.Context, reqLog *zap.Logger, groupID *int64, sessionKey string, accountID int64, err error) {
	var contentFilteredErr *service.KiroContentFilteredError
	if h == nil || h.gatewayService == nil || c == nil || c.Request == nil || !errors.As(err, &contentFilteredErr) {
		return
	}
	releaseCtx, cancel := context.WithTimeout(context.WithoutCancel(c.Request.Context()), 2*time.Second)
	defer cancel()
	released, releaseErr := h.gatewayService.ReleaseStickySessionAfterKiroContentFilter(releaseCtx, groupID, sessionKey, accountID)
	if reqLog == nil {
		return
	}
	if releaseErr != nil {
		reqLog.Warn("gateway.kiro_content_filter_sticky_release_failed",
			zap.Int64("account_id", accountID),
			zap.Error(releaseErr),
		)
		return
	}
	if !released {
		return
	}
	reqLog.Info("gateway.kiro_content_filter_sticky_released",
		zap.Int64("account_id", accountID),
	)
}

// tkHandleMessagesNonFailoverForwardError handles Messages-path forward errors that
// must return immediately without failover (Kiro content-filter / invalid model /
// invalid request + TK canonical ingress UA reject).
func (h *GatewayHandler) tkHandleMessagesNonFailoverForwardError(c *gin.Context, err error) bool {
	if h.handleKiroContentFilteredError(c, err) {
		return true
	}

	// Kiro upstream rejected the model (HTTP 400 INVALID_MODEL_ID):
	// return 400 immediately with a clear message, no failover (every
	// Kiro account rejects the same unknown model identically).
	var kiroInvalidModelErr *service.KiroInvalidModelError
	if errors.As(err, &kiroInvalidModelErr) {
		h.errorResponse(c, http.StatusBadRequest, "invalid_request_error", kiroInvalidModelErr.ClientMessage())
		return true
	}

	var kiroInvalidRequestErr *service.KiroInvalidRequestError
	if errors.As(err, &kiroInvalidRequestErr) {
		status := kiroInvalidRequestErr.ClientStatusCode()
		// The public copy drops byte counts, truncation state and the supplier
		// name; keep the full oversize detail for ops before writing it. Gate on
		// the error's own classification, not on the public status: a local
		// context overflow now ships as 400, so a status check would silently
		// stop annotating exactly the case that carries the size diagnostics.
		if kiroInvalidRequestErr.ContextOverflow || status == http.StatusRequestEntityTooLarge {
			service.TkAnnotateRequestTooLargeOps(c, status, kiroInvalidRequestErr.Message)
		}
		h.errorResponse(c, status, kiroInvalidRequestErr.ClientErrorType(), kiroInvalidRequestErr.ClientMessage())
		return true
	}

	// TK canonical-OAuth ingress UA reject: 403 immediately, no failover.
	// Local policy denial, not account/provider health — mark it
	// business-limited so strict-mode canary reject volume stays out of
	// error-rate dashboards (mirrors the BetaBlockedError branch above).
	// See gateway_service_tk_canonical_oauth_guard.go.
	var canonicalUARejectErr *service.CanonicalIngressUARejectedError
	if errors.As(err, &canonicalUARejectErr) {
		service.MarkOpsClientPolicyDenied(c, service.OpsClientPolicyDeniedReasonLocalPolicyDenied)
		h.errorResponse(c, http.StatusForbidden, "permission_error", canonicalUARejectErr.Error())
		return true
	}

	return false
}

func (h *GatewayHandler) tkConsumeKiroSessionRecovery(ctx context.Context, reqLog *zap.Logger, platform string, groupID *int64, sessionKey string) int64 {
	// Recovery markers are written only by Kiro CF / post-output disconnect paths.
	// Do not gate on the billing-group platform: mixed Claude groups still schedule
	// Kiro accounts and must consume the one-shot exclusion.
	_ = platform
	if sessionKey == "" || h == nil || h.gatewayService == nil {
		return 0
	}
	recoveryExcludedAccountID, recoveryErr := h.gatewayService.ConsumeKiroSessionRecovery(ctx, groupID, sessionKey)
	if recoveryErr != nil {
		if reqLog != nil {
			reqLog.Warn("gateway.kiro_session_recovery_consume_failed", zap.Error(recoveryErr))
		}
		return 0
	}
	if recoveryExcludedAccountID > 0 && reqLog != nil {
		reqLog.Warn("gateway.kiro_session_recovery_excluding_account",
			zap.Int64("account_id", recoveryExcludedAccountID),
		)
	}
	return recoveryExcludedAccountID
}

func tkSeedFailoverExcludedAccount(fs *FailoverState, excludedID *int64) {
	if fs == nil || excludedID == nil || *excludedID <= 0 {
		return
	}
	fs.FailedAccountIDs[*excludedID] = struct{}{}
	*excludedID = 0
}

func (h *GatewayHandler) tkRememberKiroSessionRecoveryOnDisconnect(c *gin.Context, reqLog *zap.Logger, groupID *int64, sessionKey string, accountID int64, err error) {
	if !service.IsKiroPostOutputStreamDisconnect(err) || sessionKey == "" {
		return
	}
	recoveryCtx, cancelRecovery := context.WithTimeout(context.WithoutCancel(c.Request.Context()), 2*time.Second)
	recoveryErr := h.gatewayService.RememberKiroSessionRecovery(recoveryCtx, groupID, sessionKey, accountID)
	cancelRecovery()
	if recoveryErr != nil {
		reqLog.Warn("gateway.kiro_session_recovery_record_failed",
			zap.Int64("account_id", accountID),
			zap.Error(recoveryErr),
		)
	} else {
		reqLog.Warn("gateway.kiro_session_recovery_recorded",
			zap.Int64("account_id", accountID),
		)
	}
}
