# Gofer is the agent's mail: live runs on the lab VM

Plan: [2026-12-14-gofer-is-the-agents-mail.md](../plans/2026-12-14-gofer-is-the-agents-mail.md).
Spec: [2026-12-02-gofer-replaces-pim-design.md](../specs/2026-12-02-gofer-replaces-pim-design.md), section 9.

One section per task, newest last.

## Task 1: Removing an identity removes its Gofer user (2026-12-14)

### Build under test

- **Gofer:** `ghcr.io/chetto1983/gofer:0.27.0-aura.6@sha256:b31213f7…f479`, fork commit `6b96cd7e`
  (route `DELETE /instance/users/{subject}`).
- **Aura:** `7511e010f` (the `mailboxes` saga step), `5becd9c01` (the pin), `0c5ab4317` (the payload
  manifest), pushed as `d6e7db224`. The VM's updater applied it; Gofer and Aura came up healthy.
- **Disk:** the VM's root grew from 57 GB to 67 GB before the update (the operator added 10 GB and
  extended the LV); 16 GB were free during the pre-pull.

### How it ran

Gofer's state was read with a read-only SQLite open of its volume, from a throwaway container
(`docker run --network none … -v aura_aura-gofer-data:/d:ro`), before and after each step.

1. **Before.** Gofer held 3 users: the operator's, an administrator with no store, and
   `551a918c`, the test identity removed earlier today with the old code. Its Aura identity was gone,
   its Gofer user was still `active` with its store file: the gap this task closes.
2. **A fresh test identity.** The operator created one in the cockpit and opened Posta with it in
   Chrome. Gofer created user `e8334dd2` with its own store: 4 users, 3 store files, 3
   `auth_identities` rows.
3. **Removal from the cockpit (first try).** The operator removed it in Impostazioni → Identità e
   permessi. The cockpit showed "Impossibile completare la rimozione". The saga journal stopped at
   `openrouter_key` (`failed`, 10 s after `deactivate`); every later step was untouched. The route
   logged nothing: it answered 502 and dropped the error. Fixed in the commit that records this run
   (`slog.Error` with the sanitized error).
4. **Removal (second try, same button).** The saga resumed and finished:
   `openrouter_key`, `scheduled_tasks`, `sandbox`, `mailboxes`, `conversations`, `memory`,
   `objectstore`, `dirs`, `identity_row`, `authula`, all `done` between 10:20:31 and 10:20:32 UTC.
5. **Gofer after it.** User `e8334dd2` gone; its `gofer_user_store_directory` row `removed` at
   10:20:31; its store file gone (3 files → 2); no `auth_identities` row for it; a row in
   `instance_removed_subjects`.
6. **The orphan.** The new route was called from inside Gofer's network namespace with the admin
   secret (read from the container's environment, never printed):
   - `551a918c` → `202 {"status":"deleting"}`; seconds later its user, identity link and store file
     were gone (2 users, 1 store file) and its subject was tombstoned.
   - `e8334dd2` again → `200 {"status":"absent"}`.
   - `not-a-uuid` → `400 {"error":"invalid-subject"}`.
7. **The operator.** Their Posta still opened with every account (the local folders, GreenMail,
   Gmail and Outlook trees) in the same Chrome.

### Findings

- **The removal route swallowed its error** (step 3): fixed in the same commit as this file.
- **Gofer retries an IDLE select on `[Gmail]/Sent Mail` forever** for one account whose server has
  no such folder (`NO [NONEXISTENT] Unknown Mailbox`, backoff 1 s, 2 s, 4 s …). It predates this
  task; noted for the fork.

### What this does not prove

- Why OpenRouter's key revocation failed the first time: the error was not logged then. A
  network timeout is the likely cause (Telegram's TLS handshake timed out on the same VM minutes
  earlier), not shown.
- The PIM's next hourly push for a removed subject: Gofer answers it 410 by test
  (`TestImportRefusesRemovedSubject`), not yet seen on the VM.
- A removal while Gofer is down: the step fails and the saga stops before `conversations`
  (`TestPurgeMailboxFailureResumes`); not run live.
- An identity with an imported mail account: the test identity had none, so the deletion of
  `gofer_mailbox_credentials` rows was shown by the fork's tests only.

## Task 2: Gofer's tools carry honest annotations, and `mail` is default-on (2026-12-14)

### Build under test

- **Gofer:** `ghcr.io/chetto1983/gofer:0.27.0-aura.7@sha256:7d36add7…e3b7`, fork commits `92268e8e`
  (honest annotations and `TestMCPToolAnnotationsArePinned` over all 65 tools) and `0c978a36`
  (`update_account` and `set_account_services` destructive and open-world, after the task review).
- **Aura:** `d51038b8c` (`mail` default-on in the container and on the governance board),
  `ee863d249` (the pin), `5ba771d1e` (the payload manifest). The operator asked Claude to apply the
  update: the cockpit's "Aggiorna subito" at 11:44 UTC; finished 11:47:38, `aura` and `aura-gofer`
  healthy.
- **Disk:** 22 GB free after the pre-pull (67 GB root).

### How it ran

The operator's identity, in the cockpit's chat on the IP origin, in the operator's Chrome. Every
call below was `mail__…`.

1. **Mount.** The boot log has `mcp live mounted server=mail tools=65` at 11:47:31 with the stored
   grant. The Governance board lists `mail · trusted_recipe · Integro · 65 strumenti · recipe:mail`.
2. **Send.** "Send a mail from my Outlook account to my Gmail, subject `[aura-misura] prova card
   Gofer`": `mail__send_message` raised the approval card (`rischio=destructive`). The call's
   request, shown in the expanded tool row above the card, held the Outlook sender, the Gmail
   recipient, the subject and the body. Approved once; Gofer answered `sent`; the copy reached
   Gmail (in Spam).
3. **Move to Trash.** The first phrasing ("sposta nel Cestino") made the model pick
   `mail__delete_messages` (`message_ids` only, no `permanent`), which raised a card: declined.
   Asked to use the move tool, `mail__move_messages` to Trash ran with no card.
4. **Plain writes, no card:** `mail__move_messages` back to Sent and into a new folder,
   `mail__create_folder` `[aura-misura]`, `mail__mark_messages` read, `mail__archive_messages`,
   `mail__save_contact` (`Aura Misura Prova`, an `.invalid` address), `mail__set_account_color`
   (red, then back to the original violet).
5. **Gated, declined:** `mail__mark_folder_read` on the test folder; `mail__reply_to_message`. The
   reply's request carried an explicit `recipients` array (the Gmail address), visible in the
   expanded row: Decision 13's open item is closed, the consent can see who a reply goes to.
6. **Cleanup, every card approved once:** `mail__delete_messages` 3168 and 3169 with `permanent`
   (the Outlook copy and the Gmail copy, both `[aura-misura] prova card Gofer`, checked in Gofer's
   store before approving; `updated: 2`); `mail__delete_contact` `4fb85c32…`;
   `mail__delete_folder` (first to Trash, then `permanent`). Nothing `[aura-misura]` is left.

Cards approved by Claude in this run: the send in step 2, and the five cleanup cards in step 6.

### Findings

- **The generic card names the arguments, not their values** (`argomenti: account_id, body, from,
  subject, to`). The values are one click away in the tool row above it, but the card itself does
  not show who a mail goes to. The shell already had this gap and got its own card on 2026-11-30;
  for MCP tools the fix is generic (the card renders the call's arguments), and belongs to the
  next plan, "No per-MCP code in Aura", not to Gofer.
- **"Sposta nel Cestino" picked `delete_messages`.** Gofer's `delete_messages` moves to Trash
  unless `permanent`, but its honest annotation is destructive, so the card appears. Moves are not
  gated only when the model picks `move_messages`. The fix, if wanted, is Gofer's descriptions
  (Decision 17): `move_messages` says it is the way to put mail in Trash.
- **`update_account` and `set_account_services` stay gated** (review finding, operator's decision):
  both can make Gofer sign in with the stored mailbox password to a host or URL the call names.
- **No tool is "gated by its honest annotation" against its target:** `add_account` and
  `subscribe_calendar` refuse a repeat with the same arguments, so they are idempotent plain writes.

### What this does not prove

- The tier of every one of the 65 tools in a running Aura: 12 were driven live; the rest rest on
  the fork's pin test and the classifier's rules applied by hand.
- `forward_message`, the calendar tools that email guests, `empty_folder`, `remove_account`: gated
  by annotation, not called live.
- An appliance whose `mail` row was explicitly disabled before this update: the lab VM had none.

## Task 3: The briefing names no tool (2026-12-14)

### Build under test

- **Aura:** `1d5c8bd24` (the skill finds its mail and calendar tools with `tool_search` in words,
  and `TestBriefingSkillNamesNoMCPTool`). The operator asked Claude to apply the update: the
  cockpit's "Aggiorna subito" at 13:34 UTC, `aura` healthy at 13:35:08.
- **Gofer:** unchanged, `0.27.0-aura.7`.
- **The PIM's `calendar` server** was in "Errore — dial failed" on the Governance board during the
  run, so only Gofer's family could serve the reads.

### How it ran

No briefing job is scheduled on the VM (the Pianificazione list holds the PIM's mail checks, the
PIM's evening digest and the memory tidy), so the briefing ran from the operator's chat with the
skill's own trigger phrase, "Buongiorno, cosa ho oggi? Fammi il briefing della giornata."

1. `skill use` `briefing-aura`.
2. One `tool_search`: `select:board,mail__list_events,mail__get_unread_summary,mail__list_messages,
   mail__list_calendars,mail__read_message`. The model took the names from the deferred roster
   with `select:`, not from a query in words; the skill names none of them.
3. Three reads in one parallel group, all `ok`, no card: `board list`; `mail__list_events`
   `{from: 2026-12-14, to: 2026-12-14}` → `{events: [], time_zone: Europe/Berlin}`;
   `mail__list_messages` `{folder_id: inbox, unread_only: true, limit: 20}`.
4. The message: a light day, no events, no card due, the board's open columns, 334 unread with
   three that ask something (two birthday reminders, a Google security notice), the rest named as
   notifications and promotions.

### Checked against Posta

- **Calendar:** Posta's month view shows nothing on Monday 14 December across the Google and
  Microsoft calendars. Matches.
- **Unread mail:** Posta in arrivo shows 334. Matches the count in the briefing.
- **The generic card (Decision 22):** each Gofer read renders as a collapsible row with its
  arguments in the title (`2026-12-14`, `inbox`) and the request and result as indented JSON.
  Legible.

### Added after the run

The operator asked for the CRM in the briefing. `b5bef9847` adds a fourth read, the CRM tasks
assigned to the operator, not done, due before tomorrow (the filter measured on 2026-12-06), a
"CRM tasks" section, and every CRM write forbidden; the test also bans `crm__`. The operator will
try it themselves.

### What this does not prove

- The scheduled run: no briefing job exists on the VM, so the run was a chat turn, not a `task`
  job with its consent and notify route.
- A query in words: the model used `select:` with roster names; a model that does not see the
  roster, or a renamed tool, was not tried.
- A day with events or overdue cards: the calendar was empty and no card had a due date.
- The CRM read of `b5bef9847`: not run on the VM.

## Task 4: The email route is retired (2026-12-14 to 2026-12-16)

### Build under test

- **Aura:** `815c7d14c` removes the email route, the self-send and the Email option, with
  migration 0173; `42060db3a` pins Gofer `0.27.0-aura.9`. The VM ran migration 173.
- **Gofer:** `0.27.0-aura.9` for Steps 5 and 6. `0.27.0-aura.11` (upstream aligned, with the
  `send_id` fix) is on the VM since 2026-12-16 08:37 UTC; its status check runs in the E2E of
  `docs/superpowers/plans/2026-12-16-approval-card-shows-values.md`, because the first try stopped
  on a card that showed no values.

### Step 1 and Step 8: the rows

Read-only counts on the VM, before the code and after migration 173: `email` rows in
`scheduler_tasks` 0, in `pending_notifications` 0, in `identity_profiles.default_notify` 0, and
`kind=message` tasks with `channel=email` 0. Routes after: `none` 17, `stdout` 10, `telegram` 28.
No task was moved, no profile default cleared and no scheduled email message cancelled, so the
operator had nothing to recreate.

### Step 5: a mail sent later

"Fra 4 minuti manda una mail dal mio account Outlook al mio Gmail, oggetto "[aura-misura] invio
differito" … Non deve partire prima." The agent called `mail__send_message` with
`send_at: 2026-12-14T17:25:00+01:00`, a five-minute step, and raised the generic card. Claude
approved it once. Gofer's row: `send_after` 16:25:00 UTC, `sent` at 16:25:47.

Three attempts before it failed, and each failure is fixed:
1. `send_at` 16:08 was refused: Gofer schedules on five-minute steps. The tool description now says
   so (fork); no rounding code in Aura or Gofer.
2. and 3. "Choose a time at least 1 minute in the future" for a time 30 minutes ahead: Gofer read
   `send_at` as a wall-clock time in the user's stored zone (Europe/Berlin) while the container ran
   Europe/Rome. Since `0.27.0-aura.9` the MCP sends an instant (`schedule_at`); upstream PR #225,
   merged.

The agent then called `mail__get_send_status` with the `draft_id` and got `404 page not found`: the
schedule reply carried no `send_id`. Fixed in the fork (`d3c360b1`, `0.27.0-aura.10`, kept by
`0.27.0-aura.11`) and proposed upstream as PR #232.

### Step 6: a mail computed at fire time

"Fra 3 minuti mandami una mail dal mio account Outlook al mio Gmail con oggetto "[aura-misura] mail
non lette" e nel testo quante mail non lette ho in quel momento." The task was created with one
consent card: a one-shot at 17:30 Europe/Rome, the destructive tool `mail__send_message`, the Gmail
recipient. Claude approved it once. At 17:30:57 the job read the unread summary (309) and sent
once, with no card; Gofer's row is `sent` at 16:30:59 UTC. The Telegram notification reported the
count and the send (the operator read it).

### Step 7: notifications

- The profile panel's "Canale per promemoria e risultati pianificati": Chiedimi ogni volta,
  Telegram, WhatsApp, La conversazione da cui è stato pianificato, Nessuna notifica. No Email.
- The scheduler editor's "Dove rispondere": Nella chat, Telegram, WhatsApp, Solo nella cronologia.
  No Email.
- "Fra 2 minuti dimmi qui in questa chat quante card ci sono sulla bacheca": one consent card
  (no destructive tool), a one-shot at 17:37:20 with route `stdout`. It ran, and its answer (11
  cards) is in the conversation.

### Cleanup

The operator had the agent move the four `[aura-misura]` mails (two in Gmail, two in Outlook's
Sent) to Trash and then delete them for good, approving the cards themselves.

### What this does not prove

- `send_at` across a day boundary or a daylight-saving change.
- A scheduled result appearing in an open chat: the answer showed only after a reload.
- Sending from an account other than Outlook.
- On Gmail the delayed mail landed in Spam and shows 17:20, the draft's time, not 17:25: Gofer
  keeps the draft's `Date`. Not investigated.
- A move to Trash through `mail__delete_messages` raises a card, because the whole tool is
  annotated destructive for its permanent mode; `mail__move_messages` to Trash raises none. The
  agent chose the gated one. Not fixed.

## Task 6: Posta wears the cockpit's look, light and dark (2026-12-21)

### Build under test

- Gofer fork `aura`: 1e36462a (the `aura` style, managed-mode default, `aura-mode.js`), 10492a5b
  (`aura.theme` read exactly as the cockpit reads it: absent or unrecognised means dark), 6c3f22ee
  (the Italian card said "cabina"). Tags v0.28.0-aura.3, then v0.28.0-aura.4
  (`sha256:912e5548…`), swapped onto the lab VM's `aura-gofer` container.
- The fork was 0 commits behind upstream master 36d7643f before the task.

### How it ran

In the operator's Chrome, the cockpit's Posta tab (Gofer framed at `/MailClient/`):

- After the swap and a reload of the frame, its head loads `/MailClient/assets/js/aura-mode.js`, so
  Gofer sees itself in managed mode.
- The page still showed `data-theme="custom"`: the operator had saved a Custom theme in Gofer, and a
  person's own choice wins over the managed default, by design. Posta's Impostazioni → Aspetto
  offers the Aura card; picking it set `data-theme="aura"`. The Custom theme stays saved.
- Dark: Posta's `--background` is `#101214`, the cockpit's body background `rgb(16, 18, 20)`.
- The cockpit's sun button turned the cockpit light and Posta repainted light with no reload; the
  moon button turned both dark again.
- A GitHub notification opened in the reading pane, the empty composer ("Scrivi", closed without
  typing) and Impostazioni → Account were read in both modes: all text legible.
- On aura.4 the card reads "I colori del cockpit di Aura, chiari o scuri".
- The cockpit was left dark, as found.

### Findings

- Gofer's `--primary` takes the cockpit's ring blue, not its accent token: the accent is a pale chip
  in light and a navy in dark, unreadable as the link and active-label colour Gofer gives
  `--primary`. Links and the Scrivi button read well in both modes.
- A message body keeps Gofer's own per-message Scuro/Chiaro switch: in dark mode a mail can show on
  a white page when that switch says Chiaro. That is Gofer's reader, not the style.
- Posta's own Chiaro/Scuro buttons in Impostazioni → Aspetto have no visible effect under the Aura
  style, because the cockpit's choice always wins. Left as is.

### What this does not prove

- A new identity's first visit: the managed default was checked by the fork's tests, not live,
  because the operator's identity already had a saved style.
- A phone-width Posta, and the Calendar and Contacts pages.
- The `storage` event across two cockpit tabs: only the same tab's frame was watched.
- The other six locales' strings, which nobody fluent has read.

## After the plan: a scheduled message is dated when it goes out (2026-12-21)

The live runs found that a message scheduled through Gofer reached its recipient dated when it was
scheduled. Gofer builds a scheduled message's MIME when it is scheduled and sends it unchanged, so
the Date header said 17:20 for a message sent at 17:25. The upstream bug, not the fork's.

### Build

- Fork commit bcc121c3 sets the message's date to the scheduled time before it is queued, as Gmail
  and Outlook date a scheduled message. The queued snapshot carries the same date, which files the
  Sent copy, and a retry already keeps the snapshot's date. One path serves both the web app and
  the MCP `send_message` with `send_at` (it posts to `/compose/schedule`).
- `TestScheduledMailIsDatedWhenItGoesOut` failed before the change (queued Date = the scheduling
  instant) and passes after; the handler's other scheduled tests and the two e2e scheduled-compose
  tests pass with `-race`.
- Tag v0.28.0-aura.5 (`sha256:8d033813…`). Offered upstream as cristianadrielbraun/gofer#283.

### How it ran

- On the lab VM aura-gofer was swapped alone to aura.5 (aura on `aura:lab-92a476cf7`, then
  `aura:lab-fcf274ae1`, redeployed by the parallel session with `--no-deps`).
- At 22:12 the cockpit asked Aura to schedule an `[aura-misura]` message from the operator's Gmail
  account to the operator's Microsoft address for 22:20. Aura called `mail__send_message` with
  `send_at` 22:20+01:00; the approval card showed account, from, to, subject, body and `send_at`,
  and the agent approved it once ("Approva una volta"). Posta's Programmati folder held it.
- At 22:20 it arrived in the Microsoft inbox, and Posta lists it at 22:20, not 22:12.

### What this does not prove

- The Date header was read through Posta's list, not from the raw message at the recipient.
- A scheduled send that failed and was retried, and one rescheduled to a new time: covered by
  the code path (the retry keeps the snapshot's date, a new schedule builds a new one), not live.
- The turn that scheduled the message ended "run cancelled" when the parallel session redeployed
  aura; the queued send was already in Gofer and was not affected.
