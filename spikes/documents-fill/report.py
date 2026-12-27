"""Replays the arrival orders over the stored answers and prints the tables of FINDINGS.md.

Every arm is a function of (documents already confirmed, the document in hand) that returns a value and a
confidence. A threshold turns a low confidence into "left empty". Thresholds are chosen on batch-A documents in
seeds 6-10 (frozen.json, cost_rule) and reported on batches B and C in seeds 1-5; "all 62" gives each half the
threshold chosen on the other.

usage: report.py [type|sender|date|tags|tagcurve|names|sure|curve|chrono|whole|held|facts|wordings|errors <field> <arm>]
"""
import itertools
import json
import sys
from collections import defaultdict

import corpus
from decide_arm import date_question, known_question, line_question, near, request_key, tag_question, type_question, variant

DOCS = corpus.load()
GRID = corpus.FROZEN["grid"]
NEIGHBOURS = corpus.FROZEN["neighbours"]
MATRIX = json.loads((corpus.RESULTS / "similarity.json").read_text())["matrix"]
ORDERS = {s: corpus.order(DOCS, s) for s in [corpus.CHRONOLOGICAL, *corpus.SEEDS]}
TUNE, REPORT = range(6, 11), range(1, 6)
STEPS = ((0, 5), (6, 10), (11, 20), (21, 40), (41, 61))
TYPE_NAMES = [e["name"] for e in corpus.STARTER["types"]]


def rows_of(path):
    return [json.loads(line) for line in (corpus.RESULTS / path).open(encoding="utf-8")]


DECISIONS = {(r["kind"], r["key"]): r for r in rows_of("decisions.jsonl")}
LEARNED = {name: {(r["seed"], r["n"]): r for r in rows_of(f"learn-{name}.jsonl")} for name in ("mlp", "nb", "lr", "lr-plain")
           if (corpus.RESULTS / f"learn-{name}.jsonl").exists()}


def asked(kind, i, question):
    return DECISIONS[(kind, request_key(i, question))]


class Case:
    """One document arriving: `n` documents are confirmed before it."""

    def __init__(self, seed, n):
        self.seed, self.n, self.i = seed, n, ORDERS[seed][n]
        self.doc, self.known = DOCS[self.i], ORDERS[seed][:n]
        self.senders = {DOCS[j]["correspondent"] for j in self.known}


CASES = {s: [Case(s, n) for n in range(len(DOCS))] for s in ORDERS}


# --- arms ------------------------------------------------------------------------------------------------------------
def learned(name, field):
    return lambda c: tuple(LEARNED[name][(c.seed, c.n)][field]) if c.n else (None, 0)


def vote(key):
    def arm(c):
        closest = near(MATRIX[c.i], c.known, NEIGHBOURS["vote_k"])
        if not closest:
            return None, 0
        weight, best = defaultdict(float), defaultdict(float)
        for j in closest:
            weight[DOCS[j][key]] += MATRIX[c.i][j]
            best[DOCS[j][key]] = max(best[DOCS[j][key]], MATRIX[c.i][j])
        winner = max(weight, key=weight.get)
        return winner, best[winner]
    return arm


def d1_type(kind):
    base, how = kind.split("@")
    question = variant(type_question(described=base == "type"), base, how)
    return lambda c: tuple(asked(kind, c.i, question)["top"][0])


def named(names):
    def arm(c):
        found = corpus.name_in_text(names(c), c.doc["text"])
        return found, 1 if found else 0
    return arm


def d1_known(kind):
    def arm(c):
        ids = near(MATRIX[c.i], c.known, NEIGHBOURS["narrow_k"]) if kind == "known-near" else c.known
        if not ids:
            return None, 0
        return tuple(asked(kind, c.i, known_question({DOCS[j]["correspondent"] for j in ids}))["top"][0])
    return arm


def d1_line(kind):
    told = kind.startswith("line-told")

    def arm(c):
        question = line_question(c.doc, told)
        question = variant(question, *kind.split("@")) if "@" in kind else question
        number, p = asked(kind, c.i, question)["top"][0]
        return corpus.pieces(c.doc["text"], corpus.OWNER if told else None)[int(number) - 1], p
    return arm


def rule_sender(owner, company=True):
    def arm(c):
        found = corpus.pieces(c.doc["text"], owner)
        return (corpus.first_company(c.doc["text"], owner) if company else found[0]) if found else None, 1
    return arm


def d1_date(c):
    if not corpus.dates(c.doc["text"]):
        return None, 0
    return tuple(asked("date-marked", c.i, date_question(c.doc, "marked"))["top"][0])


def first_date(c):
    found = corpus.dates(c.doc["text"])
    return (found[0]["iso"], 1) if found else (None, 0)


def then(first, second):
    """`first` where it reaches its own threshold, else `second` where it reaches its own."""
    return (first, second)


D1_TYPE, D1_NAMES = d1_type("type@brief-none"), d1_type("type-names@brief-none")
D1_LINE = d1_line("line-told@brief-none")
KNOWN_NAME = named(lambda c: c.senders)
ARMS = {
    "type": {
        "a. type's name in the text": named(lambda c: TYPE_NAMES),
        "b. MLP (Paperless)": learned("mlp", "type"),
        "b. naive Bayes": learned("nb", "type"),
        "b. logistic regression": learned("lr", "type"),
        "b. log. regression, no stemmer": learned("lr-plain", "type"),
        "c. d1, described list": D1_TYPE,
        "c. d1, names only": D1_NAMES,
        "d. 3 nearest, vote": vote("type"),
        "e. MLP, else d1": then(learned("mlp", "type"), D1_TYPE),
        "e. log. regression, else d1": then(learned("lr", "type"), D1_TYPE),
        "e. naive Bayes, else d1": then(learned("nb", "type"), D1_TYPE),
        "e. nearest, else d1": then(vote("type"), D1_TYPE),
        "e. d1, else log. regression": then(D1_TYPE, learned("lr", "type")),
        "e. name, else d1": then(named(lambda c: TYPE_NAMES), D1_TYPE),
        "e. log. regression, else d1 names": then(learned("lr", "type"), D1_NAMES),
        "e. d1 names, else log. regression": then(D1_NAMES, learned("lr", "type")),
    },
    "sender": {
        "a. known name in the text": KNOWN_NAME,
        "b. MLP (Paperless)": learned("mlp", "sender"),
        "b. naive Bayes": learned("nb", "sender"),
        "b. logistic regression": learned("lr", "sender"),
        "b. log. regression, no stemmer": learned("lr-plain", "sender"),
        "c. d1, all known senders": d1_known("known"),
        "c. d1, senders of the 5 nearest": d1_known("known-near"),
        "d. 3 nearest, vote": vote("correspondent"),
        "rule: first piece of text": rule_sender(None, company=False),
        "rule: first firm, owner unknown": rule_sender(None),
        "rule: first firm, owner told": rule_sender(corpus.OWNER),
        "d. d1 picks the piece, owner unknown": d1_line("line"),
        "d. d1 picks the piece, owner told": D1_LINE,
        "e. known name, else d1 piece (told)": then(KNOWN_NAME, D1_LINE),
        "e. known name, else rule (told)": then(KNOWN_NAME, rule_sender(corpus.OWNER)),
        "e. known name, else d1 known": then(KNOWN_NAME, d1_known("known")),
    },
    "date": {
        "a. first date": first_date,
        "rule: date after its cue word": lambda c: corpus.cued_date(c.doc["text"]),
        "b. d1 among the dates": d1_date,
        "e. cue word, else d1": then(lambda c: corpus.cued_date(c.doc["text"]), d1_date),
        "e. d1, else cue word": then(d1_date, lambda c: corpus.cued_date(c.doc["text"])),
    },
}


def truth(field, c):
    return c.doc[{"type": "type", "sender": "correspondent", "date": "date"}[field]]


def right(field, value, c):
    return corpus.names_party(value, truth(field, c)) if field == "sender" else value == truth(field, c)


# --- thresholds and counts -------------------------------------------------------------------------------------------
def answer(arm, thresholds, c):
    for part, t in zip(arm if isinstance(arm, tuple) else (arm,), thresholds):
        value, p = part(c)
        if value is not None and p >= t:
            return value
    return None


def outcome(field, arm, thresholds, c):
    value = answer(arm, thresholds, c)
    return 2 if value is None else 0 if right(field, value, c) else 1


def count(field, arm, thresholds, cases):
    out = [0, 0, 0]
    for c in cases:
        out[outcome(field, arm, thresholds, c)] += 1
    return out


def choose(field, arm, cases, cost=5):
    """The thresholds with the most right - cost*wrong; the higher ones on a tie."""
    parts = len(arm) if isinstance(arm, tuple) else 1
    table = []
    for c in cases:  # each part is computed once per case
        table.append([(None, 0) if v is None else (right(field, v, c), p)
                      for v, p in (part(c) for part in (arm if isinstance(arm, tuple) else (arm,)))])
    best = None
    for ts in itertools.product(GRID, repeat=parts):
        score = 0
        for row in table:
            said = next((ok for (ok, p), t in zip(row, ts) if ok is not None and p >= t), None)
            score += 0 if said is None else 1 if said else -cost
        if best is None or (score, ts) > best:
            best = (score, ts)
    return best[1]


def half(batches, seeds):
    return [c for s in seeds for c in CASES[s] if c.doc["batch"] in batches]


def fmt(counts):
    total = sum(counts) or 1
    return " / ".join(f"{100 * v / total:.0f}" for v in counts)


def ranged(field, arm, thresholds):
    per = [count(field, arm, thresholds, half("BC", [s])) for s in REPORT]
    return " · ".join(f"{min(x[k] for x in per)}–{max(x[k] for x in per)}" for k in range(3))


def crossfit(field, arm, cost=5):
    """(case, outcome) for all 62 documents in seeds 1-5, each half with the threshold of the other."""
    on_a, on_bc = choose(field, arm, half("A", TUNE), cost), choose(field, arm, half("BC", TUNE), cost)
    pairs = [(c, outcome(field, arm, on_a, c)) for c in half("BC", REPORT)]
    return pairs + [(c, outcome(field, arm, on_bc, c)) for c in half("A", REPORT)], on_a, on_bc


def tally(pairs):
    return [sum(o == k for _, o in pairs) for k in range(3)]


def main_table(field):
    print(f"\n### {field}\n\nRight / wrong / left empty, % of the arrivals.\n")
    print("| Arm | Threshold chosen on A | B+C, 33 documents x 5 orders | range over the orders, of 33 | "
          "chosen on B+C | all 62, each half with the other's threshold |\n|---|---|---|---|---|---|")
    for name, arm in ARMS[field].items():
        pairs, on_a, on_bc = crossfit(field, arm)
        show = lambda t: ", ".join(f"{x:g}" for x in t)
        print(f"| {name} | {show(on_a)} | {fmt(count(field, arm, on_a, half('BC', REPORT)))} | {ranged(field, arm, on_a)} | "
              f"{show(on_bc)} | {fmt(tally(pairs))} |")
    if field == "type" or field == "sender":
        print(f"| b. MLP at Paperless's own 0.3 | 0.3 fixed | "
              f"{fmt(count(field, learned('mlp', field), (0.3,), half('BC', REPORT)))} | "
              f"{ranged(field, learned('mlp', field), (0.3,))} | | "
              f"{fmt(count(field, learned('mlp', field), (0.3,), half('ABC', REPORT)))} |")


def bucket_table(field):
    key = {"type": "type", "sender": "correspondent"}.get(field)
    print(f"\n**{field}, by how many documents were confirmed before** (all 62, five orders)\n")
    print("| Arm | " + " | ".join(f"{a}–{b}" for a, b in STEPS) + " |\n|---|" + "---|" * len(STEPS))
    kept = {name: crossfit(field, arm)[0] for name, arm in ARMS[field].items()}
    for name, pairs in kept.items():
        cells = [fmt(tally([(c, o) for c, o in pairs if a <= c.n <= b])) for a, b in STEPS]
        print(f"| {name} | " + " | ".join(cells) + " |")
    if not key:
        return
    print(f"\n**{field}, by how many confirmed documents carried that very label**\n")
    print("| Arm | " + " | ".join(["0", "1", "2", "3–4", "5+"]) + " |\n|---|" + "---|" * 5)
    examples = lambda c: sum(DOCS[j][key] == c.doc[key] for j in c.known)
    for name, pairs in kept.items():
        cells = []
        for low, high in ((0, 0), (1, 1), (2, 2), (3, 4), (5, 99)):
            cells.append(fmt(tally([(c, o) for c, o in pairs if low <= examples(c) <= high])))
        print(f"| {name} | " + " | ".join(cells) + " |")
    sizes = [sum(low <= examples(c) <= high for c in half("ABC", REPORT)) for low, high in ((0, 0), (1, 1), (2, 2), (3, 4), (5, 99))]
    print("| arrivals | " + " | ".join(map(str, sizes)) + " |")


def curve(field):
    """Every threshold, no choice: B+C documents, seeds 1-5."""
    print(f"\n**{field}: right / wrong / empty at every threshold** (B+C, five orders, %)\n")
    print("| Arm | " + " | ".join(f"{t:g}" for t in GRID) + " |\n|---|" + "---|" * len(GRID))
    for name, arm in ARMS[field].items():
        if not isinstance(arm, tuple):
            print(f"| {name} | " + " | ".join(fmt(count(field, arm, (t,), half("BC", REPORT))) for t in GRID) + " |")


# --- tags ------------------------------------------------------------------------------------------------------------
def tag_learned(name):
    return lambda c, t: LEARNED[name][(c.seed, c.n)]["tags"].get(t, 0)


def tag_vote(c, t):
    closest = near(MATRIX[c.i], c.known, NEIGHBOURS["vote_k"])
    total = sum(MATRIX[c.i][j] for j in closest)
    return sum(MATRIX[c.i][j] for j in closest if t in DOCS[j]["tags"]) / total


def tag_d1(kind):
    return lambda c, t: asked(f"{kind}:{t}", c.i, tag_question(t, kind == "tag-described"))["p"]


def tag_then(first, second):
    """The higher of the two: a tag is given when either is sure enough."""
    return lambda c, t: max(first(c, t), second(c, t))


TAG_ARMS = {
    "never a tag": lambda c, t: 0,
    "a. tag's name in the text": lambda c, t: 1 if corpus.name_in_text([t], c.doc["text"]) else 0,
    "b. MLP (Paperless)": tag_learned("mlp"),
    "b. naive Bayes": tag_learned("nb"),
    "b. logistic regression": tag_learned("lr"),
    "b. log. regression, no stemmer": tag_learned("lr-plain"),
    "c. d1, described tags": tag_d1("tag-described"),
    "c. d1, names only": tag_d1("tag-name"),
    "d. 3 nearest, vote": tag_vote,
    "e. log. regression or d1": tag_then(tag_learned("lr"), tag_d1("tag-described")),
    "e. nearest or d1": tag_then(tag_vote, tag_d1("tag-described")),
}


def tag_counts(arm, threshold, cases):
    """found, missed (the tag exists already), missed (nobody has used it yet), false; documents exactly right."""
    out = [0, 0, 0, 0, 0]
    for c in cases:
        known = {t for j in c.known for t in DOCS[j]["tags"]}
        said = {t for t in known if arm(c, t) >= threshold}
        want = set(c.doc["tags"])
        out[0] += len(said & want)
        out[1] += len((want & known) - said)
        out[2] += len(want - known)
        out[3] += len(said - want)
        out[4] += said == want
    return out


def tag_choose(arm, cases):
    grid = [t for t in GRID if t] + [1.01]
    return max(grid, key=lambda t: ((r := tag_counts(arm, t, cases))[0] - 5 * r[3], t))


def tags_table():
    print("\n### tags\n\nThe tag must have been used on a confirmed document. Counts over B+C, five orders.\n")
    print("| Arm | Threshold chosen on A | tags found | missed | not yet existing | false | documents exactly right, % | "
          "per order | all 62: found / missed / false, exactly right % |\n|---|---|---|---|---|---|---|---|---|")
    cases = half("BC", REPORT)
    for name, arm in TAG_ARMS.items():
        t, back = tag_choose(arm, half("A", TUNE)), tag_choose(arm, half("BC", TUNE))
        r = tag_counts(arm, t, cases)
        per = [tag_counts(arm, t, half("BC", [s]))[4] for s in REPORT]
        both = [a + b for a, b in zip(r, tag_counts(arm, back, half("A", REPORT)))]
        shown = "never" if t > 1 else f"{t:g}"
        print(f"| {name} | {shown} | {r[0]} | {r[1]} | {r[2]} | {r[3]} | {100 * r[4] / len(cases):.0f} | {min(per)}–{max(per)} of 33 | "
              f"{both[0]} / {both[1]} / {both[3]}, {100 * both[4] / 310:.0f} |")


# --- the rest --------------------------------------------------------------------------------------------------------
def sure():
    """Abstention: the right type is not on the list at all."""
    print("\n**The true type taken off the list** (62 documents): a type is named all the same\n")
    print("| threshold | " + " | ".join(f"{t:g}" for t in GRID[1:]) + " |\n|---|" + "---|" * len(GRID[1:]))
    for name, kind in (("described list", "type-withheld@brief-none"), ("names only", "type-names-withheld@brief-none")):
        rows = [r for r in rows_of("decisions.jsonl") if r["kind"] == kind]
        print(f"| {name} | " + " | ".join(str(sum(r["top"][0][1] >= t for r in rows)) for t in GRID[1:]) + " |")


def names():
    """How clean the proposed name of a sender is: exactly the name (a legal form aside), or words around it."""
    print("\n**The name proposed for a sender** (62 documents, no threshold)\n")
    print("| Arm | right party | of which exactly the name | spellings proposed, for 15 senders |\n|---|---|---|---|")
    for name in ("rule: first piece of text", "rule: first firm, owner told", "d. d1 picks the piece, owner told"):
        said = [(c.doc["correspondent"], ARMS["sender"][name](c)[0]) for c in CASES[0]]
        good = [(want, v) for want, v in said if v and corpus.names_party(v, want)]
        exact = sum(corpus.core(v) == corpus.core(want) for want, v in good)
        print(f"| {name} | {len(good)} | {exact} | {len({' '.join(corpus.words(v)) for _, v in good})} |")


def tag_curve():
    print("\n**tags at every threshold** (B+C, five orders): found of 54 / false\n")
    print("| Arm | " + " | ".join(f"{t:g}" for t in GRID[1:]) + " |\n|---|" + "---|" * len(GRID[1:]))
    for name, arm in list(TAG_ARMS.items())[2:]:
        rows = [tag_counts(arm, t, half("BC", REPORT)) for t in GRID[1:]]
        print(f"| {name} | " + " | ".join(f"{r[0]} / {r[3]}" for r in rows) + " |")


def chrono():
    """The papers in the order of their dates, thresholds as chosen on A."""
    print("\n**In the order of their dates** (one order, 62 documents): right / wrong / empty\n")
    print("| Field | Arm | count |\n|---|---|---|")
    for field, arms in ARMS.items():
        for name, arm in arms.items():
            print(f"| {field} | {name} | {' / '.join(map(str, count(field, arm, choose(field, arm, half('A', TUNE)), CASES[0])))} |")


def known_name_on_top(c, tops=8):
    """After the fact: the known name looked for only in the first pieces, where a bank's movements do not reach."""
    top = "\n".join(corpus.pieces(c.doc["text"], corpus.OWNER)[:tops])
    found = corpus.name_in_text(c.senders, top)
    return found, 1 if found else 0


PASSES = {
    "Paperless: MLP at 0.3, first date": {
        "type": (learned("mlp", "type"), (0.3,)), "sender": (learned("mlp", "sender"), (0.3,)), "date": (first_date, (0,))},
    "no model: type's name, known name else rule, cue word": {
        "type": (ARMS["type"]["a. type's name in the text"], (0.5,)),
        "sender": (ARMS["sender"]["e. known name, else rule (told)"], (0.5, 0.5)),
        "date": (ARMS["date"]["rule: date after its cue word"], (0.95,))},
    "with learning behind: d1 names 0.8 else log. regression 0.7, the rest the same": {
        "type": (ARMS["type"]["e. d1 names, else log. regression"], (0.8, 0.7)),
        "sender": (then(known_name_on_top, rule_sender(corpus.OWNER)), (0.5, 0.5)),
        "date": (ARMS["date"]["e. cue word, else d1"], (0.95, 0.5))},
    "recommended: d1 names 0.8, known name on top else rule, cue word else d1 0.5": {
        "type": (D1_NAMES, (0.8,)),
        "sender": (then(known_name_on_top, rule_sender(corpus.OWNER)), (0.5, 0.5)),
        "date": (ARMS["date"]["e. cue word, else d1"], (0.95, 0.5))},
}


def whole():
    """Whole passes at fixed thresholds, all 62 documents in seeds 1-5: 310 arrivals."""
    print("\n**Whole passes, fixed thresholds** (62 documents, five orders): right / wrong / empty, %\n")
    print("| Pass | type | sender | date | all three right | at least one wrong |\n|---|---|---|---|---|---|")
    cases = half("ABC", REPORT)
    for name, fields in PASSES.items():
        got = {f: [outcome(f, arm, ts, c) for c in cases] for f, (arm, ts) in fields.items()}
        rows = list(zip(*got.values()))
        print(f"| {name} | " + " | ".join(fmt([v.count(k) for k in range(3)]) for v in got.values()) +
              f" | {100 * sum(set(r) == {0} for r in rows) / len(rows):.0f} | {100 * sum(1 in r for r in rows) / len(rows):.0f} |")
    print("\n| Pass, all three right / at least one wrong | " + " | ".join(f"{a}–{b}" for a, b in STEPS) + " |\n|---|" + "---|" * 5)
    for name, fields in PASSES.items():
        cells = []
        for a, b in STEPS:
            inside = [c for c in cases if a <= c.n <= b]
            rows = [[outcome(f, arm, ts, c) for f, (arm, ts) in fields.items()] for c in inside]
            cells.append(f"{100 * sum(set(r) == {0} for r in rows) / len(rows):.0f} / {100 * sum(1 in r for r in rows) / len(rows):.0f}")
        print(f"| {name.split(':')[0]} | " + " | ".join(cells) + " |")


def held_out_type():
    """List wording and threshold for the type, chosen on batch A alone with the withheld-type probe counted in."""
    print("\n**Type: list and threshold chosen on batch A, with the probe of the missing type counted**\n")
    print("| List | Threshold | A: score | A: right / wrong / empty | A: wrong with the type off the list | "
          "B+C: right / wrong / empty | B+C: wrong with the type off the list |\n|---|---:|---:|---:|---:|---:|---:|")
    rows = rows_of("decisions.jsonl")
    for name, arm, probe in (("described", D1_TYPE, "type-withheld@brief-none"), ("names only", D1_NAMES, "type-names-withheld@brief-none")):
        off = [(DOCS[r["doc"]]["batch"], r["top"][0][1]) for r in rows if r["kind"] == probe]
        for t in GRID:
            on = {b: count("type", arm, (t,), [c for c in CASES[0] if c.doc["batch"] in b]) for b in ("A", "BC")}
            bad = {b: sum(p >= t for batch, p in off if batch in b) for b in ("A", "BC")}
            show = lambda v: " / ".join(map(str, v))
            print(f"| {name} | {t:g} | {on['A'][0] - 5 * on['A'][1] - 5 * bad['A']} | {show(on['A'])} | {bad['A']} | {show(on['BC'])} | {bad['BC']} |")


def facts():
    """The single counts FINDINGS.md quotes, over the 62 documents."""
    every = CASES[0]
    show = lambda field, arm, t: " / ".join(map(str, count(field, arm, t, every)))
    print("\n**Single counts** (62 documents, right / wrong / empty)\n")
    for t in (0.5, 0.8):
        print(f"- type at {t}: names only {show('type', D1_NAMES, (t,))}, described {show('type', D1_TYPE, (t,))}")
    by_name = ARMS["type"]["a. type's name in the text"]
    both = [(outcome("type", D1_NAMES, (0.8,), c) == 0, outcome("type", by_name, (0.5,), c) == 0) for c in every]
    print(f"- type, right only by d1 names at 0.8: {both.count((True, False))}; only by the name in the text: {both.count((False, True))}")
    told = [corpus.pieces(c.doc["text"], corpus.OWNER) for c in every]
    print(f"- the sender is among the pieces offered in {sum(any(corpus.names_party(p, c.doc['correspondent']) for p in ps) for c, ps in zip(every, told))}")
    print(f"- the date is among the dates found in {sum(c.doc['date'] in [d['iso'] for d in corpus.dates(c.doc['text'])] for c in every)}")
    print(f"- date: cue word {show('date', ARMS['date']['rule: date after its cue word'], (0.95,))}, "
          f"d1 at 0.5 {show('date', d1_date, (0.5,))}, cue word else d1 {show('date', ARMS['date']['e. cue word, else d1'], (0.95, 0.5))}")
    agree = lambda c: (ARMS["sender"]["rule: first firm, owner told"](c)[0], 1) if ARMS["sender"]["rule: first firm, owner told"](c)[0] == D1_LINE(c)[0] else (None, 0)
    print(f"- sender where the rule and d1 name the same piece: {show('sender', agree, (0.5,))}")
    arrivals = half("ABC", REPORT)
    print(f"- known name, 310 arrivals: whole text {count('sender', KNOWN_NAME, (0.5,), arrivals)}, first 8 pieces {count('sender', known_name_on_top, (0.5,), arrivals)}")
    print("\nDates left empty by the last arm: " + "; ".join(
        f"{c.doc['file']} (due {c.doc['date']}, d1 {d1_date(c)[0]} at {d1_date(c)[1]})"
        for c in every if outcome("date", ARMS["date"]["e. cue word, else d1"], (0.95, 0.5), c) == 2))
    print("\n**Date by the number of options, d1 with no threshold and at 0.5**\n\n| Options | documents | no threshold | at 0.5 |\n|---|---:|---:|---:|")
    size = {r["doc"]: r["options"] for r in rows_of("decisions.jsonl") if r["kind"] == "date-marked"}
    for a, b in ((2, 2), (3, 5), (6, 10), (11, 99)):
        inside = [c for c in every if a <= size.get(c.i, 0) <= b]
        print(f"| {a}–{b} | {len(inside)} | " + " | ".join(" / ".join(map(str, count("date", d1_date, (t,), inside))) for t in (0, 0.5)) + " |")


def wordings():
    """The wordings compared on batch A."""
    print("\n**Wordings, batch A only** (29 documents)\n\n| Question | best named option right | 'none' above it | right / wrong at 0.5 |\n|---|---:|---:|---:|")
    kinds = defaultdict(list)
    for r in rows_of("decisions.jsonl"):
        d = DOCS[r["doc"]]
        base = r["kind"].split("@")[0]
        if d["batch"] != "A" or base not in ("type", "date", "date-marked", "line-told"):
            continue
        value, p = r["top"][0]
        good = value == d["type"] if base == "type" else value == d["date"] if base.startswith("date") else \
            corpus.names_party(corpus.pieces(d["text"], corpus.OWNER)[int(value) - 1], d["correspondent"])
        kinds[r["kind"]].append((good, p, r["none"]))
    for kind, x in kinds.items():
        print(f"| {kind} | {sum(g for g, _, _ in x)} | {sum(n > p for _, p, n in x)} | "
              f"{sum(g and p >= 0.5 for g, p, _ in x)} / {sum(not g and p >= 0.5 for g, p, _ in x)} |")


def errors(field, wanted_arm):
    for name, arm in ARMS[field].items():
        if name.startswith(wanted_arm):
            ts = choose(field, arm, half("A", TUNE))
            seen = defaultdict(int)
            for c in half("ABC", REPORT):
                if outcome(field, arm, ts, c) == 1:
                    seen[(c.doc["file"], truth(field, c), answer(arm, ts, c))] += 1
            print(name, ts)
            for k, v in sorted(seen.items(), key=lambda kv: -kv[1]):
                print("  ", v, *k, sep=" | ")


def main():
    wanted = sys.argv[1] if len(sys.argv) > 1 else "all"
    if wanted == "errors":
        return errors(sys.argv[2], sys.argv[3])
    for field in ARMS:
        if wanted in ("all", field):
            main_table(field)
            bucket_table(field)
        if wanted in ("all", "curve"):
            curve(field)
    for name, table in (("tags", tags_table), ("tagcurve", tag_curve), ("names", names), ("sure", sure),
                         ("chrono", chrono), ("whole", whole),
                        ("held", held_out_type), ("facts", facts), ("wordings", wordings)):
        if wanted in ("all", name):
            table()


if __name__ == "__main__":
    main()
