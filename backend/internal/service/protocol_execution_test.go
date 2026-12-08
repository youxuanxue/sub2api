package service

import (
	"context"
	"errors"
	"net/http"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/engine/protocolrouter"
)

func protocolExecutorsForTest(plan protocolrouter.Plan, execute ProtocolExecutionFunc) ProtocolExecutors {
	executors := ProtocolExecutors{NonGoverned: execute}
	switch plan.AdapterID() {
	case protocolrouter.AdapterMessagesIdentity:
		executors.MessagesIdentity = execute
	case protocolrouter.AdapterMessagesToResponses:
		executors.MessagesToResponses = execute
	case protocolrouter.AdapterMessagesToChat:
		executors.MessagesToChat = execute
	case protocolrouter.AdapterChatIdentity:
		executors.ChatIdentity = execute
	case protocolrouter.AdapterChatToResponses:
		executors.ChatToResponses = execute
	case protocolrouter.AdapterChatToMessages:
		executors.ChatToMessages = execute
	case protocolrouter.AdapterResponsesIdentity:
		executors.ResponsesIdentity = execute
	case protocolrouter.AdapterResponsesToChat:
		executors.ResponsesToChat = execute
	case protocolrouter.AdapterResponsesToMessages:
		executors.ResponsesToMessages = execute
	case protocolrouter.AdapterMessagesToGemini:
		executors.MessagesToGemini = execute
	case protocolrouter.AdapterChatToGemini:
		executors.ChatToGemini = execute
	case protocolrouter.AdapterResponsesToGemini:
		executors.ResponsesToGemini = execute
	case protocolrouter.AdapterGeminiToMessages:
		executors.GeminiToMessages = execute
	case protocolrouter.AdapterGeminiToChat:
		executors.GeminiToChat = execute
	case protocolrouter.AdapterGeminiIdentity:
		executors.GeminiIdentity = execute
	}
	return executors
}

func protocolExecutionAccountLoaderForTest(account *Account) ProtocolExecutionAccountLoader {
	return func(context.Context, int64) (*Account, error) {
		if account == nil || account.ProtocolEndpointCapability == nil {
			return nil, ErrProtocolCapabilityNotFound
		}
		clone := *account
		capability := *account.ProtocolEndpointCapability
		clone.ProtocolEndpointCapability = &capability
		return &clone, nil
	}
}

func TestProtocolPlannedAPIKeyUsesProtocolAuthorizationOwner(t *testing.T) {
	account := &Account{
		ID: 62, Name: "antigravity-us4", Platform: PlatformAntigravity, Type: AccountTypeAPIKey,
		Credentials: map[string]any{
			"base_url": "https://upstream.example.test", "api_key": "edge-test-key",
			"model_mapping": map[string]any{"gemini-3.8-flash": "gemini-3.8-flash"},
		},
	}
	attachTestProtocolCapability(account, protocolrouter.ProtocolChatCompletions)
	request, err := protocolrouter.NewCanonicalRequest(protocolrouter.CanonicalRequestInput{
		InboundProtocol: protocolrouter.ProtocolChatCompletions, RequestedModel: "gemini-3.8-flash",
		Body: []byte(`{"model":"gemini-3.8-flash","messages":[{"role":"user","content":"hello"}]}`),
	})
	if err != nil {
		t.Fatal(err)
	}
	snapshot, err := protocolAccountSnapshotForRequest(account, request)
	if err != nil {
		t.Fatal(err)
	}
	plan, err := NewProtocolRouter().Plan(request, snapshot)
	if err != nil {
		t.Fatal(err)
	}
	svc := &OpenAIGatewayService{}
	if _, _, err := svc.GetAccessToken(context.Background(), account); err == nil {
		t.Fatal("unplanned traffic must retain the legacy credential boundary")
	}
	ctx := withProtocolExecutionPlan(context.Background(), plan)
	key, kind, err := svc.GetAccessToken(ctx, account)
	if err != nil || key != "edge-test-key" || kind != "apikey" {
		t.Fatalf("planned credential binding: kind=%q err=%v", kind, err)
	}
	delete(account.Credentials, "api_key")
	if key, _, err := svc.GetAccessToken(ctx, account); err == nil || key != "" {
		t.Fatal("missing planned credential must fail closed")
	}
}

func TestExecuteGeminiProtocolProfileUsesOnlyPlannedProfile(t *testing.T) {
	tests := []struct {
		name            string
		profile         protocolrouter.GeminiEndpointProfile
		wantAntigravity int
		wantVertex      int
		wantValue       string
	}{
		{name: "antigravity", profile: protocolrouter.GeminiEndpointAntigravityCloudCode, wantAntigravity: 1, wantValue: "ag"},
		{name: "vertex", profile: protocolrouter.GeminiEndpointVertexServiceAccount, wantVertex: 1, wantValue: "vertex"},
		{name: "antigravity API-key upstream", profile: protocolrouter.GeminiEndpointAntigravityAPIKey, wantVertex: 1, wantValue: "vertex"},
		{name: "native API key", profile: protocolrouter.GeminiEndpointNativeAPIKey, wantVertex: 1, wantValue: "vertex"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			antigravityCalls := 0
			vertexCalls := 0
			value, err := ExecuteGeminiProtocolProfile(
				tt.profile,
				func() (any, error) {
					antigravityCalls++
					return "ag", nil
				},
				func() (any, error) {
					vertexCalls++
					return "vertex", nil
				},
			)
			if err != nil {
				t.Fatalf("ExecuteGeminiProtocolProfile: %v", err)
			}
			if antigravityCalls != tt.wantAntigravity || vertexCalls != tt.wantVertex || value != tt.wantValue {
				t.Fatalf("calls/value = antigravity:%d vertex:%d value:%v", antigravityCalls, vertexCalls, value)
			}
		})
	}
}

func TestExecuteGeminiProtocolProfileRejectsUnknownBeforeTransport(t *testing.T) {
	calls := 0
	transport := func() (any, error) {
		calls++
		return nil, nil
	}
	_, err := ExecuteGeminiProtocolProfile(protocolrouter.GeminiEndpointNone, transport, transport)
	if !errors.Is(err, ErrProtocolRouteUnavailable) {
		t.Fatalf("error = %v, want ErrProtocolRouteUnavailable", err)
	}
	if calls != 0 {
		t.Fatalf("transport calls = %d, want 0", calls)
	}
}

func TestProtocolExecutionRouterInvokesGeminiIdentityExecutor(t *testing.T) {
	router := NewProtocolRouter()
	request, err := protocolrouter.NewCanonicalRequest(protocolrouter.CanonicalRequestInput{
		InboundProtocol: protocolrouter.ProtocolGeminiGenerateContent,
		RequestedModel:  "client-model",
		Profile:         protocolrouter.RequestProfile{ContentKinds: protocolrouter.ContentText},
		Body:            []byte(`{"contents":[{"role":"user","parts":[{"text":"hello"}]}]}`),
	})
	if err != nil {
		t.Fatalf("NewCanonicalRequest: %v", err)
	}
	account := &Account{
		ID:       501,
		Platform: PlatformAntigravity,
		Type:     AccountTypeOAuth,
		Credentials: map[string]any{
			"access_token":  "secret",
			"project_id":    "project-a",
			"model_mapping": map[string]any{"client-model": "gemini-2.5-pro"},
		},
		Extra: map[string]any{},
	}
	attachTestProtocolCapability(account, protocolrouter.ProtocolGeminiGenerateContent)
	snapshot, err := protocolAccountSnapshotForRequest(account, request)
	if err != nil {
		t.Fatalf("protocolAccountSnapshotForRequest: %v", err)
	}
	plan, err := router.Plan(request, snapshot)
	if err != nil {
		t.Fatalf("Plan: %v", err)
	}
	calls := 0
	ctx := WithProtocolExecutors(context.Background(), ProtocolExecutors{
		GeminiIdentity: func(_ context.Context, _ *Account, gotPlan protocolrouter.Plan, gotRequest protocolrouter.CanonicalRequest) (any, error) {
			calls++
			if gotPlan.GeminiProfile() != protocolrouter.GeminiEndpointAntigravityCloudCode {
				t.Fatalf("profile = %q", gotPlan.GeminiProfile())
			}
			if gotRequest.Digest() != request.Digest() {
				t.Fatal("executor received different request")
			}
			return "sent", nil
		},
	})
	ctx = withProtocolExecutionAccount(ctx, account)
	ctx = protocolrouter.WithExecutionAccountState(ctx, protocolrouter.ExecutionAccountState{
		AccountID: snapshot.AccountID(), CapabilityKey: snapshot.CapabilityKey(), CredentialPresent: true,
	})
	result, err := router.Execute(ctx, plan, request)
	if err != nil {
		t.Fatalf("Execute: %v", err)
	}
	if calls != 1 || result.Value != "sent" {
		t.Fatalf("calls/result = %d/%v", calls, result.Value)
	}
}

func TestProtocolExecutionRouterPlansAntigravityAPIKeyGeminiIdentity(t *testing.T) {
	router := NewProtocolRouter()
	request, err := protocolrouter.NewCanonicalRequest(protocolrouter.CanonicalRequestInput{
		InboundProtocol: protocolrouter.ProtocolGeminiGenerateContent,
		RequestedModel:  "gemini-3.7-flash",
		Profile:         protocolrouter.RequestProfile{ContentKinds: protocolrouter.ContentText},
		Body:            []byte(`{"contents":[{"role":"user","parts":[{"text":"hello"}]}]}`),
	})
	if err != nil {
		t.Fatalf("NewCanonicalRequest: %v", err)
	}
	account := &Account{
		ID:       85,
		Platform: PlatformAntigravity,
		Type:     AccountTypeAPIKey,
		Credentials: map[string]any{
			"api_key":  "secret",
			"base_url": "https://upstream.example.test",
			"model_mapping": map[string]any{
				"gemini-3.7-flash": "gemini-3.7-flash-medium",
			},
		},
		Extra: map[string]any{},
	}
	attachTestProtocolCapability(account, protocolrouter.ProtocolGeminiGenerateContent)
	snapshot, err := protocolAccountSnapshotForRequest(account, request)
	if err != nil {
		t.Fatalf("protocolAccountSnapshotForRequest: %v", err)
	}
	if snapshot.GeminiProfile() != protocolrouter.GeminiEndpointAntigravityAPIKey {
		t.Fatalf("GeminiProfile = %q", snapshot.GeminiProfile())
	}
	plan, err := router.Plan(request, snapshot)
	if err != nil {
		t.Fatalf("Plan: %v", err)
	}
	wantEndpoint := "https://upstream.example.test/v1beta/models/gemini-3.7-flash-medium:generateContent"
	if plan.Endpoint() != wantEndpoint {
		t.Fatalf("Endpoint = %q, want %q", plan.Endpoint(), wantEndpoint)
	}
	calls := 0
	ctx := WithProtocolExecutors(context.Background(), ProtocolExecutors{
		GeminiIdentity: func(_ context.Context, _ *Account, gotPlan protocolrouter.Plan, _ protocolrouter.CanonicalRequest) (any, error) {
			calls++
			value, err := ExecuteGeminiProtocolProfile(
				gotPlan.GeminiProfile(),
				func() (any, error) {
					t.Fatal("cloudcode arm must not run for configured upstream")
					return nil, nil
				},
				func() (any, error) {
					return "native", nil
				},
			)
			if err != nil {
				return nil, err
			}
			return value, nil
		},
	})
	ctx = withProtocolExecutionAccount(ctx, account)
	ctx = protocolrouter.WithExecutionAccountState(ctx, protocolrouter.ExecutionAccountState{
		AccountID: snapshot.AccountID(), CapabilityKey: snapshot.CapabilityKey(), CredentialPresent: true,
	})
	result, err := router.Execute(ctx, plan, request)
	if err != nil {
		t.Fatalf("Execute: %v", err)
	}
	if calls != 1 || result.Value != "native" {
		t.Fatalf("calls/result = %d/%v", calls, result.Value)
	}
}

func TestProtocolExecutionRouterInvokesOnlyPlannedAdapterExecutor(t *testing.T) {
	router := NewProtocolRouter()
	req := protocolRoutingTestRequest(t, protocolrouter.ProtocolMessages)
	sourceAccount := protocolRoutingOpenAIAccount(12, "responses")
	account, err := ProtocolAccountSnapshot(sourceAccount, "gpt-5.4")
	if err != nil {
		t.Fatalf("ProtocolAccountSnapshot: %v", err)
	}
	plan, err := router.Plan(req, account)
	if err != nil {
		t.Fatalf("Plan: %v", err)
	}
	calls := 0
	wrongCalls := 0
	executionCtx := WithProtocolExecutors(context.Background(), ProtocolExecutors{
		MessagesIdentity: func(context.Context, *Account, protocolrouter.Plan, protocolrouter.CanonicalRequest) (any, error) {
			wrongCalls++
			return nil, nil
		},
		MessagesToResponses: func(
			_ context.Context,
			account *Account,
			gotPlan protocolrouter.Plan,
			gotRequest protocolrouter.CanonicalRequest,
		) (any, error) {
			calls++
			if gotPlan.TargetProtocol() != protocolrouter.ProtocolResponses {
				t.Fatalf("target = %q, want responses", gotPlan.TargetProtocol())
			}
			if gotRequest.Digest() != req.Digest() {
				t.Fatal("executor received a different canonical request")
			}
			return "sent", nil
		},
	})
	executionCtx = withProtocolExecutionAccount(executionCtx, sourceAccount)
	executionCtx = protocolrouter.WithExecutionAccountState(executionCtx, protocolrouter.ExecutionAccountState{
		AccountID:         account.AccountID(),
		CapabilityKey:     account.CapabilityKey(),
		CredentialPresent: true,
	})

	result, err := router.Execute(executionCtx, plan, req)
	if err != nil {
		t.Fatalf("Execute: %v", err)
	}
	if result.Value != "sent" || calls != 1 || wrongCalls != 0 {
		t.Fatalf("result/calls/wrong = %#v/%d/%d", result.Value, calls, wrongCalls)
	}
}

func TestProtocolExecutionRouterFailsBeforeNetworkWhenExecutorIsMissing(t *testing.T) {
	router := NewProtocolRouter()
	req := protocolRoutingTestRequest(t, protocolrouter.ProtocolChatCompletions)
	account, err := ProtocolAccountSnapshot(protocolRoutingOpenAIAccount(12, "chat_completions"), "gpt-5.4")
	if err != nil {
		t.Fatalf("ProtocolAccountSnapshot: %v", err)
	}
	plan, err := router.Plan(req, account)
	if err != nil {
		t.Fatalf("Plan: %v", err)
	}
	ctx := protocolrouter.WithExecutionAccountState(context.Background(), protocolrouter.ExecutionAccountState{
		AccountID:         account.AccountID(),
		CapabilityKey:     account.CapabilityKey(),
		CredentialPresent: true,
	})

	_, err = router.Execute(ctx, plan, req)
	if !errors.Is(err, ErrProtocolExecutorMissing) {
		t.Fatalf("Execute error = %v, want ErrProtocolExecutorMissing", err)
	}
}

func TestForwardResultFromOpenAIPreservesRouteBillingFacts(t *testing.T) {
	effort := "high"
	tier := "priority"
	headers := http.Header{}
	headers.Set("x-openai-request-id", "req_bridge_1")
	got := ForwardResultFromOpenAI(&OpenAIForwardResult{
		RequestID:                     "req_1",
		Usage:                         OpenAIUsage{InputTokens: 14, OutputTokens: 3, CacheCreationInputTokens: 2, CacheReadInputTokens: 5, ImageOutputTokens: 11},
		Model:                         "client-model",
		UpstreamModel:                 "wire-model",
		UpstreamResponseModel:         "wire-response-model",
		UpstreamResponseModelConflict: true,
		Stream:                        true,
		FirstTokenMs:                  func() *int { value := 9; return &value }(),
		ReasoningEffort:               &effort,
		ServiceTier:                   &tier,
		ImageCount:                    1,
		SearchCount:                   2,
		UpstreamHeaders:               headers,
	})
	if got == nil || got.RequestID != "req_1" || got.Model != "client-model" || got.UpstreamModel != "wire-model" {
		t.Fatalf("converted result identity = %#v", got)
	}
	if got.Usage.InputTokens != 7 || got.Usage.OutputTokens != 3 || got.Usage.CacheCreationInputTokens != 2 ||
		got.Usage.CacheReadInputTokens != 5 || got.Usage.ImageOutputTokens != 11 {
		t.Fatalf("converted usage = %#v", got.Usage)
	}
	if got.ReasoningEffort != &effort || got.ServiceTier != &tier || got.ImageCount != 1 || got.SearchCount != 2 ||
		!got.UpstreamResponseModelConflict || !got.Stream || got.FirstTokenMs == nil || *got.FirstTokenMs != 9 {
		t.Fatalf("converted route facts = %#v", got)
	}
	if got.UpstreamHeaders.Get("x-openai-request-id") != "req_bridge_1" {
		t.Fatalf("converted UpstreamHeaders = %#v", got.UpstreamHeaders)
	}
}

func TestOpenAIForwardResultFromForwardPreservesRouteBillingFacts(t *testing.T) {
	effort := "high"
	tier := "priority"
	headers := http.Header{}
	headers.Set("x-openai-request-id", "req_bridge_gemini")
	got := OpenAIForwardResultFromForward(&ForwardResult{
		RequestID:                     "req_gemini",
		Usage:                         ClaudeUsage{InputTokens: 13, OutputTokens: 8, CacheCreationInputTokens: 3, CacheReadInputTokens: 5, ImageOutputTokens: 21},
		Model:                         "client-model",
		UpstreamModel:                 "wire-model",
		UpstreamResponseModel:         "wire-response-model",
		UpstreamResponseModelConflict: true,
		Stream:                        true,
		FirstTokenMs:                  func() *int { value := 12; return &value }(),
		ReasoningEffort:               &effort,
		ServiceTier:                   &tier,
		ImageCount:                    2,
		SearchCount:                   4,
		UpstreamHeaders:               headers,
	})
	if got == nil || got.RequestID != "req_gemini" || got.Model != "client-model" || got.UpstreamModel != "wire-model" {
		t.Fatalf("converted result identity = %#v", got)
	}
	if got.Usage.InputTokens != 21 || got.Usage.OutputTokens != 8 || got.Usage.CacheCreationInputTokens != 3 ||
		got.Usage.CacheReadInputTokens != 5 || got.Usage.ImageOutputTokens != 21 {
		t.Fatalf("converted usage = %#v", got.Usage)
	}
	if got.ReasoningEffort != &effort || got.ServiceTier != &tier || got.ImageCount != 2 || got.SearchCount != 4 ||
		!got.UpstreamResponseModelConflict || !got.Stream || got.FirstTokenMs == nil || *got.FirstTokenMs != 12 {
		t.Fatalf("converted route facts = %#v", got)
	}
	if got.UpstreamHeaders.Get("x-openai-request-id") != "req_bridge_gemini" {
		t.Fatalf("converted UpstreamHeaders = %#v", got.UpstreamHeaders)
	}
}

func TestExecuteSelectedProtocolStampsImmutableRouteFactsOnResult(t *testing.T) {
	router := NewProtocolRouter()
	request := protocolRoutingTestRequest(t, protocolrouter.ProtocolMessages)
	ctx := WithProtocolRouting(context.Background(), router, request)
	account := protocolRoutingOpenAIAccount(12, "responses")
	plan, _, err := protocolPlanForAccount(ctx, account, request.RequestedModel())
	if err != nil {
		t.Fatalf("protocolPlanForAccount: %v", err)
	}
	value, err := ExecuteSelectedProtocol(
		ctx,
		router,
		&AccountSelectionResult{Account: account, ProtocolPlan: &plan},
		account,
		func(context.Context, *Account, string) error { return nil },
		protocolExecutionAccountLoaderForTest(account),
		protocolExecutorsForTest(plan, func(context.Context, *Account, protocolrouter.Plan, protocolrouter.CanonicalRequest) (any, error) {
			return &OpenAIForwardResult{}, nil
		}),
	)
	if err != nil {
		t.Fatalf("ExecuteSelectedProtocol: %v", err)
	}
	result, ok := value.(*OpenAIForwardResult)
	if !ok {
		t.Fatalf("result type = %T, want *OpenAIForwardResult", value)
	}
	facts, ok := result.ProtocolRouteFacts()
	if !ok {
		t.Fatal("result is missing route facts")
	}
	if facts.TargetProtocol() != plan.TargetProtocol() || facts.Endpoint() != plan.Endpoint() || facts.ResolvedModel() != plan.ResolvedModel() {
		t.Fatalf("facts = %s/%s/%s, want %s/%s/%s",
			facts.TargetProtocol(), facts.Endpoint(), facts.ResolvedModel(),
			plan.TargetProtocol(), plan.Endpoint(), plan.ResolvedModel())
	}
}

func TestExecuteSelectedProtocolKeepsEquivalentRouteAfterAccountWrite(t *testing.T) {
	router := NewProtocolRouter()
	req := protocolRoutingTestRequest(t, protocolrouter.ProtocolMessages)
	ctx := WithProtocolRouting(context.Background(), router, req)
	account := protocolRoutingOpenAIAccount(12, "responses")
	plan, _, err := protocolPlanForAccount(ctx, account, "gpt-5.4")
	if err != nil {
		t.Fatalf("protocolPlanForAccount: %v", err)
	}
	selection := &AccountSelectionResult{Account: account, ProtocolPlan: &plan}
	authoritative := *account
	authoritative.UpdatedAt = account.UpdatedAt.Add(time.Nanosecond)
	authoritative.Credentials = map[string]any{
		"api_key":  "rotated-secret",
		"base_url": "https://relay.example.test/v1",
	}
	calls := 0

	_, err = ExecuteSelectedProtocol(ctx, router, selection, account, func(context.Context, *Account, string) error { return nil }, func(context.Context, int64) (*Account, error) {
		return &authoritative, nil
	}, protocolExecutorsForTest(plan, func(_ context.Context, executionAccount *Account, _ protocolrouter.Plan, _ protocolrouter.CanonicalRequest) (any, error) {
		calls++
		if executionAccount != &authoritative {
			t.Fatalf("executor account = %p, want authoritative %p", executionAccount, &authoritative)
		}
		if executionAccount.GetCredential("api_key") != "rotated-secret" {
			t.Fatalf("executor credential = %q, want rotated secret", executionAccount.GetCredential("api_key"))
		}
		return "sent", nil
	}))
	if err != nil {
		t.Fatalf("ExecuteSelectedProtocol: %v", err)
	}
	if calls != 1 {
		t.Fatalf("executor calls = %d, want 1 after updated_at/token write", calls)
	}
}

func TestExecuteSelectedProtocolRejectsInequivalentRouteBeforeExecutor(t *testing.T) {
	router := NewProtocolRouter()
	req := protocolRoutingTestRequest(t, protocolrouter.ProtocolMessages)
	ctx := WithProtocolRouting(context.Background(), router, req)
	account := protocolRoutingOpenAIAccount(12, "responses")
	plan, _, err := protocolPlanForAccount(ctx, account, "gpt-5.4")
	if err != nil {
		t.Fatalf("protocolPlanForAccount: %v", err)
	}
	calls := 0
	freshCapability := *account.ProtocolEndpointCapability
	freshCapability.SupportedProtocols = []protocolrouter.Protocol{protocolrouter.ProtocolChatCompletions}

	_, err = ExecuteSelectedProtocol(
		ctx,
		router,
		&AccountSelectionResult{Account: account, ProtocolPlan: &plan},
		account,
		func(context.Context, *Account, string) error { return nil },
		func(context.Context, int64) (*Account, error) {
			fresh := *account
			fresh.UpdatedAt = account.UpdatedAt.Add(time.Nanosecond)
			fresh.ProtocolEndpointCapability = &freshCapability
			return &fresh, nil
		},
		protocolExecutorsForTest(plan, func(context.Context, *Account, protocolrouter.Plan, protocolrouter.CanonicalRequest) (any, error) {
			calls++
			return nil, nil
		}),
	)
	if !errors.Is(err, protocolrouter.ErrStalePlan) {
		t.Fatalf("ExecuteSelectedProtocol error = %v, want ErrStalePlan", err)
	}
	if calls != 0 {
		t.Fatalf("executor calls = %d, want 0", calls)
	}
}

func TestExecuteSelectedProtocolFailsOverMissingAuthorizationBeforeExecutor(t *testing.T) {
	router := NewProtocolRouter()
	request := protocolRoutingTestRequest(t, protocolrouter.ProtocolMessages)
	ctx := WithProtocolRouting(context.Background(), router, request)
	account := protocolRoutingOpenAIAccount(13, "responses")
	delete(account.Credentials, "api_key")
	plan, _, err := protocolPlanForAccount(ctx, account, request.RequestedModel())
	if err != nil {
		t.Fatalf("protocolPlanForAccount: %v", err)
	}
	calls := 0

	_, err = ExecuteSelectedProtocol(
		ctx,
		router,
		&AccountSelectionResult{Account: account, ProtocolPlan: &plan},
		account,
		func(context.Context, *Account, string) error { return nil },
		protocolExecutionAccountLoaderForTest(account),
		protocolExecutorsForTest(plan, func(context.Context, *Account, protocolrouter.Plan, protocolrouter.CanonicalRequest) (any, error) {
			calls++
			return nil, nil
		}),
	)
	var failover *UpstreamFailoverError
	if !errors.As(err, &failover) || !failover.ShouldRetryNextAccount() {
		t.Fatalf("ExecuteSelectedProtocol error = %v, want next-account failover", err)
	}
	if calls != 0 {
		t.Fatalf("executor calls = %d, want 0 before credential/network boundary", calls)
	}
}

func TestExecuteSelectedProtocolPassesAuthoritativeAccountToExecutor(t *testing.T) {
	router := NewProtocolRouter()
	request := protocolRoutingTestRequest(t, protocolrouter.ProtocolMessages)
	ctx := WithProtocolRouting(context.Background(), router, request)
	account := protocolRoutingOpenAIAccount(12, "responses")
	plan, _, err := protocolPlanForAccount(ctx, account, request.RequestedModel())
	if err != nil {
		t.Fatalf("protocolPlanForAccount: %v", err)
	}
	authoritative := *account
	authoritative.Credentials = map[string]any{
		"api_key":  account.GetCredential("api_key"),
		"base_url": account.GetCredential("base_url"),
	}
	calls := 0

	_, err = ExecuteSelectedProtocol(
		ctx,
		router,
		&AccountSelectionResult{Account: account, ProtocolPlan: &plan},
		account,
		func(context.Context, *Account, string) error { return nil },
		func(context.Context, int64) (*Account, error) { return &authoritative, nil },
		protocolExecutorsForTest(plan, func(_ context.Context, executionAccount *Account, _ protocolrouter.Plan, _ protocolrouter.CanonicalRequest) (any, error) {
			calls++
			if executionAccount != &authoritative {
				t.Fatalf("executor account = %p, want authoritative %p", executionAccount, &authoritative)
			}
			return "sent", nil
		}),
	)
	if err != nil {
		t.Fatalf("ExecuteSelectedProtocol: %v", err)
	}
	if calls != 1 {
		t.Fatalf("executor calls = %d, want 1", calls)
	}
}

func TestExecuteSelectedProtocolRetriesNextAccountWhenAuthoritativeAccountWasDeleted(t *testing.T) {
	router := NewProtocolRouter()
	request := protocolRoutingTestRequest(t, protocolrouter.ProtocolMessages)
	ctx := WithProtocolRouting(context.Background(), router, request)
	account := protocolRoutingOpenAIAccount(1201, "responses")
	plan, _, err := protocolPlanForAccount(ctx, account, request.RequestedModel())
	if err != nil {
		t.Fatalf("protocolPlanForAccount: %v", err)
	}

	_, err = ExecuteSelectedProtocol(
		ctx,
		router,
		&AccountSelectionResult{Account: account, ProtocolPlan: &plan},
		account,
		func(context.Context, *Account, string) error { return nil },
		func(context.Context, int64) (*Account, error) { return nil, ErrAccountNotFound },
		protocolExecutorsForTest(plan, func(context.Context, *Account, protocolrouter.Plan, protocolrouter.CanonicalRequest) (any, error) {
			t.Fatal("executor must not run after authoritative account deletion")
			return nil, nil
		}),
	)
	if !errors.Is(err, ErrAccountNotFound) {
		t.Fatalf("ExecuteSelectedProtocol error = %v, want ErrAccountNotFound cause", err)
	}
	var failoverErr *UpstreamFailoverError
	if !errors.As(err, &failoverErr) {
		t.Fatalf("ExecuteSelectedProtocol error = %v, want UpstreamFailoverError", err)
	}
	if failoverErr.Scope != GatewayFailureScopeAccount || !failoverErr.ShouldRetryNextAccount() || failoverErr.Reason != protocolExecutionStaleReason {
		t.Fatalf("failover classification = scope %q retry %t reason %q", failoverErr.Scope, failoverErr.ShouldRetryNextAccount(), failoverErr.Reason)
	}
}

func TestExecuteSelectedProtocolFailsClosedForGovernedAccountWithoutSelectedPlan(t *testing.T) {
	router := NewProtocolRouter()
	req := protocolRoutingTestRequest(t, protocolrouter.ProtocolMessages)
	ctx := WithProtocolRouting(context.Background(), router, req)
	account := protocolRoutingOpenAIAccount(12, "messages")
	calls := 0

	execute := func(context.Context, *Account, protocolrouter.Plan, protocolrouter.CanonicalRequest) (any, error) {
		calls++
		return nil, nil
	}
	_, err := ExecuteSelectedProtocol(ctx, router, &AccountSelectionResult{Account: account}, account, func(context.Context, *Account, string) error { return nil }, nil, ProtocolExecutors{MessagesIdentity: execute})
	if !errors.Is(err, ErrProtocolRouteUnavailable) {
		t.Fatalf("ExecuteSelectedProtocol error = %v, want ErrProtocolRouteUnavailable", err)
	}
	if calls != 0 {
		t.Fatalf("executor calls = %d, want 0", calls)
	}
}

func TestExecuteSelectedProtocolUsesLegacyExecutorWhenCutoverRouterDisabled(t *testing.T) {
	request := protocolRoutingTestRequest(t, protocolrouter.ProtocolChatCompletions)
	ctx := WithProtocolRouting(context.Background(), nil, request)
	account := protocolRoutingOpenAIAccount(60, "chat_completions")
	account.Platform = PlatformNewAPI
	selection := &AccountSelectionResult{Account: account}
	calls := 0

	value, err := ExecuteSelectedProtocol(
		ctx,
		nil,
		selection,
		account,
		nil,
		nil,
		ProtocolExecutors{NonGoverned: func(_ context.Context, _ *Account, _ protocolrouter.Plan, got protocolrouter.CanonicalRequest) (any, error) {
			calls++
			if string(got.Body()) != string(request.Body()) {
				t.Fatalf("legacy request body = %q, want %q", got.Body(), request.Body())
			}
			return "legacy", nil
		}},
	)

	if err != nil {
		t.Fatalf("ExecuteSelectedProtocol: %v", err)
	}
	if value != "legacy" || calls != 1 {
		t.Fatalf("value=%v calls=%d, want legacy/1", value, calls)
	}
}

func TestExecuteSelectedProtocolValidatesExactPlanEndpointBeforeExecutor(t *testing.T) {
	router := NewProtocolRouter()
	req := protocolRoutingClaudeMessagesRequest(t, "claude-sonnet-4-6")
	ctx := WithProtocolRouting(context.Background(), router, req)
	account := protocolRoutingOpenAIAccount(12, "messages")
	plan, _, err := protocolPlanForAccount(ctx, account, req.RequestedModel())
	if err != nil {
		t.Fatalf("protocolPlanForAccount: %v", err)
	}
	calls := 0

	_, err = ExecuteSelectedProtocol(ctx, router, &AccountSelectionResult{Account: account, ProtocolPlan: &plan}, account, func(_ context.Context, _ *Account, endpoint string) error {
		if endpoint != plan.Endpoint() {
			t.Fatalf("validated endpoint = %q, want %q", endpoint, plan.Endpoint())
		}
		return errors.New("blocked by allowlist")
	}, protocolExecutionAccountLoaderForTest(account), protocolExecutorsForTest(plan, func(context.Context, *Account, protocolrouter.Plan, protocolrouter.CanonicalRequest) (any, error) {
		calls++
		return nil, nil
	}))
	if !errors.Is(err, ErrProtocolRouteUnavailable) {
		t.Fatalf("ExecuteSelectedProtocol error = %v, want ErrProtocolRouteUnavailable", err)
	}
	if calls != 0 {
		t.Fatalf("executor calls = %d, want 0 before credential/network boundary", calls)
	}
}

func TestExecuteSelectedProtocolRejectsResolvedModelChangeBeforeExecutor(t *testing.T) {
	router := NewProtocolRouter()
	req := protocolRoutingTestRequest(t, protocolrouter.ProtocolMessages)
	ctx := WithProtocolRouting(context.Background(), router, req)
	account := protocolRoutingOpenAIAccount(12, "responses")
	account.Credentials["model_mapping"] = map[string]any{"gpt-5.4": "upstream-a"}
	plan, _, err := protocolPlanForAccount(ctx, account, "gpt-5.4")
	if err != nil {
		t.Fatalf("protocolPlanForAccount: %v", err)
	}
	calls := 0

	_, err = ExecuteSelectedProtocol(
		ctx,
		router,
		&AccountSelectionResult{Account: account, ProtocolPlan: &plan},
		account,
		func(context.Context, *Account, string) error { return nil },
		func(context.Context, int64) (*Account, error) {
			fresh := *account
			fresh.Credentials = map[string]any{
				"api_key":       "secret",
				"base_url":      "https://relay.example.test/v1",
				"model_mapping": map[string]any{"gpt-5.4": "upstream-b"},
			}
			return &fresh, nil
		},
		protocolExecutorsForTest(plan, func(context.Context, *Account, protocolrouter.Plan, protocolrouter.CanonicalRequest) (any, error) {
			calls++
			return nil, nil
		}),
	)
	if !errors.Is(err, protocolrouter.ErrStalePlan) {
		t.Fatalf("ExecuteSelectedProtocol error = %v, want ErrStalePlan", err)
	}
	if calls != 0 {
		t.Fatalf("executor calls = %d, want 0", calls)
	}
}

func TestExecuteSelectedProtocolKeepsEquivalentRouteAfterCapabilityRevisionBump(t *testing.T) {
	router := NewProtocolRouter()
	request := protocolRoutingTestRequest(t, protocolrouter.ProtocolMessages)
	ctx := WithProtocolRouting(context.Background(), router, request)
	account := protocolRoutingOpenAIAccount(12, "responses")
	plan, _, err := protocolPlanForAccount(ctx, account, request.RequestedModel())
	if err != nil {
		t.Fatalf("protocolPlanForAccount: %v", err)
	}
	calls := 0
	authoritative := *account.ProtocolEndpointCapability
	authoritative.Revision++
	_, err = ExecuteSelectedProtocol(
		ctx,
		router,
		&AccountSelectionResult{Account: account, ProtocolPlan: &plan},
		account,
		func(context.Context, *Account, string) error { return nil },
		func(context.Context, int64) (*Account, error) {
			fresh := *account
			fresh.ProtocolEndpointCapability = &authoritative
			return &fresh, nil
		},
		protocolExecutorsForTest(plan, func(context.Context, *Account, protocolrouter.Plan, protocolrouter.CanonicalRequest) (any, error) {
			calls++
			return "sent", nil
		}),
	)
	if err != nil {
		t.Fatalf("ExecuteSelectedProtocol: %v", err)
	}
	if calls != 1 {
		t.Fatalf("executor calls = %d, want 1 after capability revision-only bump", calls)
	}
}

func TestProtocolCredentialPresentUsesSanitizedSchedulerSnapshot(t *testing.T) {
	account := &Account{
		Platform: PlatformOpenAI,
		Type:     AccountTypeOAuth,
		Credentials: map[string]any{
			"__tk_protocol_authorization_present": true,
		},
	}
	if !ProtocolAuthorizationPresent(account) {
		t.Fatal("sanitized scheduler snapshot lost positive authorization readiness")
	}

	account.Credentials["__tk_protocol_authorization_present"] = false
	if ProtocolAuthorizationPresent(account) {
		t.Fatal("sanitized scheduler snapshot admitted missing authorization")
	}
}
