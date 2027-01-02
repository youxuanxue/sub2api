//go:build unit

package service

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/engine/protocolrouter"
	"github.com/Wei-Shaw/sub2api/internal/pkg/ctxkey"
	"github.com/stretchr/testify/require"
)

func candidateDiscoveryFixture(groups []Group, accounts []Account) (*UniversalCapabilityService, *APIKey) {
	resolver, _, key := globalCandidateFixture(groups, accounts)
	return &UniversalCapabilityService{entitlements: resolver.lister, resolver: resolver,
		fallback: func(_ context.Context, platform string) ([]string, error) {
			if platform == PlatformOpenAI {
				return []string{"gpt-5.4"}, nil
			}
			return nil, nil
		}}, key
}

func TestCandidateDiscoveryRetirementPreservesPlatformScope(t *testing.T) {
	resetPricingRegistrySnapshot(t)
	// Same public ID on distinct upstream platforms is the regression boundary.
	model := "gpt-5.4"
	groups := []Group{grp(10, PlatformAnthropic, 0, false), grp(20, PlatformGemini, 0, false)}
	accounts := []Account{globalCandidateAccount(1, 1, 10), globalCandidateAccount(2, 1, 20)}
	accounts[1].Platform, accounts[1].ChannelType = PlatformNewAPI, 1
	accounts[1].Credentials["model_mapping"] = map[string]any{model: model}
	attachTestProtocolCapability(&accounts[1], protocolrouter.ProtocolChatCompletions)
	for _, tc := range []struct {
		name    string
		kind    string
		expired bool
		hidden  bool
	}{
		{"retired", FailureKindProviderModelRetired, false, true},
		{"expired", FailureKindProviderModelRetired, true, false},
		{"auth", FailureKindAuthFailure, false, false},
		{"transient", FailureKindUpstream5xx, false, false},
		{"recovered", "", false, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			observedAt := time.Now()
			if tc.expired {
				observedAt = observedAt.Add(-2 * AvailabilityRollingWindow)
			}
			repo := &batchAvailabilityRepoStub{states: map[string]AvailabilityState{
				PlatformOpenAI + "/" + model: {Status: AvailabilityStatusUnreachable, LastFailureKind: tc.kind, LastFailureAt: &observedAt},
			}}
			svc, key := candidateDiscoveryFixture(groups, accounts)
			svc.modelFilter = NewModelListFilter(NewPricingCatalogService(nil), NewPricingAvailabilityService(repo, time.Now))
			origins := make(map[string]map[int64]Group)
			models, discovered, err := svc.discoverCandidates(context.Background(), key, UniversalProtocolOpenAI, origins)
			require.NoError(t, err)
			require.Len(t, models, 1)
			require.Contains(t, origins[model], int64(20), "surviving platform remains visible")
			if tc.hidden {
				require.NotContains(t, origins[model], int64(10), "billing-group platform cannot revive the actual retired platform")
				require.Len(t, discovered, 1)
				require.Equal(t, int64(2), discovered[0].ID)
			} else {
				require.Contains(t, origins[model], int64(10))
				require.Len(t, discovered, 2)
			}
			// Evidence is a display policy, not an execution admission gate.
			key.RoutingMode, key.Group, key.GroupID = RoutingModeDirect, &groups[0], &groups[0].ID
			_, state := prepareGlobalCandidate(t, svc.resolver, key)
			require.Equal(t, int64(1), state.current.account.ID)
		})
	}
}

func TestUS050_CandidateDiscoveryUsesActualAccountAndNativePlan(t *testing.T) {
	group := grp(1, PlatformOpenAI, 99, false)
	account := globalCandidateAccount(115, 1, 1)
	account.Platform, account.ChannelType = PlatformNewAPI, 14
	account.Credentials["model_mapping"] = map[string]any{"claude-fable-5": "claude-fable-5"}
	attachTestProtocolCapability(&account, protocolrouter.ProtocolMessages)
	for _, universal := range []bool{false, true} {
		svc, key := candidateDiscoveryFixture([]Group{group}, []Account{account})
		if !universal {
			key.RoutingMode, key.Group, key.GroupID = RoutingModeDirect, &group, &group.ID
		}
		models, err := svc.List(context.Background(), key, UniversalProtocolAnthropic)
		require.NoError(t, err)
		require.Len(t, models, 1)
		require.Equal(t, "claude-fable-5", models[0].ID)
		require.Equal(t, int64(1), models[0].SelectedGroup.ID)
		if universal {
			require.Nil(t, key.Group, "discovery never binds the request key")
		}
	}
}

func TestUS050_CandidateDiscoveryRejectsConflictingOriginButKeepsPeer(t *testing.T) {
	groups := []Group{grp(10, PlatformAnthropic, -100, false), grp(20, PlatformGemini, 100, false), grp(30, PlatformGrok, 0, false)}
	price := 3.0
	groups[1].ModelPricing = []ChannelModelPricing{{Models: []string{"gpt-5.4"}, InputPrice: &price}}
	conflicted := globalCandidateAccount(115, 1, 10, 20)
	peer := globalCandidateAccount(124, 10, 30)
	svc, key := candidateDiscoveryFixture(groups, []Account{conflicted, peer})
	models, accounts, err := svc.DiscoverCandidates(context.Background(), key, UniversalProtocolOpenAI)
	require.NoError(t, err)
	require.Len(t, models, 1)
	require.Equal(t, int64(30), models[0].SelectedGroup.ID)
	require.Len(t, accounts, 1)
	require.Equal(t, int64(124), accounts[0].ID)

	svc, key = candidateDiscoveryFixture(groups, []Account{conflicted})
	_, err = svc.List(context.Background(), key, UniversalProtocolOpenAI)
	require.ErrorIs(t, err, ErrCandidatePolicyConflict)
}

func TestUS050_CandidateDiscoveryComparesPoliciesAgainstRepresentativeRequest(t *testing.T) {
	groups := []Group{grp(10, PlatformAnthropic, 0, false), grp(20, PlatformGemini, 0, false)}
	groups[0].MaxReasoningEffort, groups[1].MaxReasoningEffort = "low", "high"
	svc, key := candidateDiscoveryFixture(groups, []Account{globalCandidateAccount(115, 1, 10, 20)})
	staleBody := []byte(`{"model":"gpt-5.4","reasoning_effort":"high","messages":[{"role":"user","content":"old request"}]}`)
	ctx := svc.resolver.WithRequest(context.Background(), ShapeOpenAIChat, "/v1/chat/completions", "gpt-5.4", staleBody)
	models, err := svc.List(ctx, key, UniversalProtocolCodex)
	require.NoError(t, err, "an inactive reasoning policy does not conflict for a request without reasoning")
	require.Len(t, models, 1)
}

func TestUS050_CandidateDiscoveryKeepsLegalProtocolAfterAnotherPolicyConflict(t *testing.T) {
	groups := []Group{grp(10, PlatformOpenAI, 0, false), grp(20, PlatformOpenAI, 0, false)}
	groups[0].AllowMessagesDispatch, groups[1].AllowMessagesDispatch = true, true
	on, off := true, false
	groups[0].MessagesCompactionEnabled, groups[1].MessagesCompactionEnabled = &on, &off
	threshold := 1
	groups[0].MessagesCompactionInputTokensThreshold = &threshold
	svc, key := candidateDiscoveryFixture(groups, []Account{globalCandidateAccount(115, 1, 10, 20)})
	models, err := svc.List(context.Background(), key, UniversalProtocolAll)
	require.NoError(t, err)
	require.Len(t, models, 1)
	require.Contains(t, models[0].Protocols, UniversalProtocolOpenAI)
	require.NotContains(t, models[0].Protocols, UniversalProtocolAnthropic)
}

func TestUS050_CandidateDiscoverySeparatesPaymentTiersAndIgnoresRuntimeCapacity(t *testing.T) {
	groups := []Group{grp(10, PlatformAnthropic, 0, true), grp(20, PlatformGemini, 0, false)}
	price := 3.0
	groups[0].ModelPricing = []ChannelModelPricing{{Models: []string{"gpt-5.4"}, InputPrice: &price}}
	account := globalCandidateAccount(115, 1, 10, 20)
	reset := time.Now().Add(time.Hour)
	until := time.Now().Add(time.Hour)
	// Instantaneous capacity must not hide the model (精简 B): rate-limit and
	// temp_unschedulable while Schedulable stays true.
	account.RateLimitResetAt, account.TempUnschedulableUntil, account.Schedulable = &reset, &until, true
	svc, key := candidateDiscoveryFixture(groups, []Account{account})
	key.User.Balance = 0
	models, err := svc.List(context.Background(), key, UniversalProtocolOpenAI)
	require.NoError(t, err)
	require.Len(t, models, 1, "discovery ignores payment admission and temporary capacity windows")
}

func TestUS050_CandidateDiscoveryRequiresLiveAccount(t *testing.T) {
	// docs/approved/discovery-require-live-account.md:
	// positive — only unschedulable holders → hidden
	// negative — temp_unschedulable with Schedulable=true → still listed
	groups := []Group{grp(10, PlatformOpenAI, 0, false)}
	t.Run("schedulable_false_hides_model", func(t *testing.T) {
		account := globalCandidateAccount(115, 1, 10)
		account.Schedulable = false
		svc, key := candidateDiscoveryFixture(groups, []Account{account})
		models, err := svc.List(context.Background(), key, UniversalProtocolOpenAI)
		require.NoError(t, err)
		require.Empty(t, models, "active but Schedulable=false must not advertise models")
	})
	t.Run("temp_unschedulable_still_listed", func(t *testing.T) {
		account := globalCandidateAccount(115, 1, 10)
		until := time.Now().Add(time.Hour)
		account.TempUnschedulableUntil = &until
		account.Schedulable = true
		svc, key := candidateDiscoveryFixture(groups, []Account{account})
		models, err := svc.List(context.Background(), key, UniversalProtocolOpenAI)
		require.NoError(t, err)
		require.Len(t, models, 1, "temp_unschedulable alone must not hide discovery")
	})
	t.Run("live_peer_keeps_model", func(t *testing.T) {
		dead := globalCandidateAccount(115, 1, 10)
		dead.Schedulable = false
		live := globalCandidateAccount(116, 2, 10)
		svc, key := candidateDiscoveryFixture(groups, []Account{dead, live})
		models, err := svc.List(context.Background(), key, UniversalProtocolOpenAI)
		require.NoError(t, err)
		require.Len(t, models, 1, "a live peer is enough for discovery")
	})
}

func TestAccountIsLiveForDiscovery(t *testing.T) {
	live := globalCandidateAccount(1, 1, 10)
	require.True(t, live.IsLiveForDiscovery())
	live.Schedulable = false
	require.False(t, live.IsLiveForDiscovery())
	live.Schedulable = true
	live.Status = StatusError
	require.False(t, live.IsLiveForDiscovery())
	live.Status = StatusActive
	until := time.Now().Add(time.Hour)
	live.TempUnschedulableUntil = &until
	require.True(t, live.IsLiveForDiscovery(), "temp_unschedulable is not part of the live gate")
}

func TestUS050_CandidateDiscoveryPreservesDirectMappingOnly(t *testing.T) {
	group := grp(10, PlatformOpenAI, 0, false)
	group.AllowMessagesDispatch = true
	group.MessagesDispatchModelConfig.ExactModelMappings = map[string]string{"legacy-client-model": "gpt-5.4"}
	for _, universal := range []bool{false, true} {
		svc, key := candidateDiscoveryFixture([]Group{group}, []Account{globalCandidateAccount(115, 1, 10)})
		catalog := NewPricingCatalogService(nil)
		svc.modelFilter = NewModelListFilter(catalog, nil)
		if !universal {
			key.RoutingMode, key.Group, key.GroupID = RoutingModeDirect, &group, &group.ID
		}
		models, err := svc.List(context.Background(), key, UniversalProtocolOpenAI)
		require.NoError(t, err)
		ids := make([]string, 0, len(models))
		for _, model := range models {
			ids = append(ids, model.ID)
		}
		if universal {
			require.NotContains(t, ids, "legacy-client-model")
		} else {
			require.Contains(t, ids, "legacy-client-model")
		}
	}
}

func TestUS050_CandidateDiscoveryForcedPlatformUsesAccountNotGroup(t *testing.T) {
	groups := []Group{grp(10, PlatformAnthropic, 0, false), grp(20, PlatformOpenAI, 0, false)}
	account := globalCandidateAccount(115, 1, 10)
	attachTestProtocolCapability(&account, protocolrouter.ProtocolResponses)
	unrelated := globalCandidateAccount(124, 1, 20)
	unrelated.Platform = PlatformAnthropic
	svc, key := candidateDiscoveryFixture(groups, []Account{account, unrelated})
	models, accounts, err := svc.DiscoverCandidates(context.Background(), key, UniversalProtocolCodex)
	require.NoError(t, err)
	require.Len(t, models, 1)
	require.Equal(t, int64(10), models[0].SelectedGroup.ID)
	require.Len(t, accounts, 1)
	require.Equal(t, int64(115), accounts[0].ID)

	ctx := context.WithValue(context.Background(), ctxkey.ForcePlatform, PlatformGemini)
	models, err = svc.List(ctx, key, UniversalProtocolCodex)
	require.NoError(t, err)
	require.Empty(t, models)
}

func TestUS050_CandidateDiscoveryPropagatesPricingReadFailure(t *testing.T) {
	svc, key := candidateDiscoveryFixture([]Group{grp(10, PlatformOpenAI, 0, false)}, []Account{globalCandidateAccount(115, 1, 10)})
	failure := errors.New("channel database unavailable")
	svc.resolver.candidateGateway.channelService = NewChannelService(&mockChannelRepository{
		listAllFn: func(context.Context) ([]Channel, error) { return nil, failure },
	}, nil, nil, nil, nil)
	_, err := svc.List(context.Background(), key, UniversalProtocolOpenAI)
	require.ErrorIs(t, err, failure)
}

func TestCandidateDiscoveryKeepsVerifiedRouteWhenOtherProtocolIsUnknown(t *testing.T) {
	group := grpNoImage(10, PlatformOpenAI, 0, false)
	healthy := globalCandidateAccount(1, 1, 10)
	unknown := globalCandidateAccount(2, 1, 10)
	unknown.Credentials[openAIEndpointCapabilitiesCredentialKey] = []string{"chat_completions"}
	unknown.ProtocolEndpointCapability.SupportedProtocols = nil
	unknown.Schedulable = false
	svc, key := candidateDiscoveryFixture([]Group{group}, []Account{healthy, unknown})
	models, accounts, err := svc.DiscoverCandidates(context.Background(), key, UniversalProtocolAll)
	require.NoError(t, err)
	require.Len(t, models, 1)
	require.Contains(t, models[0].Protocols, UniversalProtocolOpenAI)
	require.Len(t, accounts, 1)
	require.Equal(t, healthy.ID, accounts[0].ID)
}

func TestCandidateDiscoveryPropagatesUnknownWhenNoVerifiedRouteExists(t *testing.T) {
	unknown := globalCandidateAccount(1, 1, 10)
	unknown.Credentials[openAIEndpointCapabilitiesCredentialKey] = []string{"chat_completions"}
	unknown.ProtocolEndpointCapability.SupportedProtocols = nil
	svc, key := candidateDiscoveryFixture([]Group{grpNoImage(10, PlatformOpenAI, 0, false)}, []Account{unknown})
	_, _, err := svc.DiscoverCandidates(context.Background(), key, UniversalProtocolAll)
	require.ErrorIs(t, err, ErrProtocolCapabilityUnknown)
}

func TestCandidateDiscoveryKeepsVerifiedModelsWhenDifferentModelIsUnknown(t *testing.T) {
	for _, unknownModel := range []string{"aaa-unknown-model", "zzz-unknown-model"} {
		t.Run(unknownModel, func(t *testing.T) {
			healthy := globalCandidateAccount(1, 1, 10)
			healthy.Credentials["model_mapping"] = map[string]any{"gpt-5.4": "gpt-5.4"}
			unknown := globalCandidateAccount(2, 1, 10)
			unknown.Credentials["model_mapping"] = map[string]any{unknownModel: unknownModel}
			unknown.Credentials[openAIEndpointCapabilitiesCredentialKey] = []string{"chat_completions"}
			unknown.ProtocolEndpointCapability.SupportedProtocols = nil
			svc, key := candidateDiscoveryFixture([]Group{grpNoImage(10, PlatformOpenAI, 0, false)}, []Account{healthy, unknown})
			models, accounts, err := svc.DiscoverCandidates(context.Background(), key, UniversalProtocolAll)
			require.NoError(t, err)
			require.Len(t, models, 1)
			require.Equal(t, "gpt-5.4", models[0].ID)
			require.Len(t, accounts, 1)
			require.Equal(t, healthy.ID, accounts[0].ID)
		})
	}
}

func TestCandidateDiscoverySkipsProviderPrefixedIDsForGeminiShape(t *testing.T) {
	// Prod 2026-10-16: universal /v1/models failed closed when any shape evaluated
	// catalog id "grok/grok-4.20-0309-non-reasoning" against live gemini-web accounts
	// (upstream path guard rejects "/"). Prefixed IDs must not abort discovery —
	// including OpenAI-shape evaluation of Gemini accounts (1.8.295 residual).
	prefixed := "grok/grok-4.20-0309-non-reasoning"
	geminiGroup := grpNoImage(740, PlatformGemini, 0, false)
	openaiGroup := grpNoImage(10, PlatformOpenAI, 0, false)
	gemini := globalCandidateAccount(255, 1, 740)
	gemini.Platform = PlatformGemini
	gemini.Credentials["model_mapping"] = map[string]any{
		"gemini-3.8-flash": "gemini-web-flash",
		prefixed:           "gemini-web-flash",
	}
	openai := globalCandidateAccount(1, 1, 10)
	openai.Credentials["model_mapping"] = map[string]any{
		"gpt-5.4": "gpt-5.4",
		prefixed:  "grok-4.20-0309-non-reasoning",
	}
	attachTestProtocolCapability(&openai, protocolrouter.ProtocolChatCompletions)
	svc, key := candidateDiscoveryFixture([]Group{openaiGroup, geminiGroup}, []Account{openai, gemini})
	models, _, err := svc.DiscoverCandidates(context.Background(), key, UniversalProtocolOpenAI)
	require.NoError(t, err, "provider-prefixed id must not fail-close /v1/models")
	ids := make([]string, 0, len(models))
	for _, m := range models {
		ids = append(ids, m.ID)
	}
	require.Contains(t, ids, "gpt-5.4")
}

func TestCandidateDiscoveryReturnsEmptyWhenProtocolRouteUnavailableAcrossCatalog(t *testing.T) {
	t.Run("openai_direct_key_listing_gemini", func(t *testing.T) {
		group := grpNoImage(2, PlatformOpenAI, 0, false)
		account := globalCandidateAccount(650, 1, 2)
		account.Type = AccountTypeOAuth
		account.Credentials = map[string]any{
			"model_mapping": map[string]any{
				"codex-auto-review": "codex-auto-review",
				"gpt-5.4":           "gpt-5.4",
			},
		}
		attachTestProtocolCapability(&account, protocolrouter.ProtocolResponses)
		svc, key := candidateDiscoveryFixture([]Group{group}, []Account{account})
		key.RoutingMode, key.Group, key.GroupID = RoutingModeDirect, &group, &group.ID

		models, accounts, err := svc.DiscoverCandidates(context.Background(), key, UniversalProtocolGemini)
		require.NoError(t, err)
		require.Empty(t, models)
		require.Empty(t, accounts)
	})

	t.Run("gemini_only_openai_key_listing_codex", func(t *testing.T) {
		group := grpNoImage(10, PlatformOpenAI, 0, false)
		account := globalCandidateAccount(1, 1, 10)
		account.Credentials["model_mapping"] = map[string]any{"gpt-5.4": "gpt-5.4"}
		attachTestProtocolCapability(&account, protocolrouter.ProtocolGeminiGenerateContent)
		svc, key := candidateDiscoveryFixture([]Group{group}, []Account{account})

		models, accounts, err := svc.DiscoverCandidates(context.Background(), key, UniversalProtocolCodex)
		require.NoError(t, err)
		require.Empty(t, models)
		require.Empty(t, accounts)
	})

	t.Run("unknown_capability_not_masked_by_peer_route_unavailable", func(t *testing.T) {
		group := grpNoImage(10, PlatformOpenAI, 0, false)
		unknown := globalCandidateAccount(1, 1, 10)
		unknown.Credentials[openAIEndpointCapabilitiesCredentialKey] = []string{"chat_completions"}
		unknown.ProtocolEndpointCapability.SupportedProtocols = nil
		peer := globalCandidateAccount(2, 2, 10)
		attachTestProtocolCapability(&peer, protocolrouter.ProtocolResponses)
		svc, key := candidateDiscoveryFixture([]Group{group}, []Account{unknown, peer})

		_, _, err := svc.DiscoverCandidates(context.Background(), key, UniversalProtocolGemini)
		require.ErrorIs(t, err, ErrProtocolCapabilityUnknown)
	})
}
