#!/usr/bin/env bash
#
# Stage0 Caddyfile hot-sync primitive.
#
# Why this exists:
#   deploy_via_ssm.sh INTENTIONALLY does NOT refresh /var/lib/tokenkey/caddy/
#   Caddyfile (see its header). The Caddyfile is rendered once at instance
#   launch by CFN UserData (SSM Parameter → base64 -d | gunzip → envsubst). So a
#   Caddyfile directive change in this repo (e.g. lb_try_duration 30s → 120s)
#   lands on a RUNNING host only via instance replacement OR this script.
#
# What this script does (mirrors the CFN UserData render EXACTLY):
#   1. base64 the canonical prod Caddyfile — the same file build-cfn.sh embeds into
#      the CFN SSM Parameter, kept bit-identical by `build-cfn.sh --check`
#      (preflight). Shipping the repo file (not re-reading the SSM Parameter)
#      means the sync does not depend on a CFN stack update having already
#      propagated the new blob to Parameter Store.
#   2. On the host: write it to caddy/Caddyfile.template, derive the render vars
#      (same set as boot UserData), then run render-prod-caddyfile.sh:
#        - API_DOMAIN / ACME_EMAIL: sourced from /var/lib/tokenkey/.env (the
#          boot UserData persists both there).
#      App hosts carrying /var/lib/tokenkey/active-color rewrite the rendered
#      canonical upstream from
#      tokenkey:8080 to tokenkey-${active}:8080 so directive hot-sync never
#      preserves the active color so hot-sync never disables blue/green.
#      Entry hosts instead render the private multi-app WRR pool and do not
#      apply the single-upstream active-color rewrite.
#   3. Validate the rendered config in a throwaway caddy:2-alpine container.
#   4. Apply IN PLACE (`cat new > Caddyfile`, NOT mv): the compose mount binds
#      the single FILE, so replacing the inode via mv would leave the running
#      tokenkey-caddy container reading the OLD inode. cat-truncate keeps the
#      inode the container already has mapped.
#   5. `docker exec tokenkey-caddy caddy reload` — hot reload, zero connection
#      drop. Verify the new directive is present and Caddy is still serving.
#   6. Rollback (restore backup + reload) on any ERR.
#
# Reboot durability is OUT OF SCOPE for this script: the SSM Parameter that
# UserData reads at the NEXT launch is CFN-owned. build-cfn.sh has already
# refreshed the embedded blob in the template; a normal CFN stack update (or
# re-provision) propagates it to Parameter Store. This script handles the LIVE
# host NOW; the stack update handles the next reboot. Running only this script
# leaves the host live-correct but the SSM Parameter stale until that update —
# acceptable because instance replacement is rare and re-runs UserData against
# whatever the Parameter holds at that time.
#
# Usage:
#   ops/stage0/sync_caddyfile_via_ssm.sh prod <instance_id> [comment]
#
# Env:
#   AWS_REGION / AWS_DEFAULT_REGION   region for SSM (optional)
#   GLOBAL_SITE_PHASE                 prod-only: candidate, live, or disabled;
#                                     omit to preserve the host's current value
#   GLOBAL_SITE_DOMAIN                required with candidate/live; omit with
#                                     disabled, which clears the persisted value
#   GLOBAL_APP_DOMAIN                 prod-only optional; set to persist/clear the
#                                     companion console host (e.g. app.callmodel.io)
#   API_ALIAS_DOMAIN                  prod-only optional; set to persist/clear the
#                                     second machine host (e.g. api.callmodel.io)
#   API_CN_DOMAIN                     prod-only optional; set to persist/clear the
#                                     CN machine host (e.g. api-cn.tokenkey.dev).
#                                     Omitting it on a host whose .env lacks the key
#                                     drops that vhost from the rendered Caddyfile.
#   ACME_EMAIL                        optional override when host .env has an
#                                     empty ACME_EMAIL= (console-adopted hosts).
#   PROD_CADDY_ROLE                   app (default) or entry. Entry renders the
#                                     private apps[] pool from the fleet matrix.
#   PROD_FLEET_MATRIX                 prod fleet matrix for entry mode
#                                     (default: deploy/tencent/candidate-usw-20261022.json).
#   STAGE0_SSM_TIMEOUT_SECONDS        SSM poll timeout (default 240)
#   STAGE0_SSM_OUTPUT_DIR             where to drop ssm-params/stdout/stderr
#
# Daily transport: TAT via execute_remote_params.py (TOKENKEY_REMOTE_VIA default).
# Break-glass: TOKENKEY_REMOTE_VIA=ssm.

set -euo pipefail

KIND="${1:-}"
INSTANCE_ID="${2:-${INSTANCE_ID:-}}"
COMMENT="${3:-${SSM_COMMENT:-sync-caddyfile}}"
TIMEOUT_SECONDS="${STAGE0_SSM_TIMEOUT_SECONDS:-240}"
OUTPUT_DIR="${STAGE0_SSM_OUTPUT_DIR:-.}"

HERE="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
REPO_ROOT="$(cd "${HERE}/../.." && pwd)"


case "${KIND}" in
  prod) CADDY_SRC="${REPO_ROOT}/deploy/stage0/Caddyfile" ;;
  *)
    echo "sync_caddyfile_via_ssm: first arg must be 'prod' (got '${KIND}')" >&2
    exit 1
    ;;
esac

if [[ -z "${INSTANCE_ID}" ]]; then
  echo "sync_caddyfile_via_ssm: instance id is required" >&2
  exit 1
fi
if [[ ! -f "${CADDY_SRC}" ]]; then
  echo "sync_caddyfile_via_ssm: missing ${CADDY_SRC}" >&2
  exit 1
fi

CADDY_ROLE="${PROD_CADDY_ROLE:-app}"
case "${CADDY_ROLE}" in
  app|entry) ;;
  *)
    echo "sync_caddyfile_via_ssm: PROD_CADDY_ROLE must be app or entry (got '${CADDY_ROLE}')" >&2
    exit 1
    ;;
esac

FLEET_MATRIX=""
if [[ "${CADDY_ROLE}" == entry ]]; then
  FLEET_MATRIX="${PROD_FLEET_MATRIX:-${REPO_ROOT}/deploy/tencent/candidate-usw-20261022.json}"
  if [[ ! -f "${FLEET_MATRIX}" ]]; then
    echo "sync_caddyfile_via_ssm: missing PROD_FLEET_MATRIX ${FLEET_MATRIX}" >&2
    exit 1
  fi
fi

APPLY_GLOBAL_PROFILE=false
TARGET_GLOBAL_SITE_PHASE=""
TARGET_GLOBAL_SITE_DOMAIN=""
APPLY_API_ALIAS=false
TARGET_API_ALIAS_DOMAIN=""
APPLY_API_CN=false
TARGET_API_CN_DOMAIN=""
APPLY_GLOBAL_APP=false
TARGET_GLOBAL_APP_DOMAIN=""
global_phase_is_set="${GLOBAL_SITE_PHASE+x}"
global_domain_is_set="${GLOBAL_SITE_DOMAIN+x}"
global_app_is_set="${GLOBAL_APP_DOMAIN+x}"
api_alias_is_set="${API_ALIAS_DOMAIN+x}"
api_cn_is_set="${API_CN_DOMAIN+x}"

TARGET_ACME_EMAIL=""
if [[ -n "${ACME_EMAIL+x}" ]]; then
  TARGET_ACME_EMAIL="${ACME_EMAIL}"
  if [[ -z "${TARGET_ACME_EMAIL}" || ! "${TARGET_ACME_EMAIL}" =~ ^[^[:space:]@]+@[^[:space:]@]+\.[^[:space:]@]+$ ]]; then
    echo "sync_caddyfile_via_ssm: ACME_EMAIL must be a non-empty email address" >&2
    exit 1
  fi
fi
if [[ "${KIND}" == prod ]]; then
  if [[ -z "${global_phase_is_set}" && -n "${global_domain_is_set}" ]]; then
    echo "sync_caddyfile_via_ssm: GLOBAL_SITE_DOMAIN requires GLOBAL_SITE_PHASE" >&2
    exit 1
  fi
  if [[ -n "${global_phase_is_set}" ]]; then
    APPLY_GLOBAL_PROFILE=true
    TARGET_GLOBAL_SITE_PHASE="${GLOBAL_SITE_PHASE}"
    case "${TARGET_GLOBAL_SITE_PHASE}" in
      disabled)
        if [[ -n "${GLOBAL_SITE_DOMAIN:-}" ]]; then
          echo "sync_caddyfile_via_ssm: disabled phase must not include GLOBAL_SITE_DOMAIN" >&2
          exit 1
        fi
        ;;
      candidate|live)
        TARGET_GLOBAL_SITE_DOMAIN="${GLOBAL_SITE_DOMAIN:-}"
        if [[ -z "${global_domain_is_set}" || -z "${TARGET_GLOBAL_SITE_DOMAIN}" ]]; then
          echo "sync_caddyfile_via_ssm: GLOBAL_SITE_DOMAIN is required for ${TARGET_GLOBAL_SITE_PHASE}" >&2
          exit 1
        fi
        if [[ ! "${TARGET_GLOBAL_SITE_DOMAIN}" =~ ^([a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?\.)+[a-z]{2,63}$ ]]; then
          echo "sync_caddyfile_via_ssm: GLOBAL_SITE_DOMAIN must be a lowercase DNS hostname" >&2
          exit 1
        fi
        ;;
      *)
        echo "sync_caddyfile_via_ssm: GLOBAL_SITE_PHASE must be disabled, candidate, or live" >&2
        exit 1
        ;;
    esac
  fi
  if [[ -n "${global_app_is_set}" ]]; then
    APPLY_GLOBAL_APP=true
    TARGET_GLOBAL_APP_DOMAIN="${GLOBAL_APP_DOMAIN}"
    if [[ -n "${TARGET_GLOBAL_APP_DOMAIN}" && ! "${TARGET_GLOBAL_APP_DOMAIN}" =~ ^([a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?\.)+[a-z]{2,63}$ ]]; then
      echo "sync_caddyfile_via_ssm: GLOBAL_APP_DOMAIN must be empty or a lowercase DNS hostname" >&2
      exit 1
    fi
  fi
  if [[ -n "${api_alias_is_set}" ]]; then
    APPLY_API_ALIAS=true
    TARGET_API_ALIAS_DOMAIN="${API_ALIAS_DOMAIN}"
    if [[ -n "${TARGET_API_ALIAS_DOMAIN}" && ! "${TARGET_API_ALIAS_DOMAIN}" =~ ^([a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?\.)+[a-z]{2,63}$ ]]; then
      echo "sync_caddyfile_via_ssm: API_ALIAS_DOMAIN must be empty or a lowercase DNS hostname" >&2
      exit 1
    fi
  fi
  if [[ -n "${api_cn_is_set}" ]]; then
    APPLY_API_CN=true
    TARGET_API_CN_DOMAIN="${API_CN_DOMAIN}"
    if [[ -n "${TARGET_API_CN_DOMAIN}" && ! "${TARGET_API_CN_DOMAIN}" =~ ^([a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?\.)+[a-z]{2,63}$ ]]; then
      echo "sync_caddyfile_via_ssm: API_CN_DOMAIN must be empty or a lowercase DNS hostname" >&2
      exit 1
    fi
  fi
fi

# base64 the canonical repo Caddyfile; tr -d '\n' keeps it a single token so it
# embeds cleanly in the SSM command array.
CADDY_B64="$(base64 < "${CADDY_SRC}" | tr -d '\n')"
RENDER_SCRIPT_B64=""
FLEET_MATRIX_B64=""
# Public /privacy /terms HTML is shipped as a gzipped tar via SSM chunks (same
# pattern as deploy_via_ssm_bluegreen.sh) into the existing Caddy data volume.
LEGAL_CHUNKS_JSON='[]'
if [[ "${KIND}" == prod ]]; then
  RENDER_SCRIPT_B64="$(base64 < "${REPO_ROOT}/deploy/stage0/render-prod-caddyfile.sh" | tr -d '\n')"
  if [[ "${CADDY_ROLE}" == entry ]]; then
    FLEET_MATRIX_B64="$(base64 < "${FLEET_MATRIX}" | tr -d '\n')"
  fi
  LEGAL_DIR="${REPO_ROOT}/deploy/stage0/legal-page"
  if [[ -f "${LEGAL_DIR}/privacy.html" && -f "${LEGAL_DIR}/terms.html" ]]; then
    LEGAL_TAR_B64="$(
      COPYFILE_DISABLE=1 tar -C "${LEGAL_DIR}" -czf - privacy.html terms.html shared.css lang.js \
        | base64 | tr -d '\n'
    )"
    LEGAL_CHUNKS_JSON="$(
      printf '%s' "${LEGAL_TAR_B64}" \
        | fold -w 1000 \
        | jq -R -s 'split("\n") | map(select(length > 0))'
    )"
  fi
fi

ssm_region_args=()
if [[ -n "${AWS_REGION:-${AWS_DEFAULT_REGION:-}}" ]]; then
  ssm_region_args=(--region "${AWS_REGION:-${AWS_DEFAULT_REGION}}")
fi

mkdir -p "${OUTPUT_DIR}"
params_file="${OUTPUT_DIR}/ssm-params.json"
stdout_file="${OUTPUT_DIR}/stdout.txt"
stderr_file="${OUTPUT_DIR}/stderr.txt"

jq -n \
  --arg b64 "${CADDY_B64}" \
  --arg render_b64 "${RENDER_SCRIPT_B64}" \
  --arg fleet_matrix_b64 "${FLEET_MATRIX_B64}" \
  --argjson legal_chunks "${LEGAL_CHUNKS_JSON}" \
  --arg kind "${KIND}" \
  --arg caddy_role "${CADDY_ROLE}" \
  --arg apply_global_profile "${APPLY_GLOBAL_PROFILE}" \
  --arg global_site_phase "${TARGET_GLOBAL_SITE_PHASE}" \
  --arg global_site_domain "${TARGET_GLOBAL_SITE_DOMAIN}" \
  --arg apply_global_app "${APPLY_GLOBAL_APP}" \
  --arg global_app_domain "${TARGET_GLOBAL_APP_DOMAIN}" \
  --arg apply_api_alias "${APPLY_API_ALIAS}" \
  --arg api_alias_domain "${TARGET_API_ALIAS_DOMAIN}" \
  --arg apply_api_cn "${APPLY_API_CN}" \
  --arg api_cn_domain "${TARGET_API_CN_DOMAIN}" \
  --arg acme_email "${TARGET_ACME_EMAIL}" '{
          # Hetzner/Ubuntu Hybrid SSM runs AWS-RunShellScript under /bin/sh (dash),
          # which rejects `set -o pipefail`.
  commands: [
    "bash -c " + (
      (
        [
          "set -euo pipefail",
          ("KIND=" + ($kind | @sh)),
          ("CADDY_ROLE=" + ($caddy_role | @sh)),
          ("APPLY_GLOBAL_PROFILE=" + ($apply_global_profile | @sh)),
          ("TARGET_GLOBAL_SITE_PHASE=" + ($global_site_phase | @sh)),
          ("TARGET_GLOBAL_SITE_DOMAIN=" + ($global_site_domain | @sh)),
          ("APPLY_GLOBAL_APP=" + ($apply_global_app | @sh)),
          ("TARGET_GLOBAL_APP_DOMAIN=" + ($global_app_domain | @sh)),
          ("APPLY_API_ALIAS=" + ($apply_api_alias | @sh)),
          ("TARGET_API_ALIAS_DOMAIN=" + ($api_alias_domain | @sh)),
          ("APPLY_API_CN=" + ($apply_api_cn | @sh)),
          ("TARGET_API_CN_DOMAIN=" + ($api_cn_domain | @sh)),
          ("TARGET_ACME_EMAIL=" + ($acme_email | @sh)),
          "CADDY_DIR=/var/lib/tokenkey/caddy",
          "LIVE=$CADDY_DIR/Caddyfile",
          "PROD_FLEET_MATRIX=/tmp/tokenkey-prod-fleet-matrix.json",
          "LEGAL_DIR=$CADDY_DIR/data/legal",
          "ENV_FILE=/var/lib/tokenkey/.env",
          "TS=$(date +%Y%m%d-%H%M%S)",
          "ENV_BACKUP=$ENV_FILE.before-caddy-sync-$TS",
          "# Layout-exception hosts (Tencent USW) bind-mount formal/caddy/ or a",
          "# Caddyfile within it; prefer the inodes the running container maps.",
          "if docker inspect tokenkey-caddy >/dev/null 2>&1; then",
          "  LIVE_FROM_MOUNT=$(docker inspect tokenkey-caddy --format \"{{range .Mounts}}{{if eq .Destination \\\"/etc/caddy/Caddyfile\\\"}}{{.Source}}{{end}}{{end}}\")",
          "  DATA_FROM_MOUNT=$(docker inspect tokenkey-caddy --format \"{{range .Mounts}}{{if eq .Destination \\\"/data\\\"}}{{.Source}}{{end}}{{end}}\")",
          "  if [ -n \"$LIVE_FROM_MOUNT\" ]; then",
          "    if [ -d \"$LIVE_FROM_MOUNT\" ]; then LIVE_FROM_MOUNT=$LIVE_FROM_MOUNT/Caddyfile; fi",
          "    if [ -f \"$LIVE_FROM_MOUNT\" ]; then LIVE=$LIVE_FROM_MOUNT; echo \"live Caddyfile from container mount: $LIVE\"; fi",
          "  fi",
          "  if [ -n \"$DATA_FROM_MOUNT\" ] && [ -d \"$DATA_FROM_MOUNT\" ]; then LEGAL_DIR=$DATA_FROM_MOUNT/legal; echo \"legal dir from container mount: $LEGAL_DIR\"; fi",
          "fi",
          "BACKUP=${LIVE}.before-$TS",
          "echo \"=== sync Caddyfile (kind=$KIND live=$LIVE backup=$BACKUP) ===\"",
          "[ -f \"$LIVE\" ] || { echo \"::error::no live Caddyfile at $LIVE — is this a Stage0 host?\"; exit 1; }",
          "[ -f \"$ENV_FILE\" ] || { echo \"::error::no environment file at $ENV_FILE — is this a Stage0 host?\"; exit 1; }",
          "sudo mkdir -p \"$CADDY_DIR\"",
          "sudo cp -a \"$LIVE\" \"$BACKUP\"",
          "sudo cp -a \"$ENV_FILE\" \"$ENV_BACKUP\"",
          "rollback() { rc=$?; echo \"::warning::sync failed; restoring previous Caddyfile and environment\"; if [ -f \"$ENV_BACKUP\" ]; then sudo cp -a \"$ENV_BACKUP\" \"$ENV_FILE\"; fi; if [ -f \"$BACKUP\" ]; then sudo sh -c \"cat '\''$BACKUP'\'' > '\''$LIVE'\''\"; sudo docker exec tokenkey-caddy caddy reload --config /etc/caddy/Caddyfile --adapter caddyfile 2>&1 | tail -5 || true; fi; exit $rc; }",
          "trap rollback ERR",
          "echo \"=== derive render vars (same set as boot UserData) ===\"",
          "if [ \"$APPLY_GLOBAL_PROFILE\" = true ] || [ \"${APPLY_GLOBAL_APP:-false}\" = true ] || [ \"$APPLY_API_ALIAS\" = true ] || [ \"$APPLY_API_CN\" = true ]; then",
          "  ENV_NEW=$ENV_FILE.new-$TS",
          "  sudo awk -v apply_global=\"$APPLY_GLOBAL_PROFILE\" -v phase=\"$TARGET_GLOBAL_SITE_PHASE\" -v domain=\"$TARGET_GLOBAL_SITE_DOMAIN\" -v apply_global_app=\"${APPLY_GLOBAL_APP:-false}\" -v global_app=\"${TARGET_GLOBAL_APP_DOMAIN:-}\" -v apply_alias=\"$APPLY_API_ALIAS\" -v alias=\"$TARGET_API_ALIAS_DOMAIN\" -v apply_cn=\"$APPLY_API_CN\" -v cn=\"$TARGET_API_CN_DOMAIN\" '\''BEGIN { phase_seen=0; domain_seen=0; global_app_seen=0; alias_seen=0; cn_seen=0 } /^GLOBAL_SITE_PHASE=/ { if (apply_global == \"true\") { print \"GLOBAL_SITE_PHASE=\" phase; phase_seen=1; next } } /^GLOBAL_SITE_DOMAIN=/ { if (apply_global == \"true\") { print \"GLOBAL_SITE_DOMAIN=\" domain; domain_seen=1; next } } /^GLOBAL_APP_DOMAIN=/ { if (apply_global_app == \"true\") { print \"GLOBAL_APP_DOMAIN=\" global_app; global_app_seen=1; next } } /^API_ALIAS_DOMAIN=/ { if (apply_alias == \"true\") { print \"API_ALIAS_DOMAIN=\" alias; alias_seen=1; next } } /^API_CN_DOMAIN=/ { if (apply_cn == \"true\") { print \"API_CN_DOMAIN=\" cn; cn_seen=1; next } } { print } END { if (apply_global == \"true\") { if (!phase_seen) print \"GLOBAL_SITE_PHASE=\" phase; if (!domain_seen) print \"GLOBAL_SITE_DOMAIN=\" domain } if (apply_global_app == \"true\" && !global_app_seen) print \"GLOBAL_APP_DOMAIN=\" global_app; if (apply_alias == \"true\" && !alias_seen) print \"API_ALIAS_DOMAIN=\" alias; if (apply_cn == \"true\" && !cn_seen) print \"API_CN_DOMAIN=\" cn }'\'' \"$ENV_FILE\" | sudo tee \"$ENV_NEW\" >/dev/null",
          "  sudo chown --reference=\"$ENV_FILE\" \"$ENV_NEW\"",
          "  sudo chmod --reference=\"$ENV_FILE\" \"$ENV_NEW\"",
          "  sudo mv \"$ENV_NEW\" \"$ENV_FILE\"",
          "  if [ \"$APPLY_GLOBAL_PROFILE\" = true ]; then echo \"global homepage phase persisted: $TARGET_GLOBAL_SITE_PHASE\"; fi",
          "  if [ \"${APPLY_GLOBAL_APP:-false}\" = true ]; then echo \"global app domain persisted: ${TARGET_GLOBAL_APP_DOMAIN:-<empty>}\"; fi",
          "  if [ \"$APPLY_API_ALIAS\" = true ]; then echo \"api alias persisted: ${TARGET_API_ALIAS_DOMAIN:-<empty>}\"; fi",
          "  if [ \"$APPLY_API_CN\" = true ]; then echo \"api cn persisted: ${TARGET_API_CN_DOMAIN:-<empty>}\"; fi",
          "fi",
          "# API_DOMAIN / ACME_EMAIL are persisted in the host .env at boot.",
          "set -a; . /var/lib/tokenkey/.env; set +a",
          "[ -n \"${API_DOMAIN:-}\" ] || { echo \"::error::API_DOMAIN empty in /var/lib/tokenkey/.env\"; exit 1; }",
          "if [ -n \"$TARGET_ACME_EMAIL\" ]; then ACME_EMAIL=\"$TARGET_ACME_EMAIL\"; fi",
          "if [ -z \"${ACME_EMAIL:-}\" ]; then",
          "  ACME_EMAIL=\"$(sed -n '\''s/^[[:space:]]*email[[:space:]][[:space:]]*\\(.*\\)$/\\1/p'\'' \"$LIVE\" | head -1)\"",
          "fi",
          "[ -n \"${ACME_EMAIL:-}\" ] || { echo \"::error::ACME_EMAIL empty in /var/lib/tokenkey/.env and live Caddyfile\"; exit 1; }",
          "# The override / Caddyfile fallback above assigns after `set -a` ended; export so the",
          "# render subprocess sees it (2026-11-09: an unexported override rendered `email` empty).",
          "export ACME_EMAIL",
          "echo \"render context loaded for kind=$KIND\"",
          ("printf '\''%s'\'' \"" + $b64 + "\" | base64 -d | sudo tee \"$CADDY_DIR/Caddyfile.template\" >/dev/null"),
          "if [ \"$KIND\" = prod ]; then",
          ("  printf '\''%s'\'' \"" + $render_b64 + "\" | base64 -d > /tmp/render-prod-caddyfile.sh"),
          "  if [ \"$CADDY_ROLE\" = entry ]; then",
          ("    printf '\''%s'\'' \"" + $fleet_matrix_b64 + "\" | base64 -d > \"$PROD_FLEET_MATRIX\""),
          "    echo \"entry fleet matrix shipped to $PROD_FLEET_MATRIX\"",
          "  fi",
          "  chmod +x /tmp/render-prod-caddyfile.sh",
          "  site_domain=\"${SITE_DOMAIN:-}\"",
          "  if [ -z \"$site_domain\" ] && case \"$API_DOMAIN\" in api.*) true;; *) false;; esac; then site_domain=\"${API_DOMAIN#api.}\"; fi",
          "  if [ \"$site_domain\" = \"$API_DOMAIN\" ]; then site_domain=; fi",
          "  export SITE_DOMAIN=\"$site_domain\"",
          "  PROD_CADDY_ROLE=\"$CADDY_ROLE\" PROD_FLEET_MATRIX=\"$PROD_FLEET_MATRIX\" bash /tmp/render-prod-caddyfile.sh \"$CADDY_DIR/Caddyfile.template\" \"$CADDY_DIR/Caddyfile.new\"",
          "fi",
          "if [ \"$CADDY_ROLE\" = entry ]; then",
          "  echo \"entry Caddy sync keeps the matrix-weighted upstream pool\"",
          "elif [ -r /var/lib/tokenkey/active-color ]; then ACTIVE_COLOR=\"$(sed -n '\''1p'\'' /var/lib/tokenkey/active-color | tr -d '\''[:space:]'\'')\"; case \"$ACTIVE_COLOR\" in blue|green) UPSTREAM=\"tokenkey-$ACTIVE_COLOR:8080\"; sudo awk -v upstream=\"$UPSTREAM\" '\''/^[[:space:]]*reverse_proxy[[:space:]]+/ && $0 ~ /\\{[[:space:]]*$/ { count += 1; if (count == 1) { match($0, /[^[:space:]]/); indent = RSTART > 1 ? substr($0, 1, RSTART - 1) : \"\"; print indent \"reverse_proxy \" upstream \" {\" } else { print }; next } { print } END { if (count != 1) exit 7 }'\'' \"$CADDY_DIR/Caddyfile.new\" | sudo tee \"$CADDY_DIR/Caddyfile.rewritten\" >/dev/null; sudo mv \"$CADDY_DIR/Caddyfile.rewritten\" \"$CADDY_DIR/Caddyfile.new\"; echo \"blue/green active upstream preserved ($KIND): $UPSTREAM\" ;; *) echo \"::error::invalid active-color for blue/green Caddy sync: ${ACTIVE_COLOR:-<empty>}\"; exit 1 ;; esac; fi",
          "echo === validate rendered config in throwaway caddy container ===",
          "sudo docker run --rm -v \"$CADDY_DIR/Caddyfile.new\":/tmp/Caddyfile:ro caddy:2-alpine caddy validate --config /tmp/Caddyfile --adapter caddyfile"
        ]
        + (
          if ($legal_chunks | length) > 0 then
            [
              "echo === write legal pages into existing Caddy data volume ===",
              "sudo mkdir -p \"$LEGAL_DIR\"",
              "rm -f /tmp/tokenkey-legal.tgz.b64"
            ]
            + ($legal_chunks | map("printf %s " + (. | @sh) + " >> /tmp/tokenkey-legal.tgz.b64"))
            + [
              "base64 -d /tmp/tokenkey-legal.tgz.b64 | sudo tar -xzf - -C \"$LEGAL_DIR\"",
              "rm -f /tmp/tokenkey-legal.tgz.b64",
              "echo \"legal files:\" && ls -1 \"$LEGAL_DIR\""
            ]
          else []
          end
        )
        + [
          "echo \"=== apply IN PLACE (cat-truncate keeps inode the bind-mount maps) ===\"",
          "sudo sh -c \"cat '\''$CADDY_DIR/Caddyfile.new'\'' > '\''$LIVE'\''\"",
          "sudo rm -f \"$CADDY_DIR/Caddyfile.new\"",
          "echo === hot reload caddy ===",
          "sudo docker exec tokenkey-caddy caddy reload --config /etc/caddy/Caddyfile --adapter caddyfile",
          "echo === verify ===",
          "sudo docker inspect tokenkey-caddy --format '\''caddy state={{.State.Status}} running={{.State.Running}}'\''",
          "grep -nE '\''lb_try_duration|handle /privacy|root \\* /data/legal|header Content-Type application/json'\'' \"$LIVE\" || true",
          "if [ \"$CADDY_ROLE\" = entry ]; then grep -q '\''lb_policy weighted_round_robin'\'' \"$LIVE\" || { echo \"::error::entry Caddyfile WRR pool missing after sync\"; exit 1; }; fi",
          "if grep -nE '\''^[[:space:]]*encode[[:space:]]+(zstd[[:space:]]+gzip|gzip[[:space:]]+zstd)[[:space:]]*$'\'' \"$LIVE\"; then echo \"::error::live Caddyfile still has shorthand encode (buffers SSE)\"; exit 1; fi",
          "grep -q '\''header Content-Type application/json'\'' \"$LIVE\" || { echo \"::error::prod encode Content-Type whitelist missing after sync\"; exit 1; }",
          "trap - ERR",
          "echo === sync done ==="
        ]
      ) | join("\n") | @sh
    )
  ]
}' > "${params_file}"

python3 "${HERE}/ssm_wrap_bash_commands.py" "${params_file}"

if [[ -n "${STAGE0_SSM_OUTPUT_DIR:-}" || "${STAGE0_RENDER_ONLY:-}" == "1" ]]; then
  echo "[info] wrote ${params_file} (render-only; no remote)"
  exit 0
fi

export TOKENKEY_REMOTE_VIA="${TOKENKEY_REMOTE_VIA:-tat}"
if ! python3 "${HERE}/execute_remote_params.py" \
  --params-file "${params_file}" \
  --instance-id "${INSTANCE_ID}" \
  --comment "${COMMENT} kind=${KIND}" \
  --stdout-file "${stdout_file}" \
  --stderr-file "${stderr_file}"; then
  echo "::error::remote Caddy sync failed" >&2
  exit 1
fi

echo '--- remote stdout (last 8KB) ---'
tail -c 8192 "${stdout_file}"
echo
echo '--- remote stderr (last 8KB) ---'
tail -c 8192 "${stderr_file}"
echo
