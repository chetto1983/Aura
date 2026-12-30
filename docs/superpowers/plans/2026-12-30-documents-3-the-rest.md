# Documents 3: The Rest. Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Cut on 2026-12-30** (operator: "sì, taglia così la parte 3"). Task 1 is done now, together with `documents-2-the-page`, because today a PDF with a password says "Lo sto leggendo" for ever. Tasks 2 to 6 wait for the end of the week of real use; each is done only if somebody missed it, and the ones nobody missed are dropped.

**Goal:** A file that cannot be read says why, one that failed for a moment is read soon after, an electronic invoice and a photographed paper are papers like the others, one paper can be sent as a link that ends, and the person can file a paper by telling Aura.

**Architecture:** The ingest (`services/ingest`, Python) learns three things about a file and writes them on its record: why it has no text, that an XML is an invoice, that a picture is a paper. The supervisor (`internal/ingestsupervisor`, Go) tries again soon after a service fails. The link has its own table and reuses the token, the end date and the ledger of the conversations' links. The chat gets one tool over the calls the page already makes.

**Tech Stack:** Python with CocoIndex, iscc-tika and `a38` 0.1.8 (Apache-2.0); Go 1.27; ArcadeDB 26.12.1; Postgres; React 19.

**Spec:** `docs/superpowers/specs/2026-12-27-documents-like-paperless-design.md`: section 1 points 9 and 11, section 2 point 10, section 5, section 6, "In what order" point 3. It starts after `documents-2-the-page` is closed.

## Global Constraints

- **"Come fa Paperless-ngx, niente di più niente di meno"** (operator). A control that is in neither the spec nor this plan is not added.
- **A file is never lost for what is in it.** A fault of the file gives a record with its reason; a fault of a service raises and is tried again. The two are never confused: a memoized blank answer would never be read again.
- **Nothing already read is paid for twice.** The billed calls stay memoized on the bytes and the name (`media.py`); a task that changes `_extract` says how many files it runs again, and none of them calls a model.
- **No technical word or id for a person.** The reasons are sentences, in Italian and English.
- **No new gate.** Setting the fields of one's own papers from the chat asks nobody (CLAUDE.md, "Not a prison").
- **The migration's number is read from the directory when the task lands.** `aura` and `aura-ingest` are deployed together, always `all`.
- **Models:** `opus` for Tasks 2, 5 and 6 and for the final review, `sonnet` for the rest and for the reviews.
- **Tests:** only the task's own by name, Go in WSL, web on Windows. Each task closes with its E2E on the lab VM, in the operator's Chrome and on their phone, with invented papers marked and deleted after.

## Review Focus

1. **A service down looks like a file that is broken,** and its paper is marked for ever: the reader is unreachable, out of credit, slow. Task 1.
2. **One file that always fails** makes every run start again, or keeps the others waiting. Task 2.
3. **An XML that is not an invoice,** an invoice with two bodies, a signed one in base64, one with a field the library does not know. Task 3.
4. **A holiday photo taken for a paper,** and a paper taken for a photo. Task 4.
5. **A link that outlives its paper:** trashed, renamed, purged, its owner's account closed, the switch turned off. It answers the same nothing in every case. Task 5.

## What was measured before writing it (2026-12-30)

- **The extractor on eleven files.** It says nothing at all for a PDF with a password (0 characters, `pdf:encrypted` true), for a Word file with a password (0 characters and no mark: the file is an OLE container under
  a `.docx` name) and for a PDF cut in half (0 characters, not encrypted). It raises for a cut Word file. A PDF with only an owner's password reads as any other. After an empty answer a PDF goes to the reader of
  scans, whose page renderer exits 1 for the first ("Incorrect password") and the third ("Couldn't find trailer dictionary"): the ingest raises there, so today those files fail at every pass and never get a record.
- **`a38` 0.1.8 on nine files,** 7 ms each. It reads a plain invoice, the codes TD29 and RF20 of 2025, and signed files as OpenSSL writes them. It refuses an element it does not know, a signed file in base64 and a cut
  one. Its last release is of January 2024, so new fields will come. `invopop/gobl.it.sdi` is alive (December 2026) but in Go, and the text is made in Python.
- **After a momentary failure** four papers of 59 waited for the next full pass, up to 30 minutes; and one scan whose reading timed out held the eight papers behind it for 2 min 17 s.

## Decisions taken while writing this plan

1. **The reason is one word on the record:** `unreadable` is empty, `password`, `empty`, `broken` or `no_text`. The page turns it into a sentence; the agent's search says it too, so she does not answer "non trovo nulla".
2. **`a38` first, and the few fields by name when it refuses** an element it does not know: sender, type, date, number, total and lines, with `defusedxml`, which `a38` already brings. The text for the search is written in words from
   the same data. The signature is not verified, and nothing says it was.
3. **A photograph is a paper when the reader says so,** in the same call that describes it: no second model call. Pictures already read stay as they are.
4. **The link opens the file itself, as Paperless's does,** and not a copy: a paper in the Trash has no link. It needs an end date, at most the longest allowed for the conversations' links, and the same switch
   (`AURA_SHARE_PUBLIC_ENABLED`). Paperless also has a link without an end; this has not (spec).
5. **One tool, `document_update`,** for type, correspondent, date, tags and title. A type or a tag the person names and does not have is made, because they asked for it by name.
6. **LibreChat and Hermes** have no library of papers (spec). **Muse** gives a document no sender, type or tags; how it sends one as a link is looked at live on the day of Task 5.

---

### Task 1: Why a file cannot be read

**Files:** `services/ingest/extract.py`, `media.py`, `app.py`, `arcade.py`, `cmd/aura-media-index/main.go`, `internal/docfields/library*.go`, `records.go`, `internal/agent/tools/document_search_view.go`, `web/src/documents` (the row being taken in, the card, the open document).

**Interfaces, produces:** `extract.Unreadable(reason)`; `IndexedDocument.unreadable: str`; the JSON field `"unreadable"` on a document row; exit code 4 of `aura-media-index`: the file cannot be opened.

- [ ] **Step 1: Failing tests, Python.** Each of the eleven files above, made by the test: password PDF and Word → `password`; 0 bytes → `empty`; cut PDF, cut Word → `broken`; a scan in which the reader finds nothing → `no_text`; owner's password, HTML under a `.pdf` name → read as today. The reader unreachable, a timeout, a 402 → it raises, and there is no record. Each unreadable file has its record, name and size.
- [ ] **Step 2: Failing tests, Go and web.** The row says "Ha una password, non riesco a leggerlo", "È vuoto", "È rovinato, non riesco ad aprirlo", "Non ci ho trovato testo", and so do the open document and the search's answer. Such a file does not stand under "Da controllare" and is not filled.
- [ ] **Step 3: Run.** Expected: FAIL. **Step 4: Implement, run, commit** "Say why a file cannot be read".
- [ ] **Step 5: Live, lab VM.** The four kinds loaded from the page; then the reader's address made wrong for one scan: no reason is written, and it is read when the address is right again.

### Task 2: A second try soon after

**Files:** `internal/ingestsupervisor/pool.go`, `position.go`, `services/ingest/app.py`.

- [ ] **Step 1: Measure first,** in the report: with one scan that takes 100 s and eight PDFs loaded right after, what holds the eight (one run at a time for an identity, or the run's own order), and what a run costs.
- [ ] **Step 2: Failing tests.** After a run with failed objects those objects, and only they, run again after 1, 2, 4 and 8 minutes, then at the full pass; a change that arrives in between does not wait for them; a file that always fails does not make the identity run without end; a restart keeps the count; papers loaded while a slow file is read are read before it ends.
- [ ] **Step 3: Run.** Expected: FAIL. **Step 4: Implement** the smallest change the measure allows, **run, commit** "Read a file again soon after a service failed".
- [ ] **Step 5: Live, lab VM.** The embedding made unreachable for two minutes with three papers in: all three read within three minutes of its return, against up to 30.

### Task 3: Electronic invoices

**Files:** Create `services/ingest/einvoice.py`. Modify `extract.py`, `app.py`, the ingest's requirements and image, `internal/docfields/library_file_type.go`, `pictures.go`, `internal/docfill`, `web/src/documents`.

**Interfaces, produces:** `einvoice.read(content: bytes) -> Invoice | None` (sender, receiver, document code, date, number, total, currency, lines, one for each body); text in words for the search.

- [ ] **Step 1: Failing tests.** `.xml` and `.xml.p7m`, signed binary, streamed and in base64; codes TD01, TD04 (nota di credito), TD24, TD29; an unknown element → read by name; two bodies → both in the text, the first in the fields; any other XML, an entity bomb, 40 MB → as today, and nothing hangs. The sender is the other party: for an invoice issued by the person's own firm, the customer.
- [ ] **Step 2: Failing tests, fields.** Correspondent and date come from the invoice and not from a model; the type is "Fattura" by the person's own name for it, a credit note goes to the type of that name or stays a guess.
- [ ] **Step 3: Run.** Expected: FAIL. **Step 4: Implement, run, commit** "Read electronic invoices as papers".
- [ ] **Step 5: The paper.** On the open document and in the picture the invoice is a page to read, not XML. The official style sheet is looked at first, through what `a38` offers; its licence and what it adds to the image are written in the report before it is taken.
- [ ] **Step 6: Live, lab VM.** Three invented invoices, one signed, loaded from the page and from a mail attachment: found by sender, number and a line's words.

### Task 4: Photographs of papers

**Files:** `cmd/aura-media-index`, `services/ingest/media.py`, `app.py`, `internal/docfields/library_file_type.go`, `library_query.go`, `internal/docfill`.

**Interfaces, produces:** `IndexedDocument.paper: bool`, true for a picture that shows a paper.

- [ ] **Step 1: Measure first,** on the three photographed papers of `spikes/documents-fill`, five more made by photographing prints with a tilt and a shadow, and fifteen pictures that are no papers (a menu board, a screen, a book's cover, a street sign and a label among them): which is a paper, and whether sender, date and type come out of today's description or need the paper's lines. The table goes in the verification file. **The bar:** no picture that is not a paper is taken for one, and no wrong field.
- [ ] **Step 2: Failing tests.** A picture that shows a paper has its lines as text, is filled, waits under "Da controllare" and is in "Tutti"; another picture is as today; the reader is called once for each picture; those already in the library are not read again.
- [ ] **Step 3: Run.** Expected: FAIL. **Step 4: Implement, run, commit** "Take a photographed paper as a paper".
- [ ] **Step 5: Live, on the phone.** A printed invented invoice photographed with "+": in the list with its fields within a minute.

### Task 5: A link for one paper

**Files:** Create `internal/share/documents.go`, `internal/agui/documents_share_api.go`, `web/src/documents/SendLink.tsx`, a migration. Modify `internal/docfields` (`Move`, trash, purge), `internal/cron/handlers/share_expiry.go`.

**Interfaces, produces:** table `aura.document_links` (owner, document key, `token_hash` as bytes, `expires_at` not null, created at; owner RLS as migration 0041); `POST /api/documents/{id}/links` `{"days": 1|7|30}` → `{"url", "expires_at"}`; `GET` and `DELETE` for the person's own; `GET /d/{token}` without signing in.

- [ ] **Step 1: Failing tests.** The token is stored only as its hash; the address answers the same 404 for an unknown, an ended, a withdrawn one, a paper in the Trash, purged, a closed account and the switch off; a renamed paper keeps its link; another identity can neither make nor see one; the file is served so that nothing in it runs on Aura's origin (HTML, SVG and XML only as a download), with `no-store` and without its owner's name; opening is in the ledger without the reader's address; days beyond the longest allowed are refused in words.
- [ ] **Step 2: Failing tests, web.** "Invia un link" stands where the drawing has it: 1, 7, 30 days, then the address with "Copia" (on the phone the system's own sheet); the links that are alive with their day and "Togli"; with the switch off the button is not there.
- [ ] **Step 3: Run.** Expected: FAIL. **Step 4: Implement, run, commit** "Send one paper as a link that ends".
- [ ] **Step 5: Live, lab VM.** Opened in a window that is not signed in, on the computer and on the phone; withdrawn; tried again.

### Task 6: Told in the chat

**Files:** Create `internal/agent/tools/document_update.go`. Modify the composition in `cmd/aura`, Aura's prompt on documents, the verification file, `prd.md` §11, `ROADMAP.md`.

**Interfaces, produces:** the tool `document_update` (deferred): `document_id`, and any of `type`, `correspondent`, `date`, `tags_add`, `tags_remove`, `title`.

- [ ] **Step 1: Failing tests.** Names, not keys, in and out; a known name is taken without case and company form; a new type, tag or correspondent is made and said in the answer; an empty string takes the value off; the history says the person did it in the chat; another identity's paper is not found; two papers with one name → the answer asks which, and nothing changes; a rename gives the new `document_id`.
- [ ] **Step 2: Run.** Expected: FAIL. **Step 3: Implement, run, commit** "Set a paper's fields from the chat".
- [ ] **Step 4: Live, lab VM.** "Questa è una polizza, mettila con il furgone" on the paper just loaded in the chat; "le bollette di gennaio sono di casa" on three; ten requests in all, each checked on the page and not in Aura's answer.
- [ ] **Step 5: Final review** (opus) of the whole branch, one fix wave, the push, the CI green on its SHA.
- [ ] **Step 6: Clean.** The invented papers, links and labels are removed; the plan's row leaves the roadmap with what it owes, and the plan file goes.
