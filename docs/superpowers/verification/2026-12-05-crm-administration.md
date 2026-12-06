# The CRM's administration: verification (plan 3)

Plan: [docs/superpowers/plans/2026-12-05-crm-administration.md](../plans/2026-12-05-crm-administration.md).

# Task 1: the CRM's files on Garage, in the nightly backup

## Tree and stack

- The working tree of this commit, on `a8853fb`, built into the daemon (`go build ./cmd/aura`).
- A cloud container, with the model in the loop
  (`.claude/skills/aura-model-in-the-loop`): Claude answered the agent's turns by hand.
- Postgres 18.7 (`aura_e2e` for Aura, `aura_crm` for Relaticle), Garage (`aura-garage-e2e`,
  region `garage`, on `127.0.0.1:3900`), and Relaticle 3.14.1 with Aura's overlay
  (`aura-crm:green`, host network). It was started with this task's environment:
  `MEDIA_DISK=s3`, `AWS_ENDPOINT=http://127.0.0.1:3900`, path-style, bucket `aura-crm`, and the
  CRM key.
- The bucket and key were made by the CRM block of `docker/aura/aura-garage-bootstrap.sh`, run
  against that Garage. A second run was idempotent: it printed only "bucket aura-crm key is
  ready".

## What was measured

| Step | What happened | Evidence |
|---|---|---|
| Relaticle's configuration | `media-library.disk_name` = `s3`, endpoint `http://127.0.0.1:3900`, bucket `aura-crm`, path-style `true` | `php artisan tinker` in the container |
| The agent uploads a file | Operator's cockpit turn. The agent called `crm__create-company-tool` (`[aura-misura] Allegati`) and `crm__upload-file`: a 70-byte PNG, in base64 | The tool's answer: `file_id 61198b29-…`, `size 70` |
| Where the file is | The `aura-crm` bucket: 1 object, 70 B. Relaticle's media row: `disk=s3`, `conversions_disk=s3`, the only media row in `aura_crm` | `garage bucket info aura-crm`; `select … from media` |
| The file is served | The signed media URL answers 200, `image/png`, 70 bytes | `curl` |
| The nightly backup | `aura task run_now` on the seeded `backup_objects` task. `AURA_BACKUP_DIR/objects/aura-crm/` was written beside the shared bucket and the two identities' buckets: `manifest.json` with the key `uploads/61198b29-…/01M9417Y1BD5BATTJST2TJ0E5Q.png`, sha256 `6b7fa434…`, and its blob | `ls`; the manifest |
| The file is lost | Deleted from the bucket (`Storage::disk('s3')->delete`): the bucket holds 0 objects, and the media URL answers 404 | `garage bucket info`; `curl` |
| Restore | `aura objectstore restore --bucket aura-crm`: "1 bucket(s), 1 restored, 0 already present, 0 failed". The bucket holds 1 object, and the media URL answers 200 with the same bytes | `cmp` against the copy downloaded before: identical |
| The bucket and key are lost too | Both deleted from Garage. The restore fails closed: "bucket aura-crm: 1 object(s) not restored" (S3 403), and the command exits non-zero | The command's output |
| After the bootstrap | Garage refused to re-import the deleted key's ID (`KeyAlreadyExists`, 409); a new Garage volume has no such memory. With a newly generated key (`GK` + 24 hex, as `appliance_posture.sh` makes one), the bootstrap made the bucket and key, Relaticle was restarted with the new key, and the restore put the file back byte for byte (200) | The command's output; `cmp` |
| The agent writes the file into a note | `crm__create-note-tool`, then `crm__update-note-tool` with the tool's `suggested_markdown` as it is. Relaticle turns the markdown into `<img data-id="61198b29-…">` and signs its `src` on each read | The tool's answer |
| Cleanup | The note and the company deleted through `/api/crm` (soft delete): no `[aura-misura]` company is left | `GET /api/crm/companies?q=aura-misura`: total 0 |

My first note was a mistake made as the model: I wrapped the markdown in `<p>…</p>`. Relaticle
then treats the value as HTML and stores the markdown as text (`CustomFieldInput.php:171`
converts only a value that is not HTML). The update above is the faithful run.

Gates on the tree: `go test -race` on the walk's tests and `internal/config`; `go test ./cmd/aura/`
with the docs contract (21 s); `golangci-lint` 0 issues; `scripts/appliance_posture_test.sh` ok.

## Found during the run: the cockpit erases a note's image when its text is edited

This is not Task 1's code. It is the note editor of plan 2, and it was measured live on the note
above:
- The cockpit shows the note empty. Its editor (`RichTextEditor`, html mode: StarterKit only)
  has no image node, so the `<img>` never reaches the DOM.
- A title-only edit sends `{"title":"Logo aziendale"}` and leaves the body alone.
- An edit of the text sends `{"custom_fields":{"body":"<p> visto</p>"}}`. The stored body loses
  the `<img data-id=…>`: the note no longer points to the file. The file stays in the bucket.

The same holds for whatever else Relaticle's markdown makes that the editor does not keep:
headings, tables, checklists. Fixed on 2026-12-06, after the operator's word: see below.

## What this does not prove

- Not the lab VM. The operator's run there must also count the media rows Relaticle wrote to
  the volume before the switch (`select disk, count(*) from media group by disk`). Those rows
  stay readable on the volume, and they are not in the backup.
- Not a real model: the turns were answered by hand.
- Not `create-upload-url` and its PUT. Only the base64 path of `upload-file` ran.
- Not Compose's own network (`http://garage:3900`). Relaticle reached Garage on the loopback.
  The compose file was checked by interpolation, not by `docker compose up`.
- Company and workspace logos are not in the bucket at all: Relaticle pins them to its `public`
  disk, on the volume (`Company.php:200`). The review of #348 found it; the first version of this
  file said they went through the media disk.

## The review of #348

CodeRabbit left ten comments and Codacy one. I checked each against the code before acting on it.

| Finding | Verdict | What changed |
|---|---|---|
| Half a CRM key pair disables every object backup | True: `newObjectBucketWalk` returned the error, and `backup_objects` then reported "disabled" as a success | The walk keeps the error. Each run fails and names it, and the shared and identity buckets are copied anyway (`TestNewObjectBucketWalkReadsTheCRMBucketWithItsOwnKey`) |
| Company logos are not in the bucket | True: `Company::registerMediaCollections` pins the logo collection to `public` (the workspace's logo too) | The compose comment, prd.md §17, `docs/BACKUP-RESTORE.md`, the plan and this file |
| Media URLs point at `http://garage:3900` | False: `MediaUrlGenerator` returns Relaticle's signed `media.show` route for any disk other than `public`, and Relaticle streams the file itself (measured: 200 on `127.0.0.1:8098/media/…`) | Nothing |
| A running Garage refuses a deleted key's ID | True (measured above) | `docs/BACKUP-RESTORE.md` and prd.md §17: a new key pair, `docker compose up -d`, then the restore |
| The plan said 30 days | True: a deleted or replaced version is kept 14 days | The plan |
| The author squeezes a note's title | True for a long address | The date and author go on their own line under the title, and the line wraps |
| The stop does not reach a lookup | True: `fetchCRMList` passed no signal | It does now, for the namesake and the domain lookups. The new test times out without the fix |
| Double spaces inside a person's name | True: the name was only trimmed | `spaced()` on every row's name |
| The fix hint is the same for contacts and companies | True | Keys per entity through i18next's `context`: an email for a contact, a website for a company |
| Name lookups count against the CRM's MCP limit | True, measured: after 120 calls in a minute, `/api/crm/people` answers **502 `crm_unreachable`**, with no `Retry-After` (40 of 160 calls in 16 s) | Fixed after the operator's word, below |
| Codacy: "unhandled errors in async function" (`importRunner.ts:57`) | False: `refuseNamesake` throws to `sendRow`'s `try/catch`, its only caller | Nothing |

## A rate-limited CRM call waits instead of failing (2026-12-06)

The fix: every HTTP MCP session waits out a 429 for what `Retry-After` asks, at most 60 s in all,
and sends the same request again (`internal/mcp/busy_retry.go`). A server still busy after that
reaches the caller as `mcp.BusyError`; the CRM routes answer **429 `crm_busy`** with
`Retry-After`, and the cockpit says "Il CRM è occupato da troppe richieste. Riprova tra un minuto."

Tree: the working tree on `1e0c56f` with this fix, built into the daemon. Stack: the same as Task 1
(Relaticle 3.14.1 `aura-crm:green`, Postgres 18.7, Garage), restarted after the cloud container's
two-hour limit stopped it. The reads were the operator's, through the cockpit's session cookie.

| Run | Before the fix | With the fix |
|---|---|---|
| 160 reads of `/api/crm/people?q=Laura`, 10 at a time | 120 × 200, 40 × **502 `crm_unreachable`**, in 16 s | **160 × 200**, in 47.2 s; the slowest 43.6 s |
| 400 reads, 60 at a time | not run | **400 × 200**, in 174.3 s; the slowest 59.8 s; no `crm_busy` |

Relaticle's `Retry-After` runs to the end of its one-minute window, so one wait was always enough.
The cockpit's server sets no `WriteTimeout` (`cmd/aura/serve_lifecycle.go`), so an answer at
59.8 s reached the browser.

Tests (`go test -race`): the round tripper waits, resends the same body, stops at its budget and
on the caller's cancellation; through go-sdk, a throttled tool call runs once after the wait, and a
server still busy past the budget gives `BusyError` while the session stays usable; the route maps
it to 429 `crm_busy` with `Retry-After: 41`.

This does not prove:
- `crm_busy` live: no run kept Relaticle busy past the budget;
- a reverse proxy in front of the cockpit that cuts a request before 60 s (the lab VM's);
- other MCP servers: the wait applies to all of them, and only Relaticle's 429 was measured as a
  refusal before the tool runs.

## A note the editor would erase is shown, not edited (2026-12-06)

The fix: the form reads a rich text field as it arrived. When the editor would drop part of it
(`mailEditorDrops`, the test the mail cards use on the same extension set), the field is shown
read only under a warning, "chiedi all'agente di cambiarlo", and never sent. The title and the
other fields stay editable. Wherever a note's text is shown, an image is written as its name
("🖼 aura-misura-logo.png", its alt, else its file) instead of nothing.

Tree: the commit above plus this fix, built into the daemon. Stack: the same.

| Step | What happened | Evidence |
|---|---|---|
| The agent writes a note with an image | Cockpit turn, this session as the model: `crm__create-company-tool` (`[aura-misura] Immagini`), `crm__upload-file` (70-byte PNG), `crm__create-note-tool` with the tool's `suggested_markdown` and "visto" | Relaticle stored `<p><img alt="aura-misura-logo.png" data-id="7fdf016c-…" src="…signed…"></p><p>visto</p>` |
| The panel | The note reads "🖼 aura-misura-logo.png" then "visto" | Playwright, `.ProseMirror` text |
| The form | The warning, the text read only beside it; no editable body in the panel (0 `contenteditable=true`) | Screenshot; Playwright count |
| A title edit | `PATCH /api/crm/notes/…` with `{"title":"Logo aziendale"}` alone, 200 | The request body |
| What the CRM holds after | Title "Logo aziendale", the body's `<img data-id="7fdf016c-…">` still there | `GET /api/crm/notes/…` |
| Cleanup | The note and the company deleted through `/api/crm`; no `[aura-misura]` company is left. The 70-byte file stays in the bucket: no MCP tool deletes a media file | `GET /api/crm/companies?q=aura-misura`: total 0 |

Tests: `imagesNamed` (alt, else file, text left as it is); the panel names a note's image, shows
no textbox for its text, and a title edit sends the title alone. The panel test fails on the form
of `1c04099` (no warning), checked by one revert by hand.

This does not prove:
- a real model, or the lab VM;
- an image the person wants to change or remove from the cockpit: that goes through the agent;
- other rich fields than a note's body: the rule is the same for any `rich-editor` field, but
  only the note was run.

## The second review of #348 (2026-12-06)

CodeRabbit left six comments on the commits above. I checked each against the code before acting.

| Finding | Verdict | What changed |
|---|---|---|
| A locked note body can be sent as `null` when the schema arrives after the form opens | True, and wider: the form took its starting values once, empty without the schema, while the write compared them against the record once the schema came. Every custom field would be sent as cleared, not only a locked body | The panel opens the form only once the schema is in, and the form keeps the record it opened on, so a refetch while editing does not move what a save compares against. The new test fails on the earlier form (one revert by hand) |
| A 429 whose body never finishes holds the call | True: the body was drained before the budget check, and the CRM's requests carry no deadline of their own | The body is closed unread (`TestBusyRetryDoesNotWaitOnAnUnfinished429Body`) |
| A dated `Retry-After` reads as one second | True for a server other than Relaticle, which sends seconds | Both forms of RFC 9110 §10.2.3; the budget is compared before the wait is added, so a far date cannot overflow it (`TestBusyRetryWaitsUntilTheDateAServerNames`, `TestBusyRetryGivesUpOnAFarDateWithoutWaiting`) |
| The spec does not name the stage queries' keys | True | The spec names them: each starts with `'crm'` |
| `key={refusals}` does not reset the loaded pages | True: the key is on the board, the pages live in the pipeline and the QueryClient | The spec says what the remount does and what keeps the pages current |
| A stage named `Unspecified` shares its header total with the deals without a stage | True: the totals are grouped by label, and Relaticle names those deals `Unspecified` | Recorded in the spec; the cards are read by id |

# Task 2: Aura's administrator is Relaticle's Admin (2026-12-06)

## Tree and stack

- The working tree of this task's commit, on `32bcabb`, built into the daemon.
- The cloud container of Task 1, with the model in the loop: a script played the model, loading
  `crm__list-activity-tool` and calling it with no record, on each identity's own cockpit turn.
- Relaticle 3.14.1 with this task's overlay (`aura-crm:green`, rebuilt from the tree), on
  `aura_crm`. Aura on `aura_e2e`: the operator holds `identity.create`, Carla and Bruno do not.

## What was measured

| Step | What happened | Evidence |
|---|---|---|
| Before | Every Aura identity was `member` in `workspace_user` | `select … from workspace_user` |
| The daemon's first CRM call | The operator went `member` → `admin` | Relaticle's log: "aura: the workspace role follows Aura" `from member to admin` |
| Carla reads the schema from the cockpit | `member`, row not written (`updated_at` unchanged) | `workspace_user` |
| The operator's agent: `list-activity-tool`, no record | The workspace's activity, most recent first | The tool's answer: `{"items":[…]}` |
| Carla's agent: the same call | Refused by Relaticle: "Your workspace role cannot read activity across records. Pass record_type and record_id to read one record's history." | The tool's answer |
| `identity.create` to Carla through the cockpit's API | 403 `capability not permitted`: the API never grants an administrative capability | `POST /api/admin/identities/{id}/capabilities` |
| `aura identity grant carla@aura.test identity.create` | Carla's next turn read the workspace's activity; `member` → `admin` at that call | The tool's answer; the log; `workspace_user` |
| `aura identity revoke carla@aura.test identity.create` | Carla's next turn was refused again; `admin` → `member` | The same three |
| Two imports of one company, as the operator then as Carla (`POST /api/crm/companies/upsert`) | Both 200; no role changed: the upsert sends the header too | The log: no new line; `workspace_user` |
| Back and forth | Three changes in the log over the whole run (6 turns, the cockpit's reads, 2 imports), each one expected | `docker logs aura-crm-e2e \| grep "role follows"` |
| Cleanup | The `[aura-misura]` company deleted through `/api/crm`; the 9 conversations deleted; Carla holds the 4 capabilities she held before | `DELETE` answers; `aura.capability_grants` |

Gates on the tree: `go test -race` on the touched `mcptools` tests (the role on each call, fail
closed to member, only the CRM hears it, the upsert's header); the live tier
`TestCRMLive` against the rebuilt image, with its new step `each call seats the role Aura sends`
(admin, member, admin, none, admin, `owner` → admin, member, admin, member, admin, member).

## What this does not prove

- Not the lab VM, not a real model: the turns were scripted.
- A role changed while a call is in flight: that call keeps the role it started with.
- Relaticle's own UI: no Aura identity logs into it.
- The cockpit has no admin-only CRM page yet (Task 3); the Admin power used here is the
  workspace's activity.

# Task 3: the pipeline's stages from the cockpit (2026-12-06)

## Tree and stack

- The working tree of this task's commit, on `15bebcc`, built into the daemon with the web bundle
  built from the same tree.
- The cloud container of Task 1. Relaticle 3.14.1 with this task's overlay (`aura-crm:green`,
  rebuilt from the tree; `route:list` shows `aura.stages.index` and `aura.stages.update`), on
  `aura_crm`. Aura on `aura_e2e`: the operator holds `identity.create`, Carla does not.
- No model: every step is a click in the cockpit (Playwright, Chromium) or a call to the daemon's
  REST route with the identity's own session.

## What was measured

| Step | What happened | Evidence |
|---|---|---|
| The operator reads the stages | The 10 stages with their live deal counts (1 each, 0 on "Analisi della percezione") | `GET /api/crm/settings/stages` |
| The operator opens "Fasi" on the deals tab, adds `[aura-misura] Verifica`, moves it up twice, saves | One `PUT`, 200; the stage sits between "Negoziazione/Revisione" and "Chiusa vinta" | the `PUT` in the browser; `GET` after |
| A `[aura-misura]` deal created in the new stage | 1 deal on it | `POST /api/crm/opportunities`; `GET …/settings/stages` |
| Carla's cockpit | No "Fasi" button; her board shows the new column with the deal | screenshot `carla-board.png` |
| Carla's `GET` of the stages | 200, the same list: a Member reads them | `GET` with her session |
| Carla's `PUT` | 403 `{"error":"crm_forbidden"}`: Relaticle refused it, nothing changed | the answer |
| The operator removes the stage | "«[aura-misura] Verifica» ha 1 affare: spostalo in"; Save off until "Prospezione" is chosen | the dialog's status line and the disabled button |
| Saved | `PUT` 200 with `removed` = the stage and `replacements` = it → "Prospezione"; the deal's stage is "Prospezione" (2 deals there); the 10 original stages back | the `PUT` body; `GET` of the deal and of the stages |
| Rename "Prospezione" → `[aura-misura] Prospezione` and back, through the route | Both 200; the deal followed the option (`label` renamed, same `id`), 2 deals kept | the answers; `GET` of the deal |
| Cleanup | The `[aura-misura]` deal deleted; no `[aura-misura]` deal left; the stages as before the run | `DELETE` answer; `GET ?q=aura-misura` → total 0 |

Gates on the tree: the `mcptools` tests (`crm_stages_test.go`: the call's shape and role header,
the answers passed through, the change refused before it leaves); the `agui` tests
(`crm_settings_api_test.go`: 200 passthrough, 403 → `crm_forbidden`, 422 → `crm_refused` with
Relaticle's message, bodies refused); the dialog's tests (`stageDraft.test.ts`,
`CRMStageSettings.test.tsx`: hidden from a member, the whole edit sent as one change, a refusal
shown with the dialog open); the whole `web/src/crm` suite (114), `oxlint`, `tsc`, `go vet`,
`golangci-lint`, `go test -race` on `agui`, `mcptools`, `mcp`.

## What this does not prove

- Not the lab VM.
- A stale list refused live: provoking it means sending a list that drops a real stage, and the
  probe was not run. Relaticle's `OptionsChangedException` path is covered by the daemon's and the
  dialog's tests on its 422 answer, not against Relaticle. (Measured since: see "CodeRabbit sweep".)
- More than 250 deals moved at once: Relaticle refuses it with a message written for its chat
  ("This assistant moves at most 250 records in one approval").
- Colours: the dialog keeps each stage's colour (Relaticle keeps it on a renamed option) and gives a
  new stage none; picking a colour is not offered.
- Two administrators editing at once: the second one's list is refused by Relaticle when a name
  or the set of stages changed since it was read (`was`, `removed`); Relaticle does not compare the
  order, so of two reorders the later one wins (`CustomFieldOptionPlan`, read in the image).

# Task 4: custom fields from the cockpit (2026-12-06)

## Tree and stack

- The working tree of this task's commit, on `7bbb8e5`, built into the daemon with the web bundle
  built from the same tree.
- The cloud container of Task 1. Relaticle 3.14.1 with this task's overlay and patch
  (`aura-crm:green`, rebuilt from the tree; `route:cache` run twice, since the route file is loaded
  more than once), on `aura_crm`. Aura on `aura_e2e`: the operator holds `identity.create`, Carla
  does not.
- The cockpit driven by Playwright (Chromium); Carla's agent driven with the model-in-the-loop
  skill, which proves what Aura sends and receives, not what a real model would do.

## What was measured

| Step | What happened | Evidence |
|---|---|---|
| Carla's agent reads the people schema, before | 4 custom fields, no `[aura-misura]` one | `crm__get-crm-schema-tool` result |
| The operator opens "Campi" on Contatti, adds `[aura-misura] Canale`, type Scelta, choices Fiera, Passaparola, Sito web | `POST` 201; the field in the list, first (see below) | the browser's writes; `add-dialog.png` |
| Carla opens a person's panel | The field with its three choices | `carla-panel.png`, `carla-choices.png` |
| Carla's agent reads the schema | 5 custom fields; `aura_misura_canale`, `select`, the three options | `crm__get-crm-schema-tool` result |
| The operator renames it `[aura-misura] Canale di arrivo` | `PATCH` 200; the panel shows the new name | `rename-dialog.png`, `rename-panel.png` |
| The operator hides it | `PATCH` 200; "nascosto" in the dialog; gone from the panel and from Carla's schema (4 fields) | `hide-dialog.png`, `hide-panel.png`, `carla2-panel.png`; schema result |
| The operator shows it again | `PATCH` 200; back in the panel | `show-dialog.png`, `show-panel.png` |
| A system field renamed (`job_title`) | 422, "System-defined fields keep their name and cannot be deactivated…"; the dialog does not offer it (the name is read-only) | the route's answer |
| Carla's `POST` | 403 `crm_forbidden`; no field created | the answer |
| Live tier, `an administrator's field, hidden and shown` | Member's POST 403; admin's 201; a company created with the value "Fiera"; hidden, `list-companies-tool` lists the company without the field; shown, `get-company-tool` has "Fiera" | `go test -tags mcp_live_integration -run TestCRMLive ./internal/webauth/` |
| The same step without the `MediaLookup` hunk (`aura-crm:nofix`, built from a copy, then removed) | `list-companies-tool`: "An internal server error occurred." | the failing run |
| Cleanup | The field, its options and values deleted; the conversations deleted; 0 `[aura-misura]` fields or companies | SQL counts |

## Found during the run: Relaticle's lists fail on a hidden field's value

Hiding a field that holds values broke every `list-*-tool` call on its entity, which is how the
cockpit's tables and the agent list records. Cause, in Relaticle 3.14.1:
`app/Support/Media/MediaLookup.php` `prime()` checks `relationLoaded('customField')`; the relation
is loaded, as null, because the global `CustomFieldsActivableScope` hides the inactive field; the
code then reads `->type` on null. `RecordNameResolver` and `FormatsCustomFields` already guard with
`isset($value->getRelations()['customField'])`; `aura.patch` makes `prime()` do the same. A
candidate for upstream, beside the Italian translation; not proposed yet.

## Gates

The `mcptools` tests (`crm_fields_test.go`: the calls' paths, bodies and role header; refusals kept
as answers; bad input refused before any call); the `agui` tests (`crm_settings_api_test.go`: 200
and 201 passed through, 403/404/422 mapped, bodies refused); the dialog's tests (`fieldDraft.test.ts`,
`CRMFieldSettings.test.tsx`); the whole `web/src/crm` suite, `oxlint`, `tsc`, `prettier`, `go vet`
(with the live tag), `golangci-lint`, `go test -race` on `agui`, `mcptools`, `mcp`, and the live tier.

## What this does not prove

- Not the lab VM.
- Number and date fields live: only the choice field was added through the cockpit and a text
  field by the live tier. The panel renders the other two with controls it already used.
- Order: the seeded fields have no `sort_order` (NULL in `custom_fields` for every people, company
  and deal field), and Relaticle gives a new field max+1, so a new field shows first in the dialog
  and the panel. Not changed here: ordering fields is not in this task.
- The 50-field and 50-choice caps, and two administrators editing one field at once.
- Relaticle's refusals are in English (its validator's messages).

# Task 5: a record's history, and "via Aura" (2026-12-06)

## Tree and stack

- The working tree of this task's commit, on `230a570`, built into the daemon with the web bundle
  built from the same tree.
- The cloud container of Task 1. Relaticle 3.14.1 with this task's overlay and patch
  (`aura-crm:green`, rebuilt from the tree), on `aura_crm`. Aura on `aura_e2e`: the operator holds
  `identity.create`, Carla does not.
- The cockpit driven by Playwright (Chromium). The agent's turn played with the model-in-the-loop
  skill: it proves what Aura sends and records, not what a real model would do.

## What was measured

| Step | What happened | Evidence |
|---|---|---|
| Before the change: a Member's `list-activity-tool` on one record | Answered, 3 entries, each `source: mcp`; the agent's update and a click identical | the live tier's new step, red, against the image without the change |
| The operator creates `[aura-misura] Cronologia Rossi` and edits name, company and Qualifica through `/api/crm` | Two entries; Relaticle names the company ("Azienda: vuoto → Logistica Adriatica") and labels the custom field in Italian; `Name` comes in English | `GET /api/crm/history/people/{id}` |
| The operator edits Qualifica in the panel (click) | `PATCH` 200; a new entry "Qualifica: Buyer → Responsabile acquisti", no badge. Its event read `custom_field_changes`, raw, in the first build: translated since | `click-panel.png`; the browser's writes |
| The operator's agent turn: `crm__update-people-tool`, job title "Direttore acquisti" | `ok`, no card; ledger `request_id` `01a24ae7-e8ca-7114-98ad-f2bbf4895e68` | `aura.tool_invocations` (`c-agent`) |
| The stored row | `properties.aura` = `{"run":"01a24ae7-e8ca-7114-98ad-f2bbf4895e68","actor":"parent"}`, the same id; the click's rows have none | `activity_log` |
| The panel, operator | Four entries, newest first; only the agent's marked "via Aura", title "Fatta dall'agente di Aura per conto di operator@aura.test" | `look-panel.png` |
| The panel, Carla (Member) | The same four entries and badge | `carla-panel.png` |
| Live tier, `a record's history tells the agent from a click` | A Member's create (no actor), the agent's update and a custom-field-only update (actor `parent`), an update with role `owner`: the two agent entries carry the run, the others none | `go test -tags mcp_live_integration -run TestCRMLive ./internal/webauth/` |
| Cleanup | The person deleted; its 7 history rows deleted; the conversation deleted; 32 history rows left by earlier runs' `[aura-misura]` records removed too (31 of records already deleted, 1 of Task 4's test field on a seeded person); 0 left | SQL counts |

## Gates

The `mcptools` tests (the `history` verb reaches `list-activity-tool` with the entity's type and
30 days, whatever the browser sends); the `agui` tests (`/api/crm/history/{entity}/{id}` with its
page; bad pages and ids refused before any call); `CRMRecordHistory.test.tsx` (the badge only on
the agent's entry, older pages on demand); the whole `web/src/crm` suite (124), `oxlint`, `tsc`,
`prettier`, `go vet` (with the live tag), `golangci-lint`, `go test -race` on `agui`, `mcptools`,
`mcp`, and the live tier.

## What this does not prove

- Not the lab VM, not a real model.
- More than 30 days back: Relaticle's activity tool reads no further, and the panel says so.
- A worker's call: the actor `worker` is stored the same way, not exercised.
- Task 4's verification said nothing was left: one history row of its test field remained, removed
  here.

# CodeRabbit sweep (2026-12-06)

CodeRabbit's reviews of PR #348 (on 9470a62 and 230a570) left 17 threads and one nitpick. Each was
checked against the code; the ones that held were fixed in one change.

## Tree and stack

The branch after 63496c0, plus this change; the stack of Task 5 (`aura-crm:green`, the daemon
rebuilt with the new web bundle). Driven with two operator sessions in Playwright at once (A and B),
as two administrators would be.

## What was measured

| Step | What happened | Evidence |
|---|---|---|
| A adds `[aura-misura] Concorrenza`, then opens the stage dialog again | The dialog shows the loading line until its own read, then the list with the test stage | A's `GET`s |
| B renames it `… B` and saves | `PUT` 200 | B's writes |
| A's page refetches under the open dialog (a reconnect: `offline` then `online`) | A `GET` after B's save; A's draft still shows the list it opened on | A's calls; the inputs' values |
| A renames the same stage `… A` and saves | `PUT` 422: "Il CRM ha rifiutato la richiesta: Le opzioni di "Fase" sono cambiate dopo questa proposta. Chiedine una nuova."; the dialog stays open. The known limit "a stale list refused live" is closed | `stages-A-refused.png` |
| A reopens the dialog | B's name, from a fresh read; the test stage removed, `PUT` 200; the stages as before the run | A's inputs |
| A adds the contact field `[aura-misura] Concorrenza` (`POST` 201); B renames it `… B` (`PATCH` 200); A's page refetches | A's open dialog shows `… B`, and its rename button stays off | `fields-A-after.png` |
| A deal dragged to another stage, then back | `PATCH` 200 each time; the column labels follow (Negoziazione/Revisione 1 → 0 → 1). A first drag back took the wrong card; two more drags by name put both deals where they were | the board's labels after each drag |
| Cleanup | The test stage removed through the dialog; the test field, its options and values deleted by SQL (no action deletes a field: the known limit); 0 `[aura-misura]` fields, options or recent history rows | SQL counts |

## Fixed, each with a test that fails without it

- The stage dialog saves against the list it opened on, and opens on a read of its own: a refetch
  no longer hands Relaticle a `was` that hides another administrator's change, nor sends a stage
  added meanwhile as removed (`CRMStageSettings.test.tsx`, two tests).
- After a move, the stage pages still on their first read are cancelled before the refetch, which
  would otherwise get the read begun before the move (`useStageDeals.test.ts`, with query-core).
- A stage read again keeps the board mounted; a page on its first read says it is loading; the
  no-stage column stays while its read failed or is read again (`CRMPipeline.test.tsx`).
- A rich field locks on the record as it is now too, and a locked field is never written
  (`CRMRecordForm.test.tsx`). The note forms take a snapshot of the note, so the case reaches
  the record's own fields only.
- A schema that fails says so in the list, in the panel's form, with "Riprova" (`CRMWorkspace.test.tsx`).
- A field name nobody typed follows the CRM's (`CRMFieldSettings.test.tsx`).
- `Retry-After` past `int64` seconds no longer wraps (`busy_retry_test.go`).
- The stage dialog scrolls within the viewport.
- Docs: the plan's decision 7 names the real containment, decision 9 the no-stage column; prd.md
  §13 qualifies the export on a list that changes while it is read.

## Not fixed, with the reason (answered on the threads)

- Any token holder can name a role (`AuraServiceProvider.php`): a cockpit user can mint a CRM token,
  but the CRM listens only on the Compose network and the host's loopback, which a box cannot reach.
  No victim without a host shell.
- A stale request overwrites a newer role (`AuraUserResolver.php:75`): every call seats the role
  from its own header before the gates, so the next call corrects it, and nobody reads the stored
  role in between.
- A failed role lookup seats Member (`:56`): fail-closed by design; skipping the seat would leave a
  stored `admin` in force on an error.

## What this does not prove

- Not the lab VM. The refetch under the open dialog was provoked with a reconnect event, not a
  real network drop.
- The pipeline's paging and schema fixes were not provoked live (a stage or schema read that
  fails): they rest on the tests.

