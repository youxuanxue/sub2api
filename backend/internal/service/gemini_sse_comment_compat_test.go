package service

import (
	"io"
	"net/http"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

func TestGeminiClientRejectsSSEComments(t *testing.T) {
	cases := []struct {
		name string
		hint string
		want bool
	}{
		{"go-genai sdk marker", "google-genai-sdk/1.71.0 gl-go/go1.28-20260721-RC03 cl/951519500 +3ebc191975 X:fieldtrack,boringcrypto", true},
		{"python-genai", "google-genai-sdk/1.20.0 gl-python/3.12.4", true},
		// Real agy wire UA (BuildUserAgent): no google-genai-sdk marker, still go-genai framing.
		{"agy aidev_client", "antigravity/cli/1.5.12 (aidev_client; os_type=darwin; arch=arm64; cl=1023297289; auth_method=consumer)", true},
		{"agy bare antigravity/cli", "antigravity/cli/1.5.12 darwin/arm64", true},
		{"js-genai 1.9.0 stalls on comments", "google-genai-sdk/1.9.0 gl-node/22.3.0", true},
		{"js-genai 1.30.0 (Gemini CLI 0.68)", "google-genai-sdk/1.30.0 gl-node/v24.22.3", true},
		{"js-genai 1.31.0", "google-genai-sdk/1.31.0 gl-node/v24.22.3", true},
		{"js-genai 1.32.0 tolerates comments", "google-genai-sdk/1.32.0 gl-node/v24.22.3", false},
		{"js-genai 1.52.0", "google-genai-sdk/1.52.0 gl-node/v22.3.0", false},
		{"js-genai 3.6.0", "google-genai-sdk/3.6.0 gl-node/v24.22.3", false},
		{"js-genai unparsable version", "google-genai-sdk/dev gl-node/v24.22.3", false},
		{"gemini-cli user agent alone", "GeminiCLI/0.60.0 (darwin; arm64)", false},
		{"curl", "curl/8.7.1", false},
		{"empty", "", false},
		{"case-insensitive", "Google-GenAI-SDK/1.0.0 GL-Go/go1.27", true},
		{"agy case-insensitive", "Antigravity/CLI/1.5.12 (Aidev_Client; os_type=darwin)", true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			require.Equal(t, tc.want, geminiClientRejectsSSEComments(tc.hint))
		})
	}
}

func TestDownstreamRejectsSSECommentsReadsBothHeaders(t *testing.T) {
	gin.SetMode(gin.TestMode)
	c, _ := newAntigravityCompatContext(http.MethodPost, "/v1beta/models/gemini-3.8-flash:streamGenerateContent", nil)
	require.False(t, downstreamRejectsSSEComments(c))

	c.Request.Header.Set("X-Goog-Api-Client", "google-genai-sdk/1.71.0 gl-go/go1.28")
	require.True(t, downstreamRejectsSSEComments(c))

	c.Request.Header.Del("X-Goog-Api-Client")
	c.Request.Header.Set("User-Agent", "google-genai-sdk/1.71.0 gl-go/go1.28")
	require.True(t, downstreamRejectsSSEComments(c))

	c.Request.Header.Del("X-Goog-Api-Client")
	c.Request.Header.Set("User-Agent", "antigravity/cli/1.5.12 (aidev_client; os_type=darwin; arch=arm64; cl=1023297289; auth_method=consumer)")
	require.True(t, downstreamRejectsSSEComments(c))

	// Gemini CLI: the User-Agent names the CLI, the SDK version is only in X-Goog-Api-Client.
	c.Request.Header.Set("User-Agent", "GeminiCLI-tui/0.68.0/gemini-4-argon-high (linux; x64; terminal)")
	c.Request.Header.Set("X-Goog-Api-Client", "google-genai-sdk/1.30.0 gl-node/v24.22.3")
	require.True(t, downstreamRejectsSSEComments(c))

	require.False(t, downstreamRejectsSSEComments(nil))
}

// runAntigravityGeminiStreamWithIdle 起一条上游流：先发一个 data 事件，然后空闲 idle 时长再关闭，
// 返回写给下游的全部字节。用来观察空闲心跳是空白帧 "\n"，还是对 go/python genai 被关掉。
func runAntigravityGeminiStreamWithIdle(t *testing.T, userAgent string, idle time.Duration) (out string) {
	t.Helper()
	synctest.Test(t, func(t *testing.T) {
		gin.SetMode(gin.TestMode)
		svc := newAntigravityCompatService(
			config.GatewayConfig{MaxLineSize: defaultMaxLineSize, StreamKeepaliveInterval: 1},
			nil,
		)
		c, recorder := newAntigravityCompatContext(http.MethodPost, "/v1beta/models/gemini-3.8-flash:streamGenerateContent", nil)
		if userAgent != "" {
			c.Request.Header.Set("User-Agent", userAgent)
		}
		reader, writer := io.Pipe()
		resp := &http.Response{StatusCode: http.StatusOK, Header: http.Header{}, Body: reader}
		done := make(chan error, 1)
		go func() {
			_, err := svc.handleGeminiStreamingResponse(c, resp, time.Now())
			done <- err
		}()
		_, err := io.WriteString(
			writer,
			`data: {"response":{"responseId":"resp_1","candidates":[{"content":{"parts":[{"text":"partial"}]}}],"usageMetadata":{"promptTokenCount":8,"candidatesTokenCount":1}}}`+"\n\n",
		)
		require.NoError(t, err)
		// Drain the first event before advancing virtual time; wall-clock sleeps race
		// the ticker phase and can close the upstream before the first idle heartbeat.
		synctest.Wait()
		time.Sleep(idle)
		synctest.Wait()
		require.NoError(t, writer.Close())
		require.NoError(t, <-done)
		require.NoError(t, reader.Close())
		out = recorder.Body.String()
	})
	return out
}

func TestAntigravityGeminiStreamUsesWhitespaceKeepaliveForGeminiCLI(t *testing.T) {
	// Gemini CLI / @google/genai throws "Incomplete JSON segment at the end"
	// when an SSE comment heartbeat remains in the buffer. gemini-4-argon
	// thinking regularly outlasts the keepalive interval, so the idle frame
	// must be whitespace and the whole body must still drain.
	out := runAntigravityGeminiStreamWithIdle(t, "GeminiCLI-tui/0.68.0/gemini-4-argon (darwin; arm64; terminal)", 2200*time.Millisecond)
	require.Contains(t, out, `"text":"partial"`)
	require.NotContains(t, out, ":\n\n")
	require.True(t, strings.HasSuffix(out, "\n\n\n"), "whitespace keepalive should follow the data frame, body=%q", out)
	require.True(t, geminiCLISSEFullyDrained(out), "Gemini CLI would throw Incomplete JSON segment at the end; body=%q", out)
}

func TestAntigravityGeminiStreamSkipsCommentKeepaliveForGoGenai(t *testing.T) {
	for _, ua := range []string{
		"google-genai-sdk/1.71.0 gl-go/go1.28-20260721-RC03",
		"antigravity/cli/1.5.12 (aidev_client; os_type=darwin; arch=arm64; cl=1023297289; auth_method=consumer)",
	} {
		t.Run(ua, func(t *testing.T) {
			out := runAntigravityGeminiStreamWithIdle(t, ua, 1200*time.Millisecond)
			require.Contains(t, out, `"text":"partial"`)
			require.False(t, strings.HasSuffix(out, "\n\n\n"), "go-genai/agy must not receive an in-stream heartbeat, body=%q", out)
			for _, event := range strings.Split(out, "\n\n") {
				require.False(t, strings.HasPrefix(event, ":"), "go-genai/agy must never receive an SSE comment event, got %q", event)
			}
		})
	}
}

func TestAntigravityGeminiStreamSkipsCommentKeepaliveForOldJSGenai(t *testing.T) {
	out := runAntigravityGeminiStreamWithIdle(t, "google-genai-sdk/1.30.0 gl-node/v24.22.3", 1200*time.Millisecond)
	require.Contains(t, out, `"text":"partial"`)
	for _, event := range strings.Split(out, "\n\n") {
		require.False(t, strings.HasPrefix(event, ":"), "js-genai < 1.32 must never receive an SSE comment event, got %q", event)
	}
}
