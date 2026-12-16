package middleware

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"strings"

	"github.com/Wei-Shaw/sub2api/internal/pkg/ctxkey"
	"github.com/Wei-Shaw/sub2api/internal/pkg/logger"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
	"github.com/tidwall/gjson"
	"github.com/tidwall/sjson"
	"go.uber.org/zap"
)

// maybeApplyTKAutoRoute intercepts virtual TokenKey auto-router models
// ("tokenkey/auto", "tokenkey/auto-code") at the universal routing boundary,
// enforces fail-closed allowlist access, resolves a concrete target model via
// Layer 0 sticky guard + Layer 1 multi-feature classifier, rewrites the JSON
// body "model" field in place, sets transparent X-TokenKey-* response headers,
// and emits the structured tk.auto_routing.decision log.
//
// Returns (rewrittenBody, resolvedModel, aborted). When aborted is true, a
// protocol-shaped 400 invalid_request_error has been written and c.Abort()
// called (never leaking internal auto-routing config).
func maybeApplyTKAutoRoute(
	c *gin.Context,
	apiKey *service.APIKey,
	resolver *service.UniversalRoutingResolver,
	shape service.UniversalShape,
	requestPath string,
	requestedModel string,
	body []byte,
) ([]byte, string, bool) {
	if !service.IsTKAutoRouteModel(requestedModel) {
		return body, requestedModel, false
	}
	if c == nil || c.Request == nil || apiKey == nil || resolver == nil || len(body) == 0 ||
		(shape != service.ShapeOpenAIChat && shape != service.ShapeAnthropicMessages && shape != service.ShapeAnthropicCountTokens) {
		writeUniversalRoutingUnsupportedRequestError(c, shape, requestedModel)
		if c != nil {
			c.Abort()
		}
		return nil, "", true
	}

	userID := apiKey.UserID
	if userID == 0 && apiKey.User != nil {
		userID = apiKey.User.ID
	}

	ctx := c.Request.Context()
	forcedPlatform := ""
	if v, ok := ctx.Value(ctxkey.ForcePlatform).(string); ok {
		forcedPlatform = strings.TrimSpace(v)
	}
	ua := c.GetHeader("User-Agent")
	input := service.TKAutoRouteInput{
		UserID:         userID,
		APIKeyID:       apiKey.ID,
		GroupID:        apiKey.GroupID,
		Endpoint:       requestPath,
		RequestedModel: requestedModel,
		UserAgent:      ua,
		IsClaudeCode:   service.IsClaudeCodeClient(ctx),
		SessionKey:     resolver.AutoRouteSessionHash(c, apiKey, shape, body),
		Body:           body,
		ModelAdmitted:  resolver.AutoRouteModelAdmitter(ctx, apiKey, shape, forcedPlatform),
	}

	decision, err := resolver.ResolveAutoRoute(ctx, input)
	if err != nil {
		if errors.Is(err, service.ErrTKAutoRoutingDenied) {
			writeUniversalRoutingUnsupportedRequestError(c, shape, requestedModel)
		} else {
			writeUniversalRoutingInternalError(c, shape, err)
		}
		c.Abort()
		return nil, "", true
	}

	rewritten, setErr := rewriteTKAutoRouteJSONModel(body, decision.ResolvedModel)
	if setErr != nil {
		writeUniversalRoutingInternalError(c, shape, setErr)
		c.Abort()
		return nil, "", true
	}

	c.Request.Body = io.NopCloser(bytes.NewReader(rewritten))
	c.Request.ContentLength = int64(len(rewritten))
	c.Request.Header.Del("Content-Encoding")
	c.Request.Header.Del("Content-Length")

	nextCtx := service.WithTKAutoRouteDecision(ctx, decision)
	c.Request = c.Request.WithContext(nextCtx)

	applyTKAutoRouteHeaders(c, decision)
	emitTKAutoRouteDecisionLog(logger.FromContext(nextCtx), c, apiKey, userID, requestPath, decision)

	return rewritten, decision.ResolvedModel, false
}

func rewriteTKAutoRouteJSONModel(body []byte, resolvedModel string) ([]byte, error) {
	rewritten := body
	if !gjson.GetBytes(body, "model").Exists() {
		// Remove any case-variant top-level "Model" key before setting canonical "model".
		var variantKey string
		gjson.ParseBytes(body).ForEach(func(key, value gjson.Result) bool {
			if value.Type == gjson.String && strings.EqualFold(key.Str, "model") && key.Str != "model" {
				variantKey = key.Str
			}
			return true
		})
		if variantKey != "" {
			if deleted, err := sjson.DeleteBytes(rewritten, variantKey); err == nil {
				rewritten = deleted
			}
		}
	}
	return sjson.SetBytes(rewritten, "model", resolvedModel)
}

func applyTKAutoRouteHeaders(c *gin.Context, decision *service.TKAutoRouteDecision) {
	if c == nil || decision == nil {
		return
	}
	c.Header(service.TKAutoRouteHeaderRoutedModel, decision.ResolvedModel)
	c.Header(service.TKAutoRouteHeaderRouteMode, decision.Mode)
	c.Header(service.TKAutoRouteHeaderRouteTier, decision.Tier)
	c.Header(service.TKAutoRouteHeaderRouteReason, decision.Reason)
	if decision.ClassifierSource != "" {
		c.Header(service.TKAutoRouteHeaderClassifier, decision.ClassifierSource)
	}
	if decision.Escalated {
		c.Header(service.TKAutoRouteHeaderEscalated, "true")
	}
	if decision.HasEstSavedUSD {
		c.Header(service.TKAutoRouteHeaderEstSavedUSD, fmt.Sprintf("%.6f", decision.EstSavedUSD))
	}
}

func emitTKAutoRouteDecisionLog(
	log *zap.Logger,
	c *gin.Context,
	apiKey *service.APIKey,
	userID int64,
	endpoint string,
	decision *service.TKAutoRouteDecision,
) {
	if log == nil || decision == nil {
		return
	}
	var requestID string
	if c != nil && c.Request != nil {
		if v, ok := c.Request.Context().Value(ctxkey.RequestID).(string); ok {
			requestID = strings.TrimSpace(v)
		}
	}
	var apiKeyID int64
	var groupID *int64
	if apiKey != nil {
		apiKeyID = apiKey.ID
		groupID = apiKey.GroupID
	}
	signals := decision.Signals
	if signals == nil {
		signals = []string{}
	}
	fields := []zap.Field{
		zap.String("component", "middleware.auto_routing"),
		zap.String("request_id", requestID),
		zap.Int64("api_key_id", apiKeyID),
		zap.Int64("user_id", userID),
		zap.Int64p("group_id", groupID),
		zap.String("endpoint", strings.TrimSpace(endpoint)),
		zap.String("requested_model", decision.RequestedModel),
		zap.String("resolved_model", decision.ResolvedModel),
		zap.String("route_mode", decision.Mode),
		zap.String("route_tier", decision.Tier),
		zap.String("route_reason", decision.Reason),
		zap.String("classifier_source", decision.ClassifierSource),
		zap.Int("complexity_score", decision.ComplexityScore),
		zap.Strings("signals", signals),
		zap.Bool("sticky_hit", decision.StickyHit),
		zap.Bool("escalated", decision.Escalated),
		zap.Bool("health_avoided", decision.HealthAvoided),
		zap.Int64("duration_us", decision.Duration.Microseconds()),
	}
	if decision.HasEstSavedUSD {
		fields = append(fields, zap.Float64("est_saved_usd", decision.EstSavedUSD))
	}
	log.Info("tk.auto_routing.decision", fields...)
}
