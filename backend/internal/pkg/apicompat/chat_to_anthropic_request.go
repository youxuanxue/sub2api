package apicompat

import (
	"encoding/json"
	"fmt"
	"strings"

	"github.com/Wei-Shaw/sub2api/internal/pkg/claude"
)

// ChatCompletionsToAnthropicRequest retains Messages cache placement locally;
// these extensions must not be sent through the Responses wire format.
func ChatCompletionsToAnthropicRequest(req *ChatCompletionsRequest) (*AnthropicRequest, error) {
	responses, err := ChatCompletionsToResponses(req)
	if err != nil {
		return nil, err
	}
	out, err := ResponsesToAnthropicRequest(responses)
	if err != nil {
		return nil, err
	}
	if hasChatJSON(req.Thinking) {
		var thinking AnthropicThinking
		if err := json.Unmarshal(req.Thinking, &thinking); err != nil {
			return nil, err
		}
		out.Thinking = &thinking
	}
	for i, tool := range req.Tools {
		if tool.CacheControl != nil && i < len(out.Tools) {
			out.Tools[i].CacheControl = tool.CacheControl
		}
	}
	if req.ParallelToolCalls != nil && !*req.ParallelToolCalls && len(out.Tools) > 0 {
		choice := map[string]any{"type": "auto"}
		if len(out.ToolChoice) > 0 {
			if err := json.Unmarshal(out.ToolChoice, &choice); err != nil {
				return nil, err
			}
		}
		if choice["type"] != "none" {
			choice["disable_parallel_tool_use"] = true
		}
		out.ToolChoice, err = json.Marshal(choice)
		if err != nil {
			return nil, err
		}
	}
	if hasChatMessageCache(req.Messages) {
		if err := ValidateChatToAnthropic(req); err != nil {
			return nil, err
		}
		out.System, out.Messages, err = chatCacheAwareAnthropicMessages(req)
		if err != nil {
			return nil, err
		}
	}
	if len(req.Stop) > 0 && string(req.Stop) != "null" {
		var stop string
		if json.Unmarshal(req.Stop, &stop) == nil {
			out.StopSeqs = []string{stop}
		} else if err := json.Unmarshal(req.Stop, &out.StopSeqs); err != nil {
			return nil, fmt.Errorf("convert stop sequences: %w", err)
		}
	}
	// The Responses intermediary imposes its own minimum; Messages does not.
	if req.MaxTokens != nil && *req.MaxTokens > 0 {
		out.MaxTokens = *req.MaxTokens
	}
	if req.MaxCompletionTokens != nil && *req.MaxCompletionTokens > 0 {
		out.MaxTokens = *req.MaxCompletionTokens
	}
	// Align with applyNewAPIAnthropicThinkingTemperature / Anthropic Opus 5.5
	// migration: models that deprecate sampling omit temperature entirely;
	// older thinking-enabled Claude pins non-1 temperature to 1.
	pinAnthropicThinkingTemperature(out)
	return out, nil
}

func pinAnthropicThinkingTemperature(out *AnthropicRequest) {
	if out == nil {
		return
	}
	// API 2026-10-21 / Opus 5.5 migration: omit sampling rather than pin to 1.
	// HasFixedSampling already covers RejectsTemperature models.
	if claude.HasFixedSampling(out.Model) {
		out.Temperature = nil
		out.TopP = nil
		return
	}
	if out.Thinking == nil {
		return
	}
	switch out.Thinking.Type {
	case "enabled", "adaptive", "between_tools":
	default:
		return
	}
	if out.Temperature == nil || *out.Temperature == 1 {
		return
	}
	one := 1.0
	out.Temperature = &one
}

func hasChatMessageCache(messages []ChatMessage) bool {
	for _, m := range messages {
		if m.CacheControl != nil {
			return true
		}
		var parts []ChatContentPart
		if json.Unmarshal(m.Content, &parts) == nil {
			for _, part := range parts {
				if part.CacheControl != nil {
					return true
				}
			}
		}
	}
	return false
}

func chatAnthropicContentBlocks(raw json.RawMessage) ([]AnthropicContentBlock, error) {
	if len(raw) == 0 || string(raw) == "null" {
		return nil, nil
	}
	var text string
	if json.Unmarshal(raw, &text) == nil {
		if text == "" {
			return nil, nil
		}
		return []AnthropicContentBlock{{Type: "text", Text: text}}, nil
	}
	var parts []ChatContentPart
	if err := json.Unmarshal(raw, &parts); err != nil {
		return nil, err
	}
	blocks := make([]AnthropicContentBlock, 0, len(parts))
	for _, part := range parts {
		switch part.Type {
		case "text":
			if strings.TrimSpace(part.Text) == "" {
				return nil, fmt.Errorf("messages conversion requires nonempty text blocks")
			}
			blocks = append(blocks, AnthropicContentBlock{Type: "text", Text: part.Text, CacheControl: part.CacheControl})
		case "image_url":
			if part.ImageURL == nil || strings.TrimSpace(part.ImageURL.URL) == "" || isEmptyBase64DataURI(part.ImageURL.URL) {
				return nil, fmt.Errorf("messages conversion requires a nonempty image_url")
			}
			src := anthropicImageSourceFromURL(part.ImageURL.URL)
			if src == nil {
				return nil, fmt.Errorf("messages conversion requires data-URI or http(s) image_url")
			}
			blocks = append(blocks, AnthropicContentBlock{Type: "image", Source: src, CacheControl: part.CacheControl})
		default:
			return nil, fmt.Errorf("messages conversion does not preserve content part %q", part.Type)
		}
	}
	return blocks, nil
}

func chatCacheAwareAnthropicMessages(req *ChatCompletionsRequest) (json.RawMessage, []AnthropicMessage, error) {
	var system []AnthropicContentBlock
	if req.Instructions != "" {
		system = append(system, AnthropicContentBlock{Type: "text", Text: req.Instructions})
	}
	var messages []AnthropicMessage
	for _, m := range req.Messages {
		blocks, err := chatAnthropicContentBlocks(m.Content)
		if err != nil {
			return nil, nil, err
		}
		role := m.Role
		if role == "tool" {
			content, err := json.Marshal(blocks)
			if err != nil {
				return nil, nil, err
			}
			if len(blocks) == 0 {
				content = json.RawMessage(`"(empty)"`)
			}
			blocks = []AnthropicContentBlock{{Type: "tool_result", ToolUseID: ResponsesCallIDToAnthropic(m.ToolCallID), Content: content}}
			role = "user"
		}
		for _, call := range m.ToolCalls {
			blocks = append(blocks, AnthropicContentBlock{Type: "tool_use", ID: ResponsesCallIDToAnthropic(call.ID), Name: call.Function.Name, Input: json.RawMessage(call.Function.Arguments)})
		}
		if m.CacheControl != nil && len(blocks) > 0 {
			blocks[len(blocks)-1].CacheControl = m.CacheControl
		}
		if role == "system" || role == "developer" {
			system = append(system, blocks...)
			continue
		}
		if len(blocks) == 0 {
			continue
		}
		content, err := json.Marshal(blocks)
		if err != nil {
			return nil, nil, err
		}
		messages = append(messages, AnthropicMessage{Role: role, Content: content})
	}
	var systemJSON json.RawMessage
	if len(system) > 0 {
		systemJSON, _ = json.Marshal(system)
	}
	return systemJSON, normalizeAnthropicHistory(messages), nil
}
