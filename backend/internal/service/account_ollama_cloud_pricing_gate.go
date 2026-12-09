package service

import (
	"fmt"
	"slices"
	"strings"

	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
)

// OllamaCloudAllowedModelsExtraKey 是 ollama_cloud 账号在 model_mapping 为空时
// 声明可出站模型清单的 extra 键。值为字符串数组（如 ["gpt-oss:120b","qwen3.5:397b"]）。
//
// 背景：account.IsModelSupported 对空 model_mapping 一律放行所有模型名，因此
// 只扫 mapping 目标值的校验对空 mapping 账号零覆盖；ollama_cloud 的计费又是
// 白名单语义（未列价的模型名显式拒绝计费），所以保存期必须拿到一个有限的
// 可出站模型名集合来断言「全部可被 GetModelPricing 解析」，否则只能全量拒绝。
const OllamaCloudAllowedModelsExtraKey = "allowed_models"

// Save-time validation uses the same global price lookup as TokenKey settlement.
// Group and channel overrides require the billing group of a particular request.
func validateOllamaCloudAccountModelPricingGate(billing *BillingService, account *Account) error {
	if billing == nil || account == nil || !account.IsOllamaCloud() {
		return nil
	}

	models := ollamaCloudOutboundModelNames(account)
	if len(models) == 0 {
		return infraerrors.BadRequest("MODEL_PRICING_MISSING",
			fmt.Sprintf("ollama_cloud 账号 model_mapping 为空时必须在 extra.%s 提供显式的可出站模型清单，否则无法保证全部模型可计费",
				OllamaCloudAllowedModelsExtraKey))
	}

	unpriced := make([]string, 0)
	for _, model := range models {
		if _, err := billing.GetModelPricing(model); err != nil {
			unpriced = append(unpriced, model)
		}
	}
	if len(unpriced) > 0 {
		return infraerrors.BadRequest("MODEL_PRICING_MISSING",
			fmt.Sprintf("以下 ollama_cloud 模型缺少全局基础定价，无法保证计费。此校验要求每个可出站模型都有TokenKey 全局基础价，仅在渠道/分组层配置的定价不会被接受：请先在全局模型定价中补价，或调整 model_mapping/extra.%s。缺价模型: %s",
				OllamaCloudAllowedModelsExtraKey, strings.Join(unpriced, ", ")))
	}
	return nil
}

// ollamaCloudPricingGateRevalidationNeeded 报告一次账号更新是否需要重跑保存期无价门禁。
//
// 门禁只拦「可能改变可出站模型集合或影响调度准入」的更新：
//   - platform 变化（可出站模型集合的判定语义随平台切换）；
//   - 可出站模型集合的实际输入变化（prevOutboundSet 是更新前
//     ollamaCloudOutboundModelNames 的快照，覆盖 credentials.model_mapping 与
//     extra.allowed_models 两条来源）；
//   - 从不可调度改为可调度（启用）：存量 legacy 账号（无 mapping/清单）的维护性
//     编辑平时放行，但启用调度前必须补齐并通过门禁。
//
// name、notes、并发数、优先级、状态停用等维护性更新放行 —— 否则迁移过来的存量
// 账号连改备注都会被 MODEL_PRICING_MISSING 锁死。调用方必须在应用本次请求的
// 字段变更**之前**采集 prevPlatform / prevOutboundSet / prevSchedulable 快照。
func ollamaCloudPricingGateRevalidationNeeded(prevPlatform string, prevOutboundSet []string, prevSchedulable bool, next *Account) bool {
	if next == nil || !next.IsOllamaCloud() {
		return false
	}
	if prevPlatform != next.Platform {
		return true
	}
	nextSet := append([]string(nil), ollamaCloudOutboundModelNames(next)...)
	slices.Sort(prevOutboundSet)
	slices.Sort(nextSet)
	if !slices.Equal(prevOutboundSet, nextSet) {
		return true
	}
	return !prevSchedulable && ollamaCloudSchedulableBySave(next)
}

// ollamaCloudSchedulableBySave 只看保存路径能改变的两个调度准入开关
// （status 是否 active、手动 Schedulable 开关），不含时间窗等运行态。
func ollamaCloudSchedulableBySave(a *Account) bool {
	return a != nil && a.IsActive() && a.Schedulable
}

// GetOllamaCloudOutboundModels 返回 ollama_cloud 账号配置的可出站模型列表（model_mapping
// 目标或 extra.allowed_models 白名单），供管理端账号可用模型与连接测试默认选项复用。
func (a *Account) GetOllamaCloudOutboundModels() []string {
	if a == nil || !a.IsOllamaCloud() {
		return nil
	}
	return ollamaCloudOutboundModelNames(a)
}

// ollamaCloudOutboundModelNames 收集 ollama_cloud 账号的可出站模型名集合
// （去重、去空）。空 mapping 且无有效清单时返回 nil。
//
// 清单值兼容两种形态：JSON 反序列化出的 []any（元素为 string），以及程序化
// 构造的 []string。非字符串元素跳过（由清单「缺失即拒绝」的语义兜底不严的
// 情况——含非字符串元素的清单视同未提供，见下方 return nil）。
func ollamaCloudOutboundModelNames(account *Account) []string {
	seen := make(map[string]struct{})
	out := make([]string, 0)
	appendModel := func(model string) {
		trimmed := strings.TrimSpace(model)
		if trimmed == "" {
			return
		}
		if _, dup := seen[trimmed]; dup {
			return
		}
		seen[trimmed] = struct{}{}
		out = append(out, trimmed)
	}

	if mapping := account.GetModelMapping(); len(mapping) > 0 {
		for _, target := range mapping {
			appendModel(target)
		}
		return out
	}

	switch list := account.Extra[OllamaCloudAllowedModelsExtraKey].(type) {
	case []any:
		for _, item := range list {
			model, ok := item.(string)
			if !ok {
				return nil
			}
			appendModel(model)
		}
	case []string:
		for _, model := range list {
			appendModel(model)
		}
	default:
		return nil
	}
	return out
}
