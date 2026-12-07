# CRM in the cockpit, Tasks 1-2: the read routes, the UI measured, Contatti and Aziende (2026-12-05)

Plan: `docs/superpowers/plans/2026-12-05-crm-in-the-cockpit.md`, Task 1. Branch `ccr-0dbcc008-iqvb8h`.
This file opens with the numbers the operator chooses the UI on; the run behind them follows.

## The numbers

Both candidates ran against the same live `/api/crm`, the same Relaticle 3.14.1 and the same data:
6 companies, 9 people and 9 deals spread over the 10 stages.

| | SVAR Grid + Kanban + shadcn, in the cockpit | Atomic CRM `3db4d5b`, on an Aura data provider |
|---|---|---|
| Where it runs | A `crm` mode of the cockpit (`web/src/crm/`) | A separate React app, Vite dev server, `/api` proxied to the daemon |
| Code Aura writes and keeps | 980 lines (7 files + i18n), and 403 lines of tests (16 tests) | 191 lines of provider, plus the 41,092 lines / 370 files of Atomic's `src`, which Atomic ships to be copied and owned |
| Added to what the browser loads | `CRMWorkspace` chunk 20.5 kB (8.0 kB gzip) + 0.5 kB CSS; SVAR, React and the router are already in the cockpit | a whole second app: 3.42 MB of JS (≈ 0.91 MB gzip), its own React, router and UI kit |
| New npm dependencies | none | 39 of Atomic's 51 runtime dependencies are not in the cockpit (`ra-core`, `@base-ui/react`, `@hello-pangea/dnd`, `@nivo/bar`, `react-hook-form`, `zod`, `@supabase/supabase-js`, ...) |
| Version conflicts with the cockpit | none | `react-router` 7.17 against the cockpit's 8.5; `@base-ui/react` against Radix; `lucide-react` 0.542 against 1.83; TypeScript 5.8 against 7.0 |
| Italian | yes, through the cockpit's i18n (`resources.crm.ts`), with plurals | no: Atomic ships `en` and `fr` only, so every label is English ("Contacts", "Deals", "Add a note", "Sort by last seen") |
| Amounts | the number alone (`185.000`) | `$185K`: Atomic's default currency is USD, and so is Relaticle's (see below) |
| Sign-in | the cockpit's own session | none of its own: Atomic needs its auth provider replaced; here it trusts the daemon's cookie, shared through the proxy |
| Writes | none yet (Tasks 2-5) | none: the provider refuses them, yet Atomic shows Edit, Archive, Add a note, Import CSV and New Deal, which fail |
| Licence | MIT (SVAR), MIT (shadcn) | MIT (Marmelab) |

What each one gives for free, measured on the screenshots:
- Atomic: a filter sidebar (last seen, status, tags, tasks), avatars, a notes timeline on the
  record page, Ctrl+K search, a dashboard, CSV import and export, a pipeline column total.
  Half of these read fields Relaticle has no counterpart for: `status`, `tags`, `sales_id`,
  `last_seen`, `archived_at`, deal `categories` and `index`. The provider has to invent them
  or leave them empty, and the panels that use them stay empty.
- SVAR in the cockpit: the cockpit's look, theme and language; each stage's count and total in
  the column header; a red close date once it has passed; the record beside the list or the
  pipeline instead of a page change; Relaticle's own field names in Italian from its schema.

Screenshots (1440×900, deviceScaleFactor 2, dark theme), sent to the operator in the session:
`svar-{contatti,contatto,aziende,pipeline,trattativa,trattative-elenco}.png` and
`atomicaura-{contatti,contatto,aziende,azienda,pipeline,trattativa,dashboard}.png`.

**Stop: the operator picks the UI.** The plan goes on with Task 2 only after that choice.
The operator chose SVAR, keeping Atomic CRM's UX where Relaticle can back it (Task 2, below).

## Tree and stack

- Tree: `c86f8ee` (the routes), then `4371ee3` (`include` on lists), `cce6d43` (`getJSON`
  carries the server's code), and the SVAR surface committed with this file.
- Stack: the local model-in-the-loop stack (`.claude/skills/aura-model-in-the-loop`), with
  `aura serve` on a disposable database, the `crm` recipe mounted (39 tools), Relaticle 3.14.1
  on Postgres 18.7 (`aura-crm-e2e`).
- Atomic CRM: `marmelab/atomic-crm` at `3db4d5b`, `npm ci` on Node 24, Vite 8.3.5 dev server on
  127.0.0.1:5173 with `/api` proxied to the daemon on :9080. Its changes live outside the
  repository: `src/aura/auraProvider.ts`, `src/App.tsx`, `src/main.tsx`, `vite.config.ts`.

## The data

Seeded through the agent in a cockpit turn, the agent being played by hand: "Popola il CRM con
alcune aziende, contatti e trattative di esempio per la demo del cockpit [aura-misura]."
19 creates in three parallel rounds, all accepted by Relaticle at once (creates carry no card,
plan 1). The demo records do not carry `[aura-misura]` in their names, so the screenshots read
as a CRM; their ids are kept in the session's scratchpad (`seed-*.json`) and they are deleted
after the operator's choice.

The hand-played final answer said the pipeline was worth 527.700; `/api/crm/pipeline` sums it to
527,300. The slip is the hand model's arithmetic, not Aura's: it shows that a total a model
writes is not a total the CRM computed.

## What the run found, and what was fixed

| Finding | Where | Fixed |
|---|---|---|
| A person's list row had no company name: lists returned only `company_id` | `crm_api.go` | Relaticle's list tools take `include`; the route passes it (`4371ee3`) |
| Relaticle's counts are camelCase (`peopleCount`), which the relation pattern refused | `crm_api.go` | the pattern admits camelCase after a lower-case first letter |
| A 503 `crm_unavailable` read as "the CRM could not be read" | `web/src/api/json.ts` | `getJSON` throws `httpErrorFrom(res)` (`cce6d43`), test in `json.test.ts` |
| The page scrolled sideways and pushed the record panel off screen | `web/src/crm/*` | `min-w-0` on the flex chain |
| SVAR Kanban with `readonly` ignores a click on a card (its handler returns on `t.readonly`) | `CRMPipeline.tsx` | the card's content is a button that opens the record |
| "1 trattative" | `resources.crm.ts` | i18next plurals (`_one` / `_other`) |
| Atomic: one person points at a company deleted since, and `getMany` failed for every row | Atomic provider | missing ids are left out, as PostgREST does |
| Atomic: the archived-deals list crashed on a missing `archived_at` (RangeError in `Intl.RelativeTimeFormat`) | Atomic provider | Relaticle has no archive: that list answers empty |
| Atomic: an empty pipeline; its stages come from a stored configuration, not from the `dealStages` prop once a configuration is stored | Atomic provider | `getConfiguration` returns Relaticle's stages |

## Gaps that stay open, for the next tasks

- **Currency.** Relaticle's `amount` field has `"additional": []` in `custom_fields.settings`
  (read on `aura_crm`), so it falls back to `CurrencyFieldSettingsData`'s default `USD`. The
  schema the MCP exposes carries no currency code. The cockpit shows the bare number until
  the workspace's field is set to EUR (plan 1's workspace seeding) and the code is exposed.
- **Won and lost.** Relaticle's stage options carry no won/lost meaning the schema exposes,
  only a colour in its own database (`OpportunityField::optionKeyColors`: green, gray). A past
  close date is red on a closed deal too. Plan 3 (stage settings) decides it.
- **Pipeline size.** The pipeline reads at most 8 pages of 25 deals and says so past that.

## Gates run

- Go: `go test -race -count=1 -run TestCRM ./internal/agui/ ./internal/agent/mcptools/` green;
  `golangci-lint run ./internal/agui/` 0 issues.
- Web: the whole suite with coverage, 447 files and 4501 tests green; all files 93.33 %
  statements, 88.34 % branches; `src/crm` 98.21 % statements, 87.33 % branches. Prettier,
  `oxlint --type-aware --max-warnings=0`, `tsc --noEmit`, knip and jscpd (0 clones in
  `src/crm`) clean.

## What this run does not prove

- No real model: the agent's seeding turn was played by hand. The surface reads Relaticle
  through `/api/crm`; no model is involved in that path.
- Not the lab VM: a local stack. The operator's VM run is still owed, as for plan 1.
- One identity on screen (the operator). The routes ran as three identities in the morning's
  run (see the plan 1 verification file); the screenshots do not repeat it.
- Read only. Neither candidate writes yet: Atomic's write buttons fail, the SVAR surface has none.
- Atomic ran as a separate app behind a proxy, not inside the cockpit. Embedding it would add
  the router and UI kit conflicts in the table above, which this run did not attempt.
- Bundle figures are Vite's `build` output on this host; the gzip figure for Atomic is all its
  JS concatenated, not what a browser fetches per route.

# Task 2: Contatti and Aziende, written from the cockpit

Tree: `1ae3c56` (POST and PATCH `/api/crm` for people and companies), `035aad7` (`include` up to
8 relations: a company's panel reads six), `6f48ec9` (the surface). Same local stack as Task 1,
the daemon restarted on the new bundle.

## Atomic CRM's UX, on SVAR

| Atomic CRM | In the cockpit | Backed by |
|---|---|---|
| Avatar and "title at company" under the name | initials on a hue from the name; "ruolo presso azienda", or the domain | `name`, `job_title`, `include=company` |
| "Last seen" in words | "Ultima attività": "2 ore fa", refreshed each minute | `updated_at` |
| Sort by | name A-Z / Z-A, last activity, added | Relaticle's `sort` object, all six measured |
| Filter sidebar: last seen | today, this week (from Monday), before this week / month / last month | `{"updated_at":{"$gte"/"$lt":…}}` |
| Filter sidebar: status, tags | the schema's boolean fields ("Solo: ICP") | `{"custom_fields":{"icp":{"$eq":true}}}` |
| Export CSV | Esporta: `;` and a BOM in Italian, formula cells defused, at most 8 pages | the list route, paged |
| Record: mails, phones, links | `mailto:`, `tel:`, `https://` for a domain, http(s) only for LinkedIn | custom fields |
| Record: related contacts and deals | buttons that open the record in place, switching tab | `include=people,opportunities` |
| Record: background | "Storia": added on a date by its creator, last activity, owner, notes and tasks counted | `include=creator,accountOwner,notesCount,tasksCount` |
| Edit / New contact | edit in place, "Nuovo contatto" / "Nuova azienda", company picker with server search | POST and PATCH `/api/crm` |

Not built, because Relaticle has no field the schema exposes for them: status, tags, the
account-manager filter (owner is read, not filtered), the notes timeline (Task 4 reads notes),
Ctrl+K search, the dashboard.

## Writes, measured on Relaticle 3.14.1

- A list field (emails, phones, domains, LinkedIn) is written as an array of strings and read back
  as `[{id,label}]`; a phone loses its spaces.
- A PATCH of one custom field keeps the others. The surface sends only what changed; a field
  emptied is sent as `null`.
- An unknown custom-field code answers 422 ("Unknown custom attribute (custom field) keys: X."); a
  name over 255 characters answers 422 in Italian. The panel shows Relaticle's sentence.
- A body field the entity does not take is refused by Aura with 400 `invalid_body`, before
  Relaticle (`crmCheckWrite`); `id` in a PATCH body is refused, the path's id is used.
- A person's `company_id` cannot be cleared: Relaticle's `update-people-tool` takes a string only.

## The live run

| Step | Who | Through | Result |
|---|---|---|---|
| Job title of "[aura-misura] Prova formati" → "Direttore acquisti" | operator | cockpit, edit in place | PATCH 200 |
| "[aura-misura] Contatto dal cockpit" at Cantine Dal Molin | operator | cockpit, Nuovo contatto, picker | POST 200 |
| "[aura-misura] Azienda di Carla" | Carla (second identity) | `/api/crm/companies` with her cookie | POST 200 |
| LinkedIn of the probe person → `prova-carla` | Carla | PATCH with her cookie | 200 |
| New agent turn: `tool_search` (c51), `crm__list-people-tool` (c52) | agent (hand model) | cockpit turn | reads "Direttore acquisti" and Carla's LinkedIn |
| `crm__create-company-tool` (c53) | agent | cockpit turn | "[aura-misura] Azienda dall'agente", no gateway card, `RUN_FINISHED` success |
| The companies list | operator | cockpit | shows the agent's and Carla's companies |
| Export | operator | cockpit, real browser download | `aziende-2026-12-05.csv`, BOM, header `Nome;Domini;ICP;LinkedIn;Aggiunto;Ultima attività`, 8 companies |

Attribution, read from Relaticle's `aura_crm.activity_log` joined to `users.email`: Carla's create
and her LinkedIn change name `carla@aura.test` as causer; the cockpit's edit and create name
`operator@aura.test`. The record panel shows "Aggiunto 5 dic 2026 · carla@aura.test". Every row's
source is `mcp`: Relaticle cannot tell the cockpit from the agent, which plan 3 takes up.

Screenshots (1440×900, deviceScaleFactor 2), sent to the operator in the session:
`t2-{contatti,contatto,contatto-modifica,contatto-salvato,nuovo-contatto,nuovo-contatto-creato,contatti-oggi,aziende,aziende-icp,azienda}.png`,
`t2b-{contatto-link,aziende-recenti,azienda-carla}.png`.

## Found and fixed during the run

| Finding | Fixed |
|---|---|
| A company's panel asked for six relations; the route allowed five, 400 | `crmMaxIncludes = 8` (`035aad7`) |
| Links in the record were pale and not underlined, so they did not read as links | underline in the accent colour |
| A long name or subtitle was cut on one line | `line-clamp-2` |
| The company showed twice in a person's panel (header and related list) | only in the header |
| "0 minuti fa" | "ora" |

## Cost

The `CRMWorkspace` chunk goes from 20.5 kB (8.0 kB gzip) to 50.5 kB (18.1 kB gzip) and 1.1 kB of
CSS, mostly cmdk for the company picker. No new npm dependency: cmdk and the Popover were already
in the cockpit.

## Gates run

- Go: `go test -race -count=1 -run TestCRM ./internal/agui/ ./internal/agent/mcptools/` green;
  `golangci-lint run ./internal/agui/` 0 issues.
- Web: `src/crm` 37 tests green, 96.65 % statements and 88.78 % branches; Prettier,
  `oxlint --type-aware --max-warnings=0`, `tsc --noEmit`, knip clean. Largest file
  `CRMWorkspace.tsx`, 299 lines.

## What Task 2 does not prove

- No real model: the agent's turn was played by hand. It shows that the agent's tools read the
  cockpit's edit and that its create reaches the list, not what a model would choose to do.
- Not the lab VM: a local stack. The operator's VM run is still owed.
- Carla's writes went through the route with her cookie, not through the cockpit's UI in her
  browser; the UI path ran as the operator only.
- Two concurrent PATCHes on one record were not raced live; the diff-only update is what limits
  the damage, and it is a unit test, not a measurement.
- The filter sidebar is hidden under 768 px: on a phone there is sort, search and export, no filters.
- The account owner is shown, not edited; the deal form is Task 3.
- The export reads at most 8 pages of 25; past 200 records it says the file is cut short.

# Task 3: Trattative, the pipeline and the deal form

Tree: the Task 3 commit on `1a2bd56`. Same local stack (Relaticle 3.14.1 on Postgres 18.7,
`aura serve` on `aura_e2e`, the hand model), the daemon restarted on each new bundle.

## What Atomic CRM's pipeline gave the task

Atomic CRM's public demo was photographed (dashboard, deals, a deal, a contact, a company) and set
beside the cockpit's pipeline. Taken: a column's header on two lines, the stage's whole name over
its count and total (the ten Italian stage names were cut short beside their figures); columns
narrow enough that six show at 1440 px (232 px); drag between columns; "New Deal" and a deal's
edit. Left: compact amounts, because Italian `Intl` does not shorten thousands (58.000 stays
58.000), and Relaticle's amount carries no currency.

## The live run

| Step | Who | Through | Result |
|---|---|---|---|
| Drag "Linea di saldatura robotizzata" from Negoziazione/Revisione to Chiusa vinta, before the deal's route took writes | operator | cockpit, Playwright mouse drag | PATCH 404 `not_found`; the card went back, "La trattativa non è stata spostata: Il record non è più nel CRM." |
| The same drag, after the fix | operator | cockpit | PATCH 200, body `{"custom_fields":{"stage":"01m935av85v4rm8x24n1zrh76h"}}`; headers Chiusa vinta "2 trattative · 197.800", Negoziazione/Revisione empty |
| Read the deal back | — | `GET /api/crm/opportunities/{id}` | stage Chiusa vinta; amount 185000, close date 2026-12-22, company and contact unchanged |
| "In che fase è adesso…? Poi sposta «Contratto assistenza annuale» in Negoziazione/Revisione." | agent (hand model) | cockpit turn: `skill` crm-aura, `tool_search`, schema (c3), two lists (c4, c5), `crm__update-opportunity-tool` (c6) | c4 reads "Chiusa vinta"; c6 writes the label from the schema, no gateway card, `RUN_FINISHED` success |
| Refresh the pipeline | operator | cockpit | the contract is in Negoziazione/Revisione, "1 trattativa · 21.600" |
| "Nuova trattativa": "[aura-misura] Rinnovo contratto 2027", TecnoPlast Brianza, Francesca Riva, Prospezione, 15.000, 2027-03-31 | operator | cockpit form, both pickers searched on the server | POST 200; the panel shows company, contact and fields |
| "Chi è il contatto della trattativa «Rinnovo contratto 2027» e quanto vale?" | agent | list (c7), `crm__get-people-tool` (c9) | Francesca Riva, 15.000, `RUN_FINISHED` success |
| Two more deals from the pipeline, after the view fix | operator | cockpit form | POST 200; the view stays on the pipeline, Prospezione "3 trattative · 88.000" |

Relaticle's `activity_log`: the drag is one `custom_field_changes` row whose only field is
`stage`, old Negoziazione/Revisione, new Chiusa vinta, causer `operator@aura.test`; the agent's
move is the same shape. Every write's source is `mcp`.

Measurement records left in the CRM, for Task 5's delete: `01m93ss70eezvpt9h9x836brps`,
`01m93syd67j61ka2t1tkj0ykar`, `01m93syyj891gt7qamnnn052ed` ("[aura-misura] …").

Screenshots (1440×900, deviceScaleFactor 2), sent to the operator in the session:
`p2-{1-pipeline,2-before,3-dragging,4-after}.png`, `c1-{1-agent-moved,2-form,3-saved}.png`,
`c3-{2-form,3-saved}.png`, and Atomic CRM's `atomic/{deals,dashboard,deal,contact,company,contacts}.png`.

## Found and fixed during the run

| Finding | Fixed |
|---|---|
| A drop answered 404: deals had no writes in the entity table, so the update had no route | the deal's writes as `update-opportunity-tool` declares them; with a UI that creates and edits deals, so the create route is not dark |
| A refused move left the card where it was dropped: the refetch hands the widget the same data, which it does not rebuild from | a refusal remounts the board |
| With 232 px columns the contact and the date wrapped onto two lines each | the contact and the company truncate, the date never wraps |
| A deal saved from the pipeline switched the view to the list | only a deal reached from another tab opens in the list |
| With `readonly` off, SVAR adds a card on a double click and edits or deletes one from the keyboard | `add-card`, `update-card`, `duplicate-card`, `delete-card` are intercepted and refused |

## Gates run

- Go: `go test -race -count=1 -run TestCRM ./internal/agent/mcptools/ ./internal/agui/` green;
  `golangci-lint run ./internal/agent/mcptools/` 0 issues; `go vet` clean.
- Web: `src/crm` 80 tests green, 95.46 % statements and 89.58 % branches; Prettier,
  `oxlint --type-aware --max-warnings=0`, `tsc --noEmit` clean. The whole web suite: 13 failures,
  all in `src/chat/voice` (`object.stream is not a function`, the container's runtime), untouched
  by this task.
- `CRMWorkspace` chunk: 79.7 kB (27.4 kB gzip).

## What Task 3 does not prove

- No real model: the agent's turns were played by hand.
- Not the lab VM: a local stack. The operator's VM run is still owed.
- The drag ran with Playwright's mouse, not a touch screen: SVAR's touch drag is not measured.
- A column is not paged: past 200 deals the board says it shows only the first ones, and a header
  counts the whole CRM while its column holds fewer cards.
- An empty column shows no count: SVAR draws no summary for a column without cards.
- Two stage options with the same label share one total, because Relaticle keys its totals by label.
- A deal's company or contact cannot be cleared from the cockpit: the tool's schema takes a string.
- The save-on-drop callback in `CRMPipeline.tsx` is measured live, not by a unit test.

# Task 4: Notes and tasks on a record

Tree: the Task 4 commit on `c9dd0ef`. Same local stack (Relaticle 3.14.1 on Postgres 18.7,
`aura serve` on `aura_e2e`, the hand model), the daemon restarted on each new bundle.

## Measured before the UI

| What | Answer |
|---|---|
| `get-crm-schema-tool` note | `title` (required, at most 255) and `body`, `rich-editor`: "markdown, or HTML when the value starts with <; stored and returned as HTML" |
| `get-crm-schema-tool` task | `title`, and `description` (`rich-editor`), `due_date` (`date-time`), `priority` and `status` (`select`: Da fare, In corso, Completata) |
| A list on its record | `filterable_fields` has `companies`, `people`, `opportunities`: `{people: {$in: [id]}}` |
| A note's body sent as markdown with a `<script>` | stored `<p>…</p><ul><li>…<strong>…</strong></li></ul>&lt;script&gt;…`: Relaticle escapes it |
| A task's due date sent as `2026-12-11` | stored `2026-12-11T00:00:00.000000Z`, as a deal's close date; `null` clears it |
| "Done" in Relaticle | no field: the dashboard's `CompleteTask` picks the earliest option named like the translated "done" label (`TaskField::doneOption`); no MCP tool completes a task |

## The live run

| Step | Who | Through | Result |
|---|---|---|---|
| Open `[aura-misura] Contatto 12` | operator | cockpit | the panel lists Attività ("Ancora nessuna attività.") and Note, each read with `{people: {$in: [id]}}`, sort `-created_at` |
| "Aggiungi una nota": title, text with a bold word and a two-item list | operator | cockpit form, Tiptap | POST 200 `/api/crm/notes`, `people_ids: [id]`; the note shows under Note with its formatting |
| Change "[aura-misura] Richiamare" from Completata to In corso on the deal "[aura-misura] Rinnovo contratto 2027" | operator | the status select | PATCH 200 `{"custom_fields":{"status":…}}` |
| "Che note ci sono nel CRM sul contatto con email misura.csv12@aura.test?" | agent (hand model) | `skill` crm-aura, `tool_search`, `crm__list-notes-tool {filter: {people: {custom_fields: {emails: {$has_any: […]}}}}}` (t4c) | both notes, with their text; `RUN_FINISHED` success |
| "Crea un'attività sulla trattativa [aura-misura] Rinnovo contratto 2027: …, scadenza 15 dicembre, priorità alta." | agent | `crm__list-opportunities-tool` (t5b), `crm__create-task-tool {opportunity_ids, custom_fields: {due_date: "2026-12-15", priority: "Alta", status: "Da fare"}}` (t5c) | gateway `allow`, no card; the deal's panel shows the task: Da fare, "Scadenza 15 dic 2026", Alta |

Relaticle's `activity_log` since the run began: notes `created` × 3 and `custom_field_changes` × 6,
tasks `created` × 2 and `custom_field_changes` × 11; every row `operator@aura.test`, source `mcp`.

Measurement records left in the CRM, for Task 5's delete: notes `01m93x7kmkjvs9qb6dq5jbwwxc`,
`01m93xr154r8eyhywtagtwgwga`, `01m93xvc6287zw1we45hn7yjbr`; tasks `01m93x7kyn2mmhmv2p8bda6bpj`,
`01m93xxek47yd3wsq694vyv4cv` ("[aura-misura] …"). The first note is on a seeded person, Bruno's.

Screenshots (1440×900, deviceScaleFactor 2), sent to the operator in the session:
`a1-2-form.png`, `a2-3-saved.png`, `d1-2-status.png`, `d2-1-panel.png`.

## Found and fixed during the run

| Finding | Fixed |
|---|---|
| A note ending on a list was stored with an empty `<p></p>` and showed a blank line | the editor's trailing paragraph is not written, and the read-only view does not add one; the first note keeps the one it was stored with |
| The status select filled the task's width | sized to its content |

## Gates run

- Go: `go test -race -count=1 -run TestCRM ./internal/agent/mcptools/ ./internal/agui/` green.
- Web: `src/crm` 85 tests green, 95.34 % statements and 89.10 % branches; Prettier,
  `oxlint --type-aware --max-warnings=0`, `tsc --noEmit` clean.

## What Task 4 does not prove

- No real model: the agent's turns were played by hand.
- Not the lab VM: a local stack.
- The rich text editor is replaced by a textarea in the unit tests (jsdom); its read-only view and
  its HTML were measured live only.
- A note or a task opened from the panel shows at most its record's 25 newest: no paging.
- A body the agent writes with headings or a checklist shows as plain paragraphs, and an edit in
  the cockpit stores it so: the editor keeps bold, italic, underline, links and lists.
- A task's due time is not shown or set: the cockpit writes the day, at midnight UTC.
- Carla did not write a note or a task.

# Task 5: Delete, and the closing run

Tree: the Task 5 commit on `738e492`. Same local stack, the daemon restarted on each new bundle.
Two identities: the operator and Carla, each with their own cockpit session.

## Measured before the UI

| What | Answer |
|---|---|
| `delete-*-tool` (all five) | schema `{id}` alone; answers `{deleted, type, id, name, message}` |
| What a delete does | `App\Actions\<Entity>\Delete*` calls Eloquent `delete()` on a `SoftDeletes` model: the row stays with `deleted_at` set |
| A restore | no MCP tool restores; Relaticle's own Filament UI has a trash filter and `RestoreAction`, but no Aura identity logs into it (the guard gives each a random password kept nowhere) |
| The foreign keys | `people.company_id` and `opportunities.company_id/contact_id` are `on delete set null`, which a soft delete never fires |

## The live run

| Step | Who | Through | Result |
|---|---|---|---|
| "[aura-misura] Terza trattativa" linked to "[aura-misura] Alfa Meccanica" and its person "Rubrica Uno" | operator | `PATCH /api/crm/opportunities/{id}` | the company lists 3 people and 1 deal |
| Alfa Meccanica: Modifica → Elimina → the dialog "Eliminare «[aura-misura] Alfa Meccanica»?" → Elimina | operator | cockpit | `DELETE 200 /api/crm/companies/{id}`, one confirmation, no gateway card; the panel closes, the list says "Nessun record corrisponde" |
| "[aura-misura] Beta Vini", the same way, the failed responses logged | operator | cockpit | `DELETE 200`, then `422` on `GET /api/crm/companies/{id}?include=…`: the refetch below |
| Alfa Meccanica's people and its deal, read again | operator | `GET …?include=company` | all three people and the deal remain; `company_id` still names the deleted company, `company` is `null`; `GET` of the company answers 422 "not found" |
| "Elimina dal CRM l'azienda «[aura-misura] Gemelle» …" | agent (hand model) | `tool_search`, `crm__delete-company-tool {id}` (cdel2) | `RUN_FINISHED` `interrupt`: the card "oggetto: azienda «[aura-misura] Gemelle» · <id>"; after "Approva una volta" the delete ran; ledger `gateway_tier=destructive`, `approval_scope=once`, `approved=true` |
| "[aura-misura] Contatto 01" deleted from the cockpit, then its CSV row imported again | operator | cockpit, then the import | `POST 201 /api/crm/people/upsert`: "Aggiunti: 1"; a **new** record (new id); the deleted one stays deleted, with its history |
| Carla and the operator on "[aura-misura] Contatto 02" | both | cockpit routes | the operator's edit read by Carla at once; Carla's note shown in the operator's panel; Carla's delete of it leaves the operator 0 notes; no card |
| The cleanup: every `[aura-misura]` record left, the two identities taking turns | both | `DELETE /api/crm/{entity}/{id}` | notes 4, tasks 2, deals 3, people 36, companies 3 deleted; 0 left by the list and by `aura_crm` (`deleted_at is null`). With the three companies and the person deleted above: plan 2b's 37 people and 6 companies, and Task 3's three deals |
| The two seeded deals Task 3 moved | operator, Carla | `PATCH … stage` | "Linea di saldatura robotizzata" back to Negoziazione/Revisione, "Contratto assistenza annuale" back to Identificazione dei decisori, the stages `activity_log` gives at their creation |

Relaticle's `activity_log` for Contatto 02 and Carla's note: `custom_field_changes` by
`operator@aura.test`, then `created`, `custom_field_changes` × 2 and `deleted` by `carla@aura.test`,
all source `mcp`. The cockpit's own writes leave no row in `aura.tool_invocations`: only the agent's
`cdel2` is there. A person's click is accounted for in Relaticle's log, an agent's call in both.

Screenshots (1440×900, deviceScaleFactor 2), sent to the operator in the session:
`d1-2-confirm.png`, `d1-3-gone.png`, `c1-1-card.png`, `o1-1-panel.png`.

## Found and fixed during the run

| Finding | Fixed |
|---|---|
| After a delete the panel refetched the record it had just deleted: a 422 in the console | the panel closes first and leaves the deleted record out of the refetch; a test pins it, and the rerun on the new bundle showed no 422 |

## Gates run

- Go: `go test -race -count=1 ./internal/agent/mcptools/ ./internal/mcp/` and
  `-run CRM ./internal/agui/` green; `golangci-lint` 0 issues on the three packages.
- Web: `src/crm` 89 tests green, 95.55 % statements and 89.23 % branches; Prettier,
  `oxlint --type-aware --max-warnings=0`, `tsc --noEmit` clean. `CRMWorkspace.test.tsx` was split:
  the panel's tests moved to `CRMRecordPanel.test.tsx`, the fake `/api/crm` to `src/test/crmServer.tsx`.

## What Task 5 does not prove

- No real model: the agent's turn was played by hand.
- Not the lab VM: a local stack.
- A deleted record is gone for the cockpit and the agent, not from the database: it stays
  soft-deleted in `aura_crm`, in the nightly dump, and in the hands of whoever can run SQL on it.
- The people and deals of a deleted company keep a `company_id` that names it; nothing measured
  what Relaticle's own UI or its dashboards show for them.
- A person deleted and imported again comes back as a new record, without the old one's notes,
  tasks or history.
- The panel showed a note's date, not its author: closed below.

# The open points closed

Same stack and tree, after the Task 5 commit.

| Point | What was done | Measured |
|---|---|---|
| A note's author | the panel's note list reads `include=creator` and shows "day · author" | Carla wrote "[aura-misura] Nota con autore"; the operator's panel showed "5 dic 2026 · carla@aura.test" (`o2-1-panel.png`) |
| A row without an email or a website (operator: no implicit rule that hides a duplicate) | created only when no record of the entity holds its name; else stopped with `crm_name_exists`, or `crm_name_unsure` when a page of names does not settle it | `omonimi.csv`: "Marco Ferraris" (seeded), "marco  ferraris" and "[aura-misura] Senza Email Nuovo", no emails. First import: 1 added, 2 stopped; second: 0 added, 3 stopped, each with "c'è già un record chiamato …" (`rn2-3-summary.png`) |
| The two `[aura-misura]` contacts in Gofer's address book | deleted by an agent turn: `mail__delete_contact` × 2, each on its card, approved once | `GET /api/crm/address-book?q=rubrica` → `{"contacts":[]}` |
| The throwaway Sanctum token of plan 2b | revoked: `personal_access_tokens` row `aura-misura` deleted | the tokens left are the identities' own (`aura`) |
| The test records of this section | the note and the person deleted from the cockpit routes | 0 `[aura-misura]` people and 0 notes live |

Gates: `src/crm` 91 tests green (two new for the namesake stop; the runner's first test now also
answers the name lookup, the contract it pins having changed), Prettier, `oxlint`, `tsc` clean.

Not proven: two different people who share a name (the second must now be added from the form or
with an email); a real model; the lab VM.
