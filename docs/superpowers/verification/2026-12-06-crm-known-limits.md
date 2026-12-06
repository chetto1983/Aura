# The CRM's known limits: verification (plan 4)

Plan: [docs/superpowers/plans/2026-12-06-crm-known-limits.md](../plans/2026-12-06-crm-known-limits.md).

# Task 1: a new field lands after the others (2026-12-06)

## Tree and stack

- The working tree of this task's commit, on `2b9e3d4`, built into the daemon with the web bundle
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
