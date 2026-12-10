package apicompat

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestAnthropicCacheControlTTLs(t *testing.T) {
	cases := []struct {
		name string
		body string
		want []string
	}{
		{"top-level", `{"cache_control":{"type":"ephemeral","ttl":"1h"},"messages":[]}`, []string{"1h"}},
		{"tool", `{"tools":[{"name":"t","cache_control":{"type":"ephemeral","ttl":"1h"}}],"messages":[]}`, []string{"1h"}},
		{"system block", `{"system":[{"type":"text","text":"s","cache_control":{"type":"ephemeral","ttl":"5m"}}],"messages":[]}`, []string{"5m"}},
		{"message block", `{"messages":[{"role":"user","content":[{"type":"text","text":"x","cache_control":{"type":"ephemeral","ttl":"1h"}}]}]}`, []string{"1h"}},
		{"nested tool_result block", `{"messages":[{"role":"user","content":[{"type":"tool_result","tool_use_id":"u","content":[{"type":"text","text":"x","cache_control":{"type":"ephemeral","ttl":"1h"}}]}]}]}`, []string{"1h"}},
		{"tool_addition definition", `{"messages":[{"role":"user","content":[{"type":"tool_addition","tool":{"type":"tool","definition":{"name":"t","cache_control":{"type":"ephemeral","ttl":"1h"}}}}]}]}`, []string{"1h"}},
		{"encounter order, values kept as sent", `{"cache_control":{"type":"ephemeral","ttl":"30m"},"system":[{"type":"text","text":"s","cache_control":{"type":"ephemeral","ttl":"1H"}}],"messages":[]}`, []string{"30m", "1H"}},
		// Boundary: no ttl asks for the provider default; non-ephemeral types are not breakpoints.
		{"breakpoint without ttl", `{"cache_control":{"type":"ephemeral"},"messages":[]}`, nil},
		{"non-ephemeral type ignored", `{"cache_control":{"type":"other","ttl":"1h"},"messages":[]}`, nil},
		{"string content and no cache_control", `{"system":"s","messages":[{"role":"user","content":"hi"}]}`, nil},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var req AnthropicRequest
			require.NoError(t, json.Unmarshal([]byte(tc.body), &req))
			require.Equal(t, tc.want, AnthropicCacheControlTTLs(&req))
		})
	}
	require.Nil(t, AnthropicCacheControlTTLs(nil))
}
