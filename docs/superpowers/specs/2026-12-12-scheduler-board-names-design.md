# The scheduler board speaks the operator's language: design

**Date:** 2026-12-12. **Asked by the operator** with two screenshots of the cockpit: "agent job è
troppo generico, dovrebbe dare un nome. le pianificazioni di sistema dovrebbero essere nascoste",
and, on the edit dialog, "anche qui è da migliorare". The design below was shown to them and
approved the same day ("perfetto").

## What is wrong today

- **A job has no name.** The row's heading is the task's `Kind`, so every scheduled job reads
  `agent_job` (`web/src/governance/SchedulerBoard.tsx`, `kindLabel`).
- **The two backups are listed.** `ListManageableTasks` keeps every kind of
  `IsUserManageableKind`, which includes `backup_postgres` and `backup_objects`
  (`internal/cron/store_manage.go`).
- **Schedules are raw.** The row shows `0 3 * * 0` and a UTC instant ending in `Z`, whatever the
  task's zone is.
- **The edit dialog names the database's fields:** "Payload", `stdout`, a bare cron expression.
- **An edit loses data.** `payloadForKind` (`SchedulerEditDialog.tsx`) rebuilds the payload as
  `{"goal": …}`, and the server stores what it receives. Changing only the hour of a job created
  with `keep_results: true` drops `keep_results`.
- **A task with `notify: none` opens with no route selected:** the select has no `none` option.

## What others do

Read in shallow clones, code not run.

| | LibreChat `0587a819` | Hermes `0f229601e3` | Aura takes |
|---|---|---|---|
| Name | required (`SchedulePanelEditor.tsx`, `register('name', { required })`) | falls back to the first 50 characters of the prompt (`cron/jobs.py`, `_normalize_job_record`) | a name the model writes, optional, with a readable fallback |
| Cadence in words | one sentence per preset; a cron is shown verbatim, because "a wrong summary … is worse" (`SidePanel/Schedules/cadence.ts`, `describeCadence`) | the stored expression | words for presets and for crons; the expression of a custom one is in the dialog |
| Editing the cadence | frequency, days, time; cron as one more frequency; a preview of the next runs | presets plus `custom`; an expression that fits no preset opens as `custom` (`app/cron/index.tsx`, `scheduleOptionForExpr`) | presets plus custom, and Hermes's rule for what fits |
| Saving | the whole form | only the fields the editor owns (`cronEditorUpdates`) | only the fields the dialog owns; the rest of the payload is kept |

**Ecosystem.** `gh search repos` for "react cron editor shadcn", "cron schedule picker react" and
"react cron builder" returned one library with users, `one-more/react-cron-builder` (MIT, 47
stars, last push 2024-08-27). It is left: unmaintained, and it brings its own controls. Aura
already ships `cronstrue`, which the consent card uses (`web/src/approvals/cadence.ts`).

## Decisions

1. **The name lives in the payload, as `title`.** The `task` tool asks for it when it schedules a
   reminder or an `agent_job`: a few words, in the operator's language.
   - No migration: the payload is already free-form JSON, and both handlers ignore unknown keys.
   - The consent digest covers the call's arguments, so the title the operator accepts is the one
     stored.
   - A task without one shows its kind in words: "Attività di Aura", "Promemoria", "Messaggio".
2. **The board lists only what the operator may cancel** (`IsCancellableKind`). The backups keep
   running and stay protected. This reverses the part of the 2026-10-05 decision that kept the
   database backup visible. The cockpit loses their "Run now" and "Edit"; `aura task run_now`
   still runs one.
3. **The row:** name, status, what the job does, then the cadence in words and the next run in the
   task's own zone. The status and the verbs sit under the text: beside it, they left the master
   panel about 20 px for the name (seen in the browser, with every test green).
   - The server refuses to run, pause or edit a message, so its row offers only Delete.
   - Every listed task is cancellable now, so the `Cancellable` field is gone from the API. The
     server still refuses to cancel a backup.
4. **The edit dialog:** name, what to do, when, where to answer. The time zone sits under
   "Advanced". A cron expression shows only for a custom cadence, beside "When".
   - "When" offers once, every day, weekdays, every week, every N minutes and custom.
   - An interval nobody changed keeps its next run: the server counted it from the moment of the
     save, so a rename moved a daily job to another hour (found in review).
   - A cron is read as a preset only when it is exactly one. Anything else opens as custom,
     unchanged.
5. **An edit writes only its own fields.** The dialog starts from the stored payload and replaces
   `title` and `goal` or `text`.

## Acceptance (lab VM)

1. A job scheduled from the chat appears with a name in the operator's language.
2. The two backups are not on the board, and their next fire is unchanged in
   `aura.scheduler_tasks`.
3. Editing only the hour of a job with `keep_results: true` leaves `keep_results` and the title in
   the stored payload.
4. The operator looks at both screens, desktop and phone, and confirms them.

## Not in scope

The run-history panel, message tasks (they are never edited), and giving names to tasks that
already exist: the operator can type one in the dialog.
