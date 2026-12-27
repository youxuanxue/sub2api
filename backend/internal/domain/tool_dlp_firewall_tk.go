package domain

import (
	"fmt"
	"regexp"
	"slices"
	"strings"
)

const (
	// ToolDLPModeAudit logs DLP findings and annotates response headers without modifying or blocking traffic.
	ToolDLPModeAudit = "audit"
	// ToolDLPModeRedact masks outbound secrets/PII in place and blocks destructive shell/SQL tool calls.
	ToolDLPModeRedact = "redact"
	// ToolDLPModeBlock rejects requests or tool calls whenever any enabled DLP rule triggers.
	ToolDLPModeBlock = "block"

	// ToolDLPMaxCustomPatterns bounds per-API-key custom patterns to keep hot-path scanning O(1)-bounded.
	ToolDLPMaxCustomPatterns = 20
	// ToolDLPMaxCustomPatternLen caps each custom pattern length.
	ToolDLPMaxCustomPatternLen = 128
)

// APIKeyToolDLPPolicy configures per-API-key enterprise Tool-Call DLP firewall rules.
// Zero value means disabled (strictly Fail-Open for existing keys).
type APIKeyToolDLPPolicy struct {
	Enabled               bool     `json:"enabled"`
	Mode                  string   `json:"mode,omitempty"`
	RedactSecrets         bool     `json:"redact_secrets,omitempty"`
	RedactPII             bool     `json:"redact_pii,omitempty"`
	BlockDestructiveShell bool     `json:"block_destructive_shell,omitempty"`
	BlockDestructiveSQL   bool     `json:"block_destructive_sql,omitempty"`
	CustomBlockedPatterns []string `json:"custom_blocked_patterns,omitempty"`
}

// IsZero reports whether the policy carries no enabled flags or custom overrides.
func (p APIKeyToolDLPPolicy) IsZero() bool {
	return !p.Enabled &&
		strings.TrimSpace(p.Mode) == "" &&
		!p.RedactSecrets &&
		!p.RedactPII &&
		!p.BlockDestructiveShell &&
		!p.BlockDestructiveSQL &&
		len(p.CustomBlockedPatterns) == 0
}

// Equal compares two normalized policies for change detection on updates.
func (p APIKeyToolDLPPolicy) Equal(other APIKeyToolDLPPolicy) bool {
	return p.Enabled == other.Enabled &&
		p.Mode == other.Mode &&
		p.RedactSecrets == other.RedactSecrets &&
		p.RedactPII == other.RedactPII &&
		p.BlockDestructiveShell == other.BlockDestructiveShell &&
		p.BlockDestructiveSQL == other.BlockDestructiveSQL &&
		slices.Equal(p.CustomBlockedPatterns, other.CustomBlockedPatterns)
}

// Normalize validates and canonicalizes an APIKeyToolDLPPolicy.
// When Enabled is true and no individual detector toggles are specified, it enables the
// enterprise baseline (secrets, PII, destructive shell, destructive SQL) so turning DLP on
// is safe-by-default.
func (p APIKeyToolDLPPolicy) Normalize() (APIKeyToolDLPPolicy, error) {
	mode := strings.ToLower(strings.TrimSpace(p.Mode))
	if mode == "" {
		if p.Enabled {
			mode = ToolDLPModeRedact
		}
	} else {
		switch mode {
		case ToolDLPModeAudit, ToolDLPModeRedact, ToolDLPModeBlock:
		default:
			return APIKeyToolDLPPolicy{}, fmt.Errorf("invalid tool_dlp_policy mode %q: must be audit, redact, or block", p.Mode)
		}
	}

	cleaned := make([]string, 0, len(p.CustomBlockedPatterns))
	seen := make(map[string]struct{}, len(p.CustomBlockedPatterns))
	for _, raw := range p.CustomBlockedPatterns {
		pat := strings.TrimSpace(raw)
		if pat == "" {
			continue
		}
		if len(pat) > ToolDLPMaxCustomPatternLen {
			return APIKeyToolDLPPolicy{}, fmt.Errorf("tool_dlp_policy custom pattern exceeds max length %d", ToolDLPMaxCustomPatternLen)
		}
		if strings.HasPrefix(pat, "re:") {
			expr := strings.TrimSpace(strings.TrimPrefix(pat, "re:"))
			if expr == "" {
				return APIKeyToolDLPPolicy{}, fmt.Errorf("tool_dlp_policy custom regex pattern cannot be empty")
			}
			if _, err := regexp.Compile(expr); err != nil {
				return APIKeyToolDLPPolicy{}, fmt.Errorf("invalid tool_dlp_policy custom regex %q: %w", expr, err)
			}
			pat = "re:" + expr
		}
		key := strings.ToLower(pat)
		if _, dup := seen[key]; dup {
			continue
		}
		seen[key] = struct{}{}
		cleaned = append(cleaned, pat)
		if len(cleaned) > ToolDLPMaxCustomPatterns {
			return APIKeyToolDLPPolicy{}, fmt.Errorf("tool_dlp_policy supports at most %d custom patterns", ToolDLPMaxCustomPatterns)
		}
	}

	out := APIKeyToolDLPPolicy{
		Enabled:               p.Enabled,
		Mode:                  mode,
		RedactSecrets:         p.RedactSecrets,
		RedactPII:             p.RedactPII,
		BlockDestructiveShell: p.BlockDestructiveShell,
		BlockDestructiveSQL:   p.BlockDestructiveSQL,
		CustomBlockedPatterns: cleaned,
	}

	if out.Enabled && !out.RedactSecrets && !out.RedactPII && !out.BlockDestructiveShell && !out.BlockDestructiveSQL && len(out.CustomBlockedPatterns) == 0 {
		out.RedactSecrets = true
		out.RedactPII = true
		out.BlockDestructiveShell = true
		out.BlockDestructiveSQL = true
	}

	return out, nil
}
