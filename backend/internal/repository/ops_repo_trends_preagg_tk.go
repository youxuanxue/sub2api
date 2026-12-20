package repository

import (
	"context"
	"database/sql"
	"strings"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/service"
)

// getThroughputTrendPreaggregated serves long-window (bucketSeconds == 3600,
// i.e. >24h such as 7d/14d/30d/this_month) throughput trends from
// ops_metrics_hourly instead of scanning millions of raw usage_logs rows.
// Returns (nil, nil) if ops_metrics_hourly is empty for the range so the caller
// falls back to the raw query cleanly.
func (r *opsRepository) getThroughputTrendPreaggregated(
	ctx context.Context,
	filter *service.OpsDashboardFilter,
	start, end time.Time,
	bucketSeconds int,
) (*service.OpsThroughputTrendResponse, error) {
	aggFullStart := utcFloorToHour(start)
	aggFullEnd := utcFloorToHour(preaggSafeEnd(end))
	if !aggFullStart.Before(aggFullEnd) {
		return nil, nil
	}

	hw, args := hourlyMetricsScope(filter, aggFullStart, aggFullEnd)
	q := `
SELECT
  bucket_start,
  COALESCE(SUM(success_count + error_count_total), 0)::bigint AS request_count,
  COALESCE(SUM(token_consumed), 0)::bigint AS token_consumed
FROM ops_metrics_hourly
WHERE ` + hw + `
GROUP BY bucket_start
ORDER BY bucket_start ASC`

	rows, err := r.db.QueryContext(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()

	byBucket := make(map[int64]*service.OpsThroughputTrendPoint, 256)
	rowCount := 0
	for rows.Next() {
		var bucket time.Time
		var requests, tokens int64
		if err := rows.Scan(&bucket, &requests, &tokens); err != nil {
			return nil, err
		}
		rowCount++
		bUTC := bucket.UTC()
		byBucket[bUTC.Unix()] = &service.OpsThroughputTrendPoint{
			BucketStart:   bUTC,
			RequestCount:  requests,
			TokenConsumed: tokens,
			QPS:           roundTo1DP(float64(requests) / float64(bucketSeconds)),
			TPS:           roundTo1DP(float64(tokens) / float64(bucketSeconds)),
		}
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if rowCount == 0 {
		return nil, nil
	}

	// Merge at most ~1h of unaggregated tail from raw tables so the current hour
	// is up-to-date.
	if aggFullEnd.Before(end) {
		tailStart := maxTime(start, aggFullEnd)
		if tail, err := r.queryRawPartial(ctx, filter, tailStart, end); err == nil && tail != nil {
			tailReq := tail.successCount + tail.errorCountTotal
			if tailReq > 0 || tail.tokenConsumed > 0 {
				bUTC := utcFloorToHour(tailStart)
				pt := byBucket[bUTC.Unix()]
				if pt == nil {
					pt = &service.OpsThroughputTrendPoint{BucketStart: bUTC}
					byBucket[bUTC.Unix()] = pt
				}
				pt.RequestCount += tailReq
				pt.TokenConsumed += tail.tokenConsumed
				pt.QPS = roundTo1DP(float64(pt.RequestCount) / float64(bucketSeconds))
				pt.TPS = roundTo1DP(float64(pt.TokenConsumed) / float64(bucketSeconds))
			}
		}
	}

	points := make([]*service.OpsThroughputTrendPoint, 0, len(byBucket))
	for _, pt := range byBucket {
		points = append(points, pt)
	}
	points = fillOpsThroughputBuckets(start, end, bucketSeconds, points)

	platform := strings.TrimSpace(strings.ToLower(filter.Platform))
	groupID := filter.GroupID

	var byPlatform []*service.OpsThroughputPlatformBreakdownItem
	var topGroups []*service.OpsThroughputGroupBreakdownItem

	if platform == "" && (groupID == nil || *groupID <= 0) {
		items, err := r.getThroughputBreakdownByPlatformPreagg(ctx, aggFullStart, aggFullEnd)
		if err != nil {
			return nil, err
		}
		byPlatform = items
	} else if platform != "" && (groupID == nil || *groupID <= 0) {
		items, err := r.getThroughputTopGroupsByPlatformPreagg(ctx, aggFullStart, aggFullEnd, platform, 10)
		if err != nil {
			return nil, err
		}
		topGroups = items
	}

	return &service.OpsThroughputTrendResponse{
		Bucket:     opsBucketLabel(bucketSeconds),
		Points:     points,
		ByPlatform: byPlatform,
		TopGroups:  topGroups,
	}, nil
}

func (r *opsRepository) getThroughputBreakdownByPlatformPreagg(ctx context.Context, start, end time.Time) ([]*service.OpsThroughputPlatformBreakdownItem, error) {
	q := `
SELECT
  platform,
  COALESCE(SUM(success_count + error_count_total), 0)::bigint AS request_count,
  COALESCE(SUM(token_consumed), 0)::bigint AS token_consumed
FROM ops_metrics_hourly
WHERE bucket_start >= $1 AND bucket_start < $2
  AND platform IS NOT NULL AND platform <> '' AND platform <> 'unknown'
  AND group_id IS NULL
GROUP BY platform
ORDER BY request_count DESC`

	rows, err := r.db.QueryContext(ctx, q, start.UTC(), end.UTC())
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()

	items := make([]*service.OpsThroughputPlatformBreakdownItem, 0, 8)
	for rows.Next() {
		var item service.OpsThroughputPlatformBreakdownItem
		if err := rows.Scan(&item.Platform, &item.RequestCount, &item.TokenConsumed); err != nil {
			return nil, err
		}
		items = append(items, &item)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return items, nil
}

func (r *opsRepository) getThroughputTopGroupsByPlatformPreagg(ctx context.Context, start, end time.Time, platform string, limit int) ([]*service.OpsThroughputGroupBreakdownItem, error) {
	if limit <= 0 || limit > 100 {
		limit = 10
	}
	q := `
SELECT
  h.group_id,
  COALESCE(g.name, '') AS group_name,
  COALESCE(SUM(h.success_count + h.error_count_total), 0)::bigint AS request_count,
  COALESCE(SUM(h.token_consumed), 0)::bigint AS token_consumed
FROM ops_metrics_hourly h
LEFT JOIN groups g ON g.id = h.group_id AND g.deleted_at IS NULL
WHERE h.bucket_start >= $1 AND h.bucket_start < $2
  AND h.platform = $3
  AND h.group_id IS NOT NULL
GROUP BY h.group_id, g.name
ORDER BY request_count DESC
LIMIT $4`

	rows, err := r.db.QueryContext(ctx, q, start.UTC(), end.UTC(), strings.TrimSpace(strings.ToLower(platform)), limit)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()

	items := make([]*service.OpsThroughputGroupBreakdownItem, 0, limit)
	for rows.Next() {
		var item service.OpsThroughputGroupBreakdownItem
		var name sql.NullString
		if err := rows.Scan(&item.GroupID, &name, &item.RequestCount, &item.TokenConsumed); err != nil {
			return nil, err
		}
		if name.Valid {
			item.GroupName = name.String
		}
		items = append(items, &item)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return items, nil
}
