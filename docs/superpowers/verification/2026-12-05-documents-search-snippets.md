# Search hits show where they matched: E2E (2026-12-05)

Task 4 of `docs/superpowers/plans/2026-12-04-documents-paperless-behaviours.md` (spec A5 of
`docs/superpowers/specs/2026-12-04-documents-and-graph-on-arcadedb-design.md`). Code: `91f8822`,
then the word-break fix and the live spec in the commit after it. Live spec:
`web/e2e/documents-search-snippets-live.spec.ts`.

The run used the local Docker stack (operator, 2026-12-04: "Hai docker non ti serve la VM"), as
described in `2026-12-04-documents-duplicates.md` ("Where it ran").

## Before writing it: the query

The plan's scenario searched "penale contratto". The library's content search quotes the query as
one Lucene phrase, so it needs the two words in sequence. On the indexed fixture corpus
(`mem_152c3ad5_…`, 33 documents) the phrase finds no passage. Unquoted, the same words rank
`contratto_ACME_2026.txt` first on "contratto" alone. The supply specification
`capitolato_fornitura_linea3.pdf` holds the phrase "Penale giornaliera" (its annex table, and
"una penale" in Art. 4), so the run searches "penale giornaliera".

## What it measured

Run: `AURA_E2E_LIVE_DOCUMENTS=1 bash scripts/web_e2e_ci.sh --project=chrome --workers=1
e2e/documents-search-snippets-live.spec.ts`. Result: 2 passed in 27.5 s, at 1440 px (12.7 s, the
table) and at 390 px (14.2 s, the cards).

At each width:

1. **Upload:** the fixture `capitolato_fornitura_linea3.pdf`, under the name
   `snip-<run>-capitolato.pdf`, was uploaded and indexed.
2. **Search:** `/documents/library?file_type=all&search_mode=content&q=penale%20giornaliera` lists
   it.
3. **Snippet:** under its name it shows "…Milestone **Penale** **giornaliera** Massimale Consegna
   0.3% 12% FAT 0.15% 6.0% SAT 0.3%…", with "Penale" and "giornaliera" in `<mark>` elements. That
   is the annex table, the document's best passage by BM25 `$score`.
4. **Clean-up:** the run deletes its file.

The first run at 1440 px cut "Consegna" mid-word, because the grid cell breaks anywhere. With
`break-normal` the second run wraps at word boundaries.

Before the run, the same build passed:

- **Go, live:** `TestContentSearchRowsCarryTheirBestPassage` (the shorter clause outranks a long
  annex; locator `chars=120-240` from `char_start`/`char_end`, else `ordinal=<n>`) and
  `TestNameSearchRowsCarryNoMatch`, plus the library and workspace live tests, with `-race`.
  `golangci-lint` v2.14.0: 0 issues.
- **Web:** `searchHighlight.test.ts` (every query word marked; `résumé` is not `resume`;
  `www.penale.it` stays one text node; `dell'aria` and `0.3` are one word each),
  `DocumentMatch.test.tsx` (markup in a passage shows as text), and the documents and conversations
  suites (177 tests). Also `tsc`, oxlint and the lint contract.

## Runs that failed on the way

- **BM25 length:** the first version of the live Go test expected the passage that says the phrase
  twice to win. A short annex line won instead, because BM25 weighs by passage length. The test was
  wrong: the fixture now makes the annex long.
- **No router:** `DocumentCards.test.tsx` renders the cards without a router, and the snippet read
  the query with `useSearchParams`. The hook now runs only when a row has a match.

## What it does not prove

- **The best passage is BM25's.** On the specification it is the annex table, not the Art. 4
  clause a reader might prefer.
- **The marking mirrors the StandardAnalyzer by a regular expression** of UAX#29's word rules. It
  is not Lucene's tokenizer: an unusual script or joiner may be cut differently.
- **Phrase search only.** Loose-word content search, and `exact_terms`, are not in the library.
- **Payload:** each row carries its whole passage (up to the chunker's 2048 tokens). A page of 50
  long passages was not measured.
- **The lab VM** was not used.
