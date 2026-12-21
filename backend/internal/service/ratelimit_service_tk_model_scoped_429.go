package service

import (
	"context"
	"log/slog"
	"strings"
	"time"
)

const (
	// tk429FallbackModelCooldownReason marks a short model-scoped cooldown
	// persisted by apply429FallbackRateLimit for bare 429s on PlatformOpenAI
	// and PlatformNewAPI. Using a dedicated bounded reason keeps diagnostics
	// attributable and lets OpenAI wire aliases match without widening to
	// account-wide RateLimitResetAt or whole-account runtime blocks.
	tk429FallbackModelCooldownReason = "429_fallback_model"
)

// tk429FallbackModelKey resolves the canonical/executed model key for bare 429
// fallback isolation. ProtocolExecutionPlan owns the mapped upstream model when
// present; otherwise fall back to the request/caller model context without
// re-applying wildcard mappings a second time.
func tk429FallbackModelKey(ctx context.Context, requestedModel ...string) string {
	return strings.TrimSpace(protocolExecutionResolvedModel(ctx, tempUnschedulableModel(ctx, requestedModel)))
}

// tkShouldUseModelScoped429Fallback reports whether a bare 429 (no authoritative
// account-wide reset timestamp) should cool only (account × model) instead of
// locking the entire account across unrelated models.
func tkShouldUseModelScoped429Fallback(ctx context.Context, account *Account, requestedModel ...string) bool {
	if account == nil {
		return false
	}
	if account.Platform != PlatformNewAPI && account.Platform != PlatformOpenAI {
		return false
	}
	return tk429FallbackModelKey(ctx, requestedModel...) != ""
}

// tkTryApply429FallbackModelScopedCooldown narrows a bare 429 fallback cooldown
// to (account × model) for PlatformOpenAI and PlatformNewAPI when the executed
// model is known. It persists via SetModelRateLimit and updates the in-memory
// account snapshot (copy-on-write) so immediate failover skips only the affected
// model while unrelated models remain schedulable.
//
// Returns true when model-scoped handling owns this 429 (caller MUST NOT call
// account-wide SetRateLimited or whole-account BlockAccountScheduling).
func (s *RateLimitService) tkTryApply429FallbackModelScopedCooldown(
	ctx context.Context,
	account *Account,
	reason string,
	resetAt time.Time,
	now time.Time,
	requestedModel ...string,
) bool {
	if s == nil || s.accountRepo == nil || !tkShouldUseModelScoped429Fallback(ctx, account, requestedModel...) {
		return false
	}
	modelKey := tk429FallbackModelKey(ctx, requestedModel...)
	if modelKey == "" {
		return false
	}
	// Preserve an already-active longer model cooldown (e.g., 30s OAuth pressure
	// cooldown or 5h/weekly usage window) instead of shortening it to the short
	// fallback duration. Allow 1s tolerance for RFC3339 second-granularity
	// truncation in setAccountModelRateLimitSnapshot.
	if existing := account.modelRateLimitResetAt(modelKey); existing != nil && !existing.Add(time.Second).Before(resetAt) {
		return true
	}
	if err := s.accountRepo.SetModelRateLimit(ctx, account.ID, modelKey, resetAt, tk429FallbackModelCooldownReason); err != nil {
		slog.Warn("rate_limit_429_fallback_model_set_failed",
			"account_id", account.ID,
			"platform", account.Platform,
			"model", modelKey,
			"reason", reason,
			"error", err)
		// Never widen a known model-scoped transient 429 into an account-wide
		// lock on a transient persistence failure.
		return true
	}
	setAccountModelRateLimitSnapshot(account, modelKey, resetAt, tk429FallbackModelCooldownReason, now)
	slog.Warn("rate_limit_429_fallback_model_used",
		"account_id", account.ID,
		"platform", account.Platform,
		"model", modelKey,
		"reason", reason,
		"using_default", resetAt.Sub(now).String())
	return true
}
