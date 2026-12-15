package service

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/stretchr/testify/require"
)

type fakeQuotaWebhookClient struct {
	mu       sync.Mutex
	requests []*http.Request
	bodies   [][]byte
	status   int
	respBody string
	err      error
}

func (f *fakeQuotaWebhookClient) Do(req *http.Request) (*http.Response, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	var body []byte
	if req.Body != nil {
		body, _ = io.ReadAll(req.Body)
	}
	f.requests = append(f.requests, req)
	f.bodies = append(f.bodies, body)
	if f.err != nil {
		return nil, f.err
	}
	status := f.status
	if status == 0 {
		status = http.StatusOK
	}
	respBody := f.respBody
	if respBody == "" {
		respBody = `{"code":0,"errcode":0}`
	}
	return &http.Response{
		StatusCode: status,
		Body:       io.NopCloser(strings.NewReader(respBody)),
		Header:     make(http.Header),
	}, nil
}

func (f *fakeQuotaWebhookClient) count() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.requests)
}

func (f *fakeQuotaWebhookClient) lastBodyMap(t *testing.T) map[string]any {
	t.Helper()
	f.mu.Lock()
	defer f.mu.Unlock()
	require.NotEmpty(t, f.bodies)
	var out map[string]any
	require.NoError(t, json.Unmarshal(f.bodies[len(f.bodies)-1], &out))
	return out
}

type fakeQuotaDedupCache struct {
	mu   sync.Mutex
	seen map[string]time.Duration
}

func (c *fakeQuotaDedupCache) SetNX(_ context.Context, key string, ttl time.Duration) (bool, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.seen == nil {
		c.seen = make(map[string]time.Duration)
	}
	if _, exists := c.seen[key]; exists {
		return false, nil
	}
	c.seen[key] = ttl
	return true, nil
}

func TestFormatAPIKeyQuotaMessages_ClearActionableAndNoSecretLeak(t *testing.T) {
	key := &APIKey{
		ID:        42,
		Key:       "sk-super-secret-value-never-leak-1234",
		Name:      "dev-alice &amp; prod\r\n",
		Quota:     120,
		QuotaUsed: 120,
	}

	msg := FormatAPIKeyQuotaExhaustedMessage(key)
	require.True(t, strings.HasPrefix(msg, "API key 额度已用完"))
	require.Contains(t, msg, `Key: "dev-alice & prod"`)
	require.Contains(t, msg, "total quota: $120.00 / $120.00")
	require.Contains(t, msg, "Please contact your workspace/team administrator")
	require.NotContains(t, msg, key.Key)
	require.NotContains(t, msg, "\r")
	require.NotContains(t, msg, "\n")

	errTotal := NewAPIKeyQuotaExhaustedError(key)
	require.ErrorIs(t, errTotal, ErrAPIKeyQuotaExhausted)
	require.Equal(t, msg, errTotal.Message)

	err5h := NewAPIKeyRateLimitExceededError(key, APIKeyQuotaDim5h, 10, 10)
	require.ErrorIs(t, err5h, ErrAPIKeyRateLimit5hExceeded)
	require.Contains(t, err5h.Message, "5h limit: $10.00 / $10.00")
	require.Contains(t, err5h.Message, `Key: "dev-alice & prod"`)
	require.NotContains(t, err5h.Message, key.Key)

	err1d := NewAPIKeyRateLimitExceededError(key, APIKeyQuotaDim1d, 25.5, 25)
	require.ErrorIs(t, err1d, ErrAPIKeyRateLimit1dExceeded)
	require.Contains(t, err1d.Message, "daily limit: $25.50 / $25.00")

	err7d := NewAPIKeyRateLimitExceededError(key, APIKeyQuotaDim7d, 100, 100)
	require.ErrorIs(t, err7d, ErrAPIKeyRateLimit7dExceeded)
	require.Contains(t, err7d.Message, "weekly limit: $100.00 / $100.00")
}

func TestValidateAPIKeyQuotaNotifyWebhookURL_SSRFProtection(t *testing.T) {
	valid := []string{
		"",
		"https://open.feishu.cn/open-apis/bot/v2/hook/abc123",
		"https://open.larksuite.com/open-apis/bot/v2/hook/xyz",
		"https://qyapi.weixin.qq.com/cgi-bin/webhook/send?key=abc",
		"https://oapi.dingtalk.com/robot/send?access_token=abc",
		"https://hooks.example.com:8443/v1/quota-alert",
	}
	for _, u := range valid {
		got, err := ValidateAPIKeyQuotaNotifyWebhookURL(u)
		require.NoError(t, err, "expected valid url: %q", u)
		require.Equal(t, u, got)
	}

	blocked := []string{
		"http://open.feishu.cn/open-apis/bot/v2/hook/abc",
		"ftp://hooks.example.com/hook",
		"https://localhost/hook",
		"https://sub.localhost/hook",
		"https://service.local/hook",
		"https://metadata.google.internal/computeMetadata/v1/",
		"https://127.0.0.1/hook",
		"https://10.0.0.1/hook",
		"https://172.16.0.5/hook",
		"https://192.168.1.10/hook",
		"https://169.254.169.254/latest/meta-data/",
		"https://100.64.0.1/hook",
		"https://0.0.0.0/hook",
		"https://[::1]/hook",
		"https://[fe80::1]/hook",
		"https://[fc00::1]/hook",
		"https://[::ffff:127.0.0.1]/hook",
		"https://[::ffff:169.254.169.254]/hook",
		"https://user:pass@open.feishu.cn/hook",
		"https://open.feishu.cn/hook\r\nX-Injected: 1",
	}
	for _, u := range blocked {
		_, err := ValidateAPIKeyQuotaNotifyWebhookURL(u)
		require.ErrorIs(t, err, ErrInvalidQuotaNotifyWebhookURL, "expected SSRF rejection for %q", u)
	}
}

func TestValidateAPIKeyQuotaNotifyEmailAndThreshold(t *testing.T) {
	got, err := ValidateAPIKeyQuotaNotifyEmail("  ops@company.com  ")
	require.NoError(t, err)
	require.Equal(t, "ops@company.com", got)

	_, err = ValidateAPIKeyQuotaNotifyEmail("")
	require.NoError(t, err)

	for _, bad := range []string{"not-an-email", "a@b", "Alice <a@b.com>", "a@b.com\r\nBcc:evil@x.com"} {
		_, err = ValidateAPIKeyQuotaNotifyEmail(bad)
		require.ErrorIs(t, err, ErrInvalidQuotaNotifyEmail, "bad email %q", bad)
	}

	require.NoError(t, ValidateAPIKeyQuotaNotifyThresholdPct(1))
	require.NoError(t, ValidateAPIKeyQuotaNotifyThresholdPct(80))
	require.NoError(t, ValidateAPIKeyQuotaNotifyThresholdPct(99))
	require.ErrorIs(t, ValidateAPIKeyQuotaNotifyThresholdPct(0), ErrInvalidQuotaNotifyThresholdPct)
	require.ErrorIs(t, ValidateAPIKeyQuotaNotifyThresholdPct(-5), ErrInvalidQuotaNotifyThresholdPct)
	require.ErrorIs(t, ValidateAPIKeyQuotaNotifyThresholdPct(100), ErrInvalidQuotaNotifyThresholdPct)
}

func TestBuildAPIKeyQuotaWebhookPayloads_AllProviders(t *testing.T) {
	evt := apiKeyQuotaNotifyEvent{
		APIKeyID:     77,
		APIKeyName:   "compute-team-key",
		Dimension:    APIKeyQuotaDimTotal,
		Level:        APIKeyQuotaLevelWarning,
		UsedUSD:      96,
		LimitUSD:     120,
		ThresholdPct: 80,
		SiteName:     "TokenKey",
		OccurredAt:   time.Date(2026, 12, 15, 8, 0, 0, 0, time.UTC),
	}

	require.Equal(t, apiKeyQuotaWebhookProviderFeishu, detectAPIKeyQuotaWebhookProvider("https://open.feishu.cn/open-apis/bot/v2/hook/123"))
	require.Equal(t, apiKeyQuotaWebhookProviderFeishu, detectAPIKeyQuotaWebhookProvider("https://open.larksuite.com/open-apis/bot/v2/hook/123"))
	require.Equal(t, apiKeyQuotaWebhookProviderWeCom, detectAPIKeyQuotaWebhookProvider("https://qyapi.weixin.qq.com/cgi-bin/webhook/send?key=1"))
	require.Equal(t, apiKeyQuotaWebhookProviderDingTalk, detectAPIKeyQuotaWebhookProvider("https://oapi.dingtalk.com/robot/send?access_token=1"))
	require.Equal(t, apiKeyQuotaWebhookProviderGeneric, detectAPIKeyQuotaWebhookProvider("https://hooks.example.com/notify"))

	mustMap := func(v any) map[string]any {
		t.Helper()
		m, ok := v.(map[string]any)
		require.True(t, ok)
		return m
	}

	// Feishu warning -> orange interactive card
	feishuWarn := buildAPIKeyQuotaWebhookPayload(apiKeyQuotaWebhookProviderFeishu, evt)
	require.Equal(t, "interactive", feishuWarn["msg_type"])
	require.Equal(t, "orange", mustMap(mustMap(feishuWarn["card"])["header"])["template"])

	// Feishu exhausted -> red interactive card
	evtEx := evt
	evtEx.Level = APIKeyQuotaLevelExhausted
	evtEx.UsedUSD = 120
	feishuEx := buildAPIKeyQuotaWebhookPayload(apiKeyQuotaWebhookProviderFeishu, evtEx)
	require.Equal(t, "red", mustMap(mustMap(feishuEx["card"])["header"])["template"])

	// WeCom markdown
	wecom := buildAPIKeyQuotaWebhookPayload(apiKeyQuotaWebhookProviderWeCom, evt)
	require.Equal(t, "markdown", wecom["msgtype"])
	require.Contains(t, mustMap(wecom["markdown"])["content"], "compute-team-key")
	require.Contains(t, mustMap(wecom["markdown"])["content"], "$96.00 / $120.00")

	// DingTalk markdown
	ding := buildAPIKeyQuotaWebhookPayload(apiKeyQuotaWebhookProviderDingTalk, evtEx)
	require.Equal(t, "markdown", ding["msgtype"])
	require.Contains(t, mustMap(ding["markdown"])["title"], "Quota Exhausted")
	require.Contains(t, mustMap(ding["markdown"])["text"], "$120.00 / $120.00")

	// Generic JSON
	generic := buildAPIKeyQuotaWebhookPayload(apiKeyQuotaWebhookProviderGeneric, evt)
	require.Equal(t, "api_key.quota_warning", generic["event"])
	require.Equal(t, "warning", generic["level"])
	require.Equal(t, int64(77), generic["api_key_id"])
	require.Equal(t, "compute-team-key", generic["api_key_name"])
	require.Equal(t, 80, generic["threshold_percent"])
	require.InDelta(t, 24.0, generic["remaining_usd"], 1e-9)
}

func TestCheckAPIKeyQuotaAfterUsage_WarningExhaustedAndDedup(t *testing.T) {
	now := time.Date(2026, 12, 15, 10, 0, 0, 0, time.UTC)
	webhook := &fakeQuotaWebhookClient{}
	dedup := &fakeQuotaDedupCache{}

	svc := NewBalanceNotifyService(nil, nil, nil)
	svc.SetAPIKeyQuotaNotifyDedupCache(dedup)
	svc.SetAPIKeyQuotaWebhookHTTPClient(webhook)
	svc.nowFn = func() time.Time { return now }

	key := &APIKey{
		ID:                      101,
		Name:                    "compute-prod",
		Quota:                   100,
		QuotaNotifyEnabled:      true,
		QuotaNotifyWebhookURL:   "https://open.feishu.cn/open-apis/bot/v2/hook/test-token",
		QuotaNotifyThresholdPct: 80,
	}

	// 1) Below 80%: no notification.
	svc.CheckAPIKeyQuotaAfterUsage(context.Background(), key, 10, &APIKeyQuotaNotifyState{
		HasQuota: true, QuotaLimit: 100, QuotaUsed: 75,
	})
	require.Equal(t, 0, webhook.count())

	// 2) Crosses 80% (75 -> 85): sends warning once.
	svc.CheckAPIKeyQuotaAfterUsage(context.Background(), key, 10, &APIKeyQuotaNotifyState{
		HasQuota: true, QuotaLimit: 100, QuotaUsed: 85,
	})
	require.Equal(t, 1, webhook.count())
	body := webhook.lastBodyMap(t)
	card, ok := body["card"].(map[string]any)
	require.True(t, ok)
	header, ok := card["header"].(map[string]any)
	require.True(t, ok)
	require.Equal(t, "orange", header["template"])

	// 3) Replay / second crossing on same UTC day & same limit: deduplicated.
	svc.CheckAPIKeyQuotaAfterUsage(context.Background(), key, 10, &APIKeyQuotaNotifyState{
		HasQuota: true, QuotaLimit: 100, QuotaUsed: 85,
	})
	require.Equal(t, 1, webhook.count())

	// 4) Crosses 100% (95 -> 102): sends exhausted once.
	svc.CheckAPIKeyQuotaAfterUsage(context.Background(), key, 7, &APIKeyQuotaNotifyState{
		HasQuota: true, QuotaLimit: 100, QuotaUsed: 102,
	})
	require.Equal(t, 2, webhook.count())
	body = webhook.lastBodyMap(t)
	card, ok = body["card"].(map[string]any)
	require.True(t, ok)
	header, ok = card["header"].(map[string]any)
	require.True(t, ok)
	require.Equal(t, "red", header["template"])

	// 5) Rejection-path exhausted notify on same day: deduplicated (no spam!).
	svc.dispatchAPIKeyQuotaNotification(context.Background(), key, APIKeyQuotaDimTotal, APIKeyQuotaLevelExhausted, 102, 100, 80, nil)
	require.Equal(t, 2, webhook.count())

	// 6) Admin raises quota to $200 on same day: new ceiling gets fresh warning alert at 80% ($160).
	svc.CheckAPIKeyQuotaAfterUsage(context.Background(), key, 20, &APIKeyQuotaNotifyState{
		HasQuota: true, QuotaLimit: 200, QuotaUsed: 165,
	})
	require.Equal(t, 3, webhook.count())
}

func TestCheckAPIKeyQuotaAfterUsage_JumpDirectlyToExhaustedSendsOnlyExhausted(t *testing.T) {
	webhook := &fakeQuotaWebhookClient{}
	svc := NewBalanceNotifyService(nil, nil, nil)
	svc.SetAPIKeyQuotaWebhookHTTPClient(webhook)
	svc.nowFn = func() time.Time { return time.Date(2026, 12, 15, 10, 0, 0, 0, time.UTC) }

	key := &APIKey{
		ID:                      202,
		Name:                    "burst-key",
		Quota:                   100,
		QuotaNotifyEnabled:      true,
		QuotaNotifyWebhookURL:   "https://hooks.example.com/alert",
		QuotaNotifyThresholdPct: 80,
	}

	// Single $60 request takes usage from $50 (50%) straight to $110 (110%).
	svc.CheckAPIKeyQuotaAfterUsage(context.Background(), key, 60, &APIKeyQuotaNotifyState{
		HasQuota: true, QuotaLimit: 100, QuotaUsed: 110,
	})
	require.Equal(t, 1, webhook.count())
	payload := webhook.lastBodyMap(t)
	require.Equal(t, "api_key.quota_exhausted", payload["event"])
	require.Equal(t, "exhausted", payload["level"])
}

func TestCheckAPIKeyQuotaAfterUsage_RateLimitWindowsAndDisabledNoOp(t *testing.T) {
	now := time.Date(2026, 12, 15, 10, 0, 0, 0, time.UTC)
	dayStart := time.Date(2026, 12, 15, 0, 0, 0, 0, time.UTC)
	webhook := &fakeQuotaWebhookClient{}
	svc := NewBalanceNotifyService(nil, nil, nil)
	svc.SetAPIKeyQuotaWebhookHTTPClient(webhook)
	svc.nowFn = func() time.Time { return now }

	// Disabled key -> no-op.
	disabledKey := &APIKey{
		ID:                    301,
		Name:                  "quiet-key",
		RateLimit1d:           50,
		QuotaNotifyEnabled:    false,
		QuotaNotifyWebhookURL: "https://hooks.example.com/alert",
	}
	svc.CheckAPIKeyQuotaAfterUsage(context.Background(), disabledKey, 10, &APIKeyQuotaNotifyState{
		HasRateLimits: true, RateLimit1d: 50, Usage1d: 45, Window1dStart: &dayStart,
	})
	require.Equal(t, 0, webhook.count())

	// Enabled key with 70% custom threshold on daily limit ($50 * 70% = $35).
	enabledKey := *disabledKey
	enabledKey.QuotaNotifyEnabled = true
	enabledKey.QuotaNotifyThresholdPct = 70
	svc.CheckAPIKeyQuotaAfterUsage(context.Background(), &enabledKey, 10, &APIKeyQuotaNotifyState{
		HasRateLimits: true, RateLimit1d: 50, Usage1d: 36, Window1dStart: &dayStart,
	})
	require.Equal(t, 1, webhook.count())
	payload := webhook.lastBodyMap(t)
	require.Equal(t, APIKeyQuotaDim1d, payload["dimension"])
	require.Equal(t, APIKeyQuotaLevelWarning, payload["level"])
	require.Equal(t, float64(70), payload["threshold_percent"])
}

func TestAPIKeyAuthSnapshot_CarriesQuotaNotifyFields(t *testing.T) {
	svc := NewAPIKeyService(nil, nil, nil, nil, nil, nil, &config.Config{})
	original := &APIKey{
		ID:                      88,
		UserID:                  9,
		Key:                     "sk-snapshot-test-key",
		Name:                    "team-a",
		Status:                  StatusActive,
		Quota:                   200,
		QuotaUsed:               50,
		QuotaNotifyEnabled:      true,
		QuotaNotifyEmail:        "alerts@team.example.com",
		QuotaNotifyWebhookURL:   "https://qyapi.weixin.qq.com/cgi-bin/webhook/send?key=abc",
		QuotaNotifyThresholdPct: 75,
		User:                    &User{ID: 9, Status: StatusActive, Role: RoleUser},
	}

	snap := svc.snapshotFromAPIKey(context.Background(), original)
	require.NotNil(t, snap)
	require.Equal(t, apiKeyAuthSnapshotVersion, snap.Version)
	restored := svc.snapshotToAPIKey(original.Key, snap)
	require.NotNil(t, restored)
	require.True(t, restored.QuotaNotifyEnabled)
	require.Equal(t, original.QuotaNotifyEmail, restored.QuotaNotifyEmail)
	require.Equal(t, original.QuotaNotifyWebhookURL, restored.QuotaNotifyWebhookURL)
	require.Equal(t, 75, restored.QuotaNotifyThresholdPct)
}

func TestNotifyAPIKeyQuotaExhaustedAsync_DeduplicatesRetryStorm(t *testing.T) {
	now := time.Date(2026, 12, 15, 11, 0, 0, 0, time.UTC)
	webhook := &fakeQuotaWebhookClient{}
	svc := NewBalanceNotifyService(nil, nil, nil)
	svc.SetAPIKeyQuotaWebhookHTTPClient(webhook)
	svc.nowFn = func() time.Time { return now }
	defer svc.Stop()

	key := &APIKey{
		ID:                    505,
		Name:                  "storm-key",
		Quota:                 100,
		QuotaUsed:             100.5,
		QuotaNotifyEnabled:    true,
		QuotaNotifyWebhookURL: "https://hooks.example.com/storm",
	}

	for range 20 {
		svc.NotifyAPIKeyQuotaExhaustedAsync(key, APIKeyQuotaDimTotal, key.QuotaUsed, key.Quota, nil)
	}
	require.Eventually(t, func() bool {
		return webhook.count() == 1
	}, 2*time.Second, 10*time.Millisecond)
	// Confirm no second notification arrived after worker drained.
	time.Sleep(50 * time.Millisecond)
	require.Equal(t, 1, webhook.count())
}

func TestBuildAPIKeyQuotaEmailBody_EscapesHTMLAndNoSecret(t *testing.T) {
	evt := apiKeyQuotaNotifyEvent{
		APIKeyID:     12,
		APIKeyName:   `<script>alert(1)</script>`,
		Dimension:    APIKeyQuotaDimTotal,
		Level:        APIKeyQuotaLevelExhausted,
		UsedUSD:      50,
		LimitUSD:     50,
		ThresholdPct: 80,
		SiteName:     "TokenKey",
		OccurredAt:   time.Date(2026, 12, 15, 9, 0, 0, 0, time.UTC),
	}
	body := buildAPIKeyQuotaEmailBody(evt)
	require.NotContains(t, body, "<script>")
	require.Contains(t, body, "&lt;script&gt;alert(1)&lt;/script&gt;")
	require.Contains(t, body, "$50.00 (100.0%)")
	require.Contains(t, body, "HTTP 429")
}

func TestAPIKeyQuotaNotify_CreateAndUpdateHelpers(t *testing.T) {
	enabled := true
	email := "owner@example.com"
	webhook := "https://oapi.dingtalk.com/robot/send?access_token=tok"
	pct := 85

	k := &APIKey{}
	err := applyAPIKeyQuotaNotifyCreate(k, CreateAPIKeyRequest{
		QuotaNotifyEnabled:      &enabled,
		QuotaNotifyEmail:        &email,
		QuotaNotifyWebhookURL:   &webhook,
		QuotaNotifyThresholdPct: &pct,
	})
	require.NoError(t, err)
	require.True(t, k.QuotaNotifyEnabled)
	require.Equal(t, email, k.QuotaNotifyEmail)
	require.Equal(t, webhook, k.QuotaNotifyWebhookURL)
	require.Equal(t, 85, k.QuotaNotifyThresholdPct)

	// Invalid SSRF webhook rejected on update without mutating fields.
	badWebhook := "http://169.254.169.254/latest/meta-data/"
	var fields APIKeyUpdateFields
	err = applyAPIKeyQuotaNotifyUpdate(k, UpdateAPIKeyRequest{
		QuotaNotifyWebhookURL: &badWebhook,
	}, &fields)
	require.True(t, errors.Is(err, ErrInvalidQuotaNotifyWebhookURL))
	require.Equal(t, webhook, k.QuotaNotifyWebhookURL)
}
