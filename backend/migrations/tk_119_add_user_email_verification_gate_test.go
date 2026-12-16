package migrations

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestTK119AddUserEmailVerificationGateMigration(t *testing.T) {
	raw, err := os.ReadFile(filepath.Join("tk_119_add_user_email_verification_gate.sql"))
	if err != nil {
		t.Fatalf("read migration: %v", err)
	}
	sql := string(raw)
	for _, want := range []string{
		"bluegreen-safe-destructive-ok:",
		"SET LOCAL lock_timeout = '5s';",
		"SET LOCAL statement_timeout = '5min';",
		"ALTER TABLE users",
		"ADD COLUMN IF NOT EXISTS email_verification_required BOOLEAN NOT NULL DEFAULT false",
		"ADD COLUMN IF NOT EXISTS email_verified_at TIMESTAMPTZ NULL",
	} {
		if !strings.Contains(sql, want) {
			t.Fatalf("migration missing expected fragment %q", want)
		}
	}
}
