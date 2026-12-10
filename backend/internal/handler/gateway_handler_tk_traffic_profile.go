package handler

import (
	"strings"

	"github.com/Wei-Shaw/sub2api/internal/pkg/ctxkey"
	"github.com/Wei-Shaw/sub2api/internal/pkg/logger"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
	"go.uber.org/zap"
)

// tkAttachTrafficProfile classifies the request and attaches the resulting
// TrafficProfileDecision to c.Request's context. It is idempotent: if
// Candidate ingress already attached a decision, it returns it without
// re-running classification or double-counting burst.
func tkAttachTrafficProfile(
	c *gin.Context,
	gw *service.GatewayService,
	apiKey *service.APIKey,
	userID int64,
	endpoint string,
	model string,
	parsed *service.ParsedRequest,
	body []byte,
	isClaudeCode bool,
	hasBoundSession bool,
) *service.TrafficProfileDecision {
	if c == nil || c.Request == nil || gw == nil {
		return nil
	}
	ctx := c.Request.Context()
	if existing, ok := service.TrafficProfileDecisionFromContext(ctx); ok && existing != nil {
		return existing
	}
	if !gw.TrafficProfileShouldClassify(ctx, model) {
		return nil
	}
	input := service.TrafficProfileInput{
		UserID:          userID,
		Endpoint:        tkResolveTrafficProfileEndpoint(c, endpoint),
		Model:           model,
		UserAgent:       c.GetHeader("User-Agent"),
		IsClaudeCode:    isClaudeCode,
		HasBoundSession: hasBoundSession,
		Body:            body,
	}
	if apiKey != nil {
		input.APIKeyID = apiKey.ID
		input.GroupID = apiKey.GroupID
		input.RoutingPreference = apiKey.RoutingPreference
		if input.UserID == 0 {
			input.UserID = apiKey.UserID
		}
	}
	if parsed != nil {
		input.HasTools = parsed.HasTools
		input.MsgCount = parsed.MessageCount
		input.SystemRaw = parsed.SystemRaw()
		input.MessagesRaw = parsed.MessagesRaw()
	}
	nextCtx, decision := gw.ClassifyAndAttachTrafficProfile(ctx, input)
	if nextCtx != ctx {
		c.Request = c.Request.WithContext(nextCtx)
	}
	return decision
}

// tkAttachDirectChatCompletionsTrafficProfile attaches traffic-profile
// classification on the Direct /v1/chat/completions path when the requested
// model is a forwardable Anthropic/Claude model and Candidate ingress did not
// already attach a decision.
func (h *GatewayHandler) tkAttachDirectChatCompletionsTrafficProfile(
	c *gin.Context,
	apiKey *service.APIKey,
	userID int64,
	model string,
	parsed *service.ParsedRequest,
	body []byte,
	sessionKey string,
) *service.TrafficProfileDecision {
	if h == nil || h.gatewayService == nil || c == nil || c.Request == nil {
		return nil
	}
	ctx := c.Request.Context()
	if existing, ok := service.TrafficProfileDecisionFromContext(ctx); ok && existing != nil {
		return existing
	}
	if !h.gatewayService.TrafficProfileShouldClassify(ctx, model) {
		return nil
	}
	hasBoundSession := false
	if sessionKey != "" && apiKey != nil {
		if boundID, err := h.gatewayService.GetCachedSessionAccountID(ctx, apiKey.GroupID, sessionKey); err == nil && boundID > 0 {
			hasBoundSession = true
		}
	}
	return tkAttachTrafficProfile(
		c,
		h.gatewayService,
		apiKey,
		userID,
		"/v1/chat/completions",
		model,
		parsed,
		body,
		service.IsClaudeCodeClient(ctx),
		hasBoundSession,
	)
}

// tkLogTrafficProfileDecision emits the structured shadow/enforce decision log
// ("tk.traffic_profile.decision") when the request carries an applied
// TrafficProfileDecision.
func tkLogTrafficProfileDecision(
	c *gin.Context,
	apiKey *service.APIKey,
	userID int64,
	endpoint string,
	model string,
	account *service.Account,
) {
	if c == nil || c.Request == nil {
		return
	}
	decision, ok := service.TrafficProfileDecisionFromContext(c.Request.Context())
	if !ok || decision == nil || !decision.Applied {
		return
	}
	emitTKTrafficProfileDecisionLog(
		logger.L().With(zap.String("component", "handler.gateway.traffic_profile")),
		c,
		decision,
		apiKey,
		userID,
		endpoint,
		model,
		account,
	)
}

func emitTKTrafficProfileDecisionLog(
	log *zap.Logger,
	c *gin.Context,
	decision *service.TrafficProfileDecision,
	apiKey *service.APIKey,
	userID int64,
	endpoint string,
	model string,
	account *service.Account,
) {
	if log == nil || decision == nil || !decision.Applied {
		return
	}

	var requestID string
	if c != nil && c.Request != nil {
		if v, ok := c.Request.Context().Value(ctxkey.RequestID).(string); ok {
			requestID = strings.TrimSpace(v)
		}
	}

	apiKeyID := decision.APIKeyID
	groupID := decision.GroupID
	if apiKey != nil {
		if apiKeyID == 0 {
			apiKeyID = apiKey.ID
		}
		if groupID == nil {
			groupID = apiKey.GroupID
		}
		if userID == 0 {
			userID = apiKey.UserID
		}
	}
	if userID == 0 {
		userID = decision.UserID
	}
	resolvedEndpoint := decision.Endpoint
	if resolvedEndpoint == "" {
		resolvedEndpoint = tkResolveTrafficProfileEndpoint(c, endpoint)
	}
	resolvedModel := strings.TrimSpace(model)
	if resolvedModel == "" {
		resolvedModel = decision.Model
	}

	var selectedAccountID int64
	var selectedPlatform string
	var isKiro bool
	if account != nil {
		selectedAccountID = account.ID
		selectedPlatform = account.Platform
		isKiro = account.IsKiro()
	}

	signals := decision.Signals
	if signals == nil {
		signals = []string{}
	}

	log.Info("tk.traffic_profile.decision",
		zap.String("request_id", requestID),
		zap.Int64("api_key_id", apiKeyID),
		zap.Int64("user_id", userID),
		zap.Int64p("group_id", groupID),
		zap.String("endpoint", resolvedEndpoint),
		zap.String("model", resolvedModel),
		zap.String("mode", decision.Mode),
		zap.String("traffic_profile", decision.Profile),
		zap.Strings("signals", signals),
		zap.Int64("burst_count", decision.BurstCount),
		zap.Bool("bypass_ttl_active", decision.BypassTTLActive),
		zap.Bool("would_bypass_kiro", decision.WouldBypassKiro),
		zap.Bool("enforced_bypass_kiro", decision.EnforceBypassKiro),
		zap.Int64("selected_account_id", selectedAccountID),
		zap.String("selected_platform", selectedPlatform),
		zap.Bool("is_kiro", isKiro),
		zap.Bool("has_bound_session", decision.HasBoundSession),
		zap.Bool("is_claude_code", decision.IsClaudeCode),
		zap.Bool("has_tools", decision.HasTools),
		zap.Int("msg_count", decision.MsgCount),
	)
}

func tkResolveTrafficProfileEndpoint(c *gin.Context, fallback string) string {
	if ep := strings.TrimSpace(GetInboundEndpoint(c)); ep != "" {
		return ep
	}
	if c != nil && c.Request != nil && c.Request.URL != nil && strings.TrimSpace(c.Request.URL.Path) != "" {
		return strings.TrimSpace(c.Request.URL.Path)
	}
	return strings.TrimSpace(fallback)
}
