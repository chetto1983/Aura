"""The decision model's answers, one question per request as internal/decide sends them, kept by request so that a
question that does not depend on the arrival order is asked once.

usage: decide_arm.py <kind> [--limit N] [--seconds S]     kinds: type type-names type-withheld type-names-withheld (the true type
       taken off the list) line line-told date
       date-marked tag-name tag-described known known-near combined timing; "@forced", "@short", "@brief-none" select a variant
"""
import argparse
import hashlib
import json
import re
import statistics
import time
import urllib.request

import corpus

URL = "http://127.0.0.1:18091/v1/systemone"
F, Q, NONE_TEXT = corpus.FROZEN, corpus.FROZEN["questions"], corpus.FROZEN["none"]
MAX_STATE = 6000


def broken(value):
    """A space after every "<" that something follows, as internal/decide's breakTokens does."""
    if isinstance(value, dict):
        return {broken(k): broken(v) for k, v in value.items()}
    return re.sub(r"<(?=\S)", "< ", value) if isinstance(value, str) else value


def choice(instructions: str, criteria: dict) -> dict:
    return {"type": "choice", "instructions": instructions, "criteria": criteria}


def variant(question: dict, name: str, how: str) -> dict:
    """The wordings compared on batch A only (frozen.json, variants)."""
    name = name if name == "line-told" else name.split("-")[0]
    criteria = dict(question["criteria"])
    if "forced" in how:
        criteria.popitem()
    elif "brief-none" in how:
        criteria[list(criteria)[-1]] = F["variants"]["brief-none"][name]
    text = F["variants"]["short"][name] if "short" in how else question["instructions"]
    return choice(text, criteria)


def type_question(described: bool = True, without: str | None = None) -> dict:
    entries = [e for e in corpus.STARTER["types"] if e["name"] != without] + [corpus.STARTER["none"]]
    return choice(Q["type"], {e["name"]: e["description"] if described else None for e in entries})


def line_question(doc: dict, told: bool) -> dict:
    found = corpus.pieces(doc["text"], corpus.OWNER if told else None)
    text = Q["sender_line_told"].format(owner=corpus.OWNER) if told else Q["sender_line"]
    return choice(text, {**{str(i + 1): p for i, p in enumerate(found)}, "none": NONE_TEXT["sender_line"]})


def date_question(doc: dict, shown: str = "around") -> dict:
    around = {}
    for d in corpus.dates(doc["text"]):
        around.setdefault(d["iso"], []).append(d[shown])
    kept = dict(list(around.items())[:F["max_dates"]])
    return choice(Q["date"], {**{iso: " … ".join(v[:2]) for iso, v in kept.items()}, "none": NONE_TEXT["date"]})


def tag_question(tag: str, described: bool) -> dict:
    text = Q["tag_described" if described else "tag_name"].format(tag=tag, description=F["tag_descriptions"][tag])
    return {"type": "noul", "instructions": text}


def known_question(names) -> dict:
    return choice(Q["sender_known"], {**{n: None for n in sorted(names)}, "none": NONE_TEXT["sender_known"]})


def near(similarity: list[float], known: list[int], k: int) -> list[int]:
    return sorted(known, key=lambda j: -similarity[j])[:k]


def wanted(kind: str, docs: list[dict]) -> list[tuple[int, str, dict]]:
    """Every (document, question id, question) the kind needs."""
    everyone = range(len(docs))
    if "@" in kind:
        base, how = kind.split("@")
        return [(i, kind, variant(q, base, how)) for i, _, q in wanted(base, docs)]
    if kind in ("type-withheld", "type-names-withheld"):
        return [(i, kind, type_question(kind == "type-withheld", docs[i]["type"])) for i in everyone]
    if kind in ("type", "type-names"):
        return [(i, kind, type_question(kind == "type")) for i in everyone]
    if kind in ("line", "line-told"):
        return [(i, kind, line_question(docs[i], kind == "line-told")) for i in everyone]
    if kind in ("date", "date-marked"):
        return [(i, kind, date_question(docs[i], "around" if kind == "date" else "marked")) for i in everyone if corpus.dates(docs[i]["text"])]
    if kind in ("tag-name", "tag-described"):
        return [(i, f"{kind}:{t}", tag_question(t, kind == "tag-described")) for i in everyone for t in corpus.TAGS]
    matrix = json.loads((corpus.RESULTS / "similarity.json").read_text())["matrix"]
    out, seen = [], set()
    for seed in [*corpus.SEEDS, corpus.CHRONOLOGICAL]:
        ids = corpus.order(docs, seed)
        for n in range(1, len(ids)):
            i, known = ids[n], ids[:n]
            if kind == "known-near":
                known = near(matrix[i], known, F["neighbours"]["narrow_k"])
            question = known_question({docs[j]["correspondent"] for j in known})
            if (key := request_key(i, question)) not in seen:
                seen.add(key)
                out.append((i, kind, question))
    return out


def request_key(doc: int, question: dict) -> str:
    return hashlib.sha256(f"{doc}|{json.dumps(question, ensure_ascii=False)}".encode()).hexdigest()[:16]


def ask(text: str, questions: dict) -> tuple[dict, float, int]:
    body = json.dumps(broken({"state": text[:MAX_STATE], "questions": questions}), ensure_ascii=False).encode()
    request = urllib.request.Request(URL, body, {"Content-Type": "application/json"})
    started = time.monotonic()
    with urllib.request.urlopen(request, timeout=300) as r:
        got = json.load(r)
    return got["answers"], (time.monotonic() - started) * 1000, got["usage"]["input_tokens"]


def row_of(answer: dict) -> dict:
    if "noul" in answer:
        return {"p": round(answer["noul"], 4)}
    p = answer["probabilities"]
    options = len(p)
    none = p.pop("none", 0) + p.pop(corpus.STARTER["none"]["name"], 0)
    top = sorted(p.items(), key=lambda kv: -kv[1])[:2]
    return {"top": [[k, round(v, 4)] for k, v in top], "none": round(none, 4), "options": options}


def combined(docs: list[dict], limit: int) -> None:
    """All of one document's questions in one request: the time, and whether the answers stay the same."""
    for i in range(limit):
        questions = {"type": type_question(), "line": line_question(docs[i], True), "date": date_question(docs[i]),
                     **{"tag:" + t: tag_question(t, True) for t in corpus.TAGS}}
        together, ms, tokens = ask(docs[i]["text"], questions)
        again, _, _ = ask(docs[i]["text"], questions)
        alone, total = {}, 0.0
        for k, q in questions.items():
            answer, one, _ = ask(docs[i]["text"], {k: q})
            alone[k], total = answer[k], total + one
        print(json.dumps({"doc": i, "questions": len(questions), "together_ms": round(ms), "alone_ms": round(total),
                          "tokens": tokens, "repeat_identical": together == again, "alone_identical": together == alone}))


def timing(docs: list[dict], limit: int) -> None:
    """Milliseconds of each question of the pass, one request each, on documents spread over the corpus."""
    ask(docs[0]["text"], {"q": type_question(False)})
    spread = [docs[k * len(docs) // limit] for k in range(limit)]
    known = known_question({d["correspondent"] for d in docs})
    kinds = {"type, names only": lambda d: variant(type_question(False), "type", "brief-none"),
             "sender, piece": lambda d: variant(line_question(d, True), "line-told", "brief-none"),
             "sender, among all known": lambda d: known,
             "date": lambda d: date_question(d, "marked") if corpus.dates(d["text"]) else None,
             "one tag": lambda d: tag_question("Utenze", True)}
    for name, build in kinds.items():
        took = [ask(d["text"], {"q": q})[1] for d in spread if (q := build(d))]
        print(json.dumps({"question": name, "documents": len(took), "median_ms": round(statistics.median(took)),
                          "max_ms": round(max(took))}), flush=True)


def main():
    args = argparse.ArgumentParser()
    args.add_argument("kind")
    args.add_argument("--limit", type=int, default=10**6)
    args.add_argument("--seconds", type=float, default=60)
    args = args.parse_args()
    docs = corpus.load()
    if args.kind == "combined":
        return combined(docs, min(args.limit, 10))
    if args.kind == "timing":
        return timing(docs, min(args.limit, 20))
    out = corpus.RESULTS / "decisions.jsonl"
    done = {(r["kind"], r["key"]) for r in map(json.loads, out.open(encoding="utf-8"))} if out.exists() else set()
    todo = [(i, name, q) for i, name, q in wanted(args.kind, docs)[:args.limit] if (name, request_key(i, q)) not in done]
    started, asked = time.monotonic(), 0
    for i, name, question in todo:
        if time.monotonic() - started > args.seconds:
            break
        answers, ms, tokens = ask(docs[i]["text"], {"q": question})
        with out.open("a", encoding="utf-8") as sink:
            sink.write(json.dumps({"kind": name, "doc": i, "key": request_key(i, question), **row_of(answers["q"]),
                                   "ms": round(ms), "tokens": tokens}, ensure_ascii=False) + "\n")
        asked += 1
    print(args.kind, "asked", asked, "left", len(todo) - asked, "in", round(time.monotonic() - started), "s")


if __name__ == "__main__":
    main()
