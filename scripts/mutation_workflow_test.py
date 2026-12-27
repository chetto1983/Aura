from __future__ import annotations

import copy
import json
import os
import pathlib
import re
import subprocess
import tempfile
import textwrap
import unittest

import critical_mutation_gate

REPO = pathlib.Path(__file__).resolve().parents[1]
GO_CACHE = "artifacts/go-mutation-cache"
SKILLS_CACHE = "artifacts/skills-mutation-cache"


def workflow_text(workflow: str) -> str:
    return (REPO / ".github/workflows" / workflow).read_text(encoding="utf-8")


def job_body(workflow: str, job: str) -> str:
    text = workflow_text(workflow)
    return re.split(r"\n  [A-Za-z0-9_-]+:\n", text.split(f"\n  {job}:\n", 1)[1], maxsplit=1)[0]


def job_steps(workflow: str, job: str) -> list[str]:
    return job_body(workflow, job).split("\n      - name:")[1:]


def step_index(steps: list[str], *needles: str) -> int:
    matches = [i for i, step in enumerate(steps) if all(needle in step for needle in needles)]
    if len(matches) != 1:
        raise AssertionError(f"expected one step with {needles}, found {len(matches)}")
    return matches[0]


def run_block(step: str) -> str:
    script = step.split("\n        run: |\n", 1)[1]
    return textwrap.dedent(re.split(r"\n(?! {10}|\n)", script, maxsplit=1)[0])


def matrix_values(body: str, field: str) -> list[str]:
    return re.findall(rf"^\s+(?:- )?{field}: (.+)$", body, re.MULTILINE)


class ConcurrencyTest(unittest.TestCase):
    """A push to master is never cancelled (docs/superpowers/specs/2026-12-05-ci-cycle-design.md).

    98 of 151 master runs from 2026-11-21 to 2026-12-05 were cancelled, 42 after 30 minutes or
    more, and a cancelled commit never gets a verdict. A pull request still cancels its stale runs.
    """

    def test_only_pull_requests_cancel_a_run_in_progress(self) -> None:
        for workflow in ("ci.yml", "skills.yml"):
            with self.subTest(workflow=workflow):
                block = workflow_text(workflow).split("\nconcurrency:\n", 1)[1].split("\n\n", 1)[0]
                self.assertIn("cancel-in-progress: ${{ github.event_name == 'pull_request' }}", block)


class StrykerJobTest(unittest.TestCase):
    def test_ci_reuses_stryker_incremental_results_across_commits(self) -> None:
        config = json.loads((REPO / "web/stryker.config.json").read_text(encoding="utf-8"))
        self.assertIs(config["incremental"], True)
        self.assertEqual(config["incrementalFile"], "reports/stryker-incremental.json")

        job = job_body("ci.yml", "web-mutation-stryker")
        self.assertIn("actions/cache/restore@", job)
        self.assertIn("actions/cache/save@", job)
        self.assertEqual(job.count("path: web/reports/stryker-incremental.json"), 2)
        self.assertIn("steps.stryker_toolchain.outputs.hash", job)
        self.assertIn("hashFiles('web/src/test/setup.ts')", job)
        self.assertIn("github.sha", job)
        self.assertIn("restore-keys:", job)

    def test_the_stryker_key_leaves_out_what_stryker_compares_itself(self) -> None:
        steps = job_steps("ci.yml", "web-mutation-stryker")
        step = steps[step_index(steps, "id: stryker_toolchain")]
        self.assertIn("shell: bash", step)
        script = run_block(step)
        lock = json.loads((REPO / "web/package-lock.json").read_text(encoding="utf-8"))
        stryker_config = (REPO / "web/stryker.config.json").read_text(encoding="utf-8")
        vitest_config = (REPO / "web/vitest.stryker.config.ts").read_text(encoding="utf-8")

        def key_with(lockfile: str, stryker: str = stryker_config, vitest: str = vitest_config) -> tuple[int, str]:
            with tempfile.TemporaryDirectory() as tmp:
                root = pathlib.Path(tmp)
                (root / "web").mkdir()
                (root / "web/package-lock.json").write_text(lockfile, encoding="utf-8")
                (root / "web/stryker.config.json").write_text(stryker, encoding="utf-8")
                (root / "web/vitest.stryker.config.ts").write_text(vitest, encoding="utf-8")
                output = root / "github_output"
                output.touch()
                # `shell: bash` runs the step as bash -eo pipefail.
                run = subprocess.run(
                    ["bash", "-eo", "pipefail", "-c", script],
                    cwd=root,
                    capture_output=True,
                    env={**os.environ, "GITHUB_OUTPUT": str(output)},
                )
                return run.returncode, output.read_text(encoding="utf-8")

        def bumped(package: str) -> str:
            copied = copy.deepcopy(lock)
            copied["packages"][f"node_modules/{package}"]["version"] += "-bumped"
            return json.dumps(copied)

        status, base = key_with(json.dumps(lock))
        self.assertEqual(status, 0)
        self.assertRegex(base, r"^hash=[0-9a-f]{16}\n$")
        for toolchain in ("vitest", "@stryker-mutator/core", "typescript"):
            status, key = key_with(bumped(toolchain))
            self.assertEqual(status, 0, toolchain)
            self.assertRegex(key, r"^hash=[0-9a-f]{16}\n$", toolchain)
            self.assertNotEqual(key, base, toolchain)
        same = json.dumps(lock)
        listed = json.loads(stryker_config)
        listed["mutate"].append("src/another.ts")
        opening = "const mutationTests = [\n"
        self.assertEqual(vitest_config.count(opening), 1)
        longer = vitest_config.replace(opening, opening + "  'src/another.test.ts',\n")
        self.assertEqual(key_with(bumped("zod")), (0, base))
        self.assertEqual(key_with(same, stryker=json.dumps(listed)), (0, base))
        self.assertEqual(key_with(same, vitest=longer), (0, base))
        for changed in (
            key_with(same, stryker=stryker_config.replace('"perTest"', '"all"')),
            key_with(same, vitest=vitest_config.replace("'jsdom'", "'happy-dom'")),
        ):
            self.assertEqual(changed[0], 0)
            self.assertNotEqual(changed[1], base)
        status, unreadable = key_with("{}")
        self.assertNotEqual(status, 0)
        self.assertEqual(unreadable, "")

    def test_the_stryker_job_hands_its_report_to_the_aggregate(self) -> None:
        steps = job_steps("ci.yml", "web-mutation-stryker")
        upload = steps[step_index(steps, "actions/upload-artifact@", "name: stryker-mutation")]
        self.assertIn("web/reports/mutation/mutation.json", upload)
        self.assertIn("web/reports/stryker-incremental.json", upload)
        self.assertLess(step_index(steps, "npm run mutation"), step_index(steps, "actions/upload-artifact@"))


class GoGroupJobTest(unittest.TestCase):
    def setUp(self) -> None:
        self.body = job_body("ci.yml", "go-mutation")
        self.steps = job_steps("ci.yml", "go-mutation")

    def test_the_groups_partition_every_go_scope(self) -> None:
        groups = [value.split() for value in matrix_values(self.body, "scopes")]
        scopes = [scope for group in groups for scope in group]
        self.assertEqual(sorted(scopes), sorted(critical_mutation_gate.GO_SCOPES))
        self.assertEqual(len(scopes), len(set(scopes)), "a scope is measured by two groups")
        # Each group is a runner. Five since 2026-12-05: two more runners halve the run, which
        # turn-reading's eight scopes in series had held at 70 minutes (spec 2026-12-05-ci-cycle).
        self.assertLessEqual(len(groups), 5, "each group is a runner; keep the job count small")

    def test_every_group_fits_the_runner_job_cap(self) -> None:
        timeouts = [int(value) for value in matrix_values(self.body, "timeout")]
        self.assertEqual(len(timeouts), len(matrix_values(self.body, "scopes")))
        for timeout in timeouts:
            self.assertLessEqual(timeout, 360, "GitHub cancels a hosted-runner job after 360 minutes")

    def test_a_failing_group_does_not_cancel_its_siblings(self) -> None:
        self.assertIn("fail-fast: false", self.body)

    def test_each_group_restores_measures_saves_its_own_cache_and_exports(self) -> None:
        restore = step_index(self.steps, "actions/cache/restore@", f"path: {GO_CACHE}")
        run = step_index(self.steps, "python3 scripts/critical_mutation_gate.py")
        save = step_index(self.steps, "actions/cache/save@", f"path: {GO_CACHE}")
        upload = step_index(self.steps, "actions/upload-artifact@")
        self.assertLess(restore, run)
        self.assertLess(run, save)
        self.assertLess(save, upload)
        self.assertIn("--measure-scopes ${{ matrix.scopes }}", self.steps[run])
        self.assertIn(f"--go-cache-dir {GO_CACHE}", self.steps[run])
        self.assertIn("--export-dir artifacts/go-mutation-group", self.steps[run])
        self.assertIn("name: go-mutation-${{ matrix.group }}", self.steps[upload])
        self.assertIn("if: always()", self.steps[upload])

    def test_each_group_restores_its_own_key_then_falls_back_to_the_group_then_any_entry(self) -> None:
        step = self.steps[step_index(self.steps, "actions/cache/restore@", f"path: {GO_CACHE}")]
        prefix = "go-mutation-v1-${{ runner.os }}-"
        self.assertIn("id: go_mutation_cache", step)
        self.assertIn(
            f"key: {prefix}${{{{ matrix.group }}}}-${{{{ github.sha }}}}-${{{{ github.run_attempt }}}}", step
        )
        listed = re.search(r"restore-keys: \|\n((?: {12}.+\n?)+)", step).group(1)
        self.assertEqual(
            [line.strip() for line in listed.splitlines()],
            [f"{prefix}${{{{ matrix.group }}}}-", prefix],
        )

    def test_each_group_saves_on_cancel_under_the_key_it_restored_with(self) -> None:
        step = self.steps[step_index(self.steps, "actions/cache/save@", f"path: {GO_CACHE}")]
        # !cancelled() is false once a push cancels the run, and the measurements would be lost.
        self.assertIn("if: always() && steps.go_mutation_cache.outputs.cache-hit != 'true'", step)
        self.assertNotIn("cancelled()", step)
        self.assertIn("key: ${{ steps.go_mutation_cache.outputs.cache-primary-key }}", step)


class AggregateJobTest(unittest.TestCase):
    def setUp(self) -> None:
        self.body = job_body("ci.yml", "web-mutation")
        self.steps = job_steps("ci.yml", "web-mutation")

    def test_the_aggregate_keeps_its_name_and_runs_after_both_producers(self) -> None:
        self.assertIn("name: Critical mutation testing (each boundary >= 70% killed)", self.body)
        self.assertRegex(self.body, r"needs: \[web-mutation-stryker, go-mutation\]")
        # A skipped aggregate would read as a green check; it must run and fail closed.
        self.assertIn("if: ${{ !cancelled() }}", self.body)

    def test_the_aggregate_reads_every_group_and_never_measures(self) -> None:
        go = step_index(self.steps, "actions/download-artifact@", "pattern: go-mutation-*")
        self.assertIn("merge-multiple: true", self.steps[go])
        self.assertIn(f"path: {GO_CACHE}", self.steps[go])
        stryker = step_index(self.steps, "actions/download-artifact@", "name: stryker-mutation")
        self.assertIn("path: web/reports", self.steps[stryker])
        run = step_index(self.steps, "python3 scripts/critical_mutation_gate.py")
        self.assertIn("--require-measured", self.steps[run])
        self.assertIn(f"--go-cache-dir {GO_CACHE}", self.steps[run])
        self.assertLess(max(go, stryker), run)

    def test_the_aggregate_neither_saves_nor_looks_up_the_cache(self) -> None:
        # Each group saves its own entries; a save here would only run when nothing was cancelled.
        self.assertNotIn("actions/cache", self.body)
        self.assertNotIn("lookup-only", self.body)

    def test_the_evidence_artifact_carries_exactly_one_report(self) -> None:
        upload = self.steps[step_index(self.steps, "actions/upload-artifact@", "name: critical-mutation")]
        self.assertEqual(upload.count("mutation-report.json"), 1)


class SkillsMutationJobTest(unittest.TestCase):
    def setUp(self) -> None:
        self.body = job_body("skills.yml", "skills-mutation")
        self.steps = job_steps("skills.yml", "skills-mutation")

    def test_the_gate_job_no_longer_mutates(self) -> None:
        gate = job_body("skills.yml", "skills-gate")
        self.assertNotIn("go-mutesting", gate)
        self.assertNotIn(SKILLS_CACHE, gate)

    def test_both_jobs_share_one_environment(self) -> None:
        # GOFLAGS and the DSNs are fingerprint and test inputs: one definition, no drift.
        text = workflow_text("skills.yml")
        self.assertEqual(text.count("AURA_DB_URL:"), 1)
        self.assertLess(text.index("AURA_DB_URL:"), text.index("\njobs:"))

    def test_each_file_measures_against_a_migrated_postgres_with_its_own_cache(self) -> None:
        self.assertIn("fail-fast: false", self.body)
        self.assertEqual(
            sorted(matrix_values(self.body, "args")),
            ["--advisory internal/skills/writer.go", "internal/skills/validator.go"],
        )
        restore = step_index(self.steps, "actions/cache/restore@", f"path: {SKILLS_CACHE}")
        database = step_index(self.steps, "make db-up", "go run ./cmd/aura db migrate")
        run = step_index(self.steps, "python3 scripts/go_mutation_cache.py")
        save = step_index(self.steps, "actions/cache/save@", f"path: {SKILLS_CACHE}")
        self.assertLess(restore, run)
        self.assertLess(database, run)
        self.assertLess(run, save)
        self.assertIn("${{ matrix.name }}-${{ github.sha }}", self.steps[restore])
        self.assertIn('GOFLAGS: "-tags=db_integration"', self.steps[run])
        self.assertIn(f"--cache-dir {SKILLS_CACHE}", self.steps[run])
        self.assertIn("${{ matrix.args }}", self.steps[run])
        self.assertIn("if: always()", self.steps[save])
        self.assertIn("cache-hit != 'true'", self.steps[save])


if __name__ == "__main__":
    unittest.main()
