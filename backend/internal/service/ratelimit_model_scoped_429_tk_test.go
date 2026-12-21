//go:build unit

package service

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	newapitypes "github.com/QuantumNous/new-api/types"
	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/Wei-Shaw/sub2api/internal/engine/protocolrouter"
	"github.com/Wei-Shaw/sub2api/internal/relay/bridge"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

type modelScoped429RepoStub struct {
	mockAccountRepoForGemini
	setRateLimitedCalls int
	lastRateLimitedID   int64
	lastRateLimitedAt   time.Time
	modelCalls          []modelScoped429Call
	modelErr            error
}

type modelScoped429Call struct {
	accountID int64
	scope     string
	resetAt   time.Time
	reason    string
}

func (r *modelScoped429RepoStub) SetRateLimited(_ context.Context, id int64, resetAt time.Time) error {
	r.setRateLimitedCalls++
	r.lastRateLimitedID = id
	r.lastRateLimitedAt = resetAt
	return nil
}

func (r *modelScoped429RepoStub) SetModelRateLimit(_ context.Context, id int64, scope string, resetAt time.Time, reason ...string) error {
	var reasonStr string
	if len(reason) > 0 {
		reasonStr = reason[0]
	}
	r.modelCalls = append(r.modelCalls, modelScoped429Call{
		accountID: id,
		scope:     scope,
		resetAt:   resetAt,
		reason:    reasonStr,
	})
	return r.modelErr
}

func (r *modelScoped429RepoStub) UpdateExtra(_ context.Context, _ int64, _ map[string]any) error {
	return nil
}

func newModelScoped429Account(id int64, platform, accType string) *Account {
	acc := &Account{
		ID:          id,
		Name:        "test-acc",
		Platform:    platform,
		Type:        accType,
		Status:      StatusActive,
		Schedulable: true,
		Concurrency: 5,
		Priority:    1,
		Credentials: map[string]any{
			"api_key":  "sk-test",
			"base_url": "https://tokensea.example.com/v1",
		},
		Extra: map[string]any{},
	}
	if platform == PlatformNewAPI {
		acc.ChannelType = 1
	}
	return acc
}

func TestBare429Fallback_NewAPICoolsOnlyRequestedModel(t *testing.T) {
	bodies := []struct {
		name string
		body []byte
	}{
		{
			name: "tokensea temporarily busy",
			body: []byte(`{"error":{"type":"rate_limit_error","message":"The service is temporarily busy. Please try again later."}}`),
		},
		{
			name: "tokensea model currently unavailable",
			body: []byte(`{"error":{"type":"rate_limit_error","message":"The requested model is currently unavailable"}}`),
		},
	}

	for _, tc := range bodies {
		t.Run(tc.name, func(t *testing.T) {
			repo := &modelScoped429RepoStub{}
			blocker := &runtimeBlockRecorder{}
			svc := NewRateLimitService(repo, nil, &config.Config{}, nil, nil)
			svc.SetAccountRuntimeBlocker(blocker)
			account := newModelScoped429Account(139, PlatformNewAPI, AccountTypeAPIKey)

			before := time.Now()
			shouldDisable := svc.HandleUpstreamError(context.Background(), account, http.StatusTooManyRequests, http.Header{}, tc.body, "gpt-6-luna")
			after := time.Now()

			require.False(t, shouldDisable)
			require.Zero(t, repo.setRateLimitedCalls, "bare 429 on known model must NOT call account-wide SetRateLimited")
			require.Empty(t, blocker.reasons, "model-scoped bare 429 must NOT trigger whole-account runtime block")
			require.Len(t, repo.modelCalls, 1)
			require.Equal(t, int64(139), repo.modelCalls[0].accountID)
			require.Equal(t, "gpt-6-luna", repo.modelCalls[0].scope)
			require.Equal(t, tk429FallbackModelCooldownReason, repo.modelCalls[0].reason)
			require.False(t, repo.modelCalls[0].resetAt.Before(before.Add(5*time.Second).Add(-time.Second)))
			require.False(t, repo.modelCalls[0].resetAt.After(after.Add(5*time.Second).Add(time.Second)))

			require.True(t, account.isModelRateLimitedWithContext(context.Background(), "gpt-6-luna"))
			require.False(t, account.IsSchedulableForModel("gpt-6-luna"))
			require.False(t, account.isModelRateLimitedWithContext(context.Background(), "gpt-6.3-astra"))
			require.True(t, account.IsSchedulableForModel("gpt-6.3-astra"))
			require.False(t, account.IsRateLimited())
			require.True(t, account.IsSchedulable())
		})
	}
}

func TestBare429Fallback_NewAPIBridgeDispatchPassesModel(t *testing.T) {
	gin.SetMode(gin.TestMode)

	t.Run("chat completions bridge 429 cools only gpt-6-luna", func(t *testing.T) {
		origDispatch := dispatchNewAPIChatCompletions
		t.Cleanup(func() { dispatchNewAPIChatCompletions = origDispatch })
		dispatchNewAPIChatCompletions = func(context.Context, *gin.Context, bridge.ChannelContextInput, []byte) (*bridge.DispatchOutcome, *newapitypes.NewAPIError) {
			return nil, newapitypes.NewErrorWithStatusCode(
				errors.New("The service is temporarily busy. Please try again later."),
				newapitypes.ErrorCodeBadResponseStatusCode,
				http.StatusTooManyRequests,
			)
		}

		repo := &modelScoped429RepoStub{}
		rls := NewRateLimitService(repo, nil, &config.Config{}, nil, nil)
		svc := &OpenAIGatewayService{rateLimitService: rls}
		account := newModelScoped429Account(139, PlatformNewAPI, AccountTypeAPIKey)

		rec := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(rec)
		c.Request = httptest.NewRequest(http.MethodPost, "/v1/chat/completions", nil)

		body := []byte(`{"model":"gpt-6-luna","messages":[{"role":"user","content":"ping"}]}`)
		_, err := svc.ForwardAsChatCompletionsDispatched(context.Background(), c, account, body, "", "")
		require.Error(t, err)
		require.Zero(t, repo.setRateLimitedCalls, "bridge 429 must NOT freeze entire #139 account")
		require.Len(t, repo.modelCalls, 1)
		require.Equal(t, "gpt-6-luna", repo.modelCalls[0].scope)
		require.Equal(t, tk429FallbackModelCooldownReason, repo.modelCalls[0].reason)
		require.False(t, account.IsSchedulableForModel("gpt-6-luna"))
		require.True(t, account.IsSchedulableForModel("gpt-6.3-astra"))
		require.False(t, account.IsRateLimited())
	})

	t.Run("responses bridge 429 cools only gpt-6-luna", func(t *testing.T) {
		origDispatch := dispatchNewAPIResponses
		t.Cleanup(func() { dispatchNewAPIResponses = origDispatch })
		dispatchNewAPIResponses = func(context.Context, *gin.Context, bridge.ChannelContextInput, []byte) (*bridge.DispatchOutcome, *newapitypes.NewAPIError) {
			return nil, newapitypes.NewErrorWithStatusCode(
				errors.New("The requested model is currently unavailable"),
				newapitypes.ErrorCodeBadResponseStatusCode,
				http.StatusTooManyRequests,
			)
		}

		repo := &modelScoped429RepoStub{}
		rls := NewRateLimitService(repo, nil, &config.Config{}, nil, nil)
		svc := &OpenAIGatewayService{rateLimitService: rls}
		account := newModelScoped429Account(139, PlatformNewAPI, AccountTypeAPIKey)

		rec := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(rec)
		c.Request = httptest.NewRequest(http.MethodPost, "/v1/responses", nil)

		body := []byte(`{"model":"gpt-6-luna","input":"ping"}`)
		_, err := svc.ForwardAsResponsesDispatched(context.Background(), c, account, body)
		require.Error(t, err)
		require.Zero(t, repo.setRateLimitedCalls, "responses bridge 429 must NOT freeze entire #139 account")
		require.Len(t, repo.modelCalls, 1)
		require.Equal(t, "gpt-6-luna", repo.modelCalls[0].scope)
		require.Equal(t, tk429FallbackModelCooldownReason, repo.modelCalls[0].reason)
		require.False(t, account.IsSchedulableForModel("gpt-6-luna"))
		require.True(t, account.IsSchedulableForModel("gpt-6.3-astra"))
		require.False(t, account.IsRateLimited())
	})

	t.Run("protocol execution plan resolves mapped model on bridge penalty", func(t *testing.T) {
		repo := &modelScoped429RepoStub{}
		rls := NewRateLimitService(repo, nil, &config.Config{}, nil, nil)
		account := newModelScoped429Account(139, PlatformNewAPI, AccountTypeAPIKey)
		account.Credentials["model_mapping"] = map[string]any{
			"gpt-6-luna":    "gpt-6-luna",
			"gpt-6.3-astra": "gpt-6.3-astra",
		}
		attachTestProtocolCapability(account, protocolrouter.ProtocolChatCompletions)
		req, err := protocolrouter.ParseCanonicalRequest(
			protocolrouter.ProtocolChatCompletions,
			protocolrouter.ResponsesPathNone,
			"gpt-6-luna",
			false,
			[]byte(`{"model":"gpt-6-luna","messages":[{"role":"user","content":"ping"}]}`),
		)
		require.NoError(t, err)
		snapshot, err := protocolAccountSnapshotForRequest(account, req)
		require.NoError(t, err)
		plan, err := NewProtocolRouter().Plan(req, snapshot)
		require.NoError(t, err)
		ctx := withProtocolExecutionPlan(context.Background(), plan)

		tkHandleBridgeUpstreamPenalty(ctx, rls, account, upstreamBridgeError(http.StatusTooManyRequests, "The service is temporarily busy. Please try again later."))

		require.Zero(t, repo.setRateLimitedCalls)
		require.Len(t, repo.modelCalls, 1)
		require.Equal(t, "gpt-6-luna", repo.modelCalls[0].scope)
		require.False(t, account.IsSchedulableForModel("gpt-6-luna"))
		require.True(t, account.IsSchedulableForModel("gpt-6.3-astra"))
	})
}

func TestBare429Fallback_OpenAIOAuthCoolsOnlyRequestedModel(t *testing.T) {
	t.Run("direct RateLimitService without runtime blocker", func(t *testing.T) {
		repo := &modelScoped429RepoStub{}
		svc := NewRateLimitService(repo, nil, &config.Config{}, nil, nil)
		account := newModelScoped429Account(101, PlatformOpenAI, AccountTypeOAuth)

		svc.HandleUpstreamError(
			context.Background(),
			account,
			http.StatusTooManyRequests,
			http.Header{},
			[]byte(`{"error":{"type":"rate_limit_error","message":"Rate limit exceeded"}}`),
			"gpt-6-luna",
		)

		require.Zero(t, repo.setRateLimitedCalls)
		require.Len(t, repo.modelCalls, 1)
		require.Equal(t, "gpt-6-luna", repo.modelCalls[0].scope)
		require.Equal(t, tk429FallbackModelCooldownReason, repo.modelCalls[0].reason)
		require.True(t, account.isModelRateLimitedWithContext(context.Background(), "gpt-6-luna"))
		require.False(t, account.IsSchedulableForModel("gpt-6-luna"))
		require.False(t, account.isModelRateLimitedWithContext(context.Background(), "gpt-6.3-astra"))
		require.True(t, account.IsSchedulableForModel("gpt-6.3-astra"))
		require.False(t, account.IsRateLimited())
	})

	t.Run("wired OpenAIGatewayService after 2m retry window skips whole-account runtime block", func(t *testing.T) {
		repo := &modelScoped429RepoStub{}
		rls := NewRateLimitService(repo, nil, &config.Config{}, nil, nil)
		gw := &OpenAIGatewayService{rateLimitService: rls}
		rls.SetAccountRuntimeBlocker(gw)
		account := newModelScoped429Account(102, PlatformOpenAI, AccountTypeOAuth)
		// Expire the 2-minute same-account OAuth retry window to reproduce sustained flood.
		gw.openaiOAuth429RetryStartedAt.Store(account.ID, time.Now().Add(-openAIOAuth429RetryWindow-time.Second))

		shouldDisable := gw.handleOpenAIAccountUpstreamError(
			context.Background(),
			account,
			http.StatusTooManyRequests,
			http.Header{},
			[]byte(`{"error":{"type":"rate_limit_error","message":"Too many requests"}}`),
			"gpt-6-luna",
		)

		require.False(t, shouldDisable)
		require.Zero(t, repo.setRateLimitedCalls)
		require.False(t, gw.isOpenAIAccountRuntimeBlocked(account), "bare 429 on known model must NOT runtime-block entire OAuth account")
		require.Len(t, repo.modelCalls, 1)
		require.Equal(t, "gpt-6-luna", repo.modelCalls[0].scope)
		require.Equal(t, tk429FallbackModelCooldownReason, repo.modelCalls[0].reason)
		require.False(t, account.IsSchedulableForModel("gpt-6-luna"))
		require.True(t, account.IsSchedulableForModel("gpt-6.3-astra"))
		require.False(t, account.IsRateLimited())
	})

	t.Run("does not shorten existing longer model cooldown from OAuth pressure path", func(t *testing.T) {
		repo := &modelScoped429RepoStub{}
		rls := NewRateLimitService(repo, nil, &config.Config{}, nil, nil)
		gw := &OpenAIGatewayService{rateLimitService: rls}
		rls.SetAccountRuntimeBlocker(gw)
		account := newModelScoped429Account(103, PlatformOpenAI, AccountTypeOAuth)
		gw.openaiOAuth429RetryStartedAt.Store(account.ID, time.Now().Add(-openAIOAuth429RetryWindow-time.Second))

		before := time.Now()
		gw.handleOpenAIAccountUpstreamError(
			context.Background(),
			account,
			http.StatusTooManyRequests,
			http.Header{},
			[]byte(`{"error":{"type":"rate_limit_error","message":"Rate limit exceeded"}}`),
			"gpt-6-luna",
		)

		require.Zero(t, repo.setRateLimitedCalls)
		require.False(t, gw.isOpenAIAccountRuntimeBlocked(account))
		require.Len(t, repo.modelCalls, 1, "5s fallback must not overwrite 30s pressure cooldown")
		require.Equal(t, openAIOAuth429PressureModelCooldownReason, repo.modelCalls[0].reason)
		require.WithinDuration(t, before.Add(openAIOAuth429PressureModelCooldownDefault), repo.modelCalls[0].resetAt, 2*time.Second)
		require.False(t, account.IsSchedulableForModel("gpt-6-luna"))
		require.True(t, account.IsSchedulableForModel("gpt-6.3-astra"))
	})

	t.Run("sub-100 codex burst headers with known model cool only requested model", func(t *testing.T) {
		repo := &modelScoped429RepoStub{}
		rls := NewRateLimitService(repo, nil, &config.Config{}, nil, nil)
		gw := &OpenAIGatewayService{rateLimitService: rls}
		rls.SetAccountRuntimeBlocker(gw)
		account := newModelScoped429Account(104, PlatformOpenAI, AccountTypeOAuth)
		gw.openaiOAuth429RetryStartedAt.Store(account.ID, time.Now().Add(-openAIOAuth429RetryWindow-time.Second))

		headers := http.Header{}
		headers.Set("x-codex-primary-used-percent", "37")
		headers.Set("x-codex-primary-reset-after-seconds", "604800")
		headers.Set("x-codex-primary-window-minutes", "10080")
		headers.Set("x-codex-secondary-used-percent", "20")
		headers.Set("x-codex-secondary-reset-after-seconds", "3600")
		headers.Set("x-codex-secondary-window-minutes", "300")

		gw.handleOpenAIAccountUpstreamError(
			context.Background(),
			account,
			http.StatusTooManyRequests,
			headers,
			[]byte(`{"error":{"type":"rate_limit_error","message":"slow down"}}`),
			"gpt-6-luna",
		)

		require.Zero(t, repo.setRateLimitedCalls)
		require.False(t, gw.isOpenAIAccountRuntimeBlocked(account))
		require.Len(t, repo.modelCalls, 1)
		require.Equal(t, "gpt-6-luna", repo.modelCalls[0].scope)
		require.False(t, account.IsSchedulableForModel("gpt-6-luna"))
		require.True(t, account.IsSchedulableForModel("gpt-6.3-astra"))
	})
}

func TestBare429Fallback_EmptyModelFallsBackToAccountWide(t *testing.T) {
	for _, platform := range []string{PlatformOpenAI, PlatformNewAPI} {
		t.Run(platform, func(t *testing.T) {
			repo := &modelScoped429RepoStub{}
			svc := NewRateLimitService(repo, nil, &config.Config{}, nil, nil)
			account := newModelScoped429Account(201, platform, AccountTypeAPIKey)

			svc.HandleUpstreamError(
				context.Background(),
				account,
				http.StatusTooManyRequests,
				http.Header{},
				[]byte(`{"error":{"type":"rate_limit_error","message":"Rate limit exceeded"}}`),
			)

			require.Equal(t, 1, repo.setRateLimitedCalls)
			require.Equal(t, int64(201), repo.lastRateLimitedID)
			require.Empty(t, repo.modelCalls)
		})
	}
}

func TestBare429Fallback_OpenAIRealCodexResetHeaderStaysAccountWide(t *testing.T) {
	repo := &modelScoped429RepoStub{}
	rls := NewRateLimitService(repo, nil, &config.Config{}, nil, nil)
	gw := &OpenAIGatewayService{rateLimitService: rls}
	rls.SetAccountRuntimeBlocker(gw)
	account := newModelScoped429Account(301, PlatformOpenAI, AccountTypeOAuth)

	headers := http.Header{}
	headers.Set("x-codex-primary-used-percent", "100")
	headers.Set("x-codex-primary-reset-after-seconds", "3600")
	headers.Set("x-codex-primary-window-minutes", "300")
	headers.Set("x-codex-secondary-used-percent", "20")
	headers.Set("x-codex-secondary-reset-after-seconds", "604800")
	headers.Set("x-codex-secondary-window-minutes", "10080")

	gw.handleOpenAIAccountUpstreamError(
		context.Background(),
		account,
		http.StatusTooManyRequests,
		headers,
		[]byte(`{"error":{"type":"rate_limit_error","code":"rate_limit_exceeded"}}`),
		"gpt-6-luna",
	)

	require.Equal(t, 1, repo.setRateLimitedCalls, "real 100% x-codex window exhaustion must remain account-wide")
	require.Empty(t, repo.modelCalls)
	require.True(t, gw.isOpenAIAccountRuntimeBlocked(account))
	require.WithinDuration(t, time.Now().Add(time.Hour), repo.lastRateLimitedAt, 5*time.Second)
}

func TestBare429Fallback_NonOpenAINonNewAPIUnchanged(t *testing.T) {
	for _, platform := range []string{PlatformAnthropic, PlatformGemini} {
		t.Run(platform, func(t *testing.T) {
			repo := &modelScoped429RepoStub{}
			svc := NewRateLimitService(repo, nil, &config.Config{}, nil, nil)
			account := newModelScoped429Account(401, platform, AccountTypeOAuth)

			svc.handle429(
				context.Background(),
				account,
				http.Header{},
				[]byte(`{"error":{"message":"rate limit exceeded"}}`),
				"claude-sonnet-4-5",
			)

			require.Equal(t, 1, repo.setRateLimitedCalls)
			require.Empty(t, repo.modelCalls)
		})
	}
}

func TestBare429Fallback_SchedulerIsolation_CandidateRequestAndOpenAIAccountScheduler(t *testing.T) {
	cases := []struct {
		name        string
		platform    string
		accountType string
		channelType int
		protocol    protocolrouter.Protocol
		shape       UniversalShape
		path        string
		lunaBody    string
		astraBody   string
	}{
		{
			name:        "PlatformOpenAI OAuth",
			platform:    PlatformOpenAI,
			accountType: AccountTypeOAuth,
			channelType: 0,
			protocol:    protocolrouter.ProtocolResponses,
			shape:       ShapeOpenAIChat,
			path:        "/v1/responses",
			lunaBody:    `{"model":"gpt-6-luna","input":"hi"}`,
			astraBody:   `{"model":"gpt-6.3-astra","input":"hi"}`,
		},
		{
			name:        "PlatformNewAPI TokenSea",
			platform:    PlatformNewAPI,
			accountType: AccountTypeAPIKey,
			channelType: 1,
			protocol:    protocolrouter.ProtocolChatCompletions,
			shape:       ShapeOpenAIChat,
			path:        "/v1/chat/completions",
			lunaBody:    `{"model":"gpt-6-luna","messages":[{"role":"user","content":"hi"}]}`,
			astraBody:   `{"model":"gpt-6.3-astra","messages":[{"role":"user","content":"hi"}]}`,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			repo := &modelScoped429RepoStub{}
			rls := NewRateLimitService(repo, nil, &config.Config{}, nil, nil)

			account := Account{
				ID:          500 + int64(tc.channelType),
				Name:        tc.name,
				Platform:    tc.platform,
				Type:        tc.accountType,
				ChannelType: tc.channelType,
				Status:      StatusActive,
				Schedulable: true,
				Concurrency: 5,
				Priority:    1,
				GroupIDs:    []int64{2},
				Credentials: map[string]any{
					"api_key":      "sk-test",
					"access_token": "oauth-test",
					"base_url":     "https://api.example.com/v1",
					"model_mapping": map[string]any{
						"gpt-6-luna":    "gpt-6-luna",
						"gpt-6.3-astra": "gpt-6.3-astra",
					},
				},
				Extra: map[string]any{
					"privacy_mode": PrivacyModeTrainingOff,
				},
			}
			attachTestProtocolCapability(&account, tc.protocol)

			// Trigger bare 429 on gpt-6-luna.
			rls.HandleUpstreamError(
				context.Background(),
				&account,
				http.StatusTooManyRequests,
				http.Header{},
				[]byte(`{"error":{"type":"rate_limit_error","message":"The service is temporarily busy. Please try again later."}}`),
				"gpt-6-luna",
			)
			require.Zero(t, repo.setRateLimitedCalls)
			require.Len(t, repo.modelCalls, 1)

			// 1. OpenAIAccountScheduler (used by WS & OpenAI non-candidate scheduling)
			groupID := int64(2)
			openAISvc := &OpenAIGatewayService{
				accountRepo:      schedulerTestOpenAIAccountRepo{accounts: []Account{account}},
				rateLimitService: rls,
			}
			sched := &defaultOpenAIAccountScheduler{service: openAISvc}

			lunaEligible, lunaStats := sched.openAICandidatesBeforeWindow(context.Background(), []Account{account}, OpenAIAccountScheduleRequest{
				GroupID:        &groupID,
				GroupPlatform:  tc.platform,
				RequestedModel: "gpt-6-luna",
			})
			require.Empty(t, lunaEligible, "OpenAIAccountScheduler must skip account for cooled gpt-6-luna")
			require.Equal(t, 1, lunaStats.reasons["not_schedulable"])

			astraEligible, _ := sched.openAICandidatesBeforeWindow(context.Background(), []Account{account}, OpenAIAccountScheduleRequest{
				GroupID:        &groupID,
				GroupPlatform:  tc.platform,
				RequestedModel: "gpt-6.3-astra",
			})
			require.Len(t, astraEligible, 1, "OpenAIAccountScheduler must keep account eligible for gpt-6.3-astra")
			require.Equal(t, account.ID, astraEligible[0].ID)

			// 2. CandidateRequest (used by HTTP gateway selection)
			group := grp(2, tc.platform, 0, false)
			resolver, _, key := globalCandidateFixture([]Group{group}, []Account{account})

			_, _, err := resolver.PrepareCandidateRequest(
				context.Background(), key, tc.shape, tc.path,
				"gpt-6-luna", []byte(tc.lunaBody), "", "",
			)
			require.ErrorIs(t, err, ErrUniversalCapacityUnavailable, "CandidateRequest must exclude cooled gpt-6-luna")

			astraCtx, astraReq, err := resolver.PrepareCandidateRequest(
				context.Background(), key, tc.shape, tc.path,
				"gpt-6.3-astra", []byte(tc.astraBody), "", "",
			)
			require.NoError(t, err, "CandidateRequest must admit unrelated gpt-6.3-astra")
			sel, err := astraReq.selectAccount(astraCtx, candidateSelectOptions{})
			require.NoError(t, err)
			require.NotNil(t, sel)
			require.Equal(t, account.ID, sel.Account.ID)
		})
	}
}
