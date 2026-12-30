"""The pass to build, as one readable reference: what is asked, how the options are written, what is accepted.
FINDINGS.md, "To build", says the same in words. Round two runs exactly this code (round2.py)."""
import json
import re

import corpus

STATE_CHARS = 4000
TYPE_SURE, SENDER_SURE, ISSUER_SURE, DATE_SURE, TAG_SURE = 0.8, 0.4, 0.5, 0.5, 0.8
MAX_PIECES, MAX_DATES = 8, 20
TYPES = [t["name"] for t in corpus.STARTER["types"]]

TYPE_ASK = "Which kind of document is this? Choose the option whose description fits the document as a whole."
TYPE_NONE = ("Nessuno di questi", "Un altro tipo di documento.")
SENDER_ASK = ("The archive belongs to «{own}». Each option is a piece of text taken from the top of this document. Which one "
              "names the other party: the firm, office or person that issued the document or, when «{own}» issued it, the one "
              "it is addressed to?")
SENDER_NONE = "The other party is not named."
ISSUER_ASK = "Who issued this document?"
ISSUER_NONE = "Somebody else."
DATE_ASK = ("Each option is a date written in this document, with the words around it. Which one is the date of the document "
            "itself: the day it was issued, written or signed or, for an account statement, the day its period closes? A due "
            "date, the start of a period and the date of another document it cites are not.")
DATE_NONE = "None of these is the date of the document itself."
TAG_ASK = "Should this document carry the tag '{tag}'?"

FORM = (r"(?:s\s?\.?\s?r\s?\.?\s?l\s?\.?\s?s?|s\s?\.?\s?p\s?\.?\s?a|s\s?\.?\s?n\s?\.?\s?c|s\s?\.?\s?a\s?\.?\s?s|"
        r"s\s?\.?\s?a\s?\.?\s?p\s?\.?\s?a)\.?")
JOINS = re.compile(r"^\s*(?:e|ed|and|&)\s", re.I)
NOT_A_NAME = re.compile(r"@|\([A-Z]{2}\)\s*$|^(?:spett|egregi|gentil|oggetto|cordiali|distinti|c\.\s?a\.|(?:ufficio|direzione|amministrazione|reparto)\b)", re.I)
DESCRIPTION = re.compile(r"^(?:(?:Il|Lo|La|I|Gli|Le|Un|Una|A|Al|Allo|Alla|Ai|Agli|Alle|Da|Dal|Dalla|Per|Con|In) |L['’])[a-zà-öø-ÿ]")
TAIL = re.compile(r"\s*(?:,\s*(?:residente|con sede|nat[oa]|domiciliat[oa])\b.*|\([^)]*\))\s*$", re.I)
LEAD = re.compile(r"^(?:(?:elaborat|emess|redatt|inviat|fornit|rilasciat|compilat)[oaie] da|a cura di|tra|mittente:|da:)\s+", re.I)


def state_of(text: str) -> str:
    return text[:STATE_CHARS]


def own_pattern(name: str) -> re.Pattern:
    """An own name wherever it stands: any case, any punctuation between its words, with or without its company form."""
    inner = r"[\W_]+".join(re.escape(w) for w in re.findall(r"\w+", corpus.LEGAL.sub(" ", name)))
    return re.compile(r"(?<!\w)" + inner + r"(?:[\s,]+" + FORM + r"(?!\w))?(?!\w)", re.I)


def person_patterns(name: str) -> list[re.Pattern]:
    """A person is written both ways round: "Davide Prova", "PROVA DAVIDE". One word alone is not looked for."""
    parts = name.split()
    return [own_pattern(name), own_pattern(" ".join([parts[-1], *parts[:-1]]))] if len(parts) > 1 else []


def own_names(person: str, firms: list[str]) -> re.Pattern | None:
    """Every own name in one pattern."""
    found = [own_pattern(f) for f in firms] + person_patterns(person)
    return re.compile("|".join(p.pattern for p in found), re.I) if found else None


def could_name(piece: str) -> bool:
    """Three letters and a capital; and not an address, a number, an amount or an e-mail address: five digits or
    more, an "@", or "(PD)" at the end; nor a word of address or greeting ("Spett.le", "Gentile Cliente"), an
    office of a firm ("Ufficio Acquisti") or a description ("La responsabile del personale", "A tutto il personale")."""
    return (len(re.findall(r"[^\W\d_]", piece)) >= 3 and any(c.isupper() for c in piece)
            and len(re.findall(r"\d", piece)) < 5 and not NOT_A_NAME.search(piece) and not DESCRIPTION.match(piece))


def pieces(text: str, own: re.Pattern | None) -> list[str]:
    """The first distinct pieces of text that could be a name. A line is cut at the own names, at dates and at " - ".
    What follows an own name on its line describes the owner ("(conduttore)", "con sede in …") and goes, unless it
    starts with "e" or "and"; so does a label before it ("Azienda:")."""
    out = []
    for line in text.splitlines():
        parts = own.split(line) if own else [line]
        for k, part in enumerate(parts):
            if k > 0 and not JOINS.match(part):
                continue
            if k < len(parts) - 1 and part.rstrip().endswith(":"):
                continue
            for piece in re.split(r"\s+-\s+", corpus.DATE.sub(" - ", part)):
                piece = " ".join(piece.split()).strip(" ,;:-")
                if piece not in out and could_name(piece):
                    out.append(piece)
                    if len(out) == MAX_PIECES:
                        return out
    return out


def clean_name(piece: str) -> str:
    """The name without the words around it: a leading "Elaborato da", whatever follows its company form, and with no
    company form a closing "(venditrice)" or ", residente a …"."""
    piece = LEAD.sub("", piece)
    form = corpus.LEGAL.search(piece)
    return piece[:form.end()].strip() if form else TAIL.sub("", piece).strip() or piece


def known_at_top(top: list[str], known) -> str | None:
    """The known name written first in the first pieces, compared without case, accents, punctuation and company form."""
    seq = corpus.core("\n".join(top))
    hits = [(at, -len(corpus.core(n)), n) for n in known if (at := corpus.find(corpus.core(n), seq)) >= 0]
    return min(hits)[2] if hits else None


def own_firms_in(text: str, firms: list[str]) -> list[str]:
    """The own firms the text names, in the order they are first written."""
    hits = [(m.start(), f) for f in firms if (m := own_pattern(f).search(text))]
    return [f for _, f in sorted(hits)]


def choice(instructions: str, criteria: dict) -> dict:
    return {"type": "choice", "instructions": instructions, "criteria": criteria}


def type_question(types=TYPES) -> dict:
    return choice(TYPE_ASK, {**{t: None for t in types}, TYPE_NONE[0]: TYPE_NONE[1]})


def sender_question(top: list[str], own: str) -> dict:
    return choice(SENDER_ASK.format(own=own), {**{str(i + 1): p for i, p in enumerate(top)}, "none": SENDER_NONE})


def issuer_question(names: list[str]) -> dict:
    return choice(ISSUER_ASK, {**{n: None for n in names}, "none": ISSUER_NONE})


def date_options(text: str) -> dict:
    """Each date once, as its own line with the date in square brackets; the first two lines when it is written twice."""
    shown = {}
    for d in corpus.dates(text):
        shown.setdefault(d["iso"], []).append(d["marked"])
    return {iso: " … ".join(v[:2]) for iso, v in list(shown.items())[:MAX_DATES]}


def date_question(text: str) -> dict:
    return choice(DATE_ASK, {**date_options(text), "none": DATE_NONE})


def tag_question(tag: str) -> dict:
    return {"type": "noul", "instructions": TAG_ASK.format(tag=tag)}


def best(answer: dict, none: str) -> tuple[str, float]:
    """The best option that is not "none", with its probability as the server gave it."""
    named = {k: v for k, v in answer["probabilities"].items() if k != none}
    top = max(named, key=named.get)
    return top, named[top]


def fill(text: str, ask, person: str, firms: list[str], known=(), tags=(), types=TYPES) -> dict:
    """ask(state, question) -> answer. Every field is {value, by} plus {guess, p} when it stayed empty."""
    state, out = state_of(text), {}
    if not state.strip():
        return {f: {"value": None, "by": "no text"} for f in ("type", "correspondent", "date")} | {"tags": []}
    kind, p = best(ask(state, type_question(types)), TYPE_NONE[0])
    out["type"] = {"value": kind, "by": "model"} if p >= TYPE_SURE else {"value": None, "by": "unsure", "guess": kind, "p": p}
    out["correspondent"] = correspondent(state, ask, person, firms, known)
    cued, sure = corpus.cued_date(state)
    if sure == 1.0:
        out["date"] = {"value": cued, "by": "cue word"}
    elif cued is None:
        out["date"] = {"value": None, "by": "no date found"}
    else:
        iso, p = best(ask(state, date_question(state)), "none")
        out["date"] = {"value": iso, "by": "model"} if p >= DATE_SURE else {"value": None, "by": "unsure", "guess": iso, "p": p}
    out["tags"] = [t for t in tags if ask(state, tag_question(t))["noul"] >= TAG_SURE]
    return out


def correspondent(state: str, ask, person: str, firms: list[str], known) -> dict:
    """A known name at the top; else the piece the model picks, reading every own name as one. When two own names stand
    in the paper they may be its two sides, so the model says who issued it: the piece it picked or an own firm. The own
    firm is also the answer when it finds no other party on such a paper; on a paper with one own name it is a guess."""
    own, present = own_names(person, firms), own_firms_in(state, firms)
    one = (present or [person] if person else present or firms or [""])[0]
    sides = len(present) + any(p.search(state) for p in person_patterns(person))
    top = pieces(state, own)
    if name := known_at_top(top, [k for k in known if corpus.core(k) not in map(corpus.core, firms)]):
        return {"value": name, "by": "known name"}
    if not top or not one:
        return {"value": None, "by": "nothing to read"}
    answer = ask(own.sub(one, state) if own else state, sender_question(top, one))
    (number, p), none = best(answer, "none"), answer["probabilities"]["none"]
    guess = clean_name(top[int(number) - 1])
    if present and none > p:
        if sides > 1:
            return {"value": present[0], "by": "own firm, no other party"}
        # One own name and nobody else: a notice of that firm, or a paper whose sender is only a logo (sender_probe.py).
        return {"value": None, "by": "only an own firm named", "guess": present[0], "p": none}
    if present and sides > 1:
        who, q = best(ask(state, issuer_question([guess, *present])), "none")
        if q >= ISSUER_SURE:
            return {"value": present[0], "by": "own firm, it issued it"} if who in present else {"value": guess, "by": "model, issuer"}
    elif p >= SENDER_SURE:
        return {"value": guess, "by": "model"}
    return {"value": None, "by": "no party named"} if none > p else {"value": None, "by": "unsure", "guess": guess, "p": p}
