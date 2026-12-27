"""How to ask for the other party when the person has more than one own name. Compared on batch A (Aura's text, asked
as a person with three own names) and on the 12 papers of own_firms.json; the one kept is then run once on batches B
and C and on the papers of own_firms_heldout.json, written after the choice.

usage: sender_ways.py ask|report
"""
import itertools
import json
import re
import sys

import corpus
import fill
import round2

PERSON, FIRMS = round2.OWN["own_person"], round2.OWN["own_firms"]
OWN_MARK = " (the archive's owner: choose it only when no other party is named)"
FOUND = "The archive belongs to {names}. Each option is a piece of text taken from the top of this document. Which one names the other party: the firm, office or person that issued the document or, when {who} issued it, the one it is addressed to?"
NAMELESS = "Each option is a piece of text taken from the top of this document. The names of the archive's owner are left out of them. Which one names the other party: the firm, office or person that issued the document or, when the archive's owner issued it, the one it is addressed to?"
NONES = {"old none": "The other party is not named.", "new none": "No other party is named: only the archive's owner is."}
JOINS = re.compile(r"^\s*(?:e|ed|and|&)\s", re.I)


def patterns(person, firms):
    return fill.person_patterns(person) + [fill.own_pattern(f) for f in firms]


def found_names(text, person, firms):
    return [n for n, ps in [(person, fill.person_patterns(person) if person else []), *((f, [fill.own_pattern(f)]) for f in firms)]
            if any(p.search(text) for p in ps)]


NOT_A_NAME = re.compile(r"@|\([A-Z]{2}\)\s*$")


def could_name(piece):
    """An address, a number, an amount or an e-mail address is not a name: five digits or more, "@", "(PD)" at the end."""
    return len(re.findall(r"\d", piece)) < 5 and not NOT_A_NAME.search(piece)


def pieces(text, own, most, drop_rest, names_only=False):
    """fill.pieces, optionally without what follows an own name on its line ("(conduttore)", "con sede in …") and
    without the label before it ("Azienda:"), which describe the owner."""
    out = []
    for line in text.splitlines():
        parts = [(line, False, False)]
        for p in own:
            cut = []
            for part, after, before in parts:
                bits = p.split(part)
                cut += [(b, after if k == 0 else True, before if k == len(bits) - 1 else True) for k, b in enumerate(bits)]
            parts = cut
        for part, after, before in parts:
            if drop_rest and after and not JOINS.match(part):
                continue
            if drop_rest and before and part.rstrip().endswith(":"):
                continue
            for piece in re.split(r"\s+-\s+", corpus.DATE.sub(" - ", part)):
                piece = " ".join(piece.split()).strip(" ,;:-")
                if len(re.findall(r"[^\W\d_]", piece)) >= 3 and piece not in out \
                        and (not names_only or could_name(piece)):
                    out.append(piece)
    return out[:most]


def answer(text, person, firms, how, most, drop_rest, none, names_only=False):
    """(best piece, p, p of none) or None when nothing is left to ask about."""
    state = fill.state_of(text)
    top = pieces(state, patterns(person, firms), most, drop_rest, names_only)
    if not top:
        return None
    if how == "nameless":
        question = NAMELESS
    else:
        names = {"all names": [n for n in [person, *firms] if n], "names found": found_names(state, person, firms),
                 "firms found": found_names(state, "", firms) or found_names(state, person, firms),
                 "masked": firms[:1]}[how]
        if how == "masked":
            for p in patterns(person, firms):
                state = p.sub(firms[0], state)
        quoted = [f"«{n}»" for n in names]
        question = NAMELESS if not quoted else FOUND.format(names=", ".join(quoted), who=quoted[0] if len(quoted) == 1 else "one of them")
    got = round2.ask(state, fill.choice(question, {**{str(i + 1): p for i, p in enumerate(top)}, "none": NONES[none]}))
    number, p = fill.best(got, "none")
    return fill.clean_name(top[int(number) - 1]), p, got["probabilities"]["none"]


ISSUED = "Which of these firms issued this document?"
SOMEONE_ELSE = "None of these firms: somebody else issued it."


def issued_by(text, firms):
    """The own firm that issued the paper, by asking; None when somebody else did or the model is not sure."""
    present = sorted((f for f in firms if fill.own_pattern(f).search(text)), key=lambda f: fill.own_pattern(f).search(text).start())
    if not present:
        return None
    firm, p = fill.best(round2.ask(fill.state_of(text), fill.choice(ISSUED, {**{f: None for f in present}, "none": SOMEONE_ELSE})), "none")
    return firm if p >= 0.5 else None


ISSUER = "Each option is a piece of text taken from the top of this document. Which one names the firm, office or person that issued the document?"
ADDRESSEE = "Each option is a piece of text taken from the top of this document. Which one names the firm, office or person that the document is addressed to?"


def two_questions(text, person, firms, most=8, sure=0.5):
    """Who issued it, own names left among the pieces; when that is an own firm, to whom it is addressed."""
    state = fill.state_of(text)
    names = [n for n in [person, *firms] if n]
    marks = [(fill.person_patterns(person) if person else []), *([fill.own_pattern(f)] for f in firms)] if person else [[fill.own_pattern(f)] for f in firms]
    split = state
    for n, ps in zip(names, marks):
        for p in ps:
            split = p.sub(" | " + n + " | ", split)
    top = []
    for line in split.splitlines():
        for part in line.split("|"):
            for piece in re.split(r"\s+-\s+", corpus.DATE.sub(" - ", part)):
                piece = " ".join(piece.split()).strip(" ,;:-")
                if len(re.findall(r"[^\W\d_]", piece)) >= 3 and piece not in top and could_name(piece):
                    top.append(piece)
    top = top[:most]

    def which(question, options):
        if not options:
            return None, 0
        number, p = fill.best(round2.ask(state, fill.choice(question, {**{str(i + 1): o for i, o in enumerate(options)}, "none": "None of these."})), "none")
        return options[int(number) - 1], p
    who, p = which(ISSUER, top)
    if p < sure:
        return None
    if who not in names:
        return fill.clean_name(who)
    to, p = which(ADDRESSEE, [o for o in top if o != who])
    if to is None or p < sure:
        return None
    return fill.clean_name(to) if to not in names else who if who in firms else to if to in firms else None


def decide(text, person, firms, way, sure=0.5, after="first"):
    """The other party when sure; the own firm written first when the model says there is none; else empty."""
    got = answer(text, person, firms, *way)
    value, p, none = got or (None, 0, 1)
    if p >= sure:
        return value
    if after == "ask":
        return issued_by(text, firms)
    return (fill.own_firms_in(fill.state_of(text), firms) or [None])[0] if none > p else None


WAYS = list(itertools.product(("all names", "names found", "firms found", "nameless", "masked"), (15, 8), (False, True), NONES))


def marked(text, person, firms):
    """One question with every own name in it; the own firms stay among the pieces, each with a mark."""
    shown = text
    for f in firms:
        shown = fill.own_pattern(f).sub(" | " + f + OWN_MARK + " | ", shown)
    for p in fill.person_patterns(person):
        shown = p.sub(" | ", shown)
    top = []
    for line in corpus.DATE.sub(" | ", shown).splitlines():
        for piece in re.split(r"\s+-\s+|\|", line):
            piece = " ".join(piece.split()).strip(" ,;:")
            if len(re.findall(r"[^\W\d_]", piece)) >= 3 and piece not in top:
                top.append(piece)
    top = top[:15]
    names = ", ".join(f"«{n}»" for n in (person, *firms))
    question = fill.choice(FOUND.format(names=names, who="one of them"), {**{str(i + 1): p for i, p in enumerate(top)}, "none": NONES["old none"]})
    number, p = fill.best(round2.ask(fill.state_of(text), question), "none")
    piece = top[int(number) - 1]
    return None if p < 0.5 else next((f for f in firms if piece.startswith(f)), None) or fill.clean_name(piece)


SECOND = list(itertools.product(("names found", "firms found", "masked"), (8, 12), (True,), NONES, (True,)))


def second_table(sets):
    print("\n### The same with only the pieces that could be a name (right / wrong / empty)\n")
    print("| Question | pieces | none | when it is not sure | " + " | ".join(sets) + " |\n|---|---:|---|---|" + "---|" * len(sets))
    for way in SECOND:
        for after, words in (("first", "none on top: the first own firm"), ("ask", "asked whether an own firm issued it")):
            cells = [round2.tally(docs, [decide(d["text"], PERSON, FIRMS, way, after=after) for d in docs], "correspondent") for docs in sets.values()]
            print(f"| {way[0]} | {way[1]} | {way[3]} | {words} | " + " | ".join(cells) + " |", flush=True)
    for most in (8, 12):
        cells = [round2.tally(docs, [two_questions(d["text"], PERSON, FIRMS, most) for d in docs], "correspondent") for docs in sets.values()]
        print(f"| two questions: who issued it, to whom | {most} | | | " + " | ".join(cells) + " |", flush=True)


def swept(sets):
    """Every way at several thresholds, by right - 5 x wrong over both sets."""
    rows = []
    for way in WAYS + SECOND:
        for after in ("first", "ask"):
            for sure in (0.4, 0.5, 0.6, 0.7):
                try:
                    got = [[int(x) for x in round2.tally(docs, [decide(d["text"], PERSON, FIRMS, way, sure, after) for d in docs], "correspondent").split(" / ")]
                           for docs in sets.values()]
                except KeyError:
                    continue  # the second question was not asked for this way
                rows.append((sum(g[0] - 5 * g[1] for g in got), way, after, sure, got))
    print("\n### The best ten, score right - 5 x wrong\n\n| Score | way | when not sure | threshold | " + " | ".join(sets) + " |\n|---:|---|---|---:|---|---|")
    for score, way, after, sure, got in sorted(rows, key=lambda r: -r[0])[:10]:
        print(f"| {score} | {', '.join(map(str, way))} | {after} | {sure} | " + " | ".join(" / ".join(map(str, g)) for g in got) + " |")


def table(ways, sets):
    print("| Question | pieces | rest of the own line | none | " + " | ".join(sets) + " |\n|---|---:|---|---|" + "---|" * len(sets))
    for way in ways:
        cells = [round2.tally(docs, [decide(d["text"], PERSON, FIRMS, way) for d in docs], "correspondent") for docs in sets.values()]
        print(f"| {way[0]} | {way[1]} | {'dropped' if way[2] else 'kept'} | {way[3]} | " + " | ".join(cells) + " |", flush=True)


def details(way, docs):
    for d in docs:
        got = answer(d["text"], PERSON, FIRMS, *way)
        value = decide(d["text"], PERSON, FIRMS, way)
        mark = ("right", "WRONG", "empty")[round2.outcome("correspondent", value, d)]
        print(f"| {d['file']} | {d['correspondent']} | {mark}: {value} | {got[0]} {got[1]:.2f}, none {got[2]:.2f} |" if got else f"| {d['file']} | {d['correspondent']} | {mark}: {value} | nothing to ask |")


def main():
    round2.ONLINE = sys.argv[1] == "ask"
    aura = round2.sources()["Aura's text"]
    print("\n### Ways to ask with three own names (right / wrong / empty), on what they were chosen on\n")
    sets = {"batch A, 29": [d for d in aura if d["batch"] == "A"], "own firms, 12": round2.OWN["papers"]}
    table(WAYS, sets)
    second_table(sets)
    cells = [round2.tally(docs, [marked(d["text"], PERSON, FIRMS) for d in docs], "correspondent") for docs in sets.values()]
    print("| one question, own firms offered with a mark | 15 | old none | | " + " | ".join(cells) + " |")
    if not round2.ONLINE:
        swept(sets)


if __name__ == "__main__":
    main()
