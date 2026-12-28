#!/usr/bin/env bash
# Host-side canonical Stage0 Caddyfile hot-sync.
# Delivered via run-probe.sh --via tat with:
#   --with deploy/stage0/Caddyfile
#   --with deploy/stage0/render-prod-caddyfile.sh
#   --with deploy/tencent/candidate-usw-20261022.json
# Supports both app hosts (with /var/lib/tokenkey/.env) and pure entry hosts
# (deriving existing render variables from the live Caddyfile + fleet matrix).
set -euo pipefail

if [ "${CONFIRM_CADDY_SYNC:-}" != "yes" ]; then
  echo "probe-sync-caddyfile: refusing to run without CONFIRM_CADDY_SYNC=yes" >&2
  exit 1
fi

CADDY_ROLE="${PROD_CADDY_ROLE:-entry}"
case "$CADDY_ROLE" in
  app|entry) ;;
  *) echo "probe-sync-caddyfile: invalid PROD_CADDY_ROLE=$CADDY_ROLE" >&2; exit 1 ;;
esac

APPLY_GLOBAL_APP="${APPLY_GLOBAL_APP:-false}"
TARGET_GLOBAL_APP_DOMAIN="${TARGET_GLOBAL_APP_DOMAIN:-}"
if [ "$APPLY_GLOBAL_APP" = "true" ] && [ -n "$TARGET_GLOBAL_APP_DOMAIN" ]; then
  if ! [[ "$TARGET_GLOBAL_APP_DOMAIN" =~ ^([a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?\.)+[a-z]{2,63}$ ]]; then
    echo "probe-sync-caddyfile: invalid GLOBAL_APP_DOMAIN=$TARGET_GLOBAL_APP_DOMAIN" >&2
    exit 1
  fi
fi

TEMPLATE_SRC=/tmp/Caddyfile
RENDER_SRC=/tmp/render-prod-caddyfile.sh
MATRIX_SRC=/tmp/candidate-usw-20261022.json
[ -f "$TEMPLATE_SRC" ] || { echo "probe-sync-caddyfile: missing $TEMPLATE_SRC" >&2; exit 1; }
[ -f "$RENDER_SRC" ] || { echo "probe-sync-caddyfile: missing $RENDER_SRC" >&2; exit 1; }
if [ "$CADDY_ROLE" = "entry" ]; then
  [ -f "$MATRIX_SRC" ] || { echo "probe-sync-caddyfile: missing $MATRIX_SRC" >&2; exit 1; }
fi

CADDY_DIR=/var/lib/tokenkey/caddy
LIVE="$CADDY_DIR/Caddyfile"
TS="$(date -u +%Y%m%d-%H%M%S)"

if sudo docker inspect tokenkey-caddy >/dev/null 2>&1; then
  echo "=== tokenkey-caddy mounts ==="
  sudo docker inspect tokenkey-caddy --format '{{range .Mounts}}{{.Source}} -> {{.Destination}} ({{.Type}}){{"\n"}}{{end}}'
  LIVE_FROM_MOUNT="$(sudo docker inspect tokenkey-caddy --format '{{range .Mounts}}{{if eq .Destination "/etc/caddy/Caddyfile"}}{{.Source}}{{end}}{{end}}')"
  if [ -z "$LIVE_FROM_MOUNT" ]; then
    DIR_FROM_MOUNT="$(sudo docker inspect tokenkey-caddy --format '{{range .Mounts}}{{if eq .Destination "/etc/caddy"}}{{.Source}}{{end}}{{end}}')"
    if [ -n "$DIR_FROM_MOUNT" ]; then
      LIVE_FROM_MOUNT="${DIR_FROM_MOUNT}/Caddyfile"
    fi
  fi
  if [ -n "$LIVE_FROM_MOUNT" ]; then
    if [ -d "$LIVE_FROM_MOUNT" ]; then LIVE_FROM_MOUNT="$LIVE_FROM_MOUNT/Caddyfile"; fi
    if [ -f "$LIVE_FROM_MOUNT" ]; then
      LIVE="$LIVE_FROM_MOUNT"
      echo "live Caddyfile from container mount: $LIVE"
    fi
  fi
fi

ENV_FILE=""
for candidate in /var/lib/tokenkey/.env /var/lib/tokenkey/caddy/.env /var/lib/tokenkey/entry/.env /opt/tokenkey/.env; do
  if [ -f "$candidate" ]; then
    ENV_FILE="$candidate"
    break
  fi
done

BACKUP="${LIVE}.before-$TS"
ENV_BACKUP=""
echo "=== sync Caddyfile (role=$CADDY_ROLE live=$LIVE env=${ENV_FILE:-<entry-derived>} backup=$BACKUP) ==="
[ -f "$LIVE" ] || { echo "probe-sync-caddyfile: no live Caddyfile at $LIVE" >&2; exit 1; }

echo "=== existing live vhosts ==="
grep -E '^[a-z0-9., -]+\{$' "$LIVE" || true

sudo mkdir -p "$CADDY_DIR"
sudo cp -a "$LIVE" "$BACKUP"
if [ -n "$ENV_FILE" ]; then
  ENV_BACKUP="$ENV_FILE.before-caddy-sync-$TS"
  sudo cp -a "$ENV_FILE" "$ENV_BACKUP"
fi

rollback() {
  rc=$?
  trap - ERR
  echo "rollback: restoring previous Caddyfile and .env" >&2
  if [ -n "$ENV_FILE" ] && [ -n "$ENV_BACKUP" ] && [ -f "$ENV_BACKUP" ]; then
    sudo cp -a "$ENV_BACKUP" "$ENV_FILE"
  fi
  if [ -f "$BACKUP" ]; then
    sudo sh -c "cat '$BACKUP' > '$LIVE'"
    sudo docker exec tokenkey-caddy caddy reload --config /etc/caddy/Caddyfile --adapter caddyfile 2>&1 | tail -5 || true
  fi
  exit "$rc"
}
trap rollback ERR

if [ -n "$ENV_FILE" ]; then
  if [ "$APPLY_GLOBAL_APP" = "true" ]; then
    ENV_NEW="$ENV_FILE.new-$TS"
    sudo awk -v global_app="$TARGET_GLOBAL_APP_DOMAIN" '
      BEGIN { seen=0 }
      /^GLOBAL_APP_DOMAIN=/ { print "GLOBAL_APP_DOMAIN=" global_app; seen=1; next }
      { print }
      END { if (!seen) print "GLOBAL_APP_DOMAIN=" global_app }
    ' "$ENV_FILE" | sudo tee "$ENV_NEW" >/dev/null
    sudo chown --reference="$ENV_FILE" "$ENV_NEW"
    sudo chmod --reference="$ENV_FILE" "$ENV_NEW"
    sudo mv "$ENV_NEW" "$ENV_FILE"
    echo "global app domain persisted: ${TARGET_GLOBAL_APP_DOMAIN:-<empty>}"
  fi
  set -a
  # shellcheck disable=SC1090
  . "$ENV_FILE"
  set +a
else
  # Pure entry host without app .env: derive existing domains from live Caddyfile + fleet matrix.
  API_DOMAIN="$(python3 -c 'import json; print(json.load(open("/tmp/candidate-usw-20261022.json"))["entry"]["domain"])')"
  export API_DOMAIN
  if grep -Eq '(^|[[:space:],])callmodel\.io([[:space:],{]|$)' "$LIVE"; then
    export GLOBAL_SITE_DOMAIN="callmodel.io"
    export GLOBAL_SITE_PHASE="live"
  fi
  if grep -Eq '(^|[[:space:],])api\.callmodel\.io([[:space:],{]|$)' "$LIVE"; then
    export API_ALIAS_DOMAIN="api.callmodel.io"
  fi
  if grep -Eq '(^|[[:space:],])api-cn\.tokenkey\.dev([[:space:],{]|$)' "$LIVE"; then
    export API_CN_DOMAIN="api-cn.tokenkey.dev"
  fi
  if [ "$APPLY_GLOBAL_APP" = "true" ]; then
    export GLOBAL_APP_DOMAIN="$TARGET_GLOBAL_APP_DOMAIN"
  elif grep -Eq '(^|[[:space:],])app\.callmodel\.io([[:space:],{]|$)' "$LIVE"; then
    export GLOBAL_APP_DOMAIN="app.callmodel.io"
  fi
fi

[ -n "${API_DOMAIN:-}" ] || { echo "probe-sync-caddyfile: API_DOMAIN empty" >&2; exit 1; }
if [ -z "${ACME_EMAIL:-}" ]; then
  ACME_EMAIL="$(sed -n 's/^[[:space:]]*email[[:space:]][[:space:]]*\(.*\)$/\1/p' "$LIVE" | head -1)"
fi
[ -n "${ACME_EMAIL:-}" ] || { echo "probe-sync-caddyfile: ACME_EMAIL empty" >&2; exit 1; }
export ACME_EMAIL

site_domain="${SITE_DOMAIN:-}"
if [ -z "$site_domain" ]; then
  case "$API_DOMAIN" in
    api.*) site_domain="${API_DOMAIN#api.}" ;;
  esac
fi
if [ "$site_domain" = "$API_DOMAIN" ]; then site_domain=""; fi
export SITE_DOMAIN="$site_domain"

echo "render vars: API_DOMAIN=${API_DOMAIN} SITE_DOMAIN=${SITE_DOMAIN:-} GLOBAL_SITE_PHASE=${GLOBAL_SITE_PHASE:-disabled} GLOBAL_SITE_DOMAIN=${GLOBAL_SITE_DOMAIN:-} GLOBAL_APP_DOMAIN=${GLOBAL_APP_DOMAIN:-} API_ALIAS_DOMAIN=${API_ALIAS_DOMAIN:-} API_CN_DOMAIN=${API_CN_DOMAIN:-}"

sudo cp -f "$TEMPLATE_SRC" "$CADDY_DIR/Caddyfile.template"
chmod +x "$RENDER_SRC"
PROD_CADDY_ROLE="$CADDY_ROLE" PROD_FLEET_MATRIX="$MATRIX_SRC" \
  bash "$RENDER_SRC" "$CADDY_DIR/Caddyfile.template" "$CADDY_DIR/Caddyfile.new"

echo "=== rendered vhosts ==="
grep -E '^[a-z0-9., -]+\{$' "$CADDY_DIR/Caddyfile.new" || true

echo "=== validate rendered config in throwaway caddy container ==="
sudo docker run --rm -v "$CADDY_DIR/Caddyfile.new":/tmp/Caddyfile:ro caddy:2-alpine \
  caddy validate --config /tmp/Caddyfile --adapter caddyfile

echo "=== apply IN PLACE (cat-truncate preserves bind-mount inode) ==="
sudo sh -c "cat '$CADDY_DIR/Caddyfile.new' > '$LIVE'"
sudo rm -f "$CADDY_DIR/Caddyfile.new"

if [ "$APPLY_GLOBAL_APP" = "true" ] && [ -n "$TARGET_GLOBAL_APP_DOMAIN" ]; then
  sudo docker exec tokenkey-caddy grep -q "$TARGET_GLOBAL_APP_DOMAIN" /etc/caddy/Caddyfile || {
    echo "ERROR: $TARGET_GLOBAL_APP_DOMAIN not visible inside container /etc/caddy/Caddyfile (wrote $LIVE)" >&2
    exit 1
  }
fi

echo "=== hot reload caddy ==="
if [ "$APPLY_GLOBAL_APP" = "true" ] && [ -n "$TARGET_GLOBAL_APP_DOMAIN" ]; then
  sudo docker exec tokenkey-caddy caddy reload --force --config /etc/caddy/Caddyfile --adapter caddyfile
else
  sudo docker exec tokenkey-caddy caddy reload --config /etc/caddy/Caddyfile --adapter caddyfile
fi

echo "=== verify ==="
sudo docker inspect tokenkey-caddy --format 'caddy state={{.State.Status}} running={{.State.Running}}'
if [ "$CADDY_ROLE" = "entry" ]; then
  grep -q 'lb_policy weighted_round_robin' "$LIVE" || { echo "entry Caddyfile WRR pool missing" >&2; exit 1; }
fi
if grep -nE '^[[:space:]]*encode[[:space:]]+(zstd[[:space:]]+gzip|gzip[[:space:]]+zstd)[[:space:]]*$' "$LIVE"; then
  echo "live Caddyfile still has shorthand encode" >&2
  exit 1
fi
grep -q 'header Content-Type application/json' "$LIVE" || { echo "encode whitelist missing" >&2; exit 1; }
if [ "$APPLY_GLOBAL_APP" = "true" ] && [ -n "$TARGET_GLOBAL_APP_DOMAIN" ]; then
  grep -q "$TARGET_GLOBAL_APP_DOMAIN" "$LIVE" || { echo "GLOBAL_APP_DOMAIN $TARGET_GLOBAL_APP_DOMAIN missing in live Caddyfile" >&2; exit 1; }
  sleep 12
  echo "=== caddy cert dirs ==="
  sudo docker exec tokenkey-caddy sh -c 'ls -la /data/caddy/certificates/* 2>/dev/null || true'
  echo "=== caddy tls/acme logs (fast tail of LogPath) ==="
  CADDY_LOG_PATH="$(sudo docker inspect tokenkey-caddy --format '{{.LogPath}}' 2>/dev/null || true)"
  if [ -n "$CADDY_LOG_PATH" ] && sudo test -f "$CADDY_LOG_PATH"; then
    sudo tail -c 20000000 "$CADDY_LOG_PATH" | grep -iE 'tls\.obtain|tls\.issuance|app\.callmodel\.io|acme' | tail -n 30 || true
  fi
fi

trap - ERR
echo "probe-sync-caddyfile: OK"
