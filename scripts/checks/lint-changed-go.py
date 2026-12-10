#!/usr/bin/env python3
"""Choose golangci-lint package args from the preflight diff.

Prints one token to stdout:
  FULL     lint the whole backend module
  SKIP     no changed Go packages
  ./pkg …  lint only these packages (paths relative to backend/)
"""
from __future__ import annotations

import argparse
from collections import deque
import os
from pathlib import Path
import subprocess
import sys

ROOT = Path(__file__).resolve().parents[2]
FULL_FILES = {
    "backend/go.mod",
    "backend/go.sum",
    "backend/.golangci.yml",
    "backend/.golangci.yaml",
    "backend/.golangci.toml",
    ".new-api-ref",
}


def _truthy(value: str | None) -> bool:
    return (value or "").lower() in {"1", "true", "yes"}


def _git_paths(root: Path, *args: str) -> list[str]:
    try:
        out = subprocess.check_output(
            ["git", "-C", str(root), *args],
            stderr=subprocess.DEVNULL,
        )
    except (OSError, subprocess.CalledProcessError):
        return []
    return [line for line in out.decode().splitlines() if line]


def collect_paths(root: Path, base: str) -> list[str]:
    """Branch commits plus the pending index and worktree, including untracked files."""
    found: set[str] = set()
    found.update(_git_paths(root, "diff", "--name-only", "--no-renames", f"{base}...HEAD"))
    found.update(_git_paths(root, "diff", "--name-only", "--no-renames"))
    found.update(_git_paths(root, "diff", "--cached", "--name-only", "--no-renames"))
    found.update(_git_paths(root, "ls-files", "--others", "--exclude-standard"))
    return sorted(found)


def collect_paths_strict(root: Path, base: str) -> list[str] | None:
    """Branch commits plus worktree, returning None if the base diff cannot be computed."""
    try:
        out = subprocess.check_output(
            ["git", "-C", str(root), "diff", "--name-only", "--no-renames", f"{base}...HEAD"],
            stderr=subprocess.DEVNULL,
        )
    except (OSError, subprocess.CalledProcessError):
        return None
    found: set[str] = {line for line in out.decode().splitlines() if line}
    found.update(_git_paths(root, "diff", "--name-only", "--no-renames"))
    found.update(_git_paths(root, "diff", "--cached", "--name-only", "--no-renames"))
    found.update(_git_paths(root, "ls-files", "--others", "--exclude-standard"))
    return sorted(found)


def _read_module_path(backend_dir: Path) -> str | None:
    go_mod = backend_dir / "go.mod"
    try:
        for line in go_mod.read_text(encoding="utf-8").splitlines():
            stripped = line.strip()
            if stripped.startswith("module "):
                parts = stripped.split()
                if len(parts) >= 2:
                    return parts[1].strip('"')
    except OSError:
        pass
    try:
        out = subprocess.check_output(
            ["go", "list", "-m"],
            cwd=str(backend_dir),
            stderr=subprocess.DEVNULL,
            text=True,
        )
        lines = [line.strip() for line in out.splitlines() if line.strip()]
        return lines[0] if lines else None
    except (OSError, subprocess.CalledProcessError):
        return None


def _run_go_list_deps(backend_dir: Path) -> str | None:
    try:
        return subprocess.check_output(
            [
                "go",
                "list",
                "-f",
                "{{.ImportPath}} {{.Imports}} {{.TestImports}} {{.XTestImports}}",
                "./...",
            ],
            cwd=str(backend_dir),
            stderr=subprocess.DEVNULL,
            text=True,
        )
    except (OSError, subprocess.CalledProcessError):
        return None


def _parse_go_list_deps(output: str) -> tuple[set[str], dict[str, set[str]]]:
    all_pkgs: set[str] = set()
    rdeps: dict[str, set[str]] = {}
    for raw_line in output.splitlines():
        line = raw_line.strip()
        if not line:
            continue
        parts = line.split(" ", 1)
        if len(parts) != 2:
            continue
        pkg = parts[0].strip()
        if not pkg:
            continue
        all_pkgs.add(pkg)
        deps_text = parts[1].replace("[", " ").replace("]", " ")
        for dep in deps_text.split():
            rdeps.setdefault(dep, set()).add(pkg)
    return all_pkgs, rdeps


def _rel_to_import(rel_pkg: str, module_path: str) -> str:
    if rel_pkg == ".":
        return module_path
    suffix = rel_pkg[2:] if rel_pkg.startswith("./") else rel_pkg
    return f"{module_path}/{suffix}"


def _import_to_rel(import_path: str, module_path: str) -> str | None:
    if import_path == module_path:
        return "."
    prefix = module_path + "/"
    if import_path.startswith(prefix):
        return "./" + import_path[len(prefix):]
    return None


def _expand_rdeps(
    seed_rel_packages: set[str],
    *,
    root: Path,
    go_list_output: str | None = None,
    module_path: str | None = None,
) -> str:
    backend_dir = root / "backend"
    mod = module_path or _read_module_path(backend_dir)
    if not mod:
        return "FULL"
    raw = go_list_output if go_list_output is not None else _run_go_list_deps(backend_dir)
    if raw is None:
        return "FULL"

    all_pkgs, rdeps = _parse_go_list_deps(raw)
    if not all_pkgs:
        return "FULL"

    seeds: set[str] = set()
    for rel in seed_rel_packages:
        imp = _rel_to_import(rel, mod)
        if imp not in all_pkgs:
            return "FULL"
        seeds.add(imp)

    expanded: set[str] = set(seeds)
    queue: deque[str] = deque(seeds)
    while queue:
        current = queue.popleft()
        for dependent in rdeps.get(current, ()):
            if dependent not in expanded:
                expanded.add(dependent)
                queue.append(dependent)

    result: set[str] = set()
    for imp in expanded:
        rel = _import_to_rel(imp, mod)
        if rel is None:
            return "FULL"
        result.add(rel)

    return " ".join(sorted(result))


def classify(
    paths: list[str],
    *,
    force_full: bool = False,
    root: Path | None = None,
    with_rdeps: bool = False,
    strict_deleted: bool = False,
    go_list_output: str | None = None,
    module_path: str | None = None,
) -> str:
    if force_full or any(path in FULL_FILES for path in paths):
        return "FULL"
    fail_on_deleted = strict_deleted or with_rdeps
    packages: set[str] = set()
    for path in paths:
        if not path.startswith("backend/") or not path.endswith(".go"):
            continue
        parent = Path(path[len("backend/"):]).parent.as_posix()
        package = "." if parent == "." else "./" + parent
        if root is not None and not (root / "backend" / parent).is_dir():
            if fail_on_deleted:
                return "FULL"
            continue
        packages.add(package)
    if not packages:
        return "SKIP"
    if not with_rdeps:
        return " ".join(sorted(packages))
    return _expand_rdeps(
        packages,
        root=root or ROOT,
        go_list_output=go_list_output,
        module_path=module_path,
    )


def main(argv: list[str] | None = None) -> int:
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--packages", action="store_true", help="print FULL, SKIP, or package paths")
    parser.add_argument(
        "--with-rdeps",
        action="store_true",
        help="expand changed packages to transitive reverse dependents via go list",
    )
    parser.add_argument(
        "--strict",
        action="store_true",
        help="fail closed to FULL if base git diff fails or a changed Go package directory was deleted",
    )
    parser.add_argument(
        "--base",
        default=None,
        help="git base ref to diff against (defaults to PREFLIGHT_BASE or origin/main)",
    )
    args = parser.parse_args(argv)
    base = args.base or os.environ.get("PREFLIGHT_BASE", "origin/main")
    strict = args.strict or args.with_rdeps
    force_full = _truthy(os.environ.get("PREFLIGHT_FULL_LINT"))
    if strict:
        paths = collect_paths_strict(ROOT, base)
        if paths is None:
            print("FULL")
            return 0
    else:
        paths = collect_paths(ROOT, base)
    decision = classify(
        paths,
        force_full=force_full,
        root=ROOT,
        with_rdeps=args.with_rdeps,
        strict_deleted=strict,
    )
    print(decision)
    return 0


if __name__ == "__main__":
    sys.exit(main())
