package service

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/Wei-Shaw/sub2api/internal/config"
)

func minOverlayVideoFlatPreTax(entry *LiteLLMModelPricing) float64 {
	min := math.MaxFloat64
	for _, tier := range entry.VideoPriceTiers {
		for _, rate := range []float64{tier.PerSecond, tier.PerSecondSilent} {
			if rate > 0 && rate < min {
				min = rate
			}
		}
	}
	if min == math.MaxFloat64 {
		return 0
	}
	return min
}

// TestTKPricingOverlay_FillsDeepseekV4 verifies the overlay supplies pricing for
// text models the trimmed runtime source lacks (deepseek-v4-*), so they no longer
// bill $0 via pricing_missing_record_zero_cost. The source body deliberately
// carries no deepseek key — mirroring the Wei-Shaw mirror as of 2026-06-04.
func TestTKPricingOverlay_FillsDeepseekV4(t *testing.T) {
	svc := &PricingService{}
	body := []byte(`{
		"gpt-5.4": {
			"input_cost_per_token": 0.0000025,
			"output_cost_per_token": 0.000015,
			"litellm_provider": "openai",
			"mode": "chat"
		}
	}`)

	data, err := svc.parsePricingData(body)
	require.NoError(t, err)

	flash := data["deepseek-v4-flash"]
	require.NotNil(t, flash, "overlay must inject deepseek-v4-flash")
	require.InDelta(t, tkCNYPerMTokToUSDPerToken(1), flash.InputCostPerToken, 1e-15)
	require.InDelta(t, tkCNYPerMTokToUSDPerToken(4), flash.OutputCostPerToken, 1e-15)
	require.InDelta(t, tkCNYPerMTokToUSDPerToken(0.02), flash.CacheReadInputTokenCost, 1e-15)
	require.True(t, flash.SupportsPromptCaching)
	require.Equal(t, "deepseek", flash.LiteLLMProvider)
	require.Equal(t, "chat", flash.Mode)

	owner, declared := tkPricingRegistryAliasOwner("deepseek-v4.1-flash")
	require.True(t, declared, "Ali Token Plan V4.1 Flash must use the DeepSeek Flash pricing owner")
	require.Equal(t, "deepseek-v4-flash", owner)

	pro := data["deepseek-v4-pro"]
	require.NotNil(t, pro, "overlay must inject deepseek-v4-pro")
	require.InDelta(t, tkCNYPerMTokToUSDPerToken(4.5), pro.InputCostPerToken, 1e-15)
	require.InDelta(t, tkCNYPerMTokToUSDPerToken(13.5), pro.OutputCostPerToken, 1e-15)
	require.InDelta(t, tkCNYPerMTokToUSDPerToken(0.15), pro.CacheReadInputTokenCost, 1e-15)
}

func TestTKPricingOverlay_DeepSeekOfficialIdleSSOTAndAliases(t *testing.T) {
	overlay := loadTKPricingOverlay()

	flash := overlay["deepseek-v4-flash"]
	require.NotNil(t, flash)
	require.InDelta(t, tkCNYPerMTokToUSDPerToken(1), flash.InputCostPerToken, 1e-15)
	require.InDelta(t, tkCNYPerMTokToUSDPerToken(4), flash.OutputCostPerToken, 1e-15)
	require.InDelta(t, tkCNYPerMTokToUSDPerToken(0.02), flash.CacheReadInputTokenCost, 1e-15)
	require.Equal(t, 1_000_000, flash.MaxInputTokens)
	require.Equal(t, 384_000, flash.MaxOutputTokens)
	owner, declared := tkPricingRegistryAliasOwner("deepseek-v4.1-flash")
	require.True(t, declared)
	require.Equal(t, "deepseek-v4-flash", owner)

	pro := overlay["deepseek-v4-pro"]
	require.NotNil(t, pro)
	require.InDelta(t, tkCNYPerMTokToUSDPerToken(4.5), pro.InputCostPerToken, 1e-15)
	require.InDelta(t, tkCNYPerMTokToUSDPerToken(13.5), pro.OutputCostPerToken, 1e-15)
	require.InDelta(t, tkCNYPerMTokToUSDPerToken(0.15), pro.CacheReadInputTokenCost, 1e-15)
	require.Equal(t, 1_000_000, pro.MaxInputTokens)
	require.Equal(t, 384_000, pro.MaxOutputTokens)

	for _, alias := range []string{"deepseek-chat", "deepseek-reasoner"} {
		require.Nil(t, overlay[alias], alias+" must be a declared alias, no longer a canonical owner")
		owner, declared := tkPricingRegistryAliasOwner(alias)
		require.True(t, declared, alias+" must resolve to the flash owner")
		require.Equal(t, "deepseek-v4-flash", owner)
	}

	owner, declared = tkPricingRegistryAliasOwner("deepseek-flash")
	require.True(t, declared)
	require.Equal(t, "deepseek-v4-flash", owner)

	// Baidu Qianfan serving-account price variants were removed by policy: every
	// account serving these shared client ids bills users from the single official
	// owner above, and the official peak-valley policy applies uniformly. Upstream
	// procurement differences belong to provider-cost/profit reporting. They must
	// not return as suffixed registry keys or be approximated through the customer-
	// scoped channel_model_pricing resolver.
	for _, removed := range []string{
		"deepseek-v4-flash.qianfan",
		"deepseek-v4-pro.qianfan",
	} {
		require.Nil(t, overlay[removed],
			"%s must not come back: shared ids use one global user price across serving accounts", removed)
	}
}

// TestPublicCatalog_DeepSeekChatReasonerHiddenAsFlashAliases pins the product
// policy that legacy deepseek-chat / deepseek-reasoner stay billable flash
// aliases but must not appear as separate public /pricing cards.
func TestPublicCatalog_DeepSeekChatReasonerHiddenAsFlashAliases(t *testing.T) {
	var manifest tkServedModelsManifestFile
	require.NoError(t, json.Unmarshal(tkServedModelsManifestRaw, &manifest))
	for _, alias := range []string{"deepseek-chat", "deepseek-reasoner"} {
		entry, ok := manifest.Entries[alias]
		require.True(t, ok, alias+" must remain in the served-models owner for routing/settlement")
		require.False(t, entry.Display, alias+" must be display=false once it is only a flash pricing alias")
		owner, declared := tkPricingRegistryAliasOwner(alias)
		require.True(t, declared, alias)
		require.Equal(t, "deepseek-v4-flash", owner)
	}

	public := FilterPublicCatalogToServable((&PricingCatalogService{}).BuildPublicCatalog(context.Background()))
	require.NotNil(t, public)
	for _, row := range public.Data {
		require.NotEqual(t, "deepseek-chat", row.ModelID)
		require.NotEqual(t, "deepseek-reasoner", row.ModelID)
	}
}

func TestTKPricingOverlay_FillsMoonshotChinaModels(t *testing.T) {
	svc := &PricingService{}
	data, err := svc.parsePricingData([]byte(`{
		"gpt-5.4": {"input_cost_per_token": 0.0000025, "output_cost_per_token": 0.000015, "litellm_provider": "openai", "mode": "chat"}
	}`))
	require.NoError(t, err)

	for _, modelID := range tkServedModelsManifestPresetIDsByChannelType(25) {
		pricing := data[modelID]
		require.NotNil(t, pricing, "overlay must price manifest-owned Moonshot model %s", modelID)
		require.False(t, tkIsEffectivelyUnpriced(pricing), "Moonshot model %s must never resolve to a zero price", modelID)
		require.Equal(t, "moonshot", pricing.LiteLLMProvider, modelID)
	}

	auto := data["moonshot-v1-auto"]
	v8 := data["moonshot-v1-8k"]
	require.NotNil(t, auto)
	require.NotNil(t, v8)
	require.Len(t, auto.Intervals, 3, "moonshot-v1-auto must be input-tiered (8K/32K/128K)")

	assertTierRate := func(iv PricingInterval, in, out float64) {
		require.NotNil(t, iv.InputPrice)
		require.NotNil(t, iv.OutputPrice)
		require.InDelta(t, in, *iv.InputPrice, 1e-15)
		require.InDelta(t, out, *iv.OutputPrice, 1e-15)
	}
	// Base (first) tier mirrors the official 8K row.
	require.InDelta(t, v8.InputCostPerToken, auto.InputCostPerToken, 1e-15,
		"moonshot-v1-auto base tier mirrors the 8K input row")
	require.InDelta(t, v8.OutputCostPerToken, auto.OutputCostPerToken, 1e-15,
		"moonshot-v1-auto base tier mirrors the 8K output row")
	assertTierRate(auto.Intervals[0], tkCNYPerMTokToUSDPerToken(2), tkCNYPerMTokToUSDPerToken(10))
	require.NotNil(t, auto.Intervals[0].MaxTokens)
	require.Equal(t, 8192, *auto.Intervals[0].MaxTokens)
	assertTierRate(auto.Intervals[1], tkCNYPerMTokToUSDPerToken(5), tkCNYPerMTokToUSDPerToken(20))
	require.NotNil(t, auto.Intervals[1].MaxTokens)
	require.Equal(t, 32768, *auto.Intervals[1].MaxTokens)
	assertTierRate(auto.Intervals[2], tkCNYPerMTokToUSDPerToken(10), tkCNYPerMTokToUSDPerToken(30))
	require.Nil(t, auto.Intervals[2].MaxTokens, "top tier must stay unbounded up to the model's 128K context")

	billing := NewBillingService(&config.Config{}, &PricingService{pricingData: data})
	k3, err := billing.GetModelPricing("kimi-k3")
	require.NoError(t, err)
	require.InDelta(t, data["kimi-k3"].InputCostPerToken*tkOfficialListBaseTaxMultiplier(), k3.InputPricePerToken, 1e-15)
	require.InDelta(t, data["kimi-k3"].OutputCostPerToken*tkOfficialListBaseTaxMultiplier(), k3.OutputPricePerToken, 1e-15)
	require.InDelta(t, data["kimi-k3"].CacheReadInputTokenCost*tkOfficialListBaseTaxMultiplier(), k3.CacheReadPricePerToken, 1e-15)
}

func TestBillingOverlayBackedFallbackUsesPricingSSOT(t *testing.T) {
	billing := NewBillingService(&config.Config{}, nil)
	pricing, err := billing.GetModelPricing("kimi-k2.6")
	require.NoError(t, err)
	require.InDelta(t,
		tkCNYPerMTokToUSDPerToken(6.5)*tkOfficialListBaseTaxMultiplier(),
		pricing.InputPricePerToken,
		1e-15,
	)
	require.InDelta(t,
		tkCNYPerMTokToUSDPerToken(27)*tkOfficialListBaseTaxMultiplier(),
		pricing.OutputPricePerToken,
		1e-15,
	)
	require.InDelta(t,
		tkCNYPerMTokToUSDPerToken(1.1)*tkOfficialListBaseTaxMultiplier(),
		pricing.CacheReadPricePerToken,
		1e-15,
	)
}

func TestBillingOverlayMediaOnlyPricingRemainsTokenAbsent(t *testing.T) {
	svc := &PricingService{}
	data, err := svc.parsePricingData([]byte(`{
		"gpt-5.4": {"input_cost_per_token": 0.0000025, "output_cost_per_token": 0.000015, "litellm_provider": "openai", "mode": "chat"}
	}`))
	require.NoError(t, err)
	billing := NewBillingService(&config.Config{}, &PricingService{pricingData: data})
	pricing, err := billing.GetModelPricing("grok-imagine-image")
	require.ErrorIs(t, err, ErrModelPricingUnavailable)
	require.Nil(t, pricing)
}

// TestUS043_RegistryWinsOverNonZeroProviderPrice proves provider snapshots are
// sensors only, including when they carry a plausible non-zero price.
func TestUS043_RegistryWinsOverNonZeroProviderPrice(t *testing.T) {
	svc := &PricingService{}
	body := []byte(`{
		"deepseek-v4-flash": {
			"input_cost_per_token": 0.000001,
			"output_cost_per_token": 0.000002,
			"litellm_provider": "deepseek",
			"mode": "chat"
		}
	}`)

	data, err := svc.parsePricingData(body)
	require.NoError(t, err)

	flash := data["deepseek-v4-flash"]
	require.NotNil(t, flash)
	require.InDelta(t, tkCNYPerMTokToUSDPerToken(1), flash.InputCostPerToken, 1e-15, "registry must replace provider value")
	require.InDelta(t, tkCNYPerMTokToUSDPerToken(4), flash.OutputCostPerToken, 1e-15, "registry must replace provider value")
}

// TestTKPricingOverlay_FillsAntigravityGeminiThinking verifies the Antigravity
// Gemini thinking wire id has a concrete price. The plain gemini-2.5-flash row
// is already present in the bundled/runtime Gemini catalog; the Antigravity
// suffix id is not, so without this overlay it would be servable but $0-priced.
func TestTKPricingOverlay_FillsAntigravityGeminiThinking(t *testing.T) {
	svc := &PricingService{}
	body := []byte(`{
		"gemini-2.5-flash": {
			"input_cost_per_token": 0.0000003,
			"output_cost_per_token": 0.0000025,
			"cache_read_input_token_cost": 0.00000003,
			"litellm_provider": "vertex_ai-language-models",
			"mode": "chat"
		}
	}`)

	data, err := svc.parsePricingData(body)
	require.NoError(t, err)

	thinking := data["gemini-2.5-flash-thinking"]
	require.NotNil(t, thinking, "overlay must inject Antigravity gemini-2.5-flash-thinking")
	require.Equal(t, "antigravity", thinking.LiteLLMProvider)
	require.Equal(t, "chat", thinking.Mode)
	require.InDelta(t, 3e-7, thinking.InputCostPerToken, 1e-15)
	require.InDelta(t, 2.5e-6, thinking.OutputCostPerToken, 1e-15)
	require.InDelta(t, 3e-8, thinking.CacheReadInputTokenCost, 1e-15)
	require.True(t, thinking.SupportsPromptCaching)
}

// TestTKPricingOverlay_FillsGeminiProAgent verifies the Antigravity Gemini 3.1 Pro
// High wire id (gemini-pro-agent) has a concrete price. Without this overlay entry the
// model was servable but billed $0 (upstream Wei-Shaw/sub2api#2486).
func TestTKPricingOverlay_FillsGeminiProAgent(t *testing.T) {
	svc := &PricingService{}
	body := []byte(`{
		"gemini-2.5-pro": {
			"input_cost_per_token": 0.00000125,
			"output_cost_per_token": 0.00001,
			"cache_read_input_token_cost": 0.000000125,
			"litellm_provider": "vertex_ai-language-models",
			"mode": "chat"
		}
	}`)

	data, err := svc.parsePricingData(body)
	require.NoError(t, err)

	proAgent := data["gemini-pro-agent"]
	require.NotNil(t, proAgent, "overlay must inject gemini-pro-agent")
	require.Equal(t, "antigravity", proAgent.LiteLLMProvider)
	require.Equal(t, "chat", proAgent.Mode)
	require.InDelta(t, 2e-6, proAgent.InputCostPerToken, 1e-15)
	require.InDelta(t, 1.2e-5, proAgent.OutputCostPerToken, 1e-15)
	require.InDelta(t, 2e-7, proAgent.CacheReadInputTokenCost, 1e-15)
}

func TestTKPricingOverlay_FillsGemini35LiteAnd36FlashAtOfficialRates(t *testing.T) {
	rebuildTKOverlayUnion(nil)
	t.Cleanup(func() { rebuildTKOverlayUnion(nil) })
	svc := &PricingService{useActiveRegistry: true}
	_, err := svc.parsePricingData([]byte(`{
		"gemini-2.5-flash": {
			"input_cost_per_token": 0.0000003,
			"output_cost_per_token": 0.0000025,
			"litellm_provider": "vertex_ai-language-models",
			"mode": "chat"
		}
	}`))
	require.NoError(t, err)

	for _, modelID := range []string{
		"gemini-3.5-flash-lite",
		"gemini-3.6-flash",
		"gemini-3.7-flash",
		"gemini-3.8-flash",
		"gemini-4-argon",
		"gemini-3-flash-preview",
	} {
		want := mustRegistryModelPricing(t, modelID)
		pricing := svc.GetModelPricing(modelID)
		require.NotNil(t, pricing, "registry must resolve %s", modelID)
		require.Equal(t, "vertex_ai-language-models", pricing.LiteLLMProvider, modelID)
		require.Equal(t, "chat", pricing.Mode, modelID)
		require.InDelta(t, want.InputPricePerToken, pricing.InputCostPerToken, 1e-15, modelID)
		require.InDelta(t, want.OutputPricePerToken, pricing.OutputCostPerToken, 1e-15, modelID)
		require.InDelta(t, want.CacheReadPricePerToken, pricing.CacheReadInputTokenCost, 1e-15, modelID)
		require.True(t, pricing.SupportsPromptCaching, modelID)
	}
}

// TestTKPricingOverlay_ZeroPlaceholderIsReplaced verifies the absent-or-zero fill:
// a source entry whose every cost field is 0.0 (litellm's "cost unknown" shape)
// must NOT shadow a curated overlay price for a manifest-listed model.
func TestTKPricingOverlay_ZeroPlaceholderIsReplaced(t *testing.T) {
	svc := &PricingService{}
	body := []byte(`{
		"deepseek-v4-pro": {
			"input_cost_per_token": 0.0,
			"output_cost_per_token": 0.0,
			"litellm_provider": "deepseek",
			"mode": "chat"
		}
	}`)

	data, err := svc.parsePricingData(body)
	require.NoError(t, err)

	pro := data["deepseek-v4-pro"]
	require.NotNil(t, pro)
	require.InDelta(t, tkCNYPerMTokToUSDPerToken(4.5), pro.InputCostPerToken, 1e-15,
		"zero placeholder must be replaced by the overlay deepseek-v4-pro price")
	require.InDelta(t, tkCNYPerMTokToUSDPerToken(13.5), pro.OutputCostPerToken, 1e-15)
	require.InDelta(t, tkCNYPerMTokToUSDPerToken(0.15), pro.CacheReadInputTokenCost, 1e-15)
}

func TestApplyTKPricingOverlay_GLMAuthoritativeOverLitellm(t *testing.T) {
	svc := &PricingService{}
	body := []byte(`{
		"glm-5.2": {
			"input_cost_per_token": 1.4e-06,
			"output_cost_per_token": 4.4e-06,
			"cache_read_input_token_cost": 2.6e-07,
			"litellm_provider": "zhipu",
			"mode": "chat"
		}
	}`)
	data, err := svc.parsePricingData(body)
	require.NoError(t, err)

	glm := data["glm-5.2"]
	require.NotNil(t, glm)
	require.InDelta(t, tkCNYPerMTokToUSDPerToken(8), glm.InputCostPerToken, 1e-15)
	require.InDelta(t, tkCNYPerMTokToUSDPerToken(28), glm.OutputCostPerToken, 1e-15)
	require.InDelta(t, tkCNYPerMTokToUSDPerToken(2), glm.CacheReadInputTokenCost, 1e-15)
}

// TestTKIsEffectivelyUnpriced pins the predicate: zero-everything (and nil) are
// unpriced; any single non-zero cost field — token, cache, or media — counts as
// priced, so media entries (per-image / per-second only) are never mistaken for
// placeholders.
func TestTKIsEffectivelyUnpriced(t *testing.T) {
	require.True(t, tkIsEffectivelyUnpriced(nil))
	require.True(t, tkIsEffectivelyUnpriced(&LiteLLMModelPricing{LiteLLMProvider: "volcengine", Mode: "chat"}))

	require.False(t, tkIsEffectivelyUnpriced(&LiteLLMModelPricing{InputCostPerToken: 1e-7}))
	require.False(t, tkIsEffectivelyUnpriced(&LiteLLMModelPricing{CacheReadInputTokenCost: 1e-9}))
	require.False(t, tkIsEffectivelyUnpriced(&LiteLLMModelPricing{OutputCostPerImage: 0.04}), "per-image-only media entry is priced")
	require.False(t, tkIsEffectivelyUnpriced(&LiteLLMModelPricing{OutputCostPerSecond: 0.4}), "per-second-only media entry is priced")
}

// TestBilling_ZeroPlaceholderFallsToPricingMissing verifies the billing-side use
// of the same predicate: a zero-placeholder entry for a model with no overlay
// entry and no hardcoded fallback must surface ErrModelPricingUnavailable (the
// existing zero-cost + Feishu pricing-missing funnel), not silently return $0
// prices as a successful lookup.
func TestBilling_ZeroPlaceholderFallsToPricingMissing(t *testing.T) {
	svc := &PricingService{}
	data, err := svc.parsePricingData([]byte(`{
		"some-future-model-not-curated": {
			"input_cost_per_token": 0.0,
			"output_cost_per_token": 0.0,
			"litellm_provider": "volcengine",
			"mode": "chat"
		}
	}`))
	require.NoError(t, err)

	billing := NewBillingService(&config.Config{}, &PricingService{pricingData: data})
	_, err = billing.GetModelPricing("some-future-model-not-curated")
	require.ErrorIs(t, err, ErrModelPricingUnavailable,
		"zero placeholder must be treated as pricing-missing, not a $0 price")
}

// TestTKPricingOverlay_MediaEntriesStillPresent guards the original media scope
// through the media→generic rename: imagen/veo per-image and per-second prices
// must keep flowing from the renamed embed.
func TestTKPricingOverlay_MediaEntriesStillPresent(t *testing.T) {
	svc := &PricingService{}
	data, err := svc.parsePricingData([]byte(`{
		"gpt-5.4": {"input_cost_per_token": 0.0000025, "output_cost_per_token": 0.000015, "litellm_provider": "openai", "mode": "chat"}
	}`))
	require.NoError(t, err)

	imagen := data["imagen-4.0-generate-001"]
	require.NotNil(t, imagen, "media overlay entry imagen-4.0-generate-001 must survive the rename")
	require.InDelta(t, 0.04, imagen.OutputCostPerImage, 1e-12)

	veo := data["veo-3.0-generate-001"]
	require.NotNil(t, veo, "media overlay entry veo-3.0-generate-001 must survive the rename")
	require.NotEmpty(t, veo.VideoPriceTiers)
	require.InDelta(t, minOverlayVideoFlatPreTax(veo), veo.OutputCostPerSecond, 1e-12)
}

// TestTKPricingOverlay_SeedMediaEntries guards the VolcEngine seedream (per-image)
// and seedance (per-second) overlay prices: the runtime mirror is a trimmed litellm
// that has no media entries for these IDs, so without the overlay every seedream
// image bills $0 and every seedance second bills $0.
func TestTKPricingOverlay_SeedMediaEntries(t *testing.T) {
	svc := &PricingService{}
	data, err := svc.parsePricingData([]byte(`{
		"gpt-5.4": {"input_cost_per_token": 0.0000025, "output_cost_per_token": 0.000015, "litellm_provider": "openai", "mode": "chat"}
	}`))
	require.NoError(t, err)
	for model, wantPerImage := range map[string]float64{
		"doubao-seedream-4-0-250828": 0.029850746268656716,
		"doubao-seedream-4-5-251128": 0.03731343283582089,
		"doubao-seedream-5-0-260128": 0.03283582089552239,
		"seedream-4-0-250828":        0.029850746268656716,
	} {
		entry := data[model]
		require.NotNil(t, entry, "overlay must carry %s", model)
		require.InDelta(t, wantPerImage, entry.OutputCostPerImage, 1e-12, model)
	}
	for _, model := range []string{
		"doubao-seedance-1-0-pro-250528",
		"seedance-1-0-pro-250528",
		"doubao-seedance-1-0-pro-fast-251015",
		"doubao-seedance-1-5-pro-251215",
		"doubao-seedance-2-0-260128",
		"doubao-seedance-2-0-fast-260128",
	} {
		entry := data[model]
		require.NotNil(t, entry, "overlay must carry %s", model)
		require.NotEmpty(t, entry.VideoPriceTiers, model)
		require.InDelta(t, minOverlayVideoFlatPreTax(entry), entry.OutputCostPerSecond, 1e-12, model)
	}
}

// TestTKPricingOverlay_CopiesCacheCreation1hPrice guards the overlay loader's
// field copy of cache_creation_input_token_cost_above_1hr. The loader used to
// drop it (only the main parsePricingData entry path copied it), so any overlay
// model with a 1h cache-write tier — claude-fable-5 — silently billed 1h cache
// creation at the 5m rate ($12.50/MTok instead of $20/MTok).
func TestTKPricingOverlay_CopiesCacheCreation1hPrice(t *testing.T) {
	overlay := loadTKPricingOverlay()
	fable := overlay["claude-fable-5"]
	require.NotNil(t, fable, "overlay must carry claude-fable-5")
	require.InDelta(t, 1.25e-5, fable.CacheCreationInputTokenCost, 1e-15)
	require.InDelta(t, 2e-5, fable.CacheCreationInputTokenCostAbove1hr, 1e-15,
		"overlay loader must copy the 1h cache-write price")
}

// TestBilling_FableOverlayEnablesCacheBreakdown verifies end-to-end that a
// claude-fable-5 pricing resolved via the TK overlay (the model is absent from
// the trimmed runtime source) enables 5m/1h cache breakdown billing:
// price1h (2e-5) > price5m (1.25e-5) > 0.
func TestBilling_FableOverlayEnablesCacheBreakdown(t *testing.T) {
	svc := &PricingService{}
	data, err := svc.parsePricingData([]byte(`{
		"gpt-5.4": {"input_cost_per_token": 0.0000025, "output_cost_per_token": 0.000015, "litellm_provider": "openai", "mode": "chat"}
	}`))
	require.NoError(t, err)
	require.NotNil(t, data["claude-fable-5"], "fable must be injected by the overlay (absent from source body)")

	billing := NewBillingService(&config.Config{}, &PricingService{pricingData: data})
	pricing, err := billing.GetModelPricing("claude-fable-5")
	require.NoError(t, err)
	require.True(t, pricing.SupportsCacheBreakdown, "1h > 5m price must enable breakdown")
	require.InDelta(t, 1.25e-5, pricing.CacheCreation5mPrice, 1e-15)
	require.InDelta(t, 2e-5, pricing.CacheCreation1hPrice, 1e-15)

	pricing51, err := billing.GetModelPricing("claude-fable-5-1")
	require.NoError(t, err)
	require.InDelta(t, pricing.InputPricePerToken, pricing51.InputPricePerToken, 1e-15)
	require.InDelta(t, pricing.OutputPricePerToken, pricing51.OutputPricePerToken, 1e-15)
	require.InDelta(t, 2.5e-7, pricing51.CacheReadPricePerToken, 1e-15,
		"claude-fable-5-1 must own official $0.25/MTok cache read, not Fable 5's $1/MTok")
	require.InDelta(t, 1e-6, pricing.CacheReadPricePerToken, 1e-15,
		"claude-fable-5 cache read stays $1/MTok")
	require.True(t, pricing51.SupportsCacheBreakdown, "Fable 5.1 overlay also has 1h > 5m write prices")
}

// TestBilling_Fable1hCacheCreationCost_ProdShape is the regression reproduction
// with the exact prod token shape that exposed the bug (usage_logs, 2026-06):
// cache_creation_5m_tokens=0, cache_creation_1h_tokens=684124. Correct cost is
// 684124 * 2e-5 = $13.68248; before the fix the overlay dropped the 1h price,
// breakdown stayed off, and the same shape billed flat 5m rate:
// 684124 * 1.25e-5 = $8.55155.
func TestBilling_Fable1hCacheCreationCost_ProdShape(t *testing.T) {
	svc := &PricingService{}
	data, err := svc.parsePricingData([]byte(`{
		"gpt-5.4": {"input_cost_per_token": 0.0000025, "output_cost_per_token": 0.000015, "litellm_provider": "openai", "mode": "chat"}
	}`))
	require.NoError(t, err)

	billing := NewBillingService(&config.Config{}, &PricingService{pricingData: data})
	tokens := UsageTokens{
		CacheCreationTokens:   684124,
		CacheCreation5mTokens: 0,
		CacheCreation1hTokens: 684124,
	}
	breakdown, err := billing.CalculateCost("claude-fable-5", tokens, 1.0)
	require.NoError(t, err)
	require.InDelta(t, 13.68248, breakdown.CacheCreationCost, 1e-6)
}

// TestBilling_SourceCarried1hPriceUnaffected is the no-regression control: a
// model whose 1h cache-write price comes from the runtime source (main
// parsePricingData path, which always copied the field) must bill exactly as
// before the overlay-loader fix.
func TestBilling_SourceCarried1hPriceUnaffected(t *testing.T) {
	svc := &PricingService{}
	data, err := svc.parsePricingData([]byte(`{
		"claude-opus-4-6": {
			"input_cost_per_token": 5e-06,
			"output_cost_per_token": 2.5e-05,
			"cache_creation_input_token_cost": 6.25e-06,
			"cache_creation_input_token_cost_above_1hr": 1e-05,
			"cache_read_input_token_cost": 5e-07,
			"litellm_provider": "anthropic",
			"mode": "chat"
		}
	}`))
	require.NoError(t, err)

	billing := NewBillingService(&config.Config{}, &PricingService{pricingData: data})
	pricing, err := billing.GetModelPricing("claude-opus-4-6")
	require.NoError(t, err)
	require.True(t, pricing.SupportsCacheBreakdown)
	require.InDelta(t, 6.25e-6, pricing.CacheCreation5mPrice, 1e-15)
	require.InDelta(t, 1e-5, pricing.CacheCreation1hPrice, 1e-15)

	breakdown, err := billing.CalculateCost("claude-opus-4-6", UsageTokens{
		CacheCreationTokens:   1000000,
		CacheCreation5mTokens: 400000,
		CacheCreation1hTokens: 600000,
	}, 1.0)
	require.NoError(t, err)
	// 400000*6.25e-6 + 600000*1e-5 = 2.5 + 6.0
	require.InDelta(t, 8.5, breakdown.CacheCreationCost, 1e-9)
}

// TestTKPricingOverlay_FillsRetiredQwen25Coder verifies the overlay supplies
// pricing for qwen2.5-coder-32b / qwen2.5-coder-7b — retired models absent from
// both the runtime price source AND Alibaba's current price list, proxy-filled
// from lineage successors qwen3-coder-plus / qwen3-coder-flash (Beijing RMB list
// ÷ 6.7). Before this fill they billed $0: in 2026-04/05 a trajectory harness
// served 66,556 requests (mapped to gpt-5.4) at $0 because the unpriced requested
// name was the billing key. The fill makes both names carry a non-zero,
// input-tiered price so they no longer silently leak via pricing-missing $0.
func TestTKPricingOverlay_FillsRetiredQwen25Coder(t *testing.T) {
	svc := &PricingService{}
	// Source deliberately carries neither qwen2.5-coder key (mirrors prod, where
	// the trimmed source lacks them), so the overlay fill must apply.
	body := []byte(`{
		"gpt-5.4": {
			"input_cost_per_token": 0.0000025,
			"output_cost_per_token": 0.000015,
			"litellm_provider": "openai",
			"mode": "chat"
		}
	}`)

	data, err := svc.parsePricingData(body)
	require.NoError(t, err)

	c32 := data["qwen2.5-coder-32b"]
	require.NotNil(t, c32, "overlay must inject qwen2.5-coder-32b")
	require.InDelta(t, tkCNYPerMTokToUSDPerToken(4), c32.InputCostPerToken, 1e-13)
	require.InDelta(t, tkCNYPerMTokToUSDPerToken(16), c32.OutputCostPerToken, 1e-13)
	require.InDelta(t, tkCNYPerMTokToUSDPerToken(0.8), c32.CacheReadInputTokenCost, 1e-13)
	require.Len(t, c32.Intervals, 4, "32b must carry the 4 input-token tiers")
	top32 := c32.Intervals[len(c32.Intervals)-1]
	require.Nil(t, top32.MaxTokens, "last 32b tier is unbounded (>256K)")
	require.NotNil(t, top32.InputPrice)
	require.NotNil(t, top32.OutputPrice)
	require.InDelta(t, tkCNYPerMTokToUSDPerToken(20), *top32.InputPrice, 1e-13)
	require.InDelta(t, tkCNYPerMTokToUSDPerToken(200), *top32.OutputPrice, 1e-13)

	c7 := data["qwen2.5-coder-7b"]
	require.NotNil(t, c7, "overlay must inject qwen2.5-coder-7b")
	require.InDelta(t, tkCNYPerMTokToUSDPerToken(1), c7.InputCostPerToken, 1e-13)
	require.InDelta(t, tkCNYPerMTokToUSDPerToken(4), c7.OutputCostPerToken, 1e-13)
	require.InDelta(t, tkCNYPerMTokToUSDPerToken(0.2), c7.CacheReadInputTokenCost, 1e-13)
	require.Len(t, c7.Intervals, 4, "7b must carry the 4 input-token tiers")
	base7 := c7.Intervals[0]
	require.NotNil(t, base7.InputPrice)
	require.InDelta(t, tkCNYPerMTokToUSDPerToken(1), *base7.InputPrice, 1e-13)
}

// TestTKPricingOverlay_FillsQwenVisionFamily pins the 2026-09-12 served-zero-cost
// fix: qwen-vl-max (and the same supply-family siblings) had live newapi mapping /
// account supply but no registry owner, so billing recorded TotalCost==0 with
// reason unpriced. Official China-mainland DashScope list ÷ 6.7 must inject a
// positive chat price so GetModelPricing succeeds and CalculateCost is non-zero.
func TestTKPricingOverlay_FillsQwenVisionFamily(t *testing.T) {
	svc := &PricingService{}
	body := []byte(`{
		"gpt-5.4": {
			"input_cost_per_token": 0.0000025,
			"output_cost_per_token": 0.000015,
			"litellm_provider": "openai",
			"mode": "chat"
		}
	}`)
	data, err := svc.parsePricingData(body)
	require.NoError(t, err)

	max := data["qwen-vl-max"]
	require.NotNil(t, max, "overlay must inject qwen-vl-max")
	require.False(t, tkIsEffectivelyUnpriced(max))
	require.InDelta(t, tkCNYPerMTokToUSDPerToken(1.6), max.InputCostPerToken, 1e-13)
	require.InDelta(t, tkCNYPerMTokToUSDPerToken(4), max.OutputCostPerToken, 1e-13)
	require.InDelta(t, tkCNYPerMTokToUSDPerToken(0.32), max.CacheReadInputTokenCost, 1e-13)
	require.True(t, max.SupportsVision)

	plus := data["qwen-vl-plus"]
	require.NotNil(t, plus)
	require.InDelta(t, tkCNYPerMTokToUSDPerToken(0.8), plus.InputCostPerToken, 1e-13)
	require.InDelta(t, tkCNYPerMTokToUSDPerToken(2), plus.OutputCostPerToken, 1e-13)

	flash := data["qwen3-vl-flash"]
	require.NotNil(t, flash)
	require.Len(t, flash.Intervals, 3)
	require.InDelta(t, tkCNYPerMTokToUSDPerToken(0.15), flash.InputCostPerToken, 1e-13)
	require.InDelta(t, tkCNYPerMTokToUSDPerToken(1.5), flash.OutputCostPerToken, 1e-13)
	topFlash := flash.Intervals[len(flash.Intervals)-1]
	require.Nil(t, topFlash.MaxTokens)
	require.NotNil(t, topFlash.InputPrice)
	require.InDelta(t, tkCNYPerMTokToUSDPerToken(0.6), *topFlash.InputPrice, 1e-13)

	vlPlus3 := data["qwen3-vl-plus"]
	require.NotNil(t, vlPlus3)
	require.Len(t, vlPlus3.Intervals, 3)
	require.InDelta(t, tkCNYPerMTokToUSDPerToken(1), vlPlus3.InputCostPerToken, 1e-13)
	require.InDelta(t, tkCNYPerMTokToUSDPerToken(10), vlPlus3.OutputCostPerToken, 1e-13)

	billing := NewBillingService(nil, nil)
	for _, model := range []string{"qwen-vl-max", "qwen-vl-plus", "qwen3-vl-flash", "qwen3-vl-plus"} {
		pricing, err := billing.GetModelPricing(model)
		require.NoError(t, err, model)
		require.NotNil(t, pricing, model)
		require.Greater(t, pricing.InputPricePerToken, 0.0, model)
		require.Greater(t, pricing.OutputPricePerToken, 0.0, model)
		cost, err := billing.CalculateCost(model, UsageTokens{InputTokens: 10, OutputTokens: 4}, 1.0)
		require.NoError(t, err, model)
		require.Greater(t, cost.TotalCost, 0.0, "14-unit alert sample must bill >$0 for %s", model)
	}
}

func tkOfficialListBaseTaxMultiplier() float64 {
	return loadTkOfficialListBaseTaxPolicy().Multiplier
}

// TestTKPricingOverlay_CacheHitBillingUsesOverlayRates pins the billing path
// against overlay SSOT: expected costs are derived from GetModelPricing for a
// known served DashScope id (fixture boundary only — not a handwritten CNY
// table). DomesticChatCacheReadNotEqualInput owns the scan invariant.
func TestTKPricingOverlay_CacheHitBillingUsesOverlayRates(t *testing.T) {
	// Boundary: one known served DashScope chat model id. Rates must come from
	// the overlay owner via billing lookup — do not restate ¥/Mtok here.
	const modelID = "qwen3.8-max"
	overlayRow := loadTKPricingOverlay()[modelID]
	require.NotNil(t, overlayRow, modelID)
	require.Greater(t, overlayRow.InputCostPerToken, 0.0, modelID)
	require.Greater(t, overlayRow.CacheReadInputTokenCost, 0.0, modelID)
	require.Less(t, overlayRow.CacheReadInputTokenCost, overlayRow.InputCostPerToken,
		"%s cache_read must stay below input in overlay SSOT", modelID)
	require.Greater(t, overlayRow.CacheCreationInputTokenCost, 0.0, modelID)

	billing := NewBillingService(nil, nil)
	pricing, err := billing.GetModelPricing(modelID)
	require.NoError(t, err)
	require.Less(t, pricing.CacheReadPricePerToken, pricing.InputPricePerToken)

	const oneM = 1_000_000
	cost, err := billing.CalculateCost(modelID, UsageTokens{
		InputTokens: oneM, OutputTokens: 0, CacheReadTokens: oneM,
	}, 1.0)
	require.NoError(t, err)
	wantTotal := float64(oneM) * (pricing.InputPricePerToken + pricing.CacheReadPricePerToken)
	require.InDelta(t, wantTotal, cost.TotalCost, 1e-9,
		"1M input + 1M cache_read must bill from overlay rates, not full-input cache")
	require.InDelta(t, float64(oneM)*pricing.CacheReadPricePerToken, cost.CacheReadCost, 1e-9)
	require.Less(t, cost.CacheReadCost, float64(oneM)*pricing.InputPricePerToken,
		"cache_read line must be cheaper than the same tokens at input rate")

	createCost, err := billing.CalculateCost(modelID, UsageTokens{
		InputTokens: 0, CacheCreationTokens: oneM,
	}, 1.0)
	require.NoError(t, err)
	wantCreate := float64(oneM) * pricing.CacheCreationPricePerToken
	require.InDelta(t, wantCreate, createCost.CacheCreationCost, 1e-9)
	require.InDelta(t, wantCreate, createCost.TotalCost, 1e-9)
}

// Official Beijing qwen4-max list (captured 2026-11-18): ¥10/¥30 per MTok,
// cache 5m ¥12.5 / 1h ¥20 / hit ¥0.5; CNY/USD=6.7. Locks the undotted GA
// price owner; legacy qwen4.0-max resolves through overlay _aliases.
func TestTKPricingOverlay_Qwen40MaxBillsOfficialBeijingList(t *testing.T) {
	const ownerID = "qwen4-max"
	const publicID = "qwen4.0-max"
	const cnyUSD = 6.7
	wantIn := 10.0 / cnyUSD / 1e6
	wantOut := 30.0 / cnyUSD / 1e6
	wantCreate5m := 12.5 / cnyUSD / 1e6
	wantCreate1h := 20.0 / cnyUSD / 1e6
	wantHit := 0.5 / cnyUSD / 1e6

	overlayRow := loadTKPricingOverlay()[ownerID]
	require.NotNil(t, overlayRow, ownerID)
	require.InDelta(t, wantIn, overlayRow.InputCostPerToken, 1e-18)
	require.InDelta(t, wantOut, overlayRow.OutputCostPerToken, 1e-18)
	require.InDelta(t, wantCreate5m, overlayRow.CacheCreationInputTokenCost, 1e-18)
	require.InDelta(t, wantCreate1h, overlayRow.CacheCreationInputTokenCostAbove1hr, 1e-18)
	require.InDelta(t, wantHit, overlayRow.CacheReadInputTokenCost, 1e-18)

	preview := loadTKPricingOverlay()["qwen4-max-preview"]
	require.NotNil(t, preview)
	require.InDelta(t, wantIn, preview.InputCostPerToken, 1e-18,
		"preview customer bill tracks GA Beijing list until preview sunsets")
	require.Equal(t, 393216, preview.MaxOutputTokens)

	billing := NewBillingService(nil, nil)
	pricing, err := billing.GetModelPricing(publicID)
	require.NoError(t, err)
	require.InDelta(t, wantIn, pricing.InputPricePerToken, 1e-18)
	require.InDelta(t, wantOut, pricing.OutputPricePerToken, 1e-18)
}

// TestTKPricingOverlay_DomesticChatCacheReadNotEqualInput is the SSOT gate
// against the historical DashScope mistake of billing cache_read at full input.
// Official context-cache list (or family default %) must make cache_read cheaper
// whenever the row declares a cache_read price. Empty allowlist: new regressions
// fail closed instead of accumulating silent overcharge.
func TestTKPricingOverlay_DomesticChatCacheReadNotEqualInput(t *testing.T) {
	overlay := loadTKPricingOverlay()
	providers := map[string]struct{}{
		"dashscope": {}, "deepseek": {}, "moonshot": {}, "zhipu": {},
		"volcengine": {}, "minimax": {}, "tencent": {},
	}
	var offenders []string
	for modelID, row := range overlay {
		if row == nil {
			continue
		}
		if _, ok := providers[strings.ToLower(row.LiteLLMProvider)]; !ok {
			continue
		}
		mode := strings.ToLower(row.Mode)
		if mode != "" && mode != "chat" && mode != "completion" {
			continue
		}
		check := func(scope string, input, cacheRead float64, cacheDeclared bool) {
			if input <= 0 {
				return
			}
			// DashScope chat must declare a positive discounted cache_read; other
			// domestic providers only fail when they declare cache_read >= input.
			if strings.EqualFold(row.LiteLLMProvider, "dashscope") {
				if !cacheDeclared || cacheRead <= 0 {
					offenders = append(offenders, modelID+scope+":missing_cache_read")
					return
				}
			} else if !cacheDeclared || cacheRead <= 0 {
				return
			}
			if cacheRead >= input-1e-18 {
				offenders = append(offenders, modelID+scope+":cache_ge_input")
			}
		}
		check("", row.InputCostPerToken, row.CacheReadInputTokenCost, row.CacheReadInputTokenCost > 0)
		for i, iv := range row.Intervals {
			if iv.InputPrice == nil {
				continue
			}
			declared := iv.CacheReadPrice != nil
			cr := 0.0
			if declared {
				cr = *iv.CacheReadPrice
			}
			check(fmt.Sprintf("/interval[%d]", i), *iv.InputPrice, cr, declared)
		}
	}
	require.Empty(t, offenders,
		"domestic chat cache_read must be cheaper than input (official list or family %%); offenders=%v", offenders)
}

// Traffic aliases must share the complete owner, including future price tiers.
func TestTKPricingOverlay_GeminiTrafficAliasesSharePriceOwner(t *testing.T) {
	rebuildTKOverlayUnion(nil)
	t.Cleanup(func() { rebuildTKOverlayUnion(nil) })
	svc := &PricingService{useActiveRegistry: true}
	_, err := svc.parsePricingData([]byte(`{"gemini-3.5-flash-lite":{"input_cost_per_token":0.0000003,"output_cost_per_token":0.0000025}}`))
	require.NoError(t, err)
	for alias, target := range geminiTrafficAliases {
		owner, declared := tkPricingRegistryAliasOwner(alias)
		if alias == "gemini-3-flash" {
			// Public catalog owner (AG Ultra literal id); Gemini/Gemini Web floors
			// may still traffic-remap, but settlement keys on the self-priced row.
			require.False(t, declared, "gemini-3-flash must not remain a pricing alias")
			got := svc.GetModelPricing(alias)
			want := svc.GetModelPricing(target)
			require.NotNil(t, got)
			require.NotNil(t, want)
			require.InDelta(t, want.InputCostPerToken, got.InputCostPerToken, 1e-18)
			require.InDelta(t, want.OutputCostPerToken, got.OutputCostPerToken, 1e-18)
			continue
		}
		require.True(t, declared, alias)
		require.Equal(t, target, owner)
		require.Equal(t, svc.GetModelPricing(target), svc.GetModelPricing(alias), "all billing fields must use target owner: %s", alias)
	}
}

func TestTKPricingOverlay_GeminiNanoBanana3PricingAndAlias(t *testing.T) {
	resetPricingRegistrySnapshot(t)
	pricingSvc := NewPricingService(&config.Config{}, nil)
	billing := NewBillingService(&config.Config{}, pricingSvc)

	owner, declared := tkPricingRegistryAliasOwner("nano-banana-3")
	require.True(t, declared, "nano-banana-3 must be declared in _aliases")
	require.Equal(t, "gemini-nano-banana-3", owner)

	for _, model := range []string{"gemini-nano-banana-3", "nano-banana-3"} {
		litellm := pricingSvc.GetModelPricing(model)
		require.NotNil(t, litellm, model)
		require.Equal(t, "image_generation", litellm.Mode, model)
		require.InDelta(t, 1.5e-6, litellm.InputCostPerToken, 1e-18, model)
		require.InDelta(t, 7.5e-6, litellm.OutputCostPerToken, 1e-18, model)
		require.InDelta(t, 3e-5, litellm.OutputCostPerImageToken, 1e-18, model)
		require.InDelta(t, 0.0336, litellm.OutputCostPerImage, 1e-12, model)
		require.InDelta(t, 0.0336, litellm.ImagePrice1K, 1e-12, model)
		require.InDelta(t, 0.0504, litellm.ImagePrice2K, 1e-12, model)
		require.InDelta(t, 0.1134, litellm.ImagePrice4K, 1e-12, model)

		mp, err := billing.GetModelPricing(model)
		require.NoError(t, err, model)
		require.NotNil(t, mp, model)
		require.InDelta(t, 1.5e-6, mp.InputPricePerToken, 1e-18, model)
		require.InDelta(t, 7.5e-6, mp.OutputPricePerToken, 1e-18, model)
		require.InDelta(t, 3e-5, mp.ImageOutputPricePerToken, 1e-18, model)
		require.False(t, billing.IsServedViaFamilyFloor(model), model)

		// Verify token-based cost calculation (1000 input, 200 text/thoughts output, 1120 image output tokens).
		tokenCost, err := billing.CalculateCost(model, UsageTokens{
			InputTokens:       1000,
			OutputTokens:      1320,
			ImageOutputTokens: 1120,
		}, 1.0)
		require.NoError(t, err, model)
		require.InDelta(t, 0.0015, tokenCost.InputCost, 1e-12, model)
		require.InDelta(t, 0.0015, tokenCost.OutputCost, 1e-12, model)
		require.InDelta(t, 0.0336, tokenCost.ImageOutputCost, 1e-12, model)
		require.InDelta(t, 0.0366, tokenCost.TotalCost, 1e-12, model)

		// Verify per-image tier pricing (1K=1120, 2K=1680, 4K=3780 tokens at $30/M).
		require.InDelta(t, 0.0336, billing.CalculateImageCost(model, "1K", 1, nil, 1.0).TotalCost, 1e-12, model+" 1K")
		require.InDelta(t, 0.0504, billing.CalculateImageCost(model, "2K", 1, nil, 1.0).TotalCost, 1e-12, model+" 2K")
		require.InDelta(t, 0.1134, billing.CalculateImageCost(model, "4K", 1, nil, 1.0).TotalCost, 1e-12, model+" 4K")
		require.InDelta(t, 0.0504, billing.CalculateImageCost(model, "", 1, nil, 1.0).TotalCost, 1e-12, model+" default")
	}
}
