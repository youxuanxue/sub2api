package migrations

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestTK123AddUserParentSubaccountsMigration(t *testing.T) {
	raw, err := os.ReadFile(filepath.Join("tk_123_add_user_parent_subaccounts.sql"))
	if err != nil {
		t.Fatalf("read migration: %v", err)
	}
	sql := string(raw)
	for _, want := range []string{
		"bluegreen-safe-destructive-ok:",
		"SET LOCAL lock_timeout = '5s';",
		"SET LOCAL statement_timeout = '5min';",
		"ALTER TABLE users",
		"ADD COLUMN IF NOT EXISTS parent_user_id BIGINT NULL REFERENCES users(id)",
		"ADD COLUMN IF NOT EXISTS sub_account_management_enabled BOOLEAN NOT NULL DEFAULT FALSE",
		"CREATE INDEX IF NOT EXISTS idx_users_parent_user_id",
		"WHERE parent_user_id IS NOT NULL",
	} {
		if !strings.Contains(sql, want) {
			t.Fatalf("migration missing expected fragment %q", want)
		}
	}
	// Idempotency guard: every ALTER/CREATE statement must be IF NOT EXISTS.
	if strings.Contains(sql, "ADD COLUMN parent_user_id") || strings.Contains(sql, "ADD COLUMN sub_account_management_enabled") {
		t.Fatalf("migration must use ADD COLUMN IF NOT EXISTS for idempotency")
	}
	if strings.Contains(sql, "CREATE INDEX idx_users_parent_user_id") {
		t.Fatalf("migration must use CREATE INDEX IF NOT EXISTS for idempotency")
	}
}
