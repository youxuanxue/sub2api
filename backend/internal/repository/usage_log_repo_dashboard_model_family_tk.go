package repository

import (
	"context"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/pkg/timezone"
	"github.com/Wei-Shaw/sub2api/internal/pkg/usagestats"
)

// GetDashboardModelFamilyStats returns cumulative + today dashboard stats
// grouped by canonical model family (deepseek, kimi, qwen, glm, minimax,
// doubao, anthropic, openai, google, grok, etc.).
//
// It reads completed historical days strictly before today from
// usage_dashboard_model_daily and today's live rows from usage_logs so there is
// zero double-counting and millisecond query latency. Returns (nil, nil) when
// the model daily backfill sentinel is absent so callers fail open gracefully.
func (r *usageLogRepository) GetDashboardModelFamilyStats(ctx context.Context) ([]usagestats.PlatformDashboardStats, error) {
	ready, err := r.modelDailyBackfilled(ctx)
	if err != nil {
		return nil, err
	}
	if !ready {
		return nil, nil
	}

	todayStart := timezone.Today()
	todayEnd := todayStart.Add(24 * time.Hour)
	rows := make([]usagestats.PlatformDashboardStats, 0, 32)

	// Historical completed days (< today) from the pre-aggregated rollup table.
	histQuery := `
		SELECT
			model,
			COALESCE(SUM(total_requests), 0),
			COALESCE(SUM(input_tokens + output_tokens + cache_creation_tokens + cache_read_tokens), 0),
			COALESCE(SUM(actual_cost), 0)
		FROM usage_dashboard_model_daily
		WHERE bucket_date > DATE '` + modelDailyBackfillMarkerDate + `'
		  AND bucket_date < $1::date
		GROUP BY model
	`
	histRows, err := r.sql.QueryContext(ctx, histQuery, todayStart)
	if err != nil {
		return nil, err
	}
	for histRows.Next() {
		var model string
		var reqs, toks int64
		var cost float64
		if err := histRows.Scan(&model, &reqs, &toks, &cost); err != nil {
			_ = histRows.Close()
			return nil, err
		}
		rows = append(rows, usagestats.PlatformDashboardStats{
			Platform:        usagestats.ClassifyDashboardModelFamily(model),
			TotalRequests:   reqs,
			TotalTokens:     toks,
			TotalActualCost: cost,
		})
	}
	if err := histRows.Close(); err != nil {
		return nil, err
	}
	if err := histRows.Err(); err != nil {
		return nil, err
	}

	// Today's live rows from usage_logs (added into both Total* and Today*).
	const todayQuery = `
		SELECT
			COALESCE(NULLIF(TRIM(requested_model), ''), model) AS model,
			COUNT(*),
			COALESCE(SUM(input_tokens + output_tokens + cache_creation_tokens + cache_read_tokens), 0),
			COALESCE(SUM(actual_cost), 0)
		FROM usage_logs
		WHERE created_at >= $1 AND created_at < $2
		GROUP BY 1
	`
	todayRows, err := r.sql.QueryContext(ctx, todayQuery, todayStart, todayEnd)
	if err != nil {
		return nil, err
	}
	for todayRows.Next() {
		var model string
		var reqs, toks int64
		var cost float64
		if err := todayRows.Scan(&model, &reqs, &toks, &cost); err != nil {
			_ = todayRows.Close()
			return nil, err
		}
		rows = append(rows, usagestats.PlatformDashboardStats{
			Platform:        usagestats.ClassifyDashboardModelFamily(model),
			TotalRequests:   reqs,
			TotalTokens:     toks,
			TotalActualCost: cost,
			TodayRequests:   reqs,
			TodayTokens:     toks,
			TodayActualCost: cost,
		})
	}
	if err := todayRows.Close(); err != nil {
		return nil, err
	}
	if err := todayRows.Err(); err != nil {
		return nil, err
	}

	return usagestats.AggregateDashboardModelFamilyStats(rows), nil
}
