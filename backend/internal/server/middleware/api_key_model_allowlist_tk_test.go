package middleware

import (
	"bytes"
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"
)

func newPerKeyAllowlistTestRouter(apiKey *service.APIKey, pathPrefix string) (*gin.Engine, *[]string, *gin.Context) {
	gin.SetMode(gin.TestMode)
	router := gin.New()
	var calls []string
	var lastCtx *gin.Context
	router.Use(func(c *gin.Context) {
		lastCtx = c
		if apiKey != nil {
			c.Set(string(ContextKeyAPIKey), apiKey)
		}
		c.Next()
	})
	router.Use(GroupModelAllowlist())
	register := func(method, path string) {
		router.Handle(method, path, func(c *gin.Context) {
			calls = append(calls, "handler:"+path)
			c.Status(http.StatusOK)
		})
	}
	register(http.MethodPost, pathPrefix+"/messages")
	register(http.MethodPost, pathPrefix+"/chat/completions")
	register(http.MethodPost, pathPrefix+"/responses")
	register(http.MethodPost, pathPrefix+"/models/*modelAction")
	register(http.MethodGet, pathPrefix+"/models/:model")
	return router, &calls, lastCtx
}

func assertModelNotAllowedOpsMarkers(t *testing.T, c *gin.Context) {
	t.Helper()
	require.NotNil(t, c)
	require.True(t, c.GetBool(service.OpsClientBusinessLimitedKey), "must mark OpsClientBusinessLimited")
	require.Equal(t, service.OpsClientBusinessLimitedReasonLocalModelConfiguration, c.GetString(service.OpsClientBusinessLimitedReasonKey))
	reason, ok := GetIngressRejectReason(c)
	require.True(t, ok, "must mark IngressRejectReason")
	require.Equal(t, IngressRejectModelNotAllowed, reason)
}

func TestGroupModelAllowlist_PerAPIKeyIntersectionAndOpsNoiseSuppression(t *testing.T) {
	directKey := &service.APIKey{
		ID:          201,
		UserID:      10,
		RoutingMode: service.RoutingModeDirect,
		ModelAllowlist: service.GroupModelAllowlist{
			Enabled: true,
			Models:  []string{"gpt-6.2", "gemini-3-pro", "claude-sonnet-*"},
		},
		Group: &service.Group{
			ID:       5,
			Platform: service.PlatformComposite,
			ModelAllowlist: service.GroupModelAllowlist{
				Enabled: true,
				Models:  []string{"gpt-6.2", "claude-opus-4-6", "claude-sonnet-4-6"},
			},
		},
	}

	t.Run("allowed in both key and group passes", func(t *testing.T) {
		gin.SetMode(gin.TestMode)
		var captured *gin.Context
		var called bool
		router := gin.New()
		router.Use(func(c *gin.Context) {
			captured = c
			c.Set(string(ContextKeyAPIKey), directKey)
			c.Next()
		})
		router.Use(GroupModelAllowlist())
		router.POST("/v1/chat/completions", func(c *gin.Context) {
			called = true
			c.Status(http.StatusOK)
		})

		w := doJSON(t, router, http.MethodPost, "/v1/chat/completions", `{"model":"gpt-6.2"}`)
		require.Equal(t, http.StatusOK, w.Code)
		require.True(t, called)
		require.False(t, captured.GetBool(service.OpsClientBusinessLimitedKey))
	})

	t.Run("wildcard in key matching group passes", func(t *testing.T) {
		router, calls, _ := newPerKeyAllowlistTestRouter(directKey, "/v1")
		w := doJSON(t, router, http.MethodPost, "/v1/messages", `{"model":"claude-sonnet-4-6"}`)
		require.Equal(t, http.StatusOK, w.Code)
		require.Len(t, *calls, 1)
	})

	t.Run("in group but blocked by key rejects with key message and ops markers", func(t *testing.T) {
		gin.SetMode(gin.TestMode)
		var captured *gin.Context
		var called bool
		router := gin.New()
		router.Use(func(c *gin.Context) {
			captured = c
			c.Set(string(ContextKeyAPIKey), directKey)
			c.Next()
		})
		router.Use(GroupModelAllowlist())
		router.POST("/v1/messages", func(c *gin.Context) {
			called = true
			c.Status(http.StatusOK)
		})

		w := doJSON(t, router, http.MethodPost, "/v1/messages", `{"model":"claude-opus-4-6"}`)
		require.Equal(t, service.TkUnsupportedModelStatus, w.Code)
		require.False(t, called)
		require.Contains(t, w.Body.String(), `Model \"claude-opus-4-6\" is not allowed for this API key`)
		assertModelNotAllowedOpsMarkers(t, captured)
	})

	t.Run("in key allowlist but NOT in group allowlist is still rejected (never widens)", func(t *testing.T) {
		gin.SetMode(gin.TestMode)
		var captured *gin.Context
		var called bool
		router := gin.New()
		router.Use(func(c *gin.Context) {
			captured = c
			c.Set(string(ContextKeyAPIKey), directKey)
			c.Next()
		})
		router.Use(GroupModelAllowlist())
		router.POST("/v1beta/models/*modelAction", func(c *gin.Context) {
			called = true
			c.Status(http.StatusOK)
		})

		w := doJSON(t, router, http.MethodPost, "/v1beta/models/gemini-3-pro:generateContent", `{}`)
		require.Equal(t, service.TkUnsupportedModelStatus, w.Code)
		require.False(t, called)
		require.Contains(t, w.Body.String(), `Model \"gemini-3-pro\" is not available for this group`)
		assertModelNotAllowedOpsMarkers(t, captured)
	})

	t.Run("universal key enforces per-key allowlist with wildcard and ops markers", func(t *testing.T) {
		universalKey := &service.APIKey{
			ID:          202,
			UserID:      10,
			RoutingMode: service.RoutingModeUniversal,
			ModelAllowlist: service.GroupModelAllowlist{
				Enabled: true,
				Models:  []string{"claude-sonnet-*"},
			},
		}

		gin.SetMode(gin.TestMode)
		var captured *gin.Context
		var called bool
		router := gin.New()
		router.Use(func(c *gin.Context) {
			captured = c
			c.Set(string(ContextKeyAPIKey), universalKey)
			c.Next()
		})
		router.Use(GroupModelAllowlist())
		router.POST("/v1/chat/completions", func(c *gin.Context) {
			called = true
			c.Status(http.StatusOK)
		})

		w1 := doJSON(t, router, http.MethodPost, "/v1/chat/completions", `{"model":"claude-sonnet-4-6"}`)
		require.Equal(t, http.StatusOK, w1.Code)
		require.True(t, called)

		called = false
		w2 := doJSON(t, router, http.MethodPost, "/v1/chat/completions", `{"model":"gpt-6.2"}`)
		require.Equal(t, service.TkUnsupportedModelStatus, w2.Code)
		require.False(t, called)
		require.Contains(t, w2.Body.String(), `Model \"gpt-6.2\" is not allowed for this API key`)
		assertModelNotAllowedOpsMarkers(t, captured)
	})

	t.Run("duplicate json model keys with one disallowed are rejected", func(t *testing.T) {
		router, calls, _ := newPerKeyAllowlistTestRouter(directKey, "/v1")
		w := doJSON(t, router, http.MethodPost, "/v1/responses", `{"model":"gpt-6.2","Model":"claude-opus-4-6"}`)
		require.Equal(t, service.TkUnsupportedModelStatus, w.Code)
		require.Empty(t, *calls)
		require.Contains(t, w.Body.String(), "claude-opus-4-6")
	})
}

func TestMaybeResolveUniversal_APIKeyModelAllowlistPrecheck(t *testing.T) {
	gin.SetMode(gin.TestMode)
	resolver := service.NewUniversalRoutingResolver(nil)

	universalKey := &service.APIKey{
		ID:          301,
		UserID:      15,
		RoutingMode: service.RoutingModeUniversal,
		ModelAllowlist: service.GroupModelAllowlist{
			Enabled: true,
			Models:  []string{"gpt-6.2"},
		},
	}

	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request = httptest.NewRequest(http.MethodPost, "/v1/chat/completions", strings.NewReader(`{"model":"claude-opus-4-6","messages":[{"role":"user","content":"hi"}]}`))
	c.Request.Header.Set("Content-Type", "application/json")

	aborted := MaybeResolveUniversal(c, universalKey, resolver)
	require.True(t, aborted)
	require.True(t, c.IsAborted())
	require.Equal(t, service.TkUnsupportedModelStatus, w.Code)
	require.Contains(t, w.Body.String(), `Model \"claude-opus-4-6\" is not allowed for this API key`)
	assertModelNotAllowedOpsMarkers(t, c)
}

type allowlistTestStickyCache struct {
	mu      sync.Mutex
	entries map[string]string
}

func (m *allowlistTestStickyCache) GetStickyModel(_ context.Context, key string) (string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.entries[key], nil
}

func (m *allowlistTestStickyCache) SetStickyModel(_ context.Context, key, model string, _ int) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.entries == nil {
		m.entries = make(map[string]string)
	}
	m.entries[key] = model
	return nil
}

func TestMaybeResolveUniversal_AutoRoutePrunedByAPIKeyModelAllowlist(t *testing.T) {
	gin.SetMode(gin.TestMode)
	resolver := service.NewUniversalRoutingResolver(nil)
	router := service.NewTKAutoRouter(nil, &allowlistTestStickyCache{}, nil)
	router.SetStaticConfig(service.TKAutoRoutingConfig{
		Enabled:          true,
		AllowedAPIKeyIDs: []int64{401},
	})
	resolver.SetAutoRouter(router)

	// Simple prompt normally routes to deepseek-v4.1-flash; restricting this key to
	// claude-sonnet-5-5 forces Autopilot to prune candidates and pick claude-sonnet-5-5.
	apiKey := &service.APIKey{
		ID:     401,
		UserID: 42,
		ModelAllowlist: service.GroupModelAllowlist{
			Enabled: true,
			Models:  []string{"claude-sonnet-5-5"},
		},
	}

	body := []byte(`{"model":"tokenkey/auto","messages":[{"role":"user","content":"Translate hello to French"}]}`)
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request = httptest.NewRequest(http.MethodPost, "/v1/chat/completions", bytes.NewReader(body))
	c.Request.Header.Set("Content-Type", "application/json")

	aborted := MaybeResolveUniversal(c, apiKey, resolver)
	require.False(t, aborted)
	require.False(t, c.IsAborted())

	rewritten, err := io.ReadAll(c.Request.Body)
	require.NoError(t, err)
	require.Equal(t, "claude-sonnet-5-5", gjson.GetBytes(rewritten, "model").String())
	require.Equal(t, "claude-sonnet-5-5", w.Header().Get(service.TKAutoRouteHeaderRoutedModel))
}
