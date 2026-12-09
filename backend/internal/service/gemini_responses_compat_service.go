package service

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/pkg/apicompat"
	"github.com/Wei-Shaw/sub2api/internal/pkg/logger"
	"github.com/Wei-Shaw/sub2api/internal/util/responseheaders"
	"github.com/gin-gonic/gin"
	"github.com/tidwall/gjson"
)

type geminiOpenAIProtocol int

const (
	geminiOpenAIProtocolChatCompletions geminiOpenAIProtocol = iota
	geminiOpenAIProtocolResponses
)

type geminiOpenAIForwardOptions struct {
	protocol           geminiOpenAIProtocol
	responseFormat     json.RawMessage
	includeUsage       bool
	clientToolMapping  apicompat.ResponsesClientToolMapping
	storeResponseState bool
	resolvedInputItems []json.RawMessage
}

// ForwardAsResponses serves OpenAI Responses clients through Gemini-native
// generateContent endpoints. It reuses the existing Anthropic compat bridge:
// Responses -> Anthropic -> Gemini upstream -> Anthropic -> Responses.
func (s *GeminiMessagesCompatService) ForwardAsResponses(
	ctx context.Context,
	c *gin.Context,
	account *Account,
	body []byte,
) (*ForwardResult, error) {
	ctx = bindGoogleGeneric403Request(c, ctx)
	startTime := time.Now()
	beginGeminiImageOutputObservation(c)

	normalizedBody, normalized, err := normalizeOpenAIResponsesLegacyIngressWithConfig(s.cfg, body)
	if err != nil {
		return nil, s.writeGeminiResponsesError(c, http.StatusBadRequest, "invalid_request_error", "", "", err.Error())
	}
	if normalized {
		body = normalizedBody
	}

	resolvedBody, resolvedInputItems, shouldStore, prevID, err := s.resolveGeminiResponsesPreviousHistory(ctx, c, body)
	if err != nil {
		if errors.Is(err, ErrGeminiResponsesStateNotFound) {
			return nil, s.writeGeminiResponsesError(
				c,
				http.StatusBadRequest,
				"invalid_request_error",
				"previous_response_not_found",
				"previous_response_id",
				fmt.Sprintf("Previous response with id %q not found.", prevID),
			)
		}
		if prevID != "" {
			return nil, s.writeGeminiResponsesError(c, http.StatusServiceUnavailable, "api_error", "server_error", "", "Failed to load previous response state")
		}
		return nil, s.writeGeminiResponsesError(c, http.StatusBadRequest, "invalid_request_error", "", "", err.Error())
	}

	adaptedBody, clientToolMapping, err := adaptResponsesClientToolsForAnthropic(resolvedBody)
	if err != nil {
		return nil, s.writeGeminiResponsesError(c, http.StatusBadRequest, "invalid_request_error", "", "", err.Error())
	}

	var responsesReq apicompat.ResponsesRequest
	if err := json.Unmarshal(adaptedBody, &responsesReq); err != nil {
		return nil, s.writeGeminiResponsesError(c, http.StatusBadRequest, "invalid_request_error", "", "", "Failed to parse request body")
	}
	if strings.TrimSpace(responsesReq.Model) == "" {
		return nil, s.writeGeminiResponsesError(c, http.StatusBadRequest, "invalid_request_error", "", "model", "model is required")
	}

	originalModel := responsesReq.Model
	clientStream := responsesReq.Stream

	chatReq, err := apicompat.ResponsesToChatCompletionsRequest(&responsesReq)
	if err != nil {
		return nil, s.writeResponsesCompatError(c, http.StatusBadRequest, "invalid_request_error", err.Error())
	}
	chatReq.Stream = clientStream
	chatBody, err := json.Marshal(chatReq)
	if err != nil {
		return nil, fmt.Errorf("marshal responses chat bridge: %w", err)
	}
	chatBody, err = preserveGeminiCompatOptions(body, chatBody)
	if err != nil {
		return nil, s.writeResponsesCompatError(c, http.StatusBadRequest, "invalid_request_error", err.Error())
	}

	return s.forwardClaudeBodyAsResponses(ctx, c, account, chatBody, originalModel, clientStream, startTime, body, geminiOpenAIForwardOptions{clientToolMapping: clientToolMapping, storeResponseState: shouldStore, resolvedInputItems: resolvedInputItems})
}

func (s *GeminiMessagesCompatService) forwardClaudeBodyAsResponses(
	ctx context.Context,
	c *gin.Context,
	account *Account,
	claudeBody []byte,
	originalModel string,
	clientStream bool,
	startTime time.Time,
	originalResponsesBody []byte,
	opts geminiOpenAIForwardOptions,
) (*ForwardResult, error) {
	var req struct {
		Model string `json:"model"`
	}
	if err := json.Unmarshal(claudeBody, &req); err != nil {
		return nil, s.writeResponsesCompatError(c, http.StatusBadRequest, "invalid_request_error", "Failed to parse request body")
	}
	if strings.TrimSpace(req.Model) == "" {
		return nil, s.writeResponsesCompatError(c, http.StatusBadRequest, "invalid_request_error", "model is required")
	}

	mappedModel, requestModel := resolveGeminiForwardModels(account, req.Model)

	// OpenAI /v1/responses ingress must keep OpenAI envelope on pricing-gate errors.
	if !s.tkPricedServingGate(ctx, c, tkGateWireOpenAI, account.Platform, originalModel, originalModel) {
		return nil, fmt.Errorf("priced serving gate: model %q not priced for platform %q", originalModel, account.Platform)
	}

	geminiReq, err := convertChatCompletionsToGeminiGenerateContent(claudeBody, mappedModel)
	if err != nil {
		return nil, s.writeResponsesCompatError(c, http.StatusBadRequest, "invalid_request_error", err.Error())
	}
	geminiReq = applyGeminiChatResponseFormat(geminiReq, json.RawMessage(gjson.GetBytes(originalResponsesBody, "text.format").Raw), mappedModel)
	geminiReq = ensureGeminiFunctionCallThoughtSignatures(geminiReq)
	if geminiChatForwardsReasoningEffort(mappedModel) {
		effort := gjson.GetBytes(claudeBody, "reasoning_effort").String()
		geminiReq = applyGeminiCompatThinkingConfig(geminiReq, chatReasoningEffortClaudeBody(effort), mappedModel, clientStream)
	}
	geminiReq, imageCanvas, err := prepareGeminiWebImageCanvas(account, mappedModel, geminiReq)
	if err != nil {
		return nil, s.writeResponsesCompatError(c, http.StatusBadRequest, "invalid_request_error", err.Error())
	}

	proxyURL := ""
	if account.ProxyID != nil && account.Proxy != nil {
		proxyURL = account.Proxy.URL()
	}

	useUpstreamStream := clientStream
	if account.Type == AccountTypeOAuth && !clientStream && strings.TrimSpace(account.GetCredential("project_id")) != "" {
		useUpstreamStream = true
	}

	buildReq, requestIDHeader := s.buildGeminiChatCompletionsUpstreamRequestFunc(
		account,
		mappedModel,
		requestModel,
		geminiReq,
		clientStream,
		useUpstreamStream,
	)

	// TK: non-stream attempts outlive a client disconnect (gemini_nonstream_detach_tk.go).
	upstreamCtx, releaseUpstreamCtx := tkGeminiNonStreamUpstreamContext(ctx, clientStream)
	defer releaseUpstreamCtx()

	var resp *http.Response
	for attempt := 1; attempt <= geminiMaxRetries; attempt++ {
		if err := tkGeminiCallerGoneBeforeRetry(ctx, attempt); err != nil {
			return nil, err
		}
		upstreamReq, idHeader, err := buildReq(upstreamCtx)
		if err != nil {
			if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
				return nil, err
			}
			return nil, s.writeResponsesCompatError(c, http.StatusBadGateway, "upstream_error", err.Error())
		}
		requestIDHeader = idHeader

		hwka := s.beginSSECommentHeaderWaitKeepalive(c, clientStream)
		resp, err = s.httpUpstream.Do(upstreamReq, proxyURL, account.ID, account.Concurrency)
		hwka.stop()
		if err != nil {
			safeErr := sanitizeUpstreamErrorMessage(err.Error())
			appendOpsUpstreamError(c, OpsUpstreamErrorEvent{
				Platform:           account.Platform,
				AccountID:          account.ID,
				AccountName:        account.Name,
				UpstreamStatusCode: 0,
				Kind:               "request_error",
				Message:            safeErr,
			})
			if attempt < geminiMaxRetries {
				logger.LegacyPrintf("service.gemini_responses_compat", "Gemini account %d: upstream request failed, retry %d/%d: %v", account.ID, attempt, geminiMaxRetries, err)
				sleepGeminiBackoff(attempt)
				continue
			}
			setOpsUpstreamError(c, 0, safeErr, "")
			return nil, candidateTransportFailure(ctx, s.writeResponsesCompatError(c, http.StatusBadGateway, "upstream_error", "Upstream request failed after retries: "+safeErr), err)
		}

		if matched, rebuilt := s.checkErrorPolicyInLoop(ctx, account, resp, req.Model); matched {
			resp = rebuilt
			break
		} else {
			resp = rebuilt
		}

		if resp.StatusCode >= 400 && s.shouldRetryGeminiUpstreamError(account, resp.StatusCode) {
			respBody := s.readUpstreamErrorBody(resp)
			_ = resp.Body.Close()
			if resp.StatusCode == http.StatusForbidden && isGeminiInsufficientScope(resp.Header, respBody) {
				resp = &http.Response{
					StatusCode: resp.StatusCode,
					Header:     resp.Header.Clone(),
					Body:       io.NopCloser(bytes.NewReader(respBody)),
				}
				break
			}
			if resp.StatusCode == http.StatusTooManyRequests {
				s.handleGeminiUpstreamError(ctx, account, resp.StatusCode, resp.Header, respBody)
			}
			if attempt < geminiMaxRetries {
				upstreamReqID := resp.Header.Get(requestIDHeader)
				if upstreamReqID == "" {
					upstreamReqID = resp.Header.Get("x-goog-request-id")
				}
				upstreamMsg := strings.TrimSpace(extractUpstreamErrorMessage(respBody))
				upstreamMsg = sanitizeUpstreamErrorMessage(upstreamMsg)
				appendOpsUpstreamError(c, OpsUpstreamErrorEvent{
					Platform:           account.Platform,
					AccountID:          account.ID,
					AccountName:        account.Name,
					UpstreamStatusCode: resp.StatusCode,
					UpstreamRequestID:  upstreamReqID,
					Kind:               "retry",
					Message:            upstreamMsg,
				})
				logger.LegacyPrintf("service.gemini_responses_compat", "Gemini account %d: upstream status %d, retry %d/%d", account.ID, resp.StatusCode, attempt, geminiMaxRetries)
				sleepGeminiBackoff(attempt)
				continue
			}
			resp = &http.Response{
				StatusCode: resp.StatusCode,
				Header:     resp.Header.Clone(),
				Body:       io.NopCloser(bytes.NewReader(respBody)),
			}
			break
		}

		break
	}
	defer func() { _ = resp.Body.Close() }()
	if err := imageCanvas.apply(ctx, resp); err != nil {
		return nil, s.writeResponsesCompatError(c, http.StatusBadGateway, "api_error", "Gemini Web image processing failed; generation was not retried")
	}

	requestID := resp.Header.Get(requestIDHeader)
	if requestID == "" {
		requestID = resp.Header.Get("x-goog-request-id")
	}
	reasoningEffort := ExtractResponsesReasoningEffortFromBody(originalResponsesBody)
	reasoningEffort = ApplyThinkingEnabledFallback(reasoningEffort, originalResponsesBody, mappedModel)

	if resp.StatusCode >= 400 {
		respBody := s.readUpstreamErrorBody(resp)
		if geminiWebMissingAccountReferenceClientFault(account, resp.StatusCode, respBody) {
			appendOpsUpstreamError(c, OpsUpstreamErrorEvent{
				Platform:           account.Platform,
				AccountID:          account.ID,
				AccountName:        account.Name,
				UpstreamStatusCode: resp.StatusCode,
				UpstreamRequestID:  requestID,
				Kind:               "http_error",
				Message:            "Missing Gemini Web account reference",
			})
			return nil, s.writeResponsesCompatError(c, http.StatusBadRequest, "invalid_request_error", "Missing Gemini Web account reference")
		}
		{
			s.handleGeminiUpstreamError(ctx, account, resp.StatusCode, resp.Header, respBody)
		}
		evBody := unwrapIfNeeded(account.Type == AccountTypeOAuth, respBody)
		if resp.StatusCode == http.StatusForbidden && googleGeneric403StopsFailover(ctx) {
			return nil, s.writeGoogleGeneric403Passthrough(c, account, resp.StatusCode, requestID, evBody)
		}

		if s.shouldFailoverGeminiUpstreamError(resp.StatusCode) {
			upstreamMsg := sanitizeUpstreamErrorMessage(strings.TrimSpace(extractUpstreamErrorMessage(evBody)))
			appendOpsUpstreamError(c, OpsUpstreamErrorEvent{
				Platform:           account.Platform,
				AccountID:          account.ID,
				AccountName:        account.Name,
				UpstreamStatusCode: resp.StatusCode,
				UpstreamRequestID:  requestID,
				Kind:               "failover",
				Message:            upstreamMsg,
			})
			return nil, newUpstreamFailoverError(resp.StatusCode, resp.Header, evBody)
		}

		return nil, s.writeGeminiResponsesMappedError(c, account, resp.StatusCode, requestID, evBody)
	}

	if requestID != "" {
		c.Header("x-request-id", requestID)
	}
	var usage *ClaudeUsage
	var responseErr error
	var firstTokenMs *int
	if clientStream {
		streamRes, err := s.handleResponsesStreamingResponseFromGemini(ctx, c, resp, startTime, originalModel, account.Type == AccountTypeOAuth, opts)
		if streamRes == nil {
			return nil, err
		}
		responseErr = err
		usage = streamRes.usage
		firstTokenMs = streamRes.firstTokenMs
	} else if useUpstreamStream {
		collected, usageObj, _, err := collectGeminiSSE(resp.Body, account.Type == AccountTypeOAuth)
		if err != nil {
			return nil, s.writeResponsesCompatError(c, http.StatusBadGateway, "upstream_error", "Failed to read upstream stream")
		}
		collectedBytes, _ := json.Marshal(collected)
		s.markGeminiCompatPolicySignal(c, collectedBytes, false)
		observeGeminiImageOutputs(c, collectedBytes)
		stashGeminiWebEstimateResponseBody(c, collectedBytes)
		responsesResp, usageObj2, err := geminiResponseToResponses(collected, originalModel, collectedBytes, usageObj)
		if err != nil {
			if errors.Is(err, errGeminiImageModelEmpty) {
				setOpsUpstreamError(c, http.StatusBadGateway, err.Error(), summarizeGeminiEmptyImageBody(collectedBytes))
				return nil, &UpstreamFailoverError{
					StatusCode:             http.StatusBadGateway,
					ResponseBody:           collectedBytes,
					RetryableOnSameAccount: true,
				}
			}
			return nil, s.writeResponsesCompatError(c, http.StatusBadGateway, "upstream_error", "Failed to parse upstream response")
		}
		if s.responseHeaderFilter != nil {
			responseheaders.WriteFilteredHeaders(c.Writer.Header(), resp.Header, s.responseHeaderFilter)
		}
		c.Writer.Header().Set("Content-Type", "application/json; charset=utf-8")
		if err := s.writeGeminiResponsesJSON(ctx, c, responsesResp, opts); err != nil {
			return nil, err
		}
		usage = usageObj2
	} else {
		usageResp, err := s.handleResponsesNonStreamingResponseFromGemini(ctx, c, resp, originalModel, account.Type == AccountTypeOAuth, opts)
		if err != nil {
			return nil, err
		}
		usage = usageResp
	}

	if usage == nil {
		usage = &ClaudeUsage{}
	}
	tkGeminiMarkClientGoneAfterNonStream(c, ctx, clientStream)

	imageCount := resolveGeminiImageCount(c, originalModel, mappedModel)
	imageInputSize := s.extractImageInputSize(claudeBody)
	imageSize := normalizeOpenAIImageSizeTier(imageInputSize)

	result := &ForwardResult{
		RequestID:        requestID,
		Usage:            *usage,
		Model:            originalModel,
		UpstreamModel:    mappedModel,
		Stream:           clientStream,
		Duration:         time.Since(startTime),
		FirstTokenMs:     firstTokenMs,
		ReasoningEffort:  reasoningEffort,
		ImageCount:       imageCount,
		ImageSize:        imageSize,
		ImageInputSize:   imageInputSize,
		ClientDisconnect: false,
	}
	applyGeminiWebTextUsageEstimate(c, account, result, geminiReq, responseErr)
	return result, responseErr
}

func (s *GeminiMessagesCompatService) handleResponsesNonStreamingResponseFromGemini(
	ctx context.Context,
	c *gin.Context,
	resp *http.Response,
	originalModel string,
	isOAuth bool,
	opts geminiOpenAIForwardOptions,
) (*ClaudeUsage, error) {
	respBody, err := ReadUpstreamResponseBody(resp.Body, s.cfg, c, openAITooLargeError)
	if err != nil {
		return nil, err
	}
	if isOAuth {
		if unwrappedBody, uwErr := unwrapGeminiResponse(respBody); uwErr == nil {
			respBody = unwrappedBody
		}
	}

	observeGeminiImageOutputs(c, respBody)
	s.markGeminiCompatPolicySignal(c, respBody, false)
	var geminiResp map[string]any
	if err := json.Unmarshal(respBody, &geminiResp); err != nil {
		return nil, s.writeResponsesCompatError(c, http.StatusBadGateway, "upstream_error", "Failed to parse upstream response")
	}

	responsesResp, usage, err := geminiResponseToResponses(geminiResp, originalModel, respBody, nil)
	if err != nil {
		if errors.Is(err, errGeminiImageModelEmpty) {
			setOpsUpstreamError(c, http.StatusBadGateway, err.Error(), summarizeGeminiEmptyImageBody(respBody))
			return nil, &UpstreamFailoverError{
				StatusCode:             http.StatusBadGateway,
				ResponseBody:           respBody,
				RetryableOnSameAccount: true,
			}
		}
		return nil, s.writeResponsesCompatError(c, http.StatusBadGateway, "upstream_error", "Failed to parse upstream response")
	}

	if s.responseHeaderFilter != nil {
		responseheaders.WriteFilteredHeaders(c.Writer.Header(), resp.Header, s.responseHeaderFilter)
	}
	c.Writer.Header().Set("Content-Type", "application/json; charset=utf-8")
	if err := s.writeGeminiResponsesJSON(ctx, c, responsesResp, opts); err != nil {
		return nil, err
	}
	stashGeminiWebEstimateResponseBody(c, respBody)
	return usage, nil
}

func geminiResponseToResponses(
	geminiResp map[string]any,
	originalModel string,
	rawData []byte,
	usageOverride *ClaudeUsage,
) (*apicompat.ResponsesResponse, *ClaudeUsage, error) {
	if err := validateGeminiCompatImageResponse(geminiResp); err != nil {
		return nil, nil, err
	}
	if err := requireGeminiImageModelOutput(originalModel, geminiResp); err != nil {
		return nil, nil, err
	}
	claudeRespMap, usage := convertGeminiToClaudeMessage(geminiResp, originalModel, rawData)
	if usageOverride != nil && (usageOverride.InputTokens > 0 || usageOverride.OutputTokens > 0 || usageOverride.CacheReadInputTokens > 0) {
		usage = usageOverride
		if usageMap, ok := claudeRespMap["usage"].(map[string]any); ok {
			usageMap["input_tokens"] = usage.InputTokens
			usageMap["output_tokens"] = usage.OutputTokens
			usageMap["cache_read_input_tokens"] = usage.CacheReadInputTokens
		}
	}

	claudeBytes, err := json.Marshal(claudeRespMap)
	if err != nil {
		return nil, nil, err
	}
	var anthropicResp apicompat.AnthropicResponse
	if err := json.Unmarshal(claudeBytes, &anthropicResp); err != nil {
		return nil, nil, err
	}
	responsesResp := apicompat.AnthropicToResponsesResponse(&anthropicResp)
	if groundingInfo := extractGeminiGroundingMetadata(geminiResp); groundingInfo != nil {
		var fullText strings.Builder
		for _, item := range responsesResp.Output {
			if item.Type != "message" {
				continue
			}
			for _, part := range item.Content {
				if part.Type == "output_text" && !strings.HasPrefix(part.Text, "![image](data:") {
					_, _ = fullText.WriteString(part.Text)
				}
			}
		}
		if annotations := geminiGroundingToResponsesAnnotations(groundingInfo, fullText.String()); len(annotations) > 0 {
			attached := false
			for i := range responsesResp.Output {
				if responsesResp.Output[i].Type != "message" {
					continue
				}
				for j := range responsesResp.Output[i].Content {
					part := &responsesResp.Output[i].Content[j]
					if part.Type == "output_text" && !strings.HasPrefix(part.Text, "![image](data:") {
						for _, annotation := range annotations {
							part.Annotations = append(part.Annotations, annotation)
						}
						attached = true
						break
					}
				}
				if attached {
					break
				}
			}
		}
		if wsItems := geminiGroundingToResponsesWebSearchItems(groundingInfo); len(wsItems) > 0 {
			responsesResp.Output = append(wsItems, responsesResp.Output...)
		}
	}
	responsesResp.Model = originalModel
	return responsesResp, usage, nil
}

func (s *GeminiMessagesCompatService) handleResponsesStreamingResponseFromGemini(
	ctx context.Context,
	c *gin.Context,
	resp *http.Response,
	startTime time.Time,
	originalModel string,
	isOAuth bool,
	opts geminiOpenAIForwardOptions,
) (*geminiStreamResult, error) {
	opts.protocol = geminiOpenAIProtocolResponses
	return s.handleOpenAIStreamingResponseFromGemini(ctx, c, resp, startTime, originalModel, isOAuth, opts)
}

func (s *GeminiMessagesCompatService) writeGeminiResponsesMappedError(
	c *gin.Context,
	account *Account,
	upstreamStatus int,
	upstreamRequestID string,
	body []byte,
) error {
	upstreamMsg := sanitizeUpstreamErrorMessage(strings.TrimSpace(extractUpstreamErrorMessage(body)))
	setOpsUpstreamError(c, upstreamStatus, upstreamMsg, "")
	if account != nil {
		appendOpsUpstreamError(c, OpsUpstreamErrorEvent{
			Platform:           account.Platform,
			AccountID:          account.ID,
			AccountName:        account.Name,
			UpstreamStatusCode: upstreamStatus,
			UpstreamRequestID:  upstreamRequestID,
			Kind:               "http_error",
			Message:            upstreamMsg,
		})
	}

	if status, errType, errMsg, matched := applyErrorPassthroughRule(
		c,
		PlatformGemini,
		upstreamStatus,
		body,
		http.StatusBadGateway,
		"upstream_error",
		"Upstream request failed",
	); matched {
		return s.writeResponsesCompatError(c, status, errType, errMsg)
	}

	statusCode := http.StatusBadGateway
	errCode := "upstream_error"
	errMsg := "Upstream request failed"
	if mapped := mapGeminiErrorBodyToClaudeError(body); mapped != nil {
		if mapped.Type != "" {
			errCode = mapped.Type
		}
		if mapped.Message != "" {
			errMsg = mapped.Message
		}
		if mapped.StatusCode > 0 {
			statusCode = mapped.StatusCode
		}
	}

	switch upstreamStatus {
	case http.StatusBadRequest:
		if statusCode == http.StatusBadGateway {
			statusCode = http.StatusBadRequest
		}
		if errCode == "upstream_error" {
			errCode = "invalid_request_error"
		}
		if errMsg == "Upstream request failed" {
			errMsg = "Invalid request"
		}
	case http.StatusNotFound:
		statusCode = http.StatusNotFound
		if errCode == "upstream_error" {
			errCode = "not_found_error"
		}
		if errMsg == "Upstream request failed" {
			errMsg = "Resource not found"
		}
	case http.StatusTooManyRequests:
		statusCode = http.StatusTooManyRequests
		if errCode == "upstream_error" {
			errCode = "rate_limit_error"
		}
		if errMsg == "Upstream request failed" {
			errMsg = TkClientFacingBusy429Message
		}
	case 529:
		statusCode = http.StatusServiceUnavailable
		if errCode == "upstream_error" {
			errCode = "overloaded_error"
		}
		if errMsg == "Upstream request failed" {
			errMsg = "Upstream service overloaded, please retry later"
		}
	}

	if upstreamMsg != "" && errMsg == "Upstream request failed" {
		errMsg = upstreamMsg
	}
	return s.writeResponsesCompatError(c, statusCode, errCode, errMsg)
}

func (s *GeminiMessagesCompatService) writeResponsesCompatError(c *gin.Context, status int, code, message string) error {
	writeResponsesError(c, status, code, message)
	return fmt.Errorf("%s", message)
}

func (s *GeminiMessagesCompatService) writeGeminiResponsesJSON(
	ctx context.Context,
	c *gin.Context,
	responsesResp *apicompat.ResponsesResponse,
	opts geminiOpenAIForwardOptions,
) error {
	respBytes, err := json.Marshal(responsesResp)
	if err != nil {
		return s.writeGeminiResponsesError(c, http.StatusBadGateway, "upstream_error", "upstream_error", "", "Failed to marshal response")
	}
	if restored, changed, restoreErr := apicompat.RestoreResponsesClientToolPayload(respBytes, opts.clientToolMapping); restoreErr == nil && changed {
		respBytes = restored
		if opts.storeResponseState {
			var restoredResp apicompat.ResponsesResponse
			if json.Unmarshal(respBytes, &restoredResp) == nil {
				responsesResp = &restoredResp
			}
		}
	}
	if opts.storeResponseState && responsesResp != nil {
		s.saveGeminiResponsesState(ctx, c, responsesResp.ID, opts.resolvedInputItems, responsesResp.Output)
	}
	c.Data(http.StatusOK, "application/json", respBytes)
	return nil
}

func (s *GeminiMessagesCompatService) writeGeminiResponsesError(c *gin.Context, status int, errType, code, param, message string) error {
	MarkResponseCommitted(c)
	errBody := gin.H{
		"type":    errType,
		"message": message,
	}
	if code != "" {
		errBody["code"] = code
	} else if errType != "" {
		errBody["code"] = errType
	}
	if param != "" {
		errBody["param"] = param
	}
	c.JSON(status, gin.H{
		"error": errBody,
	})
	return fmt.Errorf("%s", message)
}
