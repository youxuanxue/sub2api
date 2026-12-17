//go:build unit

package service

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	newapiconstant "github.com/QuantumNous/new-api/constant"
	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/Wei-Shaw/sub2api/internal/engine/protocolrouter"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"
)

func tokenseaSupplierDualStackAccount(protocols ...protocolrouter.Protocol) *Account {
	account := &Account{
		ID:          139,
		Name:        "tokensea/default · 档位 1",
		Platform:    PlatformNewAPI,
		Type:        AccountTypeAPIKey,
		ChannelType: newapiconstant.ChannelTypeOpenAI,
		Status:      StatusActive,
		Schedulable: true,
		Concurrency: 10,
		Credentials: map[string]any{
			"api_key":                               "sk-tokensea-test",
			"base_url":                              "https://agent.tokensea.ai",
			"api_base_urls":                         map[string]any{APIProtocolChatCompletions: "https://agent.tokensea.ai"},
			ProtocolEndpointsExclusiveCredentialKey: true,
			"model_mapping": map[string]any{
				"gpt-6.1-sol":   "gpt-6.1-sol",
				"gpt-6.1-terra": "gpt-6.1-terra",
				"gpt-6.2-sol":   "gpt-6.2-sol",
				"gpt-6.2-astra": "gpt-6.2-astra",
				"gpt-6.3-astra": "gpt-6.3-astra",
				"gpt-6-sol":     "gpt-6-sol",
			},
		},
	}
	attachTestProtocolCapability(account, protocols...)
	return account
}

func TestProtocolRouting_GPT61AndGPT62ToolsRequireResponsesRoute(t *testing.T) {
	t.Parallel()
	router := NewProtocolRouter()

	for _, model := range []string{"gpt-6.1-sol", "gpt-6.1-terra", "gpt-6.2-sol", "gpt-6.2-astra"} {
		t.Run(model, func(t *testing.T) {
			dualStack := tokenseaSupplierDualStackAccount(
				protocolrouter.ProtocolChatCompletions,
				protocolrouter.ProtocolResponses,
			)
			chatOnly := tokenseaSupplierDualStackAccount(protocolrouter.ProtocolChatCompletions)

			cases := []struct {
				name        string
				inbound     protocolrouter.Protocol
				path        protocolrouter.ResponsesPathKind
				body        string
				wantAdapter protocolrouter.RouteAdapterID
			}{
				{
					name:        "responses_tools",
					inbound:     protocolrouter.ProtocolResponses,
					path:        protocolrouter.ResponsesPathRoot,
					body:        fmt.Sprintf(`{"model":%q,"input":"hi","reasoning":{"effort":"high"},"tools":[{"type":"function","name":"lookup","parameters":{"type":"object"}}]}`, model),
					wantAdapter: protocolrouter.AdapterResponsesIdentity,
				},
				{
					name:        "messages_tools",
					inbound:     protocolrouter.ProtocolMessages,
					path:        protocolrouter.ResponsesPathNone,
					body:        fmt.Sprintf(`{"model":%q,"max_tokens":128,"output_config":{"effort":"high"},"messages":[{"role":"user","content":"hi"}],"tools":[{"name":"lookup","input_schema":{"type":"object"}}]}`, model),
					wantAdapter: protocolrouter.AdapterMessagesToResponses,
				},
				{
					name:        "chat_tools",
					inbound:     protocolrouter.ProtocolChatCompletions,
					path:        protocolrouter.ResponsesPathNone,
					body:        fmt.Sprintf(`{"model":%q,"reasoning_effort":"high","messages":[{"role":"user","content":"hi"}],"tools":[{"type":"function","function":{"name":"lookup","parameters":{"type":"object"}}}]}`, model),
					wantAdapter: protocolrouter.AdapterChatToResponses,
				},
				{
					name:        "chat_legacy_functions",
					inbound:     protocolrouter.ProtocolChatCompletions,
					path:        protocolrouter.ResponsesPathNone,
					body:        fmt.Sprintf(`{"model":%q,"reasoning_effort":"high","messages":[{"role":"user","content":"hi"}],"functions":[{"name":"lookup","parameters":{"type":"object"}}]}`, model),
					wantAdapter: protocolrouter.AdapterChatToResponses,
				},
			}

			for _, tc := range cases {
				req, err := protocolrouter.ParseCanonicalRequest(tc.inbound, tc.path, model, false, []byte(tc.body))
				require.NoError(t, err, tc.name)

				dualSnap, err := protocolAccountSnapshotForRequest(dualStack, req)
				require.NoError(t, err, tc.name)
				plan, err := router.Plan(req, dualSnap)
				require.NoError(t, err, tc.name)
				require.Equal(t, tc.wantAdapter, plan.AdapterID(), tc.name)
				require.Equal(t, protocolrouter.ProtocolResponses, plan.TargetProtocol(), tc.name)
				require.Equal(t, "https://agent.tokensea.ai/v1/responses", plan.Endpoint(), tc.name)

				chatOnlySnap, err := protocolAccountSnapshotForRequest(chatOnly, req)
				require.NoError(t, err, tc.name)
				_, err = router.Plan(req, chatOnlySnap)
				require.ErrorIs(t, err, protocolrouter.ErrNoLegalRoute, "Chat-only account must skip %s instead of 400ing upstream", tc.name)
			}

			// Tool-free Chat Completions must still use identity Chat on both dual-stack and Chat-only accounts.
			plainChatBody := []byte(fmt.Sprintf(`{"model":%q,"reasoning_effort":"high","messages":[{"role":"user","content":"hi"}]}`, model))
			plainChatReq, err := protocolrouter.ParseCanonicalRequest(
				protocolrouter.ProtocolChatCompletions,
				protocolrouter.ResponsesPathNone,
				model,
				false,
				plainChatBody,
			)
			require.NoError(t, err)
			for _, acc := range []*Account{dualStack, chatOnly} {
				snap, snapErr := protocolAccountSnapshotForRequest(acc, plainChatReq)
				require.NoError(t, snapErr)
				plan, planErr := router.Plan(plainChatReq, snap)
				require.NoError(t, planErr)
				require.Equal(t, protocolrouter.AdapterChatIdentity, plan.AdapterID())
				require.Equal(t, "https://agent.tokensea.ai/v1/chat/completions", plan.Endpoint())
			}
		})
	}

	// GPT-6.3 Astra and GPT-6 Sol remain legal on Chat-only accounts with tools.
	chatOnly := tokenseaSupplierDualStackAccount(protocolrouter.ProtocolChatCompletions)
	for _, model := range []string{"gpt-6.3-astra", "gpt-6-sol"} {
		body := []byte(fmt.Sprintf(`{"model":%q,"reasoning_effort":"high","messages":[{"role":"user","content":"hi"}],"tools":[{"type":"function","function":{"name":"lookup","parameters":{"type":"object"}}}]}`, model))
		req, err := protocolrouter.ParseCanonicalRequest(protocolrouter.ProtocolChatCompletions, protocolrouter.ResponsesPathNone, model, false, body)
		require.NoError(t, err, model)
		snap, err := protocolAccountSnapshotForRequest(chatOnly, req)
		require.NoError(t, err, model)
		plan, err := router.Plan(req, snap)
		require.NoError(t, err, model)
		require.Equal(t, protocolrouter.AdapterChatIdentity, plan.AdapterID(), model)
	}
}

func TestBoundResponsesPlansOnNewAPIBridgeAccountPreserveImmutableTarget(t *testing.T) {
	gin.SetMode(gin.TestMode)
	router := NewProtocolRouter()
	account := tokenseaSupplierDualStackAccount(
		protocolrouter.ProtocolChatCompletions,
		protocolrouter.ProtocolResponses,
	)

	sseToolCall := "event: response.created\n" +
		`data: {"type":"response.created","response":{"id":"resp_62a","model":"gpt-6.2-astra","status":"in_progress"}}` + "\n\n" +
		"event: response.output_item.added\n" +
		`data: {"type":"response.output_item.added","output_index":0,"item":{"id":"fc_1","type":"function_call","call_id":"call_1","name":"lookup","arguments":""}}` + "\n\n" +
		"event: response.function_call_arguments.delta\n" +
		`data: {"type":"response.function_call_arguments.delta","item_id":"fc_1","output_index":0,"delta":"{\"q\":\"ok\"}"}` + "\n\n" +
		"event: response.completed\n" +
		`data: {"type":"response.completed","response":{"id":"resp_62a","object":"response","model":"gpt-6.2-astra","status":"completed","output":[{"id":"fc_1","type":"function_call","call_id":"call_1","name":"lookup","arguments":"{\"q\":\"ok\"}","status":"completed"}],"usage":{"input_tokens":12,"output_tokens":5}}}` + "\n\n"

	t.Run("chat_to_responses_bound_plan", func(t *testing.T) {
		body := []byte(`{"model":"gpt-6.2-astra","stream":false,"reasoning_effort":"high","messages":[{"role":"user","content":"call lookup"}],"tools":[{"type":"function","function":{"name":"lookup","parameters":{"type":"object"}}}]}`)
		req, err := protocolrouter.ParseCanonicalRequest(protocolrouter.ProtocolChatCompletions, protocolrouter.ResponsesPathNone, "gpt-6.2-astra", false, body)
		require.NoError(t, err)
		snap, err := protocolAccountSnapshotForRequest(account, req)
		require.NoError(t, err)
		plan, err := router.Plan(req, snap)
		require.NoError(t, err)
		require.Equal(t, protocolrouter.AdapterChatToResponses, plan.AdapterID())

		upstream := &httpUpstreamRecorder{resp: &http.Response{
			StatusCode: http.StatusOK,
			Header:     http.Header{"Content-Type": []string{"text/event-stream"}},
			Body:       io.NopCloser(strings.NewReader(sseToolCall)),
		}}
		svc := &OpenAIGatewayService{cfg: &config.Config{}, httpUpstream: upstream}
		rec := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(rec)
		c.Request = httptest.NewRequest(http.MethodPost, "/v1/chat/completions", bytes.NewReader(body))

		ctx := withProtocolExecutionPlan(context.Background(), plan)
		res, err := svc.ForwardAsChatCompletions(ctx, c, account, body, "", "")
		require.NoError(t, err)
		require.NotNil(t, res)
		require.NotNil(t, upstream.lastReq, "bound ChatToResponses plan must not fall back to raw Chat Completions")
		require.Equal(t, "https://agent.tokensea.ai/v1/responses", upstream.lastReq.URL.String())
		require.Equal(t, "Bearer sk-tokensea-test", upstream.lastReq.Header.Get("Authorization"))
		require.Equal(t, "high", gjson.GetBytes(upstream.lastBody, "reasoning.effort").String())
		require.Len(t, gjson.GetBytes(upstream.lastBody, "tools").Array(), 1)
		require.Equal(t, "/v1/responses", GetActualOpenAIUpstreamEndpoint(c))
		require.Equal(t, http.StatusOK, rec.Code)
		require.Equal(t, "lookup", gjson.GetBytes(rec.Body.Bytes(), "choices.0.message.tool_calls.0.function.name").String())
	})

	t.Run("messages_to_responses_bound_plan", func(t *testing.T) {
		body := []byte(`{"model":"gpt-6.2-astra","stream":false,"max_tokens":128,"output_config":{"effort":"high"},"messages":[{"role":"user","content":"call lookup"}],"tools":[{"name":"lookup","input_schema":{"type":"object"}}]}`)
		req, err := protocolrouter.ParseCanonicalRequest(protocolrouter.ProtocolMessages, protocolrouter.ResponsesPathNone, "gpt-6.2-astra", false, body)
		require.NoError(t, err)
		snap, err := protocolAccountSnapshotForRequest(account, req)
		require.NoError(t, err)
		plan, err := router.Plan(req, snap)
		require.NoError(t, err)
		require.Equal(t, protocolrouter.AdapterMessagesToResponses, plan.AdapterID())

		upstream := &httpUpstreamRecorder{resp: &http.Response{
			StatusCode: http.StatusOK,
			Header:     http.Header{"Content-Type": []string{"text/event-stream"}},
			Body:       io.NopCloser(strings.NewReader(sseToolCall)),
		}}
		svc := &OpenAIGatewayService{cfg: &config.Config{}, httpUpstream: upstream}
		rec := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(rec)
		c.Request = httptest.NewRequest(http.MethodPost, "/v1/messages", bytes.NewReader(body))

		ctx := withProtocolExecutionPlan(context.Background(), plan)
		res, err := svc.ForwardAsAnthropic(ctx, c, account, body, "", "")
		require.NoError(t, err)
		require.NotNil(t, res)
		require.NotNil(t, upstream.lastReq)
		require.Equal(t, "https://agent.tokensea.ai/v1/responses", upstream.lastReq.URL.String())
		require.Equal(t, "Bearer sk-tokensea-test", upstream.lastReq.Header.Get("Authorization"))
		require.Equal(t, "high", gjson.GetBytes(upstream.lastBody, "reasoning.effort").String())
		require.Len(t, gjson.GetBytes(upstream.lastBody, "tools").Array(), 1)
		require.Equal(t, http.StatusOK, rec.Code)
		require.Equal(t, "tool_use", gjson.GetBytes(rec.Body.Bytes(), "content.0.type").String())
		require.Equal(t, "lookup", gjson.GetBytes(rec.Body.Bytes(), "content.0.name").String())
	})
}
