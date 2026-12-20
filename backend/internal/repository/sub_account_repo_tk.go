package repository

import (
	"context"
	"database/sql"
	"fmt"
	"math"
	"strings"
	"time"

	dbent "github.com/Wei-Shaw/sub2api/ent"
	dbuser "github.com/Wei-Shaw/sub2api/ent/user"
	"github.com/Wei-Shaw/sub2api/internal/domain"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/lib/pq"
)

type subAccountRepository struct {
	client *dbent.Client
	sql    sqlExecutor
}

// NewSubAccountRepository constructs the PostgreSQL/Ent implementation of service.SubAccountRepository.
func NewSubAccountRepository(client *dbent.Client, sqlDB *sql.DB) service.SubAccountRepository {
	return &subAccountRepository{client: client, sql: sqlDB}
}

func (r *subAccountRepository) ListByParentID(ctx context.Context, parentID int64) ([]service.User, error) {
	rows, err := r.client.User.Query().
		Where(
			dbuser.ParentUserIDEQ(parentID),
			dbuser.DeletedAtIsNil(),
		).
		Order(dbent.Asc(dbuser.FieldID)).
		All(ctx)
	if err != nil {
		return nil, fmt.Errorf("list sub-accounts: %w", err)
	}

	out := make([]service.User, 0, len(rows))
	ids := make([]int64, 0, len(rows))
	for _, row := range rows {
		u := userEntityToService(row)
		out = append(out, *u)
		ids = append(ids, row.ID)
	}

	if len(ids) > 0 {
		helper := &userRepository{client: r.client, sql: r.sql}
		groups, err := helper.loadAllowedGroups(ctx, ids)
		if err != nil {
			return nil, fmt.Errorf("load sub-account allowed groups: %w", err)
		}
		for i := range out {
			if g, ok := groups[out[i].ID]; ok {
				out[i].AllowedGroups = g
			}
		}
	}

	return out, nil
}

func (r *subAccountRepository) CreateWithInitialTransfer(
	ctx context.Context,
	parentID int64,
	child *service.User,
	initialBalance float64,
	notes string,
) (*service.User, *service.SubAccountTransferResult, error) {
	tx, err := r.client.Tx(ctx)
	if err != nil {
		return nil, nil, fmt.Errorf("begin create sub-account tx: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	txCtx := dbent.NewTxContext(ctx, tx)
	txClient := tx.Client()

	// Lock parent row first (child does not exist yet so no cross-lock cycle is possible).
	parentRow, err := txClient.User.Query().
		Where(dbuser.IDEQ(parentID), dbuser.DeletedAtIsNil()).
		ForUpdate().
		Only(txCtx)
	if err != nil {
		return nil, nil, translatePersistenceError(err, service.ErrUserNotFound, nil)
	}
	if parentRow.ParentUserID != nil {
		return nil, nil, service.ErrSubAccountNestingForbidden
	}
	if !parentRow.SubAccountManagementEnabled {
		return nil, nil, service.ErrSubAccountManagementDisabled
	}
	if parentRow.Status != service.StatusActive {
		return nil, nil, service.ErrSubAccountParentInactive
	}
	if initialBalance > 0 && parentRow.Balance < initialBalance {
		return nil, nil, service.ErrSubAccountInsufficientBalance
	}

	if err := ensureNormalizedEmailAvailableWithClient(txCtx, txClient, 0, child.Email); err != nil {
		return nil, nil, err
	}

	created, err := txClient.User.Create().
		SetEmail(child.Email).
		SetUsername(child.Username).
		SetNotes(child.Notes).
		SetPasswordHash(child.PasswordHash).
		SetRole(service.RoleUser).
		SetBalance(0).
		SetTotalRecharged(0).
		SetConcurrency(child.Concurrency).
		SetRpmLimit(child.RPMLimit).
		SetStatus(service.StatusActive).
		SetRestrictPublicGroups(child.RestrictPublicGroups).
		SetSignupSource("email").
		SetQaCaptureEnabled(child.QACaptureEnabled).
		SetTrustReportEnabled(false).
		SetAffiliateEnabled(false).
		SetEmailVerificationRequired(false).
		SetNillableEmailVerifiedAt(child.EmailVerifiedAt).
		SetParentUserID(parentID).
		SetSubAccountManagementEnabled(false).
		Save(txCtx)
	if err != nil {
		return nil, nil, translatePersistenceError(err, nil, service.ErrEmailExists)
	}

	helper := &userRepository{client: r.client, sql: r.sql}
	if err := helper.syncUserAllowedGroupsWithClient(txCtx, txClient, created.ID, child.AllowedGroups); err != nil {
		return nil, nil, err
	}
	if err := ensureEmailAuthIdentityWithClient(txCtx, txClient, created.ID, created.Email, "sub_account_create"); err != nil {
		return nil, nil, err
	}

	var transferRes *service.SubAccountTransferResult
	if initialBalance > 0 {
		updatedParent, err := txClient.User.UpdateOneID(parentRow.ID).
			AddBalance(-initialBalance).
			Save(txCtx)
		if err != nil {
			return nil, nil, fmt.Errorf("debit parent balance: %w", err)
		}
		updatedChild, err := txClient.User.UpdateOneID(created.ID).
			AddBalance(initialBalance).
			Save(txCtx)
		if err != nil {
			return nil, nil, fmt.Errorf("credit sub-account balance: %w", err)
		}
		if err := writeSubAccountTransferLedgerPair(
			txCtx,
			txClient,
			parentRow.ID,
			parentRow.Email,
			created.ID,
			created.Email,
			service.SubAccountTransferToChild,
			initialBalance,
			notes,
		); err != nil {
			return nil, nil, err
		}
		created = updatedChild
		transferRes = &service.SubAccountTransferResult{
			Direction:     service.SubAccountTransferToChild,
			ParentUserID:  parentRow.ID,
			ChildUserID:   created.ID,
			Amount:        initialBalance,
			ParentBalance: updatedParent.Balance,
			ChildBalance:  updatedChild.Balance,
			Notes:         notes,
		}
	}

	if err := tx.Commit(); err != nil {
		return nil, nil, fmt.Errorf("commit create sub-account tx: %w", err)
	}

	out := userEntityToService(created)
	out.AllowedGroups = append([]int64(nil), child.AllowedGroups...)
	return out, transferRes, nil
}

func (r *subAccountRepository) TransferAtomic(
	ctx context.Context,
	parentID, childID int64,
	direction service.SubAccountTransferDirection,
	amount float64,
	reclaimAll bool,
	notes string,
) (*service.SubAccountTransferResult, error) {
	if parentID == childID {
		return nil, service.ErrSubAccountNotFound
	}

	tx, err := r.client.Tx(ctx)
	if err != nil {
		return nil, fmt.Errorf("begin sub-account transfer tx: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	txCtx := dbent.NewTxContext(ctx, tx)
	txClient := tx.Client()

	// Strictly lock both rows in ascending user_id order to prevent deadlocks.
	firstID, secondID := parentID, childID
	if childID < parentID {
		firstID, secondID = childID, parentID
	}
	locked, err := txClient.User.Query().
		Where(
			dbuser.IDIn(firstID, secondID),
			dbuser.DeletedAtIsNil(),
		).
		Order(dbent.Asc(dbuser.FieldID)).
		ForUpdate().
		All(txCtx)
	if err != nil {
		return nil, fmt.Errorf("lock parent and sub-account rows: %w", err)
	}

	var parentRow, childRow *dbent.User
	for _, row := range locked {
		switch row.ID {
		case parentID:
			parentRow = row
		case childID:
			childRow = row
		}
	}
	if parentRow == nil {
		return nil, service.ErrUserNotFound
	}
	if parentRow.ParentUserID != nil {
		return nil, service.ErrSubAccountNestingForbidden
	}
	if !parentRow.SubAccountManagementEnabled {
		return nil, service.ErrSubAccountManagementDisabled
	}
	if parentRow.Status != service.StatusActive {
		return nil, service.ErrSubAccountParentInactive
	}
	if childRow == nil || childRow.ParentUserID == nil || *childRow.ParentUserID != parentID {
		return nil, service.ErrSubAccountNotFound
	}

	var updatedParent, updatedChild *dbent.User
	effectiveAmount := amount

	switch direction {
	case service.SubAccountTransferToChild:
		if effectiveAmount <= 0 {
			return nil, service.ErrSubAccountInsufficientBalance
		}
		if parentRow.Balance < effectiveAmount {
			return nil, service.ErrSubAccountInsufficientBalance
		}
		updatedParent, err = txClient.User.UpdateOneID(parentRow.ID).
			AddBalance(-effectiveAmount).
			Save(txCtx)
		if err != nil {
			return nil, fmt.Errorf("debit parent balance: %w", err)
		}
		updatedChild, err = txClient.User.UpdateOneID(childRow.ID).
			AddBalance(effectiveAmount).
			Save(txCtx)
		if err != nil {
			return nil, fmt.Errorf("credit sub-account balance: %w", err)
		}

	case service.SubAccountTransferFromChild:
		if reclaimAll {
			effectiveAmount = math.Round(childRow.Balance*1e8) / 1e8
			if effectiveAmount <= 0 {
				return nil, service.ErrSubAccountInsufficientBalance
			}
			updatedChild, err = txClient.User.UpdateOneID(childRow.ID).
				SetBalance(0).
				Save(txCtx)
		} else {
			if effectiveAmount <= 0 {
				return nil, service.ErrSubAccountInsufficientBalance
			}
			if childRow.Balance < effectiveAmount {
				return nil, service.ErrSubAccountInsufficientBalance
			}
			updatedChild, err = txClient.User.UpdateOneID(childRow.ID).
				AddBalance(-effectiveAmount).
				Save(txCtx)
		}
		if err != nil {
			return nil, fmt.Errorf("debit sub-account balance: %w", err)
		}
		updatedParent, err = txClient.User.UpdateOneID(parentRow.ID).
			AddBalance(effectiveAmount).
			Save(txCtx)
		if err != nil {
			return nil, fmt.Errorf("credit parent balance: %w", err)
		}

	default:
		return nil, fmt.Errorf("unsupported sub-account transfer direction: %s", direction)
	}

	if err := writeSubAccountTransferLedgerPair(
		txCtx,
		txClient,
		parentRow.ID,
		parentRow.Email,
		childRow.ID,
		childRow.Email,
		direction,
		effectiveAmount,
		notes,
	); err != nil {
		return nil, err
	}

	if err := tx.Commit(); err != nil {
		return nil, fmt.Errorf("commit sub-account transfer tx: %w", err)
	}

	return &service.SubAccountTransferResult{
		Direction:     direction,
		ParentUserID:  parentRow.ID,
		ChildUserID:   childRow.ID,
		Amount:        effectiveAmount,
		ParentBalance: updatedParent.Balance,
		ChildBalance:  updatedChild.Balance,
		Notes:         notes,
	}, nil
}

// writeSubAccountTransferLedgerPair records balanced debit/credit audit rows in redeem_codes
// using dedicated types (<= 20 chars) so SumPositiveBalanceByUser and total_recharged remain
// completely unaffected by internal master<->child budget transfers.
func writeSubAccountTransferLedgerPair(
	ctx context.Context,
	client *dbent.Client,
	parentID int64,
	parentEmail string,
	childID int64,
	childEmail string,
	direction service.SubAccountTransferDirection,
	amount float64,
	extraNotes string,
) error {
	now := time.Now().UTC()
	var ledgerType string
	var parentDelta, childDelta float64
	var parentNote, childNote string

	suffix := ""
	if trimmed := strings.TrimSpace(extraNotes); trimmed != "" {
		suffix = " | " + trimmed
	}

	if direction == service.SubAccountTransferToChild {
		ledgerType = domain.AdjustmentTypeSubAccountTransfer
		parentDelta = -amount
		childDelta = amount
		parentNote = fmt.Sprintf("%s:%d:%s%s", service.SubAccountBalanceNoteTransferOut, childID, childEmail, suffix)
		childNote = fmt.Sprintf("%s:%d:%s%s", service.SubAccountBalanceNoteTransferIn, parentID, parentEmail, suffix)
	} else {
		ledgerType = domain.AdjustmentTypeSubAccountReclaim
		parentDelta = amount
		childDelta = -amount
		parentNote = fmt.Sprintf("%s:%d:%s%s", service.SubAccountBalanceNoteReclaimIn, childID, childEmail, suffix)
		childNote = fmt.Sprintf("%s:%d:%s%s", service.SubAccountBalanceNoteReclaimOut, parentID, parentEmail, suffix)
	}

	parentCode, err := service.GenerateRedeemCode()
	if err != nil {
		return fmt.Errorf("generate parent transfer ledger code: %w", err)
	}
	if _, err := client.RedeemCode.Create().
		SetCode(parentCode).
		SetType(ledgerType).
		SetValue(parentDelta).
		SetStatus(service.StatusUsed).
		SetUsedBy(parentID).
		SetUsedAt(now).
		SetNotes(parentNote).
		Save(ctx); err != nil {
		return fmt.Errorf("write parent transfer ledger row: %w", err)
	}

	childCode, err := service.GenerateRedeemCode()
	if err != nil {
		return fmt.Errorf("generate child transfer ledger code: %w", err)
	}
	if _, err := client.RedeemCode.Create().
		SetCode(childCode).
		SetType(ledgerType).
		SetValue(childDelta).
		SetStatus(service.StatusUsed).
		SetUsedBy(childID).
		SetUsedAt(now).
		SetNotes(childNote).
		Save(ctx); err != nil {
		return fmt.Errorf("write child transfer ledger row: %w", err)
	}

	return nil
}

func (r *subAccountRepository) GetUsageStatsByUserIDs(ctx context.Context, userIDs []int64, since *time.Time) (map[int64]service.SubAccountUsageStats, error) {
	result := make(map[int64]service.SubAccountUsageStats, len(userIDs))
	if len(userIDs) == 0 || r.sql == nil {
		return result, nil
	}

	var usageQuery string
	var args []any
	if since != nil {
		usageQuery = `
			SELECT
				user_id,
				COUNT(*)::bigint AS request_count,
				COALESCE(SUM(input_tokens + output_tokens + cache_creation_tokens + cache_read_tokens), 0)::bigint AS total_tokens,
				COALESCE(SUM(total_cost), 0)::float8 AS total_cost,
				COALESCE(SUM(actual_cost), 0)::float8 AS actual_cost,
				MAX(created_at) AS last_used_at
			FROM usage_logs
			WHERE user_id = ANY($1) AND created_at >= $2
			GROUP BY user_id
		`
		args = []any{pq.Array(userIDs), *since}
	} else {
		usageQuery = `
			SELECT
				user_id,
				COUNT(*)::bigint AS request_count,
				COALESCE(SUM(input_tokens + output_tokens + cache_creation_tokens + cache_read_tokens), 0)::bigint AS total_tokens,
				COALESCE(SUM(total_cost), 0)::float8 AS total_cost,
				COALESCE(SUM(actual_cost), 0)::float8 AS actual_cost,
				MAX(created_at) AS last_used_at
			FROM usage_logs
			WHERE user_id = ANY($1)
			GROUP BY user_id
		`
		args = []any{pq.Array(userIDs)}
	}

	rows, err := r.sql.QueryContext(ctx, usageQuery, args...)
	if err != nil {
		return nil, fmt.Errorf("aggregate sub-account usage logs: %w", err)
	}
	defer func() { _ = rows.Close() }()

	for rows.Next() {
		var s service.SubAccountUsageStats
		var lastUsed sql.NullTime
		if err := rows.Scan(&s.UserID, &s.RequestCount, &s.TotalTokens, &s.TotalCost, &s.ActualCost, &lastUsed); err != nil {
			return nil, fmt.Errorf("scan sub-account usage row: %w", err)
		}
		if lastUsed.Valid {
			t := lastUsed.Time
			s.LastUsedAt = &t
		}
		result[s.UserID] = s
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate sub-account usage rows: %w", err)
	}

	keyRows, err := r.sql.QueryContext(ctx, `
		SELECT user_id, COUNT(*)::bigint
		FROM api_keys
		WHERE user_id = ANY($1) AND deleted_at IS NULL AND status = $2
		GROUP BY user_id
	`, pq.Array(userIDs), service.StatusActive)
	if err != nil {
		return nil, fmt.Errorf("count sub-account active api keys: %w", err)
	}
	defer func() { _ = keyRows.Close() }()

	for keyRows.Next() {
		var userID, count int64
		if err := keyRows.Scan(&userID, &count); err != nil {
			return nil, fmt.Errorf("scan sub-account api key count: %w", err)
		}
		s := result[userID]
		s.UserID = userID
		s.ActiveAPIKeys = count
		result[userID] = s
	}
	if err := keyRows.Err(); err != nil {
		return nil, fmt.Errorf("iterate sub-account api key counts: %w", err)
	}

	return result, nil
}
