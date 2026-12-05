# Keyboard shortcuts: E2E (2026-12-05)

Task 6 of `docs/superpowers/plans/2026-12-04-documents-paperless-behaviours.md` (spec A6 of
`docs/superpowers/specs/2026-12-04-documents-and-graph-on-arcadedb-design.md`). Live spec:
`web/e2e/documents-shortcuts-live.spec.ts`.

## Where it ran

The local Docker stack, as in `2026-12-05-documents-trash.md` ("Where it ran"), with the ingest
image built from this tree. One container was added: `aura-stt`, from `compose.yaml`. The
paperless workflow spec, which uploads a WAV file, needs it. The sandbox proxy re-signs TLS, so
Whisper could not download its model from Hugging Face. A scratch compose override mounted the
proxy's CA into that container only, with `SSL_CERT_FILE` and `REQUESTS_CA_BUNDLE`. The image and
the model are `compose.yaml`'s defaults.

## The E2E

Run: `AURA_E2E_LIVE_DOCUMENTS=1 bash scripts/web_e2e_ci.sh --project=chrome --workers=1
e2e/documents-shortcuts-live.spec.ts`. Two documents, `kbd-<run>-a.pdf` and `kbd-<run>-b.pdf`, are
uploaded and indexed first.

1. **List, `/`:** focuses the search, whose `aria-keyshortcuts` is `/`. The name is typed at
   Playwright's machine speed (`keyboard.type`, no delay).
2. **List, a key inside a field:** `j` typed in the search is text (`kbd-<run>j`), not a move.
3. **List, `Shift+?`:** opens the "Keyboard shortcuts" sheet. It lists "Search the documents" and
   not "Back to the list". Escape closes it.
4. **List, `j`/`j`/`k`:** focus moves to the first row, the second, and back to the first.
5. **List, `u`:** opens the file chooser.
6. **List, `Enter`:** on the focused row, opens the document.
7. **Detail, `Shift+?`:** the sheet lists "Back to the list" and not "Search the documents".
8. **Detail, `→` then `←`:** go to the second document and back to the first. The buttons carry
   `ArrowRight` and `ArrowLeft`.
9. **Detail, `Ctrl+S` inside the date field:** saves. The API returns `document_date` as
   `2026-12-05`.
10. **Detail, `Esc`:** back to the library, once the save has finished.

Screenshots of the sheet in the list and in the detail are attached to the run.

The whole list of CI's live documents step then ran in one go, with this spec added, after
`scripts/web_e2e_documents_seed.sh` had seeded the library as CI does (26 of 26 indexed in
175 s): 17 passed in 4.9 min. The first run without the seed failed `documents-live` and
`documents-filter-eval-live`, which read that corpus.

## A bug found on the way, and fixed

Typed at machine speed, the library's search lost characters. The input was bound to the route's
`q`, and the route updates in a transition. A key that came before the commit was then overwritten
by the old value. A person who types fast would see the same.

`web/src/documents/DocumentSearchBox.tsx` now keeps its own text and hands each change to the
route. A route value the box itself sent, and that arrives late, does not touch the text. Any
other route value replaces it: a cleared filter, a saved view, the back button. The first version
did this only while the box had no focus. The final review (M10) found that the back button with
the focus in the box then kept the stale text, so the box now tracks what it sent. The paperless
workflow spec still reads `q` from the URL right after `fill`, and passed unchanged.
`DocumentSearchBox.test.tsx` pins both cases: a late route value does not overwrite the text being
typed, and the back button replaces it.

## Deviations from the plan

- **`Ctrl+S` fires inside a field.** The plan says no shortcut fires inside an input. That holds
  for the plain keys. A `Mod+` combination types nothing, and a date is saved from the field you
  are editing. `pressed` in `web/src/lib/shortcuts.ts` draws that line, and the vitest suite
  covers both sides.
- **`Enter` is the browser's.** A row's name is a button, so `Enter` on the focused row opens it
  natively. The registry lists it for the sheet, and binds no handler.
- **Keys are ignored while the detail is saving.** Its buttons are disabled then, and so are their
  keys. Step 10 waits for "Next document" to be enabled before pressing Escape. Without the wait,
  the run that pressed Escape during the save's refetch stayed on the document.

## Before the run

- **Web:**
  - the documents vitest suite, among them:
    - `DocumentShortcuts.test.tsx`, with the sheet per area, the keys inside and outside a field,
      `aria-keyshortcuts`, and Escape;
    - `DocumentSearchBox.test.tsx`;
  - `src/lib/shortcuts.test.ts`, with the registry, `pressed` and `ariaKeys`;
  - `isTypingTarget` moved there from `mailWatchLogic.ts`, its tests with it;
  - `tsc`, oxlint, prettier and the lint contract.

## What it does not prove

- **Only Chromium on Linux.** `Mod` maps to `⌘` on a Mac in the sheet, and `Meta+S` is in
  `aria-keyshortcuts`, but no Mac ran it.
- **No screen reader** read `aria-keyshortcuts`.
- **Only two documents in the list.** `j` past the last row and `k` before the first are covered
  in vitest only.
- **The lab VM** was not used.
