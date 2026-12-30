//go:build unit

package service

import (
	"context"
	"fmt"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/pkg/apicompat"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"
)

// Spec: docs/approved/kimi-cache-write-metering.md §缓存 TTL 的传递.
// The Messages / Responses client's cache TTL must reach the upstream Chat body,
// where metering reads it, instead of silently settling as 5m.

const kimiTTLCarryUsage = `{"prompt_tokens":1183,"completion_tokens":10,"prompt_tokens_details":{"cached_tokens":0}}`

type kimiTTLCarryRun struct {
	up   *httpUpstreamRecorder
	rec  *httptest.ResponseRecorder
	res  *OpenAIForwardResult
	err  error
	body string
}

func runKimiTTLCarry(t *testing.T, path, body string) kimiTTLCarryRun {
	t.Helper()
	reply := `{"choices":[{"message":{"role":"assistant","content":"ok"},"finish_reason":"stop"}],"usage":` + kimiTTLCarryUsage + "}"
	account := volcEnginePlanTestAccount()
	account.Credentials["api_key"] = "test"
	account.Credentials["api_protocol"] = APIProtocolChatCompletions
	up := &httpUpstreamRecorder{resp: newOpenAIRejectedFieldTestResponse(200, reply)}
	svc := &OpenAIGatewayService{cfg: rawChatCompletionsTestConfig(), httpUpstream: up}
	rec := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(rec)
	c.Request = httptest.NewRequest("POST", path, strings.NewReader(body))
	run := kimiTTLCarryRun{up: up, rec: rec, body: body}
	if path == "/v1/responses" {
		run.res, run.err = svc.Forward(context.Background(), c, account, []byte(body))
	} else {
		run.res, run.err = svc.ForwardAsAnthropic(context.Background(), c, account, []byte(body), "", "")
	}
	return run
}

func (r kimiTTLCarryRun) requireSettled(t *testing.T, wantTTL string) {
	t.Helper()
	require.NoError(t, r.err)
	require.Len(t, r.up.requests, 1)
	if wantTTL == "" {
		require.False(t, gjson.GetBytes(r.up.lastBody, "prompt_cache_options").Exists(), string(r.up.lastBody))
	} else {
		require.Equal(t, wantTTL, gjson.GetBytes(r.up.lastBody, "prompt_cache_options.ttl").String(), string(r.up.lastBody))
	}
	if wantTTL == "1h" {
		require.Equal(t, 1024, r.res.Usage.CacheCreation1hTokens)
		require.Zero(t, r.res.Usage.CacheCreation5mTokens)
		require.Equal(t, "0", r.rec.Header().Get(kimiCacheWriteHeader5m))
		require.Equal(t, "1024", r.rec.Header().Get(kimiCacheWriteHeader1h))
		return
	}
	require.Equal(t, 1024, r.res.Usage.CacheCreation5mTokens)
	require.Zero(t, r.res.Usage.CacheCreation1hTokens)
	require.Equal(t, "1024", r.rec.Header().Get(kimiCacheWriteHeader5m))
	require.Equal(t, "0", r.rec.Header().Get(kimiCacheWriteHeader1h))
}

func (r kimiTTLCarryRun) requireRejected(t *testing.T) {
	t.Helper()
	require.Error(t, r.err)
	require.Equal(t, 400, r.rec.Code)
	require.Empty(t, r.up.requests, "an invalid TTL must not reach the upstream")
}

func TestKimiMessagesCacheTTLCarriedToUpstream(t *testing.T) {
	prefix := fmt.Sprintf("%q", strings.Repeat(" book", 1100))
	const (
		head  = `{"model":"kimi-k3.1-pro","max_tokens":32,`
		user  = `"messages":[{"role":"user","content":"ok"}]}`
		oneH  = `{"type":"ephemeral","ttl":"1h"}`
		fiveM = `{"type":"ephemeral","ttl":"5m"}`
		noTTL = `{"type":"ephemeral"}`
	)
	sysStr := `"system":` + prefix + `,`
	sysBlock := func(cc string) string {
		return `"system":[{"type":"text","text":` + prefix + `,"cache_control":` + cc + `}],`
	}
	cases := []struct {
		name string
		body string
		want string
	}{
		{"top-level 1h", head + `"cache_control":` + oneH + `,` + sysStr + user, "1h"},
		{"system block 1h", head + sysBlock(oneH) + user, "1h"},
		{"message block 1h", head + sysStr + `"messages":[{"role":"user","content":[{"type":"text","text":"ok","cache_control":` + oneH + `}]}]}`, "1h"},
		{"tool block 1h", head + sysStr + `"tools":[{"name":"t","description":"d","input_schema":{"type":"object"},"cache_control":` + oneH + `}],` + user, "1h"},
		{"top-level 5m with block 1h takes the longest", head + `"cache_control":` + fiveM + `,` + sysBlock(oneH) + user, "1h"},
		{"top-level 5m", head + `"cache_control":` + fiveM + `,` + sysStr + user, ""},
		{"breakpoint without ttl", head + `"cache_control":` + noTTL + `,` + sysStr + user, ""},
		{"no cache_control", head + sysStr + user, ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			run := runKimiTTLCarry(t, "/v1/messages", tc.body)
			run.requireSettled(t, tc.want)
		})
	}
}

func TestKimiMessagesInvalidCacheTTLRejected(t *testing.T) {
	prefix := fmt.Sprintf("%q", strings.Repeat(" book", 1100))
	for name, body := range map[string]string{
		"top-level 30m":               `{"model":"kimi-k3.1-pro","max_tokens":32,"cache_control":{"type":"ephemeral","ttl":"30m"},"system":` + prefix + `,"messages":[{"role":"user","content":"ok"}]}`,
		"system block 1H":             `{"model":"kimi-k3.1-pro","max_tokens":32,"system":[{"type":"text","text":` + prefix + `,"cache_control":{"type":"ephemeral","ttl":"1H"}}],"messages":[{"role":"user","content":"ok"}]}`,
		"message block 2h":            `{"model":"kimi-k3.1-pro","max_tokens":32,"system":` + prefix + `,"messages":[{"role":"user","content":[{"type":"text","text":"ok","cache_control":{"type":"ephemeral","ttl":"2h"}}]}]}`,
		"valid 1h plus invalid block": `{"model":"kimi-k3.1-pro","max_tokens":32,"cache_control":{"type":"ephemeral","ttl":"1h"},"system":[{"type":"text","text":` + prefix + `,"cache_control":{"type":"ephemeral","ttl":"30m"}}],"messages":[{"role":"user","content":"ok"}]}`,
	} {
		t.Run(name, func(t *testing.T) {
			run := runKimiTTLCarry(t, "/v1/messages", body)
			run.requireRejected(t)
			require.Equal(t, "invalid_request_error", gjson.Get(run.rec.Body.String(), "error.type").String(), run.rec.Body.String())
			require.Contains(t, gjson.Get(run.rec.Body.String(), "error.message").String(), "5m or 1h")
		})
	}
}

func TestKimiResponsesCacheOptionsCarriedToUpstream(t *testing.T) {
	prefix := strings.Repeat(" book", 1100)
	for _, tc := range []struct {
		name, options, want string
	}{
		{"1h", `,"prompt_cache_options":{"ttl":"1h"}`, "1h"},
		{"5m", `,"prompt_cache_options":{"ttl":"5m"}`, "5m"},
		{"absent", ``, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			body := fmt.Sprintf(`{"model":"kimi-k3","stream":false,"store":false,"instructions":%q,"input":[{"role":"user","content":"ok"}]%s}`, prefix, tc.options)
			run := runKimiTTLCarry(t, "/v1/responses", body)
			run.requireSettled(t, tc.want)
		})
	}
}

func TestKimiResponsesInvalidCacheOptionsRejected(t *testing.T) {
	prefix := strings.Repeat(" book", 1100)
	for _, options := range []string{`{"ttl":"30m"}`, `{"ttl":"1H"}`, `{"ttl":300}`} {
		t.Run(options, func(t *testing.T) {
			body := fmt.Sprintf(`{"model":"kimi-k3","stream":false,"store":false,"prompt_cache_options":%s,"instructions":%q,"input":[{"role":"user","content":"ok"}]}`, options, prefix)
			run := runKimiTTLCarry(t, "/v1/responses", body)
			run.requireRejected(t)
			require.Equal(t, "prompt_cache_options.ttl", gjson.Get(run.rec.Body.String(), "error.param").String(), run.rec.Body.String())
		})
	}
}

// Out-of-scope accounts and models keep their request untouched, even when the
// client sends a TTL the Kimi contract would reject.
func TestKimiCacheTTLCarryLeavesOutOfScopeRequestsUntouched(t *testing.T) {
	req := &apicompat.AnthropicRequest{CacheControl: &apicompat.AnthropicCacheControl{Type: "ephemeral", TTL: "30m"}}
	responses := &apicompat.ResponsesRequest{PromptCacheOptions: []byte(`{"ttl":"1h"}`)}

	volc := volcEnginePlanTestAccount()
	other := forceChatMessagesFallbackAccount()
	for name, tc := range map[string]struct {
		account *Account
		model   string
	}{
		"non-Volc account": {other, "kimi-k3.1-pro"},
		"nil account":      {nil, "kimi-k3.1-pro"},
		"non-metered kimi": {volc, "kimi-k2.6"},
		"unrelated model":  {volc, "deepseek-v4.1-flash"},
	} {
		t.Run(name, func(t *testing.T) {
			chat := &apicompat.ChatCompletionsRequest{}
			require.NoError(t, applyKimiMessagesCacheTTL(nil, tc.account, tc.model, req, chat))
			carryKimiResponsesCacheOptions(tc.account, tc.model, responses, chat)
			require.Empty(t, chat.PromptCacheOptions)
		})
	}
}

func TestKimiMessagesMappedMixedCaseCacheTTL(t *testing.T) {
	resetKimiStreamCacheHints()
	prefix := strings.Repeat(" book", 1100)
	reply := `{"model":"Kimi-K3","choices":[{"message":{"role":"assistant","content":"ok"},"finish_reason":"stop"}],"usage":` + kimiTTLCarryUsage + "}"

	t.Run("1h_settled", func(t *testing.T) {
		account := volcEnginePlanTestAccount()
		account.Credentials["api_key"] = "test"
		account.Credentials["api_protocol"] = APIProtocolChatCompletions
		account.Credentials["model_mapping"] = map[string]any{"kimi-k3": "Kimi-K3"}
		up := &httpUpstreamRecorder{resp: newOpenAIRejectedFieldTestResponse(200, reply)}
		svc := &OpenAIGatewayService{cfg: rawChatCompletionsTestConfig(), httpUpstream: up}
		rec := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(rec)
		body := fmt.Sprintf(`{"model":"kimi-k3","max_tokens":32,"system":[{"type":"text","text":%q,"cache_control":{"type":"ephemeral","ttl":"1h"}}],"messages":[{"role":"user","content":"ok"}]}`, prefix)
		c.Request = httptest.NewRequest("POST", "/v1/messages", strings.NewReader(body))
		res, err := svc.ForwardAsAnthropic(context.Background(), c, account, []byte(body), "", "")
		require.NoError(t, err)
		require.Equal(t, "Kimi-K3", gjson.GetBytes(up.lastBody, "model").String())
		require.Equal(t, "1h", gjson.GetBytes(up.lastBody, "prompt_cache_options.ttl").String())
		require.Equal(t, 1024, res.Usage.CacheCreation1hTokens)
		require.Equal(t, "0", rec.Header().Get(kimiCacheWriteHeader5m))
		require.Equal(t, "1024", rec.Header().Get(kimiCacheWriteHeader1h))
		require.EqualValues(t, 1024, gjson.Get(rec.Body.String(), "usage.cache_creation.ephemeral_1h_input_tokens").Int())
	})

	t.Run("10m_rejected", func(t *testing.T) {
		account := volcEnginePlanTestAccount()
		account.Credentials["api_key"] = "test"
		account.Credentials["api_protocol"] = APIProtocolChatCompletions
		account.Credentials["model_mapping"] = map[string]any{"kimi-k3": "Kimi-K3"}
		up := &httpUpstreamRecorder{resp: newOpenAIRejectedFieldTestResponse(200, reply)}
		svc := &OpenAIGatewayService{cfg: rawChatCompletionsTestConfig(), httpUpstream: up}
		rec := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(rec)
		body := fmt.Sprintf(`{"model":"kimi-k3","max_tokens":32,"system":[{"type":"text","text":%q,"cache_control":{"type":"ephemeral","ttl":"10m"}}],"messages":[{"role":"user","content":"ok"}]}`, prefix)
		c.Request = httptest.NewRequest("POST", "/v1/messages", strings.NewReader(body))
		_, err := svc.ForwardAsAnthropic(context.Background(), c, account, []byte(body), "", "")
		require.Error(t, err)
		require.Equal(t, 400, rec.Code)
		require.Empty(t, up.requests)
	})
}
