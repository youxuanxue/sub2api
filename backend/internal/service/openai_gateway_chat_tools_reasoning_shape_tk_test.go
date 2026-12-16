//go:build unit

package service

import (
	"bytes"
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	newapiconstant "github.com/QuantumNous/new-api/constant"
	newapidto "github.com/QuantumNous/new-api/dto"
	newapitypes "github.com/QuantumNous/new-api/types"
	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/Wei-Shaw/sub2api/internal/relay/bridge"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"
)

func TestShapeOpenAIChatToolsReasoningEffort(t *testing.T) {
	t.Parallel()
	body := []byte(`{"model":"gpt-6.2-sol","reasoning_effort":"high","reasoning":{"effort":"max"},"tools":[{"type":"function","function":{"name":"lookup"}}],"messages":[{"role":"user","content":"hi"}]}`)
	got, err := shapeOpenAIChatToolsReasoningEffort(body, "gpt-6.2-sol")
	require.NoError(t, err)
	require.Equal(t, "none", gjson.GetBytes(got, "reasoning_effort").String())
	require.Equal(t, "none", gjson.GetBytes(got, "reasoning.effort").String())

	unchanged, err := shapeOpenAIChatToolsReasoningEffort(body, "gpt-6.1-sol")
	require.NoError(t, err)
	require.Equal(t, string(body), string(unchanged))

	noTools := []byte(`{"model":"gpt-6.2-sol","reasoning_effort":"high","messages":[{"role":"user","content":"hi"}]}`)
	kept, err := shapeOpenAIChatToolsReasoningEffort(noTools, "gpt-6.2-sol")
	require.NoError(t, err)
	require.Equal(t, "high", gjson.GetBytes(kept, "reasoning_effort").String())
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
	for _, model := range []string{"gpt-6.2-sol", "gpt-6.2-astra", "gpt-6-sol", "gpt-6-luna"} {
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
			require.Equal(t, "none", gjson.GetBytes(upstream.lastBody, "reasoning_effort").String(), model)
			require.Len(t, gjson.GetBytes(upstream.lastBody, "tools").Array(), 1)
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
	require.Equal(t, "none", gjson.GetBytes(capturedBody, "reasoning_effort").String(),
		"NewAPI chat dispatch must pin reasoning_effort=none for gpt-6.2-sol tools")
	require.Len(t, gjson.GetBytes(capturedBody, "tools").Array(), 1)
}
