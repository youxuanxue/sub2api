-- TK: switch per-user Trust & Eval report console gate to default-enabled (opt-out)
-- so terminal customers see /trust-center whenever the global customer-console switch
-- (settings.trust_report_customer_enabled) is turned ON by admins, while downstream
-- B2B relay resellers can still be individually disabled in User Edit / Bulk Edit.
-- Owner: internal/handler/user_handler_tk_trust_report.go (reads store.IsTrustReportCustomerEnabled && user.TrustReportEnabled).
-- bluegreen-safe-destructive-ok: expand-only ALTER COLUMN SET DEFAULT true + backfill
-- existing rows while global trust_report_customer_enabled defaults to false (opt-in);
-- PG16 metadata-only default change; old binaries tolerate true during rolling overlap.
ALTER TABLE users
    ALTER COLUMN trust_report_enabled SET DEFAULT true;

UPDATE users
   SET trust_report_enabled = true
 WHERE trust_report_enabled = false;

COMMENT ON COLUMN users.trust_report_enabled IS
    'Per-user Trust & Eval report console switch. Default true; visible to customers when global trust_report_customer_enabled is true unless disabled per user (e.g. B2B relay resellers).';
