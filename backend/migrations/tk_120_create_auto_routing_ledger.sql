-- TK: Stage 2.5 Autopilot dual-track savings & escalation audit ledger.
-- Owner: internal/service/gateway_auto_routing_settlement_tk.go
-- Expand-only CREATE TABLE IF NOT EXISTS + CREATE INDEX IF NOT EXISTS; does not
-- touch or lock usage_logs or any existing table during blue/green overlap.
SET LOCAL lock_timeout = '5s';
SET LOCAL statement_timeout = '5min';

CREATE TABLE IF NOT EXISTS tk_auto_routing_ledger (
    id                    BIGSERIAL PRIMARY KEY,
    request_id            VARCHAR(255) NOT NULL,
    user_id               BIGINT NOT NULL,
    api_key_id            BIGINT NOT NULL,
    group_id              BIGINT,
    session_key           VARCHAR(255) NOT NULL DEFAULT '',
    requested_model       VARCHAR(255) NOT NULL,
    actual_routed_model   VARCHAR(255) NOT NULL,
    baseline_model        VARCHAR(255) NOT NULL,
    route_mode            VARCHAR(32) NOT NULL,
    route_tier            VARCHAR(32) NOT NULL,
    route_reason          VARCHAR(255) NOT NULL,
    classifier_source     VARCHAR(64) NOT NULL DEFAULT 'layer1_rules',
    complexity_score      INT NOT NULL DEFAULT 0,
    sticky_hit            BOOLEAN NOT NULL DEFAULT false,
    escalated             BOOLEAN NOT NULL DEFAULT false,
    health_avoided        BOOLEAN NOT NULL DEFAULT false,
    input_tokens          INT NOT NULL DEFAULT 0,
    output_tokens         INT NOT NULL DEFAULT 0,
    cache_creation_tokens INT NOT NULL DEFAULT 0,
    cache_read_tokens     INT NOT NULL DEFAULT 0,
    rate_multiplier       NUMERIC(20, 8) NOT NULL DEFAULT 1,
    actual_cost           NUMERIC(20, 10) NOT NULL DEFAULT 0,
    baseline_cost         NUMERIC(20, 10) NOT NULL DEFAULT 0,
    saved_cost            NUMERIC(20, 10) NOT NULL DEFAULT 0,
    routing_fee_mode      VARCHAR(32) NOT NULL DEFAULT 'zero_markup',
    routing_fee_cost      NUMERIC(20, 10) NOT NULL DEFAULT 0,
    created_at            TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    CONSTRAINT tk_auto_routing_ledger_request_id_key UNIQUE (request_id)
);

CREATE INDEX IF NOT EXISTS idx_tk_auto_routing_ledger_user_created
    ON tk_auto_routing_ledger (user_id, created_at DESC);

CREATE INDEX IF NOT EXISTS idx_tk_auto_routing_ledger_apikey_created
    ON tk_auto_routing_ledger (api_key_id, created_at DESC);

COMMENT ON TABLE tk_auto_routing_ledger IS
    'TokenKey Autopilot (tokenkey/auto*) per-request dual-track savings, health-avoidance, and session-escalation audit ledger.';
