package service

import (
	"context"

	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/Wei-Shaw/sub2api/internal/engine/protocolrouter"
	kiroproto "github.com/Wei-Shaw/sub2api/internal/integration/kiro"
	"github.com/Wei-Shaw/sub2api/internal/pkg/claude"
	"github.com/Wei-Shaw/sub2api/internal/pkg/logger"

	"github.com/google/wire"
)

// TKProviderSet is the Wire provider set for TokenKey-only service DI.
// Composed into ProviderSet so upstream-shaped wire.go stays free of TK
// provider listings (CLAUDE.md §5 companion pattern).
var TKProviderSet = wire.NewSet(
	NewMePricingCatalogService,
	ProvideSchedulerRateLimitReaper,
	ProvideAnthropicConfigReconciler,
	NewTierService,
	wire.Bind(new(TierExtraResolver), new(*TierService)),
	NewAccountTierService,
	ProvideHoldReconcilerService,
	ProvideTKAuthServiceColdStart,
	ProvidePricingAvailabilityService,
	ProvideTKGatewayPricingAvailability,
	ProvideTKUniversalModelsProvider,
	ProvideTKGroupUnsupportedModelCache,
	ProvideTKPricingOverlayRuntime,
	ProvideTKAccountModelMappingRuntimeServing,
	NewModelListFilter,
	NewUniversalCapabilityService,
	ProvideTKGatewayAnthropicSigPreempt,
	ProvideTKAnthropicSaturation,
	ProvideTKOpenAISaturation,
	ProvideTKAccountIncidentNotifier,
	ProvideUpstream400StreakSentinel,
	ProvideTKPricingMissingNotifier,
	ProvideTKKiroCacheBilling,
	ProvideTKTrafficProfileRouting,
	ProvideTKAutoRouting,
	ProvideTKAutoRoutingSettlement,
	ProvideTKAPIKeyQuotaNotify,
	NewSubAccountService,
)

// tkWireSettingServiceExtras applies TokenKey-only SettingService post-construction
// wiring that must run immediately after LoadForwardedClientIPSettings and before
// migrations (cross-replica settings pub/sub), matching pre-companion order.
func tkWireSettingServiceExtras(svc *SettingService, pubsub SettingPubSub) {
	// Fan out SystemSettings writes (e.g. HTTP UA version) across replicas via
	// Redis pub/sub so a change is reflected within seconds, not the 60s cache TTL.
	svc.EnableSettingsPubSub(context.Background(), pubsub)
}

// tkWireClaudeCodeResolvers installs Claude Code fingerprint resolvers after
// shared antigravity resolver wiring (same relative order as pre-companion).
func tkWireClaudeCodeResolvers(svc *SettingService) {
	SetClaudeCodeUserAgentResolver(svc.GetClaudeCodeUserAgentVersion)
	claude.SetClaudeCodeMimicryBetasResolver(svc.GetClaudeCodeMimicryBetas)
}

// TKAuthServiceColdStartReady is a wire sentinel: holding it proves that
// AuthService has had its trial-key issuer wired. provideCleanup takes this
// type as a parameter purely to force wire to evaluate the side-effect; the
// value itself carries no runtime data.
type TKAuthServiceColdStartReady struct{}

// ProvideTKAuthServiceColdStart wires the trial-key issuer onto AuthService
// after both services are constructed, then returns the sentinel.
//
// This wrapper-style provider mirrors the pattern used by
// ProvideTokenRefreshService / ProvideClaudeTokenProvider in wire.go —
// build the underlying service, attach setter-injected deps, return.
func ProvideTKAuthServiceColdStart(
	auth *AuthService,
	adminSvc AdminService,
	api *APIKeyService,
	emailSvc *EmailService,
	settings *SettingService,
	signupBonusIPCounter SignupBonusIPCounter,
) TKAuthServiceColdStartReady {
	if auth != nil {
		auth.SetTrialKeyIssuer(NewTrialKeyIssuer(api, settings))
		auth.SetSignupBonusIPCounter(signupBonusIPCounter)
		auth.SetAuthCacheInvalidator(api)
	}
	if setter, ok := adminSvc.(interface{ SetEmailService(*EmailService) }); ok {
		setter.SetEmailService(emailSvc)
	}
	return TKAuthServiceColdStartReady{}
}

// TKGatewayPricingAvailabilityReady is a wire sentinel: holding it proves
// GatewayService.SetPricingAvailabilityService has been called with the
// production availability service. provideCleanup (cmd/server/wire.go) takes
// this type as an unused parameter to force wire to evaluate the side-effect.
type TKGatewayPricingAvailabilityReady struct{}

// ProvideTKGatewayPricingAvailability wires the availability service onto
// GatewayService post-construction. Mirrors ProvideTKAuthServiceColdStart in
// shape — keep upstream NewGatewayService signature stable, attach setter-only
// dependencies in TK companion glue.
//
// Setter is nil-safe; if avail is nil (e.g. degraded test wiring) the service
// remains in feature-flag-off state.
func ProvideTKGatewayPricingAvailability(
	gw *GatewayService,
	avail *PricingAvailabilityService,
) TKGatewayPricingAvailabilityReady {
	if gw != nil {
		gw.SetPricingAvailabilityService(avail)
	}
	return TKGatewayPricingAvailabilityReady{}
}

// TKUniversalModelsProviderReady is a wire sentinel: holding it proves
// APIKeyService's universal-key resolver has been wired to GatewayService's
// direct-scheduler model+protocol support predicate, with GetAvailableModels
// retained as a degraded fallback. provideCleanup (cmd/server/wire.go) consumes
// this type as an unused parameter to force wire to evaluate the side-effect.
type TKUniversalModelsProviderReady struct{}

// ProvideTKUniversalModelsProvider wires the universal-key resolver's model
// support truth source and subscription-usability gate post-construction.
// APIKeyService constructs the resolver before GatewayService exists, so this
// late binding avoids the construction cycle. Mirrors
// ProvideTKGatewayPricingAvailability in shape.
//
// Setter is nil-safe; if gw is nil the resolver keeps its safe platform-level
// fallback; if subs is nil, unusable subscriptions are not filtered.
// See docs/approved/universal-key-routing.md.
func ProvideTKUniversalModelsProvider(
	api *APIKeyService,
	gw *GatewayService,
	subs *SubscriptionService,
	openai *OpenAIGatewayService,
	router *protocolrouter.Router,
) TKUniversalModelsProviderReady {
	if api != nil && gw != nil {
		api.SetUniversalModelSupportProvider(gw.UniversalGroupSupportsRequest)
		api.SetUniversalAvailableModelsProvider(gw.GetAvailableModels)
		resolver := api.UniversalResolver()
		resolver.candidateGateway, resolver.candidateOpenAI, resolver.candidateSubscriptions = gw, openai, subs
		resolver.SetCandidateEvaluator(router, func(ctx context.Context, group Group, model string, shape UniversalShape) (GroupCandidateEligibility, error) {
			return gw.evaluateGroupCandidates(ctx, openai, group, model, shape)
		})
	}
	if api != nil && subs != nil {
		api.SetUniversalSubscriptionUsability(subs)
	}
	return TKUniversalModelsProviderReady{}
}

// TKPricingOverlayRuntimeReady is a wire sentinel: holding it proves the runtime
// hot-pushable complete pricing registry has been wired onto PricingService
// (SetOverlayRuntimeDeps + initial reload + pub/sub subscribe). provideCleanup
// (cmd/server/wire.go) consumes this type as an unused parameter to force wire to
// evaluate the side-effect.
type TKPricingOverlayRuntimeReady struct{}

// ProvideTKPricingOverlayRuntime wires the runtime registry (settings-envelope getter
// + public-catalog cache invalidator) onto PricingService post-construction, does
// the initial load so an already-present runtime blob is honored at boot, and
// subscribes to the settings pub/sub so a hot-push reloads immediately across
// replicas. Mirrors ProvideTKGatewayPricingAvailability in shape — keep upstream
// NewPricingService signature stable, attach setter-only deps in TK companion glue.
//
// All setters are nil-safe: with a nil settingService/catalog/pubsub the service
// serves the complete embedded registry fallback.
func ProvideTKPricingOverlayRuntime(
	ps *PricingService,
	settingService *SettingService,
	catalog *PricingCatalogService,
	pubsub SettingPubSub,
) TKPricingOverlayRuntimeReady {
	if ps != nil {
		var invalidator func()
		if catalog != nil {
			invalidator = catalog.InvalidateCache
		}
		var getter func(ctx context.Context) (string, bool)
		if settingService != nil {
			getter = func(ctx context.Context) (string, bool) {
				return settingService.GetRawSettingValue(ctx, SettingKeyTKPricingOverlayRuntime)
			}
		}
		ps.SetOverlayRuntimeDeps(getter, invalidator)
		if _, err := ps.reloadTKOverlayRuntime(context.Background()); err != nil {
			logger.LegacyPrintf("service.pricing", "[Pricing] runtime overlay initial load failed: %v", err)
		}
		ps.SubscribeOverlayRuntime(context.Background(), pubsub)
	}
	return TKPricingOverlayRuntimeReady{}
}

// TKAccountModelMappingRuntimeServingReady is a wire sentinel: holding it proves
// the runtime mapping overlay (settings-blob getter + initial reload + pub/sub
// subscribe) is wired at startup. provideCleanup consumes this type so wire
// cannot dead-code the side-effect.
type TKAccountModelMappingRuntimeServingReady struct{}

// ProvideTKAccountModelMappingRuntimeServing loads tk_account_model_mapping_runtime
// into the process-wide Antigravity empty-mapping overlay and reloads on
// settings_updated. Nil-safe: missing settings/pubsub leaves compiled defaults.
func ProvideTKAccountModelMappingRuntimeServing(
	settingService *SettingService,
	pubsub SettingPubSub,
) TKAccountModelMappingRuntimeServingReady {
	var getter func(ctx context.Context) (string, bool)
	if settingService != nil {
		getter = func(ctx context.Context) (string, bool) {
			return settingService.GetRawSettingValue(ctx, SettingKeyTKAccountModelMappingRuntime)
		}
	}
	if err := reloadAccountModelMappingRuntimeServing(context.Background(), getter); err != nil {
		logger.LegacyPrintf("service.account_model_mapping", "[AccountModelMapping] runtime serving initial load failed: %v", err)
	}
	subscribeAccountModelMappingRuntimeServing(context.Background(), pubsub, getter)
	return TKAccountModelMappingRuntimeServingReady{}
}

// TKGatewayAnthropicSigPreemptReady is a wire sentinel: holding it proves that
// GatewayService.SetAnthropicSigPreemptCache has been called. provideCleanup
// (cmd/server/wire.go) consumes this type as an unused parameter so wire forces
// evaluation of the side-effect.
type TKGatewayAnthropicSigPreemptReady struct{}

// ProvideTKGatewayAnthropicSigPreempt wires the Anthropic signature_error
// preempt cache onto GatewayService post-construction. Mirrors
// ProvideTKGatewayPricingAvailability in shape — keep upstream
// NewGatewayService signature stable, attach setter-only dependencies in TK
// companion glue.
//
// Setter is nil-safe; if cache is nil (e.g. degraded test wiring) the gateway
// remains in feature-disabled state and applySigPreemptIfArmed / armSigPreemptOnError
// become no-ops.
func ProvideTKGatewayAnthropicSigPreempt(
	gw *GatewayService,
	cache AnthropicSignaturePreemptCache,
) TKGatewayAnthropicSigPreemptReady {
	if gw != nil {
		gw.SetAnthropicSigPreemptCache(cache)
	}
	return TKGatewayAnthropicSigPreemptReady{}
}

// TKAnthropicSaturationReady is a wire sentinel proving that the anthropic
// saturation counter has been wired onto BOTH GatewayService (read side, the
// scheduler penalty) and RateLimitService (write side, the skip-penalty
// increments). provideCleanup (cmd/server/wire.go) consumes it as an unused
// parameter so wire forces evaluation of the side-effect.
type TKAnthropicSaturationReady struct{}

// ProvideTKAnthropicSaturation wires the Redis-backed anthropic saturation
// counter into the gateway scheduler (read) and the rate-limit skip-penalty
// path (write). One provider, two setters — both nil-safe; if cache is nil the
// feature is inert (no penalty, no increments). See
// gateway_service_tk_saturation_penalty.go / ratelimit_service_tk_saturation.go.
func ProvideTKAnthropicSaturation(
	gw *GatewayService,
	rl *RateLimitService,
	cache AnthropicSaturationCounterCache,
) TKAnthropicSaturationReady {
	if gw != nil {
		gw.SetAnthropicSaturationCounter(cache)
	}
	if rl != nil {
		rl.SetAnthropicSaturationCounter(cache)
	}
	return TKAnthropicSaturationReady{}
}

// TKOpenAISaturationReady is a wire sentinel consumed by provideCleanup so wire
// forces SetOpenAISaturationCounter on OpenAIGatewayService + RateLimitService.
type TKOpenAISaturationReady struct{}

func ProvideTKOpenAISaturation(
	openai *OpenAIGatewayService,
	rl *RateLimitService,
	cache OpenAISaturationCounterCache,
) TKOpenAISaturationReady {
	if openai != nil {
		openai.SetOpenAISaturationCounter(cache)
	}
	if rl != nil {
		rl.SetOpenAISaturationCounter(cache)
	}
	return TKOpenAISaturationReady{}
}

func ProvideTKAccountIncidentNotifier(
	rl *RateLimitService,
	ops *OpsService,
	cfg *config.Config,
) *TKAccountIncidentNotifier {
	site := "unknown"
	if cfg != nil {
		site = siteFromFrontendURL(cfg.Server.FrontendURL)
	}
	// Pass a nil interface (not a typed-nil *OpsService) when ops is absent so the
	// notifier's `cfgProvider != nil` guards short-circuit cleanly.
	var provider opsFeishuConfigProvider
	if ops != nil {
		provider = ops
	}
	n := newTKAccountIncidentNotifier(provider, site)
	// 注入可调度账号计数,让 notifier 的池恢复轮询能把空池火警闭环成「池已恢复」绿卡。
	// 必须在 Start() 前设好(虽然轮询每拍重读,设早一拍更稳)。rl 为 nil 时轮询自动 no-op。
	if rl != nil {
		n.SetPoolSchedulableCounter(rl.countSchedulableByPlatform)
	}
	n.Start()
	if rl != nil {
		rl.SetAccountIncidentNotifier(n)
	}

	{
		SetClaudeAPIStatusNotifier(n)
	}
	return n
}

// ProvideTKPricingMissingNotifier builds the pricing-missing Feishu notifier,
// starts its background digest ticker, and wires it onto both billing funnels
// (GatewayService + OpenAIGatewayService) post-construction. Same lifecycle
// shape as ProvideTKAccountIncidentNotifier: returns the concrete instance so
// provideCleanup can Stop() the ticker at shutdown. Setters are nil-safe.
//
// It ALSO wires the runtime priced-serving gate deps
// (docs/approved/priced-or-it-doesnt-ship.md) in the same pass, since the gate
// reuses this same notifier as its reject-time alert channel and the catalog
// predicate must reach the same five forwarders:
//   - GatewayService / OpenAIGatewayService already hold settingService +
//     notifier + billingService; we add the catalog via SetPricingCatalogService.
//   - GeminiMessagesCompatService / AntigravityGatewayService /
//     KiroGatewayService hold none (or only setting); SetPricedServingGateDeps
//     injects catalog + billing + setting + notifier at once.
//
// The gate's pass/reject judgment goes through BillingService.GetModelPricing
// (the same oracle billing uses to decide $0), so the billing service must reach
// the gemini compat forwarder too (it holds none of the deps natively).
//
// Piggybacking on this already-evaluated provider (consumed by provideCleanup
// via the *TKPricingMissingNotifier edge) avoids a fresh wire sentinel for the
// gate. All setters are nil-safe; an absent dep simply leaves the gate off.
func ProvideTKPricingMissingNotifier(
	gw *GatewayService,
	openaiGw *OpenAIGatewayService,
	geminiCompat *GeminiMessagesCompatService,
	antigravityGw *AntigravityGatewayService,
	kiroGw *KiroGatewayService,
	catalog *PricingCatalogService,
	billing *BillingService,
	setting *SettingService,
	ops *OpsService,
	cfg *config.Config,
) *TKPricingMissingNotifier {
	site := "unknown"
	if cfg != nil {
		site = siteFromFrontendURL(cfg.Server.FrontendURL)
	}
	// Pass a nil interface (not a typed-nil *OpsService) when ops is absent so the
	// notifier's `cfgProvider != nil` guards short-circuit cleanly.
	var provider opsFeishuConfigProvider
	if ops != nil {
		provider = ops
	}
	n := newTKPricingMissingNotifier(provider, site)
	n.Start()
	if gw != nil {
		gw.SetPricingMissingNotifier(n)
		gw.SetPricingCatalogService(catalog)
	}
	if openaiGw != nil {
		openaiGw.SetPricingMissingNotifier(n)
		openaiGw.SetPricingCatalogService(catalog)
	}
	var resolver *ModelPricingResolver
	if gw != nil {
		resolver = gw.resolver
	}
	if geminiCompat != nil {
		// gemini compat delegates billing to GatewayService.recordUsage (which uses
		// gw.resolver for channel pricing), so feed the gate the SAME resolver so its
		// channel-price probe matches billing exactly (B1). Same package → private
		// field access, no extra Wire provider / wire_gen regen.
		geminiCompat.SetPricedServingGateDeps(catalog, billing, setting, n, resolver)
	}
	if antigravityGw != nil {
		antigravityGw.SetPricedServingGateDeps(catalog, billing, setting, n, resolver)
	}
	if kiroGw != nil {
		kiroGw.SetPricedServingGateDeps(catalog, billing, setting, n, resolver)
		kiroGw.SetGatewayConfig(cfg)
	}
	return n
}

// TKGroupUnsupportedModelCacheReady is a wire sentinel: holding it proves the
// shared group×model unsupported negative cache is wired onto both gateways and
// channel invalidation flush.
type TKGroupUnsupportedModelCacheReady struct{}

// ProvideTKGroupUnsupportedModelCache wires a shared per-replica negative cache
// onto GatewayService and OpenAIGatewayService and registers channel flush.
func ProvideTKGroupUnsupportedModelCache(
	gw *GatewayService,
	openaiGw *OpenAIGatewayService,
	ch *ChannelService,
) TKGroupUnsupportedModelCacheReady {
	cache := newTkGroupUnsupportedModelNegativeCache()
	if gw != nil {
		gw.SetTkGroupUnsupportedModelCache(cache)
	}
	if openaiGw != nil {
		openaiGw.SetTkGroupUnsupportedModelCache(cache)
	}
	registerTkGroupUnsupportedModelCacheFlusher(ch, cache)
	return TKGroupUnsupportedModelCacheReady{}
}

// TKKiroCacheBillingReady proves the Kiro prompt-prefix fingerprint store and
// kill-switch settings reader were wired onto KiroGatewayService.
type TKKiroCacheBillingReady struct{}

// ProvideTKKiroCacheBilling injects the fingerprint store (Redis in production,
// memory when redis is nil) and the settings reader for
// gateway.kiro_cache_billing.enabled.
func ProvideTKKiroCacheBilling(
	kiroGw *KiroGatewayService,
	store kiroproto.CacheFingerprintStore,
	setting *SettingService,
) TKKiroCacheBillingReady {
	if kiroGw != nil {
		kiroGw.SetKiroCacheFingerprintStore(store)
		kiroGw.SetKiroCacheBillingSetting(setting)
	}
	return TKKiroCacheBillingReady{}
}

// TKTrafficProfileRoutingReady is a wire sentinel proving that
// GatewayService has had its Kiro vs External traffic-profile cache and
// runtime setting store wired (initial load + SettingPubSub reload).
type TKTrafficProfileRoutingReady struct{}

// ProvideTKTrafficProfileRouting wires the Redis burst/bypass cache and
// runtime JSON setting store (SettingKeyTKTrafficProfileRouting) onto
// GatewayService post-construction. All deps are nil-safe (fail-open).
func ProvideTKTrafficProfileRouting(
	gw *GatewayService,
	cache TrafficProfileCache,
	settingService *SettingService,
	pubsub SettingPubSub,
) TKTrafficProfileRoutingReady {
	if gw != nil {
		gw.SetTrafficProfileCache(cache)
		var getter func(ctx context.Context) (string, bool)
		if settingService != nil {
			getter = func(ctx context.Context) (string, bool) {
				return settingService.GetRawSettingValue(ctx, SettingKeyTKTrafficProfileRouting)
			}
		}
		store := newTKTrafficProfileConfigStore(getter)
		if err := store.Reload(context.Background()); err != nil {
			logger.LegacyPrintf("service.traffic_profile", "[TrafficProfile] initial config load failed: %v", err)
		}
		store.Subscribe(context.Background(), pubsub)
		gw.SetTrafficProfileConfigStore(store)
	}
	return TKTrafficProfileRoutingReady{}
}

// TKAutoRoutingReady is a wire sentinel proving that GatewayService and
// APIKeyService's UniversalRoutingResolver have had the Stage 2 smart
// auto-router wired (Redis sticky cache + SettingKeyTKAutoRouting config store
// with initial load + SettingPubSub reload).
type TKAutoRoutingReady struct{}

// ProvideTKAutoRouting wires the Redis Layer 0 sticky cache and runtime JSON
// setting store (SettingKeyTKAutoRouting) onto GatewayService and
// UniversalRoutingResolver post-construction. All deps are nil-safe; config is
// fail-closed (enabled: false) by default.
func ProvideTKAutoRouting(
	gw *GatewayService,
	api *APIKeyService,
	cache AutoRoutingStickyCache,
	settingService *SettingService,
	pubsub SettingPubSub,
) TKAutoRoutingReady {
	var getter func(ctx context.Context) (string, bool)
	if settingService != nil {
		getter = func(ctx context.Context) (string, bool) {
			return settingService.GetRawSettingValue(ctx, SettingKeyTKAutoRouting)
		}
	}
	store := newTKAutoRoutingConfigStore(getter)
	if err := store.Reload(context.Background()); err != nil {
		logger.LegacyPrintf("service.auto_routing", "[AutoRouting] initial config load failed: %v", err)
	}
	store.Subscribe(context.Background(), pubsub)

	var priceLookup TKAutoModelPriceLookup
	if gw != nil && gw.billingService != nil {
		priceLookup = gw.billingService.GetModelPricing
	}
	router := NewTKAutoRouter(store, cache, priceLookup)
	if gw != nil {
		gw.SetAutoRouter(router)
	}
	if api != nil {
		if resolver := api.UniversalResolver(); resolver != nil {
			resolver.SetAutoRouter(router)
		}
	}
	return TKAutoRoutingReady{}
}

// TKAutoRoutingSettlementReady is a wire sentinel proving that both
// GatewayService and OpenAIGatewayService have been wired with the Stage 2.5
// Autopilot dual-track savings & escalation ledger repository.
type TKAutoRoutingSettlementReady struct{}

// ProvideTKAutoRoutingSettlement attaches AutoRoutingLedgerRepository onto both
// settlement pipelines post-construction so upstream constructor signatures stay untouched.
func ProvideTKAutoRoutingSettlement(
	gw *GatewayService,
	openaiGw *OpenAIGatewayService,
	ledgerRepo AutoRoutingLedgerRepository,
) TKAutoRoutingSettlementReady {
	if gw != nil {
		gw.SetAutoRoutingLedgerRepo(ledgerRepo)
	}
	if openaiGw != nil {
		openaiGw.SetAutoRoutingLedgerRepo(ledgerRepo)
	}
	return TKAutoRoutingSettlementReady{}
}

// TKAPIKeyQuotaNotifyReady is a wire sentinel proving that BalanceNotifyService
// has been wired with its distributed dedup cache and connected to APIKeyService
// and BillingCacheService for per-API-key quota exhaustion notifications.
type TKAPIKeyQuotaNotifyReady struct{}

// ProvideTKAPIKeyQuotaNotify wires per-API-key quota notification dependencies
// post-construction so upstream constructor signatures remain unchanged.
func ProvideTKAPIKeyQuotaNotify(
	notify *BalanceNotifyService,
	api *APIKeyService,
	billingCache *BillingCacheService,
	dedupCache APIKeyQuotaNotifyDedupCache,
) TKAPIKeyQuotaNotifyReady {
	if notify != nil {
		notify.SetAPIKeyQuotaNotifyDedupCache(dedupCache)
	}
	if api != nil {
		api.SetBalanceNotifyService(notify)
	}
	if billingCache != nil {
		billingCache.SetBalanceNotifyService(notify)
	}
	return TKAPIKeyQuotaNotifyReady{}
}
