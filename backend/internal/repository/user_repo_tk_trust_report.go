package repository

import (
	"context"
	"fmt"

	dbuser "github.com/Wei-Shaw/sub2api/ent/user"
	"github.com/lib/pq"
)

// BatchUpdateTrustReportEnabled bulk-updates users.trust_report_enabled for non-deleted users.
func (r *userRepository) BatchUpdateTrustReportEnabled(ctx context.Context, userIDs []int64, enabled bool) (int, error) {
	if len(userIDs) == 0 {
		return 0, nil
	}
	if r.sql != nil {
		res, err := r.sql.ExecContext(
			ctx,
			"UPDATE users SET trust_report_enabled = $1, updated_at = NOW() WHERE id = ANY($2) AND deleted_at IS NULL",
			enabled,
			pq.Array(userIDs),
		)
		if err != nil {
			return 0, fmt.Errorf("batch update user trust_report_enabled: %w", err)
		}
		affected, _ := res.RowsAffected()
		return int(affected), nil
	}
	if r.client == nil {
		return 0, fmt.Errorf("user repository client is not configured")
	}
	affected, err := r.client.User.Update().
		Where(dbuser.IDIn(userIDs...), dbuser.DeletedAtIsNil()).
		SetTrustReportEnabled(enabled).
		Save(ctx)
	if err != nil {
		return 0, fmt.Errorf("batch update user trust_report_enabled: %w", err)
	}
	return affected, nil
}
