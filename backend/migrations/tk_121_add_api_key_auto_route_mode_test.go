package migrations

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestTK121AddAPIKeyAutoRouteModeMigration(t *testing.T) {
	raw, err := os.ReadFile(filepath.Join("tk_121_add_api_key_auto_route_mode.sql"))
	if err != nil {
		t.Fatalf("read migration: %v", err)
	}
	sql := string(raw)
	for _, want := range []string{
		"bluegreen-safe-destructive-ok:",
		"SET LOCAL lock_timeout = '5s';",
		"SET LOCAL statement_timeout = '5min';",
		"ALTER TABLE api_keys",
		"ADD COLUMN IF NOT EXISTS auto_route_mode VARCHAR(32) NOT NULL DEFAULT ''",
		"CHECK (auto_route_mode IN ('', 'auto', 'auto-code', 'auto-quality', 'auto-eco'))",
	} {
		if !strings.Contains(sql, want) {
			t.Fatalf("migration missing expected fragment %q", want)
		}
	}
}
