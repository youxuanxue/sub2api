package service

// 本文件由 gateway_service.go 纯移动拆分而来：账号选择与负载感知调度、窗口费用
// 与 RPM 预取、候选排序/过滤、混合平台调度与选择失败诊断。仅做代码搬迁，
// 无任何行为变更。

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	mathrand "math/rand"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/Wei-Shaw/sub2api/internal/pkg/claude"
	"github.com/Wei-Shaw/sub2api/internal/pkg/ctxkey"
	"github.com/Wei-Shaw/sub2api/internal/pkg/logger"
)

// SelectAccount 选择账号（粘性会话+优先级）
func (s *GatewayService) SelectAccount(ctx context.Context, groupID *int64, sessionHash string) (*Account, error) {
	return s.SelectAccountForModel(ctx, groupID, sessionHash, "")
}

// SelectAccountForModel 选择支持指定模型的账号（粘性会话+优先级+模型映射）
func (s *GatewayService) SelectAccountForModel(ctx context.Context, groupID *int64, sessionHash string, requestedModel string) (*Account, error) {
	return s.SelectAccountForModelWithExclusions(ctx, groupID, sessionHash, requestedModel, nil)
}

// SelectAccountForModelWithExclusions selects an account supporting the requested model while excluding specified accounts.
func (s *GatewayService) SelectAccountForModelWithExclusions(ctx context.Context, groupID *int64, sessionHash string, requestedModel string, excludedIDs map[int64]struct{}) (*Account, error) {
	if selected, handled, err := selectCandidateFromContext(ctx, candidateSelectOptions{excluded: excludedIDs}); handled {
		if err != nil {
			return nil, err
		}
		return selected.Account, nil
	}
	// 优先检查 context 中的强制平台（/antigravity 路由）
	var platform string
	forcePlatform, hasForcePlatform := ctx.Value(ctxkey.ForcePlatform).(string)
	if hasForcePlatform && forcePlatform != "" {
		platform = forcePlatform
	} else if groupID != nil {
		origGroupID := derefGroupID(groupID)
		group, resolvedGroupID, err := s.resolveGatewayGroup(ctx, groupID)
		if err != nil {
			return nil, err
		}
		if group == nil {
			return nil, ErrGroupNotFound
		}
		if derefGroupID(resolvedGroupID) != origGroupID {
			ctx = WithoutCompositeRouteContext(ctx)
		}
		groupID = resolvedGroupID
		ctx = s.withGroupContext(ctx, group)
		platform = group.Platform
		if group.Platform == PlatformComposite {
			decision, ok, err := s.resolveCompositeRouteDecision(ctx, group, requestedModel, CompositeRouteEndpointAny)
			if err != nil {
				return nil, err
			}
			if !ok {
				return nil, fmt.Errorf("%w supporting model: %s (composite target platform unknown)", ErrNoAvailableAccounts, requestedModel)
			}
			if isCompositePoolDecision(decision) {
				// 多平台候选池：generic 网关成为统一池执行器，按候选平台跨平台选号。
				// 平台保持 composite 哨兵（仅用于日志/诊断，下游门按 ctx 候选池判定）；
				// 池不改写请求体模型，最终平台由选号结果决定。候选池写回 ctx
				//（immutable），供 listSchedulableAccounts 与 sticky/模型门使用。
				ctx = WithCompositeRouteDecision(ctx, decision)
				platform = PlatformComposite
			} else {
				platform = decision.TargetPlatform
				requestedModel = decision.UpstreamModel
				ctx = WithCompositeRouteDecision(ctx, decision)
			}
		}
	} else {
		// 无分组时只使用原生 anthropic 平台
		platform = PlatformAnthropic
	}
	ctx = s.withGatewayProfitControlGate(ctx, groupID)
	ctx = s.withCompositePoolWindowSettings(ctx)

	// Claude Code 限制可能已将 groupID 解析为 fallback group，
	// 渠道限制预检查必须使用解析后的分组。
	if s.checkChannelPricingRestriction(ctx, groupID, requestedModel) {
		slog.Warn("channel pricing restriction blocked request",
			"group_id", derefGroupID(groupID),
			"model", requestedModel)
		return nil, tkOpenAICompatChannelPricingRestrictionError(requestedModel)
	}

	// anthropic/gemini 分组支持混合调度（包含启用了 mixed_scheduling 的 antigravity 账户）
	// 注意：强制平台模式不走混合调度
	if (platform == PlatformAnthropic || platform == PlatformGemini) && !hasForcePlatform {
		account, err := s.selectAccountWithMixedScheduling(ctx, groupID, sessionHash, requestedModel, excludedIDs, platform)
		if err != nil {
			return nil, err
		}
		return s.schedulerSnapshot.hydrateSelectedAccount(ctx, groupID, account)
	}

	// antigravity 分组、强制平台模式或无分组使用单平台选择
	// 注意：强制平台模式也必须遵守分组限制，不再回退到全平台查询
	account, err := s.selectAccountForModelWithPlatform(ctx, groupID, sessionHash, requestedModel, excludedIDs, platform)
	if err != nil {
		return nil, err
	}
	return s.schedulerSnapshot.hydrateSelectedAccount(ctx, groupID, account)
}

// SelectAccountWithLoadAwareness selects account with load-awareness and wait plan.
// metadataUserID: 用于客户端亲和调度，从中提取客户端 ID
// sub2apiUserID: 系统用户 ID，用于二维亲和调度
func (s *GatewayService) SelectAccountWithLoadAwareness(ctx context.Context, groupID *int64, sessionHash string, requestedModel string, excludedIDs map[int64]struct{}, metadataUserID string, sub2apiUserID int64) (*AccountSelectionResult, error) {
	if selected, handled, err := selectCandidateFromContext(ctx, candidateSelectOptions{excluded: excludedIDs, acquire: true}); handled {
		return selected, err
	}
	// 调试日志：记录调度入口参数
	excludedIDsList := make([]int64, 0, len(excludedIDs))
	for id := range excludedIDs {
		excludedIDsList = append(excludedIDsList, id)
	}
	slog.Debug("account_scheduling_starting",
		"group_id", derefGroupID(groupID),
		"model", requestedModel,
		"session", shortSessionHash(sessionHash),
		"excluded_ids", excludedIDsList)

	cfg := s.schedulingConfig()

	// 检查 Claude Code 客户端限制（可能会替换 groupID 为降级分组）
	origGroupID := derefGroupID(groupID)
	group, groupID, err := s.checkClaudeCodeRestriction(ctx, groupID)
	if err != nil {
		return nil, err
	}
	if derefGroupID(groupID) != origGroupID {
		ctx = WithoutCompositeRouteContext(ctx)
	}
	ctx = s.withGroupContext(ctx, group)
	ctx = s.withGatewayProfitControlGate(ctx, groupID)
	ctx, stickyTracker := withStickySelectionTracker(ctx)

	ctx, platform, hasForcePlatform, err := s.resolvePlatform(ctx, groupID, group, requestedModel)
	if err != nil {
		return nil, err
	}
	if derefGroupID(groupID) != origGroupID {
		if upstreamModel, ok := ResolvedUpstreamModelFromContext(ctx); ok && upstreamModel != "" {
			requestedModel = upstreamModel
		}
	}

	// Claude Code 限制可能已将 groupID 解析为 fallback group，
	// 渠道限制预检查必须在解析出目标平台/账号池与上游模型后执行。
	if s.checkChannelPricingRestriction(ctx, groupID, requestedModel) {
		slog.Warn("channel pricing restriction blocked request",
			"group_id", derefGroupID(groupID),
			"model", requestedModel)
		return nil, tkOpenAICompatChannelPricingRestrictionError(requestedModel)
	}

	var stickyAccountID int64
	var stickySource string
	if prefetch := prefetchedStickyAccountIDFromContext(ctx, groupID); prefetch > 0 {
		stickyAccountID = prefetch
		stickySource = "prefetch"
		stickyTracker.initialAccountID = prefetch
		stickyTracker.initialKnown = true
	} else if sessionHash != "" && s.cache != nil {
		if accountID, err := s.cache.GetSessionAccountID(ctx, derefGroupID(groupID), sessionHash); err == nil {
			stickyAccountID = accountID
			stickySource = "cache"
			stickyTracker.initialAccountID = accountID
			stickyTracker.initialKnown = true
		} else if errors.Is(err, ErrStickySessionNotFound) {
			stickyTracker.initialKnown = true
		}
	} else {
		stickyTracker.initialKnown = true
	}

	// [DEBUG-STICKY] 调度器入口日志
	slog.Info("sticky.scheduler_entry",
		"group_id", derefGroupID(groupID),
		"session_hash", shortSessionHash(sessionHash),
		"sticky_account_id", stickyAccountID,
		"sticky_source", stickySource,
		"model", requestedModel,
		"load_batch", cfg.LoadBatchEnabled,
		"has_concurrency_svc", s.concurrencyService != nil,
		"excluded_count", len(excludedIDs),
	)

	if s.debugModelRoutingEnabled() && requestedModel != "" {
		groupPlatform := ""
		if group != nil {
			groupPlatform = group.Platform
		}
		logger.LegacyPrintf("service.gateway", "[ModelRoutingDebug] select entry: group_id=%v group_platform=%s model=%s session=%s sticky_account=%d load_batch=%v concurrency=%v",
			derefGroupID(groupID), groupPlatform, requestedModel, shortSessionHash(sessionHash), stickyAccountID, cfg.LoadBatchEnabled, s.concurrencyService != nil)
	}

	if s.concurrencyService == nil || !cfg.LoadBatchEnabled {
		// 复制排除列表，用于会话限制拒绝时的重试
		localExcluded := make(map[int64]struct{})
		for k, v := range excludedIDs {
			localExcluded[k] = v
		}

		for {
			stickyTracker.bound = false
			account, err := s.SelectAccountForModelWithExclusions(ctx, groupID, sessionHash, requestedModel, localExcluded)
			if err != nil {
				return nil, err
			}
			rollbackRejectedLegacyCandidate := func() {
				if !stickyTracker.bound {
					return
				}
				restoreID := stickyAccountID
				if stickyTracker.cleared || restoreID == account.ID {
					restoreID = 0
				}
				_ = s.RollbackTentativeStickySession(ctx, groupID, sessionHash, account.ID, restoreID)
				stickyTracker.bound = false
			}

			result, err := s.tryAcquireAccountSlot(ctx, account.ID, account.Concurrency)
			if err == nil && result.Acquired {
				// 获取槽位后检查会话限制（使用 sessionHash 作为会话标识符）
				if !s.checkAndRegisterSession(ctx, account, sessionHash) {
					result.ReleaseFunc()                   // 释放槽位
					rollbackRejectedLegacyCandidate()      // 回滚被会话限制拒绝的临时绑定
					localExcluded[account.ID] = struct{}{} // 排除此账号
					continue                               // 重新选择
				}
				return s.newSelectionResult(ctx, groupID, account, true, result.ReleaseFunc, nil)
			}

			// 对于等待计划的情况，也需要先检查会话限制
			if !s.checkAndRegisterSession(ctx, account, sessionHash) {
				rollbackRejectedLegacyCandidate()
				localExcluded[account.ID] = struct{}{}
				continue
			}

			if stickyAccountID > 0 && stickyAccountID == account.ID && s.concurrencyService != nil {
				waitingCount, _ := s.concurrencyService.GetAccountWaitingCount(ctx, account.ID)
				if waitingCount < cfg.StickySessionMaxWaiting {
					if waitTimeout, shouldWait := tkClampCapacityWaitTimeout(ctx, s.settingService, cfg.StickySessionWaitTimeout); shouldWait {
						return s.newSelectionResult(ctx, groupID, account, false, nil, &AccountWaitPlan{
							AccountID:      account.ID,
							MaxConcurrency: account.Concurrency,
							Timeout:        waitTimeout,
							MaxWaiting:     cfg.StickySessionMaxWaiting,
						})
					}
				}
			}
			if waitTimeout, shouldWait := tkClampCapacityWaitTimeout(ctx, s.settingService, cfg.FallbackWaitTimeout); shouldWait {
				return s.newSelectionResult(ctx, groupID, account, false, nil, &AccountWaitPlan{
					AccountID:      account.ID,
					MaxConcurrency: account.Concurrency,
					Timeout:        waitTimeout,
					MaxWaiting:     cfg.FallbackMaxWaiting,
				})
			}
			continue
		}
	}

	ctx = s.withCompositePoolWindowSettings(ctx)
	preferOAuth := platform == PlatformGemini
	if s.debugModelRoutingEnabled() && requestedModel != "" && modelRoutingAppliesToTargetPlatform(platform) {
		logger.LegacyPrintf("service.gateway", "[ModelRoutingDebug] load-aware enabled: group_id=%v model=%s session=%s platform=%s", derefGroupID(groupID), requestedModel, shortSessionHash(sessionHash), platform)
	}
	if err := s.tkGroupUnsupportedModelShortCircuit(groupID, requestedModel); err != nil {
		return nil, err
	}

	accounts, useMixed, err := s.listSchedulableAccountsForModel(ctx, groupID, platform, hasForcePlatform, requestedModel)
	if err != nil {
		return nil, err
	}
	if len(accounts) == 0 {
		return nil, s.tkGroupUnsupportedModelRecordErr(groupID, requestedModel, tkWrapSelectionFailure(platform, requestedModel, selectionFailureStats{}))
	}
	ctx = s.withWindowCostPrefetch(ctx, accounts)
	ctx = s.withRPMPrefetch(ctx, accounts)

	// 提前构建 accountByID（供 Layer 1 和 Layer 1.5 使用）
	accountByID := make(map[int64]*Account, len(accounts))
	for i := range accounts {
		accountByID[accounts[i].ID] = &accounts[i]
	}
	isExcluded := func(accountID int64) bool {
		if excludedIDs == nil {
			return false
		}
		_, excluded := excludedIDs[accountID]
		return excluded
	}

	// Resolve explicit account routes for the target protocol platform.
	var routingAccountIDs []int64
	if group != nil && requestedModel != "" && modelRoutingAppliesToPlatform(platform, group.Platform) {
		routingAccountIDs = group.GetRoutingAccountIDs(requestedModel)
		if s.debugModelRoutingEnabled() {
			logger.LegacyPrintf("service.gateway", "[ModelRoutingDebug] context group routing: group_id=%d model=%s enabled=%v rules=%d matched_ids=%v session=%s sticky_account=%d",
				group.ID, requestedModel, group.ModelRoutingEnabled, len(group.ModelRouting), routingAccountIDs, shortSessionHash(sessionHash), stickyAccountID)
			if len(routingAccountIDs) == 0 && group.ModelRoutingEnabled && len(group.ModelRouting) > 0 {
				keys := make([]string, 0, len(group.ModelRouting))
				for k := range group.ModelRouting {
					keys = append(keys, k)
				}
				sort.Strings(keys)
				const maxKeys = 20
				if len(keys) > maxKeys {
					keys = keys[:maxKeys]
				}
				logger.LegacyPrintf("service.gateway", "[ModelRoutingDebug] context group routing miss: group_id=%d model=%s patterns(sample)=%v", group.ID, requestedModel, keys)
			}
		}
	}

	// ============ Layer 1: 模型路由优先选择（优先级高于粘性会话） ============
	if len(routingAccountIDs) > 0 && s.concurrencyService != nil {
		// 1. 过滤出路由列表中可调度的账号
		var routingCandidates []*Account
		var filteredExcluded, filteredMissing, filteredUnsched, filteredPlatform, filteredModelScope, filteredModelMapping, filteredChannelRestricted, filteredWindowCost int
		var modelScopeSkippedIDs []int64 // 记录因模型限流被跳过的账号 ID
		for _, routingAccountID := range routingAccountIDs {
			if isExcluded(routingAccountID) {
				filteredExcluded++
				continue
			}
			account, ok := accountByID[routingAccountID]
			if !ok {
				filteredMissing++
				continue
			}
			if reason := s.gatewayAccountEligibilityReason(ctx, account, platform, useMixed, requestedModel, false); reason != "" {
				switch reason {
				case "not_schedulable":
					filteredUnsched++
				case "platform_mismatch":
					filteredPlatform++
				case "model_unsupported":
					filteredModelMapping++
				case "model_cooling":
					filteredModelScope++
					modelScopeSkippedIDs = append(modelScopeSkippedIDs, account.ID)
				}
				continue
			}
			if !s.isGatewayAccountProfitEligible(ctx, account) {
				continue
			}
			if !s.gatewaySchedulingPlatformMatchesAccount(ctx, account, platform, useMixed) {
				filteredPlatform++
				continue
			}
			if requestedModel != "" && !s.gatewaySchedulingModelSupported(ctx, account, requestedModel) {
				filteredModelMapping++
				continue
			}
			if s.needsUpstreamChannelRestrictionCheck(ctx, groupID) && s.isUpstreamModelRestrictedByChannel(ctx, *groupID, account, requestedModel) {
				filteredChannelRestricted++
				continue
			}
			if !s.isAccountSchedulableForModelSelection(ctx, account, requestedModel) {
				filteredModelScope++
				modelScopeSkippedIDs = append(modelScopeSkippedIDs, account.ID)
				continue
			}
			// 配额检查
			if !s.isAccountSchedulableForQuota(account) {
				continue
			}
			// 窗口费用检查（非粘性会话路径）
			if !s.isAccountSchedulableForWindowCost(ctx, account, false) {
				filteredWindowCost++
				continue
			}
			routingCandidates = append(routingCandidates, account)
		}
		routingCandidates = tkFilterCandidatesByTrafficProfile(ctx, routingCandidates)

		if s.debugModelRoutingEnabled() {
			logger.LegacyPrintf("service.gateway", "[ModelRoutingDebug] routed candidates: group_id=%v model=%s routed=%d candidates=%d filtered(excluded=%d missing=%d unsched=%d platform=%d model_scope=%d model_mapping=%d channel_restricted=%d window_cost=%d)",
				derefGroupID(groupID), requestedModel, len(routingAccountIDs), len(routingCandidates),
				filteredExcluded, filteredMissing, filteredUnsched, filteredPlatform, filteredModelScope, filteredModelMapping, filteredChannelRestricted, filteredWindowCost)
			if len(modelScopeSkippedIDs) > 0 {
				logger.LegacyPrintf("service.gateway", "[ModelRoutingDebug] model_rate_limited accounts skipped: group_id=%v model=%s account_ids=%v",
					derefGroupID(groupID), requestedModel, modelScopeSkippedIDs)
			}
		}

		if len(routingCandidates) > 0 {
			// 1.5. 在路由账号范围内检查粘性会话
			if sessionHash != "" && stickyAccountID > 0 {
				slog.Debug("sticky.layer1_5_checking",
					"sticky_account_id", stickyAccountID,
					"in_routing_list", containsInt64(routingAccountIDs, stickyAccountID),
					"is_excluded", isExcluded(stickyAccountID),
					"in_account_map", func() bool { _, ok := accountByID[stickyAccountID]; return ok }(),
					"session", shortSessionHash(sessionHash),
				)
				if containsInt64(routingAccountIDs, stickyAccountID) && !isExcluded(stickyAccountID) {
					// 粘性账号在路由列表中，优先使用
					if stickyAccount, ok := accountByID[stickyAccountID]; ok {
						var stickyCacheMissReason string

						eligibilityReason := s.gatewayAccountEligibilityReason(ctx, stickyAccount, platform, useMixed, requestedModel, true)
						clearStickyTrafficProfile := tkShouldClearStickyForTrafficProfile(ctx, stickyAccount)
						if clearStickyTrafficProfile && s.cache != nil {
							_ = s.cache.DeleteSessionAccountID(ctx, derefGroupID(groupID), sessionHash)
							markStickySelectionCleared(ctx)
						}
						gatePass := eligibilityReason == "" &&
							!clearStickyTrafficProfile &&
							!s.tkShouldClearStickyForSaturation(ctx, stickyAccount, sessionHash, requestedModel) &&
							s.isAccountSchedulableForWindowCost(ctx, stickyAccount, true)

						if gatePass { // 粘性会话窗口费用+RPM 检查
							result, err := s.tryAcquireAccountSlot(ctx, stickyAccountID, stickyAccount.Concurrency)
							if err == nil && result.Acquired {
								// 会话数量限制检查
								if !s.checkAndRegisterSession(ctx, stickyAccount, sessionHash) {
									result.ReleaseFunc() // 释放槽位
									stickyCacheMissReason = "session_limit"
									// 继续到负载感知选择
								} else {
									slog.Debug("sticky.layer1_5_hit",
										"account_id", stickyAccountID,
										"session", shortSessionHash(sessionHash),
										"result", "slot_acquired",
									)
									if s.debugModelRoutingEnabled() {
										logger.LegacyPrintf("service.gateway", "[ModelRoutingDebug] routed sticky hit: group_id=%v model=%s session=%s account=%d", derefGroupID(groupID), requestedModel, shortSessionHash(sessionHash), stickyAccountID)
									}
									return s.newSelectionResult(ctx, groupID, stickyAccount, true, result.ReleaseFunc, nil)
								}
							}

							if stickyCacheMissReason == "" {
								waitingCount, _ := s.concurrencyService.GetAccountWaitingCount(ctx, stickyAccountID)
								if waitingCount < cfg.StickySessionMaxWaiting {
									// 会话数量限制检查（等待计划也需要占用会话配额）
									if !s.checkAndRegisterSession(ctx, stickyAccount, sessionHash) {
										stickyCacheMissReason = "session_limit"
										// 会话限制已满，继续到负载感知选择
									} else {
										// 必须走 newSelectionResult 以 hydrate 账号凭证：
										// 调度快照中的账号是精简版（OAuth token 等被剥离），
										// 直接返回会导致后续转发缺少凭证而鉴权失败。
										if waitTimeout, shouldWait := tkClampCapacityWaitTimeout(ctx, s.settingService, cfg.StickySessionWaitTimeout); shouldWait {
											return s.newSelectionResult(ctx, groupID, stickyAccount, false, nil, &AccountWaitPlan{
												AccountID:      stickyAccountID,
												MaxConcurrency: stickyAccount.Concurrency,
												Timeout:        waitTimeout,
												MaxWaiting:     cfg.StickySessionMaxWaiting,
											})
										}
									}
								} else {
									stickyCacheMissReason = "wait_queue_full"
								}
							}
							// 粘性账号槽位满且等待队列已满，继续使用负载感知选择
						} else if eligibilityReason != "" {
							stickyCacheMissReason = eligibilityReason
						} else {
							stickyCacheMissReason = "gate_check"
						}

						// 记录粘性缓存未命中的结构化日志
						if stickyCacheMissReason != "" {
							baseRPM := stickyAccount.GetBaseRPM()
							var currentRPM int
							if count, ok := rpmFromPrefetchContext(ctx, stickyAccount.ID); ok {
								currentRPM = count
							}
							logger.LegacyPrintf("service.gateway", "[StickyCacheMiss] reason=%s account_id=%d session=%s current_rpm=%d base_rpm=%d",
								stickyCacheMissReason, stickyAccountID, shortSessionHash(sessionHash), currentRPM, baseRPM)
						}
					} else {
						_ = s.cache.DeleteSessionAccountID(ctx, derefGroupID(groupID), sessionHash)
						markStickySelectionCleared(ctx)
						logger.LegacyPrintf("service.gateway", "[StickyCacheMiss] reason=account_cleared account_id=%d session=%s current_rpm=0 base_rpm=0",
							stickyAccountID, shortSessionHash(sessionHash))
					}
				}
			}

			// 2. 批量获取负载信息
			routingLoads := make([]AccountWithConcurrency, 0, len(routingCandidates))
			for _, acc := range routingCandidates {
				routingLoads = append(routingLoads, AccountWithConcurrency{
					ID:             acc.ID,
					MaxConcurrency: acc.EffectiveLoadFactor(),
				})
			}
			routingLoadMap, _ := s.concurrencyService.GetAccountsLoadBatch(ctx, routingLoads)

			// 3. 按负载感知排序
			var routingAvailable []accountWithLoad
			for _, acc := range routingCandidates {
				loadInfo := routingLoadMap[acc.ID]
				if loadInfo == nil {
					loadInfo = &AccountLoadInfo{AccountID: acc.ID}
				}
				if loadInfo.LoadRate < 100 {
					routingAvailable = append(routingAvailable, accountWithLoad{account: acc, loadInfo: loadInfo, requestedModel: requestedModel})
				}
			}

			if len(routingAvailable) > 0 {
				s.computeAnthropicSaturationPenalties(ctx, routingAvailable, requestedModel)
				// 排序：优先级 > 负载率 > 最后使用时间
				sort.SliceStable(routingAvailable, func(i, j int) bool {
					a, b := routingAvailable[i], routingAvailable[j]
					if a.effectivePriority() != b.effectivePriority() {
						return a.effectivePriority() < b.effectivePriority()
					}
					if a.loadInfo.LoadRate != b.loadInfo.LoadRate {
						return a.loadInfo.LoadRate < b.loadInfo.LoadRate
					}
					switch {
					case a.account.LastUsedAt == nil && b.account.LastUsedAt != nil:
						return true
					case a.account.LastUsedAt != nil && b.account.LastUsedAt == nil:
						return false
					case a.account.LastUsedAt == nil && b.account.LastUsedAt == nil:
						return false
					default:
						return a.account.LastUsedAt.Before(*b.account.LastUsedAt)
					}
				})
				shuffleWithinSortGroups(routingAvailable)

				// 4. 尝试获取槽位
				for _, item := range routingAvailable {
					result, err := s.tryAcquireAccountSlot(ctx, item.account.ID, item.account.Concurrency)
					if err == nil && result.Acquired {
						// 会话数量限制检查
						if !s.checkAndRegisterSession(ctx, item.account, sessionHash) {
							result.ReleaseFunc() // 释放槽位，继续尝试下一个账号
							continue
						}
						selection, selErr := s.newSelectionResult(ctx, groupID, item.account, true, result.ReleaseFunc, nil)
						if selErr != nil {
							return nil, selErr
						}
						if sessionHash != "" && s.cache != nil {
							_ = s.bindGatewayStickySessionDuringSelection(ctx, groupID, sessionHash, item.account.ID)
							if stickyTracker.bound {
								selection.stickySessionBound = true
							}
						}
						if s.debugModelRoutingEnabled() {
							logger.LegacyPrintf("service.gateway", "[ModelRoutingDebug] routed select: group_id=%v model=%s session=%s account=%d", derefGroupID(groupID), requestedModel, shortSessionHash(sessionHash), item.account.ID)
						}
						return selection, nil
					}
				}

				// 5. 所有路由账号槽位满，尝试返回等待计划（选择负载最低的）
				// 遍历找到第一个满足会话限制的账号
				for _, item := range routingAvailable {
					if !s.checkAndRegisterSession(ctx, item.account, sessionHash) {
						continue // 会话限制已满，尝试下一个
					}
					if s.debugModelRoutingEnabled() {
						logger.LegacyPrintf("service.gateway", "[ModelRoutingDebug] routed wait: group_id=%v model=%s session=%s account=%d", derefGroupID(groupID), requestedModel, shortSessionHash(sessionHash), item.account.ID)
					}
					if waitTimeout, shouldWait := tkClampCapacityWaitTimeout(ctx, s.settingService, cfg.StickySessionWaitTimeout); shouldWait {
						return s.newSelectionResult(ctx, groupID, item.account, false, nil, &AccountWaitPlan{
							AccountID:      item.account.ID,
							MaxConcurrency: item.account.Concurrency,
							Timeout:        waitTimeout,
							MaxWaiting:     cfg.StickySessionMaxWaiting,
						})
					}
				}
				// 所有路由账号会话限制都已满，继续到 Layer 2 回退
			}
			// 路由列表中的账号都不可用（负载率 >= 100），继续到 Layer 2 回退
			logger.LegacyPrintf("service.gateway", "[ModelRouting] All routed accounts unavailable for model=%s, falling back to normal selection", requestedModel)
		}
	}

	// ============ Layer 1.5: 粘性会话（仅在无模型路由配置时生效） ============
	if len(routingAccountIDs) == 0 && sessionHash != "" && stickyAccountID > 0 && !isExcluded(stickyAccountID) {
		accountID := stickyAccountID
		if accountID > 0 && !isExcluded(accountID) {
			account, ok := accountByID[accountID]
			if ok {
				// 检查账户是否需要清理粘性会话绑定
				clearSticky := shouldClearStickySession(account, requestedModel) ||
					s.tkShouldClearStickyForSaturation(ctx, account, sessionHash, requestedModel) ||
					tkShouldClearStickyForTrafficProfile(ctx, account)
				if clearSticky {
					slog.Debug("sticky.layer1_5_no_routing_clear",
						"account_id", accountID,
						"reason", "should_clear_sticky_session",
						"session", shortSessionHash(sessionHash),
					)
					_ = s.cache.DeleteSessionAccountID(ctx, derefGroupID(groupID), sessionHash)
					markStickySelectionCleared(ctx)
				}

				// 注意：不再检查 isAccountInGroup，因为 accountByID 已经从按分组过滤的
				// accounts 列表构建，账号一定在分组内。而 scheduler snapshot 缓存
				// 反序列化后 AccountGroups 字段为空，导致 isAccountInGroup 永远返回 false。
				platformOK := s.isAccountAllowedForPlatformModel(ctx, account, platform, useMixed, requestedModel)
				profitOK := s.isGatewayAccountProfitEligible(ctx, account)
				modelSupported := requestedModel == "" || s.isModelSupportedByAccountWithContext(ctx, account, requestedModel)
				modelSchedulable := s.isAccountSchedulableForModelSelection(ctx, account, requestedModel)
				quotaOK := s.isAccountSchedulableForQuota(account)
				windowCostOK := s.isAccountSchedulableForWindowCost(ctx, account, true)
				rpmOK := s.isAccountSchedulableForRPM(ctx, account, true)
				schedulable := s.isAccountSchedulableForSelection(account)

				slog.Debug("sticky.layer1_5_no_routing_checks",
					"account_id", accountID,
					"session", shortSessionHash(sessionHash),
					"clear_sticky", clearSticky,
					"schedulable", schedulable,
					"platform_ok", platformOK,
					"profit_ok", profitOK,
					"model_supported", modelSupported,
					"model_schedulable", modelSchedulable,
					"quota_ok", quotaOK,
					"window_cost_ok", windowCostOK,
					"rpm_ok", rpmOK,
				)

				if !clearSticky && s.gatewayAccountEligible(ctx, account, platform, useMixed, requestedModel, true) && windowCostOK {
					result, err := s.tryAcquireAccountSlot(ctx, accountID, account.Concurrency)
					if err == nil && result.Acquired {
						// 会话数量限制检查
						if !s.checkAndRegisterSession(ctx, account, sessionHash) {
							result.ReleaseFunc() // 释放槽位，继续到 Layer 2
							slog.Debug("sticky.layer1_5_no_routing_miss",
								"account_id", accountID,
								"reason", "session_limit",
								"session", shortSessionHash(sessionHash),
							)
						} else {
							slog.Debug("sticky.layer1_5_no_routing_hit",
								"account_id", accountID,
								"session", shortSessionHash(sessionHash),
								"result", "slot_acquired",
							)
							return s.newSelectionResult(ctx, groupID, account, true, result.ReleaseFunc, nil)
						}
					} else {
						slog.Debug("sticky.layer1_5_no_routing_slot_busy",
							"account_id", accountID,
							"session", shortSessionHash(sessionHash),
						)
					}

					waitingCount, _ := s.concurrencyService.GetAccountWaitingCount(ctx, accountID)
					if waitingCount < cfg.StickySessionMaxWaiting {
						// 会话数量限制检查（等待计划也需要占用会话配额）
						if !s.checkAndRegisterSession(ctx, account, sessionHash) {
							// 会话限制已满，继续到 Layer 2
						} else {
							slog.Debug("sticky.layer1_5_no_routing_hit",
								"account_id", accountID,
								"session", shortSessionHash(sessionHash),
								"result", "wait_plan",
							)
							if waitTimeout, shouldWait := tkClampCapacityWaitTimeout(ctx, s.settingService, cfg.StickySessionWaitTimeout); shouldWait {
								return s.newSelectionResult(ctx, groupID, account, false, nil, &AccountWaitPlan{
									AccountID:      accountID,
									MaxConcurrency: account.Concurrency,
									Timeout:        waitTimeout,
									MaxWaiting:     cfg.StickySessionMaxWaiting,
								})
							}
						}
					}
				} else if !clearSticky {
					slog.Debug("sticky.layer1_5_no_routing_miss",
						"account_id", accountID,
						"reason", "gate_check_failed",
						"session", shortSessionHash(sessionHash),
					)
				}
			} else {
				slog.Debug("sticky.layer1_5_no_routing_miss",
					"account_id", accountID,
					"reason", "account_not_in_map",
					"session", shortSessionHash(sessionHash),
				)
			}
		}
	} else if len(routingAccountIDs) == 0 && sessionHash != "" {
		slog.Debug("sticky.layer1_5_no_routing_skip",
			"sticky_account_id", stickyAccountID,
			"is_excluded", func() bool { return stickyAccountID > 0 && isExcluded(stickyAccountID) }(),
			"session", shortSessionHash(sessionHash),
			"reason", func() string {
				if stickyAccountID == 0 {
					return "no_sticky_binding"
				}
				return "sticky_account_excluded"
			}(),
		)
	}

	// ============ Layer 2: 负载感知选择 ============
	slog.Debug("sticky.layer2_fallback",
		"session", shortSessionHash(sessionHash),
		"sticky_account_id", stickyAccountID,
		"reason", "sticky_not_used_falling_back_to_load_balance",
		"total_accounts", len(accounts),
	)
	candidates := s.gatewayCandidates(ctx, accounts, platform, useMixed, requestedModel, excludedIDs)
	if len(candidates) == 0 {
		stats := s.logDetailedSelectionFailure(ctx, groupID, sessionHash, requestedModel, platform, accounts, excludedIDs, useMixed)
		slog.Warn("account_scheduling_loadbalance_no_candidates",
			"group_id", derefGroupID(groupID),
			"model", requestedModel,
			"session", shortSessionHash(sessionHash),
			"total_accounts", stats.Total,
			"filtered_excluded", stats.Excluded,
			"filtered_unschedulable", stats.Unschedulable,
			"filtered_platform", stats.PlatformFiltered,
			"filtered_model_unsupported", stats.ModelUnsupported,
			"filtered_model_rate_limited", stats.ModelRateLimited,
			"eligible_before_quota", stats.Eligible,
		)
		otherFilters := stats.Total - stats.Excluded
		if s.tkThinPoolAllExcluded(ctx, len(accounts), stats.Excluded, otherFilters) {
			slog.Warn("account_scheduling_thin_pool_all_excluded",
				"group_id", derefGroupID(groupID),
				"model", requestedModel,
				"session", shortSessionHash(sessionHash),
				"total_accounts", stats.Total,
				"filtered_excluded", stats.Excluded,
			)
			return nil, ErrThinPoolAllExcluded
		}
		return nil, s.tkGroupUnsupportedModelRecordErr(groupID, requestedModel, tkWrapSelectionFailure(platform, requestedModel, stats))
	}

	accountLoads := make([]AccountWithConcurrency, 0, len(candidates))
	for _, acc := range candidates {
		accountLoads = append(accountLoads, AccountWithConcurrency{
			ID:             acc.ID,
			MaxConcurrency: acc.EffectiveLoadFactor(),
		})
	}

	loadMap, err := s.concurrencyService.GetAccountsLoadBatch(ctx, accountLoads)
	if err != nil {
		if result, ok, legacyErr := s.tryAcquireByLegacyOrder(ctx, candidates, groupID, sessionHash, preferOAuth, requestedModel); legacyErr != nil {
			return nil, legacyErr
		} else if ok {
			return result, nil
		}
	} else {
		var available []accountWithLoad
		for _, acc := range candidates {
			loadInfo := loadMap[acc.ID]
			if loadInfo == nil {
				loadInfo = &AccountLoadInfo{AccountID: acc.ID}
			}
			if loadInfo.LoadRate < 100 {
				available = append(available, accountWithLoad{
					account:        acc,
					loadInfo:       loadInfo,
					requestedModel: requestedModel,
				})
			}
		}

		s.computeAnthropicSaturationPenalties(ctx, available, requestedModel)
		computeAnthropicKiroPenalties(ctx, available, requestedModel)

		// 分层过滤选择：优先级 →（可选）最早重置 → 负载率 → LRU
		for len(available) > 0 {
			// 1. 取优先级最小的集合
			candidates := filterByMinPriority(available)
			// 2. （可选）use-it-or-lose-it：优先选用会话窗口最早重置的账号
			if cfg.PreferSoonestReset {
				candidates = filterBySoonestReset(candidates)
			}
			// 3. 取负载率最低的集合
			candidates = filterByMinLoadRate(candidates)
			// 4. LRU 选择最久未用的账号
			selected := selectByLRU(candidates, preferOAuth)
			if selected == nil {
				break
			}

			result, err := s.tryAcquireAccountSlot(ctx, selected.account.ID, selected.account.Concurrency)
			if err == nil && result.Acquired {
				// 会话数量限制检查
				if !s.checkAndRegisterSession(ctx, selected.account, sessionHash) {
					result.ReleaseFunc() // 释放槽位，继续尝试下一个账号
				} else {
					selection, selErr := s.newSelectionResult(ctx, groupID, selected.account, true, result.ReleaseFunc, nil)
					if selErr != nil {
						return nil, selErr
					}
					if sessionHash != "" && s.cache != nil {
						_ = s.bindGatewayStickySessionDuringSelection(ctx, groupID, sessionHash, selected.account.ID)
						if stickyTracker.bound {
							selection.stickySessionBound = true
						}
					}
					return selection, nil
				}
			}

			// 移除已尝试的账号，重新进行分层过滤
			selectedID := selected.account.ID
			newAvailable := make([]accountWithLoad, 0, len(available)-1)
			for _, acc := range available {
				if acc.account.ID != selectedID {
					newAvailable = append(newAvailable, acc)
				}
			}
			available = newAvailable
		}
	}

	// ============ Layer 3: 兜底排队 ============
	s.sortCandidatesForFallback(candidates, preferOAuth, cfg.FallbackSelectionMode, requestedModel)
	for _, acc := range candidates {
		// 会话数量限制检查（等待计划也需要占用会话配额）
		if !s.checkAndRegisterSession(ctx, acc, sessionHash) {
			continue // 会话限制已满，尝试下一个账号
		}
		if waitTimeout, shouldWait := tkClampCapacityWaitTimeout(ctx, s.settingService, cfg.FallbackWaitTimeout); shouldWait {
			return s.newSelectionResult(ctx, groupID, acc, false, nil, &AccountWaitPlan{
				AccountID:      acc.ID,
				MaxConcurrency: acc.Concurrency,
				Timeout:        waitTimeout,
				MaxWaiting:     cfg.FallbackMaxWaiting,
			})
		}
	}
	stats := s.logDetailedSelectionFailure(ctx, groupID, sessionHash, requestedModel, platform, accounts, excludedIDs, useMixed)
	return nil, s.tkGroupUnsupportedModelRecordErr(groupID, requestedModel, tkWrapSelectionFailure(platform, requestedModel, stats))
}

func (s *GatewayService) tryAcquireByLegacyOrder(ctx context.Context, candidates []*Account, groupID *int64, sessionHash string, preferOAuth bool, requestedModel ...string) (*AccountSelectionResult, bool, error) {
	ordered := append([]*Account(nil), candidates...)
	sortAccountsByPriorityAndLastUsed(ordered, preferOAuth, requestedModel...)

	for _, acc := range ordered {
		result, err := s.tryAcquireAccountSlot(ctx, acc.ID, acc.Concurrency)
		if err == nil && result.Acquired {
			// 会话数量限制检查
			if !s.checkAndRegisterSession(ctx, acc, sessionHash) {
				result.ReleaseFunc() // 释放槽位，继续尝试下一个账号
				continue
			}
			selection, err := s.newSelectionResult(ctx, groupID, acc, true, result.ReleaseFunc, nil)
			if err != nil {
				return nil, false, err
			}
			if sessionHash != "" && s.cache != nil {
				_ = s.bindGatewayStickySessionDuringSelection(ctx, groupID, sessionHash, acc.ID)
				if tracker := stickySelectionTrackerFromContext(ctx); tracker != nil && tracker.bound {
					selection.stickySessionBound = true
				}
			}
			return selection, true, nil
		}
	}

	return nil, false, nil
}

func (s *GatewayService) schedulingConfig() config.GatewaySchedulingConfig {
	if s.cfg != nil {
		return s.cfg.Gateway.Scheduling
	}
	return config.GatewaySchedulingConfig{
		StickySessionMaxWaiting:  3,
		StickySessionWaitTimeout: 45 * time.Second,
		FallbackWaitTimeout:      30 * time.Second,
		FallbackMaxWaiting:       100,
		LoadBatchEnabled:         true,
		SlotCleanupInterval:      30 * time.Second,
	}
}

func (s *GatewayService) withGroupContext(ctx context.Context, group *Group) context.Context {
	if !IsGroupContextValid(group) {
		return ctx
	}
	if existing, ok := ctx.Value(ctxkey.Group).(*Group); ok && existing != nil && existing.ID == group.ID && IsGroupContextValid(existing) {
		return ctx
	}
	return context.WithValue(ctx, ctxkey.Group, group)
}

func (s *GatewayService) groupFromContext(ctx context.Context, groupID int64) *Group {
	if group, ok := ctx.Value(ctxkey.Group).(*Group); ok && IsGroupContextValid(group) && group.ID == groupID {
		return group
	}
	return nil
}

func (s *GatewayService) resolveGroupByID(ctx context.Context, groupID int64) (*Group, error) {
	if group := s.groupFromContext(ctx, groupID); group != nil {
		return group, nil
	}
	group, err := s.groupRepo.GetByIDLite(ctx, groupID)
	if err != nil {
		return nil, fmt.Errorf("get group failed: %w", err)
	}
	return group, nil
}

func (s *GatewayService) ResolveGroupByID(ctx context.Context, groupID int64) (*Group, error) {
	return s.resolveGroupByID(ctx, groupID)
}

// modelRoutingAppliesToPlatform 判定模型路由规则是否适用于本次请求。
//
// 路由规则的存储与查表（Group.ModelRouting / GetRoutingAccountIDs）本身与平台无关。
// 现在放行全部活跃平台分组（含 anthropic、openai、antigravity、gemini、newapi、kiro、
// grok 以及国产/聚合平台）；composite 分组不限定自身平台，只要目标平台落在放行集合内
// 即可复用其规则。
func modelRoutingAppliesToPlatform(targetPlatform, groupPlatform string) bool {
	if !modelRoutingAppliesToTargetPlatform(targetPlatform) {
		return false
	}
	return groupPlatform == targetPlatform || groupPlatform == PlatformComposite
}

// modelRoutingAppliesToTargetPlatform 是放行平台集合的唯一定义处：新增平台只改这里。
// 在只知道目标平台、还没取到分组的位置（调试日志、取分组前的短路）单独判定用。
func modelRoutingAppliesToTargetPlatform(targetPlatform string) bool {
	switch targetPlatform {
	case PlatformAnthropic,
		PlatformOpenAI,
		PlatformAntigravity,
		PlatformGemini,
		PlatformNewAPI,
		PlatformKiro,
		PlatformGrok,
		PlatformKimi,
		PlatformZhipu,
		PlatformDeepseek,
		PlatformMiniMax,
		PlatformTypeSafe,
		PlatformOpenCodeGo,
		PlatformCommandCode,
		PlatformCline,
		PlatformOllamaCloud:
		return true
	default:
		return false
	}
}

func (s *GatewayService) routingAccountIDsForRequest(ctx context.Context, groupID *int64, requestedModel string, platform string) []int64 {
	if groupID == nil || requestedModel == "" || !modelRoutingAppliesToTargetPlatform(platform) {
		return nil
	}
	group, err := s.resolveGroupByID(ctx, *groupID)
	if err != nil || group == nil {
		if s.debugModelRoutingEnabled() {
			logger.LegacyPrintf("service.gateway", "[ModelRoutingDebug] resolve group failed: group_id=%v model=%s platform=%s err=%v", derefGroupID(groupID), requestedModel, platform, err)
		}
		return nil
	}
	if !modelRoutingAppliesToPlatform(platform, group.Platform) {
		if s.debugModelRoutingEnabled() {
			logger.LegacyPrintf("service.gateway", "[ModelRoutingDebug] skip: group platform not eligible: group_id=%d group_platform=%s target_platform=%s model=%s", group.ID, group.Platform, platform, requestedModel)
		}
		return nil
	}
	ids := group.GetRoutingAccountIDs(requestedModel)
	if s.debugModelRoutingEnabled() {
		logger.LegacyPrintf("service.gateway", "[ModelRoutingDebug] routing lookup: group_id=%d model=%s enabled=%v rules=%d matched_ids=%v",
			group.ID, requestedModel, group.ModelRoutingEnabled, len(group.ModelRouting), ids)
	}
	return ids
}

func (s *GatewayService) resolveGatewayGroup(ctx context.Context, groupID *int64) (*Group, *int64, error) {
	if groupID == nil {
		return nil, nil, nil
	}

	currentID := *groupID
	visited := map[int64]struct{}{}
	for {
		if _, seen := visited[currentID]; seen {
			return nil, nil, fmt.Errorf("fallback group cycle detected")
		}
		visited[currentID] = struct{}{}

		group, err := s.resolveGroupByID(ctx, currentID)
		if err != nil {
			return nil, nil, err
		}

		if !group.ClaudeCodeOnly || IsClaudeCodeClient(ctx) || IsClaudeDesktopGatewayClient(ctx) {
			return group, &currentID, nil
		}

		if group.FallbackGroupID == nil {
			return nil, nil, ErrClaudeCodeOnly
		}
		currentID = *group.FallbackGroupID
	}
}

// ClaudeCodeFallbackPending reports when model admission must wait for the scheduling group.
func ClaudeCodeFallbackPending(ctx context.Context, group *Group) bool {
	if group == nil || !group.ClaudeCodeOnly || group.FallbackGroupID == nil {
		return false
	}
	forced, _ := ctx.Value(ctxkey.ForcePlatform).(string)
	return forced == "" && !IsClaudeCodeClient(ctx) && !IsClaudeDesktopGatewayClient(ctx)
}

// checkClaudeCodeRestriction 检查分组的 Claude Code 客户端限制
// 如果分组启用了 claude_code_only 且请求不是来自 Claude Code 客户端：
//   - 有降级分组：返回降级分组的 ID
//   - 无降级分组：返回 ErrClaudeCodeOnly 错误
func (s *GatewayService) checkClaudeCodeRestriction(ctx context.Context, groupID *int64) (*Group, *int64, error) {
	if groupID == nil {
		return nil, groupID, nil
	}

	// 强制平台模式不检查 Claude Code 限制
	if forcePlatform, hasForcePlatform := ctx.Value(ctxkey.ForcePlatform).(string); hasForcePlatform && forcePlatform != "" {
		return nil, groupID, nil
	}

	group, resolvedID, err := s.resolveGatewayGroup(ctx, groupID)
	if err != nil {
		return nil, nil, err
	}

	return group, resolvedID, nil
}

// resolvePlatform 解析本次请求的调度平台。返回值携带可能被池决策写回的 ctx：
// composite account_pool 决策在此把 immutable 候选池写入 ctx（供 listSchedulableAccounts
// 与 sticky/模型门使用），平台返回 composite 哨兵（仅用于日志/诊断）；单平台请求
// 保持原语义，不写任何池值。
func (s *GatewayService) resolvePlatform(ctx context.Context, groupID *int64, group *Group, requestedModel string) (context.Context, string, bool, error) {
	forcePlatform, hasForcePlatform := ctx.Value(ctxkey.ForcePlatform).(string)
	if hasForcePlatform && forcePlatform != "" {
		return ctx, forcePlatform, true, nil
	}
	if platform, ok := ResolvedTargetPlatformFromContext(ctx); ok {
		return ctx, platform, false, nil
	}
	if group != nil {
		if group.Platform == PlatformComposite {
			decision, ok, err := s.resolveCompositeRouteDecision(ctx, group, requestedModel, CompositeRouteEndpointAny)
			if err != nil {
				return ctx, "", false, err
			}
			if !ok {
				return ctx, "", false, fmt.Errorf("%w supporting model: %s (composite target platform unknown)", ErrNoAvailableAccounts, requestedModel)
			}
			if isCompositePoolDecision(decision) {
				// 池决策写回 ctx（immutable 候选池），平台保持 composite 哨兵用于日志。
				return WithCompositeRouteDecision(ctx, decision), PlatformComposite, false, nil
			}
			return WithCompositeRouteDecision(ctx, decision), decision.TargetPlatform, false, nil
		}
		return ctx, group.Platform, false, nil
	}
	if groupID != nil {
		group, err := s.resolveGroupByID(ctx, *groupID)
		if err != nil {
			return ctx, "", false, err
		}
		if group.Platform == PlatformComposite {
			decision, ok, err := s.resolveCompositeRouteDecision(ctx, group, requestedModel, CompositeRouteEndpointAny)
			if err != nil {
				return ctx, "", false, err
			}
			if !ok {
				return ctx, "", false, fmt.Errorf("%w supporting model: %s (composite target platform unknown)", ErrNoAvailableAccounts, requestedModel)
			}
			if isCompositePoolDecision(decision) {
				// 池决策写回 ctx（immutable 候选池），平台保持 composite 哨兵用于日志。
				return WithCompositeRouteDecision(ctx, decision), PlatformComposite, false, nil
			}
			return WithCompositeRouteDecision(ctx, decision), decision.TargetPlatform, false, nil
		}
		return ctx, group.Platform, false, nil
	}
	return ctx, PlatformAnthropic, false, nil
}

func (s *GatewayService) listSchedulableAccounts(ctx context.Context, groupID *int64, platform string, hasForcePlatform bool) ([]Account, bool, error) {
	return s.listSchedulableAccountsForModel(ctx, groupID, platform, hasForcePlatform, "")
}

func (s *GatewayService) listSchedulableAccountsForModel(ctx context.Context, groupID *int64, platform string, hasForcePlatform bool, requestedModel string) ([]Account, bool, error) {
	if GenericCompositePoolActive(ctx) {
		accounts, err := s.listSchedulableAccountsForCompositePool(ctx, groupID, CompositeCandidatePlatformsFromContext(ctx))
		return accounts, false, err
	}
	return s.listSchedulablePlatformBucket(ctx, groupID, platform, hasForcePlatform, requestedModel)
}
func (s *GatewayService) listSchedulablePlatformBucket(ctx context.Context, groupID *int64, platform string, hasForcePlatform bool, requestedModel string) ([]Account, bool, error) {
	platforms, useMixed, allowClaudeCrossPlatform := schedulablePlatformsForRequest(platform, hasForcePlatform, requestedModel)
	if s.schedulerSnapshot != nil {
		if allowClaudeCrossPlatform {
			accounts, err := s.listClaudeCrossPlatformSnapshotAccounts(ctx, groupID, platform, hasForcePlatform)
			if err != nil {
				return nil, useMixed, err
			}
			accounts = s.postFilterSchedulableAccounts(ctx, platform, filterMixedSchedulingAccounts(accounts, useMixed))
			s.logSchedulableAccountList(ctx, "account_scheduling_list_snapshot", groupID, platform, useMixed, len(accounts), len(accounts), accounts)
			return accounts, useMixed, nil
		}
		accounts, useMixed, err := s.schedulerSnapshot.ListSchedulableAccounts(ctx, groupID, platform, hasForcePlatform)
		if err == nil {
			accounts = s.postFilterSchedulableAccounts(ctx, platform, accounts)
			s.logSchedulableAccountList(ctx, "account_scheduling_list_snapshot", groupID, platform, useMixed, len(accounts), len(accounts), accounts)
		}
		return accounts, useMixed, err
	}

	accounts, err := s.querySchedulableAccounts(ctx, groupID, platform, platforms)
	if err != nil {
		slog.Debug("account_scheduling_list_failed",
			"group_id", derefGroupID(groupID),
			"platform", platform,
			"error", err)
		return nil, useMixed, err
	}
	filtered := s.postFilterSchedulableAccounts(ctx, platform, filterMixedSchedulingAccounts(accounts, useMixed))
	logName := "account_scheduling_list_single"
	if len(platforms) > 1 {
		logName = "account_scheduling_list_mixed"
	}
	s.logSchedulableAccountList(ctx, logName, groupID, platform, useMixed, len(accounts), len(filtered), filtered)
	return filtered, useMixed, nil
}

func (s *GatewayService) listClaudeCrossPlatformSnapshotAccounts(ctx context.Context, groupID *int64, platform string, hasForcePlatform bool) ([]Account, error) {
	accounts, _, err := s.schedulerSnapshot.ListSchedulableAccounts(ctx, groupID, platform, hasForcePlatform)
	if err != nil {
		return nil, err
	}
	peerPlatform := ""
	switch platform {
	case PlatformAnthropic:
		peerPlatform = PlatformNewAPI
	case PlatformNewAPI:
		peerPlatform = PlatformAnthropic
	}
	if peerPlatform == "" {
		return accounts, nil
	}
	peerAccounts, _, err := s.schedulerSnapshot.ListSchedulableAccounts(ctx, groupID, peerPlatform, true)
	if err != nil {
		return nil, err
	}
	return appendUniqueAccountsByID(accounts, peerAccounts), nil
}

func appendUniqueAccountsByID(accounts []Account, more []Account) []Account {
	if len(more) == 0 {
		return accounts
	}
	seen := make(map[int64]struct{}, len(accounts)+len(more))
	out := make([]Account, 0, len(accounts)+len(more))
	for _, account := range accounts {
		if _, ok := seen[account.ID]; ok {
			continue
		}
		seen[account.ID] = struct{}{}
		out = append(out, account)
	}
	for _, account := range more {
		if _, ok := seen[account.ID]; ok {
			continue
		}
		seen[account.ID] = struct{}{}
		out = append(out, account)
	}
	return out
}

func schedulablePlatformsForRequest(platform string, hasForcePlatform bool, requestedModel string) ([]string, bool, bool) {
	useMixed := (platform == PlatformAnthropic || platform == PlatformGemini) && !hasForcePlatform
	platforms := []string{platform}
	if useMixed {
		platforms = append(platforms, PlatformAntigravity)
		// Kiro mixed is Claude/anthropic-only (not gemini).
		if platform == PlatformAnthropic {
			platforms = append(platforms, PlatformKiro)
		}
	}
	allowClaudeCrossPlatform := claudeNewAPICrossPlatformRequested(platform, requestedModel, hasForcePlatform)
	if allowClaudeCrossPlatform {
		switch platform {
		case PlatformAnthropic:
			platforms = append(platforms, PlatformNewAPI)
		case PlatformNewAPI:
			platforms = append(platforms, PlatformAnthropic)
		}
	}
	return uniquePlatforms(platforms), useMixed, allowClaudeCrossPlatform
}

func uniquePlatforms(platforms []string) []string {
	seen := make(map[string]struct{}, len(platforms))
	out := make([]string, 0, len(platforms))
	for _, platform := range platforms {
		platform = strings.TrimSpace(platform)
		if platform == "" {
			continue
		}
		if _, ok := seen[platform]; ok {
			continue
		}
		seen[platform] = struct{}{}
		out = append(out, platform)
	}
	return out
}

func claudeNewAPICrossPlatformRequested(platform string, requestedModel string, hasForcePlatform bool) bool {
	if hasForcePlatform || strings.TrimSpace(requestedModel) == "" {
		return false
	}
	if platform != PlatformAnthropic && platform != PlatformNewAPI {
		return false
	}
	return tkIsForwardableAnthropicModelName(requestedModel)
}

func (s *GatewayService) querySchedulableAccounts(ctx context.Context, groupID *int64, platform string, platforms []string) ([]Account, error) {
	if len(platforms) > 1 {
		if groupID != nil {
			return s.accountRepo.ListSchedulableByGroupIDAndPlatforms(ctx, *groupID, platforms)
		}
		if s.cfg.UsesSharedSimpleModePool() {
			return s.accountRepo.ListSchedulableByPlatforms(ctx, platforms)
		}
		return s.accountRepo.ListSchedulableUngroupedByPlatforms(ctx, platforms)
	}
	if s.cfg.UsesSharedSimpleModePool() {
		return s.accountRepo.ListSchedulableByPlatform(ctx, platform)
	}
	if groupID != nil {
		return s.accountRepo.ListSchedulableByGroupIDAndPlatform(ctx, *groupID, platform)
	}
	return s.accountRepo.ListSchedulableUngroupedByPlatform(ctx, platform)
}

func filterMixedSchedulingAccounts(accounts []Account, useMixed bool) []Account {
	if !useMixed {
		return accounts
	}
	filtered := make([]Account, 0, len(accounts))
	for _, acc := range accounts {
		if (acc.Platform == PlatformAntigravity || acc.Platform == PlatformKiro) && !acc.IsMixedSchedulingEnabled() {
			continue
		}
		filtered = append(filtered, acc)
	}
	return filtered
}

func (s *GatewayService) postFilterSchedulableAccounts(ctx context.Context, platform string, accounts []Account) []Account {
	accounts = filterAccountsForNativeGeminiVertexRequirement(ctx, accounts)
	accounts = s.filterAccountsBySchedulingThreshold(ctx, accounts)
	if platform == PlatformGrok || strings.EqualFold(platform, PlatformGrok) {
		accounts = s.filterGrokFreeQuotaAccountsForGateway(ctx, accounts)
	}
	return accounts
}

func (s *GatewayService) logSchedulableAccountList(ctx context.Context, name string, groupID *int64, platform string, useMixed bool, rawCount int, filteredCount int, accounts []Account) {
	attrs := []any{
		"group_id", derefGroupID(groupID),
		"platform", platform,
		"use_mixed", useMixed,
	}
	if rawCount == filteredCount {
		attrs = append(attrs, "count", filteredCount)
	} else {
		attrs = append(attrs, "raw_count", rawCount, "filtered_count", filteredCount)
	}
	slog.Debug(name, attrs...)
	if !slog.Default().Enabled(ctx, slog.LevelDebug) {
		return
	}
	for _, acc := range accounts {
		slog.Debug("account_scheduling_account_detail",
			"account_id", acc.ID,
			"name", acc.Name,
			"platform", acc.Platform,
			"type", acc.Type,
			"status", acc.Status,
			"tls_fingerprint", acc.IsTLSFingerprintEnabled())
	}
}

func (s *GatewayService) isAccountAllowedForPlatform(account *Account, platform string, useMixed bool) bool {
	if account == nil {
		return false
	}
	if useMixed {
		if account.Platform == platform {
			return true
		}
		if account.Platform == PlatformAntigravity && account.IsMixedSchedulingEnabled() {
			return true
		}
		return platform == PlatformAnthropic && account.Platform == PlatformKiro && account.IsMixedSchedulingEnabled()
	}
	return account.Platform == platform
}

func (s *GatewayService) isAccountAllowedForPlatformModel(ctx context.Context, account *Account, platform string, useMixed bool, requestedModel string) bool {
	if GenericCompositePoolActive(ctx) {
		return s.gatewayCompositePoolAllowsAccount(ctx, account) && s.gatewaySchedulingModelSupported(ctx, account, requestedModel)
	}
	if s.isAccountAllowedForPlatform(account, platform, useMixed) {
		return true
	}
	forcePlatform, hasForcePlatform := ctx.Value(ctxkey.ForcePlatform).(string)
	return s.isClaudeNewAPICrossPlatformAccountAllowed(ctx, account, platform, requestedModel, hasForcePlatform && forcePlatform != "")
}

func (s *GatewayService) isClaudeNewAPICrossPlatformAccountAllowed(ctx context.Context, account *Account, platform string, requestedModel string, hasForcePlatform bool) bool {
	if account == nil || !claudeNewAPICrossPlatformRequested(platform, requestedModel, hasForcePlatform) {
		return false
	}
	switch platform {
	case PlatformAnthropic:
		if account.Platform != PlatformNewAPI {
			return false
		}
	case PlatformNewAPI:
		if account.Platform != PlatformAnthropic {
			return false
		}
	default:
		return false
	}
	return accountExplicitlyMapsRequestedModel(account, requestedModel) && s.isModelSupportedByAccountWithContext(ctx, account, requestedModel)
}

func accountExplicitlyMapsRequestedModel(account *Account, requestedModel string) bool {
	if account == nil || strings.TrimSpace(requestedModel) == "" {
		return false
	}
	mapping := account.GetModelMapping()
	if len(mapping) == 0 {
		return false
	}
	for _, key := range openaiCompatMappingLookupKeys(account.Platform, requestedModel) {
		if mappingSupportsRequestedModel(mapping, key) {
			return true
		}
	}
	return false
}

// gatewaySchedulingPlatformMatchesAccount 是 generic 调度选号/sticky/抢槽后复检的
// 账号平台门：composite account_pool 激活时改用候选池成员校验（池 immutable，
// 防止 sticky 命中池外账号导致池塌缩），单平台请求保持
// isAccountAllowedForPlatform 原语义（含混合调度展开）。
func (s *GatewayService) gatewayParentAccountLookup(ctx context.Context) func(int64) *Account {
	return func(id int64) *Account {
		if s == nil {
			return nil
		}
		if s.schedulerSnapshot != nil {
			if a, err := s.schedulerSnapshot.GetAccount(ctx, id); err == nil && a != nil {
				return a
			}
		}
		if s.accountRepo == nil {
			return nil
		}
		a, _ := s.accountRepo.GetByID(ctx, id)
		return a
	}
}

func (s *GatewayService) gatewayCompositePoolAllowsAccount(ctx context.Context, account *Account) bool {
	return genericCompositePoolAllowsAccount(ctx, account) &&
		parentHealthyForShadow(account, s.gatewayParentAccountLookup(ctx))
}

func (s *GatewayService) gatewaySchedulingPlatformMatchesAccount(ctx context.Context, account *Account, platform string, useMixed bool) bool {
	if GenericCompositePoolActive(ctx) {
		return s.gatewayCompositePoolAllowsAccount(ctx, account)
	}
	return s.isAccountAllowedForPlatform(account, platform, useMixed)
}

// gatewaySchedulingModelSupported 是 generic 调度选号/sticky 的模型能力门：
// 池请求先按契约共享谓词（含 OpenAI passthrough 例外）拦截跨平台冒领，再复用
// isModelSupportedByAccountWithContext 保留 Antigravity thinking 后缀、Bedrock
// 模型解析与 OpenAI 退役订阅模型等平台能力校验；单平台请求保持原语义不变。
func (s *GatewayService) gatewaySchedulingModelSupported(ctx context.Context, account *Account, requestedModel string) bool {
	if account == nil || requestedModel == "" {
		return true
	}
	if GenericCompositePoolActive(ctx) {
		claimModel := requestedModel
		if publicModel, ok := RequestedPublicModelFromContext(ctx); ok && publicModel != "" {
			claimModel = publicModel
		}
		passthroughUnfiltered := compositePoolUnfilteredAPIKey(ctx, account)
		if !CompositeAccountMeetsClaimTier(ctx, account, claimModel) && !passthroughUnfiltered {
			return false
		}
	}
	return s.isModelSupportedByAccountWithContext(ctx, account, requestedModel)
}

func (s *GatewayService) isAccountSchedulableForSelection(account *Account) bool {
	if account == nil {
		return false
	}
	return account.IsSchedulable()
}

func (s *GatewayService) isAccountSchedulableForModelSelection(ctx context.Context, account *Account, requestedModel string) bool {
	if account == nil {
		return false
	}
	return account.IsSchedulableForModelWithContext(ctx, requestedModel) &&
		protocolRuntimeAuthorizationReady(ctx, account) &&
		ProtocolRouteLegal(ctx, account, requestedModel)
}

// isAccountInGroup checks if the account belongs to the specified group.
// When groupID is nil, returns true only for ungrouped accounts (no group assignments).
func (s *GatewayService) isAccountInGroup(account *Account, groupID *int64) bool {
	return account.matchesSchedulingGroup(groupID)
}

func (s *GatewayService) tryAcquireAccountSlot(ctx context.Context, accountID int64, maxConcurrency int) (*AcquireResult, error) {
	if s.concurrencyService == nil {
		return &AcquireResult{Acquired: true, ReleaseFunc: func() {}}, nil
	}
	return s.concurrencyService.AcquireAccountSlot(ctx, accountID, maxConcurrency)
}

func (s *GatewayService) getSchedulableAccount(ctx context.Context, accountID int64) (*Account, error) {
	var (
		account *Account
		err     error
	)
	if s.schedulerSnapshot != nil {
		account, err = s.schedulerSnapshot.GetAccount(ctx, accountID)
	} else {
		account, err = s.accountRepo.GetByID(ctx, accountID)
	}
	if err != nil || account == nil {
		return account, err
	}
	if !accountSupportsNativeGeminiVertexRequirement(ctx, account) || s.isAccountBlockedBySchedulingThreshold(ctx, account) {
		return nil, nil
	}
	// Sticky / non-list selection must honor free soft-gate (same as listSchedulableAccounts).
	if account.IsGrok() {
		if gated := s.filterGrokFreeQuotaAccountsForGateway(ctx, []Account{*account}); len(gated) == 0 {
			return nil, nil
		}
	}
	return account, nil
}

// filterAccountsBySchedulingThreshold 在 accounts 上原地剔除被调度阈值暂停的账号并返回剔除后的切片；
// accounts 必须由调用方独占，调用后只能使用返回值。
func (s *GatewayService) filterAccountsBySchedulingThreshold(ctx context.Context, accounts []Account) []Account {
	if len(accounts) == 0 {
		return accounts
	}

	filtered := accounts[:0]
	for i := range accounts {
		if s.isAccountBlockedBySchedulingThreshold(ctx, &accounts[i]) {
			continue
		}
		filtered = append(filtered, accounts[i])
	}
	clear(accounts[len(filtered):])
	return filtered
}

func (s *GatewayService) isAccountBlockedBySchedulingThreshold(ctx context.Context, account *Account) bool {
	if s == nil || s.rateLimitService == nil || account == nil {
		return false
	}
	return s.rateLimitService.ApplyAccountSchedulingThreshold(ctx, account)
}

func (s *GatewayService) newSelectionResult(ctx context.Context, groupID *int64, account *Account, acquired bool, release func(), waitPlan *AccountWaitPlan) (*AccountSelectionResult, error) {
	selection := &AccountSelectionResult{
		Acquired:    acquired,
		ReleaseFunc: release,
		WaitPlan:    waitPlan,
	}
	hydrated, err := s.schedulerSnapshot.hydrateSelectedAccount(ctx, groupID, account)
	if err != nil {
		return releaseProtocolSelectionOnPlanError(selection, err)
	}
	selection.Account = hydrated
	ObserveSelectedAccountPool(ctx, hydrated)
	selection.EffectiveGroup, _ = ctx.Value(ctxkey.Group).(*Group)
	selection.SelectionCtx = ctx
	if tracker := stickySelectionTrackerFromContext(ctx); tracker != nil {
		selection.stickyInitialAccountID = tracker.initialAccountID
		selection.stickyInitialKnown = tracker.initialKnown
		selection.stickySessionCleared = tracker.cleared
		selection.stickySessionBound = tracker.bound
	}
	selection = attachSelectionProfitGate(ctx, selection)
	return attachProtocolPlan(ctx, selection)
}

// filterByMinPriority 过滤出优先级最小的账号集合
func filterByMinPriority(accounts []accountWithLoad) []accountWithLoad {
	if len(accounts) == 0 {
		return accounts
	}
	minPriority := accounts[0].effectivePriority()
	for _, acc := range accounts[1:] {
		if p := acc.effectivePriority(); p < minPriority {
			minPriority = p
		}
	}
	result := make([]accountWithLoad, 0, len(accounts))
	for _, acc := range accounts {
		if acc.effectivePriority() == minPriority {
			result = append(result, acc)
		}
	}
	return result
}

// filterByMinLoadRate 过滤出负载率最低的账号集合
func filterByMinLoadRate(accounts []accountWithLoad) []accountWithLoad {
	if len(accounts) == 0 {
		return accounts
	}
	minLoadRate := accounts[0].loadInfo.LoadRate
	for _, acc := range accounts[1:] {
		if acc.loadInfo.LoadRate < minLoadRate {
			minLoadRate = acc.loadInfo.LoadRate
		}
	}
	result := make([]accountWithLoad, 0, len(accounts))
	for _, acc := range accounts {
		if acc.loadInfo.LoadRate == minLoadRate {
			result = append(result, acc)
		}
	}
	return result
}

// filterBySoonestReset 过滤出「会话窗口最早重置」的账号集合（use-it-or-lose-it）。
// 仅保留拥有未来重置时间（SessionWindowEnd 在当前时间之后）且最早的账号；
// 窗口为空或已过期的账号视为无活跃窗口、优先级最低。
// 当所有账号都没有活跃窗口时，返回原集合（不改变后续 LRU 选择）。
func filterBySoonestReset(accounts []accountWithLoad) []accountWithLoad {
	if len(accounts) <= 1 {
		return accounts
	}
	now := time.Now()
	var minEnd *time.Time
	for _, acc := range accounts {
		end := acc.account.SessionWindowEnd
		if end == nil || !now.Before(*end) {
			continue
		}
		if minEnd == nil || end.Before(*minEnd) {
			minEnd = end
		}
	}
	if minEnd == nil {
		// 没有任何账号拥有活跃窗口，保持原集合
		return accounts
	}
	result := make([]accountWithLoad, 0, len(accounts))
	for _, acc := range accounts {
		end := acc.account.SessionWindowEnd
		if end != nil && now.Before(*end) && end.Equal(*minEnd) {
			result = append(result, acc)
		}
	}
	return result
}

// selectByLRU 从集合中选择最久未用的账号
// 如果有多个账号具有相同的最小 LastUsedAt，则随机选择一个
func selectByLRU(accounts []accountWithLoad, preferOAuth bool) *accountWithLoad {
	if len(accounts) == 0 {
		return nil
	}
	if len(accounts) == 1 {
		return &accounts[0]
	}

	// 1. 找到最小的 LastUsedAt（nil 被视为最小）
	var minTime *time.Time
	hasNil := false
	for _, acc := range accounts {
		if acc.account.LastUsedAt == nil {
			hasNil = true
			break
		}
		if minTime == nil || acc.account.LastUsedAt.Before(*minTime) {
			minTime = acc.account.LastUsedAt
		}
	}

	// 2. 收集所有具有最小 LastUsedAt 的账号索引
	var candidateIdxs []int
	for i, acc := range accounts {
		if hasNil {
			if acc.account.LastUsedAt == nil {
				candidateIdxs = append(candidateIdxs, i)
			}
		} else {
			if acc.account.LastUsedAt != nil && acc.account.LastUsedAt.Equal(*minTime) {
				candidateIdxs = append(candidateIdxs, i)
			}
		}
	}

	// 3. 如果只有一个候选，直接返回
	if len(candidateIdxs) == 1 {
		return &accounts[candidateIdxs[0]]
	}

	// 4. 如果有多个候选且 preferOAuth，优先选择 OAuth 类型
	if preferOAuth {
		var oauthIdxs []int
		for _, idx := range candidateIdxs {
			if accounts[idx].account.Type == AccountTypeOAuth {
				oauthIdxs = append(oauthIdxs, idx)
			}
		}
		if len(oauthIdxs) > 0 {
			candidateIdxs = oauthIdxs
		}
	}

	// 5. 随机选择一个
	selectedIdx := candidateIdxs[mathrand.Intn(len(candidateIdxs))]
	return &accounts[selectedIdx]
}

func sortAccountsByPriorityAndLastUsed(accounts []*Account, preferOAuth bool, requestedModel ...string) {
	model := firstRequestedModel(requestedModel)
	sort.SliceStable(accounts, func(i, j int) bool {
		a, b := accounts[i], accounts[j]
		pa, pb := a.EffectivePriorityForModel(model), b.EffectivePriorityForModel(model)
		if pa != pb {
			return pa < pb
		}
		switch {
		case a.LastUsedAt == nil && b.LastUsedAt != nil:
			return true
		case a.LastUsedAt != nil && b.LastUsedAt == nil:
			return false
		case a.LastUsedAt == nil && b.LastUsedAt == nil:
			if preferOAuth && a.Type != b.Type {
				return a.Type == AccountTypeOAuth
			}
			return false
		default:
			return a.LastUsedAt.Before(*b.LastUsedAt)
		}
	})
	shuffleWithinPriorityAndLastUsed(accounts, preferOAuth, model)
}

// shuffleWithinSortGroups 对排序后的 accountWithLoad 切片，按 (Priority, LoadRate, LastUsedAt) 分组后组内随机打乱。
// 防止并发请求读取同一快照时，确定性排序导致所有请求命中相同账号。
func shuffleWithinSortGroups(accounts []accountWithLoad) {
	if len(accounts) <= 1 {
		return
	}
	i := 0
	for i < len(accounts) {
		j := i + 1
		for j < len(accounts) && sameAccountWithLoadGroup(accounts[i], accounts[j]) {
			j++
		}
		if j-i > 1 {
			mathrand.Shuffle(j-i, func(a, b int) {
				accounts[i+a], accounts[i+b] = accounts[i+b], accounts[i+a]
			})
		}
		i = j
	}
}

// sameAccountWithLoadGroup 判断两个 accountWithLoad 是否属于同一排序组
func sameAccountWithLoadGroup(a, b accountWithLoad) bool {
	if a.account.EffectivePriorityForModel(a.requestedModel) != b.account.EffectivePriorityForModel(b.requestedModel) {
		return false
	}
	if a.loadInfo.LoadRate != b.loadInfo.LoadRate {
		return false
	}
	return sameLastUsedAt(a.account.LastUsedAt, b.account.LastUsedAt)
}

// shuffleWithinPriorityAndLastUsed 对排序后的 []*Account 切片，按 (Priority, LastUsedAt) 分组后组内随机打乱。
//
// 注意：当 preferOAuth=true 时，需要保证 OAuth 账号在同组内仍然优先，否则会把排序时的偏好打散掉。
// 因此这里采用"组内分区 + 分区内 shuffle"的方式：
// - 先把同组账号按 (OAuth / 非 OAuth) 拆成两段，保持 OAuth 段在前；
// - 再分别在各段内随机打散，避免热点。
func shuffleWithinPriorityAndLastUsed(accounts []*Account, preferOAuth bool, requestedModel ...string) {
	if len(accounts) <= 1 {
		return
	}
	model := firstRequestedModel(requestedModel)
	i := 0
	for i < len(accounts) {
		j := i + 1
		for j < len(accounts) && sameAccountGroup(accounts[i], accounts[j], model) {
			j++
		}
		if j-i > 1 {
			if preferOAuth {
				oauth := make([]*Account, 0, j-i)
				others := make([]*Account, 0, j-i)
				for _, acc := range accounts[i:j] {
					if acc.Type == AccountTypeOAuth {
						oauth = append(oauth, acc)
					} else {
						others = append(others, acc)
					}
				}
				if len(oauth) > 1 {
					mathrand.Shuffle(len(oauth), func(a, b int) { oauth[a], oauth[b] = oauth[b], oauth[a] })
				}
				if len(others) > 1 {
					mathrand.Shuffle(len(others), func(a, b int) { others[a], others[b] = others[b], others[a] })
				}
				copy(accounts[i:], oauth)
				copy(accounts[i+len(oauth):], others)
			} else {
				mathrand.Shuffle(j-i, func(a, b int) {
					accounts[i+a], accounts[i+b] = accounts[i+b], accounts[i+a]
				})
			}
		}
		i = j
	}
}

// sameAccountGroup 判断两个 Account 是否属于同一排序组（Priority + LastUsedAt）
func sameAccountGroup(a, b *Account, requestedModel ...string) bool {
	model := firstRequestedModel(requestedModel)
	if a.EffectivePriorityForModel(model) != b.EffectivePriorityForModel(model) {
		return false
	}
	return sameLastUsedAt(a.LastUsedAt, b.LastUsedAt)
}

// sameLastUsedAt 判断两个 LastUsedAt 是否相同（精度到秒）
func sameLastUsedAt(a, b *time.Time) bool {
	switch {
	case a == nil && b == nil:
		return true
	case a == nil || b == nil:
		return false
	default:
		return a.Unix() == b.Unix()
	}
}

// sortCandidatesForFallback 根据配置选择排序策略
// mode: "last_used"(按最后使用时间) 或 "random"(随机)
func (s *GatewayService) sortCandidatesForFallback(accounts []*Account, preferOAuth bool, mode string, requestedModel ...string) {
	if mode == "random" {
		// 先按优先级排序，然后在同优先级内随机打乱
		sortAccountsByPriorityOnly(accounts, preferOAuth, requestedModel...)
		shuffleWithinPriority(accounts, requestedModel...)
	} else {
		// 默认按最后使用时间排序
		sortAccountsByPriorityAndLastUsed(accounts, preferOAuth, requestedModel...)
	}
}

// sortAccountsByPriorityOnly 仅按优先级排序
func sortAccountsByPriorityOnly(accounts []*Account, preferOAuth bool, requestedModel ...string) {
	model := firstRequestedModel(requestedModel)
	sort.SliceStable(accounts, func(i, j int) bool {
		a, b := accounts[i], accounts[j]
		pa, pb := a.EffectivePriorityForModel(model), b.EffectivePriorityForModel(model)
		if pa != pb {
			return pa < pb
		}
		if preferOAuth && a.Type != b.Type {
			return a.Type == AccountTypeOAuth
		}
		return false
	})
}

// shuffleWithinPriority 在同优先级内随机打乱顺序
func shuffleWithinPriority(accounts []*Account, requestedModel ...string) {
	if len(accounts) <= 1 {
		return
	}
	model := firstRequestedModel(requestedModel)
	r := mathrand.New(mathrand.NewSource(time.Now().UnixNano()))
	start := 0
	for start < len(accounts) {
		priority := accounts[start].EffectivePriorityForModel(model)
		end := start + 1
		for end < len(accounts) && accounts[end].EffectivePriorityForModel(model) == priority {
			end++
		}
		// 对 [start, end) 范围内的账户随机打乱
		if end-start > 1 {
			r.Shuffle(end-start, func(i, j int) {
				accounts[start+i], accounts[start+j] = accounts[start+j], accounts[start+i]
			})
		}
		start = end
	}
}

// selectAccountForModelWithPlatform 选择单平台账户（完全隔离）
func (s *GatewayService) selectAccountForModelWithPlatform(ctx context.Context, groupID *int64, sessionHash string, requestedModel string, excludedIDs map[int64]struct{}, platform string) (*Account, error) {
	preferOAuth := platform == PlatformGemini
	routingAccountIDs := s.routingAccountIDsForRequest(ctx, groupID, requestedModel, platform)
	if err := s.tkGroupUnsupportedModelShortCircuit(groupID, requestedModel); err != nil {
		return nil, err
	}

	// require_privacy_set: 获取分组配置。GetByID 会聚合账号计数，旧选号路径不能用它。
	var schedGroup *Group
	if groupID != nil && s.groupRepo != nil {
		schedGroup, _ = s.groupRepo.GetByIDLite(ctx, *groupID)
	}

	ctx = s.withGroupContext(ctx, schedGroup)

	var accounts []Account
	accountsLoaded := false

	// ============ Model Routing (legacy path): apply before sticky session ============
	// When load-awareness is disabled (e.g. concurrency service not configured), we still honor model routing
	// so switching model can switch upstream account within the same sticky session.
	if len(routingAccountIDs) > 0 {
		if s.debugModelRoutingEnabled() {
			logger.LegacyPrintf("service.gateway", "[ModelRoutingDebug] legacy routed begin: group_id=%v model=%s platform=%s session=%s routed_ids=%v",
				derefGroupID(groupID), requestedModel, platform, shortSessionHash(sessionHash), routingAccountIDs)
		}
		// 1) Sticky session only applies if the bound account is within the routing set.
		if sessionHash != "" && s.cache != nil {
			accountID, err := s.cache.GetSessionAccountID(ctx, derefGroupID(groupID), sessionHash)
			if err == nil && accountID > 0 && containsInt64(routingAccountIDs, accountID) {
				if _, excluded := excludedIDs[accountID]; !excluded {
					account, err := s.getSchedulableAccount(ctx, accountID)
					// 检查账号分组归属和平台匹配（确保粘性会话不会跨分组或跨平台）
					if err == nil {
						clearSticky := shouldClearStickySession(account, requestedModel) || s.tkShouldClearStickyForSaturation(ctx, account, sessionHash, requestedModel) || tkShouldClearStickyForTrafficProfile(ctx, account)
						if clearSticky {
							_ = s.cache.DeleteSessionAccountID(ctx, derefGroupID(groupID), sessionHash)
							markStickySelectionCleared(ctx)
						}
						if !clearSticky && s.isAccountInGroup(account, groupID) && s.gatewayAccountEligible(ctx, account, platform, false, requestedModel, true) && s.isAccountSchedulableForWindowCost(ctx, account, true) && !s.isStickyAccountUpstreamRestricted(ctx, groupID, account, requestedModel) {
							if s.debugModelRoutingEnabled() {
								logger.LegacyPrintf("service.gateway", "[ModelRoutingDebug] legacy routed sticky hit: group_id=%v model=%s session=%s account=%d", derefGroupID(groupID), requestedModel, shortSessionHash(sessionHash), accountID)
							}
							return account, nil
						}
					}
				}
			}
		}

		// 2) Select an account from the routed candidates.
		forcePlatform, hasForcePlatform := ctx.Value(ctxkey.ForcePlatform).(string)
		if hasForcePlatform && forcePlatform == "" {
			hasForcePlatform = false
		}
		var err error
		accounts, _, err = s.listSchedulableAccountsForModel(ctx, groupID, platform, hasForcePlatform, requestedModel)
		if err != nil {
			return nil, fmt.Errorf("query accounts failed: %w", err)
		}
		accountsLoaded = true

		// 提前预取窗口费用+RPM 计数，确保 routing 段内的调度检查调用能命中缓存
		ctx = s.withWindowCostPrefetch(ctx, accounts)
		ctx = s.withRPMPrefetch(ctx, accounts)

		routingSet := make(map[int64]struct{}, len(routingAccountIDs))
		for _, id := range routingAccountIDs {
			if id > 0 {
				routingSet[id] = struct{}{}
			}
		}

		var selected *Account
		candidatePool := s.gatewayCandidates(ctx, accounts, platform, false, requestedModel, excludedIDs)
		saturationCounts := s.candidateSaturationState().counts(ctx, candidatePool, requestedModel)
		for _, acc := range candidatePool {
			if _, ok := routingSet[acc.ID]; !ok {
				continue
			}
			if selected == nil {
				selected = acc
				continue
			}
			if candidateEffectivePriority(acc, saturationCounts, requestedModel) < candidateEffectivePriority(selected, saturationCounts, requestedModel) {
				selected = acc
			} else if candidateEffectivePriority(acc, saturationCounts, requestedModel) == candidateEffectivePriority(selected, saturationCounts, requestedModel) {
				switch {
				case acc.LastUsedAt == nil && selected.LastUsedAt != nil:
					selected = acc
				case acc.LastUsedAt != nil && selected.LastUsedAt == nil:
					// keep selected (never used is preferred)
				case acc.LastUsedAt == nil && selected.LastUsedAt == nil:
					if preferOAuth && acc.Type != selected.Type && acc.Type == AccountTypeOAuth {
						selected = acc
					}
				default:
					if acc.LastUsedAt.Before(*selected.LastUsedAt) {
						selected = acc
					}
				}
			}
		}

		if selected != nil {
			if sessionHash != "" && s.cache != nil {
				if err := s.bindGatewayStickySessionDuringSelection(ctx, groupID, sessionHash, selected.ID); err != nil {
					logger.LegacyPrintf("service.gateway", "set session account failed: session=%s account_id=%d err=%v", sessionHash, selected.ID, err)
				}
			}
			if s.debugModelRoutingEnabled() {
				logger.LegacyPrintf("service.gateway", "[ModelRoutingDebug] legacy routed select: group_id=%v model=%s session=%s account=%d", derefGroupID(groupID), requestedModel, shortSessionHash(sessionHash), selected.ID)
			}
			return selected, nil
		}
		logger.LegacyPrintf("service.gateway", "[ModelRouting] No routed accounts available for model=%s, falling back to normal selection", requestedModel)
	}

	// 1. 查询粘性会话
	if sessionHash != "" && s.cache != nil {
		accountID, err := s.cache.GetSessionAccountID(ctx, derefGroupID(groupID), sessionHash)
		if err == nil && accountID > 0 {
			if _, excluded := excludedIDs[accountID]; !excluded {
				account, err := s.getSchedulableAccount(ctx, accountID)
				// 检查账号分组归属和平台匹配（确保粘性会话不会跨分组或跨平台）
				if err == nil {
					clearSticky := shouldClearStickySession(account, requestedModel) || s.tkShouldClearStickyForSaturation(ctx, account, sessionHash, requestedModel) || tkShouldClearStickyForTrafficProfile(ctx, account)
					if clearSticky {
						_ = s.cache.DeleteSessionAccountID(ctx, derefGroupID(groupID), sessionHash)
						markStickySelectionCleared(ctx)
					}
					if !clearSticky && s.isAccountInGroup(account, groupID) && s.gatewayAccountEligible(ctx, account, platform, false, requestedModel, true) && s.isAccountSchedulableForWindowCost(ctx, account, true) {
						return account, nil
					}
				}
			}
		}
	}

	// 2. 获取可调度账号列表（单平台）
	if !accountsLoaded {
		forcePlatform, hasForcePlatform := ctx.Value(ctxkey.ForcePlatform).(string)
		if hasForcePlatform && forcePlatform == "" {
			hasForcePlatform = false
		}
		var err error
		accounts, _, err = s.listSchedulableAccountsForModel(ctx, groupID, platform, hasForcePlatform, requestedModel)
		if err != nil {
			return nil, fmt.Errorf("query accounts failed: %w", err)
		}
	}

	// 批量预取窗口费用+RPM 计数，避免逐个账号查询（N+1）
	ctx = s.withWindowCostPrefetch(ctx, accounts)
	ctx = s.withRPMPrefetch(ctx, accounts)

	// 3. 按优先级+最久未用选择（考虑模型支持）
	var selected *Account
	candidatePool := s.gatewayCandidates(ctx, accounts, platform, false, requestedModel, excludedIDs)
	saturationCounts := s.candidateSaturationState().counts(ctx, candidatePool, requestedModel)
	for _, acc := range candidatePool {
		if selected == nil {
			selected = acc
			continue
		}
		if candidateEffectivePriority(acc, saturationCounts, requestedModel) < candidateEffectivePriority(selected, saturationCounts, requestedModel) {
			selected = acc
		} else if candidateEffectivePriority(acc, saturationCounts, requestedModel) == candidateEffectivePriority(selected, saturationCounts, requestedModel) {
			switch {
			case acc.LastUsedAt == nil && selected.LastUsedAt != nil:
				selected = acc
			case acc.LastUsedAt != nil && selected.LastUsedAt == nil:
				// keep selected (never used is preferred)
			case acc.LastUsedAt == nil && selected.LastUsedAt == nil:
				if preferOAuth && acc.Type != selected.Type && acc.Type == AccountTypeOAuth {
					selected = acc
				}
			default:
				if acc.LastUsedAt.Before(*selected.LastUsedAt) {
					selected = acc
				}
			}
		}
	}

	if selected == nil {
		forcePlatform, hasForcePlatform := ctx.Value(ctxkey.ForcePlatform).(string)
		_, useMixedForFailure, _ := schedulablePlatformsForRequest(platform, hasForcePlatform && forcePlatform != "", requestedModel)
		stats := s.logDetailedSelectionFailure(ctx, groupID, sessionHash, requestedModel, platform, accounts, excludedIDs, useMixedForFailure)
		return nil, s.tkGroupUnsupportedModelRecordErr(groupID, requestedModel, tkWrapSelectionFailure(platform, requestedModel, stats))
	}

	// 4. 建立粘性绑定
	if sessionHash != "" && s.cache != nil {
		if err := s.bindGatewayStickySessionDuringSelection(ctx, groupID, sessionHash, selected.ID); err != nil {
			logger.LegacyPrintf("service.gateway", "set session account failed: session=%s account_id=%d err=%v", sessionHash, selected.ID, err)
		}
	}

	return selected, nil
}

// selectAccountWithMixedScheduling 选择账户（支持混合调度）
// 查询原生平台账户 + 启用 mixed_scheduling 的 antigravity 账户
func (s *GatewayService) selectAccountWithMixedScheduling(ctx context.Context, groupID *int64, sessionHash string, requestedModel string, excludedIDs map[int64]struct{}, nativePlatform string) (*Account, error) {
	preferOAuth := nativePlatform == PlatformGemini
	routingAccountIDs := s.routingAccountIDsForRequest(ctx, groupID, requestedModel, nativePlatform)
	if err := s.tkGroupUnsupportedModelShortCircuit(groupID, requestedModel); err != nil {
		return nil, err
	}

	// require_privacy_set: 获取分组配置。GetByID 会聚合账号计数，旧选号路径不能用它。
	var schedGroup *Group
	if groupID != nil && s.groupRepo != nil {
		schedGroup, _ = s.groupRepo.GetByIDLite(ctx, *groupID)
	}

	ctx = s.withGroupContext(ctx, schedGroup)

	var accounts []Account
	accountsLoaded := false

	// ============ Model Routing (legacy path): apply before sticky session ============
	if len(routingAccountIDs) > 0 {
		if s.debugModelRoutingEnabled() {
			logger.LegacyPrintf("service.gateway", "[ModelRoutingDebug] legacy mixed routed begin: group_id=%v model=%s platform=%s session=%s routed_ids=%v",
				derefGroupID(groupID), requestedModel, nativePlatform, shortSessionHash(sessionHash), routingAccountIDs)
		}
		// 1) Sticky session only applies if the bound account is within the routing set.
		if sessionHash != "" && s.cache != nil {
			accountID, err := s.cache.GetSessionAccountID(ctx, derefGroupID(groupID), sessionHash)
			if err == nil && accountID > 0 && containsInt64(routingAccountIDs, accountID) {
				if _, excluded := excludedIDs[accountID]; !excluded {
					account, err := s.getSchedulableAccount(ctx, accountID)
					// 检查账号分组归属和有效性：原生平台直接匹配，antigravity 需要启用混合调度
					if err == nil {
						clearSticky := shouldClearStickySession(account, requestedModel) || s.tkShouldClearStickyForSaturation(ctx, account, sessionHash, requestedModel) || tkShouldClearStickyForTrafficProfile(ctx, account)
						if clearSticky {
							_ = s.cache.DeleteSessionAccountID(ctx, derefGroupID(groupID), sessionHash)
							markStickySelectionCleared(ctx)
						}
						if !clearSticky && s.isAccountInGroup(account, groupID) && s.gatewayAccountEligible(ctx, account, nativePlatform, true, requestedModel, true) && s.isAccountSchedulableForWindowCost(ctx, account, true) {
							if s.isAccountAllowedForPlatformModel(ctx, account, nativePlatform, true, requestedModel) {
								if s.debugModelRoutingEnabled() {
									logger.LegacyPrintf("service.gateway", "[ModelRoutingDebug] legacy mixed routed sticky hit: group_id=%v model=%s session=%s account=%d", derefGroupID(groupID), requestedModel, shortSessionHash(sessionHash), accountID)
								}
								return account, nil
							}
						}
					}
				}
			}
		}

		// 2) Select an account from the routed candidates.
		var err error
		accounts, _, err = s.listSchedulableAccountsForModel(ctx, groupID, nativePlatform, false, requestedModel)
		if err != nil {
			return nil, fmt.Errorf("query accounts failed: %w", err)
		}
		accountsLoaded = true

		// 提前预取窗口费用+RPM 计数，确保 routing 段内的调度检查调用能命中缓存
		ctx = s.withWindowCostPrefetch(ctx, accounts)
		ctx = s.withRPMPrefetch(ctx, accounts)

		routingSet := make(map[int64]struct{}, len(routingAccountIDs))
		for _, id := range routingAccountIDs {
			if id > 0 {
				routingSet[id] = struct{}{}
			}
		}

		var selected *Account
		candidatePool := s.gatewayCandidates(ctx, accounts, nativePlatform, true, requestedModel, excludedIDs)
		saturationCounts := s.candidateSaturationState().counts(ctx, candidatePool, requestedModel)
		for _, acc := range candidatePool {
			if _, ok := routingSet[acc.ID]; !ok {
				continue
			}
			if selected == nil {
				selected = acc
				continue
			}
			if candidateEffectivePriority(acc, saturationCounts, requestedModel) < candidateEffectivePriority(selected, saturationCounts, requestedModel) {
				selected = acc
			} else if candidateEffectivePriority(acc, saturationCounts, requestedModel) == candidateEffectivePriority(selected, saturationCounts, requestedModel) {
				switch {
				case acc.LastUsedAt == nil && selected.LastUsedAt != nil:
					selected = acc
				case acc.LastUsedAt != nil && selected.LastUsedAt == nil:
					// keep selected (never used is preferred)
				case acc.LastUsedAt == nil && selected.LastUsedAt == nil:
					if preferOAuth && acc.Platform == PlatformGemini && selected.Platform == PlatformGemini && acc.Type != selected.Type && acc.Type == AccountTypeOAuth {
						selected = acc
					}
				default:
					if acc.LastUsedAt.Before(*selected.LastUsedAt) {
						selected = acc
					}
				}
			}
		}

		if selected != nil {
			if sessionHash != "" && s.cache != nil {
				if err := s.bindGatewayStickySessionDuringSelection(ctx, groupID, sessionHash, selected.ID); err != nil {
					logger.LegacyPrintf("service.gateway", "set session account failed: session=%s account_id=%d err=%v", sessionHash, selected.ID, err)
				}
			}
			if s.debugModelRoutingEnabled() {
				logger.LegacyPrintf("service.gateway", "[ModelRoutingDebug] legacy mixed routed select: group_id=%v model=%s session=%s account=%d", derefGroupID(groupID), requestedModel, shortSessionHash(sessionHash), selected.ID)
			}
			return selected, nil
		}
		logger.LegacyPrintf("service.gateway", "[ModelRouting] No routed accounts available for model=%s, falling back to normal selection", requestedModel)
	}

	// 1. 查询粘性会话
	if sessionHash != "" && s.cache != nil {
		accountID, err := s.cache.GetSessionAccountID(ctx, derefGroupID(groupID), sessionHash)
		if err == nil && accountID > 0 {
			if _, excluded := excludedIDs[accountID]; !excluded {
				account, err := s.getSchedulableAccount(ctx, accountID)
				// 检查账号分组归属和有效性：原生平台直接匹配，antigravity 需要启用混合调度
				if err == nil {
					clearSticky := shouldClearStickySession(account, requestedModel) || s.tkShouldClearStickyForSaturation(ctx, account, sessionHash, requestedModel) || tkShouldClearStickyForTrafficProfile(ctx, account)
					if clearSticky {
						_ = s.cache.DeleteSessionAccountID(ctx, derefGroupID(groupID), sessionHash)
						markStickySelectionCleared(ctx)
					}
					if !clearSticky && s.isAccountInGroup(account, groupID) && s.gatewayAccountEligible(ctx, account, nativePlatform, true, requestedModel, true) && s.isAccountSchedulableForWindowCost(ctx, account, true) && !s.isStickyAccountUpstreamRestricted(ctx, groupID, account, requestedModel) {
						if s.isAccountAllowedForPlatformModel(ctx, account, nativePlatform, true, requestedModel) {
							return account, nil
						}
					}
				}
			}
		}
	}

	// 2. 获取可调度账号列表
	if !accountsLoaded {
		var err error
		accounts, _, err = s.listSchedulableAccountsForModel(ctx, groupID, nativePlatform, false, requestedModel)
		if err != nil {
			return nil, fmt.Errorf("query accounts failed: %w", err)
		}
	}

	// 批量预取窗口费用+RPM 计数，避免逐个账号查询（N+1）
	ctx = s.withWindowCostPrefetch(ctx, accounts)
	ctx = s.withRPMPrefetch(ctx, accounts)

	// 3. 按优先级+最久未用选择（考虑模型支持和混合调度）
	var selected *Account
	candidatePool := s.gatewayCandidates(ctx, accounts, nativePlatform, true, requestedModel, excludedIDs)
	saturationCounts := s.candidateSaturationState().counts(ctx, candidatePool, requestedModel)
	for _, acc := range candidatePool {
		if selected == nil {
			selected = acc
			continue
		}
		if candidateEffectivePriority(acc, saturationCounts, requestedModel) < candidateEffectivePriority(selected, saturationCounts, requestedModel) {
			selected = acc
		} else if candidateEffectivePriority(acc, saturationCounts, requestedModel) == candidateEffectivePriority(selected, saturationCounts, requestedModel) {
			switch {
			case acc.LastUsedAt == nil && selected.LastUsedAt != nil:
				selected = acc
			case acc.LastUsedAt != nil && selected.LastUsedAt == nil:
				// keep selected (never used is preferred)
			case acc.LastUsedAt == nil && selected.LastUsedAt == nil:
				if preferOAuth && acc.Platform == PlatformGemini && selected.Platform == PlatformGemini && acc.Type != selected.Type && acc.Type == AccountTypeOAuth {
					selected = acc
				}
			default:
				if acc.LastUsedAt.Before(*selected.LastUsedAt) {
					selected = acc
				}
			}
		}
	}

	if selected == nil {
		_, useMixedForFailure, _ := schedulablePlatformsForRequest(nativePlatform, false, requestedModel)
		stats := s.logDetailedSelectionFailure(ctx, groupID, sessionHash, requestedModel, nativePlatform, accounts, excludedIDs, useMixedForFailure)
		return nil, s.tkGroupUnsupportedModelRecordErr(groupID, requestedModel, tkWrapSelectionFailure(nativePlatform, requestedModel, stats))
	}

	// 4. 建立粘性绑定
	if sessionHash != "" && s.cache != nil {
		if err := s.bindGatewayStickySessionDuringSelection(ctx, groupID, sessionHash, selected.ID); err != nil {
			logger.LegacyPrintf("service.gateway", "set session account failed: session=%s account_id=%d err=%v", sessionHash, selected.ID, err)
		}
	}

	return selected, nil
}

type selectionFailureStats struct {
	Total                      int
	Eligible                   int
	Excluded                   int
	Unschedulable              int
	PlatformFiltered           int
	ModelUnsupported           int
	ModelRateLimited           int
	ChannelRestricted          int
	RuntimeBlocked             int
	ProfitThreshold            int
	ProfitInvalidRate          int
	SamplePlatformIDs          []int64
	SampleMappingIDs           []int64
	SampleRateLimitIDs         []string
	SampleRuntimeBlockedIDs    []int64
	SampleUnschedulableReasons []string
	ModelRateLimitedReasons    map[string]int
}

func (stats *selectionFailureStats) recordModelRateLimit(ctx context.Context, account *Account, model string) {
	stats.ModelRateLimited++
	remaining, _, reason := account.ModelRateLimitDiagnosisForRequest(ctx, model)
	if stats.ModelRateLimitedReasons == nil {
		stats.ModelRateLimitedReasons = make(map[string]int)
	}
	stats.ModelRateLimitedReasons[normalizeModelRateLimitDiagnosticReason(reason)]++
	stats.SampleRateLimitIDs = appendSelectionFailureRateSample(stats.SampleRateLimitIDs, account.ID, remaining.Truncate(time.Second), reason)
}

type selectionFailureDiagnosis struct {
	Category string
	Detail   string
	// Reason carries the persisted cooldown reason for model_rate_limited. It is
	// diagnostics-only and never feeds back into scheduling decisions.
	Reason string
}

func (s *GatewayService) logDetailedSelectionFailure(
	ctx context.Context,
	groupID *int64,
	sessionHash string,
	requestedModel string,
	platform string,
	accounts []Account,
	excludedIDs map[int64]struct{},
	allowMixedScheduling bool,
) selectionFailureStats {
	stats := s.collectSelectionFailureStats(ctx, accounts, requestedModel, platform, excludedIDs, allowMixedScheduling)
	reasonCounts := formatSelectionFailureReasonCounts(stats.ModelRateLimitedReasons)
	if reasonCounts == "" {
		reasonCounts = "-"
	}
	logger.LegacyPrintf(
		"service.gateway",
		"[SelectAccountDetailed] request_id=%s group_id=%v model=%s platform=%s session=%s total=%d eligible=%d excluded=%d unschedulable=%d platform_filtered=%d model_unsupported=%d model_rate_limited=%d model_rate_limited_reasons=%s profit_threshold=%d profit_invalid_account_rate=%d sample_platform_filtered=%v sample_model_unsupported=%v sample_model_rate_limited=%v",
		selectionFailureRequestID(ctx),
		derefGroupID(groupID),
		requestedModel,
		platform,
		shortSessionHash(sessionHash),
		stats.Total,
		stats.Eligible,
		stats.Excluded,
		stats.Unschedulable,
		stats.PlatformFiltered,
		stats.ModelUnsupported,
		stats.ModelRateLimited,
		reasonCounts,
		stats.ProfitThreshold,
		stats.ProfitInvalidRate,
		stats.SamplePlatformIDs,
		stats.SampleMappingIDs,
		stats.SampleRateLimitIDs,
	)
	return stats
}

// selectionFailureRequestID extracts the request-scoped ID used by the request
// logger so the selection-failure log line can be joined with the final error
// and upstream events for the same request.
func selectionFailureRequestID(ctx context.Context) string {
	if ctx == nil {
		return ""
	}
	requestID, _ := ctx.Value(ctxkey.RequestID).(string)
	return strings.TrimSpace(requestID)
}

func (s *GatewayService) collectSelectionFailureStats(
	ctx context.Context,
	accounts []Account,
	requestedModel string,
	platform string,
	excludedIDs map[int64]struct{},
	allowMixedScheduling bool,
) selectionFailureStats {
	stats := selectionFailureStats{
		Total: len(accounts),
	}

	for i := range accounts {
		acc := &accounts[i]
		diagnosis := s.diagnoseSelectionFailure(ctx, acc, requestedModel, platform, excludedIDs, allowMixedScheduling)
		switch diagnosis.Category {
		case "excluded":
			stats.Excluded++
		case "unschedulable":
			stats.Unschedulable++
		case "platform_filtered":
			stats.PlatformFiltered++
			stats.SamplePlatformIDs = appendSelectionFailureSampleID(stats.SamplePlatformIDs, acc.ID)
		case "model_unsupported":
			stats.ModelUnsupported++
			stats.SampleMappingIDs = appendSelectionFailureSampleID(stats.SampleMappingIDs, acc.ID)
		case "channel_restricted":
			stats.ChannelRestricted++
		case "model_rate_limited":
			stats.recordModelRateLimit(ctx, acc, requestedModel)
		case openAIProfitFilterReasonThreshold:
			stats.ProfitThreshold++
		case openAIProfitFilterReasonInvalidAccountRate:
			stats.ProfitInvalidRate++
		default:
			stats.Eligible++
		}
	}

	return stats
}

func (s *GatewayService) diagnoseSelectionFailure(
	ctx context.Context,
	acc *Account,
	requestedModel string,
	platform string,
	excludedIDs map[int64]struct{},
	allowMixedScheduling bool,
) selectionFailureDiagnosis {
	if acc == nil {
		return selectionFailureDiagnosis{Category: "unschedulable", Detail: "account_nil"}
	}
	if _, excluded := excludedIDs[acc.ID]; excluded {
		return selectionFailureDiagnosis{Category: "excluded"}
	}
	if !s.isAccountAllowedForPlatformModel(ctx, acc, platform, allowMixedScheduling, requestedModel) {
		return selectionFailureDiagnosis{
			Category: "platform_filtered",
			Detail:   fmt.Sprintf("account_platform=%s requested_platform=%s", acc.Platform, strings.TrimSpace(platform)),
		}
	}
	if requestedModel != "" && !s.isModelSupportedByAccountWithContext(ctx, acc, requestedModel) {
		return selectionFailureDiagnosis{
			Category: "model_unsupported",
			Detail:   fmt.Sprintf("model=%s", requestedModel),
		}
	}
	if !s.isAccountSchedulableForSelection(acc) {
		return selectionFailureDiagnosis{Category: "unschedulable", Detail: "generic_unschedulable"}
	}
	if group, ok := ctx.Value(ctxkey.Group).(*Group); ok && group != nil &&
		s.isStickyAccountUpstreamRestricted(ctx, &group.ID, acc, requestedModel) {
		return selectionFailureDiagnosis{Category: "channel_restricted", Detail: "channel pricing restriction"}
	}
	if !s.isAccountSchedulableForModelSelection(ctx, acc, requestedModel) {
		// Carry the cooldown's scope and reason, not just its duration. An
		// upstream 404 pins a cooldown (reason=antigravity_404_model_unavailable)
		// which empties the pool, and the client then sees a capacity 429 -- with
		// only "remaining=29m" here, the 404 is invisible in every log line and
		// triage has to go read accounts.extra->model_rate_limits by hand. The
		// reason is already recorded; this just stops dropping it.
		remaining, scope, reason := acc.ModelRateLimitDiagnosisForRequest(ctx, requestedModel)
		detail := fmt.Sprintf("remaining=%s", remaining.Truncate(time.Second))
		if scope != "" && scope != requestedModel {
			detail += " scope=" + scope
		}
		if reason != "" {
			detail += " reason=" + reason
		}
		return selectionFailureDiagnosis{
			Category: "model_rate_limited",
			Detail:   detail,
			Reason:   normalizeModelRateLimitDiagnosticReason(reason),
		}
	}
	if vetoed, reason := openAIProfitControlVetoReason(ctx, acc); vetoed {
		return selectionFailureDiagnosis{Category: reason}
	}
	return selectionFailureDiagnosis{Category: "eligible"}
}

func appendSelectionFailureSampleID(samples []int64, id int64) []int64 {
	const limit = 5
	if len(samples) >= limit {
		return samples
	}
	return append(samples, id)
}

// appendSelectionFailureReasonSample records "<account_id>(<reason>)" for the
// unschedulable bucket so the log line names the gate that rejected each
// candidate instead of only counting them.
// An empty reason records "unspecified" rather than dropping the sample: a
// silently dropped sample makes the sample list disagree with the bucket count,
// which is the same class of "the number is there but says nothing" defect this
// whole reason plumbing exists to remove.
func appendSelectionFailureReasonSample(samples []string, accountID int64, reason string) []string {
	const limit = 5
	if len(samples) >= limit {
		return samples
	}
	if reason = strings.TrimSpace(reason); reason == "" {
		reason = "unspecified"
	}
	return append(samples, fmt.Sprintf("%d(%s)", accountID, reason))
}

// appendSelectionFailureRateSample renders one sampled account as
// id(remaining) or id(remaining:reason). The reason is what tells triage a
// capacity 429 is really an upstream 404 pinning a cooldown; without it the
// sample only says how long the wait is, never why.
func appendSelectionFailureRateSample(samples []string, accountID int64, remaining time.Duration, reason string) []string {
	const limit = 5
	if len(samples) >= limit {
		return samples
	}
	if reason = strings.TrimSpace(reason); reason != "" {
		return append(samples, fmt.Sprintf("%d(%s:%s)", accountID, remaining, reason))
	}
	return append(samples, fmt.Sprintf("%d(%s)", accountID, remaining))
}

func summarizeSelectionFailureStats(stats selectionFailureStats) string {
	summary := fmt.Sprintf(
		"total=%d eligible=%d excluded=%d unschedulable=%d platform_filtered=%d model_unsupported=%d model_rate_limited=%d runtime_blocked=%d profit_threshold=%d profit_invalid_account_rate=%d channel_restricted=%d",
		stats.Total,
		stats.Eligible,
		stats.Excluded,
		stats.Unschedulable,
		stats.PlatformFiltered,
		stats.ModelUnsupported,
		stats.ModelRateLimited,
		stats.RuntimeBlocked,
		stats.ProfitThreshold,
		stats.ProfitInvalidRate,
		stats.ChannelRestricted,
	)
	// Keep the legacy summary prefix verbatim: handlers parse
	// model_rate_limited=<n> to classify the failure. The breakdown is appended
	// only when present and never reuses the "<name>=<n>" form of that key.
	if reasons := formatSelectionFailureReasonCounts(stats.ModelRateLimitedReasons); reasons != "" {
		summary += " model_rate_limited_reasons=" + reasons
	}
	return summary
}

// formatSelectionFailureReasonCounts renders reason counts deterministically
// (sorted by reason, comma separated) for both the error summary and logs.
func formatSelectionFailureReasonCounts(counts map[string]int) string {
	if len(counts) == 0 {
		return ""
	}
	reasons := make([]string, 0, len(counts))
	for reason := range counts {
		reasons = append(reasons, reason)
	}
	sort.Strings(reasons)
	var b strings.Builder
	for i, reason := range reasons {
		if i > 0 {
			_ = b.WriteByte(',')
		}
		_, _ = b.WriteString(reason)
		_ = b.WriteByte(':')
		_, _ = b.WriteString(strconv.Itoa(counts[reason]))
	}
	return b.String()
}

func thinkingEnabledFromCtx(ctx context.Context) *bool {
	if enabled, ok := ThinkingEnabledFromContext(ctx); ok {
		value := enabled
		return &value
	}
	return nil
}

// accountAdmitsRequestedModel is the single model-admission helper consumed by
// Plan and by ungoverned scheduler paths. Platform extras (Anthropic namespace,
// OpenAI passthrough leftover mapping, Antigravity thinking suffix) live here
// so they are not a second door beside protocolrouter.Plan.
func accountAdmitsRequestedModel(account *Account, requestedModel string, thinkingEnabled *bool) bool {
	if account == nil {
		return false
	}
	if !openAICodexSupportsRequestedModel(account, requestedModel) {
		return false
	}
	if isCloudwiseRelayAccount(account) {
		return account.IsModelSupported(requestedModel)
	}
	if account.Platform == PlatformAntigravity {
		if strings.TrimSpace(requestedModel) == "" {
			return true
		}
		mapped := mapAntigravityModel(account, requestedModel)
		if mapped == "" {
			return false
		}
		if thinkingEnabled != nil {
			finalModel := applyThinkingModelSuffix(mapped, *thinkingEnabled)
			if finalModel == mapped {
				return true
			}
			return account.IsModelSupported(finalModel)
		}
		return true
	}
	if account.IsBedrock() {
		_, ok := ResolveBedrockModelID(account, requestedModel)
		return ok
	}
	if account.Platform == PlatformAnthropic && account.Type != AccountTypeServiceAccount {
		mapped := account.GetMappedModel(requestedModel)
		if !tkIsForwardableAnthropicModelName(requestedModel) && !tkIsForwardableAnthropicModelName(mapped) {
			return false
		}
	}
	if account.Platform == PlatformOpenAI && account.IsOpenAIPassthroughEnabled() {
		mapping := account.GetModelMapping()
		if len(mapping) > 0 {
			// Scheduler/Plan keep leftover mapping as a whitelist.
			// issue #4936 only fail-opens IsModelSupported for direct callers.
			if mappingSupportsRequestedModel(mapping, requestedModel) {
				return true
			}
			normalized := normalizeRequestedModelForLookup(account.Platform, requestedModel)
			return normalized != requestedModel && mappingSupportsRequestedModel(mapping, normalized)
		}
		return tkIsForwardableOpenAIModelName(requestedModel)
	}
	if account.Platform == PlatformAnthropic && account.Type != AccountTypeAPIKey {
		if account.Type == AccountTypeServiceAccount {
			requestedModel = normalizeVertexAnthropicModelID(claude.NormalizeModelID(requestedModel))
		} else {
			requestedModel = claude.NormalizeModelID(requestedModel)
		}
	}
	return account.IsModelSupported(requestedModel)
}

// accountAdmitsRequestedModelWithContext uses Plan as the only model+protocol
// gate when this request is already under protocol routing. Ungoverned or
// no-context callers keep the same platform extras via accountAdmitsRequestedModel.
func accountAdmitsRequestedModelWithContext(ctx context.Context, account *Account, requestedModel string) bool {
	if _, routed := ProtocolRoutingRequest(ctx); routed && protocolRoutingGovernsAccount(account) {
		eligible, _ := protocolRequestEligibilityReason(ctx, account, requestedModel)
		return eligible
	}
	return accountAdmitsSchedulingModel(ctx, account, requestedModel, thinkingEnabledFromCtx(ctx))
}

// isModelSupportedByAccountWithContext uses Plan as the only model+protocol
// gate when this request is already under protocol routing. Ungoverned or
// no-context callers keep the same platform extras via accountAdmitsRequestedModel.
func (s *GatewayService) isModelSupportedByAccountWithContext(ctx context.Context, account *Account, requestedModel string) bool {
	if source, ok := CompositeRouteSourceFromContext(ctx); ok && source == CompositeRouteSourceAccount && !compositePoolUnfilteredAPIKey(ctx, account) && !compositeMixedSchedulingExpandedAccount(ctx, account) {
		if publicModel, ok := RequestedPublicModelFromContext(ctx); ok && !CompositeAccountMeetsClaimTier(ctx, account, publicModel) {
			return false
		}
	}
	return accountAdmitsRequestedModelWithContext(ctx, account, requestedModel)
}

func (s *GatewayService) isModelSupportedByAccount(account *Account, requestedModel string) bool {
	return accountAdmitsRequestedModel(account, requestedModel, nil)
}

// WithSingleAntigravityAccountGroupProbe 为请求挂载「分组是否只有一个 antigravity 可调度账号」的延迟判定。
func (s *GatewayService) WithSingleAntigravityAccountGroupProbe(ctx context.Context, groupID *int64) context.Context {
	probeGroupID := groupID
	return WithSingleAccountRetryProbe(ctx, func(probeCtx context.Context) bool {
		return s.IsSingleAntigravityAccountGroup(probeCtx, probeGroupID)
	})
}

func (s *GatewayService) listSchedulableAccountsForCompositePool(ctx context.Context, groupID *int64, platforms []string) ([]Account, error) {
	merged := make([]Account, 0, len(platforms)*4)
	seen := make(map[int64]struct{}, len(platforms)*4)
	for _, platform := range platforms {
		// 本次请求被策略 deny 的平台：整平台跳过（候选池本身不变）。
		if compositePoolPlatformDenied(ctx, platform) {
			continue
		}
		// 池桶强制单平台语义（hasForcePlatform=true）：避免 snapshot 把 anthropic
		// 候选桶展开成 mixed 桶、混入非候选平台的 antigravity 账号。
		bucket, _, err := s.listSchedulablePlatformBucket(ctx, groupID, platform, true, "")
		if err != nil {
			return nil, err
		}
		for i := range bucket {
			if _, duplicate := seen[bucket[i].ID]; duplicate {
				continue
			}
			// 与 sticky / 负载感知路径同一池成员门；legacy 选号循环不逐账号复检池成员资格，在取号时统一过滤。
			if !s.gatewayCompositePoolAllowsAccount(ctx, &bucket[i]) {
				continue
			}
			seen[bucket[i].ID] = struct{}{}
			merged = append(merged, bucket[i])
		}
	}
	return merged, nil
}

func compositeMixedSchedulingExpandedAccount(ctx context.Context, account *Account) bool {
	if account == nil || account.Platform != PlatformAntigravity || !account.IsMixedSchedulingEnabled() {
		return false
	}
	resolved, ok := ResolvedTargetPlatformFromContext(ctx)
	return ok && (resolved == PlatformAnthropic || resolved == PlatformGemini)
}
