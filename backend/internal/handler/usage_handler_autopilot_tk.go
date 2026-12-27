package handler

import (
	"context"
	"strconv"
	"strings"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/handler/dto"
	"github.com/Wei-Shaw/sub2api/internal/pkg/response"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
)

const autopilotLedgerLookupTimeout = 2 * time.Second

// AutopilotSavingsResponse is the customer-facing payload returned by
// GET /api/v1/usage/autopilot-savings.
type AutopilotSavingsResponse struct {
	Summary         service.TKAutoRoutingSavingsSummary `json:"summary"`
	RecentDecisions []service.TKAutoRoutingLedgerEntry  `json:"recent_decisions,omitempty"`
	StartDate       string                              `json:"start_date,omitempty"`
	EndDate         string                              `json:"end_date,omitempty"`
}

// SetAutoRoutingLedgerRepo wires the Autopilot dual-track savings ledger
// repository post-construction so NewUsageHandler's upstream signature stays stable.
func (h *UsageHandler) SetAutoRoutingLedgerRepo(repo service.AutoRoutingLedgerRepository) {
	if h == nil {
		return
	}
	h.autoRoutingLedgerRepo = repo
}

// HasAutoRoutingLedgerRepo reports whether the Autopilot ledger repository is wired.
func (h *UsageHandler) HasAutoRoutingLedgerRepo() bool {
	return h != nil && h.autoRoutingLedgerRepo != nil
}

// GetAutopilotSavings serves GET /api/v1/usage/autopilot-savings for the
// authenticated user, optionally scoped to api_key_id and start_date / end_date / period.
func (h *UsageHandler) GetAutopilotSavings(c *gin.Context) {
	requireRange := strings.TrimSpace(c.Query("period")) != ""
	parsed, ok := h.parseUserUsageFilters(c, requireRange)
	if !ok {
		return
	}

	resp := AutopilotSavingsResponse{
		StartDate: strings.TrimSpace(c.Query("start_date")),
		EndDate:   strings.TrimSpace(c.Query("end_date")),
	}
	if h == nil || h.autoRoutingLedgerRepo == nil {
		response.Success(c, resp)
		return
	}

	var apiKeyIDPtr *int64
	if parsed.Filters.APIKeyID > 0 {
		id := parsed.Filters.APIKeyID
		apiKeyIDPtr = &id
	}

	startTime := parsed.StartTime
	endTime := parsed.EndTime
	if !endTime.IsZero() {
		// parseUserUsageFilters converts inclusive YYYY-MM-DD end_date to the
		// exclusive start of the next day [start, nextDay); clamp by 1ns for <= filter.
		endTime = endTime.Add(-time.Nanosecond)
	}

	summary, err := h.autoRoutingLedgerRepo.GetUserSavingsSummary(
		c.Request.Context(),
		parsed.Filters.UserID,
		apiKeyIDPtr,
		startTime,
		endTime,
	)
	if err != nil {
		response.ErrorFrom(c, err)
		return
	}
	if summary != nil {
		resp.Summary = *summary
	}

	includeRecent := false
	if raw := strings.TrimSpace(c.Query("include_recent")); raw != "" {
		if v, parseErr := strconv.ParseBool(raw); parseErr == nil {
			includeRecent = v
		}
	}
	if includeRecent && resp.Summary.TotalRequests > 0 {
		limit := 15
		if rawLimit := strings.TrimSpace(c.Query("recent_limit")); rawLimit != "" {
			if n, parseErr := strconv.Atoi(rawLimit); parseErr == nil && n > 0 {
				if n > 50 {
					n = 50
				}
				limit = n
			}
		}
		if recent, recentErr := h.autoRoutingLedgerRepo.ListRecentUserDecisions(
			c.Request.Context(),
			parsed.Filters.UserID,
			apiKeyIDPtr,
			startTime,
			endTime,
			limit,
		); recentErr == nil {
			resp.RecentDecisions = recent
		}
	}

	response.Success(c, resp)
}

// enrichAutopilotUsageLogs populates transparent Autopilot route trajectory and
// counterfactual savings receipts on user-facing UsageLog DTOs WITHOUT exposing
// internal supplier model_mapping_chain / upstream_model fields.
// Zero DB queries are issued when the current page contains no Autopilot rows.
func (h *UsageHandler) enrichAutopilotUsageLogs(
	ctx context.Context,
	records []service.UsageLog,
	out []dto.UsageLog,
) {
	if len(records) == 0 || len(out) != len(records) {
		return
	}

	var autopilotIndices []int
	var requestIDs []string
	var userID int64

	for i := range records {
		reqModel := strings.TrimSpace(records[i].RequestedModel)
		if !service.IsTKAutoRouteModel(reqModel) {
			continue
		}
		autopilotIndices = append(autopilotIndices, i)
		if userID == 0 && records[i].UserID > 0 {
			userID = records[i].UserID
		}
		if reqID := strings.TrimSpace(records[i].RequestID); reqID != "" {
			requestIDs = append(requestIDs, reqID)
		}

		routedModel := strings.TrimSpace(records[i].Model)
		// Always surface the customer-facing Autopilot-resolved model (overwriting any
		// channel ResponseModelExposed supplier alias) so users see "tokenkey/auto* → <model>".
		if routedModel != "" && routedModel != out[i].Model {
			resolvedCopy := routedModel
			out[i].ResponseModel = &resolvedCopy
		}
		mode, _ := service.ParseTKAutoRouteMode(reqModel)
		out[i].Autopilot = &dto.AutopilotUsageReceipt{
			RequestedModel: reqModel,
			RoutedModel:    routedModel,
			RouteMode:      mode,
			ActualCost:     records[i].ActualCost,
		}
	}

	if len(autopilotIndices) == 0 || h == nil || h.autoRoutingLedgerRepo == nil || userID <= 0 || len(requestIDs) == 0 {
		return
	}

	lookupCtx, cancel := context.WithTimeout(ctx, autopilotLedgerLookupTimeout)
	defer cancel()

	byReqID, err := h.autoRoutingLedgerRepo.GetUserDecisionsByRequestIDs(lookupCtx, userID, requestIDs)
	if err != nil || len(byReqID) == 0 {
		return
	}

	for _, idx := range autopilotIndices {
		reqID := strings.TrimSpace(records[idx].RequestID)
		entry, ok := byReqID[reqID]
		if !ok || out[idx].Autopilot == nil {
			continue
		}
		receipt := out[idx].Autopilot
		if strings.TrimSpace(entry.ActualRoutedModel) != "" {
			receipt.RoutedModel = strings.TrimSpace(entry.ActualRoutedModel)
			if receipt.RoutedModel != out[idx].Model {
				resolvedCopy := receipt.RoutedModel
				out[idx].ResponseModel = &resolvedCopy
			}
		}
		receipt.BaselineModel = entry.BaselineModel
		if entry.RouteMode != "" {
			receipt.RouteMode = entry.RouteMode
		}
		receipt.RouteTier = entry.RouteTier
		receipt.RouteReason = entry.RouteReason
		receipt.ClassifierSource = entry.ClassifierSource
		receipt.StickyHit = entry.StickyHit
		receipt.Escalated = entry.Escalated
		receipt.AutoRescue = entry.Escalated && service.IsTKAutoRescueReason(entry.RouteReason)
		receipt.HealthAvoided = entry.HealthAvoided
		receipt.ActualCost = entry.ActualCost
		receipt.BaselineCost = entry.BaselineCost
		receipt.SavedCost = entry.SavedCost
	}
}
