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
	// Prod 2026-12-16: Responses->Chat fallback must pin effort none when tools
	// are present, for the widened Sol/Luna predicate.
	for _, model := range []string{"gpt-6.1-sol", "gpt-6.2-sol", "gpt-5.6-sol", "gpt-6-luna"} {
		body := []byte(`{"model":"x","reasoning_effort":"high","tools":[{"type":"function","function":{"name":"lookup"}}],"messages":[{"role":"user","content":"hi"}]}`)
		got, err := shapeResponsesToChatToolsReasoningEffort(body, model)
		require.NoError(t, err, model)
		require.Equal(t, "none", gjson.GetBytes(got, "reasoning_effort").String(), model)
	}

	// Tool-free requests keep their effort: reasoning-only calls are not downgraded.
	noTools := []byte(`{"model":"x","reasoning_effort":"high","messages":[{"role":"user","content":"hi"}]}`)
	kept, err := shapeResponsesToChatToolsReasoningEffort(noTools, "gpt-6.1-sol")
	require.NoError(t, err)
	require.Equal(t, "high", gjson.GetBytes(kept, "reasoning_effort").String())

	// Models outside the predicate are untouched.
	other := []byte(`{"model":"x","reasoning_effort":"high","tools":[{"type":"function","function":{"name":"lookup"}}]}`)
	untouched, err := shapeResponsesToChatToolsReasoningEffort(other, "gpt-4o")
	require.NoError(t, err)
	require.Equal(t, string(other), string(untouched))

	// Nested Responses-style effort fields are pinned too when present.
	nested := []byte(`{"model":"x","reasoning":{"effort":"max"},"tools":[{"type":"function","function":{"name":"lookup"}}]}`)
	pinned, err := shapeResponsesToChatToolsReasoningEffort(nested, "gpt-6.1-sol")
	require.NoError(t, err)
	require.Equal(t, "none", gjson.GetBytes(pinned, "reasoning.effort").String())
	require.Equal(t, "none", gjson.GetBytes(pinned, "reasoning_effort").String())
}

func TestGPT62RawChatToolsShapeReasoningNoneAndForward(t *testing.T) {
	gin.SetMode(gin.TestMode)
	// gpt-6-sol/luna native Chat pins none when tools are present; gpt-6.2 (the
	// account-139 prod case) keeps its client effort. Same outbound path,
	// opposite upstream effort rules — owned by ChatCompletionsToolsRequireNone.
	for _, model := range []string{"gpt-6.2-sol", "gpt-6.2-astra", "gpt-6-sol", "gpt-6-luna"} {
		wantNone := model == "gpt-6-sol" || model == "gpt-6-luna"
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
			outEffort := gjson.GetBytes(upstream.lastBody, "reasoning_effort").String()
			if wantNone {
				require.Equal(t, "none", outEffort, model+"/"+effortField)
			} else {
				// gpt-6.2 upstream accepts medium/high; no effort field means empty.
				if effortField != "" {
					want := strings.TrimSuffix(strings.TrimPrefix(effortField, `"reasoning_effort":"`), `"`)
					require.Equal(t, want, outEffort, model+"/"+effortField)
				} else {
					require.Empty(t, outEffort, model+"/"+effortField)
				}
			}
		}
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
	// Prod incident path: NewAPI/tokensea chat identity with tools + non-none effort.
	gin.SetMode(gin.TestMode)
	oldDispatch := dispatchNewAPIChatCompletions
	t.Cleanup(func() { dispatchNewAPIChatCompletions = oldDispatch })

	var capturedBody []byte
	dispatchNewAPIChatCompletions = func(_ context.Context, c *gin.Context, _ bridge.ChannelContextInput, body []byte) (*bridge.DispatchOutcome, *newapitypes.NewAPIError) {
		capturedBody = append([]byte(nil), body...)
		c.Writer.Header().Set("Content-Type", "application/json")
		c.Writer.WriteHeader(http.StatusOK)
		_, _ = c.Writer.Write([]byte(`{"id":"chatcmpl_bridge","object":"chat.completion","model":"gpt-6.2-sol","choices":[{"index":0,"message":{"role":"assistant","content":"ok"},"finish_reason":"stop"}],"usage":{"prompt_tokens":3,"completion_tokens":1,"total_tokens":4}}`))
		return &bridge.DispatchOutcome{
			Usage:         &newapidto.Usage{PromptTokens: 3, CompletionTokens: 1, TotalTokens: 4},
			Model:         "gpt-6.2-sol",
			UpstreamModel: "gpt-6.2-sol",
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
	body := []byte(`{"model":"gpt-6.2-sol","reasoning_effort":"high","stream":false,"tools":[{"type":"function","function":{"name":"lookup","parameters":{"type":"object"}}}],"messages":[{"role":"user","content":"hello"}]}`)
	rec := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(rec)
	c.Request = httptest.NewRequest(http.MethodPost, "/v1/chat/completions", bytes.NewReader(body))
	c.Request.Header.Set("Content-Type", "application/json")

	result, err := (&OpenAIGatewayService{}).ForwardAsChatCompletionsDispatched(context.Background(), c, account, body, "", "")
	require.NoError(t, err)
	require.NotNil(t, result)
	// Regression 2026-12-16: the old contract asserted "NewAPI chat dispatch must pin reasoning_effort=none for gpt-6.2-sol tools", which produced 4306 upstream "does not support 'none'" 400s on account 139. The client's medium/high must now pass through unchanged on native Chat; only Responses->Chat fallback pins.
	require.Equal(t, "high", gjson.GetBytes(capturedBody, "reasoning_effort").String(),
		"NewAPI chat dispatch must keep client reasoning_effort for gpt-6.2-sol tools")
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
	for _, model := range []string{"gpt-5.6-sol", "gpt-6.1-sol", "gpt-6.2-sol"} {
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
// gpt-6.2/6.3 native Chat MUST keep the client's effort (tokensea rejects none,
// 4306 prod 400s), while the same models on the Responses->Chat fallback MUST
// still pin none (their fallback Chat upstream demands it). Collapsing the two
// predicates — as the earlier effort PRs did — reintroduces one bug or the other.
func TestNativeChatVsResponsesFallbackEffortRulesAreSplit(t *testing.T) {
	t.Parallel()
	body := []byte(`{"model":"x","reasoning_effort":"medium","tools":[{"type":"function","function":{"name":"lookup"}}],"messages":[{"role":"user","content":"hi"}]}`)
	for _, model := range []string{"gpt-6.2-sol", "gpt-6.2-astra", "gpt-6.3-astra"} {
		t.Run(model, func(t *testing.T) {
			native, err := shapeOpenAIChatToolsReasoningEffort(body, model)
			require.NoError(t, err)
			require.Equal(t, "medium", gjson.GetBytes(native, "reasoning_effort").String(),
				"native Chat must not pin none on %s", model)

			fallback, err := shapeResponsesToChatToolsReasoningEffort(body, model)
			require.NoError(t, err)
			require.Equal(t, "none", gjson.GetBytes(fallback, "reasoning_effort").String(),
				"Responses->Chat fallback must still pin none on %s", model)
		})
	}
	// gpt-6-astra is a distinct family: never pinned on either path.
	for _, shape := range []func([]byte, string) ([]byte, error){
		shapeOpenAIChatToolsReasoningEffort,
		shapeResponsesToChatToolsReasoningEffort,
	} {
		got, err := shape(body, "gpt-6-astra")
		require.NoError(t, err)
		require.Equal(t, "medium", gjson.GetBytes(got, "reasoning_effort").String())
	}
}
