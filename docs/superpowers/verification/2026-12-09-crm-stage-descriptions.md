# A description for each CRM choice option, Task 1 of #356: verification (2026-12-09)

Plan: `docs/superpowers/plans/2026-12-09-crm-stage-descriptions.md`, Task 1.

Change under test:

- `e6db354b5`: each choice option of the CRM (the deal stages, and any choice field) gets an optional
  description of at most 500 characters. It is stored in the option's `settings` next to its colour.
  The changes:
  - Relaticle's `SetCustomFieldOptions` takes it, through `aura.patch`, which now covers 19 files.
  - The overlay's `OptionsController` and Relaticle's MCP schema return it.
  - Impostazioni CRM edits it in a growing textarea under each option's name.
- The Relaticle side was tested on the branch the patch is cut from (`feat/option-descriptions`
  over v3.15.1 plus `aura.patch`). `OptionDescriptionTest` has 8 cases, and 115 regression tests
  pass in `tests/Feature/CustomFields`, `SetCustomFieldOptionsToolTest` and `SchemaResourcesTest`.
- One fresh review: no Critical or Important finding. The minors are in the plan's ledger.

## Tree and stack

- Lab VM `192.168.101.158`. At 11:32 UTC the operator asked the cockpit to apply the update to
  `d38f6cfe6`. That revision is `e6db354b5` plus two docs commits from parallel sessions. The
  updater reported "Aura image update completed; the appliance is healthy" at 11:35.
- `aura`, `aura-crm`, `aura-crm-worker` and `aura-crm-scheduler` are on `d38f6cfe6`, Relaticle
  3.15.1, and all four are healthy.
- Driven as the operator:
  - the cockpit in Chrome, for the stages dialog;
  - the cockpit's routes, for the rest: `/api/crm/settings/stages`, `/api/crm/schema/opportunities`,
    `/api/crm/companies`, `/api/crm/opportunities`, and `/agent/run` (AG-UI SSE, one new
    conversation, the VM's configured model route).
- Test data: one company named after a row of the operator's client file (a client in the
  province of AL), and one deal for it in Prospezione. Both were tagged `[aura-misura]` and deleted
  afterwards. The client's name and code stay out of this file.

## What was measured

| Step | What happened | Evidence |
|---|---|---|
| Before | The 10 stages answer `description: null`. The key is present, so the new overlay answers it. The schema's stage options are `{id, label}` | `GET /api/crm/settings/stages`, `GET /api/crm/schema/opportunities` |
| Test data | Company and deal created, 200 and 200. The deal shows on the board under Prospezione, "1 trattativa" | cockpit API, Chrome |
| Write in the dialog | Trattative → Fasi. Each stage has a "Cosa vuol dire questa fase (facoltativo)" field under its name. #356's text for Prospezione was typed in and saved. The dialog closed with no error | Chrome |
| After reload | Reopening Fasi shows the text under Prospezione, grown to two lines. The other stages stay empty. Prospezione keeps its colour | Chrome |
| Route | Prospezione: `description` = "Ricerca e individuazione di un nuovo cliente o di una nuova opportunità presso un cliente esistente.", `records` 1. The other 9 answer `null` | `GET /api/crm/settings/stages` |
| MCP schema | Prospezione's option is `{id, label, description}` with the same text. The other 9 options carry no `description` key | `GET /api/crm/schema/opportunities` |
| The agent | Asked "In che fase è la trattativa [aura-misura] Fornitura … nel CRM, e cosa vuol dire quella fase?", it called `crm__search`, `crm__get-crm-schema-tool` (opportunity) and `crm__get-opportunity-tool`. It answered Prospezione, quoted the description from the schema, and said that of the 10 stages only Prospezione has a description | SSE tool calls and the final text |
| Clear | A `PUT` with `description: ""` on Prospezione only: 200. Prospezione reads back `null`, keeps `#9b69ff`, and its 1 record is still there | `PUT /api/crm/settings/stages` |
| Clean-up | Deal and company deleted, 200 and 200. Prospezione back to 0 records and `null` | cockpit API |

## What this does not prove

- The ⓘ in the deal form (Task 2) and the new stage list (Task 3) are not built yet.
- Not run on the VM:
  - an encrypted choice field;
  - a 501-character description;
  - a save from Relaticle's own Filament settings page.
  The first two are covered by the Pest tests. The Filament save path was read in review, and the
  model hook it relies on is Pest-tested.
- The dialog is about twice as tall now, with one field under every option. The spec left "every
  option, or only after Aggiungi descrizione" to the builder. At the stop the operator ruled that the
  field stays visible under every option.
- Relaticle's `lang:extract --check` stays red on the patched tree. It flags the two Laravel
  validation-summary keys that `aura.patch` adds on purpose for the Italian. Relaticle's tests are
  not part of Aura's CI.

# Task 2: the ⓘ next to a choice field in the deal form (2026-12-09)

Change under test:

- `56016ca5e`: a choice field whose options carry at least one description gets an ⓘ button next to
  its select in `CRMRecordForm`. The button opens a popover that lists every option with its
  description, marks the chosen one "(attuale)", and has its own Chiudi button. A field whose
  options have no description shows no button.
- `b009a536c`: the review's one Important finding, fixed. The popover was not capped in height and
  could run off a short screen. Its height is now capped at the room left in the viewport, it
  scrolls, and it opens scrolled to the chosen option. The review's minors were fixed in the same
  commit.
- Vitest: 23 cases across `CRMOptionHelp.test.tsx` and `CRMRecordForm.test.tsx`, green. They cover
  closing with Escape and with Chiudi, and the stage and typed name surviving an open and close on
  an existing deal and on a new one, with no POST or PATCH sent.

## Tree and stack

- At 12:26 UTC the operator asked the cockpit to apply `b009a536c`. The updater reported "Aura image
  update completed; the appliance is healthy" at 12:28. `aura`, `aura-crm`, `aura-crm-worker` and
  `aura-crm-scheduler` are on `b009a536c`, Relaticle 3.15.1, and all four are healthy.
- Test data:
  - #356's texts were set through `PUT /api/crm/settings/stages` on three stages: Prospezione,
    Qualificazione and Negoziazione/Revisione. The other seven were left empty, so the "—" row also
    shows.
  - One company named after a row of the operator's client file, and one deal for it in
    Prospezione. Both were tagged `[aura-misura]`.
  - Everything was removed afterwards. The client's name and code stay out of this file.
- Driven in Chrome as the operator. The window is 1718 px wide. The narrow case ran in a
  same-origin iframe 386 px wide, overlaid on the page: the window is maximized and does not shrink.
  The cockpit's media queries follow the iframe's width, so it renders its phone layout, with the
  bottom tab bar. The clicks were real pointer clicks at screen coordinates.

## What was measured

| Step | What happened | Evidence |
|---|---|---|
| Existing deal, wide | Edit opens the form. Fase shows Prospezione with an ⓘ beside it. A click opens "Spiegazione delle fasi": 10 stages, Prospezione highlighted and read as "Prospezione (attuale)", the seven without a text showing "—". Focus lands on Chiudi. The popover's max height is 495.6 px, inside the room below the header | Chrome, DOM |
| Keyboard | Escape closes it, and focus returns to the ⓘ button. Enter on the ⓘ opens it, and Enter on Chiudi closes it | Chrome, `document.activeElement` |
| Typed field kept | " test" was typed at the end of the name before opening the help. After closing, the name still carried it and Fase still read Prospezione. Annulla dropped the edit | Chrome, DOM |
| New deal | Nuova trattativa, name "[aura-misura] nuova prova", Fase set to Qualificazione. The ⓘ opens with Qualificazione "(attuale)" and focus on Chiudi. Enter on Chiudi closes it, focus returns to the ⓘ, and the name and Qualificazione are kept. Annulla: no deal created | Chrome, DOM, the board |
| No save behind the user's back | The deal's history, opened afterwards, shows only "l'ha creato". No update was recorded from the edits above | the deal panel's Cronologia |
| Narrow, 386 px | In the edit form the ⓘ sits beside the select. The tap opens the popover from 30 px to 371 px across, and from 19 px to 485 px down a 776 px-high viewport. Its max height is 465.6 px, and its 637 px of content scroll. Scrolled down, "Chiusa persa", the last of the 10, is fully visible | iframe DOM, screenshots |
| Narrow, close | A tap outside closes it. Fase still reads Prospezione and the name is unchanged. Annulla closes the form | iframe DOM |
| Clean-up | The three descriptions were cleared: 200, and every stage keeps its colour. Deal and company deleted, 200 and 200. All 10 stages are back to 0 records, and every description reads `null` | `PUT /api/crm/settings/stages`, cockpit API |

## What this does not prove

- No real phone was used. The narrow case was a desktop Chrome iframe driven with a mouse, not touch
  events on a phone's browser. The new-deal form was run only in the wide window.
- No screen reader was run. "(attuale)" was read from the DOM's `sr-only` text, not heard.
- A choice field other than the stage was not run on the VM: the CRM has none with descriptions.
  The Vitest case "names a field other than the stage by its own name" covers the label.
- In the narrow popover the Chiudi button scrolls out of view with the list: the header is not
  sticky. Tapping outside and Escape still close it. This is a minor, recorded in the plan's ledger.

# Task 3: the 11 stages of #356 in the lab VM's CRM (2026-12-09)

No code. The operator chose the lab VM's CRM, approved the old → new table, and asked for the stages
to be applied through the PUT. A text field "Motivo della perdita" on deals was also approved, and
added: no existing field could be reused, since deals had only Importo, Data di chiusura and Fase.

## Before

`GET /api/crm/settings/stages` returned the 10 stages of the default pipeline, all with 0 deals:
Prospezione, Qualificazione, Analisi delle esigenze, Proposta di valore, Identificazione dei
decisori, Analisi della percezione, Proposta/Preventivo, Negoziazione/Revisione, Chiusa vinta and
Chiusa persa.

## The change

| # | Before | After |
|---|---|---|
| 1 | Prospezione | Prospezione |
| 2 | Qualificazione | Qualificazione |
| 3 | Analisi delle esigenze | Analisi problema / Esigenza (renamed: same id and colour) |
| 4 | — | Valutazione tecnica (new, magenta) |
| 5 | Proposta di valore | Proposta tecnica (renamed) |
| 6 | Proposta/Preventivo | Proposta economica / Preventivo (renamed) |
| 7 | Negoziazione/Revisione | Negoziazione / Revisione (renamed) |
| 8 | — | Attesa decisione / Ordine (new, amber) |
| 9 | — | Sospesa / Posticipata (new, lime) |
| 10 | Chiusa vinta | Chiusa vinta |
| 11 | Chiusa persa | Chiusa persa |
| ✕ | Identificazione dei decisori | removed; replacement Qualificazione (0 deals moved) |
| ✕ | Analisi della percezione | removed; replacement Negoziazione / Revisione (0 deals moved) |

The 11 descriptions are #356's texts, verbatim.

## What was measured

| Step | What happened | Evidence |
|---|---|---|
| First PUT | 422 `crm_refused`: "Il colore di un'opzione deve essere uno dei colori della palette." The slate `#64748b` proposed for Sospesa is not one of Relaticle's twelve. The stages read back unchanged: the refusal is atomic | `PUT /api/crm/settings/stages` |
| Second PUT | Sospesa took lime `#aabf29`, the one palette colour left free that is not red. 200. The re-read gives the 11 names in #356's order. Each description equals the issue's text, and the record sum is 0 before and 0 after. The renamed stages keep their ids | the same route, the script's assertions |
| Field | `POST /api/crm/settings/fields/opportunities` `{"name":"Motivo della perdita","type":"text"}`: 201, code `motivo_della_perdita` | cockpit API |
| Cockpit | The board shows the 11 columns. Nuova trattativa: the form has Fase with its ⓘ and the field Motivo della perdita. The ⓘ lists the 11 stages, each with its text. Annulla: nothing saved | Chrome, DOM |

## What this does not prove

- With 0 deals in the CRM, no replacement moved any deal. The move path is the dialog's, and its
  tests cover it; this run did not exercise it.
- Sospesa / Posticipata is an ordinary stage. Today no stage counts as won or lost
  (`CRMPipeline.tsx`, `CrmSummaryQuery`), so it is never counted as a loss. Nothing makes
  Motivo della perdita required when a deal moves to Chiusa persa.
- The appliance's CRM was not changed. The operator chose the lab VM.
