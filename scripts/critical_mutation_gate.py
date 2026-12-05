#!/usr/bin/env python3
from __future__ import annotations

import argparse
import datetime as dt
import json
import pathlib
import shutil
import subprocess
import sys
import time
from collections.abc import Callable
from typing import Any

from evidence_metadata import candidate_commit
from go_mutation_cache import go_mutesting, measurer, provenance

GO_SCOPES = {
    "gateway": "internal/gateway/classify.go",
    "identity_isolation": "internal/identityctx/operator.go",
    "profile_validation": "internal/config/config_runtimeprofile.go",
    "sandbox": "internal/sandbox/usersandbox/egress.go",
    "media_clamp": "internal/mediagen/clamp.go",
    "media_watcher": "internal/mediagen/watcher_state.go",
    "pausable": "internal/pausable/context.go",
    "pausable_clock": "internal/pausable/clock.go",
    "elicitation_route": "internal/agent/mcptools/elicitation_route.go",
    "turn_reading": "internal/agent/llm_agent_turn_reading.go",
    "ssrf": "internal/netguard/netguard.go",
    "signin_flow": "internal/browserlogin/login.go",
    "signin_options": "internal/browserlogin/login_types.go",
    "signin_proxy": "internal/agui/signin_proxy.go",
    "decide_floor": "internal/pimwatch/ladder_model.go",
    "decide_tick": "internal/pimwatch/watcher_decide.go",
    "decide_wire": "internal/decide/wire.go",
    "task_message": "internal/agent/tools/task_message.go",
    "message_fire": "internal/cron/handlers/message.go",
    "lapsed_approval": "internal/cron/deliver_lapsed.go",
    "mail_repair": "internal/pimwatch/service_repair.go",
    "pim_account_relay": "internal/agui/connect_pim_account_api.go",
    "pim_secret_fingerprint": "internal/agui/idempotency_pim.go",
    "example_bank": "internal/examplebank/bank.go",
    "urgency_centroid": "internal/pimwatch/centroid.go",
    "shadow_report": "internal/pimwatch/shadow_report.go",
    "anthropic_request": "internal/llm/anthropic/request.go",
    "anthropic_stream": "internal/llm/anthropic/stream.go",
    "anthropic_cost": "internal/llm/anthropic/cost.go",
    "gateway_review": "internal/gateway/review.go",
    "parked_turn_run": "internal/runner/tool_approval_run.go",
    "parked_turn_open": "internal/runner/tool_approval_open.go",
    "call_review": "internal/agent/tools/call_review.go",
    "shell_review": "internal/agent/tools/shell_review.go",
    "document_trash": "internal/assets/filemanager_trash.go",
}
# The generation cockpit is scored on its own denominator as well as inside the
# aggregate: eight media files among thirty-odd others cannot carry survivors that a
# strong unrelated suite would average away.
MEDIA_FRONTEND_FILES = (
    "src/chat/artifacts/renderers/GeneratedImagePreview.tsx",
    "src/chat/artifacts/renderers/VideoPreview.tsx",
    "src/chat/artifacts/renderers/previewDispatch.tsx",
    "src/chat/generation/GenerationFrame.tsx",
    "src/chat/generation/GenerationToolDisplay.tsx",
    "src/chat/generation/generationState.ts",
    "src/components/image-generation.tsx",
    "src/components/image.tsx",
)
FRONTEND_SCOPE_IDS = frozenset({"frontend", "media_frontend"})
# The scopes this plan added (2026-09-16). A mutation report written before them is stale
# evidence, not a passing one — release readiness says so by name.
MEDIA_SCOPE_IDS = frozenset({"media_clamp", "media_watcher", "media_frontend"})
# Spelled out rather than derived from GO_SCOPES: a requirement computed from the thing it
# checks cannot catch that thing being deleted. The contract test pins the two lists together.
REQUIRED_SCOPE_IDS = frozenset(
    {
        "gateway",
        "identity_isolation",
        "profile_validation",
        "sandbox",
        "media_clamp",
        "media_watcher",
        "pausable",
        "pausable_clock",
        "elicitation_route",
        "turn_reading",
        "ssrf",
        "signin_flow",
        "signin_options",
        "signin_proxy",
        "decide_floor",
        "decide_tick",
        "decide_wire",
        "task_message",
        "message_fire",
        "lapsed_approval",
        "mail_repair",
        "pim_account_relay",
        "pim_secret_fingerprint",
        "example_bank",
        "urgency_centroid",
        "shadow_report",
        "anthropic_request",
        "anthropic_stream",
        "anthropic_cost",
        "gateway_review",
        "parked_turn_run",
        "parked_turn_open",
        "call_review",
        "shell_review",
        "document_trash",
        "frontend",
        "media_frontend",
    }
)
KILLED_STATUSES = ("Killed", "Timeout")
SURVIVED_STATUSES = ("Survived", "NoCoverage")


def normalized_report_path(path: str) -> str:
    cleaned = path.replace("\\", "/")
    for prefix in ("./", "web/"):
        if cleaned.startswith(prefix):
            cleaned = cleaned[len(prefix) :]
    return cleaned


def mutant_status_counts(file_report: Any) -> dict[str, int]:
    counts: dict[str, int] = {}
    if not isinstance(file_report, dict):
        return counts
    for mutant in file_report.get("mutants", []):
        if not isinstance(mutant, dict):
            continue
        status = str(mutant.get("status", "Unknown"))
        counts[status] = counts.get(status, 0) + 1
    return counts


def scored_mutants(counts: dict[str, int]) -> tuple[int, int]:
    killed = sum(counts.get(status, 0) for status in KILLED_STATUSES)
    survived = sum(counts.get(status, 0) for status in SURVIVED_STATUSES)
    return killed, survived


def selected_file_counts(
    files: dict[str, Any], only: tuple[str, ...] | None
) -> list[dict[str, int]]:
    if only is None:
        return [mutant_status_counts(body) for body in files.values()]
    indexed = {normalized_report_path(name): body for name, body in files.items()}
    missing = [name for name in only if name not in indexed]
    if missing:
        raise ValueError("Stryker report does not mutate: " + ", ".join(missing))
    selected = [(name, mutant_status_counts(indexed[name])) for name in only]
    # Per file, not just per scope: one `// Stryker disable all`, an empty mutants array or a
    # file that only produced CompileErrors contributes to neither side of the ratio, so its
    # seven neighbours would carry the score and the file would be silently unmeasured.
    unmeasured = [name for name, counts in selected if sum(scored_mutants(counts)) == 0]
    if unmeasured:
        raise ValueError("Stryker report scores no mutant for: " + ", ".join(unmeasured))
    return [counts for _, counts in selected]


def parse_frontend_report(
    path: pathlib.Path,
    max_age_hours: float = 24.0,
    only: tuple[str, ...] | None = None,
) -> dict[str, Any]:
    if max_age_hours <= 0:
        raise ValueError("frontend report max age must be positive")
    try:
        age_seconds = time.time() - path.stat().st_mtime
    except OSError as exc:
        raise ValueError(f"cannot stat Stryker report {path}: {exc}") from exc
    if age_seconds < -300 or age_seconds > max_age_hours * 60 * 60:
        raise ValueError(
            f"Stryker report is stale or future-dated ({age_seconds / 3600:.2f}h)"
        )
    try:
        report = json.loads(path.read_text(encoding="utf-8"))
    except (OSError, json.JSONDecodeError) as exc:
        raise ValueError(f"cannot read Stryker report {path}: {exc}") from exc
    if report.get("schemaVersion") != "1.0":
        raise ValueError("Stryker report schemaVersion must be 1.0")
    files = report.get("files")
    if not isinstance(files, dict):
        raise ValueError("Stryker report files are missing")
    counts: dict[str, int] = {}
    for file_counts in selected_file_counts(files, only):
        for status, count in file_counts.items():
            counts[status] = counts.get(status, 0) + count
    killed, survived = scored_mutants(counts)
    scored = killed + survived
    if scored == 0:
        raise ValueError("Stryker report has no scored mutants")
    excluded = sum(counts.values()) - scored
    return {
        "killed": killed,
        "survived": survived,
        "excluded": excluded,
        "score_percent": killed * 100 / scored,
        "status_counts": counts,
    }


def scope(scope_id: str, files: list[str], parsed: dict[str, Any]) -> dict[str, Any]:
    # `executed` is READ OFF the counts, never asserted: a scope that scored nothing says so
    # in the field release readiness reads back, instead of claiming it ran. A reused Go
    # scope carries the counts measured on its identical input closure.
    return {
        "id": scope_id,
        "executed": parsed["killed"] + parsed["survived"] > 0,
        "files": files,
        **parsed,
    }


def scope_failures(scopes: list[dict[str, Any]], minimum: float) -> list[str]:
    present = {item.get("id") for item in scopes}
    failures = [
        f"missing scope {name}" for name in sorted(REQUIRED_SCOPE_IDS - present)
    ]
    for item in scopes:
        scope_id = item.get("id")
        if item.get("executed") is not True or item.get("killed", 0) + item.get("survived", 0) == 0:
            failures.append(f"{scope_id} executed no mutants")
        elif item.get("score_percent", 0.0) < minimum:
            failures.append(f"{scope_id}={item['score_percent']:.2f}%")
    return failures


def write_report(path: pathlib.Path, report: dict[str, Any]) -> None:
    path.parent.mkdir(parents=True, exist_ok=True)
    path.write_text(json.dumps(report, indent=2) + "\n", encoding="utf-8")


def announce(scope_id: str, measured: dict[str, Any]) -> None:
    print(
        f"critical-mutation-gate: {scope_id} {measured['score_percent']:.2f}% "
        f"({provenance(measured)})",
        flush=True,
    )


def measure_group(args: argparse.Namespace, make_measurer: Callable[..., Any] = measurer) -> None:
    # One CI group job: measure (or reuse) only these scopes and export their entries for the
    # aggregate. The 70% verdict stays with the aggregate, which sees every scope.
    unknown = [scope_id for scope_id in args.measure_scopes if scope_id not in GO_SCOPES]
    if unknown:
        raise ValueError("unknown Go scope: " + ", ".join(unknown))
    repo = pathlib.Path(__file__).resolve().parents[1]
    cache_dir = args.go_cache_dir.resolve()
    export_dir = args.export_dir.resolve()
    measure_scope = make_measurer(
        go_mutesting(args.go_mutesting),
        repo,
        export_dir,
        cache_dir,
        [GO_SCOPES[scope_id] for scope_id in args.measure_scopes],
    )
    failures = []
    for scope_id in args.measure_scopes:
        try:
            announce(scope_id, measure_scope(scope_id, GO_SCOPES[scope_id]))
            shutil.copyfile(cache_dir / f"{scope_id}.json", export_dir / f"{scope_id}.json")
        except (RuntimeError, ValueError, OSError, subprocess.SubprocessError) as exc:
            failures.append(str(exc))
    if failures:
        raise RuntimeError("; ".join(failures))


def run(args: argparse.Namespace, make_measurer: Callable[..., Any] = measurer) -> dict[str, Any]:
    repo = pathlib.Path(__file__).resolve().parents[1]
    executable = go_mutesting(args.go_mutesting)
    output = args.output.resolve()
    log_dir = args.log_dir.resolve()
    report: dict[str, Any] = {
        "schema_version": 1,
        "generated_at": dt.datetime.now(dt.UTC).isoformat(),
        "candidate_commit": candidate_commit(repo),
        "passed": False,
        "minimum_score_percent": args.minimum,
        "scopes": [],
    }
    try:
        measure_scope = make_measurer(
            executable,
            repo,
            log_dir,
            args.go_cache_dir.resolve(),
            GO_SCOPES.values(),
            require_measured=args.require_measured,
        )
        for scope_id, relative_path in GO_SCOPES.items():
            measured = measure_scope(scope_id, relative_path)
            announce(scope_id, measured)
            report["scopes"].append(scope(scope_id, [relative_path], measured))
        frontend_report = args.frontend_report.resolve()
        report["scopes"].append(
            scope(
                "frontend",
                ["web/stryker.config.json"],
                parse_frontend_report(frontend_report, args.frontend_max_age_hours),
            )
        )
        report["scopes"].append(
            scope(
                "media_frontend",
                [f"web/{name}" for name in MEDIA_FRONTEND_FILES],
                parse_frontend_report(
                    frontend_report, args.frontend_max_age_hours, MEDIA_FRONTEND_FILES
                ),
            )
        )
        failures = scope_failures(report["scopes"], args.minimum)
        report["passed"] = not failures
        if failures:
            report["error"] = "mutation gate failed: " + ", ".join(failures)
    except Exception as exc:
        report["error"] = str(exc)
        write_report(output, report)
        raise
    write_report(output, report)
    if not report["passed"]:
        raise RuntimeError(str(report["error"]))
    return report


def parse_args(argv: list[str] | None = None) -> argparse.Namespace:
    parser = argparse.ArgumentParser(description="Aura critical-boundary mutation gate")
    parser.add_argument("--go-mutesting")
    mode = parser.add_mutually_exclusive_group()
    mode.add_argument(
        "--measure-scopes", nargs="+", metavar="SCOPE", help="measure only these Go scopes"
    )
    mode.add_argument(
        "--require-measured",
        action="store_true",
        help="run no mutant: every Go scope must already be measured for its current inputs",
    )
    parser.add_argument("--export-dir", type=pathlib.Path)
    parser.add_argument(
        "--frontend-report",
        type=pathlib.Path,
        default=pathlib.Path("web/reports/mutation/mutation.json"),
    )
    parser.add_argument(
        "--output",
        type=pathlib.Path,
        default=pathlib.Path("artifacts/production-readiness/mutation-report.json"),
    )
    parser.add_argument(
        "--log-dir",
        type=pathlib.Path,
        default=pathlib.Path("artifacts/production-readiness/mutation-logs"),
    )
    parser.add_argument(
        "--go-cache-dir",
        type=pathlib.Path,
        default=pathlib.Path("artifacts/go-mutation-cache"),
    )
    parser.add_argument("--frontend-max-age-hours", type=float, default=24.0)
    parser.add_argument("--minimum", type=float, default=70.0)
    args = parser.parse_args(argv)
    if (args.measure_scopes is None) != (args.export_dir is None):
        parser.error("--measure-scopes and --export-dir go together")
    return args


def main() -> int:
    args = parse_args()
    try:
        if args.measure_scopes:
            measure_group(args)
            return 0
        report = run(args)
    except (RuntimeError, ValueError, OSError, subprocess.SubprocessError) as exc:
        print(f"critical-mutation-gate: FAIL: {exc}", file=sys.stderr)
        return 1
    scores = ", ".join(
        f"{scope['id']}={scope['score_percent']:.2f}%" for scope in report["scopes"]
    )
    print(f"critical-mutation-gate: PASS: {scores}")
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
