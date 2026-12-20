package middleware

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"mime"
	"mime/multipart"
	"net/http"
	"strings"

	"github.com/tidwall/gjson"

	"github.com/Wei-Shaw/sub2api/internal/pkg/ctxkey"
	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
	pkghttputil "github.com/Wei-Shaw/sub2api/internal/pkg/httputil"
	"github.com/Wei-Shaw/sub2api/internal/pkg/logger"
	"github.com/Wei-Shaw/sub2api/internal/service"

	"github.com/gin-gonic/gin"
	"go.uber.org/zap"
)

// The lightweight peek is bounded; candidate preparation decodes through the
// execution owner's body-size limits before planning a request.
const universalPeekMaxCompressedBytes = 256 << 10

// MaybeResolveUniversal retains its historical entry name while preparing the
// shared candidate state for both Direct and Universal inference requests.
// The selected group is a billing origin; execution follows the actual account.
// Explicit ForcePlatform restrictions remain authorization constraints.
// A true return means a protocol-shaped error was written and the request aborted.
func MaybeResolveUniversal(c *gin.Context, apiKey *service.APIKey, resolver *service.UniversalRoutingResolver) bool {
	if c != nil && c.Request != nil {
		defer service.FinishImageIngress(c.Request.Context())
		if version := c.GetHeader("anthropic-version"); version != "" {
			c.Request = c.Request.WithContext(context.WithValue(c.Request.Context(), ctxkey.AnthropicVersion, version))
		}
	}
	if resolver == nil || apiKey == nil || (!apiKey.IsUniversal() && !resolver.CandidateSchedulingEnabled() && !resolver.HasAutoRouter()) {
		return false
	}
	ctx := service.WithCandidateIdentity(c.Request.Context(), apiKey.UserID, apiKey.ID)
	if apiKey.IsUniversal() {
		ctx = service.WithUniversalKeyRouting(ctx)
	}
	c.Request = c.Request.WithContext(ctx)
	if deferUniversalWebSocketBilling(c, apiKey) {
		return false
	}

	fullPath := c.FullPath()
	if fullPath == "" && c.Request != nil && c.Request.URL != nil {
		fullPath = c.Request.URL.Path
	}
	method := http.MethodGet
	requestPath := fullPath
	if c.Request != nil {
		method = c.Request.Method
		if c.Request.URL != nil {
			requestPath = c.Request.URL.Path
		}
	}
	if isTokenKeyVideoTaskRead(method, requestPath) ||
		(method == http.MethodDelete && isTokenKeyVideoTaskRead(http.MethodGet, requestPath)) {
		// A vt_ poll is a read of an existing registry-owned resource, not a new
		// scheduling decision. VideoFetch authorizes the user and consumes the
		// submit-time pinned upstream route.
		return false
	}

	shape := service.UniversalShapeForRequest(fullPath, method)
	if shape == service.ShapeSkip {
		// 元数据端点（/v1/models、/v1beta/models GET 等）：不解析后端组，让全能 key
		// 以无分组继续（RequireGroupAssignment 已放行 universal key；handler 回落默认）。
		return false
	}
	if !apiKey.IsUniversal() && !resolver.CandidateSchedulingEnabled() {
		if !service.IsTKAutoRouteModel(peekUniversalModel(c, shape)) && apiKey.EffectiveAutoRouteVirtualModel() == "" {
			return false
		}
	}

	forcedPlatform := ""
	if c.Request != nil {
		if v, ok := c.Request.Context().Value(ctxkey.ForcePlatform).(string); ok {
			forcedPlatform = strings.TrimSpace(v)
		}
	}

	finishRoutingTiming := observeIngressRouting(c)
	defer finishRoutingTiming()

	raw, readErr := readAndRestoreUniversalBody(c)
	if readErr != nil {
		writeUniversalBodyReadError(c, shape, readErr, "read", -1)
		return true
	}
	model := peekUniversalModel(c, shape)
	decodedBody := raw
	if raw != nil {
		// Decode with the execution owner's size limits, on a request copy so raw
		// bytes and Content-Encoding remain intact for downstream handlers.
		copyRequest := c.Request.Clone(c.Request.Context())
		copyRequest.Body = io.NopCloser(bytes.NewReader(raw))
		body, decodeErr := pkghttputil.ReadRequestBodyWithPrealloc(copyRequest)
		if decodeErr != nil {
			writeUniversalBodyReadError(c, shape, decodeErr, "decode", len(raw))
			return true
		}
		if shape == service.ShapeOpenAIChat {
			inputBytes := len(body)
			body, decodeErr = pkghttputil.NormalizeLenientJSONRequestBodyForRequest(c.Request, body, 0)
			if decodeErr != nil {
				writeUniversalBodyReadError(c, shape, decodeErr, "normalize", inputBytes)
				return true
			}
			// TK: chat completions must drop the Claude Code "[1m]" alias before
			// candidate evaluation. Kiro's catalog matches the bare id only;
			// leaving the suffix here admits TokenSea and excludes Kiro even
			// though the upstream request is the same bare model.
			if stripped, _, ok := service.TkStripContextWindowAliasJSONModel(body); ok {
				body = stripped
				c.Request.Body = io.NopCloser(bytes.NewReader(body))
				c.Request.ContentLength = int64(len(body))
				c.Request.Header.Del("Content-Encoding")
				c.Request.Header.Del("Content-Length")
			}
		}
		if shape == service.ShapeSeedance {
			if rewritten, resolved, changed := service.ApplySeedanceClientAlias(body, model); changed {
				body, model = rewritten, resolved
				c.Request.Body = io.NopCloser(bytes.NewReader(body))
				c.Request.ContentLength = int64(len(body))
				c.Request.Header.Del("Content-Encoding")
				c.Request.Header.Del("Content-Length")
			}
		}
		if shape == service.ShapeAnthropicMessages || shape == service.ShapeAnthropicCountTokens {
			parsed, parseErr := service.ParseGatewayRequest(service.NewRequestBodyRef(body), service.PlatformAnthropic)
			if parseErr == nil {
				rewritten := body
				// TK: the Claude Code "[1m]" context-window alias must go before
				// candidate evaluation, for the same reason as the direct-key handler
				// throat: a bracketed id fails the per-account support predicate
				// (claude-code #60913). Runs first so bare-family resolution below
				// sees a clean id.
				if stripped, bare := service.TkStripContextWindowAliasAtIngress(forcedPlatform, parsed); bare != "" {
					rewritten = stripped
				}
				if normalized, resolved := service.TkApplyBareModelAlias(forcedPlatform, parsed); resolved != "" {
					rewritten = normalized
				}
				if !bytes.Equal(rewritten, body) {
					body = rewritten
					// Planning and forwarding consume the same alias rewrite, including
					// compressed requests. This is independent of group model policy.
					c.Request.Body = io.NopCloser(bytes.NewReader(body))
					c.Request.ContentLength = int64(len(body))
					c.Request.Header.Del("Content-Encoding")
					c.Request.Header.Del("Content-Length")
				}
			}
		}
		if shape != service.ShapeGemini && shape != service.ShapeOpenAIImagesEdit {
			// The peeked model is not reused here: alias rewrite and lenient
			// normalization may have changed the decoded document. gjson reads
			// the top-level field without building a tree of messages.
			if decodedModel := universalJSONModel(body); decodedModel != "" {
				model = decodedModel
			}
		}
		if service.IsTKAutoRouteModel(model) {
			rewrittenBody, resolvedModel, aborted := maybeApplyTKAutoRoute(c, apiKey, resolver, shape, requestPath, model, body)
			if aborted {
				return true
			}
			body = rewrittenBody
			model = resolvedModel
		} else if virtualModel := apiKey.EffectiveAutoRouteVirtualModel(); virtualModel != "" && isTKImplicitAutoRouteEligible(shape, requestPath, model, body) {
			body, model = maybeApplyTKKeyAutoRoute(c, apiKey, resolver, shape, requestPath, virtualModel, model, body)
		}
		ctx := resolver.WithRequest(c.Request.Context(), shape, requestPath, model, body)
		c.Request = c.Request.WithContext(ctx)
		decodedBody = body
	} else if service.IsTKAutoRouteModel(model) {
		_, _, aborted := maybeApplyTKAutoRoute(c, apiKey, resolver, shape, requestPath, model, nil)
		if aborted {
			return true
		}
	}
	reqLog := universalRoutingLogger(c, apiKey, shape, model, forcedPlatform)

	var backing *service.Group
	var err error
	if model == "" && (shape == service.ShapeOpenAIImages || shape == service.ShapeOpenAIImagesEdit) {
		model = service.DefaultOpenAIImagesModel
	}
	// Peeked model must land in Ops context before any abort: universal capacity
	// 429s never reach handlers that call setOpsRequestModelAndBody, and without
	// this field ops_error_logs.model / terminal-outcome model stay empty.
	service.SetOpsRequestModel(c, model)
	annotateUniversalOpsPlatformHint(c, shape, forcedPlatform)
	if model != "" {
		// Rebind logger after defaulting images model so request_model is accurate.
		reqLog = universalRoutingLogger(c, apiKey, shape, model, forcedPlatform)
	}
	if apiKey.ModelAllowlistEnabled() && model != "" && !service.IsTKAutoRouteModel(model) && !apiKey.ModelAllowlist.Allows(model) {
		service.MarkOpsClientBusinessLimited(c, service.OpsClientBusinessLimitedReasonLocalModelConfiguration)
		MarkIngressRejected(c, IngressRejectModelNotAllowed)
		groupModelAllowlistErrorWriter(c)(c, service.TkUnsupportedModelStatus, fmt.Sprintf("Model %q is not allowed for this API key", model))
		c.Abort()
		return true
	}

	if resolver.CandidateSchedulingEnabled() && model != "" {
		var candidate *service.CandidateRequest
		candidate, err = resolver.PrepareCandidateIngress(c, apiKey, shape, requestPath, model, decodedBody, forcedPlatform)
		if err == nil && candidate != nil {
			observeCandidateBinding(c, candidate)
			backing = apiKey.Group
		}
	} else if apiKey.IsUniversal() {
		backing, err = resolver.Resolve(c.Request.Context(), apiKey, shape, model, forcedPlatform)
	} else {
		return false
	}
	if err != nil {
		// Strict AG options must not reject a request that an existing Images
		// provider can serve. Explain invalid options only when no path bound.
		if service.UsesGeminiImagesAdapter(shape, model) {
			if _, _, parameterErr := service.PrepareGeminiImagesRequest(decodedBody); parameterErr != nil {
				c.AbortWithStatusJSON(http.StatusBadRequest, gin.H{"error": gin.H{"type": "invalid_request_error", "message": parameterErr.Error()}})
				return true
			}
		}
		// 区分“真没有被授权的组”(403,业务语义) 与跨度加载失败等内部错误(500,可重试):
		// 后者不该被伪装成“该模型不在你的套餐内”。
		if IsClientClosedRequestError(c, err) {
			writeUniversalClientClosedRequest(c, shape)
		} else if errors.Is(err, service.ErrCandidateContinuationUnavailable) {
			writeCandidateContinuationError(c, shape)
		} else if errors.Is(err, service.ErrUniversalUnsupportedModel) {
			reqLog.Warn("universal_routing.unsupported_model")
			writeUniversalRoutingUnsupportedModelError(c, shape, model)
		} else if errors.Is(err, service.ErrUniversalUnsupportedRequest) {
			reqLog.Warn("universal_routing.unsupported_request")
			writeUniversalRoutingUnsupportedRequestError(c, shape, model)
		} else if errors.Is(err, service.ErrUnsupportedInputModality) {
			reqLog.Warn("universal_routing.unsupported_input_modality")
			writeUniversalRoutingUnsupportedInputModalityError(c, shape, model, err)
		} else if errors.Is(err, service.ErrUniversalNoEntitledGroup) {
			reqLog.Warn("universal_routing.no_entitled_group")
			writeUniversalRoutingError(c, shape, model)
		} else if errors.Is(err, service.ErrUniversalCapacityUnavailable) {
			fields := make([]zap.Field, 0, 5)
			if diag := service.CandidateCapacityDiagFromError(err); diag != nil {
				fields = append(fields,
					zap.Int("account_total", diag.AccountTotal),
					zap.Int("supported", diag.Supported),
					zap.Int("ready", diag.Ready),
				)
				if summary := diag.RejectSummary(); summary != "" {
					fields = append(fields, zap.String("reject_reasons", summary))
				}
			}
			reqLog.Warn("universal_routing.capacity_unavailable", fields...)
			service.MarkOpsRoutingCapacityLimited(c)
			applyUniversalCapacityPlatformHint(c, err)
			writeUniversalRoutingCapacityError(c, shape, err)
		} else if errors.Is(err, service.ErrProtocolCapabilityUnknown) || errors.Is(err, service.ErrProtocolRouteUnavailable) {
			// Defense in depth: selection/eligibility should already classify
			// these. Unknown capability and a route miss with no supported
			// account are both a client 400, not a busy pool.
			reqLog.Warn("universal_routing.protocol_route_unavailable", zap.Error(err))
			if detail := sanitizeMiddlewareInternalErrorDetail(err); detail != "" {
				c.Set(service.OpsInternalErrorDetailKey, detail)
			}
			writeUniversalRoutingUnsupportedRequestError(c, shape, model)
		} else if status := infraerrors.Code(err); status >= 400 && status < 500 {
			writeCandidateBillingError(c, shape, err)
		} else {
			reqLog.Error("universal_routing.resolve_failed", zap.Error(err))
			writeUniversalRoutingInternalError(c, shape, err)
		}
		c.Abort()
		return true
	}
	if backing == nil {
		return false
	}

	// apiKey 是每请求新建的结构（snapshotToAPIKey），替换组但保留 RoutingMode。
	apiKey.Group = backing
	apiKey.GroupID = &backing.ID
	reqLog.Info("universal_routing.resolved",
		zap.Int64("backing_group_id", backing.ID),
		zap.String("backing_group_name", backing.Name),
		zap.String("backing_platform", backing.Platform),
	)
	return false
}

// writeUniversalRoutingUnsupportedModelError delegates status and wire shape to
// the unsupported-model SSOT (404; docs/approved/unsupported-model-404-ssot.md).
func writeUniversalRoutingUnsupportedModelError(c *gin.Context, shape service.UniversalShape, model string) {
	service.MarkOpsClientBusinessLimited(c, service.OpsClientBusinessLimitedReasonUnsupportedModel)
	service.TkWriteUnsupportedModel(c, service.TkErrorWireForShape(shape), model)
}

func writeUniversalRoutingUnsupportedRequestError(c *gin.Context, shape service.UniversalShape, model string) {
	const status = http.StatusBadRequest
	message := service.TkUnsupportedRequestMessage(model)
	service.MarkOpsClientBusinessLimited(c, service.OpsClientBusinessLimitedReasonUnsupportedRequest)
	switch shape {
	case service.ShapeGemini:
		GoogleErrorWriter(c, status, message)
	case service.ShapeAnthropicMessages, service.ShapeAnthropicCountTokens:
		c.JSON(status, gin.H{"type": "error", "error": gin.H{
			"type": service.TkUnsupportedRequestErrType, "message": message,
		}})
	default:
		c.JSON(status, gin.H{"error": gin.H{
			"message": message,
			"type":    service.TkUnsupportedRequestErrType,
			"code":    service.TkUnsupportedRequestCode,
		}})
	}
}

func writeUniversalRoutingUnsupportedInputModalityError(c *gin.Context, shape service.UniversalShape, model string, err error) {
	const status = http.StatusBadRequest
	message := service.TkUnsupportedInputModalityMessage(model, service.UnsupportedInputModalityFromError(err))
	service.MarkOpsClientBusinessLimited(c, service.OpsClientBusinessLimitedReasonUnsupportedInputModality)
	switch shape {
	case service.ShapeGemini:
		GoogleErrorWriter(c, status, message)
	case service.ShapeAnthropicMessages, service.ShapeAnthropicCountTokens:
		c.JSON(status, gin.H{"type": "error", "error": gin.H{
			"type": service.TkUnsupportedInputModalityErrType, "message": message,
		}})
	default:
		c.JSON(status, gin.H{"error": gin.H{
			"message": message,
			"type":    service.TkUnsupportedInputModalityErrType,
			"code":    "unsupported_input_modality",
		}})
	}
}

func writeUniversalRoutingCapacityError(c *gin.Context, shape service.UniversalShape, err error) {
	const status = http.StatusTooManyRequests
	// Public copy and error.code stay provider-neutral (never expose internal
	// pool/account terms like "no_available_accounts" on the wire). The
	// OpenAI-compat branch uses type=api_error so nested TokenKey gateways still
	// distinguish empty-pool capacity from upstream rate_limit_error via
	// TkBodyLooksLikeGatewayCapacityBusy429, while internal ops keep full diag.
	detail := "No available accounts for this request. Please retry."
	if diag := service.CandidateCapacityDiagFromError(err); diag != nil {
		detail = fmt.Sprintf("%s account_total=%d supported=%d ready=%d", detail, diag.AccountTotal, diag.Supported, diag.Ready)
		if summary := diag.RejectSummary(); summary != "" {
			detail += " reject_reasons=" + summary
		}
	}
	service.TkAnnotateBusy429Ops(c, "rate_limit_error", detail)
	c.Header("Retry-After", service.NoAvailableAccountsRetryAfterSeconds)
	message := service.TkClientFacingBusy429Message
	switch shape {
	case service.ShapeGemini:
		GoogleErrorWriter(c, status, message)
	case service.ShapeAnthropicMessages, service.ShapeAnthropicCountTokens:
		AnthropicErrorWriter(c, status, message)
	default:
		c.JSON(status, gin.H{"error": gin.H{"message": message, "type": "api_error", "code": "rate_limit_exceeded"}})
	}
}

// annotateUniversalOpsPlatformHint sets ResolvedTargetPlatform when the ingress
// shape or ForcePlatform uniquely identifies a provider. OpenAI-compat shapes
// stay unset until a backing group binds or a capacity error carries a hint —
// /v1/chat/completions alone cannot name newapi vs openai vs anthropic.
func annotateUniversalOpsPlatformHint(c *gin.Context, shape service.UniversalShape, forcedPlatform string) {
	if c == nil || c.Request == nil {
		return
	}
	if _, ok := service.ResolvedTargetPlatformFromContext(c.Request.Context()); ok {
		return
	}
	platform := strings.TrimSpace(forcedPlatform)
	if platform == "" {
		switch shape {
		case service.ShapeGemini:
			platform = service.PlatformGemini
		case service.ShapeAnthropicMessages, service.ShapeAnthropicCountTokens:
			platform = service.PlatformAnthropic
		}
	}
	if platform == "" {
		return
	}
	c.Request = c.Request.WithContext(service.WithResolvedTargetPlatform(c.Request.Context(), platform))
}

func applyUniversalCapacityPlatformHint(c *gin.Context, err error) {
	if c == nil || c.Request == nil || err == nil {
		return
	}
	if _, ok := service.ResolvedTargetPlatformFromContext(c.Request.Context()); ok {
		return
	}
	var capErr *service.UniversalCapacityError
	if errors.As(err, &capErr) && strings.TrimSpace(capErr.Platform) != "" {
		c.Request = c.Request.WithContext(service.WithResolvedTargetPlatform(c.Request.Context(), strings.TrimSpace(capErr.Platform)))
	}
}

func universalRoutingLogger(c *gin.Context, apiKey *service.APIKey, shape service.UniversalShape, model, forcedPlatform string) *zap.Logger {
	base := logger.L()
	if c != nil && c.Request != nil {
		base = logger.FromContext(c.Request.Context())
	}

	fields := []zap.Field{
		zap.String("component", "middleware.universal_routing"),
		zap.String("universal_shape", universalShapeLabel(shape)),
		zap.String("request_model", strings.TrimSpace(model)),
		zap.String("forced_platform", strings.TrimSpace(forcedPlatform)),
	}
	if apiKey != nil {
		fields = append(fields,
			zap.Int64("api_key_id", apiKey.ID),
			zap.Int64("user_id", apiKey.UserID),
		)
	}
	return base.With(fields...)
}

func universalShapeLabel(shape service.UniversalShape) string {
	switch shape {
	case service.ShapeSkip:
		return "skip"
	case service.ShapeAnthropicMessages:
		return "anthropic_messages"
	case service.ShapeAnthropicCountTokens:
		return "anthropic_count_tokens"
	case service.ShapeOpenAIChat:
		return "openai"
	case service.ShapeOpenAIEmbeddings:
		return "openai_embeddings"
	case service.ShapeOpenAIImages:
		return "openai_images"
	case service.ShapeOpenAIImagesEdit:
		return "openai_images_edit"
	case service.ShapeOpenAIVideo:
		return "openai_video"
	case service.ShapeSeedance:
		return "seedance"
	case service.ShapeGemini:
		return "gemini"
	default:
		return "unknown"
	}
}

// peekUniversalModel reads the endpoint's model without consuming its body.
// Gemini names come from the URL; image edits may use multipart fields.
// Submitted video tasks retain their registry-owned route when polled.
func peekUniversalModel(c *gin.Context, shape service.UniversalShape) string {
	switch shape {
	case service.ShapeGemini:
		if ma := c.Param("modelAction"); ma != "" {
			return geminiModelFromAction(ma)
		}
		return c.Param("model")
	case service.ShapeOpenAIImagesEdit, service.ShapeOpenAIAudioTranscription:
		return peekImageEditModel(c)
	case service.ShapeOpenAIVideo:
		if c.Request != nil && strings.EqualFold(c.Request.Method, http.MethodPost) {
			return peekModelFromJSONBody(c) // submit：JSON body 含 model
		}
		return "" // poll（GET）：无 body、无需模型
	default:
		return peekModelFromJSONBody(c)
	}
}

// peekModelFromJSONBody 读取请求体、原样还原，再在副本上解码并提取顶层 "model"。
// 关键：还原的是“原始字节 + 原始头”，绝不改动 Content-Encoding/Length，使 handler 后续
// 调用 ReadRequestBodyWithPrealloc 的行为与本中间件未运行时完全一致。
func peekModelFromJSONBody(c *gin.Context) string {
	raw, err := readAndRestoreUniversalBody(c)
	if err != nil {
		return ""
	}
	return extractModelFromJSONBytes(c, raw)
}

// peekImageEditModel reads the model field for /v1/images/edits. Unlike generic
// JSON endpoints, image edits are commonly multipart. The complete bounded raw
// body is buffered; only the small "model" field is extracted from that buffer.
func peekImageEditModel(c *gin.Context) string {
	raw, err := readAndRestoreUniversalBody(c)
	if err != nil {
		return ""
	}
	if model := extractModelFromJSONBytes(c, raw); model != "" {
		return model
	}
	peekBytes := universalPeekBytes(c, raw)
	if len(peekBytes) == 0 {
		return ""
	}
	return extractMultipartModelField(c.GetHeader("Content-Type"), peekBytes)
}

// universalBodyReplay retains both complete bytes and a terminal read failure.
// A later peek must not turn a failed source into a successful truncated body.
type universalBodyReplay struct {
	raw     []byte
	reader  *bytes.Reader
	readErr error
	source  io.Closer
}

func (b *universalBodyReplay) Read(p []byte) (int, error) {
	if b.readErr != nil {
		return 0, b.readErr
	}
	return b.reader.Read(p)
}

func (b *universalBodyReplay) Close() error { return b.source.Close() }

func readAndRestoreUniversalBody(c *gin.Context) ([]byte, error) {
	if c.Request == nil || c.Request.Body == nil {
		return nil, nil
	}
	if body, ok := c.Request.Body.(*universalBodyReplay); ok {
		body.reader.Reset(body.raw)
		return body.raw, body.readErr
	}
	source := c.Request.Body
	raw, err := io.ReadAll(source) // Bounded by the ingress MaxBytesReader.
	if err != nil {
		raw = nil
	}
	c.Request.Body = &universalBodyReplay{raw: raw, reader: bytes.NewReader(raw), readErr: err, source: source}
	return raw, err
}

func writeUniversalBodyReadError(c *gin.Context, shape service.UniversalShape, err error, stage string, inputBytes int) {
	status, message := http.StatusBadRequest, "Failed to read request body"
	var tooLarge *http.MaxBytesError
	if errors.As(err, &tooLarge) {
		status = http.StatusRequestEntityTooLarge
		message = fmt.Sprintf("Request body too large (stage=%s, limit_bytes=%d)", stage, tooLarge.Limit)
		logger.FromContext(c.Request.Context()).Info("gateway request body limit exceeded",
			zap.String("stage", stage), zap.Int64("limit_bytes", tooLarge.Limit),
			zap.Int("stage_input_bytes", inputBytes), zap.Int64("content_length", c.Request.ContentLength))
	} else if IsClientClosedRequestError(c, err) {
		writeUniversalClientClosedRequest(c, shape)
		return
	}
	writeUniversalRequestError(c, shape, status, message)
}

func writeUniversalClientClosedRequest(c *gin.Context, shape service.UniversalShape) {
	service.MarkOpsClientClosedRequest(c)
	writeUniversalRequestError(c, shape, StatusClientClosedRequest, "context canceled")
}

func writeUniversalRequestError(c *gin.Context, shape service.UniversalShape, status int, message string) {
	switch shape {
	case service.ShapeGemini:
		GoogleErrorWriter(c, status, message)
	case service.ShapeAnthropicMessages, service.ShapeAnthropicCountTokens:
		errorType := "invalid_request_error"
		if status == http.StatusRequestEntityTooLarge {
			errorType = "request_too_large"
		}
		c.JSON(status, gin.H{"type": "error", "error": gin.H{"type": errorType, "message": message}})
	default:
		c.JSON(status, gin.H{"error": gin.H{"message": message, "type": "invalid_request_error"}})
	}
	c.Abort()
}

func extractModelFromJSONBytes(c *gin.Context, raw []byte) string {
	peekBytes := universalPeekBytes(c, raw)
	if len(peekBytes) == 0 {
		return ""
	}
	return universalJSONModel(peekBytes)
}

// universalJSONModel reads a top-level model string. Exact "model" stops at
// the first match so a leading field does not walk the message array. A
// missing exact key falls back to a case-insensitive last value, which is
// what encoding/json used to bind for "Model".
func universalJSONModel(body []byte) string {
	if len(body) == 0 {
		return ""
	}
	exact := gjson.GetBytes(body, "model")
	if exact.Type == gjson.String {
		if value := strings.TrimSpace(exact.String()); value != "" {
			return value
		}
	}
	var last string
	gjson.ParseBytes(body).ForEach(func(key, value gjson.Result) bool {
		if value.Type != gjson.String || !strings.EqualFold(key.Str, "model") {
			return true
		}
		if trimmed := strings.TrimSpace(value.String()); trimmed != "" {
			last = trimmed
		}
		return true
	})
	return last
}

func universalPeekBytes(c *gin.Context, raw []byte) []byte {
	peekBytes := raw
	if enc := strings.ToLower(strings.TrimSpace(c.GetHeader("Content-Encoding"))); enc != "" && enc != "identity" {
		// This bounded peek leaves the complete raw replay intact. Candidate
		// preparation uses the execution decoder for the authoritative payload.
		if len(raw) > universalPeekMaxCompressedBytes {
			return nil
		}
		if decoded, derr := pkghttputil.DecodeContentEncodedBody(enc, raw); derr == nil {
			peekBytes = decoded
		}
	}
	return peekBytes
}

const universalMultipartModelMaxBytes = 8 << 10

func extractMultipartModelField(contentType string, raw []byte) string {
	mediaType, params, err := mime.ParseMediaType(strings.TrimSpace(contentType))
	if err != nil || !strings.EqualFold(mediaType, "multipart/form-data") {
		return ""
	}
	boundary := strings.TrimSpace(params["boundary"])
	if boundary == "" {
		return ""
	}
	reader := multipart.NewReader(bytes.NewReader(raw), boundary)
	for {
		part, err := reader.NextPart()
		if err == io.EOF {
			return ""
		}
		if err != nil {
			return ""
		}
		if strings.TrimSpace(part.FormName()) != "model" {
			_ = part.Close()
			continue
		}
		data, readErr := io.ReadAll(io.LimitReader(part, universalMultipartModelMaxBytes+1))
		_ = part.Close()
		if readErr != nil || len(data) > universalMultipartModelMaxBytes {
			return ""
		}
		return strings.TrimSpace(string(data))
	}
}

// geminiModelFromAction 从 "{model}:{action}"（或纯 "{model}"）里取模型名。
func geminiModelFromAction(modelAction string) string {
	s := strings.TrimPrefix(modelAction, "/")
	if i := strings.LastIndex(s, ":"); i >= 0 {
		s = s[:i]
	}
	return s
}

// writeUniversalRoutingError 按入口协议形状写出“该模型/平台不在你的套餐内”的 403。
func writeUniversalRoutingError(c *gin.Context, shape service.UniversalShape, model string) {
	const status = http.StatusForbidden
	msg := "No platform in your plan can serve this request."
	if model != "" {
		msg = "No platform in your plan can serve model \"" + model + "\"."
	}
	service.MarkOpsClientPolicyDenied(c, service.OpsClientPolicyDeniedReasonAPIKeyGroupUnassigned)

	switch shape {
	case service.ShapeGemini:
		GoogleErrorWriter(c, status, msg)
	case service.ShapeAnthropicMessages, service.ShapeAnthropicCountTokens:
		AnthropicErrorWriter(c, status, msg)
	default:
		// OpenAI 形状（chat/responses/embeddings/images/video）
		c.JSON(status, gin.H{
			"error": gin.H{
				"message": msg,
				"type":    "invalid_request_error",
				"code":    "universal_no_entitled_group",
			},
		})
	}
}

// writeUniversalRoutingInternalError 按入口协议形状写出 500：跨度加载/内部失败,而非授权问题。
// 区别于 writeUniversalRoutingError(403),避免把可重试的服务端错误伪装成“不在你的套餐内”。
func writeUniversalRoutingInternalError(c *gin.Context, shape service.UniversalShape, internalErr error) {
	const status = http.StatusInternalServerError
	const msg = "Failed to prepare authorized candidates for this request. Please retry."
	c.Set(service.OpsRoutingInternalErrorKey, true)
	if detail := sanitizeMiddlewareInternalErrorDetail(internalErr); detail != "" {
		c.Set(service.OpsInternalErrorDetailKey, detail)
	}
	switch shape {
	case service.ShapeGemini:
		GoogleErrorWriter(c, status, msg)
	case service.ShapeAnthropicMessages, service.ShapeAnthropicCountTokens:
		c.JSON(status, gin.H{
			"type":  "error",
			"error": gin.H{"type": "api_error", "code": "universal_routing_internal_error", "message": msg},
		})
	default:
		c.JSON(status, gin.H{
			"error": gin.H{
				"message": msg,
				"type":    "api_error",
				"code":    "universal_routing_internal_error",
			},
		})
	}
}
