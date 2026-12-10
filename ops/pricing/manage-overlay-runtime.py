#!/usr/bin/env python3
"""Publish or audit the protected-main TokenKey pricing registry snapshot.

The historical setting key remains ``tk_pricing_overlay_runtime`` for binary
compatibility, but its value is now a transport envelope for one complete
registry artifact. Runtime never merges this value with another pricing source.

``check`` is read-only. It compares the live envelope with the exact registry
bytes committed at the locally fetched ``origin/main``.

``sync-runtime`` is intentionally stricter: HEAD must equal ``origin/main``, the
working-tree registry must be byte-identical to that commit, and the registry
gate must pass before any production I/O. This makes an unmerged branch or an
arbitrary local file ineligible for global publication.
"""
from __future__ import annotations

import argparse
import base64
import gzip
import hashlib
import io
import json
import os
import re
import shlex
import subprocess
import sys
from dataclasses import dataclass
from pathlib import Path
from typing import NoReturn

REPO_ROOT = Path(__file__).resolve().parents[2]
REGISTRY_RELATIVE_PATH = "backend/internal/service/tk_pricing_overlay.json"
REGISTRY_PATH = REPO_ROOT / REGISTRY_RELATIVE_PATH
REGISTRY_GATE = REPO_ROOT / "scripts" / "checks" / "pricing-overlay.py"
SETTING_KEY = "tk_pricing_overlay_runtime"
SCHEMA_VERSION = 1
MAX_REGISTRY_BYTES = 8 << 20
CAS_MAX_ATTEMPTS = 3
READ_MAX_ATTEMPTS = 3
RUNTIME_CHUNK_BYTES = 12 << 10
MAX_RUNTIME_DOCUMENT_BYTES = 12 << 20
# TAT Content is capped at 64KiB after base64; keep inline publish shells below
# this so large registries stage via chunked host files instead of failing closed.
TAT_SAFE_SHELL_B64 = 48 << 10

# "$TK_PG" / "$TK_REDIS" are exported on the host by the canonical resolver
# preamble (ssm_execution.data_container_preamble) shipped with every remote script.
# Inside $TK_REDIS, auth depends on topology:
#   - data-machine server containers (ops/stage0/dataplane-redis-entrypoint.sh):
#     password lives in read-only /run/requirepass (not in container env).
#   - stage0 compose containers: REDISCLI_AUTH=${REDIS_PASSWORD:-}; unset when
#     empty so unauthenticated Redis does not reject empty AUTH.
#   - data-plane client containers (tokenkey-redis-client): /usr/local/sbin/redis-cli
#     reads /run/tokenkey/redis-password itself.
PSQL = "sudo docker exec -i $TK_PG psql -U tokenkey -d tokenkey -X -A -t -v ON_ERROR_STOP=1"
REDISCLI_CONTAINER_SH = (
    'req="${TK_REDIS_REQUIREPASS_FILE:-/run/requirepass}"; '
    'if [ -s "$req" ]; then '
    'REDISCLI_AUTH="$(cat "$req")"; export REDISCLI_AUTH; '
    'elif [ -z "${REDISCLI_AUTH:-}" ]; then '
    "unset REDISCLI_AUTH; "
    'fi; exec redis-cli --no-auth-warning "$@"'
)
REDISCLI = f"sudo docker exec \"$TK_REDIS\" sh -c '{REDISCLI_CONTAINER_SH}' sh"

_ssm_spec = __import__("importlib.util").util.spec_from_file_location(
    "tk_ssm_execution", REPO_ROOT / "ops" / "stage0" / "ssm_execution.py"
)
_SSM = __import__("importlib.util").util.module_from_spec(_ssm_spec)
assert _ssm_spec and _ssm_spec.loader
_ssm_spec.loader.exec_module(_SSM)

_FULL_GIT_OBJECT = re.compile(r"(?:[0-9a-f]{40}|[0-9a-f]{64})\Z")
_SHA256 = re.compile(r"[0-9a-f]{64}\Z")


def fail(message: str) -> NoReturn:
    print(f"ERROR: {message}", file=sys.stderr)
    raise SystemExit(2)


@dataclass(frozen=True)
class RegistryArtifact:
    source_commit: str
    registry_bytes: bytes

    @property
    def registry_sha256(self) -> str:
        return hashlib.sha256(self.registry_bytes).hexdigest()


@dataclass(frozen=True)
class RuntimeDocument:
    value: dict
    version: str


@dataclass(frozen=True)
class RuntimeInspection:
    state: str
    source_commit: str = ""
    registry_sha256: str = ""
    registry_bytes: bytes = b""
    error: str = ""

    def is_current(self, expected: RegistryArtifact) -> bool:
        return (
            self.state == "valid"
            and self.source_commit == expected.source_commit
            and self.registry_sha256 == expected.registry_sha256
            and self.registry_bytes == expected.registry_bytes
        )

    def is_content_current(self, expected: RegistryArtifact) -> bool:
        return (
            self.state == "valid"
            and self.registry_sha256 == expected.registry_sha256
            and self.registry_bytes == expected.registry_bytes
        )


def _validate_source_commit(source_commit: str) -> None:
    if not isinstance(source_commit, str) or not _FULL_GIT_OBJECT.fullmatch(source_commit):
        raise ValueError("source_commit must be a full lowercase Git object id")


def build_runtime_envelope(registry_bytes: bytes, source_commit: str) -> dict:
    _validate_source_commit(source_commit)
    if not registry_bytes:
        raise ValueError("registry artifact is empty")
    if len(registry_bytes) > MAX_REGISTRY_BYTES:
        raise ValueError(f"registry artifact exceeds {MAX_REGISTRY_BYTES} bytes")
    json.loads(registry_bytes)
    return {
        "_snapshot": {
            "schema_version": SCHEMA_VERSION,
            "source_commit": source_commit,
            "registry_sha256": hashlib.sha256(registry_bytes).hexdigest(),
        },
        "_registry_gzip_base64": base64.b64encode(
            gzip.compress(registry_bytes, mtime=0)
        ).decode("ascii"),
    }


def encode_runtime_envelope(registry_bytes: bytes, source_commit: str) -> bytes:
    envelope = build_runtime_envelope(registry_bytes, source_commit)
    return json.dumps(
        envelope, sort_keys=True, separators=(",", ":"), ensure_ascii=True
    ).encode("utf-8")


def _decompress_registry(encoded: str) -> bytes:
    try:
        compressed = base64.b64decode(encoded, validate=True)
        with gzip.GzipFile(fileobj=io.BytesIO(compressed), mode="rb") as stream:
            registry_bytes = stream.read(MAX_REGISTRY_BYTES + 1)
    except (OSError, ValueError) as exc:
        raise ValueError(f"invalid registry gzip/base64: {exc}") from exc
    if len(registry_bytes) > MAX_REGISTRY_BYTES:
        raise ValueError(f"decompressed registry exceeds {MAX_REGISTRY_BYTES} bytes")
    return registry_bytes


def inspect_runtime_document(runtime: object) -> RuntimeInspection:
    if runtime == {} or runtime is None:
        return RuntimeInspection(state="absent")
    if not isinstance(runtime, dict):
        return RuntimeInspection(state="invalid", error="runtime value must be an object")
    envelope_keys = {"_snapshot", "_registry_gzip_base64"}
    if not envelope_keys.intersection(runtime):
        return RuntimeInspection(state="legacy", error="raw overlay is not a snapshot envelope")
    if set(runtime) != envelope_keys:
        return RuntimeInspection(state="invalid", error="runtime envelope has missing or unknown fields")

    snapshot = runtime.get("_snapshot")
    if not isinstance(snapshot, dict) or set(snapshot) != {
        "schema_version", "source_commit", "registry_sha256"
    }:
        return RuntimeInspection(state="invalid", error="snapshot metadata has missing or unknown fields")
    if snapshot.get("schema_version") != SCHEMA_VERSION:
        return RuntimeInspection(state="invalid", error="unsupported schema_version")

    source_commit = snapshot.get("source_commit")
    digest = snapshot.get("registry_sha256")
    try:
        _validate_source_commit(source_commit)
    except ValueError as exc:
        return RuntimeInspection(state="invalid", error=str(exc))
    if not isinstance(digest, str) or not _SHA256.fullmatch(digest):
        return RuntimeInspection(state="invalid", error="registry_sha256 must be lowercase SHA-256 hex")
    encoded = runtime.get("_registry_gzip_base64")
    if not isinstance(encoded, str) or not encoded:
        return RuntimeInspection(state="invalid", error="registry gzip/base64 must be a non-empty string")
    try:
        registry_bytes = _decompress_registry(encoded)
        json.loads(registry_bytes)
    except (ValueError, json.JSONDecodeError) as exc:
        return RuntimeInspection(state="invalid", error=str(exc))
    actual_digest = hashlib.sha256(registry_bytes).hexdigest()
    if actual_digest != digest:
        return RuntimeInspection(state="invalid", error="registry digest mismatch")
    return RuntimeInspection(
        state="valid",
        source_commit=source_commit,
        registry_sha256=digest,
        registry_bytes=registry_bytes,
    )


def _run_git(args: list[str]) -> bytes:
    try:
        proc = subprocess.run(
            ["git", *args], cwd=REPO_ROOT, check=True, stdout=subprocess.PIPE,
            stderr=subprocess.PIPE,
        )
    except subprocess.CalledProcessError as exc:
        detail = exc.stderr.decode("utf-8", errors="replace").strip()
        fail(f"git {' '.join(args)} failed: {detail}")
    return proc.stdout


def _git_is_ancestor(ancestor: str, descendant: str) -> bool:
    _validate_source_commit(ancestor)
    _validate_source_commit(descendant)
    proc = subprocess.run(
        ["git", "merge-base", "--is-ancestor", ancestor, descendant],
        cwd=REPO_ROOT, stdout=subprocess.PIPE, stderr=subprocess.PIPE,
    )
    if proc.returncode == 0:
        return True
    if proc.returncode == 1:
        return False
    detail = proc.stderr.decode("utf-8", errors="replace").strip()
    fail(f"cannot verify pricing snapshot ancestry {ancestor}..{descendant}: {detail}")


def load_origin_main_artifact(*, require_publishable_checkout: bool) -> RegistryArtifact:
    source_commit = _run_git(["rev-parse", "origin/main^{commit}"]).decode().strip()
    _validate_source_commit(source_commit)
    registry_bytes = _run_git(["show", f"{source_commit}:{REGISTRY_RELATIVE_PATH}"])
    if require_publishable_checkout:
        head = _run_git(["rev-parse", "HEAD^{commit}"]).decode().strip()
        if head != source_commit:
            fail(f"HEAD {head} is not current origin/main {source_commit}")
        try:
            local_bytes = REGISTRY_PATH.read_bytes()
        except OSError as exc:
            fail(f"cannot read working-tree registry: {exc}")
        if local_bytes != registry_bytes:
            fail("working-tree registry is not byte-identical to current origin/main")
    return RegistryArtifact(source_commit=source_commit, registry_bytes=registry_bytes)


def _run_pricing_shell(instance_id: str, shell: str, comment: str) -> str:
    shell_b64 = base64.b64encode(shell.encode("utf-8")).decode("ascii")
    return _SSM.run_shell_b64(instance_id, shell_b64, comment, preamble=_SSM.data_container_preamble(redis=True))


def _read_runtime_metadata(instance_id: str) -> tuple[str, int] | None:
    query = (
        "SELECT COALESCE((SELECT CASE "
        "WHEN value IS NULL OR octet_length(convert_to(value, 'UTF8')) = 0 "
        "THEN 'ROW_INVALID' ELSE 'ROW_PRESENT|' || xmin::text || '|' || "
        "octet_length(convert_to(value, 'UTF8'))::text END "
        f"FROM settings WHERE key='{SETTING_KEY}'), 'ROW_ABSENT');"
    )
    output = _run_pricing_shell(
        instance_id,
        f'{PSQL} -c "{query}"',
        "pricing registry: read runtime snapshot metadata",
    ).strip()
    if output == "ROW_ABSENT":
        return None
    if output == "ROW_INVALID":
        fail("runtime settings row has a null or empty value")
    parts = output.split("|")
    if len(parts) != 3 or parts[0] != "ROW_PRESENT":
        fail(f"runtime settings metadata returned an invalid marker: {output!r}")
    version, raw_total = parts[1:]
    if not version.isdigit():
        fail("runtime settings metadata returned an invalid PostgreSQL xmin")
    if not raw_total.isdigit():
        fail("runtime settings metadata returned an invalid byte length")
    total_bytes = int(raw_total)
    if not 0 < total_bytes <= MAX_RUNTIME_DOCUMENT_BYTES:
        fail(
            "runtime settings document size is outside the supported range: "
            f"{total_bytes} bytes"
        )
    return version, total_bytes


def _read_runtime_chunk(
    instance_id: str, version: str, offset: int, expected_bytes: int
) -> bytes | None:
    if not version.isdigit():
        fail("runtime chunk read requires a PostgreSQL xmin")
    query = (
        "SELECT COALESCE((SELECT 'CHUNK|' || "
        "octet_length(chunk_bytes)::text || '|' || encode(chunk_bytes, 'base64') "
        "FROM (SELECT substring(convert_to(value, 'UTF8') "
        f"FROM {offset} FOR {expected_bytes}) AS chunk_bytes FROM settings "
        f"WHERE key='{SETTING_KEY}' AND xmin='{version}'::xid) AS chunk_row), "
        "'CHUNK_STALE');"
    )
    output = _run_pricing_shell(
        instance_id,
        f'{PSQL} -c "{query}" | tr -d \'\\n\'',
        "pricing registry: read runtime snapshot chunk",
    ).strip()
    if output == "CHUNK_STALE":
        return None
    parts = output.split("|", 2)
    if len(parts) != 3 or parts[0] != "CHUNK":
        fail(f"runtime settings chunk returned an invalid marker: {output!r}")
    if not parts[1].isdigit():
        fail("runtime settings chunk returned an invalid byte length")
    reported_bytes = int(parts[1])
    if reported_bytes != expected_bytes:
        fail(
            "runtime settings chunk length mismatch: "
            f"expected {expected_bytes}, got {reported_bytes}"
        )
    try:
        chunk = base64.b64decode(parts[2], validate=True)
    except ValueError as exc:
        fail(f"runtime settings chunk base64 decode failed: {exc}")
    if len(chunk) != expected_bytes:
        fail(
            "runtime settings decoded chunk length mismatch: "
            f"expected {expected_bytes}, got {len(chunk)}"
        )
    return chunk


def read_runtime_document(instance_id: str) -> RuntimeDocument:
    for attempt in range(1, READ_MAX_ATTEMPTS + 1):
        metadata = _read_runtime_metadata(instance_id)
        if metadata is None:
            return RuntimeDocument(value={}, version="absent")
        version, total_bytes = metadata
        chunks: list[bytes] = []
        stale = False
        for start in range(0, total_bytes, RUNTIME_CHUNK_BYTES):
            expected_bytes = min(RUNTIME_CHUNK_BYTES, total_bytes - start)
            chunk = _read_runtime_chunk(
                instance_id, version, start + 1, expected_bytes
            )
            if chunk is None:
                stale = True
                break
            chunks.append(chunk)
        if stale:
            print(
                f"runtime snapshot changed during read attempt {attempt}; "
                "restarting from metadata."
            )
            continue
        payload = b"".join(chunks)
        if len(payload) != total_bytes:
            fail(
                "runtime settings document length mismatch: "
                f"expected {total_bytes}, got {len(payload)}"
            )
        try:
            value = json.loads(payload.decode("utf-8"))
        except (UnicodeDecodeError, json.JSONDecodeError) as exc:
            fail(f"runtime settings document decode failed: {exc}")
        if not isinstance(value, dict):
            fail("runtime settings value must be a JSON object")
        return RuntimeDocument(value=value, version=version)
    fail(
        f"runtime snapshot changed during {READ_MAX_ATTEMPTS} read attempts; "
        "refusing an inconsistent document"
    )


def _run_registry_gate() -> None:
    result = subprocess.run(
        [sys.executable, str(REGISTRY_GATE), "--path", str(REGISTRY_PATH)],
        cwd=REPO_ROOT,
    )
    if result.returncode != 0:
        fail("pricing registry gate failed; refusing publication")


def _print_inspection(expected: RegistryArtifact, inspection: RuntimeInspection) -> None:
    print(f"protected main: {expected.source_commit}")
    print(f"registry sha256: {expected.registry_sha256}")
    if inspection.is_current(expected):
        print("OK: runtime snapshot is the exact protected-main registry artifact.")
        return
    if inspection.is_content_current(expected):
        print("OK: runtime snapshot has the exact protected-main registry content.")
        print(
            "NOTE: runtime snapshot provenance lag: "
            f"runtime={inspection.source_commit} origin/main={expected.source_commit}."
        )
        return
    if inspection.state == "valid":
        print(
            "DRIFT: runtime snapshot is valid but differs from protected main "
            f"(commit={inspection.source_commit}, sha256={inspection.registry_sha256})."
        )
    else:
        suffix = f": {inspection.error}" if inspection.error else ""
        print(f"DRIFT: runtime snapshot state={inspection.state}{suffix}.")


def _ensure_pricing_data_node() -> None:
    """Pricing settings + redis live on the data machine; pin PROD_SSM_NODE=data.

    Multi-app prod matrices refuse a silent single-app default. Overlay publish
    always mutates the data-plane settings/redis path, so leave an explicit pin
    when the caller did not already choose a fleet node.
    """
    if not (os.environ.get("PROD_SSM_NODE") or "").strip():
        os.environ["PROD_SSM_NODE"] = "data"


def cmd_check(_args: argparse.Namespace) -> int:
    expected = load_origin_main_artifact(require_publishable_checkout=False)
    _ensure_pricing_data_node()
    instance_id = _SSM.resolve_prod_instance()
    inspection = inspect_runtime_document(read_runtime_document(instance_id).value)
    _print_inspection(expected, inspection)
    return 0 if inspection.is_content_current(expected) else 1


def _runtime_cas_mutation(expected_version: str) -> str:
    if expected_version == "absent":
        return (
            "WITH mutation AS (INSERT INTO settings (key, value, updated_at) VALUES "
            f"('{SETTING_KEY}', convert_from(decode('$JSON_B64','base64'),'UTF8'), NOW()) "
            "ON CONFLICT (key) DO NOTHING RETURNING 1) "
            "SELECT CASE WHEN EXISTS (SELECT 1 FROM mutation) "
            "THEN 'CAS_APPLIED' ELSE 'CAS_CONFLICT' END"
        )
    return (
        "WITH mutation AS (UPDATE settings SET "
        "value=convert_from(decode('$JSON_B64','base64'),'UTF8'), "
        f"updated_at=NOW() WHERE key='{SETTING_KEY}' "
        f"AND xmin='{expected_version}'::xid RETURNING 1) "
        "SELECT CASE WHEN EXISTS (SELECT 1 FROM mutation) "
        "THEN 'CAS_APPLIED' ELSE 'CAS_CONFLICT' END"
    )


def _runtime_cas_tail(mutation: str, raw_b64_len: int) -> str:
    return (
        f"test \"${{#JSON_B64}}\" -eq {raw_b64_len}\n"
        f"CAS_RESULT=\"$({PSQL} -c \"{mutation};\")\"\n"
        "case \"$CAS_RESULT\" in\n"
        "  CAS_APPLIED) ;;\n"
        "  CAS_CONFLICT) echo CAS_CONFLICT; exit 0 ;;\n"
        "  *) echo \"ERROR: unexpected runtime CAS result: $CAS_RESULT\" >&2; exit 1 ;;\n"
        "esac\n"
        f"{PSQL} -c \"SELECT key || '|' || length(value)::text || '|' || md5(value) "
        f"FROM settings WHERE key='{SETTING_KEY}';\"\n"
        "echo CAS_APPLIED\n"
        # redis-cli exits 0 on Redis protocol errors (such as NOAUTH) unless
        # output is validated; require a pure integer subscriber count from --raw.
        f"if PUB_OUT=\"$({REDISCLI} --raw PUBLISH settings_updated refresh </dev/null 2>&1)\"; then\n"
        "  PUB_OUT=\"$(printf %s \"$PUB_OUT\" | tr '\\r\\n' '  ' | sed 's/^ *//;s/ *$//')\"\n"
        "  case \"$PUB_OUT\" in\n"
        "    ''|*[!0-9]*) echo \"REDIS_PUBLISH_FAILED|$PUB_OUT\" ;;\n"
        "    *) echo \"REDIS_PUBLISH_OK|$PUB_OUT\" ;;\n"
        "  esac\n"
        "else\n"
        "  PUB_OUT=\"$(printf %s \"$PUB_OUT\" | tr '\\r\\n' '  ' | sed 's/^ *//;s/ *$//')\"\n"
        "  echo \"REDIS_PUBLISH_FAILED|$PUB_OUT\"\n"
        "fi\n"
    )


def _verify_redis_publish_output(lines: list[str]) -> int:
    failed = [
        line.split("|", 1)[1]
        for line in lines
        if line.startswith("REDIS_PUBLISH_FAILED|")
    ]
    if failed:
        detail = "; ".join(msg or "empty reply" for msg in failed)
        fail(
            "runtime CAS applied to Postgres, but Redis PUBLISH settings_updated "
            f"failed (replicas will lag until poll): {detail}"
        )
    noauth = [line for line in lines if "NOAUTH" in line]
    if noauth:
        fail(
            "runtime CAS applied to Postgres, but Redis PUBLISH returned NOAUTH "
            f"(replicas will lag until poll): {noauth[0]!r}"
        )
    ok_counts: list[int] = []
    for line in lines:
        if line.startswith("REDIS_PUBLISH_OK|"):
            raw_count = line.split("|", 1)[1]
            if not raw_count.isdigit():
                fail(
                    "runtime CAS applied to Postgres, but Redis PUBLISH returned "
                    f"invalid subscriber count: {raw_count!r}"
                )
            ok_counts.append(int(raw_count))
    if len(ok_counts) != 1:
        fail(
            "runtime CAS applied to Postgres, but Redis PUBLISH confirmation "
            f"marker was missing or ambiguous: {ok_counts!r}"
        )
    subscribers = ok_counts[0]
    if subscribers == 0:
        print(
            "WARN: redis PUBLISH settings_updated reached 0 subscribers; "
            "replicas will reload on their poll interval",
            file=sys.stderr,
        )
    return subscribers


def _stage_runtime_gzip(instance_id: str, gz_bytes: bytes) -> str:
    """Copy a gzip envelope onto the host in TAT-safe chunks; return the staged path."""
    digest = hashlib.sha256(gz_bytes).hexdigest()
    remote = f"/var/tmp/tk-pricing-registry-{digest[:16]}.gz"
    part = f"{remote}.part"
    _run_pricing_shell(
        instance_id,
        "\n".join(
            [
                "set -euo pipefail",
                f"rm -f {shlex.quote(remote)} {shlex.quote(part)}",
                f": > {shlex.quote(part)}",
                "echo STAGE_INIT_OK",
            ]
        ),
        "pricing registry: init staged publish payload",
    )
    offset = 0
    while offset < len(gz_bytes):
        chunk = gz_bytes[offset : offset + RUNTIME_CHUNK_BYTES]
        chunk_b64 = base64.b64encode(chunk).decode("ascii")
        _run_pricing_shell(
            instance_id,
            "\n".join(
                [
                    "set -euo pipefail",
                    f"printf %s {shlex.quote(chunk_b64)} | base64 -d >> {shlex.quote(part)}",
                    "echo STAGE_CHUNK_OK",
                ]
            ),
            "pricing registry: append staged publish chunk",
        )
        offset += len(chunk)
    output = _run_pricing_shell(
        instance_id,
        "\n".join(
            [
                "set -euo pipefail",
                f"GOT=\"$(sha256sum {shlex.quote(part)} | cut -d' ' -f1)\"",
                f'test "$GOT" = {shlex.quote(digest)}',
                f"mv -f {shlex.quote(part)} {shlex.quote(remote)}",
                "echo STAGE_READY",
            ]
        ),
        "pricing registry: finalize staged publish payload",
    )
    if "STAGE_READY" not in output.splitlines():
        fail(f"staged publish payload finalize failed: {output!r}")
    return remote


def _write_runtime_document(
    instance_id: str, envelope_bytes: bytes, expected_version: str
) -> bool:
    if expected_version != "absent" and not expected_version.isdigit():
        fail("runtime CAS version must be absent or a PostgreSQL xmin")
    gz_bytes = gzip.compress(envelope_bytes, mtime=0)
    gz_b64 = base64.b64encode(gz_bytes).decode("ascii")
    expected_len = len(envelope_bytes.decode("utf-8"))
    expected_md5 = hashlib.md5(envelope_bytes).hexdigest()
    raw_b64_len = len(base64.b64encode(envelope_bytes))
    mutation = _runtime_cas_mutation(expected_version)
    inline_shell = (
        "set -euo pipefail\n"
        f"JSON_B64=\"$(echo {gz_b64} | base64 -d | gunzip | base64 | tr -d '\\n')\"\n"
        + _runtime_cas_tail(mutation, raw_b64_len)
    )
    inline_b64 = base64.b64encode(inline_shell.encode("utf-8")).decode("ascii")
    staged_path = ""
    if len(inline_b64) <= TAT_SAFE_SHELL_B64:
        shell_b64 = inline_b64
    else:
        staged_path = _stage_runtime_gzip(instance_id, gz_bytes)
        staged_shell = (
            "set -euo pipefail\n"
            f"STAGED={shlex.quote(staged_path)}\n"
            'test -f "$STAGED"\n'
            'trap \'rm -f "$STAGED"\' EXIT\n'
            'JSON_B64="$(gzip -dc "$STAGED" | base64 | tr -d \'\\n\')"\n'
            + _runtime_cas_tail(mutation, raw_b64_len)
        )
        shell_b64 = base64.b64encode(staged_shell.encode("utf-8")).decode("ascii")
        if len(shell_b64) > TAT_SAFE_SHELL_B64:
            fail(
                f"staged publish apply shell is {len(shell_b64)} bytes after base64; "
                "refusing oversized TAT command"
            )
    output = _SSM.run_shell_b64(
        instance_id, shell_b64, "pricing registry: publish protected-main snapshot",
        preamble=_SSM.data_container_preamble(redis=True),
    )
    print(output)
    lines = output.splitlines()
    markers = [line for line in lines if line in {"CAS_APPLIED", "CAS_CONFLICT"}]
    if markers == ["CAS_CONFLICT"]:
        return False
    if markers != ["CAS_APPLIED"]:
        fail(f"runtime CAS returned invalid terminal markers: {markers!r}")
    expected_line = f"{SETTING_KEY}|{expected_len}|{expected_md5}"
    if expected_line not in lines:
        fail(f"runtime CAS read-back mismatch; expected {expected_line!r}")
    _verify_redis_publish_output(lines)
    return True


def cmd_sync_runtime(args: argparse.Namespace) -> int:
    expected = load_origin_main_artifact(require_publishable_checkout=True)
    _run_registry_gate()
    envelope_bytes = encode_runtime_envelope(expected.registry_bytes, expected.source_commit)
    if args.dry_run:
        print(
            "DRY-RUN: validated protected-main pricing registry "
            f"commit={expected.source_commit} sha256={expected.registry_sha256}; no production I/O."
        )
        return 0

    _ensure_pricing_data_node()
    instance_id = _SSM.resolve_prod_instance()
    for attempt in range(1, CAS_MAX_ATTEMPTS + 1):
        document = read_runtime_document(instance_id)
        current = inspect_runtime_document(document.value)
        if current.is_current(expected):
            print("runtime snapshot already equals protected main; nothing to publish.")
            return 0

        # A Git revert is a newer descendant and remains publishable. An expected
        # commit behind the active source means the local origin/main ref is stale;
        # fail closed instead of turning a delayed run into rollback.
        if current.state == "valid" and current.source_commit != expected.source_commit:
            if not _git_is_ancestor(current.source_commit, expected.source_commit):
                fail(
                    "refusing pricing snapshot downgrade: active runtime source "
                    f"{current.source_commit} is not an ancestor of expected "
                    f"protected-main source {expected.source_commit}"
                )

        if _write_runtime_document(instance_id, envelope_bytes, document.version):
            break
        print(f"runtime CAS conflict on attempt {attempt}; re-reading current snapshot.")
    else:
        fail(f"runtime CAS conflicted {CAS_MAX_ATTEMPTS} times; refusing stale publication")

    post = inspect_runtime_document(read_runtime_document(instance_id).value)
    if not post.is_current(expected):
        if post.state == "valid" and post.source_commit != expected.source_commit:
            if not _git_is_ancestor(post.source_commit, expected.source_commit):
                fail(
                    "runtime changed after CAS to a source that expected protected main "
                    f"does not descend from: {post.source_commit}"
                )
        fail(
            "publish returned success but exact-byte read-back verification failed: "
            f"state={post.state} error={post.error!r}"
        )
    print(
        "published + verified protected-main pricing registry "
        f"commit={expected.source_commit} sha256={expected.registry_sha256}."
    )
    return 0


def main(argv: list[str] | None = None) -> int:
    parser = argparse.ArgumentParser(description=__doc__)
    sub = parser.add_subparsers(dest="command")
    sub.add_parser("check", help="read-only protected-main versus runtime audit")
    sync = sub.add_parser("sync-runtime", help="publish the protected-main registry envelope")
    sync.add_argument("--dry-run", action="store_true", help="validate without AWS/SSM I/O")
    args = parser.parse_args(argv)
    if args.command == "check":
        return cmd_check(args)
    if args.command == "sync-runtime":
        return cmd_sync_runtime(args)
    parser.print_help()
    return 2


if __name__ == "__main__":
    raise SystemExit(main())
