package service

import (
	"fmt"
	"math"
	"strings"
)

// ops_pool_watermark_tk.go — 多维号池容量水位、备货策略与回血联动决策引擎。
//
// 设计目标：
//  1. 对齐 ops_pool_load_rate_tk.go 的调度可替代池边界 (platform, group_id, channel_type)，
//     绝不为多账号池里的孤立单账号短冷却发噪音预警。
//  2. 支持三档备货策略：
//     - lean     （成本精简档：容忍适度水位下探，仅在深跌或叠加高负载/P95拉长时催补号）
//     - balanced （常规均衡档：兼顾冗余与成本，如 GPT 12 -> <=9、火山 100 -> <=60 触发预警）
//     - headroom （压测备战档：<80% 水位地板或预估容量 < target_tpm*1.25 即提前预警）
//  3. 联动「60 分钟内回血窗口 × 实时并发负载率 × P95 耗时伸缩比 × 硬不可用(error/7d/月度锁死)」：
//     - 若水位下跌主要由 60m 内即将重置的 5h 短窗口引起，且负载与 P95 平稳 -> self_healing_watch（建议等回血，不催买号）；
//     - 若水位深跌、硬不可用占主导、或跌落同时伴随高负载/P95 拉长/TPM 冗余不足 -> warn_restock / critical_restock，
//       自动给出 suggested_add_accounts 与中文可执行摘要。

type PoolWatermarkStrategy string

const (
	PoolWatermarkStrategyLean     PoolWatermarkStrategy = "lean"
	PoolWatermarkStrategyBalanced PoolWatermarkStrategy = "balanced"
	PoolWatermarkStrategyHeadroom PoolWatermarkStrategy = "headroom"
)

type PoolWatermarkVerdict string

const (
	PoolWatermarkVerdictHealthy          PoolWatermarkVerdict = "healthy"
	PoolWatermarkVerdictSelfHealingWatch PoolWatermarkVerdict = "self_healing_watch"
	PoolWatermarkVerdictWarnRestock      PoolWatermarkVerdict = "warn_restock"
	PoolWatermarkVerdictCriticalRestock  PoolWatermarkVerdict = "critical_restock"
)

const (
	poolWatermarkCalmLoadMaxPct         = 75.0
	poolWatermarkElevatedLoadPct        = 85.0
	poolWatermarkSaturatedLoadPct       = 100.0
	poolWatermarkCalmP95MaxRatio        = 1.35
	poolWatermarkStretchedP95Ratio      = 1.50
	poolWatermarkSevereP95Ratio         = 1.80
	poolWatermarkHeadroomTPMSafetyRatio = 1.25
	poolWatermarkBalancedTPMSafetyRatio = 1.10
)

// PoolWatermarkPolicy 描述单个调度池的容量目标与备货档位配置。
type PoolWatermarkPolicy struct {
	Strategy PoolWatermarkStrategy `json:"strategy"`
	// TargetAccounts 为期望维持的健康账号基线（例如 OpenAI OAuth=12，火山压测=100）；
	// <=0 时自动取当前池已纳管账号总数 TotalAccounts。
	TargetAccounts int `json:"target_accounts"`
	// TargetTPM 为大客户压测或峰值保障目标 TPM（例如 20_000_000）；<=0 表示不启用 TPM 门槛。
	TargetTPM float64 `json:"target_tpm"`
	// PerAccountCapacityTPM 为可选的单健康账号可持续 TPM 估算值；当输入未显式提供
	// EstimatedCapacityTPM 时用于折算池总容量与补号数量。
	PerAccountCapacityTPM float64 `json:"per_account_capacity_tpm"`
	// WarnRatio / CriticalRatio 为可选自定义水位阈值比例 (0,1)；为 0 时按 Strategy 自动派生。
	WarnRatio     float64 `json:"warn_ratio"`
	CriticalRatio float64 `json:"critical_ratio"`
}

// PoolWatermarkInput 汇总单个号池的多维实时观测快照。
type PoolWatermarkInput struct {
	PoolName             string  `json:"pool_name"`
	Platform             string  `json:"platform"`
	GroupID              int64   `json:"group_id"`
	ChannelType          int     `json:"channel_type"`
	TotalAccounts        int     `json:"total_accounts"`
	HealthySchedulable   int     `json:"healthy_schedulable"`
	RecoveringWithin60m  int     `json:"recovering_within_60m"`
	HardUnavailable      int     `json:"hard_unavailable"`
	LoadRatePct          float64 `json:"load_rate_pct"`
	CurrentTPM           float64 `json:"current_tpm"`
	EstimatedCapacityTPM float64 `json:"estimated_capacity_tpm"`
	P95LatencyRatio      float64 `json:"p95_latency_ratio"`
}

// PoolWatermarkDecision 是号池水位与策略评估的结构化结论。
type PoolWatermarkDecision struct {
	Verdict                 PoolWatermarkVerdict  `json:"verdict"`
	Strategy                PoolWatermarkStrategy `json:"strategy"`
	PoolLabel               string                `json:"pool_label"`
	EffectiveTargetAccounts int                   `json:"effective_target_accounts"`
	// WarnFloorAccounts 是保持 healthy 所需的最低健康可调度账号数（HealthySchedulable < WarnFloorAccounts 即破线）。
	WarnFloorAccounts int `json:"warn_floor_accounts"`
	// CriticalFloorAccounts 是避免进入紧急补号所需的最低健康账号数（HealthySchedulable < CriticalFloorAccounts 即进 critical）。
	CriticalFloorAccounts int      `json:"critical_floor_accounts"`
	HealthyRatio          float64  `json:"healthy_ratio"`
	ProjectedHealthy60m   int      `json:"projected_healthy_60m"`
	EffectiveCapacityTPM  float64  `json:"effective_capacity_tpm"`
	RequiredCapacityTPM   float64  `json:"required_capacity_tpm"`
	SuggestedAddAccounts  int      `json:"suggested_add_accounts"`
	Reasons               []string `json:"reasons,omitempty"`
	SummaryCN             string   `json:"summary_cn"`
}

// NormalizePoolWatermarkStrategy 归一化策略名，未知或空值统一回落到 balanced。
func NormalizePoolWatermarkStrategy(raw PoolWatermarkStrategy) PoolWatermarkStrategy {
	switch PoolWatermarkStrategy(strings.ToLower(strings.TrimSpace(string(raw)))) {
	case PoolWatermarkStrategyLean:
		return PoolWatermarkStrategyLean
	case PoolWatermarkStrategyHeadroom:
		return PoolWatermarkStrategyHeadroom
	case PoolWatermarkStrategyBalanced:
		return PoolWatermarkStrategyBalanced
	default:
		return PoolWatermarkStrategyBalanced
	}
}

// EvaluatePoolWatermark 综合水位跌落、60m 回血窗口、负载率、P95 耗时伸缩比及备货档位给出结构化判定。
func EvaluatePoolWatermark(in PoolWatermarkInput, policy PoolWatermarkPolicy) PoolWatermarkDecision {
	strategy := NormalizePoolWatermarkStrategy(policy.Strategy)
	label := resolvePoolWatermarkLabel(in)

	total := max(0, in.TotalAccounts)
	healthy := max(0, in.HealthySchedulable)
	recov60 := max(0, in.RecoveringWithin60m)
	hardUnavail := max(0, in.HardUnavailable)

	effectiveTarget := policy.TargetAccounts
	if effectiveTarget <= 0 {
		effectiveTarget = total
	}
	if effectiveTarget <= 0 {
		return PoolWatermarkDecision{
			Verdict:   PoolWatermarkVerdictHealthy,
			Strategy:  strategy,
			PoolLabel: label,
			SummaryCN: fmt.Sprintf("%s 当前无纳管账号，静默跳过", label),
		}
	}

	warnFloor, critFloor := computePoolWatermarkFloors(effectiveTarget, strategy, policy.WarnRatio, policy.CriticalRatio)
	healthyRatio := float64(healthy) / float64(effectiveTarget)
	projected60m := healthy + recov60

	effectiveCapTPM := in.EstimatedCapacityTPM
	if effectiveCapTPM <= 0 && policy.PerAccountCapacityTPM > 0 {
		effectiveCapTPM = float64(healthy) * policy.PerAccountCapacityTPM
	}
	requiredCapTPM := computeRequiredCapacityTPM(policy.TargetTPM, strategy)

	decision := PoolWatermarkDecision{
		Verdict:                 PoolWatermarkVerdictHealthy,
		Strategy:                strategy,
		PoolLabel:               label,
		EffectiveTargetAccounts: effectiveTarget,
		WarnFloorAccounts:       warnFloor,
		CriticalFloorAccounts:   critFloor,
		HealthyRatio:            healthyRatio,
		ProjectedHealthy60m:     projected60m,
		EffectiveCapacityTPM:    effectiveCapTPM,
		RequiredCapacityTPM:     requiredCapTPM,
	}

	tpmWarn := requiredCapTPM > 0 && effectiveCapTPM > 0 && effectiveCapTPM < requiredCapTPM
	tpmCrit := policy.TargetTPM > 0 && effectiveCapTPM > 0 && effectiveCapTPM < policy.TargetTPM

	// 多账号池孤立单账号短冷却/异常降噪：只要至少有 1 个健康账号、缺口 <= 1、且未跌破 TPM 保障线、
	// 也未发生极端排队过载，绝不发单账号噪音告警。
	if effectiveTarget >= poolLoadMinAccounts &&
		healthy >= 1 &&
		effectiveTarget-healthy <= 1 &&
		!tpmWarn &&
		in.LoadRatePct < poolWatermarkSaturatedLoadPct {
		decision.SummaryCN = formatPoolWatermarkSummaryCN(in, policy, decision)
		return decision
	}

	highLoad := in.LoadRatePct >= poolWatermarkElevatedLoadPct
	saturatedLoad := in.LoadRatePct >= poolWatermarkSaturatedLoadPct
	p95Stretched := in.P95LatencyRatio >= poolWatermarkStretchedP95Ratio
	p95Severe := in.P95LatencyRatio >= poolWatermarkSevereP95Ratio
	calmTraffic := in.LoadRatePct < poolWatermarkCalmLoadMaxPct &&
		(in.P95LatencyRatio <= 0 || in.P95LatencyRatio < poolWatermarkCalmP95MaxRatio) &&
		(effectiveCapTPM <= 0 || in.CurrentTPM <= 0 || in.CurrentTPM/effectiveCapTPM < 0.75)

	belowWarnFloor := healthy < warnFloor
	belowCritFloor := healthy < critFloor || healthy == 0
	// 中度水位下滑（如 10/12 或 72/100）虽然尚未跌破静态地板，但若已伴随高并发负载或 P95 明显拉长，
	// 说明剩余席位已吃紧，需提前联动预警。
	moderateDipUnderStress := healthy < effectiveTarget &&
		effectiveTarget-healthy >= 2 &&
		healthyRatio < 0.85 &&
		(highLoad || p95Stretched)

	if !belowWarnFloor && !belowCritFloor && !tpmWarn && !moderateDipUnderStress {
		decision.SummaryCN = formatPoolWatermarkSummaryCN(in, policy, decision)
		return decision
	}

	var reasons []string
	if belowCritFloor {
		reasons = append(reasons, "watermark_below_critical_floor")
	} else if belowWarnFloor {
		reasons = append(reasons, "watermark_below_warn_floor")
	} else if moderateDipUnderStress {
		reasons = append(reasons, "watermark_dip_coupled_with_stress")
	}
	if tpmCrit {
		reasons = append(reasons, "tpm_below_target")
	} else if tpmWarn {
		reasons = append(reasons, "tpm_headroom_insufficient")
	}
	if highLoad {
		reasons = append(reasons, "high_load_coupled")
	}
	if p95Stretched {
		reasons = append(reasons, "p95_latency_stretched")
	}
	if hardUnavail > 0 && effectiveTarget-hardUnavail < warnFloor {
		reasons = append(reasons, "hard_unavailable_exhaustion")
	}

	// 自愈观察判定：非 headroom 备战模式下，若尚未跌入 critical 地板、无 TPM 缺口、
	// 60 分钟内回血后即可恢复至健康地板之上，且实时并发负载与 P95 耗时均平稳 -> 等窗口重置，不催买号。
	if strategy != PoolWatermarkStrategyHeadroom &&
		!belowCritFloor &&
		!tpmWarn &&
		recov60 > 0 &&
		projected60m >= warnFloor &&
		calmTraffic {
		decision.Verdict = PoolWatermarkVerdictSelfHealingWatch
		decision.Reasons = append(reasons, "recovering_within_60m")
		decision.SuggestedAddAccounts = 0
		decision.SummaryCN = formatPoolWatermarkSummaryCN(in, policy, decision)
		return decision
	}

	// 区分 warn_restock 与 critical_restock：
	//   - 直接跌破 critical 地板 / 0 可用 / TPM 低于硬目标；
	//   - 或已跌破 warn 地板且同时叠加高负载、P95 严重拉长、或硬不可用（7d/月度耗尽/error）占比已压穿 critical 线。
	hardCeiling := effectiveTarget - hardUnavail
	isCritical := belowCritFloor ||
		tpmCrit ||
		(belowWarnFloor && (saturatedLoad || p95Severe || (highLoad && p95Stretched) || hardCeiling < critFloor)) ||
		(moderateDipUnderStress && saturatedLoad && p95Severe)

	if isCritical {
		decision.Verdict = PoolWatermarkVerdictCriticalRestock
	} else {
		decision.Verdict = PoolWatermarkVerdictWarnRestock
	}
	decision.Reasons = reasons
	decision.SuggestedAddAccounts = recommendAddAccounts(in, policy, decision)
	decision.SummaryCN = formatPoolWatermarkSummaryCN(in, policy, decision)
	return decision
}

func resolvePoolWatermarkLabel(in PoolWatermarkInput) string {
	if name := strings.TrimSpace(in.PoolName); name != "" {
		return name
	}
	return poolLabel(PoolLoad{
		Platform:    in.Platform,
		GroupID:     in.GroupID,
		ChannelType: in.ChannelType,
	})
}

// computePoolWatermarkFloors 计算给定目标规模与策略下的健康地板（HealthySchedulable < floor 即触发）。
//
// 默认语义：
//   - headroom : <80% 触发 warn（如 100->79, 12->9），<60% 触发 critical（100->59, 12->7）
//   - balanced : 大池(>20) <=60% 触发 warn（如 100->60, warnFloor=61），<=40% 触发 critical（warn 61 / crit 41）；
//     中小池(<=20) <=75% 触发 warn（如 12->9, warnFloor=10），<=50% 触发 critical（12->6, critFloor=7）
//   - lean     : 大池 <=50% 触发 warn（100->50, warnFloor=51），<=35% 触发 critical；
//     中小池 <=58% 触发 warn（12->7, warnFloor=8），<=35% 触发 critical
func computePoolWatermarkFloors(target int, strategy PoolWatermarkStrategy, customWarnRatio, customCritRatio float64) (warnFloor, critFloor int) {
	if target <= 1 {
		return 1, 1
	}

	if customWarnRatio > 0 && customWarnRatio < 1 {
		if strategy == PoolWatermarkStrategyHeadroom {
			warnFloor = int(math.Ceil(float64(target) * customWarnRatio))
		} else {
			warnFloor = int(math.Floor(float64(target)*customWarnRatio)) + 1
		}
	} else {
		switch strategy {
		case PoolWatermarkStrategyHeadroom:
			warnFloor = int(math.Ceil(float64(target) * 0.80))
		case PoolWatermarkStrategyLean:
			if target <= 20 {
				warnFloor = int(math.Floor(float64(target)*0.58)) + 1 // 12 -> 7+1 = 8 (<=7 warns)
			} else {
				warnFloor = int(math.Floor(float64(target)*0.50)) + 1 // 100 -> 50+1 = 51 (<=50 warns)
			}
		default: // balanced
			if target <= 20 {
				warnFloor = int(math.Floor(float64(target)*0.75)) + 1 // 12 -> 9+1 = 10 (<=9 warns)
			} else {
				warnFloor = int(math.Floor(float64(target)*0.60)) + 1 // 100 -> 60+1 = 61 (<=60 warns)
			}
		}
	}

	if customCritRatio > 0 && customCritRatio < 1 {
		if strategy == PoolWatermarkStrategyHeadroom {
			critFloor = int(math.Ceil(float64(target) * customCritRatio))
		} else {
			critFloor = int(math.Floor(float64(target)*customCritRatio)) + 1
		}
	} else {
		switch strategy {
		case PoolWatermarkStrategyHeadroom:
			critFloor = int(math.Ceil(float64(target) * 0.60))
		case PoolWatermarkStrategyLean:
			critFloor = int(math.Floor(float64(target)*0.35)) + 1
		default: // balanced
			if target <= 20 {
				critFloor = int(math.Floor(float64(target)*0.50)) + 1 // 12 -> 6+1 = 7 (<=6 crit)
			} else {
				critFloor = int(math.Floor(float64(target)*0.40)) + 1 // 100 -> 40+1 = 41 (<=40 crit)
			}
		}
	}

	warnFloor = clampPoolWatermarkInt(warnFloor, 1, target)
	critFloor = clampPoolWatermarkInt(critFloor, 1, warnFloor)
	return warnFloor, critFloor
}

func computeRequiredCapacityTPM(targetTPM float64, strategy PoolWatermarkStrategy) float64 {
	if targetTPM <= 0 {
		return 0
	}
	switch strategy {
	case PoolWatermarkStrategyHeadroom:
		return targetTPM * poolWatermarkHeadroomTPMSafetyRatio
	case PoolWatermarkStrategyBalanced:
		return targetTPM * poolWatermarkBalancedTPMSafetyRatio
	default:
		return targetTPM
	}
}

func recommendAddAccounts(in PoolWatermarkInput, policy PoolWatermarkPolicy, d PoolWatermarkDecision) int {
	healthy := max(0, in.HealthySchedulable)
	recov60 := max(0, in.RecoveringWithin60m)
	sustainable := healthy + recov60

	needByAccounts := 0
	switch d.Strategy {
	case PoolWatermarkStrategyHeadroom:
		// 备战档要求当下立即可调度席位补齐至目标基线。
		needByAccounts = max(0, d.EffectiveTargetAccounts-healthy)
	case PoolWatermarkStrategyLean:
		// 精简档仅补齐「回血后仍低于健康地板」的硬缺口，以及当下脱离 critical 地板的最小缺口。
		needByAccounts = max(d.WarnFloorAccounts-sustainable, d.CriticalFloorAccounts-healthy)
	default: // balanced
		// 均衡档把「不可在 60m 内自愈的硬缺口」补回目标水位，同时保证当下立即恢复到健康地板之上。
		needByAccounts = max(d.EffectiveTargetAccounts-sustainable, d.WarnFloorAccounts-healthy)
	}

	// 若实时并发负载已超 85%，按把负载压回 70% 安全区折算所需额外账号数。
	if healthy > 0 && in.LoadRatePct >= poolWatermarkElevatedLoadPct {
		needByLoad := int(math.Ceil(float64(healthy)*(in.LoadRatePct/70.0))) - healthy
		needByAccounts = max(needByAccounts, needByLoad)
	}

	needByTPM := 0
	if d.RequiredCapacityTPM > 0 && d.EffectiveCapacityTPM > 0 && d.EffectiveCapacityTPM < d.RequiredCapacityTPM {
		perAccTPM := policy.PerAccountCapacityTPM
		if perAccTPM <= 0 && healthy > 0 {
			perAccTPM = d.EffectiveCapacityTPM / float64(healthy)
		}
		if perAccTPM > 0 {
			needByTPM = int(math.Ceil((d.RequiredCapacityTPM - d.EffectiveCapacityTPM) / perAccTPM))
		}
	}

	return max(1, max(needByAccounts, needByTPM))
}

func formatPoolWatermarkSummaryCN(in PoolWatermarkInput, policy PoolWatermarkPolicy, d PoolWatermarkDecision) string {
	healthy := max(0, in.HealthySchedulable)
	recov60 := max(0, in.RecoveringWithin60m)
	hard := max(0, in.HardUnavailable)

	p95Text := "平稳"
	if in.P95LatencyRatio > 0 {
		p95Text = fmt.Sprintf("%.2fx", in.P95LatencyRatio)
	}
	tpmPart := ""
	if in.CurrentTPM > 0 || d.EffectiveCapacityTPM > 0 {
		tpmPart = fmt.Sprintf(" | TPM %.1fM", in.CurrentTPM/1_000_000.0)
		if d.EffectiveCapacityTPM > 0 {
			tpmPart += fmt.Sprintf("/估容%.1fM", d.EffectiveCapacityTPM/1_000_000.0)
		}
		if policy.TargetTPM > 0 {
			tpmPart += fmt.Sprintf("(目标%.1fM)", policy.TargetTPM/1_000_000.0)
		}
	}

	metrics := fmt.Sprintf("可用 %d/%d (1h内回血 %d, 硬不可用 %d) | 负载 %.0f%% | P95 %s%s | 策略 %s",
		healthy, d.EffectiveTargetAccounts, recov60, hard, in.LoadRatePct, p95Text, tpmPart, d.Strategy)

	switch d.Verdict {
	case PoolWatermarkVerdictHealthy:
		return fmt.Sprintf("[%s] 水位健康：%s", d.PoolLabel, metrics)
	case PoolWatermarkVerdictSelfHealingWatch:
		return fmt.Sprintf("[%s] 短窗冷却自愈观察：%s -> 预计1h内回升至 %d/%d 且负载/耗时平稳，建议等待窗口重置，暂无需补号",
			d.PoolLabel, metrics, d.ProjectedHealthy60m, d.EffectiveTargetAccounts)
	case PoolWatermarkVerdictCriticalRestock:
		return fmt.Sprintf("[%s] 紧急补号预警：%s -> 容量或硬不可用缺口严重，建议立即补 ~%d 号",
			d.PoolLabel, metrics, d.SuggestedAddAccounts)
	default:
		return fmt.Sprintf("[%s] 容量补号提醒：%s -> 低于策略安全水位，建议补 ~%d 号",
			d.PoolLabel, metrics, d.SuggestedAddAccounts)
	}
}

func clampPoolWatermarkInt(v, lo, hi int) int {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}
