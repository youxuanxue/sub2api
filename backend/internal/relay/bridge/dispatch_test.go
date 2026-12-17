//go:build unit

package bridge

import (
	"bytes"
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	newapiconstant "github.com/QuantumNous/new-api/constant"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	"github.com/QuantumNous/new-api/service"
	"github.com/gin-gonic/gin"
)

// TK never calls newapi common.InitEnv(), so ensureNewAPIDeps must seed the
// transport tuning vars itself before InitHttpClient builds the shared client.
// Assert against the executed artifact (the live transport), not the package
// vars, so a future reordering that initializes the client first fails here.
func TestEnsureNewAPIDepsSeedsTransportTuning(t *testing.T) {
	ensureNewAPIDeps()

	client := service.GetHttpClient()
	if client == nil {
		t.Fatal("expected shared new-api http client to be initialized")
	}
	transport, ok := client.Transport.(*http.Transport)
	if !ok {
		t.Fatalf("expected *http.Transport, got %T", client.Transport)
	}
	if transport.MaxIdleConns != 500 {
		t.Errorf("MaxIdleConns = %d, want 500 (upstream InitEnv default)", transport.MaxIdleConns)
	}
	if transport.MaxIdleConnsPerHost != 100 {
		t.Errorf("MaxIdleConnsPerHost = %d, want 100 (upstream InitEnv default; zero value falls back to Go default 2)", transport.MaxIdleConnsPerHost)
	}
	if transport.IdleConnTimeout != 90*time.Second {
		t.Errorf("IdleConnTimeout = %v, want 90s (upstream InitEnv default; zero value never reaps idle conns)", transport.IdleConnTimeout)
	}
}

func TestFirstTokenMs_OnlyReportsObservedStreamResponse(t *testing.T) {
	start := time.Unix(100, 0)
	first := start.Add(1250 * time.Millisecond)

	tests := []struct {
		name   string
		info   *relaycommon.RelayInfo
		stream bool
		want   *int
	}{
		{name: "nil relay", info: nil, stream: true},
		{name: "non stream", info: &relaycommon.RelayInfo{StartTime: start, FirstResponseTime: first}, stream: false},
		{name: "no response", info: &relaycommon.RelayInfo{StartTime: start}, stream: true},
		{name: "observed response", info: &relaycommon.RelayInfo{StartTime: start, FirstResponseTime: first}, stream: true, want: func() *int { v := 1250; return &v }()},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := firstTokenMs(tt.info, tt.stream)
			if tt.want == nil {
				if got != nil {
					t.Fatalf("firstTokenMs() = %d, want nil", *got)
				}
				return
			}
			if got == nil || *got != *tt.want {
				t.Fatalf("firstTokenMs() = %v, want %d", got, *tt.want)
			}
		})
	}
}

func TestNormalizeBridgeV1RequestPath(t *testing.T) {
	gin.SetMode(gin.TestMode)
	tests := []struct {
		in   string
		want string
	}{
		{"/responses", "/v1/responses"},
		{"/responses/compact", "/v1/responses/compact"},
		{"/chat/completions", "/v1/chat/completions"},
		{"/embeddings", "/v1/embeddings"},
		{"/images/generations", "/v1/images/generations"},
		{"/v1/responses", "/v1/responses"},
		{"/v1/chat/completions", "/v1/chat/completions"},
		{"/custom/path", "/custom/path"},
	}
	for _, tc := range tests {
		t.Run(tc.in, func(t *testing.T) {
			rec := httptest.NewRecorder()
			c, _ := gin.CreateTestContext(rec)
			c.Request = httptest.NewRequest(http.MethodPost, tc.in, nil)

			restore := normalizeBridgeV1RequestPath(c)
			if got := c.Request.URL.Path; got != tc.want {
				t.Fatalf("normalized path = %q, want %q", got, tc.want)
			}
			restore()
			if got := c.Request.URL.Path; got != tc.in {
				t.Fatalf("restored path = %q, want %q", got, tc.in)
			}
		})
	}
}

func TestDispatchResponses_NormalizesUnprefixedResponsesPath(t *testing.T) {
	gin.SetMode(gin.TestMode)
	var seenPath string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		seenPath = r.URL.Path
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{"id":"resp_1","object":"response","model":"gpt-6.3-astra","status":"completed","output":[{"type":"message","role":"assistant","content":[{"type":"output_text","text":"OK"}]}],"usage":{"input_tokens":5,"output_tokens":2,"total_tokens":7}}`))
	}))
	defer srv.Close()

	body := []byte(`{"model":"gpt-6.3-astra","input":"hi","stream":false}`)
	rec := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(rec)
	c.Request = httptest.NewRequest(http.MethodPost, "/responses", bytes.NewReader(body))
	c.Request.Header.Set("Content-Type", "application/json")

	in := ChannelContextInput{
		ChannelType: newapiconstant.ChannelTypeOpenAI,
		BaseURL:     srv.URL,
		APIKey:      "sk-test",
	}
	out, apiErr := DispatchResponses(context.Background(), c, in, body)
	if apiErr != nil {
		t.Fatalf("DispatchResponses() unexpected error: %v", apiErr)
	}
	if out == nil || out.Usage == nil || out.Usage.CompletionTokens != 2 {
		t.Fatalf("unexpected outcome: %+v", out)
	}
	if seenPath != "/v1/responses" {
		t.Fatalf("upstream received path %q, want /v1/responses", seenPath)
	}
	if c.Request.URL.Path != "/responses" {
		t.Fatalf("caller request path not restored: got %q, want /responses", c.Request.URL.Path)
	}
}

func TestDispatchResponses_RejectsHTML200OnStreamingRequest(t *testing.T) {
	gin.SetMode(gin.TestMode)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`<!doctype html><html><body>SPA</body></html>`))
	}))
	defer srv.Close()

	body := []byte(`{"model":"gpt-6.3-astra","input":"hi","stream":true}`)
	rec := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(rec)
	c.Request = httptest.NewRequest(http.MethodPost, "/responses", bytes.NewReader(body))
	c.Request.Header.Set("Content-Type", "application/json")

	in := ChannelContextInput{
		ChannelType: newapiconstant.ChannelTypeOpenAI,
		BaseURL:     srv.URL,
		APIKey:      "sk-test",
	}
	out, apiErr := DispatchResponses(context.Background(), c, in, body)
	if apiErr == nil {
		t.Fatalf("expected error on text/html 200 streaming response, got nil (out=%+v)", out)
	}
	if apiErr.StatusCode != http.StatusBadGateway {
		t.Fatalf("StatusCode = %d, want %d", apiErr.StatusCode, http.StatusBadGateway)
	}
}
