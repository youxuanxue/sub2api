//go:build unit

package service

import (
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"
)

// Reproduces the compute@tk.com 2026-12-17 prod failure confirmed via QA logs:
// the exact same request body (same request_sha256) succeeds on platform=openai
// accounts but returns 400 on platform=newapi account 139. QA showed all 400s
// had tool_calls_present=true and upstream_endpoint=/v1/responses.
//
// Root cause is in Forward() ingress (openai_gateway_forward.go:27-64):
//   - platform=openai enters the `if account.IsOpenAI()` block, so
//     downgradeResponsesReasoningNoneToLow turns none->low (-> upstream 200).
//   - platform=newapi SKIPS that block; the only remaining step is
//     filterOpenAIResponsesNoneReasoningEffortForAccount, which calls
//     tkPreserveExplicitNoneReasoning. For gpt-6.3-astra that returns true, so
//     none is preserved and sent to the upstream as-is (-> upstream 400).
//
// This test calls those exact production functions in the exact Forward()
// ingress order and asserts the newapi path must ALSO downgrade none->low.
// It is expected to FAIL on current code (newapi keeps none) and will go green
// once the downgrade is made platform-independent.
func TestNewAPINativeResponsesNoneDowngrade(t *testing.T) {
	const upstreamModel = "gpt-6.3-astra"
	// A real Codex /v1/responses body: effort=none WITH function tools.
	body := []byte(`{"model":"gpt-6.3-astra","reasoning":{"effort":"none"},"input":"hi","tools":[{"type":"function","function":{"name":"shell","parameters":{"type":"object"}}}]}`)

	newAPI := &Account{
		ID:          139,
		Platform:    PlatformNewAPI,
		Type:        AccountTypeAPIKey,
		ChannelType: 1, // OpenAI channel, native Responses upstream
		Credentials: map[string]any{
			"api_key":       "sk-test",
			"base_url":      "https://agent.tokensea.ai",
			"model_mapping": map[string]any{"gpt-6.3-astra": "gpt-6.3-astra"},
		},
	}

	// Sanity: this is the exact predicate that makes the newapi path skip the
	// ingress downgrade block in Forward().
	require.False(t, newAPI.IsOpenAI(), "account 139 must not be treated as platform=openai")
	require.True(t, tkPreserveExplicitNoneReasoning(newAPI, upstreamModel),
		"gpt-6.3-astra is an explicit-none-reasoning model; filter keeps none as-is")

	// Call the real platform-independent ingress normalizer used by Forward().
	// Before the fix, Forward() only downgraded inside account.IsOpenAI(), so a
	// newapi account skipped it and this function did not exist; the equivalent
	// inline step left none intact. Now the downgrade is keyed on the model.
	c := adaptiveProtocolTestContext("/v1/responses", body)
	svc := &OpenAIGatewayService{}
	ingested, err := svc.normalizeOpenAIResponsesIngressEffort(c, newAPI, body)
	require.NoError(t, err)

	effort := gjson.GetBytes(ingested, "reasoning.effort").String()
	t.Logf("newapi native Responses outbound effort=%q (want %q)", effort, "low")
	require.Equal(t, "low", effort,
		"a newapi account sending effort=none on a native /v1/responses request must be downgraded to low before reaching the upstream, exactly like platform=openai; otherwise gpt-6.3-astra upstream returns 400")

	// The platform-independent downgrade must not change the openai path: it
	// still ends at low (was already low before, now via the shared helper).
	openAI := &Account{
		ID:          650,
		Platform:    PlatformOpenAI,
		Type:        AccountTypeAPIKey,
		Credentials: map[string]any{"model_mapping": map[string]any{"gpt-6.3-astra": "gpt-6.3-astra"}},
	}
	openAIBody, err := svc.normalizeOpenAIResponsesIngressEffort(
		adaptiveProtocolTestContext("/v1/responses", body), openAI, body,
	)
	require.NoError(t, err)
	require.Equal(t, "low", gjson.GetBytes(openAIBody, "reasoning.effort").String(),
		"platform=openai must still downgrade none->low")

	// A tool-free request on the same model must behave identically: the
	// downgrade is keyed on the model, not on tool presence (QA showed the
	// prod 400s all had tools, but the model rule is tool-agnostic).
	toolFree := []byte(`{"model":"gpt-6.3-astra","reasoning":{"effort":"none"},"input":"hi"}`)
	toolFreeBody, err := svc.normalizeOpenAIResponsesIngressEffort(
		adaptiveProtocolTestContext("/v1/responses", toolFree), newAPI, toolFree,
	)
	require.NoError(t, err)
	require.Equal(t, "low", gjson.GetBytes(toolFreeBody, "reasoning.effort").String(),
		"tool-free requests must also downgrade none->low on newapi")
}
