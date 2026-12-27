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
		ModelAdmitted:  resolver.AutoRouteModelAdmitterForRequest(ctx, apiKey, shape, requestPath, body, forcedPlatform),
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

// isTKImplicitAutoRouteEligible reports whether a non-virtual-model request on an
// API key configured with auto_route_mode ("auto", "auto-code", "auto-quality", "auto-eco")
// should be routed through Autopilot. Non-text shapes, non-text/media models riding
// /v1/chat/completions (e.g. gemini-*-image, nano-banana, gpt-image-1, embeddings),
// specialized /responses subpaths (/compact, /input_tokens), inline compaction triggers,
// and stateful previous_response_id continuations always pass through untouched.
func isTKImplicitAutoRouteEligible(shape service.UniversalShape, requestPath string, originalModel string, body []byte) bool {
	if len(body) == 0 {
		return false
	}
	if shape != service.ShapeOpenAIChat && shape != service.ShapeAnthropicMessages && shape != service.ShapeAnthropicCountTokens {
		return false
	}
	if service.IsTKNonTextOrMediaModel(originalModel) {
		return false
	}
	trimmedPath := strings.TrimRight(strings.ToLower(strings.TrimSpace(requestPath)), "/")
	return !isTKResponsesExcludedRequest(trimmedPath, body)
}

func isTKResponsesExcludedRequest(trimmedPath string, body []byte) bool {
	const marker = "/responses"
	idx := strings.Index(trimmedPath, marker)
	if idx < 0 {
		return false
	}
	if trimmedPath[idx+len(marker):] != "" {
		return true
	}
	if service.HasCompactionTriggerInInput(body) {
		return true
	}
	return strings.TrimSpace(gjson.GetBytes(body, "previous_response_id").String()) != ""
}

// maybeApplyTKKeyAutoRoute applies per-API-key default Autopilot routing when
// apiKey.AutoRouteMode is configured (e.g., for Codeg / Claude Code / Codex clients
// that send a static default concrete model). Unlike explicit "tokenkey/auto*" model
// requests, implicit key-bound routing is strictly FAIL-OPEN: if Autopilot is
// disabled, not allowlisted for this caller, or cannot resolve/rewrite a model,
// the request transparently continues with the client's original model and body.
func maybeApplyTKKeyAutoRoute(
	c *gin.Context,
	apiKey *service.APIKey,
	resolver *service.UniversalRoutingResolver,
	shape service.UniversalShape,
	requestPath string,
	virtualModel string,
	originalModel string,
	body []byte,
) ([]byte, string) {
	if c == nil || c.Request == nil || apiKey == nil || resolver == nil || !service.IsTKAutoRouteModel(virtualModel) {
		return body, originalModel
	}
	if !isTKImplicitAutoRouteEligible(shape, requestPath, originalModel, body) {
		return body, originalModel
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
	input := service.TKAutoRouteInput{
		UserID:         userID,
		APIKeyID:       apiKey.ID,
		GroupID:        apiKey.GroupID,
		Endpoint:       requestPath,
		RequestedModel: virtualModel,
		UserAgent:      c.GetHeader("User-Agent"),
		IsClaudeCode:   service.IsClaudeCodeClient(ctx),
		SessionKey:     resolver.AutoRouteSessionHash(c, apiKey, shape, body),
		Body:           body,
		ModelAdmitted:  resolver.AutoRouteModelAdmitterForRequest(ctx, apiKey, shape, requestPath, body, forcedPlatform),
	}

	decision, err := resolver.ResolveAutoRoute(ctx, input)
	if err != nil || decision == nil || strings.TrimSpace(decision.ResolvedModel) == "" {
		return body, originalModel
	}

	rewritten, setErr := rewriteTKAutoRouteJSONModel(body, decision.ResolvedModel)
	if setErr != nil {
		return body, originalModel
	}

	decision.Signals = append(decision.Signals, "key_auto_route_mode:"+strings.TrimSpace(apiKey.AutoRouteMode))
	if trimmedOrig := strings.TrimSpace(originalModel); trimmedOrig != "" {
		decision.Signals = append(decision.Signals, "client_model:"+trimmedOrig)
	}

	c.Request.Body = io.NopCloser(bytes.NewReader(rewritten))
	c.Request.ContentLength = int64(len(rewritten))
	c.Request.Header.Del("Content-Encoding")
	c.Request.Header.Del("Content-Length")

	nextCtx := service.WithTKAutoRouteDecision(ctx, decision)
	c.Request = c.Request.WithContext(nextCtx)

	applyTKAutoRouteHeaders(c, decision)
	emitTKAutoRouteDecisionLog(logger.FromContext(nextCtx), c, apiKey, userID, requestPath, decision)

	return rewritten, decision.ResolvedModel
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
	updated, err := sjson.SetBytes(rewritten, "model", resolvedModel)
	if err != nil {
		return nil, err
	}
	// Strip non-default temperature when Autopilot routes to an adaptive-thinking
	// or reasoning model that rejects temperature != 1.0 (e.g. OpenCode/Cline temperature=0).
	if service.IsTKSamplingParamsRestrictedModel(resolvedModel) {
		if temp := gjson.GetBytes(updated, "temperature"); temp.Exists() && temp.Type == gjson.Number && temp.Float() != 1.0 {
			if cleaned, delErr := sjson.DeleteBytes(updated, "temperature"); delErr == nil {
				updated = cleaned
			}
		}
	}
	return updated, nil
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
	if decision.ClientHarness != "" {
		c.Header(service.TKAutoRouteHeaderClientHarness, decision.ClientHarness)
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
