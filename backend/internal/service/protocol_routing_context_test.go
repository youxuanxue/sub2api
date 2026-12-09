package service

import (
	"context"
	"errors"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/Wei-Shaw/sub2api/internal/engine/protocolrouter"
)

type protocolRoutingNoopAdapter struct{}

func (protocolRoutingNoopAdapter) Execute(context.Context, protocolrouter.Execution) (protocolrouter.Result, error) {
	return protocolrouter.Result{}, nil
}

func protocolRoutingTestRouter() *protocolrouter.Router {
	adapter := protocolRoutingNoopAdapter{}
	return protocolrouter.New(protocolrouter.AdapterCatalog{
		protocolrouter.AdapterMessagesIdentity:    adapter,
		protocolrouter.AdapterMessagesToResponses: adapter,
		protocolrouter.AdapterMessagesToChat:      adapter,
		protocolrouter.AdapterChatIdentity:        adapter,
		protocolrouter.AdapterChatToResponses:     adapter,
		protocolrouter.AdapterChatToMessages:      adapter,
		protocolrouter.AdapterResponsesIdentity:   adapter,
		protocolrouter.AdapterResponsesToChat:     adapter,
		protocolrouter.AdapterResponsesToMessages: adapter,
	})
}

func protocolRoutingTestRequest(t *testing.T, protocol protocolrouter.Protocol) protocolrouter.CanonicalRequest {
	return protocolRoutingTestRequestForPath(t, protocol, protocolrouter.ResponsesPathNone)
}

func protocolRoutingTestRequestForPath(
	t *testing.T,
	protocol protocolrouter.Protocol,
	responsesPath protocolrouter.ResponsesPathKind,
) protocolrouter.CanonicalRequest {
	t.Helper()
	req, err := protocolrouter.NewCanonicalRequest(protocolrouter.CanonicalRequestInput{
		InboundProtocol: protocol,
		RequestedModel:  "gpt-5.4",
		ResponsesPath:   responsesPath,
		Profile:         protocolrouter.RequestProfile{ContentKinds: protocolrouter.ContentText},
		Body:            []byte(`{"model":"gpt-5.4","messages":[{"role":"user","content":"hi"}]}`),
	})
	if err != nil {
		t.Fatalf("NewCanonicalRequest: %v", err)
	}
	return req
}

func TestProtocolRoutingCanonicalFactReplacesLegacyTextCapabilityGate(t *testing.T) {
	ctx := WithProtocolRouting(
		context.Background(),
		protocolRoutingTestRouter(),
		protocolRoutingTestRequestForPath(t, protocolrouter.ProtocolResponses, protocolrouter.ResponsesPathInputTokens),
	)
	account := protocolRoutingOpenAIAccount(3, "responses")
	account.Credentials["openai_capabilities"] = []any{"embeddings"}

	if !isOpenAICompatibleAccountEligibleForRequest(
		ctx,
		account,
		PlatformOpenAI,
		"gpt-5.4",
		false,
		OpenAIEndpointCapabilityChatCompletions,
	) {
		t.Fatal("legacy text capability overrode canonical supported_protocols")
	}
}

func TestResponsesInputTokensRequiresNativeResponsesRoute(t *testing.T) {
	ctx := WithProtocolRouting(
		context.Background(),
		protocolRoutingTestRouter(),
		protocolRoutingTestRequestForPath(t, protocolrouter.ProtocolResponses, protocolrouter.ResponsesPathInputTokens),
	)
	if ProtocolRouteLegal(ctx, protocolRoutingOpenAIAccount(4, "chat_completions"), "gpt-5.4") {
		t.Fatal("responses input_tokens converted to chat_completions")
	}
	if !ProtocolRouteLegal(ctx, protocolRoutingOpenAIAccount(5, "responses"), "gpt-5.4") {
		t.Fatal("native responses input_tokens route was rejected")
	}
}

func TestSelectProtocolAccountForTokenCountReturnsSchedulerPlan(t *testing.T) {
	groupID := int64(10116)
	account := *protocolRoutingOpenAIAccount(6, "responses")
	account.Credentials["openai_capabilities"] = []any{"embeddings"}
	ctx := WithProtocolRouting(
		context.Background(),
		protocolRoutingTestRouter(),
		protocolRoutingTestRequestForPath(t, protocolrouter.ProtocolResponses, protocolrouter.ResponsesPathInputTokens),
	)
	svc := &OpenAIGatewayService{
		accountRepo: schedulerTestOpenAIAccountRepo{accounts: []Account{account}},
		cache:       &schedulerTestGatewayCache{},
		cfg:         &config.Config{},
	}

	selection, err := svc.SelectProtocolAccountForTokenCount(
		ctx,
		&groupID,
		"",
		"gpt-5.4",
		OpenAIEndpointCapabilityResponses,
		PlatformOpenAI,
	)
	if err != nil {
		t.Fatalf("SelectProtocolAccountForTokenCount: %v", err)
	}
	plan, ok := ProtocolPlanFromSelection(selection)
	if !ok {
		t.Fatal("token-count selection has no protocol plan")
	}
	if plan.AccountID() != account.ID || plan.TargetProtocol() != protocolrouter.ProtocolResponses ||
		plan.ResponsesPath() != protocolrouter.ResponsesPathInputTokens {
		t.Fatalf("selection plan = account %d target %q path %q", plan.AccountID(), plan.TargetProtocol(), plan.ResponsesPath())
	}
}

func protocolRoutingOpenAIAccount(id int64, protocols ...string) *Account {
	supported := make([]protocolrouter.Protocol, len(protocols))
	for i, protocol := range protocols {
		supported[i] = protocolrouter.Protocol(protocol)
	}
	account := &Account{
		ID:          id,
		Platform:    PlatformOpenAI,
		Type:        AccountTypeAPIKey,
		Status:      StatusActive,
		Schedulable: true,
		Credentials: map[string]any{
			"api_key":  "secret",
			"base_url": "https://relay.example.test/v1",
		},
		Extra: map[string]any{},
	}
	attachTestProtocolCapability(account, supported...)
	return account
}

func attachTestProtocolCapability(account *Account, protocols ...protocolrouter.Protocol) {
	identity, governed, err := BuildProtocolEndpointIdentity(account)
	if err != nil || !governed {
		panic("invalid governed protocol test account")
	}
	id := account.ID + 100000
	if id <= 0 {
		id = 100000
	}
	account.ProtocolEndpointCapabilityID = &id
	account.ProtocolEndpointCapability = &ProtocolEndpointCapability{
		ID:                 id,
		CapabilityKey:      identity.Key(),
		Identity:           identity,
		SupportedProtocols: append([]protocolrouter.Protocol(nil), protocols...),
		Revision:           1,
		ProbeEvidence:      ProtocolProbeEvidence{InitialProbeCompleted: true},
	}
}

func protocolRoutingClaudeCodeMessagesRequest(t *testing.T) protocolrouter.CanonicalRequest {
	t.Helper()
	req, err := protocolrouter.NewCanonicalRequest(protocolrouter.CanonicalRequestInput{
		InboundProtocol: protocolrouter.ProtocolMessages,
		RequestedModel:  "gpt-5.4",
		Profile: protocolrouter.RequestProfile{
			Tools:        true,
			ToolChoice:   protocolrouter.ToolChoiceAuto,
			ContentKinds: protocolrouter.ContentText,
		},
		Body: []byte(`{"model":"gpt-5.4","tools":[{"name":"lookup"}],"messages":[{"role":"user","content":"hi"}]}`),
	})
	if err != nil {
		t.Fatalf("NewCanonicalRequest: %v", err)
	}
	return req
}

func TestOpenAIEdgeMirrorPlansClaudeCodeMessagesAsResponses(t *testing.T) {
	account := &Account{
		ID:          68,
		Platform:    PlatformOpenAI,
		Type:        AccountTypeAPIKey,
		Status:      StatusActive,
		Schedulable: true,
		Credentials: map[string]any{
			"api_key":  "secret",
			"base_url": "https://upstream.example.test",
		},
	}
	attachTestProtocolCapability(account,
		protocolrouter.ProtocolMessages,
		protocolrouter.ProtocolChatCompletions,
		protocolrouter.ProtocolResponses,
	)
	ctx := WithProtocolRouting(
		context.Background(),
		protocolRoutingTestRouter(),
		protocolRoutingClaudeCodeMessagesRequest(t),
	)
	if !ProtocolRouteLegal(ctx, account, "gpt-5.4") {
		t.Fatal("Claude Code messages on openai-us4 edge stub were not route-legal")
	}
	plan, governed, err := protocolPlanForAccount(ctx, account, "gpt-5.4")
	if !governed || err != nil {
		t.Fatalf("protocolPlanForAccount: governed=%v err=%v", governed, err)
	}
	if plan.TargetProtocol() != protocolrouter.ProtocolResponses ||
		plan.AdapterID() != protocolrouter.AdapterMessagesToResponses {
		t.Fatalf("plan target/adapter = %q/%q, want responses/%s",
			plan.TargetProtocol(), plan.AdapterID(), protocolrouter.AdapterMessagesToResponses)
	}
}

func protocolRoutingClaudeMessagesRequest(t *testing.T, model string) protocolrouter.CanonicalRequest {
	t.Helper()
	req, err := protocolrouter.NewCanonicalRequest(protocolrouter.CanonicalRequestInput{
		InboundProtocol: protocolrouter.ProtocolMessages,
		RequestedModel:  model,
		Profile: protocolrouter.RequestProfile{
			Tools:        true,
			ToolChoice:   protocolrouter.ToolChoiceAuto,
			ContentKinds: protocolrouter.ContentText,
		},
		Body: []byte(`{"model":"` + model + `","tools":[{"name":"lookup"}],"messages":[{"role":"user","content":"hi"}]}`),
	})
	if err != nil {
		t.Fatalf("NewCanonicalRequest: %v", err)
	}
	return req
}

func protocolRoutingRelinkedOpenAIAccount(id int64, baseURL string, protocols ...string) *Account {
	account := protocolRoutingOpenAIAccount(id, protocols...)
	account.Credentials["base_url"] = baseURL
	supported := make([]protocolrouter.Protocol, len(protocols))
	for i, protocol := range protocols {
		supported[i] = protocolrouter.Protocol(protocol)
	}
	attachTestProtocolCapability(account, supported...)
	return account
}

func TestDualStackOpenAIRelayPlansNonClaudeMessagesAwayFromNativeIdentity(t *testing.T) {
	tokenseaLike := protocolRoutingRelinkedOpenAIAccount(92, "https://agent.tokensea.ai/v1", "messages", "chat_completions")
	cloudwiseLike := protocolRoutingRelinkedOpenAIAccount(95, "https://api.cloudwise.ai/api", "messages", "chat_completions", "responses")

	t.Run("tokensea gpt-5.4 uses chat_completions", func(t *testing.T) {
		ctx := WithProtocolRouting(context.Background(), protocolRoutingTestRouter(), protocolRoutingClaudeCodeMessagesRequest(t))
		if !ProtocolRouteLegal(ctx, tokenseaLike, "gpt-5.4") {
			t.Fatal("tokensea dual-stack must still route Claude Code gpt-5.4")
		}
		plan, governed, err := protocolPlanForAccount(ctx, tokenseaLike, "gpt-5.4")
		if !governed || err != nil {
			t.Fatalf("protocolPlanForAccount: governed=%v err=%v", governed, err)
		}
		if plan.TargetProtocol() != protocolrouter.ProtocolChatCompletions ||
			plan.AdapterID() != protocolrouter.AdapterMessagesToChat {
			t.Fatalf("plan target/adapter = %q/%q, want chat_completions/%s",
				plan.TargetProtocol(), plan.AdapterID(), protocolrouter.AdapterMessagesToChat)
		}
	})

	t.Run("cloudwise MiniMax uses chat_completions not responses", func(t *testing.T) {
		req := protocolRoutingClaudeMessagesRequest(t, "MiniMax-M3")
		ctx := WithProtocolRouting(context.Background(), protocolRoutingTestRouter(), req)
		if !ProtocolRouteLegal(ctx, cloudwiseLike, "MiniMax-M3") {
			t.Fatal("cloudwise dual-stack must still route Claude Code MiniMax")
		}
		plan, governed, err := protocolPlanForAccount(ctx, cloudwiseLike, "MiniMax-M3")
		if !governed || err != nil {
			t.Fatalf("protocolPlanForAccount: governed=%v err=%v", governed, err)
		}
		if plan.TargetProtocol() != protocolrouter.ProtocolChatCompletions ||
			plan.AdapterID() != protocolrouter.AdapterMessagesToChat {
			t.Fatalf("plan target/adapter = %q/%q, want chat_completions/%s",
				plan.TargetProtocol(), plan.AdapterID(), protocolrouter.AdapterMessagesToChat)
		}
	})

	t.Run("claude model stays on native messages", func(t *testing.T) {
		req := protocolRoutingClaudeMessagesRequest(t, "claude-sonnet-4-6")
		for _, account := range []*Account{tokenseaLike, cloudwiseLike} {
			ctx := WithProtocolRouting(context.Background(), protocolRoutingTestRouter(), req)
			plan, governed, err := protocolPlanForAccount(ctx, account, "claude-sonnet-4-6")
			if !governed || err != nil {
				t.Fatalf("account %d: governed=%v err=%v", account.ID, governed, err)
			}
			if plan.TargetProtocol() != protocolrouter.ProtocolMessages ||
				plan.AdapterID() != protocolrouter.AdapterMessagesIdentity {
				t.Fatalf("account %d plan target/adapter = %q/%q, want messages/%s",
					account.ID, plan.TargetProtocol(), plan.AdapterID(), protocolrouter.AdapterMessagesIdentity)
			}
		}
	})
}

func TestProtocolRoutingHardGateRejectsGovernedAccountWithoutLegalPath(t *testing.T) {
	ctx := WithProtocolRouting(
		context.Background(),
		protocolRoutingTestRouter(),
		protocolRoutingTestRequest(t, protocolrouter.ProtocolMessages),
	)
	missing := protocolRoutingOpenAIAccount(1)
	legal := protocolRoutingOpenAIAccount(2, "chat_completions")

	if ProtocolRouteLegal(ctx, missing, "gpt-5.4") {
		t.Fatal("account without supported_protocols passed the protocol hard gate")
	}
	if !ProtocolRouteLegal(ctx, legal, "gpt-5.4") {
		t.Fatal("account with messages -> chat_completions route failed the protocol hard gate")
	}
}

func TestProtocolRoutingDoesNotGovernOutOfScopeGeminiTransport(t *testing.T) {
	ctx := WithProtocolRouting(
		context.Background(),
		protocolRoutingTestRouter(),
		protocolRoutingTestRequest(t, protocolrouter.ProtocolMessages),
	)
	account := &Account{ID: 9, Platform: PlatformGemini, Type: AccountTypeOAuth}
	if !ProtocolRouteLegal(ctx, account, "gemini-3-flash") {
		t.Fatal("out-of-scope Gemini generateContent account was blocked")
	}
}

func TestOpenAIEligibilityUsesProtocolHardGateWithoutChangingOtherChecks(t *testing.T) {
	ctx := WithProtocolRouting(
		context.Background(),
		protocolRoutingTestRouter(),
		protocolRoutingTestRequest(t, protocolrouter.ProtocolChatCompletions),
	)
	missing := protocolRoutingOpenAIAccount(1)
	legal := protocolRoutingOpenAIAccount(2, "chat_completions")
	missingAuthorization := protocolRoutingOpenAIAccount(3, "chat_completions")
	delete(missingAuthorization.Credentials, "api_key")

	if isOpenAICompatibleAccountEligibleForRequest(ctx, missing, PlatformOpenAI, "gpt-5.4", false, OpenAIEndpointCapabilityChatCompletions) {
		t.Fatal("OpenAI eligibility admitted account without legal protocol route")
	}
	if !isOpenAICompatibleAccountEligibleForRequest(ctx, legal, PlatformOpenAI, "gpt-5.4", false, OpenAIEndpointCapabilityChatCompletions) {
		t.Fatal("OpenAI eligibility rejected otherwise-valid legal account")
	}
	if isOpenAICompatibleAccountEligibleForRequest(ctx, missingAuthorization, PlatformOpenAI, "gpt-5.4", false, OpenAIEndpointCapabilityChatCompletions) {
		t.Fatal("OpenAI eligibility admitted a governed account without authorization")
	}
	if (&GatewayService{}).isAccountSchedulableForModelSelection(ctx, missingAuthorization, "gpt-5.4") {
		t.Fatal("gateway scheduling admitted a governed account without authorization")
	}
}

func TestAdvancedSchedulerCompatibilityUsesProtocolHardGate(t *testing.T) {
	ctx := WithProtocolRouting(
		context.Background(),
		protocolRoutingTestRouter(),
		protocolRoutingTestRequest(t, protocolrouter.ProtocolChatCompletions),
	)
	scheduler := &defaultOpenAIAccountScheduler{}
	req := OpenAIAccountScheduleRequest{RequestedModel: "gpt-5.4"}

	compatible, _ := scheduler.isAccountRequestCompatibleReason(ctx, protocolRoutingOpenAIAccount(1), req)
	if compatible {
		t.Fatal("advanced scheduler admitted governed account without a legal protocol route")
	}
	compatible, reason := scheduler.isAccountRequestCompatibleReason(ctx, protocolRoutingOpenAIAccount(2, "chat_completions"), req)
	if !compatible {
		t.Fatalf("advanced scheduler rejected legal protocol route: %s", reason)
	}
}

func TestCanonicalPlanningOwnsGovernedModelRejectionReason(t *testing.T) {
	ctx := WithProtocolRouting(
		context.Background(),
		protocolRoutingTestRouter(),
		protocolRoutingTestRequest(t, protocolrouter.ProtocolChatCompletions),
	)
	account := protocolRoutingOpenAIAccount(3, "chat_completions")
	account.Credentials["model_mapping"] = map[string]any{
		"another-model": "upstream-model",
	}

	eligible, reason := protocolRequestEligibilityReason(ctx, account, "gpt-5.4")
	if eligible || reason != "model_not_supported" {
		t.Fatalf("eligibility = %v/%q, want false/model_not_supported", eligible, reason)
	}
}

func TestOfficialOpenAIOAuthMappingGatesUnlistedOfficialModels(t *testing.T) {
	request, err := protocolrouter.NewCanonicalRequest(protocolrouter.CanonicalRequestInput{
		InboundProtocol: protocolrouter.ProtocolResponses,
		RequestedModel:  "gpt-5.6-sol",
		ResponsesPath:   protocolrouter.ResponsesPathCompact,
		Profile:         protocolrouter.RequestProfile{ContentKinds: protocolrouter.ContentText},
		Body:            []byte(`{"model":"gpt-5.6-sol","input":"hello"}`),
	})
	if err != nil {
		t.Fatalf("NewCanonicalRequest: %v", err)
	}

	unlisted := &Account{
		ID:          69,
		Platform:    PlatformOpenAI,
		Type:        AccountTypeOAuth,
		Status:      StatusActive,
		Schedulable: true,
		Credentials: map[string]any{
			"access_token":  "test-token",
			"model_mapping": map[string]any{"gpt-other": "gpt-other"},
		},
		Extra: map[string]any{"openai_compact_mode": OpenAICompactModeForceOn},
	}
	if !SeedOfficialSupportedProtocols(unlisted) {
		t.Fatal("test precondition: official OpenAI OAuth seed must succeed")
	}
	if unlisted.IsModelSupported("gpt-5.6-sol") {
		t.Fatal("test precondition: explicit mapping must reject the unlisted official model")
	}

	ctx := WithProtocolRouting(context.Background(), NewProtocolRouter(), request)
	eligible, reason := protocolRequestEligibilityReason(ctx, unlisted, "gpt-5.6-sol")
	if eligible || reason != "model_not_supported" {
		t.Fatalf("eligibility = %v/%q, want false/model_not_supported for unlisted official model", eligible, reason)
	}

	listed := &Account{
		ID:          68,
		Platform:    PlatformOpenAI,
		Type:        AccountTypeOAuth,
		Status:      StatusActive,
		Schedulable: true,
		Credentials: map[string]any{
			"access_token":  "test-token",
			"model_mapping": map[string]any{"gpt-5.6-sol": "gpt-5.6-sol"},
		},
		Extra: map[string]any{"openai_compact_mode": OpenAICompactModeForceOn},
	}
	if !SeedOfficialSupportedProtocols(listed) {
		t.Fatal("test precondition: listed official OpenAI OAuth seed must succeed")
	}
	eligible, reason = protocolRequestEligibilityReason(ctx, listed, "gpt-5.6-sol")
	if !eligible || reason != "" {
		t.Fatalf("eligibility = %v/%q, want true for mapped official model", eligible, reason)
	}
}

func TestOfficialOpenAIOAuthEmptyMappingDoesNotApplyWhitelistGate(t *testing.T) {
	request, err := protocolrouter.NewCanonicalRequest(protocolrouter.CanonicalRequestInput{
		InboundProtocol: protocolrouter.ProtocolResponses,
		RequestedModel:  "gpt-5.6-sol",
		ResponsesPath:   protocolrouter.ResponsesPathCompact,
		Profile:         protocolrouter.RequestProfile{ContentKinds: protocolrouter.ContentText},
		Body:            []byte(`{"model":"gpt-5.6-sol","input":"hello"}`),
	})
	if err != nil {
		t.Fatalf("NewCanonicalRequest: %v", err)
	}

	empty := officialOpenAIOAuthAccount(71)
	if empty.IsModelSupported("deepseek-v4") {
		t.Fatal("test precondition: empty official OAuth must reject foreign families")
	}
	if !empty.IsModelSupported("gpt-5.6-sol") {
		t.Fatal("test precondition: empty official OAuth must fail-open for unlisted official IDs")
	}

	ctx := WithProtocolRouting(context.Background(), NewProtocolRouter(), request)
	eligible, reason := protocolRequestEligibilityReason(ctx, empty, "gpt-5.6-sol")
	if !eligible || reason != "" {
		t.Fatalf("empty-mapping official OAuth eligibility = %v/%q, want true for unlisted official model", eligible, reason)
	}

	foreignReq, err := protocolrouter.NewCanonicalRequest(protocolrouter.CanonicalRequestInput{
		InboundProtocol: protocolrouter.ProtocolResponses,
		RequestedModel:  "deepseek-v4",
		ResponsesPath:   protocolrouter.ResponsesPathCompact,
		Profile:         protocolrouter.RequestProfile{ContentKinds: protocolrouter.ContentText},
		Body:            []byte(`{"model":"deepseek-v4","input":"hello"}`),
	})
	if err != nil {
		t.Fatalf("NewCanonicalRequest: %v", err)
	}
	eligible, reason = protocolRequestEligibilityReason(
		WithProtocolRouting(context.Background(), NewProtocolRouter(), foreignReq),
		empty,
		"deepseek-v4",
	)
	if eligible || reason != "model_not_supported" {
		t.Fatalf("empty-mapping official OAuth eligibility = %v/%q, want false/model_not_supported for foreign family", eligible, reason)
	}
}

func TestOfficialAnthropicEmptyMappingRejectsForeignModelsViaPlan(t *testing.T) {
	request, err := protocolrouter.NewCanonicalRequest(protocolrouter.CanonicalRequestInput{
		InboundProtocol: protocolrouter.ProtocolMessages,
		RequestedModel:  "deepseek-v4-flash",
		Profile:         protocolrouter.RequestProfile{ContentKinds: protocolrouter.ContentText},
		Body:            []byte(`{"model":"deepseek-v4-flash","messages":[{"role":"user","content":"hi"}]}`),
	})
	if err != nil {
		t.Fatalf("NewCanonicalRequest: %v", err)
	}

	account := officialAnthropicOAuthAccount(72)
	if !account.IsModelSupported("deepseek-v4-flash") {
		t.Fatal("test precondition: empty Anthropic mapping still allow-alls at IsModelSupported")
	}

	ctx := WithProtocolRouting(context.Background(), NewProtocolRouter(), request)
	eligible, reason := protocolRequestEligibilityReason(ctx, account, "deepseek-v4-flash")
	if eligible || reason != "model_not_supported" {
		t.Fatalf("eligibility = %v/%q, want false/model_not_supported so Plan owns the claude-* namespace filter", eligible, reason)
	}

	claudeReq, err := protocolrouter.NewCanonicalRequest(protocolrouter.CanonicalRequestInput{
		InboundProtocol: protocolrouter.ProtocolMessages,
		RequestedModel:  "claude-sonnet-4-6",
		Profile:         protocolrouter.RequestProfile{ContentKinds: protocolrouter.ContentText},
		Body:            []byte(`{"model":"claude-sonnet-4-6","messages":[{"role":"user","content":"hi"}]}`),
	})
	if err != nil {
		t.Fatalf("NewCanonicalRequest: %v", err)
	}
	ctx = WithProtocolRouting(context.Background(), NewProtocolRouter(), claudeReq)
	eligible, reason = protocolRequestEligibilityReason(ctx, account, "claude-sonnet-4-6")
	if !eligible || reason != "" {
		t.Fatalf("eligibility = %v/%q, want true for official Anthropic claude-*", eligible, reason)
	}
}

func TestCompositePoolPassthroughModelAdmissionViaPlan(t *testing.T) {
	const model = "my-custom-alias"
	request, err := protocolrouter.NewCanonicalRequest(protocolrouter.CanonicalRequestInput{
		InboundProtocol: protocolrouter.ProtocolResponses,
		RequestedModel:  model,
		ResponsesPath:   protocolrouter.ResponsesPathRoot,
		Profile:         protocolrouter.RequestProfile{ContentKinds: protocolrouter.ContentText},
		Body:            []byte(`{"model":"my-custom-alias","input":"hello"}`),
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name                           string
		pool, attempt, filter, allowed bool
	}{
		{"pool selection", true, false, false, true},
		{"selected account execution", true, true, false, true},
		{"model filtering enabled", true, true, true, false},
		{"single platform", false, false, false, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			account := protocolRoutingOpenAIAccount(73, "responses")
			account.Extra["openai_passthrough"] = true
			account.Extra["openai_passthrough_model_filter"] = tc.filter
			account.Credentials["model_mapping"] = map[string]any{"old-model": "old-target"}
			ctx := WithProtocolRouting(context.Background(), NewProtocolRouter(), request)
			if tc.pool {
				ctx = WithCompositeCandidatePlatforms(ctx, []string{PlatformOpenAI})
			}
			if tc.attempt {
				ctx = WithCompositePoolAttemptPlatform(ctx, PlatformOpenAI)
			}
			eligible, reason := protocolRequestEligibilityReason(ctx, account, model)
			if eligible != tc.allowed {
				t.Fatalf("eligible = %v (%s), want %v", eligible, reason, tc.allowed)
			}
		})
	}
}

func TestOfficialOpenAIPassthroughLeftoverMappingGatesViaPlan(t *testing.T) {
	request, err := protocolrouter.NewCanonicalRequest(protocolrouter.CanonicalRequestInput{
		InboundProtocol: protocolrouter.ProtocolResponses,
		RequestedModel:  "gpt-5.6-sol",
		ResponsesPath:   protocolrouter.ResponsesPathCompact,
		Profile:         protocolrouter.RequestProfile{ContentKinds: protocolrouter.ContentText},
		Body:            []byte(`{"model":"gpt-5.6-sol","input":"hello"}`),
	})
	if err != nil {
		t.Fatalf("NewCanonicalRequest: %v", err)
	}

	account := officialOpenAIOAuthAccount(73)
	account.Extra["openai_passthrough"] = true
	account.Credentials["model_mapping"] = map[string]any{"gpt-5.5": "gpt-5.5"}
	if !account.IsModelSupported("gpt-5.6-sol") {
		t.Fatal("test precondition: IsModelSupported passthrough short-circuit must still admit leftover-mapping misses")
	}

	ctx := WithProtocolRouting(context.Background(), NewProtocolRouter(), request)
	eligible, reason := protocolRequestEligibilityReason(ctx, account, "gpt-5.6-sol")
	if eligible || reason != "model_not_supported" {
		t.Fatalf("eligibility = %v/%q, want false/model_not_supported so Plan owns leftover passthrough mapping", eligible, reason)
	}
}

func officialOpenAIOAuthAccount(id int64) *Account {
	account := &Account{
		ID:          id,
		Platform:    PlatformOpenAI,
		Type:        AccountTypeOAuth,
		Status:      StatusActive,
		Schedulable: true,
		Credentials: map[string]any{"access_token": "test-token"},
		Extra:       map[string]any{"openai_compact_mode": OpenAICompactModeForceOn},
	}
	if !SeedOfficialSupportedProtocols(account) {
		panic("official OpenAI OAuth seed must succeed")
	}
	return account
}

func officialAnthropicOAuthAccount(id int64) *Account {
	account := &Account{
		ID:          id,
		Platform:    PlatformAnthropic,
		Type:        AccountTypeOAuth,
		Status:      StatusActive,
		Schedulable: true,
		Credentials: map[string]any{"access_token": "test-token"},
	}
	if !SeedOfficialSupportedProtocols(account) {
		panic("official Anthropic OAuth seed must succeed")
	}
	return account
}

func TestOpenAICompatEligibilityReasonUsesCanonicalModelRejection(t *testing.T) {
	request, err := protocolrouter.NewCanonicalRequest(protocolrouter.CanonicalRequestInput{
		InboundProtocol: protocolrouter.ProtocolResponses,
		RequestedModel:  "client-alias",
		Profile:         protocolrouter.RequestProfile{ContentKinds: protocolrouter.ContentText},
		Body:            []byte(`{"model":"client-alias","input":"hi"}`),
	})
	if err != nil {
		t.Fatalf("NewCanonicalRequest: %v", err)
	}
	ctx := WithProtocolRouting(context.Background(), protocolRoutingTestRouter(), request)
	account := &Account{
		ID:          31,
		Platform:    PlatformOpenAI,
		Type:        AccountTypeOAuth,
		Status:      StatusActive,
		Schedulable: true,
		Credentials: map[string]any{
			"access_token":  "secret",
			"model_mapping": map[string]any{"client-alias": "deepseek-v3"},
		},
		Extra: map[string]any{SupportedProtocolsExtraKey: []any{"responses"}},
	}
	attachTestProtocolCapability(account, protocolrouter.ProtocolResponses)
	if !account.IsModelSupported("client-alias") {
		t.Fatal("test precondition: legacy account check must admit the explicit alias")
	}

	reason := openAICompatEligibilityReason(
		ctx,
		account,
		PlatformOpenAI,
		"client-alias",
		false,
		OpenAIEndpointCapabilityResponses,
	)
	if reason != openAICompatIneligibleModelUnsupported {
		t.Fatalf("eligibility reason = %q, want canonical %q", reason, openAICompatIneligibleModelUnsupported)
	}
}

func TestFailureDiagnosisDoesNotRenameNoRouteAsUnsupportedModel(t *testing.T) {
	ctx := WithProtocolRouting(
		context.Background(),
		protocolRoutingTestRouter(),
		protocolRoutingTestRequest(t, protocolrouter.ProtocolChatCompletions),
	)
	account := protocolRoutingOpenAIAccount(4)
	account.Credentials["model_mapping"] = map[string]any{
		"another-model": "upstream-model",
	}

	if (&OpenAIGatewayService{}).isOpenAICompatModelUnservableForRequest(
		ctx, nil, account, "gpt-5.4", false, false,
	) {
		t.Fatal("protocol no-route was misclassified as model unsupported")
	}
}

func TestProtocolPlanCacheComputesEachAccountOnce(t *testing.T) {
	cache := newProtocolPlanCache()
	key := protocolPlanCacheKey{accountID: 9}
	wantErr := errors.New("no route")
	calls := 0
	compute := func() (protocolrouter.Plan, error) {
		calls++
		return protocolrouter.Plan{}, wantErr
	}

	_, firstErr := cache.getOrPlan(key, compute)
	_, secondErr := cache.getOrPlan(key, compute)

	if !errors.Is(firstErr, wantErr) || !errors.Is(secondErr, wantErr) {
		t.Fatalf("cached errors = %v / %v, want %v", firstErr, secondErr, wantErr)
	}
	if calls != 1 {
		t.Fatalf("planner calls = %d, want 1 for one account", calls)
	}
}

func TestSelectionAttachesPlanForHydratedAccount(t *testing.T) {
	ctx := WithProtocolRouting(
		context.Background(),
		protocolRoutingTestRouter(),
		protocolRoutingTestRequest(t, protocolrouter.ProtocolResponses),
	)
	account := protocolRoutingOpenAIAccount(7, "chat_completions")
	svc := &OpenAIGatewayService{}
	if !ProtocolRouteLegal(ctx, account, "gpt-5.4") {
		t.Fatal("scheduler rejected legal protocol route")
	}

	selection, err := svc.newSelectionResult(ctx, nil, account, false, nil, nil)
	if err != nil {
		t.Fatalf("newSelectionResult: %v", err)
	}
	plan, ok := ProtocolPlanFromSelection(selection)
	if !ok {
		t.Fatal("selection has no protocol plan")
	}
	if plan.AccountID() != 7 || plan.TargetProtocol() != protocolrouter.ProtocolChatCompletions {
		t.Fatalf("selection plan account/target = %d/%q", plan.AccountID(), plan.TargetProtocol())
	}
}

func TestSelectionRejectsGovernedAccountWithoutSchedulerCreatedPlan(t *testing.T) {
	ctx := WithProtocolRouting(
		context.Background(),
		protocolRoutingTestRouter(),
		protocolRoutingTestRequest(t, protocolrouter.ProtocolResponses),
	)
	account := protocolRoutingOpenAIAccount(8, "chat_completions")

	_, err := (&OpenAIGatewayService{}).newSelectionResult(ctx, nil, account, false, nil, nil)
	if !errors.Is(err, ErrProtocolRouteUnavailable) {
		t.Fatalf("newSelectionResult error = %v, want ErrProtocolRouteUnavailable", err)
	}
}

func TestSelectionRejectsAccountChangedAfterSchedulerPlan(t *testing.T) {
	ctx := WithProtocolRouting(
		context.Background(),
		protocolRoutingTestRouter(),
		protocolRoutingTestRequest(t, protocolrouter.ProtocolResponses),
	)
	account := protocolRoutingOpenAIAccount(9, "chat_completions")
	if !ProtocolRouteLegal(ctx, account, "gpt-5.4") {
		t.Fatal("scheduler rejected legal protocol route")
	}
	account.Credentials["base_url"] = "https://other-relay.example.test/v1"

	_, err := (&OpenAIGatewayService{}).newSelectionResult(ctx, nil, account, false, nil, nil)
	if !errors.Is(err, protocolrouter.ErrStalePlan) {
		t.Fatalf("newSelectionResult error = %v, want ErrStalePlan", err)
	}
}

func TestSelectionFailsClosedAndReleasesAcquiredSlotWhenHydratedPlanIsIllegal(t *testing.T) {
	ctx := WithProtocolRouting(
		context.Background(),
		protocolRoutingTestRouter(),
		protocolRoutingTestRequest(t, protocolrouter.ProtocolMessages),
	)
	releaseCalls := 0
	svc := &OpenAIGatewayService{}

	_, err := svc.newAcquiredSelectionResult(ctx, nil, protocolRoutingOpenAIAccount(7), func() { releaseCalls++ })
	if !errors.Is(err, ErrProtocolRouteUnavailable) {
		t.Fatalf("newAcquiredSelectionResult error = %v, want ErrProtocolRouteUnavailable", err)
	}
	if releaseCalls != 1 {
		t.Fatalf("expected acquired account slot release once after protocol re-plan failure, got %d", releaseCalls)
	}
}

func protocolRoutingChatCompletionsToolsRequest(t *testing.T, model string) protocolrouter.CanonicalRequest {
	t.Helper()
	req, err := protocolrouter.NewCanonicalRequest(protocolrouter.CanonicalRequestInput{
		InboundProtocol: protocolrouter.ProtocolChatCompletions,
		RequestedModel:  model,
		Profile: protocolrouter.RequestProfile{
			Tools:        true,
			ToolChoice:   protocolrouter.ToolChoiceAuto,
			ContentKinds: protocolrouter.ContentText,
		},
		Body: []byte(`{"model":"` + model + `","tools":[{"type":"function","function":{"name":"lookup"}}],"messages":[{"role":"user","content":"hi"}]}`),
	})
	if err != nil {
		t.Fatalf("NewCanonicalRequest: %v", err)
	}
	return req
}

func TestOfficialOpenAIOAuthChatWithToolsPlansResponses(t *testing.T) {
	account := officialOpenAIOAuthAccount(81)
	ctx := WithProtocolRouting(
		context.Background(),
		protocolRoutingTestRouter(),
		protocolRoutingChatCompletionsToolsRequest(t, "gpt-5.6-luna"),
	)
	eligible, reason := protocolRequestEligibilityReason(ctx, account, "gpt-5.6-luna")
	if !eligible || reason != "" {
		t.Fatalf("eligibility = %v/%q, want true for official OAuth chat+tools luna", eligible, reason)
	}
	plan, governed, err := protocolPlanForAccount(ctx, account, "gpt-5.6-luna")
	if !governed || err != nil {
		t.Fatalf("protocolPlanForAccount: governed=%v err=%v", governed, err)
	}
	if plan.TargetProtocol() != protocolrouter.ProtocolResponses ||
		plan.AdapterID() != protocolrouter.AdapterChatToResponses {
		t.Fatalf("plan target/adapter = %q/%q, want responses/%s",
			plan.TargetProtocol(), plan.AdapterID(), protocolrouter.AdapterChatToResponses)
	}
}

func TestTokenseaHostDoesNotOverrideLeftoverMapping(t *testing.T) {
	account := protocolRoutingRelinkedOpenAIAccount(92, "https://agent.tokensea.ai/v1", "messages", "chat_completions")
	account.Extra["openai_passthrough"] = true
	account.Credentials["model_mapping"] = map[string]any{"gpt-5.4": "gpt-5.4"}
	ctx := WithProtocolRouting(
		context.Background(),
		protocolRoutingTestRouter(),
		protocolRoutingChatCompletionsToolsRequest(t, "gpt-5.6-luna"),
	)
	eligible, reason := protocolRequestEligibilityReason(ctx, account, "gpt-5.6-luna")
	if eligible || reason != "model_not_supported" {
		t.Fatalf("eligibility = %v/%q, want false/model_not_supported; host must not inject a tokensea floor", eligible, reason)
	}
	mappedCtx := WithProtocolRouting(
		context.Background(),
		protocolRoutingTestRouter(),
		protocolRoutingChatCompletionsToolsRequest(t, "gpt-5.4"),
	)
	eligible, reason = protocolRequestEligibilityReason(mappedCtx, account, "gpt-5.4")
	if !eligible || reason != "" {
		t.Fatalf("eligibility = %v/%q, want true for the account's own mapping", eligible, reason)
	}
}
