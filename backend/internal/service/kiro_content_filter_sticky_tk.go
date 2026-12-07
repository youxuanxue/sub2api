package service

import "context"

// ReleaseStickySessionAfterKiroContentFilter drops the session pin after a
// client-owned content-filter outcome and excludes that account for the next
// request only. The current request is unchanged: still a 400, with no
// failover, cooldown, or account-health penalty. The exclusion TTL only bounds
// stale session state.
func (s *GatewayService) ReleaseStickySessionAfterKiroContentFilter(ctx context.Context, groupID *int64, sessionHash string, accountID int64) error {
	return s.RememberKiroSessionRecovery(ctx, groupID, sessionHash, accountID)
}
