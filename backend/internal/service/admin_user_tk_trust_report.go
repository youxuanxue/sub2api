package service

import "context"

// UserTrustReportBatchService is an optional extension implemented by adminServiceImpl
// for bulk-updating per-user Trust & Eval report visibility without churning existing
// AdminService test stubs.
type UserTrustReportBatchService interface {
	BatchUpdateTrustReportEnabled(ctx context.Context, userIDs []int64, enabled bool) (int, error)
}

type userRepoTrustReportBatcher interface {
	BatchUpdateTrustReportEnabled(ctx context.Context, userIDs []int64, enabled bool) (int, error)
}

// BatchUpdateTrustReportEnabled bulk-updates users.trust_report_enabled.
// Falls back to per-user Update when backed by an in-memory test UserRepository stub.
func (s *adminServiceImpl) BatchUpdateTrustReportEnabled(ctx context.Context, userIDs []int64, enabled bool) (int, error) {
	if len(userIDs) == 0 {
		return 0, nil
	}
	if batcher, ok := s.userRepo.(userRepoTrustReportBatcher); ok {
		return batcher.BatchUpdateTrustReportEnabled(ctx, userIDs, enabled)
	}
	affected := 0
	for _, id := range userIDs {
		u, err := s.userRepo.GetByID(ctx, id)
		if err != nil {
			continue
		}
		u.TrustReportEnabled = enabled
		if err := s.userRepo.Update(ctx, u, UserUpdateFields{TrustReportEnabled: true}); err != nil {
			return affected, err
		}
		affected++
	}
	return affected, nil
}
