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

# Task 3: the overview (2026-12-06)

## Tree and stack

As Task 1, on `5cdc68d` with this task's working tree.

## What was measured

| Step | What happened | Evidence |
|---|---|---|
| `get-crm-summary-tool` | counts 6 companies, 9 people, 9 deals, 0 notes; `by_stage` keyed by name, the empty stage left out; `total_pipeline_value` 527300; tasks `{total, overdue, due_this_week}` | `GET /api/crm/summary` |
| Against the lists | `/api/crm/people` 9, `companies` 6, `opportunities` 9; `/api/crm/pipeline` the same nine stages and 527300 | the routes, same session |
| Three `[aura-misura]` tasks | Carla's overdue (12-02) and today (12-06), Bruno's in two days (12-08) | `POST /api/crm/tasks` 200 ×3 |
| The tiles | Contatti 9, Aziende 6, Trattative 9, Valore della pipeline 527.300; Scadute 1, Oggi 1, Prossimi 7 giorni 0 | Playwright, the tiles' names; `p5t3-overview.png` |
| The stages | the ten stages in the board's order, each with its colour class; "Analisi della percezione" 0 | Playwright, the table rows |
| The team's line | overdue 1, due within 7 days 2 (Carla's today and Bruno's): Relaticle's week includes today | the summary's `tasks` |
| The bars | `rgb(51, 140, 237)` dark, `rgb(11, 87, 208)` light; each passes the dataviz validator against its surface and the track | `getComputedStyle`; `validate_palette.js`; `p5t3-overview-light.png` |
| The Scadute tile | opens "Le mie attività", her overdue task in it | Playwright |
| The daemon | `summary` routes to `get-crm-summary-tool` with no entity and no argument, and with an entity it does not route | `go test -race -run TestCRM ./internal/agent/mcptools/ ./internal/agui/` |
| The cockpit | the counts, the stage order with an unnamed stage last, the colour class, the reader's groups in Rome's day, the tiles opening their lists | `npx vitest run src/crm/CRMOverview.test.tsx` |

Found while measuring: "Nel team: 1 scadute" read wrong in Italian; the sentence now names the
count without a plural. The first bars (`bg-primary`, `#1F3760` in dark) were barely visible on
their track; the validator chose the replacement.

Cleanup: the three tasks deleted (200 ×3); a search for "aura-misura" answers no hit.

## What this does not prove

- The lab VM.
- A truncated summary, past Relaticle's stage limit.
- The amounts' currency: Relaticle stores none, so the numbers stand alone, as on the board.
- Whether the CRM should open on the overview: it opens on Contatti, the operator decides.

# The operator's two decisions (2026-12-06)

The operator answered the two questions Task 3 left open: the CRM opens on "Panoramica", and a
task the agent writes is assigned to the person who asks.

## Tree and stack

As Task 1, on `1a7126b` with this change's working tree; the daemon's LLM was
`aura-model-in-the-loop`'s hand endpoint, the replies written by hand.

## What was measured

| Step | What happened | Evidence |
|---|---|---|
| The operator asks: «Mettimi nel CRM un'attività: [aura-misura] richiamare Giulia Rossetti, scadenza domani.» | the turn ran to `success` | `RUN_FINISHED` in the SSE |
| `skill use crm-aura` | the prompt carries "Tasks: whose they are" | `req-190.json` |
| `crm__who-ami-tool` | answered `operator@aura.test` and the five members | ledger `c3` ok |
| `crm__list-people-tool` by name | Giulia Rossetti, one hit | ledger `c4` ok |
| `crm__create-task-tool` with `assignee_ids` [the operator], `people_ids` [Giulia], `due_date` 2026-12-07 | created | ledger `c5` ok |
| The operator's cockpit | opens on "Panoramica"; its tile "Prossimi 7 giorni 1"; "Le mie attività": the task under "Prossimi 7 giorni", 7 dic 2026 | Playwright; `p6t0-landing.png`, `p6t0-mine.png` |
| The cockpit's tests | the CRM opens on the overview and reads no list until one is chosen | `npx vitest run src/crm` (157) |

Cleanup: the task deleted (200); a search for "aura-misura" answers no hit.

## What this does not prove

- That a real model follows the skill: the replies were written by hand, following it.
- The lab VM.
