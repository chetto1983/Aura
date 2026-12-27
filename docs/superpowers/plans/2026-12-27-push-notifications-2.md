# Phone notifications, part 2: the devices, and what Aura finished — Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** a person sees which devices Aura tells and can take off one they lost, hears of reminders and finished work when they are not at the cockpit, and finds no stale notice on the phone.

**Architecture:** part 1's table of devices, queue and sweep stay. The devices gain a name, when they were last reached and a mark for "removed"; the queue gains a second kind of notice, a scheduled run, read when it is sent as a pause is; the page tells the server while it is in use, and clears the notices it makes pointless.

**Tech Stack:** Go 1.27, Postgres with row-level security, `webpush-go`, React 19 with the React Compiler, TanStack Query, the worker in `web/pwa/push-worker.js`, vitest, Playwright.

**Spec:** `docs/superpowers/specs/2026-12-23-push-notifications-design.md`. Part 1's record: `docs/superpowers/verification/2026-12-23-push-notifications.md`.

## Global Constraints

- **On the lock screen never:** a mail's subject, sender, address or text, a tool's arguments, a secret, a recovery code, a task's goal. A reminder shows its own text.
- **The queue holds ids only.** The words are read when the notice is sent, and a notice that no longer holds is dropped.
- **What waits for the person** keeps part 1's behaviour: 20 seconds, whatever they are doing.
- **Everything else** is not sent while the cockpit is in use: in front, with a key or a touch in the last two minutes. **2026-12-27 (review of Task 2):** "in use" ends as soon as the page is hidden or closed, because a reminder asked for and followed by a locked phone was dropped. With another page of the same person in front, its next ping restores it.
- **"Non disturbare":** a reminder and a failure go through; a finished task waits for the end.
- **A task delivered to Telegram or WhatsApp is not pushed too.** System tasks are never pushed. Mail alerts and followed mails are part 3.
- **The address of a device is a secret:** never in an answer, a log or an error. The migration's number is taken at landing (`ls internal/db/migrations/ | tail -1`).
- **No new dependency, no new environment variable, no new setting.**
- **Tests:** only the task's own, by name; `internal/push` and `internal/cron` with `-race`, the `db_integration` ones on a disposable database. Web tests from `web/` on Windows on the touched files, then typecheck, lint, knip, build. Playwright on `mobile-chrome` and `chrome`.
- **E2E of each task:** the lab VM and the operator's Android phone over ADB, only while Aura is the page in front, never quoting another app's notices. Results in `docs/superpowers/verification/2026-12-27-push-notifications-2.md`.
- **Commits:** one per task by pathspec, no AI attribution. One push, after the final review.
- **Models:** `opus` for Task 1 and Task 2 and their reviews (who is told what, races) and for the final review; `sonnet` for the rest.
- **Copy:**

  | Where | Italian | English |
  |---|---|---|
  | The list | `Dispositivi che ricevono le notifiche` / `Questo dispositivo` / `Rimuovi` | `Devices that get notifications` / `This device` / `Remove` |
  | A row | `Raggiunto {{when}}` / `Mai raggiunto` / `Non risponde da {{when}}` | `Reached {{when}}` / `Never reached` / `Not answering since {{when}}` |
  | Before removing another device | `Non riceverà più notifiche. Chi ha quel dispositivo resta collegato ad Aura: per scollegarlo cambia la password in Sicurezza.` | `It will get no more notifications. Whoever has it stays signed in to Aura: to sign it out, change the password in Security.` |
  | Lock screen, Italian only as part 1 | `Promemoria` with its text · `Attività finita` · `Attività non riuscita` | |

## Review Focus

1. **A removed phone opens Aura again:** its start must not put it back on the list, and "Attiva" pressed on it must. Task 1.
2. **A browser that renewed its subscription while closed:** its old address answers 410 and the row goes; the next start puts it back by itself, as today. Task 1.
3. **One push service that hangs:** another person's notice due at the same moment goes out in seconds. Task 1.
4. **A task that failed and is tried again by itself** tells nothing until the last try. Task 2.
5. **A page left open on a computer nobody is at** does not silence the phone. Task 2.

## Decisions taken while writing this plan

1. **"Removed" is a mark, not a deleted row.** A device saves itself at each start of the cockpit, so a deleted one would come back. The start's save says it is a renewal and is refused for a marked row; the switch's save clears the mark. A row deleted because its address was gone (410) carries no mark and comes back by itself. **2026-12-27 (operator):** neither does a sign-out leave one. It deletes the row (`DELETE …?leaving=1`), and the browser, which remembers who had the notifications on, subscribes again when the same person signs in. The switch's off and "Rimuovi" keep the mark. Only the switch sends the welcome.
2. **Removing a device does not sign it out.** The cockpit has no page for the sessions: changing the password in Sicurezza ends them all, and the question says so.
3. **A device that only refuses is dropped after seven days** of failures with no success between. Until then its row says since when it does not answer. If it still exists it saves itself again at its next start.
4. **A device's name comes from the request's `User-Agent`,** as "Chrome · Android": no body field, and the rows saved before get theirs at the next start.
5. **Eight notices at a time.** The claim already skips a row another worker holds, so eight loops need no new lock.
6. **"In use" is a ping kept in memory:** the page sends it at most once a minute while it is in front and touched. After a restart nobody counts as in use, so a notice too many is the worst case.
7. **A run's notice waits 20 seconds too,** so that the page's ping of that moment counts.
8. **A notice already shown is cleared by the page, not by another push.** Browsers ask that every push shows something, and an iPhone takes the permission away from a site that sends silent ones. When Aura comes in front it closes the notices of cards that wait no more; opening a conversation closes its finished-work notice and its reminders. A tap on a stale one opens the conversation, where the card shows its answer.
9. **The count ("3 mail importanti") goes with the mail notices** in part 3. Here a second finished or failed task of the same conversation takes the first one's place. **2026-12-27 (review of Task 2):** a reminder has a tag of its own, `run-<conversation>-<run>`: its words are its content, and nothing replaces it.
10. **The notice opens the conversation the result was written in,** whichever that is. The main chat's design decides where that is; this plan does not.

## File structure

- New: `internal/push/runs.go`, `internal/push/presence.go`, `internal/push/names.go`, a migration, `web/src/settings/notifications/DeviceList.tsx`, `web/src/shell/useInUse.ts`, `web/src/shell/clearNotices.ts`.
- Changed: `internal/push/{devices,notices}.go`, `internal/db/queries/push.sql`, `internal/agui/push_api.go`, `cmd/aura/serve_push.go`, `internal/cron/{dispatch,dispatch_deps,dispatch_record}.go`, `web/src/settings/notifications/{pushApi,pushDevice}.ts`, `NotificationsPage.tsx`, `web/src/AppShell.tsx`, the i18n files.

---

### Task 1: See the devices, remove one, and none that hangs holds the others

**Files:** the migration, `push.sql`, `internal/push/{devices,names,notices}.go`, `internal/agui/push_api.go`, `DeviceList.tsx`, `pushApi.ts`, `pushDevice.ts`, `NotificationsPage.tsx`.

**Interfaces — produces:**
- Columns on `aura.push_devices`: `name text NOT NULL DEFAULT ''`, `reached_at timestamptz`, `failing_since timestamptz`, `removed_at timestamptz`.
- `func deviceName(userAgent string) string`: the browser (Edge, Samsung Internet, Opera, Firefox, Chrome, Safari, in that order of test) and the system (Android, iPhone, iPad, Windows, macOS, Linux) joined with ` · `; the part it does not know is left out; both unknown is `""`.
- `func (s *Store) Save(ctx, identityID string, d Device, renew bool) (added bool, err error)`; `ErrRemoved` for a renewal of a marked row.
- `func (s *Store) List(ctx, identityID string) ([]Listed, error)` with `Listed{ID, Name string; ReachedAt, FailingSince time.Time}`: no address and no key.
- `GET /api/push/devices` → `{"devices":[{"id","name","reachedAt","failingSince"}]}`; `PUT /api/push/devices/{id}?renew=1` → 409 `push_device_removed` for a marked row.

- [ ] **Step 1: failing Go tests.** `TestDeviceName` (table: the operator's Chrome on Android, Safari on iPhone and iPad, Edge on Windows, Firefox on Linux, `curl`, empty). In `store_integration_test.go`: `TestRemovedDeviceIsNotRenewed` (remove, renew → `ErrRemoved`, not in `Devices` nor `List`; save without renew → back), `TestGoneDeviceComesBackByItself` (410 → row gone, renew → added), `TestListTellsNoAddress` (the JSON holds neither endpoint nor keys), `TestAnotherPersonsDeviceIsNotListed`.
- [ ] **Step 2: run them, see them fail,** then the migration and `devices.go`. `Remove` sets `removed_at`; `ListPushDevices` and the queue's `EXISTS` skip marked rows.
- [ ] **Step 3: failing sweep tests:** `TestOneThatHangsHoldsNobody` (one device's service sleeps past the send's timeout; a second person's notice due at the same moment is told in under two seconds), `TestDeviceThatRefusesForSevenDaysIsDropped`, `TestASuccessClearsTheFailure`.
- [ ] **Step 4: implement:** the sweep runs eight loops over `ClaimPushNotice`, `sweepMax` shared; `tellDevice` writes `reached_at` with a success, `failing_since` with the first failure after one.
- [ ] **Step 5: failing web tests** for `DeviceList` (this device first and marked, the three states of a row, the question before another device goes, none before this one's own, an empty list draws nothing) and `pushDevice` (a start's renewal answered 409 drops the browser's subscription and reads `ready`).
- [ ] **Step 6: implement, run the gates, commit:** `Show the devices that get notifications and remove one`.
- [ ] **Step 7: E2E.** The list on the phone and on a computer with its names; the phone removed from the computer; a question from Aura then reaches no phone; Aura closed and opened on the phone does not bring it back; "Attiva" does.

### Task 2: Hear of a reminder and of finished work

**Files:** the migration (the notice's kinds), `push.sql`, `internal/push/{runs,presence,notices}.go`, `internal/cron/{dispatch,dispatch_deps,dispatch_record}.go`, `cmd/aura/serve_push.go`, `internal/agui/push_api.go`, `useInUse.ts`, `AppShell.tsx`.

**Interfaces:**
- Consumes: Task 1's sweep and devices.
- Produces: `push_notices.kind IN ('waiting','run')`, `ref` a run's id for the second.
- `type RunNotifier interface { QueueRun(ctx context.Context, identityID, runID string) error }`, declared in `internal/cron`, called after the outcome was written in the conversation.
- `type RunReader interface { Run(ctx context.Context, identityID, runID string) (RunNotice, error) }`; `RunNotice{ConversationID string; Kind RunKind; Text string}`; kinds reminder, finished, failed; a run that is gone answers a zero `ConversationID` and is dropped.
- `POST /api/push/in-use` → 204; `func (p *Presence) InUse(identityID string) bool`, true for two minutes after a ping. `DELETE /api/push/in-use` → 204, sent with `keepalive` when the page is hidden or closed; `func (p *Presence) Away(identityID string)`.

- [ ] **Step 1: failing cron tests:** a run is queued when its route is `stdout` and its record was written, for `reminder`, `agent_job` and `memory_tidy`; not for Telegram, WhatsApp or `none`, a system task, a mail sweep, a silent failure, an empty summary, a failed record, nor a failure that will be tried again.
- [ ] **Step 2: failing push tests:** the three notices' words and path (`/c/<conversation>`), a reminder's text cut at 120 characters on a rune and folded to one line, the task's goal never in the payload; dropped while in use; quiet hours hold a finished task and let a reminder and a failure through; `Tag` is `run-<conversation>` for a finished or a failed task and `run-<conversation>-<run>` for a reminder; a waiting notice is not touched by "in use".
- [ ] **Step 3: implement.** A failure to queue is a WARN and never a run's failure, as the record is.
- [ ] **Step 4: failing web test for `useInUse`:** pings at the first touch, then at most once a minute, none while hidden, unfocused or untouched for two minutes, none after a 503 `push_unavailable`; a page hidden or closed after a ping says so.
- [ ] **Step 5: implement, run the gates, commit:** `Tell the phone about reminders and finished work`.
- [ ] **Step 6: E2E.** A reminder to Aura with the phone locked: its text and the tap. A task that finishes with the cockpit closed: a notice without its goal. The same with the cockpit in use on the computer: none. "Non disturbare" over the hour: the finished task waits, a reminder does not.

### Task 3: No stale notice

**Files:** `web/src/shell/clearNotices.ts`, `AppShell.tsx`.

**Interfaces — produces:** `clearStaleNotices(waiting: readonly string[]): Promise<void>`, which closes shown notices tagged `waiting-<id>` whose conversation is not in `waiting`; `clearRunNotices(conversationID: string): Promise<void>`, which closes the notices whose tag is `run-<conversation>` or begins with `run-<conversation>-`, reminders included.

- [ ] **Step 1: failing tests:** a card answered elsewhere closes its notice when Aura comes in front and the pending list was read again; a list that could not be read closes nothing; one still waiting stays; opening a conversation closes its `run-<conversation>` notice and every reminder of its own (`run-<conversation>-<run>`), and no other; a notice of the mail client, with another tag or none, is never touched; a browser without `getNotifications` does nothing.
- [ ] **Step 2: implement** over the pending list the shell already reads; no new request.
- [ ] **Step 3: gates, commit:** `Clear the notices that no longer hold`.
- [ ] **Step 4: E2E.** A question reaches the phone and is answered on the computer; Aura opened on the phone from its icon, not from the notice: the notice is gone.

### Closing

- [ ] Final whole-branch review (`opus`), one fix wave, the push with CI green on its SHA.
- [ ] The verification file, a dated paragraph in `prd.md` with what the runs did not prove, the roadmap: this plan's row goes, "Phone notifications, part 2" becomes part 3 (the mail notices, their choice, the alert's buttons, the count, the line after three days unreached).

## Self-review

- **Spec coverage.** Here: the devices' list and "Rimuovi", reminders and results, the use of the cockpit, the quiet hours for them, a push service that does not answer. Part 3: mail notices and their choice, "Utile" and "Non utile", the count, moving the tasks that already run, "Le notifiche non arrivano al telefono".
- **Acceptance** 3, 4 (for results) and 5 are Tasks 1 and 2; 2, 8 and the mail part of 9 wait for part 3; 1, 6 and 7 were part 1's.
