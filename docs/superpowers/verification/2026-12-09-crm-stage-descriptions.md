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
  option, or only after Aggiungi descrizione" to the builder. This run shows the cost; the operator
  decides at the stop.
- Relaticle's `lang:extract --check` stays red on the patched tree. It flags the two Laravel
  validation-summary keys that `aura.patch` adds on purpose for the Italian. Relaticle's tests are
  not part of Aura's CI.
