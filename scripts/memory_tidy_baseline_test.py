"""Unit tests for the memory tidy's rule-based baseline (memory_tidy_baseline.py)."""

from __future__ import annotations

import unittest
from unittest import mock

import memory_tidy_baseline as baseline


def fact(subject, predicate, obj, statement, key=None):
    return {
        "fact_key": key or f"{subject}|{predicate}|{obj}",
        "subject": subject,
        "predicate": predicate,
        "object": obj,
        "statement": statement,
        "valid_from": "2026-12-12 08:58:20.000",
    }


def export(facts, names=None, covered=True):
    names = names or sorted({f["subject"] for f in facts} | {f["object"] for f in facts})
    return {"covered": covered, "entities": [{"name": n, "kind": ""} for n in names], "facts": facts}


class ReportTest(unittest.TestCase):
    def test_an_empty_memory_reports_nothing(self):
        got = baseline.report(export([], names=[]))
        self.assertEqual(
            got,
            {
                "covered": True,
                "same_name": [],
                "longer_form": [],
                "predicates": [],
                "long_statements": [],
                "relative_dates": [],
                "multi_valued": [],
            },
        )

    def test_same_name_folds_case_accents_and_punctuation(self):
        names = [
            "Marco Rossi",
            "marco rossi",
            "Nicolò Bianchi",
            "Nicolo Bianchi",
            "ACME S.p.A.",
            "Acme SpA",
            "Luca Marchetti",
            "Luca Marchetta",
        ]
        got = baseline.report(export([], names=names))["same_name"]
        self.assertEqual(
            got, [["ACME S.p.A.", "Acme SpA"], ["Marco Rossi", "marco rossi"], ["Nicolo Bianchi", "Nicolò Bianchi"]]
        )

    def test_longer_form_is_a_legal_suffix_or_one_missing_name(self):
        names = [
            "Acme",
            "ACME S.p.A.",
            "Giulia",
            "Giulia Rossi",
            "Rossi",
            "Luca Marchetti",
            "Luca Marchetta",
            "Acme Holding Group",
        ]
        got = baseline.report(export([], names=names))["longer_form"]
        self.assertIn(["Acme", "ACME S.p.A."], got)
        self.assertIn(["Giulia", "Giulia Rossi"], got)
        self.assertIn(["Rossi", "Giulia Rossi"], got)
        self.assertNotIn(["Acme", "Acme Holding Group"], got)
        self.assertFalse(any("Luca Marchetta" in pair and "Luca Marchetti" in pair for pair in got))

    def test_predicates_flagged_by_shape_words_and_variants(self):
        facts = [
            fact("A", "works_at", "B", "A works at B."),
            fact("A", "lavora_presso", "B", "A lavora presso B."),
            fact("A", "Has Wife", "C", "A's wife is C."),
            fact("A", "decisione_architettuale", "D", "Decided D."),
            fact("A", "knows", "E", "A knows E."),
            fact("A", "know", "F", "A knows F."),
        ]
        got = baseline.report(export(facts))["predicates"]
        self.assertEqual(got, ["Has Wife", "decisione_architettuale", "know", "knows", "lavora_presso"])

    def test_long_statements_count_sentences_not_company_dots(self):
        facts = [
            fact("A", "works_at", "ACME S.p.A.", "Marco Rossi works at ACME S.p.A. since 2020. He leads sales."),
            fact("A", "lives_in", "Milano", "One. Two. Three."),
            fact("A", "likes", "Jazz", "x" * 301),
            fact("A", "knows", "Jr", "He met Bob Smith Jr. at Inc. events. Fine."),
        ]
        got = baseline.report(export(facts))["long_statements"]
        self.assertEqual([(f["predicate"], f["chars"]) for f in got], [("lives_in", 16), ("likes", 301)])

    def test_relative_dates_in_italian_and_english(self):
        facts = [
            fact("A", "bought", "Tesla", "Ieri Marco ha comprato una Tesla."),
            fact("A", "moved", "Roma", "Si è trasferito a Roma tre mesi fa."),
            fact("A", "visited", "Paris", "He visited Paris last week."),
            fact("A", "met", "Bob", "Met Bob 2 days ago."),
            fact("A", "born", "1980", "Born on 1980-05-02."),
            fact("A", "likes", "Oggiono", "A likes Oggiono."),
        ]
        got = {f["predicate"]: f["words"] for f in baseline.report(export(facts))["relative_dates"]}
        self.assertEqual(
            got, {"bought": ["ieri"], "moved": ["tre mesi fa"], "visited": ["last week"], "met": ["2 days ago"]}
        )

    def test_multi_valued_lists_two_live_objects_on_one_predicate(self):
        facts = [
            fact("Marco", "lives_in", "Milano", "Marco lives in Milano."),
            fact("Marco", "lives_in", "Torino", "Marco lives in Torino."),
            fact("Marco", "works_at", "Acme", "Marco works at Acme."),
        ]
        got = baseline.report(export(facts))["multi_valued"]
        self.assertEqual(got, [{"subject": "Marco", "predicate": "lives_in", "objects": ["Milano", "Torino"]}])

    def test_covered_is_carried_through(self):
        self.assertFalse(baseline.report(export([], names=[], covered=False))["covered"])


class ExportTest(unittest.TestCase):
    def test_export_reads_every_entity_once_and_keeps_live_facts(self):
        shared = fact("Marco", "works_at", "Acme", "Marco works at Acme.", key="k1")
        closed = dict(
            fact("Marco", "lavora_presso", "Acme", "Marco lavora presso Acme.", key="k0"),
            valid_to="2026-12-12 09:00:00.000",
        )
        calls = []

        def fake(aura, *args):
            calls.append(args)
            if args[0] == "entities":
                return {
                    "entities": [{"name": "Marco", "kind": "Person"}, {"name": "Acme", "kind": "Organisation"}],
                    "total": 3,
                }
            return {"facts": [shared, closed]}

        with mock.patch.object(baseline, "run_aura", side_effect=fake):
            got = baseline.export_memory("aura")
        self.assertEqual(calls[0], ("entities", "--limit", "100"))
        self.assertEqual([f["fact_key"] for f in got["facts"]], ["k1"])
        self.assertFalse(got["covered"])
        self.assertEqual([e["name"] for e in got["entities"]], ["Marco", "Acme"])


if __name__ == "__main__":
    unittest.main()
