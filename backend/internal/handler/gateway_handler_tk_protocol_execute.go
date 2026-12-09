package handler

import (
	"context"

	"github.com/Wei-Shaw/sub2api/internal/engine/protocolrouter"
	"github.com/Wei-Shaw/sub2api/internal/service"

	"github.com/gin-gonic/gin"
)

const gatewayDelegatedOpenAIAttempt = "gateway_delegated_openai_attempt"

func prepareGatewayMessagesExecution(
	c *gin.Context,
	gatewayService *service.GatewayService,
	account *service.Account,
	apiKey *service.APIKey,
	parsed *service.ParsedRequest,
	mapping service.ChannelMappingResult,
	request protocolrouter.CanonicalRequest,
) (*service.ParsedRequest, []byte, error) {
	executionParsed := *parsed
	body := request.Body()
	if compositePoolAttemptPolicyApplies(c, apiKey) {
		capped, _, err := applyCompositePoolAnthropicReasoningEffortPolicy(apiKey, account, body)
		if err != nil {
			return nil, nil, err
		}
		body = capped
	}
	if err := executionParsed.ReplaceBody(body); err != nil {
		return nil, nil, err
	}
	if mapping.Mapped {
		executionParsed.Model = mapping.MappedModel
		if err := executionParsed.ReplaceBody(gatewayService.ReplaceModelInBody(executionParsed.Body.Bytes(), mapping.MappedModel)); err != nil {
			return nil, nil, err
		}
	}
	if err := executionParsed.ReplaceBody(gatewayService.ApplyBedrockCCCompat(c, executionParsed.Body.Bytes(), executionParsed.Model, account, apiKey.GroupID)); err != nil {
		return nil, nil, err
	}
	c.Set("parsed_request", &executionParsed)
	return &executionParsed, executionParsed.Body.Bytes(), nil
}

func (h *GatewayHandler) tkAttachMessagesProtocolRouting(c *gin.Context, model string, stream bool, body []byte) error {
	// Admission already parsed this exact document; reuse it unless the handler
	// changed model, stream or body.
	if existing, ok := service.ReuseParsedCanonicalRequest(c.Request.Context(), protocolrouter.ProtocolMessages, protocolrouter.ResponsesPathNone, model, stream, body); ok {
		c.Request = c.Request.WithContext(service.WithProtocolRouting(c.Request.Context(), h.protocolRouter, existing))
		return nil
	}
	canonicalRequest, err := newCanonicalProtocolRequest(
		protocolrouter.ProtocolMessages,
		protocolrouter.ResponsesPathNone,
		model,
		stream,
		body,
	)
	if err != nil {
		return err
	}
	c.Request = c.Request.WithContext(service.WithProtocolRouting(c.Request.Context(), h.protocolRouter, canonicalRequest))
	return nil
}

func (h *GatewayHandler) executeMessagesSelectedProtocol(
	c *gin.Context,
	requestCtx context.Context,
	selection *service.AccountSelectionResult,
	account *service.Account,
	apiKey *service.APIKey,
	attemptParsedReq *service.ParsedRequest,
	channelMapping service.ChannelMappingResult,
	hasBoundSession bool,
) (*service.ForwardResult, error) {
	channelMapping = service.CandidateForwardMapping(requestCtx, channelMapping)
	service.BeginOpsFirstOutputAttempt(c)
	value, executeErr := service.ExecuteSelectedProtocol(
		requestCtx,
		h.protocolRouter,
		selection,
		account,
		h.gatewayService.ValidateProtocolEndpoint,
		h.gatewayService.LoadProtocolExecutionAccount,
		service.ProtocolExecutors{
			ObserveOutcome: h.gatewayService.TKRecordProtocolOutcome,
			NonGoverned: func(executionCtx context.Context, account *service.Account, _ protocolrouter.Plan, request protocolrouter.CanonicalRequest) (any, error) {
				executionParsedReq, attemptBody, prepareErr := prepareGatewayMessagesExecution(c, h.gatewayService, account, apiKey, attemptParsedReq, channelMapping, request)
				if prepareErr != nil {
					return nil, prepareErr
				}

				if account.Platform == service.PlatformAntigravity && account.Type != service.AccountTypeAPIKey {
					return h.antigravityGatewayService.Forward(executionCtx, c, account, attemptBody, hasBoundSession)
				}
				return h.gatewayService.Forward(executionCtx, c, account, executionParsedReq)
			},
			MessagesIdentity: func(executionCtx context.Context, account *service.Account, plan protocolrouter.Plan, request protocolrouter.CanonicalRequest) (any, error) {
				executionParsedReq, _, prepareErr := prepareGatewayMessagesExecution(c, h.gatewayService, account, apiKey, attemptParsedReq, channelMapping, request)
				if prepareErr != nil {
					return nil, prepareErr
				}
				setActualUpstreamEndpoint(c, protocolPlanEndpoint(plan.Endpoint()))

				return h.gatewayService.Forward(executionCtx, c, account, executionParsedReq)
			},
			MessagesToResponses: func(executionCtx context.Context, account *service.Account, plan protocolrouter.Plan, request protocolrouter.CanonicalRequest) (any, error) {
				_, attemptBody, prepareErr := prepareGatewayMessagesExecution(c, h.gatewayService, account, apiKey, attemptParsedReq, channelMapping, request)
				if prepareErr != nil {
					return nil, prepareErr
				}
				setActualUpstreamEndpoint(c, protocolPlanEndpoint(plan.Endpoint()))
				openAIResult, forwardErr := h.openAIGatewayService.ForwardAsAnthropic(executionCtx, c, account, attemptBody, "", channelMapping.MappedModel)
				return service.ForwardResultFromOpenAI(openAIResult), forwardErr
			},
			MessagesToChat: func(executionCtx context.Context, account *service.Account, plan protocolrouter.Plan, request protocolrouter.CanonicalRequest) (any, error) {
				_, attemptBody, prepareErr := prepareGatewayMessagesExecution(c, h.gatewayService, account, apiKey, attemptParsedReq, channelMapping, request)
				if prepareErr != nil {
					return nil, prepareErr
				}
				setActualUpstreamEndpoint(c, protocolPlanEndpoint(plan.Endpoint()))
				openAIResult, forwardErr := h.openAIGatewayService.ForwardAsAnthropicDispatched(executionCtx, c, account, attemptBody, "", channelMapping.MappedModel)
				return service.ForwardResultFromOpenAI(openAIResult), forwardErr
			},
			MessagesToGemini: func(executionCtx context.Context, account *service.Account, plan protocolrouter.Plan, request protocolrouter.CanonicalRequest) (any, error) {
				_, attemptBody, prepareErr := prepareGatewayMessagesExecution(c, h.gatewayService, account, apiKey, attemptParsedReq, channelMapping, request)
				if prepareErr != nil {
					return nil, prepareErr
				}
				setActualUpstreamEndpoint(c, protocolPlanEndpoint(plan.Endpoint()))
				return service.ExecuteGeminiProtocolProfile(
					plan.GeminiProfile(),
					func() (*service.ForwardResult, error) {
						return h.antigravityGatewayService.Forward(executionCtx, c, account, attemptBody, hasBoundSession)
					},
					func() (*service.ForwardResult, error) {
						return h.geminiCompatService.Forward(executionCtx, c, account, attemptBody)
					},
				)
			},
		},
	)
	var result *service.ForwardResult
	if value != nil {
		result, _ = value.(*service.ForwardResult)
	}
	return result, executeErr
}

func (h *GatewayHandler) selectedTextForwardBody(c *gin.Context, apiKey *service.APIKey, account *service.Account, mapping service.ChannelMappingResult, body []byte) ([]byte, error) {
	body, _, err := applyCompositePoolReasoningEffortPolicyForSelectedAccount(c, apiKey, account, body)
	if err != nil {
		return nil, err
	}
	if mapping.Mapped {
		body = h.gatewayService.ReplaceModelInBody(body, mapping.MappedModel)
	}
	return body, nil
}
