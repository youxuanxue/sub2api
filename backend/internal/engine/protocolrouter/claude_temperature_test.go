package protocolrouter

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"
	"github.com/tidwall/sjson"
)

func TestClaudeTemperatureAtExecution(t *testing.T) {
	for _, tc := range []struct {
		name, model, version, thinking, value string
		official, omit                        bool
	}{
		{"locked", "claude-opus-4-7", "2023-06-01", "", "0", true, true},
		{"adjustable", "claude-sonnet-4-6", "2023-06-01", "", "0", true, false},
		{"thinking", "claude-sonnet-4-6", "2023-06-01", "adaptive", "0.2", true, true},
		{"disabled", "claude-sonnet-4-6", "2023-06-01", "disabled", "1", true, false},
		{"version", "claude-sonnet-4-6", "2026-10-21", "", "1", true, true},
		{"unknown relay", "claude-sonnet-5-5", "2026-10-21", "", "0", false, false},
		{"string", "claude-sonnet-5-5", "2026-10-21", "", `"0"`, true, false},
		{"out of range", "claude-sonnet-5-5", "2026-10-21", "", "3", true, false},
	} {
		for _, in := range []Protocol{ProtocolChatCompletions, ProtocolResponses, ProtocolMessages} {
			t.Run(tc.name+"/"+string(in), func(t *testing.T) {
				body := []byte(`{"model":"alias","messages":[{"role":"user","content":"hi"}],"max_tokens":8192}`)
				if in == ProtocolResponses {
					body = []byte(`{"model":"alias","input":"hi"}`)
				}
				body, err := sjson.SetRawBytes(body, "temperature", []byte(tc.value))
				require.NoError(t, err)
				if tc.thinking != "" {
					field, setting := "thinking.type", tc.thinking
					if in == ProtocolResponses {
						field, setting = "reasoning.effort", "medium"
						if tc.thinking == "disabled" {
							setting = "none"
						}
					}
					body, err = sjson.SetBytes(body, field, setting)
					require.NoError(t, err)
				}
				req, err := ParseCanonicalRequest(in, ResponsesPathNone, "alias", false, body)
				require.NoError(t, err)
				acct := testAccount(t, ProtocolMessages)
				acct.resolvedModel = tc.model
				acct.anthropicVersion = tc.version
				if tc.official {
					acct.officialProfile = OfficialEndpointAnthropic
				}
				adapter := &recordingAdapter{}
				router := New(AdapterCatalog{AdapterMessagesIdentity: adapter, AdapterChatToMessages: adapter, AdapterResponsesToMessages: adapter})
				plan, err := router.Plan(req, acct)
				// These converters reject the original malformed or unsupported shape.
				if (in == ProtocolChatCompletions && tc.name == "string") || (in == ProtocolResponses && tc.thinking == "disabled") {
					require.ErrorIs(t, err, ErrNoLegalRoute)
					return
				}
				require.NoError(t, err)
				ctx := WithExecutionAccountState(context.Background(), ExecutionAccountState{AccountID: acct.accountID, CapabilityKey: acct.capabilityKey, CredentialPresent: true})
				_, err = router.Execute(ctx, plan, req)
				require.NoError(t, err)
				got := gjson.GetBytes(adapter.execution.Request().Body(), "temperature").Raw
				if tc.omit {
					require.Empty(t, got)
					require.Contains(t, plan.Adjustment(), ClaudeTemperatureOmitted)
				} else {
					require.Equal(t, tc.value, got)
				}
				require.Equal(t, body, req.Body())
			})
		}
	}
}

func TestClaudeTemperatureOfficialEndpointAuthority(t *testing.T) {
	for _, tc := range []struct {
		url    string
		locked bool
	}{
		{"https://API.ANTHROPIC.COM:443/v1/messages", true},
		{"https://api.anthropic.com:8443/v1/messages", false},
		{"https://api.anthropic.com.other.example/v1/messages", false},
		{"http://api.anthropic.com/v1/messages", false},
	} {
		t.Run(tc.url, func(t *testing.T) {
			require.Equal(t, tc.locked, officialTemperatureLocked(CanonicalRequest{}, ProtocolMessages, tc.url, "claude-sonnet-5-5", "2023-06-01"))
		})
	}
}
