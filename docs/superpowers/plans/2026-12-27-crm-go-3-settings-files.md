# The CRM in Go, Part 3: Settings and Files. Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** on the lab VM, an administrator changes the CRM's fields and stages, and a person attaches a file to a note and opens it, all through the Go service.

**Architecture:** the settings routes, which part 1 answers for reading, take writes. A file is stored in the CRM's bucket and a row of `media` ties it to its record. Links are signed by the service and checked by it. A clock in the same process deletes the files nobody linked.

**Tech Stack:** as in part 2, plus the AWS S3 client already in `go.mod`.

**Spec:** `docs/superpowers/specs/2026-12-27-crm-go-design.md`, sections 7, 9 and 11. **What files do today:** prd.md §13, the paragraphs of 2026-12-10.

## Global Constraints

- The spec's "Rules for every part" hold.
- **Routes:** `PUT /api/v1/aura/stages`; `POST /api/v1/aura/fields/{people|company|opportunity}`; `PATCH` and `DELETE …/{field}`; `PUT …/{field}/options`; `PUT /mcp/uploads/{upload}`; `GET /media/{uuid}`. **Tools:** `create-upload-url`, `upload-file`, both `destructiveHint: false, openWorldHint: false`.
- **Only an administrator changes fields and options.** The role is the one of this call's header.
- **A file:** at most 10 MiB; the types Relaticle takes (pdf, doc, docx, xlsx, pptx and four image types), judged by name and by content; stored in the bucket `AWS_BUCKET` under the path Relaticle gives it.
- **A signed read link** is `<the base the call arrived on>/media/{uuid}?expires=<unix>&signature=<64 hex>`, good for 30 minutes; an upload link for 5. The key comes from `AURA_CRM_APP_KEY` through HKDF, with a different label for each of the two.
- **`GET /media/{uuid}`** needs no token: the signature is the permission. It answers with `Content-Security-Policy: sandbox`, `X-Content-Type-Options: nosniff`, `no-store`, a document as an attachment and an image inline.
- **Models:** `opus` for Task 2 with its review and for the final review, `sonnet` for Tasks 1 and 3.

## Review Focus

1. **Two administrators change the stages at the same time:** the second is told the list has changed, and no option is lost. Task 1.
2. **A stage with deals on it is removed:** refused with their number unless the request says where they go; if it says so, the deals move and their history tells it. Task 1.
3. **The bucket does not answer:** attaching and opening a file say so in Italian; reading and saving records without files still works. Task 2.
4. **A page disguised as an image, or a link with one character changed, one parameter more, or 31 minutes old:** refused. Task 2.
5. **The hourly cleaning runs while a person is still writing the note:** a file uploaded less than a day ago stays. Task 3.

## Decisions taken while writing this plan

- **Pending files have no table of their own.** Read on the VM: `media` is the only table for files in `aura_crm`. How a pending row looks comes from the recording.
- **The recorder gets a bucket.** `scripts/crm_oracle.sh` starts Garage beside Postgres, as `scripts/mcp_live_integration.sh` does. The recording keeps each file's path, headers and rows, never its bytes; the files are made by the test (a PDF of a few lines, a PNG, an empty file, 10 MiB and one byte more, a page renamed `.png`).
- **No limit on uploads per hour.** Relaticle allows 60 for the whole team. Only Aura calls the service, and an agent's run has its own limits: the same reason the spec gives for calls per minute. It joins the accepted differences.
- **A file stays 24 hours before the cleaning takes it**, unless the recording shows that Relaticle waits longer.
- **Links signed by Relaticle stop working at the change.** They last 30 minutes, and a page reloaded gets new ones.
- **What Laravel keeps outside the bucket** (profile photos, company logos) is not read: the cockpit shows neither.

## File structure

- **New:** `internal/crm/{fields_write,options_write,signing,files,rich_text_files,cleaning}.go`, `internal/crm/crmserver/{rest_settings,rest_files,tools_files}.go`, `internal/crm/oracle/{scenarios_settings,scenarios_files}_test.go`.
- **Changed:** `cmd/aura-crm/main.go` (the bucket and the clock), `scripts/crm_oracle.sh`, `scripts/lab_vm_deploy.sh` (the bucket's variables in the lab's compose file).

---

### Task 1: Fields and stages from the settings

**Interfaces — Consumes:** part 1's reading of fields and options, part 2's `Origin`, `InputError` and scenarios.

**Produces:** `(*Store).CreateField(ctx, c Caller, e Entity, f NewField) (FieldSetting, error)`, `(*Store).ChangeField(ctx, c, e, id string, f FieldChange) (FieldSetting, error)`, `(*Store).DeleteField(ctx, c, e, id string) error`, `(*Store).SetOptions(ctx, c, e, field string, s OptionsChange) (Options, error)`; `ErrNotAdmin`, answered 403.

- [ ] **Step 1: record** the scenarios `settings-*`, both roles: a field of each type the form offers; a name taken, empty, 255 characters and one more; the limit on the number of fields; rename, hide, show, a currency and one that does not exist; a system field renamed and hidden; delete of a hidden field, of an empty one and of one in use; options added, renamed, reordered, coloured, described, removed when unused, removed in use with and without a destination, sent from an old list; the same for the stages, "won" included. Commit.
- [ ] **Step 2: failing replay** `replayScenarios(t, "settings-")`: answers and rows.
- [ ] **Step 3: failing tests:** `TestTwoAdministratorsChangeTheStages` (one succeeds, the other is told the list changed, no option lost); `TestMovedDealsKeepTheirHistory`; `TestNewFieldIsUsableAtOnce` (created, then written, filtered and listed in the schema by the next call); `TestMemberChangesNothing`.
- [ ] **Step 4: implement.** Changes to one field's options are serialised by a lock on the field's row. Run green, commit, deploy `crm`. On the VM, from Impostazioni CRM: a field `[aura-misura] Regione` of type choice with three options, filled on a company and used as a filter; a stage `[aura-misura] Sopralluogo` added, a deal dragged on it, the stage removed with the deal moved back. Then the field deleted, `crm-back`, and Relaticle shows the settings as they were.

### Task 2: A file attached and opened

**Produces:** `type Signer`; `func NewSigner(appKey string) (*Signer, error)`; `(*Signer).Sign(purpose, base, path string, until time.Time) string`; `(*Signer).Check(purpose, path string, query url.Values, now time.Time) error`; `type Files struct` over the bucket with `Put`, `Open`, `Delete`; the two tools and the two routes; the claim of files in a rich text on every save.

- [ ] **Step 1: record** the scenarios `files-*`: the three steps with each type; base64 instead of the upload link; each refusal; a note that links a file, then no longer does; the same file in two notes; an image; a read by the other person; the headers of `GET /media`. Commit.
- [ ] **Step 2: failing replay** `replayScenarios(t, "files-")`, the signature and its time replaced by a marker.
- [ ] **Step 3: failing tests:** `TestSignature` (as signed: good; another path, purpose, time or key, one parameter more, 30 minutes and a second: refused); `TestDisguisedPage`; `TestTooLarge` (10 MiB passes, one byte more is refused before it is stored); `TestBucketDown` (Review Focus 3); `TestFileOfADeletedNoteStays`.
- [ ] **Step 4: implement**, reading a file as a stream and never whole in memory. Run green, commit, deploy `crm`. On the VM: a PDF and a photo attached to a note `[aura-misura]` from the cockpit, opened and downloaded, on the desktop and on the operator's phone; the same note edited, its files still there; a file of another type refused in Italian. Then `crm-back`: Relaticle opens the same files.

### Task 3: The hourly cleaning, and the close

**Produces:** `(*Store).CleanPendingFiles(ctx context.Context, files *Files, olderThan time.Duration) (int, error)`; the clock in `cmd/aura-crm`.

- [ ] **Step 1: failing tests:** `TestCleaning` (a file pending for 25 hours goes from the bucket and the table; one pending for 23 and one linked stay); `TestCleaningBucketDown` (the row stays, the next hour tries again); `TestTwoCleanings` (two services at once: no error, each file deleted once).
- [ ] **Step 2: implement**: an advisory lock, a first run a minute after the start, then every hour, stopped with the service.
- [ ] **Step 3: the way back.** `crm_oracle.sh back` also attaches a file on Go and opens it on Relaticle, and leaves one pending that Relaticle's own command removes.
- [ ] **Step 4: the live tests** of `internal/webauth` on settings and currencies run on the Go image.
- [ ] **Step 5: close** as the spec's "Rules for every part" say: coverage, PRD §13, the final review by `opus`, push, CI, the roadmap.
