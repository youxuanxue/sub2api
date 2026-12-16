package repository

import (
	"context"
	"database/sql"
	"fmt"
	"regexp"
	"strings"

	"github.com/Wei-Shaw/sub2api/internal/service"
)

// The coalescer's prefix represents suppressed occurrences plus the current row,
// not additional failures to add to COUNT(*). Restrict weights to local client
// rejections; upstream/user-controlled messages must never amplify paging.
// Limit the numeric capture before casting so malformed/oversized messages
// cannot break evaluation. 18 digits fit int64; SUM(bigint) uses numeric.
const opsCoalescedPrefixSQL = `^\[repeated x([1-9][0-9]{0,17}) in the preceding 60s\] `

// opsClientSelfAPIKeyQuotaPrefixSQL matches local client 429 messages emitted
// when a downstream customer's own TokenKey API key reaches its self-configured
// total dollar quota or rolling 5h/1d/7d spending window (with or without the
// 60s coalescer prefix). Valid in both PostgreSQL POSIX ERE (~*) and Go RE2.
const opsClientSelfAPIKeyQuotaPrefixSQL = `^(\[repeated x[1-9][0-9]{0,17} in the preceding 60s\] )?api key (额度已用完|5小时限额已用完|日限额已用完|7天限额已用完|quota exhausted)`

var opsClientSelfAPIKeyQuotaPrefixRE = regexp.MustCompile(`(?i)` + opsClientSelfAPIKeyQuotaPrefixSQL)

func isClientSelfAPIKeyQuotaExhausted429(statusCode int, upstreamStatusCode *int, upstreamErrorMessage, errorMessage string) bool {
	if statusCode != 429 || upstreamStatusCode != nil || upstreamErrorMessage != "" {
		return false
	}
	return opsClientSelfAPIKeyQuotaPrefixRE.MatchString(errorMessage)
}

// opsClientEmailVerificationRequiredSQL matches local client 403 rejections emitted
// when an unverified account with email_verification_required=true tests its API key
// before clicking the verification link / entering OTP (with or without 60s coalescer prefix).
const opsClientEmailVerificationRequiredSQL = `^(\[repeated x[1-9][0-9]{0,17} in the preceding 60s\] )?账户需先完成邮箱验证`

var opsClientEmailVerificationRequiredRE = regexp.MustCompile(`(?i)` + opsClientEmailVerificationRequiredSQL)

func isClientEmailVerificationRequired403(statusCode int, upstreamStatusCode *int, upstreamErrorMessage, errorMessage string) bool {
	if statusCode != 403 || upstreamStatusCode != nil || upstreamErrorMessage != "" {
		return false
	}
	return opsClientEmailVerificationRequiredRE.MatchString(errorMessage)
}

const opsFailureOccurrenceSQL = `CASE
  WHEN error_owner = 'client'
    AND error_phase IN ('request', 'auth') AND status_code >= 400
    AND api_key_id IS NOT NULL AND upstream_status_code IS NULL
    AND upstream_error_message IS NULL AND upstream_error_detail IS NULL
    AND (upstream_errors IS NULL OR upstream_errors = '[]'::jsonb)
  THEN COALESCE(substring(error_message FROM '` + opsCoalescedPrefixSQL + `')::bigint, 1)
  ELSE 1 END`

// CountUserVisibleFailures counts terminal failures that a real, attributable
// customer request saw. It deliberately ignores recovered upstream rows
// (status_code < 400) and count_tokens probes via buildErrorWhere.
func (r *opsRepository) CountUserVisibleFailures(ctx context.Context, filter *service.OpsDashboardFilter, ownerScope string) (int64, error) {
	if r == nil || r.db == nil {
		return 0, fmt.Errorf("nil ops repository")
	}
	if filter == nil {
		return 0, fmt.Errorf("nil filter")
	}
	where, args, _ := buildUserVisibleFailureWhere(filter, ownerScope, 1)
	q := `SELECT COALESCE(SUM(` + opsFailureOccurrenceSQL + `), 0) FROM ops_error_logs ` + where

	var n int64
	if err := r.db.QueryRowContext(ctx, q, args...).Scan(&n); err != nil {
		return 0, err
	}
	return n, nil
}

func (r *opsRepository) GetUserVisibleFailureBreakdown(ctx context.Context, filter *service.OpsDashboardFilter, ownerScope string, limit int) (*service.OpsUserVisibleFailureBreakdown, error) {
	if r == nil || r.db == nil {
		return nil, fmt.Errorf("nil ops repository")
	}
	if filter == nil {
		return nil, nil
	}
	if limit <= 0 {
		limit = 3
	}

	failures, err := r.CountUserVisibleFailures(ctx, filter, ownerScope)
	if err != nil {
		return nil, err
	}
	successes, _, err := r.queryUsageCounts(ctx, filter, filter.StartTime.UTC(), filter.EndTime.UTC())
	if err != nil {
		return nil, err
	}

	users, err := r.topUserVisibleFailureUsers(ctx, filter, ownerScope, limit)
	if err != nil {
		return nil, err
	}
	surfaces, err := r.topUserVisibleFailureSurfaces(ctx, filter, ownerScope, limit)
	if err != nil {
		return nil, err
	}
	roots, err := r.topUserVisibleFailureRoots(ctx, filter, ownerScope, limit)
	if err != nil {
		return nil, err
	}

	return &service.OpsUserVisibleFailureBreakdown{
		Failures:  failures,
		Successes: successes,
		Users:     users,
		Surfaces:  surfaces,
		Roots:     roots,
	}, nil
}

func buildUserVisibleFailureWhere(filter *service.OpsDashboardFilter, ownerScope string, startIndex int) (string, []any, int) {
	where, args, next := buildErrorWhere(filter, filter.StartTime.UTC(), filter.EndTime.UTC(), startIndex)
	where += " AND COALESCE(status_code, 0) >= 400"
	// Attribution is direct only. The deleted_key_owner_user_id fallback was
	// removed with its writer (see docs/approved/ops-error-logs-column-contract.md):
	// prod measured 0 attributable rows, so the fallback only widened the SLA
	// numerator's schema surface without ever adding a row to it.
	where += " AND user_id IS NOT NULL"
	switch strings.TrimSpace(ownerScope) {
	case "client":
		where += " AND COALESCE(error_owner, '') = 'client'"
		// Caller disconnects are expected client behaviour, not an actionable
		// request-shape incident. Keep them in raw logs, but exclude them from
		// the client-visible alert numerator.
		where += " AND COALESCE(status_code, 0) <> 499"
		where += " AND LOWER(CONCAT_WS(' ', error_message, upstream_error_message)) NOT LIKE '%context canceled%'"
		where += " AND LOWER(CONCAT_WS(' ', error_message, upstream_error_message)) NOT LIKE '%context cancelled%'"
		// Customer self-configured per-API-key total dollar quota and rolling
		// 5h/1d/7d spending limits (local HTTP 429 with no upstream hop) reflect
		// customer budget policy rather than an integration defect. Keep raw rows
		// in ops_error_logs, but exclude them from client_visible_failure_count.
		where += " AND NOT (COALESCE(status_code, 0) = 429 AND upstream_status_code IS NULL AND COALESCE(upstream_error_message, '') = '' AND COALESCE(error_message, '') ~* '" + opsClientSelfAPIKeyQuotaPrefixSQL + "')"
		// Unverified B2B/ToB customer testing their API key before completing email
		// verification is an expected policy gate, not a platform/client incident.
		where += " AND NOT (COALESCE(status_code, 0) = 403 AND upstream_status_code IS NULL AND COALESCE(upstream_error_message, '') = '' AND COALESCE(error_message, '') ~* '" + opsClientEmailVerificationRequiredSQL + "')"
	default:
		where += " AND COALESCE(error_owner, '') IN ('provider', 'platform')"
	}
	return where, args, next
}

func (r *opsRepository) topUserVisibleFailureUsers(ctx context.Context, filter *service.OpsDashboardFilter, ownerScope string, limit int) ([]*service.OpsUserVisibleFailureUser, error) {
	where, args, next := buildUserVisibleFailureWhere(filter, ownerScope, 1)
	args = append(args, limit)
	q := `WITH base AS (
  SELECT * FROM ops_error_logs ` + where + `
)
SELECT
  COALESCE(l.user_id, 0) AS user_id,
  COALESCE(u.email, '') AS user_email,
  COALESCE(ak.name, '') AS api_key_name,
  COALESCE(ak.routing_mode, '') AS api_key_routing_mode,
  COALESCE(g.name, '') AS group_name,
  SUM(` + opsFailureOccurrenceSQL + `) AS n
FROM base l
LEFT JOIN users u ON u.id = l.user_id
LEFT JOIN api_keys ak ON ak.id = l.api_key_id AND ak.deleted_at IS NULL
LEFT JOIN groups g ON g.id = l.group_id AND g.deleted_at IS NULL
GROUP BY 1, 2, 3, 4, 5
ORDER BY n DESC, user_id ASC
LIMIT $` + fmt.Sprintf("%d", next)

	rows, err := r.db.QueryContext(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()

	out := make([]*service.OpsUserVisibleFailureUser, 0, limit)
	for rows.Next() {
		row := &service.OpsUserVisibleFailureUser{}
		if err := rows.Scan(&row.UserID, &row.UserEmail, &row.APIKeyName, &row.APIKeyRoutingMode, &row.GroupName, &row.Count); err != nil {
			return nil, err
		}
		out = append(out, row)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return out, nil
}

func (r *opsRepository) topUserVisibleFailureSurfaces(ctx context.Context, filter *service.OpsDashboardFilter, ownerScope string, limit int) ([]*service.OpsUserVisibleFailureSurface, error) {
	where, args, next := buildUserVisibleFailureWhere(filter, ownerScope, 1)
	args = append(args, limit)
	q := `WITH base AS (
  SELECT * FROM ops_error_logs ` + where + `
)
SELECT
  COALESCE(status_code, 0) AS status_code,
  COALESCE(upstream_status_code, 0) AS upstream_status_code,
  COALESCE(error_type, '') AS error_type,
  SUM(` + opsFailureOccurrenceSQL + `) AS n
FROM base
GROUP BY 1, 2, 3
ORDER BY n DESC, status_code ASC, upstream_status_code ASC
LIMIT $` + fmt.Sprintf("%d", next)

	rows, err := r.db.QueryContext(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()

	out := make([]*service.OpsUserVisibleFailureSurface, 0, limit)
	for rows.Next() {
		row := &service.OpsUserVisibleFailureSurface{}
		if err := rows.Scan(&row.StatusCode, &row.UpstreamStatusCode, &row.ErrorType, &row.Count); err != nil {
			return nil, err
		}
		out = append(out, row)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return out, nil
}

func (r *opsRepository) topUserVisibleFailureRoots(ctx context.Context, filter *service.OpsDashboardFilter, ownerScope string, limit int) ([]*service.OpsUserVisibleFailureRoot, error) {
	where, args, next := buildUserVisibleFailureWhere(filter, ownerScope, 1)
	args = append(args, limit)
	q := `WITH base AS (
  SELECT * FROM ops_error_logs ` + where + `
)
SELECT
  COALESCE(error_phase, '') AS phase,
  COALESCE(error_owner, '') AS owner,
  COALESCE(platform, '') AS platform,
  COALESCE(NULLIF(requested_model, ''), NULLIF(model, ''), '(unknown)') AS model,
  COALESCE(account_id, 0) AS account_id,
  left(regexp_replace(regexp_replace(COALESCE(upstream_error_message, error_message, ''), '` + opsCoalescedPrefixSQL + `', ''), E'[\\n\\r]+', ' ', 'g'), 96) AS msg,
  SUM(` + opsFailureOccurrenceSQL + `) AS n
FROM base
GROUP BY 1, 2, 3, 4, 5, 6
ORDER BY n DESC, platform ASC, model ASC
LIMIT $` + fmt.Sprintf("%d", next)

	rows, err := r.db.QueryContext(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()

	out := make([]*service.OpsUserVisibleFailureRoot, 0, limit)
	for rows.Next() {
		row := &service.OpsUserVisibleFailureRoot{}
		var accountID sql.NullInt64
		if err := rows.Scan(&row.Phase, &row.Owner, &row.Platform, &row.Model, &accountID, &row.Message, &row.Count); err != nil {
			return nil, err
		}
		if accountID.Valid {
			row.AccountID = accountID.Int64
		}
		out = append(out, row)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return out, nil
}
