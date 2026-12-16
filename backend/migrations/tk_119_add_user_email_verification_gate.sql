-- TK: Per-user Email Verification gate for controlled B2B/ToB account provisioning.
-- Default email_verification_required = false and email_verified_at = NULL so all
-- existing active B2B customers remain 100% unaffected during rolling overlap and after deploy.
-- Owner: internal/server/middleware/api_key_auth_tk_email_verify.go, internal/service/user_email_verification_tk.go
-- bluegreen-safe-destructive-ok: expand-only ADD COLUMN IF NOT EXISTS with constant NOT NULL default (false)
-- and nullable TIMESTAMPTZ on users; PG16 metadata-only DDL (no table rewrite); lock_timeout=5s and
-- statement_timeout=5min; old binaries ignore the additive columns during rolling overlap, and rollback leaves
-- the additive columns safely.
SET LOCAL lock_timeout = '5s';
SET LOCAL statement_timeout = '5min';

ALTER TABLE users
    ADD COLUMN IF NOT EXISTS email_verification_required BOOLEAN NOT NULL DEFAULT false,
    ADD COLUMN IF NOT EXISTS email_verified_at TIMESTAMPTZ NULL;

COMMENT ON COLUMN users.email_verification_required IS
    'When true and email_verified_at IS NULL, non-admin user API calls are rejected with 403 EMAIL_VERIFICATION_REQUIRED until verified. Default false so existing active users are unaffected.';
COMMENT ON COLUMN users.email_verified_at IS
    'Timestamp when the user verified ownership of their email address (self-registration OTP, email identity binding, 1-click signed link, 6-digit console code, or admin mark-verified).';
