package service

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"math"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/engine/protocolrouter"
	"github.com/Wei-Shaw/sub2api/internal/pkg/ip"
	"github.com/Wei-Shaw/sub2api/internal/pkg/logger"
	"github.com/gin-gonic/gin"
	"github.com/tidwall/gjson"
)

const (
	// Virtual model identifiers for TokenKey Smart Auto-Router.
	TKAutoRouteModelGeneral = "tokenkey/auto"
	TKAutoRouteModelCode    = "tokenkey/auto-code"
	TKAutoRouteModelQuality = "tokenkey/auto-quality"
	TKAutoRouteModelEco     = "tokenkey/auto-eco"

	// Normalized auto-route modes.
	TKAutoRouteModeAuto        = "auto"
	TKAutoRouteModeAutoCode    = "auto-code"
	TKAutoRouteModeAutoQuality = "auto-quality"
	TKAutoRouteModeAutoEco     = "auto-eco"

	// Classification tiers (plus sticky lock tier).
	TKAutoRouteTierSimple  = "simple"
	TKAutoRouteTierMedium  = "medium"
	TKAutoRouteTierComplex = "complex"
	TKAutoRouteTierSticky  = "sticky"

	// Transparent client response headers.
	TKAutoRouteHeaderRoutedModel = "X-TokenKey-Routed-Model"
	TKAutoRouteHeaderRouteMode   = "X-TokenKey-Route-Mode"
	TKAutoRouteHeaderRouteTier   = "X-TokenKey-Route-Tier"
	TKAutoRouteHeaderRouteReason = "X-TokenKey-Route-Reason"
	TKAutoRouteHeaderEstSavedUSD = "X-TokenKey-Est-Saved-USD"
	TKAutoRouteHeaderEscalated   = "X-TokenKey-Route-Escalated"
	TKAutoRouteHeaderClassifier  = "X-TokenKey-Route-Classifier"

	defaultTKAutoStickyTTLSec          = 900 // 15 minutes
	defaultTKAutoRapidRetryTTLSec      = 90
	defaultTKAutoStickyMinMessages     = 3
	defaultTKAutoStickyMinPromptChars  = 8000
	defaultTKAutoMinHealthScore        = 0.6
	defaultTKAutoMaxTTFTMs             = 8000.0
	defaultTKAutoBaselinePricePer1MUSD = 15.0

	tkAutoStickyEscalatedPrefix     = "escalated:"
	tkAutoRoutingConfigTTL          = 60 * time.Second
	tkAutoScanMaxSystemBytes        = 1536
	tkAutoScanMaxMsgHeadBytes       = 1536
	tkAutoScanMaxMsgTailBytes       = 2560
	tkAutoFallbackHashMaxInputBytes = 2048
)

// ErrTKAutoRoutingDenied is returned when auto-routing is disabled or the caller
// is not in the configured internal allowlist. Middleware maps this to a generic
// 400 invalid_request_error without leaking internal config.
var ErrTKAutoRoutingDenied = errors.New("tk auto routing denied")

var (
	tkAutoExtraCodingUASubstrings = []string{
		"codex",
		"windsurf",
		"zed",
		"copilot",
		"continue",
	}

	// Compiled linear-time RE2 patterns executed ONLY on bounded text slices (<4.5KB).
	tkAutoCodeMarkerRe = regexp.MustCompile("(?i)" +
		"```|" +
		`diff --git |^\+\+\+ b/|^@@ -\d+|` +
		`Traceback \(most recent call last\)|goroutine \d+ \[|panic:|NullPointerException|TypeError:|SyntaxError:|` +
		`\b(?:func |class |interface |async def |def |import |SELECT .+ FROM |CREATE TABLE |package [a-z_][a-z0-9_]*)\b`)

	tkAutoComplexKeywordRe = regexp.MustCompile(`(?i)` +
		`\b(?:architecture|system design|distributed|consensus|concurrency|race condition|deadlock|` +
		`proof|theorem|prove that|derive|mathematical|algorithm|time complexity|optimize|bottleneck|` +
		`root cause|postmortem|security audit|vulnerability|threat model|refactor|migration plan|` +
		`trade-?offs?|rfc|design doc|end-to-end design|multi-step)\b|` +
		`架构设计|系统设计|分布式|并发|竞态|死锁|根因分析|故障排查|安全审计|重构方案|迁移方案|数学证明|推导过程|算法优化|深度分析|性能优化`)

	tkAutoSimpleKeywordRe = regexp.MustCompile(`(?i)` +
		`\b(?:translate|translation|summarize|summary|tl;?dr|commit message|git commit|` +
		`lint|format|typo|grammar|proofread|rephrase|paraphrase|explain briefly|short explanation|` +
		`what is|who is|define |hello|hi there|one-?liner)\b|` +
		`翻译|总结|摘要|润色|错别字|语法检查|简短解释|简要说明|生成\s*commit|提交信息|格式化`)

	tkAutoToolErrorOutputRe = regexp.MustCompile(`(?i)` +
		`\b(?:exit code [1-9]\d*|exit status [1-9]\d*|compilation failed|build failed|tests? failed)\b|` +
		`Traceback \(most recent call last\)|^FAIL\s+\S+|--- FAIL:|panic:|SyntaxError:|TypeError:|ReferenceError:|error TS\d+:`)

	tkAutoUserCorrectionRe = regexp.MustCompile(`(?i)` +
		`\b(?:that'?s wrong|still failing|still broken|doesn'?t work|didn'?t work|does not compile|tests? failed|try again|still getting (?:an? )?error|wrong answer|not working)\b|` +
		`不对|回答错误|还是报错|依然报错|还是不行|没解决|重新写|重写一下|编译不过|测试没过|跑不通`)
)

// ParseTKAutoRouteMode parses a requested model name and returns the normalized
// auto-route mode ("auto", "auto-code", "auto-quality", or "auto-eco") when it
// matches a virtual auto model.
func ParseTKAutoRouteMode(model string) (string, bool) {
	switch strings.ToLower(strings.TrimSpace(model)) {
	case TKAutoRouteModelGeneral:
		return TKAutoRouteModeAuto, true
	case TKAutoRouteModelCode:
		return TKAutoRouteModeAutoCode, true
	case TKAutoRouteModelQuality:
		return TKAutoRouteModeAutoQuality, true
	case TKAutoRouteModelEco:
		return TKAutoRouteModeAutoEco, true
	default:
		return "", false
	}
}

// IsTKAutoRouteModel reports whether model is a TokenKey virtual auto-router model.
func IsTKAutoRouteModel(model string) bool {
	_, ok := ParseTKAutoRouteMode(model)
	return ok
}

// AutoRoutingStickyCache stores short-lived session -> concrete-model sticky
// bindings for Layer 0 cache-aware sticky guard. Callers must fail-open on nil
// cache or Redis errors.
type AutoRoutingStickyCache interface {
	GetStickyModel(ctx context.Context, sessionKey string) (string, error)
	SetStickyModel(ctx context.Context, sessionKey string, model string, ttlSec int) error
}

// AutoRoutingPromptDigestCache is an optional extension implemented by Redis
// sticky caches to detect rapid prompt retries/regenerations without breaking
// minimal AutoRoutingStickyCache mocks.
type AutoRoutingPromptDigestCache interface {
	CheckAndRecordPromptDigest(ctx context.Context, sessionKey, digest string, ttlSec int) (bool, error)
}

// TKAutoModelHealth represents Observatory 5-dimension health overrides pushed
// via SettingKeyTKAutoRouting so degraded or slow models are bypassed instantly.
type TKAutoModelHealth struct {
	Score    *float64 `json:"score,omitempty"`
	TTFTMs   *float64 `json:"ttft_ms,omitempty"`
	Disabled bool     `json:"disabled,omitempty"`
	MinScore *float64 `json:"min_score,omitempty"`
}

// TKAutoRouteTierModels holds ordered concrete model candidates per complexity tier.
type TKAutoRouteTierModels struct {
	Simple  []string `json:"simple,omitempty"`
	Medium  []string `json:"medium,omitempty"`
	Complex []string `json:"complex,omitempty"`
}

// TKAutoRoutingConfig is the runtime JSON configuration stored under
// SettingKeyTKAutoRouting ("tk_auto_routing"). Fail-closed by default.
type TKAutoRoutingConfig struct {
	Enabled                 bool                             `json:"enabled"`
	AllowedUserIDs          []int64                          `json:"allowed_user_ids,omitempty"`
	AllowedAPIKeyIDs        []int64                          `json:"allowed_api_key_ids,omitempty"`
	StickyTTLSec            int                              `json:"sticky_ttl_sec,omitempty"`
	StickyMinMessages       int                              `json:"sticky_min_messages,omitempty"`
	StickyMinPromptChars    int                              `json:"sticky_min_prompt_chars,omitempty"`
	DefaultMinHealthScore   *float64                         `json:"default_min_health_score,omitempty"`
	MaxTTFTMs               *float64                         `json:"max_ttft_ms,omitempty"`
	BaselineModel           string                           `json:"baseline_model,omitempty"`
	BaselineModelPricePer1M *float64                         `json:"baseline_model_price_per_1m,omitempty"`
	RoutingFeeMode          string                           `json:"routing_fee_mode,omitempty"`
	RoutingFeePct           float64                          `json:"routing_fee_pct,omitempty"`
	Modes                   map[string]TKAutoRouteTierModels `json:"modes,omitempty"`
	HealthOverrides         map[string]TKAutoModelHealth     `json:"health_overrides,omitempty"`
	HarnessWeights          map[string]map[string]float64    `json:"harness_weights,omitempty"`
	SingleTurnAutoRescue    bool                             `json:"single_turn_auto_rescue,omitempty"`
	Layer2                  *TKAutoLayer2Config              `json:"layer2,omitempty"`
}

func tkAutoFloat64Ptr(v float64) *float64 { return &v }

// DefaultTKAutoRoutingConfig returns the safe internal-only fail-closed defaults.
func DefaultTKAutoRoutingConfig() TKAutoRoutingConfig {
	return TKAutoRoutingConfig{
		Enabled:                 false,
		StickyTTLSec:            defaultTKAutoStickyTTLSec,
		StickyMinMessages:       defaultTKAutoStickyMinMessages,
		StickyMinPromptChars:    defaultTKAutoStickyMinPromptChars,
		DefaultMinHealthScore:   tkAutoFloat64Ptr(defaultTKAutoMinHealthScore),
		MaxTTFTMs:               tkAutoFloat64Ptr(defaultTKAutoMaxTTFTMs),
		BaselineModel:           DefaultTKAutoBaselineModel,
		BaselineModelPricePer1M: tkAutoFloat64Ptr(defaultTKAutoBaselinePricePer1MUSD),
		RoutingFeeMode:          TKAutoRoutingFeeModeZeroMarkup,
		Modes: map[string]TKAutoRouteTierModels{
			TKAutoRouteModeAuto: {
				Simple:  []string{"deepseek-v4.1-flash", "glm-5.3-flash", "gpt-6-luna"},
				Medium:  []string{"claude-sonnet-5-5", "gpt-6.1-sol", "kimi-k3"},
				Complex: []string{"claude-opus-5-5", "gpt-6.2-astra", "claude-sonnet-5-5"},
			},
			TKAutoRouteModeAutoCode: {
				Simple:  []string{"deepseek-v4.1-flash", "glm-5.3-flash", "gpt-6-luna"},
				Medium:  []string{"claude-sonnet-5-5", "gpt-6.1-sol", "claude-opus-5-5"},
				Complex: []string{"claude-opus-5-5", "claude-sonnet-5-5", "gpt-6.1-sol"},
			},
			TKAutoRouteModeAutoQuality: {
				Simple:  []string{"claude-sonnet-5-5", "gpt-6.1-sol", "claude-opus-5-5"},
				Medium:  []string{"claude-opus-5-5", "gpt-6.2-astra", "claude-sonnet-5-5"},
				Complex: []string{"claude-opus-5-5", "gpt-6.2-astra", "claude-sonnet-5-5"},
			},
			TKAutoRouteModeAutoEco: {
				Simple:  []string{"glm-5.3-flash", "deepseek-v4.1-flash", "doubao-seed-2.1-pro"},
				Medium:  []string{"deepseek-v4-pro", "qwen4-max", "kimi-k3", "glm-5.3"},
				Complex: []string{"kimi-k3.1-pro", "claude-sonnet-5-5", "gpt-6.1-sol"},
			},
		},
	}
}

// AllowsCaller reports whether (userID, apiKeyID) is authorized to resolve
// tokenkey/auto* virtual models. Fail-closed when Enabled is false; when either
// allowlist is non-empty, only matching internal callers are admitted.
func (c TKAutoRoutingConfig) AllowsCaller(userID, apiKeyID int64) bool {
	if !c.Enabled {
		return false
	}
	if len(c.AllowedUserIDs) == 0 && len(c.AllowedAPIKeyIDs) == 0 {
		return true
	}
	if userID > 0 {
		for _, id := range c.AllowedUserIDs {
			if id == userID {
				return true
			}
		}
	}
	if apiKeyID > 0 {
		for _, id := range c.AllowedAPIKeyIDs {
			if id == apiKeyID {
				return true
			}
		}
	}
	return false
}

func (c TKAutoRoutingConfig) minHealthScore() float64 {
	if c.DefaultMinHealthScore == nil {
		return defaultTKAutoMinHealthScore
	}
	return *c.DefaultMinHealthScore
}

func (c TKAutoRoutingConfig) maxTTFTMs() float64 {
	if c.MaxTTFTMs == nil {
		return defaultTKAutoMaxTTFTMs
	}
	return *c.MaxTTFTMs
}

func (c TKAutoRoutingConfig) baselinePricePer1M() float64 {
	if c.BaselineModelPricePer1M == nil {
		return defaultTKAutoBaselinePricePer1MUSD
	}
	return *c.BaselineModelPricePer1M
}

func (c TKAutoRoutingConfig) baselineModel() string {
	if trimmed := strings.TrimSpace(c.BaselineModel); trimmed != "" && !IsTKAutoRouteModel(trimmed) {
		return trimmed
	}
	return DefaultTKAutoBaselineModel
}

func cleanModelCandidates(models []string) []string {
	if len(models) == 0 {
		return nil
	}
	out := make([]string, 0, len(models))
	seen := make(map[string]struct{}, len(models))
	for _, m := range models {
		trimmed := strings.TrimSpace(m)
		if trimmed == "" || IsTKAutoRouteModel(trimmed) {
			continue
		}
		key := strings.ToLower(trimmed)
		if _, dup := seen[key]; dup {
			continue
		}
		seen[key] = struct{}{}
		out = append(out, trimmed)
	}
	return out
}

func dedupPositiveInt64(in []int64) []int64 {
	if len(in) == 0 {
		return nil
	}
	out := make([]int64, 0, len(in))
	seen := make(map[int64]struct{}, len(in))
	for _, id := range in {
		if id <= 0 {
			continue
		}
		if _, dup := seen[id]; dup {
			continue
		}
		seen[id] = struct{}{}
		out = append(out, id)
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

func normalizeTKAutoRoutingConfig(in TKAutoRoutingConfig) TKAutoRoutingConfig {
	out := DefaultTKAutoRoutingConfig()
	out.Enabled = in.Enabled
	out.SingleTurnAutoRescue = in.SingleTurnAutoRescue
	out.AllowedUserIDs = dedupPositiveInt64(in.AllowedUserIDs)
	out.AllowedAPIKeyIDs = dedupPositiveInt64(in.AllowedAPIKeyIDs)

	if in.StickyTTLSec > 0 {
		out.StickyTTLSec = in.StickyTTLSec
	}
	if in.StickyMinMessages > 0 {
		out.StickyMinMessages = in.StickyMinMessages
	}
	if in.StickyMinPromptChars > 0 {
		out.StickyMinPromptChars = in.StickyMinPromptChars
	}
	if in.DefaultMinHealthScore != nil {
		v := *in.DefaultMinHealthScore
		if v < 0 {
			v = 0
		}
		out.DefaultMinHealthScore = tkAutoFloat64Ptr(v)
	}
	if in.MaxTTFTMs != nil {
		v := *in.MaxTTFTMs
		if v < 0 {
			v = 0
		}
		out.MaxTTFTMs = tkAutoFloat64Ptr(v)
	}
	if in.BaselineModelPricePer1M != nil {
		v := *in.BaselineModelPricePer1M
		if v < 0 {
			v = 0
		}
		out.BaselineModelPricePer1M = tkAutoFloat64Ptr(v)
	}
	if bm := strings.TrimSpace(in.BaselineModel); bm != "" && !IsTKAutoRouteModel(bm) {
		out.BaselineModel = bm
	}
	out.RoutingFeeMode = normalizeTKAutoRoutingFeeMode(in.RoutingFeeMode)
	if in.RoutingFeePct > 0 && !math.IsNaN(in.RoutingFeePct) && !math.IsInf(in.RoutingFeePct, 0) {
		pct := in.RoutingFeePct
		if pct > 100 {
			pct = 100
		}
		out.RoutingFeePct = pct
	}
	if in.Layer2 != nil {
		out.Layer2 = normalizeTKAutoLayer2Config(in.Layer2)
	}

	for rawMode, tiers := range in.Modes {
		mode := strings.ToLower(strings.TrimSpace(rawMode))
		if mode != TKAutoRouteModeAuto && mode != TKAutoRouteModeAutoCode && mode != TKAutoRouteModeAutoQuality && mode != TKAutoRouteModeAutoEco {
			continue
		}
		merged := out.Modes[mode]
		if cleaned := cleanModelCandidates(tiers.Simple); len(cleaned) > 0 {
			merged.Simple = cleaned
		}
		if cleaned := cleanModelCandidates(tiers.Medium); len(cleaned) > 0 {
			merged.Medium = cleaned
		}
		if cleaned := cleanModelCandidates(tiers.Complex); len(cleaned) > 0 {
			merged.Complex = cleaned
		}
		out.Modes[mode] = merged
	}

	if len(in.HealthOverrides) > 0 {
		overrides := make(map[string]TKAutoModelHealth, len(in.HealthOverrides))
		for rawModel, health := range in.HealthOverrides {
			key := strings.ToLower(strings.TrimSpace(rawModel))
			if key == "" {
				continue
			}
			copied := TKAutoModelHealth{Disabled: health.Disabled}
			if health.Score != nil {
				copied.Score = tkAutoFloat64Ptr(*health.Score)
			}
			if health.TTFTMs != nil {
				copied.TTFTMs = tkAutoFloat64Ptr(*health.TTFTMs)
			}
			if health.MinScore != nil {
				copied.MinScore = tkAutoFloat64Ptr(*health.MinScore)
			}
			overrides[key] = copied
		}
		if len(overrides) > 0 {
			out.HealthOverrides = overrides
		}
	}
	if len(in.HarnessWeights) > 0 {
		hw := make(map[string]map[string]float64, len(in.HarnessWeights))
		for rawHarness, modelMap := range in.HarnessWeights {
			hk := strings.ToLower(strings.TrimSpace(rawHarness))
			if hk == "" || len(modelMap) == 0 {
				continue
			}
			cleanModels := make(map[string]float64, len(modelMap))
			for rawModel, weight := range modelMap {
				mk := strings.ToLower(strings.TrimSpace(rawModel))
				if mk != "" && weight > 0 && !math.IsNaN(weight) && !math.IsInf(weight, 0) {
					cleanModels[mk] = weight
				}
			}
			if len(cleanModels) > 0 {
				hw[hk] = cleanModels
			}
		}
		if len(hw) > 0 {
			out.HarnessWeights = hw
		}
	}
	return out
}

// ParseTKAutoRoutingConfig parses and normalizes a raw JSON setting blob.
// Empty input returns DefaultTKAutoRoutingConfig() (enabled: false).
func ParseTKAutoRoutingConfig(raw string) (TKAutoRoutingConfig, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return DefaultTKAutoRoutingConfig(), nil
	}
	var parsed TKAutoRoutingConfig
	if err := json.Unmarshal([]byte(trimmed), &parsed); err != nil {
		return DefaultTKAutoRoutingConfig(), fmt.Errorf("parse %s: %w", SettingKeyTKAutoRouting, err)
	}
	return normalizeTKAutoRoutingConfig(parsed), nil
}

type tkAutoRoutingConfigSnapshot struct {
	cfg      TKAutoRoutingConfig
	loadedAt time.Time
}

type tkAutoRoutingConfigStore struct {
	mu       sync.Mutex
	snapshot atomic.Value // *tkAutoRoutingConfigSnapshot
	getter   func(ctx context.Context) (string, bool)
	now      func() time.Time
	ttl      time.Duration
	static   atomic.Bool
}

func newTKAutoRoutingConfigStore(getter func(ctx context.Context) (string, bool)) *tkAutoRoutingConfigStore {
	return &tkAutoRoutingConfigStore{
		getter: getter,
		now:    time.Now,
		ttl:    tkAutoRoutingConfigTTL,
	}
}

func (s *tkAutoRoutingConfigStore) currentNow() time.Time {
	if s != nil && s.now != nil {
		return s.now()
	}
	return time.Now()
}

func (s *tkAutoRoutingConfigStore) Get(ctx context.Context) TKAutoRoutingConfig {
	if s == nil {
		return DefaultTKAutoRoutingConfig()
	}
	now := s.currentNow()
	if snap, ok := s.snapshot.Load().(*tkAutoRoutingConfigSnapshot); ok && snap != nil {
		if s.static.Load() || now.Sub(snap.loadedAt) < s.ttl {
			return snap.cfg
		}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	now = s.currentNow()
	if snap, ok := s.snapshot.Load().(*tkAutoRoutingConfigSnapshot); ok && snap != nil {
		if s.static.Load() || now.Sub(snap.loadedAt) < s.ttl {
			return snap.cfg
		}
	}
	_ = s.reloadLocked(ctx)
	if snap, ok := s.snapshot.Load().(*tkAutoRoutingConfigSnapshot); ok && snap != nil {
		return snap.cfg
	}
	return DefaultTKAutoRoutingConfig()
}

func (s *tkAutoRoutingConfigStore) Reload(ctx context.Context) error {
	if s == nil {
		return nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.static.Store(false)
	return s.reloadLocked(ctx)
}

func (s *tkAutoRoutingConfigStore) reloadLocked(ctx context.Context) error {
	now := s.currentNow()
	var raw string
	if s.getter != nil {
		if val, ok := s.getter(ctx); ok {
			raw = val
		}
	}
	cfg, err := ParseTKAutoRoutingConfig(raw)
	if err != nil {
		prevCfg := DefaultTKAutoRoutingConfig()
		if prev, ok := s.snapshot.Load().(*tkAutoRoutingConfigSnapshot); ok && prev != nil {
			prevCfg = prev.cfg
		}
		s.snapshot.Store(&tkAutoRoutingConfigSnapshot{cfg: prevCfg, loadedAt: now})
		slog.Warn("tk auto routing config reload rejected; keeping previous config", "error", err)
		return err
	}
	s.snapshot.Store(&tkAutoRoutingConfigSnapshot{cfg: cfg, loadedAt: now})
	return nil
}

func (s *tkAutoRoutingConfigStore) SetStatic(cfg TKAutoRoutingConfig) {
	if s == nil {
		return
	}
	normalized := normalizeTKAutoRoutingConfig(cfg)
	s.mu.Lock()
	defer s.mu.Unlock()
	s.static.Store(true)
	s.snapshot.Store(&tkAutoRoutingConfigSnapshot{
		cfg:      normalized,
		loadedAt: s.currentNow(),
	})
}

func (s *tkAutoRoutingConfigStore) Subscribe(ctx context.Context, bus SettingPubSub) {
	if s == nil || bus == nil {
		return
	}
	bus.Subscribe(ctx, func() {
		if err := s.Reload(ctx); err != nil {
			logger.LegacyPrintf("service.auto_routing", "[AutoRouting] pubsub reload failed: %v", err)
		}
	})
}

// TKAutoRouteInput carries lightweight request metadata for auto-routing.
type TKAutoRouteInput struct {
	UserID         int64
	APIKeyID       int64
	GroupID        *int64
	Endpoint       string
	RequestedModel string
	UserAgent      string
	IsClaudeCode   bool
	SessionKey     string
	Body           []byte
	// ModelAdmitted optionally restricts candidate selection to models entitled
	// under the caller's APIKey / Group scope (preventing cross-platform 403s on
	// single-group legacy keys). Nil admits all configured candidates.
	ModelAdmitted func(model string) bool
}

// TKAutoRouteFeatures captures deterministic request signals extracted in <0.5ms.
// UserPromptChars and UserMsgCount count all non-system/non-developer messages
// (user, assistant, tool) so conversation length and turn depth match across
// OpenAI Chat (role:"system" inside messages) and Anthropic Messages (top-level system).
type TKAutoRouteFeatures struct {
	PromptChars               int
	UserPromptChars           int
	SystemPromptChars         int
	MsgCount                  int
	UserMsgCount              int
	ToolCount                 int
	HasToolResult             bool
	ToolErrorCount            int
	LastTurnHasToolError      bool
	HasUserCorrectionSignal   bool
	HasThinkingBlocks         bool
	HasExplicitReasoningParam bool
	HasStructuredOutput       bool
	HasMultimodal             bool
	IsCodingAgentUA           bool
	HasCodeMarkers            bool
	HasComplexReasoning       bool
	HasSimpleTaskHint         bool
	PromptDigest              string
	BoundedPromptSlice        string
}

func (f TKAutoRouteFeatures) effectivePromptChars() int {
	if f.UserMsgCount > 0 && f.UserPromptChars > 0 {
		return f.UserPromptChars
	}
	return f.PromptChars
}

func (f TKAutoRouteFeatures) effectiveMsgCount() int {
	if f.UserMsgCount > 0 {
		return f.UserMsgCount
	}
	return f.MsgCount
}

// isStaticHarnessShell reports whether the request carries static coding-agent
// harness boilerplate (multi-KB system prompt + tool schema declarations) without
// an active tool-result chain or Anthropic thinking-signature history.
// Requires >=3 tool declarations (or >=1 with a known coding-agent UA) so ordinary
// 1-2 tool enterprise function-calling APIs are not conflated with agent harnesses.
func (f TKAutoRouteFeatures) isStaticHarnessShell() bool {
	if f.HasToolResult || f.HasThinkingBlocks || f.SystemPromptChars < 2000 {
		return false
	}
	return f.ToolCount >= 3 || (f.IsCodingAgentUA && f.ToolCount >= 1)
}

// TKAutoRouteDecision records the routing outcome, transparent headers, and
// observability fields for a resolved virtual model request.
type TKAutoRouteDecision struct {
	RequestedModel     string
	ResolvedModel      string
	BaselineModel      string
	BaselinePricePer1M float64
	RoutingFeeMode     string
	RoutingFeePct      float64
	SessionKey         string
	Mode               string
	Tier               string
	Reason             string
	ClassifierSource   string
	RecommendedEffort  string
	ComplexityScore    int
	Signals            []string
	StickyHit          bool
	Escalated          bool
	AutoRescue         bool
	HealthAvoided      bool
	ClientHarness      string
	EstSavedUSD        float64
	HasEstSavedUSD     bool
	Duration           time.Duration
}

type tkAutoRouteDecisionContextKey struct{}

// WithTKAutoRouteDecision stores decision on ctx.
func WithTKAutoRouteDecision(ctx context.Context, decision *TKAutoRouteDecision) context.Context {
	if ctx == nil || decision == nil {
		return ctx
	}
	return context.WithValue(ctx, tkAutoRouteDecisionContextKey{}, decision)
}

// TKAutoRouteDecisionFromContext extracts the request's TKAutoRouteDecision.
func TKAutoRouteDecisionFromContext(ctx context.Context) (*TKAutoRouteDecision, bool) {
	if ctx == nil {
		return nil, false
	}
	d, ok := ctx.Value(tkAutoRouteDecisionContextKey{}).(*TKAutoRouteDecision)
	return d, ok && d != nil
}

// TKAutoModelPriceLookup resolves per-token pricing for a concrete model (used
// solely to compute the transparent X-TokenKey-Est-Saved-USD estimate header).
type TKAutoModelPriceLookup func(model string) (*ModelPricing, error)

// TKAutoRouter implements Stage 2 Smart Auto-Routing (Layer 0 Cache-Aware
// Sticky Guard + Layer 1 Sub-Millisecond Multi-Feature Classifier + Observatory
// health filtering).
type TKAutoRouter struct {
	configStore      *tkAutoRoutingConfigStore
	stickyCache      AutoRoutingStickyCache
	priceLookup      TKAutoModelPriceLookup
	layer2Classifier TKAutoLayer2Classifier
}

// NewTKAutoRouter constructs a TKAutoRouter with optional config store, sticky
// cache, and pricing lookup. All dependencies are nil-safe.
func NewTKAutoRouter(
	store *tkAutoRoutingConfigStore,
	stickyCache AutoRoutingStickyCache,
	priceLookup TKAutoModelPriceLookup,
) *TKAutoRouter {
	if store == nil {
		store = newTKAutoRoutingConfigStore(nil)
	}
	return &TKAutoRouter{
		configStore:      store,
		stickyCache:      stickyCache,
		priceLookup:      priceLookup,
		layer2Classifier: newHTTPTKAutoLayer2Classifier(),
	}
}

// Config returns the active runtime auto-routing config.
func (r *TKAutoRouter) Config(ctx context.Context) TKAutoRoutingConfig {
	if r == nil || r.configStore == nil {
		return DefaultTKAutoRoutingConfig()
	}
	return r.configStore.Get(ctx)
}

// SetStaticConfig installs a static config (primarily for unit tests).
func (r *TKAutoRouter) SetStaticConfig(cfg TKAutoRoutingConfig) {
	if r == nil {
		return
	}
	if r.configStore == nil {
		r.configStore = newTKAutoRoutingConfigStore(nil)
	}
	r.configStore.SetStatic(cfg)
}

// SetStickyCache replaces the Layer 0 sticky cache (primarily for tests).
func (r *TKAutoRouter) SetStickyCache(cache AutoRoutingStickyCache) {
	if r != nil {
		r.stickyCache = cache
	}
}

// SetPriceLookup installs a custom model price lookup (primarily for tests).
func (r *TKAutoRouter) SetPriceLookup(fn TKAutoModelPriceLookup) {
	if r != nil {
		r.priceLookup = fn
	}
}

// SetLayer2Classifier overrides the Stage 3 discriminative decision classifier (primarily for tests).
func (r *TKAutoRouter) SetLayer2Classifier(classifier TKAutoLayer2Classifier) {
	if r != nil {
		r.layer2Classifier = classifier
	}
}

func tkAutoAdmitsCandidate(admit func(string) bool, model string) bool {
	if admit == nil {
		return true
	}
	return admit(strings.TrimSpace(model))
}

func parseTKAutoStickyEntry(raw string) (model string, wasEscalated bool) {
	trimmed := strings.TrimSpace(raw)
	if after, ok := strings.CutPrefix(trimmed, tkAutoStickyEscalatedPrefix); ok {
		return strings.TrimSpace(after), true
	}
	return trimmed, false
}

func isTKAutoAlreadyTopComplexCandidate(cfg TKAutoRoutingConfig, mode, model string, admit func(string) bool) bool {
	topComplex, _, err := selectHealthyTKAutoCandidateWithScope(cfg, mode, TKAutoRouteTierComplex, admit)
	if err != nil || topComplex == "" {
		return false
	}
	return strings.EqualFold(strings.TrimSpace(topComplex), strings.TrimSpace(model))
}

func detectTKAutoEscalationReason(
	cfg TKAutoRoutingConfig,
	mode string,
	f TKAutoRouteFeatures,
	stickyModel string,
	rapidRetry bool,
	admit func(string) bool,
) string {
	switch {
	case f.ToolErrorCount >= 2 && (!cfg.SingleTurnAutoRescue || f.LastTurnHasToolError):
		return "tool_error_loop"
	case f.LastTurnHasToolError && stickyModel != "" && !isTKAutoAlreadyTopComplexCandidate(cfg, mode, stickyModel, admit):
		return "tool_error_after_downgrade"
	case f.effectiveMsgCount() >= 3 && f.HasUserCorrectionSignal:
		return "user_correction_retry"
	case rapidRetry && stickyModel != "" && !isTKAutoAlreadyTopComplexCandidate(cfg, mode, stickyModel, admit):
		return "rapid_regenerate_retry"
	default:
		return ""
	}
}

// Resolve resolves a virtual model (tokenkey/auto, tokenkey/auto-code,
// tokenkey/auto-quality, or tokenkey/auto-eco) into a concrete model via
// Layer 0 sticky & anti-retry-tax escalation guard + Layer 1 multi-feature
// classifier + optional Layer 2 System-1 decision classifier + Key-Scope &
// Observatory health filtering.
func (r *TKAutoRouter) Resolve(ctx context.Context, input TKAutoRouteInput) (*TKAutoRouteDecision, error) {
	start := time.Now()
	mode, ok := ParseTKAutoRouteMode(input.RequestedModel)
	if !ok {
		return nil, ErrTKAutoRoutingDenied
	}
	cfg := r.Config(ctx)
	if !cfg.AllowsCaller(input.UserID, input.APIKeyID) {
		return nil, ErrTKAutoRoutingDenied
	}

	features := ExtractTKAutoRouteFeatures(input.Body, input.UserAgent, input.IsClaudeCode)
	clientHarness := DetectTKClientHarness(input.UserAgent, input.Endpoint, input.Body, input.IsClaudeCode)
	scopedStickyKey := buildTKAutoStickyKey(mode, input.APIKeyID, input.SessionKey)

	var stickyModel string
	var stickyWasEscalated bool
	if scopedStickyKey != "" && r != nil && r.stickyCache != nil {
		if rawSticky, err := r.stickyCache.GetStickyModel(ctx, scopedStickyKey); err == nil {
			parsedModel, wasEsc := parseTKAutoStickyEntry(rawSticky)
			if parsedModel != "" && !IsTKAutoRouteModel(parsedModel) {
				stickyModel = parsedModel
				stickyWasEscalated = wasEsc
			}
		}
	}

	rapidRetry := false
	if scopedStickyKey != "" && features.PromptDigest != "" && r != nil && r.stickyCache != nil {
		if dc, ok := r.stickyCache.(AutoRoutingPromptDigestCache); ok {
			if repeated, err := dc.CheckAndRecordPromptDigest(ctx, scopedStickyKey, features.PromptDigest, defaultTKAutoRapidRetryTTLSec); err == nil {
				rapidRetry = repeated
			}
		}
	}

	// --- Layer 0a: Persistent Escalated Session Lock (<0.1ms) ---
	// Single-Turn Boss-Model Auto-Rescue release: when a previously escalated
	// session returns a clean tool_result (no error, no user correction), drop
	// the escalated lock so the session steps back down to cost-saving models.
	stickyBypassedDisabled := false
	stickyBypassedUnentitled := false
	stickyReleasedAfterRescue := false
	if stickyWasEscalated && stickyModel != "" {
		if cfg.SingleTurnAutoRescue && features.HasToolResult && !features.LastTurnHasToolError && !features.HasUserCorrectionSignal {
			stickyReleasedAfterRescue = true
			stickyWasEscalated = false
			stickyModel = ""
		} else if tkAutoModelDisabled(cfg, stickyModel) || !tkAutoModelHealthy(cfg, stickyModel) {
			stickyBypassedDisabled = true
		} else if !tkAutoAdmitsCandidate(input.ModelAdmitted, stickyModel) {
			stickyBypassedUnentitled = true
		} else {
			r.persistSticky(ctx, scopedStickyKey, tkAutoStickyEscalatedPrefix+stickyModel, cfg.StickyTTLSec)
			decision := r.finalizeDecision(cfg, input, features, &TKAutoRouteDecision{
				RequestedModel:   input.RequestedModel,
				ResolvedModel:    stickyModel,
				Mode:             mode,
				Tier:             TKAutoRouteTierSticky,
				Reason:           "session_escalated_sticky_lock",
				ClassifierSource: TKAutoClassifierLayer0Escalation,
				Signals:          append(tkAutoStickySignals(features), "escalated_sticky"),
				StickyHit:        true,
				Escalated:        true,
				ClientHarness:    clientHarness,
				Duration:         time.Since(start),
			})
			return decision, nil
		}
	}

	// --- Layer 0b: Session Auto-Escalation Circuit Breaker (Anti-Retry-Tax) ---
	if escTrigger := detectTKAutoEscalationReason(cfg, mode, features, stickyModel, rapidRetry, input.ModelAdmitted); escTrigger != "" {
		escModel, escNote, escErr := selectHealthyTKAutoCandidateWithScopeAndHarness(cfg, mode, TKAutoRouteTierComplex, clientHarness, input.ModelAdmitted)
		if escErr != nil {
			return nil, escErr
		}
		reason := "session_auto_escalation+" + escTrigger
		if escNote != "" {
			reason += "+" + escNote
		}
		escSignals := append(tkAutoStickySignals(features), escTrigger)
		if clientHarness != "" {
			escSignals = append(escSignals, "harness:"+clientHarness)
		}
		isRescue := IsTKAutoRescueReason(reason)
		if isRescue {
			escSignals = append(escSignals, "auto_rescue")
		}
		r.persistSticky(ctx, scopedStickyKey, tkAutoStickyEscalatedPrefix+escModel, cfg.StickyTTLSec)
		decision := r.finalizeDecision(cfg, input, features, &TKAutoRouteDecision{
			RequestedModel:    input.RequestedModel,
			ResolvedModel:     escModel,
			Mode:              mode,
			Tier:              TKAutoRouteTierComplex,
			Reason:            reason,
			ClassifierSource:  TKAutoClassifierLayer0Escalation,
			RecommendedEffort: "high",
			Signals:           escSignals,
			Escalated:         true,
			AutoRescue:        isRescue,
			ClientHarness:     clientHarness,
			HealthAvoided:     strings.Contains(escNote, "health_"),
			Duration:          time.Since(start),
		})
		return decision, nil
	}

	// --- Layer 0c: Cache-Aware Sticky Guard (<0.2ms) ---
	effectiveMsgs := features.effectiveMsgCount()
	hasWarmCacheSignals := features.HasThinkingBlocks ||
		features.HasToolResult ||
		(effectiveMsgs >= cfg.StickyMinMessages && features.PromptChars >= cfg.StickyMinPromptChars) ||
		(mode == TKAutoRouteModeAutoCode && effectiveMsgs >= cfg.StickyMinMessages)

	if !stickyWasEscalated && stickyModel != "" {
		if hasWarmCacheSignals || (mode == TKAutoRouteModeAutoCode && effectiveMsgs >= 2) {
			if tkAutoModelDisabled(cfg, stickyModel) {
				stickyBypassedDisabled = true
			} else if !tkAutoAdmitsCandidate(input.ModelAdmitted, stickyModel) {
				stickyBypassedUnentitled = true
			} else {
				_ = r.stickyCache.SetStickyModel(ctx, scopedStickyKey, stickyModel, cfg.StickyTTLSec)
				decision := r.finalizeDecision(cfg, input, features, &TKAutoRouteDecision{
					RequestedModel:   input.RequestedModel,
					ResolvedModel:    stickyModel,
					Mode:             mode,
					Tier:             TKAutoRouteTierSticky,
					Reason:           "cache_sticky_lock",
					ClassifierSource: TKAutoClassifierLayer0Sticky,
					Signals:          tkAutoStickySignals(features),
					StickyHit:        true,
					ClientHarness:    clientHarness,
					Duration:         time.Since(start),
				})
				return decision, nil
			}
		}
	}

	// --- Layer 1: Sub-millisecond Multi-Feature Classifier (<1ms) ---
	score, signals := scoreTKAutoRouteFeatures(features)
	if stickyBypassedDisabled {
		signals = append(signals, "sticky_bypassed_disabled")
	}
	if stickyBypassedUnentitled {
		signals = append(signals, "sticky_bypassed_key_scope")
	}

	// Anthropic thinking/signature continuity protection when no Redis sticky
	// lock exists: keep traffic on a healthy Claude model so signature blocks are
	// never forwarded to a non-Anthropic provider.
	if features.HasThinkingBlocks {
		if claudeModel, ok := pickHealthyClaudeCandidateWithScope(cfg, mode, input.ModelAdmitted); ok {
			r.persistSticky(ctx, scopedStickyKey, claudeModel, cfg.StickyTTLSec)
			decision := r.finalizeDecision(cfg, input, features, &TKAutoRouteDecision{
				RequestedModel:   input.RequestedModel,
				ResolvedModel:    claudeModel,
				Mode:             mode,
				Tier:             TKAutoRouteTierComplex,
				Reason:           "thinking_signature_affinity",
				ClassifierSource: TKAutoClassifierLayer0Thinking,
				ComplexityScore:  score,
				Signals:          signals,
				ClientHarness:    clientHarness,
				Duration:         time.Since(start),
			})
			return decision, nil
		}
	}

	tier, baseReason := classifyTKAutoRouteTier(mode, features, score)
	classifierSource := TKAutoClassifierLayer1Rules
	recommendedEffort := ""

	// --- Optional Layer 2: System-1 Discriminative Decision Model (~231ms USW P50, 0 output tokens) ---
	if r != nil && r.layer2Classifier != nil && cfg.Layer2.shouldConsult(mode, features) {
		l2Res, l2Err := r.layer2Classifier.Classify(ctx, cfg.Layer2, TKAutoLayer2Input{
			Mode:        mode,
			PromptSlice: features.BoundedPromptSlice,
			Features:    features,
			Layer1Score: score,
		})
		minConf := defaultTKAutoLayer2MinConfidence
		if cfg.Layer2.MinConfidence != nil {
			minConf = *cfg.Layer2.MinConfidence
		}
		if l2Err == nil && l2Res != nil && l2Res.Tier != "" && l2Res.Confidence >= minConf {
			tier = l2Res.Tier
			classifierSource = l2Res.ClassifierSource
			recommendedEffort = l2Res.RecommendedEffort
			baseReason = "layer2_" + tier
			signals = append(signals, "layer2_classified")
		} else {
			if l2Err != nil {
				slog.Warn("tk auto routing layer2 fallback to layer1",
					"provider", cfg.Layer2.Provider,
					"mode", mode,
					"error", l2Err.Error(),
				)
			}
			signals = append(signals, "layer2_fallback_layer1")
			// Never degrade a timed-out/low-confidence Layer-2 call to "simple" (prevents Short-but-Hard under-routing).
			if tier == TKAutoRouteTierSimple {
				tier = TKAutoRouteTierMedium
				baseReason = "layer2_timeout_conservative_medium"
			}
		}
	}

	resolvedModel, healthNote, selErr := selectHealthyTKAutoCandidateWithScopeAndHarness(cfg, mode, tier, clientHarness, input.ModelAdmitted)
	if selErr != nil {
		return nil, selErr
	}
	reason := baseReason
	if stickyReleasedAfterRescue {
		reason += "+auto_rescue_released"
		signals = append(signals, "auto_rescue_released")
	}
	if clientHarness != "" {
		signals = append(signals, "harness:"+clientHarness)
	}
	if stickyBypassedDisabled {
		reason += "+sticky_disabled_reselect"
	}
	if stickyBypassedUnentitled {
		reason += "+sticky_key_scope_reselect"
	}
	if healthNote != "" {
		reason += "+" + healthNote
	}

	r.persistSticky(ctx, scopedStickyKey, resolvedModel, cfg.StickyTTLSec)
	decision := r.finalizeDecision(cfg, input, features, &TKAutoRouteDecision{
		RequestedModel:    input.RequestedModel,
		ResolvedModel:     resolvedModel,
		Mode:              mode,
		ClientHarness:     clientHarness,
		Tier:              tier,
		Reason:            reason,
		ClassifierSource:  classifierSource,
		RecommendedEffort: recommendedEffort,
		ComplexityScore:   score,
		Signals:           signals,
		HealthAvoided:     strings.Contains(healthNote, "health_"),
		Duration:          time.Since(start),
	})
	return decision, nil
}

func (r *TKAutoRouter) finalizeDecision(
	cfg TKAutoRoutingConfig,
	input TKAutoRouteInput,
	features TKAutoRouteFeatures,
	decision *TKAutoRouteDecision,
) *TKAutoRouteDecision {
	if decision == nil {
		return nil
	}
	decision.BaselineModel = cfg.baselineModel()
	decision.BaselinePricePer1M = cfg.baselinePricePer1M()
	decision.RoutingFeeMode = normalizeTKAutoRoutingFeeMode(cfg.RoutingFeeMode)
	decision.RoutingFeePct = cfg.RoutingFeePct
	decision.SessionKey = strings.TrimSpace(input.SessionKey)
	if decision.ClassifierSource == "" {
		decision.ClassifierSource = TKAutoClassifierLayer1Rules
	}
	r.populateEstimatedSavings(cfg, features, decision)
	return decision
}

func (r *TKAutoRouter) persistSticky(ctx context.Context, scopedStickyKey, model string, ttlSec int) {
	if r == nil || r.stickyCache == nil || scopedStickyKey == "" || model == "" || ttlSec <= 0 {
		return
	}
	_ = r.stickyCache.SetStickyModel(ctx, scopedStickyKey, model, ttlSec)
}

func (r *TKAutoRouter) populateEstimatedSavings(cfg TKAutoRoutingConfig, features TKAutoRouteFeatures, decision *TKAutoRouteDecision) {
	if r == nil || decision == nil || r.priceLookup == nil {
		return
	}
	pricing, err := r.priceLookup(decision.ResolvedModel)
	if err != nil || pricing == nil || (pricing.InputPricePerToken <= 0 && pricing.OutputPricePerToken <= 0) {
		return
	}
	estInputTokens := features.PromptChars / 4
	if estInputTokens < 100 {
		estInputTokens = 100
	}
	estOutputTokens := estInputTokens / 2
	if estOutputTokens < 200 {
		estOutputTokens = 200
	}
	if estOutputTokens > 2000 {
		estOutputTokens = 2000
	}

	var baselineCost float64
	baselineModel := cfg.baselineModel()
	if strings.EqualFold(strings.TrimSpace(decision.ResolvedModel), baselineModel) {
		decision.EstSavedUSD = 0
		decision.HasEstSavedUSD = true
		return
	}
	if basePricing, baseErr := r.priceLookup(baselineModel); baseErr == nil && basePricing != nil && (basePricing.InputPricePerToken > 0 || basePricing.OutputPricePerToken > 0) {
		baselineCost = (float64(estInputTokens) * basePricing.InputPricePerToken) + (float64(estOutputTokens) * basePricing.OutputPricePerToken)
	} else {
		baselinePer1M := cfg.baselinePricePer1M()
		if baselinePer1M <= 0 {
			return
		}
		estTotalTokens := estInputTokens + estOutputTokens
		baselineCost = (float64(estTotalTokens) / 1_000_000.0) * baselinePer1M
	}
	routedCost := (float64(estInputTokens) * pricing.InputPricePerToken) + (float64(estOutputTokens) * pricing.OutputPricePerToken)
	saved := baselineCost - routedCost
	if saved < 0 || math.IsNaN(saved) || math.IsInf(saved, 0) {
		saved = 0
	}
	decision.EstSavedUSD = saved
	decision.HasEstSavedUSD = true
}

func buildTKAutoStickyKey(mode string, apiKeyID int64, sessionKey string) string {
	sessionKey = strings.TrimSpace(sessionKey)
	if sessionKey == "" {
		return ""
	}
	return fmt.Sprintf("%s:%d:%s", mode, apiKeyID, sessionKey)
}

func tkAutoStickySignals(f TKAutoRouteFeatures) []string {
	signals := make([]string, 0, 4)
	if f.HasThinkingBlocks {
		signals = append(signals, "thinking_blocks")
	}
	if f.HasToolResult {
		signals = append(signals, "active_tool_chain")
	}
	if f.effectiveMsgCount() >= 3 {
		signals = append(signals, "multi_turn")
	}
	if f.PromptChars >= defaultTKAutoStickyMinPromptChars {
		signals = append(signals, "warm_context_8k")
	}
	return signals
}

// ExtractTKAutoRouteFeatures inspects a raw JSON request body in a single
// bounded pass (<0.5ms) across OpenAI Chat, Anthropic Messages, OpenAI
// Responses, and Gemini request shapes.
func ExtractTKAutoRouteFeatures(body []byte, userAgent string, isClaudeCode bool) TKAutoRouteFeatures {
	var f TKAutoRouteFeatures
	f.IsCodingAgentUA = isClaudeCode || tkAutoIsCodingAgentUA(userAgent)
	if len(body) == 0 {
		return f
	}

	var sysRaw, msgRaw []byte
	var sysBuf, headBuf, tailBuf strings.Builder

	// 1. System / instructions prompt.
	for _, key := range []string{"system", "instructions", "systemInstruction", "system_instruction"} {
		if r := gjson.GetBytes(body, key); r.Exists() {
			raw := sliceRawFromBody(body, r)
			f.SystemPromptChars += len(raw)
			f.PromptChars += len(raw)
			if len(sysRaw) == 0 {
				sysRaw = raw
			}
			appendBoundedHeadGJSONText(&sysBuf, r, tkAutoScanMaxSystemBytes)
		}
	}

	// 2. Messages / Responses input / Gemini contents.
	var msgsResult gjson.Result
	for _, key := range []string{"messages", "input", "contents"} {
		if r := gjson.GetBytes(body, key); r.Exists() {
			msgsResult = r
			raw := sliceRawFromBody(body, r)
			f.PromptChars += len(raw)
			msgRaw = raw
			break
		}
	}
	if f.PromptChars == 0 {
		f.PromptChars = len(body)
	}

	if msgsResult.Exists() {
		if msgsResult.Type == gjson.String {
			f.MsgCount = 1
			f.UserMsgCount = 1
			f.UserPromptChars = len(msgRaw)
			appendBoundedHeadGJSONText(&headBuf, msgsResult, tkAutoScanMaxMsgHeadBytes)
		} else if msgsResult.IsArray() {
			var last1, last2 gjson.Result
			msgsResult.ForEach(func(_, item gjson.Result) bool {
				f.MsgCount++
				role := strings.ToLower(strings.TrimSpace(item.Get("role").String()))
				itemType := strings.ToLower(strings.TrimSpace(item.Get("type").String()))
				isSystemRole := role == "system" || role == "developer"
				if isSystemRole {
					f.SystemPromptChars += len(item.Raw)
					if sysBuf.Len() < tkAutoScanMaxSystemBytes {
						appendBoundedHeadGJSONText(&sysBuf, item, tkAutoScanMaxSystemBytes)
					}
				} else {
					f.UserMsgCount++
					f.UserPromptChars += len(item.Raw)
				}
				itemHasToolErr := false
				if role == "tool" || itemType == "function_call_output" || itemType == "tool_result" {
					f.HasToolResult = true
					if item.Get("is_error").Bool() || tkAutoInspectResultErrorText(item) {
						f.ToolErrorCount++
						itemHasToolErr = true
					}
				}
				if itemType == "thinking" || itemType == "redacted_thinking" {
					f.HasThinkingBlocks = true
				}
				// Inspect structured content/parts arrays for tool_result, thinking/signature, multimodal.
				if inspectMessageItemSignals(item, &f) {
					itemHasToolErr = true
				}

				if !isSystemRole {
					f.LastTurnHasToolError = itemHasToolErr
					if headBuf.Len() < tkAutoScanMaxMsgHeadBytes {
						appendBoundedHeadGJSONText(&headBuf, item, tkAutoScanMaxMsgHeadBytes)
					}
					last2 = last1
					last1 = item
				}
				return true
			})
			if last1.Exists() {
				var lastParts []string
				collectTailStrings(last1, &lastParts, tkAutoScanMaxMsgTailBytes)
				last1Role := strings.ToLower(strings.TrimSpace(last1.Get("role").String()))
				if last1Role == "user" && len(lastParts) > 0 {
					var lastUserBuf strings.Builder
					writeBoundedTail(&lastUserBuf, lastParts, tkAutoScanMaxMsgTailBytes)
					if lastUserText := strings.TrimSpace(lastUserBuf.String()); lastUserText != "" {
						f.HasUserCorrectionSignal = tkAutoUserCorrectionRe.MatchString(lastUserText)
					}
				}
				total := 0
				for _, p := range lastParts {
					total += len(p)
				}
				if total < tkAutoScanMaxMsgTailBytes && last2.Exists() {
					var prevParts []string
					collectTailStrings(last2, &prevParts, tkAutoScanMaxMsgTailBytes-total)
					lastParts = append(prevParts, lastParts...)
				}
				writeBoundedTail(&tailBuf, lastParts, tkAutoScanMaxMsgTailBytes)
			}
		}
	}

	// 3. Tools / functions count.
	if tools := gjson.GetBytes(body, "tools"); tools.Exists() && tools.IsArray() {
		tools.ForEach(func(_, _ gjson.Result) bool {
			f.ToolCount++
			return true
		})
	} else if fns := gjson.GetBytes(body, "functions"); fns.Exists() && fns.IsArray() {
		fns.ForEach(func(_, _ gjson.Result) bool {
			f.ToolCount++
			return true
		})
	}

	// 4. Explicit thinking / reasoning effort params.
	if thinkingType := strings.ToLower(strings.TrimSpace(gjson.GetBytes(body, "thinking.type").String())); thinkingType == "enabled" || thinkingType == "adaptive" {
		f.HasExplicitReasoningParam = true
	}
	for _, path := range []string{"reasoning.effort", "reasoning_effort"} {
		effort := strings.ToLower(strings.TrimSpace(gjson.GetBytes(body, path).String()))
		if effort == "high" || effort == "xhigh" || effort == "max" {
			f.HasExplicitReasoningParam = true
			break
		}
	}

	// 5. Structured output / JSON schema constraints.
	if rfType := strings.ToLower(strings.TrimSpace(gjson.GetBytes(body, "response_format.type").String())); rfType == "json_schema" || rfType == "json_object" {
		f.HasStructuredOutput = true
	} else if tfType := strings.ToLower(strings.TrimSpace(gjson.GetBytes(body, "text.format.type").String())); tfType == "json_schema" || tfType == "json_object" {
		f.HasStructuredOutput = true
	} else if gjson.GetBytes(body, "generationConfig.responseSchema").Exists() || gjson.GetBytes(body, "generationConfig.response_schema").Exists() {
		f.HasStructuredOutput = true
	}

	// 6. Bounded text scan for code markers, complex reasoning keywords, and simple offload hints.
	// Focus all intent regexes and Layer-2 prompt slice on non-system conversation text
	// (head+tail <= 4KB) so static coding-agent system prompts (which often include code fences
	// or words like "refactor"/"architecture") never falsely inflate simple user turns or leak
	// into the external Layer-2 classifier payload.
	userText := joinBoundedScanBuffers(nil, &headBuf, &tailBuf)
	scanText := userText
	if scanText == "" && f.UserMsgCount == 0 {
		scanText = joinBoundedScanBuffers(&sysBuf, &headBuf, &tailBuf)
		if scanText == "" && (len(sysRaw) > 0 || len(msgRaw) > 0) {
			scanText = extractBoundedTrafficProfileText(sysRaw, msgRaw, nil)
		}
	}
	if scanText != "" {
		f.HasCodeMarkers = tkAutoCodeMarkerRe.MatchString(scanText)
		f.HasComplexReasoning = tkAutoComplexKeywordRe.MatchString(scanText)
		f.BoundedPromptSlice = scanText
		f.HasSimpleTaskHint = tkAutoSimpleKeywordRe.MatchString(scanText)
		digestTail := tailBuf.String()
		if digestTail == "" {
			digestTail = headBuf.String()
		}
		sum := sha256.Sum256([]byte(strconv.Itoa(f.effectiveMsgCount()) + "|" + digestTail))
		f.PromptDigest = hex.EncodeToString(sum[:12])
	}

	return f
}

func tkAutoInspectResultErrorText(item gjson.Result) bool {
	for _, key := range []string{"output", "content", "error"} {
		v := item.Get(key)
		if !v.Exists() {
			continue
		}
		if v.Type == gjson.String {
			txt := truncateUTF8Prefix(v.String(), 1024)
			if tkAutoToolErrorOutputRe.MatchString(txt) {
				return true
			}
		}
	}
	return false
}

func inspectMessageItemSignals(item gjson.Result, f *TKAutoRouteFeatures) bool {
	sawToolErr := false
	for _, field := range []string{"content", "parts"} {
		arr := item.Get(field)
		if !arr.Exists() || !arr.IsArray() {
			continue
		}
		arr.ForEach(func(_, part gjson.Result) bool {
			if !part.IsObject() {
				return true
			}
			partType := strings.ToLower(strings.TrimSpace(part.Get("type").String()))
			switch partType {
			case "thinking", "redacted_thinking":
				f.HasThinkingBlocks = true
			case "tool_result":
				f.HasToolResult = true
				if part.Get("is_error").Bool() || tkAutoInspectResultErrorText(part) {
					f.ToolErrorCount++
					sawToolErr = true
				}
			case "image", "image_url", "input_image", "input_audio", "document":
				f.HasMultimodal = true
			}
			if !f.HasThinkingBlocks && part.Get("signature").Exists() && strings.TrimSpace(part.Get("signature").String()) != "" {
				f.HasThinkingBlocks = true
			}
			if !f.HasMultimodal && (part.Get("image_url").Exists() || part.Get("inline_data").Exists() || part.Get("inlineData").Exists() || part.Get("file_data").Exists() || part.Get("fileData").Exists()) {
				f.HasMultimodal = true
			}
			if !f.HasToolResult && (part.Get("functionResponse").Exists() || part.Get("function_response").Exists()) {
				f.HasToolResult = true
			}
			return true
		})
	}
	return sawToolErr
}

func joinBoundedScanBuffers(sysBuf, headBuf, tailBuf *strings.Builder) string {
	var total int
	if sysBuf != nil {
		total += sysBuf.Len()
	}
	if headBuf != nil {
		total += headBuf.Len()
	}
	if tailBuf != nil {
		total += tailBuf.Len()
	}
	if total == 0 {
		return ""
	}
	var out strings.Builder
	out.Grow(total + 2)
	for _, buf := range []*strings.Builder{sysBuf, headBuf, tailBuf} {
		if buf == nil || buf.Len() == 0 {
			continue
		}
		if out.Len() > 0 {
			_ = out.WriteByte('\n')
		}
		_, _ = out.WriteString(buf.String())
	}
	return out.String()
}

func tkAutoIsCodingAgentUA(ua string) bool {
	if tkIsCodingAgentUserAgent(ua) {
		return true
	}
	if ua == "" {
		return false
	}
	lower := strings.ToLower(ua)
	for _, sub := range tkAutoExtraCodingUASubstrings {
		if strings.Contains(lower, sub) {
			return true
		}
	}
	return false
}

func scoreTKAutoRouteFeatures(f TKAutoRouteFeatures) (int, []string) {
	score := 0
	signals := make([]string, 0, 8)
	promptChars := f.effectivePromptChars()
	msgCount := f.effectiveMsgCount()
	staticHarness := f.isStaticHarnessShell()
	plainFreshHarnessTurn := staticHarness &&
		msgCount <= 2 &&
		promptChars <= 2000 &&
		!f.HasCodeMarkers &&
		!f.HasComplexReasoning &&
		!f.HasMultimodal &&
		!f.HasStructuredOutput

	switch {
	case promptChars >= 24000:
		score += 4
		signals = append(signals, "long_context_24k")
	case promptChars >= 6000:
		score += 2
		signals = append(signals, "medium_context_6k")
	case promptChars <= 400 && msgCount <= 2:
		score--
		signals = append(signals, "short_prompt")
	}

	switch {
	case msgCount >= 8:
		score += 2
		signals = append(signals, "deep_multi_turn")
	case msgCount >= 4:
		score++
		signals = append(signals, "multi_turn")
	}

	switch {
	case plainFreshHarnessTurn:
		score++
		signals = append(signals, "static_harness_tools")
	case f.ToolCount >= 6:
		score += 3
		signals = append(signals, "many_tools")
	case f.ToolCount >= 1:
		score += 2
		signals = append(signals, "has_tools")
	}
	if f.HasToolResult {
		score += 2
		signals = append(signals, "active_tool_chain")
	}

	switch {
	case f.HasThinkingBlocks:
		score += 4
		signals = append(signals, "explicit_reasoning")
	case f.HasExplicitReasoningParam && plainFreshHarnessTurn:
		// Coding harnesses (Pi/Cursor/Codex) commonly persist a global UI thinking slider
		// (e.g. reasoning_effort=high) across every turn; avoid forcing plain fresh queries
		// straight to complex tier on that chrome alone.
		score++
		signals = append(signals, "harness_default_reasoning")
	case f.HasExplicitReasoningParam:
		score += 4
		signals = append(signals, "explicit_reasoning")
	}
	if f.HasCodeMarkers {
		score += 2
		signals = append(signals, "code_markers")
	}
	if f.HasComplexReasoning {
		score += 3
		signals = append(signals, "complex_keywords")
		// Single-turn <6KB architectural/security/proof prompts without tools or code
		// fences otherwise cap below score>=6; promote them cleanly in Layer 1.
		if msgCount <= 2 && f.ToolCount == 0 {
			score += 3
			signals = append(signals, "single_turn_complex_promote")
		}
	}
	if f.HasStructuredOutput {
		score++
		signals = append(signals, "structured_output")
	}
	switch {
	case staticHarness:
		signals = append(signals, "harness_system_prompt_discounted")
	case f.SystemPromptChars >= 2000:
		score += 2
		signals = append(signals, "complex_system_prompt")
	case f.SystemPromptChars >= 500:
		score++
		signals = append(signals, "moderate_system_prompt")
	}
	if f.IsCodingAgentUA && !plainFreshHarnessTurn {
		score += 2
		signals = append(signals, "coding_agent_ua")
	}
	if f.HasMultimodal {
		score += 2
		signals = append(signals, "multimodal")
	}

	if f.HasSimpleTaskHint &&
		!f.HasToolResult &&
		!f.HasThinkingBlocks &&
		!f.HasCodeMarkers &&
		!f.HasComplexReasoning &&
		promptChars < 3000 &&
		(staticHarness || (f.ToolCount == 0 && !f.HasExplicitReasoningParam)) {
		score -= 2
		signals = append(signals, "simple_task_hint")
	}

	return score, signals
}

func classifyTKAutoRouteTier(mode string, f TKAutoRouteFeatures, score int) (tier, reason string) {
	promptChars := f.effectivePromptChars()
	msgCount := f.effectiveMsgCount()
	switch mode {
	case TKAutoRouteModeAutoQuality:
		if score >= 2 {
			return TKAutoRouteTierComplex, "auto_quality_frontier"
		}
		return TKAutoRouteTierMedium, "auto_quality_verified"
	case TKAutoRouteModeAutoEco:
		if score >= 8 {
			return TKAutoRouteTierComplex, "auto_eco_complex_upgrade"
		}
		if score >= 4 {
			return TKAutoRouteTierMedium, "auto_eco_medium"
		}
		return TKAutoRouteTierSimple, "auto_eco_fast"
	case TKAutoRouteModeAutoCode:
		// Offload lightweight lint/commit/translate/explain queries to fast tier,
		// including fresh turns inside static coding-agent harnesses without active tool chains.
		lightweightEligible := !f.HasToolResult &&
			!f.HasThinkingBlocks &&
			!f.HasCodeMarkers &&
			!f.HasComplexReasoning &&
			promptChars < 2500 &&
			msgCount <= 2 &&
			(f.isStaticHarnessShell() || (f.ToolCount == 0 && !f.HasExplicitReasoningParam))
		if lightweightEligible && f.HasSimpleTaskHint {
			return TKAutoRouteTierSimple, "auto_code_lightweight_offload"
		}
		if score >= 8 {
			return TKAutoRouteTierComplex, "auto_code_complex"
		}
		return TKAutoRouteTierMedium, "auto_code_standard"
	default:
		// Balanced general auto-router ("auto").
		if score >= 6 {
			return TKAutoRouteTierComplex, "complexity_high"
		}
		if score >= 2 {
			return TKAutoRouteTierMedium, "complexity_medium"
		}
		return TKAutoRouteTierSimple, "complexity_simple"
	}
}

func tkAutoModelDisabled(cfg TKAutoRoutingConfig, model string) bool {
	if len(cfg.HealthOverrides) == 0 {
		return false
	}
	h, ok := cfg.HealthOverrides[strings.ToLower(strings.TrimSpace(model))]
	return ok && h.Disabled
}

func tkAutoModelHealthy(cfg TKAutoRoutingConfig, model string) bool {
	if len(cfg.HealthOverrides) == 0 {
		return true
	}
	h, ok := cfg.HealthOverrides[strings.ToLower(strings.TrimSpace(model))]
	if !ok {
		return true
	}
	if h.Disabled {
		return false
	}
	minScore := cfg.minHealthScore()
	if h.MinScore != nil {
		minScore = *h.MinScore
	}
	if h.Score != nil && minScore > 0 && *h.Score < minScore {
		return false
	}
	maxTTFT := cfg.maxTTFTMs()
	if h.TTFTMs != nil && maxTTFT > 0 && *h.TTFTMs > maxTTFT {
		return false
	}
	return true
}

func candidatesForTier(tiers TKAutoRouteTierModels, tier string) []string {
	switch tier {
	case TKAutoRouteTierSimple:
		return tiers.Simple
	case TKAutoRouteTierComplex:
		return tiers.Complex
	default:
		return tiers.Medium
	}
}

func fallbackTierOrder(primary string) []string {
	switch primary {
	case TKAutoRouteTierSimple:
		return []string{TKAutoRouteTierMedium, TKAutoRouteTierComplex}
	case TKAutoRouteTierComplex:
		return []string{TKAutoRouteTierMedium, TKAutoRouteTierSimple}
	default:
		return []string{TKAutoRouteTierComplex, TKAutoRouteTierSimple}
	}
}

func rankAutoQualityCandidates(cfg TKAutoRoutingConfig, candidates []string) []string {
	if len(candidates) <= 1 || len(cfg.HealthOverrides) == 0 {
		return candidates
	}
	type ranked struct {
		model  string
		score  float64
		ttftMs float64
		idx    int
	}
	items := make([]ranked, 0, len(candidates))
	for i, m := range candidates {
		sc := 1.0
		ttft := 5000.0
		if h, ok := cfg.HealthOverrides[strings.ToLower(strings.TrimSpace(m))]; ok {
			if h.Score != nil {
				sc = *h.Score
			}
			if h.TTFTMs != nil && *h.TTFTMs > 0 {
				ttft = *h.TTFTMs
			}
		}
		items = append(items, ranked{model: m, score: sc, ttftMs: ttft, idx: i})
	}
	sort.SliceStable(items, func(i, j int) bool {
		if math.Abs(items[i].score-items[j].score) > 1e-6 {
			return items[i].score > items[j].score
		}
		if math.Abs(items[i].ttftMs-items[j].ttftMs) > 50.0 {
			return items[i].ttftMs < items[j].ttftMs
		}
		return items[i].idx < items[j].idx
	})
	out := make([]string, len(items))
	for i := range items {
		out[i] = items[i].model
	}
	return out
}

func selectHealthyTKAutoCandidateWithScope(
	cfg TKAutoRoutingConfig,
	mode, tier string,
	admit func(string) bool,
) (model, healthNote string, err error) {
	return selectHealthyTKAutoCandidateWithScopeAndHarness(cfg, mode, tier, "", admit)
}

func selectHealthyTKAutoCandidateWithScopeAndHarness(
	cfg TKAutoRoutingConfig,
	mode, tier, harness string,
	admit func(string) bool,
) (model, healthNote string, err error) {
	tiers, ok := cfg.Modes[mode]
	if !ok {
		tiers = DefaultTKAutoRoutingConfig().Modes[TKAutoRouteModeAuto]
	}

	primary := candidatesForTier(tiers, tier)
	orderedPrimary := primary
	if mode == TKAutoRouteModeAutoQuality {
		orderedPrimary = rankAutoQualityCandidates(cfg, primary)
	}
	orderedPrimary = orderCandidatesByTKHarnessWeights(orderedPrimary, harness, cfg.HarnessWeights)

	skippedUnhealthy := false
	skippedKeyScope := false
	for _, candidate := range orderedPrimary {
		if !tkAutoAdmitsCandidate(admit, candidate) {
			skippedKeyScope = true
			continue
		}
		if !tkAutoModelHealthy(cfg, candidate) {
			skippedUnhealthy = true
			continue
		}
		var notes []string
		if skippedUnhealthy || (mode == TKAutoRouteModeAutoQuality && len(primary) > 0 && !strings.EqualFold(candidate, primary[0])) {
			notes = append(notes, "health_reroute")
		}
		if skippedKeyScope {
			notes = append(notes, "key_scope_filtered")
		}
		return candidate, strings.Join(notes, "+"), nil
	}

	// All admitted candidates in primary tier were unhealthy or filtered out by Key scope: try adjacent tiers.
	for _, fbTier := range fallbackTierOrder(tier) {
		fbList := candidatesForTier(tiers, fbTier)
		if mode == TKAutoRouteModeAutoQuality {
			fbList = rankAutoQualityCandidates(cfg, fbList)
		}
		for _, candidate := range fbList {
			if !tkAutoAdmitsCandidate(admit, candidate) {
				continue
			}
			if tkAutoModelHealthy(cfg, candidate) {
				if skippedUnhealthy && !skippedKeyScope {
					return candidate, "health_tier_fallback_" + fbTier, nil
				}
				if skippedUnhealthy && skippedKeyScope {
					return candidate, "health_tier_fallback_" + fbTier + "+key_scope_filtered", nil
				}
				return candidate, "key_scope_tier_fallback_" + fbTier, nil
			}
			skippedUnhealthy = true
		}
	}

	// Safe fallback among Key-admitted non-disabled candidates.
	for _, candidate := range orderedPrimary {
		if tkAutoAdmitsCandidate(admit, candidate) && !tkAutoModelDisabled(cfg, candidate) {
			return candidate, "all_unhealthy_safe_fallback", nil
		}
	}
	for _, fbTier := range fallbackTierOrder(tier) {
		for _, candidate := range candidatesForTier(tiers, fbTier) {
			if tkAutoAdmitsCandidate(admit, candidate) && !tkAutoModelDisabled(cfg, candidate) {
				return candidate, "all_unhealthy_safe_fallback", nil
			}
		}
	}

	// If a Key-Scope predicate rejected EVERY configured candidate across all tiers,
	// fail closed cleanly instead of rewriting to an unauthorized model that 403s downstream.
	if admit != nil {
		for _, candidate := range orderedPrimary {
			if tkAutoAdmitsCandidate(admit, candidate) {
				return candidate, "all_disabled_safe_fallback", nil
			}
		}
		return "", "", ErrTKAutoRoutingDenied
	}

	if len(orderedPrimary) > 0 {
		return orderedPrimary[0], "all_disabled_safe_fallback", nil
	}
	defaults := DefaultTKAutoRoutingConfig().Modes[TKAutoRouteModeAuto]
	if len(defaults.Medium) > 0 {
		return defaults.Medium[0], "default_safe_fallback", nil
	}
	return "claude-sonnet-5-5", "default_safe_fallback", nil
}

func pickHealthyClaudeCandidateWithScope(cfg TKAutoRoutingConfig, mode string, admit func(string) bool) (string, bool) {
	tiers, ok := cfg.Modes[mode]
	if !ok {
		tiers = DefaultTKAutoRoutingConfig().Modes[TKAutoRouteModeAuto]
	}
	for _, list := range [][]string{tiers.Complex, tiers.Medium, tiers.Simple} {
		for _, candidate := range list {
			if strings.HasPrefix(strings.ToLower(candidate), "claude-") &&
				tkAutoAdmitsCandidate(admit, candidate) &&
				tkAutoModelHealthy(cfg, candidate) {
				return candidate, true
			}
		}
	}
	return "", false
}

// --- GatewayService & UniversalRoutingResolver post-construction setters & helpers ---

// SetAutoRouter wires the Stage 2 smart auto-router onto GatewayService.
func (s *GatewayService) SetAutoRouter(router *TKAutoRouter) {
	if s != nil {
		s.tkAutoRouter = router
	}
}

// HasAutoRouter reports whether TKAutoRouter is wired onto GatewayService.
func (s *GatewayService) HasAutoRouter() bool {
	return s != nil && s.tkAutoRouter != nil
}

// AutoRouter returns the wired TKAutoRouter (may be nil).
func (s *GatewayService) AutoRouter() *TKAutoRouter {
	if s == nil {
		return nil
	}
	return s.tkAutoRouter
}

// SetAutoRoutingConfig installs a static TKAutoRoutingConfig on GatewayService
// (primarily for unit tests).
func (s *GatewayService) SetAutoRoutingConfig(cfg TKAutoRoutingConfig) {
	if s == nil {
		return
	}
	if s.tkAutoRouter == nil {
		var lookup TKAutoModelPriceLookup
		if s.billingService != nil {
			lookup = s.billingService.GetModelPricing
		}
		s.tkAutoRouter = NewTKAutoRouter(nil, nil, lookup)
	}
	s.tkAutoRouter.SetStaticConfig(cfg)
}

// SetAutoRouter wires the Stage 2 smart auto-router onto UniversalRoutingResolver.
func (r *UniversalRoutingResolver) SetAutoRouter(router *TKAutoRouter) {
	if r == nil {
		return
	}
	r.mu.Lock()
	r.autoRouter = router
	r.mu.Unlock()
}

// HasAutoRouter reports whether TKAutoRouter is wired onto UniversalRoutingResolver
// (directly or via candidateGateway).
func (r *UniversalRoutingResolver) HasAutoRouter() bool {
	return r.AutoRouter() != nil
}

// AutoRouter returns the active TKAutoRouter attached to this resolver.
func (r *UniversalRoutingResolver) AutoRouter() *TKAutoRouter {
	if r == nil {
		return nil
	}
	r.mu.RLock()
	router := r.autoRouter
	gw := r.candidateGateway
	r.mu.RUnlock()
	if router != nil {
		return router
	}
	if gw != nil {
		return gw.AutoRouter()
	}
	return nil
}

// ResolveAutoRoute resolves a virtual tokenkey/auto* model using the wired
// TKAutoRouter. Fail-closed (ErrTKAutoRoutingDenied) when no router is wired.
func (r *UniversalRoutingResolver) ResolveAutoRoute(ctx context.Context, input TKAutoRouteInput) (*TKAutoRouteDecision, error) {
	router := r.AutoRouter()
	if router == nil {
		return nil, ErrTKAutoRoutingDenied
	}
	return router.Resolve(ctx, input)
}

// AutoRouteModelAdmitter returns a request-scoped predicate filtering auto-router
// candidate models against the caller APIKey's actual group entitlement,
// ModelAllowlist, Channel model restrictions, subscription usability, and live
// platform/account capability span (including PlatformComposite concrete accounts).
// Returns nil when no group/span constraint is wired (fail-open for bare unit tests).
func (r *UniversalRoutingResolver) AutoRouteModelAdmitter(
	ctx context.Context,
	key *APIKey,
	shape UniversalShape,
	forcedPlatform string,
) func(model string) bool {
	return r.AutoRouteModelAdmitterForRequest(ctx, key, shape, "", nil, forcedPlatform)
}

// AutoRouteModelAdmitterForRequest builds the candidate model eligibility predicate
// with the live request path and JSON body bound into protocolrouter so input
// modality (image/PDF/audio) and protocol conversion plans are verified before
// admitting a candidate model.
func (r *UniversalRoutingResolver) AutoRouteModelAdmitterForRequest(
	ctx context.Context,
	key *APIKey,
	shape UniversalShape,
	requestPath string,
	body []byte,
	forcedPlatform string,
) func(model string) bool {
	if r == nil || key == nil {
		if key != nil && key.ModelAllowlistEnabled() {
			return func(model string) bool {
				model = strings.TrimSpace(model)
				return model != "" && key.ModelAllowlist.Allows(model)
			}
		}
		return nil
	}
	wrapKeyAllowlist := func(fn func(string) bool) func(string) bool {
		if !key.ModelAllowlistEnabled() {
			return fn
		}
		return func(model string) bool {
			model = strings.TrimSpace(model)
			if model == "" || !key.ModelAllowlist.Allows(model) {
				return false
			}
			if fn == nil {
				return true
			}
			return fn(model)
		}
	}
	cachedCtx := withUniversalCapabilityAccountCache(ctx)
	var baseReq protocolrouter.CanonicalRequest
	var hasBaseProfile bool
	if strings.TrimSpace(requestPath) != "" && len(body) > 0 {
		baseCtx := r.WithRequest(cachedCtx, shape, requestPath, TKAutoRouteModelGeneral, body)
		baseReq, hasBaseProfile = ProtocolRoutingRequest(baseCtx)
	}
	evalContextForModel := func(effectiveModel string) context.Context {
		if hasBaseProfile {
			return r.WithRequestProfile(cachedCtx, shape, requestPath, effectiveModel, body, baseReq.Profile())
		}
		if strings.TrimSpace(requestPath) != "" && len(body) > 0 {
			return r.WithRequest(cachedCtx, shape, requestPath, effectiveModel, body)
		}
		return cachedCtx
	}
	var groups []Group
	if !key.IsUniversal() {
		if key.Group == nil {
			return wrapKeyAllowlist(nil)
		}
		if !key.Group.IsActive() {
			return func(string) bool { return false }
		}
		groups = []Group{*key.Group}
	} else {
		if r.lister == nil {
			return wrapKeyAllowlist(nil)
		}
		span, err := r.span(cachedCtx, key.UserID)
		if err != nil {
			return wrapKeyAllowlist(nil)
		}
		if len(span) == 0 {
			return func(string) bool { return false }
		}
		for i := range span {
			if !span[i].IsActive() || isUniversalProbeGroup(span[i]) {
				continue
			}
			if usable, uErr := r.subscriptionGroupUsable(cachedCtx, key.UserID, &span[i]); uErr != nil || !usable {
				continue
			}
			groups = append(groups, span[i])
		}
		if len(groups) == 0 {
			return func(string) bool { return false }
		}
	}

	_, supportProvider := r.providerSnapshot()
	r.mu.RLock()
	gw := r.candidateGateway
	r.mu.RUnlock()

	type channelCacheEntry struct {
		lookup *channelLookup
		loaded bool
	}
	channelMemo := make(map[int64]channelCacheEntry, len(groups))
	compositeAccountsMemo := make(map[int64][]Account)

	loadGroupChannel := func(groupID int64) *channelLookup {
		if gw == nil || gw.channelService == nil {
			return nil
		}
		if cached, ok := channelMemo[groupID]; ok && cached.loaded {
			return cached.lookup
		}
		lookup, err := gw.channelService.lookupGroupChannel(cachedCtx, groupID)
		if err != nil {
			lookup = nil
		}
		channelMemo[groupID] = channelCacheEntry{lookup: lookup, loaded: true}
		return lookup
	}

	compositeSupportsModel := func(evalCtx context.Context, groupID int64, effectiveModel string) (serves bool, evaluated bool) {
		if gw == nil || gw.accountRepo == nil {
			return false, false
		}
		accounts, ok := compositeAccountsMemo[groupID]
		if !ok {
			var err error
			if lister, isBatch := gw.accountRepo.(candidateAccountLister); isBatch {
				accounts, err = lister.ListCandidateAccounts(cachedCtx, []int64{groupID})
			} else {
				accounts, err = gw.accountRepo.ListAllWithFilters(cachedCtx, "", "", "", "", groupID, "", 0)
			}
			if err != nil {
				return false, false
			}
			compositeAccountsMemo[groupID] = accounts
		}
		byPlatform := make(map[string][]Account, 4)
		for i := range accounts {
			acc := &accounts[i]
			if !acc.Schedulable || (acc.Status != StatusActive && acc.Status != StatusError) {
				continue
			}
			if forcedPlatform != "" && acc.Platform != forcedPlatform {
				continue
			}
			if acc.Platform == "" || acc.Platform == PlatformComposite {
				continue
			}
			byPlatform[acc.Platform] = append(byPlatform[acc.Platform], *acc)
		}
		if len(byPlatform) == 0 {
			return false, true
		}
		for plat, platAccounts := range byPlatform {
			if gw.universalAccountsSupportRequest(evalCtx, platAccounts, true, plat, effectiveModel, shape) {
				return true, true
			}
		}
		return false, true
	}

	memo := make(map[string]bool, 8)
	return func(candidateModel string) bool {
		candidateModel = strings.TrimSpace(candidateModel)
		if candidateModel == "" {
			return false
		}
		lowerKey := strings.ToLower(candidateModel)
		if res, ok := memo[lowerKey]; ok {
			return res
		}
		if key.ModelAllowlistEnabled() && !key.ModelAllowlist.Allows(candidateModel) {
			memo[lowerKey] = false
			return false
		}
		admitted := false
		for i := range groups {
			g := &groups[i]
			if forcedPlatform != "" && g.Platform != PlatformComposite && g.Platform != forcedPlatform {
				continue
			}
			if !universalGroupAllowsShape(*g, shape) {
				continue
			}
			if !g.ModelAllowlist.Allows(candidateModel) {
				continue
			}
			effectiveModel := candidateModel
			if !key.IsUniversal() && g.Platform == PlatformComposite && gw != nil && gw.compositeResolver != nil {
				if dec, cErr := gw.compositeResolver.Resolve(cachedCtx, g.ID, effectiveModel, CompositeRouteEndpointMessages); cErr == nil && dec.Matched && dec.Source == CompositeRouteSourceExplicit {
					effectiveModel = dec.UpstreamModel
				}
			}
			if lookup := loadGroupChannel(g.ID); lookup != nil {
				mapped := resolveMapping(lookup, g.ID, effectiveModel)
				billingModel := billingModelForRestriction(mapped.BillingModelSource, candidateModel, mapped.MappedModel)
				if billingModel != "" && checkRestricted(lookup, g.ID, billingModel) {
					continue
				}
				if strings.TrimSpace(mapped.MappedModel) != "" {
					effectiveModel = strings.TrimSpace(mapped.MappedModel)
				}
			}

			evalCtx := evalContextForModel(effectiveModel)

			if g.Platform == PlatformComposite {
				if serves, evaluated := compositeSupportsModel(evalCtx, g.ID, effectiveModel); evaluated {
					if serves {
						admitted = true
						break
					}
					continue
				}
				if tkAutoGroupPlatformMatchesModelFamily(g, effectiveModel) {
					admitted = true
					break
				}
				continue
			}

			// Concrete-platform group: prefer cached strict check first to deduplicate account loads.
			if gw != nil && gw.accountRepo != nil {
				if serves, err := gw.UniversalGroupSupportsRequestStrict(evalCtx, g.ID, g.Platform, effectiveModel, shape); err == nil {
					if serves {
						admitted = true
						break
					}
					continue
				}
			}
			if supportProvider != nil {
				if serves, known := supportProvider(evalCtx, &g.ID, g.Platform, effectiveModel, shape); known {
					if serves {
						admitted = true
						break
					}
					continue
				}
			}
			if tkAutoGroupPlatformMatchesModelFamily(g, effectiveModel) {
				admitted = true
				break
			}
		}
		memo[lowerKey] = admitted
		return admitted
	}
}

func tkAutoGroupPlatformMatchesModelFamily(g *Group, model string) bool {
	if g == nil {
		return true
	}
	platform := strings.ToLower(strings.TrimSpace(g.Platform))
	lowerModel := strings.ToLower(strings.TrimSpace(model))
	if platform == "" || platform == PlatformComposite || platform == PlatformNewAPI {
		return true
	}
	if _, mapped := g.MessagesDispatchModelConfig.ExactModelMappings[model]; mapped {
		return true
	}
	switch platform {
	case PlatformAnthropic:
		return strings.HasPrefix(lowerModel, "claude-")
	case PlatformOpenAI:
		return strings.HasPrefix(lowerModel, "gpt-") || strings.HasPrefix(lowerModel, "o1") || strings.HasPrefix(lowerModel, "o3") || strings.HasPrefix(lowerModel, "o4") || strings.HasPrefix(lowerModel, "codex")
	case PlatformGemini, PlatformAntigravity:
		return strings.HasPrefix(lowerModel, "gemini-") || strings.HasPrefix(lowerModel, "claude-")
	case "deepseek":
		return strings.HasPrefix(lowerModel, "deepseek-")
	case "zhipu":
		return strings.HasPrefix(lowerModel, "glm-")
	case "kimi", "moonshot":
		return strings.HasPrefix(lowerModel, "kimi-") || strings.HasPrefix(lowerModel, "moonshot-")
	case "qwen", "dashscope":
		return strings.HasPrefix(lowerModel, "qwen")
	case "doubao", "volcengine":
		return strings.HasPrefix(lowerModel, "doubao-")
	default:
		return true
	}
}

// AutoRouteSessionHash computes a stable multi-turn conversation session key
// for Layer 0 sticky lock, reusing TokenKey's existing session hashers when
// wired and falling back to a bounded deterministic first-turn prefix hash.
func (r *UniversalRoutingResolver) AutoRouteSessionHash(c *gin.Context, key *APIKey, shape UniversalShape, body []byte) string {
	var apiKeyID int64
	if key != nil {
		apiKeyID = key.ID
	}
	if r != nil {
		r.mu.RLock()
		gw := r.candidateGateway
		openaiGw := r.candidateOpenAI
		r.mu.RUnlock()

		if shape == ShapeAnthropicMessages || shape == ShapeAnthropicCountTokens || shape == ShapeGemini {
			if gw != nil {
				platform := PlatformAnthropic
				if shape == ShapeGemini {
					platform = PlatformGemini
				}
				if parsed, err := ParseGatewayRequest(NewRequestBodyRef(body), platform); err == nil {
					if c != nil && c.Request != nil {
						parsed.ExplicitStickyKey = StickyKeyFromClientHeaders(c.Request.Header)
						parsed.SessionContext = &SessionContext{
							ClientIP:  ip.GetClientIP(c),
							UserAgent: c.GetHeader("User-Agent"),
							APIKeyID:  apiKeyID,
						}
					}
					if h := strings.TrimSpace(gw.GenerateSessionHash(parsed)); h != "" {
						return h
					}
				}
			}
		} else if openaiGw != nil && c != nil {
			if h := strings.TrimSpace(openaiGw.GenerateSessionHash(c, body)); h != "" {
				return h
			}
		}
	}
	return tkAutoFallbackSessionHash(c, apiKeyID, body)
}

func tkAutoFallbackSessionHash(c *gin.Context, apiKeyID int64, body []byte) string {
	if c != nil && c.Request != nil {
		if sticky := StickyKeyFromClientHeaders(c.Request.Header); sticky.Value != "" {
			sum := sha256.Sum256([]byte("hdr:" + sticky.Value))
			return hex.EncodeToString(sum[:12])
		}
	}
	if len(body) == 0 {
		return ""
	}
	if userID := strings.TrimSpace(gjson.GetBytes(body, "metadata.user_id").String()); userID != "" {
		sum := sha256.Sum256([]byte("meta:" + userID))
		return hex.EncodeToString(sum[:12])
	}
	if cacheKey := strings.TrimSpace(gjson.GetBytes(body, "prompt_cache_key").String()); cacheKey != "" {
		sum := sha256.Sum256([]byte("pck:" + cacheKey))
		return hex.EncodeToString(sum[:12])
	}
	// Stable prefix anchor: apiKeyID + system prompt + first message (stays stable as turns append).
	var seed strings.Builder
	_, _ = seed.WriteString(strconv.FormatInt(apiKeyID, 10))
	_ = seed.WriteByte('|')
	if sys := gjson.GetBytes(body, "system"); sys.Exists() {
		_, _ = seed.WriteString(truncateUTF8Prefix(sys.Raw, tkAutoFallbackHashMaxInputBytes/2))
	}
	_ = seed.WriteByte('|')
	for _, field := range []string{"messages.0", "input.0", "contents.0"} {
		if first := gjson.GetBytes(body, field); first.Exists() {
			_, _ = seed.WriteString(truncateUTF8Prefix(first.Raw, tkAutoFallbackHashMaxInputBytes/2))
			break
		}
	}
	if seed.Len() <= len(strconv.FormatInt(apiKeyID, 10))+2 {
		return ""
	}
	sum := sha256.Sum256([]byte(seed.String()))
	return hex.EncodeToString(sum[:12])
}
