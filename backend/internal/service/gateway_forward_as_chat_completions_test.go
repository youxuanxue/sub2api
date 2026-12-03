//go:build unit

package service

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/Wei-Shaw/sub2api/internal/engine/protocolrouter"
	"github.com/Wei-Shaw/sub2api/internal/pkg/tlsfingerprint"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"
	"io"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"
)

type ccAnthropicSSEErrorUpstream struct {
	body string
}

func (u *ccAnthropicSSEErrorUpstream) Do(*http.Request, string, int64, int) (*http.Response, error) {
	return nil, fmt.Errorf("unexpected Do call")
}

func (u *ccAnthropicSSEErrorUpstream) DoWithTLS(*http.Request, string, int64, int, *tlsfingerprint.Profile) (*http.Response, error) {
	return &http.Response{
		StatusCode: http.StatusOK,
		Header: http.Header{
			"Content-Type": []string{"text/event-stream"},
			"x-request-id": []string{"rid_cc_sse_error"},
		},
		Body: io.NopCloser(strings.NewReader(u.body)),
	}, nil
}

func TestExtractCCReasoningEffortFromBody(t *testing.T) {
	t.Parallel()

	t.Run("nested reasoning.effort", func(t *testing.T) {
		got := extractCCReasoningEffortFromBody([]byte(`{"reasoning":{"effort":"HIGH"}}`))
		require.NotNil(t, got)
		require.Equal(t, "high", *got)
	})

	t.Run("flat reasoning_effort", func(t *testing.T) {
		got := extractCCReasoningEffortFromBody([]byte(`{"reasoning_effort":"x-high"}`))
		require.NotNil(t, got)
		require.Equal(t, "xhigh", *got)
	})

	t.Run("DeepSeek max", func(t *testing.T) {
		got := extractCCReasoningEffortFromBody([]byte(`{"model":"deepseek-v4-flash","reasoning_effort":"Max"}`))
		require.NotNil(t, got)
		require.Equal(t, "max", *got)
	})

	t.Run("mapped Kimi alias max", func(t *testing.T) {
		got := extractCCReasoningEffortFromBody(
			[]byte(`{"model":"public-alias","reasoning_effort":"max"}`),
			"kimi-k3",
			"public-alias",
		)
		require.NotNil(t, got)
		require.Equal(t, "max", *got)
	})

	t.Run("legacy model max", func(t *testing.T) {
		got := extractCCReasoningEffortFromBody([]byte(`{"model":"gpt-5.5","reasoning_effort":"max"}`))
		require.NotNil(t, got)
		require.Equal(t, "xhigh", *got)
	})

	t.Run("missing effort", func(t *testing.T) {
		require.Nil(t, extractCCReasoningEffortFromBody([]byte(`{"model":"gpt-5"}`)))
	})
}

func TestHandleCCBufferedFromAnthropic_PreservesMessageStartCacheUsageAndReasoning(t *testing.T) {
	t.Parallel()
	gin.SetMode(gin.TestMode)

	rec := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(rec)

	reasoningEffort := "high"
	resp := &http.Response{
		Header: http.Header{"x-request-id": []string{"rid_cc_buffered"}},
		Body: io.NopCloser(strings.NewReader(strings.Join([]string{
			`event: message_start`,
			`data: {"type":"message_start","message":{"id":"msg_1","type":"message","role":"assistant","content":[],"model":"claude-sonnet-4.5","stop_reason":"","usage":{"input_tokens":12,"cache_read_input_tokens":9,"cache_creation_input_tokens":5,"cache_creation":{"ephemeral_5m_input_tokens":2,"ephemeral_1h_input_tokens":3}}}}`,
			``,
			`event: content_block_start`,
			`data: {"type":"content_block_start","index":0,"content_block":{"type":"text","text":"hello"}}`,
			``,
			`event: message_delta`,
			`data: {"type":"message_delta","delta":{"stop_reason":"end_turn"},"usage":{"output_tokens":7}}`,
			``,
		}, "\n"))),
	}

	svc := &GatewayService{}
	result, err := svc.handleCCBufferedFromAnthropic(resp, c, nil, "gpt-5", "claude-sonnet-4.5", &reasoningEffort, time.Now())
	require.NoError(t, err)
	require.NotNil(t, result)
	require.Equal(t, 12, result.Usage.InputTokens)
	require.Equal(t, 7, result.Usage.OutputTokens)
	require.Equal(t, 9, result.Usage.CacheReadInputTokens)
	require.Equal(t, 5, result.Usage.CacheCreationInputTokens)
	require.Equal(t, 2, result.Usage.CacheCreation5mTokens)
	require.Equal(t, 3, result.Usage.CacheCreation1hTokens)
	require.NotNil(t, result.ReasoningEffort)
	require.Equal(t, "high", *result.ReasoningEffort)
}

func TestHandleCCBufferedFromAnthropic_InsufficientBalanceReturnsAttributed402Failover(t *testing.T) {
	t.Parallel()
	gin.SetMode(gin.TestMode)

	rec := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(rec)
	upstreamBody := strings.Join([]string{
		`event: error`,
		`data: {"type":"error","error":{"type":"api_error","message":"Insufficient balance"}}`,
		``,
	}, "\n")
	resp := &http.Response{
		Header: http.Header{"x-request-id": []string{"rid_cc_buffered_error"}},
		Body:   io.NopCloser(strings.NewReader(upstreamBody)),
	}
	account := &Account{
		ID:          93,
		Name:        "anthropic-buffered-error",
		Platform:    PlatformAnthropic,
		Type:        AccountTypeAPIKey,
		Status:      StatusActive,
		Schedulable: true,
		Credentials: map[string]any{
			"base_url": "https://cloudwise.example/api",
		},
	}

	svc := &GatewayService{}
	result, err := svc.handleCCBufferedFromAnthropic(resp, c, account, "claude-opus-4-8", "claude-opus-4-8", nil, time.Now())
	require.Nil(t, result)
	var failoverErr *UpstreamFailoverError
	require.ErrorAs(t, err, &failoverErr)
	require.Equal(t, http.StatusPaymentRequired, failoverErr.StatusCode)
	require.Contains(t, string(failoverErr.ResponseBody), "Insufficient balance")
	requireUpstreamAttributed(t, c, http.StatusPaymentRequired)
	require.Empty(t, rec.Body.String(), "buffered upstream failure must remain uncommitted so a healthy account can serve the request")
}

func TestForwardAsChatCompletions_BufferedBalanceSSEErrorBecomes402Failover(t *testing.T) {
	gin.SetMode(gin.TestMode)

	body := []byte(`{"model":"claude-opus-4-8","messages":[{"role":"user","content":"hi"}],"max_tokens":32,"stream":false}`)
	rec := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(rec)
	c.Request = httptest.NewRequest(http.MethodPost, "/v1/chat/completions", bytes.NewReader(body))
	c.Request.Header.Set("Content-Type", "application/json")

	upstream := &ccAnthropicSSEErrorUpstream{body: strings.Join([]string{
		`event: error`,
		`data: {"type":"error","error":{"type":"api_error","message":"Insufficient balance"}}`,
		``,
	}, "\n")}
	svc := &GatewayService{
		cfg:                 &config.Config{},
		httpUpstream:        upstream,
		tlsFPProfileService: &TLSFingerprintProfileService{},
	}
	account := &Account{
		ID:          94,
		Name:        "cloudwise",
		Platform:    PlatformAnthropic,
		Type:        AccountTypeAPIKey,
		Status:      StatusActive,
		Schedulable: true,
		Concurrency: 1,
		Credentials: map[string]any{
			"api_key":  "test-key",
			"base_url": "https://cloudwise.example/api",
		},
	}

	result, err := svc.ForwardAsChatCompletions(context.Background(), c, account, body, nil)
	require.Nil(t, result)
	var failoverErr *UpstreamFailoverError
	require.True(t, errors.As(err, &failoverErr), "SSE event:error must re-enter the account failover loop")
	require.Equal(t, http.StatusPaymentRequired, failoverErr.StatusCode)
	require.Contains(t, string(failoverErr.ResponseBody), "Insufficient balance")
	require.Empty(t, rec.Body.String(), "failover must remain uncommitted so a healthy account can serve the request")
}

// Kimi 等 Anthropic 兼容上游返回 SSE 紧凑格式（冒号后无空格），CC 桥此前按
// "event: " / "data: " 严格匹配会丢弃全部事件，最终报 "Upstream stream ended
// without a response"（#4653 同根因；#4657 只修了 /v1/responses 桥）。

func TestHandleCCBufferedFromAnthropic_CompactSSEFormat(t *testing.T) {
	t.Parallel()
	gin.SetMode(gin.TestMode)

	rec := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(rec)

	resp := &http.Response{
		Header: http.Header{"x-request-id": []string{"rid_cc_buffered_compact"}},
		Body: io.NopCloser(strings.NewReader(strings.Join([]string{
			`event:message_start`,
			`data:{"type":"message_start","message":{"id":"msg_c1","type":"message","role":"assistant","content":[],"model":"k3","stop_reason":"","usage":{"input_tokens":15,"cache_read_input_tokens":5,"cache_creation_input_tokens":2}}}`,
			``,
			`event:content_block_start`,
			`data:{"type":"content_block_start","index":0,"content_block":{"type":"text","text":"OK"}}`,
			``,
			`event:message_delta`,
			`data:{"type":"message_delta","delta":{"stop_reason":"end_turn"},"usage":{"output_tokens":3}}`,
			``,
		}, "\n"))),
	}

	svc := &GatewayService{}
	result, err := svc.handleCCBufferedFromAnthropic(resp, c, nil, "k3", "k3", nil, time.Now())
	require.NoError(t, err)
	require.NotNil(t, result)
	require.Equal(t, 15, result.Usage.InputTokens)
	require.Equal(t, 3, result.Usage.OutputTokens)
	require.Equal(t, 5, result.Usage.CacheReadInputTokens)
	require.Equal(t, 2, result.Usage.CacheCreationInputTokens)
	require.Contains(t, rec.Body.String(), `"OK"`, "紧凑格式事件必须被解析并产出响应内容")
}

func TestHandleCCStreamingFromAnthropic_CompactSSEFormat(t *testing.T) {
	t.Parallel()
	gin.SetMode(gin.TestMode)

	rec := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(rec)

	resp := &http.Response{
		Header: http.Header{"x-request-id": []string{"rid_cc_stream_compact"}},
		Body: io.NopCloser(strings.NewReader(strings.Join([]string{
			`event:message_start`,
			`data:{"type":"message_start","message":{"id":"msg_c2","type":"message","role":"assistant","content":[],"model":"k3","stop_reason":"","usage":{"input_tokens":21,"cache_read_input_tokens":6,"cache_creation_input_tokens":1}}}`,
			``,
			`event:content_block_start`,
			`data:{"type":"content_block_start","index":0,"content_block":{"type":"text","text":"OK"}}`,
			``,
			`event:message_delta`,
			`data:{"type":"message_delta","delta":{"stop_reason":"end_turn"},"usage":{"output_tokens":4}}`,
			``,
			`event:message_stop`,
			`data:{"type":"message_stop"}`,
			``,
		}, "\n"))),
	}

	svc := &GatewayService{}
	result, err := svc.handleCCStreamingFromAnthropic(resp, c, "k3", "k3", nil, time.Now(), true)
	require.NoError(t, err)
	require.NotNil(t, result)
	require.Equal(t, 21, result.Usage.InputTokens)
	require.Equal(t, 4, result.Usage.OutputTokens)
	require.Equal(t, 6, result.Usage.CacheReadInputTokens)
	require.Equal(t, 1, result.Usage.CacheCreationInputTokens)
	require.Contains(t, rec.Body.String(), `[DONE]`)
}

func TestHandleCCStreamingFromAnthropic_PreservesMessageStartCacheUsageAndReasoning(t *testing.T) {
	t.Parallel()
	gin.SetMode(gin.TestMode)

	rec := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(rec)

	reasoningEffort := "medium"
	resp := &http.Response{
		Header: http.Header{"x-request-id": []string{"rid_cc_stream"}},
		Body: io.NopCloser(strings.NewReader(strings.Join([]string{
			`event: message_start`,
			`data: {"type":"message_start","message":{"id":"msg_2","type":"message","role":"assistant","content":[],"model":"claude-sonnet-4.5","stop_reason":"","usage":{"input_tokens":20,"cache_read_input_tokens":11,"cache_creation_input_tokens":4}}}`,
			``,
			`event: content_block_start`,
			`data: {"type":"content_block_start","index":0,"content_block":{"type":"text","text":"hello"}}`,
			``,
			`event: message_delta`,
			`data: {"type":"message_delta","delta":{"stop_reason":"end_turn"},"usage":{"output_tokens":8}}`,
			``,
			`event: message_stop`,
			`data: {"type":"message_stop"}`,
			``,
		}, "\n"))),
	}

	svc := &GatewayService{}
	result, err := svc.handleCCStreamingFromAnthropic(resp, c, "gpt-5", "claude-sonnet-4.5", &reasoningEffort, time.Now(), true)
	require.NoError(t, err)
	require.NotNil(t, result)
	require.Equal(t, 20, result.Usage.InputTokens)
	require.Equal(t, 8, result.Usage.OutputTokens)
	require.Equal(t, 11, result.Usage.CacheReadInputTokens)
	require.Equal(t, 4, result.Usage.CacheCreationInputTokens)
	require.NotNil(t, result.ReasoningEffort)
	require.Equal(t, "medium", *result.ReasoningEffort)
	require.Contains(t, rec.Body.String(), `[DONE]`)
}

// Anthropic 在 usage.output_tokens_details.thinking_tokens 单列思考 token（output_tokens 的子集），
// 转成 Chat Completions 后应出现在 completion_tokens_details.reasoning_tokens，计费用的 output_tokens 不变。

type kiroCCUpstreamRecorder struct {
	lastReq *http.Request
}

func (u *kiroCCUpstreamRecorder) Do(*http.Request, string, int64, int) (*http.Response, error) {
	return nil, fmt.Errorf("unexpected Do call")
}

func (u *kiroCCUpstreamRecorder) DoWithTLS(req *http.Request, _ string, _ int64, _ int, _ *tlsfingerprint.Profile) (*http.Response, error) {
	u.lastReq = req
	frame := buildKiroEventStreamMessage("assistantResponseEvent",
		[]byte(`{"content":"KIRO-CC-OK","inputTokens":4,"outputTokens":5}`))
	frame = appendKiroTerminalStop(frame, "END_TURN")
	return &http.Response{
		StatusCode: http.StatusOK,
		Header:     make(http.Header),
		Body:       io.NopCloser(bytes.NewReader(frame)),
	}, nil
}

func (u *kiroCCUpstreamRecorder) lastReqBody() []byte {
	if u.lastReq == nil || u.lastReq.Body == nil {
		return nil
	}
	body, err := io.ReadAll(u.lastReq.Body)
	if err != nil {
		return nil
	}
	u.lastReq.Body = io.NopCloser(bytes.NewReader(body))
	return body
}

type relayHTTPUpstream struct {
	client *http.Client
}

func (u *relayHTTPUpstream) Do(req *http.Request, _ string, _ int64, _ int) (*http.Response, error) {
	return u.client.Do(req)
}

func (u *relayHTTPUpstream) DoWithTLS(req *http.Request, _ string, _ int64, _ int, _ *tlsfingerprint.Profile) (*http.Response, error) {
	return u.client.Do(req)
}

func TestForwardAsChatCompletions_KiroAccountBridgesViaKiroGateway(t *testing.T) {
	gin.SetMode(gin.TestMode)

	body := []byte(`{"model":"claude-sonnet-4-5","messages":[{"role":"user","content":"hi"}],"max_tokens":32,"stream":false}`)
	rec := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(rec)
	c.Request = httptest.NewRequest(http.MethodPost, "/v1/chat/completions", bytes.NewReader(body))
	c.Request.Header.Set("Content-Type", "application/json")

	upstream := &kiroCCUpstreamRecorder{}
	kiroGW := NewKiroGatewayService(upstream, nil, nil)
	svc := &GatewayService{
		cfg:          &config.Config{},
		httpUpstream: upstream,
		kiroGateway:  kiroGW,
	}
	account := newKiroAccountForTest()
	account.ID = 15

	result, err := svc.ForwardAsChatCompletions(context.Background(), c, account, body, nil)
	require.NoError(t, err)
	require.NotNil(t, result)
	require.Equal(t, "claude-sonnet-4-5", result.Model)
	require.False(t, result.Stream)
	require.Equal(t, "kiro-cache-estimated", result.BillingTier)
	require.Positive(t, result.Usage.InputTokens)
	require.Positive(t, result.Usage.OutputTokens)

	require.NotNil(t, upstream.lastReq)
	require.Contains(t, upstream.lastReq.URL.String(), "generateAssistantResponse")
	require.NotContains(t, upstream.lastReq.URL.Host, "anthropic.com")
	require.True(t, gjson.GetBytes(upstream.lastReqBody(), "conversationState").Exists())
	require.True(t, gjson.GetBytes(upstream.lastReqBody(), "profileArn").Exists())

	require.Equal(t, http.StatusOK, rec.Code)
	require.Equal(t, "chat.completion", gjson.GetBytes(rec.Body.Bytes(), "object").String())
	require.Equal(t, "claude-sonnet-4-5", gjson.GetBytes(rec.Body.Bytes(), "model").String())
	require.Equal(t, "KIRO-CC-OK", gjson.GetBytes(rec.Body.Bytes(), "choices.0.message.content").String())
	require.Equal(t, "stop", gjson.GetBytes(rec.Body.Bytes(), "choices.0.finish_reason").String())
	require.True(t, gjson.GetBytes(rec.Body.Bytes(), "usage").Exists())
}

func TestUS065_ForwardAsChatCompletions_KiroOversizedPayloadReturns400WithoutUpstream(t *testing.T) {
	gin.SetMode(gin.TestMode)

	body, err := json.Marshal(map[string]any{
		"model":    "claude-opus-5.5",
		"messages": []map[string]any{{"role": "user", "content": "preserve this current message"}},
		"tools": []map[string]any{{
			"type": "function",
			"function": map[string]any{
				"name": "oversized_tool",
				"parameters": map[string]any{
					"type":        "object",
					"description": strings.Repeat("x", 930*1024),
				},
			},
		}},
		"max_tokens": 16,
		"stream":     false,
	})
	require.NoError(t, err)

	rec := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(rec)
	c.Request = httptest.NewRequest(http.MethodPost, "/v1/chat/completions", bytes.NewReader(body))
	c.Request.Header.Set("Content-Type", "application/json")

	upstream := &kiroCCUpstreamRecorder{}
	kiroGW := NewKiroGatewayService(upstream, nil, nil)
	svc := &GatewayService{
		cfg:          &config.Config{},
		httpUpstream: upstream,
		kiroGateway:  kiroGW,
	}

	result, err := svc.ForwardAsChatCompletions(context.Background(), c, newKiroAccountForTest(), body, nil)
	require.Nil(t, result)
	var invalidRequestErr *KiroInvalidRequestError
	require.ErrorAs(t, err, &invalidRequestErr)
	// A local input-limit rejection is a 400 invalid_request_error: 413
	// request_too_large is the per-endpoint byte ceiling, and returning it for a
	// context overflow makes Anthropic-shaped clients report the model as
	// unavailable instead of the prompt being too long.
	require.True(t, invalidRequestErr.ContextOverflow)
	require.Equal(t, http.StatusRequestEntityTooLarge, invalidRequestErr.StatusCode, "internal status keeps the oversize origin")
	require.Equal(t, http.StatusBadRequest, invalidRequestErr.ClientStatusCode())
	require.Equal(t, "invalid_request_error", invalidRequestErr.ClientErrorType())
	var failoverErr *UpstreamFailoverError
	require.NotErrorAs(t, err, &failoverErr)

	require.Equal(t, http.StatusBadRequest, rec.Code)
	require.Equal(t, "invalid_request_error", gjson.GetBytes(rec.Body.Bytes(), "error.type").String())
	publicMsg := gjson.GetBytes(rec.Body.Bytes(), "error.message").String()
	require.Contains(t, publicMsg, "prompt is too long")
	require.Contains(t, publicMsg, "/compact")
	for _, leak := range []string{"Kiro", "kiro", "921600", "truncation"} {
		require.NotContains(t, publicMsg, leak)
	}
	require.Nil(t, upstream.lastReq, "oversized payload must not reach Kiro upstream")
}

func TestForwardAsChatCompletions_TransportErrorPersistsOpsEvent(t *testing.T) {
	gin.SetMode(gin.TestMode)

	const transportErr = `Post "https://upstream.example.test/v1/messages?key=secret": http2: server sent GOAWAY`
	upstream := &failingOpenAIHTTPUpstream{err: errors.New(transportErr)}
	body := []byte(`{"model":"claude-sonnet-4-5","messages":[{"role":"user","content":"hi"}],"max_tokens":32,"stream":false}`)
	rec := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(rec)
	c.Request = httptest.NewRequest(http.MethodPost, "/v1/chat/completions", bytes.NewReader(body))
	c.Request.Header.Set("Content-Type", "application/json")

	svc := &GatewayService{
		cfg:          &config.Config{},
		httpUpstream: upstream,
	}
	account := &Account{
		ID:       66,
		Name:     "kiro-us6",
		Platform: PlatformAnthropic,
		Type:     AccountTypeAPIKey,
		Credentials: map[string]any{
			"api_key":  "relay-key",
			"base_url": "https://upstream.example.test",
		},
	}

	result, err := svc.ForwardAsChatCompletions(context.Background(), c, account, body, nil)
	require.Nil(t, result)
	require.Error(t, err)
	var failoverErr *UpstreamFailoverError
	require.True(t, errors.As(err, &failoverErr), "transport errors must enter shared UpstreamFailoverError owner, got %T: %v", err, err)
	require.Equal(t, http.StatusBadGateway, failoverErr.StatusCode)
	require.True(t, failoverErr.ShouldRetryNextAccount(), "handler must be able to switch accounts")
	// Handler owns the client response; writing here would block failover.
	require.False(t, c.Writer.Written(), "service must not commit the CC error body before failover")
	require.Equal(t, http.StatusOK, rec.Code)
	require.Empty(t, rec.Body.String())

	msg, ok := c.Get(OpsUpstreamErrorMessageKey)
	require.True(t, ok)
	require.Contains(t, msg.(string), "http2: server sent GOAWAY")
	require.NotContains(t, msg.(string), "secret")

	raw, ok := c.Get(OpsUpstreamErrorsKey)
	require.True(t, ok)
	events, ok := raw.([]*OpsUpstreamErrorEvent)
	require.True(t, ok)
	require.Len(t, events, 1)
	require.Equal(t, "request_error", events[0].Kind)
	require.Equal(t, int64(66), events[0].AccountID)
	require.Equal(t, "kiro-us6", events[0].AccountName)
	require.Contains(t, events[0].Message, "http2: server sent GOAWAY")
	require.NotContains(t, events[0].Message, "secret")
	require.Equal(t, "https://upstream.example.test/v1/messages", events[0].UpstreamURL)
}

type failingReadCloser struct {
	err error
}

func (r failingReadCloser) Read([]byte) (int, error) { return 0, r.err }

func (r failingReadCloser) Close() error { return nil }

func TestHandleCCBufferedFromAnthropicJSON_ReadErrorReturnsFailoverUncommitted(t *testing.T) {
	t.Parallel()
	gin.SetMode(gin.TestMode)

	rec := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(rec)
	resp := &http.Response{
		StatusCode: http.StatusOK,
		Header:     http.Header{"Content-Type": []string{"application/json"}, "x-request-id": []string{"rid-cc-json-read"}},
		Body:       failingReadCloser{err: io.ErrUnexpectedEOF},
	}
	account := &Account{ID: 77, Name: "cc-json-read", Platform: PlatformAnthropic}

	result, err := (&GatewayService{}).handleCCBufferedFromAnthropicJSON(
		resp, c, account, "claude-sonnet-4-5", "claude-sonnet-4-5", nil, time.Now(),
	)

	require.Nil(t, result)
	var failoverErr *UpstreamFailoverError
	require.True(t, errors.As(err, &failoverErr), "JSON body read failure must enter UpstreamFailoverError, got %T: %v", err, err)
	require.Equal(t, http.StatusBadGateway, failoverErr.StatusCode)
	require.True(t, failoverErr.ShouldRetryNextAccount())
	require.False(t, c.Writer.Written(), "must not commit CC 502 before handler failover")
	require.Empty(t, rec.Body.String())
}

func TestTkCCPreservesKiroUpstreamStream(t *testing.T) {
	t.Parallel()
	kiro := &Account{Platform: PlatformKiro}
	oauth := &Account{Platform: PlatformAnthropic, Type: AccountTypeOAuth}
	require.True(t, tkCCPreservesKiroUpstreamStream(kiro, false))
	require.False(t, tkCCPreservesKiroUpstreamStream(oauth, false))
	require.True(t, tkCCPreservesKiroUpstreamStream(oauth, true))
}

func TestHandleCCBufferedFromAnthropicJSON_InvalidJSONReturnsFailoverUncommitted(t *testing.T) {
	t.Parallel()
	gin.SetMode(gin.TestMode)

	rec := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(rec)
	c.Request = httptest.NewRequest(http.MethodPost, "/v1/chat/completions", nil)
	body := []byte("(upstream request failed)")
	resp := &http.Response{
		StatusCode: http.StatusOK,
		Header:     http.Header{"Content-Type": []string{"application/json"}, "x-request-id": []string{"rid-cc-json-bad"}},
		Body:       io.NopCloser(bytes.NewReader(body)),
	}
	account := &Account{ID: 78, Name: "cc-json-bad", Platform: PlatformAnthropic}

	result, err := (&GatewayService{cfg: &config.Config{}, rateLimitService: &RateLimitService{}}).handleCCBufferedFromAnthropicJSON(
		resp, c, account, "claude-sonnet-4-5", "claude-sonnet-4-5", nil, time.Now(),
	)

	require.Nil(t, result)
	var failoverErr *UpstreamFailoverError
	require.True(t, errors.As(err, &failoverErr), "invalid JSON 2xx must enter shared invalidNonStreamingJSONFailoverError owner, got %T: %v", err, err)
	require.Equal(t, http.StatusBadGateway, failoverErr.StatusCode)
	require.Equal(t, body, failoverErr.ResponseBody)
	require.True(t, failoverErr.ShouldRetryNextAccount())
	require.False(t, c.Writer.Written(), "must not commit CC 502 before handler failover")
	require.Empty(t, rec.Body.String())
}

func TestKiroSonnet55TemperatureThroughChatExecution(t *testing.T) {
	body := []byte(`{"model":"claude-sonnet-5-5","messages":[{"role":"user","content":"hi"}],"max_tokens":8192,"temperature":0}`)
	req, err := protocolrouter.ParseCanonicalRequest(protocolrouter.ProtocolChatCompletions, protocolrouter.ResponsesPathNone, "claude-sonnet-5-5", false, body)
	require.NoError(t, err)
	ctx := WithProtocolRouting(context.Background(), nil, req)
	upstream := &kiroCCUpstreamRecorder{}
	svc := &GatewayService{cfg: &config.Config{}, httpUpstream: upstream, kiroGateway: NewKiroGatewayService(upstream, nil, nil)}
	rec := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(rec)
	c.Request = httptest.NewRequest(http.MethodPost, "/v1/chat/completions", bytes.NewReader(body)).WithContext(ctx)
	_, err = ExecuteSelectedProtocol(ctx, nil, nil, newKiroAccountForTest(), nil, nil, ProtocolExecutors{NonGoverned: func(ctx context.Context, account *Account, _ protocolrouter.Plan, effective protocolrouter.CanonicalRequest) (any, error) {
		require.False(t, gjson.GetBytes(effective.Body(), "temperature").Exists())
		return svc.ForwardAsChatCompletions(ctx, c, account, effective.Body(), nil)
	}})
	require.NoError(t, err)
	require.Equal(t, http.StatusOK, rec.Code)
	require.NotNil(t, upstream.lastReq)
	require.Equal(t, "KIRO-CC-OK", gjson.GetBytes(rec.Body.Bytes(), "choices.0.message.content").String())
	require.Equal(t, body, req.Body())
}

func TestAnthropicBridgesSampleSubscriptionWindows(t *testing.T) {
	for _, endpoint := range []string{"chat/completions", "responses"} {
		for _, stream := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s/stream=%t", endpoint, stream), func(t *testing.T) {
				fiveReset := time.Now().Add(time.Hour).Truncate(time.Second)
				weekReset := fiveReset.Add(24 * time.Hour).Unix()
				headers := make(http.Header)
				headers.Set("anthropic-ratelimit-unified-5h-status", "allowed")
				headers.Set("anthropic-ratelimit-unified-5h-reset", strconv.FormatInt(fiveReset.Unix(), 10))
				headers.Set("anthropic-ratelimit-unified-5h-utilization", "0.23")
				headers.Set("anthropic-ratelimit-unified-7d-reset", strconv.FormatInt(weekReset, 10))
				headers.Set("anthropic-ratelimit-unified-7d-utilization", "0.41")
				upstream := &anthropicHTTPUpstreamRecorder{resp: &http.Response{
					StatusCode: http.StatusOK, Header: headers,
					Body: io.NopCloser(strings.NewReader(namespaceToolAnthropicStream())),
				}}
				repo := &sessionWindowMockRepo{}
				svc := &GatewayService{cfg: &config.Config{}, httpUpstream: upstream, rateLimitService: newRateLimitServiceForTest(repo)}
				account := &Account{ID: 42, Platform: PlatformAnthropic, Type: AccountTypeSetupToken, Credentials: map[string]any{"access_token": "test-token"}}
				body := fmt.Sprintf(`{"model":"claude-sonnet-4-5","messages":[{"role":"user","content":"hello"}],"stream":%t}`, stream)
				if endpoint == "responses" {
					body = fmt.Sprintf(`{"model":"claude-sonnet-4-5","input":"hello","stream":%t}`, stream)
				}
				c, _ := gin.CreateTestContext(httptest.NewRecorder())
				c.Request = httptest.NewRequest(http.MethodPost, "/v1/"+endpoint, strings.NewReader(body))
				var err error
				if endpoint == "responses" {
					_, err = svc.ForwardAsResponses(c.Request.Context(), c, account, []byte(body), nil)
				} else {
					_, err = svc.ForwardAsChatCompletions(c.Request.Context(), c, account, []byte(body), nil)
				}
				require.NoError(t, err)
				require.Len(t, repo.sessionWindowCalls, 1)
				require.Equal(t, fiveReset.Unix(), repo.sessionWindowCalls[0].End.Unix())
				require.NotEmpty(t, repo.updateExtraCalls)
				sample := repo.updateExtraCalls[len(repo.updateExtraCalls)-1]
				require.Equal(t, account.ID, sample.ID)
				require.Equal(t, 0.23, sample.Updates["session_window_utilization"])
				require.Equal(t, 0.41, sample.Updates["passive_usage_7d_utilization"])
				require.Equal(t, weekReset, sample.Updates["passive_usage_7d_reset"])
				require.NotEmpty(t, sample.Updates["passive_usage_sampled_at"])
			})
		}
	}
}

func TestHandleCCFromAnthropic_ThinkingTokensBecomeReasoningTokens(t *testing.T) {
	gin.SetMode(gin.TestMode)
	upstream := func() *http.Response {
		return &http.Response{
			Header: http.Header{"x-request-id": []string{"rid_cc_thinking"}},
			Body: io.NopCloser(strings.NewReader(strings.Join([]string{
				`event: message_start`,
				`data: {"type":"message_start","message":{"id":"msg_t","type":"message","role":"assistant","content":[],"model":"claude-sonnet-4.5","stop_reason":"","usage":{"input_tokens":12,"output_tokens":1}}}`,
				``,
				`event: content_block_start`,
				`data: {"type":"content_block_start","index":0,"content_block":{"type":"thinking","thinking":"","signature":""}}`,
				``,
				`event: content_block_delta`,
				`data: {"type":"content_block_delta","index":0,"delta":{"type":"thinking_delta","thinking":"brief summary"}}`,
				``,
				`event: content_block_stop`,
				`data: {"type":"content_block_stop","index":0}`,
				``,
				`event: content_block_start`,
				`data: {"type":"content_block_start","index":1,"content_block":{"type":"text","text":"hello"}}`,
				``,
				`event: content_block_stop`,
				`data: {"type":"content_block_stop","index":1}`,
				``,
				`event: message_delta`,
				`data: {"type":"message_delta","delta":{"stop_reason":"end_turn"},"usage":{"output_tokens":120,"output_tokens_details":{"thinking_tokens":40}}}`,
				``,
				`event: message_stop`,
				`data: {"type":"message_stop"}`,
				``,
			}, "\n"))),
		}
	}

	t.Run("buffered", func(t *testing.T) {
		rec := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(rec)
		result, err := (&GatewayService{}).handleCCBufferedFromAnthropic(upstream(), c, nil, "claude-sonnet-4.5", "claude-sonnet-4.5", nil, time.Now())
		require.NoError(t, err)
		require.Equal(t, 120, result.Usage.OutputTokens)

		var body struct {
			Usage struct {
				CompletionTokens        int `json:"completion_tokens"`
				CompletionTokensDetails struct {
					ReasoningTokens int `json:"reasoning_tokens"`
				} `json:"completion_tokens_details"`
			} `json:"usage"`
		}
		require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &body))
		require.Equal(t, 120, body.Usage.CompletionTokens)
		require.Equal(t, 40, body.Usage.CompletionTokensDetails.ReasoningTokens)
	})

	t.Run("streaming", func(t *testing.T) {
		rec := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(rec)
		result, err := (&GatewayService{}).handleCCStreamingFromAnthropic(upstream(), c, "claude-sonnet-4.5", "claude-sonnet-4.5", nil, time.Now(), false)
		require.NoError(t, err)
		require.Equal(t, 120, result.Usage.OutputTokens)

		usageChunks := 0
		for _, line := range strings.Split(rec.Body.String(), "\n") {
			payload, ok := strings.CutPrefix(line, "data: ")
			if !ok || payload == "[DONE]" || !strings.Contains(payload, `"usage":{`) {
				continue
			}
			var chunk struct {
				Usage struct {
					CompletionTokens        int `json:"completion_tokens"`
					CompletionTokensDetails struct {
						ReasoningTokens int `json:"reasoning_tokens"`
					} `json:"completion_tokens_details"`
				} `json:"usage"`
			}
			require.NoError(t, json.Unmarshal([]byte(payload), &chunk))
			require.Equal(t, 120, chunk.Usage.CompletionTokens)
			require.Equal(t, 40, chunk.Usage.CompletionTokensDetails.ReasoningTokens)
			usageChunks++
		}
		require.Equal(t, 1, usageChunks)
	})
}
