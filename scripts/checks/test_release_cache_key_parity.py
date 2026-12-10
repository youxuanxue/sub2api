#!/usr/bin/env python3
"""Repository-level behavior tests for the release cache warm workflow."""

from __future__ import annotations

import os
from pathlib import Path
import stat
import subprocess
import tempfile
import unittest

import yaml

REPO_ROOT = Path(__file__).resolve().parents[2]
BACKEND_CI = REPO_ROOT / ".github" / "workflows" / "backend-ci.yml"
WARM_WORKFLOW = REPO_ROOT / ".github" / "workflows" / "warm-release-cache-main.yml"
RELEASE_WORKFLOW = REPO_ROOT / ".github" / "workflows" / "release.yml"


def load_workflow(path: Path) -> dict:
    return yaml.safe_load(path.read_text(encoding="utf-8"))


def workflow_on(workflow: dict) -> dict:
    return workflow.get("on") or workflow.get(True) or {}


class ReleaseCacheWorkflowTest(unittest.TestCase):
    def test_default_ci_does_not_wait_for_release_cache_warming(self) -> None:
        jobs = load_workflow(BACKEND_CI)["jobs"]
        self.assertNotIn("warm-release-cache", jobs)

    def test_warm_workflow_runs_only_for_main_backend_build_inputs(self) -> None:
        workflow = load_workflow(WARM_WORKFLOW)
        on = workflow_on(workflow)
        # Private Actions budget: bounded 2x/week freshness schedule (Mon/Thu),
        # plus push on go.mod/go.sum and manual workflow_dispatch (never every .go push).
        self.assertEqual(
            [item["cron"] for item in on["schedule"]],
            ["27 4 * * 1,4"],
        )
        push = on["push"]
        self.assertEqual(push["branches"], ["main"])
        self.assertNotIn("backend/**/*.go", push["paths"])
        self.assertEqual(push["paths"], ["backend/go.mod", "backend/go.sum"])
        self.assertIn("workflow_dispatch", on)
        job = workflow["jobs"]["warm-release-cache"]
        self.assertEqual(job.get("if"), "github.ref == 'refs/heads/main'")

    def test_warm_workflow_writes_five_families_with_explicit_save(self) -> None:
        workflow = load_workflow(WARM_WORKFLOW)
        self.assertEqual(workflow["permissions"]["actions"], "write")
        self.assertNotIn("GOFLAGS", workflow.get("env", {}))
        steps = workflow["jobs"]["warm-release-cache"]["steps"]
        save_steps = [step for step in steps if step.get("uses") == "actions/cache/save@v6"]
        restore_steps = [step for step in steps if step.get("uses") == "actions/cache/restore@v6"]
        self.assertEqual(len(save_steps), 5)
        self.assertEqual(len(restore_steps), 5)
        self.assertTrue(all("cache-hit != 'true'" in step.get("if", "") for step in save_steps))
        combined = [step for step in steps if step.get("uses") == "actions/cache@v6"]
        self.assertEqual(combined, [])
        keys = "\n".join(str(step.get("with", {}).get("key", "")) for step in restore_steps + save_steps)
        self.assertIn("gomod-v1-", keys)
        self.assertIn("gobuild-test-v1-", keys)
        self.assertIn("gobuild-integration-v1-", keys)
        self.assertIn("gobuild-analysis-v1-", keys)
        self.assertIn("go-release-v1-", keys)
        self.assertNotIn("github.run_id", keys)

        test_restore = next(step for step in restore_steps if "gobuild-test-v1-" in str(step.get("with", {}).get("key", "")))
        test_save = next(step for step in save_steps if "gobuild-test-v1-" in str(step.get("with", {}).get("key", "")))
        self.assertEqual(test_restore["with"]["path"], "~/.cache/go-build")
        self.assertEqual(test_save["with"]["path"], "~/.cache/go-build")
        analysis_restore = next(step for step in restore_steps if "gobuild-analysis-v1-" in str(step.get("with", {}).get("key", "")))
        self.assertIn("~/.cache/go-build", analysis_restore["with"]["path"])
        self.assertIn("~/.cache/golangci-lint", analysis_restore["with"]["path"])
        release_restore = next(step for step in restore_steps if "go-release-v1-" in str(step.get("with", {}).get("key", "")))
        release_save = next(step for step in save_steps if "go-release-v1-" in str(step.get("with", {}).get("key", "")))
        self.assertEqual(release_restore["with"]["path"], "~/.cache/go-build")
        self.assertEqual(release_save["with"]["path"], "~/.cache/go-build")

        warm = next(step for step in steps if step.get("name") == "Warm integration build cache")
        self.assertEqual(warm["if"], "steps.integration_cache.outputs.cache-hit != 'true'")
        self.assertEqual(
            warm["env"]["GOCACHE"],
            "${{ github.workspace }}/.cache/go-build-integration",
        )
        self.assertEqual(
            warm["env"]["GOFLAGS"], "-trimpath -gcflags=all=-dwarf=false"
        )
        self.assertIn("go test -c -tags=integration", warm["run"])
        self.assertNotIn("-vet=off", warm["run"])

        test_warm = next(
            step for step in steps if step.get("name") == "Warm test build cache"
        )
        self.assertEqual(
            test_warm["env"]["GOFLAGS"], "-trimpath -gcflags=all=-dwarf=false"
        )
        self.assertIn("go test -tags=unit -run=^$ ./...", test_warm["run"])
        self.assertIn("go test -c -tags=unit", test_warm["run"])
        self.assertIn("./internal/service", test_warm["run"])

        release_warm = next(
            step for step in steps if step.get("name") == "Warm cross-arch Go build cache"
        )
        # Warm-side GOFLAGS is only half the contract; the release side must
        # agree. test_release_build_flags_match_warm_goflags owns that parity.
        self.assertIn("-trimpath", release_warm["env"]["GOFLAGS"].split())
        self.assertIn("-tags=embed", release_warm["run"])
        self.assertIn("./cmd/server", release_warm["run"])
        self.assertNotIn("./cmd/qa-archive", release_warm["run"])
        self.assertIn("steps.release_budget.outputs.fits == 'true'", release_warm["if"])

        prune = next(step for step in steps if step.get("name") == "Heal managed Go cache budget")
        self.assertIn("go_cache_prune.py --heal", prune["run"])
        self.assertTrue(
            any(
                step.get("name") == "Budget gate for analysis warm"
                and "go_cache_prune.py --save-budget analysis" in str(step.get("run", ""))
                for step in steps
            )
        )
        self.assertTrue(
            any(
                step.get("name") == "Budget gate for release warm"
                and "go_cache_prune.py --save-budget release" in str(step.get("run", ""))
                for step in steps
            )
        )

    def test_warm_analysis_runs_golangci_lint_to_fill_analysis_family(self) -> None:
        # Boundary: analysis family includes ~/.cache/golangci-lint. Warm must
        # populate it, or an exact-hit after a go-test-only warm poisons the
        # lint job into restore-only against an empty golangci cache.
        lint_step = next(
            step
            for step in load_workflow(BACKEND_CI)["jobs"]["golangci-lint"]["steps"]
            if step.get("name") == "golangci-lint"
        )
        steps = load_workflow(WARM_WORKFLOW)["jobs"]["warm-release-cache"]["steps"]
        analysis_compile = next(
            step for step in steps if step.get("name") == "Warm analysis build cache"
        )
        self.assertEqual(
            analysis_compile["if"],
            "steps.analysis_cache.outputs.cache-hit != 'true' && steps.analysis_budget.outputs.fits == 'true'",
        )
        self.assertEqual(
            analysis_compile["env"]["GOFLAGS"],
            "-trimpath -gcflags=all=-dwarf=false",
        )
        self.assertIn("go test -run=^$", analysis_compile["run"])
        lint_warm = next(
            step
            for step in steps
            if str(step.get("uses", "")).startswith("golangci/golangci-lint-action@")
        )
        self.assertEqual(
            lint_warm["if"],
            "steps.analysis_cache.outputs.cache-hit != 'true' && steps.analysis_budget.outputs.fits == 'true'",
        )
        self.assertEqual(
            lint_warm["env"]["GOFLAGS"],
            "-trimpath -gcflags=all=-dwarf=false",
        )
        self.assertEqual(lint_warm["with"]["version"], lint_step["with"]["version"])
        self.assertEqual(
            lint_step["with"]["args"],
            f"{lint_warm['with']['args']} ${{{{ steps.lint_scope.outputs.targets }}}}",
        )
        self.assertEqual(
            lint_warm["with"].get("only-new-issues"),
            lint_step["with"].get("only-new-issues"),
        )
        self.assertEqual(
            lint_warm["with"]["working-directory"],
            lint_step["with"]["working-directory"],
        )
        self.assertEqual(
            lint_warm["with"].get("skip-cache"),
            lint_step["with"].get("skip-cache"),
        )

    def test_release_build_flags_match_warm_goflags(self) -> None:
        # Go's build cache action ID includes -trimpath. When the warm writer
        # compiles the release family with it but GoReleaser does not (or vice
        # versa), the two produce disjoint cache entries: the main-warmed
        # snapshot restores, is unusable, and every release cold-compiles both
        # arches (~4m45s measured on v1.8.257). GoReleaser does not add
        # -trimpath by default, so each build stanza must carry it explicitly.
        steps = load_workflow(WARM_WORKFLOW)["jobs"]["warm-release-cache"]["steps"]
        release_warm = next(
            step for step in steps if step.get("name") == "Warm cross-arch Go build cache"
        )
        warm_flags = set(release_warm["env"]["GOFLAGS"].split())
        self.assertIn(
            "-trimpath",
            warm_flags,
            "release warm step must compile with -trimpath",
        )

        configs = sorted(REPO_ROOT.glob(".goreleaser*.yaml"))
        self.assertTrue(configs, "no .goreleaser*.yaml configs found")
        for config in configs:
            builds = load_workflow(config).get("builds") or []
            self.assertTrue(builds, f"{config.name} declares no builds")
            for build in builds:
                flags = set(build.get("flags") or [])
                self.assertIn(
                    "-trimpath",
                    flags,
                    f"{config.name} build {build.get('id')!r} must pass -trimpath "
                    "to share the warm release build cache",
                )

    def test_release_model_surface_bundle_step_aligns_with_warm_release_cache(self) -> None:
        warm_steps = load_workflow(WARM_WORKFLOW)["jobs"]["warm-release-cache"]["steps"]
        release_warm = next(
            step for step in warm_steps if step.get("name") == "Warm cross-arch Go build cache"
        )
        release_steps = load_workflow(RELEASE_WORKFLOW)["jobs"]["release"]["steps"]
        bundle_step = next(
            step for step in release_steps if step.get("name") == "Verify model surface bundle"
        )
        bundle_env = bundle_step.get("env") or {}
        self.assertEqual(
            str(bundle_env.get("CGO_ENABLED")),
            str(release_warm["env"]["CGO_ENABLED"]),
            "Verify model surface bundle must match warm cache CGO_ENABLED=0",
        )
        self.assertIn(
            "-trimpath",
            str(bundle_env.get("GOFLAGS", "")).split(),
            "Verify model surface bundle must set GOFLAGS=-trimpath to hit the warm release Go cache",
        )
        self.assertIn(
            "bundle --check ../ops/pricing/model-surface-bundle.json",
            bundle_step["run"],
        )

    def test_release_frontend_reuse_is_fail_closed_and_bounded(self) -> None:
        steps = load_workflow(RELEASE_WORKFLOW)["jobs"]["build-frontend"]["steps"]
        by_name = {step.get("name"): (idx, step) for idx, step in enumerate(steps)}

        reuse_idx, reuse_step = by_name["Try reusing frontend-dist from recent release"]
        self.assertEqual(reuse_step.get("id"), "reuse_frontend")
        self.assertIn("GH_TOKEN", reuse_step.get("env") or {})
        self.assertIn("GH_REPO", reuse_step.get("env") or {})
        self.assertIn("frontend-dist-freshness.py --check", reuse_step["run"])
        self.assertIn("frontend-release-assets.py --dist", reuse_step["run"])

        gated_names = (
            "Setup pnpm",
            "Setup Node.js",
            "Install dependencies",
            "Build frontend",
        )
        for name in gated_names:
            idx, step = by_name[name]
            self.assertGreater(idx, reuse_idx, name)
            self.assertEqual(
                step.get("if"),
                "steps.reuse_frontend.outputs.reused != 'true'",
                name,
            )

        verify_idx, verify_step = by_name["Verify frontend release assets"]
        self.assertGreater(verify_idx, by_name["Build frontend"][0])
        self.assertNotIn("if", verify_step)

        upload_idx, upload_step = by_name["Upload frontend artifact"]
        self.assertGreater(upload_idx, verify_idx)
        self.assertEqual(upload_step["with"]["name"], "frontend-dist")
        self.assertEqual(upload_step["with"]["retention-days"], 7)

    def test_release_frontend_reuse_script_fails_closed_and_reuses_valid_artifact(self) -> None:
        steps = load_workflow(RELEASE_WORKFLOW)["jobs"]["build-frontend"]["steps"]
        reuse_step = next(
            step
            for step in steps
            if step.get("name") == "Try reusing frontend-dist from recent release"
        )
        script = reuse_step["run"]

        def run_scenario(fake_gh_body: str, freshness_rc: int, assets_rc: int) -> tuple[int, list[str], Path, Path]:
            tmp_dir = Path(tempfile.mkdtemp(prefix="release-frontend-reuse-"))
            self.addCleanup(lambda: subprocess.run(["rm", "-rf", str(tmp_dir)], check=False))

            fake_bin = tmp_dir / "bin"
            fake_bin.mkdir()
            fake_gh = fake_bin / "gh"
            fake_gh.write_text("#!/usr/bin/env bash\n" + fake_gh_body, encoding="utf-8")
            fake_gh.chmod(fake_gh.stat().st_mode | stat.S_IXUSR)

            repo = tmp_dir / "repo"
            (repo / "scripts" / "checks").mkdir(parents=True)
            (repo / "backend" / "internal" / "web" / "dist").mkdir(parents=True)
            (repo / "backend" / "internal" / "web" / "dist" / "sentinel.txt").write_text(
                "original\n", encoding="utf-8"
            )
            (repo / "scripts" / "checks" / "frontend-dist-freshness.py").write_text(
                f"import sys; sys.exit({freshness_rc})\n", encoding="utf-8"
            )
            (repo / "scripts" / "checks" / "frontend-release-assets.py").write_text(
                f"import sys; sys.exit({assets_rc})\n", encoding="utf-8"
            )

            github_output = tmp_dir / "github_output"
            github_output.write_text("", encoding="utf-8")

            env = os.environ.copy()
            env["PATH"] = f"{fake_bin}{os.pathsep}{env['PATH']}"
            env["GITHUB_OUTPUT"] = str(github_output)

            completed = subprocess.run(
                ["bash", "-c", script],
                cwd=repo,
                env=env,
                check=False,
                capture_output=True,
                text=True,
            )
            outputs = github_output.read_text(encoding="utf-8").splitlines()
            return completed.returncode, outputs, repo / "backend" / "internal" / "web" / "dist", tmp_dir

        # Case 1: gh run list fails -> fails closed (reused=false), exits 0, dist untouched.
        rc, outputs, dist, _ = run_scenario("exit 1\n", freshness_rc=0, assets_rc=0)
        self.assertEqual(rc, 0)
        self.assertEqual(outputs, ["reused=false"])
        self.assertEqual((dist / "sentinel.txt").read_text(encoding="utf-8"), "original\n")

        # Case 2: Run 101 has no artifact (e.g. notify_feishu), Run 100 fails freshness -> reused=false, dist untouched.
        fake_gh_two_runs = (
            'if [ "$1" = "run" ] && [ "$2" = "list" ]; then\n'
            '  printf "101\\n100\\n"\n'
            '  exit 0\n'
            'fi\n'
            'if [ "$1" = "run" ] && [ "$2" = "download" ] && [ "$3" = "101" ]; then\n'
            '  exit 1\n'
            'fi\n'
            'if [ "$1" = "run" ] && [ "$2" = "download" ] && [ "$3" = "100" ]; then\n'
            '  dir="$7"\n'
            '  printf "<html>reused</html>\\n" > "$dir/index.html"\n'
            '  exit 0\n'
            'fi\n'
            'exit 1\n'
        )
        rc, outputs, dist, _ = run_scenario(fake_gh_two_runs, freshness_rc=1, assets_rc=0)
        self.assertEqual(rc, 0)
        self.assertEqual(outputs, ["reused=false"])
        self.assertEqual((dist / "sentinel.txt").read_text(encoding="utf-8"), "original\n")
        self.assertFalse((dist / "index.html").exists())

        # Case 3: Run 100 passes freshness but fails release-asset check -> reused=false, dist untouched.
        rc, outputs, dist, _ = run_scenario(fake_gh_two_runs, freshness_rc=0, assets_rc=1)
        self.assertEqual(rc, 0)
        self.assertEqual(outputs, ["reused=false"])
        self.assertEqual((dist / "sentinel.txt").read_text(encoding="utf-8"), "original\n")
        self.assertFalse((dist / "index.html").exists())

        # Case 4: Run 101 has no artifact, Run 100 passes both verifiers -> reused=true, dist replaced.
        rc, outputs, dist, _ = run_scenario(fake_gh_two_runs, freshness_rc=0, assets_rc=0)
        self.assertEqual(rc, 0)
        self.assertEqual(outputs, ["reused=true"])
        self.assertEqual((dist / "index.html").read_text(encoding="utf-8"), "<html>reused</html>\n")
        self.assertFalse((dist / "sentinel.txt").exists())


if __name__ == "__main__":
    unittest.main()
