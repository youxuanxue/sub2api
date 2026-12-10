package apicompat

import (
	"bytes"
	"encoding/json"
)

// AnthropicCacheControlTTLs returns the non-empty ttl of every ephemeral
// cache_control the client set on an Anthropic Messages request: top level,
// tools, system blocks, message content blocks, and blocks nested inside
// tool_result content. A breakpoint without ttl asks for the provider default
// and is not listed. Values are returned as sent, in encounter order; judging
// them is the caller's (provider-specific) contract.
func AnthropicCacheControlTTLs(req *AnthropicRequest) []string {
	if req == nil {
		return nil
	}
	var ttls []string
	add := func(cc *AnthropicCacheControl) {
		if cc != nil && cc.Type == "ephemeral" && cc.TTL != "" {
			ttls = append(ttls, cc.TTL)
		}
	}
	add(req.CacheControl)
	for i := range req.Tools {
		add(req.Tools[i].CacheControl)
	}
	var walk func(raw json.RawMessage)
	walk = func(raw json.RawMessage) {
		trimmed := bytes.TrimSpace(raw)
		if len(trimmed) == 0 || trimmed[0] != '[' {
			return
		}
		var blocks []AnthropicContentBlock
		if json.Unmarshal(trimmed, &blocks) != nil {
			return
		}
		for i := range blocks {
			add(blocks[i].CacheControl)
			if blocks[i].Tool != nil && blocks[i].Tool.Definition != nil {
				add(blocks[i].Tool.Definition.CacheControl)
			}
			walk(blocks[i].Content)
		}
	}
	walk(req.System)
	for i := range req.Messages {
		walk(req.Messages[i].Content)
	}
	return ttls
}
