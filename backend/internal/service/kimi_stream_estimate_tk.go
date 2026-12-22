package service

import (
	"hash/fnv"
	"strconv"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/Wei-Shaw/sub2api/internal/pkg/tokenestimate"
	"github.com/tidwall/gjson"
)

// Kimi-specific pre-usage input estimate for streaming Msh headers. Calibrated
// against 14 controlled upstream probes on the cn-prod Volc Plan line on
// 2026-12-22 (kimi-k3.1-pro, /api/plan/v3/chat/completions):
//
//   - cl100k_base matches Kimi on non-CJK text (ASCII prose, code, JSON schemas)
//     within ~1%, but over-counts CJK by ~2x.
//   - Kimi CJK averages ~0.56 tokens/rune (ideographs ~0.53, full-width
//     punctuation slightly higher).
//   - The chat template adds ~68 + 15 * message_count tokens (role markers,
//     separators and generation prefix).
//   - K3 image expansion shares the text input price and is counted by the
//     existing MoonViT owner.
//
// Mean absolute error across those 14 probes: 5.7% (was 43.0% with bare
// cl100k_base). This estimator only feeds the streaming response header; exact
// write / billing still settle from the final usage chunk.
const (
	kimiTemplateBaseTokens    = 68
	kimiTemplatePerMsgTokens  = 15
	kimiCJKTokenNumerator     = 56
	kimiCJKTokenDenominator   = 100
	kimiStreamPrefixHintRunes = 8192
	kimiStreamPrefixBlockSize = 64
	kimiStreamHintMinBlocks   = 8    // >= 512 runes of common prefix
	kimiStreamHintRatio       = 0.95 // last request's prefix must still be present
	kimiStreamHintMaxEntries  = 512
)

// kimiCalibratedPromptTokensEstimate estimates the total upstream prompt tokens
// (cache read + cache write + uncached) of the final Chat request body.
func kimiCalibratedPromptTokensEstimate(body []byte) int {
	text := usageEstimateRequestText(body)
	nonCJK := make([]rune, 0, len(text))
	cjkRunes := 0
	for _, r := range text {
		if kimiIsCJK(r) {
			cjkRunes++
		} else {
			nonCJK = append(nonCJK, r)
		}
	}
	tokens := countUsageEstimateText(string(nonCJK))
	tokens += cjkRunes * kimiCJKTokenNumerator / kimiCJKTokenDenominator
	msgs := int(gjson.GetBytes(body, "messages.#").Int())
	if msgs == 0 {
		msgs = int(gjson.GetBytes(body, "input.#").Int())
	}
	if msgs < 1 {
		msgs = 1
	}
	tokens += kimiTemplateBaseTokens + kimiTemplatePerMsgTokens*msgs
	tokens += tokenestimate.KimiK3ImageInputTokens(body)
	return tokens
}

func kimiIsCJK(r rune) bool {
	return r >= 0x4e00 && r <= 0x9fff || // CJK Unified Ideographs
		r >= 0x3000 && r <= 0x303f || // CJK Symbols and Punctuation
		r >= 0xff00 && r <= 0xffef // Full-width Forms and Punctuation
}

// kimiStreamCacheHint is remembered from the last settled request on the same
// (account, model) to avoid treating follow-up turns as a full cold write.
// Only 64-rune block hashes are kept — no plaintext prompt is retained.
type kimiStreamCacheHint struct {
	probe     []uint64
	cached    int
	write     int
	expiresAt time.Time
}

var (
	kimiStreamHintMu    sync.Mutex
	kimiStreamHintStore = make(map[string]kimiStreamCacheHint)
)

func kimiStreamHintKey(accountID int64, model string) string {
	return strconv.FormatInt(accountID, 10) + "/" + model
}

// kimiStreamCacheHintLookup returns the predicted cached_tokens for a streaming
// header estimate. It returns >0 only when the current request shares almost
// the whole previous prefix and the previous cache is still inside its TTL.
// Keep at least one whole block as write headroom so a prediction error never
// claims write=0 for a request whose write is unknown.
func kimiStreamCacheHintLookup(accountID int64, model string, body []byte, now time.Time) int {
	if accountID <= 0 {
		return 0
	}
	key := kimiStreamHintKey(accountID, model)
	probe := kimiStreamPrefixProbe(usageEstimateRequestText(body))
	kimiStreamHintMu.Lock()
	defer kimiStreamHintMu.Unlock()
	hint, ok := kimiStreamHintStore[key]
	if !ok || now.After(hint.expiresAt) {
		return 0
	}
	if !kimiStreamPrefixProbeMatches(hint.probe, probe) {
		return 0
	}
	covered := hint.cached + hint.write
	blocks := kimiCalibratedPromptTokensEstimate(body) / kimiCacheBlockTokens
	if blocks > 0 {
		covered = min(covered, (blocks-1)*kimiCacheBlockTokens)
	}
	return max(0, covered)
}

// kimiStreamCacheHintRecord stores the settled cache coverage of a request.
// Previously written blocks remain usable within the request TTL, and TTL
// extension on cache hits does not add write tokens.
func kimiStreamCacheHintRecord(accountID int64, model, ttl string, body []byte, cached, write int, now time.Time) {
	if accountID <= 0 {
		return
	}
	dur := 5 * time.Minute
	if ttl == kimiCacheTTL1h {
		dur = time.Hour
	}
	hint := kimiStreamCacheHint{
		probe:     kimiStreamPrefixProbe(usageEstimateRequestText(body)),
		cached:    cached,
		write:     write,
		expiresAt: now.Add(dur),
	}
	key := kimiStreamHintKey(accountID, model)
	kimiStreamHintMu.Lock()
	defer kimiStreamHintMu.Unlock()
	if len(kimiStreamHintStore) >= kimiStreamHintMaxEntries {
		for k, v := range kimiStreamHintStore {
			if now.After(v.expiresAt) {
				delete(kimiStreamHintStore, k)
			}
		}
		if len(kimiStreamHintStore) >= kimiStreamHintMaxEntries {
			// Bound memory deterministically when all entries are still live.
			for k := range kimiStreamHintStore {
				delete(kimiStreamHintStore, k)
				break
			}
		}
	}
	kimiStreamHintStore[key] = hint
}

// resetKimiStreamCacheHints clears the in-process hint store (test isolation).
func resetKimiStreamCacheHints() {
	kimiStreamHintMu.Lock()
	defer kimiStreamHintMu.Unlock()
	kimiStreamHintStore = make(map[string]kimiStreamCacheHint)
}

func kimiStreamPrefixProbe(text string) []uint64 {
	runes := []rune(text)
	limit := min(len(runes), kimiStreamPrefixHintRunes)
	blocks := (limit + kimiStreamPrefixBlockSize - 1) / kimiStreamPrefixBlockSize
	probe := make([]uint64, 0, blocks)
	for start := 0; start < limit; start += kimiStreamPrefixBlockSize {
		h := fnv.New64a()
		var buf [utf8.UTFMax]byte
		end := min(start+kimiStreamPrefixBlockSize, limit)
		for _, r := range runes[start:end] {
			n := utf8.EncodeRune(buf[:], r)
			_, _ = h.Write(buf[:n])
		}
		probe = append(probe, h.Sum64())
	}
	return probe
}

func kimiStreamPrefixProbeMatches(last, current []uint64) bool {
	if len(last) == 0 || len(current) < len(last) {
		return false
	}
	common := 0
	for common < len(last) && last[common] == current[common] {
		common++
	}
	return common >= kimiStreamHintMinBlocks && float64(common) >= kimiStreamHintRatio*float64(len(last))
}
