# The duplicates of a document: E2E (2026-12-04)

Task 1 of `docs/superpowers/plans/2026-12-04-documents-paperless-behaviours.md` (spec A2 of
`docs/superpowers/specs/2026-12-04-documents-and-graph-on-arcadedb-design.md`). Code: `0b95162`.
Live spec: `web/e2e/documents-duplicates-live.spec.ts`.

This run was not on the lab VM. It used the local Docker stack (operator, 2026-12-04: "Hai docker
non ti serve la VM").

## Where it ran

- **Host:** Claude's cloud dev container, CPU only.
- **Stack:** the services of CI's `web-e2e` job, with its environment values.
  - `aura-postgres` (database `aura`, 146 migrations from `aura db migrate`).
  - `aura-arcadedb` 26.11.1.
  - `aura-llama-embed` (EmbeddingGemma-300M Q8_0).
  - Garage v2.6.0, S3 port 3900 and admin port 3903.
  - `aura-ingest` with `.github/compose.ci-web-e2e.yaml` (10 s scan).
- **Ingest image:** `ghcr.io/chetto1983/aura-ingest:edge`, revision `02e4e4b`. `make ingest-image`
  could not run: Docker Hub answered 429 for the `python:3.15-slim-bookworm` base. No file under
  `services/ingest` or `docker/aura-ingest` changed between `02e4e4b` and `0b95162`, so it is the
  same ingest code.
- **Aura:** `aura serve` built from `0b95162` with the web dist embedded, started by
  `scripts/web_e2e_ci.sh` (profile `dev`, HTTPS proxy). The operator was seeded by
  `scripts/authula_seed_e2e.go`.
- **Browser:** the pre-installed Chromium build 1243 under Playwright 1.65.1, which expects 1255.
  It was reached by a local browsers directory that links the expected build names to the installed
  ones.

## What it measured

Run: `AURA_E2E_LIVE_DOCUMENTS=1 bash scripts/web_e2e_ci.sh --project=chrome --workers=1
e2e/documents-duplicates-live.spec.ts`. Result: 2 passed in 43.4 s, at 1440 px (22.5 s) and at
390 px (20.2 s). After the most-recent-only change, the same run with the reload check passed
again: 2 passed in 42.2 s.

Each width ran with its own run id:

1. **Upload:** a generated PDF `dup-<run>.pdf` was uploaded through the Processing view and indexed.
   Then the same bytes were uploaded as `dup-<run>-copia.pdf`. Both were accepted and both indexed.
2. **Queue warning:** the copy's queue item, at "Indexed", shows "Kept. The same bytes are already
   in the archive as:" with a link named `dup-<run>.pdf`. After a page reload, which reads both
   details afresh, the copy still warns and the original's item shows no warning. Only the most
   recent copy warns (operator, 2026-12-04). Each duplicate carries `older`, meaning it was
   indexed no later than this document, and the queue names only the older ones.
3. **Hash:** both list rows carry the same `raw_sha256` of 64 hex characters.
4. **Detail:** "Open document" on the copy leads to a "Duplicates" section with exactly one link, the
   original. Following it, the original's section lists exactly the copy.
5. **API filter:** `GET /api/documents?file_type=all&search_mode=name&duplicates=true&q=<run>`
   returns exactly the two ids.
6. **List toggle:** in the library, "Duplicates" goes from `aria-pressed=false` to `true`, the
   address gains `duplicates=true`, and both files are listed. At 390 px the toggle is in the
   Filters panel, beside Suggestions.
7. **Clean-up:** the run deletes both files through `DELETE /api/filemanager/files`. Afterwards
   ArcadeDB holds no `dup-%` row and the operator's bucket holds 0 objects.

Screenshots of the queue, the detail and the list at both widths are attached to the run.

Before the run, the same build passed:

- **Go:** the docfields tests, unit and `arcadedb_integration` against ArcadeDB 26.11.1 (15 s), and
  the agui tests, all with `-race`. `golangci-lint` v2.14.0 reported 0 issues.
- **Web:** the documents vitest suite (102 tests), `tsc -b`, oxlint and the lint contract.

## Runs that failed on the way

- **No bucket.** The Garage started earlier for the retrieval measurement published only port
  3900. Without the admin API, `aura serve` could not mint the operator's bucket, and the ingest
  supervisor logged "identity has no usable Garage binding". After the container was recreated with
  port 3903, the bucket `aura-<identity>` was minted on first use.
- **Spec bugs, not product bugs:**
  - a queue-item locator matched by text, so the original's name also matched the copy's item,
    whose warning links to it;
  - the API search used name mode with a token that is in the content;
  - at 390 px the Filters panel was not opened first.

## What it does not prove

- **The lab VM** and its GPU sidecars were not used.
- **Images, scans and audio** were not tried. Only one PDF was, with no OCR sidecar.
- **"Most recent" means the latest `indexed_at`, not the latest upload.** Ingest stamps
  `indexed_at` when it processes an object (`services/ingest/app.py`). A full re-index after an
  ingest upgrade restamps every document in one pass, and could then reverse the order of two copies
  uploaded before it. That was not tried. Two copies stamped in the same millisecond both warn; that
  case is pinned only by `TestTwoCopiesIndexedTogetherAreEachOlder`.
- **Scale:** the duplicates filter runs a `GROUP BY` subquery over every `IndexedDocument`. It was
  not timed on a large library.
- **Preview:** the PDF preview pane showed "404 page not found", because the Craft apps are not
  built into this local binary. That is unrelated to this task and was not checked.
