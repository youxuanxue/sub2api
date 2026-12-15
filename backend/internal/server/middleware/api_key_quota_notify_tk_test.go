//go:build unit

package middleware

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

type countingWebhookDoer struct {
	calls atomic.Int32
}

func (c *countingWebhookDoer) Do(_ *http.Request) (*http.Response, error) {
	c.calls.Add(1)
	return &http.Response{
		StatusCode: http.StatusOK,
		Body:       io.NopCloser(strings.NewReader(`{"code":0}`)),
		Header:     make(http.Header),
	}, nil
}

func TestAPIKeyQuotaRejection_EnrichedMessageAndAsyncDedupNotify(t *testing.T) {
	gin.SetMode(gin.TestMode)

	user := &service.User{ID: 16, Role: service.RoleUser, Status: service.StatusActive, Balance: 10}
	group := &service.Group{ID: 8, Platform: service.PlatformAnthropic, Status: service.StatusActive, Hydrated: true}
	apiKey := &service.APIKey{
		ID:                      909,
		UserID:                  user.ID,
		Key:                     "sk-secret-quota-notify-never-leak",
		Name:                    "alice-claude-code",
		Status:                  service.StatusAPIKeyQuotaExhausted,
		RoutingMode:             service.RoutingModeUniversal,
		User:                    user,
		Group:                   group,
		GroupID:                 &group.ID,
		Quota:                   120,
		QuotaUsed:               120,
		QuotaNotifyEnabled:      true,
		QuotaNotifyWebhookURL:   "https://open.feishu.cn/open-apis/bot/v2/hook/test-key",
		QuotaNotifyThresholdPct: 80,
	}

	cfg := &config.Config{RunMode: config.RunModeStandard}
	svc := service.NewAPIKeyService(quotaEarlyExitRepo(apiKey, user, nil), nil, nil, nil, nil, nil, cfg)
	notifySvc := service.NewBalanceNotifyService(nil, nil, nil)
	webhook := &countingWebhookDoer{}
	notifySvc.SetAPIKeyQuotaWebhookHTTPClient(webhook)
	defer notifySvc.Stop()
	svc.SetBalanceNotifyService(notifySvc)

	router := quotaEarlyExitRouter(svc, cfg)

	// Send 5 rejected requests in a row; client gets enriched 429 and webhook fires ONCE.
	for i := range 5 {
		w := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodPost, "/v1/messages", strings.NewReader(`{"model":"claude-sonnet-4-5"}`))
		req.Header.Set("x-api-key", apiKey.Key)
		router.ServeHTTP(w, req)

		require.Equal(t, http.StatusTooManyRequests, w.Code, "attempt %d", i)
		var resp ErrorResponse
		require.NoError(t, json.Unmarshal(w.Body.Bytes(), &resp))
		require.Equal(t, "API_KEY_QUOTA_EXHAUSTED", resp.Code)
		require.Contains(t, resp.Message, "API key 额度已用完")
		require.Contains(t, resp.Message, `Key: "alice-claude-code"`)
		require.Contains(t, resp.Message, "total quota: $120.00 / $120.00")
		require.Contains(t, resp.Message, "Please contact your workspace/team administrator")
		require.NotContains(t, resp.Message, apiKey.Key)
	}

	require.Eventually(t, func() bool {
		return webhook.calls.Load() == 1
	}, 2*time.Second, 10*time.Millisecond)
	time.Sleep(50 * time.Millisecond)
	require.Equal(t, int32(1), webhook.calls.Load())
}

func TestGoogleAPIKeyQuotaRejection_EnrichedMessageAndNoSecretLeak(t *testing.T) {
	gin.SetMode(gin.TestMode)

	apiKey := googleQuotaKey()
	apiKey.Name = "gemini-team-key"
	apiKey.Key = "sk-google-secret-never-leak"
	cfg := &config.Config{RunMode: config.RunModeStandard}
	router := googleQuotaRouter(apiKey, cfg)

	req := httptest.NewRequest(http.MethodPost, "/v1beta/models/gemini-2.5-pro:generateContent", strings.NewReader(`{}`))
	req.Header.Set("x-goog-api-key", apiKey.Key)
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)

	require.Equal(t, http.StatusTooManyRequests, rec.Code)
	var resp googleErrorResponse
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &resp))
	require.Contains(t, resp.Error.Message, "API key 额度已用完")
	require.Contains(t, resp.Error.Message, `Key: "gemini-team-key"`)
	require.Contains(t, resp.Error.Message, "total quota: $500.04 / $500.00")
	require.NotContains(t, resp.Error.Message, apiKey.Key)
	_ = context.Background()
}
