import json
from pathlib import Path
import subprocess
import sys
import tempfile
import unittest

ROOT = Path(__file__).resolve().parents[1]
ADVISORY = "GHSA-mp7h-j8pr-w35w"


class ScopedExceptionTest(unittest.TestCase):
    def test_version_and_advisory_scope(self):
        future = "2099-01-01"
        cases = [
            (ADVISORY, ["11.4.26"], future, 0),
            (ADVISORY, ["11.4.13"], future, 1),
            (ADVISORY, ["11.4.26", "11.4.27"], future, 1),
            (ADVISORY, [], future, 1),
            ("GHSA-other", ["11.4.26"], future, 1),
            (ADVISORY, ["11.4.26"], "2000-01-01", 1),
        ]
        with tempfile.TemporaryDirectory() as tmp:
            audit = Path(tmp) / "audit.json"
            exceptions = Path(tmp) / "exceptions.yml"
            for advisory, versions, expires, expected in cases:
                with self.subTest(advisory=advisory, versions=versions, expires=expires):
                    exceptions.write_text(
                        f"exceptions:\n  - package: vue-i18n\n    advisory: {ADVISORY}\n"
                        f"    severity: high\n    mitigation: test\n    expires_on: {expires}\n"
                        '    package_version: "11.4.26"\n'
                    )
                    audit.write_text(json.dumps({"advisories": {"1": {
                        "module_name": "vue-i18n", "severity": "high", "github_advisory_id": advisory,
                        "findings": [{"version": version} for version in versions],
                    }}}))
                    result = subprocess.run([sys.executable, str(ROOT / "tools/check_pnpm_audit_exceptions.py"),
                                             "--audit", str(audit), "--exceptions", str(exceptions)],
                                            capture_output=True, text=True)
                    self.assertEqual(result.returncode, expected, result.stderr)
