# The CRM in Go: one small sidecar over the same tables (2026-12-27)

## Intent

The team CRM is Relaticle, a PHP application of which Aura uses the data model and the MCP server and
nothing else: no identity opens its screens. The operator decided on 2026-12-14 to replace it with a
Go service of Aura's own on the tables it already has, and on 2026-12-27 to start, building on the way
the pieces the next applications share.

Three reasons, in the operator's order:

1. **It is sold.** The CRM is a module a customer buys ([module switch](2026-12-27-module-switch-design.md)).
   A module needs to be light, ours to change, and quick to answer.
2. **It is held together by a patch.** `docker/aura-crm/aura.patch` edits 19 upstream files in 1216
   lines, beside about 1900 lines of overlay. The image is held at 3.17.0 while upstream is at 3.25.0:
   3.17.1 renamed the custom-field tables and the tools' arguments in a patch release, and 18 of the 19
   files moved (PR #364, 2026-12-14).
3. **The CMMS comes next** ([spec](2026-12-07-cmms-module-design.md)) and needs the same foundation:
   Aura's token as the identity, an MCP server, its own database. The CRM is its first caller.

What a person sees does not change. The cockpit's CRM, the agent's skill and the data are the same the
day after the change as the day before, only faster. One line goes: the cockpit's note that names
Relaticle 3.17.0 and offers its source, which the AGPL asks for and which stops being true.

## Goals

1. One container, `aura-crm`, written in Go, takes the place of Relaticle's three, on the same address
   and the same database, with no data migration.
2. The cockpit's CRM and the skill `crm-aura` work on it as they do today.
3. Every answer that differs from Relaticle's is a difference this spec names. The rest is shown to be
   equal by asking both the same question.
4. The change can be undone on an installation, with its data, until the operator says otherwise.
5. The token check, the MCP server skeleton and the list of sidecar databases leave the CRM's code and
   become packages, each with the CRM as a caller and one that exists today or the CMMS as the next.

## Non-goals

- New CRM features. Restoring a deleted record, the team directory, and the inbox that fills the CRM
  come after the cutover, each with its own plan (see [After the cutover](#after-the-cutover)).
- A user interface in the sidecar. The cockpit is the only one.
- Relaticle's mail and calendar sync, chat, billing, sign-up, import wizard and admin panel. Aura has
  them off today.
- Several workspaces. An installation is one company with one team, as today.
- Changing the shape of the tables. Relaticle's generic custom-field tables are not what we would draw
  today; they stay because they hold customers' data and they are what makes the way back possible.

## Anti-goals

- **Losing or altering a customer's record.** No step rewrites existing rows.
- **An answer that looks right and is not.** A filter the server does not know is refused with the list
  of those it does, never ignored: an ignored filter returns everything, and the agent believes it.
- **Per-CRM rules in Aura.** The risk of a tool comes from the annotation the sidecar declares
  (operator, 2026-12-14). `bridge_risk_crm.go` goes away and nothing takes its place.
- **Two CRMs for long.** Relaticle runs beside the Go service in tests and in the lab, never on a
  customer's installation.

## What exists today (read and measured on 2026-12-27, lab VM, Aura at `34ab52467`)

### What it weighs

| | Relaticle | A Go sidecar of ours, for comparison (`aura-arcadedb-mcp`) |
|---|---|---|
| Memory, idle | 138 + 137 + 138 = 413 MiB in three containers | 13 MiB |
| Image | 1.97 GB | 76 MB |

### How fast it answers

Through the cockpit's own route, with 220 synthetic records, five calls each, in milliseconds (lowest
and highest). An address that does not exist answers in about 18 ms on the same path, so nearly all of
this is Relaticle's.

| Call | Lowest | Highest |
|---|---|---|
| Companies, one page | 192 | 1169 |
| Opportunities, one page | 301 | 335 |
| Pipeline | 216 | 334 |
| Search | 197 | 570 |
| Stages | 329 | 544 |
| Summary | 411 | 1128 |
| Schema of opportunities | 449 | 1341 |

### What it holds

The database `aura_crm` has 85 tables. Aura's use of the CRM touches 18: `companies`, `people`,
`opportunities`, `tasks`, `notes`, the links `noteables`, `taskables`, `task_user`, the custom fields
`custom_fields`, `custom_field_values`, `custom_field_options`, `custom_field_sections`, `activity_log`,
`media`, `users`, `workspaces`, `workspace_user` and Aura's own `aura_identities`. Uploads add the table
Relaticle keeps pending files in.

- Ids are 26-character lower-case ULIDs. Times are `timestamp(0)` without zone, in UTC. A delete sets
  `deleted_at`.
- A custom value sits in the column of its type: number in `integer_value`, currency in `float_value`,
  dates in `date_value` and `datetime_value`, text and rich text in `text_value`, a chosen option's id
  in `string_value`, and links, emails, phones and multiple choices in `json_value`.
- Colour, description and "won" of a stage are in its option's `settings`.
- `activity_log` holds each save: the changed attributes, the changed custom fields with their labels
  before and after, the source (`mcp` or `api`) and Aura's run when the agent wrote it.
- `media` is empty on the VM.

### What its other two containers do

Read from `php artisan schedule:list`, from the job classes and from the observers of the running image.
Mail goes to the log, the queue is empty, and no job has run on the VM. Relaticle runs 19 scheduled
commands. Two concern data Aura uses:

| Command | What becomes of it |
|---|---|
| `activitylog:clean` (deletes history older than 365 days) | Not rewritten: the history is kept |
| `app:purge-pending-uploads` (files uploaded and never linked) | Rewritten, hourly, inside the one process |
| `import:cleanup`, `queue:prune-batches`, `invitations:cleanup`, `users:prune-unclaimed`, `activitylog:clean signup`, `model:prune` of notifications, `disposable:update`, `tor:update-exit-nodes`, `subscribers:reconcile`, `app:purge-scheduled-deletions`, `notifications:send-task-digest`, `notifications:send-setup-nudge`, `instance:check-for-updates`, the four `chat:*` | Dropped: they serve sign-up, chat, import, mail and an interface nobody opens |

On a save, Relaticle also queues the download of a company's logo, which the cockpit does not show, and
creates the option when a tag field receives an unknown tag. The second is kept.

So the worker has nothing to do and the scheduler has one thing. One process is enough.

### How Aura reaches it

- **MCP at `/mcp`**, 39 tools. The agent's calls and the cockpit's both pass here, on the person's own
  session. The cockpit reaches a tool through a fixed table (`internal/agent/mcptools/crm_caller.go`),
  so the browser never names one.
- **REST** for what the tools lack: `/api/v1/{entity}/upsert`, `/api/v1/aura/stages`,
  `/api/v1/aura/fields/…`.
- **Files**: `create-upload-url`, a `PUT` to `/mcp/uploads/`, `upload-file`; reads at `/media/{uuid}`
  with a 30-minute signature.
- **Identity**: Aura's token (EdDSA, `iss`, `aud`, `sub`, email and name), checked against Aura's JWKS.
  The person is created at the first call. Their role comes with every call in
  `X-Aura-Identity-Role`, because a token lives 12 hours and a withdrawn role must not.

What the callers really send: the cockpit and the skill filter with `$eq`, `$contains`, `$in`,
`$not_in`, `$has_any` and `$and`, on a record's own fields, on its company, on its owner, on the records a
note or a task is linked to (by id), and with `assigned_to_me`. The VM's log holds six agent calls to the
CRM in all, so **use cannot rank the tools**, and the agent writes filters from the tool's description,
not from ours. The choice of what to drop (section 6) rests on who calls what in the code, and plan 4
checks it with a real model.

## Ecosystem search

**The need:** a self-hosted CRM of companies, people, deals, tasks and notes that an agent reads and
writes over MCP as the signed-in person, in Go or as light, usable inside a product we sell.

**Queries** (`gh search repos`, 2026-12-27): "crm language:go", "crm mcp", "self-hosted crm
language:go", "headless crm". A first search on 2026-12-14 had found crmkit (stale) and Corteza (a whole
platform).

| Candidate | Licence | State | Why it is left |
|---|---|---|---|
| `criptogus/agentic-crm` | Apache-2.0 | Go, alpha 0.30, 100+ commits in 90 days, 17 MCP tools | SQLite, its own approvals and sales agent, one user model that is not a team on Aura's identities. The closest: its tool descriptions are worth reading in plan 4 |
| `florinel-chis/GopherCRM` | MIT | Go | SQLite or MySQL, no MCP, its own users |
| `margince` | source-available | Go | Not free to use in a product |
| `iota-sdk` | Apache-2.0 | Go | A whole ERP |
| `meerkat-crm` | MIT | Go | Personal contacts, not a sales team |
| `AlphOne` | other, of the ELv2 kind | | Not free to resell |
| `dzhng/crm.cli` | MIT | 2 commits in 90 days | One user, SQLite |

**None was run.** They are left on the two fixed constraints, the tables that already hold data and the
team of Aura's identities, and not on a measure of their quality.

**Libraries.** Nearly everything needed is already in `go.mod`: go-sdk v1.9.1 for MCP, jwx for the token, pgx
and sqlc, golang-migrate, the AWS S3 client, `x/net` and `x/text`. New are `oklog/ulid/v2`, for ids in
Relaticle's form, and `nyaruka/phonenumbers` (MIT), Google's own numbering plans: the recording of the writes
showed that a number is refused by the lengths and prefixes of its country, which no list of ours can follow.
Rich text takes `microcosm-cc/bluemonday` (BSD-3), a sanitiser with ten years of attacks behind it, which no
list of tags of ours has; `goldmark`, already here, reads the Markdown and `x/net/html` closes the tags. An
earlier version of this page said that phone numbers and HTML need no new library: it was written before the
measure.

## LibreChat / Hermes

LibreChat at `7e4744a7` (2026-12-26) and Hermes Agent at `95e707d1a2` (2026-12-27) have no CRM: the word
appears only in test strings and in a skill's text. What the present CRM already took from LibreChat
stays: a call goes out on the person's own credential, and the caller's role is resolved on every
request (`packages/api/src/utils/env.ts`).

## Muse

Not looked at for this spec: no screen changes. The features after the cutover do change screens, and
their plans look first.

## Approaches

**A. A Go service on Relaticle's tables, with the same tool names and answers. Chosen by the operator on
2026-12-14.** No data moves, Relaticle can be asked the same question and compared, and the way back is
the old image. The price is living with someone else's generic tables.

**B. A Go service on tables of our own, with a migration.** Cleaner tables, and faster at very large
sizes. But every customer's data is rewritten once, the comparison with Relaticle has to translate, and
the way back loses whatever was written since. Its benefit is not needed at the sizes a team reaches.

**C. Keep Relaticle and follow its versions.** No work now, and every new version is a patch of 19 files
to reapply, 413 MiB on every installation and an AGPL program inside a product we sell.

## Design

### 1. One program, and where its code lives

`cmd/aura-crm` is only the wiring. The logic is in `internal/`, where the coverage gate sees it.

| Package | What it holds | Callers |
|---|---|---|
| `internal/mcpresource` | The check of Aura's token (JWKS cache, issuer, audience, scope), the MCP and HTTP server skeleton (stateless handler, health, resource metadata, clean stop) | `cmd/arcadedb-mcp`, from whose files it is moved, and `cmd/aura-crm`; the CMMS next |
| `internal/sidecardb` | The list of databases a sidecar owns: create role and database, include in the backup. Today `ensure_crm.go` and the backup each name the CRM by hand | `internal/db`, the backup; the CMMS next |
| `internal/crm` | Records, custom fields, filters, history, uniqueness, files | `cmd/aura-crm` |
| `internal/crm/crmdb` | sqlc queries and the embedded migrations | `internal/crm` |

`internal/mcpresource` keeps what both checks learnt: Aura's keys that cannot be fetched are the server's
fault and never a 401, or the client asks for new tokens forever. The memory server answers 500 there and
Relaticle's overlay 503; the shared check answers 503 for both.

The CSV import is not in this list. It already runs in the browser (`web/src/crm/import/`) on the upsert
route, and the CMMS decides whether it wants the same.

### 2. Who is calling

As today, from the same token and headers:

- the token is checked, then the person is found in `aura_identities` by their Aura id, or created under
  an advisory lock with their name and email, and seated in the one workspace;
- name and email are kept in step with the token's;
- the role of this call is `X-Aura-Identity-Role`; absent or unknown means member;
- the run and the actor headers mark a write as the agent's in the history.

Relaticle also keeps a row in `personal_access_tokens` for each person. The Go service does not need it.
Whether Relaticle makes it for a person the Go service created is part of the rollback check (section 9).

A member can read and write every record, as in Relaticle. Only an administrator changes fields and
stages. The exact list of what Relaticle refuses to a member is taken by asking it, as every other answer.

### 3. The database

- **Same database, same role** (`aura_crm`), same password variable.
- **Own migrations**, embedded, in a table of their own (`aura_crm_migrations`), beside Laravel's
  `migrations`, which is never touched.
- **The first migration describes the 18 tables and creates only what is missing.** On an existing
  installation it changes nothing. On a new one it creates them, and the seed adds the workspace, the
  fields and the stages. Until the rollback window closes, a later migration may only add things
  Relaticle ignores.
- **At start the service checks the columns it uses.** If one is missing or of another type it does not
  start, and its log names it. An installation that has been switched off since an older Relaticle is the
  case this catches.
- **One query for the page, one for its custom values, one for its relations.** Relaticle's cost comes
  from building objects; the plan records the number of queries per call, and a test fails if a list of
  25 makes more than a list of 1.

### 4. Reading

`list`, `get`, `search`, `aggregate-opportunities`, `get-crm-summary`, `get-crm-schema`, `list-activity`
and `who-ami` answer with Relaticle's JSON shape: `{items, page, per_page, total, has_more, next_page}`
and, for a record, `{id, type, attributes, url}` with the relations asked for.

Filters keep their grammar with the operators `$eq`, `$contains`, `$starts_with`, `$ends_with`,
`$is_empty`, `$gt`, `$gte`, `$lt`, `$lte`, `$in`, `$not_in`, `$has_any`, `$has_none`, `$and`, `$or`,
`$not`, on the record's own fields and custom fields, plus company, owner, creator, the linked
companies, people and deals of a note or a task (by id), `assigned_to_me` and `stale_days`, with today's
limits (20 conditions, 3 levels). **Left out:** conditions on the fields of a related record ("the people
whose company is in the sector X"), which neither the cockpit nor the skill sends. This is my call, and
plan 4's run with a real model can overturn it. A filter that is not known is refused with the ones that
are.

Every value goes to Postgres as a parameter and every field name is looked up in a list, never
concatenated.

### 5. Writing and history

- **Create, update, delete, attach, detach and upsert**, with the same names, arguments and Italian
  error messages the cockpit shows today. A write, its custom values, its links and its history are one
  transaction.
- **History in the same format** in `activity_log`, so the cockpit's reader and Relaticle both read what
  the other wrote.
- **Rich text is stored as Relaticle stores it.** The cockpit shows it only through its editor, which
  keeps the marks it knows and drops the rest (`CRMRichText.tsx`), so a script in a note is not run. The
  comparison sends hostile HTML to both and records what each keeps.
- **Phone numbers and links** are normalised as Relaticle does it, for the forms the comparison covers.

### 6. The tools the agent sees

- **Same names** for the tools the skill, the cockpit and the history use.
- **Dropped:** `fetch` (a second way to read a record) and `list-custom-fields-tool` (the schema tool
  already says it). In the code only the risk table and its test data name them.
- **Kept, though the agent hardly needs them:** `create-upload-url` and `upload-file`, because the
  cockpit attaches files through them.
- **Annotations say the truth:** reads are read-only; creates, updates, links and uploads declare
  `destructiveHint: false` and `openWorldHint: false`, because they stay inside the team's register; the
  five deletes are destructive. Both hints are needed: Aura's classifier asks for approval on a write that
  is not safe to repeat and leaves the open-world hint out (`bridge_risk.go`). A test runs the classifier
  on the Go service's own list of tools, without the CRM's table, and gets the same answer as with it.
- **The table itself is deleted at the cutover**, not before. Relaticle marks updates and detaches
  destructive, and an installation still on Relaticle would start asking approval for each. The list of
  Relaticle's email tools that Aura hides (`bridge_hidden.go`) goes with it: the Go service has none.
- **Descriptions are rewritten**, short, with one example each, and measured with the real model.

### 7. Fields, stages and files

- The routes of fields and stages, today Aura's own PHP overlay, move as they are.
- Files stay in the bucket `aura-crm`, under the paths Relaticle gives them, with its limit of 10 MB and
  its headers that stop a file from running as a page. Links stay signed for 30 minutes in the same
  form, so the daemon's route does not change. The signing key is derived from `AURA_CRM_APP_KEY`,
  which every installation already has: no new secret.

### 8. Where the Go service is better on purpose

These are the differences the comparison expects. Anything else is a defect.

| Today | In Go | Why |
|---|---|---|
| `Anna@x.it` and `anna@x.it` are two people | One | It is the same mailbox. Existing duplicates stay, and are not merged |
| The history shows 30 days | All of it | The rows are there. The daemon asks for 30 days (`crm_caller.go`) and stops doing so at the cutover |
| History older than a year is deleted | Kept | Decided by the operator, below |
| 120 calls a minute per person | No limit | Threat before defence, below |

Two companies with the same name stay allowed: two "Rossi Srl" exist. The skill already looks before it
creates.

### 9. Side by side, and the way back

**The comparison ("oracle").** A script starts Relaticle and the Go service, each on its own copy of the
same synthetic database, sends both the same calls, and compares the answers after replacing what must
differ (new ids, times, signatures, addresses). For a write it also compares the rows left in the tables.
A difference is either in the table above or a failure. The synthetic data covers every field type,
empty values, accents, emoji, very long text, deleted records, two people and both roles. Relaticle's
answers are then saved as fixtures and committed, so the tests outlive the image.

**In the lab, before the cutover.** The Go image takes the name, port and address of `aura-crm` through
the VM's lab compose file, so Aura's daemon does not know which of the two is answering.
`scripts/lab_vm_deploy.sh` can replace only `aura` and `aura-ingest` today: a target `crm`, and one to go
back, is part of plan 1. The switch is a file of its own that every other lab deploy also reads, because
the script rewrites its lab file at each run and would otherwise put Relaticle back without a word.
Relaticle's worker and scheduler keep running meanwhile, because the module switch wants them on, and
they touch nothing the Go service writes except files left pending.

**On an installation, before the cutover.** Installations take every push. So until plan 5 everything
published works with Relaticle: the Go image is built and tested, and no installation runs it. What must
change in Aura together with the swap (the risk table, the 30 days, the note about Relaticle's source,
compose, the updater) is one commit.

**On an installation, after the cutover.** The way back is the reverse of that one commit, with
Relaticle's image pinned by the digest of its last build (CI already publishes one tag per commit).
Installations take it as any update, at night or at once from the button. No switch is left on an
installation, and no old image needs to be kept there. What the Go service wrote must be good for
Relaticle:

| What Go did | Does Relaticle still work on it |
|---|---|
| Records, custom values, links, history | Yes, by construction: same columns, same formats. Checked by running Relaticle on a database Go has written, in plans 2 and 3 |
| Added `aura_crm_migrations` | Yes: Laravel does not look at it |
| Emails compared without case | Yes: the stored text is as the person wrote it |
| Files and their pending rows | Yes, checked in plan 3: it opens them, and its own cleaning takes the ones nobody linked |
| A contact with several phones, or several links | It reads and shows them all. It refuses to change that one field until one value is left, as its own setting says one; the other fields save |
| Created a person | Yes, checked in plans 1 to 3 |
| Kept history older than a year | Relaticle deletes it at its first night. Said in the instructions for going back |
| **Created the database of a new installation** | **No.** The other 67 tables are not there. A new installation has no way back to Relaticle, and does not need one: it never had it |

The window closes when every installation has run a night on the Go service (decided by the operator, below). Then the
sixth plan drops the unused tables, the volume `aura-crm-storage` and Relaticle's name from the code.

### 10. The cutover on installations

- `compose.yaml` has one CRM service. The updater removes the containers `aura-crm-worker` and
  `aura-crm-scheduler`, and they leave the module's row in `internal/modules`. `retired_service`, which
  removed the PIM and SearXNG, also removes every image of the repository, and here the Go service uses
  the same one: it learns to remove a container alone. Relaticle's image goes with the superseded ones.
- The image keeps its repository name, `aura-crm`, so an installation takes it at its next nightly
  update with nothing to do. A module that is off stays off.
- **The updater dumps `aura_crm` just before the first swap**, before it touches the installed files. If
  the dump fails the whole update stops for that night, as a failed update does today, and is tried again
  the next. The nightly backup covers the database too, but not necessarily the last hours' writes.
- The health check, the image list, the security scan, CI's live job and Dependabot's `ignore` for
  Relaticle change in the same plan. Dependabot's exception of 2026-12-20 ends there.

### 11. Threat before defence

- **Refusing to start on a schema it does not know.** It protects the customer's records from writes in
  the wrong place, after an update that skipped versions. Nothing else contains it: the database would
  accept most of them. Built.
- **A lock on an email or a domain while it is written.** It protects the team from two copies of the
  same person when an import and the agent write together. The table's own unique rule covers a field on
  one record, not one value on two. Built.
- **A limit on calls per minute.** It would protect the service from a loop. Only Aura can call it, with
  a token it issues, and an agent's run already has its limits; the port is on the loopback. Not built.
- **A check of the licence inside the sidecar.** Aura stops the container when the module is not
  licensed. Whoever can start it by hand owns the machine. Not built.
- **A file that runs as a page.** It would act as the signed-in person. The headers on `/media` contain
  it today and are kept, with a test.

### 12. Tests and CI

- The live tests in `internal/webauth/mcp_crm_*` (eleven scenarios: roles, two people, first calls
  racing, fields, currencies, Italian, history) are the first acceptance. They run against the Go image
  as they are, except for the one assertion on Relaticle's token row and the list of tools. They start
  from an empty database, so the tables and the seed of a new installation are in plan 1. The script that
  runs them (`scripts/mcp_live_integration.sh`) starts either image until the cutover.
- New packages get a line in `scripts/coverage_package_policy.json` with the 85% floor.
- The database tests run in the `db_integration` tier on a throwaway `aura_crm_test`, created and
  dropped by the tests, never on `aura_crm`. CI and `scripts/coverage_docker.sh` export its address, and
  a missing one fails under CI.
- Relaticle's image is pinned, so its answers do not change: they are recorded once, with the database
  they came from, and replayed by ordinary `db_integration` tests. No CI job compares the two.

## What it must reach

Same VM, same 220 records, same path through the cockpit, five calls each:

| | Today | Target |
|---|---|---|
| Memory | 413 MiB | under 40 MiB |
| Image | 1.97 GB | under 100 MB |
| A page of companies or opportunities, median | 200 to 320 ms | under 80 ms |
| Summary and schema, median | about 400 ms or more | under 120 ms |
| Switching the module on | 32 to 38 s | under 15 s |

220 records are not a company. The comparison also loads 20,000 companies, 50,000 people and 10,000 deals
once per plan and records the same calls, to see a query that does not scale. That number is recorded and
is not a CI gate.

## Rules for every part

The decisions the code cites as R and W are in `2026-12-27-crm-go-rulings.md`.

The plans refer here, because a plan is deleted when it closes.

- **Until the cutover no installation runs the Go image.** `compose.yaml`, the updater, the module's row and Aura's CRM code do not change; only the lab VM swaps, and goes back to Relaticle.
- **Existing rows are never rewritten** except by the write a person or the agent asks for. A write happens whole or not at all, history included.
- **Written from answers, not from PHP.** Nobody who writes or reviews opens Relaticle's source. Its behaviour is the recording in `internal/crm/testdata/relaticle`; a doubt is a question to record. An accepted difference is an
  entry, with its reason, in the replay's one list.
- **Same tool names, arguments and JSON** as Relaticle's, for the tools kept. An argument a tool does not declare is refused, never ignored.
- **Refusals are Italian,** name the field by its label, say what is accepted, and never carry an internal id.
- **Limits:** `per_page` at most 25, 20 filter conditions, 3 levels, search `limit` at most 20 of each kind.
- **Every value is a query parameter; every column and field name comes from a fixed table or from `custom_fields` by id.**
- **Files under 600 lines, coverage 85% for each package,** in `scripts/coverage_package_policy.json`.
- **Tests:** Go in WSL; database tests carry `db_integration`, run on a throwaway database, never on `aura_crm`, and learn their environment through `internal/testenv`.
- **Commits** by pathspec, no AI attribution, no push before a part's end.
- **The lab VM** is shared: turns are in `D:/tmp/lab-vm.md`, synthetic records are marked `[aura-misura]`.
- **A part closes** with `bash scripts/coverage_docker.sh`, the dated paragraph in PRD §13 with what it does not prove, the final review by `opus` on the whole diff, the push from WSL with CI green on that SHA, and the
  roadmap: its row goes, its file with it, and what it owes moves to "Owed by closed plans".

## Plans

Each has at most six tasks, ends with a run on the lab VM and a stop with the operator, and is pushed
before the next.

1. **It reads.** The shared token check and skeleton, with `cmd/arcadedb-mcp` moved onto them; the
   tables and seed of a new installation; the comparison; the service with the reads and the identities;
   the lab switch. *On the VM:* the cockpit's CRM opens, lists, searches and shows a record and the
   pipeline from the Go service.
2. **It writes.** Create, update, delete, links, upsert, history, uniqueness, and Relaticle run again on
   what Go wrote. *On the VM:* a deal dragged between stages on the real phone, a CSV import, and the
   history that tells a click from the agent.
3. **Settings and files.** Fields, options, stages, uploads, media, the hourly cleaning. *On the VM:* a
   new field and a new stage from the settings, a file attached to a note and opened.
4. **The agent.** Descriptions, annotations proved against Aura's classifier, the filters checked with a
   real model, the skill adjusted where both servers accept it. *On the VM:* the scenarios of the
   requirements' §14 by voice of a real model, with the duplicates counted. Relaticle's number on the
   same scenarios is taken first.
5. **The cutover.** `internal/sidecardb`; then, in one commit, compose, the updater, the image,
   `bridge_risk_crm.go` deleted, the whole history, the note about Relaticle removed; CI and the PRD. *On
   the VM:* a whole nightly update from Relaticle to Go with data inside, the way back, and forward
   again; then a new installation from nothing.
6. **Relaticle goes.** The unused tables, after a last copy, the volume, the images, the recorder and the name. *On the VM:* the same
   night's update, with the digests of every list before and after.

<a id="after-the-cutover"></a>**After the cutover**, each to be written when its turn comes: the team
directory, so a task can be given to a colleague who has never opened the CRM (the CMMS needs it too);
restoring a deleted record and erasing one for good; and the inbox that fills the CRM.

## Decided by the operator (2026-12-27)

1. **The licence of what we write.** Relaticle is AGPL and Aura is MIT. The Go code is written from the
   measured answers and the shape of the database, not translated from the PHP. Its source has been read
   for this spec, its table names stay, and its starting fields and stages are reproduced. The work goes
   on, and a lawyer looks at this point before the first sale.
2. **The history is kept for good.** Deleting one person's data, history included, will be a button.
3. **A new customer finds** the fields and stages a new installation gets today, in Italian. The eleven
   stages on the operator's own installation stay there.
4. **Relaticle goes for good** (decided that evening: "relaticle deve sparire"). The way back is a net for the nights of the
   cutover and no longer waits for the week of use: once every installation has run a night on the Go service, a sixth plan drops
   the unused tables, the volume, the image and the name. An installation the service would refuse is brought up to the tables
   of 3.17.0 first; it is not left behind.

## Calls made here, to correct while reading

- One process, no queue.
- Conditions on the fields of a related record are left out until a real model misses them.
- `fetch` and `list-custom-fields-tool` are dropped; the two upload tools stay.
- Case-insensitive emails; existing duplicates are left alone.
- No limit on calls per minute.
- The signing key for files comes from `AURA_CRM_APP_KEY`.
- An installation created after the cutover has no way back to Relaticle.
- The way back is a reversed commit that installations take as an update, not a switch on each of them.
- A failed dump stops the whole update for that night.

## Left to the builder

The names of functions and files inside the packages, how the filter becomes SQL, the format of the
comparison's report, and how the synthetic database is generated, provided it is the same at every run.

## What this design does not settle

- **Files are not measured.** The VM's CRM holds none. Relaticle's behaviour comes from its code and
  from uploads made in December's tests; plan 3 measures it before writing.
- **Two people at work together** were measured by the live tests, not by a team over days.
- **The size at which these tables become slow** is not known.
- **The agent's filters in the wild** are not known: six calls are not a sample.
- **An installation on a Relaticle older than 3.17.0** would be refused at start. The lab VM is on
  3.17.0; the others are checked before plan 5.
- **An assigned task tells nobody**, today as after: Relaticle's mail goes to its log. A notice on the
  phone is a feature for later.
