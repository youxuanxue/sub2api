#!/usr/bin/env python3
"""Tests for ops/observability/run-probe.sh without live AWS calls.

Argument validation runs directly. Polling tests replace aws/date/sleep on PATH
to cover the SSM lifecycle deterministically; UCloud tests replace ssh to cover
the domestic transport without a live connection. Live delivery remains an
operator integration check.

stdlib-only.
"""
from __future__ import annotations

import base64
import gzip
import hashlib
import json
import os
import pathlib
import re
import shlex
import subprocess
import tempfile
import textwrap
import unittest

_SCRIPT = pathlib.Path(__file__).resolve().parent / "run-probe.sh"


def _run(
    *args: str, env: dict[str, str] | None = None
) -> subprocess.CompletedProcess[str]:
    argv = list(args)
    # Legacy SSM transport tests stub aws(1). TAT default is covered by
    # test_run_probe_remote.py; inject --via ssm unless the caller opts in.
    if (
        "--via" not in argv
        and "--help" not in argv
        and "-h" not in argv
        and "--describe-script" not in argv
        and "--target" in argv
    ):
        argv = ["--via", "ssm", *argv]
    return subprocess.run(
        ["bash", str(_SCRIPT), *argv],
        capture_output=True,
        text=True,
        check=False,
        env=env,
    )


class RunProbeValidationTest(unittest.TestCase):
    def test_help_exits_zero(self) -> None:
        proc = _run("--help")
        self.assertEqual(proc.returncode, 0)
        self.assertIn("run-probe.sh", proc.stdout)
        self.assertIn("--target", proc.stdout)

    def test_missing_required_args(self) -> None:
        proc = _run()
        self.assertEqual(proc.returncode, 1)
        self.assertIn("--target and --script are required", proc.stderr)

    def test_node_and_all_apps_are_mutual_exclusive(self) -> None:
        existing = pathlib.Path(__file__).resolve().parent / "probe-caps.sh"
        proc = _run(
            "--target", "prod", "--script", str(existing),
            "--node", "app-old", "--all-apps",
        )
        self.assertEqual(proc.returncode, 1)
        self.assertIn("mutually exclusive", proc.stderr)

    def test_bare_cn_prod_fanout_lists_both_apps_with_ssm(self) -> None:
        # 2026-11-17: app-b carries Hybrid SSM; bare cn-prod must fan out, not
        # fail-closed for a missing id. Delivery may still exit non-zero without
        # live AWS; this check only asserts the fan-out gate ran for both apps.
        existing = pathlib.Path(__file__).resolve().parent / "probe-caps.sh"
        proc = _run("--target", "cn-prod", "--script", str(existing), "--all-apps")
        self.assertIn("fan-out site=cn-prod node=app-a", proc.stderr)
        self.assertIn("fan-out site=cn-prod node=app-b", proc.stderr)
        self.assertNotIn("has no ssm_instance_id", proc.stderr)

    def test_unknown_arg_rejected(self) -> None:
        proc = _run("--bogus")
        self.assertEqual(proc.returncode, 1)
        self.assertIn("unknown arg", proc.stderr)

    def test_script_must_exist(self) -> None:
        proc = _run("--target", "prod", "--script", "/nonexistent/probe.sh")
        self.assertEqual(proc.returncode, 1)
        self.assertIn("script not found", proc.stderr)

    def test_invalid_target_shape(self) -> None:
        # Need an existing script to pass the prior check
        existing = pathlib.Path(__file__).resolve().parent / "probe-caps.sh"
        proc = _run("--target", "weird", "--script", str(existing))
        self.assertEqual(proc.returncode, 1)
        self.assertIn("--target must be", proc.stderr)

    def test_timeout_must_match_aws_range(self) -> None:
        existing = pathlib.Path(__file__).resolve().parent / "probe-caps.sh"
        for value in ("not-a-number", "29", "2592001"):
            with self.subTest(value=value):
                proc = _run(
                    "--target",
                    "prod",
                    "--script",
                    str(existing),
                    "--timeout-seconds",
                    value,
                )
                self.assertEqual(proc.returncode, 1)
                self.assertIn("integer from 30 to 2592000", proc.stderr)

    def test_registered_probe_contract_is_machine_readable(self) -> None:
        probe = pathlib.Path(__file__).resolve().parents[1] / "stage0" / "probe_direct_upstream_model.sh"
        proc = _run("--script", str(probe), "--describe-script")
        self.assertEqual(proc.returncode, 0, proc.stderr)
        self.assertIn("probe_openai_upstream_model.sh", proc.stdout)
        self.assertIn('"upstream_auth_rejected"', proc.stdout)

        contract_path = pathlib.Path(__file__).resolve().parent / "probe-contracts.json"
        contracts = json.loads(contract_path.read_text(encoding="utf-8"))
        repo = pathlib.Path(__file__).resolve().parents[2]
        for script, contract in contracts.items():
            with self.subTest(script=script):
                matches = list((repo / "ops").rglob(script))
                self.assertTrue(
                    matches,
                    f"contract key {script!r} has no matching script under ops/",
                )
                self.assertTrue(contract["verdicts"])
                for companion in contract["companions"]:
                    self.assertTrue((repo / companion).is_file(), companion)

    def test_kiro_upstream_models_contract_ships_cli_identity_and_catalog_verdicts(self) -> None:
        contract_path = pathlib.Path(__file__).resolve().parent / "probe-contracts.json"
        contract = json.loads(contract_path.read_text(encoding="utf-8"))["probe_kiro_upstream_models.sh"]
        self.assertIn("deploy/stage0/tk_canonical_kiro_cli.json", contract["companions"])
        for verdict in (
            "catalog_snapshot",
            "catalog_unavailable",
            "servable",
            "inconclusive_transport",
            "upstream_rejected",
            "setup_error",
        ):
            self.assertIn(verdict, contract["verdicts"])

        probe = pathlib.Path(__file__).resolve().parents[1] / "stage0" / "probe_kiro_upstream_models.sh"
        proc = _run("--script", str(probe), "--describe-script")
        self.assertEqual(proc.returncode, 0, proc.stderr)
        self.assertIn("tk_canonical_kiro_cli.json", proc.stdout)
        self.assertIn('"catalog_snapshot"', proc.stdout)
        self.assertIn('"catalog_unavailable"', proc.stdout)

        with tempfile.TemporaryDirectory() as tmp:
            root = pathlib.Path(tmp)
            probe_py = root / "probe_runtime_gateway.py"
            constants = root / "constants.go"
            missing_profile = root / "missing-kiro-cli.json"
            probe_py.write_text("# test companion\n", encoding="utf-8")
            constants.write_text("package kiro\n", encoding="utf-8")
            env = {
                **os.environ,
                "ACCOUNT_ID": "1",
                "KIRO_PROBE_PY": str(probe_py),
                "KIRO_CONSTANTS_GO": str(constants),
                "TOKENKEY_KIRO_CLI_PROFILE": str(missing_profile),
            }
            missing = subprocess.run(
                ["bash", str(probe)],
                capture_output=True,
                text=True,
                env=env,
                check=False,
            )
        self.assertEqual(missing.returncode, 0, missing.stderr)
        payload = json.loads(missing.stdout.strip().splitlines()[-1])
        self.assertEqual(payload["verdict"], "setup_error")
        self.assertIn("tk_canonical_kiro_cli.json", payload["error"])

    def test_unknown_probe_contract_is_rejected_for_describe(self) -> None:
        existing = pathlib.Path(__file__).resolve().parent / "probe-caps.sh"
        proc = _run("--script", str(existing), "--describe-script")
        self.assertEqual(proc.returncode, 1)
        self.assertIn("no registered contract", proc.stderr)


class RunProbeUCloudTest(unittest.TestCase):
    def setUp(self) -> None:
        self.temporary = tempfile.TemporaryDirectory()
        self.root = pathlib.Path(self.temporary.name)
        self.bin_dir = self.root / "bin"
        self.bin_dir.mkdir()
        self.key = self.root / "cn-prod-ssh"
        self.key.write_text("test-key\n", encoding="utf-8")

    def tearDown(self) -> None:
        self.temporary.cleanup()

    def _write_executable(self, name: str, content: str) -> None:
        path = self.bin_dir / name
        path.write_text(content, encoding="utf-8")
        path.chmod(0o755)

    def _run_ssh(self, body: str) -> subprocess.CompletedProcess[str]:
        self._write_executable(
            "ssh",
            "#!/usr/bin/env bash\n"
            "cat >/dev/null\n"
            + body,
        )
        env = os.environ.copy()
        env.update(
            {
                "PATH": f"{self.bin_dir}{os.pathsep}{env['PATH']}",
                "UCLOUD_SSH_KEY": str(self.key),
                "UCLOUD_SSH_HOST": "cn.example",
                "UCLOUD_SSH_STRICT_HOST_KEY_CHECKING": "no",
                "UCLOUD_SSH_KNOWN_HOSTS": "",
                "UCLOUD_SSM_INSTANCE_ID": "",
                # Legacy SSH recovery path: skip multi-app fan-out.
                "RUN_PROBE_SINGLE_NODE": "1",
            }
        )
        probe = pathlib.Path(__file__).resolve().parent / "probe-caps.sh"
        return _run(
            "--target",
            "cn-prod",
            "--script",
            str(probe),
            "--expected-instance-id",
            "lhins-6qmb3fd6",
            env=env,
        )

    def test_cn_prod_runs_probe_over_ssh_and_returns_stdout(self) -> None:
        proc = self._run_ssh("printf 'ucloud-result\\n'\n")
        self.assertEqual(proc.returncode, 0, proc.stderr)
        self.assertEqual(proc.stdout, "ucloud-result\n")
        self.assertIn("resolved target=cn-prod host=cn.example", proc.stderr)
        self.assertIn("status=Success", proc.stderr)

    def test_cn_prod_ssh_transport_failure_has_no_partial_result(self) -> None:
        proc = self._run_ssh("printf 'partial\\n'\nexit 255\n")
        self.assertEqual(proc.returncode, 2)
        self.assertEqual(proc.stdout, "")
        self.assertIn("UCloud SSH transport failed", proc.stderr)

    def test_cn_prod_compressed_output_is_decoded_and_verified(self) -> None:
        data = b"ucloud-compressed\\n"
        frame = "TK_PROBE_GZIP_V1 {} {} {}".format(
            len(data),
            hashlib.sha256(data).hexdigest(),
            base64.b64encode(gzip.compress(data, mtime=0)).decode("ascii"),
        )
        self._write_executable(
            "ssh",
            "#!/usr/bin/env bash\ncat >/dev/null\nprintf '%s\\n' "
            + shlex.quote(frame)
            + "\n",
        )
        env = os.environ.copy()
        env.update(
            {
                "PATH": f"{self.bin_dir}{os.pathsep}{env['PATH']}",
                "UCLOUD_SSH_KEY": str(self.key),
                "UCLOUD_SSH_HOST": "cn.example",
                "UCLOUD_SSH_STRICT_HOST_KEY_CHECKING": "no",
                "UCLOUD_SSH_KNOWN_HOSTS": "",
                "UCLOUD_SSM_INSTANCE_ID": "",
                "RUN_PROBE_SINGLE_NODE": "1",
            }
        )
        probe = pathlib.Path(__file__).resolve().parent / "probe-caps.sh"
        proc = _run(
            "--target",
            "cn-prod",
            "--script",
            str(probe),
            "--compressed-output",
            env=env,
        )
        self.assertEqual(proc.returncode, 0, proc.stderr)
        self.assertEqual(proc.stdout, data.decode())


class RunProbeUCloudSSMTest(unittest.TestCase):
    def setUp(self) -> None:
        self.temporary = tempfile.TemporaryDirectory()
        self.root = pathlib.Path(self.temporary.name)
        self.bin_dir = self.root / "bin"
        self.bin_dir.mkdir()
        self._write_executable(
            "aws",
            textwrap.dedent(
                """\
                #!/usr/bin/env bash
                set -euo pipefail
                args="$*"
                if [[ "$args" == *"describe-instance-information"* ]]; then
                  name="${SSM_FIXTURE_NAME:-cn-prod}"
                  if [[ "$args" == *"OFFLINE"* ]]; then
                    printf '%s\\n' "{\\"InstanceInformationList\\":[{\\"PingStatus\\":\\"ConnectionLost\\",\\"Name\\":\\"$name\\",\\"PlatformType\\":\\"Linux\\"}]}"
                  else
                    printf '%s\\n' "{\\"InstanceInformationList\\":[{\\"PingStatus\\":\\"Online\\",\\"Name\\":\\"$name\\",\\"PlatformType\\":\\"Linux\\"}]}"
                  fi
                elif [[ "$args" == *"send-command"* ]]; then
                  printf '%s\\n' 'command-ucloud-test'
                elif [[ "$args" == *"get-command-invocation"* ]]; then
                  printf '%s\\n' '{"Status":"Success","StandardOutputContent":"ucloud-ssm-result\\n","StandardErrorContent":""}'
                else
                  echo "unexpected fake aws call: $args" >&2
                  exit 1
                fi
                """
            ),
        )

    def tearDown(self) -> None:
        self.temporary.cleanup()

    def _write_executable(self, name: str, content: str) -> None:
        path = self.bin_dir / name
        path.write_text(content, encoding="utf-8")
        path.chmod(0o755)

    def _run_ssm(
        self,
        expected_instance_id: str = "lhins-6qmb3fd6",
        ssm_name: str = "cn-prod",
    ) -> subprocess.CompletedProcess[str]:
        env = os.environ.copy()
        env.update(
            {
                "PATH": f"{self.bin_dir}{os.pathsep}{env['PATH']}",
                "UCLOUD_SSM_INSTANCE_ID": "mi-0123456789abcdef0",
                "UCLOUD_SSM_REGION": "eu-west-2",
                "SSM_FIXTURE_NAME": ssm_name,
                # Legacy manifest SSM path (pre-fan-out single host).
                "RUN_PROBE_SINGLE_NODE": "1",
            }
        )
        probe = pathlib.Path(__file__).resolve().parent / "probe-caps.sh"
        return _run(
            "--target",
            "cn-prod",
            "--script",
            str(probe),
            "--expected-instance-id",
            expected_instance_id,
            env=env,
        )

    def test_cn_prod_prefers_ssm_hybrid_and_returns_stdout(self) -> None:
        proc = self._run_ssm()
        self.assertEqual(proc.returncode, 0, proc.stderr)
        self.assertEqual(proc.stdout, "ucloud-ssm-result\n")
        self.assertIn("resolved target=cn-prod ssm_region=eu-west-2", proc.stderr)
        self.assertIn("instance_id=mi-0123456789abcdef0", proc.stderr)

    def test_cn_prod_expected_ucloud_instance_mismatch_stops_before_ssm(self) -> None:
        proc = self._run_ssm("uhost-other")
        self.assertEqual(proc.returncode, 1)
        self.assertIn("cn-prod instance does not match --expected-instance-id", proc.stderr)

    def test_cn_prod_accepts_registered_beijing_ssm_name(self) -> None:
        proc = self._run_ssm(ssm_name="tokenkey-cn-prod")
        self.assertEqual(proc.returncode, 0, proc.stderr)
        self.assertEqual(proc.stdout, "ucloud-ssm-result\n")

    def test_cn_prod_rejects_other_ssm_name_before_send(self) -> None:
        proc = self._run_ssm(ssm_name="other-host")
        self.assertEqual(proc.returncode, 2)
        self.assertIn("cn-prod SSM identity is not ready", proc.stderr)
        self.assertNotIn("send-command", proc.stderr + proc.stdout)


class RunProbeDataMachineTest(unittest.TestCase):
    """prod-data / cn-prod-data resolve the data machine from the site matrix."""

    WANT = {
        "prod-data": ("mi-044ba9da6453c1557", "tokenkey-usw-data"),
        "cn-prod-data": ("mi-084a456b3dee71bb4", "tokenkey-cn-data"),
    }

    def setUp(self) -> None:
        self.temporary = tempfile.TemporaryDirectory()
        self.root = pathlib.Path(self.temporary.name)
        self.bin_dir = self.root / "bin"
        self.bin_dir.mkdir()
        self.log = self.root / "aws-calls"
        aws = self.bin_dir / "aws"
        aws.write_text(textwrap.dedent(
            f"""\
            #!/usr/bin/env bash
            set -euo pipefail
            args="$*"
            echo "$args" >> "{self.log}"
            if [[ "$args" == *"describe-instance-information"* ]]; then
              printf '%s\\n' "{{\\"InstanceInformationList\\":[{{\\"PingStatus\\":\\"Online\\",\\"Name\\":\\"$SSM_FIXTURE_NAME\\",\\"PlatformType\\":\\"Linux\\"}}]}}"
            elif [[ "$args" == *"send-command"* ]]; then
              printf '%s\\n' 'command-data-test'
            elif [[ "$args" == *"get-command-invocation"* ]]; then
              printf '%s\\n' '{{"Status":"Success","StandardOutputContent":"data-machine-result\\n","StandardErrorContent":""}}'
            else
              echo "unexpected fake aws call: $args" >&2
              exit 1
            fi
            """))
        aws.chmod(0o755)

    def tearDown(self) -> None:
        self.temporary.cleanup()

    def _run(self, target: str, ssm_name: str, *extra: str) -> subprocess.CompletedProcess[str]:
        env = os.environ.copy()
        env.update({"PATH": f"{self.bin_dir}{os.pathsep}{env['PATH']}", "SSM_FIXTURE_NAME": ssm_name})
        probe = pathlib.Path(__file__).resolve().parent / "probe-caps.sh"
        return _run("--target", target, "--script", str(probe), *extra, env=env)

    def test_data_targets_send_to_the_matrix_instance(self) -> None:
        for target, (instance, name) in self.WANT.items():
            with self.subTest(target=target):
                self.log.unlink(missing_ok=True)
                proc = self._run(target, name)
                self.assertEqual(proc.returncode, 0, proc.stderr)
                self.assertEqual(proc.stdout, "data-machine-result\n")
                self.assertIn(f"instance_id={instance}", proc.stderr)
                sends = [line for line in self.log.read_text().splitlines() if "send-command" in line]
                self.assertEqual(len(sends), 1)
                self.assertIn(f"--instance-ids {instance}", sends[0])

    def test_wrong_ssm_name_stops_before_send(self) -> None:
        # An app-host Name on the data machine's mi-* means the matrix and the
        # registration disagree; nothing may be sent.
        proc = self._run("prod-data", "tokenkey-usw-rehearsal-20261021")
        self.assertEqual(proc.returncode, 2)
        self.assertIn("prod data machine SSM identity is not ready", proc.stderr)
        self.assertNotIn("send-command", self.log.read_text())

    def test_expected_instance_id_must_match_the_data_machine(self) -> None:
        proc = self._run("cn-prod-data", "tokenkey-cn-data", "--expected-instance-id", "mi-06568963b4b3c3239")
        self.assertEqual(proc.returncode, 1)
        self.assertIn("does not match --expected-instance-id", proc.stderr)
        self.assertNotIn("send-command", self.log.read_text())

    def test_matrices_record_distinct_data_identities(self) -> None:
        repo = pathlib.Path(__file__).resolve().parents[2]
        prod = json.loads((repo / "deploy/tencent/candidate-usw-20261022.json").read_text())
        cn = json.loads((repo / "deploy/domestic/prod-target.json").read_text())
        self.assertEqual(
            (prod["data_machine"]["expected_ssm_instance_id"], prod["data_machine"]["ssm_name"]),
            self.WANT["prod-data"])
        cn_data = cn["data_machine"]
        self.assertEqual(
            (cn_data["expected_ssm_instance_id"], cn_data["ssm_name"]),
            self.WANT["cn-prod-data"],
        )
        self.assertNotEqual(prod["data_machine"]["expected_ssm_instance_id"],
                            prod["target"]["expected_ssm_instance_id"])
        self.assertNotEqual(cn_data["expected_ssm_instance_id"], cn["ssm_instance_id"])
        self.assertEqual(prod["data_machine"]["hostname"], prod["host_watch"]["data_hostname"])


class RunProbePollingTest(unittest.TestCase):
    def setUp(self) -> None:
        self.temporary = tempfile.TemporaryDirectory()
        self.root = pathlib.Path(self.temporary.name)
        self.bin_dir = self.root / "bin"
        self.bin_dir.mkdir()
        self.probe = self.root / "probe_cloudwise_upstream_matrix.sh"
        self._write_executable(self.probe, "#!/usr/bin/env bash\necho unused\n")

        self.aws_log = self.root / "aws.log"
        self.aws_params_log = self.root / "aws-params.log"
        self.aws_state = self.root / "aws-state"
        self.date_state = self.root / "date-state"
        self._write_executable(
            self.bin_dir / "uname",
            "#!/usr/bin/env bash\necho Linux\n",
        )
        self._write_executable(
            self.bin_dir / "sleep",
            "#!/usr/bin/env bash\nexit 0\n",
        )
        self._write_executable(
            self.bin_dir / "date",
            textwrap.dedent(
                """\
                #!/usr/bin/env python3
                import os
                from pathlib import Path

                state = Path(os.environ["FAKE_DATE_STATE"])
                current = int(state.read_text() if state.exists() else "100")
                print(current)
                step = int(os.environ.get("FAKE_DATE_STEP", "1"))
                state.write_text(str(current + step))
                """
            ),
        )
        self._write_executable(
            self.bin_dir / "aws",
            textwrap.dedent(
                """\
                #!/usr/bin/env python3
                import json
                import os
                import sys
                from pathlib import Path

                args = sys.argv[1:]
                operation = " ".join(args[:2])
                command_id = ""
                if "--command-id" in args:
                    command_id = args[args.index("--command-id") + 1]
                log = Path(os.environ["FAKE_AWS_LOG"])
                with log.open("a", encoding="utf-8") as handle:
                    handle.write(operation + "\\t" + command_id + "\\n")

                if operation == "cloudformation describe-stacks":
                    print("i-test")
                    raise SystemExit(0)
                if operation == "cloudformation describe-stack-resources":
                    print("i-test")
                    raise SystemExit(0)
                if operation == "ssm send-command":
                    params_log = os.environ.get("FAKE_AWS_PARAMS_LOG")
                    if params_log and "--parameters" in args:
                        Path(params_log).write_text(
                            args[args.index("--parameters") + 1], encoding="utf-8"
                        )
                    print("11111111-2222-3333-4444-555555555555")
                    raise SystemExit(0)
                if operation != "ssm get-command-invocation":
                    print(f"unexpected fake aws operation: {operation}", file=sys.stderr)
                    raise SystemExit(99)

                state = Path(os.environ["FAKE_AWS_STATE"])
                invocation = int(state.read_text() if state.exists() else "0") + 1
                state.write_text(str(invocation))
                scenario = os.environ["FAKE_AWS_SCENARIO"]
                if scenario == "eventual-success":
                    if invocation == 1:
                        print(
                            "An error occurred (InvocationDoesNotExist) when calling "
                            "the GetCommandInvocation operation",
                            file=sys.stderr,
                        )
                        raise SystemExit(255)
                    status = {2: "Pending", 3: "InProgress"}.get(
                        invocation, "Success"
                    )
                    stdout = "probe-result" if status == "Success" else ""
                    stderr = "probe-warning" if status == "Success" else ""
                elif scenario == "terminal-failure":
                    status = "Failed"
                    stdout = "partial-result"
                    stderr = "probe-failed"
                elif scenario == "timeout":
                    status = "Pending"
                    stdout = ""
                    stderr = ""
                elif scenario == "truncated-success":
                    status = "Success"
                    stdout = "complete-row\\n--output truncated--"
                    stderr = ""
                elif scenario in {"compressed-success", "compressed-corrupt"}:
                    import base64
                    import gzip
                    import hashlib
                    data = b"fact\\n" * 10000
                    checksum = hashlib.sha256(data).hexdigest()
                    if scenario == "compressed-corrupt":
                        checksum = "0" * 64
                    stdout = f"TK_PROBE_GZIP_V1 {len(data)} {checksum} " + base64.b64encode(gzip.compress(data)).decode()
                    stderr = ""
                    status = "Success"
                else:
                    print(f"unexpected fake aws scenario: {scenario}", file=sys.stderr)
                    raise SystemExit(99)

                print(json.dumps({
                    "Status": status,
                    "StandardOutputContent": stdout,
                    "StandardErrorContent": stderr,
                }))
                """
            ),
        )

    def tearDown(self) -> None:
        self.temporary.cleanup()

    @staticmethod
    def _write_executable(path: pathlib.Path, content: str) -> None:
        path.write_text(content, encoding="utf-8")
        path.chmod(0o755)

    def _run_scenario(
        self,
        scenario: str,
        *,
        timeout_seconds: int | str = 30,
        date_step: int = 1,
        expected_instance_id: str | None = None,
        compressed_output: bool = False,
        companions: tuple[pathlib.Path, ...] = (),
    ) -> subprocess.CompletedProcess[str]:
        fleet_stub = self.bin_dir / "fleet_app_target.py"
        self._write_executable(
            fleet_stub,
            textwrap.dedent(
                """\
                #!/usr/bin/env python3
                import sys
                if "--node" in sys.argv and "--format" in sys.argv and "kv" in sys.argv:
                    print("name=app-old")
                    print("ssm_region=us-east-1")
                    print("ssm_instance_id=i-0123456789abcdef1")
                    print("private_ip=10.4.0.16")
                    print("lighthouse_instance_id=lhins-test")
                    raise SystemExit(0)
                raise SystemExit("unexpected fleet stub args: " + " ".join(sys.argv[1:]))
                """
            ),
        )
        env = os.environ.copy()
        env.update(
            {
                "PATH": f"{self.bin_dir}{os.pathsep}{env['PATH']}",
                "FAKE_AWS_LOG": str(self.aws_log),
                "FAKE_AWS_PARAMS_LOG": str(self.aws_params_log),
                "FAKE_AWS_STATE": str(self.aws_state),
                "FAKE_AWS_SCENARIO": scenario,
                "FAKE_DATE_STATE": str(self.date_state),
                "FAKE_DATE_STEP": str(date_step),
                "RUN_PROBE_FLEET_RESOLVE": str(fleet_stub),
            }
        )
        args = [
            "--target",
            "prod",
            "--node",
            "app-old",
            "--script",
            str(self.probe),
            "--timeout-seconds",
            str(timeout_seconds),
        ]
        if expected_instance_id is not None:
            args.extend(["--expected-instance-id", expected_instance_id])
        if compressed_output:
            args.append("--compressed-output")
        for companion in companions:
            args.extend(["--with", str(companion)])
        return _run(*args, env=env)

    def _aws_calls(self) -> list[tuple[str, str]]:
        calls: list[tuple[str, str]] = []
        for line in self.aws_log.read_text(encoding="utf-8").splitlines():
            operation, command_id = line.split("\t", 1)
            calls.append((operation, command_id))
        return calls

    def _assert_one_command(self, expected_gets: int) -> None:
        calls = self._aws_calls()
        operations = [operation for operation, _ in calls]
        self.assertEqual(operations.count("ssm send-command"), 1)
        self.assertEqual(
            operations.count("ssm get-command-invocation"), expected_gets
        )
        command_ids = [
            command_id
            for operation, command_id in calls
            if operation == "ssm get-command-invocation"
        ]
        self.assertEqual(
            command_ids,
            ["11111111-2222-3333-4444-555555555555"] * expected_gets,
        )
        self.assertNotIn("ssm wait", operations)

    def test_eventual_consistency_and_pending_states_reach_success(self) -> None:
        proc = self._run_scenario("eventual-success")

        self.assertEqual(proc.returncode, 0, proc.stderr)
        self.assertEqual(proc.stdout, "probe-result\n")
        self.assertIn("[run-probe] status=Success", proc.stderr)
        self.assertIn("[remote-stderr] probe-warning", proc.stderr)
        self._assert_one_command(expected_gets=4)

    def test_terminal_failure_returns_remote_failure(self) -> None:
        proc = self._run_scenario("terminal-failure")

        self.assertEqual(proc.returncode, 3)
        self.assertEqual(proc.stdout, "partial-result\n")
        self.assertIn("[remote-stderr] probe-failed", proc.stderr)
        self.assertIn("[run-probe] ERROR: remote status=Failed", proc.stderr)
        self._assert_one_command(expected_gets=1)

    def test_success_with_ssm_truncation_is_transport_failure(self) -> None:
        proc = self._run_scenario("truncated-success")
        self.assertEqual(proc.returncode, 2)
        self.assertEqual(proc.stdout, "")
        self.assertIn("SSM stdout truncated", proc.stderr)

    def test_compressed_output_is_verified_and_delivered_once(self) -> None:
        proc = self._run_scenario("compressed-success", compressed_output=True)
        self.assertEqual(proc.returncode, 0, proc.stderr)
        self.assertEqual(proc.stdout, "fact\n" * 10000)
        params = self.aws_params_log.read_text(encoding="utf-8")
        self.assertIn(
            "python3 /tmp/probe_output_transport.py encode -- python3 /tmp/probe_output_redact.py -- bash", params
        )
        self._assert_one_command(expected_gets=1)

    def test_python_script_is_executed_with_python3_not_bash(self) -> None:
        # 2026-11-19: bash-executing cos_restore_acceptance.py expanded
        # docstring backticks into a host `shutdown` (+60s poweroff).
        py_probe = self.root / "probe_example.py"
        self._write_executable(py_probe, "#!/usr/bin/env python3\nprint('unused')\n")
        previous = self.probe
        self.probe = py_probe
        try:
            proc = self._run_scenario("eventual-success")
        finally:
            self.probe = previous
        self.assertEqual(proc.returncode, 0, proc.stderr)
        params = self.aws_params_log.read_text(encoding="utf-8")
        self.assertIn(
            "python3 /tmp/probe_output_redact.py -- python3 /tmp/probe_example.py",
            params,
        )
        self.assertNotIn("bash /tmp/probe_example.py", params)

    def test_compressed_corruption_never_exposes_partial_stdout(self) -> None:
        proc = self._run_scenario("compressed-corrupt", compressed_output=True)
        self.assertEqual(proc.returncode, 2, proc.stderr)
        self.assertEqual(proc.stdout, "")
        self.assertIn("integrity check failed", proc.stderr)

    def test_remote_execution_timeout_matches_requested_long_probe(self) -> None:
        for requested, execution in ((30, 30), (10800, 10800), (2592000, 172800)):
            with self.subTest(requested=requested):
                proc = self._run_scenario("eventual-success", timeout_seconds=requested)
                self.assertEqual(proc.returncode, 0, proc.stderr)
                params = json.loads(self.aws_params_log.read_text(encoding="utf-8"))
                self.assertEqual(params["executionTimeout"], [str(execution)])

    def test_poll_deadline_does_not_resubmit_command(self) -> None:
        proc = self._run_scenario("timeout", timeout_seconds=30, date_step=15)

        self.assertEqual(proc.returncode, 3)
        self.assertIn("[run-probe] status=Pending", proc.stderr)
        self.assertIn("[run-probe] ERROR: polling timed out", proc.stderr)
        self._assert_one_command(expected_gets=2)

    def test_leading_zero_timeout_is_normalized_before_arithmetic(self) -> None:
        proc = self._run_scenario("terminal-failure", timeout_seconds="030")

        self.assertEqual(proc.returncode, 3)
        self.assertIn("[run-probe] status=Failed", proc.stderr)
        self._assert_one_command(expected_gets=1)

    def test_expected_instance_mismatch_stops_before_ssm_command(self) -> None:
        proc = self._run_scenario(
            "eventual-success",
            expected_instance_id="i-0123456789abcdef0",
        )

        self.assertEqual(proc.returncode, 1)
        self.assertIn("resolved instance does not match --expected-instance-id", proc.stderr)
        # Resolve happens via RUN_PROBE_RESOLVE_PROD stub; no aws CLI calls yet.
        if self.aws_log.exists():
            operations = [operation for operation, _ in self._aws_calls()]
            self.assertNotIn("ssm send-command", operations)
        else:
            self.assertFalse(self.aws_log.exists())

    def test_registered_companions_are_uploaded_automatically(self) -> None:
        probe = pathlib.Path(__file__).resolve().parents[1] / "stage0" / "probe_direct_upstream_model.sh"
        self.probe = probe
        proc = self._run_scenario("terminal-failure")
        self.assertEqual(proc.returncode, 3)
        params = self.aws_params_log.read_text(encoding="utf-8")
        self.assertIn("/tmp/probe_openai_upstream_model.sh", params)
        self.assertIn("/tmp/probe_grok_upstream_model.sh", params)

    def test_release_control_plane_probe_uploads_smoke_helper(self) -> None:
        self.probe = pathlib.Path(__file__).resolve().parent / "probe-release-control-plane.sh"
        proc = self._run_scenario("terminal-failure")
        self.assertEqual(proc.returncode, 3)
        params = self.aws_params_log.read_text(encoding="utf-8")
        self.assertIn("/tmp/smoke_lib.sh", params)

    def test_upstream_account_probe_imports_delivered_resolver(self) -> None:
        self.probe = pathlib.Path(__file__).resolve().parents[1] / "stage0" / "probe_account_upstream_models.sh"
        proc = self._run_scenario("terminal-failure")
        self.assertEqual(proc.returncode, 3, proc.stderr)
        commands = json.loads(self.aws_params_log.read_text())["commands"][1]
        delivered = self.root / "delivered"
        delivered.mkdir()
        for match in re.finditer(r"(echo [A-Za-z0-9+/=]+ \| base64 -d(?: \| gzip -d)?) > (\S+)", commands):
            content = subprocess.check_output(["bash", "-o", "pipefail", "-c", match[1]])
            (delivered / pathlib.Path(match[2]).name).write_bytes(content)
        self._write_executable(
            self.bin_dir / "sudo",
            '#!/bin/sh\nif [ "$2" = inspect ]; then [ "$5" = tk-archive-standby ] && echo true && exit 0; exit 1; fi\n'
            'printf \'{"admin_key":"","account":null}\\n\'\n')
        env = dict(os.environ, PATH=f"{self.bin_dir}:{os.environ['PATH']}", ACCOUNT_ID="39", MODEL="deepseek-flash")
        env.pop("TK_LIB_DIR", None)
        result = subprocess.run(["bash", str(delivered / self.probe.name)], env=env, capture_output=True, text=True)
        self.assertEqual(result.returncode, 0, result.stderr)
        self.assertEqual(json.loads(result.stdout)["verdict"], "setup_error")
        self.assertIn("admin", json.loads(result.stdout)["error"])

    def test_unregistered_probe_is_still_delivered(self) -> None:
        unregistered = self.root / "probe_unregistered_obs.sh"
        self._write_executable(unregistered, "#!/usr/bin/env bash\necho unused\n")
        self.probe = unregistered
        proc = self._run_scenario("terminal-failure")
        self.assertEqual(proc.returncode, 3, proc.stderr)
        self.assertNotIn("no registered contract", proc.stderr)
        self._assert_one_command(expected_gets=1)


if __name__ == "__main__":
    unittest.main()
