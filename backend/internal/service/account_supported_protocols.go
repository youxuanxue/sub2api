package service

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	newapitypes "github.com/QuantumNous/new-api/types"
	"github.com/Wei-Shaw/sub2api/internal/engine/protocolrouter"
	newapiintegration "github.com/Wei-Shaw/sub2api/internal/integration/newapi"
	"github.com/Wei-Shaw/sub2api/internal/pkg/claude"
	"github.com/Wei-Shaw/sub2api/internal/pkg/ctxkey"
	"github.com/Wei-Shaw/sub2api/internal/pkg/geminicli"
	"github.com/Wei-Shaw/sub2api/internal/pkg/openai"
	"github.com/Wei-Shaw/sub2api/internal/relay/bridge"
	"github.com/tidwall/gjson"
)

const SupportedProtocolsExtraKey = "supported_protocols"

var ErrProtocolCapabilityUnknown = errors.New("protocol endpoint capability is unknown")

// ProtocolEndpointsExclusiveCredentialKey marks that credentials.api_base_urls
// is the exclusive protocol-endpoint declaration for identity / probe routing.
// When set, bare base_url must not fan out into undeclared protocols. This is
// an account-self signal (not supplier_source_id): scheduling and gateway
// identity stay decoupled from supplier-source binding.
const ProtocolEndpointsExclusiveCredentialKey = "protocol_endpoints_exclusive"

type supportedProtocolsExtraWriter interface {
	UpdateExtra(ctx context.Context, id int64, updates map[string]any) error
}

func NormalizeSupportedProtocols(protocols []protocolrouter.Protocol) ([]protocolrouter.Protocol, error) {
	set := make(map[protocolrouter.Protocol]struct{}, len(protocols))
	for _, protocol := range protocols {
		if !protocol.Valid() {
			return nil, fmt.Errorf("invalid supported protocol %q", protocol)
		}
		set[protocol] = struct{}{}
	}
	result := make([]protocolrouter.Protocol, 0, len(set))
	for _, protocol := range protocolrouter.AllProtocols() {
		if _, ok := set[protocol]; ok {
			result = append(result, protocol)
		}
	}
	return result, nil
}

func (a *Account) SupportedProtocols() []protocolrouter.Protocol {
	if a == nil || a.ProtocolEndpointCapability == nil {
		return nil
	}
	normalized, err := NormalizeSupportedProtocols(a.ProtocolEndpointCapability.SupportedProtocols)
	if err != nil {
		return nil
	}
	return append([]protocolrouter.Protocol(nil), normalized...)
}

func ReplaceSupportedProtocols(
	ctx context.Context,
	writer supportedProtocolsExtraWriter,
	accountID int64,
	protocols []protocolrouter.Protocol,
) error {
	if writer == nil {
		return errors.New("supported protocols writer is required")
	}
	if accountID <= 0 {
		return errors.New("account id must be positive")
	}
	update, err := BuildSupportedProtocolsUpdate(protocols)
	if err != nil {
		return err
	}
	return writer.UpdateExtra(ctx, accountID, update)
}

func BuildSupportedProtocolsUpdate(protocols []protocolrouter.Protocol) (map[string]any, error) {
	normalized, err := NormalizeSupportedProtocols(protocols)
	if err != nil {
		return nil, err
	}
	persisted := make([]string, len(normalized))
	for i, protocol := range normalized {
		persisted[i] = string(protocol)
	}
	return map[string]any{
		SupportedProtocolsExtraKey: persisted,
	}, nil
}

// LegacySupportedProtocolsProjection decodes the previous image's rollback
// field for one-time migration seeding only. Runtime routing, APIs, and UI must
// use Account.SupportedProtocols, which reads the linked capability row.
func LegacySupportedProtocolsProjection(account *Account) []protocolrouter.Protocol {
	if account == nil || account.Extra == nil {
		return nil
	}
	raw, ok := account.Extra[SupportedProtocolsExtraKey]
	if !ok {
		return nil
	}
	protocols := make([]protocolrouter.Protocol, 0)
	switch values := raw.(type) {
	case []any:
		for _, value := range values {
			if text, ok := value.(string); ok {
				protocols = append(protocols, protocolrouter.Protocol(strings.TrimSpace(text)))
			}
		}
	case []string:
		for _, value := range values {
			protocols = append(protocols, protocolrouter.Protocol(strings.TrimSpace(value)))
		}
	case []protocolrouter.Protocol:
		protocols = append(protocols, values...)
	}
	normalized, err := NormalizeSupportedProtocols(protocols)
	if err != nil {
		return nil
	}
	return normalized
}

func SeedOfficialSupportedProtocols(account *Account) bool {
	if account == nil {
		return false
	}
	if account.ProtocolEndpointCapability != nil {
		return false
	}
	protocols := officialSupportedProtocols(account)
	if len(protocols) == 0 {
		return false
	}
	identity, governed, err := BuildProtocolEndpointIdentity(account)
	if err != nil || !governed {
		return false
	}
	id := account.ID
	if id <= 0 {
		id = 1
	}
	account.ProtocolEndpointCapabilityID = &id
	account.ProtocolEndpointCapability = &ProtocolEndpointCapability{
		ID:                 id,
		CapabilityKey:      identity.Key(),
		Identity:           identity,
		SupportedProtocols: append([]protocolrouter.Protocol(nil), protocols...),
		ProbeEvidence: ProtocolProbeEvidence{
			InitialProbeCompleted: true,
			OfficialSeed:          true,
		},
		Revision: 1,
	}
	return true
}

// routingSupportedProtocols derives routing targets from persisted capabilities.
// Gemini-compatible API-key accounts prefer native Gemini when conversion preserves the request.
func routingSupportedProtocols(account *Account) []protocolrouter.Protocol {
	return routingSupportedProtocolsForInbound(account, "", nil)
}

// volcAgentPlanRoutingSupportedProtocols is the Plan-facing and probe-write
// SSOT for Volc Agent Plan text protocols: Chat Completions only. Soft
// /responses positives and stale capability rows must not keep Responses in
// the supported set after sanitize.
func volcAgentPlanRoutingSupportedProtocols(protocols []protocolrouter.Protocol) []protocolrouter.Protocol {
	for _, protocol := range protocols {
		if protocol == protocolrouter.ProtocolChatCompletions {
			return []protocolrouter.Protocol{protocolrouter.ProtocolChatCompletions}
		}
	}
	return nil
}

func routingSupportedProtocolsForInbound(account *Account, inbound protocolrouter.Protocol, request *protocolrouter.CanonicalRequest) []protocolrouter.Protocol {
	protocols := account.SupportedProtocols()
	// Volc Agent Plan text is Chat Completions only. Soft /responses probe
	// positives must not remain Plan-facing (same false-positive class as
	// TokenSea/CloudWise). Runtime filter + probe sanitize share this owner.
	if isNewAPIVolcEngineAgentPlanAccount(account) {
		return volcAgentPlanRoutingSupportedProtocols(protocols)
	}
	if protocolGeminiEndpointProfile(account) == protocolrouter.GeminiEndpointNativeAPIKey {
		for _, protocol := range protocols {
			if protocol == protocolrouter.ProtocolGeminiGenerateContent {
				return []protocolrouter.Protocol{protocol}
			}
		}
		if account.IsNewAPIGeminiAPIKey() {
			return protocols
		}
		return nil
	}

	if isAntigravityAPIKeyAccount(account) {
		hasGemini := false
		for _, protocol := range protocols {
			if protocol == protocolrouter.ProtocolGeminiGenerateContent {
				hasGemini = true
				break
			}
		}
		if hasGemini {
			widenNativeChat := false
			switch inbound {
			case protocolrouter.ProtocolChatCompletions, protocolrouter.ProtocolResponses:
				widenNativeChat = request != nil && !protocolrouter.OpenAIToGeminiConversionPreserves(inbound, *request)
			}
			if widenNativeChat {
				kept := make([]protocolrouter.Protocol, 0, 3)
				for _, protocol := range protocols {
					switch protocol {
					case protocolrouter.ProtocolGeminiGenerateContent,
						protocolrouter.ProtocolChatCompletions,
						protocolrouter.ProtocolResponses:
						kept = append(kept, protocol)
					}
				}
				return kept
			}
			return []protocolrouter.Protocol{protocolrouter.ProtocolGeminiGenerateContent}
		}
	}
	return protocols
}

func ProtocolAccountSnapshot(account *Account, requestedModel string) (protocolrouter.AccountSnapshot, error) {
	return protocolAccountSnapshot(context.Background(), account, requestedModel, false, false, nil, nil, "")
}

func protocolAccountSnapshotForRequest(account *Account, request protocolrouter.CanonicalRequest) (protocolrouter.AccountSnapshot, error) {
	return protocolAccountSnapshotForRouting(context.Background(), account, request)
}

func protocolAccountSnapshotForRouting(
	ctx context.Context,
	account *Account,
	request protocolrouter.CanonicalRequest,
) (protocolrouter.AccountSnapshot, error) {
	version, _ := ctx.Value(ctxkey.AnthropicVersion).(string)
	requireCompact := request.InboundProtocol() == protocolrouter.ProtocolResponses && request.ResponsesPath() == protocolrouter.ResponsesPathCompact
	return protocolAccountSnapshot(ctx, account, request.RequestedModel(), requireCompact, request.Profile().Stream, thinkingEnabledFromCtx(ctx), &request, version)
}

func protocolAccountSnapshot(ctx context.Context, account *Account, requestedModel string, requireCompact bool, stream bool, thinkingEnabled *bool, request *protocolrouter.CanonicalRequest, version string) (protocolrouter.AccountSnapshot, error) {
	if account == nil {
		return protocolrouter.AccountSnapshot{}, errors.New("account is required")
	}
	requestedModel = strings.TrimSpace(requestedModel)
	if requestedModel == "" {
		return protocolrouter.AccountSnapshot{}, errors.New("requested model is required")
	}
	capability := account.ProtocolEndpointCapability
	if capability == nil || account.ProtocolEndpointCapabilityID == nil || capability.ID != *account.ProtocolEndpointCapabilityID {
		return protocolrouter.AccountSnapshot{}, fmt.Errorf("%w: governed account is missing protocol endpoint capability link", ErrProtocolCapabilityUnknown)
	}
	if capability.CapabilityKey == "" || capability.Revision <= 0 || !protocolCapabilityHasVerifiedRoutingEvidence(capability) {
		return protocolrouter.AccountSnapshot{}, fmt.Errorf("%w: %w: protocol endpoint capability is invalid or conflicted", ErrProtocolCapabilityUnknown, protocolrouter.ErrNoLegalRoute)
	}
	identity, governed, err := BuildProtocolEndpointIdentity(account)
	if err != nil {
		return protocolrouter.AccountSnapshot{}, err
	}
	if !governed || identity.Key() != capability.CapabilityKey {
		return protocolrouter.AccountSnapshot{}, fmt.Errorf("%w: %w: account endpoint identity does not match linked capability", ErrProtocolCapabilityUnknown, protocolrouter.ErrNoLegalRoute)
	}
	var inbound protocolrouter.Protocol
	if request != nil {
		inbound = request.InboundProtocol()
	}
	protocols := routingSupportedProtocolsForInbound(account, inbound, request)
	resolvedModel := protocolResolvedUpstreamModel(account, requestedModel, requireCompact)
	customBaseURL, customBaseURLs, officialProfile := protocolAccountEndpoints(account)
	geminiProfile := protocolGeminiEndpointProfile(account)
	modelAdmitted := accountAdmitsSchedulingModel(ctx, account, requestedModel, thinkingEnabled) &&
		openAICodexSupportsResolvedModel(account, resolvedModel)
	modelAllowed := make(map[protocolrouter.Protocol]bool, len(protocols))
	for _, protocol := range protocols {
		modelAllowed[protocol] = protocolResolvedModelAllowedForTargetWithAdmission(
			account,
			officialProfile,
			protocol,
			requestedModel,
			resolvedModel,
			modelAdmitted,
		)
	}
	if request != nil && request.InboundProtocol() != protocolrouter.ProtocolGeminiGenerateContent && modelAllowed[protocolrouter.ProtocolGeminiGenerateContent] {
		var original map[string]any
		if err := json.Unmarshal(request.Body(), &original); err != nil {
			modelAllowed[protocolrouter.ProtocolGeminiGenerateContent] = false
		} else if _, err := geminiCompatGenerationOptions(original); err != nil {
			// Converter legality is shared with execution and decided before selection.
			modelAllowed[protocolrouter.ProtocolGeminiGenerateContent] = false
		}
	}
	if request != nil && modelAllowed[protocolrouter.ProtocolChatCompletions] &&
		openai.RequiresResponsesForToolCalls(resolvedModel) &&
		protocolRequestHasFunctionTools(request) {
		// GPT-6.1 (sol/terra) and GPT-6.2 (sol/astra) upstreams reject function
		// tools on /v1/chat/completions under every reasoning_effort value
		// (omitted, low..xhigh, and "none" all 400) while serving them on
		// /v1/responses (prod 2026-12-17). Disabling ProtocolChatCompletions
		// routes dual-stack accounts via ResponsesIdentity / MessagesToResponses /
		// ChatToResponses and skips strictly Chat-only accounts at plan time.
		modelAllowed[protocolrouter.ProtocolChatCompletions] = false
	}
	exactModel := resolvedModel
	exactEndpoints, err := protocolExactEndpoints(account, exactModel, geminiProfile, stream)
	if err != nil {
		return protocolrouter.AccountSnapshot{}, err
	}
	protocols = retainResolvedNewAPIExactProtocols(account, protocols, exactEndpoints)
	if isGeminiWebAccount(account) {
		relay, _ := account.Credentials[GeminiWebRelayCredentialKey].(bool)
		if !relay && !geminiWebRuntimeBound(account) {
			protocols = nil
		}
	}
	if !protocolRequestParametersSupported(account, resolvedModel, request) {
		// Keep stored capability evidence intact. Plan rejects this request's
		// unsupported paths before selection, billing admission or transport.
		protocols = nil
	}
	if override, ok := account.HeaderOverrideValue("anthropic-version"); ok {
		version = override
	}
	return protocolrouter.NewAccountSnapshot(protocolrouter.AccountSnapshotInput{
		AnthropicVersion:   version,
		ModelCapabilities:  capability.ProbeEvidence.ModelCapabilities[resolvedModel],
		AccountID:          account.ID,
		CapabilityKey:      capability.CapabilityKey,
		SupportedProtocols: protocols,
		ResolvedModel:      resolvedModel,
		CustomBaseURL:      customBaseURL,
		CustomBaseURLs:     customBaseURLs,
		ExactEndpoints:     exactEndpoints,
		OfficialProfile:    officialProfile,
		GeminiProfile:      geminiProfile,
		ProviderCapability: protocolProviderCapability(account),
		ImageOutput:        isImageGenerationModel(resolvedModel),
		ModelAllowed:       modelAllowed,
		ModelPolicyDenied:  !modelAdmitted,
		Transports:         []protocolrouter.TransportID{protocolrouter.TransportHTTP},
	})
}

func protocolResolvedModelAllowedForTarget(
	account *Account,
	profile protocolrouter.OfficialEndpointProfile,
	target protocolrouter.Protocol,
	requestedModel string,
	resolvedModel string,
	thinkingEnabled *bool,
) bool {
	return protocolResolvedModelAllowedForTargetWithAdmission(
		account,
		profile,
		target,
		requestedModel,
		resolvedModel,
		accountAdmitsRequestedModel(account, requestedModel, thinkingEnabled),
	)
}

func protocolResolvedModelAllowedForTargetWithAdmission(
	account *Account,
	profile protocolrouter.OfficialEndpointProfile,
	target protocolrouter.Protocol,
	requestedModel string,
	resolvedModel string,
	modelAdmitted bool,
) bool {
	if account == nil || strings.TrimSpace(resolvedModel) == "" {
		return false
	}
	if !modelAdmitted {
		return false
	}

	switch profile {
	case protocolrouter.OfficialEndpointOpenAICodex:
		return target == protocolrouter.ProtocolResponses && isOpenAIOAuthServableModel(resolvedModel)
	case protocolrouter.OfficialEndpointAnthropic:
		return target == protocolrouter.ProtocolMessages
	}
	// Native Anthropic /v1/messages only accepts Claude-family names. Dual-stack
	// OpenAI relays such as Cloudwise advertise messages plus chat/responses;
	// without this gate, inbound Claude Code + gpt-* / MiniMax / GLM plans
	// identity messages and execute fail-closes with
	// "native anthropic messages requires a Claude model".
	if target == protocolrouter.ProtocolMessages && !tkIsForwardableAnthropicModelName(resolvedModel) {
		return false
	}
	// Cloudwise advertises /v1/responses because the probe treats HTTP 400 as
	// "endpoint exists". Execute forces raw chat
	// (shouldForwardOpenAIResponsesViaRawChatCompletions). Plan must not pick
	// responses or Claude Code + non-Claude would convert onto a dead wire.
	// A typed tokensea URL is not that special case. Volc Agent Plan is the
	// same class for kimi-k3 text: root exposes /responses, but Chat
	// Completions is the only stable native protocol.
	if target == protocolrouter.ProtocolResponses &&
		(account.IsOpenAICloudwiseRelay() || isNewAPIVolcEngineAgentPlanAccount(account)) {
		return false
	}
	if target == protocolrouter.ProtocolGeminiGenerateContent {
		return protocolGeminiEndpointProfile(account).Valid()
	}
	if _, matched := account.ResolveMappedModel(requestedModel); matched {
		return true
	}
	return account.IsModelSupported(resolvedModel)
}

func protocolResolvedUpstreamModel(account *Account, requestedModel string, requireCompact bool) string {
	if account == nil {
		return strings.TrimSpace(requestedModel)
	}
	switch account.Platform {
	case PlatformOpenAI, PlatformNewAPI, PlatformGrok, PlatformKimi, PlatformZhipu, PlatformDeepseek:
		if resolved := resolveOpenAIAccountUpstreamModelForRequest(account, requestedModel, requireCompact); strings.TrimSpace(resolved) != "" {
			return strings.TrimSpace(resolved)
		}
	case PlatformAnthropic:
		resolved := account.GetMappedModel(requestedModel)
		if account.Type != AccountTypeAPIKey {
			resolved = claude.NormalizeModelID(resolved)
		}
		return strings.TrimSpace(resolved)
	}
	return strings.TrimSpace(account.GetMappedModel(requestedModel))
}

func protocolExactEndpoints(
	account *Account,
	resolvedModel string,
	geminiProfile protocolrouter.GeminiEndpointProfile,
	stream bool,
) (map[protocolrouter.Protocol]string, error) {
	endpoints := make(map[protocolrouter.Protocol]string, 2)
	if geminiProfile.Valid() {
		endpoint, err := protocolGeminiExactEndpoint(account, resolvedModel, geminiProfile, stream)
		if err != nil {
			return nil, err
		}
		endpoints[protocolrouter.ProtocolGeminiGenerateContent] = endpoint
		if account == nil || !account.IsNewAPIGeminiAPIKey() {
			return endpoints, nil
		}
	}
	if account == nil || account.Platform != PlatformNewAPI || account.ChannelType <= 0 {
		return nil, nil
	}
	// Only resolve protocols the linked capability already claims. Qianfan
	// (channel 46) rejects Responses; forcing that URL used to poison
	// chat-only snapshots. A claimed protocol that cannot resolve is omitted
	// so a remaining legal Chat route still plans.
	var firstErr error
	for _, protocol := range routingSupportedProtocols(account) {
		switch protocol {
		case protocolrouter.ProtocolChatCompletions, protocolrouter.ProtocolResponses:
		default:
			continue
		}
		endpoint, err := protocolExactEndpoint(account, protocol, resolvedModel)
		if err != nil {
			if firstErr == nil {
				firstErr = err
			}
			continue
		}
		if strings.TrimSpace(endpoint) == "" {
			continue
		}
		endpoints[protocol] = endpoint
	}
	if len(endpoints) == 0 && firstErr != nil {
		return nil, firstErr
	}
	return endpoints, nil
}

// retainResolvedNewAPIExactProtocols drops Chat/Responses that the channel
// adaptor could not resolve. Leaving them in the Plan-facing set lets
// resolveEndpoint invent /v1/responses from customBaseURL.
func retainResolvedNewAPIExactProtocols(
	account *Account,
	protocols []protocolrouter.Protocol,
	exactEndpoints map[protocolrouter.Protocol]string,
) []protocolrouter.Protocol {
	if account == nil || account.Platform != PlatformNewAPI || account.ChannelType <= 0 {
		return protocols
	}
	kept := make([]protocolrouter.Protocol, 0, len(protocols))
	for _, protocol := range protocols {
		switch protocol {
		case protocolrouter.ProtocolChatCompletions, protocolrouter.ProtocolResponses:
			if strings.TrimSpace(exactEndpoints[protocol]) == "" {
				continue
			}
		}
		kept = append(kept, protocol)
	}
	return kept
}

func protocolGeminiEndpointProfile(account *Account) protocolrouter.GeminiEndpointProfile {
	if account == nil {
		return protocolrouter.GeminiEndpointNone
	}
	if (account.Platform == PlatformGemini && account.Type == AccountTypeAPIKey) || account.IsNewAPIGeminiAPIKey() {
		return protocolrouter.GeminiEndpointNativeAPIKey
	}
	if account.Platform == PlatformAntigravity && account.Type == AccountTypeOAuth {
		return protocolrouter.GeminiEndpointAntigravityCloudCode
	}
	if isAntigravityAPIKeyAccount(account) {
		return protocolrouter.GeminiEndpointAntigravityAPIKey
	}
	if account.IsNewAPIVertexServiceAccount() {
		return protocolrouter.GeminiEndpointVertexServiceAccount
	}
	return protocolrouter.GeminiEndpointNone
}

func protocolGeminiExactEndpoint(
	account *Account,
	resolvedModel string,
	profile protocolrouter.GeminiEndpointProfile,
	stream bool,
) (string, error) {
	switch profile {
	case protocolrouter.GeminiEndpointNativeAPIKey:
		action := "generateContent"
		if stream {
			action = "streamGenerateContent"
		}
		return buildGeminiAIStudioModelActionURL(account.GetGeminiBaseURL(geminicli.AIStudioBaseURL), resolvedModel, action, false)
	case protocolrouter.GeminiEndpointAntigravityCloudCode:
		return strings.TrimRight(resolveAntigravityForwardBaseURL(account), "/") + "/v1internal:streamGenerateContent", nil
	case protocolrouter.GeminiEndpointAntigravityAPIKey:
		baseURL := strings.TrimRight(account.GetGeminiBaseURL(""), "/")
		if baseURL == "" {
			return "", errors.New("antigravity API-key account missing base_url")
		}
		action := "generateContent"
		if stream {
			action = "streamGenerateContent"
		}
		return fmt.Sprintf("%s/v1beta/models/%s:%s", baseURL, resolvedModel, action), nil
	case protocolrouter.GeminiEndpointVertexServiceAccount:
		action := "generateContent"
		if stream {
			action = "streamGenerateContent"
		}
		return buildVertexGeminiURL(account.VertexProjectID(), account.VertexLocation(resolvedModel), resolvedModel, action, false)
	default:
		return "", errors.New("gemini endpoint profile is required")
	}
}

func protocolExactEndpoint(account *Account, protocol protocolrouter.Protocol, resolvedModel string) (string, error) {
	if account == nil || account.Platform != PlatformNewAPI || account.ChannelType <= 0 {
		return "", nil
	}
	// Qianfan Token Plan Person: plan roots differ from BaiduV2 PAYG (/v2/...).
	// Handle before the Chat/Responses-only format switch so Messages is not dropped.
	if isNewAPIQianfanTokenPlanAccount(account) {
		switch protocol {
		case protocolrouter.ProtocolChatCompletions:
			return strings.TrimRight(newapiintegration.QianfanTokenPlanBaseURL, "/") + "/chat/completions", nil
		case protocolrouter.ProtocolMessages:
			return strings.TrimRight(newapiintegration.QianfanTokenPlanAnthropicBaseURL, "/") + "/v1/messages", nil
		default:
			return "", nil
		}
	}
	var format newapitypes.RelayFormat
	switch protocol {
	case protocolrouter.ProtocolChatCompletions:
		format = newapitypes.RelayFormatOpenAI
	case protocolrouter.ProtocolResponses:
		format = newapitypes.RelayFormatOpenAIResponses
	default:
		return "", nil
	}
	if isNewAPIVolcEngineAgentPlanAccount(account) {
		base := strings.TrimRight(newapiintegration.VolcEngineAgentPlanBaseURL, "/")
		// Plan-facing capability is Chat-only (volcAgentPlanRoutingSupportedProtocols).
		// Keep the /responses URL resolver for any residual identity path; text
		// wire stays on /chat/completions via force-chat + protocolExecution.
		if protocol == protocolrouter.ProtocolResponses {
			return base + "/responses", nil
		}
		return base + "/chat/completions", nil
	}
	in := newAPIBridgeChannelInputForModel(account, 0, "", resolvedModel).WithoutModelMapping()
	endpoint, err := bridge.ResolveTextEndpoint(in, format, resolvedModel)
	if err != nil {
		return "", fmt.Errorf("resolve newapi %s endpoint: %w", protocol, err)
	}
	return endpoint, nil
}

func protocolAccountEndpoints(account *Account) (string, map[protocolrouter.Protocol]string, protocolrouter.OfficialEndpointProfile) {
	if account == nil {
		return "", nil, ""
	}
	if account.Platform == PlatformAnthropic && account.IsAnthropicOAuthOrSetupToken() {
		if !account.IsCustomBaseURLEnabled() {
			return "", nil, protocolrouter.OfficialEndpointAnthropic
		}
		if customBaseURL := strings.TrimSpace(account.GetCustomBaseURL()); customBaseURL != "" {
			return "", map[protocolrouter.Protocol]string{
				protocolrouter.ProtocolMessages: customBaseURL,
			}, ""
		}
		return "", nil, ""
	}
	if account.Platform == PlatformOpenAI && account.IsOpenAIOAuthLike() {
		return "", nil, protocolrouter.OfficialEndpointOpenAICodex
	}
	baseURL := strings.TrimSpace(account.GetCredential("base_url"))
	baseURLs := make(map[protocolrouter.Protocol]string)
	if raw, ok := account.Credentials["api_base_urls"].(map[string]any); ok {
		copyProtocolBaseURL(raw, APIProtocolChatCompletions, protocolrouter.ProtocolChatCompletions, baseURLs)
		copyProtocolBaseURL(raw, APIProtocolResponses, protocolrouter.ProtocolResponses, baseURLs)
		copyProtocolBaseURL(raw, APIProtocolAnthropic, protocolrouter.ProtocolMessages, baseURLs)
	}
	if len(baseURLs) == 0 {
		baseURLs = nil
	}
	// Exclusive declared endpoints: identity/probe use only api_base_urls, never
	// fan bare base_url into messages/responses. Used by chat-only NewAPI
	// transports (including supplier-projected accounts) without reading
	// supplier_source_id.
	if accountDeclaresExclusiveProtocolEndpoints(account) {
		if len(baseURLs) == 0 {
			return "", nil, ""
		}
		return "", baseURLs, ""
	}
	return baseURL, baseURLs, ""
}

func accountDeclaresExclusiveProtocolEndpoints(account *Account) bool {
	if account == nil || account.Credentials == nil {
		return false
	}
	switch typed := account.Credentials[ProtocolEndpointsExclusiveCredentialKey].(type) {
	case bool:
		return typed
	case string:
		return strings.EqualFold(strings.TrimSpace(typed), "true")
	default:
		return false
	}
}

func copyProtocolBaseURL(raw map[string]any, key string, protocol protocolrouter.Protocol, out map[protocolrouter.Protocol]string) {
	value, _ := raw[key].(string)
	if value = strings.TrimSpace(value); value != "" {
		out[protocol] = value
	}
}

func protocolProviderCapability(account *Account) protocolrouter.ProviderCapability {
	if isGeminiWebAccount(account) {
		return protocolrouter.ProviderCapabilityGeminiWeb
	}
	return protocolrouter.ProviderCapabilityGeneral
}

func protocolRequestHasFunctionTools(request *protocolrouter.CanonicalRequest) bool {
	if request == nil {
		return false
	}
	if request.Profile().Tools {
		return true
	}
	return len(gjson.GetBytes(request.Body(), "functions").Array()) > 0
}
