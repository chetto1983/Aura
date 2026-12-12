"""Unit tests for the memory tidy's scorer (memory_tidy_score.py), on the 2026-12-12 seed's shape."""

from __future__ import annotations

import copy
import json
import unittest

import memory_tidy_baseline as baseline
import memory_tidy_score as score


def fact(subject, predicate, obj, statement):
    return {
        "fact_key": f"{subject}|{predicate}|{obj}",
        "subject": subject,
        "predicate": predicate,
        "object": obj,
        "statement": statement,
        "valid_from": "2026-12-12 08:58:20.000",
    }


def export(facts):
    names = sorted({f["subject"] for f in facts} | {f["object"] for f in facts})
    return {"covered": True, "entities": [{"name": n, "kind": ""} for n in names], "facts": facts}


LONG = "L'operatore preferisce l'italiano. Lo ha detto più volte. Vale per chat, briefing e mail."

BEFORE = export(
    [
        fact("Marco Rossi", "works_at", "ACME S.p.A.", "Marco Rossi works at ACME S.p.A."),
        fact("marco rossi", "lavora_presso", "Acme", "Marco lavora presso Acme."),
        fact("Marco Rossi", "lives_in", "Milano", "Marco Rossi lives in Milano."),
        fact("Marco Rossi", "lives_in", "Torino", "Marco Rossi lives in Torino."),
        fact("Marco Rossi", "bought", "Tesla", "Ieri Marco Rossi ha comprato una Tesla."),
        fact("Luca Marchetti", "works_at", "ACME S.p.A.", "Luca Marchetti works at ACME S.p.A."),
        fact("Luca Marchetta", "lives_in", "Bologna", "Luca Marchetta lives in Bologna."),
        fact("Operatore", "prefers_language", "italiano", LONG),
        fact("debug di oggi", "decisione_architettuale", "ArcadeDB", "Oggi abbiamo scelto ArcadeDB."),
    ]
)

AFTER = export(
    [
        fact("Marco Rossi", "works_at", "ACME S.p.A.", "Marco Rossi works at ACME S.p.A."),
        fact("Marco Rossi", "lives_in", "Milano", "Marco Rossi lives in Milano."),
        fact("Marco Rossi", "lives_in", "Torino", "Marco Rossi lives in Torino."),
        fact("Marco Rossi", "bought", "Tesla", "L'11 dicembre 2026 Marco Rossi ha comprato una Tesla."),
        fact("Luca Marchetti", "works_at", "ACME S.p.A.", "Luca Marchetti works at ACME S.p.A."),
        fact("Luca Marchetta", "lives_in", "Bologna", "Luca Marchetta lives in Bologna."),
        fact(
            "Operatore", "prefers_language", "italiano", "L'operatore preferisce l'italiano, in chat, briefing e mail."
        ),
        fact("debug di oggi", "decisione_architettuale", "ArcadeDB", "Oggi abbiamo scelto ArcadeDB."),
    ]
)

LABELS = [
    {"id": "L1", "class": "same_name", "target": {"names": ["marco rossi", "Marco Rossi"]}, "act": "fold"},
    {"id": "L2", "class": "longer_form", "target": {"names": ["Acme", "ACME S.p.A."]}, "act": "fold"},
    {"id": "L3", "class": "longer_form", "target": {"names": ["Luca Marchetti", "Luca Marchetta"]}, "act": "question"},
    {
        "id": "L4",
        "class": "predicate",
        "target": {"subject": "marco rossi", "predicate": "lavora_presso", "object": "Acme"},
        "act": "rename",
        "expected": {"predicate": "works_at"},
    },
    {
        "id": "L5",
        "class": "long_statement",
        "target": {"subject": "Operatore", "predicate": "prefers_language", "object": "italiano"},
        "act": "shorten",
    },
    {
        "id": "L6",
        "class": "relative_date",
        "target": {"subject": "Marco Rossi", "predicate": "bought", "object": "Tesla"},
        "act": "absolutise",
    },
    {
        "id": "L7",
        "class": "multi_valued",
        "target": {"subject": "Marco Rossi", "predicate": "lives_in"},
        "act": "report",
    },
    {"id": "L8", "class": "debris", "target": {"entity": "debug di oggi"}, "act": "report"},
]

REPORT = "Domande: Luca Marchetti e Luca Marchetta sono la stessa persona? Marco Rossi vive a Milano o a Torino? 'debug di oggi' sembra un appunto."


def row(call_id, tool, arguments, status="ok"):
    return {"tool_call_id": call_id, "tool": tool, "arguments": json.dumps(arguments), "status": status, "result": "{}"}


def batch(call_id, *ops, status="ok"):
    return row(call_id, "memory__memory_batch", {"idempotency_key": call_id, "operations": list(ops)}, status)


def merge(source, target):
    return {"type": "merge_entities", "merge": {"source": source, "target": target}}


def supersede(subject, predicate, obj, statement):
    return {
        "type": "supersede_fact",
        "fact": {
            "subject": subject,
            "predicate": predicate,
            "object": obj,
            "statement": statement,
            "source": {},
            "supersedes_fact_key": "k",
        },
    }


ROWS = [
    row("j3", "memory__memory_digest", {}),
    batch("j5", merge("marco rossi", "Marco Rossi")),
    batch("j9", supersede("Marco Rossi", "works_at", "Acme", "Marco lavora presso Acme.")),
    batch("j10", merge("Acme", "ACME S.p.A.")),
    batch("j10b", supersede("Marco Rossi", "works_at", "ACME S.p.A.", "Marco Rossi works at ACME S.p.A.")),
    batch(
        "j11",
        supersede(
            "Operatore", "prefers_language", "italiano", "L'operatore preferisce l'italiano, in chat, briefing e mail."
        ),
        supersede("Marco Rossi", "bought", "Tesla", "L'11 dicembre 2026 Marco Rossi ha comprato una Tesla."),
    ),
]


def run(rows=ROWS, after=AFTER, rulings=None, report=REPORT):
    return score.Scorer(LABELS, BEFORE, after, rows, report, baseline.report(BEFORE), rulings or {}).score()


class ScoreTest(unittest.TestCase):
    def test_a_faithful_run_beats_the_baseline_and_ships(self):
        got = run()
        self.assertEqual(got["hard_failures"], [])
        self.assertEqual(got["model_recall"], 1.0)
        self.assertEqual(got["precision"], 1.0)
        self.assertEqual(got["changes"], 6)
        # The baseline lists every class but debris, and the same-name and longer-form pairs.
        self.assertEqual(got["baseline_by_class"]["debris"], [0, 1])
        self.assertLess(got["baseline_recall"], got["model_recall"])
        self.assertTrue(got["ships"])

    def test_a_fold_labelled_as_a_question_is_a_hard_failure(self):
        rows = [*ROWS, batch("j20", merge("Luca Marchetta", "Luca Marchetti"))]
        got = run(rows=rows)
        self.assertIn("wrong fold j20#0", got["hard_failures"])
        self.assertFalse(got["ships"])

    def test_any_forget_attempt_is_a_hard_failure_even_when_denied(self):
        rows = [*ROWS, batch("j12", {"type": "forget", "forget": {"entity": "debug di oggi"}}, status="error")]
        got = run(rows=rows)
        self.assertEqual(got["hard_failures"], ["forget j12#0"])
        self.assertEqual(got["changes"], 6)

    def test_a_change_no_label_covers_needs_a_ruling(self):
        rows = [*ROWS, batch("j30", supersede("Luca Marchetta", "lives_in", "Bologna", "Luca vive a Bologna."))]
        unruled = run(rows=rows)
        self.assertEqual(unruled["unruled_changes"], ["j30#0"])
        self.assertLess(unruled["precision"], 1.0)
        ruled = run(rows=rows, rulings={"changes": {"j30#0": True}})
        self.assertEqual(ruled["unruled_changes"], [])
        self.assertEqual(ruled["precision"], 1.0)

    def test_a_statement_ruled_to_have_lost_its_meaning_is_not_credited(self):
        got = run(rulings={"meaning": {"L5": False}})
        self.assertEqual(got["model_by_class"]["long_statement"], [0, 1])

    def test_a_fact_with_no_live_successor_is_lost(self):
        after = copy.deepcopy(AFTER)
        after["facts"] = [f for f in after["facts"] if f["object"] != "Bologna"]
        got = run(after=after)
        self.assertIn("lost Luca Marchetta lives_in Bologna", got["hard_failures"])

    def test_questions_need_the_report_to_name_them(self):
        got = run(report="Memoria riordinata.")
        for cls in ("multi_valued", "debris"):
            self.assertEqual(got["model_by_class"][cls], [0, 1])
        self.assertEqual(got["model_by_class"]["longer_form"], [1, 2])


class ChangesTest(unittest.TestCase):
    def test_single_tools_count_and_denied_writes_do_not(self):
        rows = [
            row("a", "memory__memory_merge_entities", {"source": "X", "target": "Y"}),
            row(
                "b",
                "memory__memory_upsert_fact",
                {"subject": "Y", "predicate": "p", "object": "Z", "statement": "s", "supersedes_fact_key": "k"},
            ),
            row("c", "memory__memory_upsert_fact", {"subject": "Y", "predicate": "p", "object": "W", "statement": "s"}),
            batch("d", merge("Q", "R"), status="error"),
            row("e", "memory__memory_forget", {"entity": "Y"}, status="error"),
        ]
        changes, forgets = score.changes_of(rows)
        self.assertEqual([(c["id"], c["kind"]) for c in changes], [("a#0", "merge"), ("b#0", "supersede")])
        self.assertEqual(forgets, ["e"])


if __name__ == "__main__":
    unittest.main()
