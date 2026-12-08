package service

import (
	"github.com/Wei-Shaw/sub2api/internal/pkg/logger"
	"github.com/gin-gonic/gin"
	"github.com/tidwall/gjson"
	"github.com/tidwall/sjson"
	"go.uber.org/zap"
)

type kimiCacheWriteMeter struct {
	prefix           string
	blocks           int
	counted          bool
	ttl              string
	accountID        int64
	model, requestID string
}

func newKimiCacheWriteMeter(c *gin.Context, account *Account, model string) *kimiCacheWriteMeter {
	if (model != "kimi-k3" && model != "kimi-k3.1-pro") || !isNewAPIVolcEngineAgentPlanAccount(account) {
		return nil
	}
	raw, _ := c.Get(usageEstimateUpstreamBodyKey)
	body, _ := raw.([]byte)
	ttl := gjson.GetBytes(body, "prompt_cache_options.ttl").String()
	if ttl == "" {
		ttl = "1h"
	}
	msg := gjson.GetBytes(body, "messages.0")
	prefix := ""
	if msg.Get("role").String() == "system" && msg.Get("content").Type == gjson.String {
		prefix = msg.Get("content").String()
	}
	return &kimiCacheWriteMeter{prefix: prefix, ttl: ttl, accountID: account.ID, model: model, requestID: c.Writer.Header().Get("X-Request-ID")}
}

func (m *kimiCacheWriteMeter) apply(payload string, u *OpenAIUsage) string {
	if m == nil || u.InputTokens <= 0 {
		return payload
	}
	wire := gjson.Get(payload, "usage")
	source := "upstream"
	write := u.CacheCreationInputTokens
	reported := false
	for _, path := range []string{"prompt_tokens_details.cache_write_tokens", "input_tokens_details.cache_write_tokens", "input_tokens_details.cache_creation_tokens", "prompt_tokens_details.cache_creation_tokens", "cache_write_tokens", "cache_creation_input_tokens", "cache_write_input_tokens", "cache_creation_tokens"} {
		if wire.Get(path).Type == gjson.Number {
			reported = true
			break
		}
	}
	if !reported {
		if wire.Get("prompt_tokens_details.cached_tokens").Type != gjson.Number || m.prefix == "" {
			u.CacheWriteSource = "unavailable"
			return setKimiCacheWriteSource(payload, u.CacheWriteSource)
		}
		if !m.counted {
			m.blocks = countUsageEstimateText(m.prefix) / 256
			m.counted = true
		}
		write = max(0, min(m.blocks, u.InputTokens/256)*256-u.CacheReadInputTokens)
		source = "estimated"
	}
	if m.ttl != "5m" && m.ttl != "1h" {
		return payload
	}
	updated, err := sjson.Set(payload, "usage.prompt_tokens_details.cache_write_tokens", write)
	if err != nil {
		return payload
	}
	u.CacheCreationInputTokens = write
	if m.ttl == "5m" {
		u.CacheCreation5mTokens = write
	} else {
		u.CacheCreation1hTokens = write
	}
	logger.L().Info("kimi cache write metering", zap.String("request_id", m.requestID), zap.Int64("account_id", m.accountID), zap.String("model", m.model), zap.String("source", source), zap.String("billing_ttl", m.ttl), zap.Int("cache_write_tokens", write), zap.Int("cached_tokens", u.CacheReadInputTokens))
	u.CacheWriteSource = source
	return setKimiCacheWriteSource(updated, source)
}

func setKimiCacheWriteSource(payload, source string) string {
	updated, err := sjson.Set(payload, "usage.prompt_tokens_details.cache_write_source", source)
	if err != nil {
		return payload
	}
	return updated
}
