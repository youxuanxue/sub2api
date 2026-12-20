package migrations

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestTK122AddAPIKeyModelAllowlistMigration(t *testing.T) {
	raw, err := os.ReadFile(filepath.Join("tk_122_add_api_key_model_allowlist.sql"))
	if err != nil {
		t.Fatalf("read migration: %v", err)
	}
	sql := string(raw)
	for _, want := range []string{
		"bluegreen-safe-destructive-ok:",
		"SET LOCAL lock_timeout = '5s';",
		"SET LOCAL statement_timeout = '5min';",
		"ALTER TABLE api_keys",
		"ADD COLUMN IF NOT EXISTS model_allowlist JSONB;",
		"COMMENT ON COLUMN api_keys.model_allowlist IS",
	} {
		if !strings.Contains(sql, want) {
			t.Fatalf("migration missing expected fragment %q", want)
		}
	}
	if strings.Contains(strings.ToUpper(sql), "NOT NULL") {
		t.Fatalf("model_allowlist column must remain nullable for backward compatibility")
	}
}
