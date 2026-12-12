#!/usr/bin/env python3
"""The memory tidy's dumb baseline: string rules over the live memory, no model.

Spec: docs/superpowers/specs/2026-12-12-memory-tidy-design.md (Decisions, "The baseline is the
gate"). The model pass ships only if it beats this on the operator's labelled memory.

    memory_tidy_baseline.py export [--aura PATH]   the live memory as JSON, through `aura memory`
    memory_tidy_baseline.py report EXPORT.json     the rule-based report, as JSON

The report has the sections the skill's report has, minus debris, which no string rule finds.
The English word list and the relative-date words were frozen on 2026-12-12, before any real
memory was read; changing them after that makes the acceptance in-sample.
"""

from __future__ import annotations

import argparse
import json
import re
import subprocess
import sys
import unicodedata
from collections import defaultdict

ENTITY_LIMIT = 100  # the memory server's cap on one listing (internal/arcadedb/client.go)

LEGAL_SUFFIXES = frozenset(
    (
     "spa", "srl", "srls", "sas", "snc", "sapa", "scarl", "inc", "ltd", "llc", "llp", "corp", "co", "plc",
     "gmbh", "ag", "sa", "sarl", "bv", "nv",
    )
)  # fmt: skip

# Function words, plus the relations a personal memory names most often. Frozen 2026-12-12.
ENGLISH_WORDS = frozenset(
    (
     "a", "about", "after", "an", "and", "as", "at", "before", "between", "by", "for", "from", "in", "into",
     "is", "of", "on", "or", "over", "than", "the", "to", "under", "up", "with", "within", "without", "has",
     "have", "had", "was", "are", "were", "be", "been", "being", "does", "did", "do", "works", "work",
     "worked", "working", "lives", "live", "lived", "living", "born", "died", "married", "knows", "know",
     "likes", "like", "liked", "loves", "love", "loved", "prefers", "prefer", "preferred", "wants", "want",
     "needs", "need", "owns", "own", "owned", "bought", "buys", "sold", "sells", "uses", "use", "used",
     "manages", "managed", "leads", "led", "reports", "reported", "founded", "founder", "member", "studied",
     "studies", "attends", "attended", "teaches", "taught", "visited", "visits", "moved", "moves", "speaks",
     "speak", "writes", "wrote", "reads", "read", "plays", "played", "drives", "drove", "travels", "travelled",
     "decided", "decides", "chose", "chooses", "agreed", "agrees", "plans", "planned", "scheduled", "meets",
     "met", "called", "calls", "wife", "husband", "partner", "spouse", "son", "daughter", "child", "children",
     "mother", "father", "parent", "parents", "brother", "sister", "sibling", "friend", "colleague", "boss",
     "manager", "employee", "client", "customer", "supplier", "company", "employer", "team", "role", "title",
     "job", "position", "department", "office", "home", "address", "city", "country", "language", "languages",
     "email", "phone", "birthday", "birth", "date", "name", "nickname", "age", "hobby", "hobbies", "channel",
     "notification", "notifications", "reminder", "reminders", "preference", "preferences", "style", "tone",
     "project", "projects", "product", "products", "tool", "tools", "stack", "database", "model", "provider",
     "account", "location", "located", "based", "headquartered", "part", "belongs", "belong", "related",
     "relation", "relationship",
    )
)  # fmt: skip

RELATIVE_DATE_PATTERNS = [
    r"\bieri\b",
    r"\boggi\b",
    r"\bdomani\b",
    r"\bdopodomani\b",
    r"\bl'altro ieri\b",
    r"\bstamattina\b",
    r"\bstasera\b",
    r"\bstanotte\b",
    r"\b(settimana|mese|anno) scors[oa]\b",
    r"\b(prossim[oa]) (settimana|mese|anno)\b",
    r"\b(settimana|mese|anno) prossim[oa]\b",
    r"\b(\d+|un|una|due|tre|qualche) (giorn[oi]|settiman[ae]|mes[ei]|ann[oi]) fa\b",
    r"\byesterday\b",
    r"\btoday\b",
    r"\btomorrow\b",
    r"\btonight\b",
    r"\bthis (morning|week|month|year)\b",
    r"\b(last|next) (week|month|year)\b",
    r"\b\d+ (days|weeks|months|years) ago\b",
]
RELATIVE_DATE = re.compile("|".join(RELATIVE_DATE_PATTERNS), re.IGNORECASE)

PREDICATE_SHAPE = re.compile(r"^[a-z]+(_[a-z]+)*$")
DOTTED_ABBREVIATION = re.compile(r"\b(?:[^\W\d_]{1,3}\.){2,}")
NAME_ABBREVIATION = re.compile(r"\b(?:inc|ltd|corp|co|jr|sr|dr|mr|mrs|ms|prof|ing|dott|sig|sig\.ra)\.", re.IGNORECASE)
SENTENCE_END = re.compile(r"[.!?](?:\s|$)")
LONG_STATEMENT_CHARS = 300


def fold_name(name: str) -> str:
    """Case, accents and punctuation folded; words kept apart by single spaces."""
    text = unicodedata.normalize("NFKD", name)
    text = "".join(ch for ch in text if not unicodedata.combining(ch)).casefold()
    text = re.sub(r"[^\w\s]", "", text)
    return " ".join(text.split())


def sentences(statement: str) -> int:
    text = NAME_ABBREVIATION.sub("x", DOTTED_ABBREVIATION.sub("x", statement))
    return max(1, len(SENTENCE_END.findall(text.strip())))


def longer_form(short: list[str], long: list[str]) -> bool:
    """long is short plus one legal suffix or one missing first or last name."""
    if not short or len(long) != len(short) + 1:
        return False
    return long[:-1] == short or long[1:] == short


def predicate_flagged(predicate: str, in_use: list[str]) -> bool:
    if not PREDICATE_SHAPE.match(predicate):
        return True
    if any(token not in ENGLISH_WORDS for token in predicate.split("_")):
        return True
    stem = predicate.replace("_", "").rstrip("s")
    return any(other != predicate and other.replace("_", "").rstrip("s") == stem for other in in_use)


def report(export: dict) -> dict:
    names = [entity["name"] for entity in export["entities"]]
    by_fold = defaultdict(list)
    for name in names:
        by_fold[fold_name(name)].append(name)
    same_name = sorted(sorted(group) for group in by_fold.values() if len(group) > 1)

    folded = sorted(by_fold)
    longer = []
    for short in folded:
        for long in folded:
            if longer_form(short.split(), long.split()):
                longer.append([by_fold[short][0], by_fold[long][0]])

    predicates = sorted({fact["predicate"] for fact in export["facts"]})
    flagged = [p for p in predicates if predicate_flagged(p, predicates)]

    long_statements, relative, objects = [], [], defaultdict(set)
    for fact in export["facts"]:
        ref = {key: fact[key] for key in ("subject", "predicate", "object", "fact_key")}
        statement = fact["statement"]
        if sentences(statement) > 2 or len(statement) > LONG_STATEMENT_CHARS:
            long_statements.append({**ref, "chars": len(statement)})
        words = sorted({match.group(0).lower() for match in RELATIVE_DATE.finditer(statement)})
        if words:
            relative.append({**ref, "words": words})
        objects[(fact["subject"], fact["predicate"])].add(fact["object"])
    multi = [
        {"subject": s, "predicate": p, "objects": sorted(o)} for (s, p), o in sorted(objects.items()) if len(o) > 1
    ]
    return {
        "covered": export.get("covered", True),
        "same_name": same_name,
        "longer_form": sorted(longer),
        "predicates": flagged,
        "long_statements": long_statements,
        "relative_dates": relative,
        "multi_valued": multi,
    }


def run_aura(aura: str, *args: str) -> dict:
    out = subprocess.run([aura, "memory", *args], capture_output=True, text=True, check=True).stdout
    return json.loads(out)


def export_memory(aura: str) -> dict:
    listing = run_aura(aura, "entities", "--limit", str(ENTITY_LIMIT))
    facts = {}
    for entity in listing["entities"]:
        for fact in run_aura(aura, "facts", entity["name"]).get("facts", []):
            if fact.get("valid_to"):
                continue
            key = fact.get("fact_key") or json.dumps(fact, sort_keys=True)
            facts[key] = {
                k: fact.get(k, "") for k in ("fact_key", "subject", "predicate", "object", "statement", "valid_from")
            }
    return {
        "covered": listing.get("total", len(listing["entities"])) <= len(listing["entities"]),
        "entities": [{"name": e["name"], "kind": e.get("kind", "")} for e in listing["entities"]],
        "facts": sorted(facts.values(), key=lambda f: (f["subject"], f["predicate"], f["object"], f["fact_key"])),
    }


def main(argv: list[str]) -> int:
    parser = argparse.ArgumentParser(description=__doc__, formatter_class=argparse.RawDescriptionHelpFormatter)
    sub = parser.add_subparsers(dest="command", required=True)
    exp = sub.add_parser("export")
    exp.add_argument("--aura", default="aura")
    rep = sub.add_parser("report")
    rep.add_argument("export")
    args = parser.parse_args(argv)
    if args.command == "export":
        result = export_memory(args.aura)
    else:
        with open(args.export, encoding="utf-8") as handle:
            result = report(json.load(handle))
    json.dump(result, sys.stdout, ensure_ascii=False, indent=1)
    print()
    return 0


if __name__ == "__main__":
    sys.exit(main(sys.argv[1:]))
