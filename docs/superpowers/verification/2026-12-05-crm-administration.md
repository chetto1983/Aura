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
headings, tables, checklists. The mail cards already handle this case with `mailEditorDrops`
and a warning (`HtmlBodyField.tsx`), on the same extension set. The fix is left for the
operator to decide: a warning as in mail, or a body that cannot be edited when the edit would
lose something.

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
| Name lookups count against the CRM's MCP limit | True, measured: after 120 calls in a minute, `/api/crm/people` answers **502 `crm_unreachable`**, with no `Retry-After` (40 of 160 calls in 16 s) | Not fixed here. go-sdk v1.9.0 gives only `ErrRejected` with the text "Too Many Requests", and no status or `Retry-After`. Telling "busy" apart needs a `RoundTripper` on the CRM's client, which waits for the operator's word |
| Codacy: "unhandled errors in async function" (`importRunner.ts:57`) | False: `refuseNamesake` throws to `sendRow`'s `try/catch`, its only caller | Nothing |
