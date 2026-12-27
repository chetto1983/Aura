"""Round two: fill.py on Paperless's text and on Aura's own, and the papers of a person with two own firms.

usage: round2.py ask     asks every question the tables need (serve.sh gpu first); saved after each, resumes
       round2.py report  the tables, from the saved answers
"""
import hashlib
import json
import pathlib
import re
import sys
import urllib.request
from collections import defaultdict

import corpus
import fill

URL = "http://127.0.0.1:18091/v1/systemone"
AURA = pathlib.Path("/mnt/d/tmp/documents-fill/aura.json")
STORE = corpus.RESULTS / "round2.jsonl"
OWN = json.loads((corpus.HERE / "own_firms.json").read_text(encoding="utf-8"))
OWNER = [corpus.OWNER]
ONLINE = False

ANSWERS = {r["key"]: r for r in map(json.loads, STORE.open(encoding="utf-8"))} if STORE.exists() else {}


def broken(value):
    if isinstance(value, dict):
        return {broken(k): broken(v) for k, v in value.items()}
    return re.sub(r"<(?=\S)", "< ", value) if isinstance(value, str) else value


def ask(state: str, question: dict) -> dict:
    body = json.dumps(broken({"state": state, "questions": {"q": question}}), ensure_ascii=False)
    key = hashlib.sha256(body.encode()).hexdigest()[:16]
    if key not in ANSWERS:
        if not ONLINE:
            raise KeyError("not asked yet: run round2.py ask")
        request = urllib.request.Request(URL, body.encode(), {"Content-Type": "application/json"})
        with urllib.request.urlopen(request, timeout=300) as r:
            answer = json.load(r)["answers"]["q"]
        row = {"key": key, "noul": round(answer["noul"], 4)} if "noul" in answer else \
            {"key": key, "probabilities": {k: round(v, 4) for k, v in answer["probabilities"].items()}}
        with STORE.open("a", encoding="utf-8") as sink:
            sink.write(json.dumps(row, ensure_ascii=False) + "\n")
        ANSWERS[key] = row
    return ANSWERS[key]


def sources() -> dict[str, list[dict]]:
    """The same 56 papers twice: with Paperless's text and with Aura's."""
    aura = {d["file"]: d for d in json.loads(AURA.read_text(encoding="utf-8").strip().splitlines()[-1])["documents"]}
    digital = [d for d in corpus.load() if not aura[d["file"]]["vision"]]
    return {"Paperless's text": digital, "Aura's text": [{**d, "text": "\n".join(aura[d["file"]]["passages"])} for d in digital]}


def outcome(field: str, value, d: dict) -> int:
    want = d["correspondent" if field == "correspondent" else field]
    if value is None:
        return 0 if want is None else 2
    if want is None:
        return 1
    if field == "correspondent":
        return 0 if corpus.names_party(value, want) else 1
    return 0 if value == want else 1


def tally(docs, values, field) -> str:
    out = [0, 0, 0]
    for d, v in zip(docs, values):
        out[outcome(field, v, d)] += 1
    return " / ".join(map(str, out))


def first_round_table(by_source):
    """The arms of the first round exactly as they were chosen, on both texts."""
    told = corpus.FROZEN["questions"]["sender_line_told"].format(owner=corpus.OWNER)

    def sender(d):
        top = corpus.pieces(d["text"], corpus.OWNER)
        options = {**{str(i + 1): p for i, p in enumerate(top)}, "none": fill.SENDER_NONE}
        number, p = fill.best(ask(d["text"], fill.choice(told, options)), "none")
        return top[int(number) - 1] if p >= 0.5 else None

    def plain(d, field):
        return fill.fill(d["text"], ask, "", OWNER)[field]["value"]
    print("\n### The first round's arms, unchanged, on the 56 papers with a text layer (right / wrong / empty)\n")
    print("| Text | Half | type, 0.8 | correspondent, model picks the piece, 0.5 | date, cue word else model, 0.5 | type with name and card put before the text |\n"
          "|---|---|---:|---:|---:|---:|")
    cards = {d["file"]: d["card"] for d in json.loads(AURA.read_text(encoding="utf-8").strip().splitlines()[-1])["documents"]}

    def carded(d):
        kind, p = fill.best(ask(fill.state_of("\n".join([d["file"], cards[d["file"]], d["text"]])), fill.type_question()), fill.TYPE_NONE[0])
        return kind if p >= fill.TYPE_SURE else None
    for name, docs in by_source.items():
        for half, batches in (("A", "A"), ("B+C", "BC"), ("all", "ABC")):
            ds = [d for d in docs if d["batch"] in batches]
            last = tally(ds, [carded(d) for d in ds], "type") if name.startswith("Aura") else ""
            print(f"| {name} | {half} | {tally(ds, [plain(d, 'type') for d in ds], 'type')} | "
                  f"{tally(ds, [sender(d) for d in ds], 'correspondent')} | {tally(ds, [plain(d, 'date') for d in ds], 'date')} | {last} |")


def pass_table(by_source):
    print("\n### The pass as fill.py has it now, 56 papers, empty library (right / wrong / empty)\n")
    print("| Text | Half | type | correspondent | date | tags exactly right (all five tags in use) | false tags |\n|---|---|---:|---:|---:|---:|---:|")
    misses = []
    for name, docs in by_source.items():
        got = [fill.fill(d["text"], ask, "", OWNER, (), corpus.TAGS) for d in docs]
        for half, batches in (("A", "A"), ("B+C", "BC"), ("all", "ABC")):
            rows = [(d, g) for d, g in zip(docs, got) if d["batch"] in batches]
            ds = [d for d, _ in rows]
            cells = [tally(ds, [g[f]["value"] for _, g in rows], f) for f in ("type", "correspondent", "date")]
            exact = sum(set(g["tags"]) == set(d["tags"]) for d, g in rows)
            false = sum(len(set(g["tags"]) - set(d["tags"])) for d, g in rows)
            print(f"| {name} | {half} | {' | '.join(cells)} | {exact} of {len(rows)} | {false} |")
        for d, g in zip(docs, got):
            for f in ("type", "correspondent", "date"):
                if o := outcome(f, g[f]["value"], d):
                    misses.append((name, f, "wrong" if o == 1 else "empty", d["batch"], d["file"], d[f], g[f]))
    for name, docs in by_source.items():
        said = [(fill.correspondent(d["text"], ask, "", OWNER, ())["value"], d["correspondent"]) for d in docs]
        print(f"\n{name}: the correspondent is exactly the name, a company form aside, on {sum(v is not None and corpus.core(v) == corpus.core(w) for v, w in said)} of {len(said)}; "
              f"others: {sorted({v for v, w in said if v is None or corpus.core(v) != corpus.core(w)}, key=str)}")
    print("\nNot right:\n")
    for m in misses:
        print("- " + " | ".join(map(str, m)))


def replay_table(by_source):
    """The correspondent with a library that grows: seeds 1-5, known names from what was confirmed."""
    print("\n### The correspondent as the library grows (five orders, right / wrong / empty)\n")
    print("| Text | 0–5 confirmed | 6–10 | 11–20 | 21–40 | 41–55 | answered by a known name |\n|---|---|---|---|---|---|---:|")
    import random
    for name, docs in by_source.items():
        steps, known_hits, total = defaultdict(lambda: [0, 0, 0]), 0, 0
        for seed in range(1, 6):
            ids = list(range(len(docs)))
            random.Random(seed).shuffle(ids)
            for n, i in enumerate(ids):
                got = fill.correspondent(fill.state_of(docs[i]["text"]), ask, "", OWNER, {docs[j]["correspondent"] for j in ids[:n]})
                step = next(k for k, top in enumerate((5, 10, 20, 40, 99)) if n <= top)
                steps[step][outcome("correspondent", got["value"], docs[i])] += 1
                known_hits, total = known_hits + (got["by"] == "known name"), total + 1
        print(f"| {name} | " + " | ".join(" / ".join(map(str, steps[k])) for k in range(5)) + f" | {100 * known_hits / total:.0f}% |")


def own_table(name: str, papers: list[dict], firms: list[str]) -> None:
    """The final way on a person with two own firms, field by field."""
    got = [fill.fill(d["text"], ask, OWN["own_person"], firms) for d in papers]
    print(f"\n### {name}\n")
    print("Right / wrong / empty: " + ", ".join(f"{f} {tally(papers, [g[f]['value'] for g in got], f)}" for f in ("type", "correspondent", "date")))
    print("\n| Paper | correspondent due | given | by | type | date |\n|---|---|---|---|---|---|")
    for d, g in zip(papers, got):
        mark = {f: ("right", "WRONG", "empty")[outcome(f, g[f]["value"], d)] for f in ("type", "correspondent", "date")}
        said = {f: g[f]["value"] or (f"empty, would say {g[f]['guess']} ({g[f]['p']:.2f})" if g[f].get("guess") else "empty") for f in mark}
        print(f"| {d['file']} ({d['kind']}) | {d['correspondent']} | {mark['correspondent']}: {said['correspondent']} | {g['correspondent']['by']} | "
              f"{mark['type']}: {said['type']} | {mark['date']}: {said['date']} |")


def main():
    global ONLINE
    ONLINE = sys.argv[1] == "ask"
    by_source = sources()
    first_round_table(by_source)
    pass_table(by_source)
    replay_table(by_source)
    for name, file in (("The 12 papers", "own_firms.json"), ("Ten more, on which the second threshold was found", "own_firms_more.json"),
                       ("Eight more, on which the question who issued it was found", "own_firms_third.json"),
                       ("Held out: eight written after the last change", "own_firms_last.json")):
        if (corpus.HERE / file).exists():
            own_table(name, json.loads((corpus.HERE / file).read_text(encoding="utf-8"))["papers"], OWN["own_firms"])
    print(f"\n{len(ANSWERS)} answers kept")


if __name__ == "__main__":
    main()
