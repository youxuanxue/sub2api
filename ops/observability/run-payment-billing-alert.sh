#!/usr/bin/env bash
# On-host payment/recharge attack-pattern alert (prod app primary).
# Probe + delivery owners stay in the installed content-addressed bundle.
set -euo pipefail

BUNDLE="${TOKENKEY_PAYMENT_BILLING_BUNDLE:?TOKENKEY_PAYMENT_BILLING_BUNDLE required}"
STATE_DIR="${TOKENKEY_PAYMENT_BILLING_STATE:-/var/lib/tokenkey/payment-billing-watch}"
ENV_FILE="${TOKENKEY_PAYMENT_BILLING_ENV_FILE:-/var/lib/tokenkey/.env}"
DRY_RUN="${TOKENKEY_PAYMENT_BILLING_DRY_RUN:-false}"

mkdir -p "$STATE_DIR"
chmod 700 "$STATE_DIR" 2>/dev/null || true

load_feishu_env() {
  local key value
  [[ -s "$ENV_FILE" ]] || {
    echo "run-payment-billing-alert: missing env file: $ENV_FILE" >&2
    return 1
  }
  while IFS= read -r line || [[ -n "$line" ]]; do
    [[ "$line" =~ ^[[:space:]]*# ]] && continue
    [[ "$line" =~ ^[[:space:]]*$ ]] && continue
    key="${line%%=*}"
    value="${line#*=}"
    case "$key" in
      TOKENKEY_FEISHU_WEBHOOK_URL|FEISHU_WEBHOOK_URL)
        export FEISHU_WEBHOOK_URL="$value"
        ;;
      TOKENKEY_FEISHU_WEBHOOK_SECRET|FEISHU_SIGNING_SECRET)
        export FEISHU_SIGNING_SECRET="$value"
        ;;
    esac
  done <"$ENV_FILE"
  if [[ "$DRY_RUN" != "true" ]]; then
    [[ -n "${FEISHU_WEBHOOK_URL:-}" && -n "${FEISHU_SIGNING_SECRET:-}" ]] || {
      echo "run-payment-billing-alert: Feishu webhook/secret missing in $ENV_FILE" >&2
      return 1
    }
  fi
}

load_feishu_env

export TK_LIB_DIR="$BUNDLE"
export PYTHONDONTWRITEBYTECODE=1

SNAP="$STATE_DIR/snapshot.json"
bash "$BUNDLE/probe-payment-billing-watch.sh" >"$SNAP"

ARGS=(
  --snapshot "$SNAP"
  --mode alert
  --state-file "$STATE_DIR/keys.json"
)
if [[ "$DRY_RUN" = "true" ]]; then
  ARGS+=(--dry-run)
fi

exec /usr/bin/python3 "$BUNDLE/payment_billing_watch.py" "${ARGS[@]}"
