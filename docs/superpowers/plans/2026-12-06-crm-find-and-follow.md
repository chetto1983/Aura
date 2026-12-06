# The CRM's search, "Le mie attività" and overview. Implementation plan (plan 5 of the CRM)

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:executing-plans to implement this
> plan task by task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** the cockpit's CRM finds any record from one box, shows each person the tasks assigned to
them by due date, and opens on an overview of the pipeline and the work due. Atomic CRM has the
last two on its dashboard; the search is Relaticle's own.

**Architecture:** every read rides on a Relaticle MCP tool Aura does not call yet, through the
daemon's fixed table of entities and verbs (`internal/agent/mcptools/crm_caller.go`): `search` for
the box, `list-tasks-tool` with Relaticle's `assigned_to_me` filter for the tasks, the CRM
summary tool for the overview. No overlay change, no new table, env var or MCP tool.

**Tech Stack:** Go 1.27; Relaticle 3.14.1's MCP tools; React 19 and the cockpit's CRM surface.

**Spec:** [docs/superpowers/specs/2026-12-05-crm-cockpit-view-design.md](../specs/2026-12-05-crm-cockpit-view-design.md);
the gaps against Atomic CRM listed on 2026-12-06 (conversation with the operator, after plan 4's
inventory).

**Prerequisite:** plan 4 ([2026-12-06-crm-known-limits.md](2026-12-06-crm-known-limits.md)).

## Global Constraints

- Every task ends in something the running Aura does, checked live on the local stack and then on
  the lab VM by the operator.
- A read reaches only the tool the daemon's table names for it: nothing the browser sends names a
  tool.
- Each identity reads as itself: "mine" is Relaticle's `assigned_to_me`, never a filter the
  browser composes from an id it could change.

## Inventory (2026-12-06, the running `aura-crm:green`)

- `search` (`app/Mcp/Tools/SearchTool.php`): a case-insensitive substring over the five
  entities' title and text-like custom fields (note bodies and task descriptions included), up to
  20 per entity, each hit `{type, url, title, snippet}`; the record's id is the last segment of
  its canonical URL. It skips choice fields.
- `list-tasks-tool` through `BaseListTool`: the filter grammar of `EntityFilters`, whose task
  entry carries `assigned_to_me` (a computed filter, `AssignedToMeFilter`) and `assignees`, and
  the custom field `due_date` (`TaskField::DUE_DATE`) with its date operators; `status` and
  `priority` are choice fields.
- `GetCrmSummaryTool`: `as_of`, then counts for companies, people, opportunities, tasks and notes,
  the pipeline's totals by stage, and the tasks' due status in the user's time zone.
- Aura already serves `GET /api/crm/{entity}` with `filter`, `sort`, `page` and `include`, and the
  record panel completes a task.

## LibreChat / Hermes

Neither has a CRM, a record search or a task list to take (read in plan 3, 2026-12-06, LibreChat
at `7b580c4`, Hermes at `55f5ea18`). The UX reference is Atomic CRM's dashboard and task list, read
in plan 2.

## Decisions taken while writing this plan

1. **Search is Relaticle's `search`, behind a verb of its own.** It already matches what a person
   types (names, emails, phones, note bodies) and checks `view` on each hit. The daemon adds a
   `search` verb whose entity is fixed and whose only arguments are the text and a limit. A hit on
   a person, a company or a deal opens its panel; a task or a note opens the record it belongs to.
2. **"Le mie attività" lists Relaticle's `assigned_to_me`.** Grouped as Atomic CRM does: overdue,
   today, this week, later, no date; done tasks leave the list. Completing a task is the panel's
   existing write. Amended after measuring (2026-12-06): Relaticle assigns a new task to nobody,
   so the cockpit assigns it, the writer by default, through `assignee_ids` and the members
   `who-ami-tool` lists; the daemon change the plan did not foresee.
3. **The overview is the summary tool, read once.** Its counts, the pipeline by stage with the
   stage colours of plan 4, and the tasks due, linking to the lists; nothing computed in the
   browser that Relaticle already computes.

## File structure

- Task 1: `internal/mcp/crm_records.go` (the verb), `internal/agent/mcptools/crm_caller.go`,
  `internal/agui/crm_api.go` (`GET /api/crm/search`); `web/src/crm/` (the box and its results).
- Task 2: `web/src/crm/` (the "Attività" view), the daemon only if the measured filter needs it.
- Task 3: the summary verb and `GET /api/crm/summary`; `web/src/crm/` (the "Panoramica" view).

## Task 1: Search every record from one box

- [x] Measure `search`'s answer on the e2e workspace: a person by email, a deal by name, a note by
  its body.
- [x] Daemon: `GET /api/crm/search?q=` through the `search` verb; tests.
- [x] Cockpit: the box in the CRM's header, results by type, a hit opens its record.
- [x] Live: as Carla, a contact found by email and a deal by a word of its name open their panels.
  Verification file.

## Task 2: "Le mie attività"

- [x] Measure `assigned_to_me` and the `due_date` operators on the e2e workspace.
- [x] Cockpit: the view, grouped by due date, a task opening its record, completing one.
- [x] Live: Carla sees only her tasks; one completed leaves the list. Verification file.

## Task 3: The overview

- [x] Measure the summary tool's answer.
- [x] Daemon: `GET /api/crm/summary`; tests.
- [x] Cockpit: "Panoramica", the CRM's first tab (the landing stays Contatti: the operator's call).
- [x] Live: the counts and the stage totals match the lists; Carla's due tasks are hers.
  Verification file.
