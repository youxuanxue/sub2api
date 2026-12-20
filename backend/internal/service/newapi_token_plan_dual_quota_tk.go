package service

import (
	"context"
	"log/slog"
	"math"
	"sort"
	"strings"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/pkg/usagestats"
)

const (
	tokenPlanFamilyVolcEngine   = "volcengine"
	tokenPlanFamilyAliBailian   = "aliyun_bailian"
	tokenPlanFamilyBaiduQianfan = "baidu_qianfan"
	tokenPlanFamilyMiniMax      = "minimax"

	newAPICalibrated5hTokensExtraKey      = "newapi_calibrated_5h_tokens"
	newAPICalibrated7dTokensExtraKey      = "newapi_calibrated_7d_tokens"
	newAPICalibratedMonthlyTokensExtraKey = "newapi_calibrated_monthly_tokens"

	newAPICalibrated5hRequestsExtraKey      = "newapi_calibrated_5h_requests"
	newAPICalibrated7dRequestsExtraKey      = "newapi_calibrated_7d_requests"
	newAPICalibratedMonthlyRequestsExtraKey = "newapi_calibrated_monthly_requests"

	newAPICalibratedAtExtraKey = "newapi_calibrated_at"

	tokenPlanMonthlyStatsCacheTTL = 90 * time.Second
	tokenPlanPeerCapsCacheTTL     = 120 * time.Second
	tokenPlanMaxEstimatedRatio    = 0.99
	tokenPlanCalibrationEMAAlpha  = 0.7
)

// tokenPlanWindowUsageReader is the narrow repository contract needed by the
// 429 self-calibration hook (satisfied by UsageLogRepository).
type tokenPlanWindowUsageReader interface {
	GetAccountWindowStats(ctx context.Context, accountID int64, startTime time.Time) (*usagestats.AccountStats, error)
}

type tokenPlanWindowCaps struct {
	FiveHour float64
	SevenDay float64
	Monthly  float64
}

type tokenPlanMonthlyStatsCacheEntry struct {
	tokens     int64
	monthStart time.Time
	timestamp  time.Time
}

type tokenPlanPeerCapsCacheState struct {
	byFamily  map[string]tokenPlanWindowCaps
	timestamp time.Time
}

var defaultTokenPlanBaselineCapsByFamily = map[string]tokenPlanWindowCaps{
	// 2026-12-20 cn-prod live 429-calibrated averages: 5h=13.0M, monthly=325.0M.
	tokenPlanFamilyVolcEngine: {
		FiveHour: 13_000_000,
		SevenDay: 100_000_000,
		Monthly:  325_000_000,
	},
	// 2026-12-20 cn-prod live alignment: ali-token-plan-29 served 472.1M tokens
	// while official Bailian Pro console showed 31.3% used (~1.5B/month).
	tokenPlanFamilyAliBailian: {
		FiveHour: 50_000_000,
		SevenDay: 1_000_000_000,
		Monthly:  1_500_000_000,
	},
	tokenPlanFamilyBaiduQianfan: {
		FiveHour: 4_000_000,
		SevenDay: 25_000_000,
		Monthly:  60_000_000,
	},
	tokenPlanFamilyMiniMax: {
		FiveHour: 5_000_000,
		SevenDay: 35_000_000,
		Monthly:  100_000_000,
	},
}

// domesticTokenPlanFamily classifies a NewAPI account into one of the four
// domestic Token Plan families (Volcengine, Aliyun Bailian, Baidu Qianfan,
// MiniMax). Returns "" for non-Token-Plan NewAPI accounts (Vertex, PAYG, etc.).
func domesticTokenPlanFamily(account *Account) string {
	if account == nil || account.Platform != PlatformNewAPI {
		return ""
	}
	if isNewAPIVolcTokenPlanAccount(account) {
		return tokenPlanFamilyVolcEngine
	}
	if isNewAPIAliTokenPlanAccount(account) || isAliBailianTokenPlanBaseURL(newAPIAccountRawBaseURL(account)) {
		return tokenPlanFamilyAliBailian
	}
	if isNewAPIQianfanTokenPlanAccount(account) || isBaiduQianfanTokenPlanBaseURL(newAPIAccountRawBaseURL(account)) {
		return tokenPlanFamilyBaiduQianfan
	}
	if isNewAPIMiniMaxTokenPlanAccount(account) {
		return tokenPlanFamilyMiniMax
	}
	return ""
}

func isDomesticTokenPlanAccount(account *Account) bool {
	return domesticTokenPlanFamily(account) != ""
}

func isAliBailianTokenPlanBaseURL(raw string) bool {
	lower := strings.ToLower(strings.TrimSpace(raw))
	return strings.Contains(lower, "token-plan.") && strings.Contains(lower, ".aliyuncs.com")
}

func isBaiduQianfanTokenPlanBaseURL(raw string) bool {
	lower := strings.ToLower(strings.TrimSpace(raw))
	return strings.Contains(lower, "qianfan.baidubce.com/v2/tokenplan") ||
		strings.Contains(lower, "qianfan.baidubce.com/anthropic/tokenplan")
}

// tkCurrentMonthWindowStart returns the start of the current natural month in
// Beijing time (00:00:00 +08:00), aligned with tkMonthlyQuotaCalendarResetAt.
func tkCurrentMonthWindowStart(now time.Time) time.Time {
	beijing := now.In(time.FixedZone("CST", 8*60*60))
	return time.Date(beijing.Year(), beijing.Month(), 1, 0, 0, 0, 0, beijing.Location()).UTC()
}

func tokenPlanCalibrationKeysAndStart(window string, now time.Time) (tokensKey, requestsKey string, start time.Time, ok bool) {
	switch window {
	case "5h":
		return newAPICalibrated5hTokensExtraKey, newAPICalibrated5hRequestsExtraKey, now.Add(-5 * time.Hour), true
	case "7d", "weekly":
		return newAPICalibrated7dTokensExtraKey, newAPICalibrated7dRequestsExtraKey, now.Add(-7 * 24 * time.Hour), true
	case "monthly":
		return newAPICalibratedMonthlyTokensExtraKey, newAPICalibratedMonthlyRequestsExtraKey, tkCurrentMonthWindowStart(now), true
	default:
		return "", "", time.Time{}, false
	}
}

// calibrateDomesticTokenPlanCapFrom429 queries rolling window token consumption
// from usage_logs when a domestic Token Plan account hits a recoverable window
// 429, returning Extra updates that self-calibrate the account's token cap via EMA.
func calibrateDomesticTokenPlanCapFrom429(
	ctx context.Context,
	usageRepo tokenPlanWindowUsageReader,
	account *Account,
	window string,
	now time.Time,
) map[string]any {
	if usageRepo == nil || !isDomesticTokenPlanAccount(account) || account.ID <= 0 {
		return nil
	}
	tokensKey, requestsKey, startTime, ok := tokenPlanCalibrationKeysAndStart(window, now)
	if !ok {
		return nil
	}
	stats, err := usageRepo.GetAccountWindowStats(ctx, account.ID, startTime)
	if err != nil {
		slog.Warn("newapi_token_plan_429_calibration_query_failed",
			"account_id", account.ID, "window", window, "error", err)
		return nil
	}
	if stats == nil || stats.Tokens <= 0 {
		return nil
	}

	observed := float64(stats.Tokens)
	calibrated := observed
	if account.Extra != nil {
		if prev := parseExtraFloat64(account.Extra[tokensKey]); prev > 0 {
			calibrated = math.Round(tokenPlanCalibrationEMAAlpha*observed + (1.0-tokenPlanCalibrationEMAAlpha)*prev)
		}
	}
	if calibrated < 1 {
		calibrated = observed
	}

	return map[string]any{
		tokensKey:                  calibrated,
		requestsKey:                float64(stats.Requests),
		newAPICalibratedAtExtraKey: now.UTC().Format(time.RFC3339Nano),
	}
}

func hasFreshOfficialNewAPISnapshot(account *Account, now time.Time) bool {
	if account == nil || account.Extra == nil {
		return false
	}
	src, _ := account.Extra[newAPIQuotaSourceExtraKey].(string)
	isMiniMaxObserved := isNewAPIMiniMaxTokenPlanAccount(account) &&
		parseExtraFloat64(account.Extra[newAPIUsageWindowObservedExtraKey]) > 0 &&
		src != QuotaSourceEstimated
	if src != QuotaSourceOfficial && !isMiniMaxObserved {
		return false
	}

	// Check whether at least one official window was sampled within the fresh TTL
	// or carries a valid future reset timestamp when sampled_at is omitted.
	hasAnySampled := false
	for _, spec := range []struct {
		utilKey    string
		resetKey   string
		sampledKey string
	}{
		{newAPIFiveHourUtilExtraKey, newAPIFiveHourResetExtraKey, newAPIFiveHourSampledExtraKey},
		{newAPISevenDayUtilExtraKey, newAPISevenDayResetExtraKey, newAPISevenDaySampledExtraKey},
		{newAPIWeeklyUtilExtraKey, newAPIWeeklyResetExtraKey, newAPIWeeklySampledExtraKey},
		{newAPIMonthlyUtilExtraKey, newAPIMonthlyResetExtraKey, newAPIMonthlySampledExtraKey},
	} {
		if ts := parseExtraSampledAt(account.Extra[spec.sampledKey]); ts != nil {
			hasAnySampled = true
			if now.Sub(*ts) <= volcControlPlaneFreshTTL {
				resetRaw := parseExtraFloat64(account.Extra[spec.resetKey])
				if resetRaw <= 0 || time.Unix(int64(resetRaw), 0).After(now) {
					return true
				}
			}
		}
	}
	if hasAnySampled {
		return false
	}

	for _, pair := range [][2]string{
		{newAPIFiveHourUtilExtraKey, newAPIFiveHourResetExtraKey},
		{newAPISevenDayUtilExtraKey, newAPISevenDayResetExtraKey},
		{newAPIWeeklyUtilExtraKey, newAPIWeeklyResetExtraKey},
		{newAPIMonthlyUtilExtraKey, newAPIMonthlyResetExtraKey},
	} {
		resetRaw := parseExtraFloat64(account.Extra[pair[1]])
		if resetRaw > 0 && time.Unix(int64(resetRaw), 0).After(now) {
			return true
		}
		if resetRaw <= 0 && account.Extra[pair[0]] != nil && parseExtraFloat64(account.Extra[newAPIUsageWindowObservedExtraKey]) > 0 {
			return true
		}
	}
	return false
}

// applyNewAPIDualTrackQuotaActive runs Track A (throttled Volcengine OpenAPI V4
// probe when volc_ak/volc_sk are configured, failing open on error) followed by
// Track B (usage_logs + 429 cap self-calibration estimation).
func (s *AccountUsageService) applyNewAPIDualTrackQuotaActive(ctx context.Context, account *Account, usage *UsageInfo, force bool) {
	if account == nil || usage == nil || account.Platform != PlatformNewAPI {
		return
	}
	now := time.Now()
	s.maybeRefreshVolcControlPlaneQuota(ctx, account, now, force)
	// Re-apply Extra snapshot in case Track A just refreshed official quota values.
	applyNewAPIUsageWindowSnapshot(account, usage)
	s.applyNewAPIDualTrackQuotaForSingle(ctx, account, usage, now)
}

// applyNewAPIDualTrackQuotaPassive applies persisted Track A official snapshots
// or Track B local estimation without making external HTTP calls.
func (s *AccountUsageService) applyNewAPIDualTrackQuotaPassive(ctx context.Context, account *Account, usage *UsageInfo) {
	if account == nil || usage == nil || account.Platform != PlatformNewAPI {
		return
	}
	s.applyNewAPIDualTrackQuotaForSingle(ctx, account, usage, time.Now())
}

func (s *AccountUsageService) applyNewAPIDualTrackQuotaForSingle(ctx context.Context, account *Account, usage *UsageInfo, now time.Time) {
	if !isDomesticTokenPlanAccount(account) {
		return
	}
	if hasFreshOfficialNewAPISnapshot(account, now) {
		tagOfficialDomesticTokenPlanUsage(usage, now)
		return
	}
	if s == nil || s.usageLogRepo == nil {
		tagLocked429DimensionsAsEstimated(usage)
		return
	}
	monthlyMap := s.loadTokenPlanMonthlyWindowStatsForPassive(ctx, []*Account{account})
	peerCaps := s.resolveTokenPlanPeerMedianCaps(ctx, []*Account{account}, now)
	s.applyNewAPIDualTrackQuotaBatch(account, usage, monthlyMap, peerCaps, now)
}

func (s *AccountUsageService) loadTokenPlanMonthlyWindowStatsForPassive(ctx context.Context, accounts []*Account) map[int64]int64 {
	result := make(map[int64]int64)
	if s == nil || s.usageLogRepo == nil || len(accounts) == 0 {
		return result
	}
	now := time.Now()
	monthStart := tkCurrentMonthWindowStart(now)

	missingIDs := make([]int64, 0, len(accounts))
	seen := make(map[int64]struct{}, len(accounts))
	for _, acc := range accounts {
		if acc == nil || acc.ID <= 0 || !isDomesticTokenPlanAccount(acc) {
			continue
		}
		if hasFreshOfficialNewAPISnapshot(acc, now) {
			continue
		}
		if _, dup := seen[acc.ID]; dup {
			continue
		}
		seen[acc.ID] = struct{}{}

		if s.cache != nil {
			if raw, ok := s.cache.tokenPlanMonthlyCache.Load(acc.ID); ok {
				if entry, ok := raw.(tokenPlanMonthlyStatsCacheEntry); ok &&
					entry.monthStart.Equal(monthStart) &&
					now.Sub(entry.timestamp) < tokenPlanMonthlyStatsCacheTTL {
					result[acc.ID] = entry.tokens
					continue
				}
			}
		}
		missingIDs = append(missingIDs, acc.ID)
	}
	if len(missingIDs) == 0 {
		return result
	}

	storeEntry := func(id, tokens int64) {
		result[id] = tokens
		if s.cache != nil {
			s.cache.tokenPlanMonthlyCache.Store(id, tokenPlanMonthlyStatsCacheEntry{
				tokens:     tokens,
				monthStart: monthStart,
				timestamp:  now,
			})
		}
	}

	if batchReader, ok := s.usageLogRepo.(accountWindowStatsBatchReader); ok {
		statsByAccount, err := batchReader.GetAccountWindowStatsBatch(ctx, missingIDs, monthStart)
		if err == nil {
			for _, id := range missingIDs {
				var tok int64
				if st := statsByAccount[id]; st != nil {
					tok = st.Tokens
				}
				storeEntry(id, tok)
			}
			return result
		}
	}

	for _, id := range missingIDs {
		var tok int64
		if st, err := s.usageLogRepo.GetAccountWindowStats(ctx, id, monthStart); err == nil && st != nil {
			tok = st.Tokens
		}
		storeEntry(id, tok)
	}
	return result
}

// tokenPlanPeerAccountReader is an optional lightweight repository contract
// implemented by accountRepository so peer median cap resolution neither
// hydrates full account relations nor touches embedded-nil test stubs.
type tokenPlanPeerAccountReader interface {
	ListNewAPIPeerAccountsForCalibration(ctx context.Context) ([]Account, error)
}

func (s *AccountUsageService) resolveTokenPlanPeerMedianCaps(ctx context.Context, batchAccounts []*Account, now time.Time) map[string]tokenPlanWindowCaps {
	hasDomesticCandidate := false
	for _, acc := range batchAccounts {
		if isDomesticTokenPlanAccount(acc) && !hasFreshOfficialNewAPISnapshot(acc, now) {
			hasDomesticCandidate = true
			break
		}
	}
	if !hasDomesticCandidate {
		return nil
	}

	var peerReader tokenPlanPeerAccountReader
	if s != nil && s.accountRepo != nil {
		peerReader, _ = s.accountRepo.(tokenPlanPeerAccountReader)
	}

	if s != nil && s.cache != nil && peerReader != nil {
		s.cache.tokenPlanPeerCapsMu.Lock()
		cached := s.cache.tokenPlanPeerCaps
		s.cache.tokenPlanPeerCapsMu.Unlock()
		if cached != nil && now.Sub(cached.timestamp) < tokenPlanPeerCapsCacheTTL {
			if len(batchAccounts) <= 1 {
				return cached.byFamily
			}
			// Merge any fresh in-batch calibrations on top of the cached peer map.
			merged := make(map[string]tokenPlanWindowCaps, len(cached.byFamily)+1)
			for k, v := range cached.byFamily {
				merged[k] = v
			}
			for fam, caps := range computeTokenPlanPeerMedianCaps(batchAccounts) {
				cur := merged[fam]
				if cur.FiveHour <= 0 {
					cur.FiveHour = caps.FiveHour
				}
				if cur.SevenDay <= 0 {
					cur.SevenDay = caps.SevenDay
				}
				if cur.Monthly <= 0 {
					cur.Monthly = caps.Monthly
				}
				merged[fam] = cur
			}
			return merged
		}
	}

	var allAccounts []*Account
	seenIDs := make(map[int64]struct{}, len(batchAccounts))
	for _, acc := range batchAccounts {
		if acc == nil {
			continue
		}
		if acc.ID > 0 {
			seenIDs[acc.ID] = struct{}{}
		}
		allAccounts = append(allAccounts, acc)
	}
	if peerReader != nil {
		if listed, err := peerReader.ListNewAPIPeerAccountsForCalibration(ctx); err == nil {
			for i := range listed {
				acc := &listed[i]
				if acc.ID > 0 {
					if _, exists := seenIDs[acc.ID]; exists {
						continue
					}
					seenIDs[acc.ID] = struct{}{}
				}
				allAccounts = append(allAccounts, acc)
			}
		}
	}

	byFamily := computeTokenPlanPeerMedianCaps(allAccounts)
	if s != nil && s.cache != nil && peerReader != nil {
		s.cache.tokenPlanPeerCapsMu.Lock()
		s.cache.tokenPlanPeerCaps = &tokenPlanPeerCapsCacheState{
			byFamily:  byFamily,
			timestamp: now,
		}
		s.cache.tokenPlanPeerCapsMu.Unlock()
	}
	return byFamily
}

func computeTokenPlanPeerMedianCaps(accounts []*Account) map[string]tokenPlanWindowCaps {
	type samples struct {
		fiveHour []float64
		sevenDay []float64
		monthly  []float64
	}
	byFam := make(map[string]*samples)
	for _, acc := range accounts {
		fam := domesticTokenPlanFamily(acc)
		if fam == "" || acc.Extra == nil {
			continue
		}
		bucket := byFam[fam]
		if bucket == nil {
			bucket = &samples{}
			byFam[fam] = bucket
		}
		if v := parseExtraFloat64(acc.Extra[newAPICalibrated5hTokensExtraKey]); v > 0 {
			bucket.fiveHour = append(bucket.fiveHour, v)
		}
		if v := parseExtraFloat64(acc.Extra[newAPICalibrated7dTokensExtraKey]); v > 0 {
			bucket.sevenDay = append(bucket.sevenDay, v)
		}
		if v := parseExtraFloat64(acc.Extra[newAPICalibratedMonthlyTokensExtraKey]); v > 0 {
			bucket.monthly = append(bucket.monthly, v)
		}
	}

	out := make(map[string]tokenPlanWindowCaps, len(byFam))
	for fam, bucket := range byFam {
		out[fam] = tokenPlanWindowCaps{
			FiveHour: medianPositiveFloat64(bucket.fiveHour),
			SevenDay: medianPositiveFloat64(bucket.sevenDay),
			Monthly:  medianPositiveFloat64(bucket.monthly),
		}
	}
	return out
}

func medianPositiveFloat64(vals []float64) float64 {
	if len(vals) == 0 {
		return 0
	}
	cp := append([]float64(nil), vals...)
	sort.Float64s(cp)
	mid := len(cp) / 2
	if len(cp)%2 == 1 {
		return cp[mid]
	}
	return math.Round((cp[mid-1] + cp[mid]) / 2.0)
}

func resolveEffectiveTokenPlanCap(account *Account, family, window string, peerCaps map[string]tokenPlanWindowCaps) float64 {
	var ownKey string
	switch window {
	case "5h":
		ownKey = newAPICalibrated5hTokensExtraKey
	case "7d":
		ownKey = newAPICalibrated7dTokensExtraKey
	case "monthly":
		ownKey = newAPICalibratedMonthlyTokensExtraKey
	}
	if account != nil && account.Extra != nil && ownKey != "" {
		if own := parseExtraFloat64(account.Extra[ownKey]); own > 0 {
			return own
		}
	}
	if peer, ok := peerCaps[family]; ok {
		switch window {
		case "5h":
			if peer.FiveHour > 0 {
				return peer.FiveHour
			}
		case "7d":
			if peer.SevenDay > 0 {
				return peer.SevenDay
			}
		case "monthly":
			if peer.Monthly > 0 {
				return peer.Monthly
			}
		}
	}
	base := defaultTokenPlanBaselineCapsByFamily[family]
	switch window {
	case "5h":
		return base.FiveHour
	case "7d":
		return base.SevenDay
	case "monthly":
		return base.Monthly
	default:
		return 0
	}
}

func (s *AccountUsageService) applyNewAPIDualTrackQuotaBatch(
	account *Account,
	usage *UsageInfo,
	monthlyTokensByAccount map[int64]int64,
	peerCaps map[string]tokenPlanWindowCaps,
	now time.Time,
) {
	family := domesticTokenPlanFamily(account)
	if family == "" || usage == nil {
		return
	}
	if hasFreshOfficialNewAPISnapshot(account, now) {
		tagOfficialDomesticTokenPlanUsage(usage, now)
		return
	}
	if s == nil || s.usageLogRepo == nil {
		tagLocked429DimensionsAsEstimated(usage)
		return
	}

	if usage.UpstreamQuota == nil {
		usage.UpstreamQuota = baseUpstreamQuota(PlatformNewAPI, usage, QuotaSourceEstimated)
	}

	var fiveHourTokens, sevenDayTokens int64
	if usage.FiveHour != nil && usage.FiveHour.WindowStats != nil {
		fiveHourTokens = usage.FiveHour.WindowStats.Tokens
	}
	if usage.SevenDay != nil && usage.SevenDay.WindowStats != nil {
		sevenDayTokens = usage.SevenDay.WindowStats.Tokens
	}
	monthlyTokens := monthlyTokensByAccount[account.ID]

	any429Locked := hasActiveModelWindowDimension(usage, now)

	applyEstimatedOrLocked := func(
		window string,
		tokens int64,
		dimKey string,
		dimLabel string,
		dimWindow string,
		progress **UsageProgress,
		legacyKeys ...string,
	) {
		// Preserve active 100% 429 locks until reset_at rolls over.
		if existingDim := findActiveLockedDimension(usage, now, append([]string{dimKey}, legacyKeys...)...); existingDim != nil {
			any429Locked = true
			if existingDim.Source == "" {
				existingDim.Source = QuotaSourceEstimated
			}
			if progress != nil && *progress != nil {
				(*progress).Source = existingDim.Source
				(*progress).UtilizationUnknown = false
			}
			return
		}

		capTokens := resolveEffectiveTokenPlanCap(account, family, window, peerCaps)
		if capTokens <= 0 {
			return
		}
		ratio := float64(tokens) / capTokens
		if ratio < 0 {
			ratio = 0
		}
		if ratio > tokenPlanMaxEstimatedRatio {
			ratio = tokenPlanMaxEstimatedRatio
		}
		pct := math.Round(ratio*10000) / 100

		used := float64(tokens)
		limit := capTokens
		remaining := limit - used
		if remaining < 0 {
			remaining = 0
		}

		if progress != nil {
			if *progress == nil {
				*progress = &UsageProgress{}
			}
			(*progress).Utilization = pct
			(*progress).UtilizationUnknown = false
			(*progress).Source = QuotaSourceEstimated
			(*progress).ResetsAt = nil
			(*progress).RemainingSeconds = 0
		}

		upsertEstimatedQuotaDimension(usage, UpstreamQuotaDimension{
			Key:         dimKey,
			Label:       dimLabel,
			Unit:        "percent",
			Window:      dimWindow,
			Source:      QuotaSourceEstimated,
			Used:        &used,
			Limit:       &limit,
			Remaining:   &remaining,
			Utilization: &pct,
		})
	}

	applyEstimatedOrLocked("5h", fiveHourTokens, newAPIUpstreamFiveHourKey, "5h", "5h", &usage.FiveHour)
	applyEstimatedOrLocked("7d", sevenDayTokens, newAPIUpstreamSevenDayKey, "7d", "7d", &usage.SevenDay, newAPIUpstreamWeeklyKey)
	applyEstimatedOrLocked("monthly", monthlyTokens, newAPIUpstreamMonthlyKey, "Monthly", "1mo", nil)

	tagLocked429DimensionsAsEstimated(usage)

	if any429Locked {
		usage.UpstreamQuota.State = "degraded"
		usage.UpstreamQuota.ErrorCode = "rate_limited"
		usage.UpstreamQuota.StatusCode = 429
	} else {
		usage.UpstreamQuota.State = "observed"
		usage.UpstreamQuota.Source = QuotaSourceEstimated
		usage.UpstreamQuota.ErrorCode = ""
		usage.UpstreamQuota.StatusCode = 0
	}
}

func findActiveLockedDimension(usage *UsageInfo, now time.Time, keys ...string) *UpstreamQuotaDimension {
	if usage == nil || usage.UpstreamQuota == nil {
		return nil
	}
	keySet := make(map[string]struct{}, len(keys))
	for _, k := range keys {
		keySet[k] = struct{}{}
	}
	for i := range usage.UpstreamQuota.Dimensions {
		d := &usage.UpstreamQuota.Dimensions[i]
		if _, ok := keySet[d.Key]; !ok {
			continue
		}
		if d.Utilization != nil && *d.Utilization >= 99.9 && d.ResetsAt != nil && d.ResetsAt.After(now) {
			return d
		}
	}
	return nil
}

func hasActiveModelWindowDimension(usage *UsageInfo, now time.Time) bool {
	if usage == nil || usage.UpstreamQuota == nil {
		return false
	}
	for i := range usage.UpstreamQuota.Dimensions {
		d := &usage.UpstreamQuota.Dimensions[i]
		if strings.Contains(d.Key, ":") && d.ResetsAt != nil && d.ResetsAt.After(now) {
			return true
		}
	}
	return false
}

func upsertEstimatedQuotaDimension(usage *UsageInfo, dim UpstreamQuotaDimension) {
	if usage == nil || usage.UpstreamQuota == nil {
		return
	}
	for i := range usage.UpstreamQuota.Dimensions {
		if usage.UpstreamQuota.Dimensions[i].Key == dim.Key {
			usage.UpstreamQuota.Dimensions[i] = dim
			return
		}
	}
	usage.UpstreamQuota.Dimensions = append(usage.UpstreamQuota.Dimensions, dim)
}

func tagOfficialDomesticTokenPlanUsage(usage *UsageInfo, now time.Time) {
	if usage == nil {
		return
	}
	if usage.FiveHour != nil && !usage.FiveHour.UtilizationUnknown {
		usage.FiveHour.Source = QuotaSourceOfficial
	}
	if usage.SevenDay != nil && !usage.SevenDay.UtilizationUnknown {
		usage.SevenDay.Source = QuotaSourceOfficial
	}
	if usage.UpstreamQuota == nil {
		return
	}
	any429Locked := false
	for i := range usage.UpstreamQuota.Dimensions {
		d := &usage.UpstreamQuota.Dimensions[i]
		if strings.Contains(d.Key, ":") {
			any429Locked = true
			if d.Source == "" {
				d.Source = QuotaSourceOfficial
			}
			continue
		}
		d.Source = QuotaSourceOfficial
		if d.Utilization != nil && *d.Utilization >= 99.9 && d.ResetsAt != nil && d.ResetsAt.After(now) {
			any429Locked = true
		}
	}
	usage.UpstreamQuota.Source = QuotaSourceOfficial
	if any429Locked {
		usage.UpstreamQuota.State = "degraded"
		usage.UpstreamQuota.ErrorCode = "rate_limited"
		usage.UpstreamQuota.StatusCode = 429
	} else if len(usage.UpstreamQuota.Dimensions) > 0 {
		usage.UpstreamQuota.State = "observed"
		usage.UpstreamQuota.ErrorCode = ""
		usage.UpstreamQuota.StatusCode = 0
	}
}

func tagLocked429DimensionsAsEstimated(usage *UsageInfo) {
	if usage == nil || usage.UpstreamQuota == nil {
		return
	}
	for i := range usage.UpstreamQuota.Dimensions {
		if usage.UpstreamQuota.Dimensions[i].Source == "" {
			usage.UpstreamQuota.Dimensions[i].Source = QuotaSourceEstimated
		}
	}
	if usage.FiveHour != nil && !usage.FiveHour.UtilizationUnknown && usage.FiveHour.Source == "" {
		usage.FiveHour.Source = QuotaSourceEstimated
	}
	if usage.SevenDay != nil && !usage.SevenDay.UtilizationUnknown && usage.SevenDay.Source == "" {
		usage.SevenDay.Source = QuotaSourceEstimated
	}
}
