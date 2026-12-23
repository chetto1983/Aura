# Notifications on the phone, part 1: turn them on, and hear when Aura waits. Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** A person turns notifications on in the cockpit with one press, and from then on their locked
phone tells them when an approval, a question or a draft waits for them; a tap opens it.

**Architecture:**
- A package `internal/push` owns the install's key pair, the devices, the queue and the sending.
- Three routes under `/api/push` serve the key and save or remove the caller's device.
- `internal/askuser.Store` writes a queue row in the statement's own transaction when it writes a pause; a
  sweeper in `aura serve` sends what is due.
- The generated `/sw.js` gains a push part, kept in its own file. A section in Settings → Profile turns the
  device on and off, and says what to do where it cannot work.

**Tech Stack:** Go 1.27, Postgres (`aura.*`, sqlc, RLS by identity), `github.com/SherClockHolmes/webpush-go`
v1.4.0, `internal/secret.Sealer`, `internal/conversations.Sweeper`; React 19, TanStack Query, the service
worker built by `web/vite.config.ts`.

**Spec:** [docs/superpowers/specs/2026-12-23-push-notifications-design.md](../specs/2026-12-23-push-notifications-design.md)
(approved by the operator on 2026-12-23). Part 2 (mail notices and their choice, the alert's two buttons,
reminders and task results, the cockpit in use, the count, the devices' list) is a plan of its own, after
this one is live.

## Global Constraints

- No file above 600 lines. No new environment variable.
- Never in a notification, a log line or an error: a mail's subject, sender, address or text, a question's
  words, a tool's arguments, a device's endpoint or keys. A log names the notice's id, the push service's
  host and the status.
- An endpoint is accepted only when it is `https`, has no port or user info, and its host is
  `fcm.googleapis.com` or ends in `.push.services.mozilla.com`, `.push.apple.com` or `.notify.windows.com`.
  The sending client follows no redirect and gives up after 10 seconds.
- The payload is Declarative Web Push: `{"web_push":8030,"notification":{"title","body","navigate","lang":"it","tag"}}`.
  `navigate` is absolute, on the origin the device subscribed from. Records are 2048 bytes.
- Copy on the locked screen, exactly:

  | What waits | title | body |
  |---|---|---|
  | a gateway approval | `Aura aspetta la tua conferma` | the record's `Title` (the tool's declared title); empty when it has none |
  | a message draft to review | `Una bozza da rivedere` | empty |
  | anything else | `Aura ha una domanda per te` | empty |
  | the device was just turned on | `Notifiche attive` | `Da qui Aura ti avvisa anche quando è chiusa.` |

- A pause is told 20 seconds after it was written, and only if nobody answered it. It is worth sending for
  24 hours. One notice per conversation shows at a time: the tag is `waiting-<conversation id>`.
- "Non disturbare" holds these notices (`cron.QuietHours.End`). A held one is looked at again within 5
  minutes, so a changed window counts.
- Interface copy in Italian and English, through i18n; the Italian is the spec's, word for word.
- Each task ends with its E2E on the lab VM (`bash scripts/lab_vm_deploy.sh aura`, in WSL, no push), on the
  operator's phone and hostname where the step says so, and a stop for the operator. One push at the end.

## Review Focus

1. Another person signs in on the same browser: the first one's notices must stop there. Pinned in Task 1
   (`TestSaveMovesADeviceBetweenPeople`).
2. The push service's own answer: 404 and 410 remove the device, 403, 429 and 5xx do not. Pinned in Task 2.
3. The question is closed without an answer (measured: `default`): the switch goes back and can be pressed
   again. Pinned in Task 1's section test.
4. A pause answered on the computer in the same second the sweep runs: nothing goes out after the answer was
   committed. Pinned in Task 2 (the state is read in the sending step, after the row is claimed).
5. Two presses at once (measured: two subscriptions from one phone): one device, one notice. Pinned in Task 1.

## Decisions taken while writing this plan

1. **The queue holds no words.** A row is an id, a kind and a pause's token. The text is made when it is
   sent, from the pause and its record, in the same read that checks the pause is still open. Nothing private
   is stored twice, and an answered pause cannot be told.
2. **No row without a device.** The insert is an `INSERT ... SELECT` that finds the person's devices; with
   none it writes nothing, so an install that never turns this on has an empty table.
3. **The queue has no RLS**, as `aura.pending_notifications` has none (0087): a daemon reads it across
   people, and it holds only ids. The devices have RLS, and each send reads them in its person's scope.
4. **A device that changes hands** meets the unique index on its endpoint's hash, in a row RLS hides. A
   `SECURITY DEFINER` function deletes by that hash and nothing else; the endpoint is the browser's own secret.
5. **The contact the push services ask for** (RFC 8292 `sub`) is the origin the device subscribed from,
   which is the person's own public address. No mail address leaves the install.
6. **A tool's title is in the server's language** ("Send a message"), as the panel shows it. Translating it
   would be a table per server, which the operator refused (2026-12-14).
7. **A changed `AURA_AUTHULA_SECRET`** makes the stored pair unreadable: a new pair replaces it. The page
   compares the key at each start and subscribes again when it differs.

## File structure

| File | Responsibility |
|---|---|
| `internal/db/migrations/<next>_push_devices.{up,down}.sql` | keys, devices, the claim function |
| `internal/db/migrations/<next>_push_notices.{up,down}.sql` | the queue |
| `internal/db/queries/push.sql` | all their queries |
| `internal/push/keys.go` | the install's key pair |
| `internal/push/devices.go` | save, remove, list; the endpoint rule |
| `internal/push/send.go` | one message to one device |
| `internal/push/notices.go` | the sweep: claim, read, word, send |
| `internal/agui/push_api.go` | the three routes |
| `cmd/aura/serve_push.go` | wiring |
| `web/pwa/push-worker.js` | the worker's push part, appended to the generated `/sw.js` |
| `web/src/settings/notifications/pushDevice.ts` | what this browser can do; subscribe, unsubscribe, keep saved |
| `web/src/settings/notifications/pushApi.ts` | the three calls |
| `web/src/settings/notifications/DeviceNotificationsSection.tsx` | the switch and its sentences |
| `web/src/chat/NotifyOffer.tsx` | the offer in the chat |

---

### Task 1: Turn a device on

**Files:**
- Create: the first migration, `internal/db/queries/push.sql`, `internal/push/{keys,devices,send}.go` and tests,
  `internal/agui/push_api.go` and test, `cmd/aura/serve_push.go`, `web/pwa/push-worker.js` and its test,
  `web/src/settings/notifications/{pushDevice.ts,pushApi.ts,DeviceNotificationsSection.tsx}` and tests,
  `web/src/i18n/resources.settings.push.ts`
- Modify: `internal/agui/server.go`, `internal/agui/server_routes.go`, `internal/agui/idempotency_http.go`,
  `cmd/aura/serve_agui.go`, `cmd/aura/serve_webui_routes.go` (as `quietHoursRoute`), `go.mod`, `web/vite.config.ts`,
  `web/src/settings/SettingsWorkspace.tsx`, `scripts/coverage_package_policy.json` (`internal/push`: `target`)

**Interfaces — Produces:**

```go
package push

type Device struct{ ID, Endpoint, P256dh, Auth, Origin, Name string }
type Message struct{ Title, Body, Path, Tag string; Urgent bool; TTL time.Duration }

var ErrEndpoint = errors.New("push: not a browser push service")
var ErrGone = errors.New("push: the device is gone")

func New(pool *pgxpool.Pool, authulaSecretHex string) (*Store, error)
func (s *Store) PublicKey(ctx context.Context) (string, error)             // makes the pair the first time
func (s *Store) Save(ctx context.Context, identityID string, d Device) error
func (s *Store) Remove(ctx context.Context, identityID, deviceID string) error // a missing one is nil
func (s *Store) Devices(ctx context.Context, identityID string) ([]Device, error)
func (s *Store) Send(ctx context.Context, d Device, m Message) error        // ErrGone on 404 and 410
```

```
GET    /api/push/key            -> 200 {"publicKey"} · 503 push_unavailable
PUT    /api/push/devices/{id}   {"endpoint","keys":{"p256dh","auth"},"name"} -> 204 · 400 push_device_invalid
DELETE /api/push/devices/{id}   -> 204
```

```ts
export type PushSupport = 'ready' | 'on' | 'blocked' | 'address' | 'home-screen' | 'unsupported';
export function readPushSupport(): Promise<PushSupport>;
export function turnOnPush(): Promise<PushSupport>;   // asks for the permission inside the press
export function turnOffPush(): Promise<void>;
export function keepPushSaved(): Promise<void>;       // at each start; silent
```

Tables: `aura.push_keys` (one row: `public_key`, `private_key_enc`), `aura.push_devices` (`identity_id`,
`device_id` uuid, `endpoint_enc`, `endpoint_hash` unique, `p256dh`, `auth_enc`, `origin`, `name` ≤ 80
characters, `created_at`, `last_sent_at`; key `(identity_id, device_id)`; RLS as `aura.mail_follows`; `ON DELETE
CASCADE` from the identity), and `aura.push_claim_endpoint(hash bytea)`.

- [ ] **Step 1: Failing Go tests.**
  - `TestEndpointRule`: accepted, one host of each service; refused, `http`, a port, user info, an IP,
    `fcm.googleapis.com.evil.example`, `evil-push.apple.com.example`, an empty string.
  - `TestPublicKeyIsMadeOnce` (`db_integration`): 8 callers race, one key; a second store reads the same; a
    store with another secret replaces it.
  - `TestSaveMovesADeviceBetweenPeople` (`db_integration`): A saves an endpoint, B saves the same one; A has no
    device, B has one; the same id saved twice is one row.
  - `TestDevicesAreTheirPersonsOwn` (`db_integration`): B can neither list nor remove A's device.
  - `TestSendSaysOnlyWhatItCarries`: against an `httptest` push service that decrypts with the device's keys:
    the payload is the constraint's JSON with an absolute `navigate`, the record is at most 2048 bytes, the
    `sub` is the device's origin, a redirect is not followed. 404 and 410 give `ErrGone`; 403, 429 and 500 give
    another error that names host and status and not the endpoint.
  - `TestPushRoutes`: 503 without a store; 400 on a bad endpoint, a bad id, an extra field, an `Origin` that is
    not the request's host; the origin saved is the request's; 204 on both writes; the first save of a device
    sends "Notifiche attive" once, a repeated save does not, and a failed send does not fail the save.
- [ ] **Step 2: Run them** (`go test -race -count=1 -run 'Endpoint|PublicKey|Device|Send|PushRoutes' ./internal/push/ ./internal/agui/`,
  and with `-tags db_integration`) → FAIL.
- [ ] **Step 3: Implement the Go side.** `serve_push.go` wires the store as `serve_quiet_hours.go` does.
- [ ] **Step 4: Run them** → PASS.
- [ ] **Step 5: Failing web tests.**
  - `push-worker.test.ts`, the file run in a fake worker scope: a push shows title, body and tag; a payload that
    is not Aura's shows "Aura"; a tap focuses an open window and posts `{type:'aura:open', path}`, else opens
    one; an address of another origin opens `/`; `pushsubscriptionchange` subscribes again with the same key.
  - `pushDevice.test.ts`: a `SecurityError` from `register` is `address`; `denied` is `blocked`; `default` after
    the question is `ready`; an iPhone tab is `home-screen`; two `turnOnPush` at once make one call; a key that
    changed subscribes again in `keepPushSaved`.
  - `DeviceNotificationsSection.test.tsx`: the switch follows the state; each other state shows its sentence and
    no switch; a refusal by the server is said and leaves the switch off; nothing is drawn on 503.
- [ ] **Step 6: Run them** (Windows, `npx vitest run` on the three files) → FAIL. **Step 7: Implement.**
  `vite.config.ts` appends `web/pwa/push-worker.js` to the worker it writes. `AppShell` calls `keepPushSaved` at
  start and follows `aura:open`; it sits at the line cap, so both live in a hook under `web/src/shell/`.
- [ ] **Step 8: Run them** → PASS, with typecheck, lint and knip. Rebuild `internal/webui/dist`.
- [ ] **Step 9: Commit**: "Turn a phone's notifications on from the cockpit".
- [ ] **Step 10: VM E2E.** The operator opens Impostazioni → Profilo on the phone, at their own hostname, and
  presses the switch: "Notifiche attive" arrives. Off, on again: once more, one device in the table. From the
  LAN address in Chrome the switch is replaced by the address sentence. Record, **stop for the operator.**

### Task 2: Hear that Aura waits

**Files:**
- Create: the second migration, `internal/push/notices.go`, `internal/push/notices_test.go`,
  `internal/push/notices_integration_test.go`
- Modify: `internal/db/queries/push.sql`, `internal/askuser/store.go` (`Insert` and `InsertTx`), `cmd/aura/serve_push.go`,
  `cmd/aura/serve.go` (start and drain the sweeper, as `newApprovalExpirySweeper`)

**Interfaces — Consumes:** `Store.Devices`, `Store.Send`, `ErrGone` (Task 1); `toolapprovals.Store.Titles`;
`cron.QuietHours.End`. **Produces:**

```go
type Waiting struct{ Open bool; ConversationID string; Kind WaitingKind; Title string }
type WaitingReader interface {
	Waiting(ctx context.Context, identityID, pauseToken string) (Waiting, error)
}
func (s *Store) NewSweeper(read WaitingReader, quietEnd func(context.Context, string) (time.Time, bool)) *conversations.Sweeper // every 5 s
```

`aura.push_notices`: `id`, `identity_id` (cascade), `kind` (`waiting`), `ref` (the pause's token), `due_at`,
`expires_at`, `attempts`, unique `(kind, ref)`. A sent, stale or expired row is deleted.

- [ ] **Step 1: Failing tests.**
  - `TestAPauseQueuesOneNotice` (`db_integration`): `Insert` and `InsertTx` each write one row due 20 seconds
    later for a person with a device, and none for one without; a rolled-back pause leaves none.
  - `TestSweepSaysWhatWaits`: a table over the four kinds of pause and the constraint's copy; the path is
    `/c/<conversation id>`, the tag is the conversation's, urgent, TTL what is left of the 24 hours.
  - `TestSweepIsSilentOnAnAnsweredPause`: answered before the sweep, and answered between the claim and the send.
  - `TestSweepHoldsInQuietHours`: nothing goes out, the row is due again in 5 minutes or at the window's end,
    whichever is first; sent after it if still open.
  - `TestSweepAnswersThePushService`: `ErrGone` removes the device and the others still get theirs; another
    error tries again after 30 s, 1, 2, 4 minutes and then every 5 until `expires_at`; a person with two devices
    where one failed is not told twice on the other.
  - `TestTwoSweepsSendOnce` (`db_integration`): two at once, one notice (`FOR UPDATE SKIP LOCKED`).
  - `TestSweepLogsNoWords`: the log of a failed send holds neither the title nor the endpoint.
- [ ] **Step 2: Run them** → FAIL. **Step 3: Implement.** **Step 4: Run them** → PASS, with
  `go test -race -count=1 ./internal/askuser/` and its `db_integration` tier.
- [ ] **Step 5: Commit**: "Tell a locked phone that Aura waits for its person".
- [ ] **Step 6: VM E2E.** With Aura closed and the phone locked:
  - a `[aura-misura]` mail to the operator's own address waits for approval: the notice, the tap, the card,
    approved there, the mail arrived;
  - a question from Aura: the notice, the tap, the answer;
  - a card answered within 20 seconds on the computer: no notice;
  - "Non disturbare" on now: no notice; off again: it comes within 5 minutes if it still waits;
  - the operator reads the locked screen: no mail's words. Ask one by one whether the screen was locked and
    whether it rang, which the spike left open.

  Record, delete the mails, **stop for the operator.**

### Task 3: The offer, and leaving

**Files:**
- Create: `web/src/chat/NotifyOffer.tsx` and test
- Modify: where the approval cards are drawn in the chat, `web/src/shell/useLogoutSession.ts` and test,
  `web/src/i18n/resources.settings.push.ts`

**Interfaces — Consumes:** `readPushSupport`, `turnOnPush`, `turnOffPush` (Task 1).

- [ ] **Step 1: Failing tests.**
  - `NotifyOffer.test.tsx`: shown once an approval or a question was raised in this browser, and only when the
    state is `ready`; "Attiva" turns it on and hides it; "Non ora" hides it for good in this browser; a question
    closed without an answer leaves it there; storage that refuses does not break the chat; not shown while a
    card waits, so it never sits between a person and what they must decide.
  - `useLogoutSession`: signing out removes this device first, then ends the session; a removal that fails does
    not stop the sign-out.
- [ ] **Step 2: Run them** → FAIL. **Step 3: Implement**, with the copy "Vuoi che ti avvisi anche ad Aura
  chiusa?", "Attiva", "Non ora". **Step 4: Run them** → PASS. Rebuild the dist.
- [ ] **Step 5: Commit**: "Offer notifications when something first waits".
- [ ] **Step 6: VM E2E.** On the phone, with the switch off: answer a card, the offer appears, "Attiva" works.
  Sign out on the phone, raise a card from the computer: nothing arrives. Sign in and turn it on: it arrives.
  Record, **stop for the operator.**

### Task 4: Close

- [ ] PRD: a dated paragraph in §15 with what was measured (the spike and the live runs) and what was not.
- [ ] The dead-code gate, the coverage of `internal/push` at or above 85% on its full tags, knip.
- [ ] One whole-branch review on `opus`, then its fixes with a scoped re-review.
- [ ] Push once, CI green on the pushed SHA. Then part 2 gets its plan.
