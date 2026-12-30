---
name: crm-aura
description: "The team CRM: companies, people, deals, tasks and notes the team shares. The phone, email, role and company of a customer's, supplier's or partner's person go here, not in the memory; if unsure, look the name up here first. Also to look up a client, add a contact or a company, open or move a deal, log a note or a follow-up. Italian triggers: «nel CRM», «aggiungi il contatto», «crea l'azienda», «la trattativa», «sposta la fase». Load it BEFORE the first crm call."
---

# The team CRM in Aura

Your tools are `crm__<tool>`, deferred: `tool_search` with "crm" lists them. The whole team
sees what you write, and you are recorded as the writer for the person you work for. Creates and
updates run at once.

## Before you write: the schema

`crm__get-crm-schema-tool {entity_type}` with `company`, `people`, `opportunity`, `task` or `note`.
It gives the custom field CODES, which `custom_fields` takes exactly (`emails`, `job_title`, `stage`,
...), their type and input format, and the OPTIONS of each choice field. Read it once per entity per
conversation, before the first write to that entity.
A stage, a task status or a priority is written with an option label FROM THE SCHEMA, such as
"Prospezione" or "Da fare", never translated or guessed.

## Search before you create

The CRM does not stop every duplicate: two companies with the same name are both created. So, before
`create-people-tool` or `create-company-tool`, look the record up:
1. A person with an email: `crm__list-people-tool {filter: {custom_fields: {emails: {$has_any:
   ["<email>"]}}}}`. `$eq` is refused on emails and domains.
2. A company with a website or an email domain: `crm__list-companies-tool {filter: {custom_fields:
   {domains: {$has_any: ["<host>"]}}}}`.
3. Otherwise by name: `crm__list-people-tool` or `crm__list-companies-tool` with `{filter: {name:
   {$contains: "<surname or distinctive word>"}}}`, or `crm__search {query}` across every entity.
   `search` answers titles and URLs: the record id is what the URL ends with.

One clear match: update it, do not create. Several plausible matches: ask the operator which one,
naming them. No match: create, with the email in lower case: the CRM may take the same address in
other letters for a new one.

## A person's phone, email, role or company

- The operator, their family and friends, and whoever they deal with privately (their doctor, a
  lawyer, a teacher): in the memory at once, without a search here, also when an employer is said or
  somebody here has the same name.
- A customer's, a supplier's or a partner's person: here, after the search above. A list is replaced
  whole: send the phones or emails that stay too. Then, if the memory holds the value replaced,
  forget that one, not `supersedes`, which writes the new one there too: `memory_forget` with
  subject, predicate and the old value as `object`.
- Unsure which: search the name here, and the company if one is said. Either found: as a customer's.
  Neither: in the memory, unless they ask for the CRM or say it is a customer's, a supplier's or a
  partner's person.

If the CRM does not answer, say so, and do not write the detail in the memory instead.

## Links between records

- A person's company: `company_id` on `create-people-tool` / `update-people-tool`.
- A deal: `company_id` and `contact_id` (a person) on the opportunity.
- A note or a task attaches to records with `company_ids`, `people_ids`, `opportunity_ids`; a task's
  `assignee_ids` and a company's `account_owner_id` are workspace member ids from `crm__who-ami-tool`.
- To add a link to a note or a task that exists: `attach-note-to-entities-tool`,
  `attach-task-to-entities-tool`.

## Tasks: whose they are

The CRM assigns a new task to nobody, and "Le mie attività" lists only the tasks assigned to its
reader. So every task you create names its assignees:
- by default the person who asks: `assignee_ids: ["<user.id>"]` from `crm__who-ami-tool`;
- a colleague they name: that member's id from the same answer's `workspace_members`. A name that
  matches several members, or none: ask, do not guess.

## Reading

- One record with its relations: `get-<entity>-tool {id, include}`.
- A list: `list-<entity>-tool` with `filter`, `sort {field, direction}` and `per_page`.
  Deals in one stage: `{filter: {custom_fields: {stage: {$eq: "<label from the schema>"}}}}`.
- A task is open until its status is the label for done, here "Completata"; one with no status is open.
  Those of the person who asks: `{filter: {assigned_to_me: {$eq: true}, custom_fields: {status:
  {$not_in: ["Completata"]}}}}`.
- A company's people: list the people with `{filter: {company: {$in: ["<company id>"]}}}`, or get the
  company with `include: ["people"]`.
- The pipeline at a glance: `crm__get-crm-summary-tool`; totals by stage or period:
  `crm__aggregate-opportunities-tool {group_by}`.

## Deleting

Only when the operator asks. Do not ask them to confirm: the call stops on a card that does. Say
which record it is in your message, before the call: its name, and what tells it from a namesake.
To merge a duplicate, move its notes, tasks and deals to the record you keep first, then delete
the other.

Name the records you wrote in your answer. Do not give their URLs: nobody can open them.
