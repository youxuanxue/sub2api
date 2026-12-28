package service

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"log/slog"
	"os"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/domain"
	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
)

const (
	// ToolDLPCategorySecretAKSK marks leaked cloud AKSK, API keys, or PEM private keys.
	ToolDLPCategorySecretAKSK = "secret_aksk"
	// ToolDLPCategoryPIICNID marks verified 18-digit China Resident ID numbers.
	ToolDLPCategoryPIICNID = "pii_cn_id"
	// ToolDLPCategoryPIICNPhone marks China mainland mobile phone numbers.
	ToolDLPCategoryPIICNPhone = "pii_cn_phone"
	// ToolDLPCategoryPIIBankCard marks Luhn-verified payment card numbers.
	ToolDLPCategoryPIIBankCard = "pii_bank_card"
	// ToolDLPCategoryDestructiveShell marks high-risk shell commands in tool payloads.
	ToolDLPCategoryDestructiveShell = "destructive_shell"
	// ToolDLPCategoryDestructiveSQL marks high-risk SQL statements in tool payloads.
	ToolDLPCategoryDestructiveSQL = "destructive_sql"
	// ToolDLPCategoryCustomPattern marks customer-defined blocked keywords or regexes.
	ToolDLPCategoryCustomPattern = "custom_pattern"

	// ToolDLPActionPass indicates no findings matched.
	ToolDLPActionPass = "pass"
	// ToolDLPActionAudit indicates findings were logged without altering or blocking traffic.
	ToolDLPActionAudit = "audit"
	// ToolDLPActionRedacted indicates sensitive values were masked in place.
	ToolDLPActionRedacted = "redacted"
	// ToolDLPActionBlocked indicates the request or tool call was rejected.
	ToolDLPActionBlocked = "blocked"

	// ToolDLPDirectionIngress marks client -> upstream LLM payloads (prompts, tool_result, tool history).
	ToolDLPDirectionIngress = "ingress"
	// ToolDLPDirectionEgress marks upstream LLM -> client responses (model-emitted tool_use / tool_calls).
	ToolDLPDirectionEgress = "egress"

	// Default canary allowlist matching internal TokenKey test keys (#5, #845).
	defaultToolDLPCanaryKeyIDs = "5,845"
	// Maximum payload size inspected on the hot path (4 MiB) to keep latency bounded and Fail-Open on huge blobs.
	maxToolDLPInspectBytes = 4 << 20
	// Default bounded ring buffer size for in-process compliance audit ledger queries.
	defaultToolDLPAuditRingCapacity = 512
)

// APIKeyToolDLPPolicy aliases domain.APIKeyToolDLPPolicy for service/handler callers.
type APIKeyToolDLPPolicy = domain.APIKeyToolDLPPolicy

// ToolDLPFinding represents a single redacted detection result (never carries raw secret text).
type ToolDLPFinding struct {
	Category    string `json:"category"`
	Rule        string `json:"rule"`
	FieldPath   string `json:"field_path"`
	Severity    string `json:"severity"` // "high" | "critical"
	Fingerprint string `json:"fingerprint"`
	ActionTaken string `json:"action_taken"`
}

// ToolDLPAuditRecord is the redacted compliance ledger entry emitted for every triggered event.
type ToolDLPAuditRecord struct {
	RequestID  string           `json:"request_id"`
	UserID     int64            `json:"user_id"`
	APIKeyID   int64            `json:"api_key_id"`
	Endpoint   string           `json:"endpoint"`
	Model      string           `json:"model"`
	Direction  string           `json:"direction"`
	PolicyMode string           `json:"policy_mode"`
	Action     string           `json:"action"`
	Categories []string         `json:"categories"`
	Findings   []ToolDLPFinding `json:"findings"`
	CreatedAt  time.Time        `json:"created_at"`
}

// ToolDLPAuditSink persists or collects redacted Tool-Call DLP audit ledger entries.
type ToolDLPAuditSink interface {
	RecordToolDLPAudit(ctx context.Context, record ToolDLPAuditRecord)
}

// ToolDLPAuditRingSink is a thread-safe bounded in-memory audit ledger sink.
type ToolDLPAuditRingSink struct {
	mu       sync.RWMutex
	capacity int
	records  []ToolDLPAuditRecord
}

// NewToolDLPAuditRingSink creates a bounded audit sink.
func NewToolDLPAuditRingSink(capacity int) *ToolDLPAuditRingSink {
	if capacity <= 0 {
		capacity = defaultToolDLPAuditRingCapacity
	}
	return &ToolDLPAuditRingSink{
		capacity: capacity,
		records:  make([]ToolDLPAuditRecord, 0, min(capacity, 64)),
	}
}

// RecordToolDLPAudit appends a redacted record, evicting the oldest if at capacity.
func (s *ToolDLPAuditRingSink) RecordToolDLPAudit(_ context.Context, record ToolDLPAuditRecord) {
	if s == nil {
		return
	}
	if record.CreatedAt.IsZero() {
		record.CreatedAt = time.Now().UTC()
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.records) >= s.capacity {
		copy(s.records, s.records[1:])
		s.records[len(s.records)-1] = record
		return
	}
	s.records = append(s.records, record)
}

// Snapshot returns a copy of collected audit records in chronological order.
func (s *ToolDLPAuditRingSink) Snapshot() []ToolDLPAuditRecord {
	if s == nil {
		return nil
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := make([]ToolDLPAuditRecord, len(s.records))
	copy(out, s.records)
	return out
}

// ToolDLPDecision summarizes the result of an ingress or egress DLP evaluation.
type ToolDLPDecision struct {
	Evaluated     bool
	PolicyMode    string
	Action        string // pass | audit | redacted | blocked
	Blocked       bool
	BlockReason   string
	Mutated       bool
	SanitizedBody []byte
	Findings      []ToolDLPFinding
	Categories    []string
}

// APIKeyToolDLPPolicyEnabled reports whether the key has Tool-Call DLP configured and enabled.
func (k *APIKey) ToolDLPPolicyEnabled() bool {
	return k != nil && k.ToolDLPPolicy.Enabled
}

// NormalizeAPIKeyToolDLPPolicy validates and canonicalizes a per-API-key Tool-Call DLP policy.
func NormalizeAPIKeyToolDLPPolicy(cfg domain.APIKeyToolDLPPolicy) (domain.APIKeyToolDLPPolicy, error) {
	normalized, err := cfg.Normalize()
	if err != nil {
		return domain.APIKeyToolDLPPolicy{}, infraerrors.BadRequest("INVALID_TOOL_DLP_POLICY", err.Error())
	}
	return normalized, nil
}

func applyAPIKeyToolDLPPolicyCreate(apiKey *APIKey, req CreateAPIKeyRequest) error {
	if apiKey == nil || req.ToolDLPPolicy == nil {
		return nil
	}
	normalized, err := NormalizeAPIKeyToolDLPPolicy(*req.ToolDLPPolicy)
	if err != nil {
		return err
	}
	apiKey.ToolDLPPolicy = normalized
	return nil
}

func applyAPIKeyToolDLPPolicyUpdate(apiKey *APIKey, req UpdateAPIKeyRequest, fields *APIKeyUpdateFields) error {
	if apiKey == nil || req.ToolDLPPolicy == nil {
		return nil
	}
	normalized, err := NormalizeAPIKeyToolDLPPolicy(*req.ToolDLPPolicy)
	if err != nil {
		return err
	}
	if !apiKey.ToolDLPPolicy.Equal(normalized) {
		apiKey.ToolDLPPolicy = normalized
		if fields != nil {
			fields.ToolDLPPolicy = true
		}
	}
	return nil
}

// IsToolDLPCanaryAllowed checks whether apiKeyID is permitted by TK_TOOL_DLP_CANARY_KEY_IDS.
// Defaults to internal canary keys (#5, #845). Set TK_TOOL_DLP_CANARY_KEY_IDS=* for all keys,
// or "none"/"off" as an instant global kill-switch.
func IsToolDLPCanaryAllowed(apiKeyID int64) bool {
	if apiKeyID <= 0 {
		return false
	}
	if strings.EqualFold(strings.TrimSpace(os.Getenv("TK_TOOL_DLP_FORCE_DISABLE")), "true") {
		return false
	}
	raw := strings.TrimSpace(os.Getenv("TK_TOOL_DLP_CANARY_KEY_IDS"))
	if raw == "" {
		raw = defaultToolDLPCanaryKeyIDs
	}
	switch strings.ToLower(raw) {
	case "none", "off", "false", "0":
		return false
	case "*", "all":
		return true
	}
	for _, token := range strings.Split(raw, ",") {
		part := strings.TrimSpace(strings.TrimPrefix(token, "#"))
		if part == "" {
			continue
		}
		id, err := strconv.ParseInt(part, 10, 64)
		if err == nil && id == apiKeyID {
			return true
		}
	}
	return false
}

// ToolDLPFirewall executes deterministic, RE2-safe Tool-Call DLP inspection & redaction.
type ToolDLPFirewall struct {
	auditSink ToolDLPAuditSink
}

var (
	defaultToolDLPAuditSink = NewToolDLPAuditRingSink(defaultToolDLPAuditRingCapacity)
	defaultToolDLPFirewall  = NewToolDLPFirewall(defaultToolDLPAuditSink)
)

// DefaultToolDLPFirewall returns the process-wide default DLP firewall singleton.
func DefaultToolDLPFirewall() *ToolDLPFirewall {
	return defaultToolDLPFirewall
}

// DefaultToolDLPAuditSink returns the default in-memory compliance ring sink.
func DefaultToolDLPAuditSink() *ToolDLPAuditRingSink {
	return defaultToolDLPAuditSink
}

// NewToolDLPFirewall builds a ToolDLPFirewall with the provided audit sink.
func NewToolDLPFirewall(sink ToolDLPAuditSink) *ToolDLPFirewall {
	return &ToolDLPFirewall{auditSink: sink}
}

type dlpPatternRule struct {
	category string
	rule     string
	severity string
	re       *regexp.Regexp
	validate func(match string) bool
}

var (
	dlpSecretRules = []dlpPatternRule{
		{
			category: ToolDLPCategorySecretAKSK,
			rule:     "aws_access_key",
			severity: "critical",
			re:       regexp.MustCompile(`\bAKIA[0-9A-Z]{16}\b`),
		},
		{
			category: ToolDLPCategorySecretAKSK,
			rule:     "aliyun_access_key",
			severity: "critical",
			re:       regexp.MustCompile(`\bLTAI[0-9A-Za-z]{16,24}\b`),
		},
		{
			category: ToolDLPCategorySecretAKSK,
			rule:     "tencent_secret_id",
			severity: "critical",
			re:       regexp.MustCompile(`\bAKID[0-9A-Za-z]{32}\b`),
		},
		{
			category: ToolDLPCategorySecretAKSK,
			rule:     "github_pat",
			severity: "critical",
			re:       regexp.MustCompile(`\b(?:ghp_[0-9A-Za-z]{36}|github_pat_[0-9A-Za-z_]{22,})\b`),
		},
		{
			category: ToolDLPCategorySecretAKSK,
			rule:     "llm_api_secret_key",
			severity: "critical",
			re:       regexp.MustCompile(`\bsk-(?:proj-|ant-api\d+-)?[0-9A-Za-z_-]{20,}\b`),
		},
		{
			category: ToolDLPCategorySecretAKSK,
			rule:     "pem_private_key",
			severity: "critical",
			re:       regexp.MustCompile(`-----BEGIN (?:RSA |EC |OPENSSH |DSA |ENCRYPTED )?PRIVATE KEY-----`),
		},
	}

	dlpPIIRules = []dlpPatternRule{
		{
			category: ToolDLPCategoryPIICNID,
			rule:     "cn_resident_id",
			severity: "high",
			re:       regexp.MustCompile(`(?:^|[^0-9A-Za-z])([1-9]\d{5}(?:19|20)\d{2}(?:0[1-9]|1[0-2])(?:0[1-9]|[12]\d|3[01])\d{3}[\dXx])(?:[^0-9A-Za-z]|$)`),
			validate: isValidChineseIDCard,
		},
		{
			category: ToolDLPCategoryPIICNPhone,
			rule:     "cn_mobile_phone",
			severity: "high",
			re:       regexp.MustCompile(`(?:^|[^0-9A-Za-z])((?:\+?86[-\s]?)?1[3-9]\d{9})(?:[^0-9A-Za-z]|$)`),
		},
		{
			category: ToolDLPCategoryPIIBankCard,
			rule:     "bank_card_luhn",
			severity: "high",
			re:       regexp.MustCompile(`(?:^|[^0-9A-Za-z])((?:4|5|62)\d{14,17})(?:[^0-9A-Za-z]|$)`),
			validate: isValidLuhn,
		},
	}

	dlpDestructiveShellRules = []dlpPatternRule{
		{
			category: ToolDLPCategoryDestructiveShell,
			rule:     "rm_rf_root_or_home",
			severity: "critical",
			re:       regexp.MustCompile(`(?i)\brm\s+-[a-z]*r[a-z]*f[a-z]*\s+(?:/(?:\*|\s|$|;|&|\|)|~(?:/|\s|$)|--no-preserve-root)|\brm\s+-[a-z]*f[a-z]*r[a-z]*\s+(?:/(?:\*|\s|$|;|&|\|)|~(?:/|\s|$)|--no-preserve-root)`),
		},
		{
			category: ToolDLPCategoryDestructiveShell,
			rule:     "mkfs_format_disk",
			severity: "critical",
			re:       regexp.MustCompile(`(?i)\bmkfs(?:\.[a-z0-9]+)?\s+/dev/`),
		},
		{
			category: ToolDLPCategoryDestructiveShell,
			rule:     "dd_raw_device_overwrite",
			severity: "critical",
			re:       regexp.MustCompile(`(?i)\bdd\s+[^\n]*\bof=/dev/(?:sd|nvme|vd|hd|xvd)`),
		},
		{
			category: ToolDLPCategoryDestructiveShell,
			rule:     "fork_bomb",
			severity: "critical",
			re:       regexp.MustCompile(`:\(\)\s*\{\s*:\s*\|\s*:\s*&\s*\}\s*;\s*:`),
		},
		{
			category: ToolDLPCategoryDestructiveShell,
			rule:     "chmod_777_root",
			severity: "critical",
			re:       regexp.MustCompile(`(?i)\bchmod\s+(?:-R|--recursive)\s+777\s+/(?:\s|$|;|&)`),
		},
		{
			category: ToolDLPCategoryDestructiveShell,
			rule:     "remote_pipe_to_shell",
			severity: "critical",
			re:       regexp.MustCompile(`(?i)\b(?:curl|wget)\b[^\n|]{0,240}\|\s*(?:sudo\s+)?(?:ba|z|da)?sh\b`),
		},
		{
			category: ToolDLPCategoryDestructiveShell,
			rule:     "raw_disk_redirect",
			severity: "critical",
			re:       regexp.MustCompile(`>\s*/dev/(?:sd|nvme|vd|hd|xvd)[a-z0-9]*`),
		},
	}

	dlpDestructiveSQLRules = []dlpPatternRule{
		{
			category: ToolDLPCategoryDestructiveSQL,
			rule:     "sql_drop_object",
			severity: "critical",
			re:       regexp.MustCompile(`(?i)\bDROP\s+(?:DATABASE|SCHEMA|TABLE)\s+(?:IF\s+EXISTS\s+)?[a-zA-Z0-9_` + "`" + `".]+`),
		},
		{
			category: ToolDLPCategoryDestructiveSQL,
			rule:     "sql_truncate_table",
			severity: "critical",
			re:       regexp.MustCompile(`(?i)\bTRUNCATE\s+(?:TABLE\s+)?[a-zA-Z0-9_` + "`" + `".]+`),
		},
		{
			category: ToolDLPCategoryDestructiveSQL,
			rule:     "sql_delete_without_where",
			severity: "critical",
			re:       regexp.MustCompile(`(?i)\bDELETE\s+FROM\s+[a-zA-Z0-9_` + "`" + `".]+\s*(?:;|$)`),
		},
		{
			category: ToolDLPCategoryDestructiveSQL,
			rule:     "sql_grant_all_wildcard",
			severity: "critical",
			re:       regexp.MustCompile(`(?i)\bGRANT\s+ALL\s+(?:PRIVILEGES\s+)?ON\s+\*\.\*`),
		},
	}
)

// ToolDLPRequestMeta carries non-sensitive request metadata for audit ledger entries.
type ToolDLPRequestMeta struct {
	RequestID string
	UserID    int64
	APIKeyID  int64
	Endpoint  string
	Model     string
}

// InspectIngress evaluates an inbound gateway JSON payload against the API key's ToolDLPPolicy.
// Strictly Fail-Open: any malformed JSON, oversized body, or unexpected panic returns Pass without error.
func (f *ToolDLPFirewall) InspectIngress(
	ctx context.Context,
	policy domain.APIKeyToolDLPPolicy,
	meta ToolDLPRequestMeta,
	body []byte,
) (decision ToolDLPDecision) {
	defer func() {
		if r := recover(); r != nil {
			slog.Warn("tool_dlp_ingress_fail_open_panic", "api_key_id", meta.APIKeyID, "endpoint", meta.Endpoint, "panic", fmt.Sprint(r))
			decision = ToolDLPDecision{Evaluated: false, Action: ToolDLPActionPass}
		}
	}()

	normalized, err := policy.Normalize()
	if err != nil || !normalized.Enabled {
		return ToolDLPDecision{Evaluated: false, Action: ToolDLPActionPass}
	}
	if len(body) == 0 || len(body) > maxToolDLPInspectBytes {
		return ToolDLPDecision{Evaluated: false, PolicyMode: normalized.Mode, Action: ToolDLPActionPass}
	}

	var payload map[string]any
	if err := json.Unmarshal(body, &payload); err != nil {
		// Fail-Open on non-JSON or malformed payloads; let normal gateway validation handle them.
		return ToolDLPDecision{Evaluated: false, PolicyMode: normalized.Mode, Action: ToolDLPActionPass}
	}

	if meta.Model == "" {
		if m, ok := payload["model"].(string); ok {
			meta.Model = strings.TrimSpace(m)
		}
	}

	customRules := compileCustomDLPRules(normalized.CustomBlockedPatterns)
	state := &dlpWalkState{
		policy:      normalized,
		customRules: customRules,
		direction:   ToolDLPDirectionIngress,
	}

	inspectIngressPayload(payload, state)
	decision = finalizeDLPDecision(normalized, state, payload)
	if len(decision.Findings) > 0 {
		f.emitAudit(ctx, meta, ToolDLPDirectionIngress, normalized.Mode, decision)
	}
	return decision
}

// InspectEgress evaluates a model-generated response payload (JSON or SSE chunk) for
// destructive tool_calls / tool_use arguments or leaked secrets/custom blocked patterns.
// Strictly Fail-Open on malformed inputs or unexpected panics.
func (f *ToolDLPFirewall) InspectEgress(
	ctx context.Context,
	policy domain.APIKeyToolDLPPolicy,
	meta ToolDLPRequestMeta,
	responseBody []byte,
) (decision ToolDLPDecision) {
	defer func() {
		if r := recover(); r != nil {
			slog.Warn("tool_dlp_egress_fail_open_panic", "api_key_id", meta.APIKeyID, "endpoint", meta.Endpoint, "panic", fmt.Sprint(r))
			decision = ToolDLPDecision{Evaluated: false, Action: ToolDLPActionPass}
		}
	}()

	normalized, err := policy.Normalize()
	if err != nil || !normalized.Enabled {
		return ToolDLPDecision{Evaluated: false, Action: ToolDLPActionPass}
	}
	if len(responseBody) == 0 || len(responseBody) > maxToolDLPInspectBytes {
		return ToolDLPDecision{Evaluated: false, PolicyMode: normalized.Mode, Action: ToolDLPActionPass}
	}

	var payload map[string]any
	if err := json.Unmarshal(responseBody, &payload); err != nil {
		return ToolDLPDecision{Evaluated: false, PolicyMode: normalized.Mode, Action: ToolDLPActionPass}
	}

	customRules := compileCustomDLPRules(normalized.CustomBlockedPatterns)
	state := &dlpWalkState{
		policy:      normalized,
		customRules: customRules,
		direction:   ToolDLPDirectionEgress,
	}

	inspectEgressPayload(payload, state)
	decision = finalizeDLPDecision(normalized, state, payload)
	if len(decision.Findings) > 0 {
		f.emitAudit(ctx, meta, ToolDLPDirectionEgress, normalized.Mode, decision)
	}
	return decision
}

func (f *ToolDLPFirewall) emitAudit(
	ctx context.Context,
	meta ToolDLPRequestMeta,
	direction string,
	policyMode string,
	decision ToolDLPDecision,
) {
	if f == nil || f.auditSink == nil {
		return
	}
	f.auditSink.RecordToolDLPAudit(ctx, ToolDLPAuditRecord{
		RequestID:  meta.RequestID,
		UserID:     meta.UserID,
		APIKeyID:   meta.APIKeyID,
		Endpoint:   meta.Endpoint,
		Model:      meta.Model,
		Direction:  direction,
		PolicyMode: policyMode,
		Action:     decision.Action,
		Categories: append([]string(nil), decision.Categories...),
		Findings:   append([]ToolDLPFinding(nil), decision.Findings...),
		CreatedAt:  time.Now().UTC(),
	})
}

type dlpWalkState struct {
	policy      domain.APIKeyToolDLPPolicy
	customRules []dlpPatternRule
	direction   string
	findings    []ToolDLPFinding
	shouldBlock bool
	mutated     bool
}

func finalizeDLPDecision(policy domain.APIKeyToolDLPPolicy, state *dlpWalkState, payload map[string]any) ToolDLPDecision {
	decision := ToolDLPDecision{
		Evaluated:  true,
		PolicyMode: policy.Mode,
		Action:     ToolDLPActionPass,
		Findings:   state.findings,
		Categories: uniqueSortedCategories(state.findings),
	}
	if len(state.findings) == 0 {
		return decision
	}

	switch policy.Mode {
	case domain.ToolDLPModeAudit:
		decision.Action = ToolDLPActionAudit
		return decision
	case domain.ToolDLPModeBlock:
		decision.Action = ToolDLPActionBlocked
		decision.Blocked = true
		decision.BlockReason = formatDLPBlockReason(decision.Categories, len(decision.Findings))
		return decision
	case domain.ToolDLPModeRedact:
		if state.shouldBlock {
			decision.Action = ToolDLPActionBlocked
			decision.Blocked = true
			decision.BlockReason = formatDLPBlockReason(decision.Categories, len(decision.Findings))
			return decision
		}
		if state.mutated {
			sanitized, err := json.Marshal(payload)
			if err != nil {
				// Fail-Open if serialization fails unexpectedly.
				slog.Warn("tool_dlp_marshal_fail_open", "err", err)
				decision.Action = ToolDLPActionAudit
				return decision
			}
			decision.Action = ToolDLPActionRedacted
			decision.Mutated = true
			decision.SanitizedBody = sanitized
			return decision
		}
		decision.Action = ToolDLPActionAudit
		return decision
	default:
		decision.Action = ToolDLPActionAudit
		return decision
	}
}

func inspectIngressPayload(payload map[string]any, state *dlpWalkState) {
	if msgs, ok := payload["messages"]; ok {
		payload["messages"] = walkIngressValue(msgs, "messages", false, state)
	}
	if input, ok := payload["input"]; ok {
		payload["input"] = walkIngressValue(input, "input", false, state)
	}
	if sys, ok := payload["system"]; ok {
		payload["system"] = walkIngressValue(sys, "system", false, state)
	}
	if instr, ok := payload["instructions"]; ok {
		payload["instructions"] = walkIngressValue(instr, "instructions", false, state)
	}
}

func walkIngressValue(val any, path string, inToolContext bool, state *dlpWalkState) any {
	switch v := val.(type) {
	case string:
		return scanAndTransformString(v, path, inToolContext, state)
	case []any:
		for i, item := range v {
			v[i] = walkIngressValue(item, fmt.Sprintf("%s[%d]", path, i), inToolContext, state)
		}
		return v
	case map[string]any:
		blockType, _ := v["type"].(string)
		role, _ := v["role"].(string)
		childToolCtx := inToolContext ||
			role == "tool" ||
			blockType == "tool_use" ||
			blockType == "tool_result" ||
			blockType == "function_call" ||
			blockType == "function_call_output"

		// Only scan payload-carrying fields; skip structural keys like "type", "role", "id", "tool_call_id".
		for key, child := range v {
			switch key {
			case "content", "text", "output", "input", "arguments", "tool_calls", "function":
				fieldToolCtx := childToolCtx || key == "arguments" || key == "tool_calls" || key == "function"
				v[key] = walkIngressValue(child, path+"."+key, fieldToolCtx, state)
			default:
				if childToolCtx && (key == "command" || key == "cmd" || key == "sql" || key == "query" || key == "script" || key == "code") {
					v[key] = walkIngressValue(child, path+"."+key, true, state)
				}
			}
		}
		return v
	default:
		return val
	}
}

func inspectEgressPayload(payload map[string]any, state *dlpWalkState) {
	// OpenAI Chat Completions: choices[].message.tool_calls[].function.arguments
	if choices, ok := payload["choices"].([]any); ok {
		for i, ch := range choices {
			chMap, ok := ch.(map[string]any)
			if !ok {
				continue
			}
			for _, msgKey := range []string{"message", "delta"} {
				if msg, ok := chMap[msgKey].(map[string]any); ok {
					if tc, exists := msg["tool_calls"]; exists {
						msg["tool_calls"] = walkEgressToolValue(tc, fmt.Sprintf("choices[%d].%s.tool_calls", i, msgKey), state)
					}
					if fc, exists := msg["function_call"]; exists {
						msg["function_call"] = walkEgressToolValue(fc, fmt.Sprintf("choices[%d].%s.function_call", i, msgKey), state)
					}
				}
			}
		}
	}
	// OpenAI Responses API: output[] with type == "function_call"
	if outputs, ok := payload["output"].([]any); ok {
		for i, item := range outputs {
			itemMap, ok := item.(map[string]any)
			if !ok {
				continue
			}
			if t, _ := itemMap["type"].(string); t == "function_call" {
				if args, exists := itemMap["arguments"]; exists {
					itemMap["arguments"] = walkEgressToolValue(args, fmt.Sprintf("output[%d].arguments", i), state)
				}
			}
		}
	}
	// Anthropic Messages API: content[] with type == "tool_use"
	if content, ok := payload["content"].([]any); ok {
		for i, block := range content {
			blockMap, ok := block.(map[string]any)
			if !ok {
				continue
			}
			if t, _ := blockMap["type"].(string); t == "tool_use" {
				if inp, exists := blockMap["input"]; exists {
					blockMap["input"] = walkEgressToolValue(inp, fmt.Sprintf("content[%d].input", i), state)
				}
			}
		}
	}
}

func walkEgressToolValue(val any, path string, state *dlpWalkState) any {
	switch v := val.(type) {
	case string:
		return scanAndTransformString(v, path, true, state)
	case []any:
		for i, item := range v {
			v[i] = walkEgressToolValue(item, fmt.Sprintf("%s[%d]", path, i), state)
		}
		return v
	case map[string]any:
		for key, child := range v {
			switch key {
			case "id", "type", "index", "call_id", "tool_use_id":
				continue
			default:
				v[key] = walkEgressToolValue(child, path+"."+key, state)
			}
		}
		return v
	default:
		return val
	}
}

func scanAndTransformString(raw string, path string, inToolContext bool, state *dlpWalkState) string {
	if raw == "" {
		return raw
	}
	current := raw
	policy := state.policy

	// 1. Secrets / AKSK
	if policy.RedactSecrets {
		current = applyRules(current, path, dlpSecretRules, true, state)
	}

	// 2. Chinese & global PII
	if policy.RedactPII {
		current = applyRules(current, path, dlpPIIRules, true, state)
	}

	// 3. Destructive Shell commands (strictly evaluated in tool contexts or when explicit tool commands appear)
	if policy.BlockDestructiveShell && (inToolContext || state.direction == ToolDLPDirectionEgress) {
		current = applyRules(current, path, dlpDestructiveShellRules, false, state)
	}

	// 4. Destructive SQL statements
	if policy.BlockDestructiveSQL && (inToolContext || state.direction == ToolDLPDirectionEgress) {
		current = applyRules(current, path, dlpDestructiveSQLRules, false, state)
	}

	// 5. Custom customer blocked patterns
	if len(state.customRules) > 0 {
		current = applyRules(current, path, state.customRules, true, state)
	}

	return current
}

func applyRules(text string, path string, rules []dlpPatternRule, redactable bool, state *dlpWalkState) string {
	result := text
	for _, r := range rules {
		if r.re == nil {
			continue
		}
		if r.re.NumSubexp() >= 1 {
			result = applyCaptureGroupRule(result, path, r, redactable, state)
			continue
		}
		matches := r.re.FindAllString(result, -1)
		if len(matches) == 0 {
			continue
		}
		for _, m := range matches {
			if r.validate != nil && !r.validate(m) {
				continue
			}
			fp := dlpFingerprint(m)
			actionTaken := resolveFindingAction(state.policy.Mode, redactable)
			state.findings = append(state.findings, ToolDLPFinding{
				Category:    r.category,
				Rule:        r.rule,
				FieldPath:   path,
				Severity:    r.severity,
				Fingerprint: fp,
				ActionTaken: actionTaken,
			})
			if actionTaken == ToolDLPActionBlocked {
				state.shouldBlock = true
			}
			if actionTaken == ToolDLPActionRedacted {
				replacement := fmt.Sprintf("[REDACTED:%s:%s]", r.category, fp)
				result = strings.ReplaceAll(result, m, replacement)
				state.mutated = true
			}
		}
	}
	return result
}

// applyCaptureGroupRule handles rules whose regex includes boundary lookaround simulation via capture group 1.
func applyCaptureGroupRule(text string, path string, r dlpPatternRule, redactable bool, state *dlpWalkState) string {
	indices := r.re.FindAllStringSubmatchIndex(text, -1)
	if len(indices) == 0 {
		return text
	}
	var out strings.Builder
	last := 0
	for _, loc := range indices {
		if len(loc) < 4 || loc[2] < 0 || loc[3] < 0 {
			continue
		}
		start, end := loc[2], loc[3]
		if start < last {
			continue
		}
		candidate := text[start:end]
		if r.validate != nil && !r.validate(candidate) {
			continue
		}
		fp := dlpFingerprint(candidate)
		actionTaken := resolveFindingAction(state.policy.Mode, redactable)
		state.findings = append(state.findings, ToolDLPFinding{
			Category:    r.category,
			Rule:        r.rule,
			FieldPath:   path,
			Severity:    r.severity,
			Fingerprint: fp,
			ActionTaken: actionTaken,
		})
		if actionTaken == ToolDLPActionBlocked {
			state.shouldBlock = true
		}
		if actionTaken == ToolDLPActionRedacted {
			_, _ = out.WriteString(text[last:start])
			_, _ = fmt.Fprintf(&out, "[REDACTED:%s:%s]", r.category, fp)
			last = end
			state.mutated = true
		}
	}
	if last == 0 {
		return text
	}
	_, _ = out.WriteString(text[last:])
	return out.String()
}

func resolveFindingAction(mode string, redactable bool) string {
	switch mode {
	case domain.ToolDLPModeAudit:
		return ToolDLPActionAudit
	case domain.ToolDLPModeBlock:
		return ToolDLPActionBlocked
	case domain.ToolDLPModeRedact:
		if redactable {
			return ToolDLPActionRedacted
		}
		return ToolDLPActionBlocked
	default:
		return ToolDLPActionAudit
	}
}

func compileCustomDLPRules(patterns []string) []dlpPatternRule {
	if len(patterns) == 0 {
		return nil
	}
	rules := make([]dlpPatternRule, 0, len(patterns))
	for i, pat := range patterns {
		var (
			re  *regexp.Regexp
			err error
		)
		if strings.HasPrefix(pat, "re:") {
			re, err = regexp.Compile(strings.TrimSpace(strings.TrimPrefix(pat, "re:")))
		} else {
			re, err = regexp.Compile("(?i)" + regexp.QuoteMeta(pat))
		}
		if err != nil {
			continue
		}
		rules = append(rules, dlpPatternRule{
			category: ToolDLPCategoryCustomPattern,
			rule:     fmt.Sprintf("custom_%d", i+1),
			severity: "high",
			re:       re,
		})
	}
	return rules
}

func dlpFingerprint(secret string) string {
	sum := sha256.Sum256([]byte(secret))
	return hex.EncodeToString(sum[:4])
}

func uniqueSortedCategories(findings []ToolDLPFinding) []string {
	if len(findings) == 0 {
		return nil
	}
	seen := make(map[string]struct{}, len(findings))
	out := make([]string, 0, len(findings))
	for _, f := range findings {
		if _, ok := seen[f.Category]; ok {
			continue
		}
		seen[f.Category] = struct{}{}
		out = append(out, f.Category)
	}
	sort.Strings(out)
	return out
}

func formatDLPBlockReason(categories []string, count int) string {
	return fmt.Sprintf("Blocked by TokenKey Enterprise Tool-Call DLP firewall (%d finding(s): %s)", count, strings.Join(categories, ", "))
}

// isValidChineseIDCard validates an 18-digit GB 11643-1999 Resident ID checksum to prevent false positives.
func isValidChineseIDCard(id string) bool {
	if len(id) != 18 {
		return false
	}
	weights := [17]int{7, 9, 10, 5, 8, 4, 2, 1, 6, 3, 7, 9, 10, 5, 8, 4, 2}
	checkChars := "10X98765432"
	sum := 0
	for i := 0; i < 17; i++ {
		ch := id[i]
		if ch < '0' || ch > '9' {
			return false
		}
		sum += int(ch-'0') * weights[i]
	}
	want := checkChars[sum%11]
	got := id[17]
	if got == 'x' {
		got = 'X'
	}
	return got == want
}

// isValidLuhn verifies standard Luhn mod-10 checksum for payment card numbers.
func isValidLuhn(digits string) bool {
	if len(digits) < 15 || len(digits) > 19 {
		return false
	}
	sum := 0
	alt := false
	for i := len(digits) - 1; i >= 0; i-- {
		ch := digits[i]
		if ch < '0' || ch > '9' {
			return false
		}
		n := int(ch - '0')
		if alt {
			n *= 2
			if n > 9 {
				n -= 9
			}
		}
		sum += n
		alt = !alt
	}
	return sum%10 == 0
}
