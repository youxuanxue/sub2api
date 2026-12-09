//go:build unit

package service

import (
	"context"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/stretchr/testify/require"
)

func newOllamaTestBillingWithCatalog(t *testing.T) *BillingService {
	t.Helper()
	return NewBillingService(&config.Config{}, newStubPricingServiceFromJSON(t, `{
		"gpt-oss:120b": {"input_cost_per_token": 1.5e-07, "output_cost_per_token": 6e-07, "mode": "chat"},
		"gpt-oss:20b": {"input_cost_per_token": 7e-08, "output_cost_per_token": 3e-07, "mode": "chat"},
		"gpt-oss:120b-cloud": {"input_cost_per_token": 1.5e-07, "output_cost_per_token": 6e-07, "mode": "chat"},
		"gemma4:31b": {"input_cost_per_token": 1.4e-07, "output_cost_per_token": 4.0000000000000003e-07, "mode": "chat"},
		"mistral-large-3:675b": {"input_cost_per_token": 5e-07, "output_cost_per_token": 1.5e-06, "mode": "chat"},
		"qwen3.5:397b": {"input_cost_per_token": 6e-07, "output_cost_per_token": 3.6000000000000003e-06, "mode": "chat"},
		"nemotron-3-super": {"input_cost_per_token": 1.5e-08, "output_cost_per_token": 6e-07, "mode": "chat"},
		"nemotron-3-nano:30b": {"input_cost_per_token": 6e-08, "output_cost_per_token": 2.4e-07, "mode": "chat"},
		"nemotron-3-ultra": {"input_cost_per_token": 1.0000000000000001e-07, "output_cost_per_token": 3e-06, "mode": "chat"},
		"gpt-5.4": {"input_cost_per_token": 2.5e-06, "output_cost_per_token": 1.5e-05, "mode": "chat"}
	}`))
}

func TestGetModelPricing_OllamaCloudModelsWithDynamicCatalogLoaded(t *testing.T) {
	// 生产形态：动态目录已加载且含 gpt-5.4（$2.5/$15 per MTok）。
	bs := newOllamaTestBillingWithCatalog(t)

	tests := []struct {
		model     string
		wantInput float64 // USD per token
		wantOut   float64
	}{
		{"gpt-oss:120b", 0.15e-6, 0.60e-6},
		{"gpt-oss:20b", 0.07e-6, 0.30e-6},
		{"gemma4:31b", 0.14e-6, 0.40e-6},
		{"mistral-large-3:675b", 0.50e-6, 1.50e-6},
		{"qwen3.5:397b", 0.60e-6, 3.60e-6},
		{"nemotron-3-super", 0.015e-6, 0.60e-6},
		{"nemotron-3-nano:30b", 0.06e-6, 0.24e-6},
		{"nemotron-3-ultra", 0.10e-6, 3.00e-6},
	}

	for _, tt := range tests {
		t.Run(tt.model, func(t *testing.T) {
			pricing, err := bs.getModelPricingAt(tt.model, ollamaPricingAt)
			require.NoError(t, err, "model %s must be priceable with the dynamic catalog loaded", tt.model)
			require.NotNil(t, pricing)
			require.InDelta(t, tt.wantInput, pricing.InputPricePerToken, 1e-12,
				"model %s must bill at its ollama card, not an OpenAI family catch-all", tt.model)
			require.InDelta(t, tt.wantOut, pricing.OutputPricePerToken, 1e-12,
				"model %s must bill at its ollama card, not an OpenAI family catch-all", tt.model)
		})
	}
}

func TestGetModelPricing_OpenAIChainUnaffectedByOllamaExclusion(t *testing.T) {
	bs := newOllamaTestBillingWithCatalog(t)

	tests := []struct {
		model     string
		hit       string
		wantInput float64
		wantOut   float64
	}{
		// 目录精确命中：gpt-5.4 本尊走目录价卡。
		{"gpt-5.4", "catalog-exact", 2.5e-6, 1.5e-5},
		// 目录无 gpt-4o 条目：经 OpenAI 链 catch-all 落 DefaultTestModel 目录卡 ——
		// 该 catch-all 对真实 OpenAI 名必须保持可达。
		{"gpt-4o", "openai-catch-all", 2.5e-6, 1.5e-5},
		// TokenKey GPT-5.5 price.
		{"gpt-5.5", "TokenKey GPT-5.5", 5e-6, 3e-5},
	}

	for _, tt := range tests {
		t.Run(tt.model, func(t *testing.T) {
			pricing, err := bs.getModelPricingAt(tt.model, ollamaPricingAt)
			require.NoError(t, err, "model %s (hit %s)", tt.model, tt.hit)
			require.NotNil(t, pricing)
			require.InDelta(t, tt.wantInput, pricing.InputPricePerToken, 1e-12,
				"model %s (hit %s) input price must stay on the OpenAI chain", tt.model, tt.hit)
			require.InDelta(t, tt.wantOut, pricing.OutputPricePerToken, 1e-12,
				"model %s (hit %s) output price must stay on the OpenAI chain", tt.model, tt.hit)
		})
	}
}

func TestGetModelPricing_GptOssExclusionNarrowedToColonNamespace(t *testing.T) {
	bs := newOllamaTestBillingWithCatalog(t)

	t.Run("ollama colon names still on ollama cards", func(t *testing.T) {
		tests := []struct {
			model     string
			wantInput float64
			wantOut   float64
		}{
			{"gpt-oss:120b", 0.15e-6, 0.60e-6},
			{"gpt-oss:20b", 0.07e-6, 0.30e-6},
			{"gpt-oss:120b-cloud", 0.15e-6, 0.60e-6},
		}
		for _, tt := range tests {
			t.Run(tt.model, func(t *testing.T) {
				// The tagged model has its own explicit catalog entry.
				require.NotNil(t, bs.pricingService.GetIdentifiedModelPricing(tt.model),
					"colon-form gpt-oss must resolve its exact price card")
				pricing, err := bs.getModelPricingAt(tt.model, ollamaPricingAt)
				require.NoError(t, err)
				require.NotNil(t, pricing)
				require.InDelta(t, tt.wantInput, pricing.InputPricePerToken, 1e-12,
					"model %s must bill at its ollama card", tt.model)
				require.InDelta(t, tt.wantOut, pricing.OutputPricePerToken, 1e-12,
					"model %s must bill at its ollama card", tt.model)
			})
		}
	})

	t.Run("hyphen form back on the OpenAI chain", func(t *testing.T) {
		const antigravityModel = "gpt-oss-120b-medium"
		// PricingService 层直接命中 OpenAI 链 catch-all 的 gpt-5.4 目录卡。
		ps := bs.pricingService.GetModelPricing(antigravityModel)
		require.NotNil(t, ps, "hyphen-form name must re-enter the OpenAI fallback chain")
		require.InDelta(t, 2.5e-6, ps.InputCostPerToken, 1e-12)
		require.InDelta(t, 1.5e-5, ps.OutputCostPerToken, 1e-12)

		pricing, err := bs.getModelPricingAt(antigravityModel, ollamaPricingAt)
		require.NoError(t, err)
		require.NotNil(t, pricing)
		require.InDelta(t, 2.5e-6, pricing.InputPricePerToken, 1e-12,
			"antigravity hyphen-form name must resolve via the OpenAI catch-all (gpt-5.4), not fail open")
		require.InDelta(t, 1.5e-5, pricing.OutputPricePerToken, 1e-12,
			"antigravity hyphen-form name must resolve via the OpenAI catch-all (gpt-5.4), not fail open")
	})
}

func TestOllamaTaggedGPTFamilyFallbackAtSaveAndRequest(t *testing.T) {
	bs := newOllamaTestBillingWithCatalog(t)
	resolver := NewModelPricingResolver(nil, bs)
	for _, model := range []string{"gpt-oss:latest", "gpt-oss:999b", "gpt-oss-safeguard:20b"} {
		t.Run(model, func(t *testing.T) {
			price, err := bs.getModelPricingAt(model, ollamaPricingAt)
			require.NoError(t, err)
			require.InDelta(t, 2.5e-6, price.InputPricePerToken, 1e-12)
			require.InDelta(t, 15e-6, price.OutputPricePerToken, 1e-12)
			account := &Account{Platform: PlatformOllamaCloud, Type: AccountTypeAPIKey,
				Credentials: map[string]any{"model_mapping": map[string]any{"client": model}}}
			require.NoError(t, validateOllamaCloudAccountModelPricingGate(bs, account))
			require.False(t, ollamaCloudModelUnpricedForBilling(context.Background(), resolver, model))
		})
	}

	// 剥 tag 后精确命中目录的名字仍按基础模型定价。
	pricing, err := bs.getModelPricingAt("gpt-5.4:latest", ollamaPricingAt)
	require.NoError(t, err)
	require.InDelta(t, 2.5e-6, pricing.InputPricePerToken, 1e-12)

	// 带 tag 的 ollama 价卡精确键与无 tag 的 Antigravity 连字符形态不受影响。
	pricing, err = bs.getModelPricingAt("gpt-oss:20b", ollamaPricingAt)
	require.NoError(t, err)
	require.InDelta(t, 0.07e-6, pricing.InputPricePerToken, 1e-12)
	_, err = bs.getModelPricingAt("gpt-oss-120b-medium", ollamaPricingAt)
	require.NoError(t, err)
}

// TestGetModelPricing_OllamaCloudTaggedModelsIgnoreEmptyBaseNameCatalogEntries 回归：
// "qwen3.5:397b" / "gemma4:31b" 整段带 ":"，extractBaseName 剥光后基名为空串；真实
// LiteLLM 目录里 "ollama/llama2:13b"（$0）、"openrouter/openai/o3:batch" 等条目的基名
// 同样为空。模糊匹配不得让空基名互相命中，否则这两个模型按 map 遍历顺序随机落到
// $0 等错误价卡，fallbackPrices 的 ollama 价卡成为死代码。
func TestGetModelPricing_OllamaCloudTaggedModelsIgnoreEmptyBaseNameCatalogEntries(t *testing.T) {
	catalog := `{
		"ollama/llama2:13b": {"input_cost_per_token": 0.0, "output_cost_per_token": 0.0, "litellm_provider": "ollama", "mode": "chat"},
		"ollama/llama3:8b": {"input_cost_per_token": 0.0, "output_cost_per_token": 0.0, "litellm_provider": "ollama", "mode": "chat"},
		"openrouter/thinkingmachines/inkling:free": {"input_cost_per_token": 0.0, "output_cost_per_token": 0.0, "litellm_provider": "openrouter", "mode": "chat"},
		"openrouter/openai/o3:batch": {"input_cost_per_token": 1e-06, "output_cost_per_token": 4e-06, "litellm_provider": "openrouter", "mode": "chat"}
	}`
	bs := NewBillingService(&config.Config{}, newStubPricingServiceFromJSON(t, catalog))

	for _, model := range []string{"qwen3.5:397b", "gemma4:31b"} {
		t.Run(model, func(t *testing.T) {
			require.Nil(t, bs.pricingService.GetModelPricing(model))
			_, err := bs.getModelPricingAt(model, ollamaPricingAt)
			require.ErrorIs(t, err, ErrModelPricingUnavailable)
		})
	}
}
