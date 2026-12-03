package protocolrouter

import (
	"net/url"
	"strings"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/pkg/anthropicpolicy"
	"github.com/Wei-Shaw/sub2api/internal/pkg/claude"
	"github.com/tidwall/gjson"
	"github.com/tidwall/sjson"
)

const ClaudeTemperatureOmitted = "claude_temperature_omitted"

// WithoutUnsupportedTemperature projects only valid input values. Parsed and
// retried requests keep their original bytes; other validation stays in force.
func (r CanonicalRequest) WithoutUnsupportedTemperature() (CanonicalRequest, bool) {
	if r.memo == nil {
		return r, false
	}
	r.memo.temperatureOnce.Do(func() {
		if projected, changed := r.projectTemperature(); changed {
			r.memo.temperatureProjection = &projected
		}
	})
	if projected := r.memo.temperatureProjection; projected != nil {
		return *projected, true
	}
	return r, false
}

func (r CanonicalRequest) projectTemperature() (CanonicalRequest, bool) {
	var max float64
	switch r.inboundProtocol {
	case ProtocolMessages:
		max = 1
	case ProtocolResponses, ProtocolChatCompletions:
		max = 2
	default:
		return r, false
	}
	if !r.bodyJSONValidated && !gjson.ValidBytes(r.body) {
		return r, false
	}
	v := gjson.GetBytes(r.body, "temperature")
	if v.Type != gjson.Number || v.Float() < 0 || v.Float() > max {
		return r, false
	}
	body, err := sjson.DeleteBytes(r.body, "temperature")
	if err != nil {
		return r, false
	}
	effective, err := ParseCanonicalRequest(r.inboundProtocol, r.responsesPath, r.requestedModel, r.profile.Stream, body)
	if err != nil {
		return r, false
	}
	return effective, true
}

func officialTemperatureLocked(request CanonicalRequest, target Protocol, endpoint, model, version string) bool {
	if target != ProtocolMessages {
		return false
	}
	u, err := url.Parse(endpoint)
	if err != nil || u.Scheme != "https" || u.User != nil || !strings.EqualFold(u.Hostname(), "api.anthropic.com") || (u.Port() != "" && u.Port() != "443") {
		return false
	}
	if _, err := time.Parse(time.DateOnly, version); err == nil && version >= "2026-10-21" {
		return true
	}
	if claude.HasFixedSampling(model) {
		return true
	}
	switch gjson.GetBytes(request.body, "thinking.type").String() {
	case "enabled", "adaptive", "between_tools":
		return true
	case "disabled":
		return false
	}
	facts := request.policyFacts
	if !request.bodyJSONValidated && gjson.ValidBytes(request.body) {
		facts = anthropicpolicy.InspectValidated(request.body, request.inboundProtocol == ProtocolMessages)
	}
	return facts.HasReasoningEffort()
}
