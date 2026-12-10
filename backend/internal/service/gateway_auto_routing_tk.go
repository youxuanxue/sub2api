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
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/pkg/ip"
	"github.com/Wei-Shaw/sub2api/internal/pkg/logger"
	"github.com/gin-gonic/gin"
	"github.com/tidwall/gjson"
)

const (
	// Virtual model identifiers for TokenKey Smart Auto-Router MVP.
	TKAutoRouteModelGeneral = "tokenkey/auto"
	TKAutoRouteModelCode    = "tokenkey/auto-code"

	// Normalized auto-route modes.
	TKAutoRouteModeAuto     = "auto"
	TKAutoRouteModeAutoCode = "auto-code"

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

	defaultTKAutoStickyTTLSec          = 900 // 15 minutes
	defaultTKAutoStickyMinMessages     = 3
	defaultTKAutoStickyMinPromptChars  = 8000
	defaultTKAutoMinHealthScore        = 0.6
	defaultTKAutoMaxTTFTMs             = 8000.0
	defaultTKAutoBaselinePricePer1MUSD = 15.0

	tkAutoRoutingConfigTTL          = 60 * time.Second
	tkAutoScanMaxSystemBytes        = 1536
	tkAutoScanMaxMsgHeadBytes       = 1024
	tkAutoScanMaxMsgTailBytes       = 2048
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
)

// ParseTKAutoRouteMode parses a requested model name and returns the normalized
// auto-route mode ("auto" or "auto-code") when it matches a virtual auto model.
func ParseTKAutoRouteMode(model string) (string, bool) {
	switch strings.ToLower(strings.TrimSpace(model)) {
	case TKAutoRouteModelGeneral:
		return TKAutoRouteModeAuto, true
	case TKAutoRouteModelCode:
		return TKAutoRouteModeAutoCode, true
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
	BaselineModelPricePer1M *float64                         `json:"baseline_model_price_per_1m,omitempty"`
	Modes                   map[string]TKAutoRouteTierModels `json:"modes,omitempty"`
	HealthOverrides         map[string]TKAutoModelHealth     `json:"health_overrides,omitempty"`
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
		BaselineModelPricePer1M: tkAutoFloat64Ptr(defaultTKAutoBaselinePricePer1MUSD),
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

	for rawMode, tiers := range in.Modes {
		mode := strings.ToLower(strings.TrimSpace(rawMode))
		if mode != TKAutoRouteModeAuto && mode != TKAutoRouteModeAutoCode {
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
}

// TKAutoRouteFeatures captures deterministic request signals extracted in <0.5ms.
type TKAutoRouteFeatures struct {
	PromptChars               int
	SystemPromptChars         int
	MsgCount                  int
	ToolCount                 int
	HasToolResult             bool
	HasThinkingBlocks         bool
	HasExplicitReasoningParam bool
	HasStructuredOutput       bool
	HasMultimodal             bool
	IsCodingAgentUA           bool
	HasCodeMarkers            bool
	HasComplexReasoning       bool
	HasSimpleTaskHint         bool
}

// TKAutoRouteDecision records the routing outcome, transparent headers, and
// observability fields for a resolved virtual model request.
type TKAutoRouteDecision struct {
	RequestedModel  string
	ResolvedModel   string
	Mode            string
	Tier            string
	Reason          string
	ComplexityScore int
	Signals         []string
	StickyHit       bool
	EstSavedUSD     float64
	HasEstSavedUSD  bool
	Duration        time.Duration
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
	configStore *tkAutoRoutingConfigStore
	stickyCache AutoRoutingStickyCache
	priceLookup TKAutoModelPriceLookup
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
		configStore: store,
		stickyCache: stickyCache,
		priceLookup: priceLookup,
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

// Resolve resolves a virtual model (tokenkey/auto or tokenkey/auto-code) into a
// concrete model via Layer 0 sticky guard + Layer 1 multi-feature classifier +
// Observatory health overrides.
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
	scopedStickyKey := buildTKAutoStickyKey(mode, input.APIKeyID, input.SessionKey)

	// --- Layer 0: Cache-Aware Sticky Guard (<0.2ms) ---
	hasWarmCacheSignals := features.HasThinkingBlocks ||
		features.HasToolResult ||
		(features.MsgCount >= cfg.StickyMinMessages && features.PromptChars >= cfg.StickyMinPromptChars) ||
		(mode == TKAutoRouteModeAutoCode && features.MsgCount >= cfg.StickyMinMessages)

	stickyBypassedDisabled := false
	if scopedStickyKey != "" && r != nil && r.stickyCache != nil {
		if stickyModel, err := r.stickyCache.GetStickyModel(ctx, scopedStickyKey); err == nil {
			stickyModel = strings.TrimSpace(stickyModel)
			if stickyModel != "" && !IsTKAutoRouteModel(stickyModel) {
				if hasWarmCacheSignals || (mode == TKAutoRouteModeAutoCode && features.MsgCount >= 2) {
					if tkAutoModelDisabled(cfg, stickyModel) {
						stickyBypassedDisabled = true
					} else {
						// Best-effort TTL refresh on sticky hit.
						_ = r.stickyCache.SetStickyModel(ctx, scopedStickyKey, stickyModel, cfg.StickyTTLSec)
						decision := &TKAutoRouteDecision{
							RequestedModel: input.RequestedModel,
							ResolvedModel:  stickyModel,
							Mode:           mode,
							Tier:           TKAutoRouteTierSticky,
							Reason:         "cache_sticky_lock",
							Signals:        tkAutoStickySignals(features),
							StickyHit:      true,
							Duration:       time.Since(start),
						}
						r.populateEstimatedSavings(cfg, features, decision)
						return decision, nil
					}
				}
			}
		}
	}

	// --- Layer 1: Sub-millisecond Multi-Feature Classifier (<1ms) ---
	score, signals := scoreTKAutoRouteFeatures(features)
	if stickyBypassedDisabled {
		signals = append(signals, "sticky_bypassed_disabled")
	}

	// Anthropic thinking/signature continuity protection when no Redis sticky
	// lock exists: keep traffic on a healthy Claude model so signature blocks are
	// never forwarded to a non-Anthropic provider.
	if features.HasThinkingBlocks {
		if claudeModel, ok := pickHealthyClaudeCandidate(cfg, mode); ok {
			decision := &TKAutoRouteDecision{
				RequestedModel:  input.RequestedModel,
				ResolvedModel:   claudeModel,
				Mode:            mode,
				Tier:            TKAutoRouteTierComplex,
				Reason:          "thinking_signature_affinity",
				ComplexityScore: score,
				Signals:         signals,
				Duration:        time.Since(start),
			}
			r.persistSticky(ctx, scopedStickyKey, claudeModel, cfg.StickyTTLSec)
			r.populateEstimatedSavings(cfg, features, decision)
			return decision, nil
		}
	}

	tier, baseReason := classifyTKAutoRouteTier(mode, features, score)
	resolvedModel, healthNote := selectHealthyTKAutoCandidate(cfg, mode, tier)
	reason := baseReason
	if stickyBypassedDisabled {
		reason += "+sticky_disabled_reselect"
	}
	if healthNote != "" {
		reason += "+" + healthNote
	}

	decision := &TKAutoRouteDecision{
		RequestedModel:  input.RequestedModel,
		ResolvedModel:   resolvedModel,
		Mode:            mode,
		Tier:            tier,
		Reason:          reason,
		ComplexityScore: score,
		Signals:         signals,
		Duration:        time.Since(start),
	}
	r.persistSticky(ctx, scopedStickyKey, resolvedModel, cfg.StickyTTLSec)
	r.populateEstimatedSavings(cfg, features, decision)
	return decision, nil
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
	baselinePer1M := cfg.baselinePricePer1M()
	if baselinePer1M <= 0 {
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
	estTotalTokens := estInputTokens + estOutputTokens
	baselineCost := (float64(estTotalTokens) / 1_000_000.0) * baselinePer1M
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
	if f.MsgCount >= 3 {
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
			appendBoundedHeadGJSONText(&headBuf, msgsResult, tkAutoScanMaxMsgHeadBytes)
		} else if msgsResult.IsArray() {
			var last1, last2 gjson.Result
			msgsResult.ForEach(func(_, item gjson.Result) bool {
				f.MsgCount++
				role := strings.ToLower(strings.TrimSpace(item.Get("role").String()))
				itemType := strings.ToLower(strings.TrimSpace(item.Get("type").String()))
				if role == "system" || role == "developer" {
					f.SystemPromptChars += len(item.Raw)
					if sysBuf.Len() < tkAutoScanMaxSystemBytes {
						appendBoundedHeadGJSONText(&sysBuf, item, tkAutoScanMaxSystemBytes)
					}
				}
				if role == "tool" || itemType == "function_call_output" || itemType == "tool_result" {
					f.HasToolResult = true
				}
				if itemType == "thinking" || itemType == "redacted_thinking" {
					f.HasThinkingBlocks = true
				}
				// Inspect structured content/parts arrays for tool_result, thinking/signature, multimodal.
				inspectMessageItemSignals(item, &f)

				if headBuf.Len() < tkAutoScanMaxMsgHeadBytes && role != "system" && role != "developer" {
					appendBoundedHeadGJSONText(&headBuf, item, tkAutoScanMaxMsgHeadBytes)
				}
				last2 = last1
				last1 = item
				return true
			})
			if last1.Exists() {
				var lastParts []string
				collectTailStrings(last1, &lastParts, tkAutoScanMaxMsgTailBytes)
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
	scanText := joinBoundedScanBuffers(&sysBuf, &headBuf, &tailBuf)
	if scanText == "" && (len(sysRaw) > 0 || len(msgRaw) > 0) {
		scanText = extractBoundedTrafficProfileText(sysRaw, msgRaw, nil)
	}
	if scanText != "" {
		f.HasCodeMarkers = tkAutoCodeMarkerRe.MatchString(scanText)
		f.HasComplexReasoning = tkAutoComplexKeywordRe.MatchString(scanText)
		// Simple task hints are evaluated against user text (head+tail) to avoid
		// system prompt instructions falsely triggering simple offload.
		userText := joinBoundedScanBuffers(nil, &headBuf, &tailBuf)
		if userText == "" {
			userText = scanText
		}
		f.HasSimpleTaskHint = tkAutoSimpleKeywordRe.MatchString(userText)
	}

	return f
}

func inspectMessageItemSignals(item gjson.Result, f *TKAutoRouteFeatures) {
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

	switch {
	case f.PromptChars >= 24000:
		score += 4
		signals = append(signals, "long_context_24k")
	case f.PromptChars >= 6000:
		score += 2
		signals = append(signals, "medium_context_6k")
	case f.PromptChars <= 400 && f.MsgCount <= 2:
		score--
		signals = append(signals, "short_prompt")
	}

	switch {
	case f.MsgCount >= 8:
		score += 2
		signals = append(signals, "deep_multi_turn")
	case f.MsgCount >= 4:
		score++
		signals = append(signals, "multi_turn")
	}

	switch {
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

	if f.HasExplicitReasoningParam || f.HasThinkingBlocks {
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
	}
	if f.HasStructuredOutput {
		score++
		signals = append(signals, "structured_output")
	}
	switch {
	case f.SystemPromptChars >= 2000:
		score += 2
		signals = append(signals, "complex_system_prompt")
	case f.SystemPromptChars >= 500:
		score++
		signals = append(signals, "moderate_system_prompt")
	}
	if f.IsCodingAgentUA {
		score += 2
		signals = append(signals, "coding_agent_ua")
	}
	if f.HasMultimodal {
		score += 2
		signals = append(signals, "multimodal")
	}

	if f.HasSimpleTaskHint && f.ToolCount == 0 && !f.HasToolResult && !f.HasExplicitReasoningParam && !f.HasComplexReasoning && f.PromptChars < 3000 {
		score -= 2
		signals = append(signals, "simple_task_hint")
	}

	return score, signals
}

func classifyTKAutoRouteTier(mode string, f TKAutoRouteFeatures, score int) (tier, reason string) {
	if mode == TKAutoRouteModeAutoCode {
		// Offload lightweight non-tool lint/commit/explain queries to fast tier.
		lightweightNonTool := f.ToolCount == 0 &&
			!f.HasToolResult &&
			!f.HasExplicitReasoningParam &&
			!f.HasThinkingBlocks &&
			!f.HasComplexReasoning &&
			f.PromptChars < 2500 &&
			f.MsgCount <= 2
		if lightweightNonTool && f.HasSimpleTaskHint {
			return TKAutoRouteTierSimple, "auto_code_lightweight_offload"
		}
		if score >= 8 {
			return TKAutoRouteTierComplex, "auto_code_complex"
		}
		return TKAutoRouteTierMedium, "auto_code_standard"
	}

	// Balanced general auto-router ("auto").
	if score >= 6 {
		return TKAutoRouteTierComplex, "complexity_high"
	}
	if score >= 2 {
		return TKAutoRouteTierMedium, "complexity_medium"
	}
	return TKAutoRouteTierSimple, "complexity_simple"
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

func selectHealthyTKAutoCandidate(cfg TKAutoRoutingConfig, mode, tier string) (model, healthNote string) {
	tiers, ok := cfg.Modes[mode]
	if !ok {
		tiers = DefaultTKAutoRoutingConfig().Modes[TKAutoRouteModeAuto]
	}

	primary := candidatesForTier(tiers, tier)
	for i, candidate := range primary {
		if tkAutoModelHealthy(cfg, candidate) {
			if i > 0 {
				return candidate, "health_reroute"
			}
			return candidate, ""
		}
	}

	// All candidates in primary tier were unhealthy/disabled: try adjacent tiers.
	for _, fbTier := range fallbackTierOrder(tier) {
		for _, candidate := range candidatesForTier(tiers, fbTier) {
			if tkAutoModelHealthy(cfg, candidate) {
				return candidate, "health_tier_fallback_" + fbTier
			}
		}
	}

	// Safe fallback: prefer first non-disabled model in primary tier, else first
	// non-disabled model anywhere, else primary[0] so we never emit an empty model.
	for _, candidate := range primary {
		if !tkAutoModelDisabled(cfg, candidate) {
			return candidate, "all_unhealthy_safe_fallback"
		}
	}
	for _, fbTier := range fallbackTierOrder(tier) {
		for _, candidate := range candidatesForTier(tiers, fbTier) {
			if !tkAutoModelDisabled(cfg, candidate) {
				return candidate, "all_unhealthy_safe_fallback"
			}
		}
	}
	if len(primary) > 0 {
		return primary[0], "all_disabled_safe_fallback"
	}
	defaults := DefaultTKAutoRoutingConfig().Modes[TKAutoRouteModeAuto]
	if len(defaults.Medium) > 0 {
		return defaults.Medium[0], "default_safe_fallback"
	}
	return "claude-sonnet-5-5", "default_safe_fallback"
}

func pickHealthyClaudeCandidate(cfg TKAutoRoutingConfig, mode string) (string, bool) {
	tiers, ok := cfg.Modes[mode]
	if !ok {
		tiers = DefaultTKAutoRoutingConfig().Modes[TKAutoRouteModeAuto]
	}
	for _, list := range [][]string{tiers.Complex, tiers.Medium, tiers.Simple} {
		for _, candidate := range list {
			if strings.HasPrefix(strings.ToLower(candidate), "claude-") && tkAutoModelHealthy(cfg, candidate) {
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
