# Agent-job consent cleanup: the E2E record of plan 2 (2026-12-03)

**What is tested:** the tasks of `docs/superpowers/plans/2026-12-03-agent-job-consent-cleanup.md`, against spec `2026-12-01-scheduled-task-trial-consent-design.md`.
- **Order:** one section per task, written after that task's E2E on the lab VM. The plan stops after each one for the operator's review.

**How:**
- **Driver:** Claude, from the operator's signed-in cockpit in Claude in Chrome and over SSH by key.
- **Database:** every read ran `BEGIN TRANSACTION READ ONLY … ROLLBACK`; `/opt/aura/.env` was not read.
- **Seed:** the operator allowed one `[aura-misura]` seed for Task 1, to be removed afterwards.

## Task 1: the upgrade notice and the stale creation pauses (`6ed609d0e`..`b4e5f9e68`)

**Before.** Read-only on build `4c9a8a270`:
- 0 owed notices. Both agent_jobs 0166 paused had since been cancelled.
- 0 open `scheduled_task_approval` pauses (14 closed).

So the real data could not show a notice, and the seed stood in for one.

**The seed** (15:12:40 UTC):
- task `22364d86-…`: agent_job, `paused`/`consent`, route `telegram`, no origin conversation, no named recipients, goal `[aura-misura] prova avviso di aggiornamento`;
- its `upgraded_paused` event, source `migration`.

| Step | What happened |
|---|---|
| The update to `b4e5f9e68` | An admin applied it at 15:11:00 (updater: "an admin asked for it"). aura started at 15:13:34, after the seed. |
| The notice | 15:13:49 `aura serve: consent upgrade: told the operator about paused tasks count=1`. One `upgrade_notified` event (source `upgrade`, actor `aura`) at 15:13:49.589. No `recorded without reaching every account` warning in the log. |
| A second start | Claude pressed "Aggiorna subito" for `03182d804` at about 15:21. `/healthz` reported `build_commit 03182d8045d2…` and aura was healthy. The task still had exactly 1 `upgrade_notified` event, and the log had no new consent-upgrade line. |
| Cleanup | The task was set `cancelled` by exact id. Its two events stay, because the consent log's append-only trigger refuses a DELETE, cascade included. This follows the earlier `[aura-misura]` tasks, which were cancelled, not deleted. |

**The same update carried the aura.service retry** (`dbf4b8b49`, prd.md §17, 2026-12-03). After the apply, the VM's `/etc/systemd/system/aura.service` carries `Restart=on-failure` and `RestartSec=30`. `systemctl show` reports `Restart=on-failure RestartUSec=30s ActiveState=active`, so the updater installed and reloaded the unit with no hand on the host.

**Not shown:**
- **The Telegram message on the phone.** The log and the event say it was pushed; the operator's look at the chat closes it.
- **The stale-pause close, live.** The VM had no open `scheduled_task_approval` pause. Only the integration test `TestTheStaleCreationPauseIsClosedWithItsReason` on the real runner shows it.
- **The retry path.** No push failed. A transient failure retried a minute apart, and a partial or permanent one settled, are shown only by the unit tests (`TestAPartlyDeliveredUpgradeNoticeIsNotResent`).
- **The conversation copy.** The seed had no origin conversation, so no copy was written.
- **Quiet hours** (review minor m10). The notice does not honour them, because there is no queue to defer into. The variable is empty by default. Its value on the VM was not read, because it lives in `.env`.
- **A retry of a failed aura.service start.** Nothing failed to start during this run.
