//go:build unit

package service

import (
	"context"
	"encoding/json"
	"errors"
	"testing"

	"github.com/stretchr/testify/require"
)

// Reproduces the compute@tk.com 2026-12-17 report: a Codex /v1/responses
// request carrying reasoning.effort=none with no function tools reaches the
// raw Responses->Chat fallback, where validateGPT61CompatRequest used to run
// on the original body and reject none with
// `gpt-6.3-astra does not support reasoning effort "none"`. Native Responses
// ingress already downgrades none->low, but that block is scoped to
// account.IsOpenAI(), so a NewAPI account (prod 139) reached this validator
// untouched. Calling the fallback directly mirrors that skipped block.
//
// Tool-free requests must be downgraded to low; requests with function tools
// must keep none so shapeResponsesToChatToolsReasoningEffort can pin it.
func TestGPT63AstraNoneNoToolsRawFallbackDowngrades(t *testing.T) {
	const model = "gpt-6.3-astra"

	for _, tc := range []struct {
		name       string
		body       string
		wantEffort string
	}{
		{
			name:       "no tools none downgraded to low",
			body:       `{"model":"public","reasoning":{"effort":"none"},"input":"hi"}`,
			wantEffort: "low",
		},
		{
			name:       "no tools minimal downgraded to low",
			body:       `{"model":"public","reasoning":{"effort":"minimal"},"input":"hi"}`,
			wantEffort: "low",
		},
		{
			name:       "with tools none stays pinned none",
			body:       `{"model":"public","reasoning":{"effort":"none"},"input":"hi","tools":[{"type":"function","function":{"name":"ping","parameters":{"type":"object"}}}]}`,
			wantEffort: "none",
		},
		{
			name:       "explicit high preserved",
			body:       `{"model":"public","reasoning":{"effort":"high"},"input":"hi"}`,
			wantEffort: "high",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			capture := &httpUpstreamRecorder{err: errors.New("capture outbound request")}
			svc := &OpenAIGatewayService{cfg: rawChatCompletionsTestConfig(), httpUpstream: capture}
			account := rawChatCompletionsTestAccount()
			account.Credentials["model_mapping"] = map[string]any{"public": model}
			body := []byte(tc.body)
			c := adaptiveProtocolTestContext("/v1/responses", body)

			_, err := svc.forwardResponsesViaRawChatCompletions(context.Background(), c, account, body)
			// capture transport stops before the real upstream; the sentinel error
			// is expected. A gateway validation 400 would leave lastBody empty.
			require.Error(t, err)
			require.NotContains(t, err.Error(), "does not support reasoning effort")
			require.NotNil(t, capture.lastReq, "request must reach outbound, not be rejected at validation")

			var outbound map[string]any
			require.NoError(t, json.Unmarshal(capture.lastBody, &outbound))
			require.Equal(t, model, outbound["model"])
			chatOutboundEffort := ""
			if re, ok := outbound["reasoning_effort"].(string); ok {
				chatOutboundEffort = re
			}
			require.Equal(t, tc.wantEffort, chatOutboundEffort, "outbound reasoning_effort")
		})
	}
}
