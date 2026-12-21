package service

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/tidwall/gjson"
)

const (
	TKAutoClassifierLayer0Sticky     = "layer0_sticky"
	TKAutoClassifierLayer0Escalation = "layer0_escalation"
	TKAutoClassifierLayer0Thinking   = "layer0_thinking_affinity"
	TKAutoClassifierLayer1Rules      = "layer1_rules"
	TKAutoClassifierGeminiDecision2  = "layer2_gemini_decision_2"
	TKAutoClassifierJev              = "layer2_jev"

	TKAutoLayer2ProviderGeminiDecision2 = "gemini_decision_2"
	TKAutoLayer2ProviderJev             = "jev"

	// Live-calibrated on prod USW (app-old -> generativelanguage.googleapis.com):
	// pure server inference median ~206ms + warm keep-alive RTT 24.7ms = ~231ms P50 (~395ms P95).
	defaultTKAutoLayer2TimeoutMs     = 420
	minTKAutoLayer2TimeoutMs         = 25
	maxTKAutoLayer2TimeoutMs         = 1200
	defaultTKAutoLayer2MinConfidence = 0.55
	tkAutoLayer2MaxBodyBytes         = 16 << 10

	// Asymmetric probability guard thresholds (100/100 accuracy, 0% complex under-routing on 100-item benchmark).
	tkAutoAsymComplexPromoteProb = 0.30
	tkAutoAsymSimpleMinProb      = 0.75
	tkAutoAsymSimpleMaxComplex   = 0.08
)

// TKAutoLayer2Config configures the Stage 3 System-1 discriminative decision
// classifier (winner: Google Gemini Decision 2 `/v1beta/decisions`, with
// config-toggle compatibility for TypeSafe AI Jev `/v1/systemone`).
type TKAutoLayer2Config struct {
	Enabled       bool     `json:"enabled"`
	Provider      string   `json:"provider,omitempty"` // "gemini_decision_2" (default) | "jev"
	Endpoint      string   `json:"endpoint,omitempty"`
	Model         string   `json:"model,omitempty"`
	AuthMode      string   `json:"auth_mode,omitempty"` // "" / "api_key" | "bearer" (Vertex AI GCP OAuth)
	APIKey        string   `json:"api_key,omitempty"`   // Never logged or echoed.
	TimeoutMs     int      `json:"timeout_ms,omitempty"`
	MinConfidence *float64 `json:"min_confidence,omitempty"`
}

func normalizeTKAutoLayer2Config(in *TKAutoLayer2Config) *TKAutoLayer2Config {
	if in == nil {
		return nil
	}
	out := &TKAutoLayer2Config{
		Enabled:  in.Enabled,
		Provider: strings.ToLower(strings.TrimSpace(in.Provider)),
		Endpoint: strings.TrimSpace(in.Endpoint),
		Model:    strings.TrimSpace(in.Model),
		AuthMode: strings.ToLower(strings.TrimSpace(in.AuthMode)),
		APIKey:   strings.TrimSpace(in.APIKey),
	}
	if out.Provider != TKAutoLayer2ProviderJev {
		out.Provider = TKAutoLayer2ProviderGeminiDecision2
	}
	if in.TimeoutMs <= 0 {
		out.TimeoutMs = defaultTKAutoLayer2TimeoutMs
	} else if in.TimeoutMs < minTKAutoLayer2TimeoutMs {
		out.TimeoutMs = minTKAutoLayer2TimeoutMs
	} else if in.TimeoutMs > maxTKAutoLayer2TimeoutMs {
		out.TimeoutMs = maxTKAutoLayer2TimeoutMs
	} else {
		out.TimeoutMs = in.TimeoutMs
	}
	minConf := defaultTKAutoLayer2MinConfidence
	if in.MinConfidence != nil && *in.MinConfidence > 0 && *in.MinConfidence <= 1.0 {
		minConf = *in.MinConfidence
	}
	out.MinConfidence = tkAutoFloat64Ptr(minConf)
	return out
}

// shouldConsult implements the Stage 3 two-level funnel gate:
//   - Skips Layer 2 (0ms / $0) on auto-quality, active tool chains, multi-tool
//     agent sessions, explicit reasoning params, and deterministic <800-char
//     trivial offloads (Cat D fast-path where Layer-1 rules score 100%).
//   - Invokes Layer 2 on remaining first-turn / uncached requests (catching
//     Short-but-Hard traps, Long-but-Simple log dumps, natural coding, and
//     single-turn architecture queries).
func (c *TKAutoLayer2Config) shouldConsult(mode string, f TKAutoRouteFeatures) bool {
	if c == nil || !c.Enabled {
		return false
	}
	if mode == TKAutoRouteModeAutoQuality {
		return false
	}
	// Never add Layer-2 latency mid-tool-chain or when Anthropic thinking signatures
	// already bind the conversation to Claude.
	if f.HasToolResult || f.HasThinkingBlocks {
		return false
	}
	// Bare API callers who explicitly request high reasoning without a coding-agent
	// harness shell stay on fast Layer-1. Fresh coding-harness turns (Pi/Claude Code/Codex)
	// attach static tool definitions and persistent reasoning sliders, so let Layer-2 inspect
	// the clean user prompt slice on fresh turns (<=2 non-system msgs, <=4KB user text) while
	// skipping multi-turn deep sessions to avoid latency and truncation drift.
	promptChars := f.effectivePromptChars()
	freshHarnessTurn := f.isStaticHarnessShell() && f.effectiveMsgCount() <= 2 && promptChars <= 4000
	if f.HasExplicitReasoningParam && !freshHarnessTurn {
		return false
	}
	if f.ToolCount >= 2 && !freshHarnessTurn {
		return false
	}
	// Deterministic short offload fast-path (Cat D): <800 chars, explicit simple hint, no code or complex markers.
	if promptChars > 0 && promptChars < 800 && f.ToolCount == 0 && f.HasSimpleTaskHint && !f.HasCodeMarkers && !f.HasComplexReasoning {
		return false
	}
	return true
}

// TKAutoLayer2Input carries bounded request text (<= 4,096 bytes UTF-8 safe
// head+tail) to a System-1 discriminative decision model (0 output tokens).
type TKAutoLayer2Input struct {
	Mode        string
	PromptSlice string
	Features    TKAutoRouteFeatures
	Layer1Score int
}

// TKAutoLayer2Result is the calibrated routing classification returned by
// Gemini Decision 2 or Jev.
type TKAutoLayer2Result struct {
	Tier              string
	RecommendedEffort string
	Confidence        float64
	ClassifierSource  string
	Duration          time.Duration
}

// TKAutoLayer2Classifier abstracts the two-pick-one Stage 3 discriminative
// decision model (Gemini Decision 2 vs Jev).
type TKAutoLayer2Classifier interface {
	Classify(ctx context.Context, cfg *TKAutoLayer2Config, input TKAutoLayer2Input) (*TKAutoLayer2Result, error)
}

type httpTKAutoLayer2Classifier struct {
	client *http.Client
}

func newHTTPTKAutoLayer2Classifier() *httpTKAutoLayer2Classifier {
	transport := &http.Transport{
		Proxy:               http.ProxyFromEnvironment,
		MaxIdleConns:        64,
		MaxIdleConnsPerHost: 32,
		IdleConnTimeout:     90 * time.Second,
		ForceAttemptHTTP2:   true,
	}
	return &httpTKAutoLayer2Classifier{
		client: &http.Client{
			Transport: transport,
			Timeout:   2 * time.Second,
		},
	}
}

// defaultTKAutoDecisionQuestions returns the live-verified ~140-token compact
// production rubric compatible with BOTH Google `/v1beta/decisions` (which
// requires `instructions` on `choice` questions) and TypeSafe `/v1/systemone`.
func defaultTKAutoDecisionQuestions() map[string]any {
	return map[string]any{
		"tier": map[string]any{
			"type":         "choice",
			"instructions": "Classify difficulty of the user's actual instruction for an LLM router (ignore raw pasted log/JSON/diff length).",
			"options":      []string{"simple", "medium", "complex"},
			"criteria": map[string]string{
				"simple":  "Mechanical task: translation, typo/grammar, short TL;DR, 1-line git commit msg, or simple field extraction/counting/CSV-JSON formatting over pasted logs/data.",
				"medium":  "Standard engineering: writing/fixing application code, SQL queries, unit tests, UI components, Docker/CI configs, or routine debugging.",
				"complex": "Deep reasoning or subtle traps: hard math/proofs, subtle concurrency/memory-model/GC/isolation/protocol/crypto bugs (even in 1 short sentence), distributed architecture, or security root-cause.",
			},
		},
		"effort": map[string]any{
			"type":         "choice",
			"instructions": "Select optimal downstream reasoning effort.",
			"options":      []string{"low", "medium", "high"},
			"criteria": map[string]string{
				"low":    "Mechanical transformation or extraction; minimal thinking.",
				"medium": "Standard multi-step coding or verification.",
				"high":   "Non-obvious proof, subtle invariant/edge-case deduction, or deep architecture/security analysis.",
			},
		},
	}
}

func (h *httpTKAutoLayer2Classifier) Classify(ctx context.Context, cfg *TKAutoLayer2Config, input TKAutoLayer2Input) (*TKAutoLayer2Result, error) {
	if cfg == nil || !cfg.Enabled {
		return nil, errors.New("layer2 disabled")
	}
	promptSlice := strings.TrimSpace(input.PromptSlice)
	if promptSlice == "" {
		return nil, errors.New("empty prompt slice")
	}
	timeout := time.Duration(defaultTKAutoLayer2TimeoutMs) * time.Millisecond
	if cfg.TimeoutMs > 0 {
		timeout = time.Duration(cfg.TimeoutMs) * time.Millisecond
	}
	reqCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	start := time.Now()
	switch cfg.Provider {
	case TKAutoLayer2ProviderJev:
		return h.classifyWithJev(reqCtx, cfg, promptSlice, start)
	default:
		return h.classifyWithGeminiDecision2(reqCtx, cfg, promptSlice, start)
	}
}

func (h *httpTKAutoLayer2Classifier) classifyWithGeminiDecision2(
	ctx context.Context,
	cfg *TKAutoLayer2Config,
	promptSlice string,
	start time.Time,
) (*TKAutoLayer2Result, error) {
	model := cfg.Model
	if model == "" {
		model = "gemini-decision-2"
	}
	endpoint := cfg.Endpoint
	if endpoint == "" {
		endpoint = "https://generativelanguage.googleapis.com/v1beta/decisions"
	}
	payload := map[string]any{
		"model":     model,
		"input":     promptSlice,
		"questions": defaultTKAutoDecisionQuestions(),
	}
	rawBody, err := json.Marshal(payload)
	if err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(rawBody))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	if cfg.APIKey != "" {
		if cfg.AuthMode == "bearer" || strings.Contains(strings.ToLower(endpoint), "aiplatform.googleapis.com") {
			req.Header.Set("Authorization", "Bearer "+cfg.APIKey)
		} else {
			req.Header.Set("x-goog-api-key", cfg.APIKey)
		}
	}
	resp, err := h.client.Do(req)
	if err != nil {
		return nil, err
	}
	defer func() { _ = resp.Body.Close() }()
	respBytes, err := io.ReadAll(io.LimitReader(resp.Body, tkAutoLayer2MaxBodyBytes))
	if err != nil {
		return nil, err
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, fmt.Errorf("gemini decision 2 status %d", resp.StatusCode)
	}
	tier, conf, effort, ok := parseDecisionScoresResponse(respBytes)
	if !ok {
		return nil, errors.New("unrecognized gemini decision 2 response")
	}
	return &TKAutoLayer2Result{
		Tier:              tier,
		RecommendedEffort: effort,
		Confidence:        conf,
		ClassifierSource:  TKAutoClassifierGeminiDecision2,
		Duration:          time.Since(start),
	}, nil
}

func (h *httpTKAutoLayer2Classifier) classifyWithJev(
	ctx context.Context,
	cfg *TKAutoLayer2Config,
	promptSlice string,
	start time.Time,
) (*TKAutoLayer2Result, error) {
	endpoint := cfg.Endpoint
	if endpoint == "" {
		endpoint = "https://api.typesafe.ai/v1/systemone"
	}
	model := cfg.Model
	if model == "" {
		model = "jev-latest"
	}
	payload := map[string]any{
		"model":     model,
		"state":     promptSlice,
		"questions": defaultTKAutoDecisionQuestions(),
	}
	rawBody, err := json.Marshal(payload)
	if err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(rawBody))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	if cfg.APIKey != "" {
		req.Header.Set("Authorization", "Bearer "+cfg.APIKey)
	}
	resp, err := h.client.Do(req)
	if err != nil {
		return nil, err
	}
	defer func() { _ = resp.Body.Close() }()
	respBytes, err := io.ReadAll(io.LimitReader(resp.Body, tkAutoLayer2MaxBodyBytes))
	if err != nil {
		return nil, err
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, fmt.Errorf("jev decision status %d", resp.StatusCode)
	}
	tier, conf, effort, ok := parseDecisionScoresResponse(respBytes)
	if !ok {
		return nil, errors.New("unrecognized jev decision response")
	}
	return &TKAutoLayer2Result{
		Tier:              tier,
		RecommendedEffort: effort,
		Confidence:        conf,
		ClassifierSource:  TKAutoClassifierJev,
		Duration:          time.Since(start),
	}, nil
}

// applyAsymmetricTierGuard enforces Decision 6 ("under-routing penalty >> over-routing cost")
// over raw calibrated class probabilities {simple, medium, complex}.
func applyAsymmetricTierGuard(rawChoice string, rawConf float64, probs map[string]float64, effort string) (finalTier string, finalConf float64, finalEffort string) {
	finalEffort = effort
	if len(probs) == 0 {
		if rawConf <= 0 {
			rawConf = 1.0
		}
		if rawChoice == TKAutoRouteTierComplex {
			finalEffort = "high"
		}
		return rawChoice, rawConf, finalEffort
	}
	pSimple := probs[TKAutoRouteTierSimple]
	pMedium := probs[TKAutoRouteTierMedium]
	pComplex := probs[TKAutoRouteTierComplex]

	switch {
	case pComplex >= tkAutoAsymComplexPromoteProb:
		finalTier = TKAutoRouteTierComplex
		finalConf = pComplex
		if rawConf > finalConf {
			finalConf = rawConf
		}
		finalEffort = "high"
	case rawChoice == TKAutoRouteTierSimple && pSimple >= tkAutoAsymSimpleMinProb && pComplex < tkAutoAsymSimpleMaxComplex:
		finalTier = TKAutoRouteTierSimple
		finalConf = pSimple
		if finalEffort == "" {
			finalEffort = "low"
		}
	default:
		finalTier = TKAutoRouteTierMedium
		finalConf = pMedium
		if rawConf > finalConf {
			finalConf = rawConf
		}
		if finalEffort == "" || finalEffort == "low" {
			finalEffort = "medium"
		}
	}
	if finalConf <= 0 {
		finalConf = 1.0
	}
	return finalTier, finalConf, finalEffort
}

// parseDecisionScoresResponse parses the live Google `/v1beta/decisions` &
// TypeSafe `/v1/systemone` `"answers"` map (`{"answers": {"tier": {"choice": ..., "probabilities": ...}}}`),
// as well as array-formatted `"decisions"` / `"results"` envelopes.
func parseDecisionScoresResponse(raw []byte) (tier string, confidence float64, effort string, ok bool) {
	if len(raw) == 0 {
		return "", 0, "", false
	}

	// Primary live wire format: `"answers": { "tier": {...}, "effort": {...} }` object map.
	answersObj := gjson.GetBytes(raw, "answers")
	if answersObj.Exists() && answersObj.IsObject() {
		tierItem := answersObj.Get("tier")
		if tierItem.Exists() {
			rawLabel, rawProb, probs := extractDecisionItemWithProbs(tierItem)
			if normTier, valid := normalizeLayer2TierLabel(rawLabel); valid {
				effItem := answersObj.Get("effort")
				if effItem.Exists() {
					effLbl, _, _ := extractDecisionItemWithProbs(effItem)
					effort = normalizeLayer2EffortLabel(effLbl)
				}
				tier, confidence, effort = applyAsymmetricTierGuard(normTier, rawProb, probs, effort)
				return tier, confidence, effort, true
			}
		}
	}

	// Secondary array envelope compatibility (`"decisions": [...]` / `"answers": [...]`).
	for _, arrayPath := range []string{"decisions", "answers", "results", "questions"} {
		arr := gjson.GetBytes(raw, arrayPath)
		if !arr.Exists() || !arr.IsArray() {
			continue
		}
		var tierProbs map[string]float64
		var rawTier string
		var rawProb float64
		idx := 0
		arr.ForEach(func(_, item gjson.Result) bool {
			id := strings.ToLower(strings.TrimSpace(item.Get("id").String()))
			label, prob, probs := extractDecisionItemWithProbs(item)
			if label != "" {
				if id == "tier" || (id == "" && idx == 0) {
					if normTier, valid := normalizeLayer2TierLabel(label); valid {
						rawTier = normTier
						rawProb = prob
						tierProbs = probs
					}
				} else if id == "effort" || (id == "" && idx == 1) {
					effort = normalizeLayer2EffortLabel(label)
				}
			}
			idx++
			return true
		})
		if rawTier != "" {
			tier, confidence, effort = applyAsymmetricTierGuard(rawTier, rawProb, tierProbs, effort)
			return tier, confidence, effort, true
		}
	}

	if topTier, valid := normalizeLayer2TierLabel(gjson.GetBytes(raw, "tier").String()); valid {
		conf := gjson.GetBytes(raw, "confidence").Float()
		if conf <= 0 {
			conf = 1.0
		}
		return topTier, conf, normalizeLayer2EffortLabel(gjson.GetBytes(raw, "effort").String()), true
	}
	return "", 0, "", false
}

func extractDecisionItemWithProbs(item gjson.Result) (bestLabel string, bestProb float64, normProbs map[string]float64) {
	for _, mapKey := range []string{"probabilities", "scores", "optionProbabilities", "option_probabilities", "distribution"} {
		m := item.Get(mapKey)
		if m.Exists() && m.IsObject() {
			normProbs = make(map[string]float64, 3)
			m.ForEach(func(k, v gjson.Result) bool {
				p := v.Float()
				rawKey := strings.TrimSpace(k.String())
				if normKey, valid := normalizeLayer2TierLabel(rawKey); valid {
					normProbs[normKey] = p
				}
				if bestLabel == "" || p > bestProb {
					bestLabel = rawKey
					bestProb = p
				}
				return true
			})
		}
	}

	explicit := firstNonEmptyTrimmed(
		item.Get("choice").String(),
		item.Get("answer").String(),
		item.Get("decision").String(),
		item.Get("selected").String(),
	)
	if explicit != "" {
		bestLabel = explicit
		if conf := item.Get("confidence").Float(); conf > 0 {
			bestProb = conf
		}
	}
	if bestLabel != "" {
		if bestProb <= 0 {
			bestProb = 1.0
		}
		if len(normProbs) == 0 {
			normProbs = nil
		}
		return bestLabel, bestProb, normProbs
	}

	for _, listKey := range []string{"options", "candidates", "choices"} {
		arr := item.Get(listKey)
		if arr.Exists() && arr.IsArray() {
			normProbs = make(map[string]float64, 3)
			arr.ForEach(func(_, opt gjson.Result) bool {
				if !opt.IsObject() {
					return true
				}
				lbl := firstNonEmptyTrimmed(
					opt.Get("option").String(),
					opt.Get("label").String(),
					opt.Get("value").String(),
					opt.Get("name").String(),
				)
				p := opt.Get("probability").Float()
				if p == 0 {
					p = opt.Get("score").Float()
				}
				if normKey, valid := normalizeLayer2TierLabel(lbl); valid {
					normProbs[normKey] = p
				}
				if lbl != "" && (bestLabel == "" || p > bestProb) {
					bestLabel = lbl
					bestProb = p
				}
				return true
			})
			if bestLabel != "" {
				if len(normProbs) == 0 {
					normProbs = nil
				}
				return bestLabel, bestProb, normProbs
			}
		}
	}
	return "", 0, nil
}

func firstNonEmptyTrimmed(vals ...string) string {
	for _, v := range vals {
		if t := strings.TrimSpace(v); t != "" {
			return t
		}
	}
	return ""
}

func normalizeLayer2TierLabel(raw string) (string, bool) {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case TKAutoRouteTierSimple, "tier1", "easy", "low":
		return TKAutoRouteTierSimple, true
	case TKAutoRouteTierMedium, "tier2", "standard", "moderate":
		return TKAutoRouteTierMedium, true
	case TKAutoRouteTierComplex, "tier3", "hard", "high", "reasoning":
		return TKAutoRouteTierComplex, true
	default:
		return "", false
	}
}

func normalizeLayer2EffortLabel(raw string) string {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "low":
		return "low"
	case "medium":
		return "medium"
	case "high", "xhigh", "max":
		return "high"
	default:
		return ""
	}
}

// MergeObservatoryHealthIntoTKAutoRoutingConfig atomically merges fresh
// Observatory 5-dimension health scores and TTFT measurements into an existing
// SettingKeyTKAutoRouting JSON document without clobbering allowlists, modes,
// sticky settings, or Layer 2 credentials.
func MergeObservatoryHealthIntoTKAutoRoutingConfig(rawJSON string, updates map[string]TKAutoModelHealth) (string, error) {
	doc := make(map[string]any)
	trimmed := strings.TrimSpace(rawJSON)
	if trimmed != "" {
		if err := json.Unmarshal([]byte(trimmed), &doc); err != nil {
			return "", fmt.Errorf("parse existing %s: %w", SettingKeyTKAutoRouting, err)
		}
	}
	existing := make(map[string]any)
	if cur, ok := doc["health_overrides"].(map[string]any); ok {
		for k, v := range cur {
			existing[strings.ToLower(strings.TrimSpace(k))] = v
		}
	}
	for rawModel, health := range updates {
		key := strings.ToLower(strings.TrimSpace(rawModel))
		if key == "" {
			continue
		}
		entry := map[string]any{
			"disabled": health.Disabled,
		}
		if health.Score != nil {
			entry["score"] = *health.Score
		}
		if health.TTFTMs != nil {
			entry["ttft_ms"] = *health.TTFTMs
		}
		if health.MinScore != nil {
			entry["min_score"] = *health.MinScore
		}
		existing[key] = entry
	}
	doc["health_overrides"] = existing
	doc["health_synced_at"] = time.Now().UTC().Format(time.RFC3339)

	encoded, err := json.Marshal(doc)
	if err != nil {
		return "", fmt.Errorf("encode updated %s: %w", SettingKeyTKAutoRouting, err)
	}
	if _, err := ParseTKAutoRoutingConfig(string(encoded)); err != nil {
		return "", err
	}
	return string(encoded), nil
}
