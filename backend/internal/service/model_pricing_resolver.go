package service

import (
	"context"
	"log/slog"
	"maps"
	"strings"
)

// PricingSource 定价来源标识
const (
	PricingSourceGroup    = "group"
	PricingSourceChannel  = "channel"
	PricingSourceLiteLLM  = "litellm"
	PricingSourceFallback = "fallback"
)

// ResolvedPricing 统一定价解析结果
type ResolvedPricing struct {
	// Mode 计费模式
	Mode BillingMode

	// Token 模式：基础定价（来自 LiteLLM 或 fallback）
	BasePricing *ModelPricing

	// Token 模式：区间定价列表（如有，覆盖 BasePricing 中的对应字段）
	Intervals []PricingInterval

	// 按次/图片模式：分层定价
	RequestTiers []PricingInterval

	// 按次/图片模式：默认价格（未命中层级时使用）
	DefaultPerRequestPrice float64

	// 来源标识
	Source string // PricingSourceGroup / Channel / LiteLLM / Fallback

	// 是否支持缓存细分
	SupportsCacheBreakdown bool

	// 渠道定价原始配置（用于区间模式下获取 ImageOutputPrice）
	channelPricing *ChannelModelPricing

	longContextPricingEnabled bool
}

// ModelPricingResolver 统一模型定价解析器。
// 解析链：Group → Channel → LiteLLM → Fallback。
type ModelPricingResolver struct {
	channelService *ChannelService
	billingService *BillingService
}

// NewModelPricingResolver 创建定价解析器实例
func NewModelPricingResolver(channelService *ChannelService, billingService *BillingService) *ModelPricingResolver {
	return &ModelPricingResolver{
		channelService: channelService,
		billingService: billingService,
	}
}

func normalizeChannelPricingModelName(model string) string {
	normalized := strings.ToLower(strings.TrimSpace(model))
	if strings.HasPrefix(normalized, "claude-") {
		return strings.ReplaceAll(normalized, ".", "-")
	}
	return normalized
}

// PricingInput 定价解析输入
type PricingInput struct {
	Model   string
	GroupID *int64 // nil 表示不检查渠道
	Group   *Group
}

// Resolve 按分组、渠道、官方及兜底顺序解析适用定价。
func (r *ModelPricingResolver) Resolve(ctx context.Context, input PricingInput) *ResolvedPricing {
	longContextPricingEnabled := input.Group == nil || input.Group.LongContextPricingEnabled
	if resolved := r.resolveGroupPricing(input); resolved != nil {
		return resolved
	}

	var chPricing *ChannelModelPricing
	if input.GroupID != nil && r.channelService != nil {
		chPricing = r.lookupChannelPricingNormalized(ctx, *input.GroupID, input.Model)
		if chPricing != nil {
			mode := chPricing.BillingMode
			if mode == "" {
				mode = BillingModeToken
			}
			if mode == BillingModePerRequest || mode == BillingModeImage || mode == BillingModeVideo {
				resolved := &ResolvedPricing{
					Mode:           mode,
					Source:         PricingSourceChannel,
					channelPricing: chPricing,
				}
				resolved.longContextPricingEnabled = longContextPricingEnabled
				r.applyRequestTierOverrides(chPricing, resolved)
				return resolved
			}
		}
	}

	// 1. 获取基础定价
	basePricing, source := r.resolveBasePricing(input.Model)

	// TK: image-only overlay rows (imagen-*, TokenPricingAbsent) fail-closed in
	// GetModelPricing but must still bill when settlement hits the token path
	// (ImageCount not propagated). Resolve them as per-image/per-request here.
	if basePricing == nil {
		if media := r.tkResolveOverlayMediaPerRequest(input.Model); media != nil {
			if chPricing != nil {
				media.Source = PricingSourceChannel
				media.channelPricing = chPricing
				if chPricing.BillingMode == BillingModePerRequest || chPricing.BillingMode == BillingModeImage {
					r.applyRequestTierOverrides(chPricing, media)
				}
			}
			return media
		}
	}

	resolved := &ResolvedPricing{
		Mode:                   BillingModeToken,
		BasePricing:            basePricing,
		Source:                 source,
		SupportsCacheBreakdown: basePricing != nil && basePricing.SupportsCacheBreakdown,
	}
	resolved.longContextPricingEnabled = longContextPricingEnabled

	// 2. 如果有 GroupID，尝试渠道覆盖
	if chPricing != nil {
		resolved.Source = PricingSourceChannel
		resolved.channelPricing = chPricing
		r.applyTokenOverrides(chPricing, resolved)
		if !longContextPricingEnabled {
			r.applyFirstTokenTier(resolved)
		}
	} else if input.GroupID != nil && r.channelService != nil {
		r.applyChannelOverrides(ctx, *input.GroupID, input.Model, resolved)
		if resolved.Source == PricingSourceChannel && !longContextPricingEnabled {
			r.applyFirstTokenTier(resolved)
		}
	}

	// TK: fill interval (tiered) pricing from the curated overlay when channel
	// pricing did not supply intervals (channel still wins). See
	// model_pricing_resolver_tk_overlay_intervals.go.
	tkApplyOverlayIntervals(resolved)

	return resolved
}

func (r *ModelPricingResolver) resolveConfiguredPricing(config *ChannelModelPricing, model, source string) *ResolvedPricing {
	mode := config.BillingMode
	if mode == "" {
		mode = BillingModeToken
	}
	resolved := &ResolvedPricing{Mode: mode, Source: source, channelPricing: config}
	if mode == BillingModePerRequest || mode == BillingModeImage || mode == BillingModeVideo {
		r.applyRequestTierOverrides(config, resolved)
		return resolved
	}
	resolved.BasePricing, _ = r.resolveBasePricing(model)
	resolved.SupportsCacheBreakdown = resolved.BasePricing != nil && resolved.BasePricing.SupportsCacheBreakdown
	r.applyTokenOverrides(config, resolved)
	return resolved
}

// resolveGroupPricing is shared by settlement and media admission. It applies
// exactly the same group-card policy, including token interval suppression.
func (r *ModelPricingResolver) resolveGroupPricing(input PricingInput) *ResolvedPricing {
	pricing := matchGroupModelPricing(input.Group, input.Model)
	if pricing == nil {
		return nil
	}
	if pricing.BillingMode == "" || pricing.BillingMode == BillingModeToken {
		pricing.Intervals = nil
	}
	resolved := r.resolveConfiguredPricing(pricing, input.Model, PricingSourceGroup)
	resolved.longContextPricingEnabled = input.Group == nil || input.Group.LongContextPricingEnabled
	return resolved
}

// lookupConfiguredModelPricing preserves literal exact/wildcard priority before
// trying the canonical Codex billing name. Group cards, channel resolution and
// candidate tariff comparisons must all use this lookup order.
func lookupConfiguredModelPricing(model string, lookup func(string) *ChannelModelPricing) *ChannelModelPricing {
	if pricing := lookup(model); pricing != nil {
		return pricing
	}
	normalized := normalizeKnownOpenAICodexModel(model)
	if normalized != "" && !strings.EqualFold(normalized, strings.TrimSpace(model)) {
		if pricing := lookup(normalized); pricing != nil {
			return pricing
		}
	}
	if base, tagged := normalizePricingModelNameForLookup(model); tagged {
		return lookup(base)
	}
	return nil
}

// normalizePricingModelNameForLookup 返回模型名的第二级查价备选：剥掉最后一个
// ":tag" 后缀（如 "deepseek-v4-flash:0731" → "deepseek-v4-flash"）。ok=false 表示
// 没有可用备选（不含 ":"、":" 在首/末位或剥后为空）。
//
// 只作字面名 miss 后的第二级 fallback，调用方必须先完成字面查找；严禁把本函数
// 接入 normalizeChannelPricingModelName 之类的 cache key 归一化——bedrock 的
// canonical key（如 us.anthropic.claude-sonnet-4-5-20250929-v1:0）本身含 ":0"，
// 字面名与剥 tag 名塌缩成同一 cache key 会静默互覆渠道定价。
func normalizePricingModelNameForLookup(model string) (string, bool) {
	trimmed := strings.TrimSpace(model)
	idx := strings.LastIndex(trimmed, ":")
	if idx <= 0 || idx == len(trimmed)-1 {
		return "", false
	}
	return trimmed[:idx], true
}

func matchGroupModelPricing(group *Group, model string) *ChannelModelPricing {
	if group == nil || len(group.ModelPricing) == 0 {
		return nil
	}
	return lookupConfiguredModelPricing(model, func(name string) *ChannelModelPricing {
		return matchGroupModelPricingLiteral(group, name)
	})
}

func matchGroupModelPricingLiteral(group *Group, model string) *ChannelModelPricing {
	if group == nil {
		return nil
	}
	if cp := matchGroupModelPricingOnce(group, model); cp != nil {
		return cp
	}
	// 字面名（含 ":tag"）未命中时按剥 tag 名再跑一轮。通配 "prefix*" 本就能
	// 前缀命中带 tag 名，仅 exact 需要补；字面优先，配置名本身带 tag（如
	// bedrock 的 "-v1:0"）时字面即命中，不会走到这里。
	if stripped, ok := normalizePricingModelNameForLookup(model); ok {
		return matchGroupModelPricingOnce(group, stripped)
	}
	return nil
}

func matchGroupModelPricingOnce(group *Group, model string) *ChannelModelPricing {
	model = normalizeChannelPricingModelName(model)
	var wildcard *ChannelModelPricing
	for i := range group.ModelPricing {
		entry := &group.ModelPricing[i]
		for _, pattern := range entry.Models {
			normalized := normalizeChannelPricingModelName(pattern)
			if normalized == model {
				cp := entry.Clone()
				return &cp
			}
			if strings.HasSuffix(normalized, "*") && strings.HasPrefix(model, strings.TrimSuffix(normalized, "*")) && wildcard == nil {
				cp := entry.Clone()
				wildcard = &cp
			}
		}
	}
	return wildcard
}

func (r *ModelPricingResolver) applyFirstTokenTier(resolved *ResolvedPricing) {
	if resolved == nil || len(resolved.Intervals) == 0 {
		return
	}
	if first := FindMatchingInterval(resolved.Intervals, 1); first != nil {
		resolved.BasePricing = tkOverlayIntervalOntoBasePricing(resolved.BasePricing, first, resolved.SupportsCacheBreakdown)
	}
	resolved.Intervals = nil
}

// resolveBasePricing 从 LiteLLM 或 Fallback 获取基础定价
func (r *ModelPricingResolver) resolveBasePricing(model string) (*ModelPricing, string) {
	pricing, err := r.billingService.GetModelPricing(model)
	if err != nil {
		slog.Debug("failed to get model pricing from LiteLLM, using fallback",
			"model", model, "error", err)
		return nil, PricingSourceFallback
	}
	return pricing, PricingSourceLiteLLM
}

// lookupChannelPricingNormalized 查找渠道定价：先用字面模型名做精确/通配匹配，
// 未命中时用与官方兜底价一致的归一化模型名再查一次。
//
// 官方兜底价对 OpenAI/Codex 族会把 gpt-5.6-luna-high 这类变体名归一化到基名
// （billing_service.go 的 normalizeKnownOpenAICodexModel 分支），而渠道定价此前
// 只认字面名。两者不对称导致：管理员只配基名、请求模型带 effort 后缀时，渠道定价
// 未命中而官方兜底命中，计费候选循环首个成功即返回，渠道定价永远轮不到（issue #5256）。
//
// 字面名优先，保证管理员对具体变体的显式配价不被基名覆盖；非 OpenAI 模型
// normalizeKnownOpenAICodexModel 返回空串，此处天然 no-op。
//
// 重试顺序钉死为：字面 → Codex 归一 → 剥 ":tag"。Codex 归一是官方兜底价已
// 承认的变体名形状，优先级高于剥 tag；剥 tag 只作最后一级（ollama 的
// /v1/models 返回名可带 tag，如 deepseek-v4-flash:0731）。字面命中时绝不剥：
// bedrock canonical key（us.anthropic.…-v1:0）本身含 ":0"，字面第一步即返回。
func (r *ModelPricingResolver) lookupChannelPricingNormalized(ctx context.Context, groupID int64, model string) *ChannelModelPricing {
	if r.channelService == nil {
		return nil
	}
	return lookupConfiguredModelPricing(model, func(name string) *ChannelModelPricing {
		return r.channelService.GetChannelModelPricing(ctx, groupID, name)
	})
}

// applyChannelOverrides 应用渠道定价覆盖
func (r *ModelPricingResolver) applyChannelOverrides(ctx context.Context, groupID int64, model string, resolved *ResolvedPricing) {
	chPricing := r.lookupChannelPricingNormalized(ctx, groupID, model)
	if chPricing == nil {
		return
	}

	resolved.Source = PricingSourceChannel
	resolved.channelPricing = chPricing
	resolved.Mode = chPricing.BillingMode
	if resolved.Mode == "" {
		resolved.Mode = BillingModeToken
	}

	switch resolved.Mode {
	case BillingModeToken:
		r.applyTokenOverrides(chPricing, resolved)
	case BillingModePerRequest, BillingModeImage, BillingModeVideo:
		r.applyRequestTierOverrides(chPricing, resolved)
	}
}

func channelModelPricingHasTopLevelTokenRate(chPricing *ChannelModelPricing) bool {
	if chPricing == nil {
		return false
	}
	return chPricing.InputPrice != nil ||
		chPricing.OutputPrice != nil ||
		chPricing.CacheWritePrice != nil ||
		chPricing.CacheWrite1hPrice != nil ||
		chPricing.CacheWrite12hPrice != nil ||
		chPricing.CacheReadPrice != nil ||
		chPricing.ImageInputPrice != nil ||
		chPricing.ImageOutputPrice != nil
}

func intervalHasConcreteTokenRate(iv *PricingInterval) bool {
	if iv == nil {
		return false
	}
	return iv.InputPrice != nil ||
		iv.OutputPrice != nil ||
		iv.CacheWritePrice != nil ||
		iv.CacheWrite1hPrice != nil ||
		iv.CacheWrite12hPrice != nil ||
		iv.CacheReadPrice != nil
}

// applyTokenOverrides 应用 token 模式的渠道覆盖。
//
// TK policy (upstream #2107): operator-configured flat fields always also
// land on BasePricing as the "out-of-range fallback" — see TK companion
// tkApplyChannelFlatOverridesAsFallback in
// model_pricing_resolver_tk_channel_flat_fallback.go.
func (r *ModelPricingResolver) applyTokenOverrides(chPricing *ChannelModelPricing, resolved *ResolvedPricing) {
	if chPricing.CacheWrite1hPrice != nil {
		resolved.SupportsCacheBreakdown = true
	}
	for i := range chPricing.Intervals {
		if chPricing.Intervals[i].CacheWrite1hPrice != nil {
			resolved.SupportsCacheBreakdown = true
			break
		}
	}
	resolved.Intervals = filterValidIntervals(chPricing.Intervals)

	if resolved.BasePricing == nil {
		// 基础目录无价且渠道/分组卡片未显式填写任何顶层单价（例如仅配置 "*" 峰谷或推理倍率）时，
		// 保持 BasePricing 为 nil，避免把未定价模型伪装成 $0 已定价条目绕过预检与缺价告警。
		if !channelModelPricingHasTopLevelTokenRate(chPricing) {
			return
		}
		resolved.BasePricing = &ModelPricing{}
	} else {
		cloned := *resolved.BasePricing
		resolved.BasePricing = &cloned
	}
	resolved.channelPricing = chPricing
	resolved.Intervals = filterValidIntervals(chPricing.Intervals)
	tkApplyChannelFlatOverridesAsFallback(chPricing, resolved)
	applyChannelTokenPriceOverrides(resolved.BasePricing, chPricing)
	if resolved.SupportsCacheBreakdown {
		resolved.BasePricing.SupportsCacheBreakdown = true
	}
	resolved.BasePricing.FastMultiplier = chPricing.FastMultiplier
	resolved.BasePricing.FlexMultiplier = chPricing.FlexMultiplier
	resolved.BasePricing.UltrafastMultiplierOverride = chPricing.UltrafastMultiplier
	resolved.BasePricing.ReasoningEffortMultipliers = maps.Clone(chPricing.ReasoningEffortMultipliers)
	applyChannelImagePriceOverrides(chPricing, resolved.BasePricing)
}

// applyChannelImagePriceOverrides 应用渠道图片输入/输出价，规则与其他 token 字段一致：
//   - 渠道填写了（含 0）：覆盖目录价。图片输出价同时标记 ImageOutputPriceExplicit，
//     显式 0 表示图片输出免费，computeTokenBreakdown 不再回退文本输出价。
//   - 渠道留空（nil）：沿用目录价（LiteLLM 价格表或内置兜底价）。目录也没有图片价时，
//     computeTokenBreakdown 分别回退文本输入/输出价。
//
// 此前留空会被归零，图片输出还被标成显式 0：只建了空价卡的图片模型，图片输出
// 一律按 0 计费，图片输入按文本价计费。
func applyChannelImagePriceOverrides(chPricing *ChannelModelPricing, pricing *ModelPricing) {
	if chPricing == nil || pricing == nil {
		return
	}
	if chPricing.ImageOutputPrice != nil {
		pricing.ImageOutputPricePerToken = *chPricing.ImageOutputPrice
		pricing.ImageOutputPriceExplicit = true
	}
	if chPricing.ImageInputPrice != nil {
		pricing.ImageInputPricePerToken = *chPricing.ImageInputPrice
	}
}

// applyRequestTierOverrides 应用按次/图片模式的渠道覆盖
func (r *ModelPricingResolver) applyRequestTierOverrides(chPricing *ChannelModelPricing, resolved *ResolvedPricing) {
	resolved.RequestTiers = filterValidIntervals(chPricing.Intervals)
	if chPricing.PerRequestPrice != nil {
		resolved.DefaultPerRequestPrice = *chPricing.PerRequestPrice
	}
}

// filterValidIntervals 过滤掉所有价格字段都为空的无效 interval。
// 前端可能创建了只有 min/max 但无价格的空 interval。
func filterValidIntervals(intervals []PricingInterval) []PricingInterval {
	var valid []PricingInterval
	for _, iv := range intervals {
		if iv.InputPrice != nil || iv.OutputPrice != nil ||
			iv.CacheWritePrice != nil || iv.CacheWrite1hPrice != nil || iv.CacheWrite12hPrice != nil || iv.CacheReadPrice != nil ||
			iv.PerRequestPrice != nil || iv.InputMultiplier != nil ||
			iv.OutputMultiplier != nil || iv.CacheWriteMultiplier != nil ||
			iv.CacheReadMultiplier != nil {
			valid = append(valid, iv)
		}
	}
	return valid
}

// GetIntervalPricing 根据 context token 数获取区间定价。
// 如果有区间列表，找到匹配区间并构造 ModelPricing；否则直接返回 BasePricing。
//
// TK policy (upstream #2363): matched intervals overlay onto BasePricing so the
// channel's flat defaults (notably CacheReadPrice) are preserved for any
// dimension the interval itself does not set. See TK companion
// tkOverlayIntervalOntoBasePricing in
// model_pricing_resolver_tk_channel_flat_fallback.go.
func (r *ModelPricingResolver) GetIntervalPricing(resolved *ResolvedPricing, totalContextTokens int) *ModelPricing {
	if len(resolved.Intervals) == 0 {
		return resolved.BasePricing
	}

	iv := FindMatchingInterval(resolved.Intervals, totalContextTokens)
	if iv == nil {
		return resolved.BasePricing
	}
	if resolved.BasePricing == nil && !intervalHasConcreteTokenRate(iv) {
		return nil
	}

	return tkOverlayIntervalOntoBasePricing(resolved.BasePricing, iv, resolved.SupportsCacheBreakdown)
}

// GetRequestTierPrice 根据层级标签获取按次价格
func (r *ModelPricingResolver) GetRequestTierPrice(resolved *ResolvedPricing, tierLabel string) float64 {
	for _, tier := range resolved.RequestTiers {
		if tier.TierLabel == tierLabel && tier.PerRequestPrice != nil {
			return *tier.PerRequestPrice
		}
	}
	return 0
}

// GetRequestTierPriceByContext 根据 context token 数获取按次价格
func (r *ModelPricingResolver) GetRequestTierPriceByContext(resolved *ResolvedPricing, totalContextTokens int) float64 {
	iv := FindMatchingInterval(resolved.RequestTiers, totalContextTokens)
	if iv != nil && iv.PerRequestPrice != nil {
		return *iv.PerRequestPrice
	}
	return 0
}
