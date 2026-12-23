package service

import (
	"context"
	"strconv"
	"strings"
	"sync/atomic"
	"time"

	"golang.org/x/sync/singleflight"
)

const (
	// SettingKeyGatewayCapacityWaitTimeoutMS caps how long a request waits for a
	// busy user/account concurrency slot before returning HTTP 429 + Retry-After.
	// Semantics:
	//   - missing/empty: default 2500ms cap (prevents 30s/45s/120s hangs)
	//   - "0": instant fail-fast 429 (skip wait queue completely)
	//   - negative (e.g. "-1"): disabled / legacy 30s/45s/120s wait rollback
	//   - positive integer N (clamped 1..120000): wait at most min(base, N ms)
	SettingKeyGatewayCapacityWaitTimeoutMS = "gateway_capacity_wait_timeout_ms"

	tkDefaultGatewayCapacityWaitTimeout = 2500 * time.Millisecond
	tkMaxGatewayCapacityWaitTimeoutMS   = 120000
	tkGatewayCapacityWaitCacheTTL       = 60 * time.Second
	tkGatewayCapacityWaitErrorTTL       = 5 * time.Second
	tkGatewayCapacityWaitDBTimeout      = 5 * time.Second
)

type tkDurationOptCacheEntry struct {
	duration  time.Duration
	override  bool
	expiresAt int64
}

var (
	tkGatewayCapacityWaitCache atomic.Value // *tkDurationOptCacheEntry
	tkGatewayCapacityWaitSF    singleflight.Group
)

// GetGatewayCapacityWaitTimeout returns the runtime cap for concurrency-slot
// waiting. When settingService or settingRepo is nil (e.g. legacy unit tests),
// it returns (0, false) so explicit test timeouts remain unchanged.
func (s *SettingService) GetGatewayCapacityWaitTimeout(ctx context.Context) (time.Duration, bool) {
	if s == nil || s.settingRepo == nil {
		return 0, false
	}
	now := time.Now().UnixNano()
	if raw := tkGatewayCapacityWaitCache.Load(); raw != nil {
		if entry, ok := raw.(*tkDurationOptCacheEntry); ok && entry != nil && entry.expiresAt > now {
			return entry.duration, entry.override
		}
	}
	v, _, _ := tkGatewayCapacityWaitSF.Do(SettingKeyGatewayCapacityWaitTimeoutMS, func() (any, error) {
		readCtx, cancel := context.WithTimeout(ctx, tkGatewayCapacityWaitDBTimeout)
		defer cancel()
		rawVal, err := s.settingRepo.GetValue(readCtx, SettingKeyGatewayCapacityWaitTimeoutMS)
		if err != nil {
			entry := &tkDurationOptCacheEntry{
				duration:  tkDefaultGatewayCapacityWaitTimeout,
				override:  true,
				expiresAt: time.Now().Add(tkGatewayCapacityWaitErrorTTL).UnixNano(),
			}
			tkGatewayCapacityWaitCache.Store(entry)
			return entry, nil
		}
		dur, ov := parseGatewayCapacityWaitTimeoutMS(rawVal)
		entry := &tkDurationOptCacheEntry{
			duration:  dur,
			override:  ov,
			expiresAt: time.Now().Add(tkGatewayCapacityWaitCacheTTL).UnixNano(),
		}
		tkGatewayCapacityWaitCache.Store(entry)
		return entry, nil
	})
	if entry, ok := v.(*tkDurationOptCacheEntry); ok && entry != nil {
		return entry.duration, entry.override
	}
	return tkDefaultGatewayCapacityWaitTimeout, true
}

func parseGatewayCapacityWaitTimeoutMS(raw string) (time.Duration, bool) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return tkDefaultGatewayCapacityWaitTimeout, true
	}
	ms, err := strconv.Atoi(trimmed)
	if err != nil {
		return tkDefaultGatewayCapacityWaitTimeout, true
	}
	if ms < 0 {
		return 0, false
	}
	if ms == 0 {
		return 0, true
	}
	if ms > tkMaxGatewayCapacityWaitTimeoutMS {
		ms = tkMaxGatewayCapacityWaitTimeoutMS
	}
	return time.Duration(ms) * time.Millisecond, true
}

// tkClampCapacityWaitTimeout applies the runtime capacity wait cap to a base
// wait timeout. Returns (effectiveTimeout, shouldWait).
func tkClampCapacityWaitTimeout(ctx context.Context, settingSvc *SettingService, base time.Duration) (time.Duration, bool) {
	capTimeout, hasOverride := settingSvc.GetGatewayCapacityWaitTimeout(ctx)
	if !hasOverride {
		return base, true
	}
	if capTimeout <= 0 {
		return 0, false
	}
	if base <= 0 || base > capTimeout {
		return capTimeout, true
	}
	return base, true
}

// SettingService exposes the service's setting provider for ConcurrencyHelper
// wiring without altering handler Wire constructors.
func (s *OpenAIGatewayService) SettingService() *SettingService {
	if s == nil {
		return nil
	}
	return s.settingService
}
