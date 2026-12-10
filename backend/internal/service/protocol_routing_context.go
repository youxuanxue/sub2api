package service

import (
	"context"
	"errors"
	"fmt"
	"sync"

	"github.com/Wei-Shaw/sub2api/internal/engine/protocolrouter"
)

var ErrProtocolRouteUnavailable = errors.New("protocol route unavailable")

type protocolRoutingContextValue struct {
	router            *protocolrouter.Router
	request           protocolrouter.CanonicalRequest
	plans             *protocolPlanCache
	nativeOnly        bool
	immutableAccounts bool
	// facts memoizes request-only derivations for this canonical request. It
	// survives withProtocolNativeOnly because those facts never read route policy.
	facts *protocolRequestFacts
}

type protocolPlanCacheKey struct {
	accountID int64
}

type protocolPlanCache struct {
	mu       sync.Mutex
	outcomes map[protocolPlanCacheKey]protocolPlanOutcome
}

type protocolPlanOutcome struct {
	plan protocolrouter.Plan
	err  error
}

func newProtocolPlanCache() *protocolPlanCache {
	return &protocolPlanCache{outcomes: make(map[protocolPlanCacheKey]protocolPlanOutcome)}
}

// getOrPlan is the per-request-policy, per-account planning boundary. It caches both
// success and failure so scheduler rechecks cannot call Plan twice for the
// same account in one request. Send-time freshness is route-fact equivalence,
// not a version token.
func (c *protocolPlanCache) getOrPlan(
	key protocolPlanCacheKey,
	compute func() (protocolrouter.Plan, error),
) (protocolrouter.Plan, error) {
	if c == nil {
		return compute()
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if outcome, ok := c.outcomes[key]; ok {
		return outcome.plan, outcome.err
	}
	plan, err := compute()
	c.outcomes[key] = protocolPlanOutcome{plan: plan, err: err}
	return plan, err
}

func (c *protocolPlanCache) get(accountID int64) (protocolrouter.Plan, bool) {
	if c == nil {
		return protocolrouter.Plan{}, false
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	outcome, ok := c.outcomes[protocolPlanCacheKey{accountID: accountID}]
	return outcome.plan, ok && outcome.err == nil
}

type protocolRoutingContextKey struct{}

func WithProtocolRouting(
	ctx context.Context,
	router *protocolrouter.Router,
	request protocolrouter.CanonicalRequest,
) context.Context {
	if routing, ok := ctx.Value(protocolRoutingContextKey{}).(protocolRoutingContextValue); ok &&
		routing.router == router && routing.request.Digest() == request.Digest() {
		return ctx
	}
	return context.WithValue(ctx, protocolRoutingContextKey{}, protocolRoutingContextValue{
		router:  router,
		request: request,
		plans:   newProtocolPlanCache(),
		facts:   newProtocolRequestFacts(),
	})
}

func ProtocolRouteLegal(ctx context.Context, account *Account, requestedModel string) bool {
	_, governed, err := protocolPlanForAccount(ctx, account, requestedModel)
	return !governed || err == nil
}

func withProtocolNativeOnly(ctx context.Context, nativeOnly bool) context.Context {
	routing, ok := ctx.Value(protocolRoutingContextKey{}).(protocolRoutingContextValue)
	if !ok || routing.nativeOnly == nativeOnly {
		return ctx
	}
	routing.nativeOnly = nativeOnly
	routing.plans = newProtocolPlanCache()
	return context.WithValue(ctx, protocolRoutingContextKey{}, routing)
}

func planProtocolRoute(ctx context.Context, router *protocolrouter.Router, request protocolrouter.CanonicalRequest, account protocolrouter.AccountSnapshot) (protocolrouter.Plan, error) {
	if routing, ok := ctx.Value(protocolRoutingContextKey{}).(protocolRoutingContextValue); ok && routing.nativeOnly {
		return router.PlanNative(request, account)
	}
	return router.Plan(request, account)
}

// protocolRequestEligibilityReason is the single scheduler-facing owner for
// model admission plus protocol legality. Governed text requests are decided by
// one protocolrouter.Plan call, which consumes model mapping, platform extras,
// and route policy. Out-of-scope requests keep accountAdmitsRequestedModel.
func protocolRequestEligibilityReason(ctx context.Context, account *Account, requestedModel string) (bool, string) {
	_, governed, err := protocolPlanForAccount(ctx, account, requestedModel)
	if governed {
		if err == nil {
			return true, ""
		}
		if errors.Is(err, protocolrouter.ErrModelNotAllowed) {
			return false, "model_not_supported"
		}
		return false, "protocol_route_unavailable"
	}
	if requestedModel != "" && !accountAdmitsSchedulingModel(ctx, account, requestedModel, thinkingEnabledFromCtx(ctx)) {
		return false, "model_not_supported"
	}
	return true, ""
}

// CanonicalRequestBodyValidated reports that admission already decoded this
// exact body for the inbound protocol. Handlers skip a second validity scan.
func CanonicalRequestBodyValidated(ctx context.Context, inbound protocolrouter.Protocol, body []byte) bool {
	existing, ok := ProtocolRoutingRequest(ctx)
	if !ok || existing.InboundProtocol() != inbound {
		return false
	}
	return existing.BodyEquals(body)
}

// ReuseParsedCanonicalRequest returns the admission decode when the execution
// request is the same document. A reasoning-policy rewrite or a different
// model/stream falls through to a fresh parse.
func ReuseParsedCanonicalRequest(ctx context.Context, inbound protocolrouter.Protocol, responsesPath protocolrouter.ResponsesPathKind, model string, stream bool, body []byte) (protocolrouter.CanonicalRequest, bool) {
	existing, ok := ProtocolRoutingRequest(ctx)
	if !ok || existing.InboundProtocol() != inbound || existing.ResponsesPath() != responsesPath || existing.RequestedModel() != model {
		return protocolrouter.CanonicalRequest{}, false
	}
	if existing.Profile().Stream != stream || !existing.BodyEquals(body) {
		return protocolrouter.CanonicalRequest{}, false
	}
	return existing, true
}

func ProtocolRoutingRequest(ctx context.Context) (protocolrouter.CanonicalRequest, bool) {
	if ctx == nil {
		return protocolrouter.CanonicalRequest{}, false
	}
	routing, ok := ctx.Value(protocolRoutingContextKey{}).(protocolRoutingContextValue)
	if !ok || routing.router == nil {
		return protocolrouter.CanonicalRequest{}, false
	}
	return routing.request, true
}

func protocolRoutingCanonicalRequest(ctx context.Context) (protocolrouter.CanonicalRequest, bool) {
	if ctx == nil {
		return protocolrouter.CanonicalRequest{}, false
	}
	routing, ok := ctx.Value(protocolRoutingContextKey{}).(protocolRoutingContextValue)
	if !ok {
		return protocolrouter.CanonicalRequest{}, false
	}
	return routing.request, true
}

func protocolRoutingOwnsOpenAITextCapability(ctx context.Context, capability OpenAIEndpointCapability) bool {
	if _, routed := ProtocolRoutingRequest(ctx); !routed {
		return false
	}
	switch capability {
	case OpenAIEndpointCapabilityChatCompletions, OpenAIEndpointCapabilityResponses:
		return true
	default:
		return false
	}
}

func protocolPlanForAccount(
	ctx context.Context,
	account *Account,
	requestedModel string,
) (protocolrouter.Plan, bool, error) {
	routing, ok := ctx.Value(protocolRoutingContextKey{}).(protocolRoutingContextValue)
	if !ok || routing.router == nil || !protocolRoutingGovernsAccount(account) {
		return protocolrouter.Plan{}, false, nil
	}
	var snapshot protocolrouter.AccountSnapshot
	var err error
	if !routing.immutableAccounts {
		// Execution keeps this pre-cache validation so every scheduler recheck
		// sees current account facts before it can reuse a plan.
		snapshot, err = protocolAccountSnapshotForRouting(ctx, account, routing.request)
		if err != nil {
			return protocolrouter.Plan{}, true, fmt.Errorf("%w: %w", ErrProtocolRouteUnavailable, err)
		}
	}
	key := protocolPlanCacheKey{accountID: account.ID}
	plan, err := routing.plans.getOrPlan(key, func() (protocolrouter.Plan, error) {
		// Discovery owns a fixed account slice. Defer snapshot construction until
		// the first Plan call so repeated scheduler checks do not rebuild the
		// endpoint and request-parameter projection.
		if routing.immutableAccounts {
			snapshot, err = protocolAccountSnapshotForRouting(ctx, account, routing.request)
			if err != nil {
				return protocolrouter.Plan{}, err
			}
		}
		return planProtocolRoute(ctx, routing.router, routing.request, snapshot)
	})
	if err != nil {
		return protocolrouter.Plan{}, true, fmt.Errorf("%w: %w", ErrProtocolRouteUnavailable, err)
	}
	return plan, true, nil
}

func protocolRoutingGovernsAccount(account *Account) bool {
	if account == nil || account.IsBedrock() {
		return false
	}
	// Native Gemini also carries image generation; an image-only AG or NewAPI
	// Gemini mapping must retain endpoint capability and immutable Plan validation.
	if (account.Platform == PlatformGemini && account.Type == AccountTypeAPIKey) ||
		account.IsNewAPIGeminiAPIKey() ||
		protocolRoutingSupportsAntigravityAccount(account) {
		return true
	}
	if protocolRoutingAccountHasNoTextModels(account) {
		return false
	}
	if account.IsNewAPIVertexServiceAccount() {
		return true
	}
	if account.Type == AccountTypeServiceAccount {
		return false
	}
	switch account.Platform {
	case PlatformAnthropic,
		PlatformOpenAI,
		PlatformNewAPI,
		PlatformGrok,
		PlatformKimi,
		PlatformZhipu,
		PlatformDeepseek:
		return true
	default:
		return false
	}
}

func protocolRoutingSupportsAntigravityAccount(account *Account) bool {
	if account == nil || account.Platform != PlatformAntigravity {
		return false
	}
	return account.Type == AccountTypeOAuth || isAntigravityAPIKeyAccount(account)
}

func attachProtocolPlan(
	ctx context.Context,
	selection *AccountSelectionResult,
) (*AccountSelectionResult, error) {
	if selection == nil || selection.Account == nil {
		return selection, nil
	}
	routing, routed := ctx.Value(protocolRoutingContextKey{}).(protocolRoutingContextValue)
	if !routed || routing.router == nil {
		return selection, nil
	}
	if !protocolRoutingGovernsAccount(selection.Account) {
		return selection, nil
	}
	if routing.plans == nil {
		return releaseProtocolSelectionOnPlanError(selection, fmt.Errorf("%w: governed account requires scheduler-created plan", ErrProtocolRouteUnavailable))
	}
	snapshot, err := protocolAccountSnapshotForRouting(ctx, selection.Account, routing.request)
	if err != nil {
		if _, planned := routing.plans.get(selection.Account.ID); planned {
			return releaseProtocolSelectionOnPlanError(selection, protocolrouter.ErrStalePlan)
		}
		return releaseProtocolSelectionOnPlanError(selection, fmt.Errorf("%w: %v", ErrProtocolRouteUnavailable, err))
	}
	plan, planned := routing.plans.get(snapshot.AccountID())
	if !planned {
		return releaseProtocolSelectionOnPlanError(selection, fmt.Errorf("%w: selected account has no scheduler-created plan", ErrProtocolRouteUnavailable))
	}
	if plan.RequestDigest() != routing.request.Digest() {
		return releaseProtocolSelectionOnPlanError(selection, protocolrouter.ErrStalePlan)
	}
	selection.ProtocolPlan = &plan
	return selection, nil
}

func releaseProtocolSelectionOnPlanError(selection *AccountSelectionResult, err error) (*AccountSelectionResult, error) {
	if selection != nil {
		if selection.Acquired && selection.ReleaseFunc != nil {
			selection.ReleaseFunc()
			selection.ReleaseFunc = nil
			selection.Acquired = false
		}
	}
	return nil, err
}

func ProtocolPlanFromSelection(selection *AccountSelectionResult) (protocolrouter.Plan, bool) {
	if selection == nil || selection.ProtocolPlan == nil {
		return protocolrouter.Plan{}, false
	}
	return *selection.ProtocolPlan, true
}
