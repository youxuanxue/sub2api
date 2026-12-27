-- TK: Optional per-API-key server-side hosted tools & MCP injection config JSON
-- {enabled, tools, max_steps, include_trace, billing_mode, max_tool_cost_per_req}.
-- Owner: internal/service/hosted_tools_tk.go
-- bluegreen-safe-destructive-ok: expand-only ADD COLUMN IF NOT EXISTS nullable JSONB on api_keys;
-- PG16 metadata-only (no table rewrite); lock_timeout=5s and statement_timeout=5min;
-- old binaries ignore the additive column during rolling overlap, and rollback leaves the additive column safely.
SET LOCAL lock_timeout = '5s';
SET LOCAL statement_timeout = '5min';

ALTER TABLE api_keys
    ADD COLUMN IF NOT EXISTS hosted_tools JSONB;

COMMENT ON COLUMN api_keys.hosted_tools IS
    'Optional per-API-key server-side hosted tools config JSON {enabled, tools, max_steps, include_trace, billing_mode, max_tool_cost_per_req}';
