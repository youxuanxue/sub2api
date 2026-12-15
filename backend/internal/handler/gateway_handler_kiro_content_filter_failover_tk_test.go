//go:build unit

package handler

import (
	"bytes"
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/Wei-Shaw/sub2api/internal/engine/protocolrouter"
	"github.com/Wei-Shaw/sub2api/internal/pkg/ctxkey"
	"github.com/Wei-Shaw/sub2api/internal/pkg/tlsfingerprint"
	middleware "github.com/Wei-Shaw/sub2api/internal/server/middleware"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"
)

type kiroCFHybridUpstream struct {
	stream     bool
	accountIDs []int64
	kiroIDs    map[int64]bool
}

func (u *kiroCFHybridUpstream) Do(req *http.Request, proxyURL string, accountID int64, accountConcurrency int) (*http.Response, error) {
	return u.DoWithTLS(req, proxyURL, accountID, accountConcurrency, nil)
}

func (u *kiroCFHybridUpstream) DoWithTLS(_ *http.Request, _ string, accountID int64, _ int, _ *tlsfingerprint.Profile) (*http.Response, error) {
	u.accountIDs = append(u.accountIDs, accountID)
	if u.kiroIDs[accountID] {
		body := gatewayHandlerKiroEventFrame("metadataEvent", []byte(`{"stopReason":"CONTENT_FILTERED"}`))
		body = append(body, gatewayHandlerKiroEventFrame("contextUsageEvent", []byte(`{"contextUsagePercentage":0.01}`))...)
		return &http.Response{
			StatusCode: http.StatusOK,
			Header:     make(http.Header),
			Body:       io.NopCloser(bytes.NewReader(body)),
		}, nil
	}
	if u.stream {
		return anthropicMessagesSSEStreamResponse(), nil
	}
	headers := make(http.Header)
	headers.Set("Content-Type", "application/json")
	headers.Set("x-request-id", "req_ext_ok")
	respBody := `{"id":"msg_ext_ok","type":"message","role":"assistant","model":"claude-sonnet-4-5","content":[{"type":"text","text":"fallback ok"}],"stop_reason":"end_turn","usage":{"input_tokens":12,"output_tokens":5}}`
	return &http.Response{
		StatusCode: http.StatusOK,
		Header:     headers,
		Body:       io.NopCloser(bytes.NewReader([]byte(respBody))),
	}, nil
}

func newHybridKiroFailoverHandler(
	t *testing.T,
	group *service.Group,
	accounts []*service.Account,
	cache service.GatewayCache,
	upstream service.HTTPUpstream,
) (*GatewayHandler, func()) {
	t.Helper()
	accountsByID := make(map[int64]*service.Account, len(accounts))
	for _, acc := range accounts {
		identity, governed, err := service.BuildProtocolEndpointIdentity(acc)
		require.NoError(t, err)
		if governed {
			capID := acc.ID
			acc.ProtocolEndpointCapabilityID = &capID
			acc.ProtocolEndpointCapability = &service.ProtocolEndpointCapability{
				ID:                 capID,
				CapabilityKey:      identity.Key(),
				Identity:           identity,
				SupportedProtocols: []protocolrouter.Protocol{protocolrouter.ProtocolMessages},
				ProbeEvidence:      service.ProtocolProbeEvidence{InitialProbeCompleted: true},
				Revision:           1,
			}
		}
		accountsByID[acc.ID] = acc
	}
	accountRepo := &gatewayHandlerKiroRecoveryAccountRepo{accounts: accountsByID}
	schedulerCache := &fakeSchedulerCache{accounts: accounts}
	schedulerSnapshot := service.NewSchedulerSnapshotService(schedulerCache, nil, nil, nil, nil)
	kiroGateway := service.NewKiroGatewayService(upstream, nil, nil)
	cfg := &config.Config{RunMode: config.RunModeSimple}
	gwSvc := service.NewGatewayService(
		accountRepo, &fakeGroupRepo{group: group}, nil, nil, nil, nil, nil, cache, cfg,
		schedulerSnapshot, nil, nil, nil, nil, nil, upstream, nil, nil, nil, nil, nil,
		nil, nil, nil, nil, nil, nil, nil, kiroGateway,
	)
	billingCacheSvc := service.NewBillingCacheService(nil, nil, nil, nil, nil, nil, cfg, nil)
	concurrencySvc := service.NewConcurrencyService(&fakeConcurrencyCache{})
	h := &GatewayHandler{
		gatewayService:           gwSvc,
		billingCacheService:      billingCacheSvc,
		concurrencyHelper:        NewConcurrencyHelper(concurrencySvc, SSEPingFormatClaude, 0),
		cfg:                      cfg,
		maxAccountSwitches:       3,
		maxAccountSwitchesGemini: 3,
	}
	h.SetProtocolRouter(service.NewProtocolRouter())
	return h, billingCacheSvc.Stop
}

func newTestHybridKiroAccounts(groupID int64) (*service.Account, *service.Account, *service.Account) {
	kiro1 := &service.Account{
		ID: 1001, Name: "kiro-1", Platform: service.PlatformKiro, Type: service.AccountTypeOAuth,
		Credentials: map[string]any{
			"access_token": "at", "refresh_token": "rt",
			"profile_arn": "arn:aws:codewhisperer:us-east-1:123456789012:profile/k1",
			"region":      "us-east-1", "auth_method": "social",
		},
		Extra:         map[string]any{"mixed_scheduling": true},
		Concurrency:   2,
		Priority:      1,
		Status:        service.StatusActive,
		Schedulable:   true,
		AccountGroups: []service.AccountGroup{{AccountID: 1001, GroupID: groupID}},
	}
	kiro2 := &service.Account{
		ID: 1002, Name: "kiro-2", Platform: service.PlatformKiro, Type: service.AccountTypeOAuth,
		Credentials: map[string]any{
			"access_token": "at", "refresh_token": "rt",
			"profile_arn": "arn:aws:codewhisperer:us-east-1:123456789012:profile/k2",
			"region":      "us-east-1", "auth_method": "social",
		},
		Extra:         map[string]any{"mixed_scheduling": true},
		Concurrency:   2,
		Priority:      1,
		Status:        service.StatusActive,
		Schedulable:   true,
		AccountGroups: []service.AccountGroup{{AccountID: 1002, GroupID: groupID}},
	}
	ext := &service.Account{
		ID: 218, Name: "ext-anthropic", Platform: service.PlatformAnthropic, Type: service.AccountTypeAPIKey,
		Credentials: map[string]any{
			"api_key":  "sk-ant-test",
			"base_url": "https://api.anthropic.com",
		},
		Concurrency:   5,
		Priority:      20,
		Status:        service.StatusActive,
		Schedulable:   true,
		AccountGroups: []service.AccountGroup{{AccountID: 218, GroupID: groupID}},
	}
	return kiro1, kiro2, ext
}

func TestGatewayHandlerMessages_KiroContentFilterFailsOverDirectlyToNonKiroInHybridGroup(t *testing.T) {
	gin.SetMode(gin.TestMode)
	const sessionID = "123e4567-e89b-12d3-a456-426614174000"
	const metadataUserID = "user_a1b2c3d4e5f6a1b2c3d4e5f6a1b2c3d4e5f6a1b2c3d4e5f6a1b2c3d4e5f6a1b2_account__session_" + sessionID
	group := &service.Group{ID: 1813, Hydrated: true, Platform: service.PlatformAnthropic, Status: service.StatusActive}
	kiro1, kiro2, ext := newTestHybridKiroAccounts(group.ID)
	cache := newGatewayHandlerKiroRecoveryCache()
	upstream := &kiroCFHybridUpstream{kiroIDs: map[int64]bool{kiro1.ID: true, kiro2.ID: true}}

	h, cleanup := newHybridKiroFailoverHandler(t, group, []*service.Account{kiro1, kiro2, ext}, cache, upstream)
	t.Cleanup(cleanup)

	body := []byte(`{"model":"claude-sonnet-4-5","max_tokens":256,"stream":false,"metadata":{"user_id":"` + metadataUserID + `"},"messages":[{"role":"user","content":"security audit prompt"}]}`)
	c, rec := runGatewayHandlerKiroRecoveryRequest(t, h, group, body)

	require.Equal(t, http.StatusOK, rec.Code, "hybrid group must fail over to non-Kiro on Kiro content filter: %s", rec.Body.String())
	require.Contains(t, rec.Body.String(), "fallback ok")
	require.Len(t, upstream.accountIDs, 2, "must jump directly from first Kiro to non-Kiro without retrying other Kiro accounts")
	require.True(t, upstream.kiroIDs[upstream.accountIDs[0]], "first attempt should hit prio=1 Kiro")
	require.Equal(t, ext.ID, upstream.accountIDs[1], "second attempt must bypass all remaining Kiro accounts and hit external #218")
	require.False(t, service.HasOpsClientContentFiltered(c), "recovered request must not remain marked as client content-filtered")
	require.Equal(t, ext.ID, cache.sticky[gatewayHandlerKiroRecoveryKey(group.ID, sessionID)], "session must bind sticky to external account after failover")
}

func runGatewayHandlerChatCompletionsTest(t *testing.T, h *GatewayHandler, group *service.Group, body []byte) (*gin.Context, *httptest.ResponseRecorder) {
	return runKiroGuardRequest(t, group, body, "/v1/chat/completions", h.ChatCompletions)
}

func runKiroGuardRequest(t *testing.T, group *service.Group, body []byte, path string, serve gin.HandlerFunc) (*gin.Context, *httptest.ResponseRecorder) {
	t.Helper()
	rec := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(rec)
	req := httptest.NewRequest(http.MethodPost, path, bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	req = req.WithContext(context.WithValue(req.Context(), ctxkey.Group, group))
	c.Request = req
	apiKey := &service.APIKey{
		ID:      3001,
		UserID:  4001,
		GroupID: &group.ID,
		Status:  service.StatusActive,
		User: &service.User{
			ID:          4001,
			Concurrency: 10,
			Balance:     100,
		},
		Group: group,
	}
	c.Set(string(middleware.ContextKeyAPIKey), apiKey)
	c.Set(string(middleware.ContextKeyUser), middleware.AuthSubject{UserID: apiKey.UserID, Concurrency: 10})
	serve(c)
	return c, rec
}

type guardHandlerCache struct {
	*gatewayHandlerKiroRecoveryCache
	blocked  bool
	outcomes []string
}

func (s *guardHandlerCache) KiroRefusalGuard(_ context.Context, _, _, _, outcome string) (string, error) {
	s.outcomes = append(s.outcomes, outcome)
	if s.blocked {
		return "key-blocked", nil
	}
	return "allow", nil
}

func TestKiroRefusalGuardEndpoints(t *testing.T) {
	for _, hybrid := range []bool{true, false} {
		group := &service.Group{ID: 1813, Hydrated: true, Platform: service.PlatformKiro, Status: service.StatusActive}
		a, b, ext := newTestHybridKiroAccounts(group.ID)
		accounts := []*service.Account{a, b}
		if hybrid {
			group.Platform = service.PlatformAnthropic
			accounts = append(accounts, ext)
		}
		cache := &guardHandlerCache{gatewayHandlerKiroRecoveryCache: newGatewayHandlerKiroRecoveryCache(), blocked: true}
		up := &kiroCFHybridUpstream{kiroIDs: map[int64]bool{a.ID: true, b.ID: true}}
		h, cleanup := newHybridKiroFailoverHandler(t, group, accounts, cache, up)
		t.Cleanup(cleanup)
		for path, serve := range map[string]gin.HandlerFunc{"/v1/messages": h.Messages, "/v1/chat/completions": h.ChatCompletions, "/v1/responses": h.Responses} {
			t.Run(group.Platform+path, func(t *testing.T) {
				body := []byte(`{"model":"claude-sonnet-4-5","max_tokens":256,"messages":[{"role":"user","content":"hello"}]}`)
				if path == "/v1/responses" {
					body = []byte(`{"model":"claude-sonnet-4-5","input":"hello"}`)
				}
				up.accountIDs = nil
				up.stream = path == "/v1/responses"
				cache.outcomes = nil
				_, rec := runKiroGuardRequest(t, group, body, path, serve)
				require.Equal(t, []string{"check"}, cache.outcomes)
				if hybrid {
					require.Equal(t, []int64{ext.ID}, up.accountIDs)
					require.Equal(t, 200, rec.Code, rec.Body.String())
				} else {
					require.Empty(t, up.accountIDs)
					require.Equal(t, 400, rec.Code, rec.Body.String())
					require.Contains(t, rec.Body.String(), service.KiroRefusalCooldownMessage)
				}
			})
		}
	}
}

func TestGatewayHandlerChatCompletions_KiroContentFilterFailsOverInHybridGroup(t *testing.T) {
	gin.SetMode(gin.TestMode)
	group := &service.Group{ID: 1813, Hydrated: true, Platform: service.PlatformAnthropic, Status: service.StatusActive}
	kiro1, kiro2, ext := newTestHybridKiroAccounts(group.ID)
	cache := &guardHandlerCache{gatewayHandlerKiroRecoveryCache: newGatewayHandlerKiroRecoveryCache()}
	upstream := &kiroCFHybridUpstream{kiroIDs: map[int64]bool{kiro1.ID: true, kiro2.ID: true}}

	h, cleanup := newHybridKiroFailoverHandler(t, group, []*service.Account{kiro1, kiro2, ext}, cache, upstream)
	t.Cleanup(cleanup)

	body := []byte(`{"model":"claude-sonnet-4-5","max_tokens":256,"stream":false,"messages":[{"role":"user","content":"security audit prompt"}]}`)
	c, rec := runGatewayHandlerChatCompletionsTest(t, h, group, body)

	require.Equal(t, http.StatusOK, rec.Code, "CC hybrid group must fail over to non-Kiro: %s", rec.Body.String())
	require.Contains(t, rec.Body.String(), "fallback ok")
	require.Equal(t, []string{"check", "refusal"}, cache.outcomes)
	require.Len(t, upstream.accountIDs, 2)
	require.True(t, upstream.kiroIDs[upstream.accountIDs[0]])
	require.Equal(t, ext.ID, upstream.accountIDs[1])
	require.False(t, service.HasOpsClientContentFiltered(c))
}

func TestGatewayHandlerChatCompletions_KiroContentFilterPureKiroReturns400WithoutRetryingKiro(t *testing.T) {
	gin.SetMode(gin.TestMode)
	group := &service.Group{ID: 2001, Hydrated: true, Platform: service.PlatformKiro, Status: service.StatusActive}
	kiro1, kiro2, _ := newTestHybridKiroAccounts(group.ID)
	cache := newGatewayHandlerKiroRecoveryCache()
	upstream := &kiroCFHybridUpstream{kiroIDs: map[int64]bool{kiro1.ID: true, kiro2.ID: true}}

	h, cleanup := newHybridKiroFailoverHandler(t, group, []*service.Account{kiro1, kiro2}, cache, upstream)
	t.Cleanup(cleanup)

	body := []byte(`{"model":"claude-sonnet-4-5","max_tokens":256,"stream":false,"messages":[{"role":"user","content":"security audit prompt"}]}`)
	c, rec := runGatewayHandlerChatCompletionsTest(t, h, group, body)

	require.Equal(t, http.StatusBadRequest, rec.Code)
	require.Equal(t, "content_filter_error", gjson.GetBytes(rec.Body.Bytes(), "error.type").String())
	require.Equal(t, service.KiroContentFilteredClientMessage(), gjson.GetBytes(rec.Body.Bytes(), "error.message").String())
	require.Len(t, upstream.accountIDs, 1, "pure-Kiro group must NOT retry a second Kiro account on content filter")
	require.True(t, service.HasOpsClientContentFiltered(c))
}
