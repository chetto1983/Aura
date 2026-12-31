# Work in the background — Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** work that takes more than a few steps leaves the chat: Aura says so in one sentence, the person goes on talking, and the result arrives by itself, once, with its files.

**Architecture:** the queue, the workers, their steps and the follow-up answer exist (`internal/swarm`, `aura.ingestion_jobs`, `Server.ResumePendingSteer`). This plan changes what the person sees and when. One `swarm_spawn` call is one **job**, whatever its number of workers: a row in "Attività" and the words under Aura's figure, with nothing in the chat. A job's result is no longer pushed into an answer that is running: it waits, and wakes an answer of its own. Aura gets one small tool to stop and correct a job.

**Tech Stack:** Go (`internal/swarm`, `internal/agent`, `internal/activity`, `internal/agui`, `internal/steer`, `cmd/aura`), PostgreSQL, React 19, TanStack Query, vitest 5, Playwright.

**Spec:** `docs/superpowers/specs/2026-12-27-main-chat-and-call-design.md`, section 2 and acceptance 5, with the operator's correction of 2026-12-30: no line in the chat.

## Published after Task 2 (operator, 2026-12-30)

Tasks 1 and 2 are reviewed, checked live and published on their own, with Task 5's review, `prd.md` and landing. A week of
real use follows, with no new page. Tasks 3 and 4 are done after it, and only if they were missed in it.

## Global Constraints

- **Nothing of a job is written in the chat** but Aura's own sentences and, at the end, her answer with its files: no line, no card, no steps (operator, 2026-12-30: "facciamo come Muse, nessuna riga nella chat").
- **As plain as Muse:** a rule the spec does not name is not added; if one seems needed, it is reported.
- **What changes shows at once,** with no reload. **No technical id** is shown to a person: no worker id, no job id, no tool name.
- **No new kind of approval and no change to what the gate asks for.** What the person set to go by itself goes by itself for a worker too.
- **Migrations** are numbered at landing with `ls internal/db/migrations/ | tail -1`; one is expected, the `job` kind of `push_notices`. No new env var, no new dependency.
- **Sizes:** targets at least 44 px, text in `rem` classes that pass `readabilityTokens`, nothing cut at 320 px, light and dark.
- **Prompts and tool descriptions in English.** Files stay under 600 lines.
- **Tests:** Go in WSL, `go test -race -count=1 -run '<names>' ./<touched package>/`; web on Windows, vitest on the touched files, then `npm run typecheck`, `npm run lint`, `npm run deadcode`, `npm run build`. A changed test is named in the commit body with its reason.
- **Commits:** one per task, by pathspec, hooks on, no AI attribution. `internal/webui/dist` is rebuilt when the plan lands. Push once, at the end.
- **Models:** `opus` for Tasks 2, 3 and 4 and their reviews, and for the final review; `sonnet` for Task 1 and its review.
- **Copy:**

  | Where | Italian | English |
  |---|---|---|
  | under the figure, one job | the job's title | the job's title |
  | under the figure, more | `{{count}} lavori in corso` | `{{count}} jobs running` |
  | the row's and the sheet's state | `In corso`, `Aspetta una tua risposta`, `Fatto`, `Non riuscito`, `Fermato` | `Running`, `Waiting for your answer`, `Done`, `Failed`, `Stopped` |
  | the sheet, before the first step | `Non è ancora partito` | `Not started yet` |
  | the sheet, over each worker's steps when there are more | `Parte {{n}}` | `Part {{n}}` |
  | the sheet's button | `Ferma` | `Stop` |

## Review Focus

1. **The person is talking when the job ends, or has a card open for days:** their question gets its own answer, and the result's answer follows it. Never one inside the other, never two answers for one result. Task 2.
2. **Aura restarts while a job runs, or between its end and its answer:** the result arrives once after the restart, not zero times and not twice. Task 2.
3. **The model fails on the answer that brings the result:** the person still gets the result. Task 2.
4. **"Stop" said while the job is queued, waits for an answer, or ends at that very moment;** two jobs run and "fermalo" does not say which. Task 3.
5. **A job asked for on Telegram, and one whose chat is cleared or deleted meanwhile.** Tasks 2 and 3.

## Decisions taken while writing this plan

- **A job is one `swarm_spawn` call** (its `FanoutKey`). "Compare three suppliers" may send out three workers: the person asked for one thing and sees one row, as in Muse. Its follow-up answer is one too, when all its workers are done; it is so today (`WakeCompletedFanouts`).
- **The job has a title,** which the model writes in the person's language: a new required argument `title`, at most 60 characters. Without it, the first 60 characters of the first goal.
- **The row's state comes from the job's rows** in `aura.ingestion_jobs`: one `awaiting_input` is waiting; else one unfinished is running; else one `canceled` is stopped; else no `succeeded` is failed; else done. A stopped job never says "Fatto" (Muse's does).
- **An unfinished job stands under "Oggi"** even when it began yesterday.
- **The steps open as a scheduled task's sheet does,** on the phone and on a desktop, with one button. `WorkerPane`, `WorkerPicker`, `WorkerControls`, `WorkerActivityButton` and `SwarmReportTable` go away with their routes and tests: the row and the sheet replace them. The correction's text box goes too: it is said in the chat (spec 2.4).
- **A result is not a steer any more.** `DrainSteerRows` in a running answer leaves `delegation_result` rows alone; only the wake takes them, one job's at a time, under the conversation's lock. The wake already retries while the chat is busy.
- **The report is stored once,** as the input of the answer it wakes. The hidden assistant turn written today the moment a worker ends stands between a question and its answer, the fault already closed for scheduled results, and says the same thing twice to the model. It stays only for a job with no answer to wake (stopped).
- **Aura shows the files, not the worker.** What a worker delivers (`send_file`, a made image) is stored as today, once, and the job's report lists it by itself, `files: [{asset_id, filename}]`, not in the worker's words. `send_file` takes an `asset_id` too: it files that asset under this conversation and this call, with no second copy, so the card stands with her answer now and after a reload. A made image exists nowhere but in its asset, so a path is not enough. A file nobody shows is still in Documenti.
- **A result does not expire.** Its queue row was a courtesy copy and lives a day; now it is the only one until its answer is stored. A card left unanswered over a weekend holds the chat, and the result must be there after it.
- **A worker's question is asked by its card alone.** Today it is also written in the chat as a "Worker asks" turn and steered into the running answer (`Deliver`): both go away. Task 2 checks first that the card reaches the cockpit and Telegram without them.
- **A worker that needs a send, a delete or an unsubscribe** writes the whole call in its report; Aura makes it, with today's card. Only the refusal's words and the worker's brief change.
- **A job has its own limits,** a multiple of an answer's two settings, for each worker. The multiple comes out of Task 1's measurement: the smallest whole number that lets the measured job end with a third to spare, and never more than 4 (100 steps and 20 minutes with the default settings).
- **The figure and the panel read one thing:** `GET /api/activity`, asked every 10 s while the page is visible, by whichever of the two is on it, and at once when an answer that sent out or stopped a job ends. So a job started on another device shows within 10 s.
- **`swarm_control` is always loaded** and small: a deferred tool was not found by the model when `swarm_spawn` was one (lab VM, 2026-12-18).
- **The phone is told when a job ends** (operator, 2026-12-30: "guarda, Muse manda una notifica push"), as a scheduled task's end is: the person's channel, the quiet hours, nothing while the cockpit is in use; a tap opens the chat. `internal/push` holds it: a kind `job` beside `run`, queued when the job's answer is stored, or when the job fails with no answer. Task 2.
- **Measured before the first task** (lab VM, 2026-12-30, prd.md §15): a worker's first limit is the model's window, then the silence clock, never its steps or its time. Both are corrected, with the operation of the wake. The multiple of a job's own limits waits for a run that ends.
- **LibreChat, Hermes, OpenBot on a long run:** LibreChat (1587bdc62, `@librechat/agents` 4.2.45) prunes old results before each model call and corrects its estimate by the provider's count; Hermes (3cba08c7ee) leaves a stub and the text on file, compacts at 75% and does not retry an overflow; OpenBot (7fce7ae) leaves it to its engine, past 150,000 tokens.

## File structure

- New, Go: `internal/activity/jobs.go`, `internal/agent/tools/swarm_control.go`, `internal/agui/job_control.go` (stop and correct, used by the route and by the tool), `cmd/aura/swarm_control_adapter.go`.
- Changed, Go: `internal/agent/tools/{swarm_spawn,send_file}.go`, `internal/assets` (move a delivery to a call), `internal/agent/{prompt,research_note,llm_agent_steer}.go`, `internal/swarm/{brief,delegation_enqueue,delegation_delivery,delegation_wake,delegation_terminal,delegation_cancel,delegation_run}.go`, `internal/db/queries/{steer_queue,ingestion_jobs}.sql`, `internal/steer/postgres*.go`, `internal/runner/runner_steer_pending.go`, `internal/agui/{activity_api,server_coordinator_wake}.go`, `internal/activity/reader.go`, `internal/gateway/decide.go`, `cmd/aura/{main,serve,serve_delegation}.go`.
- New, web: `web/src/activity/{JobSheet,JobSteps}.tsx`, `web/src/activity/jobWords.ts`.
- Changed, web: `web/src/activity/{activityApi.ts,ActivityPanel.tsx,useActivity.ts}`, `web/src/chat/presence/AgentPresence.tsx`, `web/src/chat/displays/DisplayRouter.tsx`, the i18n files.
- Removed, web: the five components named above, with what only they used.

---

### Task 1: The job leaves the chat and stands in "Attività"

**Interfaces:**
- Produces: `swarm_spawn{title string, goals []string, context? string}`; its result adds `job` (the fan-out key) beside `workers`. `DelegationPayload.Title string` (`json:"title"`).
- Produces: `activity.Row{Kind: "job", ID: <fan-out key>, Title, Status: "running"|"waiting"|"done"|"failed"|"stopped", At: <created>, ConversationID, Children []string}`; on the wire `children`.
- Produces: `openJob(row)` from `web/src/activity`, the sheet's opener.

- [x] **Step 1 (done 2026-12-30, prd.md §15: no run ended; what stopped them is corrected): Measure today, on the lab VM, before any code.** In the main chat, `[aura-misura]`: "Confronta tre mini PC per un server di casa e fammi un foglio di calcolo", with the words "in sottofondo". Record in the verification file: does she send it out, the steps and seconds the worker used, how it ended, what the chat showed, where the file went. If the worker ended on its limit, say at which.
- [ ] **Step 2: Failing tests.** `TestSwarmSpawnTitle` (stored in the payload; missing → first 60 runes of the first goal); `TestJobRows` in `internal/activity` for each state of the table above, three workers → one row, a job of yesterday still running → today; `TestActivityJobsAreTheCallersOwn` (db_integration): another identity's job is not there; `ActivityPanel.jobs.test.tsx`: title, state, hour, no id in the text; `AgentPresence`: one job → its title, two → the count, an answer running or a card waiting keeps today's words.
- [ ] **Step 3: Implement.** The query selects the payload's named fields, never the whole payload (it can hold a whole history). `useActivity` as decided above, also with the panel closed.
- [ ] **Step 4: The sheet.** `JobSheet` follows `ScheduledTaskSheet`: title, state, since when, the steps from today's transcript stream in the plain words of the chat's own steps (`WorkLine`), newest in view. It opens for a job of any chat of the caller. `Ferma` calls today's cancel for each worker until Task 3.
- [ ] **Step 5: Remove** the spawn card and the four worker components. An old chat with a card in it still opens, and shows its steps line.
- [ ] **Step 6: Tests green, commit, lab VM:** the same request. The chat has her sentence only; the row and the words under the figure appear when her sentence ends, and within 10 s on the other device, with no reload; the sheet's steps move; the phone at 320 px and a desktop, light and dark. **Stop and evaluate with the operator.**

### Task 2: The result waits its turn, and comes once with its files

**Interfaces:**
- Consumes: Task 1's `job` key.
- Produces: `PreparePendingSteer(ctx, convID, fanoutKey string)`, `ResumePendingSteer(ctx, owner, conv, fanoutKey string) (bool, error)`.

- [ ] **Step 1: Failing tests,** on Postgres where a queue or a lock is involved:
  - `TestRunningAnswerLeavesAJobsResult`: an answer in progress drains the person's steer and not the result; the wake then starts one answer.
  - `TestTwoJobsTwoAnswers`: job A complete and B with one worker done: the wake consumes A's reports only.
  - `TestResultSurvivesARestart`: restart after the worker's end and before the wake; restart after the drain and before the answer is stored: one answer each time.
  - `TestResultWhenTheModelFails`: the wake's answer ends in an error before any text → the report's summary is written as Aura's message.
  - `TestTelegramJobAnswersOnTelegram`: the wake's answer reaches the chat's channel once, and the undrained notice is not sent for it.
  - `TestResultOutlivesAWaitingCard`: a card open for three days in the chat; answered, the result arrives.
  - `TestJobFilesReachTheAnswer`: a sheet sent and an image made by a worker are in the report with their ids; `send_file{asset_id}` gives each a card in the chat, live and after a reload, with one row in the library; another person's asset is refused.
  - `TestAFinishedJobTellsThePhone`: once, on the person's channel; not while the cockpit is in use; a finished one waits for the end of the quiet hours; its tap opens the chat.
  - `TestWorkerQuestionIsOnlyItsCard`: no turn and no steer; the card is there, on Telegram too, and its answer resumes the worker.
- [ ] **Step 2: Read before changing** what `leftoverTurnInput` stores of a drained message (`internal/runner`). If a reload does not give the model the same report, the report stays an assistant turn, written under the wake's lock just before the answer, and the ledger says so.
- [ ] **Step 3: Implement** the queue's filter, the wake by job, the one record, the failure's fallback, Telegram's delivery, the files in the report, `send_file{asset_id}`, the question by its card alone.
- [ ] **Step 4: The page.** The wake's answer shows as it is written, by the live run a page already attaches to; when a run the page did not start ends, the chat is read again once, with the ids it has, so that another device's message is there too. `useWorkerReportRefresh` goes away if nothing else needs it.
- [ ] **Step 5: Tests green, commit, lab VM:** the request of Task 1, and "Quanto fa 17 per 23?" while it runs, then a long question sent just before the job ends. One answer each, in order; the sheet opens from its card; the same from Telegram; `aura` restarted while a job runs. **Stop and evaluate.**

### Task 3: "Fermalo", and a correction

**Interfaces:**
- Produces: `swarm_control{action: "stop"|"correct", job? string, text? string}`; `Server.StopJob(ctx, owner, conv, job string) (JobControlResult, error)` and `Server.CorrectJob(ctx, owner, conv, job, text string) (JobControlResult, error)`, the first behind `POST /api/conversations/{conv}/jobs/{job}/stop` too. The three `/swarm/{child}/…` control routes go away.

- [ ] **Step 1: Failing tests.** Stop of a job that is queued, running, waiting for an answer (its card closes too), and already ended (says so, changes nothing); three workers, one done: the other two stop. No `job` and one unfinished in the chat → that one; two → no change, and both titles come back. A correction reaches every running worker at its next step; on a queued job or an ended one the answer says to stop it, or to start a new one. Another person's job, or one of another chat: not found. A stop racing the job's end: one of the two outcomes, never an answer after "Fermato".
- [ ] **Step 2: Implement.** A stopped job wakes no answer: its hidden record is written under the lock, so that the model knows. Deleting a chat stops its unfinished jobs; `/clear` does not.
- [ ] **Step 3: The tool's description,** always loaded, under 200 tokens: `Stop or correct a job you sent out with swarm_spawn in this conversation. Use it when the user says to stop it, or changes what they asked for while it runs. Leave job out when only one is running.` It is not gated: a stop can be undone by asking again.
- [ ] **Step 4: Tests green, commit, lab VM:** "aggiungi anche la rumorosità, e solo sotto i 400 euro" while it runs, seen in the steps and in the result; "fermalo": one sentence, the row says `Fermato`, and later only one answer with the parts that had finished, if any (2026-12-31); `Ferma` from the sheet, on the phone. **Stop and evaluate.**

### Task 4: What goes out, how long it may take, and what still asks

- [ ] **Step 1: Failing tests.** the job's limits, with the multiple Task 1 measured; the refusal a worker reads for a gated call names the way out; the prompt's and the description's sentences.
- [ ] **Step 2: The instruction** (`<delegation>` in `prompt.go`; `research_note.go` and `swarm_spawn`'s description say the same):

  > Work that takes more than a few steps goes out through swarm_spawn, sequential work included: one goal for one job, several only when the parts are independent. Tell the user in one sentence what you are doing, then end the turn: they go on talking to you, and the result comes back to you by itself. Answer yourself what a few quick calls settle. When the result arrives, answer with it, and deliver every file it names with send_file.

- [ ] **Step 3: The gated call.** The worker's brief: `You cannot send, delete or unsubscribe unless the user already allowed that tool. When the goal needs such a call, do not try it: write it in your report, complete with every argument, and the parent makes it.` The gateway's reason for a worker says the same in one line.
- [ ] **Step 4: Measure on the lab VM,** in the operator's main chat, `[aura-misura]`: six requests that should go out (a comparison with a sheet, a summary of a long document, a report from the mail of a week, a page with sources, a file converted and corrected, a table computed from an attachment) and six that should not (a sum, today's calendar, one mail read, a reminder, a fact from memory, a rewrite of three lines). Record each one's choice, seconds and steps. Fewer than ten right: the words are changed and all twelve run again, three times at most.
- [ ] **Step 5: A job that ends in a mail:** one card, in the chat, with the whole text; declined, nothing is sent and nothing asks again. The operator's "sempre" tools still go by themselves. Commit. **Stop and evaluate.**

### Task 5: Acceptance and closing

- [ ] **Step 1: Final whole-branch review** (`opus`), one fix wave.
- [ ] **Step 2: Acceptance 5, 7 and 8 of the spec** on the lab VM and the Android phone, by the operator's signed-in Chrome, with the figures of Tasks 1 and 4, in `docs/superpowers/verification/2026-12-30-background-work.md`. The second person is checked on a local Aura, never on the lab VM.
- [ ] **Step 3: `prd.md`** §4 or §15 (background delegation), §12 (the cockpit) and §7 (the main chat), each with its date, its figures and what they do not prove; the sentences this plan overtakes are corrected.
- [ ] **Step 4: Land:** rebase, `npm run build`, the calm-prism pictures, push, CI green on the pushed SHA. The roadmap loses this plan's row in the closing commit.
