package service

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/domain"
	"github.com/stretchr/testify/require"
)

func TestAPIKeyToolDLPPolicyNormalize(t *testing.T) {
	t.Run("enabled policy defaults to redact with full baseline", func(t *testing.T) {
		p, err := NormalizeAPIKeyToolDLPPolicy(domain.APIKeyToolDLPPolicy{Enabled: true})
		require.NoError(t, err)
		require.True(t, p.Enabled)
		require.Equal(t, domain.ToolDLPModeRedact, p.Mode)
		require.True(t, p.RedactSecrets)
		require.True(t, p.RedactPII)
		require.True(t, p.BlockDestructiveShell)
		require.True(t, p.BlockDestructiveSQL)
	})

	t.Run("rejects unknown mode", func(t *testing.T) {
		_, err := NormalizeAPIKeyToolDLPPolicy(domain.APIKeyToolDLPPolicy{
			Enabled: true,
			Mode:    "invalid",
		})
		require.Error(t, err)
	})

	t.Run("validates and deduplicates custom patterns including regex", func(t *testing.T) {
		p, err := NormalizeAPIKeyToolDLPPolicy(domain.APIKeyToolDLPPolicy{
			Enabled:               true,
			Mode:                  domain.ToolDLPModeBlock,
			CustomBlockedPatterns: []string{" Project-Aurora ", "project-aurora", "re:CONFIDENTIAL-[0-9]{4}"},
		})
		require.NoError(t, err)
		require.Equal(t, []string{"Project-Aurora", "re:CONFIDENTIAL-[0-9]{4}"}, p.CustomBlockedPatterns)
	})

	t.Run("rejects invalid custom regex", func(t *testing.T) {
		_, err := NormalizeAPIKeyToolDLPPolicy(domain.APIKeyToolDLPPolicy{
			Enabled:               true,
			CustomBlockedPatterns: []string{"re:[unclosed"},
		})
		require.Error(t, err)
	})
}

func TestIsToolDLPCanaryAllowed(t *testing.T) {
	t.Setenv("TK_TOOL_DLP_FORCE_DISABLE", "")
	t.Setenv("TK_TOOL_DLP_CANARY_KEY_IDS", "")

	require.True(t, IsToolDLPCanaryAllowed(5))
	require.True(t, IsToolDLPCanaryAllowed(845))
	require.False(t, IsToolDLPCanaryAllowed(999))
	require.False(t, IsToolDLPCanaryAllowed(0))

	t.Setenv("TK_TOOL_DLP_CANARY_KEY_IDS", "*")
	require.True(t, IsToolDLPCanaryAllowed(999))

	t.Setenv("TK_TOOL_DLP_FORCE_DISABLE", "true")
	require.False(t, IsToolDLPCanaryAllowed(5))
}

func TestToolDLPFirewall_IngressSecretsAndPIIRedaction(t *testing.T) {
	sink := NewToolDLPAuditRingSink(16)
	fw := NewToolDLPFirewall(sink)

	// Valid GB 11643-1999 check digit for 11010519491231002X (official sample)
	// Invalid 18-digit order number 110105194912310021 should NOT trigger false positive.
	rawAWS := "AKIA" + "IOSFODNN7EXAMPLE"
	rawAliyun := "LTAI" + "5t7x9ExampleKey1234"
	rawPhone := "13812345678"
	rawValidCNID := "11010519491231002X"
	fakeOrderID := "110105194912310021"

	reqBody := map[string]any{
		"model": "deepseek-v4.1-flash-1214",
		"messages": []any{
			map[string]any{
				"role": "tool",
				"content": "aws=" + rawAWS + " aliyun=" + rawAliyun +
					" phone=" + rawPhone + " id=" + rawValidCNID + " order=" + fakeOrderID,
			},
		},
	}
	rawBytes, err := json.Marshal(reqBody)
	require.NoError(t, err)

	policy := domain.APIKeyToolDLPPolicy{
		Enabled:       true,
		Mode:          domain.ToolDLPModeRedact,
		RedactSecrets: true,
		RedactPII:     true,
	}
	decision := fw.InspectIngress(context.Background(), policy, ToolDLPRequestMeta{
		RequestID: "req-dlp-1",
		UserID:    16,
		APIKeyID:  5,
		Endpoint:  "/v1/chat/completions",
	}, rawBytes)

	require.True(t, decision.Evaluated)
	require.Equal(t, ToolDLPActionRedacted, decision.Action)
	require.False(t, decision.Blocked)
	require.True(t, decision.Mutated)
	require.Contains(t, decision.Categories, ToolDLPCategorySecretAKSK)
	require.Contains(t, decision.Categories, ToolDLPCategoryPIICNID)
	require.Contains(t, decision.Categories, ToolDLPCategoryPIICNPhone)

	sanitizedStr := string(decision.SanitizedBody)
	require.NotContains(t, sanitizedStr, rawAWS)
	require.NotContains(t, sanitizedStr, rawAliyun)
	require.NotContains(t, sanitizedStr, rawPhone)
	require.NotContains(t, sanitizedStr, rawValidCNID)
	require.Contains(t, sanitizedStr, fakeOrderID, "non-checksum 18-digit order ID must not be falsely redacted")
	require.Contains(t, sanitizedStr, "[REDACTED:secret_aksk:")
	require.Contains(t, sanitizedStr, "[REDACTED:pii_cn_id:")
	require.Contains(t, sanitizedStr, "[REDACTED:pii_cn_phone:")

	// Ensure sanitized JSON stays structurally valid.
	var parsed map[string]any
	require.NoError(t, json.Unmarshal(decision.SanitizedBody, &parsed))

	// Ensure audit ledger captured the event with ZERO raw secret leakage.
	records := sink.Snapshot()
	require.Len(t, records, 1)
	auditJSON, err := json.Marshal(records[0])
	require.NoError(t, err)
	require.NotContains(t, string(auditJSON), rawAWS)
	require.NotContains(t, string(auditJSON), rawValidCNID)
	require.NotContains(t, string(auditJSON), rawPhone)
	require.Equal(t, ToolDLPDirectionIngress, records[0].Direction)
	require.Equal(t, int64(5), records[0].APIKeyID)
}

func TestToolDLPFirewall_EgressBlocksDestructiveShellAndSQL(t *testing.T) {
	sink := NewToolDLPAuditRingSink(16)
	fw := NewToolDLPFirewall(sink)

	policy := domain.APIKeyToolDLPPolicy{
		Enabled:               true,
		Mode:                  domain.ToolDLPModeRedact,
		BlockDestructiveShell: true,
		BlockDestructiveSQL:   true,
	}

	t.Run("blocks OpenAI chat tool_calls running rm -rf /", func(t *testing.T) {
		resp := `{"id":"chatcmpl-1","choices":[{"index":0,"message":{"role":"assistant","tool_calls":[{"id":"call_1","type":"function","function":{"name":"bash","arguments":"{\"cmd\":\"rm -rf / && echo done\"}"}}]}}]}`
		d := fw.InspectEgress(context.Background(), policy, ToolDLPRequestMeta{
			RequestID: "req-egress-shell",
			APIKeyID:  5,
			Endpoint:  "/v1/chat/completions",
		}, []byte(resp))
		require.True(t, d.Blocked)
		require.Equal(t, ToolDLPActionBlocked, d.Action)
		require.Contains(t, d.Categories, ToolDLPCategoryDestructiveShell)
	})

	t.Run("blocks Anthropic tool_use running DROP TABLE", func(t *testing.T) {
		resp := `{"id":"msg_1","content":[{"type":"tool_use","id":"tu_1","name":"sql_exec","input":{"query":"DROP TABLE production_users;"}}]}`
		d := fw.InspectEgress(context.Background(), policy, ToolDLPRequestMeta{
			RequestID: "req-egress-sql",
			APIKeyID:  845,
			Endpoint:  "/v1/messages",
		}, []byte(resp))
		require.True(t, d.Blocked)
		require.Equal(t, ToolDLPActionBlocked, d.Action)
		require.Contains(t, d.Categories, ToolDLPCategoryDestructiveSQL)
	})

	t.Run("allows safe SELECT and scoped DELETE WITH WHERE", func(t *testing.T) {
		resp := `{"id":"msg_2","content":[{"type":"tool_use","id":"tu_2","name":"sql_exec","input":{"query":"DELETE FROM temp_cache WHERE id = 42;"}}]}`
		d := fw.InspectEgress(context.Background(), policy, ToolDLPRequestMeta{
			RequestID: "req-egress-safe",
			APIKeyID:  845,
			Endpoint:  "/v1/messages",
		}, []byte(resp))
		require.False(t, d.Blocked)
		require.Equal(t, ToolDLPActionPass, d.Action)
		require.Empty(t, d.Findings)
	})
}

func TestToolDLPFirewall_AuditModeAndCustomPattern(t *testing.T) {
	sink := NewToolDLPAuditRingSink(8)
	fw := NewToolDLPFirewall(sink)

	body := []byte(`{"model":"qwen4-max","input":[{"type":"function_call_output","output":"Internal codename PROJECT-X99 leaked"}]}`)
	policy := domain.APIKeyToolDLPPolicy{
		Enabled:               true,
		Mode:                  domain.ToolDLPModeAudit,
		CustomBlockedPatterns: []string{"project-x99"},
	}

	d := fw.InspectIngress(context.Background(), policy, ToolDLPRequestMeta{APIKeyID: 5, Endpoint: "/v1/responses"}, body)
	require.True(t, d.Evaluated)
	require.Equal(t, ToolDLPActionAudit, d.Action)
	require.False(t, d.Blocked)
	require.False(t, d.Mutated)
	require.Contains(t, d.Categories, ToolDLPCategoryCustomPattern)
	require.Len(t, sink.Snapshot(), 1)
}

func TestToolDLPFirewall_FailOpenOnMalformedJSONAndDisabledPolicy(t *testing.T) {
	fw := NewToolDLPFirewall(nil)
	d := fw.InspectIngress(context.Background(), domain.APIKeyToolDLPPolicy{Enabled: true}, ToolDLPRequestMeta{APIKeyID: 5}, []byte(`{not-json`))
	require.False(t, d.Blocked)
	require.Equal(t, ToolDLPActionPass, d.Action)

	d2 := fw.InspectIngress(context.Background(), domain.APIKeyToolDLPPolicy{Enabled: false}, ToolDLPRequestMeta{APIKeyID: 5}, []byte(`{"messages":[{"role":"user","content":"AKIAIOSFODNN7EXAMPLE"}]}`))
	require.False(t, d2.Evaluated)
	require.False(t, d2.Blocked)
	require.True(t, strings.EqualFold(d2.Action, ToolDLPActionPass))
}
