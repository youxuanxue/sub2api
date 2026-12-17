package openai

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestDefaultModelsIncludeBareGPT56Alias(t *testing.T) {
	require.Contains(t, DefaultModelIDs(), "gpt-5.6")
}

func TestDefaultModelsIncludeGPT6Astra(t *testing.T) {
	require.Contains(t, DefaultModelIDs(), "gpt-6-astra")
	require.Contains(t, DefaultModelIDs(), "gpt-6")
	var displayName string
	for _, model := range DefaultModels {
		if model.ID == "gpt-6-astra" {
			displayName = model.DisplayName
			break
		}
	}
	require.Equal(t, "GPT-6 Astra", displayName)
}

func TestDefaultModelsPreferConcreteGPT56SolForAccountTests(t *testing.T) {
	require.NotEmpty(t, DefaultModels)
	require.Equal(t, "gpt-5.6-sol", DefaultModels[0].ID)
}

func TestDefaultModelsIncludeGPTImage25And26(t *testing.T) {
	require.Contains(t, DefaultModelIDs(), "gpt-image-2.5-flare")
	require.Contains(t, DefaultModelIDs(), "gpt-image-2.5-sunburst")
	require.Contains(t, DefaultModelIDs(), "gpt-image-2.6-flare")
	require.Contains(t, DefaultModelIDs(), "gpt-image-2.6-sunburst")
}

func TestDefaultModelsIncludeGPTImage26(t *testing.T) {
	require.Contains(t, DefaultModelIDs(), "gpt-image-2.6-flare")
	require.Contains(t, DefaultModelIDs(), "gpt-image-2.6-sunburst")
	require.NotContains(t, DefaultModelIDs(), "gpt-image-2.6", "OpenAI publishes no bare 2.6 id; it stays an alias")
}

func TestGPT6SolLunaModelIdentity(t *testing.T) {
	for _, model := range []string{"gpt-6-sol", "gpt-6-luna"} {
		require.Contains(t, DefaultModelIDs(), model)
		require.True(t, IsGPT6SolOrLunaModelSpelling(model))
	}
	require.False(t, IsGPT6SolOrLunaModelSpelling("gpt-6-astra"))
	require.False(t, IsGPT6SolOrLunaModelSpelling("gpt-6-solitude"))
	require.False(t, IsGPT6SolOrLunaModelSpelling("gpt-6-luna-preview"))
	require.False(t, IsGPT6SolOrLunaModelSpelling("gpt-6.1-sol"))
}

func TestGPT61SolModelIdentity(t *testing.T) {
	require.Contains(t, DefaultModelIDs(), "gpt-6.1-sol")
	require.Contains(t, DefaultModelIDs(), "gpt-6.1")
	for _, model := range []string{"gpt-6.1", "gpt-6.1-sol", "gpt-6.1-sol-high", "gpt-6.1-sol-max"} {
		require.True(t, IsGPT61SolModelSpelling(model), model)
		require.True(t, IsGPT6SolFamilyModelSpelling(model), model)
	}
	require.False(t, IsGPT61SolModelSpelling("gpt-6-sol"))
	require.False(t, IsGPT61SolModelSpelling("gpt-6.1-sol-preview"))
	require.True(t, IsGPT6SolFamilyModelSpelling("gpt-6-sol"))
	require.True(t, IsGPT6SolFamilyModelSpelling("gpt-6-luna"))
	require.False(t, IsGPT6SolFamilyModelSpelling("gpt-6-astra"))
}

func TestGPT61SolIdentityAndEffort(t *testing.T) {
	require.Contains(t, DefaultModelIDs(), "gpt-6.1-sol")
	for _, id := range []string{"gpt-6.1", "gpt-6.1-sol", "openai/gpt-6.1-sol-max", "GPT_6.1_SOL", "gpt-6.1-sol-openai-compact"} {
		require.True(t, IsGPT61SolModelSpelling(id), id)
		require.False(t, IsGPT6SolOrLunaModelSpelling(id), id)
	}
	for _, id := range []string{"gpt-6.1-solitude", "gpt-6.1-sol-preview", "gpt-6-sol"} {
		require.False(t, IsGPT61SolModelSpelling(id), id)
	}
	for _, effort := range []string{"", "low", "medium", "high", "xhigh", "max"} {
		require.NoError(t, ValidateGPT61SolReasoningEffort("gpt-6.1-sol", effort))
	}
	for _, effort := range []string{"none", "minimal"} {
		require.Error(t, ValidateGPT61SolReasoningEffort("gpt-6.1-sol", effort))
		require.NoError(t, ValidateGPT61SolReasoningEffort("gpt-6-sol", effort))
	}
	require.Contains(t, CodexBaseInstructionsForModel("gpt-6.1-sol"), "based on GPT-6")
}

func TestGPT62IdentityAndEffort(t *testing.T) {
	require.Contains(t, DefaultModelIDs(), "gpt-6.2-sol")
	require.Contains(t, DefaultModelIDs(), "gpt-6.2-astra")
	for _, id := range []string{"gpt-6.2-sol", "gpt-6.2-sol-ultra", "openai/GPT_6.2_SOL-max", "gpt-6.2-sol-openai-compact"} {
		require.True(t, IsGPT62SolModelSpelling(id), id)
		require.True(t, IsGPT6SolFamilyModelSpelling(id), id)
		require.False(t, IsGPT62AstraModelSpelling(id), id)
		require.False(t, IsGPT61SolModelSpelling(id), id)
	}
	for _, id := range []string{"gpt-6.2-astra", "gpt-6.2-astra-ultra", "openai/gpt-6.2-astra-high", "GPT_6.2_ASTRA"} {
		require.True(t, IsGPT62AstraModelSpelling(id), id)
		require.False(t, IsGPT62SolModelSpelling(id), id)
		require.False(t, IsGPT6SolFamilyModelSpelling(id), id)
	}
	for _, id := range []string{"gpt-6.2-solitude", "gpt-6.2-sol-preview", "gpt-6.2", "gpt-6.1-sol", "gpt-6-astra"} {
		require.False(t, IsGPT62SolModelSpelling(id), id)
		require.False(t, IsGPT62AstraModelSpelling(id), id)
	}
	for _, model := range []string{"gpt-6.2-sol", "gpt-6.2-astra"} {
		for _, effort := range []string{"", "low", "medium", "high", "xhigh", "max"} {
			require.NoError(t, ValidateGPT62ReasoningEffort(model, effort), model+"/"+effort)
			require.NoError(t, ValidateGPT61ReasoningEffort(model, effort), model+"/"+effort)
		}
		for _, effort := range []string{"none", "minimal"} {
			require.Error(t, ValidateGPT62ReasoningEffort(model, effort), model+"/"+effort)
			require.Error(t, ValidateGPT61ReasoningEffort(model, effort), model+"/"+effort)
		}
		require.False(t, RequiresResponsesForToolCalls(model), model)
		// Native Chat carries the client's effort for tools — prod 2026-12-16 showed
		// these upstreams reject none and accept medium/low/high/xhigh (account 139).
		require.False(t, ChatCompletionsToolsRequireReasoningNone(model), model)
		// Responses->Chat fallback still pins none (opposite endpoint rule).
		require.True(t, ResponsesChatFallbackToolsRequireReasoningNone(model), model)
		require.True(t, ChatCompletionsAllowsReasoningNoneWithTools(model), model)
	}
	require.True(t, RequiresResponsesForToolCalls("gpt-6.1-sol"))
	require.True(t, RequiresResponsesForToolCalls("gpt-6.1-terra"))
	require.True(t, ChatCompletionsToolsRequireReasoningNone("gpt-6-sol"))
	require.True(t, ChatCompletionsToolsRequireReasoningNone("gpt-6-luna"))
	require.False(t, ChatCompletionsToolsRequireReasoningNone("gpt-6.1-sol"))
	require.NoError(t, ValidateGPT62ReasoningEffort("gpt-6.1-sol", "none"))
	require.NoError(t, ValidateGPT62ReasoningEffort("gpt-6-sol", "none"))
}

func TestResponsesChatFallbackToolsRequireReasoningNone(t *testing.T) {
	// Every Sol/Luna and GPT-6.2 model seen in the prod 2026-12-16 "Function tools
	// with reasoning_effort are not supported ... in /v1/chat/completions" 400s.
	for _, model := range []string{
		"gpt-6-sol", "gpt-6-luna", "gpt-6.2-sol", "gpt-6.2-astra",
		"gpt-6.1-sol", "gpt-6.1", "gpt-6.1-sol-high", "gpt-6.1-terra",
		"gpt-5.6-sol", "gpt-5.6-sol-max", "openai/GPT_5.6_SOL",
	} {
		require.True(t, ResponsesChatFallbackToolsRequireReasoningNone(model), model)
	}
	// gpt-6.3-astra (like gpt-6-astra) accepts tools with low..max on Chat and
	// rejects "none" with 400 (prod 2026-12-17 account 139 /responses -> Chat).
	for _, model := range []string{
		"gpt-6.3-astra", "gpt-6.3-astra-2026-12-11", "openai/GPT_6.3_ASTRA",
		"gpt-6-astra", "gpt-5.4", "gpt-4o", "claude-sonnet-4-5", "",
	} {
		require.False(t, ResponsesChatFallbackToolsRequireReasoningNone(model), model)
	}
	// The native raw-Chat pin is narrow: only gpt-6-sol/luna. gpt-6.1-sol,
	// 5.6-sol and gpt-6.2/6.3 must NOT be pinned on native Chat (they keep the
	// client's effort); only the fallback predicate widens for Sol/6.2.
	for _, model := range []string{"gpt-6.1-sol", "gpt-5.6-sol", "gpt-6.2-sol", "gpt-6.2-astra", "gpt-6.3-astra"} {
		require.False(t, ChatCompletionsToolsRequireReasoningNone(model), model)
	}
	require.True(t, ChatCompletionsToolsRequireReasoningNone("gpt-6-sol"))
	require.True(t, ChatCompletionsToolsRequireReasoningNone("gpt-6-luna"))
}

func TestRequiresChatMaxCompletionTokens(t *testing.T) {
	for _, model := range []string{
		"gpt-6.2-astra", "openai/GPT_6.2_ASTRA", "gpt-6.2-sol-high",
		"gpt-5.4", "gpt-5", "o1", "o1-mini", "o3-mini", "o4-mini",
	} {
		require.True(t, RequiresChatMaxCompletionTokens(model), model)
	}
	for _, model := range []string{
		"gpt-4o", "gpt-4.1", "gpt-3.5-turbo", "claude-sonnet-4-5", "kimi-k3", "",
	} {
		require.False(t, RequiresChatMaxCompletionTokens(model), model)
	}
}

func TestGPT63AstraIdentityAndEffort(t *testing.T) {
	require.Contains(t, DefaultModelIDs(), "gpt-6.3-astra")
	for _, id := range []string{"gpt-6.3-astra", "gpt-6.3-astra-2026-12-11", "openai/gpt-6.3-astra-2026-12-11", "openai/gpt-6.3-astra-max", "GPT_6.3_ASTRA", "gpt-6.3-astra-openai-compact"} {
		require.Equal(t, "gpt-6.3-astra", GPT63ModelID(id), id)
		require.Empty(t, GPT62ModelID(id), id)
		require.False(t, RequiresResponsesForToolCalls(id), id)
		require.False(t, ChatCompletionsToolsRequireReasoningNone(id), id)
		require.False(t, ResponsesChatFallbackToolsRequireReasoningNone(id), id)
		require.False(t, ChatCompletionsAllowsReasoningNoneWithTools(id), id)
	}
	for _, id := range []string{"gpt-6.3", "gpt-6.3-foo", "gpt-6.3-astra-preview", "gpt-6.3-astra-ultra", "gpt-6.3-astra-persistent", "gpt-6.3-astra-2026", "gpt-6.2-astra"} {
		require.Empty(t, GPT63ModelID(id), id)
	}
	for _, effort := range []string{"", "low", "medium", "high", "xhigh", "max"} {
		require.NoError(t, ValidateGPT61ReasoningEffort("gpt-6.3-astra", effort))
		require.NoError(t, ValidateGPT61ReasoningEffort("gpt-6.3-astra-2026-12-11", effort))
	}
	for _, effort := range []string{"none", "minimal"} {
		err := ValidateGPT61ReasoningEffort("gpt-6.3-astra", effort)
		require.ErrorContains(t, err, "use low, medium, high, xhigh or max")
		require.NotContains(t, err.Error(), "ultra")
		require.NotContains(t, err.Error(), "persistent")
		require.ErrorContains(t, ValidateGPT61ReasoningEffort("gpt-6.3-astra-2026-12-11", effort), "use low, medium, high, xhigh or max")
	}
	require.Contains(t, CodexBaseInstructionsForModel("gpt-6.3-astra"), "based on GPT-6")
	require.Equal(t, CodexBaseInstructionsForModel("gpt-6.3-astra"), CodexBaseInstructionsForModel("gpt-6.3-astra-2026-12-11"))
}

func TestResponsesRejectsReasoningNone(t *testing.T) {
	// Models whose Responses endpoint rejects none must be downgraded at ingress.
	for _, id := range []string{
		"gpt-6.1-sol", "gpt-6.1-sol-high",
		"gpt-6.2-sol", "gpt-6.2-astra", "gpt-6.3-astra", "gpt-6.3-astra-2026-12-11",
	} {
		require.True(t, ResponsesRejectsReasoningNone(id), id)
	}
	// Models that accept none must be left untouched.
	for _, id := range []string{
		"gpt-6.1-terra", "gpt-6-sol", "gpt-6-luna", "gpt-5.6-sol",
		"gpt-4o", "claude-opus-4-8", "",
	} {
		require.False(t, ResponsesRejectsReasoningNone(id), id)
	}
}
