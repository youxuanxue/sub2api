package service

import (
	"context"

	"github.com/Wei-Shaw/sub2api/internal/pkg/usagestats"
)

type dashboardModelFamilyStatsRepo interface {
	GetDashboardModelFamilyStats(ctx context.Context) ([]usagestats.PlatformDashboardStats, error)
}

// GetDashboardModelFamilyStats returns cumulative + today usage totals grouped
// by canonical model family when supported by the repository. Returns (nil, nil)
// otherwise so upstream-compatible stubs and non-backfilled nodes stay healthy.
func (s *DashboardService) GetDashboardModelFamilyStats(ctx context.Context) ([]usagestats.PlatformDashboardStats, error) {
	if s == nil || s.usageRepo == nil {
		return nil, nil
	}
	provider, ok := s.usageRepo.(dashboardModelFamilyStatsRepo)
	if !ok {
		return nil, nil
	}
	return provider.GetDashboardModelFamilyStats(ctx)
}
