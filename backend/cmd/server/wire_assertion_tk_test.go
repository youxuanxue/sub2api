package main

import (
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/handler"
	kiroproto "github.com/Wei-Shaw/sub2api/internal/integration/kiro"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/stretchr/testify/require"
)

// TestProvideTKGatewayPricingAvailability_WiresGatewayService ensures the
// post-construction setter actually attaches the availability service to
// GatewayService. The sentinel-style provider would silently no-op if its
// implementation regressed; this test pins the behavior.
//
// docs/approved/pricing-availability-source-of-truth.md#availability-evidence-owner
// requires production DI evidence.
func TestProvideTKGatewayPricingAvailability_WiresGatewayService(t *testing.T) {
	// Build a minimal GatewayService — only the availability slot is asserted.
	gw := &service.GatewayService{}
	require.False(t, gw.HasPricingAvailabilityService(),
		"baseline: bare GatewayService must not have availability wired")

	avail := service.NewPricingAvailabilityService(nil, time.Now)

	ready := service.ProvideTKGatewayPricingAvailability(gw, avail)
	_ = ready // sentinel value carries no runtime data; the side effect is the assertion

	require.True(t, gw.HasPricingAvailabilityService(),
		"after Provide: GatewayService must have availability wired")
}

// TestProvideTKGatewayPricingAvailability_NilGatewayServiceIsNoOp guards the
// nil-safety contract: degraded test wiring (gw == nil) must not panic.
func TestProvideTKGatewayPricingAvailability_NilGatewayServiceIsNoOp(t *testing.T) {
	require.NotPanics(t, func() {
		_ = service.ProvideTKGatewayPricingAvailability(nil, nil)
	})
}

// TestProvideTKPricingCatalogHandler_WiresAvailability proves the handler-side
// post-construction wiring runs. ProvideTKPricingCatalogHandler is the
// constructor used by handler ProviderSet (replacing NewPricingCatalogHandler);
// without this wrapper the catalog endpoint would silently never decorate
// responses with availability data even when the service is wired.
func TestProvideTKPricingCatalogHandler_WiresAvailability(t *testing.T) {
	avail := service.NewPricingAvailabilityService(nil, time.Now)

	// catalog and gate may be nil in this test; only the availability wiring
	// is under inspection. NewPricingCatalogHandler tolerates both being nil
	// (degraded behavior) — see pricing_catalog_handler_tk.go.
	h := handler.ProvideTKPricingCatalogHandler(nil, nil, avail)

	require.NotNil(t, h)
	require.True(t, h.HasAvailabilityService(),
		"after Provide: PricingCatalogHandler must have availability wired")
}

// TestProvideTKPricingCatalogHandler_NilAvailabilityIsAllowed pins the
// degraded path: feature-flag-off (avail == nil) must produce a usable handler
// that simply does not decorate responses.
func TestProvideTKPricingCatalogHandler_NilAvailabilityIsAllowed(t *testing.T) {
	h := handler.ProvideTKPricingCatalogHandler(nil, nil, nil)

	require.NotNil(t, h)
	require.False(t, h.HasAvailabilityService())
}

// TestProvideTKGatewayHandlerModelList_WiresModelListFilter proves the
// sentinel-style post-construction setter wires the filter onto GatewayHandler.
// Without this the client model-list endpoints (/v1/models, /antigravity/models)
// would silently skip the CatalogPolicy model-list projection (priced, not structurally-gone).
func TestProvideTKGatewayHandlerModelList_WiresModelListFilter(t *testing.T) {
	gw := &handler.GatewayHandler{}
	require.False(t, gw.HasModelListFilter(), "baseline: no filter before wiring")

	f := service.NewModelListFilter(nil, nil)
	ready := handler.ProvideTKGatewayHandlerModelList(gw, nil, f, nil)
	_ = ready

	require.True(t, gw.HasModelListFilter(), "after wiring: filter must be set")
}

// TestProvideTKGatewayHandlerModelList_NilHandlerIsNoOp verifies nil-safety.
func TestProvideTKGatewayHandlerModelList_NilHandlerIsNoOp(t *testing.T) {
	require.NotPanics(t, func() {
		_ = handler.ProvideTKGatewayHandlerModelList(nil, nil, nil, nil)
	})
}

// TestProvideTKPricingMissingNotifier_WiresPricedServingGate proves the
// priced-serving gate deps (docs/approved/priced-or-it-doesnt-ship.md) are
// attached to all three forwarders by the same provider that wires the
// pricing-missing notifier. Without this production-DI evidence wire could
// silently dead-code the SetPricingCatalogService / SetPricedServingGateDeps
// side effects and the gate would be off in prod while passing unit tests.
func TestProvideTKPricingMissingNotifier_WiresPricedServingGate(t *testing.T) {
	gw := &service.GatewayService{}
	openaiGw := &service.OpenAIGatewayService{}
	geminiCompat := &service.GeminiMessagesCompatService{}
	antigravityGw := &service.AntigravityGatewayService{}
	kiroGw := &service.KiroGatewayService{}
	require.False(t, gw.HasPricingCatalogService(), "baseline: GatewayService has no catalog")
	require.False(t, openaiGw.HasPricingCatalogService(), "baseline: OpenAIGatewayService has no catalog")
	require.False(t, geminiCompat.HasPricedServingGateDeps(), "baseline: gemini compat has no gate deps")
	require.False(t, antigravityGw.HasPricedServingGateDeps(), "baseline: antigravity has no gate deps")
	require.False(t, kiroGw.HasPricedServingGateDeps(), "baseline: kiro has no gate deps")

	catalog := service.NewPricingCatalogService(nil)
	setting := &service.SettingService{}
	// The gate now judges via BillingService.GetModelPricing, so the provider must
	// thread billing into the gemini compat / antigravity / kiro forwarders (they
	// hold none of the deps natively). A nil billing here would make
	// HasPricedServingGateDeps false.
	billing := service.NewBillingService(nil, nil)

	n := service.ProvideTKPricingMissingNotifier(gw, openaiGw, geminiCompat, antigravityGw, kiroGw, catalog, billing, setting, nil, nil)
	require.NotNil(t, n)
	t.Cleanup(n.Stop) // stop the digest ticker started by the provider

	require.True(t, gw.HasPricingCatalogService(), "after Provide: GatewayService catalog wired")
	require.True(t, openaiGw.HasPricingCatalogService(), "after Provide: OpenAIGatewayService catalog wired")
	// HasPricedServingGateDeps now requires BOTH billing (the judgment oracle) and
	// setting (the enable check) — proves the gemini compat / AG / Kiro gates can
	// actually fire, not just that the catalog slot survived.
	require.True(t, geminiCompat.HasPricedServingGateDeps(), "after Provide: gemini compat gate deps (billing+setting) wired")
	require.True(t, antigravityGw.HasPricedServingGateDeps(), "after Provide: antigravity gate deps (billing+setting) wired")
	require.True(t, kiroGw.HasPricedServingGateDeps(), "after Provide: kiro gate deps (billing+setting) wired")
}

// TestProvideTKKiroCacheBilling_WiresStoreAndKillSwitch proves cache-billing DI
// attaches both the fingerprint store and the settings kill-switch — priced-
// serving wiring alone must not be the only path for enabled=false rollback.
func TestProvideTKKiroCacheBilling_WiresStoreAndKillSwitch(t *testing.T) {
	kiroGw := &service.KiroGatewayService{}
	require.False(t, kiroGw.HasKiroCacheBillingDeps(), "baseline: bare KiroGatewayService has no cache-billing setting")

	store := kiroproto.NewMemoryCacheFingerprintStore()
	setting := &service.SettingService{}
	ready := service.ProvideTKKiroCacheBilling(kiroGw, store, setting)
	_ = ready
	require.True(t, kiroGw.HasKiroCacheBillingDeps(), "after Provide: store + kill-switch setting wired")
}

func TestProvideTKKiroCacheBilling_NilGatewayIsNoOp(t *testing.T) {
	require.NotPanics(t, func() {
		_ = service.ProvideTKKiroCacheBilling(nil, nil, nil)
	})
}

// TestProvideTKPricingMissingNotifier_NilForwardersAreNoOp verifies the
// nil-safety contract for degraded wiring.
func TestProvideTKPricingMissingNotifier_NilForwardersAreNoOp(t *testing.T) {
	require.NotPanics(t, func() {
		n := service.ProvideTKPricingMissingNotifier(nil, nil, nil, nil, nil, nil, nil, nil, nil, nil)
		if n != nil {
			n.Stop()
		}
	})
}

func TestProvideTKTrafficProfileRouting_WiresGatewayService(t *testing.T) {
	gw := &service.GatewayService{}
	require.False(t, gw.HasTrafficProfileConfigStore(), "baseline: bare GatewayService has no traffic profile config store")

	ready := service.ProvideTKTrafficProfileRouting(gw, nil, nil, nil)
	_ = ready
	require.True(t, gw.HasTrafficProfileConfigStore(), "after Provide: traffic profile config store must be wired")
	require.Equal(t, service.TrafficProfileModeShadow, gw.TrafficProfileConfig(t.Context()).Mode)
}

func TestProvideTKTrafficProfileRouting_NilGatewayIsNoOp(t *testing.T) {
	require.NotPanics(t, func() {
		_ = service.ProvideTKTrafficProfileRouting(nil, nil, nil, nil)
	})
}

func TestProvideTKAutoRouting_WiresGatewayAndResolver(t *testing.T) {
	gw := &service.GatewayService{}
	api := service.NewAPIKeyService(nil, nil, nil, nil, nil, nil, nil)
	require.False(t, gw.HasAutoRouter(), "baseline: bare GatewayService has no auto-router")
	require.False(t, api.UniversalResolver().HasAutoRouter(), "baseline: bare UniversalRoutingResolver has no auto-router")

	ready := service.ProvideTKAutoRouting(gw, api, nil, nil, nil)
	_ = ready
	require.True(t, gw.HasAutoRouter(), "after Provide: GatewayService must have auto-router wired")
	require.True(t, api.UniversalResolver().HasAutoRouter(), "after Provide: UniversalRoutingResolver must have auto-router wired")
	require.False(t, gw.AutoRouter().Config(t.Context()).Enabled, "auto-routing must be fail-closed by default")
}

func TestProvideTKAutoRouting_NilDepsAreNoOp(t *testing.T) {
	require.NotPanics(t, func() {
		_ = service.ProvideTKAutoRouting(nil, nil, nil, nil, nil)
	})
}

type stubAutoRoutingLedgerRepo struct {
	service.AutoRoutingLedgerRepository
}

func TestProvideTKAutoRoutingSettlement_WiresBothGateways(t *testing.T) {
	gw := &service.GatewayService{}
	openaiGw := &service.OpenAIGatewayService{}
	require.False(t, gw.HasAutoRoutingLedgerRepo(), "baseline: bare GatewayService has no auto-routing ledger repo")
	require.False(t, openaiGw.HasAutoRoutingLedgerRepo(), "baseline: bare OpenAIGatewayService has no auto-routing ledger repo")

	repo := &stubAutoRoutingLedgerRepo{}
	ready := service.ProvideTKAutoRoutingSettlement(gw, openaiGw, repo)
	_ = ready

	require.True(t, gw.HasAutoRoutingLedgerRepo(), "after Provide: GatewayService must have auto-routing ledger repo wired")
	require.True(t, openaiGw.HasAutoRoutingLedgerRepo(), "after Provide: OpenAIGatewayService must have auto-routing ledger repo wired")
}

func TestProvideTKAutoRoutingSettlement_NilDepsAreNoOp(t *testing.T) {
	require.NotPanics(t, func() {
		_ = service.ProvideTKAutoRoutingSettlement(nil, nil, nil)
	})
}
