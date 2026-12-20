package handler

import (
	"context"
	"errors"
	"net/http"
	"strconv"
	"time"

	middleware2 "github.com/Wei-Shaw/sub2api/internal/server/middleware"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
	"github.com/tidwall/gjson"
	"go.uber.org/zap"
)

// ChatCompletions handles OpenAI Chat Completions API endpoint for Anthropic platform groups.
// POST /v1/chat/completions
// This converts Chat Completions requests to Anthropic format (via Responses format chain),
// forwards to Anthropic upstream, and converts responses back to Chat Completions format.
func (h *GatewayHandler) ChatCompletions(c *gin.Context) {
	streamStarted := false

	requestStart := time.Now()

	apiKey, ok := middleware2.GetAPIKeyFromContext(c)
	if !ok {
		h.chatCompletionsErrorResponse(c, http.StatusUnauthorized, "authentication_error", "Invalid API key")
		return
	}

	subject, ok := middleware2.GetAuthSubjectFromContext(c)
	if !ok {
		h.chatCompletionsErrorResponse(c, http.StatusInternalServerError, "api_error", "User context not found")
		return
	}
	reqLog := requestLogger(
		c,
		"handler.gateway.chat_completions",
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
		writeReadRequestBodyError(c, err, h.chatCompletionsErrorResponse)
		return
	}

	if len(body) == 0 {
		h.chatCompletionsErrorResponse(c, http.StatusBadRequest, "invalid_request_error", "Request body is empty")
		return
	}

	setOpsRequestContext(c, "", false)

	// Validate JSON
	if !gjson.ValidBytes(body) {
		logRequestBodyParseFailure(reqLog, body, nil)
		h.chatCompletionsErrorResponse(c, http.StatusBadRequest, "invalid_request_error", "Failed to parse request body")
		return
	}

	// Extract model and stream
	modelResult := gjson.GetBytes(body, "model")
	if !modelResult.Exists() || modelResult.Type != gjson.String || modelResult.String() == "" {
		h.chatCompletionsErrorResponse(c, http.StatusBadRequest, "invalid_request_error", "model is required")
		return
	}
	reqModel := modelResult.String()
	if stripped, bare, ok := service.TkStripContextWindowAliasJSONModel(body); ok {
		body = stripped
		reqModel = bare
	}
	bindRequestedReasoningEffort(c, body, reqModel)
	ensureCompositeTargetPlatform(c, apiKey, reqModel)
	if !compositeTargetPlatformResolved(c, apiKey, reqModel) {
		h.chatCompletionsErrorResponse(c, http.StatusBadRequest, "invalid_request_error", "Model is not supported by composite groups")
		return
	}
	if rejectSystemOneOnlyPlatform(c, apiKey, h.chatCompletionsErrorResponse) {
		return
	}
	if cappedBody, changed, err := applyOpenAIReasoningEffortPolicyForRequest(c, apiKey, body); err != nil {
		respondOpenAIReasoningEffortPolicyError(c, err, h.chatCompletionsErrorResponse)
		return
	} else if changed {
		body = cappedBody
	}
	reqStream, ok := parseOpenAICompatibleStream(body)
	if !ok {
		h.chatCompletionsErrorResponse(c, http.StatusBadRequest, "invalid_request_error", invalidStreamFieldTypeMessage)
		return
	}
	if service.IsGPTImageGenerationModel(reqModel) {
		h.chatCompletionsErrorResponse(c, http.StatusBadRequest, "invalid_request_error", service.GPTImageRejectedOnChatCompletionsMessage)
		return
	}
	reqLog = reqLog.With(zap.String("model", reqModel), zap.Bool("stream", reqStream))

	setOpsRequestModelAndBody(c, reqModel, reqStream, body)
	setOpsEndpointContext(c, "", int16(service.RequestTypeFromLegacy(reqStream, false)))
	pricingCtx, pricingAt := service.WithGatewayTokenRequestPricing(c.Request.Context())
	c.Request = c.Request.WithContext(pricingCtx)

	// 解析渠道级模型映射
	channelMapping, _ := h.gatewayService.ResolveChannelMappingAndRestrict(c.Request.Context(), apiKey.GroupID, reqModel)

	// Claude Code only restriction.
	// TK: when a CC-only group declares a valid fallback_group_id, route non-CC
	// OpenAI-compat traffic to that fallback group instead of hard-403'ing.
	if apiKey.Group != nil && apiKey.Group.ClaudeCodeOnly {
		writeForbidden := func() {
			h.chatCompletionsErrorResponse(c, http.StatusForbidden, "permission_error", tkCCOnlyForbiddenMessage)
		}
		writeBillingError := func(status int, code, message string) {
			h.chatCompletionsErrorResponse(c, status, code, message)
		}
		_, handled := h.tkResolveCCOnlyFallback(c, apiKey, reqLog, writeForbidden, writeBillingError)
		if handled {
			return
		}
	}
	if geminiImageGenerationRejected(c, apiKey, nil, reqModel, channelMapping.MappedModel) {
		h.chatCompletionsErrorResponse(c, http.StatusBadRequest, "invalid_request_error", service.ImageGenerationPermissionMessage())
		return
	}

	if decision := h.checkSecurityAudit(c, reqLog, apiKey, subject, service.ContentModerationProtocolOpenAIChat, reqModel, body); decision != nil && !decision.AllowNextStage {
		h.openAISecurityAuditError(c, decision)
		return
	}

	// Error passthrough binding
	if h.errorPassthroughService != nil {
		service.BindErrorPassthroughService(c, h.errorPassthroughService)
	}

	subscription, _ := middleware2.GetSubscriptionFromContext(c)

	service.SetOpsLatencyMs(c, service.OpsAuthLatencyMsKey, time.Since(requestStart).Milliseconds())

	// 非流式：客户端断开后继续等上游跑完并计费，期间保持并发名额（见 prepareNonStreamDisconnectDrain）
	slotCtx, nonStreamDrain, cleanupNonStreamDrain := h.prepareNonStreamDisconnectDrain(c, reqLog, reqStream)
	defer cleanupNonStreamDrain()

	userReleaseFunc, err := h.concurrencyHelper.AcquireUserSlotWithWait(c, subject.UserID, subject.Concurrency, reqStream, &streamStarted)
	if err != nil {
		reqLog.Warn("gateway.cc.user_slot_acquire_failed", zap.Error(err))
		h.handleConcurrencyError(c, err, "user", streamStarted)
		return
	}
	userReleaseFunc = wrapReleaseOnDone(slotCtx, userReleaseFunc)
	if userReleaseFunc != nil {
		defer userReleaseFunc()
	}

	// 2. Re-check billing
	if err := h.billingCacheService.CheckBillingEligibility(c.Request.Context(), apiKey.User, apiKey, apiKey.Group, subscription, service.QuotaPlatform(c.Request.Context(), apiKey)); err != nil {
		reqLog.Info("gateway.cc.billing_check_failed", zap.Error(err))
		status, code, message, retryAfter := billingErrorDetails(err)
		if retryAfter > 0 {
			c.Header("Retry-After", strconv.Itoa(retryAfter))
		}
		h.chatCompletionsErrorResponse(c, status, code, message)
		return
	}

	// 余额模式在途预留：防止并发请求在预检时看到同一份余额而集体透支。
	inflightRelease, err := reserveInflightBalance(c, h.billingCacheService, h.gatewayService, apiKey, subscription, tokenInflightEstimate(reqModel, body))
	if err != nil {
		reqLog.Info("gateway.cc.inflight_reservation_rejected", zap.Error(err))
		status, code, message, retryAfter := billingErrorDetails(err)
		if retryAfter > 0 {
			c.Header("Retry-After", strconv.Itoa(retryAfter))
		}
		h.chatCompletionsErrorResponse(c, status, code, message)
		return
	}
	defer inflightRelease()

	// Parse request for session hash
	// body 已在本函数开头用 gjson.ValidBytes 校验过，之后只经过 sjson 改写
	// （applyOpenAIReasoningEffortPolicyForRequest），合法性保持，因此跳过重复校验。
	bodyRef := service.NewRequestBodyRef(body)
	parsedReq, _ := service.ParseGatewayRequestValidated(bodyRef, "chat_completions")
	if parsedReq == nil {
		parsedReq = &service.ParsedRequest{Model: reqModel, Stream: reqStream, Body: bodyRef}
	}
	c.Request = c.Request.WithContext(service.WithThinkingEnabled(
		c.Request.Context(), parsedReq.ThinkingEnabled, h.metadataBridgeEnabled(),
	))
	if err := h.tkAttachChatCompletionsProtocolRouting(c, reqModel, reqStream, body); err != nil {
		h.chatCompletionsErrorResponse(c, http.StatusBadRequest, "invalid_request_error", "Failed to parse request body")
		return
	}
	TkPrepareParsedRequestSessionInputs(c, apiKey, parsedReq)
	sessionHash := h.gatewayService.GenerateSessionHash(parsedReq)
	groupPlatform := effectiveAPIKeyPlatform(c, apiKey)
	groupUsesGeminiCompat := service.UsesGeminiNativeOpenAICompat(groupPlatform, reqModel)
	selectionSessionHash := sessionHash
	if groupUsesGeminiCompat && selectionSessionHash != "" {
		selectionSessionHash = "gemini:" + selectionSessionHash
	}
	stickyGuard := newStickySessionRollbackGuard(h.gatewayService, selectionSessionHash)
	defer func() {
		stickyGuard.RollbackIfUnserved(c.Request.Context(), reqLog)
	}()
	h.tkAttachDirectChatCompletionsTrafficProfile(c, apiKey, subject.UserID, reqModel, parsedReq, body, selectionSessionHash)
	// composite 账号池请求状态（B2：generic CC 循环池化）。池激活判定与 generic
	// 调度器共用同一谓词（ctx 携带候选池且无 resolved 平台）；非池请求 poolDenials
	// 恒为空、attempt 策略与委派分支不生效，整条路径零变化。
	isPoolRequest := service.GenericCompositePoolActive(c.Request.Context())
	if isPoolRequest && h.rejectCompositePoolCyberSessionBlocked(c, apiKey, body, reqModel, cyberBlockFormatChat) {
		return
	}
	poolDenials := newCompositePoolPlatformDenials()
	// 3. Account selection + failover loop
	fs := NewFailoverState(h.maxAccountSwitches, false)
	if groupUsesGeminiCompat {
		fs = NewFailoverState(h.maxAccountSwitchesGemini, false)
	}
	guardCtx, guard := h.gatewayService.CheckKiroRefusals(c.Request.Context(), apiKey.ID, reqModel, parsedReq)
	c.Request = c.Request.WithContext(guardCtx)
	tkAttachFreshPoolOverloadTracker(c)
	recoveryExcludedAccountID := h.tkConsumeKiroSessionRecovery(c.Request.Context(), reqLog, "", apiKey.GroupID, selectionSessionHash)
	tkSeedFailoverExcludedAccount(fs, &recoveryExcludedAccountID)
	var lastPolicyFailure compositePoolAttemptPolicyFailure
	schedAPIKey := apiKey
	schedChannelMapping := channelMapping
	schedReqModel := reqModel
	trafficProfileLogged := false

	for {
		routingStart := time.Now()
		if failoverClientGone(c) {
			return
		}
		// 池请求把业务限制 deny 过的平台按 deniedPlatforms 整平台 mask 后重选
		//（候选池 immutable，mask 只叠加在当前请求 ctx 之上）；无 deny 时
		// 返回原 ctx，非池请求不经此分支，选号 ctx 与原行为一致。
		selectCtx := c.Request.Context()
		if isPoolRequest {
			if maskedCtx, ok := compositePoolSelectionRetryContext(selectCtx, poolDenials); ok {
				selectCtx = maskedCtx
			}
		}
		selection, err := h.gatewayService.SelectAccountWithLoadAwareness(selectCtx, schedAPIKey.GroupID, selectionSessionHash, schedReqModel, fs.FailedAccountIDs, "", int64(0))
		if err != nil {
			if failoverClientGone(c) {
				reqLog.Info("gateway.cc.account_select_aborted_client_disconnected", zap.Error(err))
				return
			}
			if len(fs.FailedAccountIDs) == 0 {
				if guard.Limited(err) {
					h.chatCompletionsErrorResponse(c, http.StatusBadRequest, "invalid_request_error", service.KiroRefusalCooldownMessage)
					return
				}
				markOpsRoutingCapacityLimitedIfNoAvailable(c, err)
				tkStatus, tkType, tkMsg := tkSelectFailureStatusMessage(c, err, reqModel)
				h.chatCompletionsErrorResponse(c, tkStatus, tkType, tkMsg)
				return
			}
			action := fs.HandleSelectionExhausted(c.Request.Context(), errors.Is(err, service.ErrThinPoolAllExcluded))
			switch action {
			case FailoverContinue:
				continue
			case FailoverCanceled:
				failoverClientGone(c)
				return
			default:
				if fs.LastFailoverErr != nil {
					h.handleCCFailoverExhausted(c, fs.LastFailoverErr, streamStarted)
				} else if lastPolicyFailure.denied() {
					streamAwareWrite := func(cc *gin.Context, status int, code, message string) {
						if streamStarted {
							h.handleStreamingAwareError(cc, status, code, message, true)
							return
						}
						h.chatCompletionsErrorResponse(cc, status, code, message)
					}
					respondCompositePoolAttemptPolicyFailure(c, lastPolicyFailure, streamAwareWrite)
				} else if streamStarted {
					h.handleStreamingAwareError(c, http.StatusBadGateway, "server_error", "All available accounts exhausted", true)
				} else {
					h.chatCompletionsErrorResponse(c, http.StatusBadGateway, "server_error",
						service.GatewayFailoverClientMessage(http.StatusBadGateway))
				}
				return
			}
		}
		account := selection.Account
		stickyGuard.RecordSelection(schedAPIKey.GroupID, selection)
		service.ObserveSelectedAccountPool(c.Request.Context(), account)
		if !trafficProfileLogged {
			trafficProfileLogged = true
			tkLogTrafficProfileDecision(c, schedAPIKey, subject.UserID, "/v1/chat/completions", reqModel, account)
		}
		if rejectSelectedAccountIfModerated(c, account.ID, selectionReleaseFunc(selection), h.openAISecurityAuditError) {
			return
		}
		prevQuotaPlatform := service.QuotaPlatform(c.Request.Context(), apiKey)
		var switchedGroup bool
		var nextCtx context.Context
		schedAPIKey, nextCtx, schedChannelMapping, schedReqModel, isPoolRequest, poolDenials, switchedGroup = h.syncSelectionEffectiveGroup(
			c, apiKey, schedAPIKey, c.Request.Context(), schedChannelMapping, reqModel, schedReqModel, isPoolRequest, poolDenials, selection)
		if switchedGroup && !isPoolRequest {
			if nextQuotaPlatform := service.QuotaPlatform(nextCtx, apiKey); nextQuotaPlatform != "" && nextQuotaPlatform != prevQuotaPlatform {
				if quotaErr := compositePoolAttemptQuotaError(h.billingCacheService, nextCtx, apiKey, subscription, nextQuotaPlatform); quotaErr != nil {
					releaseCompositePoolSelection(selection)
					h.gatewayService.ReleaseAccountSession(context.Background(), account, selectionSessionHash)
					streamAwareWrite := func(cc *gin.Context, status int, code, message string) {
						if streamStarted {
							h.handleStreamingAwareError(cc, status, code, message, true)
							return
						}
						h.chatCompletionsErrorResponse(cc, status, code, message)
					}
					respondCompositePoolAttemptPolicyFailure(c, compositePoolAttemptPolicyFailure{QuotaErr: quotaErr}, streamAwareWrite)
					return
				}
			}
		}
		setOpsSelectedAccountFrom(c, account)

		// composite 账号池 per-attempt 平台策略：对实际选中平台补做 user×platform
		// 配额预检与渠道映射/限制（准入 CheckBillingEligibility 时池没有 resolved
		// 平台、这两个维度被跳过；不得只后扣不预检）。检查为纯读，不写 RPM/计数，
		// 放在槽位获取前：deny 不占并发槽。CC 循环无 previous_response_id 状态，
		// 无 pinned 分支；deny 记入 poolDenials 后按 masked 候选池整平台重选，
		// 候选全部被业务限制时按原语义终止，不误报 model unsupported。
		attemptPolicy := compositePoolAttemptPolicy{AttemptCtx: c.Request.Context(), Mapping: schedChannelMapping}
		isPoolAttempt := false
		if isPoolRequest && compositePoolAttemptPolicyApplies(c, schedAPIKey) {
			attemptPolicy = evaluateCompositePoolAttemptPolicyForBillingGroup(
				c.Request.Context(), h.billingCacheService, h.openAIGatewayService, apiKey, schedAPIKey, subscription, account, reqModel, false)
			isPoolAttempt = true
			if attemptPolicy.Failure.denied() {
				releaseCompositePoolSelection(selection)
				// 选号链可能已为该账号注册会话槽（键与选号一致）：排除前释放
				//（镜像 Messages 池分支）。
				h.gatewayService.ReleaseAccountSession(context.Background(), account, selectionSessionHash)
				if attemptPolicy.Failure.deniesPlatform() {
					poolDenials.deny(account.Platform)
				}
				lastPolicyFailure = attemptPolicy.Failure
				fs.FailedAccountIDs[account.ID] = struct{}{}
				// 候选全部被业务限制：按 deny 原因明确终止（后续重选不再尝试）。
				if _, ok := compositePoolSelectionRetryContext(c.Request.Context(), poolDenials); !ok {
					streamAwareWrite := func(cc *gin.Context, status int, code, message string) {
						if streamStarted {
							h.handleStreamingAwareError(cc, status, code, message, true)
							return
						}
						h.chatCompletionsErrorResponse(cc, status, code, message)
					}
					respondCompositePoolAttemptPolicyFailure(c, attemptPolicy.Failure, streamAwareWrite)
					return
				}
				continue
			}
		}

		// 4. Acquire account concurrency slot
		accountReleaseFunc := selection.ReleaseFunc
		if !selection.Acquired {
			if selection.WaitPlan == nil {
				markOpsRoutingCapacityLimited(c)
				service.TkAnnotateBusy429Ops(c, "api_error", "No available accounts")
				h.chatCompletionsErrorResponse(c, tkNoAvailableAccounts(c), "api_error", service.TkClientFacingBusy429Message)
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
				reqLog.Warn("gateway.cc.account_slot_acquire_failed", zap.Int64("account_id", account.ID), zap.Error(err))
				h.handleConcurrencyError(c, err, "account", streamStarted)
				return
			}
		}
		// 终检与准入后绑定使用选号结果携带的门（见 responses 同名注释）。
		admissionCtx := service.ContextWithSelectionProfitGate(c.Request.Context(), selection)
		latest, vetoed, reason := h.gatewayService.GatewayProfitControlVetoLatest(admissionCtx, account)
		if vetoed {
			if accountReleaseFunc != nil {
				accountReleaseFunc()
			}
			reqLog.Debug("gateway.cc.account_slot_profit_vetoed", zap.Int64("account_id", account.ID), zap.String("reason", reason))
			if fs.RecordProfitVeto(account.ID) == FailoverExhausted {
				reqLog.Warn("gateway.cc.profit_veto_attempts_exhausted", zap.Int("profit_veto_count", fs.ProfitVetoCount()))
				markOpsRoutingCapacityLimited(c)
				service.TkAnnotateBusy429Ops(c, "api_error", profitVetoExhaustedOpsDetail)
				h.chatCompletionsErrorResponse(c, tkNoAvailableAccounts(c), "api_error", service.TkClientFacingBusy429Message)
				return
			}
			continue
		}
		account = latest
		selection.Account = latest
		if selection.ProfitGateActive() {
			bound, err := h.gatewayService.BindStickySessionAfterProfitAdmissionStatus(admissionCtx, schedAPIKey.GroupID, selectionSessionHash, account.ID)
			if err != nil {
				reqLog.Warn("gateway.cc.bind_sticky_session_after_profit_admission_failed", zap.Int64("account_id", account.ID), zap.Error(err))
			} else {
				stickyGuard.RecordPostAdmissionBind(schedAPIKey.GroupID, bound, account.ID)
			}
		}
		accountReleaseFunc = wrapReleaseOnDone(slotCtx, accountReleaseFunc)

		// TK: platform mismatch skip — see gateway_handler_tk_chat_completions_execute.go
		if service.CandidateRequestFromContext(c.Request.Context()) == nil && tkChatCompletionsAccountPlatformMismatch(groupPlatform, account) {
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
		// 池委派 OpenAI 网关链时的原始结果：按 OpenAI 口径入账（见 submitDelegatedOpenAIUsage）。
		var delegatedResult *service.OpenAIForwardResult
		billingChannelMapping := resolveBillingChannelMappingForAttempt(apiKey, schedAPIKey, channelMapping, attemptPolicy.Mapping)
		delegated := false
		c.Set(gatewayDelegatedOpenAIAttempt, false)
		setActualUpstreamEndpoint(c, "")
		// TK: ProtocolExecutors wiring — see gateway_handler_tk_chat_completions_execute.go
		result, err = h.executeChatCompletionsSelectedProtocol(c, attemptPolicy.AttemptCtx, selection, account, schedAPIKey, attemptPolicy.Mapping, reqModel, parsedReq)
		guard.Record(c.Request.Context(), account, result != nil, err)
		stampForwardRequestedReasoningEffort(result, service.RequestedReasoningEffortFromContext(c.Request.Context()))
		tkRecordForwardResponseTail(c, forwardStart)
		nonStreamDrain.noteForward(account, result, err)
		nonStreamDrain.markOpsClientClosed(c, result, err)

		if accountReleaseFunc != nil {
			accountReleaseFunc()
		}
		if service.IsReasoningEffortPolicyDenied(err) && c.Writer.Size() == writerSizeBeforeForward {
			respondOpenAIReasoningEffortPolicyError(c, err, func(cc *gin.Context, status int, code, message string) {
				if streamStarted {
					h.handleStreamingAwareError(cc, status, code, message, true)
					return
				}
				h.chatCompletionsErrorResponse(cc, status, code, message)
			})
			return
		}

		delegatedAttempt := compositeOrPoolDispatchActive(isPoolRequest, schedAPIKey) && c.GetBool(gatewayDelegatedOpenAIAttempt) && compositePoolAccountDelegatesChatCompletionsToOpenAI(account)
		if result != nil && delegatedAttempt {
			delegatedResult = result.DelegatedOpenAIResult
			delegated = delegatedResult != nil
		}
		if delegatedAttempt {
			h.recordDelegatedCyberPolicyIfMarked(c, apiKey, account, subscription, reqModel, err != nil, body, clientRequestedUsageFields(c, billingChannelMapping, reqModel, ""))
		}

		// 池委派 OpenAI 网关链的结果按 OpenAI 口径入账（见 submitDelegatedOpenAIUsage）。
		submitDelegatedUsage := func() {
			quotaPlatform := service.QuotaPlatform(c.Request.Context(), apiKey)
			if isPoolAttempt {
				quotaPlatform = service.QuotaPlatform(attemptPolicy.AttemptCtx, apiKey)
			}
			h.submitDelegatedOpenAIUsage(c, delegatedOpenAIUsage{
				Result:             delegatedResult,
				APIKey:             apiKey,
				Account:            account,
				Subscription:       subscription,
				QuotaPlatform:      quotaPlatform,
				PricingAt:          pricingAt,
				Body:               body,
				ForwardErr:         err,
				ChannelUsageFields: clientRequestedUsageFields(c, billingChannelMapping, reqModel, delegatedResult.UpstreamModel),
				LogComponent:       "handler.gateway.chat_completions",
			})
		}

		// Forward returns a result for successful or delivered partial output.
		// Settle it once before branching; pre-output failures return nil.
		if delegated {
			stickyGuard.MarkServed()
			logNonStreamDisconnectBilling(c, reqLog, nonStreamDrain, account, result)
			submitDelegatedUsage()
		} else if result != nil {
			stickyGuard.MarkServed()
			logNonStreamDisconnectBilling(c, reqLog, nonStreamDrain, account, result)
			setOpsClaudeUsageContext(c, result.Usage)
			setOpsForwardResultContext(c, result.UpstreamModel, reqModel)
			h.tkSubmitClaudeGatewayForwardUsage(tkClaudeGatewayForwardUsageInput{
				C:                  c,
				APIKey:             apiKey,
				Account:            account,
				Subscription:       subscription,
				Result:             result,
				ReqModel:           reqModel,
				Body:               body,
				PricingAt:          pricingAt,
				ChannelUsageFields: clientRequestedUsageFields(c, billingChannelMapping, reqModel, result.UpstreamModel),
				ReqLog:             reqLog,
				LogFailedEvent:     "gateway.cc.record_usage_failed",
				ForwardErr:         err,
			})
		}

		if err != nil {
			h.tkReleaseStickyAfterKiroContentFilter(c, reqLog, apiKey.GroupID, selectionSessionHash, account.ID, err)
			if cfFailoverErr, ok := h.tkPrepareKiroContentFilterFailover(c, reqLog, account.ID, err); ok {
				err = cfFailoverErr
			}
			var failoverErr *service.UpstreamFailoverError
			if errors.As(err, &failoverErr) {
				if !gatewayForwardMayFailover(c, writerSizeBeforeForward, failoverErr) {
					h.handleCCFailoverExhausted(c, failoverErr, true)
					return
				}
				action := fs.HandleFailoverError(c.Request.Context(), h.gatewayService, account.ID, account.Platform, account.GetPoolModeRetryCount(), failoverErr)
				switch action {
				case FailoverContinue:
					if h.gatewayService.ShouldClearStickyAccount(account, schedReqModel) {
						stickyGuard.MarkAccountCleared(schedAPIKey.GroupID, account.ID)
					}
					continue
				case FailoverExhausted:
					h.handleCCFailoverExhausted(c, fs.LastFailoverErr, streamStarted)
					return
				case FailoverCanceled:
					failoverClientGone(c)
					return
				}
			}
			upstreamErrorAlreadyCommunicated := compositePoolDelegatedForwardErrorAlreadyCommunicated(c, delegatedAttempt, writerSizeBeforeForward, err)
			wroteFallback := false
			if !upstreamErrorAlreadyCommunicated {
				wroteFallback = h.ensureForwardErrorResponseForError(c, err, streamStarted)
			}
			reqLog.Error("gateway.cc.forward_failed",
				zap.Int64("account_id", account.ID),
				zap.Bool("fallback_error_response_written", wroteFallback),
				zap.Bool("upstream_error_response_already_written", upstreamErrorAlreadyCommunicated),
				zap.Error(err),
			)
			h.gatewayService.ReleaseStickySessionAfterCommittedNoContent(context.WithoutCancel(c.Request.Context()), apiKey.GroupID, selectionSessionHash, account.ID, err)
			return
		}

		stickyGuard.MarkServed()
		if stickyGuard.ShouldRefreshOnSuccess(schedAPIKey.GroupID, account.ID) {
			bindCtx, cancelBind := context.WithTimeout(context.WithoutCancel(c.Request.Context()), 5*time.Second)
			replaceable := stickyGuard.ReplaceableAccountIDs(schedAPIKey.GroupID, account.ID, nil)
			if bindErr := h.gatewayService.BindStickySessionUnlessRebound(bindCtx, schedAPIKey.GroupID, selectionSessionHash, account.ID, replaceable); bindErr != nil {
				reqLog.Warn("gateway.cc.bind_sticky_session_failed", zap.Int64("account_id", account.ID), zap.Error(bindErr))
			}
			cancelBind()
		}

		return
	}
}

// chatCompletionsErrorResponse writes an error in OpenAI Chat Completions format.
func (h *GatewayHandler) chatCompletionsErrorResponse(c *gin.Context, status int, errType, message string) {
	message = tkSanitizeBusy429WireMessage(c, status, errType, message)
	if body, ok := service.TkUnsupportedModelWireBody(c, service.TkErrorWireOpenAI, status, message); ok {
		c.JSON(status, body)
		return
	}
	c.JSON(status, gin.H{
		"error": gin.H{
			"type":    errType,
			"message": message,
		},
	})
}
