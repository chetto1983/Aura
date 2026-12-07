#!/usr/bin/env python3
"""Derives, or checks, the tests a Go mutation scope runs against each of its mutants.

A scope listed in go_mutation_test_selection.json runs each mutant against only the tests that can
observe its file (go_mutation_cache.py). This script derives that list from evidence. It works
on a `git archive` snapshot of one commit, never on the working tree, because go-mutesting rewrites
the target in place:

1. Coverage per test. One instrumented test binary of the package
   (go test -c -cover -coverpkg=./<package>) runs each top-level test alone with
   -test.coverprofile, and records the target's blocks each test executes.
2. The rule. A block executed by more than --setup-share of the tests is a setup block. In
   internal/agui each target has one: a single-block function that every Server-building test
   runs (registerSignInRoutes, newPIMAttemptLimiter, pimSecretMutationMeta). Every test that
   executes any other block is selected, since a mutant inside such a block can change only a
   test that runs it.
3. The probe. Coverage cannot attribute a mutant inside a setup block, or one on a line that no
   block holds (package-level declarations). Each such mutant (go-mutesting --no-exec) runs once
   against the full package (go test -json), and every top-level test that fails on it is
   selected too. On 5a7b403f0 the probe added a test to two of the three agui scopes.

    PYTHONPATH=scripts python3 scripts/derive_mutation_test_selection.py --write internal/agui/idempotency_pim.go

--write records the list, the commit and the target's sha256. The self-tests run drift(), which
fails once the target changes or once a test that the target's own _test.go files declare is
neither selected nor excluded with a reason: that is when a list has to be derived again.
"""

from __future__ import annotations

import argparse
import collections
import concurrent.futures
import difflib
import hashlib
import io
import json
import pathlib
import re
import shutil
import subprocess
import sys
import tarfile
import tempfile
from typing import Any

import go_mutation_cache

Block = tuple[int, int, int, int]

PROFILE_LINE = re.compile(r"^(\S+):(\d+)\.(\d+),(\d+)\.(\d+) \d+ (\d+)$")
DECLARED_TEST = re.compile(r"^func (Test[A-Za-z0-9_]*)\(t \*testing\.T\)", re.MULTILINE)
SAVED_INTO = re.compile(r'Save mutations into "([^"]+)"')
DERIVED_EXCLUSION = "executes only the setup block of the file and fails on no mutant coverage cannot attribute"


def sha256_of(path: pathlib.Path) -> str:
    return hashlib.sha256(path.read_bytes()).hexdigest()


def own_test_files(target: pathlib.Path) -> list[pathlib.Path]:
    directory = target.parent
    return sorted({*directory.glob(f"{target.stem}_test.go"), *directory.glob(f"{target.stem}_*_test.go")})


def declared_tests(files: list[pathlib.Path]) -> set[str]:
    # A file with a build constraint is not built by the go-mutation job, so its tests never run there.
    names: set[str] = set()
    for path in files:
        source = path.read_text(encoding="utf-8")
        if "//go:build" not in source.split("package ", 1)[0]:
            names.update(DECLARED_TEST.findall(source))
    return names


def drift(repo: pathlib.Path, relative_path: str, entry: dict[str, Any]) -> list[str]:
    target = repo / relative_path
    problems = []
    if sha256_of(target) != entry["target_sha256"]:
        problems.append(f"{relative_path} changed since {entry['derived_at_commit'][:12]}")
    selected = set(entry["tests"])
    excluded = entry.get("excluded", {})
    declared = declared_tests(own_test_files(target))
    for name in sorted(declared - selected - set(excluded)):
        problems.append(f"{name}, declared next to {relative_path}, is neither selected nor excluded")
    for name, reason in sorted(excluded.items()):
        if name in selected or not reason.strip():
            problems.append(f"excluded {name} is also selected or gives no reason")
        if name not in declared:
            problems.append(f"excluded {name} is no longer declared next to {relative_path}")
    return problems


def parse_profile(text: str, suffix: str) -> dict[Block, int]:
    blocks: dict[Block, int] = {}
    for line in text.splitlines():
        match = PROFILE_LINE.match(line)
        if match and match.group(1).endswith(suffix):
            block = tuple(int(value) for value in match.groups()[1:5])
            blocks[block] = max(blocks.get(block, 0), int(match.group(6)))  # type: ignore[index]
    return blocks


def covered_selection(hits: dict[str, set[Block]], setup_share: float) -> tuple[set[str], set[Block]]:
    counts = collections.Counter(block for blocks in hits.values() for block in blocks)
    setup = {block for block, count in counts.items() if count > setup_share * len(hits)}
    return {name for name, blocks in hits.items() if blocks - setup}, setup


def changed_lines(original: str, mutant: str) -> set[int]:
    lines: set[int] = set()
    matcher = difflib.SequenceMatcher(a=original.splitlines(), b=mutant.splitlines(), autojunk=False)
    for tag, start, end, _, _ in matcher.get_opcodes():
        if tag == "insert":
            lines.update((start, start + 1))  # between two lines: both may hold the statement
        elif tag != "equal":
            lines.update(range(start + 1, end + 1))
    return lines


def unattributable(lines: set[int], blocks: set[Block], setup: set[Block]) -> bool:
    for line in lines:
        holding = [block for block in blocks if block[0] <= line <= block[2]]
        if not holding or any(block in setup for block in holding):
            return True
    return False


def failing_tests(go_test_json: str) -> set[str]:
    names = set()
    for line in go_test_json.splitlines():
        try:
            event = json.loads(line)
        except ValueError:
            continue
        test = event.get("Test") or ""
        if event.get("Action") == "fail" and test and "/" not in test:
            names.add(test)
    return names


def run(command: list[str], cwd: pathlib.Path) -> str:
    completed = subprocess.run(command, cwd=cwd, text=True, capture_output=True, check=False)
    if completed.returncode != 0:
        raise RuntimeError(f"{' '.join(command)} failed: {(completed.stdout + completed.stderr)[-4000:]}")
    return completed.stdout


def snapshot(repo: pathlib.Path, rev: str, into: pathlib.Path) -> str:
    commit = run(["git", "rev-parse", f"{rev}^{{commit}}"], repo).strip()
    archive = subprocess.run(["git", "archive", "--format=tar", commit], cwd=repo, capture_output=True, check=True)
    with tarfile.open(fileobj=io.BytesIO(archive.stdout)) as tar:
        tar.extractall(into, filter="data")
    return commit


def coverage_per_test(root: pathlib.Path, relative_path: str, workers: int) -> tuple[dict[str, set[Block]], set[Block]]:
    package = pathlib.PurePosixPath(relative_path).parent.as_posix()
    package_dir = root / package
    binary = root / "selection.test"
    profiles = root / "selection-profiles"
    profiles.mkdir()
    run(["go", "test", "-c", "-cover", "-covermode=set", f"-coverpkg=./{package}", "-o", str(binary), f"./{package}"], root)
    names = [name for name in run([str(binary), "-test.list", "."], package_dir).split() if name.startswith("Test")]
    suffix = f"/{relative_path}"

    def profile_of(name: str) -> dict[Block, int]:
        profile = profiles / f"{name}.out"
        run([str(binary), f"-test.run=^{name}$", "-test.count=1", "-test.timeout=300s", f"-test.coverprofile={profile}"], package_dir)
        return parse_profile(profile.read_text(encoding="utf-8"), suffix)

    with concurrent.futures.ThreadPoolExecutor(workers) as pool:
        measured = dict(zip(names, pool.map(profile_of, names), strict=True))
    blocks = {block for profile in measured.values() for block in profile}
    hits = {name: {block for block, count in profile.items() if count > 0} for name, profile in measured.items()}
    return hits, blocks


def mutants(root: pathlib.Path, relative_path: str, executable: str) -> tuple[pathlib.Path, list[pathlib.Path]]:
    # Only --verbose names the directory the mutants are kept in.
    output = run([executable, "--no-exec", "--do-not-remove-tmp-folder", "--verbose", relative_path], root)
    saved = SAVED_INTO.search(output)
    if saved is None:
        raise RuntimeError(f"go-mutesting did not say where it saved the mutants of {relative_path}")
    directory = pathlib.Path(saved.group(1))
    name = pathlib.PurePosixPath(relative_path).name
    found = [path for path in directory.rglob(f"{name}.*") if path.suffix[1:].isdigit()]
    return directory, sorted(found, key=lambda path: int(path.suffix[1:]))


def killers(root: pathlib.Path, relative_path: str, mutant: pathlib.Path) -> set[str]:
    target = root / relative_path
    original = target.read_bytes()
    shutil.copyfile(mutant, target)
    try:
        package = pathlib.PurePosixPath(relative_path).parent.as_posix()
        command = ["go", "test", "-json", "-count=1", "-timeout=300s", f"./{package}"]
        completed = subprocess.run(command, cwd=root, text=True, capture_output=True, check=False)
    finally:
        target.write_bytes(original)
    return failing_tests(completed.stdout)


def derive(root: pathlib.Path, relative_path: str, args: argparse.Namespace, previous: dict[str, Any]) -> dict[str, Any]:
    target = root / relative_path
    target_sha = sha256_of(target)
    hits, blocks = coverage_per_test(root, relative_path, args.workers)
    covered, setup = covered_selection(hits, args.setup_share)
    print(f"{relative_path}: {len(covered)} of {len(hits)} tests execute a block other than the setup blocks {sorted(setup)}")
    selected = set(covered)
    directory, found = mutants(root, relative_path, go_mutation_cache.go_mutesting(args.go_mutesting))
    try:
        original = target.read_text(encoding="utf-8")
        for mutant in found:
            lines = changed_lines(original, mutant.read_text(encoding="utf-8"))
            if unattributable(lines, blocks, setup):
                killed_by = killers(root, relative_path, mutant)
                print(f"  probe {mutant.name} (lines {sorted(lines)}): {' '.join(sorted(killed_by)) or 'no failing test'}")
                selected |= killed_by
    finally:
        shutil.rmtree(directory, ignore_errors=True)
    print(f"  {len(selected) - len(covered)} added by the probe, {len(selected)} selected")
    reasons = previous.get("excluded", {})
    excluded = {
        name: reasons.get(name, DERIVED_EXCLUSION)
        for name in sorted(declared_tests(own_test_files(target)) - selected)
    }
    return {"derived_at_commit": args.commit, "target_sha256": target_sha, "tests": sorted(selected), "excluded": excluded}


def parse_args(argv: list[str] | None) -> argparse.Namespace:
    parser = argparse.ArgumentParser(description="derive a Go mutation scope's test selection")
    parser.add_argument("targets", nargs="+", help="Go files, relative to the repository root")
    parser.add_argument("--rev", default="HEAD", help="commit to derive on (default HEAD)")
    parser.add_argument("--workers", type=int, default=4)
    parser.add_argument("--setup-share", type=float, default=0.1, help="share of tests above which a block is setup")
    parser.add_argument("--go-mutesting")
    parser.add_argument("--write", action="store_true", help="record the result in the selection file")
    return parser.parse_args(argv)


def main(argv: list[str] | None = None) -> int:
    args = parse_args(argv)
    repo = pathlib.Path(__file__).resolve().parents[1]
    document = json.loads(go_mutation_cache.TEST_SELECTION_PATH.read_text(encoding="utf-8"))
    with tempfile.TemporaryDirectory(prefix="mutation-selection-") as tmp:
        root = pathlib.Path(tmp)
        args.commit = snapshot(repo, args.rev, root)
        for relative_path in args.targets:
            entry = derive(root, relative_path, args, document["selections"].get(relative_path, {}))
            document["selections"][relative_path] = entry
            print(json.dumps({relative_path: entry}, indent=2))
    if args.write:
        go_mutation_cache.TEST_SELECTION_PATH.write_text(json.dumps(document, indent=2) + "\n", encoding="utf-8")
    return 0


if __name__ == "__main__":
    sys.exit(main())
