package migrations

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestTK120CreateAutoRoutingLedgerMigration(t *testing.T) {
	raw, err := os.ReadFile(filepath.Join("tk_120_create_auto_routing_ledger.sql"))
	if err != nil {
		t.Fatalf("read migration: %v", err)
	}
	sql := string(raw)
	for _, want := range []string{
		"SET LOCAL lock_timeout = '5s';",
		"SET LOCAL statement_timeout = '5min';",
		"CREATE TABLE IF NOT EXISTS tk_auto_routing_ledger",
		"request_id            VARCHAR(255) NOT NULL",
		"session_key           VARCHAR(255) NOT NULL DEFAULT ''",
		"requested_model       VARCHAR(255) NOT NULL",
		"actual_routed_model   VARCHAR(255) NOT NULL",
		"baseline_model        VARCHAR(255) NOT NULL",
		"escalated             BOOLEAN NOT NULL DEFAULT false",
		"health_avoided        BOOLEAN NOT NULL DEFAULT false",
		"actual_cost           NUMERIC(20, 10) NOT NULL DEFAULT 0",
		"baseline_cost         NUMERIC(20, 10) NOT NULL DEFAULT 0",
		"saved_cost            NUMERIC(20, 10) NOT NULL DEFAULT 0",
		"routing_fee_mode      VARCHAR(32) NOT NULL DEFAULT 'zero_markup'",
		"CONSTRAINT tk_auto_routing_ledger_request_id_key UNIQUE (request_id)",
		"idx_tk_auto_routing_ledger_user_created",
		"idx_tk_auto_routing_ledger_apikey_created",
	} {
		if !strings.Contains(sql, want) {
			t.Fatalf("migration missing expected fragment %q", want)
		}
	}
}
