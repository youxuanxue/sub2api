// Package openai provides helpers and types for OpenAI API integration.
package openai

import (
	_ "embed"
	"encoding/json"
	"fmt"
	"strings"
)

// Model represents an OpenAI model
type Model struct {
	ID          string `json:"id"`
	Object      string `json:"object"`
	Created     int64  `json:"created"`
	OwnedBy     string `json:"owned_by"`
	Type        string `json:"type"`
	DisplayName string `json:"display_name"`
}

// DefaultModels OpenAI models list
var DefaultModels = []Model{
	{ID: "gpt-5.6-sol", Object: "model", Created: 1780876800, OwnedBy: "openai", Type: "model", DisplayName: "GPT-5.6 Sol"},
	{ID: "gpt-6", Object: "model", Created: 1788480000, OwnedBy: "openai", Type: "model", DisplayName: "GPT-6 (Astra)"},
	{ID: "gpt-5.6", Object: "model", Created: 1780876800, OwnedBy: "openai", Type: "model", DisplayName: "GPT-5.6 (Sol)"},
	{ID: "gpt-5", Object: "model", Created: 1733011200, OwnedBy: "openai", Type: "model", DisplayName: "GPT-5"},
	{ID: "gpt-5-chat", Object: "model", Created: 1733011200, OwnedBy: "openai", Type: "model", DisplayName: "GPT-5 Chat"},
	{ID: "gpt-5-chat-latest", Object: "model", Created: 1733011200, OwnedBy: "openai", Type: "model", DisplayName: "GPT-5 Chat Latest"},
	{ID: "gpt-5-mini", Object: "model", Created: 1733011200, OwnedBy: "openai", Type: "model", DisplayName: "GPT-5 Mini"},
	{ID: "gpt-5-nano", Object: "model", Created: 1733011200, OwnedBy: "openai", Type: "model", DisplayName: "GPT-5 Nano"},
	{ID: "gpt-5-pro", Object: "model", Created: 1733011200, OwnedBy: "openai", Type: "model", DisplayName: "GPT-5 Pro"},
	{ID: "gpt-5-search-api", Object: "model", Created: 1733011200, OwnedBy: "openai", Type: "model", DisplayName: "GPT-5 Search API"},
	{ID: "gpt-5.1", Object: "model", Created: 1733011200, OwnedBy: "openai", Type: "model", DisplayName: "GPT-5.1"},
	{ID: "gpt-5.1-chat-latest", Object: "model", Created: 1733011200, OwnedBy: "openai", Type: "model", DisplayName: "GPT-5.1 Chat Latest"},
	{ID: "gpt-5.6-terra", Object: "model", Created: 1780876800, OwnedBy: "openai", Type: "model", DisplayName: "GPT-5.6 Terra"},
	{ID: "gpt-5.6-luna", Object: "model", Created: 1780876800, OwnedBy: "openai", Type: "model", DisplayName: "GPT-5.6 Luna"},
	{ID: "gpt-6.3-astra", Object: "model", Created: 1797033600, OwnedBy: "openai", Type: "model", DisplayName: "GPT-6.3 Astra"},
	{ID: "gpt-6.2-sol", Object: "model", Created: 1795392000, OwnedBy: "openai", Type: "model", DisplayName: "GPT-6.2 Sol"},
	{ID: "gpt-6.2-astra", Object: "model", Created: 1795392000, OwnedBy: "openai", Type: "model", DisplayName: "GPT-6.2 Astra"},
	{ID: "gpt-6.1-terra", Object: "model", Created: 1792972800, OwnedBy: "openai", Type: "model", DisplayName: "GPT-6.1 Terra"},
	{ID: "gpt-6.1-sol", Object: "model", Created: 1790640000, OwnedBy: "openai", Type: "model", DisplayName: "GPT-6.1 Sol"},
	{ID: "gpt-6-terra", Object: "model", Created: 1790035200, OwnedBy: "openai", Type: "model", DisplayName: "GPT-6 Terra"},
	{ID: "gpt-6-sol", Object: "model", Created: 1790035200, OwnedBy: "openai", Type: "model", DisplayName: "GPT-6 Sol"},
	{ID: "gpt-6.1", Object: "model", Created: 1790640000, OwnedBy: "openai", Type: "model", DisplayName: "GPT-6.1 (Sol)"},
	{ID: "gpt-6-luna", Object: "model", Created: 1790035200, OwnedBy: "openai", Type: "model", DisplayName: "GPT-6 Luna"},
	{ID: "gpt-6-astra", Object: "model", Created: 1788480000, OwnedBy: "openai", Type: "model", DisplayName: "GPT-6 Astra"},
	{ID: "gpt-5.5", Object: "model", Created: 1776873600, OwnedBy: "openai", Type: "model", DisplayName: "GPT-5.5"},
	{ID: "gpt-5.4", Object: "model", Created: 1738368000, OwnedBy: "openai", Type: "model", DisplayName: "GPT-5.4"},
	{ID: "gpt-5.4-mini", Object: "model", Created: 1738368000, OwnedBy: "openai", Type: "model", DisplayName: "GPT-5.4 Mini"},
	{ID: "gpt-5.4-pro", Object: "model", Created: 1738368000, OwnedBy: "openai", Type: "model", DisplayName: "GPT-5.4 Pro"},
	{ID: "gpt-5.3-codex-spark", Object: "model", Created: 1735689600, OwnedBy: "openai", Type: "model", DisplayName: "GPT-5.3 Codex Spark"},
	{ID: "codex-auto-review", Object: "model", Created: 1776902400, OwnedBy: "openai", Type: "model", DisplayName: "Codex Auto Review"},
	{ID: "gpt-image-1", Object: "model", Created: 1733875200, OwnedBy: "openai", Type: "model", DisplayName: "GPT Image 1"},
	{ID: "gpt-image-1.5", Object: "model", Created: 1735689600, OwnedBy: "openai", Type: "model", DisplayName: "GPT Image 1.5"},
	{ID: "gpt-image-2", Object: "model", Created: 1738368000, OwnedBy: "openai", Type: "model", DisplayName: "GPT Image 2"},
	{ID: "gpt-image-2.5-flare", Object: "model", Created: 1788825600, OwnedBy: "openai", Type: "model", DisplayName: "GPT Image 2.5 Flare"},
	{ID: "gpt-image-2.5-sunburst", Object: "model", Created: 1788825600, OwnedBy: "openai", Type: "model", DisplayName: "GPT Image 2.5 Sunburst"},
	{ID: "gpt-image-2.6-flare", Object: "model", Created: 1793836800, OwnedBy: "openai", Type: "model", DisplayName: "GPT Image 2.6 Flare"},
	{ID: "gpt-image-2.6-sunburst", Object: "model", Created: 1793836800, OwnedBy: "openai", Type: "model", DisplayName: "GPT Image 2.6 Sunburst"},
}

// DefaultModelIDs returns the default model ID list
func DefaultModelIDs() []string {
	ids := make([]string, len(DefaultModels))
	for i, m := range DefaultModels {
		ids[i] = m.ID
	}
	return ids
}

// ModelsForIDs synthesizes a []Model for the given (servable) ids, preferring the
// canonical DefaultModels entry for an id (DisplayName/Created fidelity) and
// synthesizing a faithful default otherwise. Shared by the gateway /v1/models
// fallback and the admin available-models surface so the two never drift on the
// synthesized display metadata.
func ModelsForIDs(ids []string) []Model {
	byID := make(map[string]Model, len(DefaultModels))
	for _, m := range DefaultModels {
		byID[m.ID] = m
	}
	out := make([]Model, 0, len(ids))
	for _, id := range ids {
		if m, ok := byID[id]; ok {
			out = append(out, m)
			continue
		}
		out = append(out, Model{
			ID:          id,
			Object:      "model",
			Created:     1704067200,
			OwnedBy:     "openai",
			Type:        "model",
			DisplayName: id,
		})
	}
	return out
}

// DefaultTestModel default model for testing OpenAI accounts
const DefaultTestModel = "gpt-5.4"

// CodexUsageProbeModel is the model used for OAuth Codex usage probes.
const CodexUsageProbeModel = "codex-auto-review"

// DefaultInstructions default instructions for non-Codex CLI requests.
// 内容为真实 Codex CLI 的 GPT-5-Codex base prompt（codex 系模型默认）。
//
//go:embed instructions.txt
var DefaultInstructions string

// instructionsGPT51 / instructionsGPT52 / instructionsGPT55 / instructionsGPT56 /
// instructionsGPT6Astra / instructionsGPT6Sol / instructionsGPT6Luna are official
// Codex base prompts synced from openai/codex rust-v0.172.0 for model-aware
// default instruction selection. GPT-5.5 remains the fallback for unpinned models.
//
//go:embed instructions_gpt5_1.txt
var instructionsGPT51 string

//go:embed instructions_gpt5_2.txt
var instructionsGPT52 string

//go:embed instructions_gpt5_5.txt
var instructionsGPT55 string

//go:embed instructions_gpt5_6.txt
var instructionsGPT56 string

//go:embed instructions_gpt6_astra.txt
var instructionsGPT6Astra string

//go:embed instructions_gpt6_sol.txt
var instructionsGPT6Sol string

//go:embed instructions_gpt6_luna.txt
var instructionsGPT6Luna string

// CodexGPT63AstraMetadata is the official descriptor synced from openai/codex
// rust-v0.177.3, codex-rs/models-manager/models.json.
//
//go:embed codex_gpt63_astra.json
var CodexGPT63AstraMetadata []byte

// GPT-6.2 descriptors preserve catalog metadata from the 2026-11-17 Codex models
// response while syncing instructions_template to openai/codex rust-v0.172.0.
//
//go:embed codex_gpt62_sol.json
var CodexGPT62SolMetadata []byte

//go:embed codex_gpt62_astra.json
var CodexGPT62AstraMetadata []byte

// CodexGPT61SolMetadata / CodexGPT61TerraMetadata are official descriptors from
// openai/codex with instructions_template synced to rust-v0.172.0.
//
//go:embed codex_gpt61_sol.json
var CodexGPT61SolMetadata []byte

//go:embed codex_gpt61_terra.json
var CodexGPT61TerraMetadata []byte

// codexInstructionsTemplate returns the base prompt bundled in an official
// Codex model descriptor.
func codexInstructionsTemplate(descriptor []byte) string {
	var metadata struct {
		ModelMessages struct {
			InstructionsTemplate string `json:"instructions_template"`
		} `json:"model_messages"`
	}
	if err := json.Unmarshal(descriptor, &metadata); err != nil {
		panic(err)
	}
	return metadata.ModelMessages.InstructionsTemplate
}

// latestCodexInstructions 返回当前已知最新版本的 Codex base instructions，
// 当前为 GPT-5.5；若 5.5 prompt 意外为空则回退到 DefaultInstructions 保证非空。
func latestCodexInstructions() string {
	if v := strings.TrimSpace(instructionsGPT55); v != "" {
		return instructionsGPT55
	}
	return DefaultInstructions
}

// CanonicalizeOpenAIModelAliasSpelling normalizes provider prefixes, case,
// separators, and known compact spellings used by OpenAI model aliases.
func CanonicalizeOpenAIModelAliasSpelling(model string) string {
	model = strings.TrimSpace(model)
	if slash := strings.LastIndexByte(model, '/'); slash >= 0 {
		model = strings.TrimSpace(model[slash+1:])
	}
	model = strings.ToLower(model)
	if model == "" {
		return ""
	}

	normalized := strings.ReplaceAll(model, "_", "-")
	normalized = strings.Join(strings.Fields(normalized), "-")
	for strings.Contains(normalized, "--") {
		normalized = strings.ReplaceAll(normalized, "--", "-")
	}

	if strings.HasPrefix(normalized, "gpt5") {
		normalized = "gpt-5" + strings.TrimPrefix(normalized, "gpt5")
	}
	if !strings.HasPrefix(normalized, "gpt-") && !strings.Contains(normalized, "codex") {
		return ""
	}

	replacements := []struct {
		from string
		to   string
	}{
		{"gpt-5.4mini", "gpt-5.4-mini"},
		{"gpt-5.4nano", "gpt-5.4-nano"},
		{"gpt-5.3-codexspark", "gpt-5.3-codex-spark"},
		{"gpt-5.3codexspark", "gpt-5.3-codex-spark"},
		{"gpt-5.3codex", "gpt-5.3-codex"},
	}
	for _, replacement := range replacements {
		normalized = strings.ReplaceAll(normalized, replacement.from, replacement.to)
	}
	return normalized
}

// CodexBaseInstructionsForModel returns the bundled official Codex base prompt
// matching the model family (synced from openai/codex rust-v0.177.3 / rust-v0.172.0):
//   - gpt-6.3-astra -> GPT-6.3 instructions_template
//   - gpt-6.2-sol / gpt-6.2-astra -> GPT-6.2 instructions_template
//   - gpt-6.1-sol / gpt-6.1-terra -> GPT-6.1 instructions_template
//   - gpt-6-sol / gpt-6-luna -> GPT-6 Sol / Luna prompt
//   - gpt-6 / gpt-6-astra -> GPT-6 Astra prompt
//   - *codex* models -> GPT-5-Codex prompt
//   - gpt-5.6* models -> GPT-5.6 prompt
//   - gpt-5.5* -> GPT-5.5 prompt
//   - gpt-5.2* / gpt-5.1* -> GPT-5.2 / GPT-5.1 prompt
//   - others -> fallback to latestCodexInstructions (GPT-5.5)
func CodexBaseInstructionsForModel(model string) string {
	canonical := CanonicalizeOpenAIModelAliasSpelling(model)
	switch {
	case GPT63ModelID(canonical) == "gpt-6.3-astra":
		return codexInstructionsTemplate(CodexGPT63AstraMetadata)
	case GPT62ModelID(canonical) == "gpt-6.2-sol":
		return codexInstructionsTemplate(CodexGPT62SolMetadata)
	case GPT62ModelID(canonical) == "gpt-6.2-astra":
		return codexInstructionsTemplate(CodexGPT62AstraMetadata)
	case IsGPT61SolModelSpelling(canonical):
		return codexInstructionsTemplate(CodexGPT61SolMetadata)
	case IsGPT61TerraModelSpelling(canonical):
		return codexInstructionsTemplate(CodexGPT61TerraMetadata)
	case IsGPT6SolOrLunaModelSpelling(canonical):
		if canonical == "gpt-6-sol" || strings.HasPrefix(canonical, "gpt-6-sol-") {
			if v := strings.TrimSpace(instructionsGPT6Sol); v != "" {
				return instructionsGPT6Sol
			}
		}
		if canonical == "gpt-6-luna" || strings.HasPrefix(canonical, "gpt-6-luna-") {
			if v := strings.TrimSpace(instructionsGPT6Luna); v != "" {
				return instructionsGPT6Luna
			}
		}
	case canonical == "gpt-6" || canonical == "gpt-6-astra" || strings.HasPrefix(canonical, "gpt-6-astra-"):
		if v := strings.TrimSpace(instructionsGPT6Astra); v != "" {
			return instructionsGPT6Astra
		}
	case IsGPT61SolModelSpelling(model):
		return latestCodexInstructions()
	case IsGPT6SolOrLunaModelSpelling(model):
		return latestCodexInstructions()
	case strings.Contains(canonical, "codex"):
		return DefaultInstructions
	case strings.HasPrefix(canonical, "gpt-5.6"):
		if v := strings.TrimSpace(instructionsGPT56); v != "" {
			return instructionsGPT56
		}
	case strings.HasPrefix(canonical, "gpt-5.5"):
		return latestCodexInstructions()
	case strings.HasPrefix(canonical, "gpt-5.2"):
		if v := strings.TrimSpace(instructionsGPT52); v != "" {
			return instructionsGPT52
		}
	case strings.HasPrefix(canonical, "gpt-5.1"):
		if v := strings.TrimSpace(instructionsGPT51); v != "" {
			return instructionsGPT51
		}
	}
	return latestCodexInstructions()
}

// IsGPT6SolOrLunaModelSpelling recognizes official IDs and existing local effort/compact suffixes.
func IsGPT6SolOrLunaModelSpelling(model string) bool {
	canonical := CanonicalizeOpenAIModelAliasSpelling(model)
	for _, base := range []string{"gpt-6-sol", "gpt-6-luna"} {
		if canonical == base {
			return true
		}
		suffix, ok := strings.CutPrefix(canonical, base+"-")
		if ok {
			switch suffix {
			case "none", "low", "medium", "high", "xhigh", "max", "openai-compact":
				return true
			}
		}
	}
	return false
}

// GPT63ModelID returns the published model ID for dated snapshots and local
// effort/compact spellings. Keep disabled effort suffixes identifiable for
// request validation. Codex CLI UI aliases ("ultra", "persistent") are
// intentionally excluded from raw API model/effort spellings because Codex
// resolves them client-side.
func GPT63ModelID(model string) string {
	canonical := CanonicalizeOpenAIModelAliasSpelling(model)
	if canonical == "gpt-6.3-astra" {
		return "gpt-6.3-astra"
	}
	suffix, ok := strings.CutPrefix(canonical, "gpt-6.3-astra-")
	if ok {
		switch suffix {
		case "none", "minimal", "low", "medium", "high", "xhigh", "max", "openai-compact":
			return "gpt-6.3-astra"
		}
		if isGPT6DateSuffix(suffix) {
			return "gpt-6.3-astra"
		}
	}
	return ""
}

func isGPT6DateSuffix(suffix string) bool {
	if len(suffix) != 10 || suffix[4] != '-' || suffix[7] != '-' {
		return false
	}
	for i := 0; i < len(suffix); i++ {
		if i == 4 || i == 7 {
			continue
		}
		if suffix[i] < '0' || suffix[i] > '9' {
			return false
		}
	}
	return true
}

// GPT62ModelID returns the published model ID for local effort and compact
// spellings. Keep disabled effort suffixes identifiable for request validation.
func GPT62ModelID(model string) string {
	canonical := CanonicalizeOpenAIModelAliasSpelling(model)
	for _, base := range []string{"gpt-6.2-sol", "gpt-6.2-astra"} {
		if canonical == base {
			return base
		}
		suffix, ok := strings.CutPrefix(canonical, base+"-")
		if ok {
			switch suffix {
			case "none", "minimal", "low", "medium", "high", "xhigh", "max", "ultra", "openai-compact":
				return base
			}
		}
	}
	return ""
}

// IsGPT56SolModelSpelling recognizes gpt-5.6-sol and its effort/compact suffixes.
// Single source of truth for this family's spelling across gateway predicates.
func IsGPT56SolModelSpelling(model string) bool {
	canonical := CanonicalizeOpenAIModelAliasSpelling(model)
	return canonical == "gpt-5.6-sol" || strings.HasPrefix(canonical, "gpt-5.6-sol-")
}

// IsGPT61SolModelSpelling recognizes the published model and local effort/compact
// spellings. Invalid effort suffixes remain identifiable for request validation.
func IsGPT61SolModelSpelling(model string) bool {
	canonical := CanonicalizeOpenAIModelAliasSpelling(model)
	if canonical == "gpt-6.1" || canonical == "gpt-6.1-sol" {
		return true
	}
	suffix, ok := strings.CutPrefix(canonical, "gpt-6.1-sol-")
	if !ok {
		return false
	}
	switch suffix {
	case "none", "minimal", "low", "medium", "high", "xhigh", "max", "ultra", "openai-compact":
		return true
	default:
		return false
	}
}

// IsGPT6SolFamilyModelSpelling covers gpt-6-sol / gpt-6-luna / gpt-6.1-sol /
// gpt-6.2-sol request compatibility (sampling strip, chat tools effort pin,
// registry price lookup). Do not use for blanket "none" passthrough: gpt-6.1-sol
// rejects none/minimal; gpt-6.2-sol/astra reject none/minimal except the Chat
// Completions tools escape hatch (see ChatCompletionsToolsRequireReasoningNone).
func IsGPT6SolFamilyModelSpelling(model string) bool {
	return IsGPT6SolOrLunaModelSpelling(model) || IsGPT61SolModelSpelling(model) || IsGPT62SolModelSpelling(model)
}

// IsGPT61TerraModelSpelling recognizes gpt-6.1-terra and its effort/compact suffixes.
func IsGPT61TerraModelSpelling(model string) bool {
	canonical := CanonicalizeOpenAIModelAliasSpelling(model)
	if canonical == "gpt-6.1-terra" {
		return true
	}
	suffix, ok := strings.CutPrefix(canonical, "gpt-6.1-terra-")
	if !ok {
		return false
	}
	switch suffix {
	case "none", "minimal", "low", "medium", "high", "xhigh", "max", "openai-compact":
		return true
	default:
		return false
	}
}

// IsGPT62SolModelSpelling recognizes gpt-6.2-sol and its effort/compact suffixes.
// Official docs reject none; local effort suffixes still keep the wire id family.
func IsGPT62SolModelSpelling(model string) bool {
	return GPT62ModelID(model) == "gpt-6.2-sol"
}

// IsGPT62AstraModelSpelling recognizes gpt-6.2-astra and its effort/compact suffixes.
// Official docs reject none; local effort suffixes still keep the wire id family.
func IsGPT62AstraModelSpelling(model string) bool {
	return GPT62ModelID(model) == "gpt-6.2-astra"
}

// GPT61ToolOnlySpelling is the single source of truth for the gpt-6.1 family
// whose tool calls are only served by the Responses API. Both the native route
// guard and the Responses->Chat fallback effort pin derive from this predicate;
// add new 6.1 tool-only spellings here, not at each call site.
func GPT61ToolOnlySpelling(model string) bool {
	return IsGPT61SolModelSpelling(model) || IsGPT61TerraModelSpelling(model)
}

// RequiresResponsesForToolCalls reports models whose tool calls are only
// available through the Responses API on Chat Completions identity routes.
// gpt-6.2-sol/astra and gpt-6.3 are excluded: their native Chat upstreams carry
// function tools with the client's own reasoning effort (no none pin). Only the
// gpt-6.1 family has no chat_completions tools path at all.
func RequiresResponsesForToolCalls(model string) bool {
	return GPT61ToolOnlySpelling(model)
}

// ChatCompletionsToolsRequireReasoningNone reports models whose NATIVE Chat
// Completions upstream rejects function tools unless reasoning_effort is none.
// Only gpt-6-sol/luna have this escape hatch.
//
// gpt-6.2-sol, gpt-6.2-astra and gpt-6.3-astra were removed (2026-12-17): prod
// showed their Chat upstreams REJECT none while accepting the client's
// medium/low/high/xhigh with tools — pinning none produced 4306
// "does not support 'none'" 400s on account 139 (tokensea). For gpt-6.2, the
// Responses->Chat fallback still pins none via
// ResponsesChatFallbackToolsRequireReasoningNone; gpt-6.3-astra never pins none
// on either native Chat or Responses->Chat fallback because its Chat upstream
// carries tools with low/medium/high/xhigh/max and always rejects "none".
func ChatCompletionsToolsRequireReasoningNone(model string) bool {
	return IsGPT6SolOrLunaModelSpelling(model)
}

// ChatCompletionsAllowsReasoningNoneWithTools is the validator escape hatch for
// models that reject reasoning_effort=none in general but accept it on Chat
// Completions when function tools are present. Kept in sync with the
// Responses->Chat fallback pin set: an outbound none pinned by that path must
// pass validateGPT61RawEffort. gpt-6.3-astra is excluded because neither native
// Chat nor Responses->Chat fallback pins none on GPT-6.3, and GPT-6.3 upstreams
// reject reasoning_effort="none" even when function tools are present.
func ChatCompletionsAllowsReasoningNoneWithTools(model string) bool {
	return IsGPT62SolModelSpelling(model) || IsGPT62AstraModelSpelling(model)
}

// ResponsesChatFallbackToolsRequireReasoningNone reports models whose
// /v1/chat/completions upstream rejects function tools unless reasoning_effort
// is none. When a Responses request is downgraded to Chat Completions (NewAPI
// bridge / raw fallback / messages fallback) the Chat upstream demands
// effort=none for tool calls. OpenAI returns e.g. "Function tools with
// reasoning_effort are not supported for gpt-6.1-sol in /v1/chat/completions
// ... set reasoning_effort to 'none'" (prod 2026-12-16).
//
// The set is intentionally a SUPERSET of the native-Chat pin set for Sol/6.2
// families: it keeps gpt-6.2-sol/astra plus gpt-6.1 and gpt-5.6 Sol. However,
// gpt-6.3-astra (like gpt-6-astra) MUST NOT be included: on /v1/chat/completions
// (including account 139 tokensea Responses->Chat fallback), gpt-6.3-astra
// natively accepts function tools with low/medium/high/xhigh/max and rejects
// "none" with 400 (`gpt-6.3-astra does not support reasoning effort "none";
// use low, medium, high, xhigh or max`, prod 2026-12-17).
func ResponsesChatFallbackToolsRequireReasoningNone(model string) bool {
	return IsGPT6SolOrLunaModelSpelling(model) ||
		GPT61ToolOnlySpelling(model) ||
		IsGPT56SolModelSpelling(model) ||
		IsGPT62SolModelSpelling(model) ||
		IsGPT62AstraModelSpelling(model)
}

// RequiresChatMaxCompletionTokens reports Chat Completions models that reject
// top-level max_tokens and require max_completion_tokens instead (o-series and
// GPT-5+/GPT-6+ reasoning families). gpt-4o and earlier keep max_tokens.
func RequiresChatMaxCompletionTokens(model string) bool {
	canonical := CanonicalizeOpenAIModelAliasSpelling(model)
	if canonical == "" {
		canonical = strings.ToLower(strings.TrimSpace(model))
		if slash := strings.LastIndexByte(canonical, '/'); slash >= 0 {
			canonical = strings.TrimSpace(canonical[slash+1:])
		}
		canonical = strings.ReplaceAll(canonical, "_", "-")
	}
	if canonical == "" {
		return false
	}
	switch {
	case strings.HasPrefix(canonical, "o1"),
		strings.HasPrefix(canonical, "o3"),
		strings.HasPrefix(canonical, "o4"),
		strings.HasPrefix(canonical, "gpt-5"),
		strings.HasPrefix(canonical, "gpt-6"):
		return true
	default:
		return false
	}
}

// ValidateGPT61SolReasoningEffort rejects disabled reasoning instead of silently
// increasing the client's requested effort on compatibility paths.
func ValidateGPT61SolReasoningEffort(model, effort string) error {
	if IsGPT61SolModelSpelling(model) {
		switch strings.ToLower(strings.TrimSpace(effort)) {
		case "none", "minimal":
			return fmt.Errorf("gpt-6.1-sol does not support reasoning effort %q; use low, medium, high, xhigh or max", effort)
		}
	}
	return nil
}

// ValidateGPT61TerraReasoningEffort rejects the unpublished minimal level;
// GPT-6.1 Terra accepts none through max.
func ValidateGPT61TerraReasoningEffort(model, effort string) error {
	if IsGPT61TerraModelSpelling(model) && strings.EqualFold(strings.TrimSpace(effort), "minimal") {
		return fmt.Errorf("gpt-6.1-terra does not support reasoning effort %q; use none, low, medium, high, xhigh or max", effort)
	}
	return nil
}

// ValidateGPT62ReasoningEffort rejects disabled reasoning for gpt-6.2-sol/astra.
func ValidateGPT62ReasoningEffort(model, effort string) error {
	if !IsGPT62SolModelSpelling(model) && !IsGPT62AstraModelSpelling(model) {
		return nil
	}
	switch strings.ToLower(strings.TrimSpace(effort)) {
	case "none", "minimal":
		owner := "gpt-6.2-sol"
		if IsGPT62AstraModelSpelling(model) {
			owner = "gpt-6.2-astra"
		}
		return fmt.Errorf("%s does not support reasoning effort %q; use low, medium, high, xhigh or max", owner, effort)
	}
	return nil
}

// ValidateGPT63ReasoningEffort rejects disabled and minimal reasoning on GPT-6.3.
func ValidateGPT63ReasoningEffort(model, effort string) error {
	switch strings.ToLower(strings.TrimSpace(effort)) {
	case "none", "minimal":
		if base := GPT63ModelID(model); base != "" {
			return fmt.Errorf("%s does not support reasoning effort %q; use low, medium, high, xhigh or max", base, effort)
		}
	}
	return nil
}

// ValidateGPT61ReasoningEffort applies the published effort scale of GPT-6.1,
// GPT-6.2, and GPT-6.3 models that share the same request-body gate.
func ValidateGPT61ReasoningEffort(model, effort string) error {
	if err := ValidateGPT63ReasoningEffort(model, effort); err != nil {
		return err
	}
	if err := ValidateGPT61SolReasoningEffort(model, effort); err != nil {
		return err
	}
	if err := ValidateGPT61TerraReasoningEffort(model, effort); err != nil {
		return err
	}
	return ValidateGPT62ReasoningEffort(model, effort)
}

// ResponsesRejectsReasoningNone reports whether a model's Responses endpoint
// rejects disabled reasoning ("none"). It derives directly from
// ValidateGPT61ReasoningEffort so the gateway's effort downgrade and its
// validation share one model-set source of truth: gpt-6.1-sol, gpt-6.2-sol,
// gpt-6.2-astra and gpt-6.3-astra reject none; gpt-6.1-terra and gpt-6-sol/luna
// accept it. Codex CLI 0.177/0.178 sends reasoning.effort=none to disable
// reasoning; on those models the Responses upstream answers 400 (prod
// 2026-12-16), so the gateway downgrades none to low before forwarding.
func ResponsesRejectsReasoningNone(model string) bool {
	return ValidateGPT61ReasoningEffort(model, "none") != nil
}
