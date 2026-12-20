package repository

import (
	"context"
	"database/sql"
	"fmt"
	"math"
	"strings"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/service"
)

// Compile-time check that *opsRepository implements service.OpsCockpitInsightsRepository.
var _ service.OpsCockpitInsightsRepository = (*opsRepository)(nil)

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
	// Alias acc avoids colliding with buildUsageWhere's optional `LEFT JOIN accounts a`.
	q := `
SELECT
  CASE
    WHEN COALESCE(acc.priority, 50) >= 50 THEN 'tier3_paid_fallback'
    WHEN COALESCE(acc.type, '') IN ('oauth', 'setup-token') THEN 'tier1_free_oauth'
    ELSE 'tier2_direct_grant'
  END AS tier,
  COUNT(*)::bigint AS req_count,
  COALESCE(SUM(ul.actual_cost), 0)::float8 AS actual_cost,
  COALESCE(SUM(ul.total_cost), 0)::float8 AS total_cost
FROM usage_logs ul
` + join + `
LEFT JOIN accounts acc ON acc.id = ul.account_id
` + where + `
GROUP BY 1`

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
	usageJoin, usageWhere, usageArgs, next := buildUsageWhere(filter, start, end, 1)
	errWhere, errArgs, next2 := buildErrorWhere(filter, start, end, next)

	args := make([]any, 0, len(usageArgs)+len(errArgs)+1)
	args = append(args, usageArgs...)
	args = append(args, errArgs...)
	args = append(args, limit)

	q := `
WITH usage_agg AS (
  SELECT
    COALESCE(NULLIF(ul.requested_model, ''), ul.model) AS model,
    COALESCE(MIN(NULLIF(grp.platform, '')), MIN(NULLIF(acc.platform, '')), '') AS platform,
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
  LEFT JOIN groups grp ON grp.id = ul.group_id
  LEFT JOIN accounts acc ON acc.id = ul.account_id
  ` + usageWhere + `
  GROUP BY 1
),
err_base AS (
  SELECT * FROM ops_error_logs ` + errWhere + `
    AND COALESCE(status_code, 0) >= 400
),
err_agg AS (
  SELECT
    COALESCE(NULLIF(requested_model, ''), NULLIF(model, ''), '(unknown)') AS model,
    COALESCE(MIN(NULLIF(platform, '')), '') AS platform,
    COUNT(*) FILTER (WHERE COALESCE(error_owner, '') <> 'client')::bigint AS platform_err_count,
    COUNT(*) FILTER (WHERE COALESCE(error_owner, '') = 'client')::bigint AS client_err_count,
    COUNT(*) FILTER (WHERE COALESCE(upstream_status_code, 0) IN (429, 529) OR COALESCE(status_code, 0) IN (429, 529))::bigint AS rate_limit_429_count
  FROM err_base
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

	errWhere, errArgs, next := buildErrorWhere(filter, filter.StartTime.UTC(), filter.EndTime.UTC(), 1)
	args := append(append([]any{}, errArgs...), limit)

	q := `
WITH base AS (
  SELECT
    user_id,
    COALESCE(error_owner, '') AS error_owner,
    COALESCE(status_code, 0) AS status_code,
    COALESCE(NULLIF(requested_model, ''), NULLIF(model, ''), '') AS model_name,
    created_at
  FROM ops_error_logs
  ` + errWhere + `
    AND user_id IS NOT NULL
    AND COALESCE(status_code, 0) >= 400
    AND COALESCE(status_code, 0) <> 499
),
user_agg AS (
  SELECT
    user_id,
    COUNT(*) FILTER (WHERE error_owner <> 'client')::bigint AS platform_err_count,
    COUNT(*) FILTER (WHERE error_owner = 'client')::bigint AS client_err_count,
    COUNT(*)::bigint AS total_err_count,
    MAX(created_at) AS last_error_at,
    (ARRAY_AGG(status_code ORDER BY created_at DESC))[1] AS latest_status_code,
    (ARRAY_AGG(model_name ORDER BY created_at DESC) FILTER (WHERE model_name <> ''))[1] AS top_model
  FROM base
  GROUP BY user_id
)
SELECT
  ua.user_id,
  COALESCE(u.email, '') AS user_email,
  COALESCE(u.username, '') AS username,
  ua.platform_err_count,
  ua.client_err_count,
  ua.total_err_count,
  COALESCE(ua.top_model, '') AS top_model,
  COALESCE(ua.latest_status_code, 0) AS latest_status_code,
  ua.last_error_at
FROM user_agg ua
LEFT JOIN users u ON u.id = ua.user_id AND u.deleted_at IS NULL
ORDER BY ua.platform_err_count DESC, ua.total_err_count DESC, ua.last_error_at DESC
LIMIT $` + fmt.Sprintf("%d", next)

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
