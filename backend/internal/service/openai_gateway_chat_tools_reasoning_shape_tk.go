package service

import (
	"strings"

	"github.com/Wei-Shaw/sub2api/internal/pkg/openai"
	"github.com/tidwall/gjson"
	"github.com/tidwall/sjson"
)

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
	out := body
	var err error
	if !strings.EqualFold(strings.TrimSpace(gjson.GetBytes(out, "reasoning_effort").String()), "none") {
		out, err = sjson.SetBytes(out, "reasoning_effort", "none")
		if err != nil {
			return body, err
		}
	}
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

func chatBodyHasFunctionTools(body []byte) bool {
	return len(gjson.GetBytes(body, "tools").Array()) > 0 || len(gjson.GetBytes(body, "functions").Array()) > 0
}
