package repository

import (
	"context"
	"database/sql"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/Wei-Shaw/sub2api/internal/service"
)

func clampAutoRoutingUTF8(s string, maxBytes int) string {
	s = strings.TrimSpace(s)
	if maxBytes <= 0 || len(s) <= maxBytes {
		return s
	}
	s = s[:maxBytes]
	for len(s) > 0 && !utf8.ValidString(s) {
		s = s[:len(s)-1]
	}
	return s
}

type autoRoutingLedgerRepository struct {
	db *sql.DB
}

// NewAutoRoutingLedgerRepository builds the Postgres-backed repository for
// tk_auto_routing_ledger. Nil-safe: returns nil when db is nil.
func NewAutoRoutingLedgerRepository(db *sql.DB) service.AutoRoutingLedgerRepository {
	if db == nil {
		return nil
	}
	return &autoRoutingLedgerRepository{db: db}
}

const insertAutoRoutingLedgerSQL = `
INSERT INTO tk_auto_routing_ledger (
	request_id,
	user_id,
	api_key_id,
	group_id,
	session_key,
	requested_model,
	actual_routed_model,
	baseline_model,
	route_mode,
	route_tier,
	route_reason,
	classifier_source,
	complexity_score,
	sticky_hit,
	escalated,
	health_avoided,
	input_tokens,
	output_tokens,
	cache_creation_tokens,
	cache_read_tokens,
	rate_multiplier,
	actual_cost,
	baseline_cost,
	saved_cost,
	routing_fee_mode,
	routing_fee_cost,
	created_at
) VALUES (
	$1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12,
	$13, $14, $15, $16, $17, $18, $19, $20, $21, $22, $23, $24, $25, $26, $27
)
ON CONFLICT (request_id) DO NOTHING
`

func (r *autoRoutingLedgerRepository) RecordDecisionSettlement(ctx context.Context, entry *service.TKAutoRoutingLedgerEntry) error {
	if r == nil || r.db == nil || entry == nil {
		return nil
	}
	requestID := clampAutoRoutingUTF8(entry.RequestID, 255)
	if requestID == "" {
		return fmt.Errorf("empty auto routing ledger request_id")
	}
	createdAt := entry.CreatedAt
	if createdAt.IsZero() {
		createdAt = time.Now()
	}
	var groupID sql.NullInt64
	if entry.GroupID != nil && *entry.GroupID > 0 {
		groupID = sql.NullInt64{Int64: *entry.GroupID, Valid: true}
	}
	_, err := r.db.ExecContext(
		ctx,
		insertAutoRoutingLedgerSQL,
		requestID,
		entry.UserID,
		entry.APIKeyID,
		groupID,
		clampAutoRoutingUTF8(entry.SessionKey, 255),
		clampAutoRoutingUTF8(entry.RequestedModel, 255),
		clampAutoRoutingUTF8(entry.ActualRoutedModel, 255),
		clampAutoRoutingUTF8(entry.BaselineModel, 255),
		clampAutoRoutingUTF8(entry.RouteMode, 32),
		clampAutoRoutingUTF8(entry.RouteTier, 32),
		clampAutoRoutingUTF8(entry.RouteReason, 255),
		clampAutoRoutingUTF8(entry.ClassifierSource, 64),
		entry.ComplexityScore,
		entry.StickyHit,
		entry.Escalated,
		entry.HealthAvoided,
		entry.InputTokens,
		entry.OutputTokens,
		entry.CacheCreationTokens,
		entry.CacheReadTokens,
		entry.RateMultiplier,
		entry.ActualCost,
		entry.BaselineCost,
		entry.SavedCost,
		clampAutoRoutingUTF8(entry.RoutingFeeMode, 32),
		entry.RoutingFeeCost,
		createdAt,
	)
	if err != nil {
		return fmt.Errorf("insert tk_auto_routing_ledger: %w", err)
	}
	return nil
}

func (r *autoRoutingLedgerRepository) GetUserSavingsSummary(
	ctx context.Context,
	userID int64,
	apiKeyID *int64,
	startTime, endTime time.Time,
) (*service.TKAutoRoutingSavingsSummary, error) {
	out := &service.TKAutoRoutingSavingsSummary{}
	if r == nil || r.db == nil || userID <= 0 {
		return out, nil
	}

	whereClause, args := buildAutoRoutingLedgerFilter(userID, apiKeyID, startTime, endTime)
	totalsQuery := `
SELECT
	COUNT(*),
	COALESCE(SUM(actual_cost), 0),
	COALESCE(SUM(baseline_cost), 0),
	COALESCE(SUM(saved_cost), 0),
	COALESCE(SUM(CASE WHEN health_avoided THEN 1 ELSE 0 END), 0),
	COALESCE(SUM(CASE WHEN sticky_hit THEN 1 ELSE 0 END), 0),
	COALESCE(SUM(CASE WHEN escalated THEN 1 ELSE 0 END), 0),
	COALESCE(SUM(CASE WHEN escalated AND (LOWER(route_reason) LIKE '%tool_error%' OR LOWER(route_reason) LIKE '%auto_rescue%') THEN 1 ELSE 0 END), 0),
	COALESCE(SUM(CASE WHEN escalated AND (LOWER(route_reason) LIKE '%tool_error%' OR LOWER(route_reason) LIKE '%auto_rescue%') THEN baseline_cost * 3.0 ELSE 0 END), 0)
FROM tk_auto_routing_ledger
` + whereClause

	if err := r.db.QueryRowContext(ctx, totalsQuery, args...).Scan(
		&out.TotalRequests,
		&out.TotalActualCost,
		&out.TotalBaselineCost,
		&out.TotalSavedCost,
		&out.HealthAvoidedCount,
		&out.StickyProtectedCount,
		&out.EscalatedCount,
		&out.AutoRescueCount,
		&out.EstLoopStopLossUSD,
	); err != nil {
		return nil, fmt.Errorf("query tk_auto_routing_ledger summary: %w", err)
	}
	if out.TotalBaselineCost > 0 {
		out.SavingsPct = (out.TotalSavedCost / out.TotalBaselineCost) * 100.0
	}
	if out.TotalRequests == 0 {
		return out, nil
	}

	byModeQuery := `
SELECT
	route_mode,
	COUNT(*),
	COALESCE(SUM(actual_cost), 0),
	COALESCE(SUM(baseline_cost), 0),
	COALESCE(SUM(saved_cost), 0)
FROM tk_auto_routing_ledger
` + whereClause + `
GROUP BY route_mode
ORDER BY route_mode ASC
`
	rows, err := r.db.QueryContext(ctx, byModeQuery, args...)
	if err != nil {
		return nil, fmt.Errorf("query tk_auto_routing_ledger by_mode: %w", err)
	}
	defer func() { _ = rows.Close() }()

	for rows.Next() {
		var m service.TKAutoRoutingModeSavings
		if scanErr := rows.Scan(&m.RouteMode, &m.RequestCount, &m.ActualCost, &m.BaselineCost, &m.SavedCost); scanErr != nil {
			return nil, fmt.Errorf("scan tk_auto_routing_ledger by_mode: %w", scanErr)
		}
		if m.BaselineCost > 0 {
			m.SavingsPct = (m.SavedCost / m.BaselineCost) * 100.0
		}
		out.ByMode = append(out.ByMode, m)
	}
	if rowsErr := rows.Err(); rowsErr != nil {
		return nil, fmt.Errorf("iterate tk_auto_routing_ledger by_mode: %w", rowsErr)
	}
	return out, nil
}

func (r *autoRoutingLedgerRepository) ListRecentUserDecisions(
	ctx context.Context,
	userID int64,
	apiKeyID *int64,
	startTime, endTime time.Time,
	limit int,
) ([]service.TKAutoRoutingLedgerEntry, error) {
	if r == nil || r.db == nil || userID <= 0 {
		return nil, nil
	}
	if limit <= 0 {
		limit = 20
	}
	if limit > 100 {
		limit = 100
	}
	whereClause, args := buildAutoRoutingLedgerFilter(userID, apiKeyID, startTime, endTime)
	args = append(args, limit)
	query := fmt.Sprintf(`
SELECT
	id, request_id, user_id, api_key_id, group_id, session_key,
	requested_model, actual_routed_model, baseline_model, route_mode, route_tier, route_reason,
	classifier_source, complexity_score, sticky_hit, escalated, health_avoided,
	input_tokens, output_tokens, cache_creation_tokens, cache_read_tokens,
	rate_multiplier, actual_cost, baseline_cost, saved_cost, routing_fee_mode, routing_fee_cost, created_at
FROM tk_auto_routing_ledger
%s
ORDER BY created_at DESC
LIMIT $%d
`, whereClause, len(args))

	rows, err := r.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("query tk_auto_routing_ledger recent: %w", err)
	}
	defer func() { _ = rows.Close() }()

	var out []service.TKAutoRoutingLedgerEntry
	for rows.Next() {
		var e service.TKAutoRoutingLedgerEntry
		var gid sql.NullInt64
		if scanErr := rows.Scan(
			&e.ID, &e.RequestID, &e.UserID, &e.APIKeyID, &gid, &e.SessionKey,
			&e.RequestedModel, &e.ActualRoutedModel, &e.BaselineModel, &e.RouteMode, &e.RouteTier, &e.RouteReason,
			&e.ClassifierSource, &e.ComplexityScore, &e.StickyHit, &e.Escalated, &e.HealthAvoided,
			&e.InputTokens, &e.OutputTokens, &e.CacheCreationTokens, &e.CacheReadTokens,
			&e.RateMultiplier, &e.ActualCost, &e.BaselineCost, &e.SavedCost, &e.RoutingFeeMode, &e.RoutingFeeCost, &e.CreatedAt,
		); scanErr != nil {
			return nil, fmt.Errorf("scan tk_auto_routing_ledger recent: %w", scanErr)
		}
		if gid.Valid {
			val := gid.Int64
			e.GroupID = &val
		}
		out = append(out, e)
	}
	if rowsErr := rows.Err(); rowsErr != nil {
		return nil, fmt.Errorf("iterate tk_auto_routing_ledger recent: %w", rowsErr)
	}
	return out, nil
}

func (r *autoRoutingLedgerRepository) GetUserDecisionsByRequestIDs(
	ctx context.Context,
	userID int64,
	requestIDs []string,
) (map[string]service.TKAutoRoutingLedgerEntry, error) {
	if r == nil || r.db == nil || userID <= 0 || len(requestIDs) == 0 {
		return nil, nil
	}
	seen := make(map[string]struct{}, len(requestIDs))
	args := make([]any, 0, len(requestIDs)+1)
	args = append(args, userID)
	placeholders := make([]string, 0, len(requestIDs))
	for _, raw := range requestIDs {
		id := strings.TrimSpace(raw)
		if id == "" {
			continue
		}
		if _, ok := seen[id]; ok {
			continue
		}
		seen[id] = struct{}{}
		args = append(args, id)
		placeholders = append(placeholders, fmt.Sprintf("$%d", len(args)))
		if len(placeholders) >= 100 {
			break
		}
	}
	if len(placeholders) == 0 {
		return nil, nil
	}

	query := fmt.Sprintf(`
SELECT
	id, request_id, user_id, api_key_id, group_id, session_key,
	requested_model, actual_routed_model, baseline_model, route_mode, route_tier, route_reason,
	classifier_source, complexity_score, sticky_hit, escalated, health_avoided,
	input_tokens, output_tokens, cache_creation_tokens, cache_read_tokens,
	rate_multiplier, actual_cost, baseline_cost, saved_cost, routing_fee_mode, routing_fee_cost, created_at
FROM tk_auto_routing_ledger
WHERE user_id = $1 AND request_id IN (%s)
`, strings.Join(placeholders, ", "))

	rows, err := r.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("query tk_auto_routing_ledger by request_ids: %w", err)
	}
	defer func() { _ = rows.Close() }()

	out := make(map[string]service.TKAutoRoutingLedgerEntry, len(placeholders))
	for rows.Next() {
		var e service.TKAutoRoutingLedgerEntry
		var gid sql.NullInt64
		if scanErr := rows.Scan(
			&e.ID, &e.RequestID, &e.UserID, &e.APIKeyID, &gid, &e.SessionKey,
			&e.RequestedModel, &e.ActualRoutedModel, &e.BaselineModel, &e.RouteMode, &e.RouteTier, &e.RouteReason,
			&e.ClassifierSource, &e.ComplexityScore, &e.StickyHit, &e.Escalated, &e.HealthAvoided,
			&e.InputTokens, &e.OutputTokens, &e.CacheCreationTokens, &e.CacheReadTokens,
			&e.RateMultiplier, &e.ActualCost, &e.BaselineCost, &e.SavedCost, &e.RoutingFeeMode, &e.RoutingFeeCost, &e.CreatedAt,
		); scanErr != nil {
			return nil, fmt.Errorf("scan tk_auto_routing_ledger by request_ids: %w", scanErr)
		}
		if gid.Valid {
			val := gid.Int64
			e.GroupID = &val
		}
		out[e.RequestID] = e
	}
	if rowsErr := rows.Err(); rowsErr != nil {
		return nil, fmt.Errorf("iterate tk_auto_routing_ledger by request_ids: %w", rowsErr)
	}
	return out, nil
}

func buildAutoRoutingLedgerFilter(userID int64, apiKeyID *int64, startTime, endTime time.Time) (string, []any) {
	conds := []string{"user_id = $1"}
	args := []any{userID}
	if apiKeyID != nil && *apiKeyID > 0 {
		args = append(args, *apiKeyID)
		conds = append(conds, fmt.Sprintf("api_key_id = $%d", len(args)))
	}
	if !startTime.IsZero() {
		args = append(args, startTime)
		conds = append(conds, fmt.Sprintf("created_at >= $%d", len(args)))
	}
	if !endTime.IsZero() {
		args = append(args, endTime)
		conds = append(conds, fmt.Sprintf("created_at <= $%d", len(args)))
	}
	return "WHERE " + strings.Join(conds, " AND "), args
}
