package service

import (
	"encoding/json"
	"net/http"
	"strconv"

	"github.com/Wei-Shaw/sub2api/internal/pkg/apicompat"
	"github.com/Wei-Shaw/sub2api/internal/pkg/logger"
	"github.com/gin-gonic/gin"
	"github.com/tidwall/gjson"
	"github.com/tidwall/sjson"
	"go.uber.org/zap"
)

const (
	kimiCacheWriteHeader5m = "Msh-Usage-Cache-Write-Tokens-5m"
	kimiCacheWriteHeader1h = "Msh-Usage-Cache-Write-Tokens-1h"

	kimiCacheTTL5m = "5m"
	kimiCacheTTL1h = "1h"
)

// kimiCacheTTLValid is the single owner of which cache TTLs Kimi accepts:
// empty (default 5m), 5m and 1h. Request validation and metering both use it.
func kimiCacheTTLValid(ttl string) bool {
	return ttl == "" || ttl == kimiCacheTTL5m || ttl == kimiCacheTTL1h
}

// kimiCacheWriteEligible is the single scope check for Kimi cache-write
// metering and for carrying a client's cache TTL onto the Chat body.
func kimiCacheWriteEligible(account *Account, model string) bool {
	return account != nil && (model == "kimi-k3" || model == "kimi-k3.1-pro") && isNewAPIVolcEngineAgentPlanAccount(account)
}

// applyKimiMessagesCacheTTL carries the cache TTL an Anthropic Messages client
// asked for onto the converted Chat body. Kimi has one request-level TTL, so
// the longest requested wins (Anthropic orders longer TTL breakpoints first).
// Values other than 5m/1h are rejected with an Anthropic-shaped 400, matching
// the Chat entry contract. Out-of-scope accounts/models are left untouched.
func applyKimiMessagesCacheTTL(c *gin.Context, account *Account, model string, req *apicompat.AnthropicRequest, chat *apicompat.ChatCompletionsRequest) error {
	if chat == nil || !kimiCacheWriteEligible(account, model) {
		return nil
	}
	ttl := ""
	for _, requested := range apicompat.AnthropicCacheControlTTLs(req) {
		if !kimiCacheTTLValid(requested) {
			err := newOpenAIInvalidParameterError("cache_control.ttl", "ttl must be 5m or 1h")
			if c != nil {
				MarkOpsClientBusinessLimited(c, OpsClientBusinessLimitedReasonLocalPolicyDenied)
				writeAnthropicError(c, http.StatusBadRequest, "invalid_request_error", err.Message)
			}
			return err
		}
		if requested == kimiCacheTTL1h {
			ttl = kimiCacheTTL1h
		}
	}
	if ttl != "" {
		chat.PromptCacheOptions = json.RawMessage(`{"ttl":"` + ttl + `"}`)
	}
	return nil
}

// carryKimiResponsesCacheOptions passes a Responses client's prompt_cache_options
// to the Chat body (the Responses→Chat converter does not carry it). Validation
// stays with validateVolcKimiRequestLimits on the final Chat body.
func carryKimiResponsesCacheOptions(account *Account, model string, req *apicompat.ResponsesRequest, chat *apicompat.ChatCompletionsRequest) {
	if chat == nil || req == nil || len(req.PromptCacheOptions) == 0 || !kimiCacheWriteEligible(account, model) {
		return
	}
	chat.PromptCacheOptions = req.PromptCacheOptions
}

type kimiCacheWriteMeter struct {
	prefix           string
	blocks           int
	counted          bool
	ttl              string
	write            int
	ready            bool
	header           http.Header
	accountID        int64
	model, requestID string
}

func newKimiCacheWriteMeter(c *gin.Context, account *Account, model string) *kimiCacheWriteMeter {
	if c == nil || !kimiCacheWriteEligible(account, model) {
		return nil
	}
	raw, _ := c.Get(usageEstimateUpstreamBodyKey)
	body, _ := raw.([]byte)
	ttl := gjson.GetBytes(body, "prompt_cache_options.ttl").String()
	if ttl == "" {
		ttl = kimiCacheTTL5m
	}
	msg := gjson.GetBytes(body, "messages.0")
	prefix := ""
	if msg.Get("role").String() == "system" && msg.Get("content").Type == gjson.String {
		prefix = msg.Get("content").String()
	}
	return &kimiCacheWriteMeter{
		prefix:    prefix,
		ttl:       ttl,
		header:    c.Writer.Header(),
		accountID: account.ID,
		model:     model,
		requestID: c.Writer.Header().Get("X-Request-ID"),
	}
}

// settleKimiCacheWriteOnChatPayload applies Kimi cache-write metering on the
// shared Chat Completions settlement path (native CC and Messages/Responses→CC).
// It mutates usage in place and may rewrite the Chat usage JSON.
func settleKimiCacheWriteOnChatPayload(meter *kimiCacheWriteMeter, payload string, u *OpenAIUsage) string {
	if meter == nil || u == nil {
		return payload
	}
	return meter.apply(payload, u)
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
			return payload
		}
		if !m.counted {
			m.blocks = countUsageEstimateText(m.prefix) / 256
			m.counted = true
		}
		write = max(0, min(m.blocks, u.InputTokens/256)*256-u.CacheReadInputTokens)
		source = "estimated"
	}
	if !kimiCacheTTLValid(m.ttl) {
		return payload
	}
	updated, err := sjson.Set(payload, "usage.prompt_tokens_details.cache_write_tokens", write)
	if err != nil {
		return payload
	}
	u.CacheCreationInputTokens = write
	u.CacheCreation5mTokens = 0
	u.CacheCreation1hTokens = 0
	if m.ttl == kimiCacheTTL5m {
		u.CacheCreation5mTokens = write
	} else {
		u.CacheCreation1hTokens = write
	}
	m.settle(write)
	logger.L().Info("kimi cache write metering", zap.String("request_id", m.requestID), zap.Int64("account_id", m.accountID), zap.String("model", m.model), zap.String("source", source), zap.String("billing_ttl", m.ttl), zap.Int("cache_write_tokens", write), zap.Int("cached_tokens", u.CacheReadInputTokens))
	return updated
}

// ensureHeaders emits request-TTL bucket headers once. Call after apply or at
// stream/buffer end so clients always see both Msh headers, even with zero write.
func (m *kimiCacheWriteMeter) ensureHeaders() {
	if m == nil || m.ready {
		return
	}
	m.settle(0)
}

func (m *kimiCacheWriteMeter) settle(write int) {
	if m == nil || m.ready {
		return
	}
	m.write = write
	m.ready = true
	m.writeResponseHeaders()
}

func (m *kimiCacheWriteMeter) writeResponseHeaders() {
	if m == nil || m.header == nil {
		return
	}
	five, one := 0, 0
	switch m.ttl {
	case kimiCacheTTL5m:
		five = m.write
	case kimiCacheTTL1h:
		one = m.write
	}
	m.header.Set(kimiCacheWriteHeader5m, strconv.Itoa(five))
	m.header.Set(kimiCacheWriteHeader1h, strconv.Itoa(one))
}
