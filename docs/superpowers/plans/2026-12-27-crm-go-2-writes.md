# The CRM in Go, Part 2: It Writes. Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** on the lab VM, people and Aura create, change, link and delete records and import a CSV through the Go service, and what it writes is good for Relaticle too.

**Architecture:** the recorder gains scenarios: short sequences of writes from a known database, each saved with its answers and with the rows it changed. The Go service replays them. A write is one transaction: the record, its values, its links and its history. The upsert route takes a lock on the value it matches.

**Tech Stack:** as in part 1; nothing new.

**Spec:** `docs/superpowers/specs/2026-12-27-crm-go-design.md`, sections 5, 8, 9 and 11.

## Global Constraints

- The spec's "Rules for every part" hold, except that the tools below now write.
- **Tools:** `create-*`, `update-*`, `delete-*` of the five entities, `attach-note-to-entities-tool`, `attach-task-to-entities-tool`, `detach-note-from-entities-tool`, `detach-task-from-entities-tool`. **Routes:** `POST /api/v1/{people,companies}/upsert`. Upload tools stay for part 3.
- **Annotations:** creates `destructiveHint: false, idempotentHint: false, openWorldHint: false`; updates, attaches and detaches `false, true, false`; deletes `true, false, false`. `readOnlyHint: false` for all.
- **A write either happens whole or not at all,** history included.
- **History keeps Relaticle's format,** row for row, in `activity_log`: event, `attribute_changes`, `properties` with `custom_field_changes`, the relations, the source (`mcp` or `api`) and Aura's run stamp.
- **Text is stored as the person wrote it.** Emails and domains are compared without case, and stored as Relaticle stores them.
- **Refusals are Italian,** name the field by its label, and say what is accepted.
- **Nothing is deleted from the tables:** a delete sets `deleted_at`.
- **Models:** `opus` for Tasks 1 and 3 with their reviews and for the final review, `sonnet` for Task 2 and Task 4.

## Review Focus

1. **Two people edit two different fields of one record in the same second:** both changes stay, and the history has both. Task 2.
2. **An import and Aura create the same person at the same moment:** one record. Task 3.
3. **The same email written `Anna@X.it` and ` anna@x.it `:** one person, found by either. Existing duplicates stay two, and an import that meets them asks, as today. Task 3.
4. **A value the field cannot take** (a stage that no longer exists, 31 February, a number with a comma, a 300-character name, a link without `https`): refused with the field's name, and nothing of the record is saved. Task 1.
5. **The connection drops after the commit and the caller tries again:** an update, an attach or an upsert leaves the same record and no second history entry; a create makes a second record, as today. Tasks 2 and 3.

## Decisions taken while writing this plan

- **Scenarios start from `rows.sql`.** The recorder puts the database back to it before each scenario and empties Relaticle's cache, so scenarios do not depend on each other. The replay clones a database per scenario.
- **What is compared of the rows** is the difference before and after, over the spec's 18 tables, with new ids replaced by their order of appearance and the current time by a marker.
- **An update that changes nothing** writes nothing, neither `updated_at` nor history, if the recording says so. The recording decides, not this plan.
- **Optimistic checks are not added.** An update carries only the fields that changed (`handleCRMUpdate`), which already keeps two people apart.
- **No undo.** Restoring a deleted record is a later plan.

## File structure

- **New:** `internal/crm/{values_write,validate,create,update,links,delete,changes,unique,upsert}.go`, `internal/crm/crmserver/{tools_write,rest_upsert}.go`, `internal/crm/oracle/{scenarios,scenarios_records,scenarios_upsert}_test.go`.
- **Recorded:** `internal/crm/testdata/relaticle/scenarios/*.json`.
- **Changed:** `internal/crm/oracle/record_test.go`, the replay, `scripts/crm_oracle.sh`.

---

### Task 1: Scenarios on file, and a record created

**Interfaces — Consumes:** part 1's `Store`, `Caller`, `Entity`, `InputError`, the custom fields of an entity, `replay`.

**Produces:**
- A scenario file: `{"name","steps":[{"person","role","headers","call","arguments","is_error","answer","rows":[{"table","change","before","after"}]}]}`.
- `type Write struct { Name *string; Refs map[string]*string; Links map[string][]string; Custom map[string]json.RawMessage }`; `func ParseWrite(e Entity, raw map[string]json.RawMessage) (Write, error)`.
- `type Origin struct { Source, RunID, ActorRole string }`, from the call's kind and headers.
- `(*Store).Create(ctx context.Context, c Caller, o Origin, e Entity, w Write) (Record, error)`.
- In tests: `replayScenarios(t *testing.T, prefix string)`.

- [ ] **Step 1: the recorder's scenarios.** Creates of the five entities with every field type, with nothing but the name, with links, with a hidden field, an unknown field, a wrong type, each bound and one past it, hostile HTML, `null`, `""`, `[]`; for both sources and both roles. Updates of one field, several, a value to empty, the same value, a reference to a deleted record; links added twice, removed, replaced; deletes, twice, and of a record others point to; upserts that create, match, match two, merge lists, clash with another record, with and without the unique field in the body. About 150 steps.
- [ ] **Step 2: record** everything again, reads included, in one run. Commit.
- [ ] **Step 3: failing replay** `TestReplayCreates` = `replayScenarios(t, "create-")`: answers and rows.
- [ ] **Step 4: failing tests:**
  - `TestCreateIsWholeOrNothing`: a fault injected after each statement of the transaction → no row in any table.
  - `TestRefusalsNameTheField`: one case per field type and bound: `InputError` in Italian with the label.
  - `TestCreatorAndSource`: the agent's headers → `mcp` with the run in the history; a REST write → `api`.
- [ ] **Step 5: implement**, run green, commit, deploy `crm`. On the VM: from the cockpit a company, a person, a deal, a task and a note marked `[aura-misura]`; from the chat "aggiungi Mario [aura-misura] di Prova Srl, mario@prova.example" with no approval card. Then `crm-back`: Relaticle shows them all, with their history.

### Task 2: Change, link, delete

**Produces:** `(*Store).Update(ctx, c, o, e, id string, w Write) (Record, error)`, `(*Store).Link(ctx, c, o, e, id string, links map[string][]string, add bool) (Record, error)`, `(*Store).Delete(ctx, c, o, e, id string) error`.

- [ ] **Step 1: failing replays:** `replayScenarios(t, "update-")`, `"link-"`, `"delete-"`.
- [ ] **Step 2: failing tests:** `TestTwoEditsOfOneRecord` (two fields at once, twenty rounds: both values, both histories); `TestSameWriteTwice` (update and attach: one history entry); `TestDeletedRecordRefusesWrites`; `TestCrmAnnotations` (Aura's classifier on the service's list of tools without the CRM's table gives the table's answer for each).
- [ ] **Step 3: implement**, run green, commit, deploy `crm`. On the VM: on the operator's phone, a deal dragged to another stage and seen moved on the desktop; an edit from the cockpit and one from the chat on the same record, and a history that tells one from the other; a delete asked in the chat raises its card, which shows the record's name, and is approved. Then `crm-back` and the same record read on Relaticle.

### Task 3: Import and one person per email

**Produces:** `(*Store).Upsert(ctx context.Context, c Caller, o Origin, e Entity, match string, merge bool, w Write) (UpsertResult, error)` with `type UpsertResult struct { Record Record; Created bool }`; `type DuplicatesError struct { IDs []string }`; the route with 200, 201, 409 `{"message","matches"}`, 422 `{"message"}`.

- [ ] **Step 1: failing replays:** `replayScenarios(t, "upsert-")` and the clash cases of `create-` and `update-`.
- [ ] **Step 2: failing tests:** `TestUpsertRace` (eight at once on a new email: one record, one 201, seven 200); `TestCreateRacesUpsert` (one record, the other refused as a clash); `TestEmailWithoutCase`; `TestOldDuplicatesAsk` (two existing people with `Anna@x.it` and `anna@x.it` → 409 with both ids).
- [ ] **Step 3: implement.** The lock is `pg_advisory_xact_lock` on the entity, the field and the value in lower case, taken in sorted order when a record has several, so two writers cannot wait for each other. Run green, commit, deploy `crm`. On the VM: a CSV of 60 rows `[aura-misura]` imported twice in the cockpit: 60 created, then 60 updated and none new; the address book import opened and cancelled. Then `crm-back`.

### Task 4: The way back, and the close

- [ ] **Step 1:** `scripts/crm_oracle.sh back` replays every scenario on Go, starts Relaticle on that database and asks the read questions: each record written by Go is listed, opened, found and has its history. Expected: no error, and the same answers Go gives.
- [ ] **Step 2: the live tests** of `internal/webauth` that write (two people on the same records, history, a task set to Completata) run on the Go image.
- [ ] **Step 3: speed.** A create, an update and an upsert five times each through the cockpit, on Relaticle and on Go, in the verification file.
- [ ] **Step 4: close** as the spec's "Rules for every part" say: coverage, PRD §13, the final review by `opus`, push, CI, the roadmap, and the next plan.
