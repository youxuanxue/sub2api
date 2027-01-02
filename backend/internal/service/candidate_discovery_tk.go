package service

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"

	"github.com/Wei-Shaw/sub2api/internal/pkg/ctxkey"
)

func (s *UniversalCapabilityService) listCandidateCapabilities(ctx context.Context, key *APIKey, protocol UniversalProtocol) ([]UniversalCapability, error) {
	capabilities, _, err := s.DiscoverCandidates(ctx, key, protocol)
	return capabilities, err
}

// DiscoverCandidates returns support and its actual accounts for metadata
// adapters that enrich the response from upstream. It never admits payment,
// acquires capacity or binds the key to a billing origin.
func (s *UniversalCapabilityService) DiscoverCandidates(ctx context.Context, key *APIKey, protocol UniversalProtocol) ([]UniversalCapability, []Account, error) {
	return s.discoverCandidates(ctx, key, protocol, nil)
}

// origins is an optional presentation projection of the same verified paths.
// It records complete origins only after cross-origin billing policy agrees.
func (s *UniversalCapabilityService) discoverCandidates(ctx context.Context, key *APIKey, protocol UniversalProtocol, originsByModel map[string]map[int64]Group) ([]UniversalCapability, []Account, error) {
	if !s.CandidateSchedulingEnabled() || key == nil {
		return nil, nil, ErrUniversalCapabilityUnavailable
	}
	ctx = withModelAvailabilityRequestCache(ctx)
	groups, err := s.groupsForKey(ctx, key)
	if err != nil {
		return nil, nil, err
	}
	if len(groups) == 0 {
		return []UniversalCapability{}, nil, nil
	}
	sort.Slice(groups, func(i, j int) bool { return groups[i].ID < groups[j].ID })
	if key.IsUniversal() {
		ctx = WithUniversalKeyRouting(ctx)
	}
	// Each metadata shape builds its own request. In particular, media shapes
	// must not inherit a text Plan from an earlier ingress context.
	ctx = context.WithValue(ctx, protocolRoutingContextKey{}, false)
	// Metadata projects a representative client request. It does not authenticate
	// an inference request or promise that any current slot or budget is available.
	ctx = SetClaudeCodeClient(ctx, true)
	request := &CandidateRequest{resolver: s.resolver, key: key, groups: groups}
	accounts, err := request.accounts(ctx)
	if err != nil {
		return nil, nil, err
	}
	billingAccounts := &candidateDiscoveryAccountRepository{
		AccountRepository: s.resolver.candidateGateway.accountRepo,
		loaded:            make(map[int64]candidateDiscoveryAccountResult),
	}
	byPlatform := make(map[string]map[string]struct{})
	needsCatalog := make(map[string]bool)
	forcedPlatform, _ := ctx.Value(ctxkey.ForcePlatform).(string)
	for i := range accounts {
		account := &accounts[i]
		// docs/approved/discovery-require-live-account.md: only live accounts
		// (active + Schedulable) contribute menu candidates. Temporary capacity
		// windows stay out of this gate.
		if !account.IsLiveForDiscovery() {
			continue
		}
		if !candidateDiscoveryPlatformMatches(protocol, account.Platform) || (forcedPlatform != "" && forcedPlatform != account.Platform) {
			continue
		}
		if byPlatform[account.Platform] == nil {
			byPlatform[account.Platform] = make(map[string]struct{})
		}
		mapping := account.GetModelMapping()
		if len(mapping) == 0 && account.Platform != PlatformNewAPI {
			needsCatalog[account.Platform] = true
		}
		for model := range mapping {
			if strings.Contains(model, "*") {
				needsCatalog[account.Platform] = true
				continue
			}
			byPlatform[account.Platform][model] = struct{}{}
		}
		mergeGrokNativeCatalogModels(account.Platform, byPlatform[account.Platform])
	}
	modelSet := make(map[string]struct{})
	for platform, ids := range byPlatform {
		models := make([]string, 0, len(ids))
		for id := range ids {
			models = append(models, id)
		}
		if needsCatalog[platform] && s.fallback != nil {
			fallback, err := s.fallback(ctx, platform)
			if err != nil {
				return nil, nil, err
			}
			models = append(models, fallback...)
		}
		if s.modelFilter != nil {
			models, err = s.modelFilter.filterClientFacingStrict(ctx, platform, models, func(model string) bool {
				return s.candidateScopedPricing(ctx, groups, model) != nil
			})
			if err != nil {
				return nil, nil, err
			}
		}
		for _, id := range models {
			if id = strings.TrimSpace(id); id != "" {
				modelSet[id] = struct{}{}
			}
		}
	}
	if !key.IsUniversal() {
		for _, group := range groups {
			for model := range group.MessagesDispatchModelConfig.ExactModelMappings {
				modelSet[model] = struct{}{}
			}
		}
	}
	models := make([]string, 0, len(modelSet))
	for model := range modelSet {
		models = append(models, model)
	}
	sort.Strings(models)
	// A model surviving on one platform must not restore a retired origin on
	// another. Check the full union, including Direct aliases and models learned
	// from peers, against each actual platform's evidence. The request cache
	// reuses the initial membership reads.
	visibleByPlatform := make(map[string]map[string]bool, len(byPlatform))
	for platform := range byPlatform {
		visible, err := s.modelFilter.filterStructurallyGoneStrict(ctx, platform, models)
		if err != nil {
			return nil, nil, err
		}
		visibleByPlatform[platform] = make(map[string]bool, len(visible))
		for _, model := range visible {
			visibleByPlatform[platform][model] = true
		}
	}
	out := make([]UniversalCapability, 0, len(models))
	accountSet := make(map[int64]Account)
	var catalogSupportFailure error
	for _, model := range models {
		capability := UniversalCapability{ID: model}
		var supportFailure error
		seenRoute := make(map[string]bool)
		seenProtocol := make(map[UniversalProtocol]bool)
		seenModality := make(map[UniversalModality]bool)
		for _, spec := range universalCapabilityShapes {
			if protocol != UniversalProtocolAll && protocol != spec.protocol {
				continue
			}
			if forcedPlatform != "" {
				if spec.forcedPlatform != "" && spec.forcedPlatform != forcedPlatform {
					continue
				}
				spec.forcedPlatform = forcedPlatform
			}
			routeKey := string(spec.protocol) + "|" + string(spec.modality)
			if seenRoute[routeKey] {
				continue
			}
			path, body := candidateDiscoveryRequest(model, spec)
			// ShapeGemini embeds model into /v1beta/models/{model}:generateContent.
			// Provider-prefixed catalog IDs (e.g. grok/grok-4.20-…) are not path-safe;
			// evaluating them against live Gemini accounts fail-closed the whole
			// /v1/models menu (ErrProtocolRouteUnavailable from upstream path guard).
			if spec.shape == ShapeGemini && !isSafeUpstreamPathSegment(strings.TrimSpace(model)) {
				continue
			}
			request.shape, request.path, request.model, request.body, request.forcePlatform = spec.shape, path, model, body, spec.forcedPlatform
			requestCtx := s.resolver.WithRequest(ctx, spec.shape, path, model, body)
			preparePath := candidateDiscoveryPathPreparer(request)
			var selected *Group
			var failure error
			for i := range accounts {
				if !accounts[i].IsLiveForDiscovery() {
					continue
				}
				if !visibleByPlatform[accounts[i].Platform][model] {
					continue
				}
				// Gemini upstream URLs embed the model id as a path segment. Prefixed
				// catalog ids (grok/…, x-ai/…) fail the path guard; skip instead of
				// recording ErrProtocolRouteUnavailable that fail-closes /v1/models.
				if accounts[i].Platform == PlatformGemini && !isSafeUpstreamPathSegment(strings.TrimSpace(model)) {
					continue
				}
				var subscriptions, balances []Group
				for j := range groups {
					candidate, err := request.evaluatePathWithPreparation(requestCtx, &accounts[i], &groups[j], preparePath)
					if err != nil {
						if !candidateIgnorableSupportError(err) {
							failure = preferCandidateDiscoveryFailure(failure, fmt.Errorf("account %d group %d: %w", accounts[i].ID, groups[j].ID, err))
						}
						continue
					}
					if candidate == nil {
						continue
					}
					if !s.candidateModelPriced(requestCtx, candidate.group, accounts[i].Platform, model) &&
						!s.candidateModelPriced(requestCtx, candidate.group, accounts[i].Platform, candidate.model) {
						continue
					}
					if candidate.group.IsSubscriptionType() {
						subscriptions = append(subscriptions, *candidate.group)
					} else {
						balances = append(balances, *candidate.group)
					}
				}
				for _, origins := range [][]Group{subscriptions, balances} {
					if len(origins) == 0 {
						continue
					}
					gateway := s.resolver.candidateGateway
					origin, err := selectCandidateBillingOrigin(requestCtx, key.UserID, &accounts[i], origins, model, spec.shape, gateway.channelService, gateway.userGroupRateResolver, billingAccounts)
					if err != nil {
						failure = preferCandidateDiscoveryFailure(failure, err)
						continue
					}
					accountSet[accounts[i].ID] = accounts[i]
					capability.ImageGeneration = appendImageProfile(capability.ImageGeneration, s.candidateImageProfile(ctx, request, &accounts[i], origin))
					if originsByModel != nil {
						if originsByModel[model] == nil {
							originsByModel[model] = make(map[int64]Group)
						}
						for _, group := range origins {
							originsByModel[model][group.ID] = group
						}
					}
					if selected == nil || origin.ID < selected.ID {
						selected = origin
					}
				}
			}
			if selected == nil {
				if failure != nil {
					switch discoveryFailureSeverity(failure) {
					case 3:
						return nil, nil, fmt.Errorf("discover %s: %w", model, failure)
					case 2:
						// Preserve metadata-unknown and billing/policy conflicts in case no
						// verified route succeeds anywhere in the catalog. Bare
						// ErrProtocolRouteUnavailable (e.g. an OpenAI-only key listing
						// /v1beta/models) intentionally serves 0 models rather than 500.
						supportFailure = preferCandidateDiscoveryFailure(supportFailure, failure)
					}
				}
				continue
			}
			// Keep the existing response schema: this is an authorization example,
			// never an execution binding or a quote for a future request.
			capability.Routes = append(capability.Routes, UniversalCapabilityRoute{Protocol: spec.protocol, Modality: spec.modality,
				Group: UniversalSelectedGroup{ID: selected.ID, Name: selected.Name, Platform: selected.Platform}})
			seenRoute[routeKey] = true
			if !seenProtocol[spec.protocol] {
				capability.Protocols = append(capability.Protocols, spec.protocol)
				seenProtocol[spec.protocol] = true
			}
			if !seenModality[spec.modality] {
				capability.Modalities = append(capability.Modalities, spec.modality)
				seenModality[spec.modality] = true
			}
		}
		if len(capability.Routes) > 0 {
			if len(capability.ImageGeneration) > 0 && !seenModality[UniversalModalityImage] {
				capability.Modalities = append(capability.Modalities, UniversalModalityImage)
			}
			capability.SelectedGroup = capability.Routes[0].Group
			out = append(out, capability)
		} else if supportFailure != nil && catalogSupportFailure == nil {
			// One unverified model must not hide other verified models. Retain
			// the error when no model has a legal route in this catalog.
			catalogSupportFailure = fmt.Errorf("discover %s: %w", model, supportFailure)
		}
	}
	if len(out) == 0 && catalogSupportFailure != nil {
		return nil, nil, catalogSupportFailure
	}
	supportedAccounts := make([]Account, 0, len(accountSet))
	for _, account := range accountSet {
		supportedAccounts = append(supportedAccounts, account)
	}
	sort.Slice(supportedAccounts, func(i, j int) bool {
		if supportedAccounts[i].Priority != supportedAccounts[j].Priority {
			return supportedAccounts[i].Priority < supportedAccounts[j].Priority
		}
		return supportedAccounts[i].ID < supportedAccounts[j].ID
	})
	return out, supportedAccounts, nil
}

func (s *UniversalCapabilityService) candidateModelPriced(ctx context.Context, group *Group, platform, model string) bool {
	return s.modelFilter == nil || s.modelFilter.pricing == nil || s.modelFilter.pricing.IsModelPriced(model, platform) ||
		s.candidateScopedPricing(ctx, []Group{*group}, model) != nil
}

func (s *UniversalCapabilityService) candidateScopedPricing(ctx context.Context, groups []Group, model string) *ResolvedPricing {
	gateway := s.resolver.candidateGateway
	if gateway == nil || gateway.billingService == nil {
		return nil
	}
	resolver := NewModelPricingResolver(gateway.channelService, gateway.billingService)
	for i := range groups {
		group := &groups[i]
		resolved := resolver.Resolve(ctx, PricingInput{Model: model, GroupID: &group.ID, Group: group})
		if resolved != nil && (resolved.Source == PricingSourceGroup || resolved.Source == PricingSourceChannel) && tkResolvedPricingChargeable(resolved) {
			return resolved
		}
	}
	return nil
}

func candidateDiscoveryPlatformMatches(protocol UniversalProtocol, platform string) bool {
	switch protocol {
	case UniversalProtocolCodex:
		return platform == PlatformOpenAI
	case UniversalProtocolAntigravity:
		return platform == PlatformAntigravity
	default:
		return true
	}
}

func candidateDiscoveryRequest(model string, spec universalCapabilityShape) (string, []byte) {
	path := "/v1/chat/completions"
	document := map[string]any{"model": model, "messages": []any{map[string]any{"role": "user", "content": "Hello"}}}
	switch spec.shape {
	case ShapeOpenAIAudioSpeech:
		path = "/v1/audio/speech"
		document = map[string]any{"model": model, "input": "Hello"}
	case ShapeOpenAIAudioTranscription:
		path = "/v1/audio/transcriptions"
		document = map[string]any{"model": model}
	case ShapeAnthropicMessages:
		path = "/v1/messages"
		document["max_tokens"] = 1
	case ShapeGemini:
		path = "/v1beta/models/" + model + ":generateContent"
		document = map[string]any{"contents": []any{map[string]any{"role": "user", "parts": []any{map[string]any{"text": "Hello"}}}}}
	case ShapeOpenAIImages, ShapeOpenAIImagesEdit:
		path = "/v1/images/generations"
		document = map[string]any{"model": model, "prompt": "A landscape"}
	case ShapeOpenAIEmbeddings:
		path = "/v1/embeddings"
		document = map[string]any{"model": model, "input": "Hello"}
	case ShapeOpenAIVideo:
		path = "/v1/videos"
		document = map[string]any{"model": model, "prompt": "A landscape"}
	}
	if spec.protocol == UniversalProtocolCodex {
		path = "/v1/responses"
		document = map[string]any{"model": model, "input": "Hello"}
	}
	body, _ := json.Marshal(document)
	return path, body
}

// discoveryFailureSeverity ranks candidate discovery failures so hard errors
// and metadata/policy errors cannot be overwritten by softer protocol mismatches.
func discoveryFailureSeverity(err error) int {
	if err == nil {
		return 0
	}
	if !errors.Is(err, ErrCandidatePolicyConflict) &&
		!errors.Is(err, ErrProtocolCapabilityUnknown) &&
		!errors.Is(err, ErrProtocolRouteUnavailable) {
		return 3
	}
	if errors.Is(err, ErrCandidatePolicyConflict) || errors.Is(err, ErrProtocolCapabilityUnknown) {
		return 2
	}
	return 1
}

// preferCandidateDiscoveryFailure keeps the higher-severity error across
// account/group evaluations for one model × shape probe.
func preferCandidateDiscoveryFailure(current, next error) error {
	if discoveryFailureSeverity(next) > discoveryFailureSeverity(current) {
		return next
	}
	return current
}
