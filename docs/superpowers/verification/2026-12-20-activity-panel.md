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

## Second run, after Task 1b (`aura:lab-1fd7d8c46`)

**Build.**
- `abd92aaca` keeps a fired one-shot's runs for 48 hours (migration 0184).
- `1fd7d8c46` is the cockpit `dist`, built from a clean export of `abd92aaca`.
- `aura-migrate` exited 0 and aura was healthy.

**Database on the VM.**
- The migration head is 184.
- `has_table_privilege('aura_app','aura.agent_job_runs','DELETE')` is false.
- `aura_app` can execute `aura.prune_ended_runs`.
- All 16,169 existing runs got `identity_id` and `task_kind` from the backfill: 0 are missing.

**The panel.**
- `Prossime` now reads `Avvisi mail` and `Riordino memoria` instead of the raw kinds.
- The agent was asked in chat for a reminder in one minute, `[aura-misura] storico 48 ore`. It fired at 13:45 local.
- After the next poll, `Oggi` showed `Aura misura storico · 13:45 · [aura-misura] storico 48 ore`, with the success dot.
- Clicking the row's title opened the reminder's conversation from a different chat.

**The same reminder on the VM, by query.**
- No `scheduler_tasks` row is left.
- Its run is `completed`, with `task_id` NULL, `task_kind = reminder` and the origin conversation set. The cleanup tick deleted the task and kept the run, as decided.

**Not proven here.**
- The 48-hour prune itself: it was run only by the db_integration tests, at 49 h and 47 h.
- The identity purge on the VM.
- The prune under two schedulers.

## Task 2 run: decided approvals and grants (`aura:lab-820cc0ead`)

**Build.**
- `e1b9f758c` is the panel's approvals and grants.
- `820cc0ead` is the cockpit `dist`, built from a clean export of `e1b9f758c`.
- aura was healthy after the deploy.

**Approvals on the panel.**
- `Oggi` already held the day's real decided cards, from the PIM-removal session's E2E:
  - `Approvata … · solo questa volta`;
  - `Rifiutata …`, with no line.
- Two new `[aura-misura]` mail cards were raised in chat. Both were from the operator's Gmail to the operator's own address, and each card showed every argument:
  - **Card 1**, `[aura-misura] attivita 1`, was approved with "Approva una volta". Its row `Approvata … · solo questa volta` appeared at 14:13.
  - **Card 2**, `[aura-misura] attivita 2`, was approved with "Approva sempre, anche nei task". Its row `Approvata … · sempre` appeared after the next refresh.
- On the VM, `tool_approvals` held the two cards as `done`, one `once` and one `always`.

**Grants.**
- `gateway_approval_grants` held `mail__send_message` for the operator's identity.
- The `Autorizzazioni attive` section appeared only after a page reload. The panel had read the grants before the card was decided and does not re-read them after a decision.
- `Revoca` sent `POST /api/approvals/grants/revoke`, which answered 200. The section disappeared, and the table was left with 0 rows.

**What it measured that needs a decision.**
- **Raw brief.** The title appends the stored `brief`, which for these cards is the argument dump `(args: account_id: …; from: …; to: …; subj…`, not a sentence. The panel is correct to the spec, but unreadable.
- **The grant line.** It reads `mail__send_message · · mail__send_message`: the action is empty and the subject repeats the tool.
- **No refresh after a decision.** A decided card reaches the panel only at the next 60 s refresh or on focus, and a new grant only on reload.
- **The `not_run` close was not raised live.** A card closed by a new message before anyone answered it reads `Scaduta · non eseguita` (implementer's departure from the spec table). This was not raised live, and it is pinned by its vitest only.

## Task 2b run: the Approvazioni tab (`aura:lab-03e735b58`)

**Build.**
- `222bbecfb` is the Approvazioni tab, with migration 0186.
- `03e735b58` is the cockpit `dist`, built from a clean export of `ffd2733a4`.
- The deploy also applied aura-c9's committed 0187, and the VM's `schema_migrations` reads 187, not dirty.
- `tool_approvals.title`, `tool_approvals.recipients` and `gateway_approval_grants.title` exist.
- aura was healthy.

**Tabs.**
- The disc opened the panel on `Attività | Approvazioni`.
- `Attività` held `Prossime`, then `Oggi` with only the reminder run (`Aura misura storico · 13:45`), then `Ieri · Niente`. The day's approval rows were no longer there.
- `Approvazioni` held the decided cards. Those from before 0186 are titled by their tool name (`mail__send_message`, `mail__delete_messages`), as the fallback says.

**New cards.** Two `[aura-misura]` mail cards were raised in chat, from the operator's Gmail to the operator's own address, each showing every argument.
- **Card 3** was approved with "Approva una volta".
  - The row `Send a message · a dvdmarchetto@gmail.com — Approvata · solo questa volta` appeared at once, with no reload.
  - The send itself then failed (`failed to queue message`: no account given). The agent listed the accounts and raised card 4.
- **Card 4** was approved with "Approva sempre, anche nei task".
  - Its row `… — Approvata · sempre` appeared at once.
  - So did `Autorizzazioni attive · Send a message · sempre consentito · dal 20 dic 2026 · Revoca`, with the line not repeated.
  - The mail was sent, with delivery status `sent`.
- **"Dettagli"** expanded to the masked brief `(args: account_id: …; from: …; to: …; subj…`, and "Nascondi dettagli" closed it.
- **On the VM**, both records are `done`, scope `once` and `always`, title `Send a message`, recipients `dvdmarchetto@gmail.com`. The grant row is `mail__send_message`, empty action, title `Send a message`.
- **`Revoca`** has the accessible name `Revoca Send a message`. Clicking it removed the section at once.

**What it measured that needs a decision.**
- **A failed send reads as approved.** Card 3's record is `done` although the tool returned an error, so its row says `Approvata · solo questa volta` and nothing says the mail did not go. The record keeps "executed", not "succeeded". Muse's rule, "a partial result is never presented as complete", is not broken in words, but it is not met either.
- **"Dettagli" is the model's brief.** It carries the `(args: …)` prefix and a 120-rune cut, not labelled fields as Muse and OpenBot show them.
- **The grant line with an action.** A grant with an action would read "send · mail_send send …" (review minor S2). The live grant had no action, so this was not seen.

**What it does not prove.**
- A third-party server with no declared title or no `recipient_fields`: unit tests only.
- A decision taken on Telegram, or a card closed by a new message: it reaches the panel on the 60 s refresh or on focus, which was not timed live.

## Task 2c run: a failed call reads as failed (`aura:lab-9dc85ef68`)

**Build.**
- `8e15e8374` adds migration 0188 (`tool_approvals.failed`), the runner's write of it, and the card's arguments as "Dettagli".
- `c23fe09fc` is the cockpit `dist`, built from a clean export of `8e15e8374`.
- The image was built at `9dc85ef68`, aura-c9's docs commit on top.
- On the VM, `schema_migrations` reads 188, not dirty, and the `failed` column exists.

**The failing card.** In a new chat, the agent was asked to call `mail__send_message` with no `account_id` and no `from`, to the operator's own address, subject `[aura-misura] attivita 4`, and not to retry.
- The card showed every argument: `to`, `subject`, `body`.
- It was approved with "Approva una volta". The tool returned `failed to queue message`, the chat row read `Errore`, and the agent did not retry.
- **On the VM**, the record is `done`, scope `once`, `failed = t`, title `Send a message`, recipients `dvdmarchetto@gmail.com`.

**The Approvazioni tab.**
- The row read `Send a message · a dvdmarchetto@gmail.com — Approvata · solo questa volta · non riuscita`, with a red dot.
- The rows of cards 3 and 4 kept their green dot and had no failure word. Card 3's run failed too, but it ended before 0188, so it has no `failed` to show.
- **"Dettagli"** expanded to the card's own arguments, one per line: `to: dvdmarchetto@gmail.com`, `subject: [aura-misura] attivita 4`, `body: invio che deve fallire`. There was no `(args: …)` prefix and no cut.

**What it measured that the plan did not know.**
- **The failure word arrives late.** Approving the card refreshes the panel at the decision, before the tool has run. For about a minute the row read `Approvata · solo questa volta` with a green dot. `non riuscita` appeared only on the next 60 s refresh. The record was right throughout; only the panel was behind. It is a ledger minor (T10), for the next commit that touches the panel's refresh.

**What it does not prove.**
- A failed call in a scheduled run, or one approved on Telegram: unit tests only.
- A call that fails by timeout or by a server crash, rather than by an `isError` result: unit tests only.
- Arguments of a card whose paused state was pruned: the brief fallback was not seen live.

## Task 3 run: mail alerts, silent ticks (`aura:lab-232696b85`)

**Build.**
- `98d6679af` adds `ListAlertedMail`: verdicts `alerted`, `baseline_cap_alerted` and `baseline_rejected_alerted`, all three of which reach the person. It also adds the outage row and refreshes the panel when a chat run ends.
- `232696b85` is the cockpit `dist`, built from a clean export of `98d6679af`.
- The image also carries aura-c9's `03abb4097` and `071e3169f`.
- aura was healthy.

**Alerts already on the VM.**
- On opening, `Attività` listed every alert the ledger holds:
  - **Oggi:** one, `Avviso mail 12:41`.
  - **Ieri:** seven, from 14:00 to 22:38.
- Each row read `Avviso mail`, with `sender — subject` beneath.
- The two alerts the operator had marked "Non utile" on Telegram (Satispay at 22:12 and `Ordine ricambi bloccato` at 22:38) ended with `· segnato non utile`.

**A new alert.**
- Aura sent a mail from the operator's Gmail to the same address, subject `[aura-misura] attivita 5: cliente fermo, serve la tua risposta entro le 19`.
- The tick at 17:34 judged it `alerted`, at 17:34:08.
- Within the next refresh, `Oggi` showed `Avviso mail 17:34 · marchetto davide <dvdmarchetto@gmail.com> — [aura-misura] attivita 5: …`.
- `Prossime` moved the next tick to 17:39.

**Silence.** By the end of the run the VM had, for the day:
- 82 completed `mail_alert` runs;
- ledger verdicts of 11 `quiet`, 33 `skipped_list` and 2 `alerted`.

`Oggi` held only three rows: the two alerts and the reminder run `Aura misura storico`. No tick and no quiet or skipped mail added a row.

**Not seen live.**
- **The outage row.** `failing_since` is NULL on the VM, and no outage was caused, as the plan says. `TestSnapshotMailAlertDown` covers it.
- **The T10 refresh.** No approved call failed in this run, so the refresh on run end was not seen. Its vitest covers it.

**What it does not prove.**
- **Day cap.** A day with more than 50 rows, where the outage row could be omitted (ledger minor U1).
- **Old outages.** An outage older than yesterday shows only its hour (U2).
- **Telegram.** The Telegram side of the alert was not looked at in this run.

## Plan close: the sweep and migration 0189 (`aura:lab-85399b3dd`)

**Build.**
- `09deead75`: migration 0189. A run keeps its task's id with no foreign key, and the prune takes a run whose task no longer exists.
- `d6da48d60`, `8cb4bb966`, `42daef2df`, `aa72c3c68`: the final review's minors, including the two items above (U1, U2); `aa72c3c68` touches tests only.
- `85399b3dd` is the cockpit `dist`, built from a clean export of `42daef2df`, together with the PRD and the spec.
- The image also carries aura-c9's Gofer pin commits `5188c4baa` and `bf6723a6b`. aura was healthy.

**On the VM, read only.**
- `schema_migrations` reads 189, not dirty.
- `agent_job_runs` has no foreign key on `task_id`; its only foreign key left is `agent_job_runs_paused_state_token_fkey`.
- `aura.prune_ended_runs` is still `SECURITY DEFINER` with `search_path=pg_catalog, aura`, owned by `aura_migrate`, with `EXECUTE` for `aura_app` only.
- The prune's shape, run as a `SELECT` with `EXPLAIN (ANALYZE, BUFFERS)`:
  - a hash anti-join over 16,484 runs (7 MB heap, 13 MB total) against 44 tasks;
  - 3.45 ms, all buffers hit.
- The ledger grows by about 270 runs a day, so the 50 ms or 500K-row mark the 0189 header names is years away at this rate.

**The panel.** It opened with the new build.
- Approvazioni listed the day's cards with their titles and outcomes, the failed call still reading `non riuscita`.
- Attività listed the alerts and the reminder run.

**What it does not prove.**
- **Retries.** A deleted one-shot's retries collapsing into one row was not caused live: there is no failing one-shot on the VM. Its integration test covers it.
- **The prune.** Its first run deleting real orphans under 0189 was not watched.
- **The insert lock.** The `FOR KEY SHARE` lock in `InsertRun` racing a delete is covered by its integration test only.

## Cards approved

In the Task 1 runs, none were approved.

In the Task 2 run, two mail cards were approved, both to the operator's own Gmail address from the same account:
- `[aura-misura] attivita 1`, approved once;
- `[aura-misura] attivita 2`, approved always.

The standing grant that card 2 created was revoked from the panel in the same run. The two test mails are in the operator's own inbox.

In the Task 2b run, two more mail cards were approved, both to the operator's own Gmail address:
- **`[aura-misura] attivita 3`, first card, approved once.** Its send failed, so no mail went out.
- **`[aura-misura] attivita 3`, second card (from the Gmail account), approved always.** The mail is in the operator's own inbox.

The grant from the second card was revoked from the panel in the same run.

In the Task 2c run, one more mail card was approved:
- **`[aura-misura] attivita 4`, to the operator's own Gmail address, approved once.** It was built to fail, with no account, and no mail went out. The test chat is the operator's to delete.

In the Task 3 run, one more mail card was approved:
- **`[aura-misura] attivita 5: cliente fermo, …`, from and to the operator's own Gmail address, approved once.** The mail is in the operator's own inbox, and it raised the alert the run looked for. The test chat ("Invio mail di pro…") is the operator's to delete.

Leftovers from the two runs:
- **Telegram messages.** Each test reminder sent one to the operator's own account.
- **Task rows.** Both reminders' tasks were deleted by the cleanup tick.
- **The second reminder's run.** It is pruned 48 hours after it ended.
- **An empty "Senza titolo" conversation.** The "Nuova chat" click of the second run left it behind, and it is the operator's to delete.
