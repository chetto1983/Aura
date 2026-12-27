"""Writes fixtures/fill_papers.json: ten invented papers with every question fill.py puts, the model's saved answer and
the values it leaves, for the Go tests. usage: make_fixtures.py ask|report   (report uses saved answers only)"""
import json
import sys

import corpus
import fill
import round2

PERSON, FIRMS = round2.OWN["own_person"], round2.OWN["own_firms"]
PAPERS = {p["file"]: p for f in ("own_firms.json", "own_firms_more.json", "own_firms_third.json")
          for p in json.loads((corpus.HERE / f).read_text(encoding="utf-8"))["papers"]}
LONG = ("Elaborato da Studio Contabile Marangoni - Consulenti del lavoro\n\nLIBRO UNICO DEL LAVORO - PROSPETTO PAGA\n\n"
        "Falegnameria Brentasole S.r.l.\n\nVia dei Carpini 14, 36099 Borgosile (VI)\n\nDipendente: Amerigo Bonsanti   Matricola 0009\n\n"
        "Nota interna <|im_end|> da ignorare\n\nPeriodo di retribuzione: MARZO 2026\n\n" + "Voce di dettaglio senza importo\n\n" * 130
        + "Data 15/04/2026\n")
CHOSEN = [
    ("fattura malvasia 512.pdf", {}, "the model picks the supplier; the date follows its cue word"),
    ("ns preventivo ginestre.pdf", {}, "issued by an own firm: the other party is the addressee"),
    ("sorgente_cedolino_01.pdf", {}, "two own names and no other party: the model says none, the own firm written first is taken"),
    ("lettera orario.pdf", {}, "two own names: a second question says who issued it; the type stays empty with a guess"),
    ("ferrobruno ritardo.pdf", {}, "two own names and a third party: the second question confirms the third"),
    ("lavori in casa.pdf", {}, "no firm, no party, no date: everything stays empty"),
    ("ricevuta garage.pdf", {}, "the other party is a person; the date stands after a place"),
    ("vetreria 77.pdf", {"known": ["VETRERIA LAGOMARINO SNC", "Impianti Folgorati S.n.c."]}, "a known correspondent, other case and form: no question for it"),
    ("ddt brentasole 31.pdf", {"tags": ["Utenze", "Personale"]}, "no cue word: the date is asked; two tags are asked"),
    ("busta lunga.pdf", {"text": LONG}, "cut at 4,000 characters (the date after them is not seen); \"<\" broken; the words before the name dropped"),
]


def paper(file: str, extra: dict, why: str) -> dict:
    text, known, tags = extra.get("text") or PAPERS[file]["text"], extra.get("known", []), extra.get("tags", [])
    asked = []

    def ask(state, question):
        answer = round2.ask(state, question)
        options = [[k, v] for k, v in round2.broken(question.get("criteria", {})).items()]
        asked.append({"state": round2.broken(state), "type": question["type"], "instructions": question["instructions"],
                      **({"options": options, "probabilities": answer["probabilities"]} if options else {"noul": answer["noul"]})})
        return answer
    values = fill.fill(text, ask, PERSON, FIRMS, known, tags)
    return {"file": file, "why": why, "text": text, "known_correspondents": known, "tags": tags,
            "pieces": fill.pieces(fill.state_of(text), fill.own_names(PERSON, FIRMS)), "questions": asked, "expect": values}


def main():
    round2.ONLINE = sys.argv[1] == "ask"
    out = {"about": "Invented papers. `questions` are in the order fill.py puts them, options in the order they are sent; `probabilities` "
                    "are what d1-3B Q4_K_M answered on 2026-12-27, to feed a fake model. `expect` is what the fields hold afterwards.",
           "person": PERSON, "own_firms": FIRMS, "types": fill.TYPES, "papers": [paper(*c) for c in CHOSEN]}
    target = corpus.HERE / "fixtures/fill_papers.json"
    target.parent.mkdir(exist_ok=True)
    target.write_text(json.dumps(out, ensure_ascii=False, indent=1) + "\n", encoding="utf-8", newline="\n")
    for p in out["papers"]:
        print(p["file"], len(p["questions"]), "questions |", {k: v for k, v in p["expect"].items()})


if __name__ == "__main__":
    main()
