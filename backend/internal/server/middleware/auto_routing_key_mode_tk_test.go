//go:build unit

package middleware

import (
	"io"
	"net/http"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"
)

func TestMaybeResolveUniversal_KeyBoundAutoRouteModeRewritesDefaultClientModel(t *testing.T) {
	resolver := service.NewUniversalRoutingResolver(nil)
	cache := newMiddlewareTestStickyCache()
	router := service.NewTKAutoRouter(nil, cache, nil)
	router.SetStaticConfig(service.TKAutoRoutingConfig{
		Enabled:          true,
		AllowedAPIKeyIDs: []int64{501},
	})
	resolver.SetAutoRouter(router)

	// Client (e.g. Codeg / Claude Code) sends its static default "claude-sonnet-5-5"
	// without knowing about "tokenkey/auto-code", while the API key binds auto_route_mode="auto-code".
	apiKey := &service.APIKey{
		ID:            501,
		UserID:        42,
		AutoRouteMode: service.TKAutoRouteModeAutoCode,
	}
	origBody := []byte(`{"model":"claude-sonnet-5-5","messages":[{"role":"user","content":"translate hello world to French"}]}`)
	c, w := newAutoRouteTestContext(http.MethodPost, "/v1/messages", origBody, map[string]string{
		"User-Agent": "claude-cli/1.0.0",
	})

	aborted := MaybeResolveUniversal(c, apiKey, resolver)
	require.False(t, aborted)
	require.False(t, c.IsAborted())

	rewritten, err := io.ReadAll(c.Request.Body)
	require.NoError(t, err)
	resolved := gjson.GetBytes(rewritten, "model").String()
	require.NotEmpty(t, resolved)
	require.NotEqual(t, "tokenkey/auto-code", resolved)
	require.Equal(t, resolved, w.Header().Get(service.TKAutoRouteHeaderRoutedModel))
	require.Equal(t, service.TKAutoRouteModeAutoCode, w.Header().Get(service.TKAutoRouteHeaderRouteMode))

	dec, ok := service.TKAutoRouteDecisionFromContext(c.Request.Context())
	require.True(t, ok)
	require.Equal(t, service.TKAutoRouteModelCode, dec.RequestedModel)
	require.Contains(t, dec.Signals, "key_auto_route_mode:auto-code")
	require.Contains(t, dec.Signals, "client_model:claude-sonnet-5-5")
}

func TestMaybeResolveUniversal_KeyBoundAutoRouteModeFailsOpenWhenUnallowlistedOrExcludedPath(t *testing.T) {
	resolver := service.NewUniversalRoutingResolver(nil)
	router := service.NewTKAutoRouter(nil, nil, nil)
	router.SetStaticConfig(service.TKAutoRoutingConfig{
		Enabled:          true,
		AllowedAPIKeyIDs: []int64{5}, // key 999 is NOT allowlisted
	})
	resolver.SetAutoRouter(router)

	apiKey := &service.APIKey{
		ID:            999,
		UserID:        88,
		AutoRouteMode: service.TKAutoRouteModeAutoCode,
	}

	// 1. Unallowlisted key with auto_route_mode="auto-code" MUST fail-open to original model (NOT 400!).
	origBody := []byte(`{"model":"claude-sonnet-5-5","messages":[{"role":"user","content":"hello"}]}`)
	c1, w1 := newAutoRouteTestContext(http.MethodPost, "/v1/messages", origBody, nil)
	aborted := MaybeResolveUniversal(c1, apiKey, resolver)
	require.False(t, aborted)
	require.False(t, c1.IsAborted())
	after1, err := io.ReadAll(c1.Request.Body)
	require.NoError(t, err)
	require.Equal(t, "claude-sonnet-5-5", gjson.GetBytes(after1, "model").String())
	require.Empty(t, w1.Header().Get(service.TKAutoRouteHeaderRoutedModel))

	// 2. Allowlisted key calling /v1/responses/compact MUST skip implicit rewrite so Codex remote compaction stays native.
	allowKey := &service.APIKey{
		ID:            5,
		UserID:        1,
		AutoRouteMode: service.TKAutoRouteModeAutoCode,
	}
	compactBody := []byte(`{"model":"gpt-5.4","input":[{"role":"user","content":"compact context"}]}`)
	c2, w2 := newAutoRouteTestContext(http.MethodPost, "/v1/responses/compact", compactBody, nil)
	aborted = MaybeResolveUniversal(c2, allowKey, resolver)
	require.False(t, aborted)
	after2, err := io.ReadAll(c2.Request.Body)
	require.NoError(t, err)
	require.Equal(t, "gpt-5.4", gjson.GetBytes(after2, "model").String())
	require.Empty(t, w2.Header().Get(service.TKAutoRouteHeaderRoutedModel))

	// 3. Allowlisted key calling /v1/chat/completions with an image/media model MUST NOT rewrite to a text LLM.
	imgBody := []byte(`{"model":"gemini-3-pro-image-preview","messages":[{"role":"user","content":"draw a cat"}]}`)
	c3, w3 := newAutoRouteTestContext(http.MethodPost, "/v1/chat/completions", imgBody, nil)
	aborted = MaybeResolveUniversal(c3, allowKey, resolver)
	require.False(t, aborted)
	after3, err := io.ReadAll(c3.Request.Body)
	require.NoError(t, err)
	require.Equal(t, "gemini-3-pro-image-preview", gjson.GetBytes(after3, "model").String())
	require.Empty(t, w3.Header().Get(service.TKAutoRouteHeaderRoutedModel))

	// 4. Allowlisted key calling /v1/responses/input_tokens or stateful previous_response_id MUST pass through untouched.
	tokBody := []byte(`{"model":"gpt-5.4","input":"count tokens"}`)
	c4, w4 := newAutoRouteTestContext(http.MethodPost, "/v1/responses/input_tokens", tokBody, nil)
	aborted = MaybeResolveUniversal(c4, allowKey, resolver)
	require.False(t, aborted)
	after4, err := io.ReadAll(c4.Request.Body)
	require.NoError(t, err)
	require.Equal(t, "gpt-5.4", gjson.GetBytes(after4, "model").String())
	require.Empty(t, w4.Header().Get(service.TKAutoRouteHeaderRoutedModel))

	contBody := []byte(`{"model":"gpt-5.4","previous_response_id":"resp_abc123","input":"ok"}`)
	c5, w5 := newAutoRouteTestContext(http.MethodPost, "/v1/responses", contBody, nil)
	aborted = MaybeResolveUniversal(c5, allowKey, resolver)
	require.False(t, aborted)
	after5, err := io.ReadAll(c5.Request.Body)
	require.NoError(t, err)
	require.Equal(t, "gpt-5.4", gjson.GetBytes(after5, "model").String())
	require.Empty(t, w5.Header().Get(service.TKAutoRouteHeaderRoutedModel))
}
