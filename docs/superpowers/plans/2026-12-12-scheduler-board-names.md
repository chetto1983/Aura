# Scheduler board names: plan

**Goal:** the scheduler board and its edit dialog name jobs, hide the system backups, read
schedules in words, and never drop payload fields on an edit.

**Spec:** `specs/2026-12-12-scheduler-board-names-design.md`.

**Tech stack:** Go (`internal/cron`, `internal/agent/tools`), React and Vitest (`web/src/governance`),
`cronstrue` (already a dependency).

## Global Constraints

- Files ≤600 LOC. Every string in `resources.governance.scheduler.ts`, English and Italian.
- No migration, and no change to `IsUserManageableKind`, `IsCancellableKind` or the write guards.
- The three tasks ship in one push: a name without the screen that shows it cannot be checked
  live on its own.

## Review Focus

- A cron that is not exactly a preset must survive an edit byte for byte.
- An edit must keep the payload keys it does not own.

## Decisions taken while writing this plan

- Next runs are formatted with `Intl.DateTimeFormat` in the task's `TZ`.
- `title` is capped in the dialog at 80 characters. The server does not validate it: the board
  truncates the row.

- Tasks 2 and 3 land in one commit: they share the schedule reader, the words and the strings
  file.

## Task 1: The server side

- [x] Failing tests: `ListManageableTasks` leaves both backups out
  (`internal/cron/store_manage_kinds_test.go`); the `task` tool's schema asks for a `title`
  (`internal/agent/tools`).
- [x] Filter the board read on `IsCancellableKind`; describe `title` in the payload schema.
- [x] `go test -race -count=1` on the two packages. Commit.

## Task 2: The list

- [x] Failing tests: the name, its fallback per kind, the cadence in words, the next run in the
  task's zone.
- [x] `schedulerPayload.ts` (`payloadTitle`, `editedPayload`), `scheduleForm.ts` (preset to cron and
  back, next run), `scheduleWords.ts` (words) and `zonedTime.ts`. Use them in `SchedulerBoard.tsx`, the delete prompt included.
- [x] Vitest, `tsc`, lint. Commit.

## Task 3: The edit dialog

- [x] Failing tests: `keep_results` and the title survive a schedule-only edit; each preset round
  trips; an unusual cron opens as custom and is sent back unchanged; `none` is selectable.
- [x] Rewrite the dialog's fields per the spec.
- [x] Vitest, `tsc`, lint. Commit.

## Closing

- [x] Push, the VM updated, the spec's first three acceptance points driven live, and the
  verification file written (`verification/2026-12-12-scheduler-board-names.md`).
- [x] The operator's look at both screens.
- [x] CI green on the pushed SHA (`217957b07`, all seven workflows, 2026-12-12). Stop and evaluate with
  the operator, who closed the work the same day.
