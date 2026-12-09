#!/usr/bin/env python3
"""Contract checks for ops-payment-billing-watch.yml (weekly on GH; alert on host)."""

from __future__ import annotations

import unittest
from pathlib import Path

ROOT = Path(__file__).resolve().parents[2]
WORKFLOW = ROOT / ".github" / "workflows" / "ops-payment-billing-watch.yml"
INSTALL = ROOT / "ops" / "observability" / "install-payment-billing-alert.sh"
RUNNER = ROOT / "ops" / "observability" / "run-payment-billing-alert.sh"


class OpsPaymentBillingWatchWorkflowTest(unittest.TestCase):
    @classmethod
    def setUpClass(cls) -> None:
        cls.text = WORKFLOW.read_text(encoding="utf-8")

    def test_schedule_is_monday_weekly_only(self) -> None:
        self.assertIn('cron: "0 1 * * 1"', self.text)
        self.assertNotIn("17,47 * * * *", self.text)
        self.assertIn("install-payment-billing-alert.sh", self.text)

    def test_dispatch_default_is_weekly(self) -> None:
        self.assertIn('default: "weekly"', self.text)

    def test_uses_shared_feishu_secrets_and_tat(self) -> None:
        self.assertIn("TK_FEISHU_WEBHOOK_URL", self.text)
        self.assertIn("TK_FEISHU_SIGNING_SECRET", self.text)
        self.assertIn("environment: tencent-ops", self.text)
        self.assertIn("TENCENTCLOUD_SECRET_ID", self.text)
        self.assertIn("TENCENTCLOUD_SECRET_KEY", self.text)
        self.assertNotIn("AWS_OIDC_ROLE_ARN", self.text)
        self.assertNotIn("configure-aws-credentials", self.text)
        self.assertNotIn("id-token: write", self.text)

    def test_probe_and_delivery_owners(self) -> None:
        self.assertIn("ops/observability/probe-payment-billing-watch.sh", self.text)
        self.assertIn("ops/observability/payment_billing_watch.py", self.text)
        self.assertIn("run-probe.sh", self.text)
        self.assertIn("--target prod", self.text)
        self.assertIn("--via tat", self.text)
        self.assertIn("--node app-old", self.text)
        self.assertIn("probe_json", self.text)

    def test_dry_run_does_not_require_feishu_when_true(self) -> None:
        self.assertIn('"$DRY_RUN" != "true"', self.text)
        self.assertIn("retention-days: 3", self.text)

    def test_dedupe_state_only_for_alert_modes(self) -> None:
        self.assertIn("payment-billing-watch-state", self.text)
        self.assertIn("steps.mode.outputs.mode == 'alert'", self.text)


class PaymentBillingHostAlertInstallTest(unittest.TestCase):
    def test_installer_and_runner_exist(self) -> None:
        self.assertTrue(INSTALL.is_file())
        self.assertTrue(RUNNER.is_file())

    def test_installer_ships_thirty_minute_timer_and_apply_gate(self) -> None:
        text = INSTALL.read_text(encoding="utf-8")
        self.assertIn("yes-payment-billing-alert", text)
        self.assertIn("tokenkey-payment-billing-alert.timer", text)
        self.assertIn("OnUnitActiveSec=30min", text)
        self.assertIn("run-payment-billing-alert.sh", text)
        self.assertIn("resolve-app-container.sh", text)
        self.assertIn("payment_billing_watch.py", text)

    def test_runner_maps_host_feishu_env_and_alert_mode(self) -> None:
        text = RUNNER.read_text(encoding="utf-8")
        self.assertIn("TOKENKEY_FEISHU_WEBHOOK_URL", text)
        self.assertIn("FEISHU_WEBHOOK_URL", text)
        self.assertIn("--mode alert", text)
        self.assertIn("probe-payment-billing-watch.sh", text)
        self.assertIn("/var/lib/tokenkey/payment-billing-watch", text)


if __name__ == "__main__":
    unittest.main()
