# The CRM's known limits: verification (plan 4)

Plan: [docs/superpowers/plans/2026-12-06-crm-known-limits.md](../plans/2026-12-06-crm-known-limits.md).

# Task 1: a new field lands after the others (2026-12-06)

## Tree and stack

- The working tree of this task's commit, on `37e0718`, built into the daemon with the web bundle
  built from the same tree.
- A cloud container. Postgres 18.7 (`aura_e2e` for Aura, `aura_crm` for Relaticle) and Relaticle
  3.14.1 with this task's overlay and patch (`aura-crm:green`, rebuilt from the tree, host
  network).
- The cockpit driven by Playwright (Chromium) as the operator, who holds `identity.create`.

## Found while measuring

The plan named one cause; the run found three.

| Cause | Where | Effect |
|---|---|---|
| The seeder sets no `sort_order` | `CreateWorkspaceCustomFields::fieldRow` (upstream `main` too, read 2026-12-06) | seeded fields NULL; a new field gets `max + 1` = 1 and sorts ahead of them |
| The MCP schema has no `ORDER BY` | `CustomFieldSchema::fields`: `withoutGlobalScopes()` also drops `SortOrderScope` | the agent's schema and the form in the table's order |
| Aura sorts the schema's keys | the Go MCP SDK decodes `structuredContent` into `map[string]any`; `structuredJSON` marshals it again | `/api/crm/*` answered every object with sorted keys: the form showed a contact's fields alphabetically by code, `[aura-misura] Ultimo` (`aura_misura_ultimo`) first |

## What was measured

| Step | What happened | Evidence |
|---|---|---|
| The fix's first build, before the second and third causes were fixed | dialog: Email, Telefono, Qualifica, LinkedIn, `[aura-misura] Ultimo`; record form: Nome, Azienda, `[aura-misura] Ultimo`, Email, Qualifica, LinkedIn, Telefono | Playwright, labels read from the page |
| The lab VM's state reproduced: seeded fields set back to NULL, an added field at `sort_order` 1 | at start, `aura:ensure-workspace` printed "Ordered the … fields" for the five entities; people read emails 1, phone_number 2, job_title 3, linkedin 4, aura_misura_ultimo 5 | container log; `select … from custom_fields` |
| A second start | "The workspace aura exists." and no "Ordered" line | container log |
| A field added from the cockpit, with the three fixes | dialog: Email, Telefono, Qualifica, LinkedIn, `[aura-misura] Ultimo`; record form: Nome, Azienda, Email, Telefono, Qualifica, LinkedIn, `[aura-misura] Ultimo` | Playwright |
| A fresh workspace, created through `CreateWorkspace` in a transaction rolled back | company icp 1, domains 2, linkedin 3; note body 1; opportunity amount 1, close_date 2, stage 3; people 1..4; task 1..4. No workspace left after the rollback | `php artisan tinker`; `select count(*) from workspaces` = 0 |
| The daemon's answer | `TestCRMAnswerKeepsTheCRMsKeyOrder`: a JSON-object text is served as sent; a prose text leaves the structured content | `go test -race -run TestCRM ./internal/agui/` |

Cleanup: `[aura-misura] Ultimo` deleted from `aura_crm`, the schema cache of the workspace
forgotten; 0 `[aura-misura]` fields left.

## What this does not prove

- The lab VM: the renumbering is the operator's to watch at the next start there.
- The order after someone reorders fields in Relaticle's own panel, which no Aura identity uses.
- That every Relaticle tool sends a JSON-object text equal to its structured content. Those built
  with `Response::structured` do by construction (`json_encode` of the same array); a tool whose
  text is prose keeps its structured content, as the test shows.

# Task 2: the CRM's refusals in Italian (2026-12-06)

## Tree and stack

- The working tree of this task's commit, on `290cd32`; the daemon of Task 1 (this task changes no
  Go or web code).
- The container and stack of Task 1, Relaticle rebuilt from the tree. The build's
  `lang_parity.php` passed after the keys joined `lang/en.json`; before, it failed with "23
  Italian translation problem(s)", each "is gone from the English".
- `dockerd` reached the two-hour limit of a background command during the run and stopped every
  container; they were started again and the run went on.

## What was measured

| Step | What happened | Evidence |
|---|---|---|
| Two administrator sessions: B adds `[aura-misura] Doppio`; A, on the list it read, adds `[AURA-MISURA] DOPPIO` | A's dialog: "Il CRM ha rifiutato la richiesta: Esiste già un campo chiamato "[AURA-MISURA] DOPPIO" su people. I nomi dei campi devono essere unici per entità. Scegli un altro nome, oppure modifica il campo esistente." | Playwright, `t2-duplicate.png` |
| `PATCH /api/crm/settings/fields/people/<Email>` `{"name":"Posta"}` from the operator's page | 422 `crm_refused`, "I campi di sistema mantengono il loro nome e non si possono nascondere. …" | `fetch` in the page |
| `CustomFieldDefinitionValidator::forCreate` with two faults, then three | "I nomi dei campi devono avere al massimo 50 caratteri. (e 1 altro errore)"; "… (e altri 2 errori)" | `php artisan tinker` |
| `forDelete` on Email | ""Email" è un campo di sistema e non si può eliminare." | `php artisan tinker` |
| A choice field without choices, and a 300-character name, through the daemon's route | 400 `invalid_body`, in English, from the daemon's own bounds (`checkFieldCreate`): the cockpit's form never sends them | `fetch` in the page |

Cleanup: `[aura-misura] Doppio` deleted, the workspace's schema cache forgotten; 0 `[aura-misura]`
fields left.

## What this does not prove

- The lab VM.
- The entity in a message is Relaticle's code (`people`), not its Italian name.
- Relaticle's settings messages (`CustomFieldSettingsSchema::messages`), which the cockpit never
  sends; the agent could reach them.
- The field cap (50 per entity), not reached.

# Task 3: delete a field (2026-12-06)

## Tree and stack

- The working tree of this task's commit, on `bb61218`, built into the daemon with the web bundle
  built from the same tree.
- The stack of Task 1, Relaticle rebuilt from the tree. The cockpit driven by Playwright as the
  operator (`identity.create`) and as Carla (member).

## What was measured

| Step | What happened | Evidence |
|---|---|---|
| `[aura-misura] Da eliminare` added, then "Elimina" and the confirmation | gone from the dialog | Playwright, `t3-confirm.png` |
| `[aura-misura] Con valore` added, Marco Ferraris given a value (`PATCH /api/crm/people/<id>`, 200), "Elimina" | the confirmation stays open: "Il CRM ha rifiutato la richiesta: "[aura-misura] Con valore" è visibile e alcuni record hanno ancora un valore. Nascondi prima il campo, poi eliminalo." | `t3-refused.png` |
| The same field hidden, then deleted | gone from the dialog; Marco's record no longer carries its code | Playwright; `GET /api/crm/people/<id>` |
| Carla's `DELETE` on a field the operator had just added | 403 `crm_forbidden`; the field still listed; the operator's own `DELETE` then 204 | `fetch` in each page |
| Carla's `DELETE` on a field already deleted | 404 `not_found`: the controller looks the field up before Relaticle checks the role | `fetch` |
| The live tier (`TestCRMLive`, `mcp_live_integration`) | "an administrator's field, hidden, shown and deleted" passes: member 403, shown with a value 422, hidden 204, 0 values left | `go test -tags mcp_live_integration -run TestCRMLive ./internal/webauth/` |

Cleanup: 0 `[aura-misura]` fields left; 0 `custom_field_values` rows without a field.

## Gates

`go test -race` on `agui` and `mcptools` (`TestCRMFieldsDeleteThroughTheOverlay`,
`TestCRMFieldsDeleteAsTheIdentity`), `go vet` (also with the live tag), `golangci-lint`; the web's
`CRMFieldSettings.test.tsx` (the delete and its refusal) and `json.test.ts` (a 204), `oxlint`,
`tsc`, `prettier`.

## What this does not prove

- The lab VM.
- A member learns that a field id exists (404 against 403). Members already read every field
  through the schema, so nothing is disclosed.

# Task 4: a choice field's choices (2026-12-06)

## Tree and stack

- The working tree of this task's commit, on `7494837`, built into the daemon with the web bundle
  built from the same tree.
- The stack of Task 1, Relaticle rebuilt from the tree. The cockpit driven by Playwright as the
  operator (`identity.create`) and as Carla (member).

## What was measured

| Step | What happened | Evidence |
|---|---|---|
| `[aura-misura] Canale` added from "Campi" as a choice field with Fiera, Web, Telefono; Marco Ferraris given Fiera, Laura Bianchi Web (`PATCH /api/crm/people/<id>`) | 200, 200 | `fetch` in the page |
| "Scelte di [aura-misura] Canale" | the editor opens in the dialog: 1 record, 1 record, 0 record | Playwright |
| Web renamed "Sito web", Telefono moved up, "Passaparola" added, Fiera removed | "«Fiera» è in 1 record: spostalo in"; "Sito web" chosen; saved | `t4-choices.png` |
| The calls | `GET …/options` 200 twice (the list, then the editor's own read), `PUT …/options` 200, `GET` 200 | Playwright's request log |
| The CRM afterwards | Telefono 0, Sito web 2 (Web's id), Passaparola 0 (new) | `GET /api/crm/settings/fields/people/<id>/options` |
| Carla's record panel on Marco | "[aura-misura] Canale: Sito web"; history "Fiera → Sito web" | `t4-carla.png` |
| Carla's `PUT` on the same options | 403 `crm_forbidden` | `fetch` |
| A text field (`job_title`) | `GET` 200 with no options; `PUT` 422 "Il tipo di campo "text" non ha opzioni. …" | `fetch` |
| The "Fasi" dialog | "Prospezione" first, "1 affare" on each stage | Playwright |
| The live tier (`TestCRMLive`) | passes, the field leg included | `go test -tags mcp_live_integration -run TestCRMLive ./internal/webauth/` |

Cleanup: `[aura-misura] Canale` hidden, then deleted; 0 `[aura-misura]` fields, 0 values and 0
options without their field.

## Gates

`go test -race -run TestCRM` on `agui` and `mcptools` (`TestCRMFieldOptionsReadAndChangeOnTheFieldsRoute`,
`TestCRMFieldOptionsReadAndChangeAsTheIdentity`), `go vet`, `golangci-lint`; the web's
`CRMFieldSettings.test.tsx` (the choices edited in the dialog), `CRMStageSettings.test.tsx` and
`optionDraft.test.ts` on the new shape, `oxlint`, `tsc`, `prettier`.

## What this does not prove

- The lab VM.
- The choice types the cockpit does not create (multi-select, radio, checkbox list, toggle
  buttons): they reach the same action, unmeasured here.
- A stale list refused on a field's options, not provoked live; the stages' path is the same code.

# Task 5: stage colours (2026-12-06)

## Tree and stack

- The working tree of this task's commit, on `228f144`, built into the daemon with the web bundle
  built from the same tree.
- The stack of Task 1, Relaticle rebuilt from the tree. The cockpit driven by Playwright as the
  operator and as Carla. Only a stage of the run's own was coloured; the ten real stages were read,
  never changed.

## Found while measuring

The first run could not pick a colour: the palette's popover opened under the dialog's overlay
(Playwright: "subtree intercepts pointer events"). `PopoverContent` sat at `z-50`, the dialog at
`z-[100]`; the select's menu had already been lifted to `z-[110]` for the same reason. The fix is in
the component, with a test that compares the two layers (`popover.test.tsx`).

## What was measured

| Step | What happened | Evidence |
|---|---|---|
| The stage settings read | `colors: true`; the ten stages each with their seeded colour | `GET /api/crm/settings/stages` |
| A real stage on the board | "Prospezione": class `aura-option-purple`, band `rgb(155, 105, 255)` 3 px | computed style |
| "Fasi" | a swatch beside each of the ten stages | Playwright |
| `[aura-misura] Colore` added, "Verde" picked, saved | the CRM reads `#05d17e`, 0 records | `GET` |
| The same stage recoloured "Blu" | the CRM reads `#266df0`; the ten real stages' colours unchanged | `t5-editor.png`, `GET` |
| Carla's board | the stage's column: class `aura-option-blue`, band `rgb(38, 109, 240)` 3 px; no "Fasi" button | `t5-carla.png`, computed style |
| The test stage removed | 10 stages, none `[aura-misura]` | `GET` |
| The live tier (`TestCRMLive`) | passes | `go test -tags mcp_live_integration -run TestCRMLive ./internal/webauth/` |

## Gates

`go test -race -run TestCRM` on `agui` and `mcptools` (the colour passed through), `go vet`,
`golangci-lint`; the web's `CRMStageSettings.test.tsx` (a recolour sends only the changed colour),
`CRMFieldSettings.test.tsx` (no palette where colours are off), `optionDraft.test.ts`,
`CRMPipeline.test.tsx` (the band's class), `optionColors.test.ts` (the palette and `crm.css` agree),
`popover.test.tsx`; `oxlint`, `tsc`, `prettier`.

## What this does not prove

- The lab VM.
- A choice field's colours outside the editor: the cockpit's forms and table do not show them.
- A colour off Relaticle's palette: the cockpit offers none; Relaticle's validator refuses one.
