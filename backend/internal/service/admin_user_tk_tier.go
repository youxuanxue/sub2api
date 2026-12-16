package service

import (
	"context"
	"fmt"
	"strings"
	"time"

	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
	"github.com/Wei-Shaw/sub2api/internal/pkg/logger"
)

const (
	UserTierAll        = "all"
	UserTierActivePaid = "active_paid"
	UserTierTrialWatch = "trial_watch"
	UserTierDormant    = "dormant"

	// UserTierTrialWatchDays separates recent trial signups (<14d) from dormant accounts (>=14d).
	UserTierTrialWatchDays = 14
	// UserTierValuedBalanceThreshold preserves B2B accounts manually deposited or provisioned
	// with >$1.00 balance in active_paid while excluding <=$1.00 scatter signup bonus accounts.
	UserTierValuedBalanceThreshold = 1.0

	// MaxBulkUpdateUserStatus bounds one admin bulk-status request.
	MaxBulkUpdateUserStatus = 500
)

// UserTierTrialWatchWindow returns the 14-day observation duration for trial_watch.
func UserTierTrialWatchWindow() time.Duration {
	return UserTierTrialWatchDays * 24 * time.Hour
}

// NormalizeUserTier validates and canonicalizes a user tier query parameter.
// Empty string maps to UserTierAll for backward-compatible API callers.
func NormalizeUserTier(raw string) (string, error) {
	normalized := strings.ToLower(strings.TrimSpace(raw))
	switch normalized {
	case "", UserTierAll:
		return UserTierAll, nil
	case UserTierActivePaid, UserTierTrialWatch, UserTierDormant:
		return normalized, nil
	default:
		return "", infraerrors.BadRequest(
			"INVALID_USER_TIER",
			fmt.Sprintf("invalid tier %q (must be one of all, active_paid, trial_watch, dormant)", strings.TrimSpace(raw)),
		)
	}
}

// UserTierCounts holds the mutually exclusive 3-tier partition counts plus all.
// Invariant: ActivePaid + TrialWatch + Dormant == All.
type UserTierCounts struct {
	All        int64 `json:"all"`
	ActivePaid int64 `json:"active_paid"`
	TrialWatch int64 `json:"trial_watch"`
	Dormant    int64 `json:"dormant"`
}

// BulkUpdateUserStatusResult summarizes a bulk enable/disable admin action.
type BulkUpdateUserStatusResult struct {
	Status       string  `json:"status"`
	Requested    int     `json:"requested"`
	Affected     int     `json:"affected"`
	SkippedAdmin int     `json:"skipped_admin"`
	UpdatedIDs   []int64 `json:"updated_ids"`
}

// AdminUserTierService is implemented by adminServiceImpl without churning existing
// AdminService test stubs across unrelated packages.
type AdminUserTierService interface {
	GetUserTierCounts(ctx context.Context, filters UserListFilters) (*UserTierCounts, error)
	BulkUpdateUserStatus(ctx context.Context, userIDs []int64, status string, actorAdminID int64) (*BulkUpdateUserStatusResult, error)
}

type userRepoTierCounter interface {
	CountUsersByTier(ctx context.Context, filters UserListFilters) (*UserTierCounts, error)
}

type userRepoBulkStatusUpdater interface {
	BatchUpdateUserStatus(ctx context.Context, userIDs []int64, status string) (updatedIDs []int64, skippedAdmin int, err error)
}

var _ AdminUserTierService = (*adminServiceImpl)(nil)

// GetUserTierCounts returns { all, active_paid, trial_watch, dormant } counts over
// the filtered non-deleted user base query (ignoring filters.Tier so all 4 tab badges
// and cross-tier search hints stay live under any active filter).
func (s *adminServiceImpl) GetUserTierCounts(ctx context.Context, filters UserListFilters) (*UserTierCounts, error) {
	if s.userRepo == nil {
		return nil, ErrServiceUnavailable
	}
	counter, ok := s.userRepo.(userRepoTierCounter)
	if !ok {
		return nil, ErrServiceUnavailable
	}
	baseFilters := filters
	baseFilters.Tier = ""
	baseFilters.IncludeDeleted = false
	return counter.CountUsersByTier(ctx, baseFilters)
}

// BulkUpdateUserStatus bulk-disables or bulk-enables selected non-admin users in 1 click,
// safely skipping any admin accounts, revoking MCP grants on disable, and invalidating
// auth + billing caches for every updated user.
func (s *adminServiceImpl) BulkUpdateUserStatus(
	ctx context.Context,
	userIDs []int64,
	status string,
	actorAdminID int64,
) (*BulkUpdateUserStatusResult, error) {
	normalizedStatus := strings.ToLower(strings.TrimSpace(status))
	if normalizedStatus != StatusActive && normalizedStatus != StatusDisabled {
		return nil, infraerrors.BadRequest("INVALID_USER_STATUS", "status must be active or disabled")
	}

	cleaned := make([]int64, 0, len(userIDs))
	seen := make(map[int64]struct{}, len(userIDs))
	for _, id := range userIDs {
		if id <= 0 {
			continue
		}
		if _, dup := seen[id]; dup {
			continue
		}
		seen[id] = struct{}{}
		cleaned = append(cleaned, id)
	}
	if len(cleaned) == 0 {
		return &BulkUpdateUserStatusResult{
			Status:     normalizedStatus,
			Requested:  0,
			Affected:   0,
			UpdatedIDs: []int64{},
		}, nil
	}
	if len(cleaned) > MaxBulkUpdateUserStatus {
		return nil, infraerrors.BadRequest(
			"BULK_USER_LIMIT_EXCEEDED",
			fmt.Sprintf("user_ids cannot exceed %d", MaxBulkUpdateUserStatus),
		)
	}
	if s.userRepo == nil {
		return nil, ErrServiceUnavailable
	}

	var (
		updatedIDs   []int64
		skippedAdmin int
		err          error
	)
	if batchRepo, ok := s.userRepo.(userRepoBulkStatusUpdater); ok {
		updatedIDs, skippedAdmin, err = batchRepo.BatchUpdateUserStatus(ctx, cleaned, normalizedStatus)
		if err != nil {
			return nil, err
		}
	} else {
		// Fallback for lightweight in-memory UserRepository test stubs.
		updatedIDs = make([]int64, 0, len(cleaned))
		for _, id := range cleaned {
			u, getErr := s.userRepo.GetByID(ctx, id)
			if getErr != nil || u == nil {
				continue
			}
			if u.Role == RoleAdmin {
				skippedAdmin++
				continue
			}
			if u.Status == normalizedStatus {
				continue
			}
			u.Status = normalizedStatus
			if updErr := s.userRepo.Update(ctx, u, UserUpdateFields{Status: true}); updErr != nil {
				return nil, updErr
			}
			updatedIDs = append(updatedIDs, id)
		}
	}

	if updatedIDs == nil {
		updatedIDs = []int64{}
	}

	if len(updatedIDs) > 0 {
		// Status changes are already committed; use a detached context with timeout so
		// client disconnects cannot leave stale active keys in L1/L2 auth or billing cache.
		invalidateCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
		defer cancel()
		for _, uid := range updatedIDs {
			if s.authCacheInvalidator != nil {
				s.authCacheInvalidator.InvalidateAuthCacheByUserID(invalidateCtx, uid)
			}
			if s.billingCacheService != nil {
				if invErr := s.billingCacheService.InvalidateUserBalance(invalidateCtx, uid); invErr != nil {
					logger.LegacyPrintf("service.admin", "bulk status invalidate user balance cache failed: user_id=%d err=%v", uid, invErr)
				}
			}
		}
	}

	logger.LegacyPrintf(
		"service.admin",
		"audit: bulk update user status actor_admin_id=%d status=%s requested=%d affected=%d skipped_admin=%d",
		actorAdminID,
		normalizedStatus,
		len(cleaned),
		len(updatedIDs),
		skippedAdmin,
	)

	return &BulkUpdateUserStatusResult{
		Status:       normalizedStatus,
		Requested:    len(cleaned),
		Affected:     len(updatedIDs),
		SkippedAdmin: skippedAdmin,
		UpdatedIDs:   updatedIDs,
	}, nil
}
