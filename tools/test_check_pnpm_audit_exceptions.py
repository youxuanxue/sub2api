import json
import subprocess
import sys
import tempfile
import unittest
from pathlib import Path


class ExactVersionExceptionTest(unittest.TestCase):
    def test_exact_version_requires_every_finding_to_match(self):
        checker = Path(__file__).with_name("check_pnpm_audit_exceptions.py")
        with tempfile.TemporaryDirectory() as tmp:
            audit = Path(tmp) / "audit.json"
            exceptions = Path(tmp) / "exceptions.yml"
            exceptions.write_text(
                "exceptions:\n  - package: example\n    advisory: GHSA-example\n"
                "    severity: high\n    exact_version: 2.0.0\n"
                "    mitigation: Verified upstream fix\n    expires_on: 2099-01-01\n"
            )
            for versions, expected in [
                (["2.0.0"], 0), (["1.0.0"], 1), (["2.0.0", "1.0.0"], 1), ([], 1)
            ]:
                with self.subTest(versions=versions):
                    advisory = {
                        "module_name": "example", "github_advisory_id": "GHSA-example",
                        "severity": "high", "title": "example",
                        "findings": [{"version": v} for v in versions],
                    }
                    audit.write_text(json.dumps({"advisories": {"example": advisory}}))
                    result = subprocess.run(
                        [sys.executable, checker, "--audit", audit, "--exceptions", exceptions],
                        capture_output=True, text=True, check=False,
                    )
                    self.assertEqual(result.returncode, expected, result.stderr)
                    if expected:
                        self.assertIn("Exception version mismatch", result.stderr)
