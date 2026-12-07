//go:build unit

package service

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

// geminiNativeTruncationCase 是守卫的双向矩阵：每个形状要么必须被判为截断，
// 要么必须完全静默通过。MAX_TOKENS / SAFETY 是模型侧生成结果，不是上游故障。
type geminiNativeTruncationCase struct {
	name string
	// wire 是上游 SSE 字节（干净 EOF，无传输层错误）。
	wire string
	// wantTruncated 为 true 时守卫必须报错并记 stream_truncated。
	wantTruncated bool
	// wantOpsEvent 为 false 时守卫不得新增任何上游错误事件（空流由
	// finalizeGeminiSSESignal 自己登记，与本守卫无关）。
	wantOpsEvent bool
}

func geminiNativeTruncationCases() []geminiNativeTruncationCase {
	const chunk = `data: {"candidates":[{"content":{"parts":[{"text":"half an answer"}]}}],"usageMetadata":{"promptTokenCount":12}}` + "\n\n"
	return []geminiNativeTruncationCase{
		{
			name:          "truncated_clean_eof_without_finish_reason",
			wire:          chunk + chunk,
			wantTruncated: true,
			wantOpsEvent:  true,
		},
		{
			name: "complete_stop_is_silent",
			wire: chunk + `data: {"candidates":[{"content":{"parts":[{"text":"."}]},"finishReason":"STOP"}],"usageMetadata":{"promptTokenCount":12,"candidatesTokenCount":5}}` + "\n\n",
		},
		{
			name: "snake_case_stop_is_silent",
			wire: chunk + `data: {"candidates":[{"finish_reason":"STOP"}]}` + "\n\n",
		},
		{
			name:          "secondary_stop_with_unfinished_primary_is_truncated",
			wire:          chunk + `data: {"candidates":[{"index":0},{"index":1,"finishReason":"STOP"}]}` + "\n\n",
			wantTruncated: true,
			wantOpsEvent:  true,
		},
		{
			name: "both_candidates_completed_in_separate_frames",
			wire: chunk + `data: {"candidates":[{"index":1,"finish_reason":"STOP"}]}` + "\n\n" +
				`data: {"candidates":[{"finishReason":"MAX_TOKENS"}]}` + "\n\n",
		},
		{
			name: "second_candidate_started_after_primary_stop_is_truncated",
			wire: chunk + `data: {"candidates":[{"finishReason":"STOP"}]}` + "\n\n" +
				`data: {"candidates":[{"index":1,"content":{"parts":[{"text":"partial"}]}}]}` + "\n\n",
			wantTruncated: true,
			wantOpsEvent:  true,
		},
		{
			name:          "unspecified_finish_reason_is_not_terminal",
			wire:          chunk + `data: {"candidates":[{"finishReason":"FINISH_REASON_UNSPECIFIED"}]}` + "\n\n",
			wantTruncated: true,
			wantOpsEvent:  true,
		},
		{
			name:          "numeric_zero_finish_reason_is_not_terminal",
			wire:          chunk + `data: {"candidates":[{"finishReason":"0"}]}` + "\n\n",
			wantTruncated: true,
			wantOpsEvent:  true,
		},
		{
			// MAX_TOKENS 是模型生成结果：守卫必须静默，不得换号。
			name: "max_tokens_is_silent",
			wire: chunk + `data: {"candidates":[{"content":{"parts":[{"text":"."}]},"finishReason":"MAX_TOKENS"}],"usageMetadata":{"promptTokenCount":12,"candidatesTokenCount":5}}` + "\n\n",
		},
		{
			// SAFETY 已由 gemini_response_signal.go 按请求级内容过滤记账。
			name: "safety_is_silent",
			wire: chunk + `data: {"candidates":[{"finishReason":"SAFETY"}],"usageMetadata":{"promptTokenCount":12}}` + "\n\n",
		},
		{
			name: "prompt_blocked_is_silent",
			wire: chunk + `data: {"promptFeedback":{"blockReason":"SAFETY"}}` + "\n\n",
		},
		{
			name: "error_envelope_is_silent",
			wire: chunk + `data: {"error":{"code":503,"status":"UNAVAILABLE","message":"overloaded"}}` + "\n\n",
		},
		{
			name: "done_sentinel_is_silent",
			wire: chunk + "data: [DONE]\n\n",
		},
		{
			// 零 data 事件的空流由 finalizeGeminiSSESignal 登记 EMPTY_STREAM；
			// 本守卫不得改变其行为，也不得叠加第二条错误。
			name: "empty_stream_keeps_existing_behavior",
			wire: "\n\n",
		},
	}
}

func geminiNativeTruncationRequire(t *testing.T, c *gin.Context, tc geminiNativeTruncationCase, err error) {
	t.Helper()
	truncatedEvents := 0
	if raw, ok := c.Get(OpsUpstreamErrorsKey); ok {
		events, _ := raw.([]*OpsUpstreamErrorEvent)
		for _, ev := range events {
			if ev != nil && ev.Kind == "stream_truncated" {
				truncatedEvents++
			}
		}
	}

	if !tc.wantTruncated {
		require.NoError(t, err, "%s must pass silently", tc.name)
		require.Zero(t, truncatedEvents, "%s must not record stream_truncated", tc.name)
		return
	}

	require.ErrorIs(t, err, ErrGeminiNativeStreamTruncated)
	var failoverErr *UpstreamFailoverError
	require.NotErrorAs(t, err, &failoverErr,
		"bytes already reached the client: replay would duplicate content")
	require.Equal(t, 1, truncatedEvents, "exactly one stream_truncated event")

	streamErrs := GetOpsStreamErrors(c)
	require.NotEmpty(t, streamErrs)
	last := streamErrs[len(streamErrs)-1]
	require.Equal(t, GeminiNativeStreamTruncatedCode, last.Code)
	require.True(t, last.CountTowardsSLA, "truncated answers must count towards SLA")
	require.Equal(t, http.StatusBadGateway, last.IntendedStatus)
}

// TestGeminiNativeStreamTruncationGuard covers the Gemini native passthrough
// (streamGenerateContent?alt=sse) in both directions: a clean EOF before any
// terminal event must fail, every legitimate terminal shape must stay silent.
func TestGeminiNativeStreamTruncationGuard(t *testing.T) {
	for _, tc := range geminiNativeTruncationCases() {
		t.Run(tc.name, func(t *testing.T) {
			gin.SetMode(gin.TestMode)
			rec := httptest.NewRecorder()
			c, _ := gin.CreateTestContext(rec)
			c.Request = httptest.NewRequest(http.MethodPost,
				"/v1beta/models/gemini-2.5-pro:streamGenerateContent?alt=sse", nil)

			resp := &http.Response{
				StatusCode: http.StatusOK,
				Body:       io.NopCloser(strings.NewReader(tc.wire)),
				Header:     http.Header{"Content-Type": []string{"text/event-stream"}},
			}
			svc := &GeminiMessagesCompatService{cfg: &config.Config{}}
			account := &Account{ID: 42, Name: "gemini-acct", Platform: PlatformGemini}

			_, err := svc.handleNativeStreamingResponse(c, resp, time.Now(), false, account, "req-1", nil, nil)
			geminiNativeTruncationRequire(t, c, tc, err)
		})
	}
}

// TestAntigravityGeminiStreamTruncationGuard covers the Antigravity native
// Gemini passthrough, which shares the same wire format and the same bug.
func TestAntigravityGeminiStreamTruncationGuard(t *testing.T) {
	for _, tc := range geminiNativeTruncationCases() {
		t.Run(tc.name, func(t *testing.T) {
			gin.SetMode(gin.TestMode)
			rec := httptest.NewRecorder()
			c, _ := gin.CreateTestContext(rec)
			c.Request = httptest.NewRequest(http.MethodPost,
				"/v1beta/models/gemini-2.5-pro:streamGenerateContent?alt=sse", nil)

			resp := &http.Response{
				StatusCode: http.StatusOK,
				Body:       io.NopCloser(strings.NewReader(tc.wire)),
				Header:     http.Header{"Content-Type": []string{"text/event-stream"}},
			}
			svc := newAntigravityTestService(&config.Config{
				Gateway: config.GatewayConfig{MaxLineSize: defaultMaxLineSize},
			})
			account := &Account{ID: 43, Name: "antigravity-acct", Platform: PlatformAntigravity}

			streamRes, err := svc.handleGeminiStreamingResponse(c, resp, time.Now())
			if err == nil {
				err = finalizeAntigravityGeminiStreamTruncation(c, streamRes, account, "req-2")
			}
			geminiNativeTruncationRequire(t, c, tc, err)
		})
	}
}

// Client-side cancellation cancels the upstream request too, so its EOF is
// indistinguishable from a real truncation. Keep the existing semantics: bill
// the collected usage, do not blame the account.
func TestGeminiNativeStreamTruncation_ClientAbortIsNotUpstreamFault(t *testing.T) {
	gin.SetMode(gin.TestMode)
	rec := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(rec)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	c.Request = httptest.NewRequest(http.MethodPost,
		"/v1beta/models/gemini-2.5-pro:streamGenerateContent?alt=sse", nil).WithContext(ctx)

	wire := `data: {"candidates":[{"content":{"parts":[{"text":"half"}]}}]}` + "\n\n"
	resp := &http.Response{
		StatusCode: http.StatusOK,
		Body:       io.NopCloser(strings.NewReader(wire)),
		Header:     http.Header{"Content-Type": []string{"text/event-stream"}},
	}
	svc := &GeminiMessagesCompatService{cfg: &config.Config{}}
	_, err := svc.handleNativeStreamingResponse(c, resp, time.Now(), false,
		&Account{ID: 44, Name: "acct", Platform: PlatformGemini}, "req-3", nil, nil)
	require.NoError(t, err, "client abort must not be attributed to the upstream account")
}

// A truncated Antigravity stream must end with a native error frame so the
// client sees an explicit 502 instead of a bare EOF; a complete stream must not.
func TestAntigravityGeminiStreamTruncation_WritesClientErrorFrame(t *testing.T) {
	for _, tc := range geminiNativeTruncationCases() {
		t.Run(tc.name, func(t *testing.T) {
			gin.SetMode(gin.TestMode)
			rec := httptest.NewRecorder()
			c, _ := gin.CreateTestContext(rec)
			c.Request = httptest.NewRequest(http.MethodPost,
				"/v1beta/models/gemini-2.5-pro:streamGenerateContent?alt=sse", nil)
			resp := &http.Response{
				StatusCode: http.StatusOK,
				Body:       io.NopCloser(strings.NewReader(tc.wire)),
				Header:     http.Header{"Content-Type": []string{"text/event-stream"}},
			}
			svc := newAntigravityTestService(&config.Config{
				Gateway: config.GatewayConfig{MaxLineSize: defaultMaxLineSize},
			})
			account := &Account{ID: 43, Name: "antigravity-acct", Platform: PlatformAntigravity}

			streamRes, err := svc.handleGeminiStreamingResponse(c, resp, time.Now())
			require.NoError(t, err)
			require.Equal(t, tc.wantTruncated, finalizeAntigravityGeminiStreamTruncation(c, streamRes, account, "req-4") != nil)

			body := rec.Body.String()
			if tc.wantTruncated {
				require.True(t, strings.HasSuffix(body, geminiNativeSSEErrorFrame(http.StatusBadGateway, GeminiNativeStreamTruncatedCode)),
					"error frame must be the last frame the client receives")
				return
			}
			require.NotContains(t, body, GeminiNativeStreamTruncatedCode)
		})
	}
}

func TestGeminiNativeEventHoldable(t *testing.T) {
	cases := []struct {
		name string
		raw  string
		want bool
	}{
		{name: "signature", raw: `{"candidates":[{"content":{"parts":[{"thoughtSignature":"SIG"}]}}]}`, want: true},
		{name: "empty_text", raw: `{"candidates":[{"content":{"parts":[{"text":"  "}]}}]}`, want: true},
		{name: "thought_text", raw: `{"candidates":[{"content":{"parts":[{"thought":true,"text":"hmm"}]}}]}`, want: true},
		{name: "usage_only", raw: `{"usageMetadata":{"promptTokenCount":12,"totalTokenCount":12}}`, want: true},
		{name: "visible_text", raw: `{"candidates":[{"content":{"parts":[{"text":"answer"}]}}]}`, want: false},
		{name: "function_call", raw: `{"candidates":[{"content":{"parts":[{"functionCall":{"name":"x"}}]}}]}`, want: false},
		{name: "inline_data", raw: `{"candidates":[{"content":{"parts":[{"inlineData":{"mimeType":"image/png","data":"abc"}}]}}]}`, want: false},
		{name: "stop", raw: `{"candidates":[{"content":{"parts":[{"thoughtSignature":"SIG"}]},"finishReason":"STOP"}]}`, want: false},
		{name: "snake_case_stop", raw: `{"candidates":[{"finish_reason":"STOP"}]}`, want: false},
		{name: "secondary_candidate_stop", raw: `{"candidates":[{"index":0},{"index":1,"finishReason":"STOP"}]}`, want: false},
		{name: "unspecified_finish_reason", raw: `{"candidates":[{"finishReason":"FINISH_REASON_UNSPECIFIED"}]}`, want: true},
		{name: "error", raw: `{"error":{"code":503,"message":"overloaded","status":"UNAVAILABLE"}}`, want: false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			require.Equal(t, tc.want, geminiNativeEventHoldable([]byte(tc.raw)))
		})
	}
}

func TestAntigravityGeminiEmptyPrefixTruncationFailoversWithoutModelBytes(t *testing.T) {
	const (
		signature = `data: {"candidates":[{"content":{"parts":[{"thoughtSignature":"SIG_HELD"}]}}]}` + "\n\n"
		thought   = `data: {"candidates":[{"content":{"parts":[{"thought":true,"text":"THOUGHT_ONLY"}]}}]}` + "\n\n"
		blankText = `data: {"candidates":[{"content":{"parts":[{"text":"   "}]}}]}` + "\n\n"
		answer    = `data: {"candidates":[{"content":{"parts":[{"text":"VISIBLE_ANSWER"}]}}]}` + "\n\n"
		wrapped   = `data: {"response":{"candidates":[{"content":{"parts":[{"thoughtSignature":"SIG_HELD"}]}}]}}` + "\n\n"
		stop      = `data: {"candidates":[{"content":{"parts":[{"thoughtSignature":"SIG_HELD"}]},"finishReason":"STOP"}]}` + "\n\n"
		tool      = `data: {"candidates":[{"content":{"parts":[{"functionCall":{"name":"lookup"}}]}}]}` + "\n\n"
		image     = `data: {"candidates":[{"content":{"parts":[{"inlineData":{"mimeType":"image/png","data":"abc"}}]}}]}` + "\n\n"
	)
	cases := []struct {
		name         string
		wire         string
		wantFailover bool
		// ordered lists fragments that must appear in the client body, in order.
		ordered []string
		absent  []string
	}{
		{
			name:         "signature_only",
			wire:         signature,
			wantFailover: true,
			absent:       []string{"SIG_HELD", "data:"},
		},
		{
			name:         "empty_text",
			wire:         blankText,
			wantFailover: true,
			absent:       []string{"data:"},
		},
		{
			name:         "thought_only",
			wire:         thought,
			wantFailover: true,
			absent:       []string{"THOUGHT_ONLY", "data:"},
		},
		{
			name:         "wrapped_signature_only",
			wire:         wrapped,
			wantFailover: true,
			absent:       []string{"SIG_HELD", "data:"},
		},
		{
			name:    "signature_then_text_stays_terminal",
			wire:    signature + thought + answer,
			ordered: []string{"SIG_HELD", "THOUGHT_ONLY", "VISIBLE_ANSWER", GeminiNativeStreamTruncatedCode},
		},
		{
			name:    "stop_flushes_signature",
			wire:    signature + stop,
			ordered: []string{"SIG_HELD", "STOP"},
			absent:  []string{GeminiNativeStreamTruncatedCode},
		},
		{
			name:    "function_call_stays_terminal",
			wire:    tool,
			ordered: []string{"lookup", GeminiNativeStreamTruncatedCode},
		},
		{
			name:    "inline_data_stays_terminal",
			wire:    image,
			ordered: []string{"inlineData", GeminiNativeStreamTruncatedCode},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			gin.SetMode(gin.TestMode)
			rec := httptest.NewRecorder()
			c, _ := gin.CreateTestContext(rec)
			c.Request = httptest.NewRequest(http.MethodPost,
				"/v1beta/models/gemini-2.5-pro:streamGenerateContent?alt=sse", nil)
			resp := &http.Response{
				StatusCode: http.StatusOK,
				Body:       io.NopCloser(strings.NewReader(tc.wire)),
				Header:     http.Header{"Content-Type": []string{"text/event-stream"}},
			}
			svc := newAntigravityTestService(&config.Config{
				Gateway: config.GatewayConfig{MaxLineSize: defaultMaxLineSize},
			})
			account := &Account{ID: 43, Name: "antigravity-acct", Platform: PlatformAntigravity}

			streamRes, err := svc.handleGeminiStreamingResponse(c, resp, time.Now())
			require.NoError(t, err)
			err = finalizeAntigravityGeminiStreamTruncation(c, streamRes, account, "req-empty")

			body := rec.Body.String()
			cursor := 0
			for _, fragment := range tc.ordered {
				idx := strings.Index(body[cursor:], fragment)
				require.GreaterOrEqual(t, idx, 0, "missing %q in %q", fragment, body)
				cursor += idx + len(fragment)
			}
			for _, fragment := range tc.absent {
				require.NotContains(t, body, fragment)
			}

			truncatedEvents := 0
			if raw, ok := c.Get(OpsUpstreamErrorsKey); ok {
				events, _ := raw.([]*OpsUpstreamErrorEvent)
				for _, ev := range events {
					if ev != nil && ev.Kind == "stream_truncated" {
						truncatedEvents++
					}
				}
			}
			if !tc.wantFailover {
				require.NotErrorAs(t, err, new(*UpstreamFailoverError))
				if len(tc.ordered) > 0 && strings.Contains(tc.ordered[len(tc.ordered)-1], GeminiNativeStreamTruncatedCode) {
					require.ErrorIs(t, err, ErrGeminiNativeStreamTruncated)
					require.Equal(t, 1, truncatedEvents)
					require.True(t, streamRes.modelBytesWritten)
					require.NotNil(t, streamRes.firstTokenMs)
					streamErrs := GetOpsStreamErrors(c)
					require.NotEmpty(t, streamErrs)
					require.True(t, streamErrs[len(streamErrs)-1].CountTowardsSLA)
				} else {
					require.NoError(t, err)
					require.Zero(t, truncatedEvents)
				}
				return
			}

			var failoverErr *UpstreamFailoverError
			require.ErrorAs(t, err, &failoverErr)
			require.True(t, failoverErr.ShouldRetryNextAccount())
			require.True(t, failoverErr.SafeToFailoverAfterWrite, "separator keepalive was written")
			require.Equal(t, GeminiNativeStreamTruncatedCode, failoverErr.ClientErrorType)
			require.False(t, streamRes.modelBytesWritten)
			require.Nil(t, streamRes.firstTokenMs)
			require.Equal(t, 1, truncatedEvents)
			require.Empty(t, GetOpsStreamErrors(c), "recovered attempts must not count toward SLA yet")
		})
	}
}

func TestAntigravityGeminiEmptyPrefix_ClientAbortDoesNotFailover(t *testing.T) {
	gin.SetMode(gin.TestMode)
	rec := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(rec)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	c.Request = httptest.NewRequest(http.MethodPost,
		"/v1beta/models/gemini-2.5-pro:streamGenerateContent?alt=sse", nil).WithContext(ctx)
	wire := `data: {"candidates":[{"content":{"parts":[{"thoughtSignature":"SIG_HELD"}]}}]}` + "\n\n"
	resp := &http.Response{
		StatusCode: http.StatusOK,
		Body:       io.NopCloser(strings.NewReader(wire)),
		Header:     http.Header{"Content-Type": []string{"text/event-stream"}},
	}
	svc := newAntigravityTestService(&config.Config{
		Gateway: config.GatewayConfig{MaxLineSize: defaultMaxLineSize},
	})
	streamRes, err := svc.handleGeminiStreamingResponse(c, resp, time.Now())
	require.NoError(t, err)
	err = finalizeAntigravityGeminiStreamTruncation(c, streamRes, &Account{ID: 43, Platform: PlatformAntigravity}, "req-abort")
	require.NoError(t, err)
	require.NotContains(t, rec.Body.String(), "SIG_HELD")
	require.NotContains(t, rec.Body.String(), GeminiNativeStreamTruncatedCode)
}

func TestAntigravityGeminiHeldPrefixKeepaliveDependsOnClient(t *testing.T) {
	const (
		signature = `data: {"candidates":[{"content":{"parts":[{"thoughtSignature":"SIG_HELD"}]}}]}` + "\n\n"
		answer    = `data: {"candidates":[{"content":{"parts":[{"text":"VISIBLE_ANSWER"}]}}]}` + "\n\n"
		stop      = `data: {"candidates":[{"finishReason":"STOP"}]}` + "\n\n"
	)
	cases := []struct {
		name      string
		userAgent string
		// leadingNewline is the whitespace keepalive emitted while the signature
		// is held. go-genai / python-genai split on \n\n and treat that newline
		// as part of the first data event.
		leadingNewline bool
	}{
		{name: "gemini_cli", userAgent: "GeminiCLI-tui/0.68.0", leadingNewline: true},
		{name: "go_genai", userAgent: "google-genai-sdk/1.71.0 gl-go/go1.28", leadingNewline: false},
		{name: "python_genai", userAgent: "google-genai-sdk/1.20.0 gl-python/3.12.4", leadingNewline: false},
		// Real agy UA must not get a leading "\n" while thought/signature prefixes are held.
		{name: "agy_aidev_client", userAgent: "antigravity/cli/1.5.12 (aidev_client; os_type=darwin; arch=arm64; cl=1023297289; auth_method=consumer)", leadingNewline: false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			gin.SetMode(gin.TestMode)
			rec := httptest.NewRecorder()
			c, _ := gin.CreateTestContext(rec)
			c.Request = httptest.NewRequest(http.MethodPost,
				"/v1beta/models/gemini-2.5-pro:streamGenerateContent?alt=sse", nil)
			c.Request.Header.Set("User-Agent", tc.userAgent)
			resp := &http.Response{
				StatusCode: http.StatusOK,
				Body:       io.NopCloser(strings.NewReader(signature + answer + stop)),
				Header:     http.Header{"Content-Type": []string{"text/event-stream"}},
			}
			svc := newAntigravityTestService(&config.Config{
				Gateway: config.GatewayConfig{MaxLineSize: defaultMaxLineSize},
			})
			streamRes, err := svc.handleGeminiStreamingResponse(c, resp, time.Now())
			require.NoError(t, err)
			require.NoError(t, finalizeAntigravityGeminiStreamTruncation(c, streamRes, &Account{ID: 43, Platform: PlatformAntigravity}, "req-ka"))

			body := rec.Body.String()
			require.Equal(t, tc.leadingNewline, strings.HasPrefix(body, "\n"))
			sigAt := strings.Index(body, "SIG_HELD")
			textAt := strings.Index(body, "VISIBLE_ANSWER")
			require.GreaterOrEqual(t, sigAt, 0)
			require.Greater(t, textAt, sigAt)
			framed := body
			if tc.leadingNewline {
				framed = strings.TrimPrefix(body, "\n")
			}
			for _, event := range strings.Split(framed, "\n\n") {
				if event == "" {
					continue
				}
				require.True(t, strings.HasPrefix(event, "data:"), "event %q in %q", event, body)
			}
		})
	}
}

// Mid-stream upstream ": keepalive" + blank must not sticky-glue "\n" onto the
// next data frame for agy/go-genai after model bytes are already flowing.
func TestAntigravityGeminiDropsCommentKeepaliveAfterContentForAgy(t *testing.T) {
	const (
		first   = `data: {"candidates":[{"content":{"parts":[{"text":"HELLO"}]}}]}` + "\n\n"
		comment = ": keepalive\n\n"
		second  = `data: {"candidates":[{"content":{"parts":[{"text":"WORLD"}]},"finishReason":"STOP"}]}` + "\n\n"
	)
	cases := []struct {
		name           string
		userAgent      string
		wantStickyGlue bool
	}{
		{name: "gemini_cli_keeps_whitespace", userAgent: "GeminiCLI-tui/0.68.0", wantStickyGlue: true},
		{name: "agy_drops", userAgent: "antigravity/cli/1.5.12 (aidev_client; os_type=darwin; arch=arm64; cl=1023297289; auth_method=consumer)", wantStickyGlue: false},
		{name: "go_genai_drops", userAgent: "google-genai-sdk/1.71.0 gl-go/go1.28", wantStickyGlue: false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			gin.SetMode(gin.TestMode)
			rec := httptest.NewRecorder()
			c, _ := gin.CreateTestContext(rec)
			c.Request = httptest.NewRequest(http.MethodPost,
				"/v1beta/models/gemini-4-neon:streamGenerateContent?alt=sse", nil)
			c.Request.Header.Set("User-Agent", tc.userAgent)
			resp := &http.Response{
				StatusCode: http.StatusOK,
				Body:       io.NopCloser(strings.NewReader(first + comment + second)),
				Header:     http.Header{"Content-Type": []string{"text/event-stream"}},
			}
			svc := newAntigravityTestService(&config.Config{
				Gateway: config.GatewayConfig{MaxLineSize: defaultMaxLineSize},
			})
			_, err := svc.handleGeminiStreamingResponse(c, resp, time.Now())
			require.NoError(t, err)

			body := rec.Body.String()
			require.Contains(t, body, "HELLO")
			require.Contains(t, body, "WORLD")
			require.NotContains(t, body, ": keepalive")
			// Sticky glue looks like "\ndata:" between the two model frames.
			glued := strings.Contains(body, "\n\ndata:") && strings.Count(body, "\ndata:") > 0
			// After a normal data frame the wire is "...\n\n". A rejected-client
			// path must stay "...\n\ndata:"; a Gemini-CLI path may insert an
			// extra "\n" → "...\n\n\ndata:".
			hasExtraNL := strings.Contains(body, "\n\n\ndata:")
			require.Equal(t, tc.wantStickyGlue, hasExtraNL, "body=%q glued=%v", body, glued)
			for _, event := range strings.Split(strings.TrimSuffix(body, "\n\n"), "\n\n") {
				if event == "" {
					continue
				}
				if tc.wantStickyGlue && strings.HasPrefix(event, "\n") {
					event = strings.TrimPrefix(event, "\n")
				}
				require.True(t, strings.HasPrefix(event, "data:"), "event %q in %q", event, body)
			}
		})
	}
}
