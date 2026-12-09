# CRM cockpit: the UI/UX audit's findings fixed and remeasured (2026-12-08)

Follows `2026-12-08-crm-ui-ux-audit.md`. The operator asked for every finding fixed, each checked
end to end on the running stack, then merged to master. During the work the operator also asked
for the amounts' currency to be chosen from the cockpit; that change ships with M1.

## Stack and method

As in the audit: this session's cloud container, not the lab VM. `aura serve` runs on the `dev`
profile, with Postgres 18.7, ArcadeDB 26.11.1 and `docker/aura-crm` built from this tree
(Relaticle 3.14.2 + Aura's overlay and `aura.patch`, which applies with `--fuzz=0`). The data are
the audit's, through the cockpit's own `/api/crm` routes. The CRM container runs with
`CUSTOM_FIELDS_DEFAULT_CURRENCY=EUR`, the value `compose.yaml` now sets.

After every commit, the web was rebuilt into the embed, `aura serve` restarted, and the CRM image
rebuilt whenever the overlay or the patch changed. Each fix was then looked at in Chromium
(Playwright), signed in as the operator in Italian with touch enabled. The final run covers 21
scenes at **1000×690**, **1366×1024** and **390×844**: 63 screenshots, every one read, with no
failed scene and no console error.

Evidence: `2026-12-08-crm-ui-ux-fixes/evidence.png` shows the state after the fixes. Its top two
rows are at 1000 px (stages, deal, long person, company, deals list, search, my tasks, deal fields);
its bottom row is on a phone.

## Fixes, finding by finding

| # | Commit | What changed | Seen on the stack |
|---|---|---|---|
| H1 | `da70db3` | The options editor gives the name its own row on a narrow screen, with the colour, count and buttons under it, and reads the name whole at 1000 px. The dialog header leaves room for the close ×. | "Identificazione dei decisori" whole at 1000 px and on the phone. The list scrolls. |
| H2 | `55dad1b` | The panel title has no clamp and wraps anywhere. The role and the company link each get their own line. | The 67-character deal name is whole in its panel. "Responsabile pianificazione della produzione presso" is followed by "Officine Meccaniche di Precisione Fratelli Bianchi & C. S.a.s." in full. |
| H3 | `55dad1b`, `59e02db` | List entries in the panel wrap anywhere. The email column is 220 px. | The 51-character email reads whole in the panel, over two lines. In the table it ends in an ellipsis. |
| H4 | `fcfdda7` | On a deal card, the contact and the close date each have their own line. | "Emanuele Borio" and "Marco Ferraris" are whole. |
| H5 | `59e02db` | Toolbar actions shrink to icons, with titles, below `xl`. The toolbar is one row at 1000 px. | At 1000×690 the toolbar is one row: seven table rows show instead of six, and the new-contact form shows four fields instead of three. |
| M1 | `f50bf3c` | Amounts group thousands at every size (`useGrouping: 'always'`) and carry the field's own currency. The currency is Relaticle's `settings.currency_code` on the field. It is read through the overlay's `FieldsController`, chosen in Campi → Importo, written back through `UpdateCustomField`, and threaded to the pipeline, overview, table and panel. | "9.400 €", "1.200 €", "185.001 €". Switching Importo to USD shows "185.001 USD" in the pipeline header. Switching it back to EUR shows "185.001 €" again, and Postgres reads `currency_code = EUR`. |
| M2 | `f50bf3c` | Phones are formatted with `libphonenumber-js` in the table, panel, history and edit form. | "+39 339 744 0232" everywhere. |
| M3 | `59e02db` | The filter sidebar yields to an open record below `xl`. | With a company open at 1000 px, the table keeps its name, contacts and deals columns. |
| M4 | `59e02db` | Column widths are set per entity, and on a phone the table shows the name plus one column. The deals list shows the stage with its colour dot. Scroll fades mark the edges that scroll. | The deals list at 1000 px shows its name, company, stage, amount and close date, with a dot before each stage. |
| M5 | `0c74611` | The patched `SearchTool` eager-loads the company of a person or deal and returns it as `subtitle`. The gateway passes it through, and the list shows it under the name. | "Amministrazione", with "ZAGO AUTOMATION S.R.L." under it. |
| M6 | `fcfdda7`, `59e02db` | The column header puts the count and the amount on their own line. The board shows a scroll fade at its right edge. | "Prospezione / 1 trattativa · 185.001 €". |
| M7 | `0c74611` | The empty task status reads "Senza stato". "Le mie attività" shows the record each task belongs to, and an overdue date in red. | "Giorgia Zago" under each task; "5 dic 2026" in red under Scadute. |
| M8 | `da70db3` | "trattativa / trattative" in the stages dialog. | — |
| M9 | `0c74611` + this commit | The field settings get Campo / Tipo column headings aligned with the rows, and every icon button has a title. | The headings line up with the rows at 1000 px and on the phone. |
| M10 | `59e02db` | The sub-tabs and the app's mode switcher fade at the edge where they scroll. Toolbar icons have titles, and the phone table shows the name plus one column. | Seen at 390 px. |
| L1 | `0c74611` | "Situazione: 8 dic 2026". | — |
| L2 | `59e02db` | "+ Aggiungi" shows only once the last entry is filled. | — |
| L3 | `0c74611` | The CSV import opens a hidden input from a "Scegli un file CSV" button (the `DocumentUpload` pattern). | A CSV chosen through the browser's file chooser reached the mapping step. Nothing was imported. |
| L4 | `59e02db` | The app nav fades at its edge when it scrolls. | — |

Every test change is a changed visible text or fixture: the commit bodies name each one.
`vitest` (193 tests in `src/crm` and `src/i18n`), `tsc`, `oxlint` and the touched Go packages
(`internal/agui`, `internal/agent/mcptools`, `internal/mcp`) are green.
The whole web suite has 13 failures in `src/chat/voice`, which this branch does not touch: they
come from this container's environment and are not measured here.

## Decisions taken while fixing

- **The currency belongs to the field, not to Aura.** Relaticle already stores it per currency
  field, and its forms use it. Aura reads it and writes it; it keeps no copy. `compose.yaml` sets
  `custom-fields.currency.default_code` to EUR (Relaticle's own is USD). That default only reaches
  a read of a field with no code stored: Relaticle 3.14.2's `CreateCustomField` pins a new field's
  settings with a literal USD. The overlay therefore creates a currency field with the configured
  code (`e56c70b`, measured 2026-12-09; the first version of this file wrongly claimed the
  compose default was enough).
- **Amounts show no decimals.** The sample deal of 185000.5 reads "185.001 €". A pipeline reads
  in round figures; the form and the history keep the exact value.

## Fixed after the merge (2026-12-09)

The first version of this file left two observations open, and CI on master `641170b` was red
in a job outside the CRM. The operator asked for all three fixed.

| What | Commit | Measured |
|---|---|---|
| The history showed a deal's amount and date raw ("185000.5", "2027-01-15") | `d09615e` | The sample deal's history reads "Importo: vuoto → 185.000,50 €" and "Data di chiusura: vuoto → 15 gen 2027". The history keeps the cents that the pipeline rounds. |
| The currency select offered all 213 codes Relaticle accepts, 61 of them retired or non-tender funds | `e56c70b` | ICU's `CurrencyMap` (current tender, no end date) leaves 152 codes. The cockpit select lists 152, with no SUR, CLF or ANG. A field that already holds a retired code keeps it offered: 153 with SUR. A code Relaticle does not know (XXZ) is refused with 422. The new case in `TestCRMLiveSignsEachIdentityIntoTheTeam` covers all of this on the running CRM. Before the store change it failed: a new currency field read USD. |
| The sandbox box image failed `Box image runtime contract` | `550d611` | `@radix-ui/react-slot` 1.5.3 (2026-12-07) imports `@radix-ui/utils/react`, which Parcel 2.16.4 resolves only with `packageExports` turned on. A minimal Parcel project fails without the option and builds with it. The box image rebuilt from this tree passes `scripts/sandbox_image_contract_test.sh` (offline init, build, Parcel bundle, browser smoke). |

The box image was built in this container from a copy of `docker/aura-sandbox/Dockerfile`. The copy
only adds the session proxy's CA and the HTTPS proxy to each stage, because this container's
egress re-signs TLS. CI builds the unmodified file.

The 13 failures in `src/chat/voice` come from this container's environment and are not measured
here; this branch does not touch those files.
## What this does not prove

- Not the lab VM, not Safari, not a real iPad: Chromium emulated the viewports and touch.
- Not light mode: every screenshot uses the dark theme.
- Not the address-book import with real contacts: no mail account was mounted.
- No CSV import was run to completion; the run stopped at the mapping step.
- The currency is measured on the deals' Importo and on a currency field the live test creates.
  The Importo field of a freshly created workspace was not remeasured: this run's workspace already
  had a code stored on it.
- Relaticle's own admin panel still creates a currency field in USD. The operator works in the
  cockpit, and the cockpit goes through the overlay.
- XCG, which replaced ANG in 2025, is not offered: Relaticle 3.14.2's list does not have it.
- The `dev` profile: no gateway decision was involved, and none is in scope here.
