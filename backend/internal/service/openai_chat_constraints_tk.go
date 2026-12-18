package service

import (
	"encoding/json"
	"errors"
	"math"
	"strconv"
	"strings"

	newapiconstant "github.com/QuantumNous/new-api/constant"
	newapitypes "github.com/QuantumNous/new-api/types"
	newapiintegration "github.com/Wei-Shaw/sub2api/internal/integration/newapi"
	"github.com/Wei-Shaw/sub2api/internal/pkg/openai"
	"github.com/Wei-Shaw/sub2api/internal/relay/bridge"
	"github.com/gin-gonic/gin"
	"github.com/tidwall/gjson"
	"github.com/tidwall/sjson"
)

// Volc Agent Plan Chat rejects out-of-range sampling with InvalidParameter 400
// (cn-prod evidence 2026-10-19). max_tokens ceiling is model-specific; only the
// evidenced kimi-k3 family is clamped here (Agent Plan docs: 128k output).
const (
	volcPlanChatTemperatureMax = 2.0
	volcPlanChatTemperatureMin = 0.0
	volcPlanChatTopPMax        = 1.0
	volcPlanChatTopPMin        = 0.0
	volcPlanKimiK3MaxTokensMax = 131072
)

// normalizeChatProviderRequest runs at the selected Chat destination, including
// converted Chat requests. Never mutate the ingress body used by another attempt.
// JSON modes are deliberately untouched: json_object is not a schema guarantee.
func normalizeChatProviderRequest(account *Account, targetURL string, body []byte) ([]byte, error) {
	body, err := normalizeStrictChatDeveloperRoles(account, targetURL, body)
	if err != nil {
		return nil, err
	}
	// OpenAI reasoning Chat models reject max_tokens and non-default
	// temperature/top_p. Remap/strip before Plan coalesce so Ali/Volc
	// destinations that keep their own sampling contracts are unaffected.
	body = preferChatMaxCompletionTokens(body)
	body = stripUnsupportedChatReasoningSampling(body)
	if account == nil || account.Type != AccountTypeAPIKey {
		return body, nil
	}
	base := strings.TrimSuffix(strings.TrimRight(targetURL, "/"), "/chat/completions")
	isAli := newapiintegration.IsAliTokenPlanBaseURL(newapiconstant.ChannelTypeAli, base)
	isVolc := newapiintegration.IsVolcEngineAgentPlanBaseURL(newapiconstant.ChannelTypeVolcEngine, base)
	if !isAli && !isVolc {
		return body, nil
	}
	body = coalescePlanChatTokenLimit(body)
	if isVolc {
		body = clampVolcPlanChatSamplingBounds(body)
	}
	return normalizeChatToolConstraints(body)
}

// preferChatMaxCompletionTokens rewrites top-level max_tokens onto
// max_completion_tokens for Chat models that reject the legacy field
// (prod 2026-12-02: gpt-6.2-astra via TokenSea /v1/chat/completions).
// When both fields are present, a positive max_completion_tokens budget wins;
// otherwise max_tokens is copied. Non-matching models and invalid bodies are
// left untouched. Outbound copy only.
func preferChatMaxCompletionTokens(body []byte) []byte {
	if len(body) == 0 || !gjson.ValidBytes(body) {
		return body
	}
	if !openai.RequiresChatMaxCompletionTokens(gjson.GetBytes(body, "model").String()) {
		return body
	}
	maxTokens := gjson.GetBytes(body, "max_tokens")
	if !maxTokens.Exists() || maxTokens.Type == gjson.Null {
		return body
	}
	completion := gjson.GetBytes(body, "max_completion_tokens")
	keepCompletion := false
	if completion.Exists() && completion.Type != gjson.Null {
		if limit, err := strconv.ParseInt(completion.Raw, 10, 64); err == nil && limit > 0 {
			keepCompletion = true
		}
	}
	out := body
	if !keepCompletion {
		next, err := sjson.SetRawBytes(out, "max_completion_tokens", []byte(maxTokens.Raw))
		if err != nil {
			return body
		}
		out = next
	}
	next, err := sjson.DeleteBytes(out, "max_tokens")
	if err != nil {
		return body
	}
	return next
}

// stripUnsupportedChatReasoningSampling omits top-level sampling fields
// (temperature, top_p) on OpenAI reasoning Chat Completions models that only
// accept default sampling (prod 2026-12-18: gpt-6-luna 400s on #139 TokenSea
// "Unsupported value: 'temperature' does not support 0/0.1 with this model").
//
// Non-reasoning chat snapshots (e.g. gpt-5-chat-latest) and GPT-6 Sol / 5.1
// with explicit reasoning_effort="none" retain sampling fields; GPT-6 Luna
// (gpt-5-mini) always rejects non-default temperature even when effort is none.
func stripUnsupportedChatReasoningSampling(body []byte) []byte {
	if len(body) == 0 || !gjson.ValidBytes(body) {
		return body
	}
	model := gjson.GetBytes(body, "model").String()
	if !openai.RequiresChatMaxCompletionTokens(model) {
		return body
	}
	canonical := canonicalChatSamplingModel(model)
	if chatReasoningSamplingExempt(canonical, body) {
		return body
	}
	out := body
	for _, field := range []string{"temperature", "top_p"} {
		if !gjson.GetBytes(out, field).Exists() {
			continue
		}
		next, err := sjson.DeleteBytes(out, field)
		if err != nil {
			return body
		}
		out = next
	}
	return out
}

func canonicalChatSamplingModel(model string) string {
	if canonical := openai.CanonicalizeOpenAIModelAliasSpelling(model); canonical != "" {
		return canonical
	}
	canonical := strings.ToLower(strings.TrimSpace(model))
	if slash := strings.LastIndexByte(canonical, '/'); slash >= 0 {
		canonical = strings.TrimSpace(canonical[slash+1:])
	}
	return strings.ReplaceAll(canonical, "_", "-")
}

func chatReasoningSamplingExempt(canonical string, body []byte) bool {
	if strings.Contains(canonical, "-chat") {
		return true
	}
	// GPT-6 Sol (gpt-5.1) unlocks sampling parameters when reasoning effort is
	// explicitly disabled ("none"). GPT-6 Luna (gpt-5-mini) never does.
	if canonical == "gpt-6-sol-none" {
		return true
	}
	if strings.HasPrefix(canonical, "gpt-6-sol") || canonical == "gpt-5.1" {
		effort := strings.TrimSpace(gjson.GetBytes(body, "reasoning_effort").String())
		if effort == "" {
			effort = strings.TrimSpace(gjson.GetBytes(body, "reasoning.effort").String())
		}
		return strings.EqualFold(effort, "none")
	}
	return false
}

// coalescePlanChatTokenLimit collapses OpenAI-style dual output limits that
// Volc/Ali Plan reject with 400 "max_tokens and max_completion_tokens cannot
// be set at the same time". Prefer a positive max_completion_tokens budget
// (Chat converter priority), map it onto max_tokens, and drop
// max_completion_tokens. Invalid or non-positive values are left untouched.
func coalescePlanChatTokenLimit(body []byte) []byte {
	value := gjson.GetBytes(body, "max_completion_tokens")
	if !value.Exists() || value.Type == gjson.Null {
		return body
	}
	limit, err := strconv.ParseInt(value.Raw, 10, 64)
	if err != nil || limit <= 0 {
		return body
	}
	next, err := sjson.SetRawBytes(body, "max_tokens", []byte(value.Raw))
	if err != nil {
		return body
	}
	next, err = sjson.DeleteBytes(next, "max_completion_tokens")
	if err != nil {
		return body
	}
	return next
}

// clampVolcPlanChatSamplingBounds keeps Volc Agent Plan Chat requests inside
// supplier sampling ceilings. max_tokens is clamped only for the evidenced
// kimi-k3 family (128k); other Agent Plan models keep native higher budgets.
// Outbound copy only; ingress for retry stays untouched.
func clampVolcPlanChatSamplingBounds(body []byte) []byte {
	shaped := clampJSONFloatField(body, "temperature", volcPlanChatTemperatureMin, volcPlanChatTemperatureMax)
	shaped = clampJSONFloatField(shaped, "top_p", volcPlanChatTopPMin, volcPlanChatTopPMax)
	if resolveMoonshotThinkingFamily(gjson.GetBytes(shaped, "model").String()) != moonshotThinkingK3 {
		return shaped
	}
	shaped = clampJSONIntFieldMax(shaped, "max_tokens", volcPlanKimiK3MaxTokensMax)
	shaped = clampJSONIntFieldMax(shaped, "max_completion_tokens", volcPlanKimiK3MaxTokensMax)
	return shaped
}

func clampJSONFloatField(body []byte, path string, min, max float64) []byte {
	value := gjson.GetBytes(body, path)
	if !value.Exists() || value.Type != gjson.Number {
		return body
	}
	current := value.Float()
	if math.IsNaN(current) || math.IsInf(current, 0) {
		return body
	}
	clamped := current
	if clamped > max {
		clamped = max
	}
	if clamped < min {
		clamped = min
	}
	if clamped == current {
		return body
	}
	next, err := sjson.SetBytes(body, path, clamped)
	if err != nil {
		return body
	}
	return next
}

func clampJSONIntFieldMax(body []byte, path string, max int64) []byte {
	value := gjson.GetBytes(body, path)
	if !value.Exists() || value.Type != gjson.Number {
		return body
	}
	current, err := strconv.ParseInt(value.Raw, 10, 64)
	if err != nil || current <= max {
		return body
	}
	next, err := sjson.SetBytes(body, path, max)
	if err != nil {
		return body
	}
	return next
}

func normalizeBridgeChatProviderRequest(account *Account, in bridge.ChannelContextInput, body []byte) ([]byte, error) {
	// TokenSea/OpenAI-compatible NewAPI Chat also needs the reasoning-model
	// max_tokens remap and sampling strip; Plan destinations continue through
	// the full normalizer.
	if !newapiintegration.IsAliTokenPlanBaseURL(newapiconstant.ChannelTypeAli, in.BaseURL) &&
		!newapiintegration.IsVolcEngineAgentPlanBaseURL(newapiconstant.ChannelTypeVolcEngine, in.BaseURL) {
		return stripUnsupportedChatReasoningSampling(preferChatMaxCompletionTokens(body)), nil
	}
	endpoint, err := bridge.ResolveTextEndpoint(in, newapitypes.RelayFormatOpenAI, gjson.GetBytes(body, "model").String())
	if err != nil {
		return nil, err
	}
	return normalizeChatProviderRequest(account, endpoint, body)
}

type chatToolConstraint struct {
	none, required bool
	name           string
}

// parseChatToolConstraint returns field-level errors so clients see which
// selector was invalid and its allowed values (Volc names the same enum).
func parseChatToolConstraint(raw json.RawMessage, legacy bool) (chatToolConstraint, error) {
	var constraint chatToolConstraint
	if len(raw) == 0 || string(raw) == "null" {
		return constraint, nil
	}
	param := "tool_choice"
	if legacy {
		param = "function_call"
	}
	var mode string
	if json.Unmarshal(raw, &mode) == nil {
		switch mode {
		case "none":
			constraint.none = true
		case "required":
			constraint.required = true
		case "auto":
		default:
			return constraint, newOpenAIInvalidParameterError(param, param+" must be one of: none, auto, required, or a named function")
		}
		return constraint, nil
	}
	var choice struct {
		Type     string `json:"type"`
		Name     string `json:"name"`
		Function struct {
			Name string `json:"name"`
		} `json:"function"`
	}
	if json.Unmarshal(raw, &choice) != nil {
		return constraint, newOpenAIInvalidParameterError(param, "invalid tool selection object")
	}
	constraint.name = choice.Name
	if !legacy {
		constraint.name = choice.Function.Name
		if choice.Type != "function" {
			return constraint, newOpenAIInvalidParameterError(param, "tool selection must name a function")
		}
	}
	if strings.TrimSpace(constraint.name) == "" {
		return constraint, newOpenAIInvalidParameterError(param, "tool selection requires a function name")
	}
	return constraint, nil
}

// writeChatProviderRequestError writes a field-level 400 when the provider
// normalizer returned one. It reports false so the caller writes its own shape.
func writeChatProviderRequestError(c *gin.Context, err error) bool {
	var inv *OpenAIInvalidParameterError
	if c == nil || !errors.As(err, &inv) {
		return false
	}
	writeOpenAIInvalidParameterError(c, inv)
	return true
}

func normalizeChatToolConstraints(body []byte) ([]byte, error) {
	var root map[string]json.RawMessage
	if json.Unmarshal(body, &root) != nil || root == nil {
		return nil, errors.New("tool constraints: invalid request object")
	}
	modern, err := parseChatToolConstraint(root["tool_choice"], false)
	if err != nil {
		return nil, err
	}
	legacy, err := parseChatToolConstraint(root["function_call"], true)
	if err != nil {
		return nil, err
	}
	if (modern.none && (legacy.name != "" || legacy.required)) ||
		(legacy.none && (modern.name != "" || modern.required)) ||
		(modern.name != "" && legacy.name != "" && modern.name != legacy.name) {
		return nil, newOpenAIInvalidParameterError("tool_choice", "conflicting tool_choice and function_call constraints")
	}
	if modern.none || legacy.none {
		delete(root, "tools")
		delete(root, "functions")
		// Both tool APIs must agree; an alternate auto selector must not expose
		// a second tool entry point. Historical messages remain intact.
		for _, key := range []string{"tool_choice", "function_call"} {
			if _, exists := root[key]; exists {
				root[key] = json.RawMessage(`"none"`)
			}
		}
		return json.Marshal(root)
	}
	name := modern.name
	if name == "" {
		name = legacy.name
	}
	if name == "" {
		return body, nil
	}
	for _, key := range []string{"tools", "functions"} {
		var definitions []json.RawMessage
		if raw, exists := root[key]; exists && json.Unmarshal(raw, &definitions) != nil {
			return nil, newOpenAIInvalidParameterError(key, key+" must be an array")
		}
		selected := make([]json.RawMessage, 0, 1)
		for _, definition := range definitions {
			tool := gjson.ParseBytes(definition)
			candidate := tool.Get("name").String()
			if key == "tools" {
				if tool.Get("type").String() != "function" {
					continue
				}
				candidate = tool.Get("function.name").String()
			}
			if candidate == name {
				selected = append(selected, definition)
			}
		}
		required := (key == "tools" && modern.name != "") || (key == "functions" && legacy.name != "")
		if len(selected) > 1 || (required && len(selected) != 1) {
			param := "tool_choice"
			if key == "functions" {
				param = "function_call"
			}
			return nil, newOpenAIInvalidParameterError(param, "selected function must have exactly one definition")
		}
		if len(selected) == 0 {
			delete(root, key)
		} else {
			root[key], err = json.Marshal(selected)
			if err != nil {
				return nil, err
			}
		}
	}
	return json.Marshal(root)
}
