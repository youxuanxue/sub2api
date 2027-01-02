package handler

import (
	"context"
	"errors"
	"net/http"
	"strings"

	"github.com/Wei-Shaw/sub2api/internal/pkg/antigravity"
	"github.com/Wei-Shaw/sub2api/internal/pkg/claude"
	"github.com/Wei-Shaw/sub2api/internal/pkg/gemini"
	"github.com/Wei-Shaw/sub2api/internal/pkg/geminicli"
	"github.com/Wei-Shaw/sub2api/internal/pkg/openai"
	middleware2 "github.com/Wei-Shaw/sub2api/internal/server/middleware"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
	"go.uber.org/zap"
)

// SetModelListFilter wires the optional client model-list filter into
// GatewayHandler without changing the upstream constructor signature. Called
// during Wire DI setup; absent call = filter disabled (FilterClientFacing is
// nil-safe → fail-open, returns candidates unchanged).
//
// Per docs/approved/pricing-availability-source-of-truth.md#availability-structural-pruning.
// Mirrors GatewayService.SetPricingAvailabilityService in shape.
func (h *GatewayHandler) SetModelListFilter(f *service.ModelListFilter) {
	if h != nil {
		h.tkModelListFilter = f
	}
}

func (h *GatewayHandler) SetUniversalCapabilityService(capabilities *service.UniversalCapabilityService) {
	if h != nil {
		h.tkCapabilities = capabilities
	}
}

func (h *OpenAIGatewayHandler) SetUniversalCapabilityService(capabilities *service.UniversalCapabilityService) {
	if h != nil {
		h.tkCapabilities = capabilities
	}
}

func candidateDiscoveryEnabled(source apiKeyCapabilitySource) bool {
	owner, ok := source.(interface{ CandidateSchedulingEnabled() bool })
	return ok && owner.CandidateSchedulingEnabled()
}

func useCandidateModelDiscovery(source apiKeyCapabilitySource, key *service.APIKey) bool {
	return key != nil && (candidateDiscoveryEnabled(source) || (key.IsUniversal() && key.Group == nil))
}

func directCustomCapabilityIDs(key *service.APIKey, ids []string) []string {
	if key != nil && !key.IsUniversal() && key.Group != nil {
		if key.Group.CustomModelsListEnabled() {
			ids = filterModelsByCustomList(ids, nil, key.Group.ModelsListConfig.Models)
		}
		if key.Group.ModelAllowlistEnabled() {
			ids = key.Group.ModelAllowlist.FilterForListing(ids)
		}
	}
	if key != nil && key.ModelAllowlistEnabled() {
		ids = key.ModelAllowlist.FilterForListing(ids)
	}
	return ids
}

// tryServeUniversalModels projects authorized support for candidate-enabled
// keys, retaining the legacy Universal adapter when the new owner is absent.
// Returns true when the request was handled (success or error response written).
func (h *GatewayHandler) tryServeUniversalModels(c *gin.Context, apiKey *service.APIKey, groupID *int64) bool {
	if !useCandidateModelDiscovery(h.tkCapabilities, apiKey) {
		return false
	}
	protocol := service.UniversalProtocolOpenAI
	if isAnthropicModelsRequest(c) {
		protocol = service.UniversalProtocolAnthropic
	}
	capabilities, err := h.universalCapabilities(c.Request.Context(), apiKey, protocol)
	if err != nil {
		if isDiscoveryClientCanceled(c, err) {
			return true
		}
		requestLogger(c, "gateway.models", zap.String("protocol", string(protocol))).Warn("capability_discovery_failed", zap.Error(err))
		if protocol == service.UniversalProtocolAnthropic {
			h.errorResponse(c, http.StatusInternalServerError, "api_error", "Model discovery unavailable")
		} else {
			c.JSON(http.StatusInternalServerError, gin.H{"error": gin.H{"type": "api_error", "message": "Model discovery unavailable"}})
		}
		return true
	}
	ids := omitTypeSafeFromChatCatalog(directCustomCapabilityIDs(apiKey, capabilityModelIDs(capabilities, "")))
	if !apiKey.IsUniversal() && apiKey.Group != nil && !isAnthropicModelsRequest(c) {
		platform := apiKey.Group.Platform
		if forcedPlatform, ok := middleware2.GetForcePlatformFromContext(c); ok && forcedPlatform != "" {
			platform = forcedPlatform
		}
		writeModelsList(c, platform, ids)
		return true
	}
	if protocol == service.UniversalProtocolAnthropic {
		writeModelsListResponse(c, claude.ModelsForIDs(ids))
	} else {
		writeModelsListResponse(c, openai.ModelsForIDs(ids))
	}
	return true
}

func (h *GatewayHandler) serveAntigravityModels(c *gin.Context) {
	if apiKey, ok := middleware2.GetAPIKeyFromContext(c); ok && useCandidateModelDiscovery(h.tkCapabilities, apiKey) {
		capabilities, err := h.universalCapabilities(c.Request.Context(), apiKey, service.UniversalProtocolAntigravity)
		if err != nil {
			if isDiscoveryClientCanceled(c, err) {
				return
			}
			requestLogger(c, "gateway.antigravity_models", zap.String("protocol", string(service.UniversalProtocolAntigravity))).Warn("capability_discovery_failed", zap.Error(err))
			c.JSON(http.StatusInternalServerError, gin.H{"error": gin.H{"type": "api_error", "message": "Model discovery unavailable"}})
			return
		}
		models := antigravityModelsForCapabilityIDs(directCustomCapabilityIDs(apiKey, capabilityModelIDs(capabilities, "")))
		c.JSON(http.StatusOK, gin.H{"object": "list", "data": models})
		return
	}
	// TK: §5.x override-default — filter antigravity.DefaultModels() by pricing +
	// availability. Candidate set is always the antigravity-specific list (not the
	// full cross-platform catalog). Response shape is always []antigravity.ClaudeModel.
	// Goal 2 / R-003; shape/scope regression fix from review-20260507 R-001/R-002.
	models := h.tkAntigravityDefaultModels(c.Request.Context())
	// TK: enforce the group's supported_model_scopes on the advertised list, so a
	// narrow antigravity group without the claude scope hides Claude here. Empty
	// scopes = unrestricted; canonical scopes (claude + gemini_text + gemini_image)
	// are enforced only after an operator-reviewed apply-accounts run.
	if apiKey, ok := middleware2.GetAPIKeyFromContext(c); ok && apiKey != nil && (apiKey.Group != nil || apiKey.ModelAllowlistEnabled()) {
		if apiKey.Group != nil {
			models = tkAntigravityFilterModelsByGroupScopes(apiKey.Group.SupportedModelScopes, models)
		}
		ids := make([]string, 0, len(models))
		for _, model := range models {
			ids = append(ids, model.ID)
		}
		models = antigravityModelsForCapabilityIDs(directCustomCapabilityIDs(apiKey, ids))
	}
	c.JSON(http.StatusOK, gin.H{
		"object": "list",
		"data":   models,
	})
}

func customModelsListComparableModel(model string) string {
	model = strings.TrimSpace(model)
	if model == "" || !strings.HasPrefix(model, "claude-") {
		return model
	}
	if base, ok := strings.CutSuffix(model, "-thinking"); ok {
		model = base
	}
	return claude.DenormalizeModelID(model)
}

func (h *GatewayHandler) universalCapabilities(ctx context.Context, apiKey *service.APIKey, protocol service.UniversalProtocol) ([]service.UniversalCapability, error) {
	if h == nil || h.tkCapabilities == nil {
		return nil, service.ErrUniversalCapabilityUnavailable
	}
	return h.tkCapabilities.List(ctx, apiKey, protocol)
}

func isDiscoveryClientCanceled(c *gin.Context, err error) bool {
	if errors.Is(err, context.Canceled) {
		return true
	}
	return c != nil && c.Request != nil && errors.Is(c.Request.Context().Err(), context.Canceled)
}

func isAnthropicModelsRequest(c *gin.Context) bool {
	if c == nil || c.Request == nil {
		return false
	}
	return strings.TrimSpace(c.GetHeader("anthropic-version")) != "" ||
		(strings.TrimSpace(c.GetHeader("x-api-key")) != "" && strings.TrimSpace(c.GetHeader("Authorization")) == "")
}

func capabilityModelIDs(capabilities []service.UniversalCapability, modality service.UniversalModality) []string {
	ids := make([]string, 0, len(capabilities))
	for i := range capabilities {
		if modality != "" {
			matched := false
			for _, value := range capabilities[i].Modalities {
				if value == modality {
					matched = true
					break
				}
			}
			if !matched {
				continue
			}
		}
		ids = append(ids, capabilities[i].ID)
	}
	return ids
}

func geminiModelsForCapabilityIDs(ids []string) gemini.ModelsListResponse {
	defaults := gemini.DefaultModels()
	byID := make(map[string]gemini.Model, len(defaults))
	for _, model := range defaults {
		byID[strings.TrimPrefix(model.Name, "models/")] = model
	}
	models := make([]gemini.Model, 0, len(ids))
	for _, id := range ids {
		if model, ok := byID[id]; ok {
			models = append(models, model)
			continue
		}
		models = append(models, gemini.Model{
			Name:                       "models/" + id,
			SupportedGenerationMethods: []string{"generateContent", "streamGenerateContent"},
		})
	}
	return gemini.ModelsListResponse{Models: models}
}

func antigravityModelsForCapabilityIDs(ids []string) []antigravity.ClaudeModel {
	defaults := antigravity.ModelMetadata()
	byID := make(map[string]antigravity.ClaudeModel, len(defaults))
	for _, model := range defaults {
		byID[model.ID] = model
	}
	models := make([]antigravity.ClaudeModel, 0, len(ids))
	for _, id := range ids {
		if model, ok := byID[id]; ok {
			models = append(models, model)
			continue
		}
		models = append(models, antigravity.ClaudeModel{ID: id, Type: "model", DisplayName: id})
	}
	return models
}

// HasModelListFilter returns true once the model-list filter is wired. Used
// by wire_assertion_tk_test.go to prove production DI ran the setter.
func (h *GatewayHandler) HasModelListFilter() bool {
	return h != nil && h.tkModelListFilter != nil
}

// tkFilterModelIDs applies the model-list filter to a slice of model IDs and
// returns the filtered set. Safe to call when h.tkModelListFilter is nil
// (fail-open → returns ids unchanged).
func (h *GatewayHandler) tkFilterModelIDs(ctx context.Context, platform string, ids []string) []string {
	if h == nil || h.tkModelListFilter == nil {
		return ids
	}
	return h.tkModelListFilter.FilterClientFacing(ctx, platform, ids)
}

// servableIDs returns the CatalogPolicy projection used by /v1/models-family
// fallbacks (service.ServableClientFacingIDs via the wired model-list filter):
// per-platform catalog candidates, priced, and not structurally-gone. Shared
// with /pricing and Your-Menu; this is a display projection, not a delivery
// verdict. Nil-safe: no filter wired → ServableClientFacingIDs fail-opens to
// the candidate set.
func (h *GatewayHandler) servableIDs(ctx context.Context, platform string) []string {
	if h == nil || h.tkModelListFilter == nil {
		return service.ServableClientFacingIDs(ctx, platform, nil, nil)
	}
	return h.tkModelListFilter.ServableClientFacingIDs(ctx, platform)
}

// tkOpenAIDefaultModelIDs returns the /v1/models fallback for OpenAI-compat
// platforms as []openai.Model, synthesized from the CatalogPolicy projection
// (servableIDs) and preferring the canonical openai.DefaultModels entry for an id
// when present (DisplayName/Created fidelity), else synthesizing — mirroring
// writeOpenAIModelsList. Converges with /pricing (drops advertised_dead like
// gpt-5.6*/gpt-image-*; surfaces every servable allowlist id).
func (h *GatewayHandler) tkOpenAIDefaultModelIDs(ctx context.Context, platform string) []openai.Model {
	return openai.ModelsForIDs(h.servableIDs(ctx, platform))
}

// tkClaudeDefaultModelIDs returns the /v1/models fallback for Claude as
// []claude.Model, synthesized from the CatalogPolicy projection. The allowlist carries
// BASE ids (claude-opus-4-5) while claude.DefaultModels carries the canonical (often
// DATED) form (claude-opus-4-5-20251101); we index DefaultModels by their
// denormalized (base) id so a base servable id reuses the canonical entry —
// preserving the dated /v1/models wire form + DisplayName — and synthesize for
// allowlist-only ids absent from DefaultModels (e.g. claude-opus-4-1).
func (h *GatewayHandler) tkClaudeDefaultModelIDs(ctx context.Context, platform string) []claude.Model {
	return claude.ModelsForIDs(h.servableIDs(ctx, platform))
}

// tkAntigravityDefaultModels returns the /antigravity/models fallback as
// []antigravity.ClaudeModel, synthesized from the Antigravity CatalogPolicy
// projection (converged Gemini public surface; gpt-oss excluded). Preserves
// the []ClaudeModel shape (R-001) and prefers the canonical
// antigravity.DefaultModels() entry for DisplayName fidelity. The group
// supported_model_scopes filter still runs after this in AntigravityModels.
func (h *GatewayHandler) tkAntigravityDefaultModels(ctx context.Context) []antigravity.ClaudeModel {
	defaults := antigravity.ModelMetadata()
	byID := make(map[string]antigravity.ClaudeModel, len(defaults))
	for _, m := range defaults {
		byID[m.ID] = m
	}
	ids := h.servableIDs(ctx, service.PlatformAntigravity)
	out := make([]antigravity.ClaudeModel, 0, len(ids))
	for _, id := range ids {
		if m, ok := byID[id]; ok {
			out = append(out, m)
			continue
		}
		out = append(out, antigravity.ClaudeModel{ID: id, Type: "model", DisplayName: id})
	}
	return out
}

// tkGeminiDefaultModelsList returns the /v1/models fallback for the gemini platform
// as []geminicli.Model, synthesized from the CatalogPolicy projection so the gemini
// /v1/models list converges with /pricing (drops advertised_dead like
// gemini-2.0-flash). Prefers the canonical geminicli.DefaultModels entry for
// DisplayName fidelity.
func (h *GatewayHandler) tkGeminiDefaultModelsList(ctx context.Context) []geminicli.Model {
	return geminicli.ModelsForIDs(h.servableIDs(ctx, service.PlatformGemini))
}

// tkGeminiFallbackModelsList returns the /v1beta/models fallback as a
// gemini.ModelsListResponse, synthesized from the CatalogPolicy projection. gemini.Model
// uses the "models/<id>" Name prefix; we restore it on output and prefer the
// canonical gemini.DefaultModels() entry (carrying SupportedGenerationMethods) when
// present, synthesizing a bare Name otherwise (a servable media id is advertised
// faithfully — without claiming generateContent it owns).
//
// Used by GeminiV1BetaListModels fallback paths (review finding CF-001).
func (h *GatewayHandler) tkGeminiFallbackModelsList(ctx context.Context) gemini.ModelsListResponse {
	defaults := gemini.DefaultModels()
	byID := make(map[string]gemini.Model, len(defaults))
	for _, m := range defaults {
		byID[strings.TrimPrefix(m.Name, "models/")] = m
	}
	ids := h.servableIDs(ctx, service.PlatformGemini)
	out := make([]gemini.Model, 0, len(ids))
	for _, id := range ids {
		if m, ok := byID[id]; ok {
			out = append(out, m)
			continue
		}
		out = append(out, gemini.Model{Name: "models/" + id})
	}
	return gemini.ModelsListResponse{Models: out}
}

// antigravityModelScope classifies an antigravity model id into the group
// supported_model_scopes vocabulary ("claude" / "gemini_text" / "gemini_image").
// gpt-oss gets its own bucket so a group without its scope filters it out (it is
// neither a gemini text nor image scope). Same bucketing as the frontend
// SubscriptionPlanCard badge labels (claude / gemini_text→Gemini / gemini_image→
// Imagen). Note the UseKeyModal usage guide does NOT classify per-model — it only
// gates the claude *flavor* on scopes.includes('claude'); the gemini_text vs
// gemini_image split is enforced here on /antigravity/v1/models only.
func antigravityModelScope(id string) string {
	l := strings.ToLower(strings.TrimSpace(id))
	switch {
	case strings.HasPrefix(l, "claude-"):
		return "claude"
	case strings.HasPrefix(l, "gpt-oss"):
		return "gpt_oss"
	case strings.Contains(l, "image"):
		return "gemini_image"
	default:
		return "gemini_text"
	}
}

// tkAntigravityFilterModelsByGroupScopes keeps only models whose scope is in the
// group's supported_model_scopes. Empty scopes = no restriction (back-compat for
// pre-#774 groups). The explicit account model_mapping ops apply flow can
// converge active Antigravity groups to [claude, gemini_text, gemini_image],
// while legacy/narrow groups can still intentionally hide Claude from
// /antigravity/v1/models until an operator applies that change.
func tkAntigravityFilterModelsByGroupScopes(scopes []string, models []antigravity.ClaudeModel) []antigravity.ClaudeModel {
	if len(scopes) == 0 {
		return models
	}
	allow := make(map[string]bool, len(scopes))
	for _, s := range scopes {
		allow[strings.TrimSpace(s)] = true
	}
	out := make([]antigravity.ClaudeModel, 0, len(models))
	for _, m := range models {
		if allow[antigravityModelScope(m.ID)] {
			out = append(out, m)
		}
	}
	return out
}
