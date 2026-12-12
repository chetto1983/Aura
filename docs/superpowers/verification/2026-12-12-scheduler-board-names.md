# Scheduler board names, live on the lab VM: 2026-12-12

**Question:** does a job scheduled from the chat reach the board with a readable name, and does
changing its hour leave the rest of it alone?

**Answer:** yes to both, and the operator accepted the result the same day.

## Stack

Lab VM, Aura at `c667d5a3f`, which contains the change (`f0e8af5d8`, `75f0366b0`, `2a63b77cf`).
Model route: the operator's, `claude-sonnet-5-5`. The screens were driven in a real Chromium,
signed in as the operator, at 1280×900 and 390×844.

## Measured

| Acceptance point | What was done | Result |
|---|---|---|
| 1. A name | Asked in chat for a weekly calendar summary, with `keep_results`, marked `[aura-misura]`. The request did not mention a name | `payload.title` = "Appuntamenti settimana dopo", shown as the row's heading |
| 2. No backups | Read the board, then the table | 5 rows, no backup. `backup_postgres` and `backup_objects` still active, with the same next fires before and after (00:00 and 00:30 UTC) |
| 3. Only the hour | In the edit dialog, 23:50 became 23:40, then Save | PATCH 200. Stored: cron `40 23 * * 0`, the same title, `keep_results` true, the goal's 349 characters unchanged |
| 4. The operator's look | Asked to look at the board on the PC and the phone | "va bene, chiudi il lavoro" |

- **The row reads:** "Ogni domenica alle 23:40 · prossima dom 13 dic, 23:40".
- **Phone:** the list and the dialog fit 390 px, and Save is reached by scrolling the dialog.

## Found by looking

1. **Before the release, with mocked data.** The four buttons beside the text cut the name to
   "R…", with every test green. Status and buttons now sit under the text.
2. **On the VM.** The operator's three mail watches had the same heading, with the account only on
   the second line. The heading now carries the account. This fix came after the run above, so its
   evidence is a unit test.

## Card approved by the agent

One, raised by this run: token `01a26ab6-84c4-7c7a-b8c0-99d804d80e7a`, an `agent_job` with no
destructive tool.

## Cleanup

The test job `01a26ab6-9e8c…` was cancelled from the board's own route before its first run
(0 runs), and the test conversation was deleted. The operator's tasks were read, not changed.

## What this does not prove

- **That a title is always written.** One request, one model.
- **The interval fix, live.** Keeping the next run of an unchanged interval is covered by a Go
  test. On the VM the only interval tasks are the operator's, and they were not edited.
- **The time field's format.** The test browser showed "11:40 PM"; it follows the browser's own
  locale.
