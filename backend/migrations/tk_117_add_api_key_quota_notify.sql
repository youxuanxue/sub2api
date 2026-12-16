-- TK: Per-API-Key quota threshold notification settings (80% warning + 100% exhausted via Email / Webhook).
-- Owner: internal/service/api_key_quota_notify_tk.go
-- bluegreen-safe-destructive-ok: expand-only ADD COLUMN IF NOT EXISTS with constant NOT NULL defaults on api_keys;
-- PG16 metadata-only (no table rewrite); lock_timeout=5s and statement_timeout=5min;
-- old binaries ignore the additive columns during rolling overlap, and rollback leaves the additive columns safely.
SET LOCAL lock_timeout = '5s';
SET LOCAL statement_timeout = '5min';

ALTER TABLE api_keys
    ADD COLUMN IF NOT EXISTS quota_notify_enabled BOOLEAN NOT NULL DEFAULT false,
    ADD COLUMN IF NOT EXISTS quota_notify_email VARCHAR(255) NOT NULL DEFAULT '',
    ADD COLUMN IF NOT EXISTS quota_notify_webhook_url TEXT NOT NULL DEFAULT '',
    ADD COLUMN IF NOT EXISTS quota_notify_threshold_pct INT NOT NULL DEFAULT 80;

ALTER TABLE api_keys
    DROP CONSTRAINT IF EXISTS api_keys_quota_notify_threshold_pct_check;

ALTER TABLE api_keys
    ADD CONSTRAINT api_keys_quota_notify_threshold_pct_check
    CHECK (quota_notify_threshold_pct >= 1 AND quota_notify_threshold_pct <= 99);

COMMENT ON COLUMN api_keys.quota_notify_enabled IS
    'Enable per-API-key quota warning & exhaustion notifications (Email / Webhook). Default false.';
COMMENT ON COLUMN api_keys.quota_notify_email IS
    'Optional email recipient for per-API-key quota warning & exhaustion notifications.';
COMMENT ON COLUMN api_keys.quota_notify_webhook_url IS
    'Optional HTTPS webhook URL (Feishu / WeCom / DingTalk / generic JSON) for per-API-key quota notifications.';
COMMENT ON COLUMN api_keys.quota_notify_threshold_pct IS
    'Warning threshold percentage (1-99, default 80) for per-API-key quota notifications.';
