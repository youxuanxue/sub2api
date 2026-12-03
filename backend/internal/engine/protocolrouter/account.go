package protocolrouter

import (
	"errors"
	"fmt"
	"strings"

	"github.com/Wei-Shaw/sub2api/internal/pkg/anthropicpolicy"
)

type OfficialEndpointProfile string

const (
	OfficialEndpointAnthropic   OfficialEndpointProfile = "anthropic_official"
	OfficialEndpointOpenAI      OfficialEndpointProfile = "openai_official"
	OfficialEndpointOpenAICodex OfficialEndpointProfile = "openai_codex_official"
)

type GeminiEndpointProfile string

const (
	GeminiEndpointNone                 GeminiEndpointProfile = ""
	GeminiEndpointNativeAPIKey         GeminiEndpointProfile = "gemini_native_api_key"
	GeminiEndpointAntigravityCloudCode GeminiEndpointProfile = "antigravity_cloudcode"
	GeminiEndpointAntigravityAPIKey    GeminiEndpointProfile = "antigravity_api_key"
	GeminiEndpointVertexServiceAccount GeminiEndpointProfile = "vertex_service_account"
)

func (p GeminiEndpointProfile) Valid() bool {
	switch p {
	case GeminiEndpointNativeAPIKey, GeminiEndpointAntigravityCloudCode,
		GeminiEndpointAntigravityAPIKey,
		GeminiEndpointVertexServiceAccount:
		return true
	default:
		return false
	}
}

type TransportID string

const TransportHTTP TransportID = "http"

type AccountSnapshotInput struct {
	AnthropicVersion   string
	ProviderCapability ProviderCapability
	ImageOutput        bool
	ModelCapabilities  map[Protocol]anthropicpolicy.Capabilities
	AccountID          int64
	CapabilityKey      string
	SupportedProtocols []Protocol
	ResolvedModel      string
	CustomBaseURL      string
	CustomBaseURLs     map[Protocol]string
	ExactEndpoints     map[Protocol]string
	OfficialProfile    OfficialEndpointProfile
	GeminiProfile      GeminiEndpointProfile
	ModelAllowed       map[Protocol]bool
	ModelPolicyDenied  bool
	Transports         []TransportID
}

type AccountSnapshot struct {
	anthropicVersion   string
	providerCapability ProviderCapability
	imageOutput        bool
	modelCapabilities  map[Protocol]anthropicpolicy.Capabilities
	accountID          int64
	capabilityKey      string
	supportedProtocols map[Protocol]struct{}
	resolvedModel      string
	customBaseURL      string
	customBaseURLs     map[Protocol]string
	exactEndpoints     map[Protocol]string
	officialProfile    OfficialEndpointProfile
	geminiProfile      GeminiEndpointProfile
	modelAllowed       map[Protocol]bool
	modelPolicyDenied  bool
	transports         map[TransportID]struct{}
}

func NewAccountSnapshot(input AccountSnapshotInput) (AccountSnapshot, error) {
	modelCapabilities := make(map[Protocol]anthropicpolicy.Capabilities, len(input.ModelCapabilities))
	for protocol, capabilities := range input.ModelCapabilities {
		if !protocol.Valid() {
			return AccountSnapshot{}, fmt.Errorf("invalid model capability protocol %q", protocol)
		}
		modelCapabilities[protocol] = capabilities
	}
	if input.AccountID <= 0 {
		return AccountSnapshot{}, errors.New("account id must be positive")
	}
	capabilityKey := strings.TrimSpace(input.CapabilityKey)
	if capabilityKey == "" {
		return AccountSnapshot{}, errors.New("capability key is required")
	}
	model := strings.TrimSpace(input.ResolvedModel)
	if model == "" {
		return AccountSnapshot{}, errors.New("resolved model is required")
	}
	supported := make(map[Protocol]struct{}, len(input.SupportedProtocols))
	for _, protocol := range input.SupportedProtocols {
		if !protocol.Valid() {
			return AccountSnapshot{}, fmt.Errorf("invalid supported protocol %q", protocol)
		}
		supported[protocol] = struct{}{}
	}
	modelAllowed := make(map[Protocol]bool, len(input.ModelAllowed))
	for protocol, allowed := range input.ModelAllowed {
		if !protocol.Valid() {
			return AccountSnapshot{}, fmt.Errorf("invalid model policy protocol %q", protocol)
		}
		modelAllowed[protocol] = allowed
	}
	transports := make(map[TransportID]struct{}, len(input.Transports))
	for _, transport := range input.Transports {
		if strings.TrimSpace(string(transport)) == "" {
			return AccountSnapshot{}, errors.New("transport id is required")
		}
		transports[transport] = struct{}{}
	}
	customBaseURLs := make(map[Protocol]string, len(input.CustomBaseURLs))
	for protocol, baseURL := range input.CustomBaseURLs {
		if !protocol.Valid() {
			return AccountSnapshot{}, fmt.Errorf("invalid endpoint protocol %q", protocol)
		}
		if trimmed := strings.TrimSpace(baseURL); trimmed != "" {
			customBaseURLs[protocol] = trimmed
		}
	}
	exactEndpoints := make(map[Protocol]string, len(input.ExactEndpoints))
	for protocol, endpoint := range input.ExactEndpoints {
		if !protocol.Valid() {
			return AccountSnapshot{}, fmt.Errorf("invalid exact endpoint protocol %q", protocol)
		}
		if trimmed := strings.TrimSpace(endpoint); trimmed != "" {
			exactEndpoints[protocol] = trimmed
		}
	}
	if input.ProviderCapability != ProviderCapabilityGeneral && input.ProviderCapability != ProviderCapabilityGeminiWeb {
		return AccountSnapshot{}, fmt.Errorf("invalid provider capability %q", input.ProviderCapability)
	}
	if input.GeminiProfile != GeminiEndpointNone && !input.GeminiProfile.Valid() {
		return AccountSnapshot{}, fmt.Errorf("invalid Gemini endpoint profile %q", input.GeminiProfile)
	}
	return AccountSnapshot{
		providerCapability: input.ProviderCapability,
		anthropicVersion:   input.AnthropicVersion,
		imageOutput:        input.ImageOutput,
		modelCapabilities:  modelCapabilities,
		accountID:          input.AccountID,
		capabilityKey:      capabilityKey,
		supportedProtocols: supported,
		resolvedModel:      model,
		customBaseURL:      strings.TrimSpace(input.CustomBaseURL),
		customBaseURLs:     customBaseURLs,
		exactEndpoints:     exactEndpoints,
		officialProfile:    input.OfficialProfile,
		geminiProfile:      input.GeminiProfile,
		modelAllowed:       modelAllowed,
		modelPolicyDenied:  input.ModelPolicyDenied,
		transports:         transports,
	}, nil
}

func (a AccountSnapshot) AccountID() int64                     { return a.accountID }
func (a AccountSnapshot) CapabilityKey() string                { return a.capabilityKey }
func (a AccountSnapshot) ResolvedModel() string                { return a.resolvedModel }
func (a AccountSnapshot) GeminiProfile() GeminiEndpointProfile { return a.geminiProfile }

func (a AccountSnapshot) supports(protocol Protocol) bool {
	_, ok := a.supportedProtocols[protocol]
	return ok
}

func (a AccountSnapshot) permitsModel(protocol Protocol) bool {
	return a.modelAllowed[protocol]
}

func (a AccountSnapshot) hasTransport(transport TransportID) bool {
	_, ok := a.transports[transport]
	return ok
}
