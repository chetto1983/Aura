---
name: crm-aura
description: "Read and update the team CRM (Relaticle, the crm MCP server): companies, people, deals (opportunities), tasks and notes the whole team shares. Use it to look up a client, add a contact or a company, open or move a deal through the pipeline, log a note or a follow-up task. Italian triggers: «nel CRM», «aggiungi il contatto», «crea l'azienda», «la trattativa», «sposta la fase», «aggiungi una nota al cliente». Load it BEFORE the first crm call."
---

# The team CRM in Aura

Your tools are `crm__<tool>`, deferred: `tool_search` with "crm" lists them. The CRM is shared: every
person on the team sees what you write, and Relaticle records you as the writer for the person you
work for. Creates and updates run at once; a delete stops on an approval card.

## Before you write: the schema

`crm__get-crm-schema-tool {entity_type}` with `company`, `people`, `opportunity`, `task` or `note`.
It gives the custom field CODES (`emails`, `domains`, `job_title`, `stage`, `amount`, `close_date`,
`status`, `due_date`, ...), their type and input format, and the OPTIONS of each choice field. Read it
once per entity per conversation, before the first write to that entity.
- `custom_fields` takes those codes exactly. An unknown code is refused ("Unknown custom attribute").
- A stage, a task status or a priority is written with an option label FROM THE SCHEMA, as it is
  stored: the workspace is in Italian, so "Prospezione", "Negoziazione/Revisione", "Da fare",
  "Completata". Never translate or guess one: "Prospecting" is refused, and the error lists the
  valid options.
- Dates are `YYYY-MM-DD`. `emails`, `domains`, `phone_number` and `linkedin` are arrays.

## Search before you create

The CRM does not stop every duplicate (measured 2026-12-05):
- two companies with the same name are both created;
- an email is unique only as typed: `anna@x.it` twice is refused, but `Anna@x.it` is a second person;
- a domain is unique, and a URL is stored as its host: a second company with `www.x.it` is refused
  ("è già assegnato a un altro record").

So, before `create-people-tool` or `create-company-tool`, look the record up:
1. A person with an email: `crm__list-people-tool {filter: {custom_fields: {emails: {$has_any:
   ["<email>"]}}}}`. `$has_any` ignores letter case; `$eq` is refused on emails and domains.
2. A company with a website or an email domain: `crm__list-companies-tool {filter: {custom_fields:
   {domains: {$has_any: ["<host>"]}}}}`.
3. Otherwise by name: `crm__list-people-tool` or `crm__list-companies-tool` with `{filter: {name:
   {$contains: "<surname or distinctive word>"}}}` (case-insensitive), or `crm__search {query}` across
   every entity. `search` answers titles and URLs: the record id is the URL's last path segment.

One clear match: update it, do not create. Several plausible matches: ask the operator which one,
naming them. No match: create, and write emails in lower case.

## Links between records

- A person's company: `company_id` on `create-people-tool` / `update-people-tool`.
- A deal: `company_id` and `contact_id` (a person) on the opportunity.
- A note or a task attaches to records with `company_ids`, `people_ids`, `opportunity_ids`; a task's
  `assignee_ids` and a company's `account_owner_id` are workspace member ids from `crm__who-ami-tool`.
- To add a link to an existing note or task without rewriting it: `attach-note-to-entities-tool`,
  `attach-task-to-entities-tool`.

## Tasks: whose they are

Relaticle assigns a new task to nobody, its writer included, and each person's "Le mie attività"
lists only the tasks assigned to them. So every task you create names its assignees:
- by default the person who asks: `assignee_ids: ["<user.id>"]` from `crm__who-ami-tool`, which
  answers as the person you work for;
- a colleague they name: that member's id from the same answer's `workspace_members`. A name that
  matches several members, or none: ask, do not guess.

## Reading

- One record with its relations: `get-<entity>-tool {id, include}`.
- A list: `list-<entity>-tool` with `filter`, `sort {field, direction}` and `per_page` (at most 25).
  Deals in one stage: `{filter: {custom_fields: {stage: {$eq: "<label from the schema>"}}}}`.
- A company's people: `crm__list-people-tool {filter: {company: {$in: ["<company id>"]}}}`. A list
  does not expand `include: [people]`, and `company_id` is refused as a filter.
- The pipeline at a glance: `crm__get-crm-summary-tool`; totals by stage or period:
  `crm__aggregate-opportunities-tool {group_by}`.

## Deleting

Only when the operator asks. A delete stops on a card that names the record; say which one in your
message too, before the call: its name, and what tells it from another of the same name. To merge a
duplicate, move its notes, tasks and deals to the record you keep first, then ask to delete the other.

Name the records you wrote in your answer. Do not give their URLs: they point at Relaticle's own
panel, which the appliance does not publish.
