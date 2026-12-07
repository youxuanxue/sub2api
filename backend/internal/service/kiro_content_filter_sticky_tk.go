package service

import (
	"context"
	"errors"
)

// ReleaseStickySessionAfterKiroContentFilter drops the session pin after a
// client-owned content-filter outcome and excludes that account for the next
// request only. The current request is unchanged: still a 400, with no
// failover, cooldown, or account-health penalty. The exclusion TTL only bounds
// stale session state.
//
// released is true only when this call wrote the one-shot exclusion (and
// cleared a matching or empty sticky binding). If another turn already rebound
// the session to a different account, this is a no-op: the healthy affinity is
// left alone and no exclusion marker is written for this session.
func (s *GatewayService) ReleaseStickySessionAfterKiroContentFilter(ctx context.Context, groupID *int64, sessionHash string, accountID int64) (released bool, err error) {
	if s == nil || s.cache == nil || sessionHash == "" || accountID <= 0 {
		return false, nil
	}
	bound, err := s.cache.GetSessionAccountID(ctx, derefGroupID(groupID), sessionHash)
	if err != nil && !errors.Is(err, ErrStickySessionNotFound) {
		return false, err
	}
	if bound > 0 && bound != accountID {
		return false, nil
	}
	if err := s.RememberKiroSessionRecovery(ctx, groupID, sessionHash, accountID); err != nil {
		return false, err
	}
	return true, nil
}
