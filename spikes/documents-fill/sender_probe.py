"""Three ways for a person with two own firms, unchanged, on the papers written last; and what each says when the
sender's name is not on the paper at all (a letterhead that is only a logo): the 56 papers with the lines that name
their correspondent taken out. usage: sender_probe.py ask|report"""
import json
import sys

import corpus
import fill
import round2
import sender_ways

PERSON, FIRMS = round2.OWN["own_person"], round2.OWN["own_firms"]


def kept(d, person=PERSON, firms=FIRMS):
    return fill.correspondent(fill.state_of(d["text"]), round2.ask, person, firms, ())


def other_party_only(d, person=PERSON, firms=FIRMS):
    """The kept way, with the own firm offered as a guess and never written as a value."""
    got = kept(d, person, firms)
    return None if got["value"] in firms else got["value"]


def swept(way, sure, after):
    return lambda d, person=PERSON, firms=FIRMS: sender_ways.decide(d["text"], person, firms, way, sure, after)


WAYS = {
    "one question, own firms offered with a mark": lambda d, person=PERSON, firms=FIRMS: sender_ways.marked(d["text"], person, firms),
    "own names out; else asked which own firm issued it, 0.4": swept(("masked", 8, True, "old none", True), 0.4, "ask"),
    "own names out; none → the own firm written first, 0.6": swept(("masked", 8, True, "new none", True), 0.6, "first"),
    "fill.py: the same, and who issued it": lambda d, person=PERSON, firms=FIRMS: kept(d, person, firms)["value"],
    "fill.py, the own firm only as a guess": other_party_only,
}


def score(cell):
    good, bad, _ = map(int, cell.split(" / "))
    return good - 5 * bad


def without_sender(d):
    lines = [x for x in d["text"].splitlines() if not corpus.names_party(x, d["correspondent"])]
    return {**d, "text": "\n".join(lines), "correspondent": None}


def main():
    round2.ONLINE = sys.argv[1] == "ask"
    read = lambda f: json.loads((corpus.HERE / f).read_text(encoding="utf-8"))["papers"]
    seen = [p for f in ("own_firms.json", "own_firms_more.json", "own_firms_third.json") for p in read(f)]
    last, aura = read("own_firms_last.json"), round2.sources()["Aura's text"]
    absent = [without_sender(d) for d in aura]
    print("Right / wrong / empty; score = right - 5 x wrong. In the last two columns the right answer is to stay empty.\n")
    print("| Way | the 30 papers it was built on | **the last 8, unseen** | score | the 56, one own firm | the 56 as this person | "
          "sender's name taken out, one own firm | the same as this person |\n|---|---:|---:|---:|---:|---:|---:|---:|")
    for name, way in WAYS.items():
        cell = lambda docs, *who: round2.tally(docs, [way(d, *who) for d in docs], "correspondent")
        one = ("", [corpus.OWNER])
        held = cell(last)
        alone = "" if "mark" in name or "asked" in name else cell(aura, *one)
        gone = "" if alone == "" else cell(absent, *one)
        print(f"| {name} | {cell(seen)} | {held} | {score(held)} | {alone} | {cell(aura)} | {gone} | {cell(absent)} |", flush=True)
    print("\nWith the sender's name taken out, what fill.py answers (one own firm):\n")
    said = {}
    for d in absent:
        got = kept(d, "", [corpus.OWNER])
        said.setdefault(got["by"], []).append(f"{d['file']}: {got['value'] or got.get('guess')}")
    for by, rows in said.items():
        print(f"- {by}, {len(rows)}: " + "; ".join(rows))


if __name__ == "__main__":
    main()
