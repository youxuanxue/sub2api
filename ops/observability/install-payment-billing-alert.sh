#!/usr/bin/env bash
# Install prod on-host payment billing *alert* timer (attack patterns).
# Units: tokenkey-payment-billing-alert.service + tokenkey-payment-billing-alert.timer
# Weekly Feishu report stays on GitHub Actions (ops-payment-billing-watch.yml).
#
# Usage (as root on prod primary app, typically app-old):
#   WATCH_BUNDLE_DIR=/path/to/companions \
#     ./install-payment-billing-alert.sh
#   # dry identity / dry-run only; then:
#   APPLY=yes-payment-billing-alert WATCH_BUNDLE_DIR=... \
#     ./install-payment-billing-alert.sh
#
# Companions (basename) required in WATCH_BUNDLE_DIR:
#   install-payment-billing-alert.sh (optional), run-payment-billing-alert.sh,
#   payment_billing_watch.py, feishu_delivery.py, probe_json.py,
#   probe-payment-billing-watch.sh, resolve-app-container.sh
set -euo pipefail
export PYTHONDONTWRITEBYTECODE=1

[[ "${EUID:-$(id -u)}" -eq 0 ]] || { echo "need root" >&2; exit 1; }

python3 - <<'PY'
import datetime, hashlib, json, os, pathlib, shutil, subprocess, sys

root = pathlib.Path(os.environ.get("WATCH_BUNDLE_DIR", "/tmp")).resolve()
required = [
    "run-payment-billing-alert.sh",
    "payment_billing_watch.py",
    "feishu_delivery.py",
    "probe_json.py",
    "probe-payment-billing-watch.sh",
    "resolve-app-container.sh",
]
missing = [name for name in required if not (root / name).is_file()]
if missing:
    raise SystemExit("missing companions: " + ", ".join(missing))

env_file = pathlib.Path(
    os.environ.get("TOKENKEY_PAYMENT_BILLING_ENV_FILE", "/var/lib/tokenkey/.env")
)
apply = os.environ.get("APPLY") == "yes-payment-billing-alert"
print(
    json.dumps(
        {
            "bundle_dir": str(root),
            "env_file": str(env_file),
            "apply": apply,
            "companions": required,
        },
        ensure_ascii=False,
    )
)
if not apply:
    raise SystemExit(0)

if not env_file.is_file() or env_file.stat().st_size == 0:
    raise SystemExit(f"missing Feishu env file: {env_file}")

os.umask(0o077)
bundle_hash = hashlib.sha256()
for name in required:
    bundle_hash.update(name.encode())
    bundle_hash.update((root / name).read_bytes())
base = pathlib.Path("/usr/local/lib/tokenkey/payment-billing-watch") / bundle_hash.hexdigest()[:16]
unit = pathlib.Path("/etc/systemd/system/tokenkey-payment-billing-alert.service")
timer = unit.with_suffix(".timer")
state = pathlib.Path("/var/lib/tokenkey/payment-billing-watch")
backup = pathlib.Path("/var/backups/tokenkey-payment-billing-watch") / datetime.datetime.now(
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
    raise SystemExit("payment billing alert busy; retry when idle")

base.mkdir(parents=True, exist_ok=True, mode=0o700)
for name in required:
    dest = base / name
    shutil.copy2(root / name, dest)
    if name.endswith(".sh"):
        dest.chmod(0o755)
state.mkdir(parents=True, exist_ok=True, mode=0o700)

runner = base / "run-payment-billing-alert.sh"
env = {
    **os.environ,
    "TOKENKEY_PAYMENT_BILLING_BUNDLE": str(base),
    "TOKENKEY_PAYMENT_BILLING_STATE": str(state),
    "TOKENKEY_PAYMENT_BILLING_ENV_FILE": str(env_file),
    "TOKENKEY_PAYMENT_BILLING_DRY_RUN": "true",
    "PYTHONDONTWRITEBYTECODE": "1",
}
check = subprocess.run([str(runner)], env=env, capture_output=True, text=True)
if check.returncode:
    sys.stderr.write(check.stderr or check.stdout or "dry-run failed\n")
    raise SystemExit("dry-run failed; timer not enabled")

unit.write_text(
    f"""[Unit]
Description=TokenKey prod payment billing attack-pattern alert
After=network-online.target docker.service
Wants=network-online.target

[Service]
Type=oneshot
Environment=TOKENKEY_PAYMENT_BILLING_BUNDLE={base}
Environment=TOKENKEY_PAYMENT_BILLING_STATE={state}
Environment=TOKENKEY_PAYMENT_BILLING_ENV_FILE={env_file}
Environment=PYTHONDONTWRITEBYTECODE=1
ExecStart={runner}
UMask=0077
TimeoutStartSec=120
Nice=10
CPUQuota=15%
MemoryMax=256M
"""
)
timer.write_text(
    """[Unit]
Description=TokenKey prod payment billing alert every 30 minutes

[Timer]
OnBootSec=3min
OnUnitActiveSec=30min
AccuracySec=1min
Persistent=true
Unit=tokenkey-payment-billing-alert.service

[Install]
WantedBy=timers.target
"""
)
unit.chmod(0o644)
timer.chmod(0o644)
subprocess.run(["systemd-analyze", "verify", str(unit), str(timer)], check=True)
subprocess.run(["systemctl", "daemon-reload"], check=True)
subprocess.run(["systemctl", "enable", "--now", timer.name], check=True)
subprocess.run(["systemctl", "start", unit.name], check=True)
print(
    json.dumps(
        {
            "backup": str(backup),
            "bundle": str(base),
            "installed": True,
            "timer": timer.name,
        },
        ensure_ascii=False,
    )
)
PY
