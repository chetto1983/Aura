# The CRM's choice filters, tags, owners and bulk actions. Implementation plan (plan 6 of the CRM)

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:executing-plans to implement this
> plan task by task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** a list in the cockpit's CRM narrows by any choice field and by tags, shows a company's
owner and "only mine", acts on several records at once, and works on a phone. These are the gaps
against Atomic CRM that remained after plan 5 (the operator's list, 2026-12-06).

**Architecture:** the lists already send Relaticle's filter grammar through `GET /api/crm/{entity}`
(`filter`), and the settings already create fields through the overlay's
`CreateCustomField` route. The plan adds no table, env var or MCP tool. The daemon changes once:
`multi-select` joins the types a new field takes (Task 2).

**Tech Stack:** Go 1.27; Relaticle 3.14.1; React 19, SVAR Grid 2.7.7 and the cockpit's CRM surface.

**Spec:** [docs/superpowers/specs/2026-12-05-crm-cockpit-view-design.md](../specs/2026-12-05-crm-cockpit-view-design.md);
the gaps against Atomic CRM listed on 2026-12-06.

**Prerequisite:** plan 5 ([2026-12-06-crm-find-and-follow.md](2026-12-06-crm-find-and-follow.md)).

## Global Constraints

- Every task ends in something the running Aura does, checked live on the local stack and then on
  the lab VM by the operator.
- A filter is Relaticle's grammar, read from the schema's `filterable_fields`. The cockpit composes
  no condition the schema does not list.
- A bulk action is the person's own writes, one record at a time through the existing routes: no
  new verb and no batch endpoint.

## Inventory (2026-12-06, the running `aura-crm:green`)

Measured through `/api/crm` as Carla, with an `[aura-misura]` select field created by the operator
and deleted afterwards:

- **A select, radio or toggle-buttons field** takes `$eq`, `$in`, `$not_in` and `$is_empty`, by
  option id or by label (`CustomFieldFilterSchema::operatorsForType`). Measured: `$in` [id] 1,
  `$eq` label 1, `$in` [two ids] 1, `$is_empty` 5, on six companies.
- **A multi-select, checkbox-list or tags-input field** takes `$has_any`, `$has_none` and
  `$is_empty` (the same source), and cannot be sorted on (`json_value`).
- **The deals list** filters `custom_fields.stage` with `$in` (measured 1). The deals list has no
  sidebar today.
- **Owners.** A company has `accountOwner` (members, `$in`, `$not_in`, `$is_empty`; written as
  `account_owner_id`). No company on the e2e workspace has one (`$is_empty: false` 0). People and
  deals have only `creator`. Deals also have `stale_days`.
- **Creating a field:** the overlay runs Relaticle's `CreateCustomField` with the type it is
  given; the daemon's `crmFieldTypes` (`text`, `number`, `date`, `select`) is what limits it.
- **SVAR Grid 2.7.7** has `multiselect` and `select-row` with `toggle` and `range`.
- **Deletes** go through `DELETE /api/crm/{entity}/{id}`, the person's own write, confirmed in
  the cockpit (spec §7). Relaticle's delete is soft.

## LibreChat / Hermes

Neither has a CRM list, filters on fields or bulk record actions to take (read in plan 3,
2026-12-06, LibreChat at `7b580c4`, Hermes at `55f5ea18`). The UX reference is Atomic CRM's
contact list: filters in a sidebar, tags as coloured chips, a bulk bar over a selection.

## Decisions taken while writing this plan

1. **The sidebar lists each choice field's options.** Options of one field are OR (`$in`, or
   `$has_any` for tags), fields are AND, as Atomic's sidebar does. The deals list gets the same
   sidebar, with the stage as one of its fields.
2. **Tags are Relaticle's `multi-select`.** No new concept: the settings create one with its
   options, the panel edits it as chips, the list shows the chips with the option colours of
   plan 4.
3. **"Only mine" is a company's owner.** Relaticle has an owner only on companies. People and
   deals get none in the cockpit: the daemon does not invent a column Relaticle lacks.
4. **Bulk actions are a loop of single writes**, with progress and a stop, like the export of the
   pipeline-paging plan. One confirmation names the count before a delete.
5. **The phone gets a measurement first.** The task fixes what the measurement shows broken, and
   nothing else.

## File structure

- Task 1: `web/src/crm/crmFilters.ts`, `CRMFilterSidebar.tsx`, `CRMWorkspace.tsx`.
- Task 2: `internal/agent/mcptools/crm_fields.go`; `web/src/crm/settings/`, `crmForm.ts`,
  `CRMRecordForm.tsx`, `CRMCells.tsx`, `crmFilters.ts`.
- Task 3: `web/src/crm/crmForm.ts`, `CRMRecordForm.tsx`, `crmFilters.ts`, `CRMFilterSidebar.tsx`.
- Task 4: `web/src/crm/CRMTable.tsx`, a new `CRMBulkBar.tsx`.
- Task 5: whatever the phone measurement shows.

## Task 1: Filter a list by its choice fields

- [x] Cockpit: the sidebar lists the schema's select, radio and toggle-buttons fields with their
  options; the deals list gets the sidebar. (A multi-select or checkbox-list field already in a
  workspace is listed too, with `$has_any`: one table of types, so Task 2 adds no filter code.)
- [x] Tests: the filter sent for one option, two options of a field, two fields.
- [x] Live: an `[aura-misura]` select on companies, a company set, the list narrowed; the deals
  list by stage. Verification file.

## Task 2: Tags

- [x] Daemon: `multi-select` joins `crmFieldTypes`, with options as for `select`; tests.
- [x] Cockpit: the settings offer it; the panel edits it as chips; the list shows the chips;
  the sidebar filters with `$has_any`. (The chips are neutral: a new field's options have no
  colour until an administrator gives them one, measured `colors: false`.)
- [x] Live: an `[aura-misura]` tag field on people, two tags on a contact, the list narrowed.

## Task 3: A company's owner, and "only mine"

- [x] Cockpit: "Responsabile" in the company form (the members, as "Assegnata a"), a new company
  the writer's as Atomic does; the sidebar's "Le mie" under "Solo" (`accountOwner $in [me]`).
- [x] Live: Carla owns a company, "Le mie" lists it; another member's does not (the operator's,
  in place of Bruno's: the stack has his identity but the run had his password nowhere).

## Task 4: Act on several records

- [x] Cockpit: rows selected with a checkbox; a bar with the count, "Elimina" (one confirmation)
  and, on deals, "Sposta in fase"; progress, a stop, and the records that failed named.
- [x] Live: three `[aura-misura]` contacts deleted at once; two deals moved.

## Task 5: The CRM on a phone

- [x] Measure the five views at 390×844: what overflows, what cannot be reached.
- [x] Fix what the measurement shows; live again.
