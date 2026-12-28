package service

import (
	"bytes"
	"encoding/json"
	"fmt"
	"sort"
	"strings"

	"github.com/tidwall/gjson"
	"github.com/tidwall/sjson"
)

var tkToolCallHealerModelPrefixes = []string{
	"deepseek",
	"qwen",
	"glm",
	"kimi",
	"moonshot",
	"minimax",
	"doubao",
	"ark",
}

// IsTKToolCallHealerTargetModel reports whether model belongs to the domestic
// or open-source model families eligible for deterministic Tool-Call JSON AST
// syntax healing. Never alters proprietary frontier models unless explicitly matched.
func IsTKToolCallHealerTargetModel(model string) bool {
	m := strings.ToLower(strings.TrimSpace(model))
	if m == "" {
		return false
	}
	if idx := strings.LastIndex(m, "/"); idx >= 0 && idx+1 < len(m) {
		m = m[idx+1:]
	}
	for _, prefix := range tkToolCallHealerModelPrefixes {
		if strings.HasPrefix(m, prefix) {
			return true
		}
	}
	return false
}

// HealTKToolCallArgumentsJSON deterministically repairs common malformed JSON
// tool-call arguments emitted by domestic/open-source models (Markdown code
// fences, illegal raw control characters inside string literals, invalid stray
// backslashes, trailing commas, and truncated closing quotes/brackets/braces).
//
// Zero-Mutation Guarantee: when rawArgs is already valid JSON (or model is not
// a healer target), returns (rawArgs, false) with zero bytes modified.
// Fail-Open Guarantee: if deterministic healing cannot produce valid JSON,
// returns (rawArgs, false) untouched.
func HealTKToolCallArgumentsJSON(model, rawArgs string) (string, bool) {
	if !IsTKToolCallHealerTargetModel(model) {
		return rawArgs, false
	}
	return healMalformedToolCallJSON(rawArgs)
}

// HealTKToolCallArgumentsForAnthropicRaw returns a json.RawMessage guaranteed
// to serialize cleanly inside Anthropic tool_use.input blocks.
// Valid JSON is returned untouched; malformed domestic/open-source arguments are
// deterministically healed first; only completely unrecoverable payloads fall
// back to a safe JSON wrapper so c.JSON never fails with HTTP 500.
func HealTKToolCallArgumentsForAnthropicRaw(model, rawArgs string) (json.RawMessage, bool) {
	trimmed := strings.TrimSpace(rawArgs)
	if trimmed == "" {
		return json.RawMessage("{}"), false
	}
	if json.Valid([]byte(trimmed)) && (strings.HasPrefix(trimmed, "{") || strings.HasPrefix(trimmed, "[")) {
		return json.RawMessage(trimmed), false
	}
	if IsTKToolCallHealerTargetModel(model) {
		if healed, changed := healMalformedToolCallJSON(trimmed); changed && json.Valid([]byte(healed)) {
			return json.RawMessage(healed), true
		}
	}
	if json.Valid([]byte(trimmed)) {
		return json.RawMessage(trimmed), false
	}
	// Fail-open safe serialization fallback so Anthropic response marshaling never 500s.
	wrapped, err := json.Marshal(map[string]string{"_raw_unparsed": trimmed})
	if err != nil {
		return json.RawMessage("{}"), true
	}
	return json.RawMessage(wrapped), true
}

func healMalformedToolCallJSON(rawArgs string) (string, bool) {
	trimmed := strings.TrimSpace(rawArgs)
	if trimmed == "" {
		return rawArgs, false
	}
	// Fast path: already valid JSON object/array -> 0-byte mutation!
	if json.Valid([]byte(trimmed)) && (strings.HasPrefix(trimmed, "{") || strings.HasPrefix(trimmed, "[")) {
		return rawArgs, false
	}

	candidate := stripMarkdownCodeFence(trimmed)
	if candidate != trimmed && json.Valid([]byte(candidate)) && (strings.HasPrefix(candidate, "{") || strings.HasPrefix(candidate, "[")) {
		return candidate, true
	}

	// If leading/trailing non-JSON prose wraps an object, isolate from first '{'.
	if !strings.HasPrefix(candidate, "{") && !strings.HasPrefix(candidate, "[") {
		if idx := strings.IndexByte(candidate, '{'); idx >= 0 {
			candidate = candidate[idx:]
		}
	}

	repaired := lexicalRepairJSON(candidate)
	if repaired != "" && json.Valid([]byte(repaired)) {
		return repaired, repaired != rawArgs
	}
	return rawArgs, false
}

func stripMarkdownCodeFence(s string) string {
	out := strings.TrimSpace(s)
	if !strings.HasPrefix(out, "```") {
		return out
	}
	if nl := strings.IndexByte(out, '\n'); nl >= 0 {
		out = out[nl+1:]
	} else {
		out = strings.TrimPrefix(out, "```json")
		out = strings.TrimPrefix(out, "```JSON")
		out = strings.TrimPrefix(out, "```")
	}
	out = strings.TrimSpace(out)
	if strings.HasSuffix(out, "```") {
		out = strings.TrimSpace(strings.TrimSuffix(out, "```"))
	}
	return out
}

func isValidJSONEscapeByte(b byte) bool {
	switch b {
	case '"', '\\', '/', 'b', 'f', 'n', 'r', 't', 'u':
		return true
	default:
		return false
	}
}

func lexicalRepairJSON(src string) string {
	if len(src) == 0 {
		return ""
	}
	var out strings.Builder
	out.Grow(len(src) + 16)

	var stack []byte
	inString := false
	escaped := false

	for i := 0; i < len(src); i++ {
		ch := src[i]
		if inString {
			if escaped {
				if isValidJSONEscapeByte(ch) {
					_ = out.WriteByte(ch)
				} else {
					// Invalid escape sequence like \s or \d inside regex/path -> double-escape backslash
					_ = out.WriteByte('\\')
					_ = out.WriteByte(ch)
				}
				escaped = false
				continue
			}
			switch ch {
			case '\\':
				_ = out.WriteByte('\\')
				escaped = true
			case '"':
				_ = out.WriteByte('"')
				inString = false
			case '\n':
				_, _ = out.WriteString(`\n`)
			case '\r':
				_, _ = out.WriteString(`\r`)
			case '\t':
				_, _ = out.WriteString(`\t`)
			default:
				if ch < 0x20 {
					_, _ = fmt.Fprintf(&out, `\u%04x`, ch)
				} else {
					_ = out.WriteByte(ch)
				}
			}
			continue
		}

		// Outside string literal
		switch ch {
		case '"':
			inString = true
			_ = out.WriteByte('"')
		case '{':
			stack = append(stack, '}')
			_ = out.WriteByte('{')
		case '[':
			stack = append(stack, ']')
			_ = out.WriteByte('[')
		case '}', ']':
			// Strip trailing comma immediately before closing delimiter.
			trimTrailingComma(&out)
			if len(stack) > 0 && stack[len(stack)-1] == ch {
				stack = stack[:len(stack)-1]
				_ = out.WriteByte(ch)
			}
		default:
			_ = out.WriteByte(ch)
		}
	}

	if inString {
		if escaped {
			// Drop dangling trailing single backslash before closing string quote.
			cur := out.String()
			out.Reset()
			_, _ = out.WriteString(strings.TrimSuffix(cur, `\`))
		}
		_ = out.WriteByte('"')
	}

	// Clean up truncated tail outside strings (trailing comma or dangling colon).
	cur := strings.TrimRight(out.String(), " \t\r\n")
	if strings.HasSuffix(cur, ",") {
		cur = strings.TrimRight(strings.TrimSuffix(cur, ","), " \t\r\n")
	} else if strings.HasSuffix(cur, ":") {
		cur += "null"
	}

	var final strings.Builder
	final.Grow(len(cur) + len(stack))
	_, _ = final.WriteString(cur)
	for i := len(stack) - 1; i >= 0; i-- {
		_ = final.WriteByte(stack[i])
	}
	res := final.String()
	if json.Valid([]byte(res)) {
		return res
	}
	// Secondary recovery: if truncation occurred right after a lone object key (e.g. `{"a":1,"b"`), append `:null` and close.
	if len(stack) > 0 && stack[len(stack)-1] == '}' && strings.HasSuffix(cur, `"`) {
		var alt strings.Builder
		_, _ = alt.WriteString(cur)
		_, _ = alt.WriteString(":null")
		for i := len(stack) - 1; i >= 0; i-- {
			_ = alt.WriteByte(stack[i])
		}
		if json.Valid([]byte(alt.String())) {
			return alt.String()
		}
	}
	return res
}

func trimTrailingComma(b *strings.Builder) {
	s := b.String()
	trimmed := strings.TrimRight(s, " \t\r\n")
	if strings.HasSuffix(trimmed, ",") {
		b.Reset()
		_, _ = b.WriteString(strings.TrimSuffix(trimmed, ","))
	}
}

// HealOpenAIBufferedChatToolCallsJSON heals malformed function.arguments in a
// non-streaming OpenAI Chat Completions JSON response for eligible models.
// Returns (body, false) with zero mutations when not applicable or already valid.
func HealOpenAIBufferedChatToolCallsJSON(model string, body []byte) ([]byte, bool) {
	if !IsTKToolCallHealerTargetModel(model) || len(body) == 0 || !bytes.Contains(body, []byte("tool_calls")) {
		return body, false
	}
	if !gjson.ValidBytes(body) {
		return body, false
	}
	choices := gjson.GetBytes(body, "choices")
	if !choices.Exists() || !choices.IsArray() {
		return body, false
	}
	rewritten := body
	anyChanged := false
	choices.ForEach(func(cIdx, choice gjson.Result) bool {
		tcs := choice.Get("message.tool_calls")
		if !tcs.Exists() || !tcs.IsArray() {
			return true
		}
		tcs.ForEach(func(tIdx, tc gjson.Result) bool {
			argsRes := tc.Get("function.arguments")
			if !argsRes.Exists() || argsRes.Type != gjson.String {
				return true
			}
			healed, changed := HealTKToolCallArgumentsJSON(model, argsRes.Str)
			if !changed {
				return true
			}
			path := fmt.Sprintf("choices.%d.message.tool_calls.%d.function.arguments", cIdx.Int(), tIdx.Int())
			if next, err := sjson.SetBytes(rewritten, path, healed); err == nil {
				rewritten = next
				anyChanged = true
			}
			return true
		})
		return true
	})
	return rewritten, anyChanged
}

// ---------------------------------------------------------------------------
// Streaming SSE Tool-Call Healer (zero buffering on valid JSON streams)
// ---------------------------------------------------------------------------

type tkStreamToolLexState struct {
	started       bool
	fenceStripped bool
	inString      bool
	escaped       bool
	stack         []byte
	lastNonWS     byte
	healedCount   int
}

// TKStreamingChatToolCallHealer tracks per-tool-call JSON lexical state across
// streaming deltas so domestic/open-source models get live control-char escaping,
// leading Markdown fence stripping, and closing-bracket recovery on stream finish.
type TKStreamingChatToolCallHealer struct {
	enabled bool
	states  map[int]*tkStreamToolLexState
}

// NewTKStreamingChatToolCallHealer constructs a streaming healer enabled only
// for domestic/open-source target models.
func NewTKStreamingChatToolCallHealer(model string) *TKStreamingChatToolCallHealer {
	return &TKStreamingChatToolCallHealer{
		enabled: IsTKToolCallHealerTargetModel(model),
		states:  make(map[int]*tkStreamToolLexState),
	}
}

// Enabled reports whether this stream healer is active for the model.
func (h *TKStreamingChatToolCallHealer) Enabled() bool {
	return h != nil && h.enabled
}

func (h *TKStreamingChatToolCallHealer) stateFor(idx int) *tkStreamToolLexState {
	st, ok := h.states[idx]
	if !ok {
		st = &tkStreamToolLexState{}
		h.states[idx] = st
	}
	return st
}

// HealDeltaFragment processes one streaming arguments delta for tool index idx.
// Clean deltas pass through unchanged (changed == false).
func (h *TKStreamingChatToolCallHealer) HealDeltaFragment(idx int, fragment string) (string, bool) {
	if !h.Enabled() || fragment == "" {
		return fragment, false
	}
	st := h.stateFor(idx)
	input := fragment
	changed := false

	// Strip leading markdown fence on the very first non-whitespace chunk.
	if !st.started {
		trimLeft := strings.TrimLeft(input, " \t\r\n")
		if strings.HasPrefix(trimLeft, "```") {
			if nl := strings.IndexByte(trimLeft, '\n'); nl >= 0 {
				input = trimLeft[nl+1:]
			} else {
				input = strings.TrimPrefix(strings.TrimPrefix(strings.TrimPrefix(trimLeft, "```json"), "```JSON"), "```")
			}
			st.fenceStripped = true
			changed = true
		}
		if strings.TrimSpace(input) != "" {
			st.started = true
		}
	}

	var out strings.Builder
	out.Grow(len(input))
	for i := 0; i < len(input); i++ {
		ch := input[i]
		if st.inString {
			if st.escaped {
				if isValidJSONEscapeByte(ch) {
					_ = out.WriteByte(ch)
				} else {
					_ = out.WriteByte('\\')
					_ = out.WriteByte(ch)
					changed = true
				}
				st.escaped = false
				continue
			}
			switch ch {
			case '\\':
				_ = out.WriteByte('\\')
				st.escaped = true
			case '"':
				_ = out.WriteByte('"')
				st.inString = false
				st.lastNonWS = '"'
			case '\n':
				_, _ = out.WriteString(`\n`)
				changed = true
			case '\r':
				_, _ = out.WriteString(`\r`)
				changed = true
			case '\t':
				_, _ = out.WriteString(`\t`)
				changed = true
			default:
				if ch < 0x20 {
					_, _ = fmt.Fprintf(&out, `\u%04x`, ch)
					changed = true
				} else {
					_ = out.WriteByte(ch)
				}
			}
			continue
		}

		// Outside string literal: strip closing Markdown fence only outside strings.
		if st.fenceStripped && i+2 < len(input) && input[i] == '`' && input[i+1] == '`' && input[i+2] == '`' {
			i += 2
			changed = true
			continue
		}

		// Outside string literal
		switch ch {
		case '"':
			st.inString = true
			st.lastNonWS = '"'
			_ = out.WriteByte('"')
		case '{':
			st.stack = append(st.stack, '}')
			st.lastNonWS = '{'
			_ = out.WriteByte('{')
		case '[':
			st.stack = append(st.stack, ']')
			st.lastNonWS = '['
			_ = out.WriteByte('[')
		case '}', ']':
			if len(st.stack) > 0 && st.stack[len(st.stack)-1] == ch {
				st.stack = st.stack[:len(st.stack)-1]
			}
			st.lastNonWS = ch
			_ = out.WriteByte(ch)
		default:
			if ch != ' ' && ch != '\t' && ch != '\r' && ch != '\n' {
				st.lastNonWS = ch
			}
			_ = out.WriteByte(ch)
		}
	}

	if changed {
		st.healedCount++
		return out.String(), true
	}
	return fragment, false
}

// ClosingSuffixFor returns any missing closing quote/null/brackets/braces needed
// to cleanly terminate a truncated tool-call stream for idx, then resets state.
func (h *TKStreamingChatToolCallHealer) ClosingSuffixFor(idx int) string {
	if !h.Enabled() {
		return ""
	}
	st, ok := h.states[idx]
	if !ok || !st.started {
		return ""
	}
	defer delete(h.states, idx)

	if !st.inString && len(st.stack) == 0 {
		return ""
	}
	var suffix strings.Builder
	if st.inString {
		if st.escaped {
			// Escape the dangling backslash cleanly so the quote terminates the string.
			_ = suffix.WriteByte('\\')
		}
		_ = suffix.WriteByte('"')
		st.lastNonWS = '"'
	}
	if st.lastNonWS == ':' {
		_, _ = suffix.WriteString("null")
	}
	for i := len(st.stack) - 1; i >= 0; i-- {
		_ = suffix.WriteByte(st.stack[i])
	}
	return suffix.String()
}

// HealChatSSELine processes one OpenAI Chat Completions SSE `data: ...` line.
// Returns the original line untouched on non-target models, valid deltas, or
// any parse failure (Fail-Open).
func (h *TKStreamingChatToolCallHealer) HealChatSSELine(line string) string {
	if !h.Enabled() {
		return line
	}
	payload, ok := extractOpenAISSEDataLine(line)
	if !ok {
		return line
	}
	trimmed := strings.TrimSpace(payload)
	if trimmed == "" || trimmed == "[DONE]" {
		return line
	}
	if !strings.Contains(trimmed, "tool_calls") && !strings.Contains(trimmed, "finish_reason") {
		return line
	}
	if !gjson.Valid(trimmed) {
		return line
	}

	rewritten := []byte(payload)
	anyChanged := false

	choices := gjson.GetBytes(rewritten, "choices")
	if !choices.Exists() || !choices.IsArray() {
		return line
	}
	choices.ForEach(func(cIdx, choice gjson.Result) bool {
		tcs := choice.Get("delta.tool_calls")
		if tcs.Exists() && tcs.IsArray() {
			tcs.ForEach(func(tIdx, tc gjson.Result) bool {
				idxVal := int(tIdx.Int())
				if idxRes := tc.Get("index"); idxRes.Exists() {
					idxVal = int(idxRes.Int())
				}
				argsRes := tc.Get("function.arguments")
				if argsRes.Exists() && argsRes.Type == gjson.String && argsRes.Str != "" {
					if healed, changed := h.HealDeltaFragment(idxVal, argsRes.Str); changed {
						path := fmt.Sprintf("choices.%d.delta.tool_calls.%d.function.arguments", cIdx.Int(), tIdx.Int())
						if next, err := sjson.SetBytes(rewritten, path, healed); err == nil {
							rewritten = next
							anyChanged = true
						}
					}
				}
				return true
			})
		}
		// When the tool-call stream finishes with truncated brackets, deterministically
		// flush closing suffixes in sorted tool-index order, matching exact tool index.
		fr := choice.Get("finish_reason")
		if fr.Exists() && (fr.Str == "tool_calls" || fr.Str == "length") && len(h.states) > 0 {
			sortedIndices := make([]int, 0, len(h.states))
			for idx := range h.states {
				sortedIndices = append(sortedIndices, idx)
			}
			sort.Ints(sortedIndices)
			for _, idx := range sortedIndices {
				suffix := h.ClosingSuffixFor(idx)
				if suffix == "" {
					continue
				}
				tcsNow := gjson.GetBytes(rewritten, fmt.Sprintf("choices.%d.delta.tool_calls", cIdx.Int()))
				matchedPos := -1
				if tcsNow.Exists() && tcsNow.IsArray() {
					arr := tcsNow.Array()
					for pos, elem := range arr {
						elemIdx := pos
						if ir := elem.Get("index"); ir.Exists() {
							elemIdx = int(ir.Int())
						}
						if elemIdx == idx {
							matchedPos = pos
							break
						}
					}
				}
				if matchedPos >= 0 {
					path := fmt.Sprintf("choices.%d.delta.tool_calls.%d.function.arguments", cIdx.Int(), matchedPos)
					curArgs := gjson.GetBytes(rewritten, path).Str
					if next, err := sjson.SetBytes(rewritten, path, curArgs+suffix); err == nil {
						rewritten = next
						anyChanged = true
					}
				} else {
					patchItem := map[string]any{
						"index":    idx,
						"function": map[string]string{"arguments": suffix},
					}
					path := fmt.Sprintf("choices.%d.delta.tool_calls.-1", cIdx.Int())
					if !tcsNow.Exists() || !tcsNow.IsArray() {
						path = fmt.Sprintf("choices.%d.delta.tool_calls", cIdx.Int())
						if next, err := sjson.SetBytes(rewritten, path, []map[string]any{patchItem}); err == nil {
							rewritten = next
							anyChanged = true
						}
					} else if next, err := sjson.SetBytes(rewritten, path, patchItem); err == nil {
						rewritten = next
						anyChanged = true
					}
				}
			}
		}
		return true
	})

	if !anyChanged {
		return line
	}
	prefixLen := len(line) - len(payload)
	if prefixLen < 0 {
		return line
	}
	return line[:prefixLen] + string(rewritten)
}
