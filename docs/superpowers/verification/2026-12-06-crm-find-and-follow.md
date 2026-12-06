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

# Task 2: "Le mie attività" (2026-12-06)

## Tree and stack

As Task 1, on `e6523a5` with this task's working tree; Carla's Relaticle time zone is UTC.

## Measured before building

| Question | Answer | How |
|---|---|---|
| Is a new task its writer's? | No: `assignees_count` 0, `assignees` [] | a task created as Carla, then `get-task-tool` with `include=assignees,creator` |
| `assigned_to_me` | the tasks whose assignees hold the reader | 6 tasks assigned to Carla, 1 to nobody |
| Leaving done tasks out | `custom_fields.status $not_in [<done id>]` works (by label too) | the same tasks |
| Due-date filters | under `custom_fields` (`due_date $lt`, `$is_empty`); a bare `due_date` is refused | 422 "Filtro due_date sconosciuto" |
| Sort | `sort=due_date` ascending, no date last; `-due_date` the reverse | the same tasks |
| Assignees on a list | refused: "List tools do not expand to-many relationships" | `include=assignees` on the list |
| A non-member assignee | 422 "Il valore selezionato per assignee_ids.0 non è valido." | a made-up id |
| `who-ami-tool` | user (id, name, email, timezone), workspace, members (id, name, email), token abilities | `GET /api/crm/account`, which keeps id, name, timezone and the members' id and name |
| The done status | the option named in `TaskField::doneNames`: Done, Erledigt, Hecha, Terminé, Completata | tinker |
| The week | `[today, today + 7 days)` in the user's time zone | `CrmSummaryQuery::taskSummary` |

## What was measured

| Step | What happened | Evidence |
|---|---|---|
| "Aggiungi un'attività" on Giulia Rossetti | the form's "Assegnata a" read "carla@aura.test (tu)"; the POST carried `assignee_ids` [Carla], `people_ids` [Giulia], due 2026-12-06 | Playwright, request log; `p5t2-form.png` |
| Four tasks through the API | overdue and in three days (Carla's), Bruno's, a done one of Carla's | `POST /api/crm/tasks` 200 ×4 |
| "Le mie attività" | Scadute: scaduta; Oggi: Telefonare a Giulia; Prossimi 7 giorni: tra tre giorni. Neither Bruno's nor the done one | Playwright; `p5t2-mine.png` |
| Ticking "scaduta" | PATCH `custom_fields.status` = the done id, 200; the task read "Completata" and left the list | request log; `get-task-tool` |
| A click on "Telefonare a Giulia" | Giulia Rossetti's panel, tab Contatti | Playwright |
| The task as stored | assignees [carla], people [Giulia Rossetti], due `2026-12-06T00:00:00Z` | `get-task-tool` |
| The daemon | `assignee_ids` admitted on a task, refused as one id or on a note; `/api/crm/account` answers the person and the members, 502 without a user | `go test -race -run TestCRM ./internal/agent/mcptools/ ./internal/agui/` |
| The cockpit | groups by the person's zone (23:30 UTC is already tomorrow in Rome: a test that fails with UTC), the filter and sort sent, the tick, the empty list, a new task assigned to its writer and an existing one shown as held | `npx vitest run src/crm/CRMMyTasks.test.tsx src/crm/myTasks.test.ts src/crm/crmForm.test.ts` |

Cleanup: the five tasks deleted (200 ×5); a search for "aura-misura" answers no hit.

## What this does not prove

- The lab VM, and a time zone other than UTC on the live stack (the unit test covers Rome).
- A task the agent creates: the crm-aura skill names `assignee_ids`, but nothing makes the agent
  assign the person who asks, so such a task stays out of their list.
- A task with several assignees edited in the cockpit: a changed choice replaces them all.
- More than one page of tasks on the live stack (the view reads every page; 4 tasks were shown).
