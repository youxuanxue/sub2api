-- TK: Per-API-Key default Autopilot smart routing mode ('', 'auto', 'auto-code', 'auto-quality', 'auto-eco').
-- Owner: internal/service/api_key_auto_route_mode_tk.go
-- bluegreen-safe-destructive-ok: expand-only ADD COLUMN IF NOT EXISTS with constant NOT NULL empty-string default on api_keys;
-- PG16 metadata-only (no table rewrite); lock_timeout=5s and statement_timeout=5min;
-- old binaries ignore the additive column during rolling overlap, and rollback leaves the additive column safely.
SET LOCAL lock_timeout = '5s';
SET LOCAL statement_timeout = '5min';

ALTER TABLE api_keys
    ADD COLUMN IF NOT EXISTS auto_route_mode VARCHAR(32) NOT NULL DEFAULT '';

ALTER TABLE api_keys
    DROP CONSTRAINT IF EXISTS api_keys_auto_route_mode_check;

ALTER TABLE api_keys
    ADD CONSTRAINT api_keys_auto_route_mode_check
    CHECK (auto_route_mode IN ('', 'auto', 'auto-code', 'auto-quality', 'auto-eco'));

COMMENT ON COLUMN api_keys.auto_route_mode IS
    'Optional per-API-key default TokenKey Autopilot smart routing mode (empty=off, auto, auto-code, auto-quality, auto-eco).';
