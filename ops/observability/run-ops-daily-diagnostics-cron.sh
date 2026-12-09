#!/usr/bin/env bash
# Dispatch ops-daily-diagnostics.yml from an ops control host.
# Still consumes GitHub Actions minutes (hosted runners) unless the workflow
# later runs on self-hosted. Prefer leaving the timer disabled when budget is
# tight and relying on host https-watch / archive-check plus manual dispatch.
set -euo pipefail

ENV_FILE="${TOKENKEY_OPS_DIAGNOSTICS_ENV_FILE:-/var/lib/tokenkey/github-ops.env}"
if [[ -f "$ENV_FILE" ]]; then
  # shellcheck disable=SC1090
  set -a
  # shellcheck disable=SC1091
  source "$ENV_FILE"
  set +a
fi

: "${GH_TOKEN:?GH_TOKEN required (set in $ENV_FILE or environment)}"
: "${GH_REPO:?GH_REPO required (e.g. youxuanxue/sub2api in $ENV_FILE)}"

export GH_TOKEN
export GH_REPO

command -v gh >/dev/null 2>&1 || {
  echo "gh CLI required" >&2
  exit 1
}

OPERATION="${TOKENKEY_OPS_DIAGNOSTICS_OPERATION:-diagnostics}"
TARGET_SELECTOR="${TOKENKEY_OPS_DIAGNOSTICS_TARGET:-all}"
DISPATCH_REPAIR="${TOKENKEY_OPS_DIAGNOSTICS_DISPATCH_REPAIR:-true}"
REF="${TOKENKEY_OPS_DIAGNOSTICS_REF:-main}"

args=(
  workflow run ops-daily-diagnostics.yml
  --repo "$GH_REPO"
  --ref "$REF"
  -f "operation=$OPERATION"
  -f "target_selector=$TARGET_SELECTOR"
  -f "diagnostics_dispatch_repair_draft=$DISPATCH_REPAIR"
)

echo "[ops-daily-diagnostics-cron] dispatching ${args[*]}" >&2
gh "${args[@]}"
echo "[ops-daily-diagnostics-cron] dispatched ok" >&2
