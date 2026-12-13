package service

import "context"

// UserAffiliateBatchService is an optional extension implemented by adminServiceImpl
// for bulk-updating per-user Affiliate console visibility without churning existing
// AdminService test stubs.
type UserAffiliateBatchService interface {
	BatchUpdateAffiliateEnabled(ctx context.Context, userIDs []int64, enabled bool) (int, error)
}

type userRepoAffiliateBatcher interface {
	BatchUpdateAffiliateEnabled(ctx context.Context, userIDs []int64, enabled bool) (int, error)
}

// BatchUpdateAffiliateEnabled bulk-updates users.affiliate_enabled.
// Falls back to per-user Update when backed by an in-memory test UserRepository stub.
func (s *adminServiceImpl) BatchUpdateAffiliateEnabled(ctx context.Context, userIDs []int64, enabled bool) (int, error) {
	if len(userIDs) == 0 {
		return 0, nil
	}
	if batcher, ok := s.userRepo.(userRepoAffiliateBatcher); ok {
		return batcher.BatchUpdateAffiliateEnabled(ctx, userIDs, enabled)
	}
	affected := 0
	for _, id := range userIDs {
		u, err := s.userRepo.GetByID(ctx, id)
		if err != nil {
			continue
		}
		u.AffiliateEnabled = enabled
		if err := s.userRepo.Update(ctx, u, UserUpdateFields{AffiliateEnabled: true}); err != nil {
			return affected, err
		}
		affected++
	}
	return affected, nil
}
