//go:build unit

package service

import (
	"context"
	"errors"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"
)

func TestKimiChatDynamicToolsAcrossProtocols(t *testing.T) {
	gin.SetMode(gin.TestMode)
	body := []byte(`{
		"model":"kimi-k3.1-pro",
		"tools":[{"type":"function","function":{"name":"Lookup","parameters":{"type":"object"}}}],
		"tool_choice":"required",
		"messages":[
			{"role":"system","content":"Answer briefly."},
			{"role":"user","content":"Calculate 23 * 47."},
			{"role":"system","tools":[{"type":"function","function":{"name":"Calculator","parameters":{"type":"object","properties":{"expr":{"type":"string"}},"required":["expr"]}}}]}
		]
	}`)
	for _, protocol := range []string{APIProtocolChatCompletions, APIProtocolResponses, APIProtocolAnthropic} {
		t.Run(protocol, func(t *testing.T) {
			upstream := &httpUpstreamRecorder{err: errors.New("stop after capture")}
			svc := &OpenAIGatewayService{cfg: rawChatCompletionsTestConfig(), httpUpstream: upstream}
			account := adaptiveProtocolTestAccount(PlatformKimi, map[string]any{protocol: "http://kimi.example"})
			account.Credentials["api_protocol"] = protocol
			invalid := []byte(`{"model":"kimi-k3.1-pro","messages":[{"role":"user","tools":[]}]}`)
			rejected := adaptiveProtocolTestContext("/v1/chat/completions", invalid)
			_, err := svc.ForwardAsChatCompletions(context.Background(), rejected, account, invalid, "", "")
			require.Error(t, err)
			require.Equal(t, 400, rejected.Writer.Status())
			require.Nil(t, upstream.lastReq)
			c := adaptiveProtocolTestContext("/v1/chat/completions", body)
			_, err = svc.ForwardAsChatCompletions(context.Background(), c, account, body, "", "")
			require.Error(t, err)
			require.NotNil(t, upstream.lastReq, "%v", err)
			out := gjson.ParseBytes(upstream.lastBody)
			schema := gjson.GetBytes(body, "messages.2.tools.0.function.parameters").Raw
			switch protocol {
			case APIProtocolChatCompletions:
				require.JSONEq(t, `["Lookup","Calculator"]`, out.Get("tools.#.function.name").Raw)
				require.Len(t, out.Get("messages").Array(), 2)
			case APIProtocolResponses:
				require.JSONEq(t, `["Lookup","Calculator"]`, out.Get("tools.#.name").Raw)
				require.JSONEq(t, schema, out.Get("tools.1.parameters").Raw)
				require.Equal(t, "required", out.Get("tool_choice").String())
				require.Len(t, out.Get("input").Array(), 2)
			case APIProtocolAnthropic:
				require.JSONEq(t, `["Lookup","Calculator"]`, out.Get("tools.#.name").Raw)
				require.JSONEq(t, schema, out.Get("tools.1.input_schema").Raw)
				require.Equal(t, "any", out.Get("tool_choice.type").String())
				require.Equal(t, "Answer briefly.", out.Get("system").String())
			}
		})
	}
}
