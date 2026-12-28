-- TK: Optional per-API-key Tool-Call DLP security firewall policy + compliance audit ledger.
-- Owner: internal/service/tool_dlp_firewall_tk.go
-- bluegreen-safe-destructive-ok: expand-only ADD COLUMN IF NOT EXISTS nullable JSONB on api_keys
-- and CREATE TABLE IF NOT EXISTS tool_dlp_audit_logs; PG16 metadata-only (no table rewrite);
-- lock_timeout=5s and statement_timeout=5min; old binaries ignore additive column/table during rolling overlap.
SET LOCAL lock_timeout = '5s';
SET LOCAL statement_timeout = '5min';

ALTER TABLE api_keys
    ADD COLUMN IF NOT EXISTS tool_dlp_policy JSONB;

COMMENT ON COLUMN api_keys.tool_dlp_policy IS
    'Optional per-API-key Enterprise Tool-Call DLP policy JSON {enabled, mode, redact_secrets, redact_pii, block_destructive_shell, block_destructive_sql, custom_blocked_patterns}';

CREATE TABLE IF NOT EXISTS tool_dlp_audit_logs (
    id BIGSERIAL PRIMARY KEY,
    request_id VARCHAR(128) NOT NULL DEFAULT '',
    user_id BIGINT NOT NULL DEFAULT 0,
    api_key_id BIGINT NOT NULL DEFAULT 0,
    endpoint VARCHAR(64) NOT NULL DEFAULT '',
    model VARCHAR(128) NOT NULL DEFAULT '',
    direction VARCHAR(16) NOT NULL DEFAULT 'ingress',
    policy_mode VARCHAR(16) NOT NULL DEFAULT 'audit',
    action VARCHAR(16) NOT NULL DEFAULT 'audit',
    finding_count INTEGER NOT NULL DEFAULT 0,
    categories JSONB NOT NULL DEFAULT '[]'::jsonb,
    findings_summary JSONB NOT NULL DEFAULT '[]'::jsonb,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE INDEX IF NOT EXISTS idx_tool_dlp_audit_logs_user_created
    ON tool_dlp_audit_logs (user_id, created_at DESC);

CREATE INDEX IF NOT EXISTS idx_tool_dlp_audit_logs_key_created
    ON tool_dlp_audit_logs (api_key_id, created_at DESC);

COMMENT ON TABLE tool_dlp_audit_logs IS
    'TokenKey Enterprise Tool-Call DLP compliance audit ledger (redacted fingerprints only; never stores raw secrets or PII)';
