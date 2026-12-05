# The CRM in the cockpit. Implementation plan (plan 2 of the CRM)

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:executing-plans to implement this
> plan task by task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** the person reads and edits the team's CRM in a cockpit surface, "CRM", and sees there
what the agent wrote. The agent sees what the person wrote. Contacts and companies are a list
with search and a record panel editable in place. Deals are a pipeline by stage. A record shows
its notes and tasks. A delete asks for confirmation in the cockpit and raises no approval card.

**Architecture:**
- **Backend (`internal/agui/crm_api*.go`).** `/api/crm/{entity}` for `companies`, `people`,
  `opportunities`, `notes` and `tasks`, plus `/api/crm/schema/{entity}` and `/api/crm/pipeline`.
  The browser names an entity and a verb. A fixed table maps the pair to one Relaticle tool. The
  handler calls that tool on the `crm` mount, on the signed-in identity's own session. The
  caller is `mcptools.CRMCaller`, beside `ViewCallers`.
- **The table lives in `internal/agent/mcptools`**, where the CRM's recipe knowledge already is
  (`crmDeleteTargets`, `bridge_approval.go`). There is one entity table; the delete card and the
  cockpit both read it.
- **Frontend (`web/src/crm/`).** A `crm` mode in `MODES`, lazy-loaded like the board, with three
  tabs: Contatti, Aziende, Trattative. i18n in `resources.crm.ts`, `en` and `it`. The components
  come from the candidate Task 1 measures better, chosen by the operator.

**Tech Stack:** Go 1.27; React 19, react-router 8, TanStack Query 5, Tailwind 4 and Radix (the
cockpit's own); `@svar-ui/react-grid` 2.7.7 and `@svar-ui/react-kanban` 2.7, already in
`web/package.json`; or `ra-core` 5 with Atomic CRM's components, if the operator picks them.

**Spec:** [docs/superpowers/specs/2026-12-05-crm-cockpit-view-design.md](../specs/2026-12-05-crm-cockpit-view-design.md),
sections 6-7 and "Plans" item 2. Its ecosystem search and its LibreChat / Hermes reading
(LibreChat `7b580c4`, hermes-agent `3de79b0`) cover this plan. Neither has a page outside the chat
that edits MCP-backed records. The one thing taken is LibreChat's
`POST /api/mcp/app-tool-call`: the server runs the call on the user's own MCP connection, from a
fixed allowance.

**Prerequisite:** plan 1, on PR #340. Plan 2 builds on its `crm` recipe, its per-identity token
and its Italian workspace.

## Global Constraints

**Relaticle 3.14.1, as pinned** (`internal/agent/mcptools/testdata/crm/relaticle.json`)
- List tools take `filter`, `include`, `page`, `per_page` (at most 25) and `sort`.
- Show tools take `id` and `include`. Create and update tools take `name`, or `title` for notes and
  tasks, plus `custom_fields` keyed by field code and the relation ids.
- A deal's stage is a custom field, and its options come from `get-crm-schema-tool`. They are
  stored in the language the workspace was created in.
- `aggregate-opportunities-tool` groups by stage. `attach-*` and `detach-*` link notes and tasks to
  records.
- Deletes are soft (`deleted_at`).
- A tool error is `isError`, with Relaticle's message, which is Italian except "… with ID [x] not
  found." (plan 1, known limit).

**The routes** (spec §6)
- The browser never names a tool. An entity or verb outside the table is 404.
- `isError` → 422 with Relaticle's message. A transport, mount or token failure → 502. `crm` not
  installed or not mounted → 503 `crm_unavailable`, which the surface shows as "not installed".
- Writes decode with `strictDecodeJSON`: an `application/json` body is the CSRF floor
  (`decodeBoardBody`).
- The call runs on the caller's identity session: the identity RequireAuth put in context, never
  the operator's, and never a session picked by the body.
- No approval card for a cockpit click (CLAUDE.md, "Not a prison"). The agent's own deletes keep
  their card.

**Aura's rules, as they apply in this session**
- Commits go on the session's branch; the operator merges. One atomic commit per task, by pathspec.
- Files stay at or under 600 LOC: `crm_api.go` (routes, handlers), `crm_api_errors.go` (mapping),
  and one file per surface piece under `web/src/crm/`.
- Per task, only that task's tests: `go test -race -count=1 -run '<names>' ./<pkg>/`, and
  `npx vitest run src/crm` in `web/`.
- The web build goes to `internal/webui/dist` through the repository's own recipe, never by hand.

**Live, every task** (CLAUDE.md, operator 2026-12-01)
- **Here:** `aura serve` from the tree, the `aura-crm` container of plan 1, two identities
  (`aura-model-in-the-loop`, with grants minted at creation), the cockpit driven by Playwright.
  The agent's side is a model-in-the-loop turn.
- **On the lab VM:** the operator, after the merge.
- Each task's slice is a round trip: the person edits in the cockpit and the agent reads the
  change, then the agent writes and the cockpit shows it.
- Each task appends to `docs/superpowers/verification/2026-12-05-crm-in-the-cockpit.md`: what was
  measured, and what it does not prove. Then stop and evaluate with the operator.

**Adversarial self-test before each commit**
- **Identity.** A second identity's request runs on its own session: Relaticle names it as the
  writer, never the operator.
- **Failures.** A mount that is down answers 502 or 503, never an empty list that reads as "no
  contacts".
- **The table.** A tool name in the body or the path is refused: `entity=../`, `verb=call`, an
  unknown entity.
- **Boundaries.** Page 0, page 10 000, `per_page` 26, an empty search, a name of 10 000 runes,
  `custom_fields` with an unknown code.
- **Round trips.** Go JSON → MCP → Relaticle → JSON keeps `custom_fields` values (numbers, dates,
  options, arrays) unchanged.
- **Races.** Two PATCHes of the same record: the last one wins, and both answer.

## Review Focus

1. **The route table is closed.** No request reaches a tool the table does not name, on any
   server but `crm`. → Task 1, `TestCRMRoutesReachOnlyTheirTool`.
2. **The caller's identity.** The call runs on the signed-in identity's session; a second identity
   writes as itself. → Task 2, the live leg with two identities.
3. **Errors do not read as data.** 422, 502 and 503 are distinct, and the surface shows each.
   → Task 1, `TestCRMErrorsAreNotEmptyResults`.
4. **The stage moves the deal and nothing else.** A card dropped on a column sends only that
   custom field, so a concurrent edit of the name survives. → Task 3.
5. **Delete.** The cockpit asks once, through `ConfirmDialog`, and raises no gateway card; the
   agent's delete still raises one. → Task 5.

## Decisions taken while writing this plan

1. **Aura's own candidate is SVAR, not new components.** The spec compared Atomic CRM with
   "Aura's own components". The inventory found `@svar-ui/react-grid` and
   `@svar-ui/react-kanban` already in the cockpit: the board's kanban is SVAR's
   (`web/src/board/BoardWorkspace.tsx`). Task 1 therefore compares Atomic CRM over `ra-core` with
   SVAR Grid + SVAR Kanban + the cockpit's shadcn components, on the same `/api/crm`.
2. **The read routes come first, in Task 1.** Both candidates need a data source to be measured
   on, and the routes are the same whichever wins. Task 1 builds the read half, `GET` only, and
   the measurement runs on it.
3. **One entity table.** `crmDeleteTargets` becomes the delete column of a table keyed by entity:
   label, list, show, create, update and delete tools, and the name field. The delete card keeps
   reading the same values.
4. **Stage and custom-field editing is not in this plan.** The spec leaves "who edits stages" open,
   to be settled before the pipeline task. The pipeline only needs to read the stages, and the
   seeded Italian stages serve it. Editing them needs Relaticle's admin, which no MCP tool offers;
   it is proposed as plan 3, for the operator to decide before Task 3.
5. **The AGPL source link comes with the surface** (Task 2): one line in the surface's footer,
   pointing at the pinned upstream revision and `docker/aura-crm` (plan 1, licence note).
6. **The activity feed is not in this plan.** `list-activity-tool` is unmeasured for a Member
   (spec, "does not settle"); plan 3 measures it.
7. **The operator chose SVAR, keeping Atomic CRM's UX (2026-12-05, after Task 1).** Task 2 takes
   from Atomic what Relaticle can back: avatars and a role-at-company subtitle in the list, last
   activity in words, sort, a filter sidebar (last-activity ranges and the schema's booleans),
   CSV export, linked values, related records that open in place, and a "Storia" block. Left out
   because Relaticle has no field for them: status, tags, the account-manager filter, the notes
   timeline (Task 4 reads notes) and Ctrl+K search. Measured in
   `docs/superpowers/verification/2026-12-05-crm-in-the-cockpit.md`, Task 2.
8. **Notes and tasks, as the operator chose them (2026-12-05, Task 4).** A task's status is a
   select of the CRM's own options, changed in place; the cockpit does not tell a "done" option
   from the others (Relaticle's own dashboard finds it by its translated name, a rule Aura would
   have to copy). A note is written with its title and its text, both explicit, as Relaticle's
   model has them. The links are sent on a create only: the attach and detach verbs are not
   routed, since no cockpit control moves a note to another record (the agent has the tools).

## File structure

- `internal/agent/mcptools/crm_entities.go`: the entity table, read by the card and the cockpit.
- `internal/agent/mcptools/crm_caller.go`: `CRMCaller`, the fixed-table call on the identity's
  session.
- `internal/agui/crm_api.go`, `crm_api_errors.go`: the routes and the error mapping.
- `cmd/aura/serve_agui.go`: `SetCRM(...)`, beside `SetMCPViews`.
- `web/src/crm/` (as built through Task 2): `crmApi.ts` (the routes), `crmModel.ts` (rows,
  columns, stages), `crmFilters.ts` (sort and filter), `crmForm.ts` (form and write diff),
  `crmExport.ts`; `CRMWorkspace.tsx`, `CRMTable.tsx`, `CRMCells.tsx`, `CRMFilterSidebar.tsx`,
  `CRMExportButton.tsx`, `CRMPipeline.tsx`, `CRMRecordPanel.tsx`, `CRMRecordView.tsx`,
  `CRMRecordForm.tsx`, `CRMCompanyPicker.tsx`; Task 4 adds the notes and tasks.
- `web/src/i18n/resources.crm.ts`; `web/src/shell/modes.ts` gains `crm`.

## Tasks

### Task 1: The read routes, and the UI measured (stop for the operator's choice)

- [x] `crm_entities.go` and `crm_caller.go`; `crmDeleteTargets` folded into the table.
- [x] `GET /api/crm/{entity}` (list and search: `query`, `filter`, `page`), `GET /api/crm/{entity}/{id}`,
  `GET /api/crm/schema/{entity}`, `GET /api/crm/pipeline`.
- [x] Tests: `TestCRMRoutesReachOnlyTheirTool`, `TestCRMErrorsAreNotEmptyResults`, the paging
  bounds, `crm` absent.
- [x] Live: two identities read the same people through `/api/crm/people` with their own cookies;
  `crm` stopped answers 502 or 503.
- [x] The measurement, in a container, on these routes, for both candidates:
  - Atomic CRM at `3db4d5b` on an `ra-core` data provider over `/api/crm`: what runs, and what its
    data model (`first_name`/`last_name`, `sales`) needs mapped from Relaticle's `name` and
    `custom_fields`;
  - SVAR Grid + SVAR Kanban + shadcn: one list and one pipeline;
  - for each: added bundle size, dependency conflicts (react-router 7 against 8, `@base-ui/react`
    against Radix), Italian (Atomic CRM ships `en` and `fr`), how much of it Aura would maintain.
- [x] The verification file opens with the numbers. **Stop: the operator picks the UI.**

### Task 2: Contatti and Aziende

- [x] `POST /api/crm/{entity}` and `PATCH /api/crm/{entity}/{id}`, for `companies` and `people`.
- [x] The `crm` mode, labelled "CRM"; tabs Contatti and Aziende; a list with search and paging (25);
  a record panel built from the schema's fields, editable in place; the AGPL source link.
- [x] Live: the person edits a contact's job title in the cockpit; a new agent turn reads it. The
  agent creates a company; the cockpit's list shows it. A second identity's edit is attributed to
  that identity in Relaticle.

### Task 3: Trattative, the pipeline and the deal form

- [x] Prerequisite: the operator's answer on stage editing (Decision 4). **Answered 2026-12-05:**
  the pipeline reads the seeded stages; Aura's administrator becomes Relaticle's Admin and edits
  them on a cockpit page in plan 3 (spec, "does not settle"). Order: plan 2b (import), this task,
  plan 3.
- [x] The pipeline: one column per stage option from the schema, totals from
  `aggregate-opportunities-tool`. A drop sends only the stage field. **Not paged per column
  (decided 2026-12-05):** SVAR's `dynamicData` and `request-data` are its PRO edition's, and its
  columns have no load-more; the board keeps reading at most 8 pages (200 deals) and says so, while
  each column's header counts the whole CRM.
- [x] **A deal is created and edited in the cockpit (operator, 2026-12-05).** Spec §6 gives
  opportunities a create and an update route, and no later plan gave them a form: a deal could be
  created or corrected only by asking the agent. The deal's record panel takes the same form as a
  contact's, with its company and contact picked from the CRM, and "Nuova trattativa" sits in the
  toolbar. The entity table lists a deal's writes as `update-opportunity-tool` declares them.
- [x] Live: the person moves a deal to "Chiusa vinta"; the agent reads the new stage. The agent
  moves another; the pipeline shows it after a refresh. The person creates a deal with its company
  and contact; the agent reads them.

### Task 4: Notes and tasks on a record

- [x] The writes for `notes` and `tasks` (decision 8: attach and detach not routed).
- [x] In the record panel: the record's notes and tasks; add, edit, a task's status in place.
- [x] Live: the person adds a note to a contact; the agent reads it. The agent creates a task on a
  deal; the panel shows it.

### Task 5: Delete, and the closing run

- [ ] `DELETE /api/crm/{entity}/{id}`, behind `ConfirmDialog`, which names the record.
- [ ] Live: the person deletes a `[aura-misura]` company with one confirmation and no gateway card;
  the agent's own delete in the same session still stops on its card.
- [ ] Live: a `[aura-misura]` person deleted from the cockpit, then imported again from the same CSV
  row: measure whether the upsert creates a new record or brings the deleted one back (plan 2b's
  verification file, Task 4).
- [ ] The closing run: the requirements §14 scenarios from the cockpit's side, with two identities.
  It deletes the `[aura-misura]` records of plan 2b and of Task 3 (three deals), and moves back the
  two seeded deals Task 3 moved.
- [ ] prd.md §13: the amendment, recording the measured run and what it does not prove.

## What this plan does not do (proposed plan 3, the CRM's administration)

- Aura's administrator seated as Relaticle's Admin, and "Impostazioni CRM" in the cockpit to edit
  stages and custom fields over an overlay endpoint (spec, "does not settle", settled 2026-12-05).
- The activity feed, and whether a Member may call `list-activity-tool`.
- "Via Aura" in Relaticle's activity log, from the `X-Aura-Actor-*` headers the bridge already
  sends.
- Files uploaded to the CRM (`aura-crm-storage`) in the nightly backup.
