package service

import (
	"context"
	"testing"

	newapiconstant "github.com/QuantumNous/new-api/constant"
	newapiintegration "github.com/Wei-Shaw/sub2api/internal/integration/newapi"
	"github.com/stretchr/testify/require"
)

func TestNewAPIModelMappingPresetIDsForAliTokenPlanAccount(t *testing.T) {
	t.Parallel()
	account := &Account{
		Platform:    PlatformNewAPI,
		Type:        AccountTypeAPIKey,
		ChannelType: newapiconstant.ChannelTypeAli,
		Credentials: map[string]any{
			"base_url": newapiintegration.AliTokenPlanBaseURL,
		},
	}
	want := newAPIAliTokenPlanModelMappingPresetIDs()
	require.NotEmpty(t, want, "manifest SSOT must expose Ali Token Plan preset ids")
	require.Contains(t, want, "qwen3.6-flash")
	for _, model := range []string{
		"glm-5.2",
		"glm-5.3",
		"happyhorse-1.1-t2v",
		"happyhorse-1.1-i2v",
		"happyhorse-1.1-r2v",
		"qwen-image-3.0-pro",
		"wan3.0-video",
	} {
		require.Contains(t, want, model)
	}
	for _, deepseek := range []string{
		"deepseek-chat",
		"deepseek-flash",
		"deepseek-v4-flash",
		"deepseek-v4-flash-0731",
		"deepseek-v4-pro",
		"deepseek-v4-pro-0813",
		"deepseek-v4.1-flash",
		"deepseek-v4.1-flash-1017",
		"deepseek-v4.1-flash-1214",
	} {
		require.NotContains(t, want, deepseek)
	}
	for _, stale := range []string{"glm-4.5", "glm-4.5-air", "glm-4.6", "glm-4.7", "glm-5", "glm-5.1"} {
		require.NotContains(t, want, stale)
	}
	// PAYG-only ch17 floor ids must not leak into Token Plan override.
	require.NotContains(t, want, "qwen-plus", "withdrawn qwen-plus alias is not a Token Plan preset")
	require.NotContains(t, want, "qwen-max", "withdrawn qwen-max alias is not a Token Plan preset")
	require.Contains(t, want, "qwen4-max", "canonical Ali Plan model is a client mapping key")
	require.Contains(t, want, "qwen4-max-preview", "canonical Ali Plan preview is a client mapping key")
	require.Contains(t, want, "qwen4.0-max", "legacy dotted alias remains a mapping key")
	require.Contains(t, want, "qwen4.0-max-preview", "legacy dotted preview alias remains a mapping key")

	got := NewAPIModelMappingPresetIDsForAccount(account)
	require.Equal(t, want, got)

	mapping, ok := accountModelMappingForAccount(context.Background(), account, nil, nil, nil)
	require.True(t, ok)
	require.Len(t, mapping, len(want))
	require.NotContains(t, mapping, "deepseek-flash")
	require.NotContains(t, mapping, "deepseek-v4-flash")
	require.NotContains(t, mapping, "deepseek-v4-flash-0731")
	require.NotContains(t, mapping, "deepseek-v4-pro-0813")
	require.NotContains(t, mapping, "deepseek-v4.1-flash")
	require.Equal(t, "glm-5.2", mapping["glm-5.2"])
	require.Equal(t, "glm-5.3", mapping["glm-5.3"])
	require.NotContains(t, mapping, "deepseek-v4.1-flash-1017")
	require.NotContains(t, NewAPIModelDisplayIDsForAccount(account), "deepseek-v4.1-flash-1017")
	// Ali Plan delists 1017; settlement still resolves via overlay _aliases → deepseek-v4-flash,
	// while volcengine-agent-plan maps the same client id onto deepseek-v4.1-flash.
	require.True(t, (&PricingCatalogService{}).IsModelPriced("deepseek-v4.1-flash-1017", PlatformNewAPI),
		"overlay _aliases must keep 1017 priced after Ali Plan delist")
	require.True(t, (&PricingCatalogService{}).IsModelPriced("deepseek-v4.1-flash-1214", PlatformNewAPI),
		"overlay _aliases must price 1214 checkpoint")
	require.Equal(t, "deepseek-v4.1-flash", newAPIVolcEngineAgentPlanModelAliases()["deepseek-v4.1-flash-1017"])
	require.Equal(t, "deepseek-v4.1-flash-1214", newAPIVolcEngineAgentPlanModelAliases()["deepseek-v4.1-flash"])

	// PAYG DashScope on the same channel_type must keep the generic ch17 floor.
	payg := &Account{
		Platform:    PlatformNewAPI,
		Type:        AccountTypeAPIKey,
		ChannelType: newapiconstant.ChannelTypeAli,
		Credentials: map[string]any{
			"base_url": "https://dashscope.aliyuncs.com",
		},
	}
	paygMapping, ok := accountModelMappingForAccount(context.Background(), payg, nil, nil, nil)
	require.True(t, ok)
	require.Contains(t, paygMapping, "qwen3-8b")
	require.NotContains(t, mapping, "qwen-plus")
	require.NotContains(t, mapping, "qwen-max")
	for _, retired := range aliTokenPlanForbiddenModelMappingKeys {
		require.NotContains(t, mapping, retired)
		require.NotContains(t, got, retired)
	}
	// Withdrawn Plan aliases retain their PAYG identities.
	for _, retired := range aliTokenPlanForbiddenModelMappingKeys {
		if _, exists := paygMapping[retired]; exists {
			require.Equal(t, retired, paygMapping[retired])
		}
	}
	for alias, target := range newAPIAliTokenPlanModelAliases() {
		require.Equal(t, target, mapping[alias])
		require.Equal(t, target, mapping[target], "canonical Ali Plan id is a self mapping")
		require.True(t, isTkCuratedNewAPIModelListed(alias), "pricing membership remains")
		require.False(t, isTkCuratedNewAPIModelDisplayed(alias), "legacy dotted alias is mapping-only")
	}
	require.Equal(t, "qwen-max", paygMapping["qwen-max"], "PAYG keeps the legacy qwen-max identity")
	require.Equal(t, "qwen-plus", paygMapping["qwen-plus"], "PAYG keeps the legacy qwen-plus identity")
	require.False(t, isTkCuratedNewAPIModelDisplayed("qwen4.0-max"))
	require.False(t, isTkCuratedNewAPIModelDisplayed("qwen4.0-max-preview"))
	require.Contains(t, NewAPIModelDisplayIDsForAccount(account), "qwen4-max")
	require.Contains(t, NewAPIModelDisplayIDsForAccount(account), "qwen4-max-preview")
	require.NotContains(t, NewAPIModelDisplayIDsForAccount(payg), "qwen4.0-max")
	require.Equal(t, "qwen4-max", mapping["qwen4.0-max"])
	require.Equal(t, "qwen4-max-preview", mapping["qwen4.0-max-preview"])
	require.NotEqual(t, want, NewAPIModelMappingPresetIDsForAccount(payg))
}

func TestNewAPIModelMappingPresetIDsForQianfanTokenPlanAccount(t *testing.T) {
	t.Parallel()
	account := &Account{
		Platform:    PlatformNewAPI,
		Type:        AccountTypeAPIKey,
		ChannelType: newapiconstant.ChannelTypeBaiduV2,
		Credentials: map[string]any{
			"base_url": newapiintegration.QianfanTokenPlanBaseURL,
		},
	}
	want := newAPIQianfanTokenPlanModelMappingPresetIDs()
	require.NotEmpty(t, want, "manifest SSOT must expose Qianfan Token Plan preset ids")
	require.Contains(t, want, "deepseek-v4.1-flash")
	require.Contains(t, want, "deepseek-flash")
	require.Contains(t, want, "glm-5.3")
	require.Contains(t, want, "deepseek-v4-pro-0813")
	require.Contains(t, want, "glm-5.3-flash")
	require.NotContains(t, want, "deepseek-v4-flash")
	require.NotContains(t, want, "kimi-k2.6")
	require.NotContains(t, want, "glm-4.5-air")
	require.NotContains(t, want, "glm-4.7")
	require.NotContains(t, want, "ernie-5.0", "PAYG Qianfan ids must not leak into Token Plan override")

	got := NewAPIModelMappingPresetIDsForAccount(account)
	require.Equal(t, want, got)

	mapping, ok := accountModelMappingForAccount(context.Background(), account, nil, nil, nil)
	require.True(t, ok)
	require.Equal(t, "deepseek-v4-pro-0813", mapping["deepseek-v4-pro-0813"])
	require.Equal(t, "deepseek-v4.1-flash", mapping["deepseek-v4.1-flash"])
	require.Equal(t, "deepseek-v4.1-flash", mapping["deepseek-flash"])
	require.Equal(t, "glm-5.3", mapping["glm-5.3"])
	for _, withdrawn := range qianfanTokenPlanForbiddenModelMappingKeys {
		require.NotContains(t, mapping, withdrawn)
	}
	for alias, target := range newAPIQianfanTokenPlanModelAliases() {
		require.Equal(t, target, mapping[alias])
		require.Contains(t, mapping, target)
		require.NotContains(t, NewAPIModelDisplayIDsForAccount(account), alias)
	}
}

func TestAccountModelMappingFloorForOpsIncludesTokenPlanOverrides(t *testing.T) {
	t.Parallel()
	floor, err := AccountModelMappingFloorForOps(context.Background(), "")
	require.NoError(t, err)
	require.NotEmpty(t, floor.AccountOverrides)

	var foundAli, foundQFPlan bool
	for _, override := range floor.AccountOverrides {
		if override.ChannelType == newapiconstant.ChannelTypeAli &&
			override.BaseURL == newapiintegration.AliTokenPlanBaseURL {
			foundAli = true
			require.Contains(t, override.ModelMapping, "qwen3.6-flash")
			for _, model := range []string{
				"glm-5.2",
				"glm-5.3",
			} {
				require.Contains(t, override.ModelMapping, model)
			}
			for _, deepseek := range []string{
				"deepseek-chat",
				"deepseek-flash",
				"deepseek-v4-flash",
				"deepseek-v4-flash-0731",
				"deepseek-v4-pro",
				"deepseek-v4-pro-0813",
				"deepseek-v4.1-flash",
				"deepseek-v4.1-flash-1017",
				"deepseek-v4.1-flash-1214",
			} {
				require.NotContains(t, override.ModelMapping, deepseek)
			}
			require.Contains(t, override.ModelMapping, "wan2.7-image")
			require.Contains(t, override.ModelMapping, "wan2.7-image-pro")
			require.Contains(t, override.ModelMapping, "qwen-audio-3.0-tts-plus")
			require.Equal(t, "qwen-image-3.0-pro", override.ModelMapping["qwen-image-3.0-pro"])
			require.Equal(t, "wan3.0-video", override.ModelMapping["wan3.0-video"])
			require.NotContains(t, override.ModelMapping, "deepseek-v4-flash")
			for _, video := range []string{
				"happyhorse-1.1-t2v",
				"happyhorse-1.1-i2v",
				"happyhorse-1.1-r2v",
			} {
				require.Contains(t, override.ModelMapping, video)
			}
			for _, stale := range []string{
				"glm-4.5", "glm-4.5-air", "glm-4.6", "glm-4.7", "glm-5", "glm-5.1",
				"text-embedding-v1", "text-embedding-v4",
			} {
				require.NotContains(t, override.ModelMapping, stale)
			}
			scope := "account_override:" + normalizeAccountModelMappingOverrideScope(
				PlatformNewAPI, newapiconstant.ChannelTypeAli, newapiintegration.AliTokenPlanBaseURL,
			)
			require.ElementsMatch(t, aliTokenPlanForbiddenModelMappingKeys, floor.ForbiddenModelMappingKeys[scope])
			for alias, target := range newAPIAliTokenPlanModelAliases() {
				require.Equal(t, target, override.ModelMapping[alias])
				require.Equal(t, target, override.ModelMapping[target], "canonical Ali Plan ID must self-map in the ops floor")
			}
			require.NotContains(t, override.ModelMapping, "deepseek-v4.1-flash-1017")
			require.Equal(t, "qwen4-max", override.ModelMapping["qwen4.0-max"])
			require.Equal(t, "qwen4-max-preview", override.ModelMapping["qwen4.0-max-preview"])
			require.NotContains(t, override.ModelMapping, "qwen-plus")
			require.NotContains(t, override.ModelMapping, "qwen-max")
			require.NotContains(t, override.ModelMapping, "qwen-audio-3.0-realtime-plus")
		}
		if override.ChannelType == newapiconstant.ChannelTypeBaiduV2 &&
			override.BaseURL == newapiintegration.QianfanTokenPlanBaseURL {
			foundQFPlan = true
			require.Equal(t, "deepseek-v4.1-flash", override.ModelMapping["deepseek-v4.1-flash"])
			require.Equal(t, "deepseek-v4.1-flash", override.ModelMapping["deepseek-flash"])
			require.Equal(t, "glm-5.3", override.ModelMapping["glm-5.3"])
			require.Equal(t, "deepseek-v4-pro-0813", override.ModelMapping["deepseek-v4-pro-0813"])
			require.NotContains(t, override.ModelMapping, "kimi-k2.6")
			require.NotContains(t, override.ModelMapping, "glm-4.5-air")
			require.NotContains(t, override.ModelMapping, "glm-4.7")
			require.NotContains(t, override.ModelMapping, "deepseek-v4-flash")
			require.NotContains(t, override.ModelMapping, "ernie-5.0")
			scope := "account_override:" + normalizeAccountModelMappingOverrideScope(
				PlatformNewAPI, newapiconstant.ChannelTypeBaiduV2, newapiintegration.QianfanTokenPlanBaseURL,
			)
			require.ElementsMatch(t, qianfanTokenPlanForbiddenModelMappingKeys, floor.ForbiddenModelMappingKeys[scope])
		}
	}
	require.True(t, foundAli, "Ali Token Plan account override must be exported in bundle floor")
	require.True(t, foundQFPlan, "Qianfan Token Plan account override must be exported in bundle floor")
}
