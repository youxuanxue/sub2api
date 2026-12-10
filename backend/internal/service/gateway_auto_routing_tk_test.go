//go:build unit

package service

import (
	"context"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

type memoryAutoStickyCache struct {
	mu      sync.Mutex
	entries map[string]string
	ttls    map[string]int
	gets    int
	sets    int
}

func newMemoryAutoStickyCache() *memoryAutoStickyCache {
	return &memoryAutoStickyCache{
		entries: make(map[string]string),
		ttls:    make(map[string]int),
	}
}

func (m *memoryAutoStickyCache) GetStickyModel(_ context.Context, sessionKey string) (string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.gets++
	return m.entries[sessionKey], nil
}

func (m *memoryAutoStickyCache) SetStickyModel(_ context.Context, sessionKey string, model string, ttlSec int) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.sets++
	m.entries[sessionKey] = model
	m.ttls[sessionKey] = ttlSec
	return nil
}

type fakeAutoSettingPubSub struct {
	mu       sync.Mutex
	handlers []func()
}

func (f *fakeAutoSettingPubSub) Publish(_ context.Context) error {
	f.mu.Lock()
	hs := append([]func(){}, f.handlers...)
	f.mu.Unlock()
	for _, h := range hs {
		h()
	}
	return nil
}

func (f *fakeAutoSettingPubSub) Subscribe(_ context.Context, handler func()) {
	f.mu.Lock()
	f.handlers = append(f.handlers, handler)
	f.mu.Unlock()
}

func TestParseTKAutoRoutingConfig_DefaultsAndNormalization(t *testing.T) {
	cfg, err := ParseTKAutoRoutingConfig("")
	require.NoError(t, err)
	require.False(t, cfg.Enabled, "must be fail-closed by default")
	require.Equal(t, 900, cfg.StickyTTLSec)
	require.Equal(t, []string{"deepseek-v4.1-flash", "glm-5.3-flash", "gpt-6-luna"}, cfg.Modes[TKAutoRouteModeAuto].Simple)
	require.Equal(t, []string{"claude-sonnet-5-5", "gpt-6.1-sol", "kimi-k3"}, cfg.Modes[TKAutoRouteModeAuto].Medium)
	require.Equal(t, []string{"claude-opus-5-5", "gpt-6.2-astra", "claude-sonnet-5-5"}, cfg.Modes[TKAutoRouteModeAuto].Complex)

	raw := `{
		"enabled": true,
		"allowed_user_ids": [101, 101, -5, 202],
		"allowed_api_key_ids": [9001, 0],
		"sticky_ttl_sec": 600,
		"baseline_model_price_per_1m": 20.0,
		"modes": {
			"AUTO": {
				"simple": ["tokenkey/auto", "glm-5.3-flash", "glm-5.3-flash"]
			}
		},
		"health_overrides": {
			"CLAUDE-SONNET-5-5": {"score": 0.4, "ttft_ms": 9500, "disabled": true, "min_score": 0.7}
		}
	}`
	parsed, err := ParseTKAutoRoutingConfig(raw)
	require.NoError(t, err)
	require.True(t, parsed.Enabled)
	require.Equal(t, []int64{101, 202}, parsed.AllowedUserIDs)
	require.Equal(t, []int64{9001}, parsed.AllowedAPIKeyIDs)
	require.Equal(t, 600, parsed.StickyTTLSec)
	require.Equal(t, []string{"glm-5.3-flash"}, parsed.Modes[TKAutoRouteModeAuto].Simple, "virtual auto models must be stripped from candidates")
	require.Equal(t, []string{"claude-sonnet-5-5", "gpt-6.1-sol", "kimi-k3"}, parsed.Modes[TKAutoRouteModeAuto].Medium, "unspecified tiers keep defaults")
	h := parsed.HealthOverrides["claude-sonnet-5-5"]
	require.True(t, h.Disabled)
	require.NotNil(t, h.Score)
	require.Equal(t, 0.4, *h.Score)
	require.NotNil(t, h.MinScore)
	require.Equal(t, 0.7, *h.MinScore)
}

func TestTKAutoRoutingConfigStore_HotReloadAndCorruptPreservation(t *testing.T) {
	var mu sync.Mutex
	raw := `{"enabled": true, "allowed_user_ids": [7]}`
	getter := func(_ context.Context) (string, bool) {
		mu.Lock()
		defer mu.Unlock()
		return raw, true
	}

	store := newTKAutoRoutingConfigStore(getter)
	bus := &fakeAutoSettingPubSub{}
	require.NoError(t, store.Reload(context.Background()))
	store.Subscribe(context.Background(), bus)

	cfg := store.Get(context.Background())
	require.True(t, cfg.Enabled)
	require.Equal(t, []int64{7}, cfg.AllowedUserIDs)

	// Corrupt JSON pushed via pubsub must preserve last-known-good snapshot.
	mu.Lock()
	raw = `{not-valid-json`
	mu.Unlock()
	require.NoError(t, bus.Publish(context.Background()))
	cfg = store.Get(context.Background())
	require.True(t, cfg.Enabled)
	require.Equal(t, []int64{7}, cfg.AllowedUserIDs)

	// Valid hot-reload via pubsub updates immediately.
	mu.Lock()
	raw = `{"enabled": true, "allowed_user_ids": [7, 8], "health_overrides": {"deepseek-v4.1-flash": {"disabled": true}}}`
	mu.Unlock()
	require.NoError(t, bus.Publish(context.Background()))
	cfg = store.Get(context.Background())
	require.Equal(t, []int64{7, 8}, cfg.AllowedUserIDs)
	require.True(t, cfg.HealthOverrides["deepseek-v4.1-flash"].Disabled)
}

func TestTKAutoRouter_FailClosedAndAllowlist(t *testing.T) {
	ctx := context.Background()
	router := NewTKAutoRouter(nil, nil, nil)

	// Default config: enabled=false -> denied.
	_, err := router.Resolve(ctx, TKAutoRouteInput{
		UserID:         1,
		APIKeyID:       10,
		RequestedModel: TKAutoRouteModelGeneral,
		Body:           []byte(`{"model":"tokenkey/auto","messages":[{"role":"user","content":"hi"}]}`),
	})
	require.ErrorIs(t, err, ErrTKAutoRoutingDenied)

	// Enabled with strict allowlist -> non-allowlisted caller denied, allowlisted user/key allowed.
	router.SetStaticConfig(TKAutoRoutingConfig{
		Enabled:          true,
		AllowedUserIDs:   []int64{42},
		AllowedAPIKeyIDs: []int64{99},
	})

	_, err = router.Resolve(ctx, TKAutoRouteInput{
		UserID:         1,
		APIKeyID:       10,
		RequestedModel: TKAutoRouteModelGeneral,
		Body:           []byte(`{"model":"tokenkey/auto","messages":[{"role":"user","content":"hi"}]}`),
	})
	require.ErrorIs(t, err, ErrTKAutoRoutingDenied)

	d1, err := router.Resolve(ctx, TKAutoRouteInput{
		UserID:         42,
		APIKeyID:       10,
		RequestedModel: TKAutoRouteModelGeneral,
		Body:           []byte(`{"model":"tokenkey/auto","messages":[{"role":"user","content":"Translate hello to Spanish"}]}`),
	})
	require.NoError(t, err)
	require.Equal(t, "deepseek-v4.1-flash", d1.ResolvedModel)

	d2, err := router.Resolve(ctx, TKAutoRouteInput{
		UserID:         1,
		APIKeyID:       99,
		RequestedModel: TKAutoRouteModelCode,
		Body:           []byte(`{"model":"tokenkey/auto-code","messages":[{"role":"user","content":"Implement a concurrent LRU cache in Go"}]}`),
	})
	require.NoError(t, err)
	require.Equal(t, "claude-sonnet-5-5", d2.ResolvedModel)
}

func TestTKAutoRouter_Layer1Classifier_AutoMode(t *testing.T) {
	ctx := context.Background()
	router := NewTKAutoRouter(nil, nil, func(model string) (*ModelPricing, error) {
		switch model {
		case "deepseek-v4.1-flash":
			return &ModelPricing{InputPricePerToken: 0.15e-6, OutputPricePerToken: 0.60e-6}, nil
		case "claude-sonnet-5-5":
			return &ModelPricing{InputPricePerToken: 2.0e-6, OutputPricePerToken: 10.0e-6}, nil
		case "claude-opus-5-5":
			return &ModelPricing{InputPricePerToken: 4.0e-6, OutputPricePerToken: 20.0e-6}, nil
		default:
			return nil, nil
		}
	})
	router.SetStaticConfig(TKAutoRoutingConfig{Enabled: true})

	// 1. Simple QA / translation -> fast eco tier + positive EstSavedUSD.
	simpleDec, err := router.Resolve(ctx, TKAutoRouteInput{
		UserID:         1,
		RequestedModel: TKAutoRouteModelGeneral,
		Body:           []byte(`{"model":"tokenkey/auto","messages":[{"role":"user","content":"Translate 'good morning' to Japanese."}]}`),
	})
	require.NoError(t, err)
	require.Equal(t, TKAutoRouteModeAuto, simpleDec.Mode)
	require.Equal(t, TKAutoRouteTierSimple, simpleDec.Tier)
	require.Equal(t, "deepseek-v4.1-flash", simpleDec.ResolvedModel)
	require.True(t, simpleDec.HasEstSavedUSD)
	require.Greater(t, simpleDec.EstSavedUSD, 0.0)

	// 2. Medium prompt with code fence + structured output -> medium tier.
	mediumDec, err := router.Resolve(ctx, TKAutoRouteInput{
		UserID:         1,
		RequestedModel: TKAutoRouteModelGeneral,
		Body: []byte(`{
			"model":"tokenkey/auto",
			"response_format":{"type":"json_schema"},
			"messages":[{"role":"user","content":"Review this handler:\n` + "```go\\nfunc handler() {}\\n```" + `"}]
		}`),
	})
	require.NoError(t, err)
	require.Equal(t, TKAutoRouteTierMedium, mediumDec.Tier)
	require.Equal(t, "claude-sonnet-5-5", mediumDec.ResolvedModel)

	// 3. Complex architecture / distributed concurrency + long context -> complex tier.
	longText := strings.Repeat("service node shard replication state ", 220)
	complexBody := `{"model":"tokenkey/auto","messages":[{"role":"user","content":"Design a distributed consensus architecture and prove deadlock freedom for this system:\n` + "```go\\nfunc lock() {}\\n```\\n" + longText + `"}]}`
	complexDec, err := router.Resolve(ctx, TKAutoRouteInput{
		UserID:         1,
		RequestedModel: TKAutoRouteModelGeneral,
		Body:           []byte(complexBody),
	})
	require.NoError(t, err)
	require.Equal(t, TKAutoRouteTierComplex, complexDec.Tier)
	require.Equal(t, "claude-opus-5-5", complexDec.ResolvedModel)
	require.Less(t, complexDec.Duration, 10*time.Millisecond)
}

func TestTKAutoRouter_Layer1Classifier_AutoCodeMode(t *testing.T) {
	ctx := context.Background()
	router := NewTKAutoRouter(nil, nil, nil)
	router.SetStaticConfig(TKAutoRoutingConfig{Enabled: true})

	// 1. Lightweight non-tool commit message / lint / explain -> offloaded to fast tier.
	offloadDec, err := router.Resolve(ctx, TKAutoRouteInput{
		UserID:         1,
		RequestedModel: TKAutoRouteModelCode,
		UserAgent:      "claude-cli/2.1.0",
		Body:           []byte(`{"model":"tokenkey/auto-code","messages":[{"role":"user","content":"Write a short git commit message for fixing a typo in README"}]}`),
	})
	require.NoError(t, err)
	require.Equal(t, TKAutoRouteModeAutoCode, offloadDec.Mode)
	require.Equal(t, TKAutoRouteTierSimple, offloadDec.Tier)
	require.Equal(t, "auto_code_lightweight_offload", offloadDec.Reason)
	require.Equal(t, "deepseek-v4.1-flash", offloadDec.ResolvedModel)

	// 2. Active coding agent with tools -> medium coding tier (claude-sonnet-5-5).
	agentDec, err := router.Resolve(ctx, TKAutoRouteInput{
		UserID:         1,
		RequestedModel: TKAutoRouteModelCode,
		UserAgent:      "cursor/0.49",
		Body: []byte(`{
			"model":"tokenkey/auto-code",
			"tools":[{"name":"read_file"},{"name":"edit_file"}],
			"messages":[{"role":"user","content":"Fix the nil pointer dereference in user_service.go"}]
		}`),
	})
	require.NoError(t, err)
	require.Equal(t, TKAutoRouteTierMedium, agentDec.Tier)
	require.Equal(t, "claude-sonnet-5-5", agentDec.ResolvedModel)

	// 3. Hard debugging with tools + stack trace + root cause analysis -> complex tier (claude-opus-5-5).
	hardDec, err := router.Resolve(ctx, TKAutoRouteInput{
		UserID:         1,
		RequestedModel: TKAutoRouteModelCode,
		IsClaudeCode:   true,
		Body: []byte(`{
			"model":"tokenkey/auto-code",
			"tools":[{"name":"bash"},{"name":"grep"},{"name":"edit"},{"name":"read"},{"name":"write"},{"name":"search"}],
			"messages":[{"role":"user","content":"Root cause analysis for goroutine 42 [semacquire] deadlock in distributed scheduler refactor"}]
		}`),
	})
	require.NoError(t, err)
	require.Equal(t, TKAutoRouteTierComplex, hardDec.Tier)
	require.Equal(t, "claude-opus-5-5", hardDec.ResolvedModel)
}

func TestTKAutoRouter_Layer0StickyGuardAndHealthOverride(t *testing.T) {
	ctx := context.Background()
	cache := newMemoryAutoStickyCache()
	router := NewTKAutoRouter(nil, cache, nil)
	router.SetStaticConfig(TKAutoRoutingConfig{Enabled: true})

	// Turn 1: medium coding request binds sticky session to claude-sonnet-5-5.
	turn1, err := router.Resolve(ctx, TKAutoRouteInput{
		UserID:         1,
		APIKeyID:       55,
		RequestedModel: TKAutoRouteModelCode,
		SessionKey:     "sess-xyz",
		Body: []byte(`{
			"model":"tokenkey/auto-code",
			"tools":[{"name":"edit_file"}],
			"messages":[{"role":"user","content":"Update auth middleware"}]
		}`),
	})
	require.NoError(t, err)
	require.Equal(t, "claude-sonnet-5-5", turn1.ResolvedModel)
	require.False(t, turn1.StickyHit)

	// Turn 2: active tool_result chain locks to claude-sonnet-5-5 even if prompt text looks simple!
	turn2, err := router.Resolve(ctx, TKAutoRouteInput{
		UserID:         1,
		APIKeyID:       55,
		RequestedModel: TKAutoRouteModelCode,
		SessionKey:     "sess-xyz",
		Body: []byte(`{
			"model":"tokenkey/auto-code",
			"messages":[
				{"role":"user","content":"Update auth middleware"},
				{"role":"assistant","content":[{"type":"tool_use","id":"1","name":"edit_file"}]},
				{"role":"user","content":[{"type":"tool_result","tool_use_id":"1","content":"ok"}]}
			]
		}`),
	})
	require.NoError(t, err)
	require.True(t, turn2.StickyHit)
	require.Equal(t, TKAutoRouteTierSticky, turn2.Tier)
	require.Equal(t, "cache_sticky_lock", turn2.Reason)
	require.Equal(t, "claude-sonnet-5-5", turn2.ResolvedModel)

	// Observatory marks claude-sonnet-5-5 disabled -> sticky lock breaks safely to healthy backup!
	router.SetStaticConfig(TKAutoRoutingConfig{
		Enabled: true,
		HealthOverrides: map[string]TKAutoModelHealth{
			"claude-sonnet-5-5": {Disabled: true},
		},
	})
	turn3, err := router.Resolve(ctx, TKAutoRouteInput{
		UserID:         1,
		APIKeyID:       55,
		RequestedModel: TKAutoRouteModelCode,
		SessionKey:     "sess-xyz",
		Body: []byte(`{
			"model":"tokenkey/auto-code",
			"messages":[
				{"role":"user","content":"Update auth middleware"},
				{"role":"assistant","content":[{"type":"tool_use","id":"1","name":"edit_file"}]},
				{"role":"user","content":[{"type":"tool_result","tool_use_id":"1","content":"ok"}]}
			]
		}`),
	})
	require.NoError(t, err)
	require.False(t, turn3.StickyHit)
	require.Equal(t, "gpt-6.1-sol", turn3.ResolvedModel)
	require.Contains(t, turn3.Reason, "sticky_disabled_reselect")
	require.Contains(t, turn3.Reason, "health_reroute")
}

func TestTKAutoRouter_ThinkingSignatureAffinityWithoutRedis(t *testing.T) {
	ctx := context.Background()
	router := NewTKAutoRouter(nil, nil, nil)
	router.SetStaticConfig(TKAutoRoutingConfig{
		Enabled: true,
		Modes: map[string]TKAutoRouteTierModels{
			TKAutoRouteModeAuto: {
				Simple:  []string{"deepseek-v4.1-flash"},
				Medium:  []string{"gpt-6.1-sol", "claude-sonnet-5-5"},
				Complex: []string{"gpt-6.2-astra", "claude-opus-5-5"},
			},
		},
	})

	dec, err := router.Resolve(ctx, TKAutoRouteInput{
		UserID:         1,
		RequestedModel: TKAutoRouteModelGeneral,
		Body: []byte(`{
			"model":"tokenkey/auto",
			"messages":[
				{"role":"user","content":"Continue"},
				{"role":"assistant","content":[{"type":"thinking","thinking":"...","signature":"sig_abc123"},{"type":"text","text":"step 1"}]},
				{"role":"user","content":"next step"}
			]
		}`),
	})
	require.NoError(t, err)
	require.Equal(t, "thinking_signature_affinity", dec.Reason)
	require.Equal(t, "claude-opus-5-5", dec.ResolvedModel, "must preserve Anthropic Claude affinity when thinking signature blocks exist")
}

func TestTKAutoRouter_ObservatoryHealthFilteringAndSafeFallback(t *testing.T) {
	ctx := context.Background()
	router := NewTKAutoRouter(nil, nil, nil)

	// 1. Score below min_score and TTFT above max_ttft_ms skip first two simple candidates.
	router.SetStaticConfig(TKAutoRoutingConfig{
		Enabled: true,
		HealthOverrides: map[string]TKAutoModelHealth{
			"deepseek-v4.1-flash": {Score: tkAutoFloat64Ptr(0.3)},    // below default 0.6
			"glm-5.3-flash":       {TTFTMs: tkAutoFloat64Ptr(12000)}, // above default 8000ms
		},
	})
	dec, err := router.Resolve(ctx, TKAutoRouteInput{
		UserID:         1,
		RequestedModel: TKAutoRouteModelGeneral,
		Body:           []byte(`{"model":"tokenkey/auto","messages":[{"role":"user","content":"hi"}]}`),
	})
	require.NoError(t, err)
	require.Equal(t, "gpt-6-luna", dec.ResolvedModel)
	require.Contains(t, dec.Reason, "health_reroute")

	// 2. All simple candidates degraded -> falls back to healthy medium tier model.
	router.SetStaticConfig(TKAutoRoutingConfig{
		Enabled: true,
		HealthOverrides: map[string]TKAutoModelHealth{
			"deepseek-v4.1-flash": {Disabled: true},
			"glm-5.3-flash":       {Score: tkAutoFloat64Ptr(40), MinScore: tkAutoFloat64Ptr(60)},
			"gpt-6-luna":          {TTFTMs: tkAutoFloat64Ptr(9999)},
		},
	})
	dec2, err := router.Resolve(ctx, TKAutoRouteInput{
		UserID:         1,
		RequestedModel: TKAutoRouteModelGeneral,
		Body:           []byte(`{"model":"tokenkey/auto","messages":[{"role":"user","content":"hi"}]}`),
	})
	require.NoError(t, err)
	require.Equal(t, "claude-sonnet-5-5", dec2.ResolvedModel)
	require.Contains(t, dec2.Reason, "health_tier_fallback_medium")

	// 3. Even if EVERY model in the catalog is unhealthy/disabled -> safe non-empty fallback.
	router.SetStaticConfig(TKAutoRoutingConfig{
		Enabled: true,
		Modes: map[string]TKAutoRouteTierModels{
			TKAutoRouteModeAuto: {
				Simple:  []string{"deepseek-v4.1-flash"},
				Medium:  []string{"claude-sonnet-5-5"},
				Complex: []string{"claude-opus-5-5"},
			},
		},
		HealthOverrides: map[string]TKAutoModelHealth{
			"deepseek-v4.1-flash": {Disabled: true},
			"claude-sonnet-5-5":   {Disabled: true},
			"claude-opus-5-5":     {Disabled: true},
		},
	})
	dec3, err := router.Resolve(ctx, TKAutoRouteInput{
		UserID:         1,
		RequestedModel: TKAutoRouteModelGeneral,
		Body:           []byte(`{"model":"tokenkey/auto","messages":[{"role":"user","content":"hi"}]}`),
	})
	require.NoError(t, err)
	require.Equal(t, "deepseek-v4.1-flash", dec3.ResolvedModel)
	require.Contains(t, dec3.Reason, "all_disabled_safe_fallback")
}
