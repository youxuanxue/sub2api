//go:build unit

package service

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"
)

// kimiExpectedStreamHeaderBucket returns the pre-usage Msh header values that
// must be committed before the first SSE byte for a streaming request.
func kimiExpectedStreamHeaderBucket(outboundBody []byte) (int, int) {
	resetKimiStreamCacheHints()
	est := kimiStreamCacheWriteEstimate(outboundBody)
	if gjson.GetBytes(outboundBody, "prompt_cache_options.ttl").String() == kimiCacheTTL1h {
		return 0, est
	}
	return est, 0
}

func requireKimiMshHeaders(t *testing.T, rec *httptest.ResponseRecorder, up *httpUpstreamRecorder, stream bool, want5m, want1h int) {
	t.Helper()
	if stream {
		want5m, want1h = kimiExpectedStreamHeaderBucket(up.lastBody)
	}
	require.Equal(t, strconv.Itoa(want5m), rec.Header().Get(kimiCacheWriteHeader5m))
	require.Equal(t, strconv.Itoa(want1h), rec.Header().Get(kimiCacheWriteHeader1h))
}

// kimiNotifyWriter signals the instant the first SSE byte is written to the client.
type kimiNotifyWriter struct {
	gin.ResponseWriter
	firstWrite chan struct{}
	firstBody  string
	once       sync.Once
}

func (w *kimiNotifyWriter) noteFirst(body string) {
	w.once.Do(func() {
		w.firstBody = body
		close(w.firstWrite)
	})
}

func (w *kimiNotifyWriter) Write(p []byte) (int, error) {
	w.noteFirst(string(p))
	return w.ResponseWriter.Write(p)
}

func (w *kimiNotifyWriter) WriteString(s string) (int, error) {
	w.noteFirst(s)
	return w.ResponseWriter.WriteString(s)
}

// requireKimiStreamReleasesBeforeUsage proves real streaming: the first business
// chunk reaches the client before upstream sends usage, and Msh headers are
// already committed from the pre-usage estimate at that moment.
func requireKimiStreamReleasesBeforeUsage(
	t *testing.T,
	path, body, firstChunk, usageChunk string,
	forward func(*OpenAIGatewayService, *gin.Context, *Account, []byte) (*OpenAIForwardResult, error),
) {
	t.Helper()
	resetKimiStreamCacheHints()
	pr, pw := io.Pipe()
	defer func() { _ = pr.Close() }()
	defer func() { _ = pw.Close() }()

	releaseUsage := make(chan struct{})
	go func() {
		_, _ = io.WriteString(pw, firstChunk)
		<-releaseUsage
		_, _ = io.WriteString(pw, usageChunk)
		_, _ = io.WriteString(pw, "data: [DONE]\n\n")
		_ = pw.Close()
	}()

	up := &httpUpstreamRecorder{resp: &http.Response{
		StatusCode: http.StatusOK,
		Header:     http.Header{"Content-Type": []string{"text/event-stream"}},
		Body:       pr,
	}}
	account := volcEnginePlanTestAccount()
	account.Credentials["api_key"] = "test"
	account.Credentials["api_protocol"] = APIProtocolChatCompletions
	svc := &OpenAIGatewayService{cfg: rawChatCompletionsTestConfig(), httpUpstream: up}

	rec := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(rec)
	notify := &kimiNotifyWriter{ResponseWriter: c.Writer, firstWrite: make(chan struct{})}
	c.Writer = notify
	c.Request = httptest.NewRequest(http.MethodPost, path, strings.NewReader(body))

	type outcome struct {
		result *OpenAIForwardResult
		err    error
	}
	done := make(chan outcome, 1)
	go func() {
		result, err := forward(svc, c, account, []byte(body))
		done <- outcome{result: result, err: err}
	}()

	select {
	case <-notify.firstWrite:
	case got := <-done:
		t.Fatalf("stream finished before delivering first chunk: err=%v", got.err)
	case <-time.After(2 * time.Second):
		close(releaseUsage)
		t.Fatal("stream stalled waiting for usage chunk (P0 buffering regression)")
	}

	want5m, want1h := kimiExpectedStreamHeaderBucket(up.lastBody)
	require.Equal(t, strconv.Itoa(want5m), rec.Header().Get(kimiCacheWriteHeader5m))
	require.Equal(t, strconv.Itoa(want1h), rec.Header().Get(kimiCacheWriteHeader1h))
	wantUsageField := "cache_write_tokens"
	if path == "/v1/messages" {
		wantUsageField = "cache_creation_input_tokens"
	}
	require.NotContains(t, notify.firstBody, wantUsageField+`":1024`, "first client chunk must not include the final usage chunk")

	close(releaseUsage)
	got := <-done
	require.NoError(t, got.err)
	require.Equal(t, 1024, got.result.Usage.CacheCreation5mTokens)
	require.Zero(t, got.result.Usage.CacheCreation1hTokens)
	require.Contains(t, rec.Body.String(), wantUsageField+`":1024`)
}

func TestKimiCacheWriteSettlement(t *testing.T) {
	resetKimiStreamCacheHints()
	for _, model := range []string{"kimi-k3", "kimi-k3.1-pro"} {
		pricing := tkOverlayModelPricing(model)
		require.NotNil(t, pricing)
		unit := 13.0 / 6.7 / 1e6
		if model == "kimi-k3" {
			unit = 20.0 / 6.7 / 1e6
		}
		for _, tc := range []struct {
			name, options, detail string
			read, write           int
			short                 bool
		}{
			{"default", "", "", 0, 1024, true},
			{"five", `,"prompt_cache_options":{"ttl":"5m"}`, "", 0, 1024, true},
			{"warm", `,"prompt_cache_options":{"ttl":"1h"}`, "", 1024, 0, false},
			{"partial", "", "", 256, 768, true},
			{"measured-zero", "", "0", 0, 0, true},
			{"measured-write", "", "321", 256, 321, true},
		} {
			for _, stream := range []bool{false, true} {
				t.Run(fmt.Sprintf("%s/%s/stream=%v", model, tc.name, stream), func(t *testing.T) {
					resetKimiStreamCacheHints()
					body := fmt.Sprintf(`{"model":%q,"stream":%t,"messages":[{"role":"system","content":%q},{"role":"user","content":"ok"}]%s}`, model, stream, strings.Repeat(" book", 1100), tc.options)
					detail := fmt.Sprintf(`"cached_tokens":%d`, tc.read)
					if tc.detail != "" {
						detail += `,"cache_write_tokens":` + tc.detail + `,"template_cached_tokens":17`
					}
					usage := fmt.Sprintf(`{"prompt_tokens":1183,"completion_tokens":10,"prompt_tokens_details":{%s}}`, detail)
					reply := `{"choices":[{"message":{"role":"assistant","content":"ok"},"finish_reason":"stop"}],"usage":` + usage + "}"
					if stream {
						reply = "data: " + `{"choices":[{"delta":{"content":"ok"},"finish_reason":"stop"}]}` + "\n\ndata: " + `{"choices":[],"usage":` + usage + "}\n\ndata: [DONE]\n\n"
					}
					account := volcEnginePlanTestAccount()
					account.Credentials["api_key"] = "test"
					account.Credentials["api_protocol"] = APIProtocolChatCompletions
					up := &httpUpstreamRecorder{resp: newOpenAIRejectedFieldTestResponse(200, reply)}
					if stream {
						up.resp.Header.Set("Content-Type", "text/event-stream")
					}
					svc := &OpenAIGatewayService{cfg: rawChatCompletionsTestConfig(), httpUpstream: up}
					rec := httptest.NewRecorder()
					c, _ := gin.CreateTestContext(rec)
					c.Request = httptest.NewRequest("POST", "/v1/chat/completions", strings.NewReader(body))
					result, err := svc.ForwardAsChatCompletionsDispatched(context.Background(), c, account, []byte(body), "", "")
					require.NoError(t, err)
					payload := rec.Body.String()
					if stream {
						for _, line := range strings.Split(payload, "\n") {
							if data, ok := extractOpenAISSEDataLine(line); ok && gjson.Get(data, "usage").IsObject() {
								payload = data
								break
							}
						}
					}
					w := gjson.Get(payload, "usage.prompt_tokens_details.cache_write_tokens")
					require.True(t, w.Exists())
					require.EqualValues(t, tc.write, w.Int())
					require.NotContains(t, payload, "estimated")
					details := gjson.Get(payload, "usage.prompt_tokens_details").Map()
					expectedFields := 2
					if tc.detail != "" {
						expectedFields++
						require.EqualValues(t, 17, details["template_cached_tokens"].Int())
					}
					require.Contains(t, details, "cached_tokens")
					require.Len(t, details, expectedFields)
					require.EqualValues(t, tc.read, details["cached_tokens"].Int())
					tokens := result.Usage.billingUsageTokens()
					require.Equal(t, 1183-tc.read-tc.write, tokens.InputTokens)
					require.Equal(t, tc.read, tokens.CacheReadTokens)
					require.Equal(t, tc.write, tokens.CacheCreationTokens)
					want5m, want1h := 0, 0
					writePrice := unit * 2
					if tc.short {
						writePrice = unit
						want5m = tc.write
						require.Equal(t, tc.write, tokens.CacheCreation5mTokens)
						require.Zero(t, tokens.CacheCreation1hTokens)
					} else {
						want1h = tc.write
						require.Equal(t, tc.write, tokens.CacheCreation1hTokens)
						require.Zero(t, tokens.CacheCreation5mTokens)
					}
					requireKimiMshHeaders(t, rec, up, stream, want5m, want1h)
					cost := (&BillingService{}).computeCacheCreationCost(pricing, tokens, pricing.CacheCreationPricePerToken, 1)
					require.InDelta(t, float64(tc.write)*writePrice, cost, 1e-12)
				})
			}
		}
	}
}

func TestKimiCacheWriteInvalidOptions(t *testing.T) {
	resetKimiStreamCacheHints()
	for _, model := range []string{"kimi-k3.1-pro", "kimi-k3", "Kimi-K3", "moonshot/Kimi-K3"} {
		for _, opts := range []string{`{"ttl":"10m"}`, `{"ttl":"30m"}`, `{"ttl":"1H"}`, `{"ttl":300}`, `{"mode":123}`} {
			body := []byte(`{"model":"` + model + `","prompt_cache_options":` + opts + `}`)
			require.Error(t, validateVolcKimiRequestLimits(body), "model=%s opts=%s", model, opts)
		}
	}
}

func TestKimiCacheWriteStreamReleasesBeforeUsage(t *testing.T) {
	resetKimiStreamCacheHints()
	prefix := strings.Repeat(" book", 1100)
	body := fmt.Sprintf(`{"model":"kimi-k3.1-pro","stream":true,"messages":[{"role":"system","content":%q},{"role":"user","content":"ok"}]}`, prefix)
	firstChunk := `data: {"choices":[{"delta":{"content":"` + strings.Repeat("x", 2048) + `"},"finish_reason":null}]}` + "\n\n"
	usageChunk := `data: {"choices":[],"usage":{"prompt_tokens":1183,"completion_tokens":10,"prompt_tokens_details":{"cached_tokens":0}}}` + "\n\n"
	requireKimiStreamReleasesBeforeUsage(t, "/v1/chat/completions", body, firstChunk, usageChunk,
		func(svc *OpenAIGatewayService, c *gin.Context, account *Account, body []byte) (*OpenAIForwardResult, error) {
			return svc.ForwardAsChatCompletionsDispatched(context.Background(), c, account, body, "", "")
		})
}

func TestKimiCacheWriteSettlement_MessagesChatFallback(t *testing.T) {
	resetKimiStreamCacheHints()
	prefix := strings.Repeat(" book", 1100)
	body := fmt.Sprintf(`{"model":"kimi-k3.1-pro","max_tokens":32,"system":%q,"messages":[{"role":"user","content":"ok"}]}`, prefix)
	usage := `{"prompt_tokens":1183,"completion_tokens":10,"prompt_tokens_details":{"cached_tokens":0}}`
	reply := `{"choices":[{"message":{"role":"assistant","content":"ok"},"finish_reason":"stop"}],"usage":` + usage + "}"
	account := volcEnginePlanTestAccount()
	account.Credentials["api_key"] = "test"
	account.Credentials["api_protocol"] = APIProtocolChatCompletions
	up := &httpUpstreamRecorder{resp: newOpenAIRejectedFieldTestResponse(200, reply)}
	svc := &OpenAIGatewayService{cfg: rawChatCompletionsTestConfig(), httpUpstream: up}
	rec := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(rec)
	c.Request = httptest.NewRequest("POST", "/v1/messages", strings.NewReader(body))
	result, err := svc.ForwardAsAnthropic(context.Background(), c, account, []byte(body), "", "")
	require.NoError(t, err)
	require.Equal(t, 1024, result.Usage.CacheCreation5mTokens)
	require.Zero(t, result.Usage.CacheCreation1hTokens)
	require.Equal(t, "1024", rec.Header().Get(kimiCacheWriteHeader5m))
	require.Equal(t, "0", rec.Header().Get(kimiCacheWriteHeader1h))
	require.EqualValues(t, 1024, gjson.Get(rec.Body.String(), "usage.cache_creation_input_tokens").Int())
}

func TestKimiCacheWriteSettlement_ResponsesChatFallback(t *testing.T) {
	resetKimiStreamCacheHints()
	prefix := strings.Repeat(" book", 1100)
	body := fmt.Sprintf(`{"model":"kimi-k3","stream":false,"store":false,"instructions":%q,"input":[{"role":"user","content":"ok"}]}`, prefix)
	usage := `{"prompt_tokens":1183,"completion_tokens":10,"prompt_tokens_details":{"cached_tokens":0}}`
	reply := `{"choices":[{"message":{"role":"assistant","content":"ok"},"finish_reason":"stop"}],"usage":` + usage + "}"
	account := volcEnginePlanTestAccount()
	account.Credentials["api_key"] = "test"
	account.Credentials["api_protocol"] = APIProtocolChatCompletions
	up := &httpUpstreamRecorder{resp: newOpenAIRejectedFieldTestResponse(200, reply)}
	svc := &OpenAIGatewayService{cfg: rawChatCompletionsTestConfig(), httpUpstream: up}
	rec := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(rec)
	c.Request = httptest.NewRequest("POST", "/v1/responses", strings.NewReader(body))
	result, err := svc.Forward(context.Background(), c, account, []byte(body))
	require.NoError(t, err)
	require.Equal(t, 1024, result.Usage.CacheCreation5mTokens)
	require.Equal(t, "1024", rec.Header().Get(kimiCacheWriteHeader5m))
	require.Equal(t, "0", rec.Header().Get(kimiCacheWriteHeader1h))
	write := gjson.Get(rec.Body.String(), "usage.input_tokens_details.cache_write_tokens")
	if !write.Exists() {
		write = gjson.Get(rec.Body.String(), "usage.prompt_tokens_details.cache_write_tokens")
	}
	if !write.Exists() {
		write = gjson.Get(rec.Body.String(), "usage.cache_creation_input_tokens")
	}
	require.True(t, write.Exists())
	require.EqualValues(t, 1024, write.Int())
}

func TestKimiCacheWriteSettlement_MessagesStreamReleasesBeforeUsage(t *testing.T) {
	resetKimiStreamCacheHints()
	prefix := strings.Repeat(" book", 1100)
	body := fmt.Sprintf(`{"model":"kimi-k3.1-pro","max_tokens":32,"stream":true,"system":%q,"messages":[{"role":"user","content":"ok"}]}`, prefix)
	firstChunk := `data: {"choices":[{"delta":{"content":"` + strings.Repeat("x", 2048) + `"},"finish_reason":null}]}` + "\n\n"
	usageChunk := `data: {"choices":[],"usage":{"prompt_tokens":1183,"completion_tokens":10,"prompt_tokens_details":{"cached_tokens":0}}}` + "\n\n"
	requireKimiStreamReleasesBeforeUsage(t, "/v1/messages", body, firstChunk, usageChunk,
		func(svc *OpenAIGatewayService, c *gin.Context, account *Account, body []byte) (*OpenAIForwardResult, error) {
			return svc.ForwardAsAnthropic(context.Background(), c, account, body, "", "")
		})
}

func TestKimiCacheWriteSettlement_ResponsesStreamReleasesBeforeUsage(t *testing.T) {
	resetKimiStreamCacheHints()
	prefix := strings.Repeat(" book", 1100)
	body := fmt.Sprintf(`{"model":"kimi-k3","stream":true,"store":false,"instructions":%q,"input":[{"role":"user","content":"ok"}]}`, prefix)
	firstChunk := `data: {"choices":[{"delta":{"content":"` + strings.Repeat("x", 2048) + `"},"finish_reason":null}]}` + "\n\n"
	usageChunk := `data: {"choices":[],"usage":{"prompt_tokens":1183,"completion_tokens":10,"prompt_tokens_details":{"cached_tokens":0}}}` + "\n\n"
	requireKimiStreamReleasesBeforeUsage(t, "/v1/responses", body, firstChunk, usageChunk,
		func(svc *OpenAIGatewayService, c *gin.Context, account *Account, body []byte) (*OpenAIForwardResult, error) {
			return svc.Forward(context.Background(), c, account, body)
		})
}

func TestKimiCacheWriteSettlement_MessagesSkipsNonVolcAccount(t *testing.T) {
	resetKimiStreamCacheHints()
	body := `{"model":"kimi-k3.1-pro","max_tokens":32,"system":"helper","messages":[{"role":"user","content":"ok"}]}`
	usage := `{"prompt_tokens":20,"completion_tokens":5,"prompt_tokens_details":{"cached_tokens":0}}`
	reply := `{"choices":[{"message":{"role":"assistant","content":"ok"},"finish_reason":"stop"}],"usage":` + usage + "}"
	account := forceChatMessagesFallbackAccount()
	account.Credentials["api_key"] = "test"
	up := &httpUpstreamRecorder{resp: newOpenAIRejectedFieldTestResponse(200, reply)}
	svc := &OpenAIGatewayService{cfg: rawChatCompletionsTestConfig(), httpUpstream: up}
	rec := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(rec)
	c.Request = httptest.NewRequest("POST", "/v1/messages", strings.NewReader(body))
	result, err := svc.ForwardAsAnthropic(context.Background(), c, account, []byte(body), "", "")
	require.NoError(t, err)
	require.Zero(t, result.Usage.CacheCreationInputTokens)
	require.Zero(t, result.Usage.CacheCreation5mTokens)
	require.Empty(t, rec.Header().Get(kimiCacheWriteHeader5m))
	require.Empty(t, rec.Header().Get(kimiCacheWriteHeader1h))
}

func TestKimiRequiredNeedsDeclaredTools(t *testing.T) {
	resetKimiStreamCacheHints()
	for _, tools := range []string{"", `,"tools":[]`} {
		body := []byte(`{"model":"kimi-k3.1-pro","messages":[{"role":"system","content":"helper"},{"role":"user","content":"calculate"},{"role":"system","content":null}],"tool_choice":"required"` + tools + `}`)
		account := volcEnginePlanTestAccount()
		account.Credentials["api_protocol"] = APIProtocolChatCompletions
		account.Credentials["api_key"] = "test"
		rec := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(rec)
		c.Request = httptest.NewRequest("POST", "/v1/chat/completions", strings.NewReader(string(body)))
		svc := &OpenAIGatewayService{cfg: rawChatCompletionsTestConfig()}
		_, err := svc.ForwardAsChatCompletionsDispatched(context.Background(), c, account, body, "", "")
		require.Error(t, err)
		require.Equal(t, 400, rec.Code)
		require.Equal(t, "tool_choice", gjson.Get(rec.Body.String(), "error.param").String())
	}
}

// Customer shape: the whole prompt is one user message, no system prefix.
// Moonshot writes every whole 256-token block not read from cache.
func TestKimiCacheWriteSettlement_UserOnlyPromptWholeInputBlocks(t *testing.T) {
	resetKimiStreamCacheHints()
	usage := `{"prompt_tokens":5547,"completion_tokens":10,"prompt_tokens_details":{"cached_tokens":0}}`
	text := strings.Repeat(" book", 5000)
	for _, tc := range []struct {
		name, path, body   string
		ttl                string
		write5m, write1h   int
		anthropicBreakdown bool
	}{
		{"chat-5m", "/v1/chat/completions", fmt.Sprintf(`{"model":"kimi-k3.1-pro","messages":[{"role":"user","content":%q}],"prompt_cache_options":{"mode":"implicit","ttl":"5m"}}`, text), "5m", 5376, 0, false},
		{"chat-1h", "/v1/chat/completions", fmt.Sprintf(`{"model":"kimi-k3.1-pro","messages":[{"role":"user","content":%q}],"prompt_cache_options":{"mode":"implicit","ttl":"1h"}}`, text), "1h", 0, 5376, false},
		{"messages-5m", "/v1/messages", fmt.Sprintf(`{"model":"kimi-k3.1-pro","max_tokens":32,"cache_control":{"type":"ephemeral","ttl":"5m"},"messages":[{"role":"user","content":%q}]}`, text), "5m", 5376, 0, true},
		{"messages-1h", "/v1/messages", fmt.Sprintf(`{"model":"kimi-k3.1-pro","max_tokens":32,"cache_control":{"type":"ephemeral","ttl":"1h"},"messages":[{"role":"user","content":%q}]}`, text), "1h", 0, 5376, true},
	} {
		for _, stream := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s/stream=%v", tc.name, stream), func(t *testing.T) {
				resetKimiStreamCacheHints()
				body := strings.Replace(tc.body, `"model":"kimi-k3.1-pro"`, fmt.Sprintf(`"model":"kimi-k3.1-pro","stream":%t`, stream), 1)
				reply := `{"choices":[{"message":{"role":"assistant","content":"OK"},"finish_reason":"stop"}],"usage":` + usage + "}"
				account := volcEnginePlanTestAccount()
				account.Credentials["api_key"] = "test"
				account.Credentials["api_protocol"] = APIProtocolChatCompletions
				up := &httpUpstreamRecorder{resp: newOpenAIRejectedFieldTestResponse(200, reply)}
				if stream {
					up.resp = newOpenAIRejectedFieldTestResponse(200, "data: "+`{"choices":[{"delta":{"content":"OK"},"finish_reason":"stop"}]}`+"\n\ndata: "+`{"choices":[],"usage":`+usage+"}\n\ndata: [DONE]\n\n")
					up.resp.Header.Set("Content-Type", "text/event-stream")
				}
				svc := &OpenAIGatewayService{cfg: rawChatCompletionsTestConfig(), httpUpstream: up}
				rec := httptest.NewRecorder()
				c, _ := gin.CreateTestContext(rec)
				c.Request = httptest.NewRequest("POST", tc.path, strings.NewReader(body))
				var result *OpenAIForwardResult
				var err error
				if tc.anthropicBreakdown {
					result, err = svc.ForwardAsAnthropic(context.Background(), c, account, []byte(body), "", "")
				} else {
					result, err = svc.ForwardAsChatCompletionsDispatched(context.Background(), c, account, []byte(body), "", "")
				}
				require.NoError(t, err)
				wantUpstreamTTL := tc.ttl
				if tc.name == "messages-5m" {
					wantUpstreamTTL = "" // Messages 5m relies on Kimi's default; no field is sent.
				}
				require.Equal(t, wantUpstreamTTL, gjson.GetBytes(up.lastBody, "prompt_cache_options.ttl").String())
				require.Equal(t, tc.write5m, result.Usage.CacheCreation5mTokens)
				require.Equal(t, tc.write1h, result.Usage.CacheCreation1hTokens)
				requireKimiMshHeaders(t, rec, up, stream, tc.write5m, tc.write1h)
				usageJSON := gjson.Get(rec.Body.String(), "usage")
				if stream {
					for _, line := range strings.Split(rec.Body.String(), "\n") {
						if data, ok := extractOpenAISSEDataLine(line); ok && gjson.Get(data, "usage").IsObject() {
							usageJSON = gjson.Get(data, "usage")
						}
					}
				}
				if tc.anthropicBreakdown {
					require.EqualValues(t, 5376, usageJSON.Get("cache_creation_input_tokens").Int())
					require.EqualValues(t, tc.write5m, usageJSON.Get("cache_creation.ephemeral_5m_input_tokens").Int())
					require.EqualValues(t, tc.write1h, usageJSON.Get("cache_creation.ephemeral_1h_input_tokens").Int())
					require.True(t, usageJSON.Get("cache_creation.ephemeral_5m_input_tokens").Exists())
					require.True(t, usageJSON.Get("cache_creation.ephemeral_1h_input_tokens").Exists())
				} else {
					require.EqualValues(t, 5376, usageJSON.Get("prompt_tokens_details.cache_write_tokens").Int())
				}
			})
		}
	}
}

func TestKimiEstimatedCacheWrite(t *testing.T) {
	resetKimiStreamCacheHints()
	for _, tc := range []struct{ prompt, cached, want int }{
		{5547, 0, 5376},
		{5547, 1024, 4352},
		{255, 0, 0},
		{1183, 1024, 0},
		{1183, 2048, 0},
	} {
		require.Equal(t, tc.want, kimiEstimatedCacheWrite(tc.prompt, tc.cached), "%+v", tc)
	}
}

// Without a metering basis (no cached_tokens in upstream usage) the Msh headers
// settle to 0 but the Messages body must not claim a measured per-TTL breakdown.
func TestKimiCacheWriteSettlement_MessagesOmitsBreakdownWithoutBasis(t *testing.T) {
	resetKimiStreamCacheHints()
	for _, stream := range []bool{false, true} {
		t.Run(fmt.Sprintf("stream=%v", stream), func(t *testing.T) {
			resetKimiStreamCacheHints()
			body := fmt.Sprintf(`{"model":"kimi-k3.1-pro","max_tokens":32,"stream":%t,"messages":[{"role":"user","content":%q}]}`, stream, strings.Repeat(" book", 1100))
			usage := `{"prompt_tokens":1183,"completion_tokens":10}`
			reply := `{"choices":[{"message":{"role":"assistant","content":"ok"},"finish_reason":"stop"}],"usage":` + usage + "}"
			if stream {
				reply = "data: " + `{"choices":[{"delta":{"content":"ok"},"finish_reason":"stop"}]}` + "\n\ndata: " + `{"choices":[],"usage":` + usage + "}\n\ndata: [DONE]\n\n"
			}
			account := volcEnginePlanTestAccount()
			account.Credentials["api_key"] = "test"
			account.Credentials["api_protocol"] = APIProtocolChatCompletions
			up := &httpUpstreamRecorder{resp: newOpenAIRejectedFieldTestResponse(200, reply)}
			if stream {
				up.resp.Header.Set("Content-Type", "text/event-stream")
			}
			svc := &OpenAIGatewayService{cfg: rawChatCompletionsTestConfig(), httpUpstream: up}
			rec := httptest.NewRecorder()
			c, _ := gin.CreateTestContext(rec)
			c.Request = httptest.NewRequest("POST", "/v1/messages", strings.NewReader(body))
			_, err := svc.ForwardAsAnthropic(context.Background(), c, account, []byte(body), "", "")
			require.NoError(t, err)
			requireKimiMshHeaders(t, rec, up, stream, 0, 0)
			require.NotContains(t, rec.Body.String(), "ephemeral_5m_input_tokens")
			require.NotContains(t, rec.Body.String(), "ephemeral_1h_input_tokens")
		})
	}
}

// Responses clients get Moonshot's Responses cache fields only:
// input_tokens_details.cache_write_tokens, no top-level cache_creation_input_tokens
// and no cache_creation_tokens alias.
func TestKimiCacheWriteSettlement_ResponsesOfficialUsageFields(t *testing.T) {
	resetKimiStreamCacheHints()
	usage := `{"prompt_tokens":5547,"completion_tokens":10,"prompt_tokens_details":{"cached_tokens":0}}`
	for _, stream := range []bool{false, true} {
		t.Run(fmt.Sprintf("stream=%v", stream), func(t *testing.T) {
			resetKimiStreamCacheHints()
			body := fmt.Sprintf(`{"model":"kimi-k3.1-pro","stream":%t,"store":false,"prompt_cache_options":{"ttl":"1h"},"input":[{"role":"user","content":%q}]}`, stream, strings.Repeat(" book", 5000))
			reply := `{"choices":[{"message":{"role":"assistant","content":"OK"},"finish_reason":"stop"}],"usage":` + usage + "}"
			if stream {
				reply = "data: " + `{"choices":[{"delta":{"content":"OK"},"finish_reason":"stop"}]}` + "\n\ndata: " + `{"choices":[],"usage":` + usage + "}\n\ndata: [DONE]\n\n"
			}
			account := volcEnginePlanTestAccount()
			account.Credentials["api_key"] = "test"
			account.Credentials["api_protocol"] = APIProtocolChatCompletions
			up := &httpUpstreamRecorder{resp: newOpenAIRejectedFieldTestResponse(200, reply)}
			if stream {
				up.resp.Header.Set("Content-Type", "text/event-stream")
			}
			svc := &OpenAIGatewayService{cfg: rawChatCompletionsTestConfig(), httpUpstream: up}
			rec := httptest.NewRecorder()
			c, _ := gin.CreateTestContext(rec)
			c.Request = httptest.NewRequest("POST", "/v1/responses", strings.NewReader(body))
			result, err := svc.Forward(context.Background(), c, account, []byte(body))
			require.NoError(t, err)
			require.Equal(t, 5376, result.Usage.CacheCreation1hTokens)
			requireKimiMshHeaders(t, rec, up, stream, 0, 5376)
			usageJSON := gjson.Get(rec.Body.String(), "usage")
			if stream {
				for _, line := range strings.Split(rec.Body.String(), "\n") {
					if data, ok := extractOpenAISSEDataLine(line); ok && gjson.Get(data, "type").String() == "response.completed" {
						usageJSON = gjson.Get(data, "response.usage")
					}
				}
			}
			require.EqualValues(t, 5376, usageJSON.Get("input_tokens_details.cache_write_tokens").Int())
			require.False(t, usageJSON.Get("cache_creation_input_tokens").Exists())
			require.False(t, usageJSON.Get("input_tokens_details.cache_creation_tokens").Exists())
		})
	}
}

// Full cache hit: Moonshot returns cache_write_tokens 0 rather than omitting it.
// Responses must keep both official detail fields present, matching Chat.
func TestKimiCacheWriteSettlement_FullHitKeepsZeroWriteField(t *testing.T) {
	resetKimiStreamCacheHints()
	usage := `{"prompt_tokens":5547,"completion_tokens":10,"prompt_tokens_details":{"cached_tokens":5376}}`
	text := strings.Repeat(" book", 5000)
	for _, tc := range []struct{ path, body, usagePath string }{
		{"/v1/chat/completions", `{"model":"kimi-k3.1-pro","stream":%t,"messages":[{"role":"user","content":%q}],"prompt_cache_options":{"ttl":"1h"}}`, "prompt_tokens_details"},
		{"/v1/responses", `{"model":"kimi-k3.1-pro","stream":%t,"store":false,"prompt_cache_options":{"ttl":"1h"},"input":[{"role":"user","content":%q}]}`, "input_tokens_details"},
	} {
		for _, stream := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s/stream=%v", tc.path, stream), func(t *testing.T) {
				resetKimiStreamCacheHints()
				body := fmt.Sprintf(tc.body, stream, text)
				reply := `{"choices":[{"message":{"role":"assistant","content":"OK"},"finish_reason":"stop"}],"usage":` + usage + "}"
				if stream {
					reply = "data: " + `{"choices":[{"delta":{"content":"OK"},"finish_reason":"stop"}]}` + "\n\ndata: " + `{"choices":[],"usage":` + usage + "}\n\ndata: [DONE]\n\n"
				}
				account := volcEnginePlanTestAccount()
				account.Credentials["api_key"] = "test"
				account.Credentials["api_protocol"] = APIProtocolChatCompletions
				up := &httpUpstreamRecorder{resp: newOpenAIRejectedFieldTestResponse(200, reply)}
				if stream {
					up.resp.Header.Set("Content-Type", "text/event-stream")
				}
				svc := &OpenAIGatewayService{cfg: rawChatCompletionsTestConfig(), httpUpstream: up}
				rec := httptest.NewRecorder()
				c, _ := gin.CreateTestContext(rec)
				c.Request = httptest.NewRequest("POST", tc.path, strings.NewReader(body))
				var result *OpenAIForwardResult
				var err error
				if tc.path == "/v1/responses" {
					result, err = svc.Forward(context.Background(), c, account, []byte(body))
				} else {
					result, err = svc.ForwardAsChatCompletionsDispatched(context.Background(), c, account, []byte(body), "", "")
				}
				require.NoError(t, err)
				require.Zero(t, result.Usage.CacheCreationInputTokens)
				require.Equal(t, 5376, result.Usage.CacheReadInputTokens)
				requireKimiMshHeaders(t, rec, up, stream, 0, 0)
				usageJSON := gjson.Get(rec.Body.String(), "usage")
				if stream {
					for _, line := range strings.Split(rec.Body.String(), "\n") {
						data, ok := extractOpenAISSEDataLine(line)
						if !ok {
							continue
						}
						if u := gjson.Get(data, "usage"); u.IsObject() {
							usageJSON = u
						}
						if u := gjson.Get(data, "response.usage"); gjson.Get(data, "type").String() == "response.completed" && u.IsObject() {
							usageJSON = u
						}
					}
				}
				write := usageJSON.Get(tc.usagePath + ".cache_write_tokens")
				require.True(t, write.Exists(), "cache_write_tokens must be present on a full hit: %s", usageJSON.Raw)
				require.Zero(t, write.Int())
				require.EqualValues(t, 5376, usageJSON.Get(tc.usagePath+".cached_tokens").Int())
				require.False(t, usageJSON.Get("cache_creation_input_tokens").Exists())
			})
		}
	}
}

func TestKimiCacheWriteMappedMixedCaseModel(t *testing.T) {
	usage := `{"prompt_tokens":1183,"completion_tokens":10,"prompt_tokens_details":{"cached_tokens":0}}`
	text := strings.Repeat(" book", 1100)
	for _, tc := range []struct {
		name      string
		path      string
		ttl       string
		body      string
		usagePath string
	}{
		{
			name:      "chat_5m",
			path:      "/v1/chat/completions",
			ttl:       "5m",
			body:      fmt.Sprintf(`{"model":"kimi-k3","stream":%%t,"messages":[{"role":"user","content":%q}],"prompt_cache_options":{"ttl":"5m"}}`, text),
			usagePath: "prompt_tokens_details",
		},
		{
			name:      "chat_1h",
			path:      "/v1/chat/completions",
			ttl:       "1h",
			body:      fmt.Sprintf(`{"model":"kimi-k3","stream":%%t,"messages":[{"role":"user","content":%q}],"prompt_cache_options":{"ttl":"1h"}}`, text),
			usagePath: "prompt_tokens_details",
		},
		{
			name:      "responses_1h",
			path:      "/v1/responses",
			ttl:       "1h",
			body:      fmt.Sprintf(`{"model":"kimi-k3","stream":%%t,"store":false,"prompt_cache_options":{"ttl":"1h"},"input":[{"role":"user","content":%q}]}`, text),
			usagePath: "input_tokens_details",
		},
	} {
		for _, stream := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s/stream=%v", tc.name, stream), func(t *testing.T) {
				resetKimiStreamCacheHints()
				body := fmt.Sprintf(tc.body, stream)
				reply := `{"model":"Kimi-K3","choices":[{"message":{"role":"assistant","content":"OK"},"finish_reason":"stop"}],"usage":` + usage + "}"
				if stream {
					reply = "data: " + `{"model":"Kimi-K3","choices":[{"delta":{"content":"OK"},"finish_reason":"stop"}]}` + "\n\ndata: " + `{"model":"Kimi-K3","choices":[],"usage":` + usage + "}\n\ndata: [DONE]\n\n"
				}
				account := volcEnginePlanTestAccount()
				account.Credentials["api_key"] = "test"
				account.Credentials["api_protocol"] = APIProtocolChatCompletions
				account.Credentials["model_mapping"] = map[string]any{"kimi-k3": "Kimi-K3"}
				up := &httpUpstreamRecorder{resp: newOpenAIRejectedFieldTestResponse(200, reply)}
				if stream {
					up.resp.Header.Set("Content-Type", "text/event-stream")
				}
				svc := &OpenAIGatewayService{cfg: rawChatCompletionsTestConfig(), httpUpstream: up}
				rec := httptest.NewRecorder()
				c, _ := gin.CreateTestContext(rec)
				c.Request = httptest.NewRequest("POST", tc.path, strings.NewReader(body))
				var result *OpenAIForwardResult
				var err error
				if tc.path == "/v1/responses" {
					result, err = svc.Forward(context.Background(), c, account, []byte(body))
				} else {
					result, err = svc.ForwardAsChatCompletionsDispatched(context.Background(), c, account, []byte(body), "", "")
				}
				require.NoError(t, err)
				require.Equal(t, "Kimi-K3", gjson.GetBytes(up.lastBody, "model").String())
				require.Equal(t, 1024, result.Usage.CacheCreationInputTokens)
				want5m, want1h := 1024, 0
				if tc.ttl == "1h" {
					want5m, want1h = 0, 1024
					require.Equal(t, 1024, result.Usage.CacheCreation1hTokens)
				} else {
					require.Equal(t, 1024, result.Usage.CacheCreation5mTokens)
				}
				requireKimiMshHeaders(t, rec, up, stream, want5m, want1h)
				usageJSON := gjson.Get(rec.Body.String(), "usage")
				if stream {
					for _, line := range strings.Split(rec.Body.String(), "\n") {
						data, ok := extractOpenAISSEDataLine(line)
						if !ok {
							continue
						}
						if u := gjson.Get(data, "usage"); u.IsObject() {
							usageJSON = u
						}
						if u := gjson.Get(data, "response.usage"); gjson.Get(data, "type").String() == "response.completed" && u.IsObject() {
							usageJSON = u
						}
					}
				}
				require.EqualValues(t, 1024, usageJSON.Get(tc.usagePath+".cache_write_tokens").Int())
			})
		}
	}
}
