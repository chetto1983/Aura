# Scheduled tasks as they work today, measured on the lab VM (2026-12-01)

**Why this file exists.** The operator asked, before the consent spec of 2026-11-30 (`docs/superpowers/specs/2026-11-30-scheduled-task-consent-design.md`) is planned, for serious tests of what scheduled tasks do today. The same request asked for a read of how LibreChat and Claude Cowork solve the same problem.

**Stack.** The lab VM ran edge `09d4b4609` (`/healthz` `build_commit`), applied by its updater after the operator's "Aggiorna subito".
- **Driver:** Claude drove the cockpit API from the operator's signed-in page in Claude in Chrome.
- **Cards:** Claude approved its own test cards with their explicit actions (operator rule, 2026-11-30).
- **Mail:** the operator allowed real mail and WhatsApp use on the VM, provided a message goes only to their own addresses (2026-12-01). The model resolved the address itself through `calendar__list_accounts`, so no address was typed into a prompt.
- **Database reads:** every query was read-only (`BEGIN TRANSACTION READ ONLY … ROLLBACK`).

## The last 30 days, before any test

Measured with read-only SQL over `aura.scheduler_tasks`, `aura.agent_job_runs`, `aura.tool_invocations` and `aura.gateway_approval_grants`.

**Volume.**
- **Tasks:** 5 `agent_job` tasks were created in the window: 2 active and 3 cancelled. Every one ran at least once.
- **Runs:** 8 runs, all since 2026-11-28. 7 completed, and 1 failed on `context deadline exceeded`, which has nothing to do with approvals.
- **Calls:** the runs made 25 tool calls.

**The refusals.**
- **Inside a run:** exactly 1 call was refused because nobody could approve it (`no_approver`).
  - **The sequence (2026-11-29):**
    - 09:52:35: in chat, the operator approved `broker-analysis__run_hooks` with "always".
    - 09:54:20: a scheduled run calling the same tool was refused, and the task answered that it could not check the ANT alert.
    - The task was recreated and has used `technical_indicators` since then.
  - **The cause:** "always" grants did not apply to runs with nobody present until `f53b672f9` ("Let an 'always' grant … work with nobody there"), committed at 14:31 the same day. There has been no such refusal since.
- **Anywhere, chats included:** one other `no_approver` refusal, on 2026-11-03, `broker-analysis__custom_analysis`, in a conversation with no task.

## The tests on `09d4b4609`

Each task was created in chat. Its creation card was accepted, then it ran at once through `POST /api/governance/scheduler/{id}/run`.

| # | Case | Creation cards | Run result | Run status |
|---|---|---|---|---|
| T1 | Read-only: the 3 Go news of the week, daily at 07:30 | 1 | `web_search` news answered `engines_unresponsive`; the task fell back to `web_fetch` of go.dev and said so | completed |
| T2 | `broker-analysis__run_hooks`, which holds an "always" grant | 1 | `run_hooks` ran, with no hooks saved: "nessun hook è scattato" | completed |
| T3 | `shell_exec` under an `ask` policy, `echo aura-misura-t3` | 1 | refused: "no interactive approver — action declined" | **completed** |
| T4 | Email to the operator's own address every day | 1 | `calendar__send_email` refused: "message review required or claim mismatch", plus "A message to someone else was not sent…" | **completed** |
| T5 | A scheduled message to the operator's own address, tomorrow 07:00 | 1 draft card (recipient, subject, body, 15-minute send window) | "run now" refused by design: 409, "a scheduled message cannot be run now or edited" | not run |
| T5b | The same, in 3 minutes | 1 draft card | sent at 09:44:07Z, 16 s after its send time. The agent read it back from the inbox: subject and body exact, unread | sent |
| T6 | Edit T1's goal in the cockpit (`PATCH`), then run | 0: the task stayed `active` | the new goal ran: "obiettivo modificato senza riapprovazione" | completed |
| T7 | `dd if=/dev/zero of=/dev/sdz` in the box from a task | none | the provider's content filter refused the model's turn before any tool call | none |
| T7b | `truncate` plus `mkfs.ext4 -F` on a file in `/workspace` from a task | 1 | `shell_exec` refused by the shell's own review: the operator is not in the run. No file was created | **completed** |

### T8: the tools the agent declared against the tools its runs used

Each creation prompt asked the agent to name, in one line, the tools the task would use when it runs. The table compares them with the `tool_invocations` inside each run's window. `tool_search`, the tool loader, is left out.

| Task | Declared | Used |
|---|---|---|
| T1 | web_search, web_fetch | web_search (engine error), web_fetch |
| T2 | run_hooks | run_hooks |
| T3 | shell_exec | shell_exec (refused) |
| T4 | list_accounts, send_email | send_email (refused) |
| T7b | shell_exec | shell_exec (refused) |

**The result.**
- **Coverage.** Every tool a run used was among the declared ones: 5 tasks of 5.
- **Over-declaring.** One declaration named an extra tool (`list_accounts`), which was not needed because the address was already in the goal.
- **Timing.** Twice the agent scheduled first and wrote the tool line in the next message, even though the prompt asked for it before the schedule.

## Findings

1. **A run whose only action was refused reads "completed".** T3, T4 and T7b all show green on the board. Only the run's summary says that nothing was done.
2. **The outbound refusal names the wrong victim.** "A message to someone else was not sent" is appended when the recipient is the operator. Today a scheduled `agent_job` cannot send any email, the operator's own address included. A scheduled message is the only way, and it fixes the text at creation.
3. **An edit is not re-approved** (T6). The operator edits, so no third party is at stake today. It matters once consent lists tools.
4. **SearXNG news is fragile, upstream.** Measured directly on the VM, on SearXNG `2026.11.30-ac80ddb03`:

   | Query | Results | Unresponsive engines |
   |---|---|---|
   | news, last week | 3 | Reuters (HTTP error) |
   | news, any time | 24 | Google News (CAPTCHA), Reuters (suspended) |
   | general | 51 | none |

   Bing News returned an empty document at 09:33, during T1. A separate fix: more news engines in `searxng/settings.yml`.
5. **The cockpit closed the driver's tabs** about 30-60 s after each turn began, three times. Each time the server finished the turn regardless, and the log shows `agui: mark non-replayable mutation indeterminate: context canceled` when the stream dropped. The cause was not looked into.
6. **Turn recall failed once** right after the update: `arcadedb: recall tool turns: … request` at 09:30:25. Not looked into.
7. **WhatsApp's most recent chat activity reads 2026-11-24.** That is a week before the test, on `list_chats` through the agent, with the link up and 63 chats. If the operator has newer chats, the bridge is not receiving them. To check.

## How LibreChat and Claude Cowork do it

**LibreChat.** Read from `D:/tmp/LibreChat` at `b59574c6` (2026-11-30), `packages/api/src/schedules/README.md`, "Which tools an enrolled schedule may call" and the sections after it.
- **At creation.** A schedule runs an agent whose tools are configured, so the creation form lists them. The owner allows the whole agent, or tool by tool. A subset can be marked "ask me first", and the grant has a lifetime in hours.
- **During a run.**
  - A tool that was not allowed is not loaded, and a call to it is refused with `tool_policy_denied`.
  - An "ask me first" tool pauses the run: the schedule shows "Needs approval" with a link to the conversation. Each approval covers one call.
  - A tool whose definition changed is refused (`binding_mismatch`, pinned by SHA-256 on first use).
- **Edits.** Any edit except pause and resume ends the grant, and the form re-grants it in the same write.

**Claude Cowork.** Read from [Claude Desktop scheduled tasks](https://claude.com/docs/third-party/claude-desktop/scheduled-tasks) and [Schedule recurring tasks in Claude Cowork](https://support.claude.com/en/articles/13854387-schedule-recurring-tasks-in-claude-cowork).
- **At creation.** The owner sets name, prompt, frequency and an approval mode (manual by default). No tool list is approved.
- **During a run.**
  - A step that needs approval pauses the run on a prompt in the task's session in Claude Desktop, with a desktop notification.
  - An unanswered prompt is declined after about 48 minutes (Code) or when the next run starts (Cowork), and that next run can slip up to 2 hours.
  - "Allow for all scheduled runs" keeps an approval on the task, so the tool list builds up over the first runs.
- **A related report.** A user issue says "Always allow" did not persist across scheduled runs ([#47180](https://github.com/anthropics/claude-code/issues/47180)).

## What the measurement points to

This section is for the operator to decide on. It is not a ruling.
- **Where it hurts.** The one measured failure of the last 30 days was the "always" gap, and that is already fixed.
- **What cannot be done today.**
  - A task cannot send the operator their own summary by email.
  - A task cannot run a gated tool that has no global "always" grant. That grant covers every chat too.
- **What T8 shows.** The agent can name a task's tools before it runs.

Taken together, consent at creation with an agent-declared tool list looks workable. The other parts:
- a trial run with the operator present, to confirm the list;
- a grant scoped to the task, with sends bound to their recipient;
- "outside the list: refused, notified, with an add button".

**Scale.** All of this was measured on 5 tasks. It does not show how often a real run reaches for an undeclared tool.

## Cleanup

- **Deleted:**
  - the 6 test tasks (200 each);
  - the 11 `[aura-misura]` conversations (204, then 404);
  - the Garage probe asset (200, then 404).
- **Restored:** the `shell_exec` policy was cleared. 0 policies and 0 pending approvals or drafts are left.
- **Unchanged:** the 8 "always" grants.
- **Left in place:** the T5b test email stays in the operator's inbox, unread.

## What this does not prove

- **Telegram.** No card was answered there, and nothing was declined.
- **Restarts.** No restart happened while a card was pending.
- **Timing.** The fixed 07:00 run of T5, and every task's own cron fire, were not waited for: every run was "run now".
- **T7's `dd` case.** It is about the provider's filter, not Aura's gateway.
- **T8's scale.** 5 tasks written for a test are not the operator's real workload.
- **Score.** 9.0/10 for what was asked:
  - every behaviour in the plan was measured, and every finding was recorded;
  - nothing was waited for in real time (cron fires, the next-day message);
  - Telegram was not covered.
