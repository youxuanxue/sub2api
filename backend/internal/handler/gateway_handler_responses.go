package handler

import (
	"context"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"

	middleware2 "github.com/Wei-Shaw/sub2api/internal/server/middleware"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
	"github.com/tidwall/gjson"
	"go.uber.org/zap"
)

// Responses handles POST /v1/responses for groups served by GatewayService.
// Account selection and protocolrouter choose the upstream protocol.
func (h *GatewayHandler) Responses(c *gin.Context) {
	streamStarted := false

	requestStart := time.Now()

	apiKey, ok := middleware2.GetAPIKeyFromContext(c)
	if !ok {
		h.responsesErrorResponse(c, http.StatusUnauthorized, "authentication_error", "Invalid API key")
		return
	}

	subject, ok := middleware2.GetAuthSubjectFromContext(c)
	if !ok {
		h.responsesErrorResponse(c, http.StatusInternalServerError, "api_error", "User context not found")
		return
	}
	reqLog := requestLogger(
		c,
		"handler.gateway.responses",
		zap.Int64("user_id", subject.UserID),
		zap.Int64("api_key_id", apiKey.ID),
		zap.Any("group_id", apiKey.GroupID),
	)

	// Read request body
	body, err := readLenientJSONRequestBodyWithPrealloc(c.Request, h.cfg)
	if err != nil {
		if handleRequestBodyReadError(c, reqLog, err) {
			return
		}
		writeReadRequestBodyError(c, err, h.responsesErrorResponse)
		return
	}

	if len(body) == 0 {
		h.responsesErrorResponse(c, http.StatusBadRequest, "invalid_request_error", "Request body is empty")
		return
	}

	setOpsRequestContext(c, "", false)

	// Validate JSON
	if !gjson.ValidBytes(body) {
		logRequestBodyParseFailure(reqLog, body, nil)
		h.responsesErrorResponse(c, http.StatusBadRequest, "invalid_request_error", "Failed to parse request body")
		return
	}
	if msg := service.ResponsesUnsupportedVideoPartMessage(body); msg != "" {
		h.responsesErrorResponse(c, http.StatusBadRequest, "invalid_request_error", msg)
		return
	}

	// Extract model and stream using gjson (like OpenAI handler)
	modelResult := gjson.GetBytes(body, "model")
	if !modelResult.Exists() || modelResult.Type != gjson.String || modelResult.String() == "" {
		h.responsesErrorResponse(c, http.StatusBadRequest, "invalid_request_error", "model is required")
		return
	}
	reqModel := modelResult.String()
	bindRequestedReasoningEffort(c, body, reqModel)
	ensureCompositeTargetPlatform(c, apiKey, reqModel)
	if !compositeTargetPlatformResolved(c, apiKey, reqModel) {
		h.responsesErrorResponse(c, http.StatusBadRequest, "invalid_request_error", "Model is not supported by composite groups")
		return
	}
	if rejectSystemOneOnlyPlatform(c, apiKey, h.responsesErrorResponse) {
		return
	}
	if cappedBody, changed, err := applyOpenAIReasoningEffortPolicyForRequest(c, apiKey, body); err != nil {
		respondOpenAIReasoningEffortPolicyError(c, err, h.responsesErrorResponse)
		return
	} else if changed {
		body = cappedBody
	}
	reqStream, ok := parseOpenAICompatibleStream(body)
	if !ok {
		h.responsesErrorResponse(c, http.StatusBadRequest, "invalid_request_error", invalidStreamFieldTypeMessage)
		return
	}
	reqLog = reqLog.With(zap.String("model", reqModel), zap.Bool("stream", reqStream))

	setOpsRequestModelAndBody(c, reqModel, reqStream, body)
	setOpsEndpointContext(c, "", int16(service.RequestTypeFromLegacy(reqStream, false)))
	requestCtx := c.Request.Context()
	// 定价上下文无条件装配：/v1/responses 是 token 计费端点，声明生图工具的
	// 混合请求同样按 token 计费（外加图片部分），其 token 利润保护不因请求体
	// 里的任何工具声明（含 Codex 被动 image_gen namespace）而关闭。生图意图
	// 仅用于能力路由与图片计费；独立图片/视频端点才在利润门范围之外。
	requestCtx, pricingAt := service.WithGatewayTokenRequestPricing(requestCtx)
	// body 已在本函数开头用 gjson.ValidBytes 校验过，之后只经过 sjson 改写
	// （applyOpenAIReasoningEffortPolicyForRequest），合法性保持，因此走跳过校验的
	// 变体，避免对同一份字节再全量校验一次。
	if service.IsImageGenerationIntentForPlatformValidated("/v1/responses", reqModel, body, openAICompatibleRequestPlatform(c.Request.Context(), apiKey)) {
		requestCtx = service.WithOpenAIImageGenerationIntent(requestCtx)
	}
	c.Request = c.Request.WithContext(requestCtx)
	// Admitted candidates own execution guards. Without candidate admission,
	// retain the legacy ForcePlatform/resolved/group precedence.
	platform := service.QuotaPlatform(requestCtx, apiKey)
	if executionPlatform, admitted := service.CandidateExecutionPlatform(requestCtx); admitted {
		platform = executionPlatform
	}

	// TK: pre-flight body-size guard (see gateway_handler_tk_body_guard.go).
	if h.cfg != nil {
		if reject, msg := TkEvalBodyGuard(reqLog, h.cfg.Gateway.UpstreamBodyGuards, platform, reqModel, len(body)); reject {
			h.responsesErrorResponse(c, http.StatusRequestEntityTooLarge, "invalid_request_error", msg)
			return
		}
	}

	if h.tkWriteDeprecatedAnthropicModelAtIngress(c, reqModel, reqLog) {
		return
	}
	if platform == service.PlatformAnthropic && h.tkWriteUnsupportedAnthropicModelAtIngress(c, reqModel, reqStream, reqLog) {
		return
	}

	// 解析渠道级模型映射
	channelMapping, _ := h.gatewayService.ResolveChannelMappingAndRestrict(requestCtx, apiKey.GroupID, reqModel)

	// Claude Code only restriction:
	// /v1/responses is never a Claude Code endpoint.
	// TK: when a CC-only group declares a valid fallback_group_id, route non-CC
	// OpenAI-compat traffic to that fallback group instead of hard-403'ing.
	if apiKey.Group != nil && apiKey.Group.ClaudeCodeOnly {
		writeForbidden := func() {
			h.responsesErrorResponse(c, http.StatusForbidden, "permission_error", tkCCOnlyForbiddenMessage)
		}
		writeBillingError := func(status int, code, message string) {
			h.responsesErrorResponse(c, status, code, message)
		}
		fallbackAPIKey, handled := h.tkResolveCCOnlyFallback(c, apiKey, reqLog, writeForbidden, writeBillingError)
		if handled {
			return
		}
		apiKey = fallbackAPIKey
		channelMapping, _ = h.gatewayService.ResolveChannelMappingAndRestrict(requestCtx, apiKey.GroupID, reqModel)
	}
	if geminiImageGenerationRejected(c, apiKey, nil, reqModel, channelMapping.MappedModel) {
		h.responsesErrorResponse(c, http.StatusBadRequest, "invalid_request_error", service.ImageGenerationPermissionMessage())
		return
	}

	if decision := h.checkSecurityAudit(c, reqLog, apiKey, subject, service.ContentModerationProtocolOpenAIResponses, reqModel, body); decision != nil && !decision.AllowNextStage {
		h.responsesSecurityAuditError(c, decision)
		return
	}

	// Error passthrough binding
	if h.errorPassthroughService != nil {
		service.BindErrorPassthroughService(c, h.errorPassthroughService)
	}

	subscription, _ := middleware2.GetSubscriptionFromContext(c)

	service.SetOpsLatencyMs(c, service.OpsAuthLatencyMsKey, time.Since(requestStart).Milliseconds())

	userReleaseFunc, err := h.concurrencyHelper.AcquireUserSlotWithWait(c, subject.UserID, subject.Concurrency, reqStream, &streamStarted)
	if err != nil {
		reqLog.Warn("gateway.responses.user_slot_acquire_failed", zap.Error(err))
		h.handleConcurrencyError(c, err, "user", streamStarted)
		return
	}
	userReleaseFunc = wrapReleaseOnDone(c.Request.Context(), userReleaseFunc)
	if userReleaseFunc != nil {
		defer userReleaseFunc()
	}

	// 2. Re-check billing
	if err := h.billingCacheService.CheckBillingEligibility(requestCtx, apiKey.User, apiKey, apiKey.Group, subscription, service.QuotaPlatform(requestCtx, apiKey)); err != nil {
		reqLog.Info("gateway.responses.billing_check_failed", zap.Error(err))
		status, code, message, retryAfter := billingErrorDetails(err)
		if retryAfter > 0 {
			c.Header("Retry-After", strconv.Itoa(retryAfter))
		}
		h.responsesErrorResponse(c, status, code, message)
		return
	}

	// 余额模式在途预留：防止并发请求在预检时看到同一份余额而集体透支。
	inflightRelease, err := reserveInflightBalance(c, h.billingCacheService, h.gatewayService, apiKey, subscription, tokenInflightEstimate(reqModel, body))
	if err != nil {
		reqLog.Info("gateway.responses.inflight_reservation_rejected", zap.Error(err))
		status, code, message, retryAfter := billingErrorDetails(err)
		if retryAfter > 0 {
			c.Header("Retry-After", strconv.Itoa(retryAfter))
		}
		h.responsesErrorResponse(c, status, code, message)
		return
	}
	defer inflightRelease()
	requestCtx = c.Request.Context()

	// Parse request for session hash
	// body 已在本函数开头用 gjson.ValidBytes 校验过，之后只经过 sjson 改写
	// （applyOpenAIReasoningEffortPolicyForRequest），合法性保持，因此跳过重复校验。
	bodyRef := service.NewRequestBodyRef(body)
	parsedReq, _ := service.ParseGatewayRequestValidated(bodyRef, "responses")
	if parsedReq == nil {
		parsedReq = &service.ParsedRequest{Model: reqModel, Stream: reqStream, Body: bodyRef}
	}
	requestCtx = service.WithThinkingEnabled(
		requestCtx, parsedReq.ThinkingEnabled, h.metadataBridgeEnabled(),
	)
	// TK: canonical Responses request + WithProtocolRouting — see gateway_handler_tk_responses_execute.go
	var attachErr error
	requestCtx, attachErr = h.tkAttachResponsesProtocolRouting(requestCtx, reqModel, reqStream, body)
	if attachErr != nil {
		h.responsesErrorResponse(c, http.StatusBadRequest, "invalid_request_error", "Failed to parse request body")
		return
	}
	c.Request = c.Request.WithContext(requestCtx)
	TkPrepareParsedRequestSessionInputs(c, apiKey, parsedReq)
	sessionHash := h.gatewayService.GenerateSessionHash(parsedReq)
	groupPlatform := ""
	if apiKey.Group != nil {
		groupPlatform = apiKey.Group.Platform
	}
	// TK: Gemini session prefix — see gateway_handler_tk_responses_execute.go
	selectionSessionHash, groupUsesGeminiCompat := tkResponsesSelectionSessionHash(sessionHash, groupPlatform, reqModel)

	// 3. Account selection + failover loop
	fs := NewFailoverState(h.maxAccountSwitches, false)
	if groupUsesGeminiCompat {
		fs = NewFailoverState(h.maxAccountSwitchesGemini, false)
	}
	// CF sticky release uses sessionHash; consume the same key so the next
	// Responses turn skips the filtered account even when Gemini prefixes selection.
	recoveryExcludedAccountID := h.tkConsumeKiroSessionRecovery(requestCtx, reqLog, "", apiKey.GroupID, sessionHash)
	tkSeedFailoverExcludedAccount(fs, &recoveryExcludedAccountID)

	for {
		routingStart := time.Now()
		if failoverClientGone(c) {
			return
		}
		selection, err := h.gatewayService.SelectAccountWithLoadAwareness(requestCtx, apiKey.GroupID, selectionSessionHash, reqModel, fs.FailedAccountIDs, "", int64(0))
		if err != nil {
			if failoverClientGone(c) {
				reqLog.Info("gateway.responses.account_select_aborted_client_disconnected", zap.Error(err))
				return
			}
			if len(fs.FailedAccountIDs) == 0 {
				markOpsRoutingCapacityLimitedIfNoAvailable(c, err)
				tkStatus, tkType, tkMsg := tkSelectFailureStatusMessage(c, err, reqModel)
				h.responsesErrorResponse(c, tkStatus, tkType, tkMsg)
				return
			}
			action := fs.HandleSelectionExhausted(requestCtx, errors.Is(err, service.ErrThinPoolAllExcluded))
			switch action {
			case FailoverContinue:
				continue
			case FailoverCanceled:
				failoverClientGone(c)
				return
			default:
				if fs.LastFailoverErr != nil {
					h.handleResponsesFailoverExhausted(c, fs.LastFailoverErr, streamStarted)
				} else {
					h.responsesErrorResponse(c, http.StatusBadGateway, "server_error",
						service.GatewayFailoverClientMessage(http.StatusBadGateway))
				}
				return
			}
		}
		account := selection.Account
		if rejectSelectedAccountIfModerated(c, account.ID, selectionReleaseFunc(selection), h.responsesSecurityAuditError) {
			return
		}
		setOpsSelectedAccountFrom(c, account)

		// 4. Acquire account concurrency slot
		accountReleaseFunc := selection.ReleaseFunc
		if !selection.Acquired {
			if selection.WaitPlan == nil {
				markOpsRoutingCapacityLimited(c)
				service.TkAnnotateBusy429Ops(c, "api_error", "No available accounts")
				h.responsesErrorResponse(c, tkNoAvailableAccounts(c), "api_error", service.TkClientFacingBusy429Message)
				return
			}
			accountReleaseFunc, err = h.concurrencyHelper.AcquireAccountSlotWithWaitTimeout(
				c,
				account.ID,
				selection.WaitPlan.MaxConcurrency,
				selection.WaitPlan.Timeout,
				reqStream,
				&streamStarted,
			)
			if err != nil {
				reqLog.Warn("gateway.responses.account_slot_acquire_failed", zap.Int64("account_id", account.ID), zap.Error(err))
				h.handleConcurrencyError(c, err, "account", streamStarted)
				return
			}
		}
		// 终检与准入后绑定必须使用选号结果携带的门：门安装在调度栈的局部
		// ctx 上（composite/fallback 还可能解析出与入口分组不同的门），直接用
		// requestCtx 会退化为空操作。
		admissionCtx := service.ContextWithSelectionProfitGate(requestCtx, selection)
		latest, vetoed, reason := h.gatewayService.GatewayProfitControlVetoLatest(admissionCtx, account)
		if vetoed {
			if accountReleaseFunc != nil {
				accountReleaseFunc()
			}
			reqLog.Debug("gateway.responses.account_slot_profit_vetoed", zap.Int64("account_id", account.ID), zap.String("reason", reason))
			if fs.RecordProfitVeto(account.ID) == FailoverExhausted {
				reqLog.Warn("gateway.responses.profit_veto_attempts_exhausted", zap.Int("profit_veto_count", fs.ProfitVetoCount()))
				markOpsRoutingCapacityLimited(c)
				service.TkAnnotateBusy429Ops(c, "api_error", profitVetoExhaustedOpsDetail)
				h.responsesErrorResponse(c, tkNoAvailableAccounts(c), "api_error", service.TkClientFacingBusy429Message)
				return
			}
			continue
		}
		account = latest
		selection.Account = latest
		if selection.ProfitGateActive() {
			if err := h.gatewayService.BindStickySessionAfterProfitAdmission(admissionCtx, apiKey.GroupID, sessionHash, account.ID); err != nil {
				reqLog.Warn("gateway.responses.bind_sticky_session_after_profit_admission_failed", zap.Int64("account_id", account.ID), zap.Error(err))
			}
		}
		accountReleaseFunc = wrapReleaseOnDone(c.Request.Context(), accountReleaseFunc)

		// TK: platform mismatch skip — see gateway_handler_tk_responses_execute.go
		if service.CandidateRequestFromContext(c.Request.Context()) == nil && tkResponsesAccountPlatformMismatch(groupPlatform, account) {
			if accountReleaseFunc != nil {
				accountReleaseFunc()
			}
			fs.FailedAccountIDs[account.ID] = struct{}{}
			continue
		}

		service.SetOpsLatencyMs(c, service.OpsRoutingLatencyMsKey, time.Since(routingStart).Milliseconds())

		// 5. Forward request
		writerSizeBeforeForward := c.Writer.Size()
		forwardStart := time.Now()
		var result *service.ForwardResult
		setActualUpstreamEndpoint(c, "")
		// TK: ProtocolExecutors wiring — see gateway_handler_tk_responses_execute.go
		result, err = h.executeResponsesSelectedProtocol(c, requestCtx, selection, account, channelMapping, reqModel, parsedReq)
		stampForwardRequestedReasoningEffort(result, service.RequestedReasoningEffortFromContext(c.Request.Context()))
		tkRecordForwardResponseTail(c, forwardStart)

		if accountReleaseFunc != nil {
			accountReleaseFunc()
		}

		// Forward returns a result for successful or delivered partial output.
		// Settle it once before branching; pre-output failures return nil.
		if result != nil {
			setOpsForwardResultContext(c, result.UpstreamModel, reqModel)
			setOpsClaudeUsageContext(c, result.Usage)
			h.tkSubmitClaudeGatewayForwardUsage(tkClaudeGatewayForwardUsageInput{
				C:                  c,
				APIKey:             apiKey,
				Account:            account,
				Subscription:       subscription,
				Result:             result,
				ReqModel:           reqModel,
				Body:               body,
				PricingAt:          pricingAt,
				ChannelUsageFields: clientRequestedUsageFields(c, channelMapping, reqModel, result.UpstreamModel),
				ReqLog:             reqLog,
				LogFailedEvent:     "gateway.responses.record_usage_failed",
				ForwardErr:         err,
			})
		}

		if err != nil {
			// BindStickySessionAfterProfitAdmission uses sessionHash (not the
			// Gemini-prefixed selection key); clear the same binding on CF.
			h.tkReleaseStickyAfterKiroContentFilter(c, reqLog, apiKey.GroupID, sessionHash, account.ID, err)
			var failoverErr *service.UpstreamFailoverError
			if errors.As(err, &failoverErr) {
				if !gatewayForwardMayFailover(c, writerSizeBeforeForward, failoverErr) {
					h.handleResponsesFailoverExhausted(c, failoverErr, true)
					return
				}
				action := fs.HandleFailoverError(requestCtx, h.gatewayService, account.ID, account.Platform, account.GetPoolModeRetryCount(), failoverErr)
				switch action {
				case FailoverContinue:
					continue
				case FailoverExhausted:
					h.handleResponsesFailoverExhausted(c, fs.LastFailoverErr, streamStarted)
					return
				case FailoverCanceled:
					failoverClientGone(c)
					return
				}
			}
			upstreamErrorAlreadyCommunicated := gatewayForwardErrorAlreadyCommunicated(c, writerSizeBeforeForward, err)
			wroteFallback := false
			if !upstreamErrorAlreadyCommunicated {
				wroteFallback = h.ensureForwardErrorResponseForError(c, err, streamStarted)
			}
			reqLog.Error("gateway.responses.forward_failed",
				zap.Int64("account_id", account.ID),
				zap.Bool("fallback_error_response_written", wroteFallback),
				zap.Bool("upstream_error_response_already_written", upstreamErrorAlreadyCommunicated),
				zap.Error(err),
			)
			// The response is already committed, so the client retries; send that
			// retry through scheduling again instead of back to this account.
			h.gatewayService.ReleaseStickySessionAfterCommittedNoContent(context.WithoutCancel(requestCtx), apiKey.GroupID, sessionHash, account.ID, err)
			return
		}

		return
	}
}

// responsesErrorResponse writes an error in OpenAI Responses API format.
func (h *GatewayHandler) responsesErrorResponse(c *gin.Context, status int, code, message string) {
	message = tkSanitizeBusy429WireMessage(c, status, code, message)
	if body, ok := service.TkUnsupportedModelWireBody(c, service.TkErrorWireOpenAI, status, message); ok {
		c.JSON(status, body)
		return
	}
	c.JSON(status, gin.H{
		"error": gin.H{
			"code":    code,
			"message": message,
		},
	})
}

// handleResponsesFailoverExhausted writes a failover-exhausted error in Responses format.
func (h *GatewayHandler) handleResponsesFailoverExhausted(c *gin.Context, lastErr *service.UpstreamFailoverError, streamStarted bool) {
	if lastErr != nil {
		applyRateLimitRetryAfter(c, lastErr, h.cfg)
	}
	statusCode := http.StatusBadGateway
	if lastErr != nil && lastErr.StatusCode > 0 {
		statusCode = lastErr.StatusCode
	}
	message := service.GatewayFailoverClientMessage(statusCode)
	status, code := statusCode, "server_error"
	if lastErr != nil && lastErr.IsCredentialFailure() {
		status, message = credentialFailoverClientResponse(lastErr)
	} else if lastErr != nil && lastErr.IsOpenAICapacityShed() && strings.TrimSpace(lastErr.ClientMessage) != "" {
		status = lastErr.ClientStatusCode
		if status <= 0 {
			status = http.StatusServiceUnavailable
		}
		message = lastErr.ClientMessage
	} else if lastErr != nil && service.IsOpenAISilentRefusalErrorBody(lastErr.ResponseBody) {
		service.SetOpsUpstreamError(c, statusCode, service.OpenAISilentRefusalClientMessage(), "")
		status, code, message = http.StatusBadGateway, "upstream_error", service.OpenAISilentRefusalClientMessage()
	} else if lastErr != nil && statusCode == http.StatusTooManyRequests {
		// Upstream-limit family: failover exhausted after account(s) returned 429.
		// Keep rate_limit_error so nested stubs still cool; selection-time
		// all-model-rate-limited uses classifySelectionFailureError → api_error.
		service.TkAnnotateBusy429Ops(c, "rate_limit_error", "Upstream rate limit exceeded, please retry later")
		status, code, message = http.StatusTooManyRequests, "rate_limit_error", service.TkClientFacingBusy429Message
	}
	if lastErr != nil && lastErr.ClientStatusCode > 0 {
		statusCode = lastErr.ClientStatusCode
		status = statusCode
		if clientErrorType := strings.TrimSpace(lastErr.ClientErrorType); clientErrorType != "" {
			code = clientErrorType
		}
		if lastErr.ClientMessage != "" {
			message = lastErr.ClientMessage
		}
	} else {
		statusCode = status
	}
	message = tkSanitizeBusy429WireMessage(c, status, code, message)
	if streamStarted {
		// A slot-wait heartbeat commits HTTP 200 before any upstream response.
		// In that case a terminal frame is still required; once any semantic or
		// official terminal bytes exist, preserve them without appending a second
		// generic response.failed.
		service.MarkOpsStreamError(c, code, message, status)
		if c != nil && c.Writer != nil && (c.Writer.Size() <= 0 || gatewayStreamHasOnlyHeartbeats(c)) {
			writeResponsesFailedSSE(c, code, "", message)
		}
		return
	}
	h.responsesErrorResponse(c, statusCode, code, message)
}
