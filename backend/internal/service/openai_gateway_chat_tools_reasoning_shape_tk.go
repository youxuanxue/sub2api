package service

import (
	"strings"

	"github.com/Wei-Shaw/sub2api/internal/pkg/openai"
	"github.com/tidwall/gjson"
	"github.com/tidwall/sjson"
)

// pinChatToolsReasoningEffortNone pins every reasoning-effort field on a Chat
// Completions body to "none". Callers decide which models/routes need it.
func pinChatToolsReasoningEffortNone(body []byte) ([]byte, error) {
	out := body
	var err error
	// Chat Completions uses the top-level reasoning_effort field. Set it
	// unconditionally (even when absent) to match the established behavior of
	// shapeOpenAIChatToolsReasoningEffort: a tools request on these models is
	// only valid upstream with effort none.
	if !strings.EqualFold(strings.TrimSpace(gjson.GetBytes(out, "reasoning_effort").String()), "none") {
		out, err = sjson.SetBytes(out, "reasoning_effort", "none")
		if err != nil {
			return body, err
		}
	}
	// Responses-derived bodies (and some providers) carry nested effort fields.
	// Only rewrite fields already present so we never add effort semantics to a
	// request that did not ask for reasoning.
	for _, path := range []string{"reasoning.effort", "output_config.effort"} {
		if !gjson.GetBytes(out, path).Exists() {
			continue
		}
		if strings.EqualFold(strings.TrimSpace(gjson.GetBytes(out, path).String()), "none") {
			continue
		}
		out, err = sjson.SetBytes(out, path, "none")
		if err != nil {
			return body, err
		}
	}
	return out, nil
}

// shapeOpenAIChatToolsReasoningEffort pins reasoning_effort to none on Chat
// Completions outbound bodies when the upstream model only accepts function
// tools with effort none. Keeps the declared chat_completions route usable
// without converting to Responses.
func shapeOpenAIChatToolsReasoningEffort(body []byte, model string) ([]byte, error) {
	if !openai.ChatCompletionsToolsRequireReasoningNone(model) {
		return body, nil
	}
	if !chatBodyHasFunctionTools(body) {
		return body, nil
	}
	return pinChatToolsReasoningEffortNone(body)
}

// shapeResponsesToChatToolsReasoningEffort is the fallback twin of
// shapeOpenAIChatToolsReasoningEffort for bodies converted from a /v1/responses
// request. OpenAI rejects function tools with a non-none reasoning_effort on
// /v1/chat/completions for the Sol/Luna families (prod 2026-12-16, e.g.
// gpt-6.1-sol via the NewAPI bridge on account 139). Pin effort to none only
// when tools are actually present; tool-free requests keep their effort so
// reasoning-only calls are not downgraded.
func shapeResponsesToChatToolsReasoningEffort(body []byte, model string) ([]byte, error) {
	if !openai.ResponsesChatFallbackToolsRequireReasoningNone(model) {
		return body, nil
	}
	if !chatBodyHasFunctionTools(body) {
		return body, nil
	}
	return pinChatToolsReasoningEffortNone(body)
}

func chatBodyHasFunctionTools(body []byte) bool {
	return len(gjson.GetBytes(body, "tools").Array()) > 0 || len(gjson.GetBytes(body, "functions").Array()) > 0
}

// downgradeResponsesReasoningNoneToLow is the Responses-outbound counterpart
// of the Chat tools pin above: on models whose Responses endpoint rejects
// disabled reasoning, a client that explicitly asks for effort "none" (Codex
// CLI 0.177/0.178 does) would otherwise get a 400 from the upstream. Rewrite
// only an explicit none/minimal on fields that are already present so the
// request stays valid without adding reasoning semantics. The model set is
// owned by openai.ResponsesRejectsReasoningNone (derived from the validator),
// and a present function tool on a Responses body is NOT an escape hatch here:
// the Chat-endpoint none-with-tools rule does not apply to native Responses.
func downgradeResponsesReasoningNoneToLow(body []byte, model string) ([]byte, bool, error) {
	if !openai.ResponsesRejectsReasoningNone(model) {
		return body, false, nil
	}
	out := body
	changed := false
	for _, path := range []string{"reasoning.effort", "reasoning_effort", "output_config.effort"} {
		value := gjson.GetBytes(out, path)
		if !value.Exists() || value.Type != gjson.String {
			continue
		}
		trimmed := strings.ToLower(strings.TrimSpace(value.String()))
		if trimmed != "none" && trimmed != "minimal" {
			continue
		}
		next, err := sjson.SetBytes(out, path, "low")
		if err != nil {
			return body, changed, err
		}
		out = next
		changed = true
	}
	return out, changed, nil
}
