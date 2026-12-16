package service

import (
	"context"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/pkg/usagestats"
)

// GetPassiveUsageBatch 批量构建多个账号的「被动」用量窗口（与
// GET /admin/accounts/:id/usage?source=passive 同源），但把账号读取与窗口统计
// 聚合查询批量化，消除账号列表页逐行扇出的 N+1：
//
//   - accountRepo.GetByIDs 一次取回全部账号（原单查路径每个账号一条 GetByID）；
//   - 对需要窗口统计的 Anthropic OAuth/SetupToken 账号，按相同窗口起点 UNION ALL 一条常量下界聚合
//     （没有该能力时才按起点分桶回退），结果预热进 UsageCache.windowStatsCache
//     （addWindowStats 命中即不再单查）；5h/7d 本地窗口用一条双窗口扫描代替两次聚合；
//   - 随后对每个账号调用同一内部 helper，保证返回 UsageInfo 与单查路径逐字节一致
//     （含 OpenAI codex 被动重建、Anthropic 7d/7d-Sonnet 子窗、forbidden/ban 标记等）。
//
// 返回 map[accountID]*UsageInfo。无法服务被动用量的账号（如未接入 usage-window adapter 的账号、
// 已删除账号）会被静默跳过，不在结果 map 中——上层据此让对应 cell 显示「-」，与单查
// 路径报错后前端的降级行为一致。
func (s *AccountUsageService) GetPassiveUsageBatch(ctx context.Context, accountIDs []int64) map[int64]*UsageInfo {
	result := make(map[int64]*UsageInfo)
	if s == nil || s.accountRepo == nil || len(accountIDs) == 0 {
		return result
	}

	// 去重，保留首次出现顺序。
	uniqueIDs := make([]int64, 0, len(accountIDs))
	seen := make(map[int64]struct{}, len(accountIDs))
	for _, id := range accountIDs {
		if id <= 0 {
			continue
		}
		if _, ok := seen[id]; ok {
			continue
		}
		seen[id] = struct{}{}
		uniqueIDs = append(uniqueIDs, id)
	}
	if len(uniqueIDs) == 0 {
		return result
	}

	accounts, err := s.accountRepo.GetByIDs(ctx, uniqueIDs)
	if err != nil || len(accounts) == 0 {
		return result
	}

	// 预热窗口统计缓存：Anthropic OAuth/SetupToken 的被动路径会调 addWindowStats，
	// local-window adapter 直接消费 5h/7d 本地窗口。两者都必须在批量入口走
	// GetAccountWindowStatsBatch，避免账号列表页退化成 per-account 聚合 SQL。
	s.prefetchWindowStatsForPassive(ctx, accounts)
	localWindows := s.loadLocalWindowStatsForPassive(ctx, accounts)
	openAIWindows := s.loadOpenAICodexWindowStatsForPassive(ctx, accounts)
	tokenPlanMonthlyStats := s.loadTokenPlanMonthlyWindowStatsForPassive(ctx, accounts)
	tokenPlanPeerCaps := s.resolveTokenPlanPeerMedianCaps(ctx, accounts, time.Now())

	for _, account := range accounts {
		if account == nil {
			continue
		}
		if !accountUsageWindowAdapterSupportsPassive(accountUsageWindowAdapterFor(account)) {
			continue
		}
		var (
			usage *UsageInfo
			perr  error
		)
		if windows, ok := localWindows[account.ID]; ok {
			now := time.Now()
			usage = buildLocalWindowUsageFromStats(now, windows.fiveHour, windows.sevenDay)
			applyNewAPIUsageWindowSnapshot(account, usage)
			s.applyNewAPIDualTrackQuotaBatch(account, usage, tokenPlanMonthlyStats, tokenPlanPeerCaps, now)
			attachUpstreamQuotaForAccount(account, usage)
		} else if windows, ok := openAIWindows[account.ID]; ok {
			usage = s.buildPassiveOpenAIUsage(ctx, account, &windows)
			attachUpstreamQuotaForAccount(account, usage)
		} else {
			// TK perf: the account is already fully loaded (GetByIDs above), so build
			// the passive usage straight from it instead of GetPassiveUsage(ctx, ID),
			// which would re-issue a per-account GetByID (a PK lookup + a groups join)
			// for data we already hold. With the window-stats cache prewarmed above,
			// that GetByID was the last residual per-account DB round-trip in this
			// fan-out. See getPassiveUsageForAccount.
			usage, perr = s.getPassiveUsageForAccount(ctx, account)
		}
		if perr != nil || usage == nil {
			continue
		}
		result[account.ID] = usage
	}
	return result
}

// prefetchWindowStatsForPassive 把被动路径需要的窗口统计批量查询并写入
// UsageCache.windowStatsCache，使随后的 GetPassiveUsage→addWindowStats 命中缓存、
// 不再逐账号单查。仅纳入 Anthropic OAuth/SetupToken 账号（OpenAI/Kiro 被动路径
// 不读窗口统计，local-window adapter 读取固定 5h/7d）。失败开放：任何查询失败只是少预热几个
// 账号，后续单查会自然回填。
func (s *AccountUsageService) prefetchWindowStatsForPassive(ctx context.Context, accounts []*Account) {
	if s.usageLogRepo == nil || s.cache == nil {
		return
	}
	batchReader, hasBatch := s.usageLogRepo.(accountWindowStatsBatchReader)
	if !hasBatch {
		return // 无批量能力时不预热，交由单查路径（语义不变，只是少一层优化）
	}

	now := time.Now()
	type query struct {
		id    int64
		start time.Time
	}
	grouped := make(map[time.Duration][]query)
	for _, account := range accounts {
		if account == nil || accountUsageWindowAdapterFor(account) != accountUsageWindowAdapterAnthropic {
			continue
		}
		info := s.passiveAnthropicWindows(account)
		for _, window := range []struct {
			duration time.Duration
			progress *UsageProgress
		}{{5 * time.Hour, info.FiveHour}, {7 * 24 * time.Hour, info.SevenDay}} {
			if window.progress == nil || window.progress.ResetsAt == nil || !now.Before(*window.progress.ResetsAt) {
				continue
			}
			start := window.progress.ResetsAt.Add(-window.duration)
			if start.After(now) {
				continue
			}
			key := windowStatsCacheKey{accountID: account.ID, duration: window.duration}
			if cached, ok := s.cache.windowStatsCache.Load(key); ok {
				if c, ok := cached.(*windowStatsCache); ok && c.startTime.Equal(start) && now.Sub(c.timestamp) < windowStatsCacheTTL {
					continue
				}
			}
			grouped[window.duration] = append(grouped[window.duration], query{account.ID, start})
		}
	}
	for duration, queries := range grouped {
		byStart := make(map[time.Time][]int64)
		startByID := make(map[int64]time.Time)
		var ids []int64
		var starts []time.Time
		for _, q := range queries {
			start := q.start.UTC()
			byStart[start] = append(byStart[start], q.id)
			startByID[q.id] = start
			ids = append(ids, q.id)
			starts = append(starts, start)
		}
		if multi, ok := s.usageLogRepo.(accountWindowStatsMultiStartReader); ok {
			statsByAccount, err := multi.GetAccountWindowStatsForStarts(ctx, ids, starts)
			if err == nil {
				s.storePrefetchedWindowStats(ids, statsByAccount, now, duration, startByID)
				continue
			}
		}
		for startTime, ids := range byStart {
			statsByAccount, err := batchReader.GetAccountWindowStatsBatch(ctx, ids, startTime)
			if err != nil {
				continue // 失败开放：该桶不预热，单查回填
			}
			s.storePrefetchedWindowStats(ids, statsByAccount, now, duration, startByID)
		}
	}
}

func (s *AccountUsageService) storePrefetchedWindowStats(ids []int64, statsByAccount map[int64]*usagestats.AccountStats, now time.Time, duration time.Duration, startByID map[int64]time.Time) {
	for _, id := range ids {
		ws := &WindowStats{}
		if stats := statsByAccount[id]; stats != nil {
			ws = &WindowStats{
				Requests:     stats.Requests,
				Tokens:       stats.Tokens,
				Cost:         stats.Cost,
				StandardCost: stats.StandardCost,
				UserCost:     stats.UserCost,
			}
		}
		s.cache.windowStatsCache.Store(windowStatsCacheKey{accountID: id, duration: duration}, &windowStatsCache{
			stats:     ws,
			timestamp: now,
			startTime: startByID[id],
		})
	}
}

type localWindowStatsForPassive struct {
	fiveHour *usagestats.AccountStats
	sevenDay *usagestats.AccountStats
}

func (s *AccountUsageService) loadLocalWindowStatsForPassive(ctx context.Context, accounts []*Account) map[int64]localWindowStatsForPassive {
	result := make(map[int64]localWindowStatsForPassive)
	if s.usageLogRepo == nil || len(accounts) == 0 {
		return result
	}

	ids := make([]int64, 0, len(accounts))
	for _, account := range accounts {
		if account == nil || accountUsageWindowAdapterFor(account) != accountUsageWindowAdapterLocal {
			continue
		}
		ids = append(ids, account.ID)
	}
	if len(ids) == 0 {
		return result
	}

	now := time.Now()
	if dual, ok := s.loadDualWindowStats(ctx, ids, now); ok {
		return dual
	}
	if batchReader, ok := s.usageLogRepo.(accountWindowStatsBatchReader); ok {
		fiveHourByAccount, fiveErr := batchReader.GetAccountWindowStatsBatch(ctx, ids, now.Add(-5*time.Hour))
		sevenDayByAccount, sevenErr := batchReader.GetAccountWindowStatsBatch(ctx, ids, now.Add(-7*24*time.Hour))
		if fiveErr == nil && sevenErr == nil {
			for _, id := range ids {
				result[id] = localWindowStatsForPassive{
					fiveHour: fiveHourByAccount[id],
					sevenDay: sevenDayByAccount[id],
				}
			}
			return result
		}
	}

	for _, id := range ids {
		var windows localWindowStatsForPassive
		if stats, err := s.usageLogRepo.GetAccountWindowStats(ctx, id, now.Add(-5*time.Hour)); err == nil {
			windows.fiveHour = stats
		}
		if stats, err := s.usageLogRepo.GetAccountWindowStats(ctx, id, now.Add(-7*24*time.Hour)); err == nil {
			windows.sevenDay = stats
		}
		result[id] = windows
	}
	return result
}

func (s *AccountUsageService) loadOpenAICodexWindowStatsForPassive(ctx context.Context, accounts []*Account) map[int64]localWindowStatsForPassive {
	result := make(map[int64]localWindowStatsForPassive)
	if s.usageLogRepo == nil || len(accounts) == 0 {
		return result
	}

	ids := make([]int64, 0, len(accounts))
	for _, account := range accounts {
		if account == nil || accountUsageWindowAdapterFor(account) != accountUsageWindowAdapterOpenAI {
			continue
		}
		ids = append(ids, account.ID)
	}
	if len(ids) == 0 {
		return result
	}

	now := time.Now()
	if dual, ok := s.loadDualWindowStats(ctx, ids, now); ok {
		return dual
	}
	if batchReader, ok := s.usageLogRepo.(accountWindowStatsBatchReader); ok {
		fiveHourByAccount, fiveErr := batchReader.GetAccountWindowStatsBatch(ctx, ids, now.Add(-5*time.Hour))
		sevenDayByAccount, sevenErr := batchReader.GetAccountWindowStatsBatch(ctx, ids, now.Add(-7*24*time.Hour))
		if fiveErr == nil && sevenErr == nil {
			for _, id := range ids {
				result[id] = localWindowStatsForPassive{
					fiveHour: fiveHourByAccount[id],
					sevenDay: sevenDayByAccount[id],
				}
			}
			return result
		}
	}

	for _, id := range ids {
		var windows localWindowStatsForPassive
		if stats, err := s.usageLogRepo.GetAccountWindowStats(ctx, id, now.Add(-5*time.Hour)); err == nil {
			windows.fiveHour = stats
		}
		if stats, err := s.usageLogRepo.GetAccountWindowStats(ctx, id, now.Add(-7*24*time.Hour)); err == nil {
			windows.sevenDay = stats
		}
		result[id] = windows
	}
	return result
}

func (s *AccountUsageService) loadDualWindowStats(ctx context.Context, ids []int64, now time.Time) (map[int64]localWindowStatsForPassive, bool) {
	dual, ok := s.usageLogRepo.(accountWindowStatsDualWindowReader)
	if !ok || len(ids) == 0 {
		return nil, false
	}
	sevenDayByAccount, fiveHourByAccount, err := dual.GetAccountWindowStatsDualWindow(ctx, ids, now.Add(-7*24*time.Hour), now.Add(-5*time.Hour))
	if err != nil {
		return nil, false
	}
	result := make(map[int64]localWindowStatsForPassive, len(ids))
	for _, id := range ids {
		result[id] = localWindowStatsForPassive{
			fiveHour: fiveHourByAccount[id],
			sevenDay: sevenDayByAccount[id],
		}
	}
	return result, true
}

func applyPreloadedCodexWindowStats(usage *UsageInfo, preloaded *localWindowStatsForPassive) {
	if usage == nil || preloaded == nil {
		return
	}
	if preloaded.fiveHour != nil && usage.FiveHour != nil {
		usage.FiveHour.WindowStats = windowStatsFromAccountStats(preloaded.fiveHour)
	}
	if preloaded.sevenDay != nil {
		if usage.SevenDay == nil {
			usage.SevenDay = &UsageProgress{UtilizationUnknown: true}
		}
		usage.SevenDay.WindowStats = windowStatsFromAccountStats(preloaded.sevenDay)
	}
}
