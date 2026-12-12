-- TK: per-user Trust & Eval report console visibility gate.
-- Default false (opt-in whitelist): hides /trust-center sidebar entry and
-- GET /api/v1/user/trust-report from B2B relay resellers and unapproved accounts,
-- independent of the external unauthenticated /trust link toggle.
-- Owner: internal/handler/user_handler_tk_trust_report.go (reads user.TrustReportEnabled).
-- bluegreen-safe-destructive-ok: expand-only ADD COLUMN IF NOT EXISTS with NOT NULL
-- DEFAULT false on users; PG16 metadata-only for constant default (no table rewrite);
-- old binaries ignore the column during rolling overlap; rollback of the image leaves
-- the additive column while a failed migration rolls back atomically.
ALTER TABLE users
    ADD COLUMN IF NOT EXISTS trust_report_enabled BOOLEAN NOT NULL DEFAULT false;

COMMENT ON COLUMN users.trust_report_enabled IS
    'Per-user Trust & Eval report console switch. Default false (whitelist for end customers; hidden from downstream relay resellers).';
