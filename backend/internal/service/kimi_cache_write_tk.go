package service

import (
	"encoding/json"
	"net/http"
	"strconv"
	"time"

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

// isKimiCacheWriteModel reports the Kimi models subject to Volc Agent Plan
// cache-write metering and request-limit TTL enforcement, regardless of
// upstream model_mapping case (e.g. "kimi-k3" mapped to "Kimi-K3").
func isKimiCacheWriteModel(model string) bool {
	switch normalizeMoonshotModelID(model) {
	case "kimi-k3", "kimi-k3.1-pro":
		return true
	default:
		return false
	}
}

// kimiCacheWriteEligible is the single scope check for Kimi cache-write
// metering and for carrying a client's cache TTL onto the Chat body.
func kimiCacheWriteEligible(account *Account, model string) bool {
	return account != nil && isKimiCacheWriteModel(model) && isNewAPIVolcEngineAgentPlanAccount(account)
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

// kimiCacheBlockTokens is Kimi's cache block size. Moonshot caches whole
// blocks only, and read + write + uncached = prompt_tokens.
const kimiCacheBlockTokens = 256

// kimiCacheWriteEstimateVersion labels the estimate formula in ops logs so
// records before and after a formula change stay distinguishable.
const kimiCacheWriteEstimateVersion = "whole-input-blocks-v2"

// kimiEstimatedCacheWrite is the single owner of the write estimate used when
// upstream reports cache reads but not writes: every whole block of the prompt
// not served from cache is written (read + write + uncached = prompt_tokens).
func kimiEstimatedCacheWrite(promptTokens, cachedTokens int) int {
	return max(0, promptTokens/kimiCacheBlockTokens*kimiCacheBlockTokens-cachedTokens)
}

// kimiStreamCacheWriteEstimate produces the cold-write pre-usage Msh header
// bucket for streaming responses: the calibrated Kimi prompt estimate rounded
// down to whole cache blocks, with cached_tokens=0 (first turn / no hint).
// Exact write can only be settled from the final usage chunk (which arrives at
// stream end), while HTTP response headers must be committed before the first
// SSE byte.
func kimiStreamCacheWriteEstimate(body []byte) int {
	return kimiEstimatedCacheWrite(kimiCalibratedPromptTokensEstimate(body), 0)
}

// kimiStreamHeaderWriteEstimate subtracts the predicted cached_tokens from the
// last settled request on the same (account, model) when the prefix still
// matches and the cache is within TTL. Follow-up turns therefore do not look
// like a full cold write; first turns fall back to the cold-write upper bound.
func kimiStreamHeaderWriteEstimate(body []byte, accountID int64, model string) int {
	cached := kimiStreamCacheHintLookup(accountID, model, body, time.Now())
	if cached == 0 {
		return kimiStreamCacheWriteEstimate(body)
	}
	return kimiEstimatedCacheWrite(kimiCalibratedPromptTokensEstimate(body), cached)
}

type kimiCacheWriteMeter struct {
	ttl              string
	write            int
	ready            bool // true once the exact write figure is settled from usage
	headersWritten   bool // true once Msh headers are committed to the client
	streaming        bool
	streamEstimate   int  // pre-usage header value for streaming responses
	settled          bool // true only when apply metered a write figure
	header           http.Header
	requestBody      []byte // outbound Chat body used for calibrated estimate and prefix hint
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
	canonModel := normalizeMoonshotModelID(model)
	m := &kimiCacheWriteMeter{
		ttl:         ttl,
		header:      c.Writer.Header(),
		requestBody: body,
		accountID:   account.ID,
		model:       canonModel,
		requestID:   c.Writer.Header().Get("X-Request-ID"),
	}
	if gjson.GetBytes(body, "stream").Bool() {
		m.streaming = true
		m.streamEstimate = kimiStreamHeaderWriteEstimate(body, account.ID, canonModel)
	}
	return m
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
		if wire.Get("prompt_tokens_details.cached_tokens").Type != gjson.Number {
			return payload
		}
		write = kimiEstimatedCacheWrite(u.InputTokens, u.CacheReadInputTokens)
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
	m.settled = true
	m.settle(write)
	kimiStreamCacheHintRecord(m.accountID, m.model, m.ttl, m.requestBody, u.CacheReadInputTokens, write, time.Now())
	logger.L().Info("kimi cache write metering", zap.String("request_id", m.requestID), zap.Int64("account_id", m.accountID), zap.String("model", m.model), zap.String("source", source), zap.String("estimate_version", kimiCacheWriteEstimateVersion), zap.Int("prompt_tokens", u.InputTokens), zap.String("billing_ttl", m.ttl), zap.Int("cache_write_tokens", write), zap.Int("cached_tokens", u.CacheReadInputTokens))
	return updated
}

// anthropicCacheCreation returns the metered write as Anthropic's per-TTL
// usage.cache_creation breakdown, or nil when no write was metered (headers
// may still have been settled to 0; the body field stays absent then).
func (m *kimiCacheWriteMeter) anthropicCacheCreation() *apicompat.AnthropicCacheCreation {
	if m == nil || !m.settled {
		return nil
	}
	five, one := 0, 0
	if m.ttl == kimiCacheTTL1h {
		one = m.write
	} else {
		five = m.write
	}
	return &apicompat.AnthropicCacheCreation{Ephemeral5mInputTokens: &five, Ephemeral1hInputTokens: &one}
}

// officialResponsesUsage keeps only Moonshot's Responses cache fields
// (input_tokens_details.cached_tokens / cache_write_tokens) on a converted
// Responses usage: the shared converter's top-level cache_creation_input_tokens
// and cache_creation_tokens alias are not part of Kimi's response contract.
func (m *kimiCacheWriteMeter) officialResponsesUsage(u *apicompat.ResponsesUsage) {
	if m == nil || u == nil {
		return
	}
	u.CacheCreationInputTokens = 0
	if u.InputTokensDetails != nil {
		u.InputTokensDetails.CacheCreationTokens = 0
	}
}

// officialResponsesJSON returns the Responses body with Moonshot's
// input_tokens_details.cached_tokens / cache_write_tokens always present once a
// write was metered (the shared struct omits zeros, e.g. a full cache hit).
// ok=false means the caller keeps its normal writer.
func (m *kimiCacheWriteMeter) officialResponsesJSON(resp *apicompat.ResponsesResponse) ([]byte, bool) {
	if m == nil || !m.settled || resp == nil || resp.Usage == nil {
		return nil, false
	}
	body, err := json.Marshal(resp)
	if err != nil {
		return nil, false
	}
	return m.patchResponsesUsage(body, "usage"), true
}

// officialResponsesEventSSE applies the same field guarantee to a Responses
// stream event that carries the final response usage.
func (m *kimiCacheWriteMeter) officialResponsesEventSSE(event apicompat.ResponsesStreamEvent, sse string) string {
	if m == nil || !m.settled || event.Response == nil || event.Response.Usage == nil {
		return sse
	}
	body, err := json.Marshal(event)
	if err != nil {
		return sse
	}
	return "event: " + event.Type + "\ndata: " + string(m.patchResponsesUsage(body, "response.usage")) + "\n\n"
}

func (m *kimiCacheWriteMeter) patchResponsesUsage(body []byte, usagePath string) []byte {
	cached := gjson.GetBytes(body, usagePath+".input_tokens_details.cached_tokens").Int()
	out, err := sjson.SetBytes(body, usagePath+".input_tokens_details.cached_tokens", cached)
	if err != nil {
		return body
	}
	if out, err = sjson.SetBytes(out, usagePath+".input_tokens_details.cache_write_tokens", m.write); err != nil {
		return body
	}
	return out
}

// ensureHeaders emits request-TTL bucket headers once. For streaming, commit the
// pre-usage estimate before the first SSE byte so the stream never stalls waiting
// for the final usage chunk; apply still settles exact write into usage/billing.
func (m *kimiCacheWriteMeter) ensureHeaders() {
	if m == nil || m.headersWritten {
		return
	}
	if m.streaming && !m.ready {
		m.headersWritten = true
		m.writeResponseHeadersFor(m.streamEstimate)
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
	if m.headersWritten {
		return
	}
	m.headersWritten = true
	m.writeResponseHeaders()
}

func (m *kimiCacheWriteMeter) writeResponseHeaders() {
	m.writeResponseHeadersFor(m.write)
}

func (m *kimiCacheWriteMeter) writeResponseHeadersFor(write int) {
	if m == nil || m.header == nil {
		return
	}
	five, one := 0, 0
	switch m.ttl {
	case kimiCacheTTL5m:
		five = write
	case kimiCacheTTL1h:
		one = write
	}
	m.header.Set(kimiCacheWriteHeader5m, strconv.Itoa(five))
	m.header.Set(kimiCacheWriteHeader1h, strconv.Itoa(one))
}
