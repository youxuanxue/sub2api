#!/usr/bin/env python3
"""Regression tests for probe-release-control-plane.sh (no network).

curl is replaced on PATH with a stub that answers from a fixture table, so the
probe's URL selection and apex-redirect handling are exercised without touching
production.
"""

from __future__ import annotations

import json
import os
import pathlib
import subprocess
import tempfile
import unittest

HERE = pathlib.Path(__file__).resolve().parent
PROBE = HERE / "probe-release-control-plane.sh"

CURL_STUB = r"""#!/usr/bin/env bash
# Fixture-driven curl stub. Reads FIXTURE_DIR/<sanitized-url>.{code,location}.
set -u
url=""
out=""
hdr=""
prev=""
for a in "$@"; do
  case "$prev" in
    -o) out="$a" ;;
    -D) hdr="$a" ;;
  esac
  case "$a" in
    http*) url="$a" ;;
  esac
  prev="$a"
done
key="$(printf '%s' "$url" | sed 's#[^A-Za-z0-9.]#_#g')"
code="$(cat "$FIXTURE_DIR/$key.code" 2>/dev/null || echo 000)"
loc="$(cat "$FIXTURE_DIR/$key.location" 2>/dev/null || true)"
printf 'FETCH %s\n' "$url" >> "$FIXTURE_DIR/calls.log"
if [ -n "$out" ]; then printf '{}' > "$out"; fi
if [ -n "$hdr" ]; then
  {
    printf 'HTTP/2 %s\r\n' "$code"
    if [ -n "$loc" ]; then printf 'location: %s\r\n' "$loc"; fi
    printf '\r\n'
  } > "$hdr"
fi
printf '\n%s 0.01' "$code"
exit 0
"""


class ProbeReleaseControlPlaneTest(unittest.TestCase):
    def setUp(self) -> None:
        self._tmp = tempfile.TemporaryDirectory()
        self.root = pathlib.Path(self._tmp.name)
        self.bin = self.root / "bin"
        self.bin.mkdir()
        self.fixtures = self.root / "fixtures"
        self.fixtures.mkdir()
        curl = self.bin / "curl"
        curl.write_text(CURL_STUB, encoding="utf-8")
        curl.chmod(0o755)

    def tearDown(self) -> None:
        self._tmp.cleanup()

    def _fixture(self, url: str, code: str, location: str | None = None) -> None:
        key = "".join(c if c.isascii() and (c.isalnum() or c == ".") else "_" for c in url)
        (self.fixtures / f"{key}.code").write_text(code, encoding="utf-8")
        if location is not None:
            (self.fixtures / f"{key}.location").write_text(location, encoding="utf-8")

    def _run(self, args: list[str], env_extra: dict[str, str]) -> subprocess.CompletedProcess[str]:
        env = {k: v for k, v in os.environ.items() if not k.startswith(("PROD_", "TOKENKEY_", "TK_SMOKE_"))}
        env.update(
            PATH=f"{self.bin}:{os.environ['PATH']}",
            FIXTURE_DIR=str(self.fixtures),
            CURL_TIMEOUT_SECONDS="2",
        )
        env.update(env_extra)
        return subprocess.run(
            ["bash", str(PROBE), *args],
            env=env,
            capture_output=True,
            text=True,
            check=False,
        )

    @staticmethod
    def _rows(stdout: str) -> list[dict]:
        return [json.loads(line) for line in stdout.splitlines() if line.startswith("{")]

    def _calls(self) -> list[str]:
        log = self.fixtures / "calls.log"
        return log.read_text(encoding="utf-8").splitlines() if log.exists() else []

    # --- prod (default) keeps the original behaviour -------------------------

    def test_prod_default_probes_api_health_and_apex_settings(self) -> None:
        self._fixture("https://api.tokenkey.dev/health", "200")
        self._fixture("https://tokenkey.dev/api/v1/settings/public", "200")
        proc = self._run([], {"PROD_BASE_URL": "https://api.tokenkey.dev"})
        self.assertEqual(proc.returncode, 0, proc.stderr)
        summary = self._rows(proc.stdout)[-1]
        self.assertEqual(summary["status"], "ok", proc.stdout)
        self.assertIn("FETCH https://tokenkey.dev/api/v1/settings/public", self._calls())

    # --- cn-prod: the bug this fixes ----------------------------------------

    def test_cn_prod_target_uses_public_origin_not_us_west(self) -> None:
        self._fixture("https://api.galaxywaveai.com/health", "200")
        self._fixture("https://galaxywaveai.com/api/v1/settings/public", "301",
                      "https://www.galaxywaveai.com/api/v1/settings/public")
        self._fixture("https://www.galaxywaveai.com/api/v1/settings/public", "200")
        proc = self._run(["--target", "cn-prod"], {})
        self.assertEqual(proc.returncode, 0, proc.stderr)
        calls = self._calls()
        self.assertIn("FETCH https://api.galaxywaveai.com/health", calls)
        self.assertFalse(any("api.tokenkey.dev" in c for c in calls), calls)
        rows = self._rows(proc.stdout)
        self.assertTrue(all(r["target"] == "cn-prod" for r in rows if "target" in r), proc.stdout)

    def test_apex_301_is_followed_to_its_location_and_must_be_200(self) -> None:
        # Regression: apex galaxywaveai.com 301 -> www was reported as fail.
        self._fixture("https://api.galaxywaveai.com/health", "200")
        self._fixture("https://galaxywaveai.com/api/v1/settings/public", "301",
                      "https://www.galaxywaveai.com/api/v1/settings/public")
        self._fixture("https://www.galaxywaveai.com/api/v1/settings/public", "200")
        proc = self._run(["--target", "cn-prod"], {})
        self.assertEqual(proc.returncode, 0, proc.stdout + proc.stderr)
        self.assertEqual(self._rows(proc.stdout)[-1]["status"], "ok")

    def test_apex_redirect_to_non_200_still_fails(self) -> None:
        # The fix must not hide a real failure behind a redirect.
        self._fixture("https://api.galaxywaveai.com/health", "200")
        self._fixture("https://galaxywaveai.com/api/v1/settings/public", "301",
                      "https://www.galaxywaveai.com/api/v1/settings/public")
        self._fixture("https://www.galaxywaveai.com/api/v1/settings/public", "503")
        proc = self._run(["--target", "cn-prod"], {})
        self.assertNotEqual(proc.returncode, 0, proc.stdout)
        self.assertEqual(self._rows(proc.stdout)[-1]["status"], "fail")

    def test_explicit_site_override_wins(self) -> None:
        self._fixture("https://api.galaxywaveai.com/health", "200")
        self._fixture("https://override.example.test/api/v1/settings/public", "200")
        proc = self._run(["--target", "cn-prod"],
                         {"PROD_SITE_BASE_URL": "https://override.example.test"})
        self.assertEqual(proc.returncode, 0, proc.stderr)

    def test_unknown_target_is_rejected(self) -> None:
        proc = self._run(["--target", "bogus"], {})
        self.assertEqual(proc.returncode, 2)
        self.assertEqual(self._calls(), [])


if __name__ == "__main__":
    unittest.main()
