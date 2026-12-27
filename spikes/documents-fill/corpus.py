"""The 62 documents (batches A, B, C), their truth, the arrival orders, and the text helpers every arm shares.

The text is the one Paperless-ngx extracted, cached outside the repository by extract_texts.py. Batch X
(duplicates, unreadable files) stays out: a copy of a document already filed gives the answer away.
"""
import json
import pathlib
import random
import re
import unicodedata

HERE = pathlib.Path(__file__).resolve().parent
RESULTS = HERE / "results"
MANIFEST = HERE.parents[1] / ".superpowers/research/2026-12-27-paperless-ngx/corpus/manifest.json"
TEXTS = pathlib.Path("/mnt/d/tmp/documents-fill/texts.json")
FROZEN = json.loads((HERE / "frozen.json").read_text(encoding="utf-8"))
STARTER = json.loads((HERE / "starter_types.json").read_text(encoding="utf-8"))
OWNER = FROZEN["owner"]
SEEDS = range(1, 11)
CHRONOLOGICAL = 0
TAGS = list(FROZEN["tag_descriptions"])


def load() -> list[dict]:
    texts = {t["file"]: t["content"] for t in json.loads(TEXTS.read_text(encoding="utf-8"))}
    manifest = json.loads(MANIFEST.read_text(encoding="utf-8"))
    docs = [{**m, "text": texts[m["file"]]} for m in manifest if m["batch"] in "ABC"]
    assert len(docs) == 62
    return docs


def order(docs: list[dict], seed: int) -> list[int]:
    if seed == CHRONOLOGICAL:
        return sorted(range(len(docs)), key=lambda i: docs[i]["date"])
    ids = list(range(len(docs)))
    random.Random(seed).shuffle(ids)
    return ids


def words(text: str) -> list[str]:
    plain = unicodedata.normalize("NFKD", text.casefold())
    return re.findall(r"\w+", "".join(c for c in plain if not unicodedata.combining(c)))


def find(name: list[str], text: list[str]) -> int:
    """Position of the word sequence `name` in `text`, -1 when absent."""
    for i in range(len(text) - len(name) + 1):
        if text[i:i + len(name)] == name:
            return i
    return -1


LEGAL = re.compile(r"\b(s\.?\s?r\.?\s?l\.?|s\.?\s?p\.?\s?a\.?|s\.?\s?n\.?\s?c\.?|s\.?\s?a\.?\s?s\.?)(?!\w)", re.I)


def core(name: str) -> list[str]:
    return words(LEGAL.sub(" ", name))


def names_party(text: str, party: str) -> bool:
    return find(core(party), core(text)) >= 0


MONTHS = "gennaio febbraio marzo aprile maggio giugno luglio agosto settembre ottobre novembre dicembre".split()
DATE = re.compile(
    r"(?<!\d)(?:(?P<y1>\d{4})[-/.](?P<m1>\d{1,2})[-/.](?P<d1>\d{1,2})"
    r"|(?P<d2>\d{1,2})[-/.](?P<m2>\d{1,2})[-/.](?P<y2>\d{4}|\d{2})"
    r"|(?P<d3>\d{1,2})\s+(?P<m3>" + "|".join(MONTHS) + r")\s+(?P<y3>\d{4}))(?!\d)", re.I)


def dates(text: str) -> list[dict]:
    """Every date written in the text, in order: ISO value, the words around it, and its own line with the date marked."""
    out = []
    for m in DATE.finditer(text):
        g = m.groupdict()
        k = "1" if g["y1"] else "2" if g["y2"] else "3"
        year, day = int(g["y" + k]), int(g["d" + k])
        month = MONTHS.index(g["m3"].lower()) + 1 if k == "3" else int(g["m" + k])
        year += 2000 if year < 100 else 0
        if not (1 <= month <= 12 and 1 <= day <= 31 and 1990 <= year <= 2040):
            continue
        around = text[max(0, m.start() - 45):m.end() + 20]
        begin, end = text.rfind("\n", 0, m.start()) + 1, text.find("\n", m.end())
        before, after = text[begin:m.start()], text[m.end():end if end >= 0 else len(text)]
        out.append({"iso": f"{year:04d}-{month:02d}-{day:02d}", "around": " ".join(around.split()),
                    "marked": f"{before[-60:]}[{m.group(0)}]{after[:20]}".strip(), "before": before, "after": after})
    return out


CUE = re.compile(r"(\bdata( (fattura|emissione|documento))?|\bemess[ao] il)\s*:?\s*$", re.I)
PLACE = re.compile(r"^\s*[A-Z]\w+( \w+)?, (lì )?$")


def cued_date(text: str) -> tuple[str | None, float]:
    """The hand-written rule for the date: the one after "Data", "Data fattura", "Emessa il", or alone after a
    place as in a letter; else the first one, at half the confidence."""
    found = dates(text)
    for d in found:
        if CUE.search(d["before"]) or (PLACE.match(d["before"]) and not d["after"].strip()):
            return d["iso"], 1.0
    return (found[0]["iso"], 0.5) if found else (None, 0.0)


def pieces(text: str, owner: str | None) -> list[str]:
    """The first distinct pieces of text a name could be read from. Paperless's extraction joins two columns in
    one line, so a line is also cut at a date and at " - ". With the owner known, the owner's name is cut out."""
    out = []
    for line in text.splitlines():
        if owner:
            line = re.sub(re.escape(owner), " | ", line, flags=re.I)
        line = DATE.sub(" | ", line)
        for piece in re.split(r"\s+-\s+|\|", line):
            piece = " ".join(piece.split()).strip(" ,;:")
            if len(re.findall(r"[^\W\d_]", piece)) >= 3 and piece not in out:
                out.append(piece)
        if len(out) >= FROZEN["max_pieces"]:
            break
    return out[:FROZEN["max_pieces"]]


def name_in_text(names, text: str) -> str | None:
    """The known name that is written first in the text; the longer one when two start together."""
    seq = words(text)
    hits = [(at, -len(n), n) for n in names if (at := find(words(n), seq)) >= 0]
    return min(hits)[2] if hits else None


def first_company(text: str, owner: str | None) -> str | None:
    """The hand-written rule for a sender never seen: the first piece with a legal form, else the first piece."""
    found = pieces(text, owner)
    return next((p for p in found if LEGAL.search(p)), found[0] if found else None)
