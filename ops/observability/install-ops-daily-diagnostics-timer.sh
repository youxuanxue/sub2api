#!/usr/bin/env bash
# Install ops-control-host daily diagnostics timer (dispatches GH workflow).
# Units: tokenkey-ops-daily-diagnostics.service + .timer
#
# Usage (as root on an ops control host with gh + GH_TOKEN):
#   WATCH_BUNDLE_DIR=/path/to/companions \
#     ./install-ops-daily-diagnostics-timer.sh
#   APPLY=yes-ops-daily-diagnostics WATCH_BUNDLE_DIR=... \
#     ./install-ops-daily-diagnostics-timer.sh
#
# Companions required in WATCH_BUNDLE_DIR:
#   run-ops-daily-diagnostics-cron.sh
#
# Env file (default /var/lib/tokenkey/github-ops.env) must provide GH_TOKEN
# (and optional GH_REPO). This still burns hosted Actions minutes when the
# timer fires; leave APPLY unset / timer disabled to save budget.
set -euo pipefail
export PYTHONDONTWRITEBYTECODE=1

[[ "${EUID:-$(id -u)}" -eq 0 ]] || { echo "need root" >&2; exit 1; }

python3 - <<'PY'
import datetime, hashlib, json, os, pathlib, shutil, subprocess, sys

root = pathlib.Path(os.environ.get("WATCH_BUNDLE_DIR", "/tmp")).resolve()
required = ["run-ops-daily-diagnostics-cron.sh"]
missing = [name for name in required if not (root / name).is_file()]
if missing:
    raise SystemExit("missing companions: " + ", ".join(missing))

env_file = pathlib.Path(
    os.environ.get(
        "TOKENKEY_OPS_DIAGNOSTICS_ENV_FILE",
        "/var/lib/tokenkey/github-ops.env",
    )
)
apply = os.environ.get("APPLY") == "yes-ops-daily-diagnostics"
print(
    json.dumps(
        {
            "bundle_dir": str(root),
            "env_file": str(env_file),
            "apply": apply,
            "companions": required,
            "note": "timer dispatches ops-daily-diagnostics.yml; hosted minutes still bill",
        },
        ensure_ascii=False,
    )
)
if not apply:
    raise SystemExit(0)

if not env_file.is_file() or env_file.stat().st_size == 0:
    raise SystemExit(f"missing github-ops env file: {env_file}")

os.umask(0o077)
bundle_hash = hashlib.sha256()
for name in required:
    bundle_hash.update(name.encode())
    bundle_hash.update((root / name).read_bytes())
base = pathlib.Path("/usr/local/lib/tokenkey/ops-daily-diagnostics") / bundle_hash.hexdigest()[:16]
unit = pathlib.Path("/etc/systemd/system/tokenkey-ops-daily-diagnostics.service")
timer = unit.with_suffix(".timer")
backup = pathlib.Path("/var/backups/tokenkey-ops-daily-diagnostics") / datetime.datetime.now(
    datetime.timezone.utc
).strftime("%Y%m%dT%H%M%S%fZ")
backup.mkdir(parents=True, mode=0o700)
for path in (base, unit, timer):
    if path.exists():
        if path.is_dir():
            shutil.copytree(path, backup / path.name)
        else:
            shutil.copy2(path, backup / path.name)
before = subprocess.run(
    ["systemctl", "show", timer.name, "-p", "ActiveState,UnitFileState"],
    capture_output=True,
    text=True,
)
(backup / "before-state.txt").write_text(before.stdout)

if subprocess.run(["systemctl", "is-active", "--quiet", unit.name]).returncode == 0:
    raise SystemExit("ops-daily-diagnostics busy; retry when idle")

base.mkdir(parents=True, exist_ok=True, mode=0o700)
for name in required:
    dest = base / name
    shutil.copy2(root / name, dest)
    dest.chmod(0o755)

runner = base / "run-ops-daily-diagnostics-cron.sh"
# Dry identity: ensure gh exists; do not actually dispatch without APPLY-time start.
if shutil.which("gh") is None:
    raise SystemExit("gh CLI not on PATH; install before enabling timer")

unit.write_text(
    f"""[Unit]
Description=TokenKey ops daily diagnostics (dispatch GH workflow)
After=network-online.target
Wants=network-online.target

[Service]
Type=oneshot
Environment=TOKENKEY_OPS_DIAGNOSTICS_ENV_FILE={env_file}
Environment=PYTHONDONTWRITEBYTECODE=1
ExecStart={runner}
UMask=0077
TimeoutStartSec=120
Nice=10
CPUQuota=10%
MemoryMax=128M
"""
)
# 02:00 UTC matches the retired GitHub cron '0 2 * * *'
timer.write_text(
    """[Unit]
Description=TokenKey ops daily diagnostics at 02:00 UTC

[Timer]
OnCalendar=*-*-* 02:00:00 UTC
Persistent=true
AccuracySec=5min
Unit=tokenkey-ops-daily-diagnostics.service

[Install]
WantedBy=timers.target
"""
)
unit.chmod(0o644)
timer.chmod(0o644)
subprocess.run(["systemd-analyze", "verify", str(unit), str(timer)], check=True)
subprocess.run(["systemctl", "daemon-reload"], check=True)
subprocess.run(["systemctl", "enable", "--now", timer.name], check=True)
print(
    json.dumps(
        {
            "backup": str(backup),
            "bundle": str(base),
            "installed": True,
            "timer": timer.name,
            "env_file": str(env_file),
        },
        ensure_ascii=False,
    )
)
PY
