-- TK: per-user Affiliate console visibility gate.
-- Default true (opt-out): preserves /affiliate sidebar entry and endpoints for
-- existing regular users whenever site-wide affiliate_enabled is on, while letting
-- admins hide the Affiliate entry and page per user (e.g. enterprise ToB accounts).
-- Owner: internal/handler/user_handler_tk_affiliate.go (reads user.AffiliateEnabled).
-- bluegreen-safe-destructive-ok: expand-only ADD COLUMN IF NOT EXISTS with NOT NULL
-- DEFAULT true on users; PG16 metadata-only for constant default (no table rewrite);
-- old binaries ignore the column during rolling overlap; rollback of the image leaves
-- the additive column while a failed migration rolls back atomically.
ALTER TABLE users
    ADD COLUMN IF NOT EXISTS affiliate_enabled BOOLEAN NOT NULL DEFAULT true;

COMMENT ON COLUMN users.affiliate_enabled IS
    'Per-user Affiliate console entry switch. Default true; when false, hides /affiliate sidebar and page for this user even if site-wide affiliate_enabled is on.';
