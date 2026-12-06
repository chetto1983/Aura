# The CRM's known limits. Implementation plan (plan 4 of the CRM)

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:executing-plans to implement this
> plan task by task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** the limits plan 3 left written down stop being limits. A new custom field lands after
the others, not first. The CRM's refusals reach the cockpit in Italian. The administrator deletes
a field, edits a choice field's choices, and gives each stage a colour the board shows.

**Architecture:** every change rides on what Relaticle already ships: its seeder (one
`aura.patch` hunk), its validator's messages (`__()` plus `overlay/lang/it.json`), and its own
custom-field actions, `DeleteCustomField` and `SetCustomFieldOptions`, behind the overlay's
endpoints that plan 3 opened. The daemon's `/api/crm/settings/*` routes gain one verb each; the
cockpit's "Campi" and "Fasi" dialogs gain the buttons.

**Tech Stack:** Go 1.27; Relaticle 3.14.1 (Laravel 12) in the `docker/aura-crm` overlay; React 19
and the cockpit's CRM surface.

**Spec:** [docs/superpowers/specs/2026-12-05-crm-cockpit-view-design.md](../specs/2026-12-05-crm-cockpit-view-design.md);
the limits are those listed in
[docs/superpowers/verification/2026-12-05-crm-administration.md](../verification/2026-12-05-crm-administration.md),
"What this does not prove", and the fifth one (a stale stage list) closed on 2026-12-06 in its
CodeRabbit sweep.

**Prerequisite:** plan 3 ([2026-12-05-crm-administration.md](2026-12-05-crm-administration.md)).

## Global Constraints

- Every task ends in something the running Aura does, checked live on the local stack and then on
  the lab VM by the operator.
- Relaticle's code changes only in the overlay (`docker/aura-crm/overlay`, `aura.patch`), so each
  change is visible and proposable upstream.
- No new Aura table, env var or MCP tool.

## LibreChat / Hermes

Neither has a CRM or an administrator's editor for a sidecar's custom fields (read in plan 3,
2026-12-06, LibreChat at `7b580c4`, Hermes at `55f5ea18`): nothing to take.

## Decisions taken while writing this plan

1. **The order is the seeder's bug, fixed in the seeder and backfilled once.** Measured
   2026-12-06: `CreateWorkspaceCustomFields::fieldRow` sets no `sort_order`, so every seeded field
   holds NULL. `CreateCustomField` gives a new field `max(sort_order) + 1`, which is 1 when all are
   NULL, and every reader orders by `sort_order` ascending (`SortOrderScope`,
   `FieldsController::index`), where Postgres puts NULLs last: the new field shows first, and the
   seeded ones in no defined order among themselves. Upstream `main` has the same code (read
   2026-12-06). The fix: the seeder numbers each entity's fields in its enum's order;
   `aura:ensure-workspace`, which runs at every start, renumbers once a workspace that still holds
   a NULL: the seeded fields in their enum's order, then the others in their own order. With no
   NULL left, it changes nothing. Relaticle's own reorder (`ManageCustomFieldSection::updateFieldsOrder`)
   is a Livewire method on the panel, not an action a command can call. The run found two more
   causes (verification file, Task 1): the MCP schema reads the fields with `withoutGlobalScopes()`,
   which drops `SortOrderScope`, so `aura.patch` orders it; and the Go MCP SDK decodes
   `structuredContent` into a map, so the daemon sorted the schema's keys. It now answers with
   Relaticle's text when that is a JSON object: `Response::structured` encodes the same array, in
   order.
2. **The validator's messages go through `__()`, every one of them.** They serve the assistant
   and the cockpit alike, and the option plan's messages already do (the stale-list refusal reached
   the cockpit in Italian on 2026-12-06). The agent reading Italian is what the rest of Relaticle
   already gives it under `APP_LOCALE=it`. Laravel's own "(and :count more error[s])" summary joins
   `it.json`.
3. **Delete is Relaticle's `DeleteCustomField`, with its own refusals.** A system field cannot be
   deleted; an active field whose records hold values must be hidden first (`forDelete`). The
   cockpit offers "Elimina" on non-system fields and shows the CRM's reason; it asks for
   confirmation, because the values go with the field.
4. **One options endpoint for every choice field; the stages are one of them.** The stage editor
   already does what a choice field needs: rename, reorder, add, remove with a target for the
   records still on a removed option, through `SetCustomFieldOptions` and its stale-list check.
   `StagesController` becomes the options endpoint of any choice field of the three entities, and
   `aura/stages` its case for the deals' `stage`. The cockpit reuses the stage editor.
5. **Colours are Relaticle's palette, where the field enables them.** `OptionColor` has 12 colours
   and the validator accepts only those (`options.*.color` is `Rule::enum`); the seeded stages
   already carry one each. The editor offers the palette when the field's `enable_option_colors`
   is on; the board shows each stage's colour on its column.

## File structure

- Task 1: the `CreateWorkspaceCustomFields` and `CustomFieldSchema` hunks of `aura.patch`;
  `overlay/app/Console/Commands/AuraEnsureWorkspaceCommand.php`; `internal/agui/crm_api.go`
  (`crmBody`).
- Task 2: the `CustomFieldDefinitionValidator` and `lang/en.json` hunks of `aura.patch`;
  `overlay/lang/it.json`.
- Task 3: the overlay's `FieldsController.php` and `routes/aura.php`;
  `internal/agent/mcptools/crm_fields.go` and `crm_rest.go` (a 204 has no JSON);
  `internal/agui/crm_settings_api.go`; `web/src/api/json.ts`; `web/src/crm/settings/`
  (`settingsApi.ts`, `CRMFieldDelete.tsx`, `CRMFieldSettings.tsx`); the live leg in
  `internal/webauth/mcp_crm_settings_live_integration_test.go`.
- Task 4: the overlay's `StagesController.php`, renamed `OptionsController.php`, its
  `Concerns/FindsWorkspaceFields.php` shared with `FieldsController.php`, and `routes/aura.php`;
  `internal/agent/mcptools/crm_stages.go`, renamed `crm_options.go`; `internal/mcp/crm_records.go`
  (`CRMOptionChange`, `CRMOption`); `internal/agui/crm_settings_api.go`; `web/src/crm/settings/`
  (`CRMOptionsEditor.tsx` from the stage dialog, `optionDraft.ts` from `stageDraft.ts`,
  `settingsApi.ts`, `CRMStageSettings.tsx`, `CRMFieldSettings.tsx`) and the `crm.choices` words.
- Task 5: the overlay's `OptionsController.php` (`colors`); `internal/mcp/crm_records.go`
  (`CRMOption.Color`); `web/src/crm/optionColors.ts` (the palette), `web/src/crm/settings/`
  (`CRMOptionColor.tsx`, `CRMOptionsEditor.tsx`, `optionDraft.ts`, `settingsApi.ts`),
  `web/src/crm/CRMPipeline.tsx` and `crm.css` (the column's band), `web/src/components/ui/popover.tsx`
  (above a dialog).

## Task 1: A new field lands after the others

- [x] `aura.patch`: the seeder sets `sort_order` from the field's place in its enum, and the MCP
  schema orders by it.
- [x] `aura:ensure-workspace` renumbers an existing workspace's fields once (decision 1).
- [x] The daemon keeps the CRM's key order (decision 1).
- [x] Live: on the e2e workspace, the fields read in the enum's order; a field added from the
  cockpit shows last in the dialog and in the record panel; a fresh workspace gets the order from
  the seeder. Verification file.
- [ ] Lab VM (operator): the start's "Ordered the … fields" lines, once.

## Task 2: The CRM's refusals in Italian

- [x] `aura.patch`: `__()` around every message of `CustomFieldDefinitionValidator`, and their
  keys in Relaticle's `lang/en.json`, which the parity check reads.
- [x] `it.json`: their Italian, and Laravel's summary.
- [x] Live: a duplicate field name and a system field's rename answer in Italian in the cockpit;
  Laravel's summary and a system field's delete, measured on the validator itself (Task 3 brings
  the delete to the cockpit). Verification file.

## Task 3: Delete a field

- [x] Overlay: `DELETE /api/v1/aura/fields/{entity}/{field}` through `DeleteCustomField`.
- [x] Daemon: `DELETE /api/crm/settings/fields/{entity}/{id}`, administrators only (Relaticle's
  `FieldsManage`); `sendJSON` takes a 204.
- [x] Cockpit: "Elimina" with confirmation on non-system fields.
- [x] The live tier: member 403, shown with a value 422, hidden 204, its values gone.
- [x] Live: an empty field deleted; a field with values refused until hidden, then deleted; Carla's
  `DELETE` is 403. Verification file.

## Task 4: Edit a choice field's choices

- [x] Overlay: the options endpoint for any choice field (decision 4).
- [x] Daemon: `GET|PUT /api/crm/settings/fields/{entity}/{id}/options`.
- [x] Cockpit: "Scelte" on a choice field opens the stage editor for it.
- [x] Live: a choice renamed, reordered, added and removed with its records moved, seen in Carla's
  record panel. Verification file.

## Task 5: Stage colours

- [x] The editor offers the 12 colours where the field enables them (decision 5).
- [x] The board shows each stage's colour.
- [x] Live: a stage's colour changed by the operator shows on Carla's board. Verification file.
