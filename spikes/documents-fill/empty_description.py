"""internal/decide sends an option without a description as "" and not as null: does the answer change?
usage: empty_description.py ask|report"""
import sys

import corpus
import fill
import round2


def emptied(question):
    if "criteria" not in question:
        return question
    return {**question, "criteria": {k: v or "" for k, v in question["criteria"].items()}}


def main():
    round2.ONLINE = sys.argv[1] == "ask"
    docs = round2.sources()["Aura's text"]
    print("| Description | type, 0.8 | type, no threshold | largest change of a probability |\n|---|---:|---:|---:|")
    as_null = [round2.ask(d["text"], fill.type_question())["probabilities"] for d in docs]
    as_empty = [round2.ask(d["text"], emptied(fill.type_question()))["probabilities"] for d in docs]
    change = max(abs(a[k] - b[k]) for a, b in zip(as_null, as_empty) for k in a)
    for name, answers in (("null", as_null), ('""', as_empty)):
        picked = [fill.best({"probabilities": a}, fill.TYPE_NONE[0]) for a in answers]
        print(f"| {name} | {round2.tally(docs, [v if p >= fill.TYPE_SURE else None for v, p in picked], 'type')} | "
              f"{round2.tally(docs, [v for v, _ in picked], 'type')} | {change:.3f} |")
    papers = [p for f in ("own_firms.json", "own_firms_more.json", "own_firms_third.json", "own_firms_last.json")
              for p in round2.json.loads((corpus.HERE / f).read_text(encoding="utf-8"))["papers"]]
    print("\n| Description | correspondent, the 38 papers with two own firms |\n|---|---:|")
    for name, ask in (("null", round2.ask), ('""', lambda s, q: round2.ask(s, emptied(q)))):
        print(f"| {name} | {round2.tally(papers, [fill.correspondent(d['text'], ask, round2.OWN['own_person'], round2.OWN['own_firms'], ())['value'] for d in papers], 'correspondent')} |")


if __name__ == "__main__":
    main()
