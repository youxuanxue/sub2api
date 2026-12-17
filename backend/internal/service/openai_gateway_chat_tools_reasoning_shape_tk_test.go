//go:build unit

package service

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	newapiconstant "github.com/QuantumNous/new-api/constant"
	newapidto "github.com/QuantumNous/new-api/dto"
	newapitypes "github.com/QuantumNous/new-api/types"
	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/Wei-Shaw/sub2api/internal/pkg/apicompat"
	"github.com/Wei-Shaw/sub2api/internal/relay/bridge"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"
	"github.com/tidwall/sjson"
)

func TestShapeOpenAIChatToolsReasoningEffort(t *testing.T) {
	t.Parallel()
	// gpt-6-sol/luna native Chat still requires none when tools are present.
	body := []byte(`{"model":"gpt-6-sol","reasoning_effort":"high","reasoning":{"effort":"max"},"tools":[{"type":"function","function":{"name":"lookup"}}],"messages":[{"role":"user","content":"hi"}]}`)
	got, err := shapeOpenAIChatToolsReasoningEffort(body, "gpt-6-sol")
	require.NoError(t, err)
	require.Equal(t, "none", gjson.GetBytes(got, "reasoning_effort").String())
	require.Equal(t, "none", gjson.GetBytes(got, "reasoning.effort").String())

	// gpt-6.2/6.3 native Chat keep the client's effort with tools. Prod 2026-12-16
	// showed these upstreams reject none (account 139, 4306 400s) and accept the
	// client's medium/low/high/xhigh. Only the Responses->Chat fallback pins none.
	for _, model := range []string{"gpt-6.2-sol", "gpt-6.2-astra", "gpt-6.3-astra"} {
		kept, err := shapeOpenAIChatToolsReasoningEffort(body, model)
		require.NoError(t, err, model)
		require.Equal(t, "high", gjson.GetBytes(kept, "reasoning_effort").String(), model)
		require.Equal(t, "max", gjson.GetBytes(kept, "reasoning.effort").String(), model)
	}

	unchanged, err := shapeOpenAIChatToolsReasoningEffort(body, "gpt-6.1-sol")
	require.NoError(t, err)
	require.Equal(t, string(body), string(unchanged))

	noTools := []byte(`{"model":"gpt-6-sol","reasoning_effort":"high","messages":[{"role":"user","content":"hi"}]}`)
	untouched, err := shapeOpenAIChatToolsReasoningEffort(noTools, "gpt-6-sol")
	require.NoError(t, err)
	require.Equal(t, "high", gjson.GetBytes(untouched, "reasoning_effort").String())
}

func TestShapeResponsesToChatToolsReasoningEffort(t *testing.T) {
	t.Parallel()
	// Only gpt-6-sol/luna and gpt-5.6-sol accept reasoning_effort=none with tools
	// on /v1/chat/completions; gpt-6.1-sol/terra and gpt-6.2-sol/astra reject
	// "none" and are routed via RequiresResponsesForToolCalls instead.
	for _, model := range []string{"gpt-5.6-sol", "gpt-6-sol", "gpt-6-luna"} {
		body := []byte(`{"model":"x","reasoning_effort":"high","tools":[{"type":"function","function":{"name":"lookup"}}],"messages":[{"role":"user","content":"hi"}]}`)
		got, err := shapeResponsesToChatToolsReasoningEffort(body, model)
		require.NoError(t, err, model)
		require.Equal(t, "none", gjson.GetBytes(got, "reasoning_effort").String(), model)
	}

	// Tool-free requests keep their effort: reasoning-only calls are not downgraded.
	noTools := []byte(`{"model":"x","reasoning_effort":"high","messages":[{"role":"user","content":"hi"}]}`)
	kept, err := shapeResponsesToChatToolsReasoningEffort(noTools, "gpt-5.6-sol")
	require.NoError(t, err)
	require.Equal(t, "high", gjson.GetBytes(kept, "reasoning_effort").String())

	// Models outside the predicate (including gpt-6.1-sol, gpt-6.2-sol/astra, gpt-6.3-astra) are untouched.
	for _, model := range []string{"gpt-6.1-sol", "gpt-6.2-sol", "gpt-6.2-astra", "gpt-6.3-astra", "gpt-4o"} {
		other := []byte(`{"model":"x","reasoning_effort":"high","tools":[{"type":"function","function":{"name":"lookup"}}]}`)
		untouched, err := shapeResponsesToChatToolsReasoningEffort(other, model)
		require.NoError(t, err, model)
		require.Equal(t, string(other), string(untouched), model)
	}

	// Nested Responses-style effort fields are pinned too when present.
	nested := []byte(`{"model":"x","reasoning":{"effort":"max"},"tools":[{"type":"function","function":{"name":"lookup"}}]}`)
	pinned, err := shapeResponsesToChatToolsReasoningEffort(nested, "gpt-5.6-sol")
	require.NoError(t, err)
	require.Equal(t, "none", gjson.GetBytes(pinned, "reasoning.effort").String())
	require.Equal(t, "none", gjson.GetBytes(pinned, "reasoning_effort").String())
}

func TestGPT62RawChatToolsShapeReasoningNoneAndForward(t *testing.T) {
	gin.SetMode(gin.TestMode)
	// gpt-6-sol/luna native Chat pins none when tools are present and forwards;
	// gpt-6.2-sol/astra require /v1/responses for tool calls (live prod probe
	// 2026-12-17 on account 139 proved /v1/chat/completions rejects tools for all
	// effort values including low, omitted, and none).
	for _, model := range []string{"gpt-6-sol", "gpt-6-luna"} {
		for _, effortField := range []string{`"reasoning_effort":"high"`, `"reasoning_effort":"medium"`, ``} {
			rec := httptest.NewRecorder()
			c, _ := gin.CreateTestContext(rec)
			fields := `"model":"public","messages":[{"role":"user","content":"hello"}],"tools":[{"type":"function","function":{"name":"lookup","parameters":{"type":"object"}}}]`
			if effortField != "" {
				fields = effortField + "," + fields
			}
			body := []byte(`{` + fields + `}`)
			c.Request = httptest.NewRequest(http.MethodPost, "/v1/chat/completions", bytes.NewReader(body))
			upstream := &httpUpstreamRecorder{resp: &http.Response{
				StatusCode: 200,
				Header:     http.Header{"Content-Type": []string{"application/json"}},
				Body:       io.NopCloser(strings.NewReader(`{"id":"chat_1","choices":[{"message":{"role":"assistant","content":"ok"},"finish_reason":"stop"}],"usage":{"prompt_tokens":10,"completion_tokens":1}}`)),
			}}
			svc := &OpenAIGatewayService{cfg: &config.Config{}, httpUpstream: upstream}
			account := &Account{ID: 1, Platform: PlatformOpenAI, Type: AccountTypeAPIKey, Concurrency: 1, Credentials: map[string]any{"api_key": "fixture-key", "base_url": "https://api.openai.com", "model_mapping": map[string]any{"public": model}}}
			result, err := svc.forwardAsRawChatCompletions(context.Background(), c, account, body, "")
			require.NoError(t, err, model+"/"+effortField)
			require.NotNil(t, result)
			require.Len(t, gjson.GetBytes(upstream.lastBody, "tools").Array(), 1)
			require.Equal(t, "none", gjson.GetBytes(upstream.lastBody, "reasoning_effort").String(), model+"/"+effortField)
		}
	}
	for _, model := range []string{"gpt-6.2-sol", "gpt-6.2-astra"} {
		rec := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(rec)
		body := []byte(`{"reasoning_effort":"high","model":"public","messages":[{"role":"user","content":"hello"}],"tools":[{"type":"function","function":{"name":"lookup","parameters":{"type":"object"}}}]}`)
		c.Request = httptest.NewRequest(http.MethodPost, "/v1/chat/completions", bytes.NewReader(body))
		svc := &OpenAIGatewayService{cfg: &config.Config{}}
		account := &Account{ID: 1, Platform: PlatformOpenAI, Type: AccountTypeAPIKey, Concurrency: 1, Credentials: map[string]any{"api_key": "fixture-key", "base_url": "https://api.openai.com", "model_mapping": map[string]any{"public": model}}}
		_, err := svc.forwardAsRawChatCompletions(context.Background(), c, account, body, "")
		require.ErrorContains(t, err, "requires Responses", model)
		require.Equal(t, http.StatusBadRequest, rec.Code, model)
	}
}

func TestGPT62RawChatNoneWithoutToolsStillRejected(t *testing.T) {
	gin.SetMode(gin.TestMode)
	for _, model := range []string{"gpt-6.2-sol", "gpt-6.2-astra"} {
		rec := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(rec)
		body := []byte(`{"model":"public","reasoning_effort":"none","messages":[{"role":"user","content":"hi"}]}`)
		c.Request = httptest.NewRequest(http.MethodPost, "/v1/chat/completions", bytes.NewReader(body))
		svc := &OpenAIGatewayService{cfg: &config.Config{}}
		account := &Account{ID: 1, Platform: PlatformOpenAI, Type: AccountTypeAPIKey, Credentials: map[string]any{"model_mapping": map[string]any{"public": model}}}
		_, err := svc.forwardAsRawChatCompletions(context.Background(), c, account, body, "")
		require.ErrorContains(t, err, "does not support reasoning effort")
		require.Equal(t, http.StatusBadRequest, rec.Code)
	}
}

func TestGPT61RawChatStillRequiresResponsesForTools(t *testing.T) {
	gin.SetMode(gin.TestMode)
	rec := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(rec)
	c.Request = httptest.NewRequest(http.MethodPost, "/v1/chat/completions", nil)
	account := &Account{ID: 1, Platform: PlatformOpenAI, Type: AccountTypeAPIKey, Credentials: map[string]any{"model_mapping": map[string]any{"public": "gpt-6.1-sol"}}}
	svc := &OpenAIGatewayService{}
	_, err := svc.forwardAsRawChatCompletions(context.Background(), c, account, []byte(`{"model":"public","messages":[{"role":"user","content":"hello"}],"tools":[{"type":"function","function":{"name":"lookup"}}]}`), "")
	require.ErrorContains(t, err, "requires Responses")
	require.Equal(t, 400, rec.Code)
}

func TestForwardAsChatCompletionsDispatched_ShapesGPT62ToolsReasoningNone(t *testing.T) {
	// Prod incident path: NewAPI/tokensea chat identity with tools.
	// Live prod probe (2026-12-17, account 139) proved gpt-6.2-sol rejects
	// function tools on /v1/chat/completions for every effort value (low..xhigh,
	// omitted, none) and requires /v1/responses; gpt-6.3-astra keeps client effort.
	gin.SetMode(gin.TestMode)
	oldDispatch := dispatchNewAPIChatCompletions
	t.Cleanup(func() { dispatchNewAPIChatCompletions = oldDispatch })

	var dispatchCalls int
	var capturedBody []byte
	dispatchNewAPIChatCompletions = func(_ context.Context, c *gin.Context, _ bridge.ChannelContextInput, body []byte) (*bridge.DispatchOutcome, *newapitypes.NewAPIError) {
		dispatchCalls++
		capturedBody = append([]byte(nil), body...)
		c.Writer.Header().Set("Content-Type", "application/json")
		c.Writer.WriteHeader(http.StatusOK)
		_, _ = c.Writer.Write([]byte(`{"id":"chatcmpl_bridge","object":"chat.completion","model":"gpt-6.3-astra","choices":[{"index":0,"message":{"role":"assistant","content":"ok"},"finish_reason":"stop"}],"usage":{"prompt_tokens":3,"completion_tokens":1,"total_tokens":4}}`))
		return &bridge.DispatchOutcome{
			Usage:         &newapidto.Usage{PromptTokens: 3, CompletionTokens: 1, TotalTokens: 4},
			Model:         "gpt-6.3-astra",
			UpstreamModel: "gpt-6.3-astra",
			Stream:        false,
		}, nil
	}

	account := &Account{
		ID:          139,
		Platform:    PlatformNewAPI,
		Type:        AccountTypeAPIKey,
		ChannelType: newapiconstant.ChannelTypeOpenAI,
		Credentials: map[string]any{"api_key": "sk-newapi", "base_url": "https://agent.tokensea.ai"},
		Status:      StatusActive,
		Schedulable: true,
	}

	// gpt-6.2-sol with tools must be rejected before dispatch on Chat-only NewAPI bridge.
	body62 := []byte(`{"model":"gpt-6.2-sol","reasoning_effort":"high","stream":false,"tools":[{"type":"function","function":{"name":"lookup","parameters":{"type":"object"}}}],"messages":[{"role":"user","content":"hello"}]}`)
	rec62 := httptest.NewRecorder()
	c62, _ := gin.CreateTestContext(rec62)
	c62.Request = httptest.NewRequest(http.MethodPost, "/v1/chat/completions", bytes.NewReader(body62))
	c62.Request.Header.Set("Content-Type", "application/json")
	_, err := (&OpenAIGatewayService{}).ForwardAsChatCompletionsDispatched(context.Background(), c62, account, body62, "", "")
	require.ErrorContains(t, err, "requires Responses")
	require.Equal(t, http.StatusBadRequest, rec62.Code)
	require.Zero(t, dispatchCalls)

	// gpt-6.3-astra with tools keeps client reasoning_effort="high" and dispatches cleanly.
	body63 := []byte(`{"model":"gpt-6.3-astra","reasoning_effort":"high","stream":false,"tools":[{"type":"function","function":{"name":"lookup","parameters":{"type":"object"}}}],"messages":[{"role":"user","content":"hello"}]}`)
	rec63 := httptest.NewRecorder()
	c63, _ := gin.CreateTestContext(rec63)
	c63.Request = httptest.NewRequest(http.MethodPost, "/v1/chat/completions", bytes.NewReader(body63))
	c63.Request.Header.Set("Content-Type", "application/json")
	result, err := (&OpenAIGatewayService{}).ForwardAsChatCompletionsDispatched(context.Background(), c63, account, body63, "", "")
	require.NoError(t, err)
	require.NotNil(t, result)
	require.Equal(t, 1, dispatchCalls)
	require.Equal(t, "high", gjson.GetBytes(capturedBody, "reasoning_effort").String())
	require.Len(t, gjson.GetBytes(capturedBody, "tools").Array(), 1)
}

func TestDowngradeResponsesReasoningNoneToLow(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name       string
		model      string
		body       string
		want       string // expected value at the changed path, "" means no change expected
		path       string
		wantChange bool
	}{
		{
			name: "gpt61-sol nested none to low", model: "gpt-6.1-sol",
			body: `{"model":"gpt-6.1-sol","reasoning":{"effort":"none"}}`,
			path: "reasoning.effort", want: "low", wantChange: true,
		},
		{
			name: "gpt63-astra top-level none to low", model: "gpt-6.3-astra",
			body: `{"model":"gpt-6.3-astra","reasoning_effort":"none"}`,
			path: "reasoning_effort", want: "low", wantChange: true,
		},
		{
			name: "gpt62-sol minimal to low", model: "gpt-6.2-sol",
			body: `{"model":"gpt-6.2-sol","reasoning":{"effort":"minimal"}}`,
			path: "reasoning.effort", want: "low", wantChange: true,
		},
		{
			name: "None casing and whitespace", model: "gpt-6.3-astra",
			body: `{"reasoning":{"effort":" NONE "}}`,
			path: "reasoning.effort", want: "low", wantChange: true,
		},
		{
			name: "tools present still downgrades on native responses", model: "gpt-6.1-sol",
			body: `{"reasoning":{"effort":"none"},"tools":[{"type":"function"}]}`,
			path: "reasoning.effort", want: "low", wantChange: true,
		},
		{
			name: "explicit high untouched", model: "gpt-6.3-astra",
			body: `{"reasoning":{"effort":"high"}}`,
		},
		{
			name: "no effort field untouched", model: "gpt-6.3-astra",
			body: `{"model":"gpt-6.3-astra","input":[]}`,
		},
		{
			name: "accepting model none untouched", model: "gpt-6.1-terra",
			body: `{"reasoning":{"effort":"none"}}`,
		},
		{
			name: "gpt6-sol none untouched", model: "gpt-6-sol",
			body: `{"reasoning_effort":"none"}`,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, changed, err := downgradeResponsesReasoningNoneToLow([]byte(tc.body), tc.model)
			require.NoError(t, err)
			require.Equal(t, tc.wantChange, changed)
			if tc.wantChange {
				require.Equal(t, tc.want, gjson.GetBytes(got, tc.path).String())
			} else {
				require.JSONEq(t, tc.body, string(got))
			}
		})
	}
}

// TestAnthropicMessagesBridgePinsToolEffortNone reproduces the prod 2026-12-16
// incident class A: an Anthropic /v1/messages request (claude-opus -> gpt-5.6-sol
// mapping on account 139 tokensea) with function tools converts to a Chat
// Completions body carrying the client's thinking effort (high). The NewAPI
// anthropic bridge must pin effort=none before dispatch or the Chat upstream
// returns 400 "Function tools with reasoning_effort are not supported ...".
// This mirrors the production composition in ForwardAsAnthropicDispatched.
func TestAnthropicMessagesBridgePinsToolEffortNone(t *testing.T) {
	t.Parallel()
	for _, model := range []string{"gpt-5.6-sol", "gpt-6-sol", "gpt-6-luna"} {
		t.Run(model, func(t *testing.T) {
			// Anthropic request: opus thinking (high) + function tool.
			req := &apicompat.AnthropicRequest{
				Model:     "claude-opus-4-8",
				MaxTokens: 1024,
				Thinking:  &apicompat.AnthropicThinking{Type: "enabled", BudgetTokens: 800},
				Messages: []apicompat.AnthropicMessage{
					{Role: "user", Content: json.RawMessage(`"hi"`)},
				},
				Tools: []apicompat.AnthropicTool{{Name: "lookup", InputSchema: json.RawMessage(`{"type":"object"}`)}},
			}
			chatBody, err := anthropicToChatCompletionsBody(req, model)
			require.NoError(t, err)
			// Bridge conversion keeps the client's explicit effort when present;
			// simulate the opus-thinking -> high effort it carries upstream.
			chatBody, err = sjson.SetBytes(chatBody, "reasoning_effort", "high")
			require.NoError(t, err)
			require.Equal(t, "high", gjson.GetBytes(chatBody, "reasoning_effort").String())

			// The shape step added to ForwardAsAnthropicDispatched:
			shaped, err := shapeResponsesToChatToolsReasoningEffort(chatBody, model)
			require.NoError(t, err)
			require.Equal(t, "none", gjson.GetBytes(shaped, "reasoning_effort").String(),
				"anthropic->chat bridge must pin none for %s", model)
			require.Equal(t, int64(1), gjson.GetBytes(shaped, "tools.#").Int(), "function tools must survive")
		})
	}
}

// TestResponsesNoneDowngradeThenGPT63ValidationPasses proves the ingress
// downgrade unblocks the GPT-6.3 validator that produced the gateway-rejected
// class of the prod 2026-12-16 reverse errors ("gpt-6.3-astra does not support
// reasoning effort none"). Without the downgrade the same body is rejected.
// gpt-6.1/6.2-sol are not validated at ingress (their none reaches the upstream
// and is rejected there), so the downgrade's effect for them is covered by
// TestDowngradeResponsesReasoningNoneToLow instead.
func TestResponsesNoneDowngradeThenGPT63ValidationPasses(t *testing.T) {
	t.Parallel()
	model := "gpt-6.3-astra"
	original := []byte(`{"model":"gpt-6.3-astra","reasoning":{"effort":"none"}}`)
	// Before downgrade the ingress validator rejects none.
	_, err := normalizeGPT63ResponsesRequest(original, model)
	require.Error(t, err)

	downgraded, changed, err := downgradeResponsesReasoningNoneToLow(original, model)
	require.NoError(t, err)
	require.True(t, changed)
	// After downgrade the request validates and effort is low, not none.
	normalized, err := normalizeGPT63ResponsesRequest(downgraded, model)
	require.NoError(t, err)
	require.Equal(t, "low", gjson.GetBytes(normalized, "reasoning.effort").String())
	// Input body is not mutated (downgrade returns a copy).
	require.Equal(t, "none", gjson.GetBytes(original, "reasoning.effort").String())
}

// TestNativeChatVsResponsesFallbackEffortRulesAreSplit locks the 2026-12-17 fix:
// gpt-6.2 native Chat keeps the client's effort while Responses->Chat fallback
// still pins none, whereas gpt-6.3-astra (like gpt-6-astra) NEVER pins none on
// either native Chat or Responses->Chat fallback because its Chat upstream
// carries tools with low..max and always rejects "none" (prod 2026-12-17
// account 139 /responses -> ResponsesToChat incident).
func TestNativeChatVsResponsesFallbackEffortRulesAreSplit(t *testing.T) {
	t.Parallel()
	body := []byte(`{"model":"x","reasoning_effort":"medium","tools":[{"type":"function","function":{"name":"lookup"}}],"messages":[{"role":"user","content":"hi"}]}`)
	// gpt-5.6-sol keeps client effort on native Chat while Responses/Messages->Chat
	// fallback pins none.
	t.Run("gpt-5.6-sol", func(t *testing.T) {
		native, err := shapeOpenAIChatToolsReasoningEffort(body, "gpt-5.6-sol")
		require.NoError(t, err)
		require.Equal(t, "medium", gjson.GetBytes(native, "reasoning_effort").String())

		fallback, err := shapeResponsesToChatToolsReasoningEffort(body, "gpt-5.6-sol")
		require.NoError(t, err)
		require.Equal(t, "none", gjson.GetBytes(fallback, "reasoning_effort").String())
	})
	// gpt-6.1-sol/terra, gpt-6.2-sol/astra, gpt-6.3-astra and gpt-6-astra never
	// pin none on either native Chat or Responses->Chat / Messages->Chat fallback.
	for _, model := range []string{"gpt-6.1-sol", "gpt-6.2-sol", "gpt-6.2-astra", "gpt-6.3-astra", "gpt-6.3-astra-2026-12-11", "gpt-6-astra"} {
		for _, shape := range []func([]byte, string) ([]byte, error){
			shapeOpenAIChatToolsReasoningEffort,
			shapeResponsesToChatToolsReasoningEffort,
		} {
			got, err := shape(body, model)
			require.NoError(t, err, model)
			require.Equal(t, "medium", gjson.GetBytes(got, "reasoning_effort").String(), model)
		}
	}
}

// TestGPT63ResponsesViaNewAPIBridgeChatToolsPreservesEffort reproduces the exact
// 2026-12-17 customer incident: Codex UI selects model "gpt-6.3-astra" with
// thinking depth "高" ("high") + function tools on /v1/responses, and pool
// escalation routes via protocolrouter ProtocolChatCompletions to backup NewAPI
// account 139 (tokensea, supported_protocols=["chat_completions"]).
//
// Outbound Chat Completions body MUST preserve reasoning_effort="high" (never
// overwrite to "none"), strip temperature/top_p, and downgrade an explicit
// Codex CLI reasoning.effort="none" to "low" even when ForwardAsResponsesDispatched
// delegates through Forward -> forwardResponsesViaNewAPIBridgeChatCompletionsPrepared.
func TestGPT63ResponsesViaNewAPIBridgeChatToolsPreservesEffort(t *testing.T) {
	gin.SetMode(gin.TestMode)
	oldDispatch := dispatchNewAPIChatCompletions
	t.Cleanup(func() { dispatchNewAPIChatCompletions = oldDispatch })

	var capturedBody []byte
	dispatchNewAPIChatCompletions = func(_ context.Context, c *gin.Context, _ bridge.ChannelContextInput, body []byte) (*bridge.DispatchOutcome, *newapitypes.NewAPIError) {
		capturedBody = append([]byte(nil), body...)
		c.Writer.Header().Set("Content-Type", "application/json")
		c.Writer.WriteHeader(http.StatusOK)
		_, _ = c.Writer.Write([]byte(`{"id":"chatcmpl_63_bridge","object":"chat.completion","model":"gpt-6.3-astra","choices":[{"index":0,"message":{"role":"assistant","content":"ok"},"finish_reason":"stop"}],"usage":{"prompt_tokens":12,"completion_tokens":4,"total_tokens":16}}`))
		return &bridge.DispatchOutcome{
			Usage:         &newapidto.Usage{PromptTokens: 12, CompletionTokens: 4, TotalTokens: 16},
			Model:         "gpt-6.3-astra",
			UpstreamModel: "gpt-6.3-astra",
			Stream:        false,
		}, nil
	}

	account := &Account{
		ID:          139,
		Platform:    PlatformNewAPI,
		Type:        AccountTypeAPIKey,
		ChannelType: newapiconstant.ChannelTypeOpenAI,
		Credentials: map[string]any{"api_key": "sk-newapi", "base_url": "https://agent.tokensea.ai"},
		Extra:       map[string]any{"supported_protocols": []any{"chat_completions"}},
		Status:      StatusActive,
		Schedulable: true,
	}

	t.Run("high effort with tools preserved and sampling stripped", func(t *testing.T) {
		capturedBody = nil
		body := []byte(`{"model":"gpt-6.3-astra","stream":false,"temperature":0.2,"top_p":0.9,"reasoning":{"effort":"high"},"input":"hello","tools":[{"type":"function","name":"exec_command","parameters":{"type":"object","properties":{}}}]}`)
		rec := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(rec)
		c.Request = httptest.NewRequest(http.MethodPost, "/v1/responses", bytes.NewReader(body))
		c.Request.Header.Set("Content-Type", "application/json")

		result, err := (&OpenAIGatewayService{cfg: &config.Config{}}).forwardResponsesViaNewAPIBridgeChatCompletionsPrepared(context.Background(), c, account, body)
		require.NoError(t, err)
		require.NotNil(t, result)
		require.Equal(t, http.StatusOK, rec.Code)
		require.Equal(t, "high", gjson.GetBytes(capturedBody, "reasoning_effort").String())
		require.NotNil(t, result.ReasoningEffort)
		require.Equal(t, "high", *result.ReasoningEffort)
		require.Len(t, gjson.GetBytes(capturedBody, "tools").Array(), 1)
		require.False(t, gjson.GetBytes(capturedBody, "temperature").Exists())
		require.False(t, gjson.GetBytes(capturedBody, "top_p").Exists())
	})

	t.Run("explicit none with tools downgraded to low via prepared fallback", func(t *testing.T) {
		capturedBody = nil
		body := []byte(`{"model":"gpt-6.3-astra","stream":false,"reasoning":{"effort":"none"},"input":"hello","tools":[{"type":"function","name":"exec_command","parameters":{"type":"object","properties":{}}}]}`)
		rec := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(rec)
		c.Request = httptest.NewRequest(http.MethodPost, "/v1/responses", bytes.NewReader(body))
		c.Request.Header.Set("Content-Type", "application/json")

		result, err := (&OpenAIGatewayService{cfg: &config.Config{}}).forwardResponsesViaNewAPIBridgeChatCompletionsPrepared(context.Background(), c, account, body)
		require.NoError(t, err)
		require.NotNil(t, result)
		require.Equal(t, http.StatusOK, rec.Code)
		require.Equal(t, "low", gjson.GetBytes(capturedBody, "reasoning_effort").String())
		require.NotNil(t, result.ReasoningEffort)
		require.Equal(t, "low", *result.ReasoningEffort)
	})

	t.Run("raw responses to chat fallback preserves high effort with tools", func(t *testing.T) {
		rawAcct := &Account{
			ID:          2,
			Platform:    PlatformOpenAI,
			Type:        AccountTypeAPIKey,
			Concurrency: 1,
			Credentials: map[string]any{"api_key": "fixture-key", "base_url": "https://api.openai.com"},
		}
		upstream := &httpUpstreamRecorder{resp: &http.Response{
			StatusCode: http.StatusOK,
			Header:     http.Header{"Content-Type": []string{"application/json"}},
			Body:       io.NopCloser(strings.NewReader(`{"id":"chat_63_raw_fb","choices":[{"message":{"role":"assistant","content":"ok"},"finish_reason":"stop"}],"usage":{"prompt_tokens":10,"completion_tokens":2}}`)),
		}}
		body := []byte(`{"model":"gpt-6.3-astra","stream":false,"reasoning":{"effort":"high"},"input":"hello","tools":[{"type":"function","name":"exec_command","parameters":{"type":"object","properties":{}}}]}`)
		rec := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(rec)
		c.Request = httptest.NewRequest(http.MethodPost, "/v1/responses", bytes.NewReader(body))
		svc := &OpenAIGatewayService{cfg: &config.Config{}, httpUpstream: upstream}

		result, err := svc.forwardResponsesViaRawChatCompletions(context.Background(), c, rawAcct, body)
		require.NoError(t, err)
		require.NotNil(t, result)
		require.Equal(t, "high", gjson.GetBytes(upstream.lastBody, "reasoning_effort").String())
		require.NotNil(t, result.ReasoningEffort)
		require.Equal(t, "high", *result.ReasoningEffort)
		require.Len(t, gjson.GetBytes(upstream.lastBody, "tools").Array(), 1)
	})

	t.Run("raw chat completions rejects explicit none even with tools", func(t *testing.T) {
		rawAcct := &Account{
			ID:       3,
			Platform: PlatformOpenAI,
			Type:     AccountTypeAPIKey,
		}
		body := []byte(`{"model":"gpt-6.3-astra","reasoning_effort":"none","messages":[{"role":"user","content":"hi"}],"tools":[{"type":"function","function":{"name":"lookup"}}]}`)
		rec := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(rec)
		c.Request = httptest.NewRequest(http.MethodPost, "/v1/chat/completions", bytes.NewReader(body))
		svc := &OpenAIGatewayService{cfg: &config.Config{}}

		_, err := svc.forwardAsRawChatCompletions(context.Background(), c, rawAcct, body, "")
		require.ErrorContains(t, err, "does not support reasoning effort")
		require.Equal(t, http.StatusBadRequest, rec.Code)
	})
}

// TestNewAPIBridgeRequiresResponsesForToolCallsFailover reproduces the prod
// 2026-12-17 account 139 (tokensea, supported_protocols=["chat_completions"])
// 400s on gpt-6.1-sol and gpt-6.2-sol with function tools across all three
// NewAPI bridge Chat paths (/v1/responses -> Chat, /v1/messages -> Chat, and
// /v1/chat/completions). Live upstream probes confirmed those models reject
// function tools on /v1/chat/completions for every effort value (low..xhigh,
// omitted, none) and succeed on /v1/responses. Managed gateways must return
// OpenAIResponsesToolsUnsupportedReason failover without committing HTTP output
// or dispatching to the incompatible Chat-only bridge account.
func TestNewAPIBridgeRequiresResponsesForToolCallsFailover(t *testing.T) {
	gin.SetMode(gin.TestMode)
	oldDispatch := dispatchNewAPIChatCompletions
	t.Cleanup(func() { dispatchNewAPIChatCompletions = oldDispatch })

	var dispatchCalls int
	dispatchNewAPIChatCompletions = func(_ context.Context, _ *gin.Context, _ bridge.ChannelContextInput, _ []byte) (*bridge.DispatchOutcome, *newapitypes.NewAPIError) {
		dispatchCalls++
		return nil, nil
	}

	account := &Account{
		ID:          139,
		Platform:    PlatformNewAPI,
		Type:        AccountTypeAPIKey,
		ChannelType: newapiconstant.ChannelTypeOpenAI,
		Credentials: map[string]any{"api_key": "sk-newapi", "base_url": "https://agent.tokensea.ai"},
		Extra:       map[string]any{"supported_protocols": []any{"chat_completions"}},
		Status:      StatusActive,
		Schedulable: true,
	}

	for _, model := range []string{"gpt-6.1-sol", "gpt-6.2-sol", "gpt-6.2-astra"} {
		for _, managed := range []bool{true, false} {
			mode := "direct"
			if managed {
				mode = "managed_failover"
			}
			svc := &OpenAIGatewayService{cfg: &config.Config{}}
			if managed {
				svc.accountRepo = &accountRepoStub{}
			}

			assertResult := func(t *testing.T, rec *httptest.ResponseRecorder, c *gin.Context, err error) {
				t.Helper()
				require.Zero(t, dispatchCalls, "incompatible Chat-only bridge must never be called")
				if managed {
					var failover *UpstreamFailoverError
					require.ErrorAs(t, err, &failover)
					require.Equal(t, OpenAIResponsesToolsUnsupportedReason, failover.Reason)
					require.True(t, failover.ShouldRetryNextAccount())
					require.False(t, c.Writer.Written(), "managed failover must not commit HTTP response")
					require.Empty(t, rec.Body.String())
				} else {
					require.ErrorContains(t, err, "requires Responses for tool calls")
					require.Equal(t, http.StatusBadRequest, rec.Code)
				}
			}

			t.Run(model+"/responses_bridge/"+mode, func(t *testing.T) {
				dispatchCalls = 0
				body := []byte(`{"model":"` + model + `","stream":false,"reasoning":{"effort":"high"},"input":"hello","tools":[{"type":"function","name":"exec_command","parameters":{"type":"object","properties":{}}}]}`)
				rec := httptest.NewRecorder()
				c, _ := gin.CreateTestContext(rec)
				c.Request = httptest.NewRequest(http.MethodPost, "/v1/responses", bytes.NewReader(body))
				_, err := svc.forwardResponsesViaNewAPIBridgeChatCompletionsPrepared(context.Background(), c, account, body)
				assertResult(t, rec, c, err)
			})

			t.Run(model+"/messages_bridge/"+mode, func(t *testing.T) {
				dispatchCalls = 0
				body := []byte(`{"model":"` + model + `","max_tokens":256,"messages":[{"role":"user","content":"hello"}],"tools":[{"name":"lookup","input_schema":{"type":"object","properties":{}}}]}`)
				rec := httptest.NewRecorder()
				c, _ := gin.CreateTestContext(rec)
				c.Request = httptest.NewRequest(http.MethodPost, "/v1/messages", bytes.NewReader(body))
				_, err := svc.ForwardAsAnthropicDispatched(context.Background(), c, account, body, "", "")
				assertResult(t, rec, c, err)
			})

			t.Run(model+"/chat_bridge/"+mode, func(t *testing.T) {
				dispatchCalls = 0
				body := []byte(`{"model":"` + model + `","reasoning_effort":"high","messages":[{"role":"user","content":"hello"}],"tools":[{"type":"function","function":{"name":"lookup","parameters":{"type":"object"}}}]}`)
				rec := httptest.NewRecorder()
				c, _ := gin.CreateTestContext(rec)
				c.Request = httptest.NewRequest(http.MethodPost, "/v1/chat/completions", bytes.NewReader(body))
				_, err := svc.ForwardAsChatCompletionsDispatched(context.Background(), c, account, body, "", "")
				assertResult(t, rec, c, err)
			})
		}
	}
}
