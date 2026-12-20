# Activity panel, Task 1: live check on the lab VM (2026-12-20)

**Build.** `aura:lab-3df9d3607` on the lab VM, deployed with `scripts/lab_vm_deploy.sh aura`.
- `5286e54e7` is the panel: the API, the reader and the cockpit.
- `3df9d3607` is the cockpit `dist`, built from a clean export of `01f32ddd8`. That export carries the 3D header, whose presence disc is the panel's trigger.
- `aura-migrate` exited 0 and aura came up healthy.

**Driven by** Claude in Chrome, in the operator's signed-in Chrome, against `https://192.168.101.158/`.

## What was seen

1. **The disc opens the panel.** A click on the presence disc (button `Attività`) opens the side panel `Attività`. It shows `Prossime`, `Oggi`, `Ieri` and the link `Vedi tutte le attività`.
2. **`Prossime` lists the identity's own tasks.**
   - Before the test it held `mail_alert` (dom 20 dic, 12:41) and `memory_tidy` (dom 27 dic, 03:00).
   - No system sweep appeared. `observability_check`, `memory_embed_backfill`, `identity_purge`, `sandbox_reap` and `memory_mention_link` all ran on the same identity in the same half hour.
3. **A one-shot reminder appears and then vanishes.** The agent was asked in chat for a reminder in one minute, `[aura-misura] prova pannello Attivita`. The reminder appeared in `Prossime` as `Prova pannello Attività`, between the other two. After it fired at 12:41:45 it left `Prossime`.
4. **`Oggi` and `Ieri` stayed `Niente`.** That is correct for this data:
   - `mail_alert` runs are never rows, by the spec.
   - No recurring task of a shown kind ran today or yesterday.

## What it measured that the spec did not know

**A fired one-shot task leaves no trace to show.** `DeleteSettledOneShots` (`internal/db/queries/scheduler_tasks.sql`, the operator's decision of 2026-10-05) deletes a settled `schedule_kind = 'at'` task. `ON DELETE CASCADE` (0009) then deletes its `agent_job_runs` rows with it.

On the VM this happened within the scheduler's next sweep:
- the reminder's task row was gone;
- `agent_job_runs` had no run at 11:41:45 UTC.

So `Oggi` and `Ieri` can only ever show runs of recurring tasks. A reminder or a one-time job, which is most of what a person asks for in chat, never appears there. The spec's "what Aura did on its own today" is not met for one-shots until this retention is decided.

**Kinds without a name.** `kindLabel` (`web/src/governance/scheduleWords.ts`) names only `agent_job`, `reminder` and `message`. `mail_alert` and `memory_tidy` therefore show as raw kind strings, in the panel and on the scheduler board alike.

## What it does not prove

- **A `run` row has never been rendered live.** No run of a shown kind existed in the window. Retry collapse, `In corso`, `Interrotta (riavvio)` and the 50-row cap are proven only by the unit tests and the db_integration tests.
- **Other identities and non-admins were not checked live.** Isolation rests on `TestListRunsForIdentityScopesAndFilters`, and the hidden board link rests on its vitest.
- **DST days were not checked live.** They rest on the unit tests.

## Cards approved

None. The test reminder sent one Telegram message to the operator's own account. It needs no cleanup, because the cleanup sweep above had already deleted it.
