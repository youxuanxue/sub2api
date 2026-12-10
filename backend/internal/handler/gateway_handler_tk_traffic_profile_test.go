//go:build unit

package handler

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/pkg/ctxkey"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
	"go.uber.org/zap"
	"go.uber.org/zap/zaptest/observer"
)

type handlerTestTrafficProfileCache struct {
	incrCalls int
	bypassed  bool
}

func (c *handlerTestTrafficProfileCache) IncrBurst(_ context.Context, _ int64, _ int) (int64, error) {
	c.incrCalls++
	return int64(c.incrCalls), nil
}

func (c *handlerTestTrafficProfileCache) IsKiroBypassed(_ context.Context, _ int64) (bool, error) {
	return c.bypassed, nil
}

func (c *handlerTestTrafficProfileCache) SetKiroBypass(_ context.Context, _ int64, _ int) error {
	c.bypassed = true
	return nil
}

func TestTKTrafficProfileDecisionLogEmitsAllRequiredFields(t *testing.T) {
	gin.SetMode(gin.TestMode)
	rec := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(rec)
	req := httptest.NewRequest(http.MethodPost, "/v1/messages", nil)
	req = req.WithContext(context.WithValue(req.Context(), ctxkey.RequestID, "req-tp-123"))
	c.Request = req

	groupID := int64(77)
	apiKey := &service.APIKey{ID: 501, UserID: 88, GroupID: &groupID}
	account := &service.Account{ID: 901, Platform: service.PlatformKiro, Type: service.AccountTypeOAuth}
	decision := &service.TrafficProfileDecision{
		Applied:           true,
		Mode:              service.TrafficProfileModeShadow,
		Profile:           service.TrafficProfileBatchEval,
		Signals:           []string{"key_burst", "text_mcq"},
		BurstCount:        9,
		BypassTTLActive:   true,
		WouldBypassKiro:   true,
		EnforceBypassKiro: false,
		APIKeyID:          501,
		UserID:            88,
		GroupID:           &groupID,
		Endpoint:          "/v1/messages",
		Model:             "claude-sonnet-4-6",
		HasBoundSession:   false,
		IsClaudeCode:      false,
		HasTools:          false,
		MsgCount:          1,
	}

	core, logs := observer.New(zap.InfoLevel)
	emitTKTrafficProfileDecisionLog(zap.New(core), c, decision, apiKey, 88, "/v1/messages", "claude-sonnet-4-6", account)

	entries := logs.FilterMessage("tk.traffic_profile.decision").All()
	require.Len(t, entries, 1)
	fields := entries[0].ContextMap()

	require.Equal(t, "req-tp-123", fields["request_id"])
	require.Equal(t, int64(501), fields["api_key_id"])
	require.Equal(t, int64(88), fields["user_id"])
	require.Equal(t, int64(77), fields["group_id"])
	require.Equal(t, "/v1/messages", fields["endpoint"])
	require.Equal(t, "claude-sonnet-4-6", fields["model"])
	require.Equal(t, "shadow", fields["mode"])
	require.Equal(t, "batch_eval", fields["traffic_profile"])
	require.Equal(t, []any{"key_burst", "text_mcq"}, fields["signals"])
	require.Equal(t, int64(9), fields["burst_count"])
	require.Equal(t, true, fields["bypass_ttl_active"])
	require.Equal(t, true, fields["would_bypass_kiro"])
	require.Equal(t, false, fields["enforced_bypass_kiro"])
	require.Equal(t, int64(901), fields["selected_account_id"])
	require.Equal(t, service.PlatformKiro, fields["selected_platform"])
	require.Equal(t, true, fields["is_kiro"])
	require.Equal(t, false, fields["has_bound_session"])
	require.Equal(t, false, fields["is_claude_code"])
	require.Equal(t, false, fields["has_tools"])
	require.Equal(t, int64(1), fields["msg_count"])
}

func TestTKAttachTrafficProfileIdempotentBetweenCandidateAndHandler(t *testing.T) {
	gin.SetMode(gin.TestMode)
	rec := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(rec)
	c.Request = httptest.NewRequest(http.MethodPost, "/v1/messages", nil)

	cache := &handlerTestTrafficProfileCache{}
	gw := &service.GatewayService{}
	gw.SetTrafficProfileCache(cache)
	gw.SetTrafficProfileConfig(service.TrafficProfileRoutingConfig{Mode: service.TrafficProfileModeShadow})

	apiKey := &service.APIKey{ID: 601, UserID: 99}
	body := []byte(`{"model":"claude-sonnet-4-6","messages":[{"role":"user","content":"hi"}]}`)
	parsed, err := service.ParseGatewayRequest(service.NewRequestBodyRef(body), service.PlatformAnthropic)
	require.NoError(t, err)

	d1 := tkAttachTrafficProfile(c, gw, apiKey, 99, "/v1/messages", "claude-sonnet-4-6", parsed, body, false, false)
	require.NotNil(t, d1)
	require.Equal(t, 1, cache.incrCalls)

	// Second attach call (e.g. handler running after Candidate middleware) must reuse existing decision.
	d2 := tkAttachTrafficProfile(c, gw, apiKey, 99, "/v1/messages", "claude-sonnet-4-6", parsed, body, false, false)
	require.Same(t, d1, d2)
	require.Equal(t, 1, cache.incrCalls)
}
