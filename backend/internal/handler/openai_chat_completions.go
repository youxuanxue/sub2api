package handler

import (
	"context"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/engine/protocolrouter"
	middleware2 "github.com/Wei-Shaw/sub2api/internal/server/middleware"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
	"github.com/tidwall/gjson"
	"go.uber.org/zap"
)

// ChatCompletions handles OpenAI Chat Completions API requests.
// POST /v1/chat/completions
func (h *OpenAIGatewayHandler) ChatCompletions(c *gin.Context) {
	streamStarted := false
	defer h.recoverResponsesPanic(c, &streamStarted)

	requestStart := time.Now()

	apiKey, ok := middleware2.GetAPIKeyFromContext(c)
	if !ok {
		h.errorResponse(c, http.StatusUnauthorized, "authentication_error", "Invalid API key")
		return
	}

	subject, ok := middleware2.GetAuthSubjectFromContext(c)
	if !ok {
		h.errorResponse(c, http.StatusInternalServerError, "api_error", "User context not found")
		return
	}
	reqLog := requestLogger(
		c,
		"handler.openai_gateway.chat_completions",
		zap.Int64("user_id", subject.UserID),
		zap.Int64("api_key_id", apiKey.ID),
		zap.Any("group_id", apiKey.GroupID),
	)

	if !h.ensureResponsesDependencies(c, reqLog) {
		return
	}

	body, err := readLenientJSONRequestBodyWithPrealloc(c.Request, h.cfg)
	if err != nil {
		if handleRequestBodyReadError(c, reqLog, err) {
			return
		}
		status, message := requestBodyReadFailure(reqLog, c.Request, err)
		h.errorResponse(c, status, "invalid_request_error", message)
		return
	}
	if len(body) == 0 {
		h.errorResponse(c, http.StatusBadRequest, "invalid_request_error", "Request body is empty")
		return
	}

	// Admission already decoded this document. Skip the second full-buffer
	// validity walk; a rewritten or direct-only body still goes through gjson.
	if !service.CanonicalRequestBodyValidated(c.Request.Context(), protocolrouter.ProtocolChatCompletions, body) && !gjson.ValidBytes(body) {
		logRequestBodyParseFailure(reqLog, body, nil)
		h.errorResponse(c, http.StatusBadRequest, "invalid_request_error", "Failed to parse request body")
		return
	}

	modelResult := gjson.GetBytes(body, "model")
	if !modelResult.Exists() || modelResult.Type != gjson.String || modelResult.String() == "" {
		h.errorResponse(c, http.StatusBadRequest, "invalid_request_error", "model is required")
		return
	}
	reqModel := modelResult.String()
	if stripped, bare, ok := service.TkStripContextWindowAliasJSONModel(body); ok {
		body = stripped
		reqModel = bare
	}
	if h.rejectDeprecatedOpenAICompatModel(c, apiKey, reqModel, false) {
		return
	}
	routingModel := service.CanonicalizeOpenAICompatRoutingModel(reqModel)
	ensureCompositeTargetPlatform(c, apiKey, reqModel)
	if !openAICompatibleTextTargetAllowed(c, apiKey, reqModel) {
		h.errorResponse(c, http.StatusBadRequest, "invalid_request_error", "Model is not supported by this OpenAI-compatible endpoint for composite groups")
		return
	}
	if cappedBody, changed, err := applyOpenAIReasoningEffortPolicyForRequest(c, apiKey, body); err != nil {
		respondOpenAIReasoningEffortPolicyError(c, err, h.errorResponse)
		return
	} else if changed {
		body = cappedBody
	}
	reqStream, ok := parseOpenAICompatibleStream(body)
	if !ok {
		h.errorResponse(c, http.StatusBadRequest, "invalid_request_error", invalidStreamFieldTypeMessage)
		return
	}
	if _, err := service.ValidateOpenAIServiceTierField(body); err != nil {
		h.errorResponse(c, http.StatusBadRequest, "invalid_request_error", err.Error())
		return
	}
	if service.IsGPTImageGenerationModel(reqModel) {
		h.errorResponse(c, http.StatusBadRequest, "invalid_request_error", service.GPTImageRejectedOnChatCompletionsMessage)
		return
	}

	reqLog = reqLog.With(zap.String("model", reqModel), zap.Bool("stream", reqStream))

	setOpsRequestModelAndBody(c, reqModel, reqStream, body)
	setOpsEndpointContext(c, "", int16(service.RequestTypeFromLegacy(reqStream, false)))

	if decision := h.checkSecurityAudit(c, reqLog, apiKey, subject, service.ContentModerationProtocolOpenAIChat, reqModel, body); decision != nil && !decision.AllowNextStage {
		h.openAISecurityAuditError(c, decision)
		return
	}
	if h.rejectIfCyberSessionBlocked(c, apiKey, body, reqModel, cyberBlockFormatChat) {
		return
	}

	// 解析渠道级模型映射
	channelMapping, _ := h.gatewayService.ResolveChannelMappingAndRestrict(c.Request.Context(), apiKey.GroupID, reqModel)
	if channelMapping.Mapped && h.rejectDeprecatedOpenAICompatMappedModel(c, apiKey, channelMapping.MappedModel, false) {
		return
	}
	dispatchMappedModel := resolveOpenAIMessagesDispatchMappedModelForContext(c, apiKey, reqModel)
	if h.rejectDeprecatedOpenAICompatMappedModel(c, apiKey, dispatchMappedModel, false) {
		return
	}

	if h.errorPassthroughService != nil {
		service.BindErrorPassthroughService(c, h.errorPassthroughService)
	}

	subscription, _ := middleware2.GetSubscriptionFromContext(c)

	hold, holdReject := h.tkApplyBalanceHold(c, apiKey, reqModel, body)
	if holdReject {
		h.errorResponse(c, http.StatusForbidden, "insufficient_balance", tkInsufficientBalanceForHoldMsg)
		return
	}
	defer hold.ReleaseUnlessSettling()
	requestPlatform := openAICompatibleRequestPlatform(c.Request.Context(), apiKey)

	service.SetOpsLatencyMs(c, service.OpsAuthLatencyMsKey, time.Since(requestStart).Milliseconds())

	userReleaseFunc, acquired := h.acquireResponsesUserSlot(c, subject.UserID, subject.Concurrency, reqStream, &streamStarted, reqLog)
	if !acquired {
		return
	}
	if userReleaseFunc != nil {
		defer userReleaseFunc()
	}

	if err := h.billingCacheService.CheckBillingEligibility(c.Request.Context(), apiKey.User, apiKey, apiKey.Group, subscription, service.QuotaPlatform(c.Request.Context(), apiKey)); err != nil {
		reqLog.Info("openai_chat_completions.billing_eligibility_check_failed", zap.Error(err))
		status, code, message, retryAfter := billingErrorDetails(err)
		if retryAfter > 0 {
			c.Header("Retry-After", strconv.Itoa(retryAfter))
		}
		h.handleStreamingAwareError(c, status, code, message, streamStarted)
		return
	}

	// 余额模式在途预留：防止并发请求在预检时看到同一份余额而集体透支。
	inflightRelease, err := reserveInflightBalance(c, h.billingCacheService, h.gatewayService, apiKey, subscription, tokenInflightEstimate(reqModel, body))
	if err != nil {
		reqLog.Info("openai_chat_completions.inflight_reservation_rejected", zap.Error(err))
		status, code, message, retryAfter := billingErrorDetails(err)
		if retryAfter > 0 {
			c.Header("Retry-After", strconv.Itoa(retryAfter))
		}
		h.handleStreamingAwareError(c, status, code, message, streamStarted)
		return
	}
	defer inflightRelease()

	sessionHash := h.gatewayService.GenerateSessionHash(c, body)
	promptCacheKey := h.gatewayService.ExtractSessionID(c, body)

	maxAccountSwitches := h.maxAccountSwitches
	switchCount := 0
	profitVetoCount := 0
	failedAccountIDs := make(map[int64]struct{})
	sameAccountRetryCount := make(map[int64]int)
	var lastFailoverErr *service.UpstreamFailoverError
	var oauth429FailoverState service.OpenAIOAuth429FailoverState

	// 分组利润控制：chat completions 文本入口请求级装门并固定 pricingAt。
	ccPricingCtx, pricingAt := h.tkHTTPRequestPricingContext(c.Request.Context(), apiKey.GroupID)
	canonicalRequest, reusedCanonical := service.ReuseParsedCanonicalRequest(
		c.Request.Context(),
		protocolrouter.ProtocolChatCompletions,
		protocolrouter.ResponsesPathNone,
		reqModel,
		reqStream,
		body,
	)
	if !reusedCanonical {
		var parseErr error
		canonicalRequest, parseErr = newCanonicalProtocolRequest(
			protocolrouter.ProtocolChatCompletions,
			protocolrouter.ResponsesPathNone,
			reqModel,
			reqStream,
			body,
		)
		if parseErr != nil {
			h.errorResponse(c, http.StatusBadRequest, "invalid_request_error", "Failed to parse request body")
			return
		}
	}
	ccPricingCtx = service.WithProtocolRouting(ccPricingCtx, h.protocolRouter, canonicalRequest)
	ccPricingCtx = service.WithFreshPoolOverloadTracker(ccPricingCtx)
	c.Request = c.Request.WithContext(ccPricingCtx)
	service.BindResponseUsageCostBillingWithTier(c, pricingAt, clientRequestedUsageFields(c, channelMapping, reqModel, ""),
		strings.TrimSpace(gjson.GetBytes(body, "service_tier").String()))

	// composite 账号池 per-attempt 平台策略状态：被配额/渠道限制拒绝的平台记入
	// deniedPlatforms，重选时以 filtered candidate ctx 传 selector 做整平台 mask；
	// 原请求 ctx 的候选池 immutable，不把选中账号写回。非池请求恒不生效。
	poolDenials := newCompositePoolPlatformDenials()
	var lastPolicyFailure compositePoolAttemptPolicyFailure
	selectionCtx := c.Request.Context()
	trafficProfileLogged := false

	for {
		// Per-attempt routing clock: a loop-level start would include prior
		// upstream failover time and inflate dashboard gateway_latency_ms.
		routingStart := time.Now()
		if failoverClientGone(c) {
			return
		}
		reqLog.Debug("openai_chat_completions.account_selecting", zap.Int("excluded_account_count", len(failedAccountIDs)))
		currentRoutingModel := routingModel
		selection, scheduleDecision, _, err := h.tkSelectAccountWithSchedulerDispatchFallback(
			selectionCtx,
			reqLog,
			dispatchMappedModel,
			currentRoutingModel,
			"openai_chat_completions.dispatch_selection_fallback",
			tkSchedulerCapabilitySelectArgs{
				GroupID:              apiKey.GroupID,
				SessionHash:          sessionHash,
				FailedAccountIDs:     failedAccountIDs,
				Transport:            service.OpenAIUpstreamTransportAny,
				Capability:           service.OpenAIEndpointCapabilityChatCompletions,
				UseUpstreamTokenCost: true,
				Platform:             requestPlatform,
			},
		)
		if err != nil {
			if failoverClientGone(c) {
				reqLog.Info("openai_chat_completions.account_select_aborted_client_disconnected", zap.Error(err))
				return
			}
			reqLog.Warn("openai_chat_completions.account_select_failed",
				tkSelectionFailureLogFields(err,
					zap.Error(openAICompatibleSelectionErrorForLog(err, requestPlatform)),
					zap.Int("excluded_account_count", len(failedAccountIDs)),
				)...,
			)
			if len(failedAccountIDs) == 0 {
				status, errType, msg := openAICompatFirstAttemptSelectionFailure(c, h.gatewayService, apiKey, reqModel, reqModel, err)
				h.handleStreamingAwareError(c, status, errType, msg, streamStarted)
				return
			} else {
				if lastFailoverErr != nil {
					h.handleFailoverExhausted(c, lastFailoverErr, streamStarted)
				} else if lastPolicyFailure.denied() {
					respondCompositePoolAttemptPolicyFailure(c, lastPolicyFailure, func(cc *gin.Context, status int, code, message string) {
						h.handleStreamingAwareError(cc, status, code, message, streamStarted)
					})
				} else {
					h.handleStreamingAwareError(c, http.StatusBadGateway, "api_error", "Upstream request failed", streamStarted)
				}
				return
			}
		}
		if selection == nil || selection.Account == nil {
			status, errType, msg := openAICompatFirstAttemptSelectionFailure(c, h.gatewayService, apiKey, reqModel, reqModel, nil)
			h.handleStreamingAwareError(c, status, errType, msg, streamStarted)
			return
		}
		account := selection.Account
		service.ObserveSelectedAccountPool(selectionCtx, account)
		if !trafficProfileLogged {
			trafficProfileLogged = true
			tkLogTrafficProfileDecision(c, apiKey, subject.UserID, "/v1/chat/completions", reqModel, account)
		}
		if rejectSelectedAccountIfModerated(c, account.ID, selectionReleaseFunc(selection), h.openAISecurityAuditError) {
			return
		}
		sessionHash = ensureOpenAIPoolModeSessionHash(sessionHash, account)
		reqLog.Debug("openai_chat_completions.account_selected", zap.Int64("account_id", account.ID), zap.String("account_name", account.Name))
		_ = scheduleDecision
		setOpsSelectedAccountFrom(c, account)

		// composite 账号池请求的组 effort 策略在账号选定后按账号平台补齐；
		// 放在槽位获取前，deny/over-limit 可直接终止而不占槽。
		poolPolicyBody := body
		if cappedBody, changed, err := applyCompositePoolReasoningEffortPolicyForSelectedAccount(c, apiKey, account, body); err != nil {
			releaseCompositePoolSelection(selection)
			respondOpenAIReasoningEffortPolicyError(c, err, func(cc *gin.Context, status int, code, message string) {
				h.handleStreamingAwareError(cc, status, code, message, streamStarted)
			})
			return
		} else if changed {
			poolPolicyBody = cappedBody
		}

		// composite 账号池 per-attempt 平台策略：对实际选中平台补做 user×platform
		// 配额预检与渠道映射/限制（准入 CheckBillingEligibility 时池没有 resolved
		// 平台、这两个维度被跳过；不得只后扣不预检）。检查为纯读，不写 RPM/计数，
		// 不得以重复调用 CheckBillingEligibility 代替。deny 不占并发槽：无状态
		// 请求记 deniedPlatforms 后按 masked 候选池整平台重选；候选全部被业务
		// 限制时按原语义终止，不误报 model unsupported。（chat 无 prevID 状态，
		// 无 pinned 分支。）
		attemptPolicy := compositePoolAttemptPolicy{AttemptCtx: c.Request.Context(), Mapping: channelMapping}
		isPoolAttempt := false
		if compositePoolAttemptPolicyApplies(c, apiKey) {
			attemptPolicy = evaluateCompositePoolAttemptPolicy(
				c.Request.Context(), h.billingCacheService, h.gatewayService, apiKey, subscription, account, reqModel, false)
			isPoolAttempt = true
			if attemptPolicy.Failure.denied() {
				releaseCompositePoolSelection(selection)
				// streaming-aware writer：并发排队心跳可能已开始流，终止时不能拼 JSON。
				streamAwareWrite := func(cc *gin.Context, status int, code, message string) {
					h.handleStreamingAwareError(cc, status, code, message, streamStarted)
				}
				if attemptPolicy.Failure.deniesPlatform() {
					poolDenials.deny(account.Platform)
				}
				lastPolicyFailure = attemptPolicy.Failure
				// 同时排除该账号：下一轮 masked ctx 下 sticky 层对 excluded 账号
				// 提前返回（不 clear），不会把原 sticky 账号当 platform mismatch
				// 清掉粘性绑定；其它平台成功后按用户目标正常改绑。
				failedAccountIDs[account.ID] = struct{}{}
				retryCtx, ok := compositePoolSelectionRetryContext(c.Request.Context(), poolDenials)
				if !ok {
					respondCompositePoolAttemptPolicyFailure(c, attemptPolicy.Failure, streamAwareWrite)
					return
				}
				selectionCtx = retryCtx
				continue
			}
		}

		accountReleaseFunc, slotResult := h.acquireResponsesAccountSlot(c, apiKey.GroupID, sessionHash, selection, reqStream, &streamStarted, reqLog)
		if slotResult == openAISlotAcquireProfitVetoed {
			// 利润终检否决：排除该账号重新选号；否决次数达上限则按无可用账号终止。
			if !recordOpenAIProfitVeto(failedAccountIDs, account.ID, &profitVetoCount) {
				h.handleOpenAIProfitVetoExhausted(c, streamStarted, reqLog, profitVetoCount)
				return
			}
			continue
		}
		if slotResult != openAISlotAcquireOK {
			return
		}

		service.SetOpsLatencyMs(c, service.OpsRoutingLatencyMsKey, time.Since(routingStart).Milliseconds())
		forwardStart := time.Now()

		writerSizeBeforeForward := c.Writer.Size()
		result, err := func() (*service.OpenAIForwardResult, error) {
			defer func() {
				if accountReleaseFunc != nil {
					accountReleaseFunc()
				}
			}()
			prepareBody := func(executionAccount *service.Account, request protocolrouter.CanonicalRequest) []byte {
				forwardBody := request.Body()
				mapping := service.CandidateForwardMapping(attemptPolicy.AttemptCtx, channelMapping)
				if isPoolAttempt {
					forwardBody = poolPolicyBody
					mapping = attemptPolicy.Mapping
				}
				if mapping.Mapped {
					forwardBody = h.gatewayService.ReplaceModelInBody(forwardBody, mapping.MappedModel)
				}
				logOpenAIStudioChatImageRequestAudit(c, apiKey, subject.UserID, executionAccount, request.Body(), forwardBody)
				return forwardBody
			}
			service.BeginOpsFirstOutputAttempt(c)
			value, executeErr := service.ExecuteSelectedProtocol(
				attemptPolicy.AttemptCtx,
				h.protocolRouter,
				selection,
				account,
				h.gatewayService.ValidateProtocolEndpoint,
				h.gatewayService.LoadProtocolExecutionAccount,
				h.candidateProtocolExecutors(c, service.ProtocolExecutors{
					NonGoverned: func(executionCtx context.Context, account *service.Account, _ protocolrouter.Plan, request protocolrouter.CanonicalRequest) (any, error) {
						return h.gatewayService.ForwardAsChatCompletionsDispatched(executionCtx, c, account, prepareBody(account, request), promptCacheKey, dispatchMappedModel)
					},
					ChatIdentity: func(executionCtx context.Context, account *service.Account, plan protocolrouter.Plan, request protocolrouter.CanonicalRequest) (any, error) {
						service.SetActualOpenAIUpstreamEndpoint(c, protocolPlanEndpoint(plan.Endpoint()))
						return h.gatewayService.ForwardAsChatCompletionsDispatched(executionCtx, c, account, prepareBody(account, request), promptCacheKey, dispatchMappedModel)
					},
					ChatToResponses: func(executionCtx context.Context, account *service.Account, plan protocolrouter.Plan, request protocolrouter.CanonicalRequest) (any, error) {
						service.SetActualOpenAIUpstreamEndpoint(c, protocolPlanEndpoint(plan.Endpoint()))
						return h.gatewayService.ForwardAsChatCompletions(executionCtx, c, account, prepareBody(account, request), promptCacheKey, dispatchMappedModel)
					},
					ChatToMessages: func(executionCtx context.Context, account *service.Account, plan protocolrouter.Plan, request protocolrouter.CanonicalRequest) (any, error) {
						service.SetActualOpenAIUpstreamEndpoint(c, protocolPlanEndpoint(plan.Endpoint()))
						return h.gatewayService.ForwardAsChatCompletions(executionCtx, c, account, prepareBody(account, request), promptCacheKey, dispatchMappedModel)
					},
					ChatToGemini: func(executionCtx context.Context, account *service.Account, plan protocolrouter.Plan, request protocolrouter.CanonicalRequest) (any, error) {
						service.SetActualOpenAIUpstreamEndpoint(c, protocolPlanEndpoint(plan.Endpoint()))
						forwardBody := prepareBody(account, request)
						return executeOpenAIGeminiRoute(
							plan.GeminiProfile(),
							func() (*service.ForwardResult, error) {
								if h.antigravityGatewayService == nil {
									return nil, service.ErrProtocolRouteUnavailable
								}
								return h.antigravityGatewayService.ForwardAsChatCompletions(executionCtx, c, account, forwardBody, nil)
							},
							func() (*service.ForwardResult, error) {
								if h.geminiCompatService == nil {
									return nil, service.ErrProtocolRouteUnavailable
								}
								return h.geminiCompatService.ForwardAsChatCompletions(executionCtx, c, account, forwardBody)
							},
						)
					},
				}),
			)
			if value == nil {
				return nil, executeErr
			}
			result, _ := value.(*service.OpenAIForwardResult)
			return result, executeErr
		}()
		h.recordCyberPolicyIfMarked(c, apiKey, account, subscription, reqModel, err != nil, body, clientRequestedUsageFields(c, channelMapping, reqModel, ""), service.HashUsageRequestPayload(body))

		forwardDurationMs := time.Since(forwardStart).Milliseconds()
		upstreamLatencyMs, _ := getContextInt64(c, service.OpsUpstreamLatencyMsKey)
		responseLatencyMs := forwardDurationMs
		if upstreamLatencyMs > 0 && forwardDurationMs > upstreamLatencyMs {
			responseLatencyMs = forwardDurationMs - upstreamLatencyMs
		}
		service.SetOpsLatencyMs(c, service.OpsResponseLatencyMsKey, responseLatencyMs)
		if err == nil && result != nil && result.FirstTokenMs != nil {
			service.SetOpsLatencyMs(c, service.OpsTimeToFirstTokenMsKey, int64(*result.FirstTokenMs))
		}
		// #5148 对齐：错误返回携带的部分 result（流中断前上游已计量的 usage）照常
		// 入账；failover 错误恒定 result=nil，不会重复计费。
		submitChatUsage := func(res *service.OpenAIForwardResult) {
			h.tkSubmitHTTPForwardUsage(res, tkHTTPForwardUsageSubmitInput{
				C:                  c,
				APIKey:             apiKey,
				Account:            account,
				Subscription:       subscription,
				Subject:            subject,
				Hold:               hold,
				Body:               body,
				ReqModel:           reqModel,
				PricingAt:          pricingAt,
				ChannelMapping:     channelMapping,
				LogComponent:       "handler.openai_gateway.chat_completions",
				LogFailedEventName: "openai_chat_completions.record_usage_failed",
				ForwardErr:         err,
			})
		}
		if err != nil {
			if result != nil && result.ImageCount > 0 {
				reqLog.Warn("openai_chat_completions.forward_partial_error_with_image_result",
					zap.Int64("account_id", account.ID),
					zap.Int("image_count", result.ImageCount),
					zap.Error(err),
				)
			} else {
				var failoverErr *service.UpstreamFailoverError
				if errors.As(err, &failoverErr) {
					if failoverClientGone(c) {
						reqLog.Info("openai_chat_completions.failover_aborted_client_disconnected",
							zap.Int64("account_id", account.ID),
							zap.Int("upstream_status", failoverErr.StatusCode),
						)
						return
					}
					if c.Writer.Size() != writerSizeBeforeForward {
						h.gatewayService.ObserveOpenAIAccountHealthFailure(c.Request.Context(), account, err)
						h.handleFailoverExhausted(c, failoverErr, true)
						return
					}
					if failoverErr.ShouldReportAccountScheduleFailure() {
						h.gatewayService.ReportOpenAIAccountScheduleResult(account, openAIAccountScheduleModel(c, account, reqModel, false, nil), false, nil, err)
					}
					if !failoverErr.ShouldRetryNextAccount() {
						h.handleFailoverExhausted(c, failoverErr, streamStarted)
						return
					}
					// Pool mode: retry on the same account
					if failoverErr.RetryableOnSameAccount {
						retryLimit := effectiveSameAccountRetryLimit(failoverErr, account)
						if sameAccountRetryAllowed(failoverErr, sameAccountRetryCount[account.ID], retryLimit) {
							sameAccountRetryCount[account.ID]++
							retryDelay := sameAccountRetryDelayFor(failoverErr, sameAccountRetryCount[account.ID])
							retryFields := appendUpstreamRetryAfterField([]zap.Field{
								zap.Int64("account_id", account.ID),
								zap.Int("upstream_status", failoverErr.StatusCode),
								zap.Int("retry_limit", sameAccountRetryLogLimit(failoverErr, retryLimit)),
								zap.Int("retry_count", sameAccountRetryCount[account.ID]),
								zap.Duration("retry_delay", retryDelay),
								zap.Duration("retry_budget_remaining", sameAccountRetryBudgetRemaining(failoverErr)),
							}, failoverErr)
							reqLog.Warn("openai_chat_completions.pool_mode_same_account_retry", retryFields...)
							select {
							case <-c.Request.Context().Done():
								return
							case <-time.After(retryDelay):
							}
							continue
						}
					}
					h.gatewayService.RecordOpenAIAccountSwitch()
					failedAccountIDs[account.ID] = struct{}{}
					lastFailoverErr = failoverErr
					maxAccountSwitches = service.CandidateChatSwitchLimit(c.Request.Context(), maxAccountSwitches)
					if switchCount >= maxAccountSwitches {
						h.handleFailoverExhausted(c, failoverErr, streamStarted)
						return
					}
					switchCount++
					if !service.ShouldBypassOAuth429StormForPoolEscalation(selectionCtx, service.RecordPoolOverloadAccountSwitch(selectionCtx, account, failoverErr, switchCount)) &&
						h.gatewayService.ShouldStopOpenAIOAuth429Failover(account, failoverErr.StatusCode, switchCount, &oauth429FailoverState) {
						h.handleFailoverExhausted(c, failoverErr, streamStarted)
						return
					}
					switchFields := appendUpstreamRetryAfterField([]zap.Field{
						zap.Int64("account_id", account.ID),
						zap.Int("upstream_status", failoverErr.StatusCode),
						zap.Int("switch_count", switchCount),
						zap.Int("max_switches", maxAccountSwitches),
					}, failoverErr)
					reqLog.Warn("openai_chat_completions.upstream_failover_switching", switchFields...)
					continue
				}
				h.gatewayService.ReportOpenAIAccountScheduleResult(account, openAIAccountScheduleModel(c, account, reqModel, false, nil), false, nil, err)
				// Preserve upstream NewAPIRelayError detail for newapi accounts (mirrors
				// the /v1/responses handler): without this branch the fallback below
				// masks the adaptor's structured error (402 insufficient balance,
				// 429 rate limit, …) as a generic 502 "Upstream request failed" —
				// the 2026-06-11 DeepSeek prod incident shape. The sibling block
				// further down (after the else) is only reachable on the
				// image-partial-result path and never fires for plain chat errors.
				if TkTryWriteNewAPIRelayErrorJSON(c, err, streamStarted, writerSizeBeforeForward) {
					reqLog.Warn("openai_chat_completions.forward_failed",
						zap.Int64("account_id", account.ID),
						zap.Bool("fallback_error_response_written", false),
						zap.Error(err),
					)
					submitChatUsage(result)
					return
				}
				upstreamErrorAlreadyCommunicated := openAIForwardErrorAlreadyCommunicated(c, writerSizeBeforeForward, err)
				wroteFallback := false
				if !upstreamErrorAlreadyCommunicated {
					wroteFallback = h.ensureOpenAIStreamReadErrorResponse(c, err, streamStarted)
					if !wroteFallback {
						wroteFallback = h.ensureForwardErrorResponseForError(c, err, streamStarted)
					}
				}
				reqLog.Warn("openai_chat_completions.forward_failed",
					zap.Int64("account_id", account.ID),
					zap.Bool("fallback_error_response_written", wroteFallback),
					zap.Bool("upstream_error_response_already_written", upstreamErrorAlreadyCommunicated),
					zap.Error(err),
				)
				submitChatUsage(result)
				return
			}
		}
		if result != nil {
			h.gatewayService.ReportOpenAIAccountScheduleResult(account, openAIAccountScheduleModel(c, account, reqModel, false, result), true, result.FirstTokenMsForAccountScheduling())
		} else {
			h.gatewayService.ReportOpenAIAccountScheduleResult(account, openAIAccountScheduleModel(c, account, reqModel, false, result), true, nil)
		}

		submitChatUsage(result)
		reqLog.Debug("openai_chat_completions.request_completed",
			zap.Int64("account_id", account.ID),
			zap.Int("switch_count", switchCount),
		)
		return
	}
}

// resolveOpenAIUpstreamEndpoint returns the actual upstream endpoint for an
// OpenAI-compatible account. A forwarding result is authoritative because a
// single inbound route may choose raw Chat or a Responses bridge at runtime.
// The account-based derivation remains as a fallback for existing callers and
// forwarding paths that do not report their endpoint yet.
func resolveOpenAIUpstreamEndpoint(c *gin.Context, account *service.Account, result *service.OpenAIForwardResult) string {
	if result != nil {
		if facts, ok := result.ProtocolRouteFacts(); ok {
			return facts.UpstreamEndpoint()
		}
		if endpoint := strings.TrimSpace(result.UpstreamEndpoint); endpoint != "" {
			return endpoint
		}
	}
	if endpoint := service.GetActualOpenAIUpstreamEndpoint(c); endpoint != "" {
		return endpoint
	}
	return GetUpstreamEndpoint(c, account.Platform)
}
