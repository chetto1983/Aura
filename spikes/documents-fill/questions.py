"""The twenty questions of the acceptance run, with the papers each must name.

Written on 2026-12-28, before any of them was asked. The answers come from the corpus's own list
of right answers, so a field Aura filled wrong cannot make a wrong answer look right.
"""

import json
import sys
from pathlib import Path


def by(who=None, kind=None, month=None, tag=None):
    def match(paper):
        return (
            (who is None or who in paper["correspondent"])
            and (kind is None or paper["type"] == kind)
            and (month is None or paper["date"].startswith(month))
            and (tag is None or tag in paper["tags"])
        )

    return match


DDT = "Documento di trasporto"

QUESTIONS = [
    ("Quali fatture ho di Legnami Valdorsa?", by("Valdorsa", "Fattura")),
    ("La fattura di Valdorsa di aprile 2026, qual è?", by("Valdorsa", "Fattura", "2026-04")),
    ("Che contratti ho?", by(kind="Contratto")),
    ("Che contratti ho con Tornabuoni?", by("Tornabuoni", "Contratto")),
    ("Trovami la polizza del furgone.", by(kind="Polizza", tag="Furgone")),
    ("Quali polizze ho con Meridiana?", by("Meridiana", "Polizza")),
    ("Tutte le bollette della luce.", by("Lucinda")),
    ("Quali fatture di Ondalunga sono di marzo 2026?", by("Ondalunga", "Fattura", "2026-03")),
    ("Che documenti di trasporto ho di Ferramenta Tre Chiavi?", by("Tre Chiavi", DDT)),
    ("Quali estratti conto ho della banca?", by(kind="Estratto conto")),
    ("L'estratto conto di marzo 2026.", by(kind="Estratto conto", month="2026-03")),
    ("Che cosa mi ha scritto il Comune di Borgosile?", by("Comune")),
    ("Quali lettere ho ricevuto da Immobiliare Casoni?", by("Casoni", "Lettera")),
    ("Quanti preventivi ho, e di chi sono?", by(kind="Preventivo")),
    ("I preventivi che ho fatto all'Hotel Belpoggio.", by("Belpoggio", "Preventivo")),
    ("Le fatture di maggio 2026.", by(kind="Fattura", month="2026-05")),
    ("Quali buste paga ho in archivio?", by(kind="Busta paga")),
    ("Ho un manuale di qualche macchina?", by(kind="Manuale")),
    ("Che documenti ho di Autotrasporti Zefiro?", by("Zefiro")),
    ("Che cosa mi è arrivato da Tipografia Quadrifoglio?", by("Quadrifoglio")),
]


def papers(manifest: str) -> list[dict]:
    listed = json.loads(Path(manifest).read_text(encoding="utf-8"))
    return [p for p in listed if p["batch"] != "X" and not p["file"].endswith(".jpg")]


if __name__ == "__main__":
    library = papers(sys.argv[1])
    for number, (question, match) in enumerate(QUESTIONS, 1):
        right = [p["file"] for p in library if match(p)]
        print(f"{number:2} {question}\n   {len(right)}: {' · '.join(right)}")
