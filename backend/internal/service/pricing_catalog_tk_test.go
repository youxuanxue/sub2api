//go:build unit

package service

// US-028 service-level coverage for PricingCatalogService.
// The handler tests (backend/internal/handler/us028_*) cover the HTTP contract;
// these tests cover registry projections and snapshot caching that the handler
// can't see through its interface seam.

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"sort"
	"testing"
	"time"

	newapiconstant "github.com/QuantumNous/new-api/constant"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// Fixture uses servable claude/gpt IDs (claude-opus-4-6, gpt-5.4) so the
// public-catalog support filter (pricing_catalog_supported_models_tk.go)
// keeps them — the parser test validates parsing mechanics, not the filter.
const litellmFixtureJSON = `{
  "sample_spec": {"input_cost_per_token": 1.0},
  "claude-opus-4-6": {
    "input_cost_per_token": 0.000003,
    "output_cost_per_token": 0.000015,
    "cache_read_input_token_cost": 0.0000003,
    "cache_creation_input_token_cost": 0.00000375,
    "litellm_provider": "anthropic",
    "max_input_tokens": 200000,
    "max_output_tokens": 64000,
    "supports_vision": true,
    "supports_tool_choice": true,
    "supports_prompt_caching": true
  },
  "gpt-5.4": {
    "input_cost_per_token": 0.00000015,
    "output_cost_per_token": 0.0000006,
    "litellm_provider": "openai",
    "max_input_tokens": 128000,
    "max_output_tokens": 16384,
    "supports_function_calling": true,
    "supports_vision": true
  },
	  "broken-no-prices": {
	    "litellm_provider": "noprice"
	  },
	  "chat-image-input-only": {
	    "output_cost_per_image": 0.00012,
	    "mode": "chat",
	    "litellm_provider": "vertex_ai-language-models"
	  }
}`

func TestPricingCatalogService_ParsesLiteLLMShape(t *testing.T) {
	ts := time.Date(2026, 4, 22, 10, 0, 0, 0, time.UTC)
	// Test the pure parser directly: BuildPublicCatalog additionally fill-merges
	// the always-on TK pricing overlay (applyCatalogOverlayPricingFromSnapshot), which would
	// add ~24 unrelated overlay models here. buildCatalogFromBytes is exactly the
	// parse-mechanics seam these assertions target.
	resp := buildCatalogFromBytes([]byte(litellmFixtureJSON), ts)
	require.NotNil(t, resp)
	assert.Equal(t, "list", resp.Object)
	assert.Equal(t, ts, resp.UpdatedAt, "updated_at must reflect source mtime")

	// sample_spec is filtered out; no-price and chat image-input-only rows are dropped.
	require.Len(t, resp.Data, 2, "expected 2 valid token-priced entries")

	// Sorted alphabetically by model_id, so claude- < gpt-.
	claude := resp.Data[0]
	assert.Equal(t, "claude-opus-4-6", claude.ModelID)
	assert.Equal(t, "anthropic", claude.Vendor)
	assert.Equal(t, "USD", claude.Pricing.Currency)
	// per-token (3e-6) * 1000 == 0.003 per 1k.
	assert.InDelta(t, 0.003, claude.Pricing.InputPer1KTokens, 1e-9)
	assert.InDelta(t, 0.015, claude.Pricing.OutputPer1KTokens, 1e-9)
	assert.InDelta(t, 0.0003, claude.Pricing.CacheReadPer1K, 1e-9)
	assert.InDelta(t, 0.00375, claude.Pricing.CacheWritePer1K, 1e-9)
	assert.Equal(t, 200000, claude.ContextWindow)
	assert.Equal(t, 64000, claude.MaxOutputTokens)
	assert.ElementsMatch(t, []string{"vision", "tool_use", "prompt_caching"}, claude.Capabilities)

	gpt := resp.Data[1]
	assert.Equal(t, "gpt-5.4", gpt.ModelID)
	assert.Equal(t, "openai", gpt.Vendor)
	// supports_function_calling alone also yields tool_use.
	assert.Contains(t, gpt.Capabilities, "tool_use")
	assert.Contains(t, gpt.Capabilities, "vision")
}

// TestPublicCatalog_SurfacesMediaUnits pins the batch-2 media surfacing: an
// image_generation entry (output_cost_per_image) and a video_generation entry
// (output_cost_per_second) — both with NO token price — must appear with their
// billing_mode + per-unit price instead of being dropped by the old token-only
// guard. This is the data the /pricing page and Studio render as "$0.04 /image"
// and "$0.40 /s" on the /pricing page and Studio media surfaces.
func TestPublicCatalog_SurfacesMediaUnits(t *testing.T) {
	const fixture = `{
	  "imagen-4.0-generate-001": {"output_cost_per_image":0.04,"mode":"image_generation","litellm_provider":"vertex_ai"},
	  "veo-3.1-generate-001":    {"output_cost_per_second":0.4,"mode":"video_generation","litellm_provider":"vertex_ai"},
	  "legacy-image-no-mode":    {"output_cost_per_image":0.02,"litellm_provider":"vertex_ai"}
	}`
	resp := buildCatalogFromBytes([]byte(fixture), time.Date(2026, 6, 13, 0, 0, 0, 0, time.UTC))
	require.NotNil(t, resp)
	byID := make(map[string]PublicCatalogModel, len(resp.Data))
	for _, m := range resp.Data {
		byID[m.ModelID] = m
	}

	img, ok := byID["imagen-4.0-generate-001"]
	require.True(t, ok, "image model must surface (not dropped by the token-only guard)")
	assert.Equal(t, "image", img.Pricing.BillingMode)
	assert.InDelta(t, 0.04, img.Pricing.OutputCostPerImage, 1e-9)
	assert.Zero(t, img.Pricing.OutputCostPerSecond)
	assert.Zero(t, img.Pricing.InputPer1KTokens, "media has no token price")

	vid, ok := byID["veo-3.1-generate-001"]
	require.True(t, ok, "video model must surface")
	assert.Equal(t, "video", vid.Pricing.BillingMode)
	assert.InDelta(t, 0.4, vid.Pricing.OutputCostPerSecond, 1e-9)
	assert.Zero(t, vid.Pricing.OutputCostPerImage)

	legacy, ok := byID["legacy-image-no-mode"]
	require.True(t, ok, "pure media rows without mode keep the backwards-compatible media fallback")
	assert.Equal(t, "image", legacy.Pricing.BillingMode)
	assert.InDelta(t, 0.02, legacy.Pricing.OutputCostPerImage, 1e-9)
}

func TestPublicCatalog_SurfacesEmbeddingBillingMode(t *testing.T) {
	const fixture = `{
	  "bge-large-en": {
	    "input_cost_per_token": 7.462686567164179e-08,
	    "mode": "embedding",
	    "litellm_provider": "wenxin"
	  }
	}`
	resp := buildCatalogFromBytes([]byte(fixture), time.Date(2026, 8, 10, 0, 0, 0, 0, time.UTC))
	require.NotNil(t, resp)
	require.Len(t, resp.Data, 1)
	row := resp.Data[0]
	assert.Equal(t, "bge-large-en", row.ModelID)
	assert.Equal(t, "wenxin", row.Vendor)
	assert.Equal(t, "embedding", row.Pricing.BillingMode)
	assert.Greater(t, row.Pricing.InputPer1KTokens, 0.0)
}

func TestPublicCatalog_EmbeddingsFollowManifestDisplayIntent(t *testing.T) {
	t.Parallel()
	catalog := &PricingCatalogService{}
	full := catalog.BuildPublicCatalog(context.Background())
	require.NotNil(t, full)
	public := FilterPublicCatalogToServable(full)
	require.NotNil(t, public)

	var manifest tkServedModelsManifestFile
	require.NoError(t, json.Unmarshal(tkServedModelsManifestRaw, &manifest))
	registry := loadTKPricingOverlay()
	want := make(map[string]bool)
	for id, intent := range manifest.Entries {
		price := registry[id]
		if price == nil || price.Mode != "embedding" {
			continue
		}
		// Hiding a card must not remove the model's settlement or account path.
		require.True(t, catalog.IsModelPriced(id, PlatformNewAPI), id)
		if intent.Display {
			want[id] = true
		}
	}
	require.NotEmpty(t, want)
	got := make(map[string]bool)
	for _, model := range public.Data {
		if model.Pricing.BillingMode != "embedding" {
			continue
		}
		got[model.ModelID] = true
		require.True(t, want[model.ModelID], "unselected vector model: %s", model.ModelID)
		price := registry[model.ModelID]
		require.NotNil(t, price)
		assert.Equal(t, price.LiteLLMProvider, model.Vendor)
		assert.Greater(t, model.Pricing.InputPer1KTokens, 0.0)
		assert.Zero(t, model.Pricing.OutputPer1KTokens)
		assert.Equal(t, price.SupportsVision, slices.Contains(model.Capabilities, "vision"))
	}
	assert.Equal(t, want, got, "public vector cards must match the manifest display selection")

	// Native Gemini/Vertex floors and unreviewed multimodal rows may still be
	// priced or callable, but must not expand the public vector selection.
	for id, price := range registry {
		if price.Mode == "embedding" && !want[id] {
			assert.NotContains(t, got, id)
		}
	}
}

func TestPublicCatalog_EmbeddingFilterDoesNotMutateSettlementCatalog(t *testing.T) {
	t.Parallel()
	full := &PublicCatalogResponse{Data: []PublicCatalogModel{
		{ModelID: "gemini-embedding-001", Vendor: "vertex_ai-embedding-models", Pricing: PublicCatalogPricing{BillingMode: "embedding"}},
		{ModelID: "multimodal-embedding-v1", Vendor: "dashscope", Pricing: PublicCatalogPricing{BillingMode: "embedding"}},
	}}
	public := FilterPublicCatalogToServable(full)
	assert.Empty(t, public.Data)
	assert.Len(t, full.Data, 2, "presentation filtering must preserve the caller's full pricing catalog")
}

func TestPublicCatalog_ChatRowsWithImageCostsStayTokenCatalogRows(t *testing.T) {
	const fixture = `{
	  "gemini-3.1-pro-low": {
	    "input_cost_per_token":0.000002,
	    "output_cost_per_token":0.000012,
	    "output_cost_per_image":0.00012,
	    "mode":"chat",
	    "litellm_provider":"vertex_ai-language-models"
	  }
	}`
	resp := buildCatalogFromBytes([]byte(fixture), time.Date(2026, 7, 2, 0, 0, 0, 0, time.UTC))
	require.NotNil(t, resp)
	require.Len(t, resp.Data, 1)

	row := resp.Data[0]
	assert.Equal(t, "gemini-3.1-pro-low", row.ModelID)
	assert.Empty(t, row.Pricing.BillingMode, "chat rows must not become Studio media membership")
	assert.Zero(t, row.Pricing.OutputCostPerImage, "per-image fields on chat rows are not media output prices")
	assert.InDelta(t, 0.002, row.Pricing.InputPer1KTokens, 1e-12)
	assert.InDelta(t, 0.012, row.Pricing.OutputPer1KTokens, 1e-12)
}

func TestUS043_PublicCatalogSurfacesImageTokenSettlementDimensions(t *testing.T) {
	inputToken := 1e-5
	outputToken := 4e-5
	entry := catalogRichEntry{
		Mode:                    "image_generation",
		LiteLLMProvider:         "openai",
		InputCostPerImageToken:  &inputToken,
		OutputCostPerImageToken: &outputToken,
	}

	row := catalogModelFromEntry("gpt-image-1", &entry)
	assert.Equal(t, "image", row.Pricing.BillingMode)
	assert.InDelta(t, inputToken, row.Pricing.InputCostPerImageToken, 1e-15)
	assert.InDelta(t, outputToken, row.Pricing.OutputCostPerImageToken, 1e-15)
	assert.Zero(t, row.Pricing.OutputCostPerImage)
}

// TestPricingCatalogService_AppliesTKOverlayPricing pins the complete-registry
// projection: registry-only rows surface and an external non-zero price cannot
// override the active billing owner in public catalog / Your-Menu display.
func TestPricingCatalogService_AppliesTKOverlayPricing(t *testing.T) {
	// Healthy source: one base model + deepseek-v4-flash at a deliberately absurd
	// price so the assertion proves the registry wins over provider evidence.

	s := &PricingCatalogService{}

	resp := s.BuildPublicCatalog(context.Background())
	require.NotNil(t, resp)
	byID := make(map[string]PublicCatalogModel, len(resp.Data))
	for _, m := range resp.Data {
		byID[m.ModelID] = m
	}

	// Canonical Opus 5 source metadata and price surface under the unified
	// anthropic vendor; Kiro is a serving owner, not a public vendor.
	opus5, ok := byID["claude-opus-5"]
	require.True(t, ok, "officially priced Claude Opus 5 must surface from the canonical source")
	assert.InDelta(t, 0.005, opus5.Pricing.InputPer1KTokens, 1e-12)
	assert.InDelta(t, 0.025, opus5.Pricing.OutputPer1KTokens, 1e-12)
	assert.InDelta(t, 0.0005, opus5.Pricing.CacheReadPer1K, 1e-12)
	assert.InDelta(t, 0.00625, opus5.Pricing.CacheWritePer1K, 1e-12)
	assert.Equal(t, 1_000_000, opus5.ContextWindow)
	assert.Equal(t, 128_000, opus5.MaxOutputTokens)
	assert.Equal(t, "anthropic", opus5.Vendor)
	assert.ElementsMatch(t, []string{"vision", "tool_use", "prompt_caching", "reasoning", "response_schema", "pdf_input"}, opus5.Capabilities)

	cnyPer1K := func(cny float64) float64 {
		return tkCNYPerMTokToUSDPerToken(cny) * 1_000
	}

	pro, ok := byID["deepseek-v4-pro"]
	require.True(t, ok, "overlay-only deepseek-v4-pro must surface in catalog")
	assert.InDelta(t, tkCNYPerMTokToUSDPerToken(4.5)*1000*tkOfficialListBaseTaxMultiplier(), pro.Pricing.InputPer1KTokens, 1e-12, "deepseek-v4-pro input = overlay official × base tax")
	assert.InDelta(t, tkCNYPerMTokToUSDPerToken(13.5)*1000*tkOfficialListBaseTaxMultiplier(), pro.Pricing.OutputPer1KTokens, 1e-12, "deepseek-v4-pro output = overlay official × base tax")
	assert.InDelta(t, tkCNYPerMTokToUSDPerToken(0.15)*1000*tkOfficialListBaseTaxMultiplier(), pro.Pricing.CacheReadPer1K, 1e-12)
	assert.Equal(t, 1_000_000, pro.ContextWindow)
	assert.Equal(t, 384_000, pro.MaxOutputTokens)
	require.NotNil(t, pro.Pricing.PeakValley)
	assert.InDelta(t, tkCNYPerMTokToUSDPerToken(9)*1000*tkOfficialListBaseTaxMultiplier(), pro.Pricing.PeakValley.InputPer1KTokens, 1e-12)
	_, ok = byID["doubao-seed-2-0-pro-260215"]
	assert.True(t, ok, "doubao overlay model must surface")
	glm52, ok := byID["glm-5.2"]
	require.True(t, ok, "BigModel GLM overlay model must surface")
	assert.Equal(t, PlatformNewAPI, inferPlatformFromVendor(glm52.Vendor), "zhipu provider must classify as newapi")
	assert.InDelta(t, cnyPer1K(8)*tkOfficialListBaseTaxMultiplier(), glm52.Pricing.InputPer1KTokens, 1e-12)
	assert.InDelta(t, cnyPer1K(28)*tkOfficialListBaseTaxMultiplier(), glm52.Pricing.OutputPer1KTokens, 1e-12)
	assert.InDelta(t, cnyPer1K(2)*tkOfficialListBaseTaxMultiplier(), glm52.Pricing.CacheReadPer1K, 1e-12)

	veo, ok := byID["veo-3.1-generate-001"]
	require.True(t, ok, "Veo overlay media row must surface in catalog")
	assert.Equal(t, "video", veo.Pricing.BillingMode)
	assert.NotEmpty(t, veo.Pricing.VideoPriceTiers)
	minVeo, ok := tkVideoMinUnitPriceUSD("veo-3.1-generate-001")
	require.True(t, ok)
	assert.InDelta(t, minVeo, veo.Pricing.OutputCostPerSecond, 1e-12, "catalog floor = overlay min tier")
	grokImage, ok := byID["grok-imagine-image"]
	require.True(t, ok, "Grok image overlay media row must surface in catalog")
	assert.Equal(t, "image", grokImage.Pricing.BillingMode)
	assert.InDelta(t, 0.02, grokImage.Pricing.OutputCostPerImage, 1e-12)
	grokVideo, ok := byID["grok-imagine-video"]
	require.True(t, ok, "Grok video overlay media row must surface in catalog")
	assert.Equal(t, "video", grokVideo.Pricing.BillingMode)
	assert.NotEmpty(t, grokVideo.Pricing.VideoPriceTiers)
	minGrok, ok := tkVideoMinUnitPriceUSD("grok-imagine-video")
	require.True(t, ok)
	assert.InDelta(t, minGrok, grokVideo.Pricing.OutputCostPerSecond, 1e-12, "catalog floor = overlay min tier")

	filtered := FilterPublicCatalogToServable(resp)
	require.NotNil(t, filtered)
	filteredByID := make(map[string]PublicCatalogModel, len(filtered.Data))
	for _, m := range filtered.Data {
		filteredByID[m.ModelID] = m
	}
	require.NotContains(t, filteredByID, "veo-3.1-generate-001", "2026-11-16: Vertex pool unschedulable; Veo withdrawn from public catalog")
	if isCatalogModelRecommended("grok-imagine-image") {
		require.Contains(t, filteredByID, "grok-imagine-image", "paid-gate-proven Grok image must remain in public pricing")
	} else {
		require.NotContains(t, filteredByID, "grok-imagine-image",
			"operator recommendation hide removes unschedulable Grok from public pricing")
	}
	if isCatalogModelRecommended("grok-imagine-video") {
		require.Contains(t, filteredByID, "grok-imagine-video", "paid-gate-proven Grok video must remain in public pricing")
	} else {
		require.NotContains(t, filteredByID, "grok-imagine-video",
			"operator recommendation hide removes unschedulable Grok from public pricing")
	}
	require.Contains(t, filteredByID, "claude-opus-5", "Kiro-proven Opus 5 must remain in public pricing")

	// Complete registry: a model present in both sources keeps the REGISTRY price.
	flash, ok := byID["deepseek-v4-flash"]
	require.True(t, ok)
	registryFlash := loadTKPricingOverlay()["deepseek-v4-flash"]
	require.NotNil(t, registryFlash)
	assert.InDelta(t, registryFlash.InputCostPerToken*1000*tkOfficialListBaseTaxMultiplier(), flash.Pricing.InputPer1KTokens, 1e-12,
		"active registry price wins over external non-zero evidence")
}

func TestUS043_CatalogCacheKeysActiveRegistrySnapshot(t *testing.T) {
	tkOverlayMu.Lock()
	previous := tkOverlayEffective
	tkOverlayMu.Unlock()
	t.Cleanup(func() {
		tkOverlayMu.Lock()
		tkOverlayEffective = previous
		tkOverlayMu.Unlock()
	})

	snapshot := func(input float64, digest string) *tkPricingOverlaySnapshot {
		return &tkPricingOverlaySnapshot{
			Models: map[string]*LiteLLMModelPricing{
				"gpt-5.4": {
					InputCostPerToken:  input,
					OutputCostPerToken: input * 4,
					LiteLLMProvider:    "openai",
					Mode:               "chat",
				},
			},
			Metadata: tkPricingRegistrySnapshotMetadata{RegistrySHA256: digest},
		}
	}
	setActive := func(active *tkPricingOverlaySnapshot) {
		tkOverlayMu.Lock()
		tkOverlayEffective = active
		tkOverlayMu.Unlock()
	}

	service := &PricingCatalogService{}

	setActive(snapshot(1e-6, "old"))
	oldCatalog := service.BuildPublicCatalog(context.Background())
	require.Len(t, oldCatalog.Data, 1)
	require.InDelta(t, 0.001, oldCatalog.Data[0].Pricing.InputPer1KTokens, 1e-15)

	setActive(snapshot(2e-6, "new"))
	newCatalog := service.BuildPublicCatalog(context.Background())
	require.Len(t, newCatalog.Data, 1)
	require.InDelta(t, 0.002, newCatalog.Data[0].Pricing.InputPer1KTokens, 1e-15,
		"cache lookup must include active registry snapshot identity, not only source mtime")
}

func TestUS043_CatalogProjectionUsesOneRegistrySnapshot(t *testing.T) {
	maxTokens := 128_000
	intervalInput := 2e-6
	intervalOutput := 8e-6
	oldSnapshot := &tkPricingOverlaySnapshot{
		Models: map[string]*LiteLLMModelPricing{
			"deepseek-v4-flash": {
				InputCostPerToken:  1e-6,
				OutputCostPerToken: 4e-6,
				LiteLLMProvider:    "deepseek",
				Mode:               "chat",
				Intervals: []PricingInterval{{
					MinTokens:   0,
					MaxTokens:   &maxTokens,
					InputPrice:  &intervalInput,
					OutputPrice: &intervalOutput,
				}},
			},
			"veo-3.1-generate-001": {
				LiteLLMProvider:     "gemini",
				Mode:                "video_generation",
				OutputCostPerSecond: 0.1,
				VideoPriceTiers: []PricingVideoTier{{
					Resolution:      VideoBillingResolution720P,
					PerSecond:       0.1,
					DefaultForModel: true,
				}},
			},
		},
		BaseTax: tkOfficialListBaseTaxPolicy{
			Multiplier: 2,
			Rules: []tkOfficialListBaseTaxRule{{
				Provider:      "deepseek",
				ModelContains: []string{"deepseek"},
			}, {
				Provider:      "gemini",
				ModelContains: []string{"veo"},
			}},
		},
		DeepSeekPeakValley: &tkDeepSeekPeakValleyPolicy{
			Timezone:       "Asia/Shanghai",
			PeakMultiplier: 2,
			Windows:        []tkDeepSeekPeakValleyWindow{{Start: "09:00", End: "12:00"}},
			ModelContains:  []string{"deepseek"},
		},
	}

	tkOverlayMu.Lock()
	previous := tkOverlayEffective
	tkOverlayEffective = &tkPricingOverlaySnapshot{
		Models: map[string]*LiteLLMModelPricing{
			"deepseek-v4-flash": {
				InputCostPerToken:  9e-6,
				OutputCostPerToken: 9e-6,
				LiteLLMProvider:    "deepseek",
				Mode:               "chat",
			},
		},
		BaseTax: tkOfficialListBaseTaxPolicy{Multiplier: 1.5},
	}
	tkOverlayMu.Unlock()
	t.Cleanup(func() {
		tkOverlayMu.Lock()
		tkOverlayEffective = previous
		tkOverlayMu.Unlock()
	})

	resp := &PublicCatalogResponse{Data: []PublicCatalogModel{
		{ModelID: "deepseek-v4-flash"},
		{ModelID: "veo-3.1-generate-001", Pricing: PublicCatalogPricing{BillingMode: "video"}},
	}}
	applyCatalogRegistrySnapshot(resp, oldSnapshot)

	byID := make(map[string]PublicCatalogModel, len(resp.Data))
	for _, row := range resp.Data {
		byID[row.ModelID] = row
	}
	deepseek := byID["deepseek-v4-flash"]
	require.InDelta(t, 0.002, deepseek.Pricing.InputPer1KTokens, 1e-15)
	require.Len(t, deepseek.Pricing.Tiers, 1)
	require.InDelta(t, 0.004, deepseek.Pricing.Tiers[0].InputPer1KTokens, 1e-15)
	require.NotNil(t, deepseek.Pricing.PeakValley)
	require.InDelta(t, 0.004, deepseek.Pricing.PeakValley.InputPer1KTokens, 1e-15)
	video := byID["veo-3.1-generate-001"]
	require.Len(t, video.Pricing.VideoPriceTiers, 1)
	require.InDelta(t, 0.2, video.Pricing.VideoPriceTiers[0].PerSecond, 1e-15)
}

func TestUS043_CatalogRejectsCacheWriteFromSupersededSnapshot(t *testing.T) {
	oldSnapshot := &tkPricingOverlaySnapshot{Metadata: tkPricingRegistrySnapshotMetadata{RegistrySHA256: "old"}}
	newSnapshot := &tkPricingOverlaySnapshot{Metadata: tkPricingRegistrySnapshotMetadata{RegistrySHA256: "new"}}
	tkOverlayMu.Lock()
	previous := tkOverlayEffective
	tkOverlayEffective = newSnapshot
	tkOverlayMu.Unlock()
	t.Cleanup(func() {
		tkOverlayMu.Lock()
		tkOverlayEffective = previous
		tkOverlayMu.Unlock()
	})

	service := &PricingCatalogService{}
	stored := service.storeCatalogIfSnapshotCurrent(
		&PublicCatalogResponse{Data: []PublicCatalogModel{{ModelID: "old"}}},
		oldSnapshot,
	)
	require.False(t, stored)
	require.Nil(t, service.cached)
	require.Nil(t, service.cachedTk)

	stored = service.storeCatalogIfSnapshotCurrent(
		&PublicCatalogResponse{Data: []PublicCatalogModel{{ModelID: "new"}}},
		newSnapshot,
	)
	require.True(t, stored)
	require.Equal(t, "new", service.cached.Data[0].ModelID)
	require.Same(t, newSnapshot, service.cachedTk)
}

// TestPricingCatalogService_GLMLitellmMirrorOverriddenByBigModelOverlay pins that
// stale litellm USD guesses for manifest-listed GLM models do not win over the
// BigModel-sourced overlay (prod symptom: glm-5.2 at $1.4/$4.4 per Mtok).
func TestPricingCatalogService_GLMLitellmMirrorOverriddenByBigModelOverlay(t *testing.T) {
	s := &PricingCatalogService{}

	resp := s.BuildPublicCatalog(context.Background())
	require.NotNil(t, resp)
	byID := make(map[string]PublicCatalogModel, len(resp.Data))
	for _, m := range resp.Data {
		byID[m.ModelID] = m
	}
	glm52, ok := byID["glm-5.2"]
	require.True(t, ok)
	cnyPer1K := func(cny float64) float64 {
		return tkCNYPerMTokToUSDPerToken(cny) * 1_000
	}
	assert.InDelta(t, cnyPer1K(8)*tkOfficialListBaseTaxMultiplier(), glm52.Pricing.InputPer1KTokens, 1e-12)
	assert.InDelta(t, cnyPer1K(28)*tkOfficialListBaseTaxMultiplier(), glm52.Pricing.OutputPer1KTokens, 1e-12)
	assert.InDelta(t, cnyPer1K(2)*tkOfficialListBaseTaxMultiplier(), glm52.Pricing.CacheReadPer1K, 1e-12)
}

// TestPricingCatalogService_AttachesOverlayTiers pins that input-token interval
// (阶梯) pricing from tk_pricing_overlay.json is surfaced on Pricing.Tiers of the
// public catalog (the fix for "公开接口拍平丢掉阶梯价"), and that the flat price is
// left untouched as the first-tier base. doubao-seed-2-0-pro-260215 carries a 3-tier
// ladder in the compiled-in overlay.
func TestPricingCatalogService_AttachesOverlayTiers(t *testing.T) {
	s := &PricingCatalogService{}

	resp := s.BuildPublicCatalog(context.Background())
	require.NotNil(t, resp)
	byID := make(map[string]PublicCatalogModel, len(resp.Data))
	for _, m := range resp.Data {
		byID[m.ModelID] = m
	}

	pro, ok := byID["doubao-seed-2-0-pro-260215"]
	require.True(t, ok, "tiered overlay model must surface")
	require.Len(t, pro.Pricing.Tiers, 3, "doubao-seed-2-0-pro carries a 3-tier ladder")

	// tier 1: [0, 32000), per-token ×1000 = per-1k.
	assert.Equal(t, 0, pro.Pricing.Tiers[0].MinTokens)
	require.NotNil(t, pro.Pricing.Tiers[0].MaxTokens)
	assert.Equal(t, 32000, *pro.Pricing.Tiers[0].MaxTokens)
	assert.InDelta(t, 0.000477612*tkOfficialListBaseTaxMultiplier(), pro.Pricing.Tiers[0].InputPer1KTokens, 1e-9)
	assert.InDelta(t, 0.002388060*tkOfficialListBaseTaxMultiplier(), pro.Pricing.Tiers[0].OutputPer1KTokens, 1e-9)

	// top tier is open-ended (MaxTokens nil) and costs more than tier 1.
	assert.Nil(t, pro.Pricing.Tiers[2].MaxTokens, "top tier must be unbounded")
	assert.Greater(t, pro.Pricing.Tiers[2].InputPer1KTokens, pro.Pricing.Tiers[0].InputPer1KTokens)

	// flat price is left as the first-tier base (purely additive — display unchanged).
	assert.InDelta(t, pro.Pricing.Tiers[0].InputPer1KTokens, pro.Pricing.InputPer1KTokens, 1e-9,
		"flat input price must equal first tier (additive change, not a mutation)")

	// flat-priced model has no tiers.
	flat, ok := byID["gpt-5.4"]
	require.True(t, ok)
	assert.Empty(t, flat.Pricing.Tiers, "flat-priced model must not carry tiers")
}

func TestPricingCatalogService_AntigravityConvergedSurfaceSurfaces(t *testing.T) {
	s := &PricingCatalogService{}

	resp := FilterPublicCatalogToServable(s.BuildPublicCatalog(context.Background()))
	require.NotNil(t, resp)
	byID := make(map[string]PublicCatalogModel, len(resp.Data))
	for _, m := range resp.Data {
		byID[m.ModelID] = m
	}

	flash38, ok := byID["gemini-3.8-flash"]
	require.True(t, ok, "converged Google text id must surface")
	// Dual-listed on gemini + antigravity; presentation keeps original vendor.
	assert.NotEqual(t, "", flash38.Vendor)
	flash3, ok := byID["gemini-3-flash"]
	require.True(t, ok, "AG Ultra literal gemini-3-flash must be a public catalog owner, not only a pricing alias")
	assert.InDelta(t, flash38.Pricing.InputPer1KTokens, flash3.Pricing.InputPer1KTokens, 1e-12)
	assert.InDelta(t, flash38.Pricing.OutputPer1KTokens, flash3.Pricing.OutputPer1KTokens, 1e-12)
	img, ok := byID["gemini-3.1-flash-image"]
	require.True(t, ok, "antigravity-exclusive image id must surface")
	assert.Equal(t, "antigravity", img.Vendor)
}

func TestPublicCatalog_ContextWindowAndVisionClaims(t *testing.T) {
	t.Parallel()
	s := &PricingCatalogService{}
	public := FilterPublicCatalogToServable(s.BuildPublicCatalog(context.Background()))
	require.NotNil(t, public)
	byID := make(map[string]PublicCatalogModel, len(public.Data))
	for _, m := range public.Data {
		byID[m.ModelID] = m
	}

	// Official OpenAI GPT-6 model cards advertise a 1,050,000 context window
	// (often marketed as ~1.1M). Public context_window projects max_input_tokens.
	for _, id := range []string{"gpt-6-sol", "gpt-6-luna", "gpt-6-astra"} {
		row, ok := byID[id]
		require.True(t, ok, "%s must be on the public catalog", id)
		require.Equal(t, 1_050_000, row.ContextWindow, "%s public context_window", id)
		require.Contains(t, row.Capabilities, "vision", "%s must claim vision like Sol/Luna peers", id)
	}

	glm, ok := byID["glm-5.3"]
	require.True(t, ok, "glm-5.3 must be on the public catalog")
	require.Equal(t, 1_048_576, glm.ContextWindow)
	require.Equal(t, 131_072, glm.MaxOutputTokens)
	require.NotContains(t, glm.Capabilities, "vision", "glm-5.3 is official text-only")

	qwen, ok := byID["qwen3.8-max"]
	require.True(t, ok, "qwen3.8-max must be on the public catalog")
	require.Equal(t, 1_000_000, qwen.ContextWindow)
	require.Equal(t, 131_072, qwen.MaxOutputTokens)
	require.Contains(t, qwen.Capabilities, "vision")

	mm, ok := byID["minimax-m3.1-flash"]
	require.True(t, ok, "minimax-m3.1-flash must be on the public catalog")
	require.Equal(t, 1_000_000, mm.ContextWindow)
	require.Equal(t, 131_072, mm.MaxOutputTokens)
	require.Contains(t, mm.Capabilities, "vision")
}

func TestPublicCatalog_ManifestDisplayAliasesInheritOwner(t *testing.T) {
	snapshot := loadTKPricingOverlaySnapshot()
	s := &PricingCatalogService{}
	full := s.BuildPublicCatalog(context.Background())
	byID := make(map[string]PublicCatalogModel, len(full.Data))
	for _, row := range full.Data {
		byID[row.ModelID] = row
	}
	for alias, owner := range snapshot.Aliases {
		if !isTkCuratedNewAPIModelDisplayed(alias) {
			assert.NotContains(t, byID, alias, "hidden aliases remain settlement-only")
			continue
		}
		want := byID[owner]
		want.ModelID = alias
		assert.Equal(t, want, byID[alias], "display aliases inherit every decorated owner dimension")
		resolved, ok := s.findCatalogModel(alias)
		require.True(t, ok)
		assert.Equal(t, owner, resolved.ModelID, "display projection preserves canonical price membership")
	}
	public := FilterPublicCatalogToServable(full)
	publicByID := make(map[string]PublicCatalogModel, len(public.Data))
	for _, row := range public.Data {
		publicByID[row.ModelID] = row
	}
	// The official stable name must stay public even though its pricing owner's
	// legacy ID has been withdrawn from recommendations.
	flash, ok := publicByID["deepseek-flash"]
	require.True(t, ok)
	assert.NotContains(t, publicByID, snapshot.Aliases[flash.ModelID])
	assert.Equal(t, "deepseek", flash.Vendor)
	assert.InDelta(t, tkCNYPerMTokToUSDPerToken(1)*1000*tkOfficialListBaseTaxMultiplier(), flash.Pricing.InputPer1KTokens, 1e-12)
	assert.InDelta(t, tkCNYPerMTokToUSDPerToken(4)*1000*tkOfficialListBaseTaxMultiplier(), flash.Pricing.OutputPer1KTokens, 1e-12)
	assert.InDelta(t, tkCNYPerMTokToUSDPerToken(0.02)*1000*tkOfficialListBaseTaxMultiplier(), flash.Pricing.CacheReadPer1K, 1e-12)
	require.NotNil(t, flash.Pricing.PeakValley)
	assert.Equal(t, flash.Pricing.InputPer1KTokens*2, flash.Pricing.PeakValley.InputPer1KTokens)
	assert.Equal(t, flash.Pricing.OutputPer1KTokens*2, flash.Pricing.PeakValley.OutputPer1KTokens)
	assert.Equal(t, flash.Pricing.CacheReadPer1K*2, flash.Pricing.PeakValley.CacheReadPer1K)
	assert.Contains(t, flash.Capabilities, "vision")
}

// TestPricingCatalogService_ZeroPlaceholderRowGetsOverlayPrice verifies that an
// unknown-zero source row is replaced by the complete registry row, including
// its catalog metadata.
func TestPricingCatalogService_ZeroPlaceholderRowGetsOverlayPrice(t *testing.T) {
	s := &PricingCatalogService{}

	resp := s.BuildPublicCatalog(context.Background())
	require.NotNil(t, resp)
	byID := make(map[string]PublicCatalogModel, len(resp.Data))
	for _, m := range resp.Data {
		byID[m.ModelID] = m
	}

	pro, ok := byID["deepseek-v4-pro"]
	require.True(t, ok)
	assert.InDelta(t, tkCNYPerMTokToUSDPerToken(4.5)*1000*tkOfficialListBaseTaxMultiplier(), pro.Pricing.InputPer1KTokens, 1e-12,
		"zero placeholder row must display the overlay deepseek-v4-pro price with base tax")
	assert.InDelta(t, tkCNYPerMTokToUSDPerToken(13.5)*1000*tkOfficialListBaseTaxMultiplier(), pro.Pricing.OutputPer1KTokens, 1e-12)
	assert.InDelta(t, tkCNYPerMTokToUSDPerToken(0.15)*1000*tkOfficialListBaseTaxMultiplier(), pro.Pricing.CacheReadPer1K, 1e-12)
	registryPro := loadTKPricingOverlay()["deepseek-v4-pro"]
	require.NotNil(t, registryPro)
	assert.Equal(t, registryPro.MaxInputTokens, pro.ContextWindow, "registry metadata must match the billing snapshot")
	assert.Equal(t, registryPro.MaxOutputTokens, pro.MaxOutputTokens)

	filtered := FilterPublicCatalogToServable(resp)
	require.NotNil(t, filtered)
	for _, m := range filtered.Data {
		if m.ModelID == "deepseek-v4-pro" {
			return
		}
	}
	t.Fatal("manifest-listed deepseek-v4-pro must remain on the public /pricing storefront")
}

// TestPublicCatalog_FiltersUnservableClaudeAndGpt covers the support filter
// (pricing_catalog_supported_models_tk.go): retired/unservable claude + gpt
// rows are pruned, servable ones kept, newapi long-tail rows require
// display=true in tk_served_models.json, and unknown vendors stay hidden until
// a universal platform mapping exists.
func TestPublicCatalog_FiltersUnservableClaudeAndGpt(t *testing.T) {
	anthropicServable := firstRecommendedCatalogIDForTest(t, supportedAnthropicCatalogModels)
	openAIServable := firstRecommendedCatalogIDForTest(t, supportedOpenAICatalogModels)
	geminiServable := firstRecommendedCatalogIDForTest(t, supportedGeminiCatalogModels)
	deepSeekDisplayID := firstManifestDisplayIDForChannelTypeForTest(t, newapiconstant.ChannelTypeDeepSeek)
	fixture := fmt.Sprintf(`{
	  %q: {"input_cost_per_token":0.000005,"output_cost_per_token":0.000025,"litellm_provider":"anthropic"},
	  "claude-not-a-real-id-zzz":  {"input_cost_per_token":0.00000025,"output_cost_per_token":0.00000125,"litellm_provider":"anthropic"},
	  %q: {"input_cost_per_token":0.0000005,"output_cost_per_token":0.000002,"litellm_provider":"openai"},
	  "gpt-not-a-real-id-zzz":     {"input_cost_per_token":0.0000025,"output_cost_per_token":0.00001,"litellm_provider":"openai"},
	  %q: {"input_cost_per_token":0.00000125,"output_cost_per_token":0.00001,"litellm_provider":"vertex_ai-language-models"},
	  %q:                          {"input_cost_per_token":0.0000003,"output_cost_per_token":0.0000011,"litellm_provider":"deepseek"},
	  "deepseek-v3-2-251201":      {"input_cost_per_token":0.0000002,"output_cost_per_token":0.0000004,"litellm_provider":"volcengine"},
	  "glm-4-7-251222":            {"input_cost_per_token":0.0000001,"output_cost_per_token":0.0000001,"litellm_provider":"volcengine"},
	  "glm-4-32b-0414-128k":       {"input_cost_per_token":0.0000001,"output_cost_per_token":0.0000001,"litellm_provider":"zhipu"},
	  "glm-5-turbo":               {"input_cost_per_token":0.0000012,"output_cost_per_token":0.000004,"litellm_provider":"zhipu"},
	  "minimax-m2.7":              {"input_cost_per_token":0.000001,"output_cost_per_token":0.000008,"litellm_provider":"minimax"}
	}`, anthropicServable, openAIServable, geminiServable, deepSeekDisplayID)
	s := catalogFixtureForTest([]byte(fixture))
	// BuildPublicCatalog is the full priced set (also backs IsModelPriced); the
	// public /pricing presentation filter is FilterPublicCatalogToServable.
	full := s.BuildPublicCatalog(context.Background())
	require.NotNil(t, full)
	require.True(t, len(full.Data) >= 8, "BuildPublicCatalog must stay unfiltered (full priced set)")
	resp := FilterPublicCatalogToServable(full)
	require.NotNil(t, resp)

	got := make(map[string]bool, len(resp.Data))
	for _, m := range resp.Data {
		got[m.ModelID] = true
	}
	// Servable claude/gpt kept.
	assert.True(t, got[anthropicServable], "servable claude kept")
	assert.True(t, got[openAIServable], "servable gpt kept")
	// Unknown native ids are priced in the fixture but absent from the SSOT allowlists.
	assert.False(t, got["claude-not-a-real-id-zzz"], "non-allowlisted claude pruned")
	assert.False(t, got["gpt-not-a-real-id-zzz"], "non-allowlisted gpt pruned")
	assert.True(t, got[geminiServable], "gemini SSOT id passes through")
	assert.True(t, got[deepSeekDisplayID], "manifest display=true deepseek kept")
	assert.False(t, got["deepseek-v3-2-251201"], "priced-but-unlisted volcengine residue pruned")
	assert.False(t, got["glm-4-7-251222"], "withdrawn VolcEngine GLM SKU pruned from storefront (serve glm-4.7 via DashScope)")
	assert.False(t, got["glm-4-32b-0414-128k"], "withdrawn GLM SKU pruned from storefront")
	assert.False(t, got["glm-5-turbo"], "removed direct-only GLM SKU hidden from storefront")
	assert.False(t, got["minimax-m2.7"], "unmapped vendor hidden until universal mapping exists")
}

func TestPublicCatalog_RetiredNativeIDsRequireAnotherDeclaredSupply(t *testing.T) {
	t.Parallel()
	// Settlement may still price retired ids; public FilterPublicCatalogToServable
	// must not advertise them once they leave the OpenAI allowlist.
	fixture := `{
	  "gpt-5.2": {"input_cost_per_token":0.000001,"output_cost_per_token":0.000002,"litellm_provider":"openai"},
	  "gpt-5.2-codex": {"input_cost_per_token":0.000001,"output_cost_per_token":0.000002,"litellm_provider":"openai"},
	  "gpt-5.2-pro": {"input_cost_per_token":0.000001,"output_cost_per_token":0.000002,"litellm_provider":"openai"},
	  "gpt-5.4": {"input_cost_per_token":0.000001,"output_cost_per_token":0.000002,"litellm_provider":"openai"},
	  "gpt-5.4-mini": {"input_cost_per_token":0.000001,"output_cost_per_token":0.000002,"litellm_provider":"openai"},
	  "gpt-5.5": {"input_cost_per_token":0.000001,"output_cost_per_token":0.000002,"litellm_provider":"openai"},
	  "gpt-5.6-terra": {"input_cost_per_token":0.000001,"output_cost_per_token":0.000002,"litellm_provider":"openai"},
	  "gpt-5.6-luna": {"input_cost_per_token":0.000001,"output_cost_per_token":0.000002,"litellm_provider":"openai"}
	}`
	s := catalogFixtureForTest([]byte(fixture))
	full := s.BuildPublicCatalog(context.Background())
	require.NotNil(t, full)
	public := FilterPublicCatalogToServable(full)
	require.NotNil(t, public)
	got := make(map[string]bool, len(public.Data))
	for _, m := range public.Data {
		got[m.ModelID] = true
	}
	for _, retired := range []string{"gpt-5.2", "gpt-5.2-codex", "gpt-5.2-pro", "gpt-5.4", "gpt-5.4-mini"} {
		_, native := supportedOpenAICatalogModels[retired]
		assert.False(t, native, "retired IDs must not return to the native OpenAI pool")
		assert.False(t, got[retired], "retired native id %q must not be displayed", retired)
	}
	assert.False(t, got["gpt-5.5"], "operator display=false hides gpt-5.5")
	assert.True(t, s.IsModelPriced("gpt-5.5", PlatformOpenAI), "display withdrawal preserves settlement pricing")
	assert.True(t, got["gpt-5.6-terra"], "terra remains public")
	assert.True(t, got["gpt-5.6-luna"], "luna remains public")
}

func TestPublicCatalog_PublishesGPT6TerraAndGrok47(t *testing.T) {
	t.Parallel()
	s := &PricingCatalogService{}
	public := FilterPublicCatalogToServable(s.BuildPublicCatalog(context.Background()))
	require.NotNil(t, public)
	got := make(map[string]bool, len(public.Data))
	for _, m := range public.Data {
		got[m.ModelID] = true
	}
	require.True(t, got["gpt-6-terra"], "gpt-6-terra must appear on the public catalog")
	require.True(t, got["gpt-6.1-terra"], "gpt-6.1-terra must appear on the public catalog")
	require.True(t, got["gpt-6.2-sol"], "gpt-6.2-sol must appear on the public catalog")
	require.True(t, got["gpt-6.2-astra"], "gpt-6.2-astra must appear on the public catalog")
	require.True(t, got["grok-4.7"], "grok-4.7 must appear on the public catalog")
	require.True(t, isPublicCatalogModelSupported("openai", "gpt-6-terra"))
	require.True(t, isPublicCatalogModelSupported("openai", "gpt-6.1-terra"))
	require.True(t, isPublicCatalogModelSupported("openai", "gpt-6.2-sol"))
	require.True(t, isPublicCatalogModelSupported("openai", "gpt-6.2-astra"))
	require.True(t, isPublicCatalogModelSupported("xai", "grok-4.7"))

	openaiFloor := openAICanonicalAccountModelMappingFloor(context.Background(), nil, nil)
	require.Equal(t, "gpt-6.1-terra", openaiFloor["gpt-6-terra"])
	require.Equal(t, "gpt-6.1-terra", openaiFloor["gpt-6.1-terra"])
	require.Equal(t, "gpt-6.2-sol", openaiFloor["gpt-6.2-sol"])
	require.Equal(t, "gpt-6.2-astra", openaiFloor["gpt-6.2-astra"])
	grokFloor := grokAccountModelMappingFloor(context.Background(), nil, nil)
	require.Equal(t, "grok-4.7", grokFloor["grok-4.7"])
}

func TestPublicCatalog_HidesLegacyTokenPlanAliasesButKeepsPricing(t *testing.T) {
	t.Parallel()
	s := &PricingCatalogService{}
	full := s.BuildPublicCatalog(context.Background())
	require.NotNil(t, full)
	public := FilterPublicCatalogToServable(full)
	require.NotNil(t, public)
	visible := make(map[string]bool, len(public.Data))
	for _, model := range public.Data {
		visible[model.ModelID] = true
	}
	for alias, owner := range newAPIAliTokenPlanModelAliases() {
		assert.True(t, s.IsModelPriced(alias, PlatformNewAPI), "public alias %s stays priced via overlay owner %s", alias, owner)
		assert.Equal(t, isTkCuratedNewAPIModelDisplayed(alias), visible[alias], "scoped alias %s follows shared catalog display intent", alias)
		if isTkCuratedNewAPIModelDisplayed(owner) {
			assert.True(t, visible[owner], "displayed owner %s remains public", owner)
		} else {
			assert.False(t, visible[owner], "non-displayed upstream id %s stays off the public catalog", owner)
		}
	}
}

func TestPublicCatalog_HidesStaleAliTokenPlanGLMAndShowsHappyHorse(t *testing.T) {
	t.Parallel()
	s := &PricingCatalogService{}
	full := s.BuildPublicCatalog(context.Background())
	require.NotNil(t, full)
	public := FilterPublicCatalogToServable(full)
	require.NotNil(t, public)
	visible := make(map[string]bool, len(public.Data))
	for _, model := range public.Data {
		visible[model.ModelID] = true
	}
	for _, stale := range []string{"glm-4.5", "glm-4.5-air", "glm-4.6", "glm-4.7", "glm-5"} {
		assert.False(t, visible[stale], "stale Ali Token Plan GLM %s must not be advertised", stale)
		assert.False(t, isTkCuratedNewAPIModelDisplayed(stale))
		assert.True(t, s.IsModelPriced(stale, PlatformNewAPI), "stale %s keeps settlement pricing", stale)
	}
	// glm-5.1 was sole-supplied by the Baidu Qianfan Token Plan; that
	// subscription was not renewed (operator decision 2026-10-25), so it is no
	// longer displayable anywhere. It keeps settlement pricing like the stale
	// GLM IDs above, and it still must not reappear on the ch17 PAYG floor.
	assert.False(t, isTkCuratedNewAPIModelDisplayed("glm-5.1"))
	assert.False(t, visible["glm-5.1"], "retired glm-5.1 must not be advertised")
	assert.True(t, s.IsModelPriced("glm-5.1", PlatformNewAPI), "retired glm-5.1 keeps settlement pricing")
	assert.False(t, visible["glm-5.2"], "glm-5.2 stays mapped and is not advertised")
	assert.False(t, isTkCuratedNewAPIModelDisplayed("glm-5.2"))
	assert.True(t, s.IsModelPriced("glm-5.2", PlatformNewAPI), "glm-5.2 keeps settlement pricing")
	assert.False(t, visible["deepseek-v4-flash-0731"], "dated flash snapshot is not advertised")
	assert.True(t, s.IsModelPriced("deepseek-v4-flash-0731", PlatformNewAPI), "dated flash snapshot keeps settlement pricing")
	assert.NotContains(t, tkServedModelsManifestPresetIDsByChannelType(newapiconstant.ChannelTypeAli), "glm-5")
	assert.NotContains(t, tkServedModelsManifestPresetIDsByChannelType(newapiconstant.ChannelTypeAli), "glm-5.1")
	for _, video := range []string{"happyhorse-1.1-t2v", "happyhorse-1.1-i2v", "happyhorse-1.1-r2v"} {
		assert.True(t, visible[video], "%s must be public after Token Plan onboard", video)
		assert.True(t, s.IsModelPriced(video, PlatformNewAPI), "%s must be priced", video)
		assert.True(t, isTkCuratedNewAPIModelDisplayed(video))
	}
}

func firstRecommendedCatalogIDForTest(t *testing.T, m map[string]struct{}) string {
	t.Helper()
	require.NotEmpty(t, m, "SSOT map must be populated for this assertion to be meaningful")
	keys := make([]string, 0, len(m))
	for k := range m {
		if isCatalogModelRecommended(k) {
			keys = append(keys, k)
		}
	}
	require.NotEmpty(t, keys, "SSOT map must contain a recommended catalog sample")
	sort.Strings(keys)
	return keys[0]
}

func firstManifestDisplayIDForChannelTypeForTest(t *testing.T, channelType int) string {
	t.Helper()
	ids := tkServedModelsManifestDisplayPresetIDsByChannelType(channelType)
	require.NotEmpty(t, ids, "channel_type %d must have a display=true manifest sample", channelType)
	sort.Strings(ids)
	return ids[0]
}

// TestIsPublicCatalogModelSupported exercises each branch of the gate by
// reference to its backing SSOT (the supported*CatalogModels maps in
// pricing_catalog_supported_models_tk.go / the served-models manifest), not by
// duplicating their model lists here — populating or refreshing an allowlist
// there must not require a matching edit in this test.
func TestIsPublicCatalogModelSupported(t *testing.T) {
	assertMembership := func(t *testing.T, vendor string, m map[string]struct{}) {
		t.Helper()
		require.NotEmpty(t, m, "SSOT map must be populated for this assertion to be meaningful")
		for id := range m {
			assert.Equal(t, isCatalogModelRecommended(id), isPublicCatalogModelSupported(vendor, id),
				"catalog membership and lifecycle compose for %s/%s", vendor, id)
		}
	}

	t.Run("anthropic membership follows supportedAnthropicCatalogModels", func(t *testing.T) {
		assertMembership(t, "anthropic", supportedAnthropicCatalogModels)
		assert.False(t, isPublicCatalogModelSupported("anthropic", "claude-not-a-real-id-zzz"))
	})

	t.Run("openai membership follows supportedOpenAICatalogModels", func(t *testing.T) {
		assertMembership(t, "openai", supportedOpenAICatalogModels)
		assert.False(t, isPublicCatalogModelSupported("openai", "gpt-not-a-real-id-zzz"))
	})

	t.Run("azure_openai vendor infers the openai platform gate", func(t *testing.T) {
		assertMembership(t, "azure_openai", supportedOpenAICatalogModels)
	})

	t.Run("gemini membership follows supportedGeminiCatalogModels (or passes through when empty)", func(t *testing.T) {
		if len(supportedGeminiCatalogModels) == 0 {
			assert.True(t, isPublicCatalogModelSupported("vertex_ai-language-models", "anything-unprobed"), "empty (unprobed) set must passthrough")
			return
		}
		assertMembership(t, "vertex_ai-language-models", supportedGeminiCatalogModels)
		assert.False(t, isPublicCatalogModelSupported("vertex_ai-language-models", "gemini-not-a-real-id-zzz"))
	})

	t.Run("antigravity membership follows supportedAntigravityCatalogModels (or passes through when empty)", func(t *testing.T) {
		if len(supportedAntigravityCatalogModels) == 0 {
			assert.True(t, isPublicCatalogModelSupported("antigravity", "anything-unprobed"), "empty (unprobed) set must passthrough")
			return
		}
		assertMembership(t, "antigravity", supportedAntigravityCatalogModels)
		assert.False(t, isPublicCatalogModelSupported("antigravity", "claude-not-a-real-id-zzz"))
	})

	t.Run("gemini-3.8-flash is on antigravity catalog after daily-cloudcode live evidence", func(t *testing.T) {
		// Boundary sample, not an owner copy: 2026-09-06 us4 Ultra OAuth
		// listed gemini-3.8-flash-* on daily-cloudcode-pa (paid-tier forward target).
		_, inAG := supportedAntigravityCatalogModels["gemini-3.8-flash"]
		assert.True(t, inAG)
		assert.True(t, isPublicCatalogModelSupported("antigravity", "gemini-3.8-flash"))
	})

	t.Run("gemini-4-argon is published on antigravity after the per-account catalog tier split was explained", func(t *testing.T) {
		// 2026-10-30: fetchAvailableModels on all 17 active AG OAuth accounts
		// split 6/11 -- the advertising 6 serve gemini-4-argon-high with 200 on
		// the daily endpoint, the other 11 advertise "gemini-4-argon-disabled"
		// and return Google's 404, while gemini-3.8-flash-high serves on both
		// tiers. Publication is per-account; the mapping floor reaches only the
		// advertising accounts via targeted activation.
		_, inAG := supportedAntigravityCatalogModels["gemini-4-argon"]
		assert.True(t, inAG)
		assert.True(t, isPublicCatalogModelSupported("antigravity", "gemini-4-argon"))
		assert.False(t, isPublicCatalogModelSupported("gemini", "gemini-4-argon"),
			"native gemini catalog stays off until separate Gemini-platform evidence")
		// The published id is the bare name only. Tier wires stay non-public;
		// TestAntigravityThinkingWireModelsNeverPublic owns that rule, and this
		// asserts publication did not leak one in alongside the bare name.
		for _, wire := range []string{"gemini-4-argon-high", "gemini-4-argon-medium", "gemini-4-argon-low"} {
			_, leaked := supportedAntigravityCatalogModels[wire]
			assert.False(t, leaked, "tier wire %s must not join the public catalog", wire)
		}
		// "disabled" is the literal id the 11 non-advertising accounts list; it
		// is upstream vocabulary, never a TK request surface.
		assert.False(t, isPublicCatalogModelSupported("antigravity", "gemini-4-argon-disabled"))
	})

	t.Run("gemini-4-carbon is published on antigravity at the same wire split as argon", func(t *testing.T) {
		_, inAG := supportedAntigravityCatalogModels["gemini-4-carbon"]
		assert.True(t, inAG)
		assert.True(t, isPublicCatalogModelSupported("antigravity", "gemini-4-carbon"))
		assert.False(t, isPublicCatalogModelSupported("gemini", "gemini-4-carbon"))
		for _, wire := range []string{"gemini-4-carbon-high", "gemini-4-carbon-medium", "gemini-4-carbon-low", "gemini-4-carbon-disabled"} {
			_, leaked := supportedAntigravityCatalogModels[wire]
			assert.False(t, leaked, "tier wire %s must not join the public catalog", wire)
		}
	})

	t.Run("gemini-4-hydrogen is published on antigravity at the standard rate surface", func(t *testing.T) {
		_, inAG := supportedAntigravityCatalogModels["gemini-4-hydrogen"]
		assert.True(t, inAG)
		assert.True(t, isPublicCatalogModelSupported("antigravity", "gemini-4-hydrogen"))
		assert.False(t, isPublicCatalogModelSupported("gemini", "gemini-4-hydrogen"))
		for _, wire := range []string{"gemini-4-hydrogen-low", "gemini-4-hydrogen-medium", "gemini-4-hydrogen-high", "gemini-4-hydrogen-xhigh", "gemini-4-hydrogen-disabled"} {
			_, leaked := supportedAntigravityCatalogModels[wire]
			assert.False(t, leaked, "tier wire %s must not join the public catalog", wire)
		}
	})

	t.Run("gemini-4-neon is published on antigravity at the standard rate surface", func(t *testing.T) {
		_, inAG := supportedAntigravityCatalogModels["gemini-4-neon"]
		assert.True(t, inAG)
		assert.True(t, isPublicCatalogModelSupported("antigravity", "gemini-4-neon"))
		assert.False(t, isPublicCatalogModelSupported("gemini", "gemini-4-neon"))
		for _, wire := range []string{"gemini-4-neon-low", "gemini-4-neon-medium", "gemini-4-neon-high", "gemini-4-neon-xhigh", "gemini-4-neon-disabled"} {
			_, leaked := supportedAntigravityCatalogModels[wire]
			assert.False(t, leaked, "tier wire %s must not join the public catalog", wire)
		}
	})

	t.Run("gemini-helium is published on antigravity at the standard rate surface", func(t *testing.T) {
		_, inAG := supportedAntigravityCatalogModels["gemini-helium"]
		assert.True(t, inAG)
		assert.True(t, isPublicCatalogModelSupported("antigravity", "gemini-helium"))
		assert.False(t, isPublicCatalogModelSupported("gemini", "gemini-helium"))
		for _, wire := range []string{"gemini-helium-low", "gemini-helium-medium", "gemini-helium-high", "gemini-helium-xhigh", "gemini-helium-disabled"} {
			_, leaked := supportedAntigravityCatalogModels[wire]
			assert.False(t, leaked, "tier wire %s must not join the public catalog", wire)
		}
	})

	t.Run("grok allowlist is text-only 4.3/4.5/4.6/4.7", func(t *testing.T) {
		require.Equal(t, []string{"grok-4.3", "grok-4.5", "grok-4.6", "grok-4.7"},
			supportedCatalogModelIDsFromMap(supportedGrokCatalogModels))
		for _, id := range []string{
			"grok-code-fast-1", "grok-code-fast-1-0825", "grok-imagine-image",
			"grok-4.20-0309-reasoning", "grok-latest", "grok-4.7-latest",
		} {
			_, inGrok := supportedGrokCatalogModels[id]
			assert.False(t, inGrok, id)
			assert.False(t, isPublicCatalogModelSupported("xai", id))
		}
	})

	t.Run("grok membership follows supportedGrokCatalogModels (or passes through when empty)", func(t *testing.T) {
		if len(supportedGrokCatalogModels) == 0 {
			assert.True(t, isPublicCatalogModelSupported("xai", "grok-anything-unprobed"), "empty (unprobed) set must passthrough")
			return
		}
		assertMembership(t, "xai", supportedGrokCatalogModels)
		assert.False(t, isPublicCatalogModelSupported("xai", "grok-not-a-real-id-zzz"))
		// openrouter-style "x-ai" alias must resolve to the same grok gate as "xai".
		assertMembership(t, "x-ai", supportedGrokCatalogModels)
	})

	t.Run("dual-listed antigravity+gemini ids share lifecycle under either vendor tag", func(t *testing.T) {
		dual := make(map[string]struct{})
		for id := range supportedAntigravityCatalogModels {
			if _, ok := supportedGeminiCatalogModels[id]; ok {
				dual[id] = struct{}{}
			}
		}
		if len(dual) == 0 {
			t.Skip("no dual-listed id in the current SSOT snapshot")
		}
		assertMembership(t, "antigravity", dual)
		assertMembership(t, "vertex_ai-language-models", dual)
	})

	t.Run("newapi long-tail vendor requires manifest display=true", func(t *testing.T) {
		displayed := firstManifestDisplayIDForChannelTypeForTest(t, newapiconstant.ChannelTypeDeepSeek)
		assert.True(t, isPublicCatalogModelSupported("deepseek", displayed), "owner-derived deepseek model is manifest display=true")
		assert.False(t, isPublicCatalogModelSupported("deepseek", "deepseek-totally-unlisted-zzz"))
	})

	t.Run("qianfan wenxin vendor requires manifest display=true", func(t *testing.T) {
		owner := loadTkServedModelsOwnerProjectionForTest(t)
		for modelID := range owner.listedIDs {
			_, displayed := owner.displayIDs[modelID]
			assert.Equal(t, displayed, isPublicCatalogModelSupported("wenxin", modelID),
				"qianfan catalog visibility follows manifest display intent for %s", modelID)
			assert.Equal(t, displayed, isMePricingModelDisplayed(modelID),
				"user-menu visibility follows manifest display intent for %s", modelID)
		}
		assert.False(t, isPublicCatalogModelSupported("wenxin", "ernie-totally-unlisted-zzz"))
	})

	t.Run("minimax long-tail vendor follows manifest display", func(t *testing.T) {
		assert.Equal(t, isTkCuratedNewAPIModelDisplayed("minimax-m4") && isCatalogModelRecommended("minimax-m4"),
			isPublicCatalogModelSupported("minimax", "minimax-m4"))
		assert.Equal(t, isTkCuratedNewAPIModelDisplayed("minimax-m3.1-flash") && isCatalogModelRecommended("minimax-m3.1-flash"),
			isPublicCatalogModelSupported("minimax", "minimax-m3.1-flash"))
		assert.False(t, isPublicCatalogModelSupported("minimax", "minimax-m3"),
			"withdrawn minimax-m3 id stays off public catalog")
		assert.False(t, isPublicCatalogModelSupported("minimax", "minimax-m2.7"),
			"withdrawn minimax id stays off public catalog")
	})

	t.Run("unmapped vendor stays hidden until a universal platform mapping exists", func(t *testing.T) {
		assert.False(t, isPublicCatalogModelSupported("acme-reseller", "anything"))
		assert.False(t, isPublicCatalogModelSupported("", "anything"))
	})
}

// TestSupportedCatalogModelIDsForPlatform pins that the function returns
// exactly the keys of each platform's SSOT allowlist (no duplicates, no
// omissions) by comparing against the map itself — never by copying its model
// list into this test — so an SSOT refresh never requires editing this file.
// Regression coverage for the 2026-06-20 empty-grok-group bug (grok branch)
// and PR #1265 (antigravity branch): both platforms must actually reach their
// SSOT map, not silently fall back to the empty/unpopulated path.
func TestSupportedCatalogModelIDsForPlatform(t *testing.T) {
	cases := []struct {
		name     string
		platform string
		ssot     map[string]struct{}
	}{
		{"anthropic", PlatformAnthropic, supportedAnthropicCatalogModels},
		{"openai", PlatformOpenAI, supportedOpenAICatalogModels},
		{"antigravity", PlatformAntigravity, supportedAntigravityCatalogModels},
		{"grok", PlatformGrok, supportedGrokCatalogModels},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			require.NotEmpty(t, c.ssot, "SSOT map must be populated for this assertion to be meaningful")
			ids := supportedCatalogModelIDsForPlatform(c.platform)
			require.Len(t, ids, len(c.ssot), "must return exactly one entry per SSOT key (no duplicates/omissions)")
			got := make(map[string]struct{}, len(ids))
			for _, id := range ids {
				got[id] = struct{}{}
			}
			assert.Equal(t, c.ssot, got, "must mirror the platform SSOT map exactly")
		})
	}

	t.Run("unknown platform returns nil", func(t *testing.T) {
		assert.Nil(t, supportedCatalogModelIDsForPlatform("not-a-real-platform"))
	})
}

func TestPricingCatalogService_CachesRegistrySnapshot(t *testing.T) {
	s := NewPricingCatalogService(nil)
	first := s.BuildPublicCatalog(context.Background())
	require.NotEmpty(t, first.Data)
	require.Same(t, first, s.BuildPublicCatalog(context.Background()))
	s.InvalidateCache()
	require.NotSame(t, first, s.BuildPublicCatalog(context.Background()))
}

func TestPricingCatalogService_NilReceiverIsSafe(t *testing.T) {
	var s *PricingCatalogService
	resp := s.BuildPublicCatalog(context.Background())
	require.NotNil(t, resp, "nil receiver must still return a usable empty response")
	assert.Equal(t, "list", resp.Object)
	assert.Empty(t, resp.Data)
}

func TestFilterPublicCatalog_ReattributesAntigravityExclusiveVendor(t *testing.T) {
	// The upstream price mirror carries antigravity-served wire ids under the
	// vertex_ai vendor; without re-attribution the gemini gate (constrained Vertex
	// allowlist) drops them from the public catalog (#1029/#1030 follow-up — same
	// class as the gpt-5.6 display gap, on the antigravity surface).
	in := &PublicCatalogResponse{Object: "list", Data: []PublicCatalogModel{
		{ModelID: "gemini-3.1-flash-image", Vendor: "vertex_ai-language-models"},         // antigravity-exclusive, mirror-vendored
		{ModelID: "gemini-3-pro-image", Vendor: "vertex_ai-language-models"},             // withdrawn 2026-11-16
		{ModelID: "gemini-3.8-flash", Vendor: "vertex_ai-language-models"},               // DUAL-listed (gemini + antigravity)
		{ModelID: "imagen-4.0-generate-001", Vendor: "vertex_ai"},                        // empirically served but withdrawn from recommendations
		{ModelID: "gemini-9-experimental-unlisted", Vendor: "vertex_ai-language-models"}, // in NO allowlist -> dropped
	}}
	out := FilterPublicCatalogToServable(in)
	require.NotNil(t, out)
	byID := map[string]PublicCatalogModel{}
	for _, m := range out.Data {
		byID[m.ModelID] = m
	}

	// antigravity-exclusive, mirror-vendored: survives + re-attributed to antigravity
	m, ok := byID["gemini-3.1-flash-image"]
	require.True(t, ok, "antigravity-exclusive gemini-* must survive the public filter")
	assert.Equal(t, "antigravity", m.Vendor, "re-attributed to antigravity vendor")
	// Gemini Web Pro withdrawn from public catalog (Unsupported model / empty pool)
	_, ok = byID["gemini-3-pro-image"]
	assert.False(t, ok, "gemini-3-pro-image withdrawn from public catalog")
	// dual-listed: survives, vendor NOT changed (genuinely Vertex-served too)
	m, ok = byID["gemini-3.8-flash"]
	require.True(t, ok, "dual-listed gemini survives")
	assert.Equal(t, "vertex_ai-language-models", m.Vendor, "dual-listed keeps gemini vendor")
	// A successful empirical probe cannot override an official withdrawal.
	_, ok = byID["imagen-4.0-generate-001"]
	assert.False(t, ok)
	// vertex_ai model in NO allowlist: still dropped (the gemini gate stays strict)
	_, ok = byID["gemini-9-experimental-unlisted"]
	assert.False(t, ok, "vertex_ai model in no allowlist is still dropped")

	// pure-function unit
	assert.Equal(t, "antigravity", presentationVendorForServable("gemini-3.1-flash-image", "vertex_ai-language-models"))
	assert.Equal(t, "vertex_ai-language-models", presentationVendorForServable("gemini-3.8-flash", "vertex_ai-language-models"))
	assert.Equal(t, "openai", presentationVendorForServable("gpt-5.6-sol", "openai")) // non-antigravity untouched
}
