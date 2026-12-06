# The CRM's choice filters, tags, owners and bulk actions: verification (plan 6)

Plan: [docs/superpowers/plans/2026-12-06-crm-sort-and-act.md](../plans/2026-12-06-crm-sort-and-act.md).

# Task 1: a list narrows by its choice fields (2026-12-06)

## Tree and stack

- The working tree of this task's commit, on `50fb95e`, built into the daemon with the web bundle
  built from the same tree.
- A cloud container. Postgres 18.7 (`aura_e2e` for Aura, `aura_crm` for Relaticle) and Relaticle
  3.14.1 with the overlay (`aura-crm:green`, host network).
- The cockpit driven by Playwright (Chromium) as Carla, a CRM member who is not an administrator;
  the field created and deleted by the operator, an administrator.

## Measured before building

| Question | Answer | How |
|---|---|---|
| A select's operators | `$eq`, `$in`, `$not_in`, `$is_empty`; by id or label | the schema's `filterable_fields.types.select`; `$in` [id] 1, `$eq` label 1, `$in` [two] 1, `$is_empty` 5 on six companies |
| A multi-select's | `$has_any`, `$has_none`, `$is_empty`; no sort | `CustomFieldFilterSchema::operatorsForType` |
| The deals' stage | `$in` [option id] | 1 |
| Owners | companies `accountOwner` (none set on the e2e workspace); people and deals only `creator` | `$is_empty: false` 0 |

## What was measured

| Step | What happened | Evidence |
|---|---|---|
| The operator adds `[aura-misura] Settore` (Meccanica, Alimentare) to companies | 201 | `POST /api/crm/settings/fields/companies` |
| Carla sets Meccanica on Cantine Dal Molin and Logistica Adriatica, Alimentare on Officine Meccaniche Ferraris | 200 ×3 | `PATCH /api/crm/companies/<id>` |
| Aziende, the sidebar | ICP under "Solo", the new field as a group of its two options | `p6t1-companies.png` |
| Meccanica | 2 record: the two companies | Playwright, the grid and the footer |
| And Alimentare | 3 record | the footer |
| Togli i filtri | 6 record | the footer |
| Trattative, Elenco, the sidebar's "Fase" | Negoziazione/Revisione 1 record; with Prospezione 2 | the footer; `p6t1-deals.png`; `/api/crm/pipeline` counts one deal in each |
| The cockpit | the choice fields offered, `$in` or `$has_any` by type, two fields under `$and`, an option taken off by a second click; the deals' list sends the stages picked | `npx vitest run src/crm/crmFilters.test.ts src/crm/CRMWorkspace.test.tsx` |

Cleanup: the three companies' values cleared, the field hidden and deleted (204).

## What this does not prove

- A multi-select field on the live stack (Task 2 creates the first).
- The lab VM.
