package protocolrouter

import (
	"context"
	"errors"
	"fmt"
)

var (
	ErrNoLegalRoute      = errors.New("no legal protocol route")
	ErrModelNotAllowed   = errors.New("model is not allowed by account policy")
	ErrModelPolicyDenied = errors.New("requested model is denied by account mapping policy")
	ErrRouterUnavailable = errors.New("protocol router is unavailable")
	ErrStalePlan         = errors.New("stale protocol route plan")
	ErrMissingCredential = errors.New("missing account credential")
)

type RouteAdapter interface {
	Execute(ctx context.Context, execution Execution) (Result, error)
}

type AdapterCatalog map[RouteAdapterID]RouteAdapter

type Router struct {
	adapters    map[RouteAdapterID]RouteAdapter
	registryErr error
}

func New(catalog AdapterCatalog) *Router {
	adapters := make(map[RouteAdapterID]RouteAdapter, len(catalog))
	for id, adapter := range catalog {
		if id == "" || adapter == nil {
			continue
		}
		adapters[id] = adapter
	}
	return &Router{adapters: adapters, registryErr: validateRouteRegistry(routeRegistry)}
}

type Plan struct {
	temperatureLocked bool
	effectiveRequest  CanonicalRequest
	adjustment        string
	accountID         int64
	capabilityKey     string
	requestDigest     RequestDigest
	resolvedModel     string
	inboundProtocol   Protocol
	targetProtocol    Protocol
	responsesPath     ResponsesPathKind
	endpoint          string
	adapterID         RouteAdapterID
	transport         TransportID
	routeKind         RouteKind
	geminiProfile     GeminiEndpointProfile
	reason            string
}

func (p Plan) AccountID() int64                      { return p.accountID }
func (p Plan) CapabilityKey() string                 { return p.capabilityKey }
func (p Plan) RequestDigest() RequestDigest          { return p.requestDigest }
func (p Plan) ResolvedModel() string                 { return p.resolvedModel }
func (p Plan) InboundProtocol() Protocol             { return p.inboundProtocol }
func (p Plan) TargetProtocol() Protocol              { return p.targetProtocol }
func (p Plan) ResponsesPath() ResponsesPathKind      { return p.responsesPath }
func (p Plan) Endpoint() string                      { return p.endpoint }
func (p Plan) AdapterID() RouteAdapterID             { return p.adapterID }
func (p Plan) Transport() TransportID                { return p.transport }
func (p Plan) RouteKind() RouteKind                  { return p.routeKind }
func (p Plan) Reason() string                        { return p.reason }
func (p Plan) GeminiProfile() GeminiEndpointProfile  { return p.geminiProfile }
func (p Plan) TemperatureLocked() bool               { return p.temperatureLocked }
func (p Plan) Adjustment() string                    { return p.adjustment }
func (p Plan) EffectiveRequestDigest() RequestDigest { return p.effectiveRequest.digest }
func (p Plan) CompatibilityRank() int {
	if p.adjustment != "" {
		return 1
	}
	return 0
}

func (r *Router) Plan(request CanonicalRequest, account AccountSnapshot) (Plan, error) {
	return r.plan(request, account, false)
}

// PlanNative applies endpoint authorization before comparing compatibility.
func (r *Router) PlanNative(request CanonicalRequest, account AccountSnapshot) (Plan, error) {
	return r.plan(request, account, true)
}

func (r *Router) plan(request CanonicalRequest, account AccountSnapshot, nativeOnly bool) (Plan, error) {
	if r == nil {
		return Plan{}, fmt.Errorf("%w: router is nil", ErrRouterUnavailable)
	}
	if r.registryErr != nil {
		return Plan{}, fmt.Errorf("%w: %v", ErrRouterUnavailable, r.registryErr)
	}
	if account.modelPolicyDenied {
		return Plan{}, fmt.Errorf("%w: %w: %w", ErrNoLegalRoute, ErrModelNotAllowed, ErrModelPolicyDenied)
	}
	providerRequest, providerAdjustment, supported := compatibleProviderRequest(request, account)
	if !supported || !account.permitsProviderRequest(providerRequest) {
		return Plan{}, ErrNoLegalRoute
	}
	supportedTargetSeen := false
	modelPermittedSeen := false
	var fallback *Plan
	for _, route := range routeRegistry {
		if route.inbound != request.inboundProtocol {
			continue
		}
		if nativeOnly && route.target != request.inboundProtocol {
			continue
		}
		if !account.supports(route.target) {
			continue
		}
		supportedTargetSeen = true
		if route.model == nil || !route.model(account) {
			continue
		}
		modelPermittedSeen = true
		if !account.hasTransport(route.transport) || r.adapters[route.adapterID] == nil {
			continue
		}
		evaluated := request
		droppedFields := ""
		if route.adapterID == AdapterResponsesToChat {
			next, adjustment, ok := downgradeResponsesToChat(providerRequest)
			if !ok {
				continue
			}
			evaluated = next
			droppedFields = adjustment
		}
		if route.preserves == nil || (!route.preserves(evaluated) && !account.preservesGeminiWebProReference(providerRequest, route.target)) {
			continue
		}
		responsesPath := ResponsesPathNone
		if route.target == ProtocolResponses {
			responsesPath = ResponsesPathRoot
			if request.inboundProtocol == ProtocolResponses {
				responsesPath = request.responsesPath
			}
		}
		if !routePermitsResponsesPath(route, responsesPath) {
			continue
		}
		endpoint, err := route.endpoint(account, route.target, responsesPath)
		if err != nil {
			continue
		}
		effective, adjustment := compatibleRequest(providerRequest, account.requestCapabilities(route.target))
		temperatureLocked := officialTemperatureLocked(effective, route.target, endpoint, account.resolvedModel, account.anthropicVersion)
		if temperatureLocked {
			if next, changed := effective.WithoutUnsupportedTemperature(); changed {
				effective = next
				if adjustment != "" {
					adjustment += ","
				}
				adjustment += ClaudeTemperatureOmitted
			}
		}
		if droppedFields != "" {
			next, _, ok := downgradeResponsesToChat(effective)
			if !ok {
				continue
			}
			effective = next
			if adjustment != "" {
				adjustment = droppedFields + "," + adjustment
			} else {
				adjustment = droppedFields
			}
		}
		if providerAdjustment != "" {
			if adjustment != "" {
				adjustment = providerAdjustment + "," + adjustment
			} else {
				adjustment = providerAdjustment
			}
		}
		plan := Plan{
			temperatureLocked: temperatureLocked,
			effectiveRequest:  effective,
			adjustment:        adjustment,
			accountID:         account.accountID,
			capabilityKey:     account.capabilityKey,
			requestDigest:     request.digest,
			resolvedModel:     account.resolvedModel,
			inboundProtocol:   request.inboundProtocol,
			targetProtocol:    route.target,
			responsesPath:     responsesPath,
			endpoint:          endpoint,
			adapterID:         route.adapterID,
			transport:         route.transport,
			routeKind:         route.kind,
			geminiProfile:     account.geminiProfile,
			reason:            string(route.kind),
		}
		if adjustment == "" {
			return plan, nil
		}
		if fallback == nil {
			fallback = &plan
		}
	}
	if fallback != nil {
		return *fallback, nil
	}
	if supportedTargetSeen && !modelPermittedSeen {
		return Plan{}, fmt.Errorf("%w: %w", ErrNoLegalRoute, ErrModelNotAllowed)
	}
	return Plan{}, ErrNoLegalRoute
}

type ExecutionAccountState struct {
	AccountID         int64
	CapabilityKey     string
	CredentialPresent bool
}

type executionAccountStateKey struct{}

func WithExecutionAccountState(ctx context.Context, state ExecutionAccountState) context.Context {
	return context.WithValue(ctx, executionAccountStateKey{}, state)
}

type Execution struct {
	plan    Plan
	request CanonicalRequest
}

func (e Execution) Plan() Plan                { return e.plan }
func (e Execution) Request() CanonicalRequest { return e.request }

type Result struct {
	Value any
}

func (r *Router) Execute(ctx context.Context, plan Plan, request CanonicalRequest) (Result, error) {
	if r == nil {
		return Result{}, ErrStalePlan
	}
	if plan.requestDigest != request.digest {
		return Result{}, ErrStalePlan
	}
	state, ok := ctx.Value(executionAccountStateKey{}).(ExecutionAccountState)
	if !ok || state.AccountID != plan.accountID || state.CapabilityKey != plan.capabilityKey {
		return Result{}, ErrStalePlan
	}
	if !state.CredentialPresent {
		return Result{}, ErrMissingCredential
	}
	if plan.endpoint == "" || plan.adapterID == "" || plan.transport == "" {
		return Result{}, ErrStalePlan
	}
	adapter := r.adapters[plan.adapterID]
	if adapter == nil {
		return Result{}, ErrStalePlan
	}
	return adapter.Execute(ctx, Execution{plan: plan, request: plan.effectiveRequest})
}
