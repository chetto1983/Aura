# The agent reads and searches the operator's document notes (2026-12-05)

**What was measured.** The real agent, on the `single_user_hardened` profile, with Claude as its
model. The scenario covers two tasks of
`docs/superpowers/plans/2026-12-05-agent-reads-document-notes.md`:
- **Task 1.** `document_search` carries each returned document's notes.
- **Task 2.** Its `note` argument searches them.

## Tree and stack

- **Tree.**
  - Task 1: `5017239`.
  - Task 2: `ba92ea5` plus the uncommitted change, so `/healthz` said `ba92ea5…+dirty`.
- **Stack.** The same local stack as `2026-12-05-documents-trash-model-in-the-loop.md`:
  - Postgres, ArcadeDB 26.11.1, Garage, `aura-ingest`, EmbeddingGemma, and the edge sandbox
    images;
  - the disposable `aura` database seeded by `scripts/web_e2e_documents_seed.sh`;
  - identity `beecb482-…`.

## Method

- **The skill.** `aura-model-in-the-loop`: `aura serve` sent every completion to `hand_llm.py`,
  and Claude answered each one by hand.
- **The notes.** Written by the operator through `POST /api/documents/{id}/notes`.
- **The turns.** They ran through `cockpit.py`.
- **Clean-up.** Every note carried `[aura-misura]`, and each was deleted with
  `DELETE /api/documents/{id}/notes/{noteId}` after its run. Both documents' note lists then read
  `[]`.

## What was measured

### Task 1: a returned document carries its notes

The run was in thread `01a245f5-…`.
- **The note.** `contratto_ACME_2026.txt` carried `[aura-misura] Pagata il 3/12 con bonifico,
  riferimento 4471.`
- **The question.** "Il contratto ACME 2026 è già stato pagato?"

| Call | Result | Ledger row |
|---|---|---|
| `document_search` (n1) | the contract carried the note in `document_fields.notes`, `notes_total` 1 | n1 ok, 12,463 bytes |

- **The answer.** The model answered from the note: paid on 3/12, by transfer, reference 4471.
- **The outcome.** The turn ended `success`.
- **The size.** The note added about 120 bytes to the result.

### Task 2: the note searched

The run was in thread `01a245fb-…`. Two notes were written:
- **The contract.** `contratto_ACME_2026.txt` again, with `… Pagata il 3/12 …`.
- **A distractor.** `fattura_2026_001.xlsx` got `[aura-misura] Da verificare con il
  commercialista.`

The question was "Quali documenti ho segnato come pagati?".

| Call | Arguments | Result | Ledger row |
|---|---|---|---|
| n1 | `{"note":"pagata"}` | a listing of one document: the contract. Its `filters` entry `note` admitted 1. The invoice was not listed. | n1 ok, 1,409 bytes |
| n2 | `{"query":"importo e termini di pagamento","note":"pagata"}` | ranked among the noted documents only: the contract | n2 ok, 3,216 bytes |
| n3 | `{"query":"importo e termini di pagamento","note":"annullata"}` | `abstained`, `filter_admits_nothing`, with `note` admitting 0 | n3 ok, 811 bytes |

- **The manifest.** It offered `note` in `document_search`'s schema and description.
- **The answer.** The model named the contract and quoted the note.
- **The outcome.** The turn ended `success`.

## What this does not prove

- **No real model.** Claude played the model, and chose to call `note` because the description
  says to. Whether DeepSeek reaches for `note` unprompted is not measured.
- **Not the lab VM.** The daemon was built from the tree, on one identity, with two notes on a
  seeded library.
- **The 5-note cap and the 600-character cut.** They are covered by
  `TestDocumentFieldsCarryTheNewestNotes` on live ArcadeDB. The model never saw a document with
  more than one note.
- **The 100-document bound of a note with a query.** It is covered only by a unit test
  (`TestDocumentSearchNoteRefusesAScopeTooWide`). No library here has 100 noted documents.
