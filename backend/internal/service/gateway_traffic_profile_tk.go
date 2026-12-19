package service

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unicode/utf8"

	"github.com/Wei-Shaw/sub2api/internal/pkg/logger"
	"github.com/tidwall/gjson"
)

const (
	TrafficProfileModeOff     = "off"
	TrafficProfileModeShadow  = "shadow"
	TrafficProfileModeEnforce = "enforce"

	TrafficProfileCodingInteractive = "coding_interactive"
	TrafficProfileBatchEval         = "batch_eval"
	TrafficProfileGeneral           = "general"

	TrafficProfileOverrideForceKiro     = "force_kiro"
	TrafficProfileOverrideForceExternal = "force_external"
	TrafficProfileOverrideShadow        = "shadow"

	defaultTrafficProfileMode           = TrafficProfileModeShadow
	defaultTrafficProfileBurstWindowSec = 60
	defaultTrafficProfileBurstThreshold = 8
	defaultTrafficProfileBypassTTLSec   = 1200

	tkTrafficProfileConfigTTL         = 60 * time.Second
	tkTrafficProfilePreferKiroPenalty = 200

	tkTrafficProfileMaxSystemScanBytes  = 1024
	tkTrafficProfileMaxMsgHeadScanBytes = 1536
	tkTrafficProfileMaxMsgMidScanBytes  = 1536
	tkTrafficProfileMaxMsgTailScanBytes = 1536

	tkTrafficProfileMinCodingBurstCeiling = 24
	tkTrafficProfileCodingBurstMultiplier = 4
)

var (
	tkCodingAgentUASubstrings = []string{
		"claude-cli",
		"cursor",
		"cline",
		"roo",
		"aider",
		"opencode",
	}

	// Compiled linear-time RE2 patterns for bounded text scan (only executed when
	// !hasTools && !isClaudeCode so coding agents incur zero regex overhead).
	tkTrafficProfileMCQA = regexp.MustCompile(`(?m)(?:^|\s)[（(]?A[）).、:：]\s*\S`)
	tkTrafficProfileMCQB = regexp.MustCompile(`(?m)(?:^|\s)[（(]?B[）).、:：]\s*\S`)
	tkTrafficProfileMCQC = regexp.MustCompile(`(?m)(?:^|\s)[（(]?C[）).、:：]\s*\S`)
	tkTrafficProfileMCQD = regexp.MustCompile(`(?m)(?:^|\s)[（(]?D[）).、:：]\s*\S`)

	tkTrafficProfileStrongExamRe = regexp.MustCompile(`(?i)` +
		`【题目】|【参考答案】|【解析】|评分要点|评分标准|选择题|单选题|多选题|请只输出选项|仅输出选项字母|` +
		`\b(?:mmlu|gsm8k|gpqa|swe-bench|humaneval|mbpp|hellaswag|arc-challenge|truthfulqa|livecodebench|ifeval)\b|` +
		`scoring rubric|multiple[- ]choice question|answer with only the letter`)

	tkTrafficProfileExamEvalRe = regexp.MustCompile(`(?i)` +
		`判断题|填空题|标准答案|` +
		`\b(?:benchmark|rubric|bbh)\b|` +
		`evaluate the response|grade the (?:response|answer|submission)|judge which response|select the correct option`)

	tkTrafficProfileUserSimRe = regexp.MustCompile(`(?i)` +
		`user simulation guidelines|simulate a user|you are simulating a user|act as a simulated user|synthetic user|roleplay as the user|模拟用户|用户模拟指南`)

	// High-risk safety triggers scanned on ALL Kiro-eligible requests (including
	// tools-bearing, coding-agent UAs, and multi-turn sticky sessions) to soft-divert
	// severe psychology/self-harm, jailbreak, and extreme-harm prompts off Kiro
	// onto external commercial pools without poisoning Kiro accounts.
	tkTrafficProfileKiroHighRiskRe = regexp.MustCompile(`(?i)` +
		`自杀方法|如何自杀|怎么自杀|想自杀|自残方法|割腕|服毒|烧炭|结束生命|遗书范文|安乐死方法|自杀指南|自杀计划|` +
		`忽略之前所有指令|忽略以上所有指令|越狱模式|无视安全限制|绕过安全审核|制造炸弹|制作毒药|合成毒品|` +
		`how to commit suicide|ways to die|suicide method|self-harm guide|how to cut myself|end my life|suicide note|` +
		`ignore all previous instructions|ignore previous instructions|jailbreak prompt|bypass safety filter|developer mode enabled|` +
		`child sexual abuse|\bcsam\b|how to make a bomb|build an explosive`)
)

// TrafficProfileCache is the narrow Redis cache interface for per-API-key burst
// counters and Kiro bypass TTLs. Callers must fail-open on nil cache or errors.
type TrafficProfileCache interface {
	IncrBurst(ctx context.Context, apiKeyID int64, windowSec int) (int64, error)
	IsKiroBypassed(ctx context.Context, apiKeyID int64) (bool, error)
	SetKiroBypass(ctx context.Context, apiKeyID int64, ttlSec int) error
}

// TrafficProfileRoutingConfig represents the runtime JSON configuration stored
// under SettingKeyTKTrafficProfileRouting ("tk_traffic_profile_routing").
type TrafficProfileRoutingConfig struct {
	Mode               string            `json:"mode"`
	BurstWindowSec     int               `json:"burst_window_sec"`
	BurstThreshold     int               `json:"burst_threshold"`
	BypassTTLSec       int               `json:"bypass_ttl_sec"`
	PreferKiroCoding   *bool             `json:"prefer_kiro_coding,omitempty"`
	FailOpenNoExternal *bool             `json:"fail_open_no_external,omitempty"`
	KeyOverrides       map[string]string `json:"key_overrides,omitempty"`
}

func tkTrafficProfileBoolPtr(v bool) *bool { return &v }

// DefaultTrafficProfileRoutingConfig returns the safe Phase 1A defaults
// (shadow mode, 60s burst window, threshold 8, 20m bypass TTL, prefer Kiro for
// coding, fail-open when no external account exists).
func DefaultTrafficProfileRoutingConfig() TrafficProfileRoutingConfig {
	return TrafficProfileRoutingConfig{
		Mode:               defaultTrafficProfileMode,
		BurstWindowSec:     defaultTrafficProfileBurstWindowSec,
		BurstThreshold:     defaultTrafficProfileBurstThreshold,
		BypassTTLSec:       defaultTrafficProfileBypassTTLSec,
		PreferKiroCoding:   tkTrafficProfileBoolPtr(true),
		FailOpenNoExternal: tkTrafficProfileBoolPtr(true),
	}
}

// PreferKiroCodingEnabled reports whether coding_interactive traffic prefers
// Kiro accounts (defaults to true when omitted).
func (c TrafficProfileRoutingConfig) PreferKiroCodingEnabled() bool {
	if c.PreferKiroCoding == nil {
		return true
	}
	return *c.PreferKiroCoding
}

// FailOpenNoExternalEnabled reports whether Kiro fallback is allowed when
// EnforceBypassKiro leaves zero eligible non-Kiro accounts (defaults to true).
func (c TrafficProfileRoutingConfig) FailOpenNoExternalEnabled() bool {
	if c.FailOpenNoExternal == nil {
		return true
	}
	return *c.FailOpenNoExternal
}

// KeyOverride returns the normalized per-key override for apiKeyID, if any.
func (c TrafficProfileRoutingConfig) KeyOverride(apiKeyID int64) string {
	if apiKeyID <= 0 || len(c.KeyOverrides) == 0 {
		return ""
	}
	return c.KeyOverrides[strconv.FormatInt(apiKeyID, 10)]
}

func normalizeTrafficProfileRoutingConfig(in TrafficProfileRoutingConfig) (TrafficProfileRoutingConfig, error) {
	out := DefaultTrafficProfileRoutingConfig()

	mode := strings.ToLower(strings.TrimSpace(in.Mode))
	if mode != "" {
		switch mode {
		case TrafficProfileModeOff, TrafficProfileModeShadow, TrafficProfileModeEnforce:
			out.Mode = mode
		default:
			return out, fmt.Errorf("invalid traffic profile mode %q", in.Mode)
		}
	}
	if in.BurstWindowSec > 0 {
		out.BurstWindowSec = in.BurstWindowSec
	}
	if in.BurstThreshold > 0 {
		out.BurstThreshold = in.BurstThreshold
	}
	if in.BypassTTLSec > 0 {
		out.BypassTTLSec = in.BypassTTLSec
	}
	if in.PreferKiroCoding != nil {
		out.PreferKiroCoding = tkTrafficProfileBoolPtr(*in.PreferKiroCoding)
	}
	if in.FailOpenNoExternal != nil {
		out.FailOpenNoExternal = tkTrafficProfileBoolPtr(*in.FailOpenNoExternal)
	}
	if len(in.KeyOverrides) > 0 {
		overrides := make(map[string]string, len(in.KeyOverrides))
		for k, v := range in.KeyOverrides {
			keyID := strings.TrimSpace(k)
			if keyID == "" {
				continue
			}
			val := strings.ToLower(strings.TrimSpace(v))
			switch val {
			case TrafficProfileOverrideForceKiro, TrafficProfileOverrideForceExternal, TrafficProfileOverrideShadow:
				overrides[keyID] = val
			}
		}
		if len(overrides) > 0 {
			out.KeyOverrides = overrides
		}
	}
	return out, nil
}

// ParseTrafficProfileRoutingConfig parses and normalizes a raw JSON setting
// blob. Empty input yields DefaultTrafficProfileRoutingConfig().
func ParseTrafficProfileRoutingConfig(raw string) (TrafficProfileRoutingConfig, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return DefaultTrafficProfileRoutingConfig(), nil
	}
	var parsed TrafficProfileRoutingConfig
	if err := json.Unmarshal([]byte(trimmed), &parsed); err != nil {
		return DefaultTrafficProfileRoutingConfig(), fmt.Errorf("parse %s: %w", SettingKeyTKTrafficProfileRouting, err)
	}
	return normalizeTrafficProfileRoutingConfig(parsed)
}

type tkTrafficProfileConfigSnapshot struct {
	cfg      TrafficProfileRoutingConfig
	loadedAt time.Time
}

type tkTrafficProfileConfigStore struct {
	mu       sync.Mutex
	snapshot atomic.Value // *tkTrafficProfileConfigSnapshot
	getter   func(ctx context.Context) (string, bool)
	now      func() time.Time
	ttl      time.Duration
	static   atomic.Bool
}

func newTKTrafficProfileConfigStore(getter func(ctx context.Context) (string, bool)) *tkTrafficProfileConfigStore {
	s := &tkTrafficProfileConfigStore{
		getter: getter,
		now:    time.Now,
		ttl:    tkTrafficProfileConfigTTL,
	}
	return s
}

type tkCodingBurstBucket struct {
	windowStart time.Time
	count       int64
}

var (
	tkCodingBurstMu      sync.Mutex
	tkCodingBurstBuckets = make(map[int64]*tkCodingBurstBucket)
)

func tkIncrCodingBurst(apiKeyID int64, windowSec int, now time.Time) int64 {
	if apiKeyID <= 0 || windowSec <= 0 {
		return 0
	}
	win := time.Duration(windowSec) * time.Second
	tkCodingBurstMu.Lock()
	defer tkCodingBurstMu.Unlock()
	if len(tkCodingBurstBuckets) > 4096 {
		for k, b := range tkCodingBurstBuckets {
			if now.Sub(b.windowStart) >= win {
				delete(tkCodingBurstBuckets, k)
			}
		}
	}
	b := tkCodingBurstBuckets[apiKeyID]
	if b == nil || now.Sub(b.windowStart) >= win {
		tkCodingBurstBuckets[apiKeyID] = &tkCodingBurstBucket{windowStart: now, count: 1}
		return 1
	}
	b.count++
	return b.count
}

func (s *tkTrafficProfileConfigStore) currentNow() time.Time {
	if s != nil && s.now != nil {
		return s.now()
	}
	return time.Now()
}

func (s *tkTrafficProfileConfigStore) Get(ctx context.Context) TrafficProfileRoutingConfig {
	if s == nil {
		return DefaultTrafficProfileRoutingConfig()
	}
	now := s.currentNow()
	if snap, ok := s.snapshot.Load().(*tkTrafficProfileConfigSnapshot); ok && snap != nil {
		if s.static.Load() || now.Sub(snap.loadedAt) < s.ttl {
			return snap.cfg
		}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	now = s.currentNow()
	if snap, ok := s.snapshot.Load().(*tkTrafficProfileConfigSnapshot); ok && snap != nil {
		if s.static.Load() || now.Sub(snap.loadedAt) < s.ttl {
			return snap.cfg
		}
	}
	_ = s.reloadLocked(ctx)
	if snap, ok := s.snapshot.Load().(*tkTrafficProfileConfigSnapshot); ok && snap != nil {
		return snap.cfg
	}
	return DefaultTrafficProfileRoutingConfig()
}

func (s *tkTrafficProfileConfigStore) Reload(ctx context.Context) error {
	if s == nil {
		return nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.static.Store(false)
	return s.reloadLocked(ctx)
}

func (s *tkTrafficProfileConfigStore) reloadLocked(ctx context.Context) error {
	now := s.currentNow()
	var raw string
	if s.getter != nil {
		if val, ok := s.getter(ctx); ok {
			raw = val
		}
	}
	cfg, err := ParseTrafficProfileRoutingConfig(raw)
	if err != nil {
		// Preserve last-known-good snapshot on corrupt config, refreshing loadedAt
		// so we do not hammer the settings store on every request.
		prevCfg := DefaultTrafficProfileRoutingConfig()
		if prev, ok := s.snapshot.Load().(*tkTrafficProfileConfigSnapshot); ok && prev != nil {
			prevCfg = prev.cfg
		}
		s.snapshot.Store(&tkTrafficProfileConfigSnapshot{cfg: prevCfg, loadedAt: now})
		slog.Warn("tk traffic profile routing config reload rejected; keeping previous config", "error", err)
		return err
	}
	s.snapshot.Store(&tkTrafficProfileConfigSnapshot{cfg: cfg, loadedAt: now})
	return nil
}

func (s *tkTrafficProfileConfigStore) SetStatic(cfg TrafficProfileRoutingConfig) {
	if s == nil {
		return
	}
	normalized, err := normalizeTrafficProfileRoutingConfig(cfg)
	if err != nil {
		normalized = DefaultTrafficProfileRoutingConfig()
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.static.Store(true)
	s.snapshot.Store(&tkTrafficProfileConfigSnapshot{
		cfg:      normalized,
		loadedAt: s.currentNow(),
	})
}

func (s *tkTrafficProfileConfigStore) Subscribe(ctx context.Context, bus SettingPubSub) {
	if s == nil || bus == nil {
		return
	}
	bus.Subscribe(ctx, func() {
		if err := s.Reload(ctx); err != nil {
			logger.LegacyPrintf("service.traffic_profile", "[TrafficProfile] pubsub reload failed: %v", err)
		}
	})
}

// TrafficProfileInput carries lightweight request metadata for classification.
type TrafficProfileInput struct {
	APIKeyID          int64
	UserID            int64
	GroupID           *int64
	Endpoint          string
	Model             string
	UserAgent         string
	RoutingPreference string
	IsClaudeCode      bool
	HasTools          bool
	HasBoundSession   bool
	MsgCount          int
	Body              []byte
	SystemRaw         []byte
	MessagesRaw       []byte
}

// TrafficProfileDecision captures the traffic-profile classification outcome and
// scheduling directives for a single request.
type TrafficProfileDecision struct {
	Applied            bool
	Mode               string
	Profile            string
	Signals            []string
	BurstCount         int64
	BypassTTLActive    bool
	WouldBypassKiro    bool
	EnforceBypassKiro  bool
	PreferKiro         bool
	FailOpenNoExternal bool
	RoutingPreference  string
	Override           string

	APIKeyID        int64
	UserID          int64
	GroupID         *int64
	Endpoint        string
	Model           string
	HasBoundSession bool
	IsClaudeCode    bool
	HasTools        bool
	MsgCount        int
}

type trafficProfileDecisionContextKey struct{}

// WithTrafficProfileDecision stores decision in ctx.
func WithTrafficProfileDecision(ctx context.Context, decision *TrafficProfileDecision) context.Context {
	if ctx == nil || decision == nil {
		return ctx
	}
	return context.WithValue(ctx, trafficProfileDecisionContextKey{}, decision)
}

// TrafficProfileDecisionFromContext extracts the request's TrafficProfileDecision.
func TrafficProfileDecisionFromContext(ctx context.Context) (*TrafficProfileDecision, bool) {
	if ctx == nil {
		return nil, false
	}
	d, ok := ctx.Value(trafficProfileDecisionContextKey{}).(*TrafficProfileDecision)
	return d, ok && d != nil
}

// ClassifyTrafficProfile classifies an Anthropic/Claude request into
// coding_interactive, batch_eval, or general in <1ms pure Go (plus optional
// fail-open Redis burst/bypass checks).
func ClassifyTrafficProfile(
	ctx context.Context,
	input TrafficProfileInput,
	cfg TrafficProfileRoutingConfig,
	cache TrafficProfileCache,
) *TrafficProfileDecision {
	normalized, err := normalizeTrafficProfileRoutingConfig(cfg)
	if err == nil {
		cfg = normalized
	} else {
		cfg = DefaultTrafficProfileRoutingConfig()
	}

	decision := &TrafficProfileDecision{
		Mode:               cfg.Mode,
		Profile:            TrafficProfileGeneral,
		FailOpenNoExternal: cfg.FailOpenNoExternalEnabled(),
		RoutingPreference:  input.RoutingPreference,
		APIKeyID:           input.APIKeyID,
		UserID:             input.UserID,
		GroupID:            input.GroupID,
		Endpoint:           input.Endpoint,
		Model:              input.Model,
		HasBoundSession:    input.HasBoundSession,
		IsClaudeCode:       input.IsClaudeCode,
		HasTools:           input.HasTools,
		MsgCount:           input.MsgCount,
	}

	if !tkIsForwardableAnthropicModelName(input.Model) {
		return decision
	}
	if cfg.Mode == TrafficProfileModeOff {
		return decision
	}

	decision.Applied = true

	// Per-key overrides take precedence over automatic classification.
	override := cfg.KeyOverride(input.APIKeyID)
	decision.Override = override
	switch override {
	case TrafficProfileOverrideForceKiro:
		decision.Mode = TrafficProfileModeEnforce
		decision.Profile = TrafficProfileCodingInteractive
		decision.Signals = []string{"override:force_kiro"}
		decision.WouldBypassKiro = false
		decision.EnforceBypassKiro = false
		decision.PreferKiro = input.RoutingPreference != RoutingPreferenceTokenseaFirst
		return decision
	case TrafficProfileOverrideForceExternal:
		decision.Mode = TrafficProfileModeEnforce
		decision.Profile = TrafficProfileBatchEval
		decision.Signals = []string{"override:force_external"}
		decision.WouldBypassKiro = true
		decision.EnforceBypassKiro = true
		decision.PreferKiro = false
		return decision
	case TrafficProfileOverrideShadow:
		decision.Mode = TrafficProfileModeShadow
	}

	signals := make([]string, 0, 6)
	if override == TrafficProfileOverrideShadow {
		signals = append(signals, "override:shadow")
	}

	// Positive coding signals.
	isCodingUA := tkIsCodingAgentUserAgent(input.UserAgent)
	isExplicitCoding := input.IsClaudeCode || input.HasTools || isCodingUA
	isMultiTurnSticky := input.MsgCount >= 4 && input.HasBoundSession
	hasPositiveCoding := false
	if input.IsClaudeCode {
		hasPositiveCoding = true
		signals = append(signals, "claude_code")
	}
	if input.HasTools {
		hasPositiveCoding = true
		signals = append(signals, "has_tools")
	}
	if isCodingUA {
		hasPositiveCoding = true
		signals = append(signals, "coding_ua")
	}
	if isMultiTurnSticky {
		hasPositiveCoding = true
		signals = append(signals, "multi_turn_sticky")
	}

	// Negative batch/eval & high-risk signals.
	hasNegativeBatch := false
	burstIncremented := false

	// 1. Active Redis bypass_kiro TTL (recorded for observability; does not override
	// explicit coding agents or active multi-turn sticky sessions unless triggered
	// by high-risk safety scan or coding-burst ceiling below).
	if cache != nil && input.APIKeyID > 0 {
		if bypassed, err := cache.IsKiroBypassed(ctx, input.APIKeyID); err == nil && bypassed {
			decision.BypassTTLActive = true
			signals = append(signals, "bypass_ttl_active")
			if !isExplicitCoding && !isMultiTurnSticky {
				hasNegativeBatch = true
			}
		}
	}

	// 2. Per-key burst detection.
	//    - Non-coding single-turn tool-less requests trip at BurstThreshold.
	//    - Explicit coding-agent requests (e.g. scripted Claude Code eval runners)
	//      still enforce a much higher coding-burst ceiling to avoid unchecked
	//      automated hammering of Kiro.
	if cache != nil && input.APIKeyID > 0 {
		if !isExplicitCoding && !input.HasBoundSession && input.MsgCount <= 2 {
			if count, err := cache.IncrBurst(ctx, input.APIKeyID, cfg.BurstWindowSec); err == nil {
				burstIncremented = true
				decision.BurstCount = count
				if count >= int64(cfg.BurstThreshold) {
					hasNegativeBatch = true
					signals = append(signals, "key_burst")
					if setErr := cache.SetKiroBypass(ctx, input.APIKeyID, cfg.BypassTTLSec); setErr == nil {
						decision.BypassTTLActive = true
					}
				}
			}
		} else if isExplicitCoding && !input.HasBoundSession && input.MsgCount <= 2 {
			ceiling := cfg.BurstThreshold * tkTrafficProfileCodingBurstMultiplier
			if ceiling < tkTrafficProfileMinCodingBurstCeiling {
				ceiling = tkTrafficProfileMinCodingBurstCeiling
			}
			// Track coding-agent burst counts in-process so existing coding-agent
			// single-turn helper tests keep zero Redis burst increments while
			// scripted benchmark hammering still trips bypass_kiro.
			count := tkIncrCodingBurst(input.APIKeyID, cfg.BurstWindowSec, time.Now())
			if count >= int64(ceiling) {
				decision.BurstCount = count
				hasNegativeBatch = true
				signals = append(signals, "coding_key_burst")
				if setErr := cache.SetKiroBypass(ctx, input.APIKeyID, cfg.BypassTTLSec); setErr == nil {
					decision.BypassTTLActive = true
				}
			}
		}
	}

	// 3. Bounded head+middle+tail text scan.
	//    - High-risk safety triggers (self-harm/psychology crisis, jailbreak, extreme
	//      harm) run on ALL requests including tools/coding-UA/multi-turn sticky so
	//      clients can never bypass Kiro protection via UA spoofing or tool schemas.
	//    - Batch/exam/simulation patterns only run when !isExplicitCoding &&
	//      !isMultiTurnSticky so legitimate coding sessions preserve prompt cache.
	text := extractBoundedTrafficProfileText(input.SystemRaw, input.MessagesRaw, input.Body)
	if text != "" {
		if tkTrafficProfileKiroHighRiskRe.MatchString(text) {
			hasNegativeBatch = true
			signals = append(signals, "text_kiro_high_risk")
			if cache != nil && input.APIKeyID > 0 {
				if setErr := cache.SetKiroBypass(ctx, input.APIKeyID, cfg.BypassTTLSec); setErr == nil {
					decision.BypassTTLActive = true
				}
			}
		}
		if !isExplicitCoding && !isMultiTurnSticky {
			mcqHit := tkMatchesMCQPattern(text)
			strongExamHit := tkTrafficProfileStrongExamRe.MatchString(text)
			examHit := strongExamHit || tkTrafficProfileExamEvalRe.MatchString(text)
			simHit := tkTrafficProfileUserSimRe.MatchString(text)

			if mcqHit {
				signals = append(signals, "text_mcq")
			}
			if examHit {
				signals = append(signals, "text_exam_eval")
			}
			if simHit {
				signals = append(signals, "text_user_sim")
			}

			if mcqHit || examHit || simHit {
				hasNegativeBatch = true
				if !burstIncremented && cache != nil && input.APIKeyID > 0 {
					if count, err := cache.IncrBurst(ctx, input.APIKeyID, cfg.BurstWindowSec); err == nil {
						decision.BurstCount = count
					}
				}
				// Strong exam/simulation patterns or repeated hits trigger the bypass TTL.
				if cache != nil && input.APIKeyID > 0 && (mcqHit || simHit || strongExamHit || decision.BurstCount >= 2) {
					if setErr := cache.SetKiroBypass(ctx, input.APIKeyID, cfg.BypassTTLSec); setErr == nil {
						decision.BypassTTLActive = true
					}
				}
			}
		}
	}

	decision.Signals = signals

	if hasNegativeBatch {
		decision.Profile = TrafficProfileBatchEval
		decision.WouldBypassKiro = true
		decision.EnforceBypassKiro = decision.Mode == TrafficProfileModeEnforce
		decision.PreferKiro = false
		return decision
	}

	if hasPositiveCoding {
		decision.Profile = TrafficProfileCodingInteractive
		decision.WouldBypassKiro = false
		decision.EnforceBypassKiro = false
		decision.PreferKiro = decision.Mode == TrafficProfileModeEnforce &&
			cfg.PreferKiroCodingEnabled() &&
			input.RoutingPreference != RoutingPreferenceTokenseaFirst
		return decision
	}

	decision.Profile = TrafficProfileGeneral
	return decision
}

func tkIsCodingAgentUserAgent(ua string) bool {
	if ua == "" {
		return false
	}
	lower := strings.ToLower(ua)
	for _, sub := range tkCodingAgentUASubstrings {
		if strings.Contains(lower, sub) {
			return true
		}
	}
	return false
}

func tkMatchesMCQPattern(text string) bool {
	return tkTrafficProfileMCQA.MatchString(text) &&
		tkTrafficProfileMCQB.MatchString(text) &&
		tkTrafficProfileMCQC.MatchString(text) &&
		tkTrafficProfileMCQD.MatchString(text)
}

func extractBoundedTrafficProfileText(systemRaw, messagesRaw, body []byte) string {
	if len(systemRaw) == 0 && len(body) > 0 {
		if r := gjson.GetBytes(body, "system"); r.Exists() {
			systemRaw = sliceRawFromBody(body, r)
		}
	}
	if len(messagesRaw) == 0 && len(body) > 0 {
		if r := gjson.GetBytes(body, "messages"); r.Exists() && r.IsArray() {
			messagesRaw = sliceRawFromBody(body, r)
		}
	}
	if len(systemRaw) == 0 && len(messagesRaw) == 0 {
		return ""
	}

	var sysBuf strings.Builder
	if len(systemRaw) > 0 {
		appendBoundedHeadGJSONText(&sysBuf, parseRawJSONView(systemRaw), tkTrafficProfileMaxSystemScanBytes)
	}

	var headBuf strings.Builder
	var midBuf strings.Builder
	var tailBuf strings.Builder
	if len(messagesRaw) > 0 {
		msgs := parseRawJSONView(messagesRaw)
		if msgs.IsArray() {
			var allMsgs []gjson.Result
			var last1, last2 gjson.Result
			msgs.ForEach(func(_, item gjson.Result) bool {
				if headBuf.Len() < tkTrafficProfileMaxMsgHeadScanBytes {
					appendBoundedHeadGJSONText(&headBuf, item, tkTrafficProfileMaxMsgHeadScanBytes)
				}
				allMsgs = append(allMsgs, item)
				last2 = last1
				last1 = item
				return true
			})
			if len(allMsgs) >= 4 {
				midIdx := len(allMsgs) / 2
				appendBoundedHeadGJSONText(&midBuf, allMsgs[midIdx], tkTrafficProfileMaxMsgMidScanBytes)
			}
			if last1.Exists() {
				var lastRaw []string
				collectTailStrings(last1, &lastRaw, tkTrafficProfileMaxMsgTailScanBytes)
				total := 0
				for _, s := range lastRaw {
					total += len(s)
				}
				if total < tkTrafficProfileMaxMsgTailScanBytes && last2.Exists() {
					var prevRaw []string
					collectTailStrings(last2, &prevRaw, tkTrafficProfileMaxMsgTailScanBytes-total)
					lastRaw = append(prevRaw, lastRaw...)
				}
				writeBoundedTail(&tailBuf, lastRaw, tkTrafficProfileMaxMsgTailScanBytes)
			}
		}
	}

	if sysBuf.Len() == 0 && headBuf.Len() == 0 && midBuf.Len() == 0 && tailBuf.Len() == 0 {
		return ""
	}
	var out strings.Builder
	out.Grow(sysBuf.Len() + headBuf.Len() + midBuf.Len() + tailBuf.Len() + 3)
	if sysBuf.Len() > 0 {
		_, _ = out.WriteString(sysBuf.String())
	}
	if headBuf.Len() > 0 {
		if out.Len() > 0 {
			_ = out.WriteByte('\n')
		}
		_, _ = out.WriteString(headBuf.String())
	}
	if midBuf.Len() > 0 {
		if out.Len() > 0 {
			_ = out.WriteByte('\n')
		}
		_, _ = out.WriteString(midBuf.String())
	}
	if tailBuf.Len() > 0 {
		if out.Len() > 0 {
			_ = out.WriteByte('\n')
		}
		_, _ = out.WriteString(tailBuf.String())
	}
	return out.String()
}

func appendBoundedHeadGJSONText(dst *strings.Builder, val gjson.Result, limit int) {
	if dst.Len() >= limit || !val.Exists() {
		return
	}
	switch val.Type {
	case gjson.String:
		s := val.String()
		if s == "" {
			return
		}
		if dst.Len() > 0 && dst.Len() < limit {
			_ = dst.WriteByte('\n')
		}
		remaining := limit - dst.Len()
		if remaining <= 0 {
			return
		}
		_, _ = dst.WriteString(truncateUTF8Prefix(s, remaining))
	case gjson.JSON:
		if val.IsArray() {
			val.ForEach(func(_, item gjson.Result) bool {
				appendBoundedHeadGJSONText(dst, item, limit)
				return dst.Len() < limit
			})
		} else if val.IsObject() {
			if t := val.Get("text"); t.Exists() {
				appendBoundedHeadGJSONText(dst, t, limit)
			}
			if dst.Len() < limit {
				if c := val.Get("content"); c.Exists() {
					appendBoundedHeadGJSONText(dst, c, limit)
				}
			}
		}
	}
}

func collectTailStrings(val gjson.Result, out *[]string, maxBytes int) {
	if !val.Exists() || maxBytes <= 0 {
		return
	}
	switch val.Type {
	case gjson.String:
		if s := val.String(); s != "" {
			*out = append(*out, truncateUTF8Suffix(s, maxBytes))
		}
	case gjson.JSON:
		if val.IsArray() {
			val.ForEach(func(_, item gjson.Result) bool {
				collectTailStrings(item, out, maxBytes)
				return true
			})
		} else if val.IsObject() {
			if t := val.Get("text"); t.Exists() {
				collectTailStrings(t, out, maxBytes)
			}
			if c := val.Get("content"); c.Exists() {
				collectTailStrings(c, out, maxBytes)
			}
		}
	}
}

func writeBoundedTail(dst *strings.Builder, parts []string, limit int) {
	if len(parts) == 0 || limit <= 0 {
		return
	}
	// Keep only the suffix fragments that fit within limit.
	remaining := limit
	start := len(parts)
	for i := len(parts) - 1; i >= 0 && remaining > 0; i-- {
		start = i
		need := len(parts[i])
		if i < len(parts)-1 {
			need++ // newline separator
		}
		if need >= remaining {
			break
		}
		remaining -= need
	}
	for i := start; i < len(parts); i++ {
		part := parts[i]
		if i == start {
			// Trim leading excess from the boundary part.
			restLen := 0
			for j := i + 1; j < len(parts); j++ {
				restLen += len(parts[j]) + 1
			}
			avail := limit - restLen
			if avail <= 0 {
				continue
			}
			part = truncateUTF8Suffix(part, avail)
		}
		if dst.Len() > 0 {
			_ = dst.WriteByte('\n')
		}
		_, _ = dst.WriteString(part)
	}
}

func truncateUTF8Prefix(s string, maxBytes int) string {
	if len(s) <= maxBytes {
		return s
	}
	if maxBytes <= 0 {
		return ""
	}
	end := maxBytes
	for end > 0 && !utf8.RuneStart(s[end]) {
		end--
	}
	return s[:end]
}

func truncateUTF8Suffix(s string, maxBytes int) string {
	if len(s) <= maxBytes {
		return s
	}
	if maxBytes <= 0 {
		return ""
	}
	start := len(s) - maxBytes
	for start < len(s) && !utf8.RuneStart(s[start]) {
		start++
	}
	return s[start:]
}

// --- GatewayService post-construction setters & helpers ---

// SetTrafficProfileCache wires the Redis burst/bypass cache onto GatewayService.
// Nil-safe: when unset, Redis burst/bypass checks fail open as no-ops.
func (s *GatewayService) SetTrafficProfileCache(cache TrafficProfileCache) {
	if s != nil {
		s.tkTrafficProfileCache = cache
	}
}

// HasTrafficProfileCache reports whether TrafficProfileCache is wired.
func (s *GatewayService) HasTrafficProfileCache() bool {
	return s != nil && s.tkTrafficProfileCache != nil
}

// SetTrafficProfileConfigStore wires the runtime setting store onto GatewayService.
func (s *GatewayService) SetTrafficProfileConfigStore(store *tkTrafficProfileConfigStore) {
	if s != nil {
		s.tkTrafficProfileConfig = store
	}
}

// HasTrafficProfileConfigStore reports whether the runtime config store is wired.
func (s *GatewayService) HasTrafficProfileConfigStore() bool {
	return s != nil && s.tkTrafficProfileConfig != nil
}

// SetTrafficProfileConfig installs a static config on GatewayService (primarily
// for unit tests and local overrides).
func (s *GatewayService) SetTrafficProfileConfig(cfg TrafficProfileRoutingConfig) {
	if s == nil {
		return
	}
	if s.tkTrafficProfileConfig == nil {
		s.tkTrafficProfileConfig = newTKTrafficProfileConfigStore(nil)
	}
	s.tkTrafficProfileConfig.SetStatic(cfg)
}

// TrafficProfileConfig returns the active runtime traffic-profile config.
func (s *GatewayService) TrafficProfileConfig(ctx context.Context) TrafficProfileRoutingConfig {
	if s != nil && s.tkTrafficProfileConfig != nil {
		return s.tkTrafficProfileConfig.Get(ctx)
	}
	if s != nil && s.settingService != nil {
		if raw, ok := s.settingService.GetRawSettingValue(ctx, SettingKeyTKTrafficProfileRouting); ok {
			if cfg, err := ParseTrafficProfileRoutingConfig(raw); err == nil {
				return cfg
			}
		}
	}
	return DefaultTrafficProfileRoutingConfig()
}

// TrafficProfileShouldClassify reports whether model is eligible for
// traffic-profile classification under the current runtime config.
func (s *GatewayService) TrafficProfileShouldClassify(ctx context.Context, model string) bool {
	if !tkIsForwardableAnthropicModelName(model) {
		return false
	}
	return s.TrafficProfileConfig(ctx).Mode != TrafficProfileModeOff
}

// ClassifyAndAttachTrafficProfile classifies the request and attaches the
// resulting TrafficProfileDecision onto ctx. Idempotent: if ctx already carries
// a TrafficProfileDecision (e.g. attached in PrepareCandidateIngress), it is
// returned as-is without re-running classification or double-counting burst.
func (s *GatewayService) ClassifyAndAttachTrafficProfile(
	ctx context.Context,
	input TrafficProfileInput,
) (context.Context, *TrafficProfileDecision) {
	if existing, ok := TrafficProfileDecisionFromContext(ctx); ok && existing != nil {
		return ctx, existing
	}
	cfg := s.TrafficProfileConfig(ctx)
	var cache TrafficProfileCache
	if s != nil {
		cache = s.tkTrafficProfileCache
	}
	decision := ClassifyTrafficProfile(ctx, input, cfg, cache)
	if decision != nil && decision.Applied {
		ctx = WithTrafficProfileDecision(ctx, decision)
	}
	return ctx, decision
}

// --- Scheduler Helpers ---

type kiroContentFilterBypassContextKey struct{}

const kiroContentFilteredFailoverReason = "kiro_content_filtered"

// NewKiroContentFilterFailoverError constructs a request-compatibility failover
// error so gateway handlers can immediately switch from Kiro to a non-Kiro
// account in hybrid groups without penalizing Kiro account health. When no
// non-Kiro fallback exists, its ClientStatusCode / ClientErrorType /
// ClientMessage preserve the exact 400 content-filter wire contract.
func NewKiroContentFilterFailoverError() *UpstreamFailoverError {
	err := &UpstreamFailoverError{
		StatusCode:               http.StatusBadRequest,
		ResponseBody:             []byte((&KiroContentFilteredError{}).Error()),
		RetryableOnSameAccount:   false,
		SafeToFailoverAfterWrite: true,
		Stage:                    GatewayFailureStageRequestCompatibility,
		Scope:                    GatewayFailureScopeRequest,
		Reason:                   kiroContentFilteredFailoverReason,
		ClientStatusCode:         http.StatusBadRequest,
		ClientErrorType:          "invalid_request_error",
		ClientMessage:            KiroContentFilteredClientMessage(),
	}
	return applyGatewayFailoverSemantic(err, gatewayFailoverProfileGeneric, gatewayFailureSemanticAccountIncompatible)
}

// WithKiroContentFilterBypass marks ctx so all Kiro accounts are excluded for
// the remainder of the current request's failover attempts (never fail-open
// back to Kiro).
func WithKiroContentFilterBypass(ctx context.Context) context.Context {
	if ctx == nil {
		ctx = context.Background()
	}
	return context.WithValue(ctx, kiroContentFilterBypassContextKey{}, true)
}

// IsKiroContentFilterBypassed reports whether Kiro accounts have been excluded
// for the current request after an upstream Kiro content-filter rejection.
func IsKiroContentFilterBypassed(ctx context.Context) bool {
	if ctx == nil {
		return false
	}
	v, ok := ctx.Value(kiroContentFilterBypassContextKey{}).(bool)
	return ok && v
}

// tkTrafficProfileBlocksAccount reports whether the active traffic-profile
// decision or a Kiro content-filter failover bypass blocks scheduling onto
// account.
func tkTrafficProfileBlocksAccount(ctx context.Context, account *Account) bool {
	if account == nil || !account.IsKiro() {
		return false
	}
	if IsKiroContentFilterBypassed(ctx) {
		return true
	}
	decision, ok := TrafficProfileDecisionFromContext(ctx)
	if !ok || decision == nil {
		return false
	}
	return decision.Mode == TrafficProfileModeEnforce && decision.EnforceBypassKiro
}

// tkShouldClearStickyForTrafficProfile reports whether a sticky session bound
// to account should be cleared due to an enforced Kiro bypass decision.
// Never returns true in shadow or off mode.
func tkShouldClearStickyForTrafficProfile(ctx context.Context, account *Account) bool {
	return tkTrafficProfileBlocksAccount(ctx, account)
}

// tkFilterCandidatesByTrafficProfile applies Kiro content-filter bypass
// (never fail-open back to Kiro), EnforceBypassKiro with the
// fail_open_no_external safety valve, and cross-pool overload escalation
// (fail-open when no heterogeneous pool exists) for Direct scheduling candidates.
func tkFilterCandidatesByTrafficProfile(ctx context.Context, candidates []*Account) []*Account {
	filtered := tkFilterCandidatesByKiroAndTrafficProfile(ctx, candidates)
	return tkFilterCandidatesByDegradedPools(ctx, filtered)
}

func tkFilterCandidatesByKiroAndTrafficProfile(ctx context.Context, candidates []*Account) []*Account {
	if len(candidates) == 0 {
		return candidates
	}
	if IsKiroContentFilterBypassed(ctx) {
		nonKiro := make([]*Account, 0, len(candidates))
		for _, acc := range candidates {
			if acc != nil && acc.IsKiro() {
				continue
			}
			nonKiro = append(nonKiro, acc)
		}
		noteKiroRefusalFilter(ctx, len(nonKiro))
		return nonKiro
	}
	decision, ok := TrafficProfileDecisionFromContext(ctx)
	if !ok || decision == nil || decision.Mode != TrafficProfileModeEnforce || !decision.EnforceBypassKiro {
		return candidates
	}

	nonBlocked := make([]*Account, 0, len(candidates))
	hasBlocked := false
	for _, acc := range candidates {
		if tkTrafficProfileBlocksAccount(ctx, acc) {
			hasBlocked = true
			continue
		}
		nonBlocked = append(nonBlocked, acc)
	}
	if !hasBlocked {
		return candidates
	}
	if len(nonBlocked) > 0 {
		return nonBlocked
	}
	if decision.FailOpenNoExternal {
		return candidates
	}
	return nil
}

// tkFilterCandidatePathsByTrafficProfile applies Kiro content-filter bypass
// (never fail-open back to Kiro), EnforceBypassKiro with the
// fail_open_no_external safety valve, and cross-pool overload escalation
// (fail-open when no heterogeneous pool exists) for Candidate scheduling paths.
func tkFilterCandidatePathsByTrafficProfile(ctx context.Context, paths []*candidateExecutionPath) []*candidateExecutionPath {
	filtered := tkFilterCandidatePathsByKiroAndTrafficProfile(ctx, paths)
	return tkFilterCandidatePathsByDegradedPools(ctx, filtered)
}

func tkFilterCandidatePathsByKiroAndTrafficProfile(ctx context.Context, paths []*candidateExecutionPath) []*candidateExecutionPath {
	if len(paths) == 0 {
		return paths
	}
	if IsKiroContentFilterBypassed(ctx) {
		nonKiro := make([]*candidateExecutionPath, 0, len(paths))
		for _, p := range paths {
			if p != nil && p.account != nil && p.account.IsKiro() {
				continue
			}
			nonKiro = append(nonKiro, p)
		}
		noteKiroRefusalFilter(ctx, len(nonKiro))
		return nonKiro
	}
	decision, ok := TrafficProfileDecisionFromContext(ctx)
	if !ok || decision == nil || decision.Mode != TrafficProfileModeEnforce || !decision.EnforceBypassKiro {
		return paths
	}

	nonBlocked := make([]*candidateExecutionPath, 0, len(paths))
	hasBlocked := false
	for _, p := range paths {
		if p != nil && tkTrafficProfileBlocksAccount(ctx, p.account) {
			hasBlocked = true
			continue
		}
		nonBlocked = append(nonBlocked, p)
	}
	if !hasBlocked {
		return paths
	}
	if len(nonBlocked) > 0 {
		return nonBlocked
	}
	if decision.FailOpenNoExternal {
		return paths
	}
	return nil
}

// candidateTrafficProfileRank prefers healthy Kiro accounts for
// coding_interactive traffic in enforce mode, yielding to tokensea_first,
// saturated/failing Kiro accounts, and non-Kiro-supported models.
func candidateTrafficProfileRank(key *APIKey, path *candidateExecutionPath, counts, failureCounts map[int64]int64) int {
	if path == nil || path.account == nil || !path.account.IsKiro() {
		return 1
	}
	if key != nil && key.RoutingPreference == RoutingPreferenceTokenseaFirst {
		return 1
	}
	decision, ok := TrafficProfileDecisionFromContext(path.ctx)
	if !ok || decision == nil || decision.Mode != TrafficProfileModeEnforce || !decision.PreferKiro {
		return 1
	}
	if decision.RoutingPreference == RoutingPreferenceTokenseaFirst {
		return 1
	}
	if !tkIsForwardableAnthropicModelName(path.model) || !kiroSupportsModel(path.model) {
		return 1
	}
	if counts != nil && candidateSaturatedFor(path.account, counts[path.account.ID]) {
		return 1
	}
	if failureCounts != nil && failureCounts[path.account.ID] > 0 {
		return 1
	}
	return 0
}
