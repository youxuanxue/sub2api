package protocolrouter

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/Wei-Shaw/sub2api/internal/pkg/apicompat"
)

type RouteKind string

const (
	RouteIdentity   RouteKind = "identity"
	RouteConversion RouteKind = "conversion"
)

type RouteAdapterID string

const (
	AdapterMessagesIdentity    RouteAdapterID = "messages_identity"
	AdapterMessagesToResponses RouteAdapterID = "messages_to_responses"
	AdapterMessagesToChat      RouteAdapterID = "messages_to_chat_completions"
	AdapterChatIdentity        RouteAdapterID = "chat_completions_identity"
	AdapterChatToResponses     RouteAdapterID = "chat_completions_to_responses"
	AdapterChatToMessages      RouteAdapterID = "chat_completions_to_messages"
	AdapterResponsesIdentity   RouteAdapterID = "responses_identity"
	AdapterResponsesToChat     RouteAdapterID = "responses_to_chat_completions"
	AdapterResponsesToMessages RouteAdapterID = "responses_to_messages"
	AdapterMessagesToGemini    RouteAdapterID = "messages_to_gemini_generate_content"
	AdapterChatToGemini        RouteAdapterID = "chat_completions_to_gemini_generate_content"
	AdapterResponsesToGemini   RouteAdapterID = "responses_to_gemini_generate_content"
	AdapterGeminiToMessages    RouteAdapterID = "gemini_generate_content_to_messages"
	AdapterGeminiToChat        RouteAdapterID = "gemini_generate_content_to_chat_completions"
	AdapterGeminiIdentity      RouteAdapterID = "gemini_generate_content_identity"
)

type routeEntry struct {
	inbound        Protocol
	target         Protocol
	kind           RouteKind
	adapterID      RouteAdapterID
	transport      TransportID
	responsesPaths []ResponsesPathKind
	model          func(AccountSnapshot) bool
	preserves      func(CanonicalRequest) bool
	endpoint       func(AccountSnapshot, Protocol, ResponsesPathKind) (string, error)
}

// RouteSpec is an immutable read-only projection of one registry entry. It
// exists so mechanical contract tests can derive their cases from the routing
// SSOT instead of maintaining a second route matrix.
type RouteSpec struct {
	inbound   Protocol
	target    Protocol
	kind      RouteKind
	adapterID RouteAdapterID
	transport TransportID
}

func (s RouteSpec) InboundProtocol() Protocol { return s.inbound }
func (s RouteSpec) TargetProtocol() Protocol  { return s.target }
func (s RouteSpec) AdapterID() RouteAdapterID { return s.adapterID }
func RouteSpecs() []RouteSpec {
	specs := make([]RouteSpec, len(routeRegistry))
	for i, route := range routeRegistry {
		specs[i] = RouteSpec{
			inbound:   route.inbound,
			target:    route.target,
			kind:      route.kind,
			adapterID: route.adapterID,
			transport: route.transport,
		}
	}
	return specs
}

var routeRegistry = []routeEntry{
	{inbound: ProtocolMessages, target: ProtocolMessages, kind: RouteIdentity, adapterID: AdapterMessagesIdentity, transport: TransportHTTP, model: permitsMessagesModel, preserves: preservesIdentity, endpoint: resolveEndpoint},
	{inbound: ProtocolMessages, target: ProtocolResponses, kind: RouteConversion, adapterID: AdapterMessagesToResponses, transport: TransportHTTP, responsesPaths: []ResponsesPathKind{ResponsesPathRoot}, model: permitsResponsesModel, preserves: preservesMessagesToResponses, endpoint: resolveEndpoint},
	{inbound: ProtocolMessages, target: ProtocolChatCompletions, kind: RouteConversion, adapterID: AdapterMessagesToChat, transport: TransportHTTP, model: permitsChatCompletionsModel, preserves: preservesMessagesToChat, endpoint: resolveEndpoint},
	{inbound: ProtocolMessages, target: ProtocolGeminiGenerateContent, kind: RouteConversion, adapterID: AdapterMessagesToGemini, transport: TransportHTTP, model: permitsGeminiModel, preserves: preservesMessagesToGemini, endpoint: resolveEndpoint},
	{inbound: ProtocolChatCompletions, target: ProtocolChatCompletions, kind: RouteIdentity, adapterID: AdapterChatIdentity, transport: TransportHTTP, model: permitsChatCompletionsModel, preserves: preservesIdentity, endpoint: resolveEndpoint},
	{inbound: ProtocolChatCompletions, target: ProtocolResponses, kind: RouteConversion, adapterID: AdapterChatToResponses, transport: TransportHTTP, responsesPaths: []ResponsesPathKind{ResponsesPathRoot}, model: permitsResponsesModel, preserves: preservesChatToResponses, endpoint: resolveEndpoint},
	{inbound: ProtocolChatCompletions, target: ProtocolMessages, kind: RouteConversion, adapterID: AdapterChatToMessages, transport: TransportHTTP, model: permitsMessagesModel, preserves: preservesChatToMessages, endpoint: resolveEndpoint},
	{inbound: ProtocolChatCompletions, target: ProtocolGeminiGenerateContent, kind: RouteConversion, adapterID: AdapterChatToGemini, transport: TransportHTTP, model: permitsGeminiModel, preserves: preservesChatToGemini, endpoint: resolveEndpoint},
	{inbound: ProtocolResponses, target: ProtocolResponses, kind: RouteIdentity, adapterID: AdapterResponsesIdentity, transport: TransportHTTP, responsesPaths: []ResponsesPathKind{ResponsesPathRoot, ResponsesPathCompact, ResponsesPathInputTokens}, model: permitsResponsesModel, preserves: preservesIdentity, endpoint: resolveEndpoint},
	{inbound: ProtocolResponses, target: ProtocolChatCompletions, kind: RouteConversion, adapterID: AdapterResponsesToChat, transport: TransportHTTP, model: permitsChatCompletionsModel, preserves: preservesResponsesConversion, endpoint: resolveEndpoint},
	{inbound: ProtocolResponses, target: ProtocolMessages, kind: RouteConversion, adapterID: AdapterResponsesToMessages, transport: TransportHTTP, model: permitsMessagesModel, preserves: preservesResponsesToMessages, endpoint: resolveEndpoint},
	{inbound: ProtocolResponses, target: ProtocolGeminiGenerateContent, kind: RouteConversion, adapterID: AdapterResponsesToGemini, transport: TransportHTTP, model: permitsGeminiModel, preserves: preservesResponsesToGemini, endpoint: resolveEndpoint},
	{inbound: ProtocolGeminiGenerateContent, target: ProtocolGeminiGenerateContent, kind: RouteIdentity, adapterID: AdapterGeminiIdentity, transport: TransportHTTP, model: permitsGeminiModel, preserves: preservesGeminiIdentity, endpoint: resolveEndpoint},
	{inbound: ProtocolGeminiGenerateContent, target: ProtocolChatCompletions, kind: RouteConversion, adapterID: AdapterGeminiToChat, transport: TransportHTTP, model: permitsChatCompletionsModel, preserves: preservesGeminiToChat, endpoint: resolveEndpoint},
	{inbound: ProtocolGeminiGenerateContent, target: ProtocolMessages, kind: RouteConversion, adapterID: AdapterGeminiToMessages, transport: TransportHTTP, model: permitsMessagesModel, preserves: preservesGeminiToMessages, endpoint: resolveEndpoint},
}

func validateRouteRegistry(entries []routeEntry) error {
	if len(entries) == 0 {
		return errors.New("route registry is empty")
	}
	seen := make(map[string]struct{}, len(entries))
	for index, route := range entries {
		if !route.inbound.Valid() || !route.target.Valid() {
			return fmt.Errorf("route %d has invalid protocol", index)
		}
		if route.kind != RouteIdentity && route.kind != RouteConversion {
			return fmt.Errorf("route %d has invalid kind %q", index, route.kind)
		}
		if route.adapterID == "" || strings.TrimSpace(string(route.transport)) == "" {
			return fmt.Errorf("route %d requires adapter and transport", index)
		}
		if route.model == nil || route.preserves == nil || route.endpoint == nil {
			return fmt.Errorf("route %d has incomplete execution policy", index)
		}
		if route.target == ProtocolResponses {
			if len(route.responsesPaths) == 0 {
				return fmt.Errorf("route %d requires explicit responses paths", index)
			}
			pathSeen := make(map[ResponsesPathKind]struct{}, len(route.responsesPaths))
			for _, responsePath := range route.responsesPaths {
				if responsePath == ResponsesPathNone || !responsePath.Valid() {
					return fmt.Errorf("route %d has invalid responses path %q", index, responsePath)
				}
				if _, duplicate := pathSeen[responsePath]; duplicate {
					return fmt.Errorf("route %d duplicates responses path %q", index, responsePath)
				}
				pathSeen[responsePath] = struct{}{}
			}
		} else if len(route.responsesPaths) != 0 {
			return fmt.Errorf("route %d declares responses paths for target %q", index, route.target)
		}
		key := string(route.inbound) + "\x00" + string(route.target)
		if _, duplicate := seen[key]; duplicate {
			return fmt.Errorf("duplicate route %s -> %s", route.inbound, route.target)
		}
		seen[key] = struct{}{}
	}
	return nil
}

func routePermitsResponsesPath(route routeEntry, responsePath ResponsesPathKind) bool {
	if route.target != ProtocolResponses {
		return responsePath == ResponsesPathNone
	}
	for _, allowed := range route.responsesPaths {
		if allowed == responsePath {
			return true
		}
	}
	return false
}

func permitsMessagesModel(account AccountSnapshot) bool {
	return account.permitsModel(ProtocolMessages)
}

func permitsChatCompletionsModel(account AccountSnapshot) bool {
	return account.permitsModel(ProtocolChatCompletions)
}

func permitsResponsesModel(account AccountSnapshot) bool {
	return account.permitsModel(ProtocolResponses)
}

func permitsGeminiModel(account AccountSnapshot) bool {
	return account.permitsModel(ProtocolGeminiGenerateContent)
}

func preservesIdentity(CanonicalRequest) bool { return true }

func preservesMessagesToResponses(req CanonicalRequest) bool {
	// ForwardAsAnthropic already preserves Claude Code tools, images, and
	// tool_use / tool_result blocks. Text-only-without-tools was fail-closing
	// those requests onto /v1/messages identity, which TokenKey edge OpenAI
	// pools cannot serve.
	return preservesMessagesToResponsesContent(req) &&
		req.profile.Continuation == ContinuationNone
}

func preservesMessagesToResponsesContent(req CanonicalRequest) bool {
	if req.profile.ContentKinds == 0 {
		return false
	}
	allowed := ContentText | ContentImage | ContentVideo | ContentUnknown
	return req.profile.ContentKinds&^allowed == 0
}

func preservesMessagesToChat(req CanonicalRequest) bool {
	// forwardAnthropicViaRawChatCompletions already converts Claude Code
	// function tools, images, and Moonshot-shaped video blocks
	// (AnthropicToChatCompletionsRequest → Chat video_url). The old
	// text-only-without-tools gate fail-closed those requests onto messages
	// identity, which dual-stack OpenAI relays cannot serve for non-Claude models.
	// Audio stays fail-closed: the chat bridge has no audio mapping and Volc
	// Kimi rejects audio locally.
	if req.profile.ContentKinds&ContentAudio != 0 {
		return false
	}
	return preservesMessagesToResponsesContent(req) &&
		req.profile.Continuation == ContinuationNone
}

func preservesChatToResponses(req CanonicalRequest) bool {
	if req.profile.PromptCache == PromptCachePlacement || !preservesMessagesToResponsesContent(req) ||
		req.profile.Continuation != ContinuationNone {
		return false
	}
	// ChatCompletionsToResponses already preserves function tools, images, and
	// tool_call / tool result turns. Text-only-without-tools was fail-closing
	// Agent /v1/chat/completions onto identity chat, which TokenKey edge
	// ChatGPT OAuth pools cannot serve (supported_protocols=[responses]).
	if req.memo == nil {
		return computeChatToResponsesPreservation(req)
	}
	memo := req.memo
	memo.chatToResponsesOnce.Do(func() {
		memo.chatToResponsesOK = computeChatToResponsesPreservation(req)
	})
	return memo.chatToResponsesOK
}

func computeChatToResponsesPreservation(req CanonicalRequest) bool {
	var chat apicompat.ChatCompletionsRequest
	return json.Unmarshal(req.body, &chat) == nil &&
		(len(chat.Thinking) == 0 || string(chat.Thinking) == "null")
}

func preservesChatToMessages(req CanonicalRequest) bool {
	// Text + image only. Video/audio stay fail-closed (Anthropic Messages has no
	// lossless video surface here). Open-source relays (new-api / LiteLLM) admit
	// the same Chat image + reasoning_effort subset onto Messages, and strip
	// OpenAI-only extras (response_format, legacy functions, root reasoning)
	// instead of rejecting the whole request.
	allowed := ContentText | ContentImage
	if req.profile.ContentKinds == 0 || req.profile.ContentKinds&^allowed != 0 ||
		req.profile.Continuation != ContinuationNone ||
		req.profile.PromptCache == PromptCacheKey {
		return false
	}
	// Body validation and its reasoning check depend only on the immutable
	// request, not on the candidate account evaluating this route.
	if req.memo == nil {
		return computeChatToMessagesPreservation(req)
	}
	memo := req.memo
	memo.chatToMessagesOnce.Do(func() {
		memo.chatToMessagesOK = computeChatToMessagesPreservation(req)
	})
	return memo.chatToMessagesOK
}

func computeChatToMessagesPreservation(req CanonicalRequest) bool {
	var chat apicompat.ChatCompletionsRequest
	// Root "reasoning" objects are not ChatCompletionsRequest.ReasoningEffort;
	// encoding/json drops the unknown field on unmarshal. Match open-source
	// relays: admit and strip rather than fail-closed into unsupported_request.
	if json.Unmarshal(req.body, &chat) != nil || apicompat.ValidateChatToAnthropic(&chat) != nil {
		return false
	}
	// ValidateChatToAnthropic already rejects thinking+reasoning_effort together.
	// Admit: text/image content, thinking-only, or reasoning_effort-only (mapped
	// through ChatCompletionsToResponses → ResponsesToAnthropic). OpenAI-only
	// extras are dropped or remapped by the converter.
	return true
}

func preservesResponsesConversion(req CanonicalRequest) bool {
	// Lossless surface: function tools, text/image, and mapped
	// reasoning.effort. Video is fail-closed (converter and /v1/responses
	// ingress reject input_video/video/video_url — no silent drop).
	// prompt_cache_key, cache_control, previous_response_id, conversation,
	// conversation_id, and audio are not preserved here.
	// downgradeResponsesToChat removes them before this check and marks the
	// plan so native Responses stays ahead.
	allowed := ContentText | ContentImage | ContentUnknown
	if req.profile.ContentKinds == 0 || req.profile.ContentKinds&^allowed != 0 {
		return false
	}
	return req.responsesPath == ResponsesPathRoot &&
		req.profile.Continuation == ContinuationNone &&
		req.profile.PromptCache == PromptCacheNone
}

// PreservesResponsesToChat reports whether Responses→Chat keeps request
// semantics. Tests and Agent Plan regressions pin this owner instead of
// re-stating the content/tool matrix.
func PreservesResponsesToChat(req CanonicalRequest) bool {
	return preservesResponsesConversion(req)
}

func preservesResponsesToMessages(req CanonicalRequest) bool {
	return preservesMessagesToResponsesContent(req) &&
		preservesResponsesConversionOptions(req)
}

func preservesResponsesConversionOptions(req CanonicalRequest) bool {
	return req.responsesPath == ResponsesPathRoot &&
		req.profile.Continuation == ContinuationNone &&
		preservesResponsesReasoningForMessages(req) &&
		req.profile.PromptCache == PromptCacheNone
}

// The Messages converter preserves a standalone Responses reasoning.effort.
func preservesResponsesReasoningForMessages(req CanonicalRequest) bool {
	if req.profile.Reasoning == ReasoningNone {
		return true
	}
	if req.profile.Reasoning != ReasoningEffort {
		return false
	}
	var fields struct {
		Reasoning map[string]json.RawMessage `json:"reasoning"`
		Thinking  json.RawMessage            `json:"thinking"`
		Effort    json.RawMessage            `json:"reasoning_effort"`
	}
	if json.Unmarshal(req.body, &fields) != nil || len(fields.Reasoning) != 1 || fields.Thinking != nil || fields.Effort != nil {
		return false
	}
	var effort string
	if json.Unmarshal(fields.Reasoning["effort"], &effort) != nil {
		return false
	}
	switch effort {
	case "low", "medium", "high", "xhigh", "max":
		return true
	default:
		return false
	}
}

// OpenAIToGeminiConversionPreserves reports whether Chat/Responses→Gemini keeps
// request semantics. Edge Plan-view clamps use this to admit native chat hops
// only when conversion cannot preserve (identity must remain eligible).
func OpenAIToGeminiConversionPreserves(inbound Protocol, req CanonicalRequest) bool {
	switch inbound {
	case ProtocolChatCompletions:
		return preservesChatToGemini(req)
	case ProtocolResponses:
		return preservesResponsesToGemini(req)
	default:
		return true
	}
}

func preservesGeminiIdentity(req CanonicalRequest) bool {
	return req.profile.ContentKinds != 0 && req.profile.ContentKinds&^(ContentText|ContentImage) == 0
}

func preservesGeminiToChat(req CanonicalRequest) bool {
	_, err := apicompat.GeminiToChatRequest(req.Body(), req.RequestedModel(), req.Profile().Stream)
	return err == nil
}

func preservesGeminiToMessages(req CanonicalRequest) bool {
	_, err := apicompat.GeminiToMessagesRequest(req.Body(), req.RequestedModel(), req.Profile().Stream)
	return err == nil
}
