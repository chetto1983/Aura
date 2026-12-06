# The CRM's search, "Le mie attività" and overview: verification (plan 5)

Plan: [docs/superpowers/plans/2026-12-06-crm-find-and-follow.md](../plans/2026-12-06-crm-find-and-follow.md).

# Task 1: one box searches the whole CRM (2026-12-06)

## Tree and stack

- The working tree of this task's commit, on `17fc552`, built into the daemon with the web bundle
  built from the same tree.
- A cloud container. Postgres 18.7 (`aura_e2e` for Aura, `aura_crm` for Relaticle) and Relaticle
  3.14.1 with the overlay (`aura-crm:green`, host network).
- The cockpit driven by Playwright (Chromium) as Carla, a CRM member who is not an administrator.

## Found while measuring

| What | Where | Effect, and the fix |
|---|---|---|
| A task's and a note's URL has no id in its path | `CanonicalRecordUrl::modalQuery`: `tasks?task=<id>`, `notes?tableAction=edit&tableActionRecord=<id>` (measured with `CanonicalRecordUrl::build` in tinker) | the first build read `path.Base` for every hit: a task opened `/api/crm/tasks/tasks`, 422. `crmSearchID` now reads the query for tasks and notes, as Relaticle's own `parse` does; the Go fixture carries the measured URLs |

The unit fixture of the first build had invented `tasks/<id>` and `notes/<id>`: the workspace held
no task or note to measure them on. Only the live run showed it.

## What was measured

| Step | What happened | Evidence |
|---|---|---|
| "ferraris-om", part of an email domain | Contatti: Giulia Rossetti, Marco Ferraris; Aziende: Officine Meccaniche Ferraris | Playwright, the dialog's regions; `p5t1-search.png` |
| The first contact hit | the dialog closes; Giulia Rossetti's panel opens, tab Contatti | Playwright |
| "saldatura" | Trattative: Linea di saldatura robotizzata; its panel opens, tab Trattative | Playwright |
| An `[aura-misura]` task on Giulia, searched from Aziende | Attività: the task; `GET /api/crm/tasks/<id>?include=people,companies,opportunities` 200; Giulia's panel opens, tab Contatti | Playwright, the request log |
| An `[aura-misura]` note on Giulia | Note: the note; Giulia's panel opens | Playwright |
| A blank text, and 256 characters | 400, 400; neither reaches Relaticle | `GET /api/crm/search` |
| The handler | each hit as `{entity, id, title}`; unknown types, hits without a URL and a note URL without its id dropped; `truncated` the OR of Relaticle's map; Relaticle's address never reaches the browser | `go test -race -run TestCRMSearch ./internal/agui/` |
| The box | grouped by type, "more results" shown, a task opening its contact, a note without a record saying so, "nothing found" | `npx vitest run src/crm/CRMGlobalSearch.test.tsx` (4) |

Cleanup: the task and the note deleted (200, 200); a later search for "aura-misura" answers no hit.

## What this does not prove

- The lab VM, and Carla's own records there.
- The ranking on a large workspace: 5 hits per entity, Relaticle's order.
- Choice fields, which `search` skips, and a task or a note owned only by a company or a deal
  (the order is unit-tested only).
