//go:build unit

package migrations

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestMigrationTK124AddAPIKeyHostedTools(t *testing.T) {
	content, err := FS.ReadFile("tk_124_add_api_key_hosted_tools.sql")
	require.NoError(t, err)
	sql := string(content)
	require.Contains(t, sql, "SET LOCAL lock_timeout = '5s';")
	require.Contains(t, sql, "SET LOCAL statement_timeout = '5min';")
	require.Contains(t, sql, "ALTER TABLE api_keys")
	require.Contains(t, sql, "ADD COLUMN IF NOT EXISTS hosted_tools JSONB;")
}
