"""RUN_ROLLING_OOM=1 python3 -m unittest deploy.domestic.test_rolling_oom

Requires local Docker with python:3.13-slim already pulled.
"""
import os
import time
import unittest
from unittest.mock import patch

from deploy.domestic import rolling


APP = """
import signal, time
from pathlib import Path
Path('/proc/self/comm').write_text('sub2api')
for sig in (signal.SIGUSR1, signal.SIGUSR2):
    signal.signal(sig, lambda n, _: print(signal.Signals(n).name, flush=True))
print('ready', flush=True)
trigger = Path('/tmp/oom')
while not trigger.exists():
    time.sleep(.1)
trigger.unlink()
data = bytearray(100 * 1024 * 1024)
"""


@unittest.skipUnless(os.getenv("RUN_ROLLING_OOM") == "1", "opt-in Docker OOM test")
class RollingOOMTest(unittest.TestCase):
    def wait_for_logs(self, cid, expected):
        for _ in range(50):
            lines = rolling._docker("logs", cid).stdout.splitlines()
            if lines == expected:
                return
            time.sleep(.2)
        self.fail(f"expected {expected}, got {lines}")

    def test_restart_after_drain_and_release(self):
        docker = rolling._docker
        host = os.getenv("DOCKER_HOST") or docker(
            "context", "inspect", "--format", "{{.Endpoints.docker.Host}}").stdout.strip()
        self.assertTrue(host.startswith("unix://"))
        cid = docker("run", "--pull=never", "-d", "--network=none", "--restart=unless-stopped",
                     "--memory=48m", "--memory-swap=48m", "python:3.13-slim",
                     "python", "-c", APP).stdout.strip()
        self.addCleanup(docker, "rm", "-f", cid)
        expected = ["ready"]
        self.wait_for_logs(cid, expected)
        time.sleep(10)
        with patch.object(rolling, "CONTAINER", cid):
            for sig in ("USR1", "USR2"):
                args = rolling.build_agent_parser().parse_args(["signal", "--signal", sig])
                rolling.agent_signal(args)
                expected.append("SIG" + sig)
                self.wait_for_logs(cid, expected)
        docker("exec", cid, "touch", "/tmp/oom")
        self.wait_for_logs(cid, expected + ["ready"])
        state = rolling._inspect("container", cid)
        self.assertEqual(state["RestartCount"], 1)
        self.assertTrue(state["State"]["Running"])
        events = docker("events", "--since", "1m", "--until", str(int(time.time()) + 1),
                        "--filter", "container=" + cid, "--filter", "event=oom",
                        "--format", "{{.Action}}", timeout=10)
        self.assertIn("oom", events.stdout.splitlines())
