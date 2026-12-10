#!/usr/bin/env python3
"""Push one sealed QA hour to node1 over SSH as a single tar stream.

Why a stream rather than per-file copies: QA raw is a many-small-files dataset,
not a bulk-bytes one. Measured 2026-11-03 -- prod holds 207,048 files averaging
37.5 KiB (91% under 64 KiB), cn-prod 107,118 averaging 22.8 KiB. Copying an
hour file-by-file over a mounted remote directory pays several network
round-trips per file; one hour of prod data (3,430 files) measured 28.5 seconds
as a tar stream versus an estimated ~34 minutes file-by-file. The files are
already zstd-compressed, so the stream is deliberately NOT compressed again
(measured 0% gain).

What this module does NOT change: the manifest with a per-file sha256, the
staging directory published by atomic rename, the capacity policy, and the
receipt. Those live in node1_archive.py and remain the source of truth for
whether an hour is safely archived.

The receipt is written locally AFTER the remote side confirms it recomputed the
same manifest digest. Local receipts matter because the production cleanup gate
reads them to decide whether an hour may be deleted; making that read depend on
a live network path would couple log retention to node1 availability.
"""
from __future__ import annotations

import json
import shlex
import subprocess
import sys
import time
from pathlib import Path

# Both production hosts reach node1 through a jump host on the WireGuard
# network; the cloud security group only allows 22/443/8080, so port 22 through
# the jump host is the stable path. Primary and fallback are both verified.
DEFAULT_JUMP = "root@180.76.181.161"
FALLBACK_JUMP = "root@180.76.98.95"
DEFAULT_TARGET = "root@10.10.2.11"
FALLBACK_TARGET = "root@10.10.1.11"
DEFAULT_KEY = Path("/etc/tokenkey/node1-archive.key")
DEFAULT_REMOTE_ROOT = "/storage/tokenkey-archive"
# nice/ionice keep the push behind the live gateway workload, as the approved
# design requires ("低优先级、带宽上限"). The rate limit is applied to the
# stream rather than to ssh so it also bounds local disk reads.
DEFAULT_RATE_KBPS = 20480  # 20 MiB/s; prod measured 4.8 MiB/s in practice
SSH_OPTIONS = (
    "-o", "BatchMode=yes",
    "-o", "StrictHostKeyChecking=accept-new",
    "-o", "ConnectTimeout=15",
    "-o", "ServerAliveInterval=30",
    "-o", "ServerAliveCountMax=3",
)
# Read-only probe timeouts: the remote GNU timeout (+ kill grace) is strictly
# shorter than the local subprocess timeout so node1 always reaps its own probe
# instead of leaking PPID=1 orphan processes under disk or network stalls.
PROBE_CLIENT_TIMEOUT_SECONDS = 120
PROBE_REMOTE_TIMEOUT_SECONDS = 90
PROBE_REMOTE_KILL_AFTER_SECONDS = 10

# Must match ops/backup/node1_storage_policy.QA_CAP_BYTES (6 TiB). When total
# filesystem used bytes are below QA_CAP_BYTES minus headroom, df -B1 alone is
# an O(1) conservative upper bound on QA usage and avoids any directory walk.
QA_CAP_BYTES = 6 * 1024**4
QA_CAP_FAST_HEADROOM_BYTES = 128 * 1024**3
QA_CAP_FAST_THRESHOLD_BYTES = QA_CAP_BYTES - QA_CAP_FAST_HEADROOM_BYTES


class RemoteError(RuntimeError):
    pass


class Node1ConnectivityError(RemoteError):
    """The archive host or its SSH path did not accept a probe."""


class Node1ArchiveError(RemoteError):
    """Node1 answered, but the archive protocol or payload was rejected."""


def ssh_command(key: Path, jump: str, target: str) -> list[str]:
    """ssh argv that routes through the jump host with this key only.

    ``-J`` alone does not reuse ``-i`` for the jump connection, so the proxy is
    spelled out; without this the jump authenticates as the invoking user and
    fails with "Permission denied (publickey)".
    """
    proxy = " ".join([
        "ssh", "-i", shlex.quote(str(key)),
        "-o", "BatchMode=yes", "-o", "StrictHostKeyChecking=accept-new",
        "-o", "ConnectTimeout=15", "-W", "%h:%p", jump,
    ])
    return ["ssh", *SSH_OPTIONS, "-o", f"ProxyCommand={proxy}",
            "-i", str(key), "-o", "IdentitiesOnly=yes", target]


def _remote_script(remote_dir: str) -> str:
    """Unpack into a staging dir, then publish by rename; print a JSON summary.

    The remote side recomputes the manifest digest itself. A stream that
    arrived truncated or reordered produces a different digest, so the caller
    can refuse to write a receipt instead of trusting the exit code.
    """
    quoted = shlex.quote(remote_dir)
    return f"""
set -eu
dir={quoted}
parent=$(dirname "$dir")
mkdir -p "$parent"
staging=$(mktemp -d "$parent/.incoming-XXXXXX")
cleanup() {{ rm -rf "$staging"; }}
trap cleanup EXIT
tar -C "$staging" -xf - --no-same-owner --no-same-permissions
test -f "$staging/manifest.json" || {{ echo '{{"ok":false,"error":"manifest.json missing from stream"}}'; exit 1; }}
files=$(find "$staging" -type f ! -name manifest.json | wc -l)
bytes=$(find "$staging" -type f ! -name manifest.json -printf '%s\\n' | awk '{{t+=$1}} END {{print t+0}}')
digest=$(sha256sum "$staging/manifest.json" | cut -d' ' -f1)
if [ -e "$dir" ]; then
  existing=$(sha256sum "$dir/manifest.json" 2>/dev/null | cut -d' ' -f1 || echo missing)
  if [ "$existing" = "$digest" ]; then
    printf '{{"ok":true,"already_present":true,"manifest_sha256":"%s","file_count":%s,"total_bytes":%s}}\\n' "$digest" "$files" "$bytes"
    exit 0
  fi
  printf '{{"ok":false,"error":"target exists with a different manifest","manifest_sha256":"%s"}}\\n' "$existing"
  exit 1
fi
chmod -R go-rwx "$staging"
mv "$staging" "$dir"
trap - EXIT
printf '{{"ok":true,"already_present":false,"manifest_sha256":"%s","file_count":%s,"total_bytes":%s}}\\n' "$digest" "$files" "$bytes"
"""


def _remote_probe_command(key: Path, jump: str, target: str, shell: str) -> list[str]:
    """Wrap a read-only remote shell in GNU timeout shorter than client timeout."""
    return [
        *ssh_command(key, jump, target),
        "timeout", "-k", f"{PROBE_REMOTE_KILL_AFTER_SECONDS}s",
        f"{PROBE_REMOTE_TIMEOUT_SECONDS}s", shell, "-s",
    ]


def _read_probe(command: list[str], script: str, operation: str) -> subprocess.CompletedProcess:
    """Retry bounded, read-only SSH probes after a jump-host disconnect.

    Both manifest and capacity checks share this policy. A successful reply
    still goes through the caller's validation; malformed data is never a
    reason to retry or to permit a write.
    """
    attempts = 3
    for attempt in range(1, attempts + 1):
        try:
            result = subprocess.run(command, input=script, text=True,
                                    capture_output=True, check=False,
                                    timeout=PROBE_CLIENT_TIMEOUT_SECONDS)
        except subprocess.TimeoutExpired:
            error = f"timed out after {PROBE_CLIENT_TIMEOUT_SECONDS} seconds"
        else:
            if result.returncode == 0:
                return result
            error = (result.stderr or result.stdout).strip()[-600:]
            if not error:
                if result.returncode == 124:
                    error = (
                        f"remote probe timed out after "
                        f"{PROBE_REMOTE_TIMEOUT_SECONDS} seconds (exit 124)"
                    )
                else:
                    error = f"exit status {result.returncode}"
        print(json.dumps({"event": "qa_archive_probe_failed", "operation": operation,
                          "attempt": attempt, "attempts": attempts, "error": error}),
              file=sys.stderr, flush=True)
        if attempt < attempts:
            time.sleep(2 * attempt)
    raise Node1ConnectivityError(
        f"node1 {operation} probe failed after {attempts} attempts: {error}")


def _capacity_script(
    remote_root: str,
    *,
    fast_cap_threshold_bytes: int = QA_CAP_FAST_THRESHOLD_BYTES,
) -> str:
    """Build the O(1)/O(hours) node1 capacity probe script.

    Never walks individual payload blobs under ``qa-raw`` (which grow to
    millions of small files on spinning HDD and caused 120s timeouts + orphan
    ``find`` pileups). Instead:

    1. Fast path O(1): ``df -B1 --output=size,used,avail`` reports total
       filesystem ``used`` bytes. Because ``qa-raw`` resides on that volume,
       ``fs_used`` is a conservative upper bound on ``qa_used_bytes``; while
       ``fs_used < fast_cap_threshold_bytes``, no directory traversal occurs.
    2. Fallback path O(hours): once total filesystem usage approaches the 6 TiB
       QA cap (e.g., due to DB backups sharing the volume), sum ``total_bytes``
       strictly from fixed-depth hour ``manifest.json`` files (v1 and v2
       layouts), reading only the file tail where sorted JSON writes
       ``total_bytes`` and never descending into ``qa_blobs`` or ``qa_dlq``.
    """
    if fast_cap_threshold_bytes < 0:
        raise ValueError("fast_cap_threshold_bytes cannot be negative")
    quoted_root = shlex.quote(remote_root)
    return f"""
set -euo pipefail
root={quoted_root}
cap_fast_threshold={fast_cap_threshold_bytes}
mkdir -p "$root/receipts" "$root/qa-raw"
df_line=$(df -B1 --output=size,used,avail "$root/qa-raw" | tail -1)
read -r total fs_used free <<<"$df_line"
if [ "$fs_used" -lt "$cap_fast_threshold" ]; then
  used="$fs_used"
else
  used=$(python3 - "$root/qa-raw" <<'PY'
import glob, json, os, re, sys

qa_root = sys.argv[1]
patterns = (
    os.path.join(qa_root, "*", "[0-9][0-9][0-9][0-9]", "[0-9][0-9]", "[0-9][0-9]", "[0-9][0-9]", "manifest.json"),
    os.path.join(qa_root, "*", "sources", "*", "[0-9][0-9][0-9][0-9]", "[0-9][0-9]", "[0-9][0-9]", "[0-9][0-9]", "manifest.json"),
)
tail_re = re.compile(rb'"total_bytes"\\s*:\\s*(\\d+)')
total = 0
for pattern in patterns:
    for path in glob.iglob(pattern):
        if os.path.islink(path):
            continue
        try:
            with open(path, "rb") as fh:
                fh.seek(0, os.SEEK_END)
                size = fh.tell()
                fh.seek(max(0, size - 512))
                tail = fh.read()
                bracket = tail.rfind(b"]")
                match = tail_re.search(tail[bracket:]) if bracket != -1 else None
                if match:
                    val = int(match.group(1))
                else:
                    fh.seek(0)
                    val = int(json.load(fh).get("total_bytes", 0))
                if val > 0:
                    total += val
        except (OSError, ValueError, TypeError):
            continue
print(total)
PY
)
fi
printf '{{"total_bytes":%s,"free_bytes":%s,"qa_used_bytes":%s}}\\n' "$total" "$free" "$used"
"""


def remote_capacity(key: Path, jump: str, target: str, remote_root: str) -> dict:
    """Free space and QA usage ON NODE1, not on the sending host.

    The local capacity policy measures the local filesystem, which in remote
    mode is the production disk and says nothing about the archive volume.
    """
    result = _read_probe(_remote_probe_command(key, jump, target, "bash"),
                         _capacity_script(remote_root), "capacity")
    try:
        return json.loads(result.stdout.strip().splitlines()[-1])
    except (ValueError, IndexError) as exc:
        raise Node1ArchiveError(
            f"node1 capacity probe returned no JSON: {result.stdout[-300:]}") from exc


def remote_manifest_digest(key: Path, jump: str, target: str, remote_dir: str) -> str:
    """The sha256 of one published hour's manifest on node1, or "" if absent.

    A local receipt alone is not evidence that the payload reached node1. An
    earlier local-copy run wrote receipts for 2026-11-02 07:00 and 08:00 that
    passed every local check while node1 held nothing for those hours, so the
    cleanup gate blocked them forever and the archive skipped them as already
    done. Reading the digest back is what distinguishes a real archive from a
    receipt that merely claims one.
    """
    script = (
        f'set -eu\n'
        f'd={shlex.quote(remote_dir)}\n'
        f'if [ -f "$d/manifest.json" ]; then\n'
        f'  sha256sum "$d/manifest.json" | cut -d" " -f1\n'
        f'else\n'
        f'  echo ABSENT\n'
        f'fi\n'
    )
    command = _remote_probe_command(key, jump, target, "sh")
    result = _read_probe(command, script, "manifest")
    answer = result.stdout.strip().splitlines()[-1] if result.stdout.strip() else ""
    if answer == "ABSENT":
        return ""
    if len(answer) != 64 or not all(c in "0123456789abcdef" for c in answer):
        raise Node1ArchiveError(f"node1 returned an unusable manifest digest: {answer[:80]!r}")
    return answer


def _is_sigpipe(returncode: int | None) -> bool:
    """True when a local pipeline stage died because the SSH/jump side closed."""
    # 141 = 128 + SIGPIPE; negative -13 is wait-status style SIGPIPE.
    return returncode in (141, -13)


def _raise_push_pipeline_failure(staging: Path, *, sender_rc: int | None,
                                 sender_stderr: str, receiver) -> None:
    """Prefer jump/node1 receiver evidence over an empty local tar SIGPIPE.

    Prod 2026-11-23: SSH/jump closed mid-stream → local tar SIGPIPE with empty
    stderr was raised first as ``tar failed while reading`` and mis-paged as
    gateway_qa_archive_failed. Receiver stderr (or connectivity) is the owner.
    """
    remote_detail = ((receiver.stderr or receiver.stdout or "") if receiver is not None else "")[-600:]
    receiver_failed = receiver is not None and bool(receiver.returncode)
    # Empty stderr alone is ambiguous; only treat as jump flap with SIGPIPE
    # or when the SSH/receiver side also failed (prod 2026-11-23 shape).
    pipe_break = _is_sigpipe(sender_rc) or (
        not (sender_stderr or "").strip() and receiver_failed
    )
    if sender_rc and pipe_break:
        detail = remote_detail.strip() or f"local tar exit {sender_rc} (empty stderr)"
        raise Node1ConnectivityError(
            f"node1 transfer pipe broken while reading {staging}: {detail}"
        )
    if sender_rc:
        raise Node1ArchiveError(f"tar failed while reading {staging}: {sender_stderr[-600:]}")
    if receiver is not None and receiver.returncode:
        raise Node1ArchiveError(
            f"node1 rejected the stream: {remote_detail}"
        )


def push_directory(staging: Path, *, key: Path, jump: str, target: str,
                   remote_dir: str, rate_kbps: int, timeout: int) -> dict:
    """Stream one prepared directory to node1 and return the remote summary.

    The unpack script is passed as a command argument, never on stdin: the
    remote shell and ``tar`` would otherwise both be reading the same pipe,
    and whichever consumed the archive bytes first would win.
    """
    if not staging.is_dir() or staging.is_symlink():
        raise Node1ArchiveError(f"staging directory is not a real directory: {staging}")

    tar = ["nice", "-n", "19", "ionice", "-c3",
           "tar", "-C", str(staging), "-cf", "-", "."]
    remote = [*ssh_command(key, jump, target),
              "bash", "-c", _remote_script(remote_dir)]

    sender = subprocess.Popen(tar, stdout=subprocess.PIPE, stderr=subprocess.PIPE)
    assert sender.stdout is not None
    stages = [sender]
    source = sender.stdout
    # pv is the usual rate limiter. It is not installed on these hosts today,
    # so an unthrottled stream is the fallback rather than a failed archive --
    # nice/ionice still keep the push behind the live workload.
    if rate_kbps > 0 and _has_pv():
        limiter = subprocess.Popen(["pv", "-q", "-L", f"{rate_kbps}k"],
                                   stdin=source, stdout=subprocess.PIPE)
        source.close()
        stages.append(limiter)
        source = limiter.stdout

    receiver = None
    try:
        try:
            receiver = subprocess.run(remote, stdin=source, text=True,
                                      capture_output=True, check=False, timeout=timeout)
        except subprocess.TimeoutExpired as exc:
            # Slow or stuck jump→node1 is an ops/network problem, not gateway QA.
            raise Node1ConnectivityError(
                f"node1 transfer timed out after {timeout} seconds "
                f"(SSH/jump path slow or stuck)"
            ) from exc
    finally:
        if source is not None:
            source.close()
        for stage in stages:
            try:
                stage.wait(timeout=60)
            except subprocess.TimeoutExpired:
                stage.kill()

    sender_stderr = sender.stderr.read().decode(errors="replace") if sender.stderr else ""
    _raise_push_pipeline_failure(
        staging, sender_rc=sender.returncode, sender_stderr=sender_stderr, receiver=receiver,
    )
    try:
        summary = json.loads(receiver.stdout.strip().splitlines()[-1])
    except (ValueError, IndexError) as exc:
        raise Node1ArchiveError(
            f"node1 returned no JSON summary: {receiver.stdout[-300:]}") from exc
    if summary.get("ok") is not True:
        raise Node1ArchiveError(f"node1 reported failure: {summary.get('error', summary)}")
    return summary


def _has_pv() -> bool:
    return subprocess.run(["sh", "-c", "command -v pv"], capture_output=True,
                          check=False).returncode == 0
