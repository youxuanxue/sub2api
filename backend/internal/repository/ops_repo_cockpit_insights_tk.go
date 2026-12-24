package repository

import (
	"context"
	"database/sql"
	"fmt"
	"math"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/pkg/timezone"
	"github.com/Wei-Shaw/sub2api/internal/service"
)

// Compile-time check that *opsRepository implements service.OpsCockpitInsightsRepository.
var _ service.OpsCockpitInsightsRepository = (*opsRepository)(nil)

const (
	cockpitModelRollupMinWindow  = 24 * time.Hour
	cockpitModelRollupMaxRawSpan = 48 * time.Hour
)

func (r *opsRepository) GetCockpitActiveAlertsCount(ctx context.Context) (int64, error) {
	if r == nil || r.db == nil {
		return 0, fmt.Errorf("nil ops repository")
	}
	var count int64
	if err := r.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM ops_alert_events WHERE status = 'firing'`).Scan(&count); err != nil {
		return 0, err
	}
	return count, nil
}

func (r *opsRepository) GetCockpitFallbackFunnel(ctx context.Context, filter *service.OpsDashboardFilter) (*service.OpsCockpitFallbackFunnel, error) {
	if r == nil || r.db == nil {
		return nil, fmt.Errorf("nil ops repository")
	}
	if filter == nil {
		return nil, fmt.Errorf("nil filter")
	}

	join, where, args, _ := buildUsageWhere(filter, filter.StartTime.UTC(), filter.EndTime.UTC(), 1)

	var q string
	if join == "" {
		// Unfiltered (or group-only) fast path: collapse millions of usage_logs rows
		// into ~hundreds of account buckets before joining accounts.
		q = `
WITH per_acc AS (
  SELECT
    ul.account_id,
    COUNT(*)::bigint AS req_count,
    COALESCE(SUM(ul.actual_cost), 0)::float8 AS actual_cost,
    COALESCE(SUM(ul.total_cost), 0)::float8 AS total_cost
  FROM usage_logs ul
  ` + where + `
  GROUP BY ul.account_id
)
SELECT
  CASE
    WHEN COALESCE(acc.priority, 50) >= 50 THEN 'tier3_paid_fallback'
    WHEN COALESCE(acc.type, '') IN ('oauth', 'setup-token') THEN 'tier1_free_oauth'
    ELSE 'tier2_direct_grant'
  END AS tier,
  SUM(p.req_count)::bigint AS req_count,
  COALESCE(SUM(p.actual_cost), 0)::float8 AS actual_cost,
  COALESCE(SUM(p.total_cost), 0)::float8 AS total_cost
FROM per_acc p
LEFT JOIN accounts acc ON acc.id = p.account_id
GROUP BY 1`
	} else {
		// Platform filter already joins `LEFT JOIN groups g ... LEFT JOIN accounts a ...`.
		// Reuse alias `a` directly instead of joining accounts a second time.
		q = `
SELECT
  CASE
    WHEN COALESCE(a.priority, 50) >= 50 THEN 'tier3_paid_fallback'
    WHEN COALESCE(a.type, '') IN ('oauth', 'setup-token') THEN 'tier1_free_oauth'
    ELSE 'tier2_direct_grant'
  END AS tier,
  COUNT(*)::bigint AS req_count,
  COALESCE(SUM(ul.actual_cost), 0)::float8 AS actual_cost,
  COALESCE(SUM(ul.total_cost), 0)::float8 AS total_cost
FROM usage_logs ul
` + join + `
` + where + `
GROUP BY 1`
	}

	rows, err := r.db.QueryContext(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()

	tierOrder := []string{"tier1_free_oauth", "tier2_direct_grant", "tier3_paid_fallback"}
	byTier := map[string]*service.OpsCockpitFallbackTier{
		"tier1_free_oauth":    {Tier: "tier1_free_oauth"},
		"tier2_direct_grant":  {Tier: "tier2_direct_grant"},
		"tier3_paid_fallback": {Tier: "tier3_paid_fallback"},
	}

	var totalReq int64
	var totalActualCost float64
	for rows.Next() {
		var tier string
		var req int64
		var actualCost, totalCost float64
		if err := rows.Scan(&tier, &req, &actualCost, &totalCost); err != nil {
			return nil, err
		}
		entry, ok := byTier[tier]
		if !ok {
			entry = &service.OpsCockpitFallbackTier{Tier: tier}
			byTier[tier] = entry
		}
		entry.Requests += req
		entry.ActualCost += actualCost
		entry.TotalCost += totalCost
		totalReq += req
		totalActualCost += actualCost
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}

	tiers := make([]service.OpsCockpitFallbackTier, 0, len(tierOrder))
	for _, k := range tierOrder {
		entry := byTier[k]
		if totalReq > 0 {
			entry.SharePct = math.Round(float64(entry.Requests)/float64(totalReq)*1000) / 10
		}
		entry.ActualCost = math.Round(entry.ActualCost*10000) / 10000
		entry.TotalCost = math.Round(entry.TotalCost*10000) / 10000
		tiers = append(tiers, *entry)
	}

	paid := byTier["tier3_paid_fallback"]
	return &service.OpsCockpitFallbackFunnel{
		TotalRequests:        totalReq,
		TotalActualCost:      math.Round(totalActualCost*10000) / 10000,
		PaidFallbackSharePct: paid.SharePct,
		PaidFallbackCost:     paid.ActualCost,
		Tiers:                tiers,
	}, nil
}

func (r *opsRepository) GetCockpitModelHealth(ctx context.Context, filter *service.OpsDashboardFilter, limit int) ([]*service.OpsCockpitModelHealthItem, error) {
	if r == nil || r.db == nil {
		return nil, fmt.Errorf("nil ops repository")
	}
	if filter == nil {
		return nil, fmt.Errorf("nil filter")
	}
	if limit <= 0 || limit > 50 {
		limit = 12
	}

	start := filter.StartTime.UTC()
	end := filter.EndTime.UTC()

	// Unfiltered long windows (>24h): accelerate via pre-aggregated
	// usage_dashboard_model_daily for completed past days + narrow raw usage_logs
	// slices + slimmed ops_error_logs aggregation.
	if end.Sub(start) > cockpitModelRollupMinWindow &&
		strings.TrimSpace(filter.Platform) == "" &&
		(filter.GroupID == nil || *filter.GroupID <= 0) {
		if items, ok, err := r.getCockpitModelHealthHybrid(ctx, filter, start, end, limit); err == nil && ok {
			return items, nil
		}
	}

	return r.getCockpitModelHealthRaw(ctx, filter, start, end, limit)
}

func (r *opsRepository) cockpitModelDailyBackfilled(ctx context.Context) (bool, error) {
	var done bool
	err := r.db.QueryRowContext(
		ctx,
		"SELECT EXISTS(SELECT 1 FROM usage_dashboard_model_daily WHERE bucket_date = DATE '"+modelDailyBackfillMarkerDate+"' AND model = $1)",
		modelDailyBackfillMarkerModel,
	).Scan(&done)
	if err != nil {
		return false, err
	}
	return done, nil
}

func (r *opsRepository) cockpitModelDailyFloorDay(ctx context.Context) (time.Time, bool, error) {
	var s sql.NullString
	err := r.db.QueryRowContext(
		ctx,
		`SELECT to_char(MIN(bucket_date), 'YYYY-MM-DD') FROM usage_dashboard_model_daily WHERE bucket_date > DATE '`+modelDailyBackfillMarkerDate+`'`,
	).Scan(&s)
	if err != nil {
		return time.Time{}, false, err
	}
	if !s.Valid || s.String == "" {
		return time.Time{}, false, nil
	}
	loc := timezone.Today().Location()
	day, err := time.ParseInLocation("2006-01-02", s.String, loc)
	if err != nil {
		return time.Time{}, false, err
	}
	return day, true, nil
}

type cockpitModelUsageAcc struct {
	platform       string
	successCount   int64
	totalTokens    int64
	ttftSum        float64
	ttftCount      int64
	durationSum    float64
	durationCount  int64
	tpsOutputSum   float64
	tpsDurationSum float64
}

type cockpitModelErrAcc struct {
	platform          string
	platformErrCount  int64
	clientErrCount    int64
	rateLimit429Count int64
}

func (r *opsRepository) getCockpitModelHealthHybrid(
	ctx context.Context,
	filter *service.OpsDashboardFilter,
	start, end time.Time,
	limit int,
) ([]*service.OpsCockpitModelHealthItem, bool, error) {
	ready, err := r.cockpitModelDailyBackfilled(ctx)
	if err != nil || !ready {
		return nil, false, err
	}
	floorDay, hasRollupData, err := r.cockpitModelDailyFloorDay(ctx)
	if err != nil {
		return nil, false, err
	}
	win := planUsageRollupWindow(start, end, floorDay, hasRollupData)
	if !win.hasRollup {
		return nil, false, nil
	}
	// Safety guard: if a cold-start rawHead spans multiple days, skip hybrid to avoid
	// running both rollup and multi-day raw scans.
	for _, sp := range win.rawSpans {
		if sp[1].Sub(sp[0]) > cockpitModelRollupMaxRawSpan {
			return nil, false, nil
		}
	}

	var (
		rollupMap map[string]*cockpitModelUsageAcc
		rawMap    map[string]*cockpitModelUsageAcc
		errMap    map[string]*cockpitModelErrAcc
		rollupErr error
		rawErr    error
		errAggErr error
		wg        sync.WaitGroup
	)

	wg.Add(3)
	go func() {
		defer wg.Done()
		rollupMap, rollupErr = r.queryCockpitModelDailyRollup(ctx, win.rollupStartDay, win.rollupEndDay)
	}()
	go func() {
		defer wg.Done()
		rawMap, rawErr = r.queryCockpitModelRawUsageSpans(ctx, win.rawSpans)
	}()
	go func() {
		defer wg.Done()
		errMap, errAggErr = r.queryCockpitModelErrors(ctx, filter, start, end)
	}()
	wg.Wait()

	if rollupErr != nil {
		return nil, false, rollupErr
	}
	if rawErr != nil {
		return nil, false, rawErr
	}
	if errAggErr != nil {
		return nil, false, errAggErr
	}

	// Merge rollup + rawSpans into unified usage map.
	usageMap := make(map[string]*cockpitModelUsageAcc, len(rollupMap)+len(rawMap))
	for model, acc := range rollupMap {
		cp := *acc
		usageMap[model] = &cp
	}
	for model, acc := range rawMap {
		dst, ok := usageMap[model]
		if !ok {
			cp := *acc
			usageMap[model] = &cp
			continue
		}
		if dst.platform == "" && acc.platform != "" {
			dst.platform = acc.platform
		}
		dst.successCount += acc.successCount
		dst.totalTokens += acc.totalTokens
		dst.ttftSum += acc.ttftSum
		dst.ttftCount += acc.ttftCount
		dst.durationSum += acc.durationSum
		dst.durationCount += acc.durationCount
		dst.tpsOutputSum += acc.tpsOutputSum
		dst.tpsDurationSum += acc.tpsDurationSum
	}

	// Combine usage + errors with identical FULL OUTER JOIN semantics.
	modelSet := make(map[string]struct{}, len(usageMap)+len(errMap))
	for m := range usageMap {
		if m != "" {
			modelSet[m] = struct{}{}
		}
	}
	for m := range errMap {
		if m != "" {
			modelSet[m] = struct{}{}
		}
	}

	items := make([]*service.OpsCockpitModelHealthItem, 0, len(modelSet))
	for model := range modelSet {
		u := usageMap[model]
		e := errMap[model]
		item := &service.OpsCockpitModelHealthItem{Model: model}
		if u != nil {
			item.Platform = u.platform
			item.SuccessCount = u.successCount
			item.TotalTokens = u.totalTokens
			if u.ttftCount > 0 {
				v := math.Round(u.ttftSum / float64(u.ttftCount))
				item.AvgTTFTMs = &v
			}
			if u.durationCount > 0 {
				v := math.Round(u.durationSum / float64(u.durationCount))
				item.AvgDurationMs = &v
			}
			if u.tpsDurationSum > 0 && u.tpsOutputSum > 0 {
				v := math.Round((1000.0*u.tpsOutputSum/u.tpsDurationSum)*10) / 10
				item.AvgTokensPerSec = &v
			}
		}
		if e != nil {
			if item.Platform == "" {
				item.Platform = e.platform
			}
			item.PlatformErrorCount = e.platformErrCount
			item.ClientErrorCount = e.clientErrCount
			item.RateLimit429Count = e.rateLimit429Count
		}
		item.TotalRequests = item.SuccessCount + item.PlatformErrorCount + item.ClientErrorCount
		slaDenom := item.SuccessCount + item.PlatformErrorCount
		if slaDenom > 0 {
			item.SLAPct = math.Round(float64(item.SuccessCount)/float64(slaDenom)*10000) / 100
		} else {
			item.SLAPct = 100
		}
		items = append(items, item)
	}

	sort.Slice(items, func(i, j int) bool {
		if items[i].TotalRequests != items[j].TotalRequests {
			return items[i].TotalRequests > items[j].TotalRequests
		}
		return items[i].Model < items[j].Model
	})
	if len(items) > limit {
		items = items[:limit]
	}
	return items, true, nil
}

func (r *opsRepository) queryCockpitModelDailyRollup(ctx context.Context, startDay, endDay time.Time) (map[string]*cockpitModelUsageAcc, error) {
	const q = `
SELECT
  model,
  COALESCE(SUM(total_requests), 0)::bigint AS success_count,
  COALESCE(SUM(input_tokens + output_tokens + cache_creation_tokens + cache_read_tokens), 0)::bigint AS total_tokens
FROM usage_dashboard_model_daily
WHERE bucket_date > DATE '` + modelDailyBackfillMarkerDate + `'
  AND bucket_date >= $1::date
  AND bucket_date < $2::date
GROUP BY model`

	rows, err := r.db.QueryContext(ctx, q, startDay, endDay)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()

	out := make(map[string]*cockpitModelUsageAcc)
	for rows.Next() {
		var model string
		var successCount, totalTokens int64
		if err := rows.Scan(&model, &successCount, &totalTokens); err != nil {
			return nil, err
		}
		if model == "" {
			continue
		}
		out[model] = &cockpitModelUsageAcc{
			successCount: successCount,
			totalTokens:  totalTokens,
		}
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return out, nil
}

func (r *opsRepository) queryCockpitModelRawUsageSpans(ctx context.Context, spans [][2]time.Time) (map[string]*cockpitModelUsageAcc, error) {
	out := make(map[string]*cockpitModelUsageAcc)
	if len(spans) == 0 {
		return out, nil
	}

	// Aggregate by model first, then resolve platform once per distinct model
	// (avoids per-row LEFT JOIN groups/accounts across raw usage_logs rows).
	const q = `
WITH per_model AS (
  SELECT
    COALESCE(NULLIF(ul.requested_model, ''), ul.model) AS model,
    MAX(ul.group_id) AS sample_group_id,
    MAX(ul.account_id) AS sample_account_id,
    COUNT(*)::bigint AS success_count,
    COALESCE(SUM(ul.first_token_ms), 0)::float8 AS ttft_sum,
    COUNT(ul.first_token_ms)::bigint AS ttft_cnt,
    COALESCE(SUM(ul.duration_ms), 0)::float8 AS dur_sum,
    COUNT(ul.duration_ms)::bigint AS dur_cnt,
    COALESCE(SUM(ul.output_tokens) FILTER (WHERE ul.duration_ms > 0 AND ul.output_tokens > 0), 0)::float8 AS tps_out_sum,
    COALESCE(SUM(ul.duration_ms) FILTER (WHERE ul.duration_ms > 0 AND ul.output_tokens > 0), 0)::float8 AS tps_dur_sum,
    COALESCE(SUM(ul.input_tokens + ul.output_tokens + ul.cache_creation_tokens + ul.cache_read_tokens), 0)::bigint AS total_tokens
  FROM usage_logs ul
  WHERE ul.created_at >= $1 AND ul.created_at < $2
  GROUP BY 1
)
SELECT
  pm.model,
  COALESCE(NULLIF(grp.platform, ''), NULLIF(acc.platform, ''), '') AS platform,
  pm.success_count,
  pm.ttft_sum,
  pm.ttft_cnt,
  pm.dur_sum,
  pm.dur_cnt,
  pm.tps_out_sum,
  pm.tps_dur_sum,
  pm.total_tokens
FROM per_model pm
LEFT JOIN groups grp ON grp.id = pm.sample_group_id
LEFT JOIN accounts acc ON acc.id = pm.sample_account_id`

	for _, sp := range spans {
		if !sp[1].After(sp[0]) {
			continue
		}
		rows, err := r.db.QueryContext(ctx, q, sp[0].UTC(), sp[1].UTC())
		if err != nil {
			return nil, err
		}
		for rows.Next() {
			var (
				model, platform                            string
				successCount, ttftCnt, durCnt, totalTokens int64
				ttftSum, durSum, tpsOutSum, tpsDurSum      float64
			)
			if err := rows.Scan(
				&model, &platform, &successCount,
				&ttftSum, &ttftCnt, &durSum, &durCnt,
				&tpsOutSum, &tpsDurSum, &totalTokens,
			); err != nil {
				_ = rows.Close()
				return nil, err
			}
			if model == "" {
				continue
			}
			acc, ok := out[model]
			if !ok {
				acc = &cockpitModelUsageAcc{}
				out[model] = acc
			}
			if acc.platform == "" && platform != "" {
				acc.platform = platform
			}
			acc.successCount += successCount
			acc.totalTokens += totalTokens
			acc.ttftSum += ttftSum
			acc.ttftCount += ttftCnt
			acc.durationSum += durSum
			acc.durationCount += durCnt
			acc.tpsOutputSum += tpsOutSum
			acc.tpsDurationSum += tpsDurSum
		}
		if err := rows.Err(); err != nil {
			_ = rows.Close()
			return nil, err
		}
		_ = rows.Close()
	}
	return out, nil
}

func (r *opsRepository) queryCockpitModelErrors(ctx context.Context, filter *service.OpsDashboardFilter, start, end time.Time) (map[string]*cockpitModelErrAcc, error) {
	errWhere, errArgs, _ := buildErrorWhere(filter, start, end, 1)
	// Query only the slim needed columns directly (avoid `SELECT *` CTE over wide ops_error_logs rows).
	q := `
SELECT
  COALESCE(NULLIF(requested_model, ''), NULLIF(model, ''), '(unknown)') AS model,
  COALESCE(MIN(NULLIF(platform, '')), '') AS platform,
  COUNT(*) FILTER (WHERE COALESCE(error_owner, '') <> 'client')::bigint AS platform_err_count,
  COUNT(*) FILTER (WHERE COALESCE(error_owner, '') = 'client')::bigint AS client_err_count,
  COUNT(*) FILTER (WHERE COALESCE(upstream_status_code, 0) IN (429, 529) OR COALESCE(status_code, 0) IN (429, 529))::bigint AS rate_limit_429_count
FROM ops_error_logs
` + errWhere + `
  AND COALESCE(status_code, 0) >= 400
GROUP BY 1`

	rows, err := r.db.QueryContext(ctx, q, errArgs...)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()

	out := make(map[string]*cockpitModelErrAcc)
	for rows.Next() {
		var model, platform string
		var platErr, cliErr, rl429 int64
		if err := rows.Scan(&model, &platform, &platErr, &cliErr, &rl429); err != nil {
			return nil, err
		}
		if model == "" {
			continue
		}
		out[model] = &cockpitModelErrAcc{
			platform:          platform,
			platformErrCount:  platErr,
			clientErrCount:    cliErr,
			rateLimit429Count: rl429,
		}
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return out, nil
}

func (r *opsRepository) getCockpitModelHealthRaw(
	ctx context.Context,
	filter *service.OpsDashboardFilter,
	start, end time.Time,
	limit int,
) ([]*service.OpsCockpitModelHealthItem, error) {
	usageJoin, usageWhere, usageArgs, next := buildUsageWhere(filter, start, end, 1)
	errWhere, errArgs, next2 := buildErrorWhere(filter, start, end, next)

	args := make([]any, 0, len(usageArgs)+len(errArgs)+1)
	args = append(args, usageArgs...)
	args = append(args, errArgs...)
	args = append(args, limit)

	var usageAggCTE string
	if usageJoin == "" {
		// Unfiltered or group-filtered: aggregate usage_logs by model first, then look up
		// platform from groups/accounts once per distinct model.
		usageAggCTE = `
usage_raw AS (
  SELECT
    COALESCE(NULLIF(ul.requested_model, ''), ul.model) AS model,
    MAX(ul.group_id) AS sample_group_id,
    MAX(ul.account_id) AS sample_account_id,
    COUNT(*)::bigint AS success_count,
    AVG(ul.first_token_ms)::float8 AS avg_ttft_ms,
    AVG(ul.duration_ms)::float8 AS avg_duration_ms,
    CASE
      WHEN SUM(ul.duration_ms) FILTER (WHERE ul.duration_ms > 0 AND ul.output_tokens > 0) > 0
      THEN (1000.0 * SUM(ul.output_tokens) FILTER (WHERE ul.duration_ms > 0 AND ul.output_tokens > 0)
           / SUM(ul.duration_ms) FILTER (WHERE ul.duration_ms > 0 AND ul.output_tokens > 0))::float8
      ELSE NULL
    END AS avg_tps,
    COALESCE(SUM(ul.input_tokens + ul.output_tokens + ul.cache_creation_tokens + ul.cache_read_tokens), 0)::bigint AS total_tokens
  FROM usage_logs ul
  ` + usageWhere + `
  GROUP BY 1
),
usage_agg AS (
  SELECT
    ur.model,
    COALESCE(NULLIF(grp.platform, ''), NULLIF(acc.platform, ''), '') AS platform,
    ur.success_count,
    ur.avg_ttft_ms,
    ur.avg_duration_ms,
    ur.avg_tps,
    ur.total_tokens
  FROM usage_raw ur
  LEFT JOIN groups grp ON grp.id = ur.sample_group_id
  LEFT JOIN accounts acc ON acc.id = ur.sample_account_id
)`
	} else {
		// Platform filter already joins groups `g` and accounts `a`; reuse them directly.
		usageAggCTE = `
usage_agg AS (
  SELECT
    COALESCE(NULLIF(ul.requested_model, ''), ul.model) AS model,
    COALESCE(MIN(NULLIF(g.platform, '')), MIN(NULLIF(a.platform, '')), '') AS platform,
    COUNT(*)::bigint AS success_count,
    AVG(ul.first_token_ms)::float8 AS avg_ttft_ms,
    AVG(ul.duration_ms)::float8 AS avg_duration_ms,
    CASE
      WHEN SUM(ul.duration_ms) FILTER (WHERE ul.duration_ms > 0 AND ul.output_tokens > 0) > 0
      THEN (1000.0 * SUM(ul.output_tokens) FILTER (WHERE ul.duration_ms > 0 AND ul.output_tokens > 0)
           / SUM(ul.duration_ms) FILTER (WHERE ul.duration_ms > 0 AND ul.output_tokens > 0))::float8
      ELSE NULL
    END AS avg_tps,
    COALESCE(SUM(ul.input_tokens + ul.output_tokens + ul.cache_creation_tokens + ul.cache_read_tokens), 0)::bigint AS total_tokens
  FROM usage_logs ul
  ` + usageJoin + `
  ` + usageWhere + `
  GROUP BY 1
)`
	}

	q := `
WITH ` + usageAggCTE + `,
err_agg AS (
  SELECT
    COALESCE(NULLIF(requested_model, ''), NULLIF(model, ''), '(unknown)') AS model,
    COALESCE(MIN(NULLIF(platform, '')), '') AS platform,
    COUNT(*) FILTER (WHERE COALESCE(error_owner, '') <> 'client')::bigint AS platform_err_count,
    COUNT(*) FILTER (WHERE COALESCE(error_owner, '') = 'client')::bigint AS client_err_count,
    COUNT(*) FILTER (WHERE COALESCE(upstream_status_code, 0) IN (429, 529) OR COALESCE(status_code, 0) IN (429, 529))::bigint AS rate_limit_429_count
  FROM ops_error_logs
  ` + errWhere + `
    AND COALESCE(status_code, 0) >= 400
  GROUP BY 1
),
combined AS (
  SELECT
    COALESCE(u.model, e.model) AS model,
    COALESCE(NULLIF(u.platform, ''), NULLIF(e.platform, ''), '') AS platform,
    COALESCE(u.success_count, 0)::bigint AS success_count,
    COALESCE(e.platform_err_count, 0)::bigint AS platform_err_count,
    COALESCE(e.client_err_count, 0)::bigint AS client_err_count,
    COALESCE(e.rate_limit_429_count, 0)::bigint AS rate_limit_429_count,
    u.avg_ttft_ms,
    u.avg_duration_ms,
    u.avg_tps,
    COALESCE(u.total_tokens, 0)::bigint AS total_tokens
  FROM usage_agg u
  FULL OUTER JOIN err_agg e ON u.model = e.model
)
SELECT
  model,
  platform,
  success_count,
  platform_err_count,
  client_err_count,
  rate_limit_429_count,
  avg_ttft_ms,
  avg_duration_ms,
  avg_tps,
  total_tokens
FROM combined
WHERE model <> ''
ORDER BY (success_count + platform_err_count + client_err_count) DESC, model ASC
LIMIT $` + fmt.Sprintf("%d", next2)

	rows, err := r.db.QueryContext(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()

	items := make([]*service.OpsCockpitModelHealthItem, 0, limit)
	for rows.Next() {
		item := &service.OpsCockpitModelHealthItem{}
		var avgTTFT, avgDur, avgTPS sql.NullFloat64
		if err := rows.Scan(
			&item.Model,
			&item.Platform,
			&item.SuccessCount,
			&item.PlatformErrorCount,
			&item.ClientErrorCount,
			&item.RateLimit429Count,
			&avgTTFT,
			&avgDur,
			&avgTPS,
			&item.TotalTokens,
		); err != nil {
			return nil, err
		}
		item.TotalRequests = item.SuccessCount + item.PlatformErrorCount + item.ClientErrorCount
		slaDenom := item.SuccessCount + item.PlatformErrorCount
		if slaDenom > 0 {
			item.SLAPct = math.Round(float64(item.SuccessCount)/float64(slaDenom)*10000) / 100
		} else {
			item.SLAPct = 100
		}
		if avgTTFT.Valid {
			v := math.Round(avgTTFT.Float64)
			item.AvgTTFTMs = &v
		}
		if avgDur.Valid {
			v := math.Round(avgDur.Float64)
			item.AvgDurationMs = &v
		}
		if avgTPS.Valid {
			v := math.Round(avgTPS.Float64*10) / 10
			item.AvgTokensPerSec = &v
		}
		items = append(items, item)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return items, nil
}

// buildCockpitErrorPredicates builds identical ops_error_logs filter predicates with
// an optional table alias (e.g. "" or "e") using parameter placeholders starting at $1.
func buildCockpitErrorPredicates(filter *service.OpsDashboardFilter, start, end time.Time, alias string) (where string, args []any, nextIndex int) {
	prefix := ""
	if alias != "" {
		prefix = alias + "."
	}
	platform := ""
	groupID := (*int64)(nil)
	if filter != nil {
		platform = strings.TrimSpace(strings.ToLower(filter.Platform))
		groupID = filter.GroupID
	}

	idx := 1
	clauses := make([]string, 0, 5)
	args = make([]any, 0, 4)

	args = append(args, start)
	clauses = append(clauses, fmt.Sprintf("%screated_at >= $%d", prefix, idx))
	idx++
	args = append(args, end)
	clauses = append(clauses, fmt.Sprintf("%screated_at < $%d", prefix, idx))
	idx++

	clauses = append(clauses, fmt.Sprintf("%sis_count_tokens = FALSE", prefix))

	if groupID != nil && *groupID > 0 {
		args = append(args, *groupID)
		clauses = append(clauses, fmt.Sprintf("%sgroup_id = $%d", prefix, idx))
		idx++
	}
	if platform != "" {
		args = append(args, platform)
		clauses = append(clauses, fmt.Sprintf("%splatform = $%d", prefix, idx))
		idx++
	}

	return strings.Join(clauses, " AND "), args, idx
}

func (r *opsRepository) GetCockpitTopErrorUsers(ctx context.Context, filter *service.OpsDashboardFilter, limit int) ([]*service.OpsCockpitErrorUserItem, error) {
	if r == nil || r.db == nil {
		return nil, fmt.Errorf("nil ops repository")
	}
	if filter == nil {
		return nil, fmt.Errorf("nil filter")
	}
	if limit <= 0 || limit > 50 {
		limit = 10
	}

	start := filter.StartTime.UTC()
	end := filter.EndTime.UTC()
	basePred, errArgs, next := buildCockpitErrorPredicates(filter, start, end, "")
	latPred, _, _ := buildCockpitErrorPredicates(filter, start, end, "e")
	args := append(append([]any{}, errArgs...), limit)

	// Avoid ARRAY_AGG(... ORDER BY created_at DESC) over millions of error rows:
	// first aggregate counts per user + LIMIT N, then look up latest status/model
	// via LATERAL index scan on idx_ops_error_logs_user_time for only the top N users.
	q := `
WITH user_agg AS (
  SELECT
    user_id,
    COUNT(*) FILTER (WHERE COALESCE(error_owner, '') <> 'client')::bigint AS platform_err_count,
    COUNT(*) FILTER (WHERE COALESCE(error_owner, '') = 'client')::bigint AS client_err_count,
    COUNT(*)::bigint AS total_err_count,
    MAX(created_at) AS last_error_at
  FROM ops_error_logs
  WHERE ` + basePred + `
    AND user_id IS NOT NULL
    AND COALESCE(status_code, 0) >= 400
    AND COALESCE(status_code, 0) <> 499
  GROUP BY user_id
  ORDER BY platform_err_count DESC, total_err_count DESC, last_error_at DESC
  LIMIT $` + fmt.Sprintf("%d", next) + `
)
SELECT
  ua.user_id,
  COALESCE(u.email, '') AS user_email,
  COALESCE(u.username, '') AS username,
  ua.platform_err_count,
  ua.client_err_count,
  ua.total_err_count,
  COALESCE(lat.model_name, '') AS top_model,
  COALESCE(lat.status_code, 0) AS latest_status_code,
  ua.last_error_at
FROM user_agg ua
LEFT JOIN users u ON u.id = ua.user_id AND u.deleted_at IS NULL
LEFT JOIN LATERAL (
  SELECT
    COALESCE(e.status_code, 0) AS status_code,
    COALESCE(NULLIF(e.requested_model, ''), NULLIF(e.model, ''), '') AS model_name
  FROM ops_error_logs e
  WHERE e.user_id = ua.user_id
    AND ` + latPred + `
    AND COALESCE(e.status_code, 0) >= 400
    AND COALESCE(e.status_code, 0) <> 499
  ORDER BY e.created_at DESC
  LIMIT 1
) lat ON true
ORDER BY ua.platform_err_count DESC, ua.total_err_count DESC, ua.last_error_at DESC`

	rows, err := r.db.QueryContext(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()

	items := make([]*service.OpsCockpitErrorUserItem, 0, limit)
	for rows.Next() {
		item := &service.OpsCockpitErrorUserItem{}
		var lastErr time.Time
		if err := rows.Scan(
			&item.UserID,
			&item.UserEmail,
			&item.Username,
			&item.PlatformErrorCount,
			&item.ClientErrorCount,
			&item.TotalErrorCount,
			&item.TopModel,
			&item.LatestStatusCode,
			&lastErr,
		); err != nil {
			return nil, err
		}
		item.UserEmail = strings.TrimSpace(item.UserEmail)
		item.Username = strings.TrimSpace(item.Username)
		item.LastErrorAt = lastErr.UTC()
		items = append(items, item)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return items, nil
}
