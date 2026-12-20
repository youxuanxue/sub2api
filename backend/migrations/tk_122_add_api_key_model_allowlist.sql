-- TK: Optional per-API-key model allowlist JSON {enabled: bool, models: string[]}.
-- Owner: internal/service/api_key_model_allowlist_tk.go
-- bluegreen-safe-destructive-ok: expand-only ADD COLUMN IF NOT EXISTS nullable JSONB on api_keys;
-- PG16 metadata-only (no table rewrite); lock_timeout=5s and statement_timeout=5min;
-- old binaries ignore the additive column during rolling overlap, and rollback leaves the additive column safely.
SET LOCAL lock_timeout = '5s';
SET LOCAL statement_timeout = '5min';

ALTER TABLE api_keys
    ADD COLUMN IF NOT EXISTS model_allowlist JSONB;

COMMENT ON COLUMN api_keys.model_allowlist IS
    'Optional per-API-key model allowlist JSON {enabled: bool, models: string[]}';
