"""The 62 papers as docfields' pass would read them after Aura's own ingest: file name, card, header pairs and the
passages in order. Runs inside the aura-ingest image over the repository's services/ingest (extract_aura.sh).

It repeats ingest/app.py's _extract and index_object up to the passages, without a store and without the one step
that leaves the machine: a photograph, or a PDF whose text layer is blank, goes to a hosted vision model in Aura and is
only marked here."""
import importlib.metadata
import json
import pathlib
import sys

from ingest import app, chunk, extract, file_names, media, outline, rows

corpus = pathlib.Path(sys.argv[1])
out = []
for item in json.loads((corpus / "manifest.json").read_text(encoding="utf-8")):
    if item["batch"] not in "ABC":
        continue
    path, name = str(corpus / item["batch"] / item["file"]), item["file"]
    row = {"file": name, "card": "", "header_pairs": [], "passages": [], "vision": None}
    if media.kind(name):
        row["vision"] = "photograph"
    else:
        text = extract.extract_text(path)
        if not text.strip():
            row["vision"] = "scan"
        else:
            card = app._card(path, file_names.card_name(name, path))
            pieces = rows.group(card.rows, name) if card.rows else chunk.chunk(
                text, max_tokens=chunk.document_budget(), anchors=outline.anchors_in(text, outline.titles_of(path)))
            row.update(card=card.text, header_pairs=list(card.header), passages=[p.text for p in pieces], raw=text)
    out.append(row)
print(json.dumps({"iscc-tika": importlib.metadata.version("iscc-tika"), "documents": out}, ensure_ascii=False))
