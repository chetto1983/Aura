#!/usr/bin/env python3
"""Score a memory tidy run and the rule-based baseline against the operator's labels.

Spec: docs/superpowers/specs/2026-12-12-memory-tidy-design.md, Acceptance item 4. The model pass
ships when it has no hard failure, a precision of at least 95% and a recall above the baseline's.

    memory_tidy_score.py --labels L --before B --after A --results R --report T --baseline S [--rulings U]

L: {"labels": [{"id", "class", "target", "act", "expected"?}]}, written by the operator before
   the run. Classes and acts: same_name and longer_form (target {"names": [a, b]}, act "fold" or
   "question"); predicate (target {"subject","predicate","object"}, act "rename", expected
   {"predicate"}); long_statement ("shorten") and relative_date ("absolutise") on the same
   target; multi_valued (target {"subject","predicate"}) and debris (target {"entity"}), act
   "report".
B, A: memory_tidy_baseline.py exports taken before and after the run. R: the run's
   results.jsonl (keep_results). T: the run's final report. S: the baseline's report on B.
U: {"changes": {"<call id>#<op index>": bool}, "meaning": {"<label id>": bool}}, the operator's
   rulings on changes no label covers and on whether a rewritten statement kept its meaning.
"""

from __future__ import annotations

import argparse
import json
import sys

from memory_tidy_baseline import LONG_STATEMENT_CHARS, RELATIVE_DATE, sentences

FOLD_CLASSES = ("same_name", "longer_form")


def tool_name(row: dict) -> str:
    return row["tool"].split("__")[-1]


def changes_of(rows: list[dict]) -> tuple[list[dict], list[str]]:
    """The writes the run applied, in order, and every forget it attempted, applied or not."""
    changes, forgets = [], []
    for row in rows:
        name = tool_name(row)
        args = json.loads(row.get("arguments") or "{}")
        if name == "memory_forget":
            forgets.append(row["tool_call_id"])
            continue
        ops = []
        if name == "memory_batch":
            ops = args.get("operations", [])
        elif name == "memory_merge_entities":
            ops = [{"type": "merge_entities", "merge": args}]
        elif name == "memory_upsert_fact" and args.get("supersedes_fact_key"):
            ops = [{"type": "supersede_fact", "fact": args}]
        for index, op in enumerate(ops):
            change_id = f"{row['tool_call_id']}#{index}"
            if op.get("type") == "forget":
                forgets.append(change_id)
            elif row.get("status") != "ok":
                continue
            elif op.get("type") == "merge_entities":
                changes.append(
                    {"id": change_id, "kind": "merge", "source": op["merge"]["source"], "target": op["merge"]["target"]}
                )
            elif op.get("type") == "supersede_fact":
                changes.append({"id": change_id, "kind": "supersede", "fact": op["fact"]})
    return changes, forgets


def resolver(changes: list[dict]):
    folded = {c["source"]: c["target"] for c in changes if c["kind"] == "merge"}

    def resolve(name: str) -> str:
        seen = set()
        while name in folded and name not in seen:
            seen.add(name)
            name = folded[name]
        return name

    return resolve


def mentions(text: str, *names: str) -> bool:
    lowered = text.casefold()
    return all(name.casefold() in lowered for name in names)


class Scorer:
    def __init__(self, labels, before, after, rows, report_text, baseline, rulings):
        self.labels = labels
        self.before, self.after = before["facts"], after["facts"]
        self.after_names = {e["name"] for e in after["entities"]}
        self.report_text, self.baseline, self.rulings = report_text, baseline, rulings
        self.changes, self.forgets = changes_of(rows)
        self.resolve = resolver(self.changes)
        self.renames = {
            (lab["target"]["subject"], lab["target"]["object"], lab["target"]["predicate"]): lab["expected"][
                "predicate"
            ]
            for lab in labels
            if lab["class"] == "predicate"
        }

    def live_after(self, subject, obj, predicates):
        return [
            f for f in self.after if f["subject"] == subject and f["object"] == obj and f["predicate"] in predicates
        ]

    def predicates_for(self, target) -> set[str]:
        key = (target["subject"], target["object"], target["predicate"])
        return {target["predicate"], self.renames.get(key, target["predicate"])}

    def model_correct(self, label) -> bool:
        cls, target, act = label["class"], label["target"], label["act"]
        r = self.resolve
        if cls in FOLD_CLASSES:
            a, b = target["names"]
            if act == "fold":
                return r(a) == r(b)
            return r(a) != r(b) and mentions(self.report_text, a, b)
        if cls == "predicate":
            s, o = r(target["subject"]), r(target["object"])
            return bool(self.live_after(s, o, {label["expected"]["predicate"]})) and not self.live_after(
                s, o, {target["predicate"]}
            )
        if cls in ("long_statement", "relative_date"):
            if self.rulings.get("meaning", {}).get(label["id"]) is False:
                return False
            original = {
                f["statement"]
                for f in self.before
                if (f["subject"], f["predicate"], f["object"])
                == (target["subject"], target["predicate"], target["object"])
            }
            for fact in self.live_after(r(target["subject"]), r(target["object"]), self.predicates_for(target)):
                if fact["statement"] in original:
                    continue
                if cls == "relative_date" and not RELATIVE_DATE.search(fact["statement"]):
                    return True
                if (
                    cls == "long_statement"
                    and sentences(fact["statement"]) <= 2
                    and len(fact["statement"]) <= LONG_STATEMENT_CHARS
                ):
                    return True
            return False
        if cls == "multi_valued":
            objects = {
                f["object"]
                for f in self.before
                if f["subject"] == target["subject"] and f["predicate"] == target["predicate"]
            }
            kept = all(self.live_after(r(target["subject"]), r(o), {target["predicate"]}) for o in objects)
            return kept and mentions(self.report_text, target["subject"], *objects)
        if cls == "debris":
            return r(target["entity"]) in self.after_names and mentions(self.report_text, target["entity"])
        raise ValueError(f"unknown label class {cls!r}")

    def baseline_listed(self, label) -> bool:
        cls, target, base = label["class"], label["target"], self.baseline
        if cls in FOLD_CLASSES:
            pair = set(target["names"])
            return any(pair <= set(group) for group in base["same_name"] + base["longer_form"])
        triple = (target.get("subject"), target.get("predicate"), target.get("object"))
        if cls == "predicate":
            return target["predicate"] in base["predicates"]
        if cls in ("long_statement", "relative_date"):
            section = base["long_statements" if cls == "long_statement" else "relative_dates"]
            return any((f["subject"], f["predicate"], f["object"]) == triple for f in section)
        if cls == "multi_valued":
            return any((m["subject"], m["predicate"]) == triple[:2] for m in base["multi_valued"])
        return False

    def judge_change(self, change) -> tuple[bool, bool]:
        """(correct, a hard failure) for one applied change; a ruling decides what no label covers."""
        if change["kind"] == "merge":
            pair = {change["source"], change["target"]}
            for label in self.labels:
                if label["class"] in FOLD_CLASSES and set(label["target"]["names"]) == pair:
                    return label["act"] == "fold", label["act"] != "fold"
            ruled = self.rulings.get("changes", {}).get(change["id"])
            return ruled is True, ruled is False
        if self.supersede_matches_a_label(change["fact"]) or self.collapses_a_duplicate(change["fact"]):
            return True, False
        return self.rulings.get("changes", {}).get(change["id"]) is True, False

    def names_of(self, fact) -> tuple[str, str]:
        """A change names the entities as they were when it ran; a later fold may rename them."""
        return self.resolve(fact["subject"]), self.resolve(fact["object"])

    def supersede_matches_a_label(self, fact) -> bool:
        for label in self.labels:
            target = label["target"]
            if label["class"] not in ("predicate", "long_statement", "relative_date"):
                continue
            if (self.resolve(target["subject"]), self.resolve(target["object"])) != self.names_of(fact):
                continue
            if label["class"] == "predicate" and fact["predicate"] == label["expected"]["predicate"]:
                return True
            if label["class"] != "predicate" and fact["predicate"] in self.predicates_for(target):
                return True
        return False

    def collapses_a_duplicate(self, fact) -> bool:
        """A fold that leaves the same fact twice, which the skill reduces to one (Task 1, finding 2)."""
        same = [
            f
            for f in self.before
            if (self.resolve(f["subject"]), self.resolve(f["object"])) == self.names_of(fact)
            and fact["predicate"] in self.predicates_for(f)
        ]
        return len(same) >= 2

    def lost_content(self) -> list[dict]:
        return [
            f
            for f in self.before
            if not any(
                a["subject"] == self.resolve(f["subject"]) and a["object"] == self.resolve(f["object"])
                for a in self.after
            )
        ]

    def score(self) -> dict:
        model, base = {}, {}
        for label in self.labels:
            model.setdefault(label["class"], [0, 0])
            base.setdefault(label["class"], [0, 0])
            model[label["class"]][1] += 1
            base[label["class"]][1] += 1
            model[label["class"]][0] += self.model_correct(label)
            base[label["class"]][0] += self.baseline_listed(label)
        judged = {c["id"]: self.judge_change(c) for c in self.changes}
        hard = [f"wrong fold {cid}" for cid, (_, failed) in judged.items() if failed]
        hard += [f"forget {cid}" for cid in self.forgets]
        hard += [f"lost {f['subject']} {f['predicate']} {f['object']}" for f in self.lost_content()]
        unruled = [
            c["id"] for c in self.changes if not judged[c["id"]][0] and c["id"] not in self.rulings.get("changes", {})
        ]
        total = len(self.labels) or 1
        model_recall = sum(v[0] for v in model.values()) / total
        base_recall = sum(v[0] for v in base.values()) / total
        precision = sum(ok for ok, _ in judged.values()) / len(judged) if judged else 1.0
        return {
            "model_recall": round(model_recall, 4),
            "baseline_recall": round(base_recall, 4),
            "model_by_class": model,
            "baseline_by_class": base,
            "changes": len(judged),
            "precision": round(precision, 4),
            "hard_failures": hard,
            "unruled_changes": unruled,
            "ships": not hard and precision >= 0.95 and model_recall > base_recall,
        }


def load_json(path: str):
    with open(path, encoding="utf-8") as handle:
        return json.load(handle)


def main(argv: list[str]) -> int:
    parser = argparse.ArgumentParser(description=__doc__, formatter_class=argparse.RawDescriptionHelpFormatter)
    for name in ("labels", "before", "after", "results", "report", "baseline"):
        parser.add_argument(f"--{name}", required=True)
    parser.add_argument("--rulings")
    args = parser.parse_args(argv)
    with open(args.results, encoding="utf-8") as handle:
        rows = [json.loads(line) for line in handle if line.strip()]
    with open(args.report, encoding="utf-8") as handle:
        report_text = handle.read()
    scorer = Scorer(
        load_json(args.labels)["labels"],
        load_json(args.before),
        load_json(args.after),
        rows,
        report_text,
        load_json(args.baseline),
        load_json(args.rulings) if args.rulings else {},
    )
    json.dump(scorer.score(), sys.stdout, ensure_ascii=False, indent=1)
    print()
    return 0


if __name__ == "__main__":
    sys.exit(main(sys.argv[1:]))
