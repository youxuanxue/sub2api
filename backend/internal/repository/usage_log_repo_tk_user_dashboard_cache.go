package repository

import (
	"context"
	"sort"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/pkg/usagestats"
)

const (
	userDashboardHistCacheTTL     = 6 * time.Hour
	userDashboardHistQueryTimeout = 90 * time.Second
)

type userDashboardHistCacheKey struct {
	userID int64
	dayKey string
}

type userDashboardPlatformHist struct {
	Platform   string
	Requests   int64
	Tokens     int64
	ActualCost float64
}

type userDashboardHistPrefix struct {
	Requests            int64
	InputTokens         int64
	OutputTokens        int64
	CacheCreationTokens int64
	CacheReadTokens     int64
	Cost                float64
	ActualCost          float64
	DurationSumMs       int64
	DurationCount       int64
	Platforms           []userDashboardPlatformHist
}

type userDashboardHistCacheEntry struct {
	prefix    userDashboardHistPrefix
	expiresAt time.Time
}

type userDashboardHistCall struct {
	done chan struct{}
	res  userDashboardHistPrefix
	err  error
}

type sqlTxCommitter interface {
	Commit() error
}

// populateUserDashboardUsageStats computes a user's all-time + today usage_logs
// summary and per-platform breakdown by combining:
//  1. An immutable historical prefix (created_at < today) cached per (userID, dayKey)
//     with singleflight deduplication and a detached 90s background context so cold
//     multi-million-row whale scans finish and populate the cache even if an initial
//     30s client connection disconnects.
//  2. Live indexed today delta queries (created_at >= today, ~10ms via
//     idx_usage_logs_user_created).
func (r *usageLogRepository) populateUserDashboardUsageStats(
	ctx context.Context,
	userID int64,
	today time.Time,
	stats *UserDashboardStats,
) error {
	hist, err := r.getOrLoadUserDashboardHistPrefix(ctx, userID, today)
	if err != nil {
		return err
	}

	const todayStatsQuery = `
		SELECT
			COUNT(*) as today_requests,
			COALESCE(SUM(input_tokens), 0) as today_input_tokens,
			COALESCE(SUM(output_tokens), 0) as today_output_tokens,
			COALESCE(SUM(cache_creation_tokens), 0) as today_cache_creation_tokens,
			COALESCE(SUM(cache_read_tokens), 0) as today_cache_read_tokens,
			COALESCE(SUM(total_cost), 0) as today_cost,
			COALESCE(SUM(actual_cost), 0) as today_actual_cost,
			COALESCE(SUM(duration_ms), 0) as today_duration_sum_ms,
			COUNT(duration_ms) as today_duration_count,
			COALESCE(AVG(gateway_latency_ms) FILTER (WHERE gateway_latency_ms IS NOT NULL), 0) as avg_gateway_latency_ms
		FROM usage_logs
		WHERE user_id = $1 AND created_at >= $2
	`
	var todayDurationSumMs int64
	var todayDurationCount int64
	if err := scanSingleRow(
		ctx,
		r.sql,
		todayStatsQuery,
		[]any{userID, today},
		&stats.TodayRequests,
		&stats.TodayInputTokens,
		&stats.TodayOutputTokens,
		&stats.TodayCacheCreationTokens,
		&stats.TodayCacheReadTokens,
		&stats.TodayCost,
		&stats.TodayActualCost,
		&todayDurationSumMs,
		&todayDurationCount,
		&stats.AverageGatewayLatencyMs,
	); err != nil {
		return err
	}
	stats.TodayTokens = stats.TodayInputTokens + stats.TodayOutputTokens + stats.TodayCacheCreationTokens + stats.TodayCacheReadTokens

	stats.TotalRequests = hist.Requests + stats.TodayRequests
	stats.TotalInputTokens = hist.InputTokens + stats.TodayInputTokens
	stats.TotalOutputTokens = hist.OutputTokens + stats.TodayOutputTokens
	stats.TotalCacheCreationTokens = hist.CacheCreationTokens + stats.TodayCacheCreationTokens
	stats.TotalCacheReadTokens = hist.CacheReadTokens + stats.TodayCacheReadTokens
	stats.TotalTokens = stats.TotalInputTokens + stats.TotalOutputTokens + stats.TotalCacheCreationTokens + stats.TotalCacheReadTokens
	stats.TotalCost = hist.Cost + stats.TodayCost
	stats.TotalActualCost = hist.ActualCost + stats.TodayActualCost

	totalDurationCount := hist.DurationCount + todayDurationCount
	if totalDurationCount > 0 {
		stats.AverageDurationMs = float64(hist.DurationSumMs+todayDurationSumMs) / float64(totalDurationCount)
	}

	rpm, tpm, err := r.getPerformanceStats(ctx, userID)
	if err != nil {
		return err
	}
	stats.Rpm = rpm
	stats.Tpm = tpm

	todayPlatforms, err := r.queryUserDashboardPlatformWindow(ctx, userID, today, true)
	if err != nil {
		return err
	}
	stats.ByPlatform = mergeUserDashboardPlatformStats(hist.Platforms, todayPlatforms)
	return nil
}

func (r *usageLogRepository) getOrLoadUserDashboardHistPrefix(
	ctx context.Context,
	userID int64,
	today time.Time,
) (userDashboardHistPrefix, error) {
	key := userDashboardHistCacheKey{
		userID: userID,
		dayKey: today.Format("2006-01-02"),
	}
	now := time.Now()

	r.userDashHistMu.Lock()
	if r.userDashHistCache == nil {
		r.userDashHistCache = make(map[userDashboardHistCacheKey]userDashboardHistCacheEntry)
	}
	if r.userDashHistInflight == nil {
		r.userDashHistInflight = make(map[userDashboardHistCacheKey]*userDashboardHistCall)
	}
	if entry, ok := r.userDashHistCache[key]; ok && entry.expiresAt.After(now) {
		r.userDashHistMu.Unlock()
		return entry.prefix, nil
	}
	if inflight, ok := r.userDashHistInflight[key]; ok {
		r.userDashHistMu.Unlock()
		select {
		case <-inflight.done:
			return inflight.res, inflight.err
		case <-ctx.Done():
			return userDashboardHistPrefix{}, ctx.Err()
		}
	}

	call := &userDashboardHistCall{done: make(chan struct{})}
	r.userDashHistInflight[key] = call
	r.userDashHistMu.Unlock()

	_, isTx := r.sql.(sqlTxCommitter)
	if isTx {
		// Transactional executors (e.g. integration test suites rolling back *sql.Tx)
		// must not outlive the caller's context/transaction.
		prefix, err := r.queryUserDashboardHistPrefix(ctx, userID, today)
		r.finishUserDashboardHistCall(key, call, prefix, err)
		return prefix, err
	}

	go func() {
		bgCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), userDashboardHistQueryTimeout)
		defer cancel()
		prefix, err := r.queryUserDashboardHistPrefix(bgCtx, userID, today)
		r.finishUserDashboardHistCall(key, call, prefix, err)
	}()

	select {
	case <-call.done:
		return call.res, call.err
	case <-ctx.Done():
		return userDashboardHistPrefix{}, ctx.Err()
	}
}

func (r *usageLogRepository) finishUserDashboardHistCall(
	key userDashboardHistCacheKey,
	call *userDashboardHistCall,
	prefix userDashboardHistPrefix,
	err error,
) {
	now := time.Now()
	r.userDashHistMu.Lock()
	delete(r.userDashHistInflight, key)
	if err == nil {
		for k, entry := range r.userDashHistCache {
			if k.dayKey != key.dayKey || !entry.expiresAt.After(now) {
				delete(r.userDashHistCache, k)
			}
		}
		r.userDashHistCache[key] = userDashboardHistCacheEntry{
			prefix:    prefix,
			expiresAt: now.Add(userDashboardHistCacheTTL),
		}
	}
	r.userDashHistMu.Unlock()

	call.res = prefix
	call.err = err
	close(call.done)
}

func (r *usageLogRepository) queryUserDashboardHistPrefix(
	ctx context.Context,
	userID int64,
	today time.Time,
) (userDashboardHistPrefix, error) {
	const histTotalsQuery = `
		SELECT
			COUNT(*) as hist_requests,
			COALESCE(SUM(input_tokens), 0) as hist_input_tokens,
			COALESCE(SUM(output_tokens), 0) as hist_output_tokens,
			COALESCE(SUM(cache_creation_tokens), 0) as hist_cache_creation_tokens,
			COALESCE(SUM(cache_read_tokens), 0) as hist_cache_read_tokens,
			COALESCE(SUM(total_cost), 0) as hist_cost,
			COALESCE(SUM(actual_cost), 0) as hist_actual_cost,
			COALESCE(SUM(duration_ms), 0) as hist_duration_sum_ms,
			COUNT(duration_ms) as hist_duration_count
		FROM usage_logs
		WHERE user_id = $1 AND created_at < $2
	`
	var out userDashboardHistPrefix
	if err := scanSingleRow(
		ctx,
		r.sql,
		histTotalsQuery,
		[]any{userID, today},
		&out.Requests,
		&out.InputTokens,
		&out.OutputTokens,
		&out.CacheCreationTokens,
		&out.CacheReadTokens,
		&out.Cost,
		&out.ActualCost,
		&out.DurationSumMs,
		&out.DurationCount,
	); err != nil {
		return userDashboardHistPrefix{}, err
	}

	platforms, err := r.queryUserDashboardPlatformWindow(ctx, userID, today, false)
	if err != nil {
		return userDashboardHistPrefix{}, err
	}
	out.Platforms = platforms
	return out, nil
}

func (r *usageLogRepository) queryUserDashboardPlatformWindow(
	ctx context.Context,
	userID int64,
	today time.Time,
	isToday bool,
) ([]userDashboardPlatformHist, error) {
	timePred := "ul.created_at < $2"
	if isToday {
		timePred = "ul.created_at >= $2"
	}
	query := `
		SELECT
			` + usageLogEffectivePlatformExpr + ` as platform,
			COUNT(*) as requests,
			COALESCE(SUM(ul.input_tokens + ul.output_tokens + ul.cache_creation_tokens + ul.cache_read_tokens), 0) as tokens,
			COALESCE(SUM(ul.actual_cost), 0) as actual_cost
		FROM usage_logs ul
		LEFT JOIN groups g ON g.id = ul.group_id
		LEFT JOIN accounts a ON a.id = ul.account_id
		WHERE ul.user_id = $1
		  AND ` + timePred + `
		  AND ` + usageLogSuccessFilterUL + `
		GROUP BY ` + usageLogEffectivePlatformExpr + `
		HAVING ` + usageLogEffectivePlatformExpr + ` IS NOT NULL AND ` + usageLogEffectivePlatformExpr + ` <> ''
	`
	rows, err := r.sql.QueryContext(ctx, query, userID, today)
	if err != nil {
		return nil, err
	}
	var items []userDashboardPlatformHist
	for rows.Next() {
		var item userDashboardPlatformHist
		if err := rows.Scan(&item.Platform, &item.Requests, &item.Tokens, &item.ActualCost); err != nil {
			_ = rows.Close()
			return nil, err
		}
		items = append(items, item)
	}
	if err := rows.Close(); err != nil {
		return nil, err
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return items, nil
}

func mergeUserDashboardPlatformStats(
	hist []userDashboardPlatformHist,
	today []userDashboardPlatformHist,
) []PlatformDashboardStats {
	if len(hist) == 0 && len(today) == 0 {
		return nil
	}
	byPlat := make(map[string]*PlatformDashboardStats, len(hist)+len(today))
	for _, h := range hist {
		p, ok := byPlat[h.Platform]
		if !ok {
			p = &PlatformDashboardStats{Platform: h.Platform}
			byPlat[h.Platform] = p
		}
		p.TotalRequests += h.Requests
		p.TotalTokens += h.Tokens
		p.TotalActualCost += h.ActualCost
	}
	for _, td := range today {
		p, ok := byPlat[td.Platform]
		if !ok {
			p = &PlatformDashboardStats{Platform: td.Platform}
			byPlat[td.Platform] = p
		}
		p.TotalRequests += td.Requests
		p.TotalTokens += td.Tokens
		p.TotalActualCost += td.ActualCost
		p.TodayRequests += td.Requests
		p.TodayTokens += td.Tokens
		p.TodayActualCost += td.ActualCost
	}

	merged := make([]PlatformDashboardStats, 0, len(byPlat))
	for _, p := range byPlat {
		merged = append(merged, *p)
	}
	sort.SliceStable(merged, func(i, j int) bool {
		if merged[i].TotalActualCost != merged[j].TotalActualCost {
			return merged[i].TotalActualCost > merged[j].TotalActualCost
		}
		return merged[i].Platform < merged[j].Platform
	})
	return usagestats.NormalizePlatformDashboardStats(merged)
}
