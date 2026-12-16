//go:build unit

package middleware

import (
	"bytes"
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"
	"go.uber.org/zap"
	"go.uber.org/zap/zaptest/observer"
)

type middlewareTestStickyCache struct {
	mu      sync.Mutex
	entries map[string]string
}

func newMiddlewareTestStickyCache() *middlewareTestStickyCache {
	return &middlewareTestStickyCache{entries: make(map[string]string)}
}

func (m *middlewareTestStickyCache) GetStickyModel(_ context.Context, key string) (string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.entries[key], nil
}

func (m *middlewareTestStickyCache) SetStickyModel(_ context.Context, key string, model string, _ int) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.entries[key] = model
	return nil
}

func newAutoRouteTestContext(method, path string, body []byte, headers map[string]string) (*gin.Context, *httptest.ResponseRecorder) {
	gin.SetMode(gin.TestMode)
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	req := httptest.NewRequest(method, path, bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	c.Request = req
	return c, w
}

func TestMaybeResolveUniversal_AutoRouteFailClosedWhenDisabledOrUnallowlisted(t *testing.T) {
	resolver := service.NewUniversalRoutingResolver(nil)
	router := service.NewTKAutoRouter(nil, nil, nil)
	resolver.SetAutoRouter(router)

	apiKey := &service.APIKey{ID: 11, UserID: 22}
	body := []byte(`{"model":"tokenkey/auto","messages":[{"role":"user","content":"hello"}]}`)

	// 1. Disabled by default -> 400 invalid_request_error without leaking internal config.
	c1, w1 := newAutoRouteTestContext(http.MethodPost, "/v1/chat/completions", body, nil)
	aborted := MaybeResolveUniversal(c1, apiKey, resolver)
	require.True(t, aborted)
	require.True(t, c1.IsAborted())
	require.Equal(t, http.StatusBadRequest, w1.Code)
	require.Equal(t, "invalid_request_error", gjson.GetBytes(w1.Body.Bytes(), "error.type").String())
	require.NotContains(t, w1.Body.String(), "allowlist")
	require.NotContains(t, w1.Body.String(), "disabled")

	// 2. Enabled but allowlisted to another user -> Anthropic shape 400 invalid_request_error.
	router.SetStaticConfig(service.TKAutoRoutingConfig{
		Enabled:        true,
		AllowedUserIDs: []int64{999},
	})
	c2, w2 := newAutoRouteTestContext(http.MethodPost, "/v1/messages", body, nil)
	aborted = MaybeResolveUniversal(c2, apiKey, resolver)
	require.True(t, aborted)
	require.Equal(t, http.StatusBadRequest, w2.Code)
	require.Equal(t, "invalid_request_error", gjson.GetBytes(w2.Body.Bytes(), "error.type").String())
	require.NotContains(t, w2.Body.String(), "999")
}

func TestMaybeResolveUniversal_AutoRouteRewritesBodySetsHeadersAndStickyLocks(t *testing.T) {
	resolver := service.NewUniversalRoutingResolver(nil)
	cache := newMiddlewareTestStickyCache()
	router := service.NewTKAutoRouter(nil, cache, func(model string) (*service.ModelPricing, error) {
		switch model {
		case "deepseek-v4.1-flash":
			return &service.ModelPricing{InputPricePerToken: 0.15e-6, OutputPricePerToken: 0.6e-6}, nil
		case "claude-sonnet-5-5":
			return &service.ModelPricing{InputPricePerToken: 2.0e-6, OutputPricePerToken: 10.0e-6}, nil
		default:
			return nil, nil
		}
	})
	router.SetStaticConfig(service.TKAutoRoutingConfig{
		Enabled:        true,
		AllowedUserIDs: []int64{22},
	})
	resolver.SetAutoRouter(router)

	apiKey := &service.APIKey{ID: 11, UserID: 22}

	// 1. Simple chat completion -> rewritten to deepseek-v4.1-flash + transparent headers.
	simpleBody := []byte(`{"model":"tokenkey/auto","messages":[{"role":"user","content":"Translate hello to French"}]}`)
	c1, w1 := newAutoRouteTestContext(http.MethodPost, "/v1/chat/completions", simpleBody, nil)
	aborted := MaybeResolveUniversal(c1, apiKey, resolver)
	require.False(t, aborted)

	rewritten1, err := io.ReadAll(c1.Request.Body)
	require.NoError(t, err)
	require.Equal(t, "deepseek-v4.1-flash", gjson.GetBytes(rewritten1, "model").String())
	require.Equal(t, "deepseek-v4.1-flash", w1.Header().Get(service.TKAutoRouteHeaderRoutedModel))
	require.Equal(t, service.TKAutoRouteModeAuto, w1.Header().Get(service.TKAutoRouteHeaderRouteMode))
	require.Equal(t, service.TKAutoRouteTierSimple, w1.Header().Get(service.TKAutoRouteHeaderRouteTier))
	require.Equal(t, "complexity_simple", w1.Header().Get(service.TKAutoRouteHeaderRouteReason))
	require.NotEmpty(t, w1.Header().Get(service.TKAutoRouteHeaderEstSavedUSD))

	dec1, ok := service.TKAutoRouteDecisionFromContext(c1.Request.Context())
	require.True(t, ok)
	require.Equal(t, "deepseek-v4.1-flash", dec1.ResolvedModel)

	// 2. Auto-code turn 1 (with tools) -> claude-sonnet-5-5, then turn 2 (tool_result) -> sticky lock!
	hdrs := map[string]string{"X-Session-Id": "code-sess-1", "User-Agent": "claude-cli/2.1.0"}
	turn1Body := []byte(`{"model":"tokenkey/auto-code","tools":[{"name":"edit_file"}],"messages":[{"role":"user","content":"Refactor auth.go"}]}`)
	c2, w2 := newAutoRouteTestContext(http.MethodPost, "/v1/messages", turn1Body, hdrs)
	require.False(t, MaybeResolveUniversal(c2, apiKey, resolver))
	require.Equal(t, "claude-sonnet-5-5", w2.Header().Get(service.TKAutoRouteHeaderRoutedModel))
	require.Equal(t, service.TKAutoRouteModeAutoCode, w2.Header().Get(service.TKAutoRouteHeaderRouteMode))
	require.Equal(t, service.TKAutoRouteTierMedium, w2.Header().Get(service.TKAutoRouteHeaderRouteTier))

	turn2Body := []byte(`{"model":"tokenkey/auto-code","messages":[{"role":"user","content":"Refactor auth.go"},{"role":"assistant","content":[{"type":"tool_use","id":"t1","name":"edit_file"}]},{"role":"user","content":[{"type":"tool_result","tool_use_id":"t1","content":"done"}]}]}`)
	c3, w3 := newAutoRouteTestContext(http.MethodPost, "/v1/messages", turn2Body, hdrs)
	require.False(t, MaybeResolveUniversal(c3, apiKey, resolver))
	rewritten3, err := io.ReadAll(c3.Request.Body)
	require.NoError(t, err)
	require.Equal(t, "claude-sonnet-5-5", gjson.GetBytes(rewritten3, "model").String())
	require.Equal(t, service.TKAutoRouteTierSticky, w3.Header().Get(service.TKAutoRouteHeaderRouteTier))
	require.Equal(t, "cache_sticky_lock", w3.Header().Get(service.TKAutoRouteHeaderRouteReason))
}

func TestMaybeResolveUniversal_NormalModelUntouchedByAutoRouter(t *testing.T) {
	resolver := service.NewUniversalRoutingResolver(nil)
	router := service.NewTKAutoRouter(nil, nil, nil)
	router.SetStaticConfig(service.TKAutoRoutingConfig{Enabled: true})
	resolver.SetAutoRouter(router)

	apiKey := &service.APIKey{ID: 11, UserID: 22}
	body := []byte(`{"model":"claude-sonnet-5-5","messages":[{"role":"user","content":"hello"}]}`)
	c, w := newAutoRouteTestContext(http.MethodPost, "/v1/messages", body, nil)
	require.False(t, MaybeResolveUniversal(c, apiKey, resolver))
	require.Empty(t, w.Header().Get(service.TKAutoRouteHeaderRoutedModel))
	raw, err := io.ReadAll(c.Request.Body)
	require.NoError(t, err)
	require.Equal(t, body, raw)
}

func TestEmitTKAutoRouteDecisionLog_Fields(t *testing.T) {
	core, logs := observer.New(zap.InfoLevel)
	c, _ := newAutoRouteTestContext(http.MethodPost, "/v1/chat/completions", nil, nil)
	gid := int64(7)
	apiKey := &service.APIKey{ID: 11, UserID: 22, GroupID: &gid}
	decision := &service.TKAutoRouteDecision{
		RequestedModel:  service.TKAutoRouteModelGeneral,
		ResolvedModel:   "deepseek-v4.1-flash",
		Mode:            service.TKAutoRouteModeAuto,
		Tier:            service.TKAutoRouteTierSimple,
		Reason:          "complexity_simple",
		ComplexityScore: -2,
		Signals:         []string{"short_prompt", "simple_task_hint"},
		StickyHit:       false,
		EstSavedUSD:     0.0042,
		HasEstSavedUSD:  true,
	}

	emitTKAutoRouteDecisionLog(zap.New(core), c, apiKey, 22, "/v1/chat/completions", decision)
	entries := logs.FilterMessage("tk.auto_routing.decision").All()
	require.Len(t, entries, 1)
	ctxMap := entries[0].ContextMap()
	require.Equal(t, "tokenkey/auto", ctxMap["requested_model"])
	require.Equal(t, "deepseek-v4.1-flash", ctxMap["resolved_model"])
	require.Equal(t, "auto", ctxMap["route_mode"])
	require.Equal(t, "simple", ctxMap["route_tier"])
	require.Equal(t, "complexity_simple", ctxMap["route_reason"])
	require.Equal(t, int64(11), ctxMap["api_key_id"])
	require.Equal(t, int64(22), ctxMap["user_id"])
}

func TestMaybeResolveUniversal_AutoRouteKeyScopeAndEscalationHeaders(t *testing.T) {
	resolver := service.NewUniversalRoutingResolver(nil)
	cache := newMiddlewareTestStickyCache()
	router := service.NewTKAutoRouter(nil, cache, nil)
	router.SetStaticConfig(service.TKAutoRoutingConfig{Enabled: true})
	resolver.SetAutoRouter(router)

	// 1. Single-group Anthropic key calling tokenkey/auto on simple prompt -> skips deepseek, picks claude-sonnet-5-5!
	gid := int64(1747)
	claudeKey := &service.APIKey{
		ID:      55,
		UserID:  16,
		GroupID: &gid,
		Group: &service.Group{
			ID:       gid,
			Platform: service.PlatformAnthropic,
			Status:   service.StatusActive,
		},
	}
	simpleBody := []byte(`{"model":"tokenkey/auto","messages":[{"role":"user","content":"Translate hello to Spanish"}]}`)
	c1, w1 := newAutoRouteTestContext(http.MethodPost, "/v1/messages", simpleBody, nil)
	require.False(t, MaybeResolveUniversal(c1, claudeKey, resolver))
	require.Equal(t, "claude-sonnet-5-5", w1.Header().Get(service.TKAutoRouteHeaderRoutedModel))
	require.Equal(t, service.TKAutoClassifierLayer1Rules, w1.Header().Get(service.TKAutoRouteHeaderClassifier))

	// 2. Multi-turn user correction escalates to claude-opus-5-5 and sets X-TokenKey-Route-Escalated: true!
	corrBody := []byte(`{"model":"tokenkey/auto","messages":[{"role":"user","content":"Fix regex"},{"role":"assistant","content":"Done"},{"role":"user","content":"不对，还是报错，重新写"}]}`)
	c2, w2 := newAutoRouteTestContext(http.MethodPost, "/v1/messages", corrBody, map[string]string{"X-Session-Id": "esc-sess-1"})
	require.False(t, MaybeResolveUniversal(c2, claudeKey, resolver))
	require.Equal(t, "claude-opus-5-5", w2.Header().Get(service.TKAutoRouteHeaderRoutedModel))
	require.Equal(t, "true", w2.Header().Get(service.TKAutoRouteHeaderEscalated))
	require.Equal(t, service.TKAutoClassifierLayer0Escalation, w2.Header().Get(service.TKAutoRouteHeaderClassifier))

	// 3. Non-text endpoint shapes (/v1/embeddings, /v1/images/generations) reject virtual auto models cleanly with 400.
	embBody := []byte(`{"model":"tokenkey/auto","input":"hello"}`)
	c3, w3 := newAutoRouteTestContext(http.MethodPost, "/v1/embeddings", embBody, nil)
	require.True(t, MaybeResolveUniversal(c3, claudeKey, resolver))
	require.Equal(t, http.StatusBadRequest, w3.Code)
}
