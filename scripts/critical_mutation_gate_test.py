from __future__ import annotations

import json
import os
import pathlib
import re
import tempfile
import time
import unittest

import critical_mutation_gate
import go_mutation_cache

REPO = pathlib.Path(__file__).resolve().parents[1]

MEDIA_FRONTEND_TESTS = (
    "src/chat/artifacts/PreviewModal.test.tsx",
    "src/chat/artifacts/renderers/GeneratedImagePreview.test.tsx",
    "src/chat/artifacts/renderers/VideoPreview.test.tsx",
    "src/chat/generation/GenerationFrame.test.tsx",
    "src/chat/generation/GenerationToolDisplay.test.tsx",
    "src/chat/generation/generationState.test.ts",
    "src/chat/generation/generationThread.test.tsx",
)


def scored_scope(scope_id: str, killed: int = 8, survived: int = 2) -> dict[str, object]:
    scored = killed + survived
    # A scope that ran nothing reports a perfect score, which is exactly the shape the
    # gate must still reject.
    return {
        "id": scope_id,
        "executed": True,
        "killed": killed,
        "survived": survived,
        "score_percent": 100.0 if scored == 0 else killed * 100 / scored,
    }


def every_required_scope() -> list[dict[str, object]]:
    return [scored_scope(name) for name in sorted(critical_mutation_gate.REQUIRED_SCOPE_IDS)]


class GoMutationParserTest(unittest.TestCase):
    def test_sandbox_scope_is_a_compilable_policy_boundary(self) -> None:
        # The egress floor is the box's tenancy boundary. spec.go held the runtime policy
        # until gVisor was retired (2026-10-11) and now declares only types.
        self.assertEqual(
            critical_mutation_gate.GO_SCOPES["sandbox"],
            "internal/sandbox/usersandbox/egress.go",
        )

    def test_every_go_scope_has_code_to_mutate(self) -> None:
        # A scope left with only type declarations scores no mutant, which fails the gate in
        # CI: spec.go after the gVisor retirement (2026-10-11). Caught here, not 10 minutes in.
        for relative in critical_mutation_gate.GO_SCOPES.values():
            source = (REPO / relative).read_text(encoding="utf-8")
            self.assertRegex(source, r"(?m)^func ", relative)

    def test_media_boundaries_are_scoped_on_files_that_exist(self) -> None:
        self.assertEqual(
            critical_mutation_gate.GO_SCOPES["media_clamp"],
            "internal/mediagen/clamp.go",
        )
        self.assertEqual(
            critical_mutation_gate.GO_SCOPES["media_watcher"],
            "internal/mediagen/watcher_state.go",
        )
        for relative in critical_mutation_gate.GO_SCOPES.values():
            self.assertTrue((REPO / relative).is_file(), relative)

    def test_elicitation_boundaries_are_scoped(self) -> None:
        # The held clock and the request routing are the Go boundaries a form rests on. The
        # clock's half (hold accounting, expiry under its lock, the watch list) is its own file.
        self.assertEqual(
            critical_mutation_gate.GO_SCOPES["pausable"],
            "internal/pausable/context.go",
        )
        self.assertEqual(
            critical_mutation_gate.GO_SCOPES["pausable_clock"],
            "internal/pausable/clock.go",
        )
        self.assertIn("pausable_clock", critical_mutation_gate.REQUIRED_SCOPE_IDS)
        self.assertEqual(
            critical_mutation_gate.GO_SCOPES["elicitation_route"],
            "internal/agent/mcptools/elicitation_route.go",
        )

    def test_turn_reading_is_scoped(self) -> None:
        # The turn reading decides every turn's effort and the tools it preloads.
        self.assertEqual(
            critical_mutation_gate.GO_SCOPES["turn_reading"],
            "internal/agent/llm_agent_turn_reading.go",
        )

    def test_ssrf_is_scoped(self) -> None:
        # One classifier decides every outbound address: web_fetch, the MCP transport and
        # the browser URL check (2026-10-26).
        self.assertEqual(
            critical_mutation_gate.GO_SCOPES["ssrf"],
            "internal/netguard/netguard.go",
        )

    def test_signin_state_machine_and_proxy_are_scoped(self) -> None:
        expected = {
            "signin_flow": "internal/browserlogin/login.go",
            "signin_options": "internal/browserlogin/login_types.go",
            "signin_proxy": "internal/agui/signin_proxy.go",
        }
        for scope, relative in expected.items():
            with self.subTest(scope=scope):
                self.assertEqual(critical_mutation_gate.GO_SCOPES[scope], relative)
                self.assertIn(scope, critical_mutation_gate.REQUIRED_SCOPE_IDS)

    def test_the_decision_models_floor_tick_and_wire_are_scoped(self) -> None:
        expected = {
            "decide_floor": "internal/pimwatch/ladder_model.go",
            "decide_tick": "internal/pimwatch/watcher_decide.go",
            "decide_wire": "internal/decide/wire.go",
        }
        for scope, relative in expected.items():
            with self.subTest(scope=scope):
                self.assertEqual(critical_mutation_gate.GO_SCOPES[scope], relative)
                self.assertIn(scope, critical_mutation_gate.REQUIRED_SCOPE_IDS)

    def test_the_mail_repair_relay_and_secret_fingerprint_are_scoped(self) -> None:
        expected = {
            "mail_repair": "internal/pimwatch/service_repair.go",
            "pim_account_relay": "internal/agui/connect_pim_account_api.go",
            "pim_secret_fingerprint": "internal/agui/idempotency_pim.go",
        }
        for scope, relative in expected.items():
            with self.subTest(scope=scope):
                self.assertEqual(critical_mutation_gate.GO_SCOPES.get(scope), relative)
                self.assertIn(scope, critical_mutation_gate.REQUIRED_SCOPE_IDS)

    def test_the_urgency_shadow_files_are_scoped(self) -> None:
        # The centroid shadow's promotion gate reads these three (verification
        # 2026-11-03-urgency-centroid-shadow-live.md left their 70% open).
        expected = {
            "example_bank": "internal/examplebank/bank.go",
            "urgency_centroid": "internal/pimwatch/centroid.go",
            "shadow_report": "internal/pimwatch/shadow_report.go",
        }
        for scope, relative in expected.items():
            with self.subTest(scope=scope):
                self.assertEqual(critical_mutation_gate.GO_SCOPES.get(scope), relative)
                self.assertIn(scope, critical_mutation_gate.REQUIRED_SCOPE_IDS)

    def test_the_unified_approval_files_are_scoped(self) -> None:
        # Whether a gated call needs the operator and its card, and when a parked turn's accepted
        # calls run or close (plan 2026-11-27-unified-tool-approval, Task 11), and the tool-side
        # review that decides whether a call or a shell command parks (Task 16). Each is scored by
        # its package's unit tests: the mutation job has no Postgres.
        expected = {
            "gateway_review": "internal/gateway/review.go",
            "parked_turn_run": "internal/runner/tool_approval_run.go",
            "parked_turn_open": "internal/runner/tool_approval_open.go",
            "call_review": "internal/agent/tools/call_review.go",
            "shell_review": "internal/agent/tools/shell_review.go",
        }
        for scope, relative in expected.items():
            with self.subTest(scope=scope):
                self.assertEqual(critical_mutation_gate.GO_SCOPES.get(scope), relative)
                self.assertIn(scope, critical_mutation_gate.REQUIRED_SCOPE_IDS)

    def test_the_document_trash_is_scoped(self) -> None:
        # The purge is irreversible: what decides that a document is due, that it is still in the
        # trash, and that its bytes go before its record (plan 2026-12-04-documents-paperless-
        # behaviours, Task 5, and the final review's fix round). Scored by internal/assets' unit
        # tests: the mutation job has no ArcadeDB.
        self.assertEqual(
            critical_mutation_gate.GO_SCOPES.get("document_trash"),
            "internal/assets/filemanager_trash.go",
        )
        self.assertIn("document_trash", critical_mutation_gate.REQUIRED_SCOPE_IDS)

    def test_the_claude_route_files_are_scoped(self) -> None:
        # The request the Claude route sends, the stream it accepts as complete, and the
        # price and the log line each call leaves (plan 2026-11-27-anthropic-provider, Task 10).
        expected = {
            "anthropic_request": "internal/llm/anthropic/request.go",
            "anthropic_stream": "internal/llm/anthropic/stream.go",
            "anthropic_cost": "internal/llm/anthropic/cost.go",
        }
        for scope, relative in expected.items():
            with self.subTest(scope=scope):
                self.assertEqual(critical_mutation_gate.GO_SCOPES.get(scope), relative)
                self.assertIn(scope, critical_mutation_gate.REQUIRED_SCOPE_IDS)

    def test_the_scheduled_delivery_files_are_scoped(self) -> None:
        expected = {
            "task_message": "internal/agent/tools/task_message.go",
            "message_fire": "internal/cron/handlers/message.go",
            "lapsed_approval": "internal/cron/deliver_lapsed.go",
        }
        for scope, relative in expected.items():
            with self.subTest(scope=scope):
                self.assertEqual(critical_mutation_gate.GO_SCOPES.get(scope), relative)
                self.assertIn(scope, critical_mutation_gate.REQUIRED_SCOPE_IDS)

    def test_required_ids_and_go_scopes_cannot_drift(self) -> None:
        # REQUIRED_SCOPE_IDS is written out by hand on purpose. Deleting a boundary from
        # GO_SCOPES must fail the suite here rather than quietly delete its own requirement.
        self.assertEqual(
            critical_mutation_gate.REQUIRED_SCOPE_IDS
            - critical_mutation_gate.FRONTEND_SCOPE_IDS,
            set(critical_mutation_gate.GO_SCOPES),
        )
        self.assertTrue(
            critical_mutation_gate.MEDIA_SCOPE_IDS
            <= critical_mutation_gate.REQUIRED_SCOPE_IDS
        )

    def test_parses_killed_total_and_score(self) -> None:
        output = (
            "PASS \"/tmp/example.go.0\" with checksum abc\n"
            "FAIL \"/tmp/example.go.1\" with checksum def\n"
            "The mutation score is 0.750000 "
            "(3 passed, 1 failed, 2 duplicated, 1 skipped, total is 7)\n"
        )
        parsed = go_mutation_cache.parse_go_mutation_output(output)
        self.assertEqual(parsed["killed"], 3)
        self.assertEqual(parsed["survived"], 1)
        self.assertEqual(parsed["score_percent"], 75.0)

    def test_rejects_missing_or_inconsistent_summary(self) -> None:
        with self.assertRaisesRegex(ValueError, "summary"):
            go_mutation_cache.parse_go_mutation_output("PASS only")
        with self.assertRaisesRegex(ValueError, "score"):
            go_mutation_cache.parse_go_mutation_output(
                "mutation score is 0.900000 (3 passed, 1 failed, 0 duplicated, 0 skipped)"
            )


class ScopeContractTest(unittest.TestCase):
    def test_every_required_scope_at_threshold_passes(self) -> None:
        self.assertEqual(
            critical_mutation_gate.scope_failures(every_required_scope(), 70.0), []
        )

    def test_a_missing_scope_fails(self) -> None:
        for dropped in ("media_clamp", "media_watcher", "media_frontend"):
            with self.subTest(dropped=dropped):
                scopes = [
                    scope for scope in every_required_scope() if scope["id"] != dropped
                ]
                self.assertIn(
                    f"missing scope {dropped}",
                    critical_mutation_gate.scope_failures(scopes, 70.0),
                )

    def test_a_scope_with_zero_executed_mutants_fails(self) -> None:
        scopes = every_required_scope()
        scopes[0] = scored_scope(str(scopes[0]["id"]), killed=0, survived=0)
        self.assertIn(
            f"{scopes[0]['id']} executed no mutants",
            critical_mutation_gate.scope_failures(scopes, 70.0),
        )

    def test_a_scope_that_did_not_execute_fails(self) -> None:
        scopes = every_required_scope()
        scopes[0]["executed"] = False
        self.assertIn(
            f"{scopes[0]['id']} executed no mutants",
            critical_mutation_gate.scope_failures(scopes, 70.0),
        )

    def test_the_executed_flag_is_read_off_the_counts(self) -> None:
        measured = critical_mutation_gate.scope(
            "media_clamp", ["internal/mediagen/clamp.go"], {"killed": 7, "survived": 3}
        )
        self.assertIs(measured["executed"], True)
        empty = critical_mutation_gate.scope(
            "media_clamp", ["internal/mediagen/clamp.go"], {"killed": 0, "survived": 0}
        )
        self.assertIs(empty["executed"], False)
        self.assertIn(
            "media_clamp executed no mutants",
            critical_mutation_gate.scope_failures([empty], 70.0),
        )

    def test_a_scope_below_the_threshold_fails(self) -> None:
        scopes = every_required_scope()
        scopes[0] = scored_scope(str(scopes[0]["id"]), killed=6, survived=4)
        self.assertIn(
            f"{scopes[0]['id']}=60.00%",
            critical_mutation_gate.scope_failures(scopes, 70.0),
        )


class MediaFrontendScopeTest(unittest.TestCase):
    def test_stryker_mutates_every_media_file(self) -> None:
        config = json.loads(
            (REPO / "web/stryker.config.json").read_text(encoding="utf-8")
        )
        for relative in critical_mutation_gate.MEDIA_FRONTEND_FILES:
            self.assertIn(relative, config["mutate"])
            self.assertTrue((REPO / "web" / relative).is_file(), relative)

    def test_vitest_mutation_run_includes_the_media_suites(self) -> None:
        include = (REPO / "web/vitest.stryker.config.ts").read_text(encoding="utf-8")
        for relative in MEDIA_FRONTEND_TESTS:
            self.assertIn(f"'{relative}'", include)
            self.assertTrue((REPO / "web" / relative).is_file(), relative)

    def test_media_survivors_are_not_masked_by_the_aggregate(self) -> None:
        media = critical_mutation_gate.MEDIA_FRONTEND_FILES[0]
        report = {
            "schemaVersion": "1.0",
            "files": {
                name: {"mutants": [{"id": name, "status": "Killed"}] * 20}
                for name in ("src/unrelated.ts",)
            },
        }
        report["files"][media] = {
            "mutants": [{"id": "m1", "status": "Killed"}]
            + [{"id": "m2", "status": "Survived"}] * 6
        }
        for name in critical_mutation_gate.MEDIA_FRONTEND_FILES[1:]:
            report["files"][name] = {"mutants": [{"id": name, "status": "Killed"}]}
        with tempfile.TemporaryDirectory() as raw:
            path = pathlib.Path(raw) / "mutation.json"
            path.write_text(json.dumps(report), encoding="utf-8")
            aggregate = critical_mutation_gate.parse_frontend_report(path)
            scoped = critical_mutation_gate.parse_frontend_report(
                path, only=critical_mutation_gate.MEDIA_FRONTEND_FILES
            )
        self.assertGreaterEqual(aggregate["score_percent"], 70.0)
        self.assertLess(scoped["score_percent"], 70.0)

    def test_a_media_file_with_no_scored_mutant_fails(self) -> None:
        # The shape that used to pass: two of the eight files measured nothing — one silenced
        # with `// Stryker disable all`, one that produced no mutants at all — and the other
        # six carried the scope to 100%.
        silenced = critical_mutation_gate.MEDIA_FRONTEND_FILES[0]
        empty = critical_mutation_gate.MEDIA_FRONTEND_FILES[1]
        report: dict[str, object] = {"schemaVersion": "1.0", "files": {}}
        files = report["files"]
        assert isinstance(files, dict)
        for name in critical_mutation_gate.MEDIA_FRONTEND_FILES:
            files[name] = {"mutants": [{"id": name, "status": "Killed"}] * 5}
        files[silenced] = {"mutants": [{"id": "s", "status": "Ignored"}] * 4}
        files[empty] = {"mutants": []}
        with tempfile.TemporaryDirectory() as raw:
            path = pathlib.Path(raw) / "mutation.json"
            path.write_text(json.dumps(report), encoding="utf-8")
            with self.assertRaisesRegex(ValueError, "scores no mutant") as caught:
                critical_mutation_gate.parse_frontend_report(
                    path, only=critical_mutation_gate.MEDIA_FRONTEND_FILES
                )
            self.assertIn(silenced, str(caught.exception))
            self.assertIn(empty, str(caught.exception))
            # The aggregate is unaffected — which is exactly why the per-file check is needed.
            self.assertEqual(
                critical_mutation_gate.parse_frontend_report(path)["score_percent"], 100.0
            )

    def test_a_media_file_whose_mutants_all_failed_to_compile_fails(self) -> None:
        report: dict[str, object] = {"schemaVersion": "1.0", "files": {}}
        files = report["files"]
        assert isinstance(files, dict)
        for name in critical_mutation_gate.MEDIA_FRONTEND_FILES:
            files[name] = {"mutants": [{"id": name, "status": "Killed"}] * 5}
        broken = critical_mutation_gate.MEDIA_FRONTEND_FILES[2]
        files[broken] = {"mutants": [{"id": "c", "status": "CompileError"}] * 3}
        with tempfile.TemporaryDirectory() as raw:
            path = pathlib.Path(raw) / "mutation.json"
            path.write_text(json.dumps(report), encoding="utf-8")
            with self.assertRaisesRegex(ValueError, re.escape(broken)):
                critical_mutation_gate.parse_frontend_report(
                    path, only=critical_mutation_gate.MEDIA_FRONTEND_FILES
                )

    def test_a_media_file_absent_from_the_report_fails(self) -> None:
        report = {
            "schemaVersion": "1.0",
            "files": {"src/unrelated.ts": {"mutants": [{"id": "1", "status": "Killed"}]}},
        }
        with tempfile.TemporaryDirectory() as raw:
            path = pathlib.Path(raw) / "mutation.json"
            path.write_text(json.dumps(report), encoding="utf-8")
            with self.assertRaisesRegex(ValueError, "does not mutate"):
                critical_mutation_gate.parse_frontend_report(
                    path, only=critical_mutation_gate.MEDIA_FRONTEND_FILES
                )

    def test_report_paths_are_matched_through_the_project_root(self) -> None:
        self.assertEqual(
            critical_mutation_gate.normalized_report_path("web\\src\\components\\image.tsx"),
            "src/components/image.tsx",
        )


class FrontendMutationParserTest(unittest.TestCase):
    def test_stryker_config_emits_the_machine_readable_report(self) -> None:
        config = json.loads(
            (REPO / "web/stryker.config.json").read_text(encoding="utf-8")
        )
        self.assertIn("json", config["reporters"])
        self.assertEqual(
            config["jsonReporter"]["fileName"],
            "reports/mutation/mutation.json",
        )

    def test_scores_detected_and_undetected_mutants(self) -> None:
        report = {
            "schemaVersion": "1.0",
            "files": {
                "src/a.ts": {
                    "mutants": [
                        {"id": "1", "status": "Killed"},
                        {"id": "2", "status": "Timeout"},
                        {"id": "3", "status": "Survived"},
                        {"id": "4", "status": "NoCoverage"},
                        {"id": "5", "status": "Ignored"},
                    ]
                }
            },
        }
        with tempfile.TemporaryDirectory() as raw:
            path = pathlib.Path(raw) / "mutation.json"
            path.write_text(json.dumps(report), encoding="utf-8")
            parsed = critical_mutation_gate.parse_frontend_report(path)
        self.assertEqual(parsed["killed"], 2)
        self.assertEqual(parsed["survived"], 2)
        self.assertEqual(parsed["score_percent"], 50.0)
        self.assertEqual(parsed["excluded"], 1)

    def test_rejects_empty_scored_report(self) -> None:
        with tempfile.TemporaryDirectory() as raw:
            path = pathlib.Path(raw) / "mutation.json"
            path.write_text(
                json.dumps(
                    {
                        "schemaVersion": "1.0",
                        "files": {"src/a.ts": {"mutants": [{"status": "Ignored"}]}},
                    }
                ),
                encoding="utf-8",
            )
            with self.assertRaisesRegex(ValueError, "no scored mutants"):
                critical_mutation_gate.parse_frontend_report(path)

    def test_rejects_stale_machine_report(self) -> None:
        report = {
            "schemaVersion": "1.0",
            "files": {
                "src/a.ts": {"mutants": [{"id": "1", "status": "Killed"}]}
            },
        }
        with tempfile.TemporaryDirectory() as raw:
            path = pathlib.Path(raw) / "mutation.json"
            path.write_text(json.dumps(report), encoding="utf-8")
            stale = time.time() - 48 * 60 * 60
            os.utime(path, (stale, stale))
            with self.assertRaisesRegex(ValueError, "stale"):
                critical_mutation_gate.parse_frontend_report(path)


if __name__ == "__main__":
    unittest.main()
