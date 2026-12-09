//go:build unit

package service

import (
	"context"
	"slices"
	"testing"

	newapiconstant "github.com/QuantumNous/new-api/constant"
	newapiintegration "github.com/Wei-Shaw/sub2api/internal/integration/newapi"
	"github.com/stretchr/testify/require"
)

func TestVolcEngineAgentPlanBaseURLIsNative(t *testing.T) {
	t.Parallel()
	require.Equal(t, newapiintegration.VolcEngineAgentPlanBaseURL,
		newapiintegration.NormalizeArkChannelBaseURL(newapiconstant.ChannelTypeVolcEngine,
			newapiintegration.VolcEngineAgentPlanBaseKey))
}

func TestDefaultNewAPIAccountTestModel_AgentPlanUsesArkCodeLatest(t *testing.T) {
	t.Parallel()
	account := &Account{
		Platform:    PlatformNewAPI,
		Type:        AccountTypeAPIKey,
		ChannelType: newapiconstant.ChannelTypeVolcEngine,
		Credentials: map[string]any{
			"base_url": newapiintegration.VolcEngineAgentPlanBaseURL,
		},
	}
	require.Equal(t, newapiintegration.VolcEngineAgentPlanDefaultTestModel, defaultNewAPIAccountTestModel(account))
}

func TestNewAPIAvailableModelPresetIDs_AgentPlan(t *testing.T) {
	t.Parallel()
	account := &Account{
		ID:          89,
		Platform:    PlatformNewAPI,
		Type:        AccountTypeAPIKey,
		ChannelType: newapiconstant.ChannelTypeVolcEngine,
		Credentials: map[string]any{
			"base_url": "https://ark.cn-beijing.volces.com/api/plan/v3",
		},
	}
	got := NewAPIAvailableModelPresetIDs(account)
	require.NotEmpty(t, got)
	want := slices.Clone(tkServedModelsManifestPresetIDsForSelector(account.Platform, account.ChannelType, account.GetBaseURL()))
	kept := want[:0]
	for _, id := range want {
		if volcEngineAgentPlanMappingKeyForbidden(id) {
			continue
		}
		kept = append(kept, id)
	}
	want = kept
	for alias := range newAPIVolcEngineAgentPlanModelAliases() {
		if volcEngineAgentPlanMappingKeyForbidden(alias) {
			continue
		}
		want = append(want, alias)
	}
	slices.Sort(want)
	require.Equal(t, slices.Compact(want), got)
	require.Contains(t, got, newapiintegration.VolcEngineAgentPlanDefaultTestModel)
	display := NewAPIModelDisplayIDsForAccount(account)
	require.ElementsMatch(t, tkServedModelsManifestDisplayPresetIDsForSelector(
		account.Platform, account.ChannelType, account.GetBaseURL(),
	), display)
	for _, retired := range volcEngineAgentPlanForbiddenModelMappingKeys {
		require.NotContains(t, got, retired, "withdrawn Plan aliases must not return through presets")
	}
	require.NotContains(t, display, "minimax-m2.7", "withdrawn Agent Plan models must not be recommended")
	require.NotContains(t, display, "minimax-m3", "withdrawn Agent Plan models must not be recommended")
	require.Contains(t, display, "minimax-m4")
}

func TestNewAPIModelMappingPresetIDs_AgentPlanUsesPropertiesNotAccountID(t *testing.T) {
	t.Parallel()

	makeAccount := func(id int64, baseURL string) *Account {
		return &Account{
			ID:          id,
			Platform:    PlatformNewAPI,
			Type:        AccountTypeAPIKey,
			ChannelType: newapiconstant.ChannelTypeVolcEngine,
			Credentials: map[string]any{"base_url": baseURL},
		}
	}
	agentPlan := makeAccount(88, newapiintegration.VolcEngineAgentPlanBaseURL)
	otherID := makeAccount(12345, newapiintegration.VolcEngineAgentPlanBaseURL)
	payAsYouGo := makeAccount(88, "https://ark.cn-beijing.volces.com/api/v3")

	require.Equal(t, NewAPIModelMappingPresetIDsForAccount(agentPlan), NewAPIModelMappingPresetIDsForAccount(otherID))
	require.NotEqual(t, NewAPIModelMappingPresetIDsForAccount(agentPlan), NewAPIModelMappingPresetIDsForAccount(payAsYouGo))
	require.NotContains(t, NewAPIModelMappingPresetIDsForAccount(payAsYouGo), "doubao-seed-2.1-lite")
	require.Contains(t, NewAPIModelMappingPresetIDsForAccount(agentPlan), "doubao-seed-2.1-lite")
	require.NotContains(t, NewAPIModelMappingPresetIDsForAccount(agentPlan), "doubao-seed-2.1-turbo")

	owner := loadTkServedModelsOwnerProjectionForTest(t)
	planIDs := NewAPIModelMappingPresetIDsForAccount(agentPlan)
	payAsYouGoIDs := NewAPIModelMappingPresetIDsForAccount(payAsYouGo)
	for _, modelID := range owner.IDsByScope["newapi:45:"+newapiintegration.VolcEngineAgentPlanBaseURL] {
		if volcEngineAgentPlanMappingKeyForbidden(modelID) {
			require.NotContains(t, planIDs, modelID)
			continue
		}
		require.Contains(t, planIDs, modelID)
		if !slices.Contains(owner.IDsByChannel[45], modelID) {
			require.NotContains(t, payAsYouGoIDs, modelID, "plan-only models must not leak into pay-as-you-go presets")
		}
	}
}

func TestVolcEngineAgentPlanForbiddenKeysStrippedFromFloor(t *testing.T) {
	t.Parallel()
	floor, err := AccountModelMappingFloorForOps(context.Background(), "")
	require.NoError(t, err)
	scope := "account_override:" + normalizeAccountModelMappingOverrideScope(
		PlatformNewAPI, newapiconstant.ChannelTypeVolcEngine, newapiintegration.VolcEngineAgentPlanBaseURL,
	)
	require.ElementsMatch(t, volcEngineAgentPlanForbiddenModelMappingKeys, floor.ForbiddenModelMappingKeys[scope])
	account := &Account{
		Platform:    PlatformNewAPI,
		Type:        AccountTypeAPIKey,
		ChannelType: newapiconstant.ChannelTypeVolcEngine,
		Credentials: map[string]any{"base_url": newapiintegration.VolcEngineAgentPlanBaseURL},
	}
	mapping, ok := accountModelMappingForAccount(context.Background(), account, nil, nil, nil)
	require.True(t, ok)
	for _, retired := range volcEngineAgentPlanForbiddenModelMappingKeys {
		require.NotContains(t, mapping, retired)
	}
}

func TestNativeAgentPlanUsesNewAPIKeyCredential(t *testing.T) {
	t.Parallel()
	account := &Account{
		ID:          89,
		Platform:    PlatformNewAPI,
		Type:        AccountTypeAPIKey,
		ChannelType: newapiconstant.ChannelTypeVolcEngine,
		Credentials: map[string]any{
			"api_key":  "agent-plan-key",
			"base_url": newapiintegration.VolcEngineAgentPlanBaseURL,
		},
	}

	svc := &OpenAIGatewayService{}
	token, kind, err := svc.GetAccessToken(context.Background(), account)
	require.NoError(t, err)
	require.Equal(t, "agent-plan-key", token)
	require.Equal(t, "apikey", kind)

	fallbackKey, targetURL, err := svc.resolveCCFallbackTarget(context.Background(), account)
	require.NoError(t, err)
	require.Equal(t, "agent-plan-key", fallbackKey)
	require.Equal(t, newapiintegration.VolcEngineAgentPlanBaseURL+"/chat/completions", targetURL)
}
