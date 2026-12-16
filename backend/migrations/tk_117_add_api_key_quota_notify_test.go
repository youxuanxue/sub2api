package migrations

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestTK117AddAPIKeyQuotaNotifyMigration(t *testing.T) {
	raw, err := os.ReadFile(filepath.Join("tk_117_add_api_key_quota_notify.sql"))
	if err != nil {
		t.Fatalf("read migration: %v", err)
	}
	sql := string(raw)
	for _, want := range []string{
		"bluegreen-safe-destructive-ok:",
		"SET LOCAL lock_timeout = '5s';",
		"SET LOCAL statement_timeout = '5min';",
		"ALTER TABLE api_keys",
		"ADD COLUMN IF NOT EXISTS quota_notify_enabled BOOLEAN NOT NULL DEFAULT false",
		"ADD COLUMN IF NOT EXISTS quota_notify_email VARCHAR(255) NOT NULL DEFAULT ''",
		"ADD COLUMN IF NOT EXISTS quota_notify_webhook_url TEXT NOT NULL DEFAULT ''",
		"ADD COLUMN IF NOT EXISTS quota_notify_threshold_pct INT NOT NULL DEFAULT 80",
		"CHECK (quota_notify_threshold_pct >= 1 AND quota_notify_threshold_pct <= 99)",
	} {
		if !strings.Contains(sql, want) {
			t.Fatalf("migration missing expected fragment %q", want)
		}
	}
}
