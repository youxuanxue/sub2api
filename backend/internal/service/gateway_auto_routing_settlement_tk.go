package service

import (
	"context"
	"log/slog"
	"math"
	"strings"
	"time"
)

const (
	// DefaultTKAutoBaselineModel is the canonical frontier benchmark model used
	// to compute exact counterfactual baseline_cost across input/output/cache tokens.
	DefaultTKAutoBaselineModel = "claude-opus-5-5"

	// Routing fee commercialization modes (default: zero_markup = 0% surcharge).
	TKAutoRoutingFeeModeZeroMarkup      = "zero_markup"
	TKAutoRoutingFeeModeSavingsSharePct = "savings_share_pct"
	TKAutoRoutingFeeModeFixedMarkupPct  = "fixed_markup_pct"

	tkAutoLedgerWriteTimeout = 3 * time.Second
)

// TKAutoRoutingLedgerEntry represents one immutable per-request Autopilot
// dual-track billing, savings, health-avoidance, and escalation audit record.
type TKAutoRoutingLedgerEntry struct {
	ID                  int64     `json:"id,omitempty"`
	RequestID           string    `json:"request_id"`
	UserID              int64     `json:"user_id"`
	APIKeyID            int64     `json:"api_key_id"`
	GroupID             *int64    `json:"group_id,omitempty"`
	SessionKey          string    `json:"session_key,omitempty"`
	RequestedModel      string    `json:"requested_model"`
	ActualRoutedModel   string    `json:"actual_routed_model"`
	BaselineModel       string    `json:"baseline_model"`
	RouteMode           string    `json:"route_mode"`
	RouteTier           string    `json:"route_tier"`
	RouteReason         string    `json:"route_reason"`
	ClassifierSource    string    `json:"classifier_source"`
	ComplexityScore     int       `json:"complexity_score"`
	StickyHit           bool      `json:"sticky_hit"`
	Escalated           bool      `json:"escalated"`
	HealthAvoided       bool      `json:"health_avoided"`
	InputTokens         int       `json:"input_tokens"`
	OutputTokens        int       `json:"output_tokens"`
	CacheCreationTokens int       `json:"cache_creation_tokens"`
	CacheReadTokens     int       `json:"cache_read_tokens"`
	RateMultiplier      float64   `json:"rate_multiplier"`
	ActualCost          float64   `json:"actual_cost"`
	BaselineCost        float64   `json:"baseline_cost"`
	SavedCost           float64   `json:"saved_cost"`
	RoutingFeeMode      string    `json:"routing_fee_mode"`
	RoutingFeeCost      float64   `json:"routing_fee_cost"`
	CreatedAt           time.Time `json:"created_at"`
}

// TKAutoRoutingModeSavings summarizes Autopilot usage and savings for one mode.
type TKAutoRoutingModeSavings struct {
	RouteMode    string  `json:"route_mode"`
	RequestCount int64   `json:"request_count"`
	ActualCost   float64 `json:"actual_cost"`
	BaselineCost float64 `json:"baseline_cost"`
	SavedCost    float64 `json:"saved_cost"`
	SavingsPct   float64 `json:"savings_pct"`
}

// TKAutoRoutingSavingsSummary aggregates verifiable customer-facing Autopilot
// savings and reliability protection counters over a time window.
type TKAutoRoutingSavingsSummary struct {
	TotalRequests        int64                      `json:"total_requests"`
	TotalActualCost      float64                    `json:"total_actual_cost"`
	TotalBaselineCost    float64                    `json:"total_baseline_cost"`
	TotalSavedCost       float64                    `json:"total_saved_cost"`
	SavingsPct           float64                    `json:"savings_pct"`
	HealthAvoidedCount   int64                      `json:"health_avoided_count"`
	StickyProtectedCount int64                      `json:"sticky_protected_count"`
	EscalatedCount       int64                      `json:"escalated_count"`
	AutoRescueCount      int64                      `json:"auto_rescue_count"`
	EstLoopStopLossUSD   float64                    `json:"est_loop_stop_loss_usd"`
	ByMode               []TKAutoRoutingModeSavings `json:"by_mode,omitempty"`
}

// AutoRoutingLedgerRepository persists and queries per-request Autopilot
// dual-track savings & escalation audit records.
type AutoRoutingLedgerRepository interface {
	RecordDecisionSettlement(ctx context.Context, entry *TKAutoRoutingLedgerEntry) error
	GetUserSavingsSummary(ctx context.Context, userID int64, apiKeyID *int64, startTime, endTime time.Time) (*TKAutoRoutingSavingsSummary, error)
	ListRecentUserDecisions(ctx context.Context, userID int64, apiKeyID *int64, startTime, endTime time.Time, limit int) ([]TKAutoRoutingLedgerEntry, error)
	GetUserDecisionsByRequestIDs(ctx context.Context, userID int64, requestIDs []string) (map[string]TKAutoRoutingLedgerEntry, error)
}

func normalizeTKAutoRoutingFeeMode(raw string) string {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case TKAutoRoutingFeeModeSavingsSharePct:
		return TKAutoRoutingFeeModeSavingsSharePct
	case TKAutoRoutingFeeModeFixedMarkupPct:
		return TKAutoRoutingFeeModeFixedMarkupPct
	default:
		return TKAutoRoutingFeeModeZeroMarkup
	}
}

func computeTKAutoRoutingFee(mode string, pct, actualCost, savedCost float64) (string, float64) {
	normalized := normalizeTKAutoRoutingFeeMode(mode)
	if pct <= 0 || math.IsNaN(pct) || math.IsInf(pct, 0) {
		return normalized, 0
	}
	if pct > 100 {
		pct = 100
	}
	var fee float64
	switch normalized {
	case TKAutoRoutingFeeModeSavingsSharePct:
		if savedCost > 0 {
			fee = savedCost * (pct / 100.0)
		}
	case TKAutoRoutingFeeModeFixedMarkupPct:
		if actualCost > 0 {
			fee = actualCost * (pct / 100.0)
		}
	default:
		fee = 0
	}
	if fee < 0 || math.IsNaN(fee) || math.IsInf(fee, 0) {
		fee = 0
	}
	return normalized, fee
}

// prependTKAutoRouteMappingChain ensures usage_logs.model_mapping_chain visibly
// records "tokenkey/auto*→<actual_routed_model>" for full customer auditability.
func prependTKAutoRouteMappingChain(existing *string, virtualModel, resolvedModel string) *string {
	virtualModel = strings.TrimSpace(virtualModel)
	resolvedModel = strings.TrimSpace(resolvedModel)
	if virtualModel == "" {
		return existing
	}
	var current string
	if existing != nil {
		current = strings.TrimSpace(*existing)
	}
	if current == "" {
		if resolvedModel == "" {
			return existing
		}
		chain := virtualModel + "→" + resolvedModel
		return &chain
	}
	lowerPrefix := strings.ToLower(virtualModel) + "→"
	if strings.HasPrefix(strings.ToLower(current), lowerPrefix) {
		return &current
	}
	chain := virtualModel + "→" + current
	return &chain
}

// computeTKAutoExactBaselineCost computes what the exact settled token footprint
// (input, output, cache creation 5m/1h/30m/12h, cache read, image tokens) would
// have cost on the counterfactual baseline frontier model at the customer's exact
// RateMultiplier and pricingAt instant.
func computeTKAutoExactBaselineCost(
	ctx context.Context,
	billing *BillingService,
	decision *TKAutoRouteDecision,
	usageLog *UsageLog,
	pricingAt time.Time,
) (baselineModel string, baselineCost float64) {
	baselineModel = DefaultTKAutoBaselineModel
	if decision != nil && strings.TrimSpace(decision.BaselineModel) != "" {
		baselineModel = strings.TrimSpace(decision.BaselineModel)
	}
	if usageLog == nil {
		return baselineModel, 0
	}

	actualRouted := strings.TrimSpace(usageLog.Model)
	if actualRouted == "" && decision != nil {
		actualRouted = strings.TrimSpace(decision.ResolvedModel)
	}
	// If the request actually routed directly to the baseline frontier model,
	// counterfactual baseline cost equals actual billed cost (0 artificial drift).
	if strings.EqualFold(actualRouted, baselineModel) && usageLog.ActualCost > 0 {
		return baselineModel, usageLog.ActualCost
	}

	multiplier := usageLog.RateMultiplier
	if multiplier < 0 || math.IsNaN(multiplier) || math.IsInf(multiplier, 0) {
		multiplier = 1.0
	}
	// When subscription or free-tier sets RateMultiplier==0 while ActualCost==0,
	// counterfactual savings is 0 as well.

	if billing != nil {
		var serviceTier string
		if usageLog.ServiceTier != nil {
			serviceTier = strings.TrimSpace(*usageLog.ServiceTier)
		}
		tokens := UsageTokens{
			InputTokens:            usageLog.InputTokens,
			ImageInputTokens:       usageLog.ImageInputTokens,
			OutputTokens:           usageLog.OutputTokens,
			CacheCreationTokens:    usageLog.CacheCreationTokens,
			CacheCreation5mTokens:  usageLog.CacheCreation5mTokens,
			CacheCreation1hTokens:  usageLog.CacheCreation1hTokens,
			CacheCreation30mTokens: usageLog.CacheCreation30mTokens,
			CacheCreation12hTokens: usageLog.CacheCreation12hTokens,
			CacheReadTokens:        usageLog.CacheReadTokens,
			ImageOutputTokens:      usageLog.ImageOutputTokens,
		}
		if breakdown, err := billing.CalculateCostUnified(CostInput{
			Ctx:            ctx,
			Model:          baselineModel,
			Tokens:         tokens,
			RateMultiplier: multiplier,
			ServiceTier:    serviceTier,
			PricingAt:      pricingAt,
			BillingAt:      pricingAt,
		}); err == nil && breakdown != nil && breakdown.ActualCost >= 0 && !math.IsNaN(breakdown.ActualCost) && !math.IsInf(breakdown.ActualCost, 0) {
			return baselineModel, breakdown.ActualCost
		}
	}

	// Deterministic fallback when BillingService catalog lacks baselineModel in unit tests.
	fallbackPer1M := defaultTKAutoBaselinePricePer1MUSD
	if decision != nil && decision.BaselinePricePer1M > 0 {
		fallbackPer1M = decision.BaselinePricePer1M
	}
	totalTokens := usageLog.InputTokens + usageLog.OutputTokens + usageLog.CacheCreationTokens + usageLog.CacheReadTokens
	if totalTokens <= 0 {
		return baselineModel, 0
	}
	est := (float64(totalTokens) / 1_000_000.0) * fallbackPer1M * multiplier
	if est < 0 || math.IsNaN(est) || math.IsInf(est, 0) {
		est = 0
	}
	return baselineModel, est
}

// settleTKAutoRoutingUsageLog is the SINGLE shared SSOT owner for Autopilot
// post-settlement usage_logs stamping + tk_auto_routing_ledger persistence across
// both Claude/Gemini (GatewayService) and OpenAI-compatible (OpenAIGatewayService)
// settlement pipelines.
//
// IMPORTANT: Must be invoked AFTER customer-facing CostBreakdown has already been
// settled on the concrete routed model (so billing never looks up virtual
// "tokenkey/auto*" in pricing tables), and BEFORE usageLog is persisted when
// stamping usageLog.RequestedModel / ModelMappingChain.
func stampTKAutoRoutingUsageLogFields(ctx context.Context, usageLog *UsageLog) (*TKAutoRouteDecision, bool) {
	if usageLog == nil {
		return nil, false
	}
	decision, ok := TKAutoRouteDecisionFromContext(ctx)
	if !ok || decision == nil || strings.TrimSpace(decision.RequestedModel) == "" {
		return nil, false
	}
	actualModel := strings.TrimSpace(usageLog.Model)
	if actualModel == "" {
		actualModel = strings.TrimSpace(decision.ResolvedModel)
		usageLog.Model = actualModel
	}
	usageLog.RequestedModel = strings.TrimSpace(decision.RequestedModel)
	usageLog.ModelMappingChain = prependTKAutoRouteMappingChain(usageLog.ModelMappingChain, decision.RequestedModel, actualModel)
	return decision, true
}

func recordTKAutoRoutingLedgerSettlement(
	ctx context.Context,
	billing *BillingService,
	ledgerRepo AutoRoutingLedgerRepository,
	decision *TKAutoRouteDecision,
	usageLog *UsageLog,
	pricingAt time.Time,
) *TKAutoRoutingLedgerEntry {
	if decision == nil || usageLog == nil {
		return nil
	}
	requestID := strings.TrimSpace(usageLog.RequestID)
	if requestID == "" {
		return nil
	}
	actualModel := strings.TrimSpace(usageLog.Model)
	if actualModel == "" {
		actualModel = strings.TrimSpace(decision.ResolvedModel)
	}
	baselineModel, baselineCost := computeTKAutoExactBaselineCost(ctx, billing, decision, usageLog, pricingAt)
	actualCost := usageLog.ActualCost
	if actualCost < 0 || math.IsNaN(actualCost) || math.IsInf(actualCost, 0) {
		actualCost = 0
	}
	savedCost := baselineCost - actualCost
	if savedCost < 0 || math.IsNaN(savedCost) || math.IsInf(savedCost, 0) {
		savedCost = 0
	}
	feeMode, feeCost := computeTKAutoRoutingFee(decision.RoutingFeeMode, decision.RoutingFeePct, actualCost, savedCost)
	classifierSource := strings.TrimSpace(decision.ClassifierSource)
	if classifierSource == "" {
		classifierSource = "layer1_rules"
	}
	createdAt := usageLog.CreatedAt
	if createdAt.IsZero() {
		createdAt = time.Now()
	}

	entry := &TKAutoRoutingLedgerEntry{
		RequestID:           requestID,
		UserID:              usageLog.UserID,
		APIKeyID:            usageLog.APIKeyID,
		GroupID:             usageLog.GroupID,
		SessionKey:          strings.TrimSpace(decision.SessionKey),
		RequestedModel:      strings.TrimSpace(decision.RequestedModel),
		ActualRoutedModel:   actualModel,
		BaselineModel:       baselineModel,
		RouteMode:           strings.TrimSpace(decision.Mode),
		RouteTier:           strings.TrimSpace(decision.Tier),
		RouteReason:         strings.TrimSpace(decision.Reason),
		ClassifierSource:    classifierSource,
		ComplexityScore:     decision.ComplexityScore,
		StickyHit:           decision.StickyHit,
		Escalated:           decision.Escalated,
		HealthAvoided:       decision.HealthAvoided,
		InputTokens:         usageLog.InputTokens,
		OutputTokens:        usageLog.OutputTokens,
		CacheCreationTokens: usageLog.CacheCreationTokens,
		CacheReadTokens:     usageLog.CacheReadTokens,
		RateMultiplier:      usageLog.RateMultiplier,
		ActualCost:          actualCost,
		BaselineCost:        baselineCost,
		SavedCost:           savedCost,
		RoutingFeeMode:      feeMode,
		RoutingFeeCost:      feeCost,
		CreatedAt:           createdAt,
	}

	slog.Info("tk.auto_routing.settlement",
		"request_id", entry.RequestID,
		"user_id", entry.UserID,
		"api_key_id", entry.APIKeyID,
		"requested_model", entry.RequestedModel,
		"actual_routed_model", entry.ActualRoutedModel,
		"baseline_model", entry.BaselineModel,
		"route_mode", entry.RouteMode,
		"route_tier", entry.RouteTier,
		"route_reason", entry.RouteReason,
		"classifier_source", entry.ClassifierSource,
		"sticky_hit", entry.StickyHit,
		"escalated", entry.Escalated,
		"health_avoided", entry.HealthAvoided,
		"actual_cost", entry.ActualCost,
		"baseline_cost", entry.BaselineCost,
		"saved_cost", entry.SavedCost,
		"routing_fee_mode", entry.RoutingFeeMode,
	)

	if ledgerRepo != nil {
		writeCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), tkAutoLedgerWriteTimeout)
		defer cancel()
		if err := ledgerRepo.RecordDecisionSettlement(writeCtx, entry); err != nil {
			slog.Warn("tk auto routing ledger write failed",
				"request_id", entry.RequestID,
				"user_id", entry.UserID,
				"error", err,
			)
		}
	}
	return entry
}

// SetAutoRoutingLedgerRepo attaches the Autopilot savings ledger repository onto GatewayService.
func (s *GatewayService) SetAutoRoutingLedgerRepo(repo AutoRoutingLedgerRepository) {
	if s != nil {
		s.autoRoutingLedgerRepo = repo
	}
}

// HasAutoRoutingLedgerRepo reports whether AutoRoutingLedgerRepository is wired onto GatewayService.
func (s *GatewayService) HasAutoRoutingLedgerRepo() bool {
	return s != nil && s.autoRoutingLedgerRepo != nil
}

func (s *GatewayService) tkStampAutoRoutingUsageLog(ctx context.Context, usageLog *UsageLog) {
	if s == nil {
		return
	}
	_, _ = stampTKAutoRoutingUsageLogFields(ctx, usageLog)
}

func (s *GatewayService) tkRecordAutoRoutingLedger(ctx context.Context, usageLog *UsageLog, pricingAt time.Time) {
	if s == nil || usageLog == nil {
		return
	}
	decision, ok := TKAutoRouteDecisionFromContext(ctx)
	if !ok || decision == nil || strings.TrimSpace(decision.RequestedModel) == "" {
		return
	}
	if usageLog.ActualCost <= 0 && usageLog.TotalTokens() <= 0 {
		return
	}
	recordTKAutoRoutingLedgerSettlement(ctx, s.billingService, s.autoRoutingLedgerRepo, decision, usageLog, pricingAt)
}

// SetAutoRoutingLedgerRepo attaches the Autopilot savings ledger repository onto OpenAIGatewayService.
func (s *OpenAIGatewayService) SetAutoRoutingLedgerRepo(repo AutoRoutingLedgerRepository) {
	if s != nil {
		s.autoRoutingLedgerRepo = repo
	}
}

// HasAutoRoutingLedgerRepo reports whether AutoRoutingLedgerRepository is wired onto OpenAIGatewayService.
func (s *OpenAIGatewayService) HasAutoRoutingLedgerRepo() bool {
	return s != nil && s.autoRoutingLedgerRepo != nil
}

func (s *OpenAIGatewayService) tkStampAutoRoutingUsageLog(ctx context.Context, usageLog *UsageLog) {
	if s == nil {
		return
	}
	_, _ = stampTKAutoRoutingUsageLogFields(ctx, usageLog)
}

func (s *OpenAIGatewayService) tkRecordAutoRoutingLedger(ctx context.Context, usageLog *UsageLog, pricingAt time.Time) {
	if s == nil || usageLog == nil {
		return
	}
	decision, ok := TKAutoRouteDecisionFromContext(ctx)
	if !ok || decision == nil || strings.TrimSpace(decision.RequestedModel) == "" {
		return
	}
	if usageLog.ActualCost <= 0 && usageLog.TotalTokens() <= 0 {
		return
	}
	recordTKAutoRoutingLedgerSettlement(ctx, s.billingService, s.autoRoutingLedgerRepo, decision, usageLog, pricingAt)
}
