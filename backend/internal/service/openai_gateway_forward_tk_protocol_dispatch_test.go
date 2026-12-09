package service

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	newapiconstant "github.com/QuantumNous/new-api/constant"
	newapidto "github.com/QuantumNous/new-api/dto"
	newapitypes "github.com/QuantumNous/new-api/types"
	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/Wei-Shaw/sub2api/internal/engine/protocolrouter"
	"github.com/Wei-Shaw/sub2api/internal/pkg/openai_compat"
	"github.com/Wei-Shaw/sub2api/internal/pkg/tlsfingerprint"
	"github.com/Wei-Shaw/sub2api/internal/relay/bridge"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"
)

type protocolDispatchHTTPUpstream struct {
	requests []*http.Request
}

func (u *protocolDispatchHTTPUpstream) Do(req *http.Request, _ string, _ int64, _ int) (*http.Response, error) {
	if req != nil && req.Body != nil {
		body, _ := io.ReadAll(req.Body)
		_ = req.Body.Close()
		req.Body = io.NopCloser(bytes.NewReader(body))
	}
	u.requests = append(u.requests, req)
	return &http.Response{
		StatusCode: http.StatusOK,
		Header:     http.Header{"Content-Type": []string{"application/json"}},
		Body: io.NopCloser(strings.NewReader(
			`{"id":"resp_1","object":"response","status":"completed","output":[],"usage":{"input_tokens":1,"output_tokens":1}}`,
		)),
	}, nil
}

func (u *protocolDispatchHTTPUpstream) DoWithTLS(req *http.Request, proxyURL string, accountID int64, concurrency int, _ *tlsfingerprint.Profile) (*http.Response, error) {
	return u.Do(req, proxyURL, accountID, concurrency)
}

func TestTkTryRouteOpenAIForwardProtocol_OAuthContinuesNativeResponses(t *testing.T) {
	gin.SetMode(gin.TestMode)
	rec := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(rec)
	c.Request = httptest.NewRequest(http.MethodPost, "/v1/responses", nil)

	svc := &OpenAIGatewayService{}
	account := &Account{Platform: PlatformOpenAI, Type: AccountTypeOAuth}
	body := []byte(`{"model":"gpt-5","input":"hi"}`)

	result, outBody, handled, err := svc.tkTryRouteOpenAIForwardProtocol(context.Background(), c, account, body, "gpt-5")
	require.NoError(t, err)
	require.False(t, handled, "OAuth must fall through to native Responses transport")
	require.Nil(t, result)
	require.Equal(t, body, outBody)
}

func TestTkTryRouteOpenAIForwardProtocol_APIKeyNormalizeMutatesOutBodyThenContinues(t *testing.T) {
	gin.SetMode(gin.TestMode)
	rec := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(rec)
	c.Request = httptest.NewRequest(http.MethodPost, "/v1/responses", nil)

	svc := &OpenAIGatewayService{}
	account := &Account{
		Platform: PlatformOpenAI,
		Type:     AccountTypeAPIKey,
		Credentials: map[string]any{
			"api_key":  "sk-test",
			"base_url": "https://api.openai.com",
		},
		// Extra empty → ShouldUseResponsesAPI true → shouldForward false.
		Extra: map[string]any{},
	}
	body := []byte(`{"model":"gpt-5","input":"hi","parallel_tool_calls":true}`)

	result, outBody, handled, err := svc.tkTryRouteOpenAIForwardProtocol(context.Background(), c, account, body, "gpt-5")
	require.NoError(t, err)
	require.False(t, handled, "after normalize, native Responses must continue when Extra allows Responses")
	require.Nil(t, result)
	require.NotEqual(t, string(body), string(outBody), "normalize must strip parallel_tool_calls without tools")
	require.NotContains(t, string(outBody), "parallel_tool_calls")
}

func TestTkTryRouteOpenAIForwardProtocol_CloudwiseRawChatAfterNormalize(t *testing.T) {
	gin.SetMode(gin.TestMode)
	upstream := &protocolDispatchHTTPUpstream{}
	svc := &OpenAIGatewayService{
		cfg: &config.Config{Security: config.SecurityConfig{URLAllowlist: config.URLAllowlistConfig{
			Enabled:           false,
			AllowInsecureHTTP: true,
		}}},
		httpUpstream: upstream,
	}
	rec := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(rec)
	c.Request = httptest.NewRequest(http.MethodPost, "/v1/responses", bytes.NewReader(nil))

	account := &Account{
		Platform: PlatformOpenAI,
		Type:     AccountTypeAPIKey,
		Credentials: map[string]any{
			"api_key":  "sk-cloudwise",
			"base_url": "https://api.cloudwise.ai/api",
		},
	}
	require.True(t, account.IsOpenAICloudwiseRelay())
	body := []byte(`{"model":"gpt-5","input":"hi","parallel_tool_calls":true}`)

	result, outBody, handled, err := svc.tkTryRouteOpenAIForwardProtocol(context.Background(), c, account, body, "gpt-5")
	require.NoError(t, err)
	require.True(t, handled, "cloudwise dual-stack must route via raw Chat Completions")
	require.NotNil(t, result)
	require.NotContains(t, string(outBody), "parallel_tool_calls", "normalize must run BEFORE shouldForward raw-CC")
	require.NotEmpty(t, upstream.requests, "raw-CC path must hit upstream")
	require.Contains(t, upstream.requests[0].URL.Path, "chat/completions")
}

func TestTkTryRouteOpenAIForwardProtocol_AnthropicProtocolBeforeRawChat(t *testing.T) {
	gin.SetMode(gin.TestMode)
	upstream := &protocolDispatchHTTPUpstream{}
	svc := &OpenAIGatewayService{
		cfg: &config.Config{Security: config.SecurityConfig{URLAllowlist: config.URLAllowlistConfig{
			Enabled:           false,
			AllowInsecureHTTP: true,
		}}},
		httpUpstream: upstream,
	}
	rec := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(rec)
	c.Request = httptest.NewRequest(http.MethodPost, "/v1/responses", nil)

	account := &Account{
		Platform: PlatformKimi,
		Type:     AccountTypeAPIKey,
		Credentials: map[string]any{
			"api_key":      "sk-kimi",
			"base_url":     "http://kimi.example",
			"api_protocol": APIProtocolAnthropic,
		},
	}
	require.True(t, account.IsAnthropicProtocol())
	require.True(t, account.IsCNProvider())

	body := []byte(`{"model":"kimi-k2","input":"hi"}`)
	_, _, handled, _ := svc.tkTryRouteOpenAIForwardProtocol(context.Background(), c, account, body, "kimi-k2")
	// Native Anthropic conversion may error without full fixtures; what matters is
	// handled=true (Anthropic branch taken) and NOT chat/completions upstream.
	require.True(t, handled, "Anthropic protocol must short-circuit before raw-CC")
	for _, req := range upstream.requests {
		require.NotContains(t, req.URL.Path, "chat/completions", "must not fall through to raw-CC URL construction")
	}
}

func TestTkTryRouteOpenAIForwardProtocol_UnsupportedPlannedTargetErrors(t *testing.T) {
	gin.SetMode(gin.TestMode)
	rec := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(rec)
	c.Request = httptest.NewRequest(http.MethodPost, "/v1/responses", nil)

	// ChatCompletions→Gemini is a legal plan target that Forward's companion
	// switch does not implement (defensive default arm).
	account := &Account{
		ID:       902,
		Platform: PlatformAntigravity,
		Type:     AccountTypeOAuth,
		Credentials: map[string]any{
			"access_token":  "ag-token",
			"project_id":    "ag-project",
			"model_mapping": map[string]any{"gemini-2.5-flash": "gemini-2.5-flash"},
		},
		Extra: map[string]any{SupportedProtocolsExtraKey: []any{string(protocolrouter.ProtocolGeminiGenerateContent)}},
	}
	attachTestProtocolCapability(account, protocolrouter.ProtocolGeminiGenerateContent)
	snapshot, err := ProtocolAccountSnapshot(account, "gemini-2.5-flash")
	require.NoError(t, err)
	req, err := protocolrouter.NewCanonicalRequest(protocolrouter.CanonicalRequestInput{
		InboundProtocol: protocolrouter.ProtocolChatCompletions,
		RequestedModel:  "gemini-2.5-flash",
		Profile:         protocolrouter.RequestProfile{ContentKinds: protocolrouter.ContentText},
		Body:            []byte(`{"model":"gemini-2.5-flash","messages":[{"role":"user","content":"hi"}]}`),
	})
	require.NoError(t, err)
	plan, err := NewProtocolRouter().Plan(req, snapshot)
	require.NoError(t, err)
	require.Equal(t, protocolrouter.ProtocolGeminiGenerateContent, plan.TargetProtocol())

	ctx := withProtocolExecutionPlan(context.Background(), plan)
	svc := &OpenAIGatewayService{}

	result, _, handled, routeErr := svc.tkTryRouteOpenAIForwardProtocol(ctx, c, account, []byte(`{}`), "gemini-2.5-flash")
	require.True(t, handled)
	require.Nil(t, result)
	require.Error(t, routeErr)
	require.Contains(t, routeErr.Error(), "unsupported selected protocol target")
}

func newAPIGeminiChatOnlyAccount() *Account {
	account := &Account{
		ID:          644,
		Name:        "tokensea/gemini",
		Platform:    PlatformNewAPI,
		Type:        AccountTypeAPIKey,
		ChannelType: newapiconstant.ChannelTypeGemini,
		Credentials: map[string]any{
			"api_key":  "sk-newapi-gemini",
			"base_url": "https://agent.tokensea.ai",
			"model_mapping": map[string]any{
				"gemini-4-neon": "gemini-4-neon",
			},
		},
		Extra: map[string]any{
			SupportedProtocolsExtraKey:          []any{string(protocolrouter.ProtocolChatCompletions)},
			openai_compat.ExtraKeyResponsesMode: string(openai_compat.ResponsesSupportModeForceChatCompletions),
		},
		Status:      StatusActive,
		Schedulable: true,
	}
	attachTestProtocolCapability(account, protocolrouter.ProtocolChatCompletions)
	return account
}

func TestTkTryRouteOpenAIForwardProtocol_NewAPIGeminiForceChatUsesBridge(t *testing.T) {
	gin.SetMode(gin.TestMode)

	oldChat := dispatchNewAPIChatCompletions
	t.Cleanup(func() { dispatchNewAPIChatCompletions = oldChat })

	var capturedChannelType int
	var capturedChatBody []byte
	bridgeCalled := false
	dispatchNewAPIChatCompletions = func(_ context.Context, c *gin.Context, in bridge.ChannelContextInput, body []byte) (*bridge.DispatchOutcome, *newapitypes.NewAPIError) {
		bridgeCalled = true
		capturedChannelType = in.ChannelType
		capturedChatBody = append([]byte(nil), body...)
		c.Writer.Header().Set("Content-Type", "application/json")
		c.Writer.WriteHeader(http.StatusOK)
		_, _ = c.Writer.Write([]byte(`{"id":"chatcmpl_gemini_bridge","object":"chat.completion","model":"gemini-4-neon","choices":[{"index":0,"message":{"role":"assistant","content":"ok"},"finish_reason":"stop"}],"usage":{"prompt_tokens":3,"completion_tokens":2,"total_tokens":5}}`))
		return &bridge.DispatchOutcome{
			Usage:         &newapidto.Usage{PromptTokens: 3, CompletionTokens: 2, TotalTokens: 5},
			Model:         "gemini-4-neon",
			UpstreamModel: "gemini-4-neon",
			Stream:        false,
		}, nil
	}

	upstream := &protocolDispatchHTTPUpstream{}
	svc := &OpenAIGatewayService{httpUpstream: upstream}
	account := newAPIGeminiChatOnlyAccount()
	require.True(t, svc.ShouldDispatchToNewAPIBridge(account, BridgeEndpointChatCompletions))
	require.True(t, shouldForwardOpenAIResponsesViaRawChatCompletions(account))

	body := []byte(`{"model":"gemini-4-neon","input":"hello","stream":false}`)
	rec := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(rec)
	c.Request = httptest.NewRequest(http.MethodPost, "/v1/responses", bytes.NewReader(body))
	c.Request.Header.Set("Content-Type", "application/json")

	result, _, handled, err := svc.tkTryRouteOpenAIForwardProtocol(context.Background(), c, account, body, "gemini-4-neon")
	require.NoError(t, err)
	require.True(t, handled)
	require.NotNil(t, result)
	require.True(t, bridgeCalled, "NewAPI Gemini force-chat must use in-process bridge")
	require.Empty(t, upstream.requests, "must not raw-HTTP the supplier /v1/chat/completions")
	require.Equal(t, newapiconstant.ChannelTypeGemini, capturedChannelType)
	require.False(t, gjson.GetBytes(capturedChatBody, "input").Exists())
	require.Equal(t, "hello", gjson.GetBytes(capturedChatBody, "messages.0.content").String())
	require.Equal(t, "response", gjson.Get(rec.Body.String(), "object").String())
	require.Equal(t, "ok", gjson.Get(rec.Body.String(), "output.0.content.0.text").String())
}

func TestTkTryRouteOpenAIForwardProtocol_NewAPIGeminiPlannedChatUsesBridge(t *testing.T) {
	gin.SetMode(gin.TestMode)

	oldChat := dispatchNewAPIChatCompletions
	t.Cleanup(func() { dispatchNewAPIChatCompletions = oldChat })

	bridgeCalled := false
	dispatchNewAPIChatCompletions = func(_ context.Context, c *gin.Context, _ bridge.ChannelContextInput, body []byte) (*bridge.DispatchOutcome, *newapitypes.NewAPIError) {
		bridgeCalled = true
		require.Equal(t, "hello", gjson.GetBytes(body, "messages.0.content").String())
		c.Writer.Header().Set("Content-Type", "application/json")
		c.Writer.WriteHeader(http.StatusOK)
		_, _ = c.Writer.Write([]byte(`{"id":"chatcmpl_gemini_planned","object":"chat.completion","model":"gemini-4-neon","choices":[{"index":0,"message":{"role":"assistant","content":"ok"},"finish_reason":"stop"}],"usage":{"prompt_tokens":1,"completion_tokens":1,"total_tokens":2}}`))
		return &bridge.DispatchOutcome{
			Usage:         &newapidto.Usage{PromptTokens: 1, CompletionTokens: 1, TotalTokens: 2},
			Model:         "gemini-4-neon",
			UpstreamModel: "gemini-4-neon",
			Stream:        false,
		}, nil
	}

	upstream := &protocolDispatchHTTPUpstream{}
	svc := &OpenAIGatewayService{httpUpstream: upstream}
	account := newAPIGeminiChatOnlyAccount()
	body := []byte(`{"model":"gemini-4-neon","input":"hello","stream":false}`)
	req, err := protocolrouter.ParseCanonicalRequest(protocolrouter.ProtocolResponses, protocolrouter.ResponsesPathRoot, "gemini-4-neon", false, body)
	require.NoError(t, err)
	snapshot, err := protocolAccountSnapshotForRequest(account, req)
	require.NoError(t, err)
	plan, err := NewProtocolRouter().Plan(req, snapshot)
	require.NoError(t, err)
	require.Equal(t, protocolrouter.ProtocolChatCompletions, plan.TargetProtocol())
	require.Equal(t, protocolrouter.AdapterResponsesToChat, plan.AdapterID())

	rec := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(rec)
	c.Request = httptest.NewRequest(http.MethodPost, "/v1/responses", bytes.NewReader(body))
	c.Request.Header.Set("Content-Type", "application/json")

	ctx := withProtocolExecutionPlan(context.Background(), plan)
	result, _, handled, routeErr := svc.tkTryRouteOpenAIForwardProtocol(ctx, c, account, body, "gemini-4-neon")
	require.NoError(t, routeErr)
	require.True(t, handled)
	require.NotNil(t, result)
	require.True(t, bridgeCalled, "Responses→Chat plan on NewAPI Gemini must use bridge")
	require.Empty(t, upstream.requests, "planned chat fallback must not raw-HTTP supplier")
	require.Equal(t, http.StatusOK, rec.Code)
	require.Equal(t, "ok", gjson.Get(rec.Body.String(), "output.0.content.0.text").String())
}

func TestTkTryRouteOpenAIForwardProtocol_NewAPIGeminiBridgeMissingKeyFailsClosed(t *testing.T) {
	gin.SetMode(gin.TestMode)

	oldChat := dispatchNewAPIChatCompletions
	t.Cleanup(func() { dispatchNewAPIChatCompletions = oldChat })
	dispatchNewAPIChatCompletions = func(context.Context, *gin.Context, bridge.ChannelContextInput, []byte) (*bridge.DispatchOutcome, *newapitypes.NewAPIError) {
		t.Fatal("bridge dispatch must not run without api_key")
		return nil, newapitypes.NewError(errors.New("unreachable"), newapitypes.ErrorCodeConvertRequestFailed)
	}

	account := newAPIGeminiChatOnlyAccount()
	delete(account.Credentials, "api_key")
	body := []byte(`{"model":"gemini-4-neon","input":"hello"}`)
	rec := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(rec)
	c.Request = httptest.NewRequest(http.MethodPost, "/v1/responses", bytes.NewReader(body))

	svc := &OpenAIGatewayService{}
	result, _, handled, err := svc.tkTryRouteOpenAIForwardProtocol(context.Background(), c, account, body, "gemini-4-neon")
	require.True(t, handled)
	require.Nil(t, result)
	require.Error(t, err)
	var relay *NewAPIRelayError
	require.ErrorAs(t, err, &relay)
}
