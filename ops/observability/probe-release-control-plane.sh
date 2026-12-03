#!/usr/bin/env bash
# probe-release-control-plane.sh — read-only post-release control-plane health.
#
# Checks prod /health (api.* gateway) + /api/v1/settings/public (apex human
# surface after phase 2).
# This mechanizes the tokenkey-stage0-release-rollout follow-up control-plane
# step so operators do not hand-roll jq/curl loops during a release.
#
# Output:
#   - one JSON object per probe on stdout;
#   - a final SUMMARY JSON object with ok/total/failures.
#
# Env:
#   PROD_BASE_URL=https://api.tokenkey.dev  gateway /health (machine path)
#   PROD_BASE_URL_CN optional override for --target cn-prod; default is the
#                    public_origin in deploy/domestic/prod-target.json
#   PROD_SITE_BASE_URL optional; defaults from the gateway base (api.* → apex)
#
# Usage:
#   bash ops/observability/probe-release-control-plane.sh [--target prod|cn-prod]
#
# Target: prod (default, US-West) or cn-prod (Beijing). Every row carries the
# target it was run against, so a cn-prod report is never mistaken for prod.
#
# Apex redirects: settings_public may follow one apex <-> www redirect on the
# same domain (e.g. galaxywaveai.com 301 -> www). The redirect target must
# return 200; any other redirect stays a failure.
#
# Exit:
#   0 when every probe returns HTTP 200; 4 when any probe fails; 2 on bad args.
set -euo pipefail

if [ "${1:-}" = "-h" ] || [ "${1:-}" = "--help" ]; then
  sed -n '2,30p' "$0" | sed 's/^# \{0,1\}//'
  exit 0
fi
TARGET="prod"
while [ "$#" -gt 0 ]; do
  case "$1" in
    --target) TARGET="${2:-}"; shift 2 ;;
    *)
      echo "probe-release-control-plane: unknown arg: $1" >&2
      exit 2
      ;;
  esac
done
case "$TARGET" in
  prod|cn-prod) ;;
  *)
    echo "probe-release-control-plane: --target must be prod or cn-prod, got: $TARGET" >&2
    exit 2
    ;;
esac

REPO_ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/../.." && pwd)"
cd "$REPO_ROOT"

# `run-probe.sh` executes this script from a temporary remote directory and
# uploads declared companions beside it. Resolve the shared helper from that
# directory first, then fall back to the repository path for local execution.
# Keeping the helper as a companion preserves smoke_lib.sh as the single owner
# of the human-facing URL mapping in both execution modes.
PROBE_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
SMOKE_LIB=""
for candidate in \
  "${PROBE_DIR}/smoke_lib.sh" \
  "${REPO_ROOT}/ops/stage0/smoke_lib.sh"; do
  if [ -f "$candidate" ]; then
    SMOKE_LIB="$candidate"
    break
  fi
done
if [ -z "$SMOKE_LIB" ]; then
  echo "probe-release-control-plane: smoke_lib.sh companion not found" >&2
  exit 1
fi
# shellcheck source=../stage0/smoke_lib.sh
source "$SMOKE_LIB"

PROD_BASE_URL="${PROD_BASE_URL:-https://api.tokenkey.dev}"
if [ "$TARGET" = "cn-prod" ]; then
  # cn-prod identity is owned by deploy/domestic/prod-target.json; never reuse
  # the US-West default for a Beijing run.
  PROD_BASE_URL="${PROD_BASE_URL_CN:-$(python3 -c 'import json,sys; print(json.load(open(sys.argv[1]))["public_origin"])' "$REPO_ROOT/deploy/domestic/prod-target.json")}"
fi
PROD_SITE_BASE_URL="${PROD_SITE_BASE_URL:-$(smoke_human_base_url "${PROD_BASE_URL}")}"
CURL_TIMEOUT_SECONDS="${CURL_TIMEOUT_SECONDS:-10}"
INCLUDE_SETTINGS_PUBLIC="${INCLUDE_SETTINGS_PUBLIC:-1}"

case "$CURL_TIMEOUT_SECONDS" in
  ''|*[!0-9]*) echo "probe-release-control-plane: CURL_TIMEOUT_SECONDS must be positive integer" >&2; exit 2 ;;
esac
if [ "$CURL_TIMEOUT_SECONDS" -lt 1 ]; then
  echo "probe-release-control-plane: CURL_TIMEOUT_SECONDS must be >= 1" >&2
  exit 2
fi

declare -a PROBES=()
PROBES+=("${TARGET} health ${PROD_BASE_URL%/}/health")
if [ "$INCLUDE_SETTINGS_PUBLIC" = "1" ]; then
  PROBES+=("${TARGET} settings_public ${PROD_SITE_BASE_URL%/}/api/v1/settings/public")
fi

total=0
ok=0
failures=()

# probe_once URL → sets PROBE_CODE, PROBE_RC, PROBE_TIME, PROBE_BYTES, PROBE_ERR,
# PROBE_LOCATION (the Location header when the response is a redirect).
probe_once() {
  local url="$1" tmp hdr curl_out metrics
  tmp="$(mktemp /tmp/tk-release-health.XXXXXX)"
  hdr="$(mktemp /tmp/tk-release-hdr.XXXXXX)"
  set +e
  curl_out="$(curl -sS --max-time "$CURL_TIMEOUT_SECONDS" -o "$tmp" -D "$hdr" -w '\n%{http_code} %{time_total}' "$url" 2>&1)"
  PROBE_RC=$?
  set -e
  metrics="$(printf '%s\n' "$curl_out" | tail -n 1)"
  PROBE_ERR="$(printf '%s\n' "$curl_out" | sed '$d' | tr '\n' ' ' | sed 's/[[:space:]]*$//')"
  PROBE_CODE="$(printf '%s' "$metrics" | awk '{print $1}')"
  PROBE_TIME="$(printf '%s' "$metrics" | awk '{print $2}')"
  [ -n "$PROBE_CODE" ] || PROBE_CODE=000
  [ -n "$PROBE_TIME" ] || PROBE_TIME=0
  case "$PROBE_CODE" in *[!0-9]*) PROBE_CODE=000 ;; esac
  PROBE_BYTES="$(wc -c < "$tmp" | tr -d ' ')"
  PROBE_LOCATION="$(tr -d '\r' < "$hdr" | awk 'tolower($1)=="location:"{print $2; exit}')"
  rm -f "$tmp" "$hdr"
}

# Apex → www redirects are a real cn-prod topology (galaxywaveai.com 301 →
# www). Follow exactly one redirect, and only to an https URL on the same
# registrable domain, then require 200 there. Anything else stays a failure.
same_site_redirect() {
  local from="$1" to="$2" from_host to_host from_apex to_apex
  from_host="$(printf '%s' "$from" | sed -E 's#^https?://([^/:]+).*#\1#')"
  to_host="$(printf '%s' "$to" | sed -E 's#^https?://([^/:]+).*#\1#')"
  case "$to" in https://*) ;; *) return 1 ;; esac
  [ -n "$from_host" ] && [ -n "$to_host" ] || return 1
  from_apex="${from_host#www.}"
  to_apex="${to_host#www.}"
  # Only apex <-> www.apex of the same domain; never another host or a subdomain.
  [ "$from_apex" = "$to_apex" ] || return 1
  case "$from_host" in api.*) return 1 ;; esac
  case "$to_host" in api.*) return 1 ;; esac
  return 0
}

for spec in "${PROBES[@]}"; do
  target="$(printf '%s' "$spec" | awk '{print $1}')"
  check="$(printf '%s' "$spec" | awk '{print $2}')"
  url="$(printf '%s' "$spec" | awk '{print $3}')"
  probe_once "$url"
  followed=""
  if [ "$check" = "settings_public" ] && [ "$PROBE_RC" -eq 0 ] \
     && { [ "$PROBE_CODE" = "301" ] || [ "$PROBE_CODE" = "302" ] || [ "$PROBE_CODE" = "307" ] || [ "$PROBE_CODE" = "308" ]; } \
     && [ -n "$PROBE_LOCATION" ] && same_site_redirect "$url" "$PROBE_LOCATION"; then
    followed="$PROBE_LOCATION"
    url="$PROBE_LOCATION"
    probe_once "$url"
  fi
  status=fail
  if [ "$PROBE_RC" -eq 0 ] && [ "$PROBE_CODE" = "200" ]; then
    status=ok
    ok=$((ok + 1))
  else
    failures+=("${target}:${check}:${PROBE_CODE}:curl_rc=${PROBE_RC}")
  fi
  total=$((total + 1))
  python3 - "$target" "$check" "$url" "$status" "$PROBE_CODE" "$PROBE_RC" "$PROBE_TIME" "$PROBE_BYTES" "$PROBE_ERR" "$followed" <<'PY'
import json, sys
target, check, url, status, code, curl_rc, time_total, bytes_, curl_error, followed = sys.argv[1:]


def parse_float(value):
    try:
        return float(value)
    except ValueError:
        return 0.0


row = {
    "target": target,
    "check": check,
    "url": url,
    "status": status,
    "http_code": int(code) if code.isdigit() else code,
    "curl_rc": int(curl_rc),
    "time_total": parse_float(time_total) if time_total else 0.0,
    "bytes": int(bytes_) if bytes_.isdigit() else bytes_,
}
if followed:
    row["redirected_to"] = followed
if curl_error:
    row["curl_error"] = curl_error
print(json.dumps(row, sort_keys=True))
PY
done

python3 - "$ok" "$total" "${failures[@]+"${failures[@]}"}" <<'PY'
import json, sys
ok = int(sys.argv[1])
total = int(sys.argv[2])
failures = sys.argv[3:]
print(json.dumps({
    "summary": "control_plane",
    "status": "ok" if ok == total else "fail",
    "ok": ok,
    "total": total,
    "failures": failures,
}, sort_keys=True))
PY

[ "$ok" -eq "$total" ] || exit 4
