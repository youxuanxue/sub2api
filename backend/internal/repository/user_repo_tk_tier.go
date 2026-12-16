package repository

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"time"

	"entgo.io/ent/dialect"
	entsql "entgo.io/ent/dialect/sql"
	dbent "github.com/Wei-Shaw/sub2api/ent"
	"github.com/Wei-Shaw/sub2api/ent/apikey"
	dbgroup "github.com/Wei-Shaw/sub2api/ent/group"
	"github.com/Wei-Shaw/sub2api/ent/predicate"
	"github.com/Wei-Shaw/sub2api/ent/schema/mixins"
	dbuser "github.com/Wei-Shaw/sub2api/ent/user"
	"github.com/Wei-Shaw/sub2api/ent/usersubscription"
	"github.com/Wei-Shaw/sub2api/internal/service"
)

// userTierCountsScanRow maps the single-row aggregate returned by CountUsersByTier.
type userTierCountsScanRow struct {
	All        int64 `sql:"all_count"`
	ActivePaid int64 `sql:"active_paid_count"`
	TrialWatch int64 `sql:"trial_watch_count"`
	Dormant    int64 `sql:"dormant_count"`
}

func (r *userRepository) dialectName() string {
	if r != nil && r.client != nil && r.client.Driver() != nil && r.client.Driver().Dialect() != "" {
		return r.client.Driver().Dialect()
	}
	return dialect.Postgres
}

// writeIsValuedUserExpr writes the boolean SQL SSOT for IS_VALUED_USER:
//   - users.role = 'admin'
//   - OR users.total_recharged > 0
//   - OR users.balance > 1.0 (preserves B2B manual deposits / >$1 provisioned accounts; excludes <=$1.00 scatter signup bonus)
//   - OR EXISTS (SELECT 1 FROM api_keys k WHERE k.user_id = users.id AND k.deleted_at IS NULL AND k.last_used_at IS NOT NULL)
//   - OR EXISTS (SELECT 1 FROM user_subscriptions sub WHERE sub.user_id = users.id AND sub.deleted_at IS NULL AND sub.status = 'active')
//
// COALESCE guards ensure strict 2-valued boolean logic so NOT (IS_VALUED_USER)
// never collapses to SQL NULL even if legacy nullable columns exist.
func writeIsValuedUserExpr(b *entsql.Builder, s *entsql.Selector) {
	b.WriteString("(COALESCE(").Ident(s.C(dbuser.FieldRole)).WriteString(", '') = ").Arg(service.RoleAdmin).
		WriteString(" OR COALESCE(").Ident(s.C(dbuser.FieldTotalRecharged)).WriteString(", 0) > 0").
		WriteString(" OR COALESCE(").Ident(s.C(dbuser.FieldBalance)).WriteString(", 0) > 1.0").
		WriteString(" OR EXISTS (SELECT 1 FROM ").Ident(apikey.Table).WriteString(" AS k WHERE k.").Ident(apikey.FieldUserID).WriteString(" = ").Ident(s.C(dbuser.FieldID)).
		WriteString(" AND k.").Ident(apikey.FieldDeletedAt).WriteString(" IS NULL").
		WriteString(" AND k.").Ident(apikey.FieldLastUsedAt).WriteString(" IS NOT NULL)").
		WriteString(" OR EXISTS (SELECT 1 FROM ").Ident(usersubscription.Table).WriteString(" AS sub WHERE sub.").Ident(usersubscription.FieldUserID).WriteString(" = ").Ident(s.C(dbuser.FieldID)).
		WriteString(" AND sub.").Ident(usersubscription.FieldDeletedAt).WriteString(" IS NULL").
		WriteString(" AND sub.").Ident(usersubscription.FieldStatus).WriteString(" = ").Arg(service.SubscriptionStatusActive).WriteString("))")
}

// writeUserTierPredicate writes one branch of the mutually exclusive 3-tier partition:
//   - active_paid: status = 'active' AND (IS_VALUED_USER)
//   - trial_watch: status = 'active' AND NOT (IS_VALUED_USER) AND created_at >= cutoff
//   - dormant:     status <> 'active' OR (NOT (IS_VALUED_USER) AND created_at < cutoff)
func writeUserTierPredicate(b *entsql.Builder, s *entsql.Selector, tier string, cutoff time.Time) {
	switch tier {
	case service.UserTierActivePaid:
		b.WriteString("(COALESCE(").Ident(s.C(dbuser.FieldStatus)).WriteString(", '') = ").Arg(service.StatusActive).
			WriteString(" AND ")
		writeIsValuedUserExpr(b, s)
		b.WriteString(")")
	case service.UserTierTrialWatch:
		b.WriteString("(COALESCE(").Ident(s.C(dbuser.FieldStatus)).WriteString(", '') = ").Arg(service.StatusActive).
			WriteString(" AND NOT ")
		writeIsValuedUserExpr(b, s)
		b.WriteString(" AND ").Ident(s.C(dbuser.FieldCreatedAt)).WriteString(" >= ").Arg(cutoff).WriteString(")")
	case service.UserTierDormant:
		b.WriteString("(COALESCE(").Ident(s.C(dbuser.FieldStatus)).WriteString(", '') <> ").Arg(service.StatusActive).
			WriteString(" OR (NOT ")
		writeIsValuedUserExpr(b, s)
		b.WriteString(" AND ").Ident(s.C(dbuser.FieldCreatedAt)).WriteString(" < ").Arg(cutoff).WriteString("))")
	}
}

func userTierTrialCutoff(now time.Time) time.Time {
	if now.IsZero() {
		now = time.Now().UTC()
	}
	return now.Add(-service.UserTierTrialWatchWindow())
}

// applyUserTierFilter narrows an Ent UserQuery to the requested tier.
// Empty tier or "all" leaves the query unfiltered for backward compatibility.
func applyUserTierFilter(q *dbent.UserQuery, tier string, now time.Time) *dbent.UserQuery {
	if q == nil {
		return nil
	}
	normalized, err := service.NormalizeUserTier(tier)
	if err != nil {
		return q.Where(predicate.User(func(s *entsql.Selector) {
			s.AddError(err)
		}))
	}
	if normalized == service.UserTierAll {
		return q
	}
	cutoff := userTierTrialCutoff(now)
	return q.Where(predicate.User(func(s *entsql.Selector) {
		s.Where(entsql.P(func(b *entsql.Builder) {
			writeUserTierPredicate(b, s, normalized, cutoff)
		}))
	}))
}

func userTierCountsSelectExprs(s *entsql.Selector, cutoff time.Time) []entsql.Querier {
	return []entsql.Querier{
		entsql.Expr("COUNT(*) AS all_count"),
		entsql.ExprFunc(func(b *entsql.Builder) {
			b.WriteString("COUNT(*) FILTER (WHERE ")
			writeUserTierPredicate(b, s, service.UserTierActivePaid, cutoff)
			b.WriteString(") AS active_paid_count")
		}),
		entsql.ExprFunc(func(b *entsql.Builder) {
			b.WriteString("COUNT(*) FILTER (WHERE ")
			writeUserTierPredicate(b, s, service.UserTierTrialWatch, cutoff)
			b.WriteString(") AS trial_watch_count")
		}),
		entsql.ExprFunc(func(b *entsql.Builder) {
			b.WriteString("COUNT(*) FILTER (WHERE ")
			writeUserTierPredicate(b, s, service.UserTierDormant, cutoff)
			b.WriteString(") AS dormant_count")
		}),
	}
}

// buildUserTierCountsSQL renders the single-pass COUNT(*) FILTER (WHERE ...) SQL for query-shape tests.
func buildUserTierCountsSQL(dialectName string, now time.Time) (string, []any) {
	cutoff := userTierTrialCutoff(now)
	s := entsql.Dialect(dialectName).Select().From(entsql.Table(dbuser.Table))
	s.SelectExpr(userTierCountsSelectExprs(s, cutoff)...)
	s.Where(entsql.IsNull(s.C(dbuser.FieldDeletedAt)))
	return s.Query()
}

func (r *userRepository) buildUserTierBaseQuery(ctx context.Context, filters service.UserListFilters) (*dbent.UserQuery, bool, error) {
	q := r.client.User.Query()

	if filters.Status != "" {
		q = q.Where(dbuser.StatusEQ(filters.Status))
	}
	if filters.Role != "" {
		q = q.Where(dbuser.RoleEQ(filters.Role))
	}
	if filters.Search != "" {
		q = q.Where(
			dbuser.Or(
				dbuser.EmailContainsFold(filters.Search),
				dbuser.UsernameContainsFold(filters.Search),
				dbuser.NotesContainsFold(filters.Search),
				dbuser.HasAPIKeysWith(apikey.KeyContainsFold(filters.Search)),
			),
		)
	}
	if filters.GroupName != "" {
		q = q.Where(dbuser.HasAllowedGroupsWith(
			dbgroup.NameContainsFold(filters.GroupName),
		))
	}
	if filters.APIKeyGroupID > 0 {
		q = q.Where(dbuser.HasAPIKeysWith(
			apikey.GroupIDEQ(filters.APIKeyGroupID),
			apikey.DeletedAtIsNil(),
		))
	}
	if len(filters.Attributes) > 0 {
		allowedUserIDs, attrErr := r.filterUsersByAttributes(ctx, filters.Attributes)
		if attrErr != nil {
			return nil, false, attrErr
		}
		if len(allowedUserIDs) == 0 {
			return nil, false, nil
		}
		q = q.Where(dbuser.IDIn(allowedUserIDs...))
	}
	return q, true, nil
}

// CountUsersByTier returns { all, active_paid, trial_watch, dormant } counts in a single
// SQL COUNT(*) FILTER (WHERE ...) query over the filtered non-deleted users base query.
func (r *userRepository) CountUsersByTier(ctx context.Context, filters service.UserListFilters) (*service.UserTierCounts, error) {
	return r.countUsersByTierAt(ctx, filters, time.Now().UTC())
}

func (r *userRepository) countUsersByTierAt(ctx context.Context, filters service.UserListFilters, now time.Time) (*service.UserTierCounts, error) {
	if r == nil || r.client == nil {
		return nil, fmt.Errorf("ent client is not configured")
	}

	userCtx := ctx
	if filters.IncludeDeleted {
		userCtx = mixins.SkipSoftDelete(ctx)
	}

	q, hasMatches, err := r.buildUserTierBaseQuery(ctx, filters)
	if err != nil {
		return nil, err
	}
	if !hasMatches {
		return &service.UserTierCounts{}, nil
	}

	cutoff := userTierTrialCutoff(now)
	var rows []userTierCountsScanRow
	if err := q.Unique(false).
		Where(predicate.User(func(s *entsql.Selector) {
			s.SelectExpr(userTierCountsSelectExprs(s, cutoff)...)
		})).
		Select().
		Scan(userCtx, &rows); err != nil {
		return nil, fmt.Errorf("count users by tier: %w", err)
	}
	if len(rows) == 0 {
		return &service.UserTierCounts{}, nil
	}
	return &service.UserTierCounts{
		All:        rows[0].All,
		ActivePaid: rows[0].ActivePaid,
		TrialWatch: rows[0].TrialWatch,
		Dormant:    rows[0].Dormant,
	}, nil
}

// BatchUpdateUserStatus atomically updates non-deleted, non-admin users to status ("active" | "disabled"),
// skipping admin accounts safely and revoking MCP OAuth grants inside the same transaction when disabling.
func (r *userRepository) BatchUpdateUserStatus(
	ctx context.Context,
	userIDs []int64,
	status string,
) (updatedIDs []int64, skippedAdmin int, err error) {
	if len(userIDs) == 0 {
		return []int64{}, 0, nil
	}
	if status != service.StatusActive && status != service.StatusDisabled {
		return nil, 0, fmt.Errorf("invalid user status %q", status)
	}
	if r == nil || r.client == nil {
		return nil, 0, fmt.Errorf("ent client is not configured")
	}

	var tx *dbent.Tx
	txCtx := ctx
	var txClient *dbent.Client
	if existingTx := dbent.TxFromContext(ctx); existingTx != nil {
		txClient = existingTx.Client()
	} else {
		tx, err = r.client.Tx(ctx)
		if err != nil && !errors.Is(err, dbent.ErrTxStarted) {
			return nil, 0, err
		}
		if err == nil {
			defer func() { _ = tx.Rollback() }()
			txClient = tx.Client()
			txCtx = dbent.NewTxContext(ctx, tx)
		} else {
			txClient = r.client
		}
	}

	candidateQuery := txClient.User.Query().
		Where(dbuser.IDIn(userIDs...))
	if r.dialectName() == dialect.Postgres {
		candidateQuery = candidateQuery.ForUpdate()
	}
	candidates, err := candidateQuery.
		Select(dbuser.FieldID, dbuser.FieldRole, dbuser.FieldStatus).
		All(txCtx)
	if err != nil {
		return nil, 0, fmt.Errorf("query users for batch status update: %w", err)
	}

	targetIDs := make([]int64, 0, len(candidates))
	for _, candidate := range candidates {
		if candidate.Role == service.RoleAdmin {
			skippedAdmin++
			continue
		}
		if candidate.Status == status {
			continue
		}
		targetIDs = append(targetIDs, candidate.ID)
	}
	slices.Sort(targetIDs)

	if len(targetIDs) > 0 {
		if _, err := txClient.User.Update().
			Where(
				dbuser.IDIn(targetIDs...),
				dbuser.RoleNEQ(service.RoleAdmin),
			).
			SetStatus(status).
			Save(txCtx); err != nil {
			return nil, 0, fmt.Errorf("batch update user status: %w", err)
		}

		if status == service.StatusDisabled {
			exec := txAwareSQLExecutor(txCtx, r.sql, r.client)
			if exec == nil {
				return nil, 0, fmt.Errorf("sql executor is not configured")
			}
			idVals := make([]any, len(targetIDs))
			for i, id := range targetIDs {
				idVals[i] = id
			}
			revokeQuery, revokeArgs := entsql.Dialect(r.dialectName()).
				Update("mcp_oauth_grants").
				Set("revoked_at", time.Now().UTC()).
				Where(entsql.And(
					entsql.In("user_id", idVals...),
					entsql.IsNull("revoked_at"),
				)).
				Query()
			if _, err := exec.ExecContext(txCtx, revokeQuery, revokeArgs...); err != nil {
				return nil, 0, fmt.Errorf("revoke mcp grants of disabled users: %w", err)
			}
		}
	}

	if tx != nil {
		if err := tx.Commit(); err != nil {
			return nil, 0, err
		}
	}
	return targetIDs, skippedAdmin, nil
}
