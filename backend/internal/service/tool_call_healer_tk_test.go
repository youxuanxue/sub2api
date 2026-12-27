package service

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/pkg/apicompat"
	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"
)

func TestHealTKToolCallArgumentsJSON_ZeroMutationOnValidAndNonTarget(t *testing.T) {
	validArgs := `{"path":"backend/internal/service/router.go","content":"line1\nline2\t\"quoted\"","nested":[1,2,{"ok":true}]}`
	got, changed := HealTKToolCallArgumentsJSON("deepseek-v4.1-flash-1214", validArgs)
	require.False(t, changed, "valid JSON must never be mutated")
	require.Equal(t, validArgs, got)

	// Non-target frontier model must never be altered
	broken := `{"cmd":"go test"`
	got2, changed2 := HealTKToolCallArgumentsJSON("claude-opus-5-6", broken)
	require.False(t, changed2)
	require.Equal(t, broken, got2)
}

func TestHealTKToolCallArgumentsJSON_DeterministicRepairs(t *testing.T) {
	cases := []struct {
		name      string
		model     string
		raw       string
		wantKey   string
		wantValue string
	}{
		{
			name:      "markdown_json_fence",
			model:     "deepseek-v4.1-flash-1214",
			raw:       "```json\n{\"file\":\"a.go\",\"mode\":\"edit\"}\n```",
			wantKey:   "file",
			wantValue: "a.go",
		},
		{
			name:      "truncated_closing_brace_and_quote",
			model:     "qwen4-max",
			raw:       `{"cmd":"pytest -q tests/test_router.py`,
			wantKey:   "cmd",
			wantValue: "pytest -q tests/test_router.py",
		},
		{
			name:      "truncated_nested_array_object",
			model:     "glm-5.4",
			raw:       `{"edits":[{"old":"foo","new":"bar"`,
			wantKey:   "edits.0.new",
			wantValue: "bar",
		},
		{
			name:      "raw_unescaped_newlines_and_tabs_in_string",
			model:     "kimi-k3.1-pro",
			raw:       "{\"code\":\"func main() {\n\tfmt.Println(1)\n}\"}",
			wantKey:   "code",
			wantValue: "func main() {\n\tfmt.Println(1)\n}",
		},
		{
			name:      "trailing_comma_before_brace",
			model:     "deepseek-chat",
			raw:       `{"path":"README.md","lines":[1,2,],}`,
			wantKey:   "path",
			wantValue: "README.md",
		},
		{
			name:      "invalid_backslash_escape_in_regex",
			model:     "minimax-m4",
			raw:       `{"pattern":"\d+\.\s+foo"}`,
			wantKey:   "pattern",
			wantValue: `\d+\.\s+foo`,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			healed, changed := HealTKToolCallArgumentsJSON(tc.model, tc.raw)
			require.True(t, changed, "expected malformed JSON to be healed")
			require.True(t, json.Valid([]byte(healed)), "healed output must be valid JSON: %s", healed)
			require.Equal(t, tc.wantValue, gjson.Get(healed, tc.wantKey).String())
		})
	}
}

func TestHealTKToolCallArgumentsJSON_FailOpenOnGarbage(t *testing.T) {
	garbage := `not json at all ::: %%%`
	got, changed := HealTKToolCallArgumentsJSON("deepseek-v4.1-flash-1214", garbage)
	require.False(t, changed)
	require.Equal(t, garbage, got)

	// Anthropic RawMessage helper must never produce unmarshalable output
	rawMsg, wrapped := HealTKToolCallArgumentsForAnthropicRaw("deepseek-v4.1-flash-1214", garbage)
	require.True(t, wrapped)
	require.True(t, json.Valid(rawMsg))
	require.Equal(t, garbage, gjson.GetBytes(rawMsg, "_raw_unparsed").String())
}

func TestHealOpenAIBufferedChatToolCallsJSON(t *testing.T) {
	body := []byte(`{"id":"chatcmpl-1","choices":[{"index":0,"message":{"role":"assistant","tool_calls":[{"id":"call_1","type":"function","function":{"name":"bash","arguments":"{\"cmd\":\"go test ./..."}}]}}]}`)
	healed, changed := HealOpenAIBufferedChatToolCallsJSON("deepseek-v4.1-flash-1214", body)
	require.True(t, changed)
	args := gjson.GetBytes(healed, "choices.0.message.tool_calls.0.function.arguments").String()
	require.True(t, json.Valid([]byte(args)), "args=%s", args)
	require.Equal(t, "go test ./...", gjson.Get(args, "cmd").String())
}

func TestTKStreamingChatToolCallHealer_OpenAISSEAndAnthropicBridge(t *testing.T) {
	t.Run("openai_sse_stream_heals_fence_newline_and_truncated_tail", func(t *testing.T) {
		h := NewTKStreamingChatToolCallHealer("qwen4-max")
		require.True(t, h.Enabled())

		// Chunk 1 has markdown fence prefix; Chunk 2 has literal newline; Chunk 3 finishes without closing quote/brace
		l1 := `data: {"choices":[{"index":0,"delta":{"tool_calls":[{"index":0,"id":"call_1","type":"function","function":{"name":"edit","arguments":"` + "```json\\n" + `{\"text\":\"line1"}}]}}]} `
		l2 := `data: {"choices":[{"index":0,"delta":{"tool_calls":[{"index":0,"function":{"arguments":"\nline2"}}]}}]} `
		l3 := `data: {"choices":[{"index":0,"delta":{},"finish_reason":"tool_calls"}]}`

		o1 := h.HealChatSSELine(strings.TrimSpace(l1))
		o2 := h.HealChatSSELine(strings.TrimSpace(l2))
		o3 := h.HealChatSSELine(strings.TrimSpace(l3))

		var combined strings.Builder
		for _, line := range []string{o1, o2, o3} {
			p, ok := extractOpenAISSEDataLine(line)
			require.True(t, ok)
			_, _ = combined.WriteString(gjson.Get(p, "choices.0.delta.tool_calls.0.function.arguments").String())
		}
		finalArgs := combined.String()
		require.True(t, json.Valid([]byte(finalArgs)), "streamed healed args must be valid JSON: %s", finalArgs)
		require.Equal(t, "line1\nline2", gjson.Get(finalArgs, "text").String())
	})

	t.Run("anthropic_bridge_stream_closes_truncated_tool_use", func(t *testing.T) {
		st := &tkBridgeChatToAnthState{
			model:       "deepseek-v4.1-flash-1214",
			toolCallIdx: make(map[int]int),
		}
		var chunk1 apicompat.ChatCompletionsChunk
		err := json.Unmarshal([]byte(`{"id":"c1","choices":[{"index":0,"delta":{"tool_calls":[{"index":0,"id":"call_9","type":"function","function":{"name":"read_file","arguments":"{\"path\":\"main.go"}}]},"finish_reason":"tool_calls"}]}`), &chunk1)
		require.NoError(t, err)
		ev1 := tkBridgeChatChunkToAnthropicEvents(&chunk1, st)
		ev2 := tkBridgeFinalizeChatToAnthStream(st, OpenAIUsage{InputTokens: 10, OutputTokens: 5})
		var buf strings.Builder
		for _, ev := range append(ev1, ev2...) {
			if ev.Type == "content_block_delta" && ev.Delta != nil && ev.Delta.Type == "input_json_delta" {
				_, _ = buf.WriteString(ev.Delta.PartialJSON)
			}
		}
		require.True(t, json.Valid([]byte(buf.String())), "bridge healed JSON=%s", buf.String())
		require.Equal(t, "main.go", gjson.Get(buf.String(), "path").String())
	})

	t.Run("parallel_truncated_tool_calls_flush_distinct_indices", func(t *testing.T) {
		h := NewTKStreamingChatToolCallHealer("deepseek-v4.1-flash-1214")
		l1 := `data: {"choices":[{"index":0,"delta":{"tool_calls":[{"index":0,"id":"c0","type":"function","function":{"name":"read","arguments":"{\"file\":\"a.go"}}]}}]} `
		l2 := `data: {"choices":[{"index":0,"delta":{"tool_calls":[{"index":1,"id":"c1","type":"function","function":{"name":"read","arguments":"{\"file\":\"b.go"}}]}}]} `
		l3 := `data: {"choices":[{"index":0,"delta":{},"finish_reason":"tool_calls"}]}`

		o1 := h.HealChatSSELine(strings.TrimSpace(l1))
		o2 := h.HealChatSSELine(strings.TrimSpace(l2))
		o3 := h.HealChatSSELine(strings.TrimSpace(l3))

		byIdx := map[int]*strings.Builder{0: {}, 1: {}}
		for _, line := range []string{o1, o2, o3} {
			p, ok := extractOpenAISSEDataLine(line)
			require.True(t, ok)
			for _, tc := range gjson.Get(p, "choices.0.delta.tool_calls").Array() {
				idx := int(tc.Get("index").Int())
				_, _ = byIdx[idx].WriteString(tc.Get("function.arguments").String())
			}
		}
		require.True(t, json.Valid([]byte(byIdx[0].String())), "idx0=%s", byIdx[0].String())
		require.True(t, json.Valid([]byte(byIdx[1].String())), "idx1=%s", byIdx[1].String())
		require.Equal(t, "a.go", gjson.Get(byIdx[0].String(), "file").String())
		require.Equal(t, "b.go", gjson.Get(byIdx[1].String(), "file").String())
	})

	t.Run("preserves_markdown_fences_inside_json_string_after_outer_fence_strip", func(t *testing.T) {
		h := NewTKStreamingChatToolCallHealer("qwen4-max")
		chunk := "```json\n{\"doc\":\"Example:\\n```go\\nfunc main(){}\\n```\"}\n```"
		healed, changed := h.HealDeltaFragment(0, chunk)
		require.True(t, changed)
		require.True(t, json.Valid([]byte(healed)), "healed=%s", healed)
		require.Contains(t, gjson.Get(healed, "doc").String(), "```go\nfunc main(){}\n```")
	})
}
