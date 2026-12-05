# The similar documents of a document: measurement and E2E (2026-12-05)

Task 2 of `docs/superpowers/plans/2026-12-04-documents-paperless-behaviours.md` (spec A1 of
`docs/superpowers/specs/2026-12-04-documents-and-graph-on-arcadedb-design.md`). Code: `4fbd38f`.
Live spec: `web/e2e/documents-similar-live.spec.ts`.

The run used the local Docker stack (operator, 2026-12-04: "Hai docker non ti serve la VM"), as
described in `2026-12-04-documents-duplicates.md` ("Where it ran"): the same containers, ingest
image `aura-ingest:edge` (revision `14089fc`), and the same Chromium link. `aura serve` was built
from `4fbd38f` with the web dist embedded.

## The measurement (BASELINE OR DROP)

- **Gold:** `scripts/fixtures/document_retrieval_eval/related_pairs.json`, 15 documents of the
  fixture corpus (`corpus/` and `complex_corpus/`), each with the documents related to it.
- **Corpus:** an identity database holding both corpora, 33 documents. `verbale_scansionato_italiano.pdf`
  is missing, because the stack has no OCR.
- **Bench:** `internal/documents/similar_bench_test.go`, tag `retrieval_eval`. For each pair it asks
  for 50 similar documents and scores recall@3 (over min(3, related)) and the reciprocal rank of the
  first related document.

| Arm | recall@3 | MRR |
|---|---|---|
| dense: nearest passage to the mean passage vector, one per document | **0.789** | **0.922** |
| lexical: More Like This over `Passage[text]`, 25 source passages | 0.533 | 0.642 |
| fused by `vector.fuse` (RRF), engine side | 0.578 | 0.754 |
| fused by RRF per document, Go side | 0.600 | 0.766 |

Dense ships alone. The lexical leg answers only for a document with no vector, and the response
names the leg (`legs: "lexical"`), which the tab shows as a note.

Why fusion loses: `vector.fuse` sums the RRF scores per `@rid`, that is per passage. The two legs
rarely return the same passage of a document, so a document both legs like gets no sum. Fusing per
document in Go fixes the sum but still loses to dense alone: the lexical leg's ranking is worse
than dense's on these pairs, and fusion pulls the dense ranking toward it. Why More Like This ranks
worse on this corpus was not investigated.

The bench rerun after the last code change (`similarSource` now reads the hash from
`IndexedDocument`) gave the same four numbers.

## The E2E

Run: `AURA_E2E_LIVE_DOCUMENTS=1 bash scripts/web_e2e_ci.sh --project=chrome --workers=1
e2e/documents-similar-live.spec.ts`. Result: 1 passed in 37.3 s.

1. **Upload:** four files of `complex_corpus/` were uploaded through the Processing view, each named
   `sim-<run>-<file>`: the FX300 and FX200 packaging-machine manuals, `report_qualita_Q3_2026.pdf`
   and `scheda_sicurezza_detergente_DX45.pdf`. All four indexed.
2. **Tab:** the FX300 manual's detail, tab "Similar", lists in order:
   1. `sim-<run>-manuale_confezionatrice_FX200.pdf`
   2. `sim-<run>-report_qualita_Q3_2026.pdf`
   3. `sim-<run>-scheda_sicurezza_detergente_DX45.pdf`
3. **Dense:** the "Ranked by shared words" note is absent, so the dense leg answered.
4. **Itself:** the FX300 manual is not in its own list.
5. **Link:** the first link opens the FX200 manual's detail.
6. **Clean-up:** the run deletes its four files through `DELETE /api/filemanager/files`.

A screenshot of the tab at 1440 px is attached to the run.

Before the run, the same build passed:

- **Go, live tiers:** `arcadedb_integration` for `internal/arcadedb` (47.6 s) and
  `internal/docfields` (13.4 s), with `-race`, against ArcadeDB 26.11.1 and CI's
  `ARCADEDB_DATABASE=aura_memory`. Among them:
  - `TestSimilarDocumentsExcludesItselfAndItsDuplicates`;
  - `TestSimilarDocumentsBoundsTheSourcePassagesTo25`;
  - `TestSimilarDocumentsWithoutEmbeddingsFallsBackToLexical`;
  - `TestSimilarDocumentsOfAnUnknownDocumentIsEmpty`;
  - `TestSimilarNamesTheOtherDocumentsButNotTheCopies`.
- **Go, unit:** the agui documents tests, including the route's principal scoping and 404. `golangci-lint`
  v2.14.0 reported 0 issues, with and without the live tags.
- **Web:** the documents vitest suite (92 tests, among them `DocumentSimilar.test.tsx`), `tsc`,
  oxlint and the lint contract.

## Runs that failed on the way

- **The copy was not excluded.** `similarSource` read `raw_sha256` from the first passage, and the
  docfields test set it only on `IndexedDocument`. The hash is now read from `IndexedDocument`,
  the same row the detail's duplicates read.
- **The first live tier run** pointed at the default `aura_memory_it`, which this stack does not
  have, and 15 memory tests failed on a missing database. With CI's `ARCADEDB_DATABASE=aura_memory`
  every test passed. This was the environment, not the code.

## What it does not prove

- **The gold is self-proposed.** Claude proposed the 15 pairs from the indexed text before any
  similarity was computed. The plan asked the operator to confirm them first. That stop was skipped
  under the operator's goal to close the plan, and they are not yet confirmed.
- **n = 15** on one synthetic Italian corpus. The gap between dense and the rest is large, but the
  exact figures are not a property of real libraries.
- **The plan's original scenario** ("the supply contract shows the specification first") was not
  run. `contratto_ACME_2026` is a consulting contract, not the supply of
  `capitolato_fornitura_linea3`, so the expectation was wrong. The FX300/FX200 pair was run instead.
- **Only four documents** were in the E2E library. The bench covers ranking over 33.
- **One embedding model** (EmbeddingGemma-300M Q8_0). Another model would need the bench again.
- **The lab VM** was not used.
- **Preview:** the PDF pane showed "404 page not found", because the Craft apps are not built into
  this local binary (as in the duplicates run). That is unrelated to this task.
