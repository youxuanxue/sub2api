//go:build unit

package service

import (
	"context"
	"encoding/json"
	"sort"
	"strconv"
	"strings"
	"testing"

	newapiconstant "github.com/QuantumNous/new-api/constant"
	"github.com/Wei-Shaw/sub2api/internal/domain"
	"github.com/stretchr/testify/require"
)

func TestAntigravityOAuthMappingForAccountTests(t *testing.T) {
	doc, err := AccountModelMappingFloorForOps(context.Background(), "")
	require.NoError(t, err)
	floor := doc.Platforms[accountModelMappingPlatformAntigravityOAuth]
	require.Len(t, floor, 21)
	svc := &AntigravityGatewayService{}
	for _, plan := range []string{"Pro", "Abnormal", ""} {
		account := &Account{Platform: PlatformAntigravity, Type: AccountTypeOAuth,
			Credentials: map[string]any{"plan_type": plan}}
		require.Equal(t, floor, account.GetModelMapping())
		require.Equal(t, "gemini-3.8-flash-tiered", svc.getMappedModel(account, "gemini-3.8-flash"))
		for id, target := range floor {
			require.Equal(t, target, svc.getMappedModel(account, id), id)
		}
	}
}

func TestAccountModelMappingForAccount_AntigravityConvergedFloor(t *testing.T) {
	t.Parallel()

	mapping, ok := accountModelMappingForAccount(context.Background(), &Account{Platform: PlatformAntigravity}, nil, nil, nil)
	require.True(t, ok)
	servable := supportedCatalogModelIDsForPlatform(PlatformAntigravity)
	servableSet := stringSet(servable)
	expected := expectedAntigravityModelMappingForReconcilerTest()
	require.Equal(t, expected, mapping, "Antigravity floor must be the complete owner-derived projection")
	for from, to := range mapping {
		_, fromServable := servableSet[from]
		_, toServable := servableSet[to]
		require.True(t, fromServable || toServable || domain.IsAntigravityThinkingWireModel(from),
			"mapping %s -> %s must be anchored in Antigravity SSOT or thinking wire floor", from, to)
		require.False(t, strings.HasPrefix(from, "gpt-oss-"), "gpt-oss must not enter Antigravity model_mapping")
	}
	for _, platform := range []string{PlatformAnthropic, PlatformOpenAI, PlatformGemini} {
		offPlatform := firstIDOutsideSetForReconcilerTest(t, supportedCatalogModelIDsForPlatform(platform), servableSet)
		require.NotContains(t, mapping, offPlatform)
	}
	require.NotContains(t, mapping, "gpt-oss-120b-medium")
	require.NotContains(t, mapping, "claude-sonnet-4-6")
	require.NotContains(t, mapping, "gemini-2.5-flash")
	require.Equal(t, "gemini-3.1-flash-image", mapping["nano-2"])
	require.Equal(t, "gemini-3.1-flash-image", mapping["nano-banana-2"])
	require.Empty(t, mapping["nano-pro"])
	require.Equal(t, "gemini-3.8-flash-high", mapping["gemini-3.8-flash"])
	require.Equal(t, "gemini-3.8-flash-low", mapping["gemini-3.8-flash-low"])
	require.Equal(t, "gemini-3.8-flash-high", mapping["gemini-3.8-flash-high"])
	require.NotContains(t, servableSet, "gemini-3.8-flash-high", "thinking wire tiers must stay non-public")
}

func TestAccountModelMappingForAccount_GrokTextOnlyIdentityAndProviderPrefixes(t *testing.T) {
	t.Parallel()

	mapping, ok := accountModelMappingForAccount(context.Background(), &Account{Platform: PlatformGrok}, nil, nil, nil)
	require.True(t, ok)
	ids := supportedCatalogModelIDsFromMap(supportedGrokCatalogModels)
	require.Equal(t, []string{"grok-4.3", "grok-4.5", "grok-4.6", "grok-4.7"}, ids)
	require.Len(t, mapping, len(ids)*3)
	for _, id := range ids {
		require.Equal(t, id, mapping[id])
		require.Equal(t, id, mapping["xai/"+id])
		require.Equal(t, id, mapping["grok/"+id])
	}
	require.NotContains(t, mapping, "grok-imagine-image")
	require.NotContains(t, mapping, "x-ai/grok-4.7")
	require.NotContains(t, mapping, "grok-4.7-latest")
}

func TestAccountModelMappingForAccount_GeminiWebRestrictedFloor(t *testing.T) {
	t.Parallel()

	native, ok := accountModelMappingForAccount(context.Background(), &Account{
		Platform: PlatformGemini,
		Type:     AccountTypeAPIKey,
	}, nil, nil, nil)
	require.True(t, ok)
	require.Contains(t, native, "gemini-embedding-001")
	require.NotContains(t, native, "veo-3.1-generate-001")
	// 2026-10-23 退役：3.6-flash 与别名 3.5-flash-lite 已撤出 floor。
	require.NotContains(t, native, "gemini-3.6-flash")
	require.NotContains(t, native, "gemini-3.5-flash-lite")

	webRelay, ok := accountModelMappingForAccount(context.Background(), &Account{
		Platform: PlatformGemini,
		Type:     AccountTypeAPIKey,
		Credentials: map[string]any{
			GeminiWebRelayCredentialKey: true,
		},
	}, nil, nil, nil)
	require.True(t, ok)
	require.Equal(t, geminiWebAccountModelMappingFloor(), webRelay)
	require.Equal(t, "gemini-3.8-flash", webRelay["gemini-3.8-flash"])
	require.NotContains(t, webRelay, "gemini-3-flash")
	require.NotContains(t, webRelay, "gemini-3-flash-preview")
	require.Equal(t, "gemini-3-flash", native["gemini-3-flash"])
	require.Equal(t, "gemini-3.1-pro", webRelay["gemini-3.1-pro"])
	require.Equal(t, "gemini-3.1-pro", webRelay["gemini-3.1-pro-preview"])
	require.Equal(t, "gemini-3.1-flash-image", webRelay["gemini-3.1-flash-image"])
	require.Equal(t, "gemini-3.1-flash-image", webRelay["nano-2"])
	require.Equal(t, "gemini-3-pro-image", webRelay["gemini-3-pro-image"])
	require.Equal(t, "gemini-3-pro-image", webRelay["nano-pro"])
	require.Equal(t, "gemini-3-pro-image", webRelay["nano-banana-pro"])
	require.NotContains(t, webRelay, "gemini-embedding-001")
	require.NotContains(t, webRelay, "veo-3.1-generate-001")
	require.NotContains(t, webRelay, "gemini-3.6-flash")
	require.NotContains(t, webRelay, "gemini-3.5-flash-lite")
	require.NotContains(t, webRelay, "nano-banana-2")

	webSession, ok := accountModelMappingForAccount(context.Background(), &Account{
		Platform: PlatformGemini,
		Type:     AccountTypeAPIKey,
		Credentials: map[string]any{
			"gemini_web": map[string]any{},
		},
	}, nil, nil, nil)
	require.True(t, ok)
	require.Equal(t, webRelay, webSession)

	require.Equal(t, accountModelMappingPlatformGeminiWeb, accountModelMappingScopeForAccount(&Account{
		Platform:    PlatformGemini,
		Type:        AccountTypeAPIKey,
		Credentials: map[string]any{GeminiWebRelayCredentialKey: true},
	}))
	require.Equal(t, PlatformGemini, accountModelMappingScopeForAccount(&Account{
		Platform: PlatformGemini,
		Type:     AccountTypeAPIKey,
	}))

	doc, err := AccountModelMappingFloorForOps(context.Background(), "")
	require.NoError(t, err)
	require.Equal(t, geminiWebAccountModelMappingFloor(), doc.Platforms[accountModelMappingPlatformGeminiWeb])
	require.Equal(t, geminiAccountModelMappingFloor(context.Background(), nil, nil), doc.Platforms[PlatformGemini])
	require.NotEqual(t, doc.Platforms[PlatformGemini], doc.Platforms[accountModelMappingPlatformGeminiWeb])
}

func TestAccountModelMappingForAccount_NativePlatformsExplicit(t *testing.T) {
	t.Parallel()

	for _, platform := range []string{PlatformAnthropic, PlatformOpenAI, PlatformGemini} {
		platform := platform
		t.Run(platform, func(t *testing.T) {
			t.Parallel()
			mapping, ok := accountModelMappingForAccount(context.Background(), &Account{Platform: platform}, nil, nil, nil)
			require.True(t, ok)
			if platform == PlatformGemini {
				require.Equal(t, geminiAccountModelMappingFloor(context.Background(), nil, nil), mapping)
			} else {
				requireIdentityMappingForIDs(t, mapping, supportedCatalogModelIDsForPlatform(platform))
			}
			if platform == PlatformOpenAI {
				requireOpenAIImageCompatibilityAliases(t, mapping)
			}
			require.NotContains(t, mapping, platform+"-not-a-real-id-zzz")
		})
	}
}

func TestAccountModelMappingForAccount_KiroBedrockAndNewAPI(t *testing.T) {
	t.Parallel()

	kiro, ok := accountModelMappingForAccount(context.Background(), &Account{Platform: PlatformKiro}, nil, nil, nil)
	require.True(t, ok)
	requireIdentityMappingForIDs(t, kiro, kiroModelMappingPresetIDs())
	require.NotContains(t, kiro, "claude-not-kiro-zzz")

	bedrock, ok := accountModelMappingForAccount(context.Background(), &Account{
		Platform: PlatformAnthropic,
		Type:     AccountTypeBedrock,
	}, nil, nil, nil)
	require.True(t, ok)
	require.Equal(t, domain.DefaultBedrockModelMapping, bedrock)

	vertex, ok := accountModelMappingForAccount(context.Background(), &Account{
		Platform:    PlatformNewAPI,
		ChannelType: newapiconstant.ChannelTypeVertexAi,
	}, nil, nil, nil)
	require.True(t, ok)
	require.Equal(t, vertexSharedModelMappingPreset(), vertex)
}

func TestAccountModelMappingRuntimeOverride(t *testing.T) {
	t.Parallel()

	grokID := firstStringSortedForReconcilerTest(t, supportedCatalogModelIDsForPlatform(PlatformGrok))
	anthropicID := firstStringSortedForReconcilerTest(t, supportedCatalogModelIDsForPlatform(PlatformAnthropic))
	vertexID := "runtime-only-vertex-model"
	raw := runtimeOverrideRawForReconcilerTest(t, accountModelMappingRuntimeDoc{
		Platforms: map[string]map[string]string{
			"grok":   {grokID: grokID},
			"claude": {anthropicID: anthropicID},
		},
		NewAPIChannelTypes: map[string]map[string]string{
			strconv.Itoa(newapiconstant.ChannelTypeVertexAi): {vertexID: vertexID},
		},
	})
	runtime, err := parseAccountModelMappingRuntime(raw)
	require.NoError(t, err)

	grok, ok := accountModelMappingForAccount(context.Background(), &Account{Platform: PlatformGrok}, nil, nil, runtime)
	require.True(t, ok)
	require.Equal(t, map[string]string{grokID: grokID}, grok)

	anthropic, ok := accountModelMappingForAccount(context.Background(), &Account{Platform: PlatformAnthropic}, nil, nil, runtime)
	require.True(t, ok)
	require.Equal(t, map[string]string{anthropicID: anthropicID}, anthropic)

	vertex, ok := accountModelMappingForAccount(context.Background(), &Account{
		Platform:    PlatformNewAPI,
		ChannelType: newapiconstant.ChannelTypeVertexAi,
	}, nil, nil, runtime)
	require.True(t, ok)
	require.Equal(t, vertexSharedModelMappingPreset(), vertex)
	require.NotContains(t, vertex, vertexID,
		"runtime channel replacement must not erase the ch41 profile/shared capability contract")
}

func expectedAntigravityModelMappingForReconcilerTest() map[string]string {
	servable := stringSet(supportedCatalogModelIDsForPlatform(PlatformAntigravity))
	expected := make(map[string]string)
	for from, to := range domain.DefaultAntigravityModelMapping {
		if strings.HasPrefix(from, "gpt-oss-") ||
			domain.IsAntigravityStructuralDeadModelMappingKey(from) ||
			domain.IsAntigravityUnpricedModelMappingKey(from) {
			continue
		}
		if _, ok := servable[from]; ok {
			expected[from] = to
			continue
		}
		if _, ok := servable[to]; ok {
			expected[from] = to
		}
	}
	mergeAntigravityThinkingWireFloor(expected, servable)
	return expected
}

func firstIDOutsideSetForReconcilerTest(t *testing.T, candidates []string, excluded map[string]struct{}) string {
	t.Helper()
	for _, id := range candidates {
		if _, ok := excluded[id]; !ok {
			return id
		}
	}
	require.FailNow(t, "expected at least one candidate outside excluded set")
	return ""
}

func firstStringSortedForReconcilerTest(t *testing.T, ids []string) string {
	t.Helper()
	require.NotEmpty(t, ids, "SSOT sample source must be populated")
	sorted := append([]string{}, ids...)
	sort.Strings(sorted)
	return sorted[0]
}

func runtimeOverrideRawForReconcilerTest(t *testing.T, doc accountModelMappingRuntimeDoc) string {
	t.Helper()
	raw, err := json.Marshal(doc)
	require.NoError(t, err)
	return string(raw)
}
