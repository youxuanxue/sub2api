package service

import (
	"context"
	"fmt"
	"math"
	"sort"
	"strings"
	"sync"
	"time"
)

// OpsCockpitInsightsRepository is an optional companion interface implemented by
// *repository.opsRepository for the Ops Cockpit aggregated insights endpoint.
type OpsCockpitInsightsRepository interface {
	GetCockpitModelHealth(ctx context.Context, filter *OpsDashboardFilter, limit int) ([]*OpsCockpitModelHealthItem, error)
	GetCockpitTopErrorUsers(ctx context.Context, filter *OpsDashboardFilter, limit int) ([]*OpsCockpitErrorUserItem, error)
	GetCockpitFallbackFunnel(ctx context.Context, filter *OpsDashboardFilter) (*OpsCockpitFallbackFunnel, error)
	GetCockpitActiveAlertsCount(ctx context.Context) (int64, error)
}

// OpsCockpitPoolWatermarkItem combines live pool account availability, 60m
// self-healing recovery counts, concurrency load rate, and EvaluatePoolWatermark
// verdict for a single (platform, group) scheduling pool.
type OpsCockpitPoolWatermarkItem struct {
	Platform             string                `json:"platform"`
	GroupID              int64                 `json:"group_id"`
	GroupName            string                `json:"group_name"`
	TotalAccounts        int                   `json:"total_accounts"`
	HealthySchedulable   int                   `json:"healthy_schedulable"`
	RateLimited          int                   `json:"rate_limited"`
	RecoveringWithin60m  int                   `json:"recovering_within_60m"`
	HardUnavailable      int                   `json:"hard_unavailable"`
	InFlight             int                   `json:"in_flight"`
	Seats                int                   `json:"seats"`
	Waiting              int                   `json:"waiting"`
	LoadRatePct          float64               `json:"load_rate_pct"`
	HealthyRatio         float64               `json:"healthy_ratio"`
	ProjectedHealthy60m  int                   `json:"projected_healthy_60m"`
	SuggestedAddAccounts int                   `json:"suggested_add_accounts"`
	Verdict              PoolWatermarkVerdict  `json:"verdict"`
	Strategy             PoolWatermarkStrategy `json:"strategy"`
	SummaryCN            string                `json:"summary_cn"`
}

// OpsCockpitFallbackTier represents one tier in TokenKey's 3-tier cost funnel.
type OpsCockpitFallbackTier struct {
	Tier       string  `json:"tier"`
	Requests   int64   `json:"requests"`
	SharePct   float64 `json:"share_pct"`
	ActualCost float64 `json:"actual_cost"`
	TotalCost  float64 `json:"total_cost"`
}

// OpsCockpitFallbackFunnel summarizes free OAuth vs direct grant vs paid relay fallback spend.
type OpsCockpitFallbackFunnel struct {
	TotalRequests        int64                    `json:"total_requests"`
	TotalActualCost      float64                  `json:"total_actual_cost"`
	PaidFallbackSharePct float64                  `json:"paid_fallback_share_pct"`
	PaidFallbackCost     float64                  `json:"paid_fallback_cost"`
	Tiers                []OpsCockpitFallbackTier `json:"tiers"`
}

// OpsCockpitModelHealthItem aggregates per-model throughput, speed, TTFT, and SLA.
type OpsCockpitModelHealthItem struct {
	Model              string   `json:"model"`
	Platform           string   `json:"platform"`
	SuccessCount       int64    `json:"success_count"`
	PlatformErrorCount int64    `json:"platform_error_count"`
	ClientErrorCount   int64    `json:"client_error_count"`
	RateLimit429Count  int64    `json:"rate_limit_429_count"`
	TotalRequests      int64    `json:"total_requests"`
	SLAPct             float64  `json:"sla_pct"`
	AvgTTFTMs          *float64 `json:"avg_ttft_ms,omitempty"`
	AvgDurationMs      *float64 `json:"avg_duration_ms,omitempty"`
	AvgTokensPerSec    *float64 `json:"avg_tokens_per_sec,omitempty"`
	TotalTokens        int64    `json:"total_tokens"`
}

// OpsCockpitErrorUserItem attributes recent errors to specific ToB customers while
// separating platform/upstream faults from client-owned errors.
type OpsCockpitErrorUserItem struct {
	UserID             int64     `json:"user_id"`
	UserEmail          string    `json:"user_email"`
	Username           string    `json:"username"`
	PlatformErrorCount int64     `json:"platform_error_count"`
	ClientErrorCount   int64     `json:"client_error_count"`
	TotalErrorCount    int64     `json:"total_error_count"`
	TopModel           string    `json:"top_model"`
	LatestStatusCode   int       `json:"latest_status_code"`
	LastErrorAt        time.Time `json:"last_error_at"`
}

// OpsCockpitInsightsResponse is the single-roundtrip payload powering the
// redesigned Ops Cockpit layers (pool watermarks, cost funnel, model health, customer radar).
type OpsCockpitInsightsResponse struct {
	StartTime        time.Time                      `json:"start_time"`
	EndTime          time.Time                      `json:"end_time"`
	Platform         string                         `json:"platform"`
	GroupID          *int64                         `json:"group_id,omitempty"`
	ActiveAlertCount int64                          `json:"active_alert_count"`
	PoolWatermarks   []*OpsCockpitPoolWatermarkItem `json:"pool_watermarks"`
	FallbackFunnel   *OpsCockpitFallbackFunnel      `json:"fallback_funnel"`
	ModelHealth      []*OpsCockpitModelHealthItem   `json:"model_health"`
	TopErrorUsers    []*OpsCockpitErrorUserItem     `json:"top_error_users"`
}

const (
	opsCockpitModelLimit   = 12
	opsCockpitUserLimit    = 10
	opsCockpitQueryTTL     = 2500 * time.Millisecond
	opsCockpitLongQueryTTL = 10 * time.Second
)

// GetCockpitInsights returns aggregated operational intelligence for the Ops Cockpit.
func (s *OpsService) GetCockpitInsights(ctx context.Context, filter *OpsDashboardFilter) (*OpsCockpitInsightsResponse, error) {
	if s == nil {
		return nil, fmt.Errorf("ops service is nil")
	}
	if err := s.RequireMonitoringEnabled(ctx); err != nil {
		return nil, err
	}
	if filter == nil {
		return nil, fmt.Errorf("nil filter")
	}
	if filter.StartTime.IsZero() || filter.EndTime.IsZero() {
		return nil, fmt.Errorf("start_time/end_time required")
	}

	normalized := &OpsDashboardFilter{
		StartTime: filter.StartTime.UTC(),
		EndTime:   filter.EndTime.UTC(),
		Platform:  strings.TrimSpace(strings.ToLower(filter.Platform)),
		GroupID:   filter.GroupID,
		QueryMode: filter.QueryMode,
	}

	resp := &OpsCockpitInsightsResponse{
		StartTime:      normalized.StartTime,
		EndTime:        normalized.EndTime,
		Platform:       normalized.Platform,
		GroupID:        normalized.GroupID,
		PoolWatermarks: []*OpsCockpitPoolWatermarkItem{},
		FallbackFunnel: &OpsCockpitFallbackFunnel{
			Tiers: defaultEmptyFallbackTiers(),
		},
		ModelHealth:   []*OpsCockpitModelHealthItem{},
		TopErrorUsers: []*OpsCockpitErrorUserItem{},
	}

	// 1. Live pool watermarks + 60m self-healing recovery + concurrency load rate.
	if watermarks, err := s.buildCockpitPoolWatermarks(ctx, normalized.Platform, normalized.GroupID); err == nil && len(watermarks) > 0 {
		resp.PoolWatermarks = watermarks
	}

	// 2. Database-backed insights via optional companion interface (run in parallel).
	repo, ok := s.opsRepo.(OpsCockpitInsightsRepository)
	if !ok || repo == nil {
		return resp, nil
	}

	queryTTL := opsCockpitQueryTTL
	if normalized.EndTime.Sub(normalized.StartTime) > 24*time.Hour {
		queryTTL = opsCockpitLongQueryTTL
	}

	var wg sync.WaitGroup
	wg.Add(4)

	go func() {
		defer wg.Done()
		qCtx, cancel := context.WithTimeout(ctx, queryTTL)
		defer cancel()
		if cnt, err := repo.GetCockpitActiveAlertsCount(qCtx); err == nil {
			resp.ActiveAlertCount = cnt
		}
	}()

	go func() {
		defer wg.Done()
		qCtx, cancel := context.WithTimeout(ctx, queryTTL)
		defer cancel()
		if funnel, err := repo.GetCockpitFallbackFunnel(qCtx, normalized); err == nil && funnel != nil {
			resp.FallbackFunnel = funnel
		}
	}()

	go func() {
		defer wg.Done()
		qCtx, cancel := context.WithTimeout(ctx, queryTTL)
		defer cancel()
		if models, err := repo.GetCockpitModelHealth(qCtx, normalized, opsCockpitModelLimit); err == nil && models != nil {
			resp.ModelHealth = models
		}
	}()

	go func() {
		defer wg.Done()
		qCtx, cancel := context.WithTimeout(ctx, queryTTL)
		defer cancel()
		if users, err := repo.GetCockpitTopErrorUsers(qCtx, normalized, opsCockpitUserLimit); err == nil && users != nil {
			resp.TopErrorUsers = users
		}
	}()

	wg.Wait()

	return resp, nil
}

func defaultEmptyFallbackTiers() []OpsCockpitFallbackTier {
	return []OpsCockpitFallbackTier{
		{Tier: "tier1_free_oauth"},
		{Tier: "tier2_direct_grant"},
		{Tier: "tier3_paid_fallback"},
	}
}

func (s *OpsService) buildCockpitPoolWatermarks(ctx context.Context, platformFilter string, groupIDFilter *int64) ([]*OpsCockpitPoolWatermarkItem, error) {
	if s.accountRepo == nil {
		return nil, nil
	}
	accounts, err := s.listAllAccountsForOps(ctx, platformFilter, groupIDFilter)
	if err != nil {
		return nil, err
	}
	var poolLoads []PoolLoad
	if s.concurrencyService != nil {
		if loads, lErr := s.ComputePoolLoadRates(ctx); lErr == nil {
			poolLoads = loads
		}
	}
	return BuildCockpitPoolWatermarks(accounts, poolLoads, platformFilter, groupIDFilter, time.Now()), nil
}

// BuildCockpitPoolWatermarks is the pure aggregation + watermark evaluation logic
// for unit testing and runtime reuse.
func BuildCockpitPoolWatermarks(
	accounts []Account,
	poolLoads []PoolLoad,
	platformFilter string,
	groupIDFilter *int64,
	now time.Time,
) []*OpsCockpitPoolWatermarkItem {
	type poolKey struct {
		platform string
		groupID  int64
	}
	type poolStats struct {
		platform            string
		groupID             int64
		groupName           string
		total               int
		healthy             int
		rateLimited         int
		recoveringWithin60m int
		hardUnavailable     int
	}

	normPlatform := strings.TrimSpace(strings.ToLower(platformFilter))
	recoverCutoff := now.Add(60 * time.Minute)
	pools := make(map[poolKey]*poolStats)

	for i := range accounts {
		acc := &accounts[i]
		if acc.ID <= 0 {
			continue
		}
		// Skip intentionally disabled accounts from active watermark target.
		if strings.EqualFold(acc.Status, StatusDisabled) {
			continue
		}
		accPlatform := strings.TrimSpace(strings.ToLower(acc.Platform))
		if normPlatform != "" && accPlatform != normPlatform {
			continue
		}

		isRateLimited := acc.RateLimitResetAt != nil && now.Before(*acc.RateLimitResetAt)
		isOverloaded := acc.OverloadUntil != nil && now.Before(*acc.OverloadUntil)
		isTempUnsched := acc.TempUnschedulableUntil != nil && now.Before(*acc.TempUnschedulableUntil)
		hasError := acc.Status == StatusError
		if hasError {
			isRateLimited = false
			isOverloaded = false
		}
		isHealthy := acc.Status == StatusActive && acc.Schedulable && !isRateLimited && !isOverloaded && !isTempUnsched

		recoveringSoon := false
		if !isHealthy && !hasError && acc.Schedulable {
			var latestReset *time.Time
			for _, ts := range []*time.Time{acc.RateLimitResetAt, acc.OverloadUntil, acc.TempUnschedulableUntil} {
				if ts != nil && now.Before(*ts) {
					if latestReset == nil || ts.After(*latestReset) {
						latestReset = ts
					}
				}
			}
			if latestReset != nil && !latestReset.After(recoverCutoff) {
				recoveringSoon = true
			}
		}
		isHardUnavail := !isHealthy && !recoveringSoon

		matchedGroups := make([]*Group, 0, len(acc.Groups))
		for _, grp := range acc.Groups {
			if grp == nil || grp.ID <= 0 {
				continue
			}
			if groupIDFilter != nil && *groupIDFilter > 0 && grp.ID != *groupIDFilter {
				continue
			}
			matchedGroups = append(matchedGroups, grp)
		}
		// If filtering by group and account isn't in that group, skip.
		if groupIDFilter != nil && *groupIDFilter > 0 && len(matchedGroups) == 0 {
			continue
		}
		if len(matchedGroups) == 0 {
			// Ungrouped active account falls back to platform-level bucket (groupID=0).
			matchedGroups = append(matchedGroups, &Group{
				ID:       0,
				Name:     strings.ToUpper(accPlatform),
				Platform: accPlatform,
			})
		}

		for _, grp := range matchedGroups {
			pName := strings.TrimSpace(strings.ToLower(grp.Platform))
			if pName == "" {
				pName = accPlatform
			}
			key := poolKey{platform: pName, groupID: grp.ID}
			st := pools[key]
			if st == nil {
				gName := strings.TrimSpace(grp.Name)
				if gName == "" {
					gName = fmt.Sprintf("#%d", grp.ID)
				}
				st = &poolStats{
					platform:  pName,
					groupID:   grp.ID,
					groupName: gName,
				}
				pools[key] = st
			}
			st.total++
			if isHealthy {
				st.healthy++
			}
			if isRateLimited {
				st.rateLimited++
			}
			if recoveringSoon {
				st.recoveringWithin60m++
			}
			if isHardUnavail {
				st.hardUnavailable++
			}
		}
	}

	// Fold concurrency pool loads by (platform, group_id) across channel types.
	type loadAgg struct {
		inFlight int
		seats    int
		waiting  int
		maxLoad  float64
	}
	loadByKey := make(map[poolKey]*loadAgg)
	for _, pl := range poolLoads {
		key := poolKey{platform: strings.TrimSpace(strings.ToLower(pl.Platform)), groupID: pl.GroupID}
		la := loadByKey[key]
		if la == nil {
			la = &loadAgg{}
			loadByKey[key] = la
		}
		la.inFlight += pl.InFlight
		la.seats += pl.Seats
		la.waiting += pl.Waiting
		if pl.LoadRatePct > la.maxLoad {
			la.maxLoad = pl.LoadRatePct
		}
	}

	items := make([]*OpsCockpitPoolWatermarkItem, 0, len(pools))
	for key, st := range pools {
		var inFlight, seats, waiting int
		var loadPct float64
		if la := loadByKey[key]; la != nil {
			inFlight = la.inFlight
			seats = la.seats
			waiting = la.waiting
			if la.seats > 0 {
				loadPct = math.Round(float64(la.inFlight+la.waiting)/float64(la.seats)*1000) / 10
			}
			if la.maxLoad > loadPct {
				loadPct = math.Round(la.maxLoad*10) / 10
			}
		}

		label := st.groupName
		if st.platform != "" && !strings.EqualFold(st.groupName, st.platform) {
			label = fmt.Sprintf("%s / %s", strings.ToUpper(st.platform), st.groupName)
		}

		decision := EvaluatePoolWatermark(PoolWatermarkInput{
			PoolName:            label,
			Platform:            st.platform,
			GroupID:             st.groupID,
			TotalAccounts:       st.total,
			HealthySchedulable:  st.healthy,
			RecoveringWithin60m: st.recoveringWithin60m,
			HardUnavailable:     st.hardUnavailable,
			LoadRatePct:         loadPct,
		}, PoolWatermarkPolicy{
			Strategy:       PoolWatermarkStrategyBalanced,
			TargetAccounts: st.total,
		})

		items = append(items, &OpsCockpitPoolWatermarkItem{
			Platform:             st.platform,
			GroupID:              st.groupID,
			GroupName:            st.groupName,
			TotalAccounts:        st.total,
			HealthySchedulable:   st.healthy,
			RateLimited:          st.rateLimited,
			RecoveringWithin60m:  st.recoveringWithin60m,
			HardUnavailable:      st.hardUnavailable,
			InFlight:             inFlight,
			Seats:                seats,
			Waiting:              waiting,
			LoadRatePct:          loadPct,
			HealthyRatio:         math.Round(decision.HealthyRatio*1000) / 10,
			ProjectedHealthy60m:  decision.ProjectedHealthy60m,
			SuggestedAddAccounts: decision.SuggestedAddAccounts,
			Verdict:              decision.Verdict,
			Strategy:             decision.Strategy,
			SummaryCN:            decision.SummaryCN,
		})
	}

	verdictRank := func(v PoolWatermarkVerdict) int {
		switch v {
		case PoolWatermarkVerdictCriticalRestock:
			return 0
		case PoolWatermarkVerdictWarnRestock:
			return 1
		case PoolWatermarkVerdictSelfHealingWatch:
			return 2
		default:
			return 3
		}
	}

	sort.Slice(items, func(i, j int) bool {
		ri, rj := verdictRank(items[i].Verdict), verdictRank(items[j].Verdict)
		if ri != rj {
			return ri < rj
		}
		if items[i].LoadRatePct != items[j].LoadRatePct {
			return items[i].LoadRatePct > items[j].LoadRatePct
		}
		if items[i].TotalAccounts != items[j].TotalAccounts {
			return items[i].TotalAccounts > items[j].TotalAccounts
		}
		return items[i].GroupName < items[j].GroupName
	})

	return items
}
