//go:build unit

package service

import (
	"context"
	"net/http"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/stretchr/testify/require"
)

// Prod 2026-12-04: tokensea anthropic accounts 136/218 returned
// "内容策略拒绝…请调整请求内容" as HTTP 403. Generic handle403 SetError'd them,
// emptied the fable-only pool, and follow-ups became Unsupported model 404.
func TestHandleUpstreamError_TokenseaContentPolicy403SkipsSetError(t *testing.T) {
	repo := &rateLimitAccountRepoStub{}
	svc := NewRateLimitService(repo, nil, &config.Config{}, nil, nil)
	account := &Account{
		ID:          218,
		Name:        "tokensea/anthropic · 档位 2",
		Platform:    PlatformNewAPI,
		Type:        AccountTypeAPIKey,
		ChannelType: 14,
	}
	body := []byte(`{"type":"error","error":{"message":"该请求被上游内容策略拒绝，或当前用户标识已被限制。请调整请求内容；如持续出现，请联系管理员并提供请求编号。 (request id: 202612040314289414629848268d9d6tZzh4fZr) (request id: 202612040314275900431808268d9d6GBoAAUho)","type":"<nil>"}}`)

	shouldDisable := svc.HandleUpstreamError(
		context.Background(),
		account,
		http.StatusForbidden,
		http.Header{},
		body,
	)

	require.False(t, shouldDisable, "content-policy 403 is request-scoped; do not signal account failover")
	require.Equal(t, 0, repo.setErrorCalls, "content-policy 403 must not SetError the account")
	require.Equal(t, 0, repo.tempCalls, "content-policy 403 must not temp-unschedulable the account")
	require.Empty(t, repo.lastErrorMsg)
}

func TestHandleUpstreamError_NewAPIGeneric403StillSetError(t *testing.T) {
	repo := &rateLimitAccountRepoStub{}
	svc := NewRateLimitService(repo, nil, &config.Config{}, nil, nil)
	account := &Account{
		ID:       218,
		Platform: PlatformNewAPI,
		Type:     AccountTypeAPIKey,
	}

	shouldDisable := svc.HandleUpstreamError(
		context.Background(),
		account,
		http.StatusForbidden,
		http.Header{},
		[]byte(`{"error":{"message":"Access forbidden by WAF","type":"access_denied"}}`),
	)

	require.True(t, shouldDisable)
	require.Equal(t, 1, repo.setErrorCalls, "non-policy 403 on NewAPI still uses the auth/disable path")
	require.Contains(t, repo.lastErrorMsg, "Access forbidden (403)")
}

func TestTkIsUpstreamContentPolicy403(t *testing.T) {
	require.True(t, tkIsUpstreamContentPolicy403(
		"",
		[]byte(`该请求被上游内容策略拒绝，或当前用户标识已被限制。请调整请求内容`),
	))
	require.True(t, tkIsUpstreamContentPolicy403(
		"Blocked by our content policy.",
		nil,
	))
	require.False(t, tkIsUpstreamContentPolicy403(
		"Access forbidden by WAF",
		[]byte(`{"error":{"message":"Access forbidden by WAF"}}`),
	))
	require.False(t, tkIsUpstreamContentPolicy403("", nil))
}
