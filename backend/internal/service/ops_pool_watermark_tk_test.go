package service

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestEvaluatePoolWatermark_HealthyAndSingleAccountNoiseSuppression(t *testing.T) {
	// 12-account OpenAI OAuth pool: 1 account cools down -> 11/12 remains completely silent.
	dec := EvaluatePoolWatermark(PoolWatermarkInput{
		PoolName:            "openai_oauth",
		Platform:            PlatformOpenAI,
		TotalAccounts:       12,
		HealthySchedulable:  11,
		RecoveringWithin60m: 1,
		LoadRatePct:         35,
		P95LatencyRatio:     1.04,
	}, PoolWatermarkPolicy{
		Strategy:       PoolWatermarkStrategyBalanced,
		TargetAccounts: 12,
	})
	require.Equal(t, PoolWatermarkVerdictHealthy, dec.Verdict)
	require.Equal(t, 0, dec.SuggestedAddAccounts)
	require.Contains(t, dec.SummaryCN, "水位健康")

	// Small 4-account pool even in headroom mode: isolated 1-account cooldown (3/4) must stay silent.
	small := EvaluatePoolWatermark(PoolWatermarkInput{
		Platform:            PlatformAnthropic,
		GroupID:             2,
		TotalAccounts:       4,
		HealthySchedulable:  3,
		RecoveringWithin60m: 0,
		HardUnavailable:     1,
		LoadRatePct:         40,
		P95LatencyRatio:     1.05,
	}, PoolWatermarkPolicy{
		Strategy:       PoolWatermarkStrategyHeadroom,
		TargetAccounts: 4,
	})
	require.Equal(t, PoolWatermarkVerdictHealthy, small.Verdict)
	require.Equal(t, 0, small.SuggestedAddAccounts)
}

func TestEvaluatePoolWatermark_SelfHealingWatchWhen5hWindowsResetSoonAndTrafficCalm(t *testing.T) {
	// GPT 12 -> 8 healthy, but 3 accounts are short 5h window cooldowns resetting within 60m (8+3=11 >= floor 10),
	// and load (38%) + P95 latency (1.12x) are calm -> advise waiting, do NOT urge buying accounts.
	dec := EvaluatePoolWatermark(PoolWatermarkInput{
		PoolName:            "openai_oauth",
		Platform:            PlatformOpenAI,
		TotalAccounts:       12,
		HealthySchedulable:  8,
		RecoveringWithin60m: 3,
		HardUnavailable:     1,
		LoadRatePct:         38,
		CurrentTPM:          900_000,
		P95LatencyRatio:     1.12,
	}, PoolWatermarkPolicy{
		Strategy:       PoolWatermarkStrategyBalanced,
		TargetAccounts: 12,
	})
	require.Equal(t, PoolWatermarkVerdictSelfHealingWatch, dec.Verdict)
	require.Equal(t, 0, dec.SuggestedAddAccounts)
	require.Contains(t, dec.Reasons, "recovering_within_60m")
	require.Contains(t, dec.SummaryCN, "暂无需补号")
}

func TestEvaluatePoolWatermark_RestockOnSharpDropOrNonRecoverableExhaustion(t *testing.T) {
	// GPT 12 -> 8 healthy due to 7d exhaustion (0 recovering within 60m, 4 hard unavailable) -> warn_restock (+4).
	gpt := EvaluatePoolWatermark(PoolWatermarkInput{
		PoolName:            "openai_oauth",
		Platform:            PlatformOpenAI,
		TotalAccounts:       12,
		HealthySchedulable:  8,
		RecoveringWithin60m: 0,
		HardUnavailable:     4,
		LoadRatePct:         55,
		P95LatencyRatio:     1.18,
	}, PoolWatermarkPolicy{
		Strategy:       PoolWatermarkStrategyBalanced,
		TargetAccounts: 12,
	})
	require.Equal(t, PoolWatermarkVerdictWarnRestock, gpt.Verdict)
	require.Equal(t, 4, gpt.SuggestedAddAccounts)
	require.Contains(t, gpt.SummaryCN, "建议补 ~4 号")

	// Volcengine TokenPlan 100 -> 55 healthy (45 monthly/weekly locked) -> warn_restock (+45).
	volc := EvaluatePoolWatermark(PoolWatermarkInput{
		PoolName:            "volcengine_plan",
		Platform:            PlatformNewAPI,
		ChannelType:         45,
		TotalAccounts:       100,
		HealthySchedulable:  55,
		RecoveringWithin60m: 0,
		HardUnavailable:     45,
		LoadRatePct:         62,
		P95LatencyRatio:     1.20,
	}, PoolWatermarkPolicy{
		Strategy: PoolWatermarkStrategyBalanced,
	})
	require.Equal(t, PoolWatermarkVerdictWarnRestock, volc.Verdict)
	require.Equal(t, 100, volc.EffectiveTargetAccounts)
	require.Equal(t, 61, volc.WarnFloorAccounts)
	require.Equal(t, 45, volc.SuggestedAddAccounts)
}

func TestEvaluatePoolWatermark_EscalatesToCriticalWhenCoupledWithLoadOrP95OrDeepDrop(t *testing.T) {
	// Same 55/100 drop, even with 20 recovering within 60m, MUST NOT stay self_healing_watch when
	// load is 94% and P95 latency stretched to 1.65x -> escalates to critical_restock!
	dec := EvaluatePoolWatermark(PoolWatermarkInput{
		PoolName:            "volcengine_plan",
		Platform:            PlatformNewAPI,
		ChannelType:         45,
		TotalAccounts:       100,
		HealthySchedulable:  55,
		RecoveringWithin60m: 20,
		HardUnavailable:     25,
		LoadRatePct:         94,
		P95LatencyRatio:     1.65,
	}, PoolWatermarkPolicy{
		Strategy:       PoolWatermarkStrategyBalanced,
		TargetAccounts: 100,
	})
	require.Equal(t, PoolWatermarkVerdictCriticalRestock, dec.Verdict)
	require.GreaterOrEqual(t, dec.SuggestedAddAccounts, 25)
	require.Contains(t, dec.Reasons, "high_load_coupled")
	require.Contains(t, dec.Reasons, "p95_latency_stretched")
	require.Contains(t, dec.SummaryCN, "紧急补号预警")
}

func TestEvaluatePoolWatermark_StrategyModesLeanVsBalancedVsHeadroomAndTargetTPM(t *testing.T) {
	// 58/100 with calm traffic:
	// - lean mode (warn <= 50) -> healthy!
	// - balanced mode (warn <= 60) -> warn_restock!
	baseInput := PoolWatermarkInput{
		PoolName:           "volcengine_plan",
		Platform:           PlatformNewAPI,
		ChannelType:        45,
		TotalAccounts:      100,
		HealthySchedulable: 58,
		HardUnavailable:    42,
		LoadRatePct:        40,
		P95LatencyRatio:    1.05,
	}
	leanDec := EvaluatePoolWatermark(baseInput, PoolWatermarkPolicy{
		Strategy:       PoolWatermarkStrategyLean,
		TargetAccounts: 100,
	})
	require.Equal(t, PoolWatermarkVerdictHealthy, leanDec.Verdict)

	balDec := EvaluatePoolWatermark(baseInput, PoolWatermarkPolicy{
		Strategy:       PoolWatermarkStrategyBalanced,
		TargetAccounts: 100,
	})
	require.Equal(t, PoolWatermarkVerdictWarnRestock, balDec.Verdict)
	require.Equal(t, 42, balDec.SuggestedAddAccounts)

	// Headroom mode preparing for a 20M TPM major customer stress test:
	// 82/100 accounts meets the 80% account floor, BUT estimated capacity is 20.5M TPM (< 20M * 1.25 = 25M TPM)
	// -> triggers warn_restock and computes exact TPM-based account addition (~18 accounts)!
	headroomTPM := EvaluatePoolWatermark(PoolWatermarkInput{
		PoolName:             "volcengine_plan",
		Platform:             PlatformNewAPI,
		ChannelType:          45,
		TotalAccounts:        100,
		HealthySchedulable:   82,
		RecoveringWithin60m:  10,
		HardUnavailable:      8,
		LoadRatePct:          50,
		CurrentTPM:           12_000_000,
		EstimatedCapacityTPM: 20_500_000, // 250k TPM/account; needs 25M -> short 4.5M -> 18 accounts
		P95LatencyRatio:      1.08,
	}, PoolWatermarkPolicy{
		Strategy:       PoolWatermarkStrategyHeadroom,
		TargetAccounts: 100,
		TargetTPM:      20_000_000,
	})
	require.Equal(t, PoolWatermarkVerdictWarnRestock, headroomTPM.Verdict)
	require.Contains(t, headroomTPM.Reasons, "tpm_headroom_insufficient")
	require.Equal(t, 18, headroomTPM.SuggestedAddAccounts)

	// Headroom mode when estimated capacity drops below raw TargetTPM (16M < 20M) -> critical_restock!
	headroomCrit := EvaluatePoolWatermark(PoolWatermarkInput{
		PoolName:             "volcengine_plan",
		Platform:             PlatformNewAPI,
		ChannelType:          45,
		TotalAccounts:        100,
		HealthySchedulable:   64,
		HardUnavailable:      36,
		EstimatedCapacityTPM: 16_000_000,
	}, PoolWatermarkPolicy{
		Strategy:       PoolWatermarkStrategyHeadroom,
		TargetAccounts: 100,
		TargetTPM:      20_000_000,
	})
	require.Equal(t, PoolWatermarkVerdictCriticalRestock, headroomCrit.Verdict)
	require.Contains(t, headroomCrit.Reasons, "tpm_below_target")
	require.GreaterOrEqual(t, headroomCrit.SuggestedAddAccounts, 36)
}
