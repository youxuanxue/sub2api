-- TK: Single-level enterprise sub-account hierarchy (Phase 2 of virtual sub-account capability).
-- Adds parent_user_id (nullable FK to users.id) and sub_account_management_enabled (default false)
-- so enterprise master accounts can self-serve independent login sub-accounts with atomic balance
-- transfers and strict single-level isolation without touching the gateway hot path.
-- Owner: internal/service/sub_account_service_tk.go, internal/handler/sub_account_handler_tk.go
-- bluegreen-safe-destructive-ok: expand-only ADD COLUMN IF NOT EXISTS with nullable FK and constant
-- NOT NULL default (false) on users plus partial index on parent_user_id WHERE parent_user_id IS NOT NULL;
-- PG16 metadata-only DDL for columns; old binaries ignore the additive columns during rolling overlap,
-- and rollback leaves them safely intact.
SET LOCAL lock_timeout = '5s';
SET LOCAL statement_timeout = '5min';

ALTER TABLE users
    ADD COLUMN IF NOT EXISTS parent_user_id BIGINT NULL REFERENCES users(id),
    ADD COLUMN IF NOT EXISTS sub_account_management_enabled BOOLEAN NOT NULL DEFAULT FALSE;

CREATE INDEX IF NOT EXISTS idx_users_parent_user_id
    ON users (parent_user_id)
    WHERE parent_user_id IS NOT NULL;

COMMENT ON COLUMN users.parent_user_id IS
    'Optional single-level parent user ID for enterprise sub-accounts';
COMMENT ON COLUMN users.sub_account_management_enabled IS
    'Enable self-service sub-account console for this enterprise master user';
