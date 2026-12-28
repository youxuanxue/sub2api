package migrations

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestTK125AddAPIKeyToolDLPPolicyMigration(t *testing.T) {
	raw, err := os.ReadFile(filepath.Join("tk_125_add_api_key_tool_dlp_policy.sql"))
	if err != nil {
		t.Fatalf("read migration: %v", err)
	}
	sql := string(raw)
	for _, want := range []string{
		"bluegreen-safe-destructive-ok:",
		"SET LOCAL lock_timeout = '5s';",
		"SET LOCAL statement_timeout = '5min';",
		"ALTER TABLE api_keys",
		"ADD COLUMN IF NOT EXISTS tool_dlp_policy JSONB;",
		"COMMENT ON COLUMN api_keys.tool_dlp_policy IS",
		"CREATE TABLE IF NOT EXISTS tool_dlp_audit_logs",
		"idx_tool_dlp_audit_logs_user_created",
		"idx_tool_dlp_audit_logs_key_created",
	} {
		if !strings.Contains(sql, want) {
			t.Fatalf("migration missing expected fragment %q", want)
		}
	}
	// Ensure the additive api_keys column stays nullable for rolling compatibility.
	alterSection := sql[:strings.Index(sql, "CREATE TABLE")]
	if strings.Contains(strings.ToUpper(alterSection), "NOT NULL") {
		t.Fatalf("tool_dlp_policy column on api_keys must remain nullable for backward compatibility")
	}
}
