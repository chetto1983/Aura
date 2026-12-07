# The agent reads the operator's document notes (design, 2026-12-05)

**Operator's request (2026-12-05):** "Fai il punto 2: note leggibili dall'agente". It is the
second recommendation of the same day's review. The operator writes notes on documents ("pagata
il 3/12", "da rinnovare a marzo"), and until now the model could not see them.

## The gap, measured

- **Where the notes live.** `docfields.Store` keeps them per document in `DocumentNote`
  (`internal/docfields/notes.go`), with a FULL_TEXT index on `text`.
  - The cockpit reads and searches them: `GET /api/documents/{id}/notes`, and `note=` on the list
    (`ListQuery.Note`, `library_search.go`).
- **What the agent sees.**
  - `document_search` returns, for each document, the fields from
    `docfields.Store.DocumentFields`: type, counterparty, date and tags. No notes.
  - `document_open` returns the file.
  - No agent tool reads a note, and none searches them: `grep -n Note
    internal/agent/tools/document_*.go` finds nothing.
- **Run on 2026-12-05.** In the model-in-the-loop run of
  `docs/superpowers/verification/2026-12-05-documents-trash-model-in-the-loop.md`, the
  `document_search` results carried `document_fields` and no notes.

## Threat before defence

- **What reading notes exposes.** The operator's own text on their own documents, to their own
  model. Notes are read only; nothing here writes a note.
- **The one harm worth naming.** A note can hold text the operator pasted from a mail, so an
  injection could reach the model through it.
- **What already contains it.** `document_search`'s output already reaches the model inside the
  untrusted tool envelope, as passages do. No new gate is built.

## Decisions

1. **One tool, `document_search`.** The notes go where the model already reads a document's
   metadata: `document_fields.<id>.notes`, for every document the search returns. `document_open`
   is about the file and stays as it is.
2. **Bounded.** A note holds up to 10,000 characters, and a search returns up to 50 documents.
   - **The cap.** A document carries its 5 newest notes, each cut at 600 characters with an
     ellipsis.
   - **The counts.** `notes_total` says how many notes the document has, and a cut note says
     `truncated: true`.
   - **Why these numbers.** They are a starting point, not a measurement: 8 documents (the
     default limit) times 5 times 600 is about 24,000 characters in the worst case. The E2E
     records the real size.
3. **One read-only query.** `DocumentFields` already resolves each document's `record_id`. The
   notes come from one `SELECT … FROM DocumentNote WHERE record_id IN :r`.
   - **Never `noteRecord`.** It inserts the record of a document nobody labelled, and a search
     must not write.
4. **Searching the notes.** A new `note` argument on `document_search` searches the notes alone,
   as the cockpit's `note=` does: a plain search never matches a note (spec A3, paperless).
   - **With no `query`.** It lists the documents whose notes match, through `ListQuery.Note`.
   - **With a `query`.** It ranks only the documents whose notes match: their ids narrow the
     retrieval, as `document_ids` does.
   - **Reported like a field filter.** A `filters` entry named `note` says how many documents it
     admitted, so an empty answer is the note's, not the library's.

## LibreChat / Hermes

Both were read at `danny-avila/LibreChat@7b580c4` and `NousResearch/hermes-agent@6d31e5c5`, with
`grep -rliE "document.?notes?|file.?notes?|annotation"`.
- **What they have.** Neither keeps operator notes on documents.
  - **LibreChat.** `file_search` (`api/app/clients/tools/util/fileSearch.js`) returns results
    grouped per file, each with its filename. Aura takes that shape: a note is one more field of
    its document.
  - **Hermes.** Notes appear only as messages about attachments
    (`gateway/session_envelope.py`).
- **Nothing to copy.**

## Out of scope

- The agent writing or deleting notes. That would be a write to the operator's own data, so it
  needs no gate, but nobody asked for it.
- Notes in the knowledge-base block of the prompt: that is per turn, and the cost is unmeasured.
