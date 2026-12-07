# Agent-job consent cleanup: the E2E record of plan 2 (2026-12-03)

**What is tested:** the tasks of `docs/superpowers/plans/2026-12-03-agent-job-consent-cleanup.md`, against spec `2026-12-01-scheduled-task-trial-consent-design.md`.
- **Order:** one section per task, written after that task's E2E on the lab VM. The plan stops after each one for the operator's review.

**How:**
- **Driver:** Claude, from the operator's signed-in cockpit in Claude in Chrome and over SSH by key.
- **Database:** every read ran `BEGIN TRANSACTION READ ONLY … ROLLBACK`; `/opt/aura/.env` was not read.
- **Seed:** the operator allowed one `[aura-misura]` seed for Task 1, to be removed afterwards.

## Task 1: the upgrade notice and the stale creation pauses (`f4c497105`..`4ad9b0a41`)

**Before.** Read-only on build `7fe89e812`:
- 0 owed notices. Both agent_jobs 0166 paused had since been cancelled.
- 0 open `scheduled_task_approval` pauses (14 closed).

So the real data could not show a notice, and the seed stood in for one.

**The seed** (15:12:40 UTC):
- task `22364d86-…`: agent_job, `paused`/`consent`, route `telegram`, no origin conversation, no named recipients, goal `[aura-misura] prova avviso di aggiornamento`;
- its `upgraded_paused` event, source `migration`.

| Step | What happened |
|---|---|
| The update to `4ad9b0a41` | An admin applied it at 15:11:00 (updater: "an admin asked for it"). aura started at 15:13:34, after the seed. |
| The notice | 15:13:49 `aura serve: consent upgrade: told the operator about paused tasks count=1`. One `upgrade_notified` event (source `upgrade`, actor `aura`) at 15:13:49.589. No `recorded without reaching every account` warning in the log. |
| A second start | Claude pressed "Aggiorna subito" for `e47b99234` at about 15:21. `/healthz` reported `build_commit e47b99234d38…` and aura was healthy. The task still had exactly 1 `upgrade_notified` event, and the log had no new consent-upgrade line. |
| The phone | The operator confirmed the notice arrived on Telegram ("arrivato su telegram"). |
| Cleanup | The task was set `cancelled` by exact id. Its two events stay, because the consent log's append-only trigger refuses a DELETE, cascade included. This follows the earlier `[aura-misura]` tasks, which were cancelled, not deleted. |

**The same update carried the aura.service retry** (`9d5a6d705`, prd.md §17, 2026-12-03). After the apply, the VM's `/etc/systemd/system/aura.service` carries `Restart=on-failure` and `RestartSec=30`. `systemctl show` reports `Restart=on-failure RestartUSec=30s ActiveState=active`, so the updater installed and reloaded the unit with no hand on the host.

**Not shown:**
- **The stale-pause close, live.** The VM had no open `scheduled_task_approval` pause. Only the integration test `TestTheStaleCreationPauseIsClosedWithItsReason` on the real runner shows it.
- **The retry path.** No push failed. A transient failure retried a minute apart, and a partial or permanent one settled, are shown only by the unit tests (`TestAPartlyDeliveredUpgradeNoticeIsNotResent`).
- **The conversation copy.** The seed had no origin conversation, so no copy was written.
- **Quiet hours** (review minor m10). The notice does not honour them, because there is no queue to defer into. The variable is empty by default. Its value on the VM was not read, because it lives in `.env`.
- **A retry of a failed aura.service start.** Nothing failed to start during this run.

## Task 2: the CLI refuses agent_job, and the approve verb goes (`b7ecdb69f`, `27121d86e`)

**The stack.**
- **The update.** Claude pressed "Aggiorna subito" for `27121d86e` on 2026-12-04 at about 07:39 UTC. `/healthz` reported `build_commit 27121d86ea63…`. The payload changed, so the updater restarted the stack, including Gofer on `0.25.0-aura.3`, a peer's pin. aura was healthy, and `aura.service` still carried `Restart=on-failure`.
- **Before.** 52 rows in `aura.scheduler_tasks`, the newest from 2026-12-03 15:12 UTC. No row was `pending_approval`, so the review's case of an old CLI-gated agent_job does not exist on this box.

**The CLI** (`docker exec aura aura …`):

| Command | Output | Exit |
|---|---|---|
| `task schedule --kind agent_job --every 60 --args '{"goal":"[aura-misura] T2 refusal"}'` | `aura task schedule: kind=agent_job is scheduled from a conversation, where the operator approves its card` | 64 |
| `--kind agent_job … --max-steps 5` | `flag provided but not defined: -max-steps` and the usage text; `-kind` lists `reminder\|backup_postgres` | 2 |
| `--kind AGENT_JOB` (upper case) | Stops at the `--notify` check. With `--notify none` it stops at identity resolution: more than one operator is enrolled, exit 71. A row would not have been written either way, because `scheduler_tasks_kind_check` (0155) is case-sensitive. | 64 / 71 |
| `task approve 0000…` | `aura task: unknown subcommand "approve"` and the usage text without `approve` | 64 |

After the four commands the table still held 52 rows, with 0 whose goal starts with `[aura-misura] T2`.

**The board.**
- **The first ask.** In a new cockpit conversation, as the operator, Claude asked for an `[aura-misura]` mail to the operator's own address, scheduled for tomorrow at 10:00.
- **Aura proposed an agent_job instead.** It came with its consent card: one run on 05/12 10:00 Europe/Rome, `calendar__send_email`, the operator's own recipient. The reason is a fixed message (`kind=message`) can be scheduled at most 23 h 45 min ahead, and that send was about 25 h away. Claude declined that card (its own). Aura then said nothing had been scheduled and explained why.
- **The message.** Asked again for a fixed message today at 18:00, Aura parked a message-draft review card ("Parte alle 4 dic 2026, 18:00"). The row `01a24003-…` was `kind=message`, `pending_approval`, `run_at 17:00 UTC`.
- **What the board showed.** Under Governance → Pianificazione, the row showed the "IN ATTESA DI APPROVAZIONE" badge with only Modifica and Elimina, and **no Approve button**, on the row and in its detail.
- **The run history.** It first answered 404, but the operator's cockpit session had expired in the same minutes (`/login?expired=1`): an authenticated fetch answered `unauthorized` too. After the operator signed in again, the same `/runs` call answered 200.
- **Cleanup.** Claude cancelled the task from the board ("Annulla attività"). The row is `cancelled` and its draft `2b6f3b37-…` became `declined` by itself, with nothing sent. The table holds 53 rows: the 52 from before plus this cancelled message.

**Not shown:**
- **The cause of the session expiry is a test-harness collision, not a server bug.** A peer session drove the same Chrome profile. At about 07:45:20 UTC it signed in as a test identity, which overwrote the per-origin session cookie this tab used; from then on this tab spoke as the test identity, which explains the `/runs` 404. At about 07:46 that identity changed its password, and `DeleteAllByUserID` (`cmd/aura/serve_password_write.go:99`), scoped to that identity, ended its sessions along with the shared cookie. The operator's own sessions stayed intact in `authula.sessions`. The board check was redone as the operator after a new sign-in. This account comes from the peer's log and database reading; this run did not repeat it.
- **An old cockpit build calling the removed `/approve` route.** It is shown only by `TestSchedulerWriteRoutesReachTheHandler`, which asserts a 404/405 that never reaches the handler.

## Task 3: the agent_job creation card no longer exists (`f71716a16`, `43a9c0b4c`)

**The stack.**
- **The push.** It went out together with a peer's CI fix `72afce3ca`, which sits between the two Task 3 commits. Every pre-push gate was green, and "Publish Aura edge image" was green on `43a9c0b4c`.
- **The update.** Claude pressed "Aggiorna subito" on 2026-12-04 at about 08:51 UTC. `/healthz` reported `build_commit 43a9c0b4cb1d…`. The updater ended with "the appliance is healthy", and `aura.service` still carried `Restart=on-failure`.
- **Before** (read-only): 52 rows in `aura.scheduler_tasks`, and 0 non-message rows `pending_approval`. That 0 is the review's m3 count: nothing is left for the reminder ensurer, which Task 4 deletes, to answer with the upgrade text.

**The message.**
- **The ask.** In a new cockpit conversation, Claude asked as the operator for an `[aura-misura]` mail to the operator's own address, today at 10:15 Europe/Rome.
- **The account.** Aura asked with an `ask_user` choice which of the three accounts to send from. Claude picked the personal one.
- **The draft card.** Aura parked a draft-review card with the operator's own address in To, `[aura-misura] T3 messaggio programmato` as subject and body, and "Parte alle 4 dic 2026, 10:15". Claude approved it with "Approva per quell'ora".
- **The task.** Task `01a24044-…`: `kind=message`, `active`, `run_at 09:15 UTC`. Its draft was `approved`.
- **The send.** At 09:15:03 UTC the draft became `sent`. The one-shot task row was removed after the send. The operator confirmed that the mail arrived ("è arrivata la mail").

**The agent_job.**
- **The ask.** In the same conversation, Claude asked for an `[aura-misura]` agent_job: tomorrow at 18:00, once, count the scheduler's tasks and write the summary in the chat, sending and deleting nothing.
- **The consent card.** It rendered as a card, not raw text: goal, cadence "una volta", first run 05/12 18:00 (Europe/Rome), and "Le sue esecuzioni non usano azioni distruttive". Claude approved it with "Approva una volta" and then "Approva".
- **The task.** The task row was created: `01a24045-…`, `kind=agent_job`, `active`, `run_at 2026-12-05 17:00 UTC`. With no destructive subject declared, it has no `scheduler_task_consents` rows. The table held 54 rows at that point.

**Cleanup.**
- **How.** The agent_job was cancelled with `docker exec aura aura task cancel 01a24045-…` (exit 0) rather than from the board. The cockpit tab had turned into Chrome's "Errore di privacy" page after the update restarted the edge, and that warning was left to the operator.
- **After.** 53 rows: the 52 from before plus this cancelled agent_job.
- **The logs.** In the 30 minutes covering the run, aura logged no warning or error from the scheduler, the drafts, the consent or the approvals. The 25 WARN lines are unrelated:
  - the boot-time readiness probes;
  - the `mail` MCP OAuth refresh, with `mail` off;
  - Telegram `getUpdates` EOF;
  - retention disk pressure at 80%;
  - the OpenRouter reconcile finding two keys named `aura-services`;
  - a peer's test-identity session.

**Not shown:**
- **A stale creation card accepted live.** No open `scheduled_task_approval` pause exists on this box. `TestAStaleCreationCardCreatesNothing` (runner, `db_integration`, on `aura_cov`) shows it: an accept, a decline, a typed reply and two racing accepts each close the pause with the English upgrade text, and none of them creates a task or a consent row.
- **The message outcome on Telegram.** Aura said the outcome would arrive on Telegram. This run did not check the phone.

## Task 4: the reminder sweep, its push and `approval_reminded_at` go (`41052c149`, `d2f7e89e2`, `3beab3377`, `0ea96d2a9`, `37f91a227`)

**The stack.**
- **The push.** `43a9c0b4c..d62d10c25`, with every pre-push gate green, carried Task 4. It also carried three other things:
  - `3beab3377`, which repairs the mutation gate Task 3 broke by emptying `task_approval.go`;
  - the conversation-search side job `4eb679d32`;
  - four commits of a peer session.
- **The edge image.** "Publish Aura edge image" was green on `4eb679d32`.
- **The update.** Claude pressed "Aggiorna subito" at 10:59 UTC, and the updater logged "the appliance is healthy" at 11:03. `/healthz` reported `build_commit 4eb679d32e1d…`.
- **Before** (read-only, on `43a9c0b4c`): the column `scheduler_tasks.approval_reminded_at` existed, and there were 0 open pauses.

**The removal, read on the box:**

| Check | Result |
|---|---|
| `information_schema.columns` for `scheduler_tasks.approval_reminded_at` | 0 rows (1 before the update) |
| `public.schema_migrations` | `171`, `dirty=f` |
| `AURA_SCHEDULER_APPROVAL_*` names in the `aura` container's environment | 0. Names only were counted; values were not printed. `docker compose config` needs `/opt/aura`, which this run cannot read. |

**Scheduled messages after the deletion.** Claude drove two `[aura-misura]` asks as the operator, from the personal account to its own address, each in a new cockpit conversation.

| Message | What happened |
|---|---|
| Left unreviewed, 12:12 Europe/Rome | The draft card appeared and was not answered. At 11:12:29 UTC the draft became `expired`, the task row was gone, and the open pause was closed (0 open). The operator received the lapse notice on Telegram ("mi è arrivato il messaggio di telegram"). |
| Approved, 12:20 Europe/Rome | The draft fields were right, and Claude pressed "Approva per quell'ora". At 11:20:30 UTC the draft became `sent`. The operator confirmed the mail arrived ("mail arrivata"). |

`aura.scheduler_tasks` held 52 rows before and after.
- **Scheduler log.** Between the update and the two settles, aura logged no warning from the scheduler, the drafts, the lapse or the approvals. The 11 WARN lines are these:
  - two boot readiness probes;
  - the memory sidecar's MCP session closing at boot, the late-sidecar case the parked design `2026-12-03-self-healing-stack-and-k3s-design.md` records;
  - retention disk pressure at 80-82%;
  - the OpenRouter reconcile finding two keys named `aura-services`;
  - the metrics listener notice;
  - a peer session's test-identity sign-in.
- **The peer session's run.** It enabled `mail` for a few minutes at 11:11 UTC for its own check. It neither restarted aura nor applied an update.

**The conversation search (side job, `4eb679d32`).**
- **The ask.** In the same cockpit, the sidebar search for `T3 messaggio programmato` filtered the conversation list itself.
- **The results.** They showed normal rows, each with its matched snippet under the title.
- **The delete.** On the Task 3 test conversation's row, the row menu offered Rinomina, Archivia and Elimina definitivamente. Claude deleted it through the confirm dialog. Its id then had 0 rows in `aura.conversations`.
- **The clear.** Clearing the search brought back the grouped list (Oggi, Ieri, Ultimi 7 giorni).

**Not shown:**
- **The reminder push not firing.** Nothing could make it fire before the update either: 0 non-message `pending_approval` rows existed. Its absence is shown by the code's deletion and the green tests, not by a live run.
- **Coverage across the full tag matrix** after about 1,900 deleted lines. CI's coverage gate on `4eb679d32` (run 47318364568, every job green, the mutation scopes included) is the measurement.
- **Telegram buttons on approval pushes sent before this update.** Their "Dettagli" handler stayed until the final sweep deleted it (below). It was not exercised.

## The final review and its minor sweep (`622eface2`..`2fb651027`)

**The review.** One whole-branch review over the 26 plan commits found 0 Critical, 0 Important and 18 Minor. One fix wave closed all 18 in six commits. A scoped re-review found them fixed and raised 3 more Minor, closed in `2fb651027`.

**CI.** Every workflow on `2fb651027` is green (CI run 47335051411, Skills, CodeQL, the edge image publish). The run includes:
- Web E2E, with the new search-box selectors;
- the owned-surface coverage gate;
- the three Go mutation scopes.

**On the lab VM**, after "Aggiorna subito" (13:39 UTC):
- **The build.** `/healthz` reports `2fb651027`. `aura` and `aura-caddy` are healthy, and the updater is inactive.
- **The boot.** Its WARN lines are the known ones only: the metrics listener, disk pressure at 81%, and the OpenRouter reconcile finding two `aura-services` keys.
- **The search.** `task ho nello scheduler` filtered the sidebar to four rows, each with its highlighted snippet and its own "Azioni conversazione" menu. The search box's label names the input ("Cerca nelle conversazioni").

**Not shown live:**
- **The board label for a consent pause** ("In pausa: riprogrammalo dalla chat"). The VM holds 28 agent_jobs, all `cancelled`, and none is `paused`. The board test pins the copy.
- **The search error alert.** Making the search endpoint fail on the VM would need a broken server. The sidebar test pins it.
- **The Telegram copy for a worker-owned approval, and the deleted Dettagli handler.** Neither the copy nor a leftover card occurred in this run.
- **The deactivated-owner filter on the upgrade notice.** It is proven by the db_integration seed, which fails without the filter, not by a live identity.

## Verdict

**Plan closed, 2026-12-04.** Every task passed its own E2E on the lab VM, and the operator stopped after each. What closed the plan:
- the final review and the re-review are clean;
- every minor is fixed;
- CI is green on the last SHA;
- the VM runs it.

What stays outside this plan:
- the self-healing design, parked;
- disk pressure;
- the duplicate OpenRouter key.
