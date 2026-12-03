#!/usr/bin/env bash
# prod|cn-prod: move deepseek-v4.1-flash-1017 from ali-token-plan onto volcengine-agent-plan.
#   1) volcengine-agent-plan*: add mapping 1017 -> deepseek-v4.1-flash (idempotent)
#   2) ali-token-plan*: remove mapping key deepseek-v4.1-flash-1017 (idempotent)
# Enqueues scheduler_outbox account_changed for each mutated account.
#
# Default dry-run. Write requires:
#   APPLY=yes-ds1017-mapping
#
# Examples:
#   bash ops/observability/run-probe.sh --target prod-data --script ops/observability/remediate-ds1017-mapping.sh
#   bash ops/observability/run-probe.sh --target cn-prod --node app-a \
#     --script ops/observability/remediate-ds1017-mapping.sh --env APPLY=yes-ds1017-mapping
set -euo pipefail

APPLY="${APPLY:-}"
EXPECT_APPLY="yes-ds1017-mapping"
KEY="deepseek-v4.1-flash-1017"
VOLC_TARGET="deepseek-v4.1-flash"

for _tk_lib in "${TK_LIB_DIR:-$(dirname "${BASH_SOURCE[0]}")}" "$(dirname "${BASH_SOURCE[0]}")/../lib"; do
  [ -f "$_tk_lib/resolve-app-container.sh" ] && break
done
. "$_tk_lib/resolve-app-container.sh" || { echo "container resolver not found" >&2; exit 1; }
POSTGRES_CONTAINER="$(tk_require_postgres_container "${POSTGRES_CONTAINER:-auto}")" || exit 1
PSQL=(docker exec -i "${POSTGRES_CONTAINER}" psql -U tokenkey -d tokenkey -X -A -t -v ON_ERROR_STOP=1)

echo "=== meta ==="
printf 'apply=%s\nkey=%s\nvolc_target=%s\n' "${APPLY:-<dry-run>}" "$KEY" "$VOLC_TARGET"

echo
echo "=== BEFORE ==="
"${PSQL[@]}" <<SQL
SELECT row_to_json(t) FROM (
  SELECT 'volc' AS cohort,
         count(*) AS n,
         count(*) FILTER (WHERE credentials->'model_mapping' ? '${KEY}') AS has_1017,
         count(*) FILTER (WHERE credentials->'model_mapping'->>'${KEY}' = '${VOLC_TARGET}') AS maps_to_target
  FROM accounts
  WHERE deleted_at IS NULL AND name ILIKE 'volcengine-agent-plan%'
) t;
SELECT row_to_json(t) FROM (
  SELECT 'ali' AS cohort,
         count(*) AS n,
         count(*) FILTER (WHERE credentials->'model_mapping' ? '${KEY}') AS has_1017
  FROM accounts
  WHERE deleted_at IS NULL AND name ILIKE 'ali-token-plan%'
) t;
SQL

if [ "$APPLY" != "$EXPECT_APPLY" ]; then
  echo
  echo "dry-run only; set APPLY=${EXPECT_APPLY} to write"
  exit 0
fi

echo
echo "=== APPLY + collateral check ==="
"${PSQL[@]}" <<SQL
BEGIN;

CREATE TEMP TABLE _ds1017_before AS
SELECT id, name,
       CASE
         WHEN name ILIKE 'volcengine-agent-plan%' THEN 'volc'
         WHEN name ILIKE 'ali-token-plan%' THEN 'ali'
       END AS cohort,
       COALESCE(credentials->'model_mapping', '{}'::jsonb) AS mapping
FROM accounts
WHERE deleted_at IS NULL
  AND (name ILIKE 'volcengine-agent-plan%' OR name ILIKE 'ali-token-plan%');

WITH upd AS (
  UPDATE accounts
  SET credentials = jsonb_set(
        credentials,
        '{model_mapping}',
        COALESCE(credentials->'model_mapping', '{}'::jsonb) || jsonb_build_object('${KEY}', '${VOLC_TARGET}'),
        true
      ),
      updated_at = NOW()
  WHERE deleted_at IS NULL
    AND name ILIKE 'volcengine-agent-plan%'
    AND credentials->'model_mapping' ? '${VOLC_TARGET}'
    AND COALESCE(credentials->'model_mapping'->>'${KEY}', '') IS DISTINCT FROM '${VOLC_TARGET}'
  RETURNING id
),
ins AS (
  INSERT INTO scheduler_outbox (event_type, account_id, group_id, payload)
  SELECT 'account_changed', id, NULL, NULL FROM upd
  RETURNING account_id
)
SELECT row_to_json(t) FROM (
  SELECT (SELECT count(*) FROM upd) AS volc_updated,
         (SELECT count(*) FROM ins) AS volc_outbox
) t;

WITH upd AS (
  UPDATE accounts
  SET credentials = jsonb_set(
        credentials,
        '{model_mapping}',
        COALESCE(credentials->'model_mapping', '{}'::jsonb) - '${KEY}'::text,
        true
      ),
      updated_at = NOW()
  WHERE deleted_at IS NULL
    AND name ILIKE 'ali-token-plan%'
    AND credentials->'model_mapping' ? '${KEY}'
  RETURNING id
),
ins AS (
  INSERT INTO scheduler_outbox (event_type, account_id, group_id, payload)
  SELECT 'account_changed', id, NULL, NULL FROM upd
  RETURNING account_id
)
SELECT row_to_json(t) FROM (
  SELECT (SELECT count(*) FROM upd) AS ali_updated,
         (SELECT count(*) FROM ins) AS ali_outbox
) t;

CREATE TEMP TABLE _ds1017_check AS
WITH after AS (
  SELECT id,
         CASE
           WHEN name ILIKE 'volcengine-agent-plan%' THEN 'volc'
           WHEN name ILIKE 'ali-token-plan%' THEN 'ali'
         END AS cohort,
         COALESCE(credentials->'model_mapping', '{}'::jsonb) AS mapping
  FROM accounts
  WHERE deleted_at IS NULL
    AND (name ILIKE 'volcengine-agent-plan%' OR name ILIKE 'ali-token-plan%')
),
joined AS (
  SELECT b.cohort,
         (b.mapping - '${KEY}'::text) AS before_rest,
         (a.mapping - '${KEY}'::text) AS after_rest,
         a.mapping ? '${KEY}' AS after_has_key,
         a.mapping->>'${KEY}' AS after_value
  FROM _ds1017_before b
  JOIN after a ON a.id = b.id
)
SELECT
  count(*) AS compared,
  count(*) FILTER (WHERE before_rest IS DISTINCT FROM after_rest) AS collateral_changed,
  count(*) FILTER (WHERE cohort='volc' AND after_has_key AND after_value = '${VOLC_TARGET}') AS volc_ok,
  count(*) FILTER (WHERE cohort='ali' AND NOT after_has_key) AS ali_ok
FROM joined;

SELECT row_to_json(t) FROM _ds1017_check t;

DO $$
DECLARE
  collateral bigint;
BEGIN
  SELECT collateral_changed INTO collateral FROM _ds1017_check;
  IF collateral > 0 THEN
    RAISE EXCEPTION 'ds1017 mapping collateral_changed=% (abort)', collateral;
  END IF;
END $$;

COMMIT;
SQL

echo
echo "=== AFTER ==="
"${PSQL[@]}" <<SQL
SELECT row_to_json(t) FROM (
  SELECT 'volc' AS cohort,
         count(*) AS n,
         count(*) FILTER (WHERE credentials->'model_mapping'->>'${KEY}' = '${VOLC_TARGET}') AS maps_to_target
  FROM accounts
  WHERE deleted_at IS NULL AND name ILIKE 'volcengine-agent-plan%'
) t;
SELECT row_to_json(t) FROM (
  SELECT 'ali' AS cohort,
         count(*) AS n,
         count(*) FILTER (WHERE credentials->'model_mapping' ? '${KEY}') AS has_1017
  FROM accounts
  WHERE deleted_at IS NULL AND name ILIKE 'ali-token-plan%'
) t;
SELECT row_to_json(t) FROM (
  SELECT
    count(*) FILTER (WHERE name ILIKE 'volcengine-agent-plan%') AS volc_with_1017,
    count(*) FILTER (WHERE name ILIKE 'ali-token-plan%') AS ali_with_1017,
    count(*) FILTER (
      WHERE name NOT ILIKE 'volcengine-agent-plan%'
        AND name NOT ILIKE 'ali-token-plan%'
    ) AS other_with_1017
  FROM accounts
  WHERE deleted_at IS NULL
    AND credentials->'model_mapping' ? '${KEY}'
) t;
SQL

echo
echo "Result=success"
