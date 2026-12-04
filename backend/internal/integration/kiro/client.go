// Package proxy is the core proxy layer for the Kiro API.
// It handles streaming API calls to the Kiro backend and parses AWS Event Stream responses.
package kiro

import (
	"bytes"
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"hash/crc32"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws/protocol/eventstream"
	"github.com/google/uuid"
)

// Endpoint configuration (auto-fallback on quota exhaustion).
type kiroEndpoint struct {
	URL       string
	Origin    string
	AmzTarget string
	Name      string
}

// Kiro's firewall documentation (updated 2026-05-27) names runtime.*.kiro.dev as
// the current data plane. It marks q.*.amazonaws.com as legacy, but explicitly
// requires it to remain allowlisted until deprecation is complete. The current
// Kiro IDE ships both hosts with the GenerateAssistantResponse protocol.
// codewhisperer.* is absent from the current official list and client bundle, so
// it must not be treated as a supported fallback merely because it still resolves.
var kiroEndpoints = []kiroEndpoint{
	{
		// Kiro Runtime — the go-forward *.kiro.dev data-plane host (preferred).
		URL:       "https://runtime.us-east-1.kiro.dev/generateAssistantResponse",
		Origin:    "AI_EDITOR",
		AmzTarget: "AmazonCodeWhispererStreamingService.GenerateAssistantResponse",
		Name:      "Kiro Runtime",
	},
	{
		URL:       "https://q.us-east-1.amazonaws.com/generateAssistantResponse",
		Origin:    "AI_EDITOR",
		AmzTarget: "AmazonCodeWhispererStreamingService.GenerateAssistantResponse",
		Name:      "Kiro Legacy Q",
	},
}

// Global HTTP clients, swappable at runtime to apply proxy reconfiguration without restart.
var kiroHttpStore atomic.Pointer[http.Client]
var kiroRestHttpStore atomic.Pointer[http.Client]

// proxyClientCache caches http.Client instances keyed by proxy URL for per-account proxy support.
var proxyClientCache sync.Map

func init() {
	InitKiroHttpClient("")
}

// GetClientForProxy returns an http.Client configured for the given proxy URL.
// If proxyURL is empty, returns the global kiro HTTP client.
func GetClientForProxy(proxyURL string) *http.Client {
	if proxyURL == "" {
		return kiroHttpStore.Load()
	}
	if cached, ok := proxyClientCache.Load(proxyURL); ok {
		return cached.(*http.Client)
	}
	client := &http.Client{
		Timeout:   5 * time.Minute,
		Transport: buildKiroTransport(proxyURL),
	}
	proxyClientCache.Store(proxyURL, client)
	return client
}

// GetRestClientForProxy returns a rest http.Client (30s timeout) for the given proxy URL.
// If proxyURL is empty, returns the global kiro REST HTTP client.
func GetRestClientForProxy(proxyURL string) *http.Client {
	if proxyURL == "" {
		return kiroRestHttpStore.Load()
	}
	cacheKey := "rest:" + proxyURL
	if cached, ok := proxyClientCache.Load(cacheKey); ok {
		return cached.(*http.Client)
	}
	client := &http.Client{
		Timeout:   30 * time.Second,
		Transport: buildKiroTransport(proxyURL),
	}
	proxyClientCache.Store(cacheKey, client)
	return client
}

// ResolveAccountProxyURL returns the effective proxy URL for an account.
// Falls back to global GetProxyURL() if the account has no per-account proxy.
func ResolveAccountProxyURL(account *Account) string {
	if account != nil && account.ProxyURL != "" {
		return account.ProxyURL
	}
	return GetProxyURL()
}

// buildKiroTransport constructs an HTTP Transport with optional outbound proxy support.
func buildKiroTransport(proxyURL string) *http.Transport {
	t := &http.Transport{
		MaxIdleConns:        100,
		MaxIdleConnsPerHost: 20,
		IdleConnTimeout:     90 * time.Second,
		DisableCompression:  false,
		ForceAttemptHTTP2:   true,
	}
	if proxyURL != "" {
		if u, err := url.Parse(proxyURL); err == nil {
			t.Proxy = http.ProxyURL(u)
			// Proxied connections cannot negotiate HTTP/2.
			t.ForceAttemptHTTP2 = false
		}
	} else {
		t.Proxy = http.ProxyFromEnvironment
	}
	return t
}

// InitKiroHttpClient initializes (or reinitializes) the HTTP clients used for Kiro API requests.
func InitKiroHttpClient(proxyURL string) {
	client := &http.Client{
		Timeout:   5 * time.Minute,
		Transport: buildKiroTransport(proxyURL),
	}
	kiroHttpStore.Store(client)

	restClient := &http.Client{
		Timeout:   30 * time.Second,
		Transport: buildKiroTransport(proxyURL),
	}
	kiroRestHttpStore.Store(restClient)
}

// ==================== Request Structs ====================

// KiroPayload is the top-level request body sent to the Kiro API.
type KiroPayload struct {
	ConversationState struct {
		AgentContinuationId string `json:"agentContinuationId,omitempty"`
		AgentTaskType       string `json:"agentTaskType,omitempty"`
		ChatTriggerType     string `json:"chatTriggerType"`
		ConversationID      string `json:"conversationId"`
		CurrentMessage      struct {
			UserInputMessage KiroUserInputMessage `json:"userInputMessage"`
		} `json:"currentMessage"`
		History []KiroHistoryMessage `json:"history,omitempty"`
	} `json:"conversationState"`
	ProfileArn                   string                        `json:"profileArn,omitempty"`
	InferenceConfig              *InferenceConfig              `json:"inferenceConfig,omitempty"`
	AdditionalModelRequestFields *AdditionalModelRequestFields `json:"additionalModelRequestFields,omitempty"`

	// ToolNameMap maps sanitized tool names (sent to Kiro) back to the
	// original names supplied by the client. Used to restore original names
	// in tool_use responses so the client can match them to its tool registry.
	// Not serialized to the Kiro API request body.
	ToolNameMap map[string]string `json:"-"`

	// Populated only when the translated payload needs size reduction.
	SizeDiagnostics *PayloadSizeDiagnostics `json:"-"`

	// hasSystemPriming records whether History begins with the two-entry system
	// priming pair. A wire-sizing pass that runs after translation (see
	// BindWireProfileArn) needs the same retention rules the translator used.
	// Unexported, so it is never serialized and never reaches Kiro.
	hasSystemPriming bool

	// preserveUserTurnBoundaries keeps compact summary blocks as independent
	// history entries so the size truncator can remove complete old blocks.
	preserveUserTurnBoundaries bool
}

// AdditionalModelRequestFields carries Kiro adaptive-thinking controls that
// must be sent on the wire (ThinkingModePrompt alone does not yield
// reasoningContentEvent.signature on live upstream).
type AdditionalModelRequestFields struct {
	OutputConfig *KiroOutputConfig    `json:"output_config,omitempty"`
	Thinking     *KiroThinkingRequest `json:"thinking,omitempty"`
	MaxTokens    int                  `json:"max_tokens,omitempty"`
}

type KiroOutputConfig struct {
	Effort string `json:"effort,omitempty"`
}

type KiroThinkingRequest struct {
	Type    string `json:"type,omitempty"`
	Display string `json:"display,omitempty"`
}

type KiroUserInputMessage struct {
	Content                 string                   `json:"content"`
	ModelID                 string                   `json:"modelId,omitempty"`
	Origin                  string                   `json:"origin"`
	Images                  []KiroImage              `json:"images,omitempty"`
	UserInputMessageContext *UserInputMessageContext `json:"userInputMessageContext,omitempty"`
}

type UserInputMessageContext struct {
	Tools       []KiroToolWrapper `json:"tools,omitempty"`
	ToolResults []KiroToolResult  `json:"toolResults,omitempty"`
}

type KiroToolWrapper struct {
	ToolSpecification struct {
		Name        string      `json:"name"`
		Description string      `json:"description"`
		InputSchema InputSchema `json:"inputSchema"`
	} `json:"toolSpecification"`
}

type InputSchema struct {
	JSON interface{} `json:"json"`
}

type KiroToolResult struct {
	ToolUseID string              `json:"toolUseId"`
	Content   []KiroResultContent `json:"content"`
	Status    string              `json:"status"`
}

type KiroResultContent struct {
	Text string `json:"text"`
}

type KiroImage struct {
	Format string `json:"format"`
	Source struct {
		Bytes string `json:"bytes"`
	} `json:"source"`
}

type KiroHistoryMessage struct {
	UserInputMessage         *KiroUserInputMessage         `json:"userInputMessage,omitempty"`
	AssistantResponseMessage *KiroAssistantResponseMessage `json:"assistantResponseMessage,omitempty"`
}

type KiroAssistantResponseMessage struct {
	Content  string        `json:"content"`
	ToolUses []KiroToolUse `json:"toolUses,omitempty"`
}

type KiroToolUse struct {
	ToolUseID string                 `json:"toolUseId"`
	Name      string                 `json:"name"`
	Input     map[string]interface{} `json:"input"`
}

type InferenceConfig struct {
	MaxTokens   int     `json:"maxTokens,omitempty"`
	Temperature float64 `json:"temperature,omitempty"`
	TopP        float64 `json:"topP,omitempty"`
}

// ==================== Stream Callbacks ====================

// KiroStreamCallback stream response callbacks
type KiroStreamCallback struct {
	OnText func(text string, isThinking bool)
	// OnReasoningContent carries Kiro adaptive-thinking frames
	// (reasoningContentEvent and reasoningText variants). Signature is
	// upstream-provided and may appear only on the first frame.
	OnReasoningContent func(text, signature string)
	OnToolUse          func(toolUse KiroToolUse)
	OnStopReason       func(stopReason string)
	OnStopMetadata     func(metadata KiroStopMetadata)
	OnComplete         func(inputTokens, outputTokens int)
	OnError            func(err error)
	OnCredits          func(credits float64)
	OnContextUsage     func(percentage float64)
	// ResetForRetry resets consumer-side state after a response-body read error.
	// Returning true permits retrying the next endpoint; false preserves the
	// error, which is required once streaming output has been committed.
	ResetForRetry func() bool
	// OnResponseBody is invoked once per HTTP response before status handling or the
	// event stream is parsed. Gateway first-output budgets use this to arm
	// WatchClose so a cancelled attempt unblocks a stuck body read promptly.
	OnResponseBody func(body io.ReadCloser)
}

// KiroStopMetadata preserves the terminal metadataEvent payload that carries
// model-level refusal details in current Kiro clients.
type KiroStopMetadata struct {
	StopReason  string           `json:"stopReason"`
	StopDetails *KiroStopDetails `json:"stopDetails,omitempty"`
}

type KiroStopDetails struct {
	Refusal *KiroRefusalDetails `json:"refusal,omitempty"`
}

type KiroRefusalDetails struct {
	Category         string `json:"category,omitempty"`
	Explanation      string `json:"explanation,omitempty"`
	RecommendedModel string `json:"recommendedModel,omitempty"`
}

// ==================== API Call ====================

func setPayloadProfileArnForAccount(payload *KiroPayload, account *Account) {
	if payload == nil {
		return
	}

	payload.ProfileArn = strings.TrimSpace(payload.ProfileArn)
	if account != nil {
		if profileArn := strings.TrimSpace(account.ProfileArn); profileArn != "" {
			payload.ProfileArn = profileArn
		}
	}
}

// getSortedEndpoints returns endpoints ordered by user preference, with optional fallback.
func getSortedEndpoints(preferred string) []kiroEndpoint {
	fallback := GetEndpointFallback()

	var primary int
	switch preferred {
	case "runtime", "codewhisperer":
		// The old codewhisperer preference is kept as a compatibility alias,
		// but it must not route to the undocumented codewhisperer.* host.
		primary = 0
	case "kiro", "amazonq":
		primary = 1
	default:
		// "auto": current runtime first, then the officially transitional q host.
		return []kiroEndpoint{kiroEndpoints[0], kiroEndpoints[1]}
	}

	if !fallback {
		// No fallback: only use the selected endpoint
		return []kiroEndpoint{kiroEndpoints[primary]}
	}

	// With fallback: selected first, then others in order
	result := []kiroEndpoint{kiroEndpoints[primary]}
	for i, ep := range kiroEndpoints {
		if i != primary {
			result = append(result, ep)
		}
	}
	return result
}

// HTTPDoer is the minimal HTTP execution contract used by the Kiro API call
// path. It lets the TokenKey integration layer inject a TLS/proxy-aware client
// (matching Kiro's expected fingerprint and egress) without this vendor package
// depending on TokenKey's transport. *http.Client satisfies this interface.
type HTTPDoer interface {
	Do(*http.Request) (*http.Response, error)
}

// requestContextDoer also binds profile discovery, whose REST builder otherwise
// creates a background request. Discovery and endpoint retries share one lifetime.
type requestContextDoer struct {
	ctx  context.Context
	doer HTTPDoer
}

func (d requestContextDoer) Do(req *http.Request) (*http.Response, error) {
	if err := d.ctx.Err(); err != nil {
		return nil, err
	}
	return d.doer.Do(req.WithContext(d.ctx))
}

// CallKiroAPIWithDoer streams using an optional injected HTTP doer.
// A nil doer uses the built-in per-proxy client (GetClientForProxy).
func CallKiroAPIWithDoer(doer HTTPDoer, account *Account, payload *KiroPayload, callback *KiroStreamCallback) error {
	return CallKiroAPIWithDoerContext(context.Background(), doer, account, payload, callback)
}

// CallKiroAPIWithDoerContext binds every endpoint attempt to the caller's
// lifetime so canceled client requests do not leave long-running Kiro calls.
func CallKiroAPIWithDoerContext(ctx context.Context, doer HTTPDoer, account *Account, payload *KiroPayload, callback *KiroStreamCallback) error {
	if ctx == nil {
		ctx = context.Background()
	}
	if doer == nil {
		doer = GetClientForProxy(ResolveAccountProxyURL(account))
	}
	doer = requestContextDoer{ctx: ctx, doer: doer}
	originalProfileArn := ""
	if payload != nil {
		originalProfileArn = payload.ProfileArn
		defer func() {
			payload.ProfileArn = originalProfileArn
		}()
	}
	setPayloadProfileArnForAccount(payload, account)

	if _, err := json.Marshal(payload); err != nil {
		return err
	}

	// Debug: dump full payload for troubleshooting upstream rejections
	if payloadJSON, err := json.Marshal(payload); err == nil {
		logDebugf("[KiroAPI] Request payload: %s", string(payloadJSON))
	}

	// Wrap OnToolUse to restore original tool names for the client.
	if callback != nil && callback.OnToolUse != nil && len(payload.ToolNameMap) > 0 {
		originalOnToolUse := callback.OnToolUse
		nameMap := payload.ToolNameMap
		wrapped := *callback
		wrapped.OnToolUse = func(tu KiroToolUse) {
			if original, ok := nameMap[tu.Name]; ok {
				tu.Name = original
			}
			originalOnToolUse(tu)
		}
		callback = &wrapped
	}

	if payload != nil && strings.TrimSpace(payload.ProfileArn) == "" {
		if err := ensureProfileArnWithDoer(account, doer); err != nil {
			return fmt.Errorf("resolve profileArn: %w", err)
		}
		payload.ProfileArn = strings.TrimSpace(account.ProfileArn)
	}
	if payload != nil && strings.TrimSpace(payload.ProfileArn) == "" {
		return fmt.Errorf("profileArn is required for Kiro requests")
	}

	endpoints := getSortedEndpoints(GetPreferredEndpoint())
	err := callKiroAPIOnce(ctx, doer, account, payload, callback, endpoints)
	if isInvalidProfileArnError(err) {
		// HTTP rejection has no response content. An in-band stream failure
		// can follow text/tools, so profile recovery needs the same consumer
		// reset permission as endpoint recovery. Never bypass a refused reset.
		if !strings.HasPrefix(err.Error(), "HTTP ") && (callback == nil || callback.ResetForRetry == nil || !callback.ResetForRetry()) {
			return err
		}
		logWarnf("[KiroAPI] stale profileArn for %s, re-resolving: %v", accountEmail(account), err)
		if resolveErr := reresolveProfileArnAfterStaleWithDoer(account, doer); resolveErr == nil && payload != nil {
			payload.ProfileArn = strings.TrimSpace(account.ProfileArn)
			return callKiroAPIOnce(ctx, doer, account, payload, callback, endpoints)
		}
	}
	return err
}

// isKiroMonthlyQuotaLimitBody reports the account-scoped monthly cap.
// Prod returns {"message":"You have reached the limit.","reason":"MONTHLY_REQUEST_COUNT"}.
func isKiroMonthlyQuotaLimitBody(body []byte) bool {
	lower := strings.ToLower(string(body))
	return strings.Contains(lower, "reached the limit") || strings.Contains(lower, "monthly_request_count")
}

// IsMonthlyQuotaException identifies the CLI runtime's account-wide quota rejection.
func IsMonthlyQuotaException(body []byte) bool {
	var rejection struct {
		Type   string `json:"__type"`
		Reason string `json:"reason"`
	}
	if json.Unmarshal(body, &rejection) != nil || rejection.Reason != "MONTHLY_REQUEST_COUNT" {
		return false
	}
	return strings.TrimPrefix(rejection.Type, "com.amazon.kiro.runtimeservice#") == "ServiceQuotaExceededException"
}

// IsKiroLegacyUnsupportedVersionMask reports the Legacy Q cover story for
// quota/entitlement failures. Prod evidence: Runtime 429 → Q HTTP 400 with this
// exact client-update copy. It is not a trustworthy signal that TokenKey's
// compile-time Kiro pin is stale.
func IsKiroLegacyUnsupportedVersionMask(body []byte) bool {
	lower := strings.ToLower(string(body))
	return strings.Contains(lower, "no longer supported") && strings.Contains(lower, "kiro")
}

func callKiroAPIOnce(ctx context.Context, doer HTTPDoer, account *Account, payload *KiroPayload, callback *KiroStreamCallback, endpoints []kiroEndpoint) error {
	var lastErr error
	for endpointIndex, ep := range endpoints {
		if err := ctx.Err(); err != nil {
			return err
		}
		// Update the origin field for the selected endpoint.
		payload.ConversationState.CurrentMessage.UserInputMessage.Origin = ep.Origin
		epURL := regionalizeKiroURL(ep.URL, account, payload.ProfileArn)

		reqBody, _ := json.Marshal(payload)
		req, err := http.NewRequestWithContext(ctx, "POST", epURL, bytes.NewReader(reqBody))
		if err != nil {
			lastErr = err
			continue
		}

		host := ""
		if parsedURL, parseErr := url.Parse(epURL); parseErr == nil {
			host = parsedURL.Host
		}
		headerValues := buildKiroHeaderValues(host)

		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Accept", "*/*")
		if ep.AmzTarget != "" {
			req.Header.Set("X-Amz-Target", ep.AmzTarget)
		}
		applyKiroBaseHeaders(req, account, headerValues)
		req.Header.Set("x-amzn-kiro-agent-mode", "vibe")
		req.Header.Set("Amz-Sdk-Request", "attempt=1; max=3")
		req.Header.Set("Amz-Sdk-Invocation-Id", uuid.New().String())

		var httpDoer HTTPDoer = GetClientForProxy(ResolveAccountProxyURL(account))
		if doer != nil {
			httpDoer = doer
		}
		resp, err := httpDoer.Do(req)
		if err != nil {
			if ctxErr := ctx.Err(); ctxErr != nil {
				return ctxErr
			}
			lastErr = err
			logWarnf("[KiroAPI] Endpoint %s failed: %v", ep.Name, err)
			continue
		}

		if callback != nil && callback.OnResponseBody != nil {
			callback.OnResponseBody(resp.Body)
		}

		if resp.StatusCode == 429 {
			resp.Body.Close()
			// Runtime 429 is account/endpoint quota. Legacy Q does not recover it:
			// it answers HTTP 400 "This version of Kiro is no longer supported" and
			// that mask both pollutes ops and can leak to Anthropic-shaped clients.
			logWarnf("[KiroAPI] Endpoint %s quota exhausted (429); not falling through to legacy", ep.Name)
			return fmt.Errorf("quota exhausted on %s", ep.Name)
		}

		if resp.StatusCode != 200 {
			errBody, _ := io.ReadAll(resp.Body)
			resp.Body.Close()
			lastErr = fmt.Errorf("HTTP %d from %s: %s", resp.StatusCode, ep.Name, string(errBody))
			if resp.StatusCode == http.StatusBadRequest && IsMonthlyQuotaException(errBody) {
				return lastErr
			}
			// A rejected image is request-scoped; another endpoint cannot fix it.
			if resp.StatusCode == http.StatusBadRequest && IsUnsupportedImageFormatError(errBody) {
				return lastErr
			}
			// Legacy Q (and occasionally other hosts) answer this version string as a
			// mask for quota/entitlement failures. Do not keep probing siblings: the
			// same mask would repeat, and the gateway must not surface the string.
			if IsKiroLegacyUnsupportedVersionMask(errBody) {
				return lastErr
			}
			// Monthly quota is an account limit. The legacy q host does not repeat
			// it: it answers HTTP 400 "This version of Kiro is no longer supported"
			// and the 402 never reaches the scheduler stop. Return it here.
			if resp.StatusCode == http.StatusPaymentRequired && isKiroMonthlyQuotaLimitBody(errBody) {
				return lastErr
			}
			// Auth errors normally aren't retried across endpoints (the same
			// token would be rejected everywhere). EXCEPTION: runtime.kiro.dev is a
			// different gateway/entitlement domain than the transitional q host, so
			// a 401/403 there does not imply q will reject the same token. Only
			// the q-host auth error short-circuits. A non-quota 402 still follows
			// that host exception.
			if resp.StatusCode == 401 || resp.StatusCode == 403 || resp.StatusCode == 402 {
				if !strings.Contains(ep.URL, ".kiro.dev") {
					return lastErr
				}
				logWarnf("[KiroAPI] Endpoint %s auth/payment error %d; falling through to legacy: %v", ep.Name, resp.StatusCode, lastErr)
				continue
			}
			logWarnf("[KiroAPI] Endpoint %s error: %v", ep.Name, lastErr)
			continue
		}

		var tools []KiroToolWrapper
		if inputContext := payload.ConversationState.CurrentMessage.UserInputMessage.UserInputMessageContext; inputContext != nil {
			tools = inputContext.Tools
		}
		err = parseEventStream(resp.Body, callback, tools...)
		resp.Body.Close()
		// A protocol-invalid tool is not a broken connection. Leave recovery to
		// the existing account failover owner instead of multiplying endpoint attempts.
		if err != nil && !errors.Is(err, ErrInvalidToolUse) && !errors.Is(err, ErrInvalidEventStream) && endpointIndex+1 < len(endpoints) && callback != nil && callback.ResetForRetry != nil && callback.ResetForRetry() {
			// Caller cancel and the first-output budget both cancel this ctx.
			// Do not open the next endpoint after that; the loop check below
			// would also stop, but only after this branch has already decided
			// a retry is allowed.
			if ctxErr := ctx.Err(); ctxErr != nil {
				return ctxErr
			}
			lastErr = err
			logWarnf("[KiroAPI] Endpoint %s response read failed before output; trying next: %v", ep.Name, err)
			continue
		}
		return err
	}

	if lastErr != nil {
		return lastErr
	}
	return fmt.Errorf("all endpoints failed")
}

// ==================== Event Stream Parsing ====================

// ErrIncompleteEventStream means the transport ended on a frame boundary but
// Kiro never sent a metadataEvent with stopReason. A clean io.EOF alone is not
// proof that the assistant turn completed.
var ErrIncompleteEventStream = fmt.Errorf("Kiro event stream ended before terminal stop reason: %w", io.ErrUnexpectedEOF)

// ErrInvalidEventStream marks corrupt protocol data, not a transport retry.
var ErrInvalidEventStream = errors.New("invalid Kiro event stream")

// parseEventStream decodes an AWS binary Event Stream response body.
func parseEventStream(body io.Reader, callback *KiroStreamCallback, advertisedTools ...KiroToolWrapper) error {
	if callback == nil {
		callback = &KiroStreamCallback{}
	}

	// Read directly without bufio to avoid buffering latency in streaming responses.
	var inputTokens, outputTokens int
	var totalCredits float64
	tools := toolUseDecoder{
		tools:     advertisedTools,
		pending:   make(map[string]*toolUseState),
		completed: make(map[string]bool),
	}
	var sawTerminalStop bool
	var sawMeteringEvent bool
	var sawUsableOutput bool

	for {
		frame, err := readKiroEventFrame(body)
		if err == io.EOF {
			if sawTerminalStop {
				break
			}
			// IdC / Enterprise / Builder ID accounts can complete without
			// metadataEvent.stopReason. A final meteringEvent is accepted only
			// after usable text or a completed tool call, preventing metering-only
			// or empty streams from being reported as successful turns.
			if sawMeteringEvent && sawUsableOutput {
				if callback.OnStopReason != nil {
					if len(tools.completed) > 0 {
						callback.OnStopReason("TOOL_USE")
					} else {
						callback.OnStopReason("END_TURN")
					}
				}
				break
			}
			return ErrIncompleteEventStream
		}
		if err != nil {
			return err
		}
		eventType := kiroEventHeader(frame.Headers, ":event-type")
		exceptionType := kiroEventHeader(frame.Headers, ":exception-type")
		messageType := kiroEventHeader(frame.Headers, ":message-type")
		if eventType == "" && exceptionType == "" && messageType != "error" && messageType != "exception" {
			return fmt.Errorf("%w: missing Kiro event identity", ErrInvalidEventStream)
		}
		payloadBytes := frame.Payload
		if exceptionType != "" || messageType == "exception" || messageType == "error" || eventType == "exception" || eventType == "error" {
			kind := exceptionType
			if kind == "" {
				kind = messageType
			}
			return fmt.Errorf("kiro event stream error: %s: %s", kind, string(payloadBytes))
		}
		if !validKiroJSON(payloadBytes) {
			kind := ErrInvalidEventStream
			if eventType == "toolUseEvent" {
				kind = ErrInvalidToolUse
			}
			return fmt.Errorf("%w: invalid event JSON or Unicode", kind)
		}
		if eventType == "toolUseEvent" {
			if sawTerminalStop {
				return fmt.Errorf("%w: tool event after terminal stop", ErrInvalidToolUse)
			}
			if err := tools.consume(payloadBytes, callback); err != nil {
				return err
			}
			if len(tools.completed) > 0 {
				sawUsableOutput = true
			}
			continue
		}
		var event map[string]interface{}
		if err := json.Unmarshal(payloadBytes, &event); err != nil || event == nil {
			return fmt.Errorf("%w: invalid Kiro event JSON", ErrInvalidEventStream)
		}
		// JSON syntax alone cannot detect a dropped content delta. Optional
		// fields may be absent/null, but non-null text must really be a string.
		var textFields []string
		switch eventType {
		case "assistantResponseEvent":
			textFields = []string{"content"}
		case "reasoningContentEvent":
			textFields = []string{"text", "signature"}
		case "metadataEvent":
			textFields = []string{"stopReason"}
		}
		for _, field := range textFields {
			if value := event[field]; value != nil {
				if _, ok := value.(string); !ok {
					return fmt.Errorf("%w: non-string %s.%s", ErrInvalidEventStream, eventType, field)
				}
			}
		}
		if sawTerminalStop && (eventType == "assistantResponseEvent" || eventType == "reasoningContentEvent" || (eventType == "metadataEvent" && event["stopReason"] != nil)) {
			return fmt.Errorf("%w: Kiro content or stop after terminal stop", ErrInvalidEventStream)
		}

		inputTokens, outputTokens = updateTokensFromEvent(event, inputTokens, outputTokens)

		// Dispatch by event type.
		switch eventType {
		case "assistantResponseEvent":
			// Kiro sends deltas, not cumulative snapshots. Repeated or overlapping
			// fragments are content and must survive unchanged, including hashes.
			if content, ok := event["content"].(string); ok && content != "" {
				sawUsableOutput = true
				if callback.OnText != nil {
					callback.OnText(content, false)
				}
			}
			if reasoningText := kiroReasoningTextFromEvent(event); reasoningText != "" {
				dispatchKiroReasoningContent(callback, reasoningText, "")
			}
		case "reasoningContentEvent":
			text, _ := event["text"].(string)
			signature, _ := event["signature"].(string)
			if text != "" {
				dispatchKiroReasoningContent(callback, text, signature)
			} else if strings.TrimSpace(signature) != "" {
				dispatchKiroReasoningContent(callback, "", signature)
			}
		case "metadataEvent":
			if stopReason, ok := event["stopReason"].(string); ok && stopReason != "" {
				if len(tools.pending) != 0 {
					return fmt.Errorf("%w: terminal stop with unfinished tool", ErrInvalidToolUse)
				}
				sawTerminalStop = true
				if callback.OnStopMetadata != nil {
					metadata := KiroStopMetadata{StopReason: stopReason}
					if rawDetails, exists := event["stopDetails"]; exists && rawDetails != nil {
						if encoded, err := json.Marshal(rawDetails); err == nil {
							var details KiroStopDetails
							if json.Unmarshal(encoded, &details) == nil {
								metadata.StopDetails = &details
							}
						}
					}
					callback.OnStopMetadata(metadata)
				}
				if callback.OnStopReason != nil {
					callback.OnStopReason(stopReason)
				}
			}
		case "meteringEvent":
			sawMeteringEvent = true
			if usage, ok := event["usage"].(float64); ok {
				totalCredits += usage
			}
		case "contextUsageEvent":
			if pct, ok := event["contextUsagePercentage"].(float64); ok {
				if callback.OnContextUsage != nil {
					callback.OnContextUsage(pct)
				}
			}
		}
	}

	if callback.OnCredits != nil && totalCredits > 0 {
		callback.OnCredits(totalCredits)
	}

	if callback.OnComplete != nil {
		callback.OnComplete(inputTokens, outputTokens)
	}
	return nil
}

func updateTokensFromEvent(event map[string]interface{}, currentInputTokens, currentOutputTokens int) (int, int) {
	candidates := []map[string]interface{}{event}
	collectUsageMaps(event, &candidates)

	inputTokens := currentInputTokens
	outputTokens := currentOutputTokens

	for _, usage := range candidates {
		if usage == nil {
			continue
		}

		if v, ok := readTokenNumber(usage,
			"outputTokens", "completionTokens", "totalOutputTokens",
			"output_tokens", "completion_tokens", "total_output_tokens",
		); ok {
			outputTokens = v
		}

		if v, ok := readTokenNumber(usage,
			"inputTokens", "promptTokens", "totalInputTokens",
			"input_tokens", "prompt_tokens", "total_input_tokens",
		); ok {
			inputTokens = v
			continue
		}

		uncached, _ := readTokenNumber(usage, "uncachedInputTokens", "uncached_input_tokens")
		cacheRead, _ := readTokenNumber(usage, "cacheReadInputTokens", "cache_read_input_tokens")
		cacheWrite, _ := readTokenNumber(usage, "cacheWriteInputTokens", "cache_write_input_tokens", "cacheCreationInputTokens", "cache_creation_input_tokens")
		if uncached+cacheRead+cacheWrite > 0 {
			inputTokens = uncached + cacheRead + cacheWrite
			continue
		}

		total, ok := readTokenNumber(usage, "totalTokens", "total_tokens")
		if ok && total > 0 {
			candidateOutput := outputTokens
			if v, vok := readTokenNumber(usage,
				"outputTokens", "completionTokens", "totalOutputTokens",
				"output_tokens", "completion_tokens", "total_output_tokens",
			); vok {
				candidateOutput = v
			}
			if total-candidateOutput > 0 {
				inputTokens = total - candidateOutput
			}
		}
	}

	return inputTokens, outputTokens
}

func collectUsageMaps(v interface{}, out *[]map[string]interface{}) {
	switch t := v.(type) {
	case map[string]interface{}:
		for k, child := range t {
			lk := strings.ToLower(k)
			if lk == "usage" || lk == "tokenusage" || lk == "token_usage" {
				if m, ok := child.(map[string]interface{}); ok {
					*out = append(*out, m)
				}
			}
			collectUsageMaps(child, out)
		}
	case []interface{}:
		for _, child := range t {
			collectUsageMaps(child, out)
		}
	}
}

func readTokenNumber(m map[string]interface{}, keys ...string) (int, bool) {
	for _, k := range keys {
		v, ok := m[k]
		if !ok {
			continue
		}
		switch n := v.(type) {
		case float64:
			return int(n), true
		case int:
			return n, true
		case int64:
			return int(n), true
		case json.Number:
			if parsed, err := n.Int64(); err == nil {
				return int(parsed), true
			}
		case string:
			if parsed, err := strconv.Atoi(n); err == nil {
				return parsed, true
			}
			if parsed, err := strconv.ParseFloat(n, 64); err == nil {
				return int(parsed), true
			}
		}
	}
	return 0, false
}

func kiroReasoningTextFromEvent(event map[string]interface{}) string {
	raw, ok := event["reasoningText"]
	if !ok || raw == nil {
		return ""
	}
	switch v := raw.(type) {
	case string:
		return v
	case map[string]interface{}:
		if text, ok := v["text"].(string); ok {
			return text
		}
		if text, ok := v["Text"].(string); ok {
			return text
		}
	}
	return ""
}

func dispatchKiroReasoningContent(callback *KiroStreamCallback, text, signature string) {
	if callback == nil {
		return
	}
	if callback.OnReasoningContent != nil {
		callback.OnReasoningContent(text, signature)
		return
	}
	if text != "" && callback.OnText != nil {
		callback.OnText(text, true)
	}
}

// The SDK validates CRC and header encoding; bound lengths before giving it
// untrusted lengths (its decoder does not enforce allocation limits).
const maxKiroEventFrame = 16 << 20

func readKiroEventFrame(r io.Reader) (eventstream.Message, error) {
	var prelude [12]byte
	n, err := io.ReadFull(r, prelude[:])
	if err != nil {
		return eventstream.Message{}, err
	}
	total := binary.BigEndian.Uint32(prelude[:4])
	headers := binary.BigEndian.Uint32(prelude[4:8])
	if total < 16 || total > maxKiroEventFrame || headers > total-16 || headers > 128<<10 {
		return eventstream.Message{}, fmt.Errorf("%w: invalid Kiro event frame lengths", ErrInvalidEventStream)
	}
	if crc32.ChecksumIEEE(prelude[:8]) != binary.BigEndian.Uint32(prelude[8:]) {
		return eventstream.Message{}, fmt.Errorf("%w: invalid Kiro prelude CRC", ErrInvalidEventStream)
	}
	frame := make([]byte, int(total))
	copy(frame, prelude[:n])
	if _, err := io.ReadFull(r, frame[12:]); err != nil {
		if err == io.EOF {
			err = io.ErrUnexpectedEOF
		}
		return eventstream.Message{}, err
	}
	message, err := eventstream.NewDecoder().Decode(bytes.NewReader(frame), nil)
	if err != nil {
		return eventstream.Message{}, fmt.Errorf("%w: %v", ErrInvalidEventStream, err)
	}
	return message, nil
}

func kiroEventHeader(headers eventstream.Headers, name string) string {
	if v, ok := headers.Get(name).(eventstream.StringValue); ok {
		return string(v)
	}
	return ""
}
