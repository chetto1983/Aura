# Gofer serves Aura's identities: live runs on the lab VM (2026-12-02)

Plan: [2026-12-02-gofer-serves-aura-identities.md](../plans/2026-12-02-gofer-serves-aura-identities.md).
Spec: [2026-12-02-gofer-replaces-pim-design.md](../specs/2026-12-02-gofer-replaces-pim-design.md), §1-3.

## Task 1: Aura mounts a managed Gofer, and its token names the Gofer user

**Build under test**
- **Aura:** `fb6059e82` on the lab VM, applied by its updater. CI on that SHA went red on two counted inventories, the image list and the `internal/webauth` coverage baseline. Both are fixed in `7dec021c8`; that fix changes no code under test.
- **Gofer:** `ghcr.io/chetto1983/gofer:0.25.0-aura.1@sha256:f9eb17ec…6d4f`, built from fork `chetto1983/gofer` branch `aura` (`c827947e`). It adds managed-mode MCP with a trusted issuer, the user created on first sight, and `GOFER_TRUSTED_HOSTS`.

**How it ran**
- **Install:** the operator's own identity, signed in with the repo's auth helper. `mail` was installed with `POST /api/governance/mcp {"name":"mail","recipe":"mail"}`. The install probe answered `ok (65 tools)`.
- **Turns:** driven over `/agent/run`. Tool calls were read from `aura.tool_invocations`, not from the reply's text.
- **Gofer's system database:** read from a copy outside the container, which was then deleted.

| Measurement | Result |
|---|---|
| `aura-gofer` after the updater's apply | healthy, `127.0.0.1:8097->8090` |
| `AURA_GOFER_SECRET_KEY` on an install that predates it | written by `appliance_posture.sh` during the update, 64 hex characters. Gofer wrote no `secret.key` of its own, so the key existed before its first start |
| Turn 1, "che account di posta ho su mail?" | `tool_search` found `mail__list_accounts`; the call answered `{"accounts":[]}` in 167 ms |
| Gofer users after turn 1 | one user: id = the operator's identity UUID, username = the UUID without dashes, `webmail`, not admin, `active` |
| Gofer identities | one row: `oidc`, issuer `http://127.0.0.1:9080`, subject = the identity UUID |
| Per-user stores | one |
| `docker restart aura-gofer` | healthy again in about 8 s |
| Turn 2 after the restart, naming the `mail` connector | `mail__list_accounts` answered `{"accounts":[]}`. No new grant was requested by hand, and no call reached the PIM |

**With two mail connectors mounted, the agent answers from the one that has data.** In turn 1,
`mail__list_accounts` came back empty, so the agent called the PIM's `calendar__list_accounts` on its
own and answered with the PIM's three accounts. It said so only in a footnote. This is expected while
the PIM keeps serving (until plan 4), but a person asking about "mail" gets the PIM's accounts.
- **Later live runs** name the `mail` connector in the prompt, and their tool calls are checked
  against the PIM.
- **Plan 4** retires the second set.

**Gofer's managed setup is unclaimed.** The managed instance prints a one-time setup token in its
log and waits for an administrator at `/setup`. MCP works without it. The token is reachable only by
someone who can read the VM's Docker logs, and the port is bound to loopback. Claiming the setup
belongs to plan 2, together with the `/admin` routes.

## What Task 1 does not prove

- **Gofer reading the key set again after its restart.** Turn 2 succeeded, but Aura mints a fresh
  token every 5 minutes, so the run does not show whether the token it sent was the one from before
  the restart.
- **Isolation between identities.** Only the operator's identity ran; the second identity is Task 2.
- **Any tool except `list_accounts` reaching the user's own store.** The other tools still read
  Gofer's system database in managed mode until Tasks 2-3. For example, `update_settings` reads back
  the old value.
- **Risk gating of Gofer's tools.** No write ran, and `recipe:mail` has no tier table yet: Gofer's
  own tool annotations decide.
- **Cost of the 65-tool listing.** Tools reach the agent through `tool_search`; the size of the
  listing was not measured on this run.

## Task 2: the agent adds a mailbox, and it lands in that identity's own store (2026-12-03)

**Build under test**
- **Aura:** `e1336cedb`, applied by the VM's updater on the operator's click. CI was green on that SHA. It carries the pin bump `5a0ce2f84`.
- **Gofer:** `ghcr.io/chetto1983/gofer:0.25.0-aura.2@sha256:a46fa1ad…b293`, built from fork commit `700ed2ac`. Its MCP tools run through the routes of the server's own mode. In managed mode, the account tools read and write the calling user's own store. A panic in a tool call becomes a tool error instead of ending the process.

**Setup**
- **Mailbox:** a GreenMail container on the VM's compose network, holding a test mailbox at `aura-misura@aura-misura.test`. It serves plaintext IMAP on port 3143 and SMTP on 3025.
- **Gofer approvals:** Gofer's managed setup was claimed by a separate administrator, never the operator's identity. That administrator approved GreenMail's host as a private target and as plaintext, for IMAP and for SMTP.
- **PIM:** disabled for the run at the operator's request (`POST /api/governance/mcp/calendar/disable`). Aura's MCP registry is shared across identities, so the PIM was off for both identities.
- **Second identity:** one temporary test identity, allowed by the operator for this plan and purged at its end.

| Measurement | Result |
|---|---|
| Turn 1, the operator's identity, asked to add the mailbox "senza TLS" | The `add_account` approval card was raised (risk `destructive`). Claude approved it once. The call answered "IMAP requires an encrypted connection". The model had sent `imap_security: "none"`. |
| Why | Gofer's modes are `tls`, `starttls` and `plaintext`, but the tool's schema names only "tls or starttls". An agent cannot discover the value that an administrator's plaintext exception needs. The fix goes into Task 3's image. |
| Turn 2, same conversation, naming `plaintext` | Card approved once. `add_account` returned the account in 389 ms, mail sync on. `list_accounts` then listed it. |
| Where the account row is | In the operator's per-user store, `user_id` = the operator's identity, `imap_tls_mode` = `plaintext`. The system database holds 0 account rows. |
| The test identity's agent, asking for its accounts on `mail` | `mail__list_accounts` returned `{"accounts":[]}`. Its own per-user store exists and holds no account rows. |
| Gofer users | Three: the operator's identity, the administrator, and the test identity. The test identity was created the first time its token was seen. Neither identity is an administrator. |
| PIM calls during the run | 0 `calendar__*` rows in `aura.tool_invocations` from 07:15Z. Every tool call was `tool_search` or `mail__*`. |

**Approval cards Claude approved** (operator's rule for E2E test cards, 2026-11-30): two `mail__add_account` cards, both "Approve once", in the run's own test conversation.

## What Task 2 does not prove

- **Reading mail.** The mailbox was empty, and the read tools still answer from Gofer's system database until Task 3.
- **That the agent can add a plaintext server unprompted.** It needed the value named in the prompt, because of the schema gap above.
- **The risk level of `add_account`.** The card says `destructive` because `recipe:mail` has no tier table yet: ledger minor m11, which lands with the risk rows.
- **TOTP at the second identity's sign-in.** The test identity signed in with its password alone. Aura's sign-in route never asks for the TOTP code. That gap is recorded separately and is fixed after this task, at the operator's decision.

## Task 3: the agent reads its own mail, and nobody else's (2026-12-04)

**Build under test**
- **Aura:** `43a9c0b4c`, applied by the VM's updater. The Gofer pin `970a65dc6` reached the VM with `27121d86e`.
- **Gofer:** `ghcr.io/chetto1983/gofer:0.25.0-aura.3@sha256:2a07e6af…0fbe`, built from fork commit `4ea87245`. In managed mode, every MCP tool reads and writes the calling user's own store.

**Deploy**
- **Snapshot:** the `aura-gofer-data` volume was snapshotted with Gofer stopped.
- **Dry run:** the new image ran once against a copy of that snapshot, with no network.
- **The update:** the operator's click applied it. Gofer's log showed central 151→156 and both user stores 151→156.
- **Read back:** every store at 156, with the 4 action columns, both `idx_*_action` indexes, and empty queues. This matches the dry run.

**How it ran**
- **Mail:** one `[aura-misura]` mail was injected into GreenMail over SMTP from the VM. Its sender was `aura-misura-sender@aura-misura.test`, and its body carried a code.
- **Operator's identity:** turns over `/agent/run`.
- **Test identity:** turns over `/agent/run`, through the API only.
- **Evidence:** tool calls were read from `aura.tool_invocations`.

| Measurement | Result |
|---|---|
| Operator, "leggi l'ultima mail su mail" | `list_messages` was empty until the agent ran `sync_accounts` on its own. It then listed the mail, and `read_message "1"` returned the subject, the sender, the body with its code, and `date` `2026-12-04T10:16:56+01:00` (RFC 3339). |
| Test identity, `read_message "1"` (the operator's message id) | "no message with that ID" |
| Test identity, `list_messages` with the operator's account id | `{"messages":[],"total":0}` |
| Test identity, `list_accounts` | `{"accounts":[]}` |
| The test identity's first try, 09:17:47Z | All three calls failed closed with `oauth2: token expired and refresh token is not set`. Enabling `mail` at 09:16:53Z had minted a fresh first-party grant only for the operator. The test identity's grant was renewed at the keeper's next tick, 09:19:31Z, and the probes above ran after it. |

**Approval cards Claude approved:** none in this run; reads raise no card.

## What Task 3 does not prove

- **Writes against another identity's ids** (`tag_messages`, `mark_messages`). Only reads were probed live. The fork's `TestManagedMCPToolsCannotReachAnotherUsersMail` covers the writes, and ledger minor t3 records that this test should gain owner-succeeds and central-decoy rows.
- **Calendar and contacts reads in managed mode.** No calendar or address book was connected.
- **`update_event` and the series `respond_to_event`.** They still refuse in managed mode, failing closed; Task 4 fixes them.
- **The window after a shared recipe is enabled.** Up to one keeper tick (5 minutes), other identities' `mail` calls fail closed on an expired grant. This is recorded as a finding; the fix is not part of this task.

## Finding from Task 3, fixed: enabling a shared server renews every person's grant (2026-12-04)

**Fix:** `eb4c793ee`, live on Aura `4eb679d32`. A mount the operator waits on, on install or enable, now renews the first-party grants of every active person. Before, it renewed only the caller's grant.

**How it ran**
- **Before the enable:** `mail` had been disabled since about 09:30Z, so both identities' grants were expired (09:31Z and 09:34Z).
- **The enable:** the operator's identity enabled `mail` over the API at 11:11:21Z.
- **The call:** the test identity's agent then called `mail__list_accounts`.

| Measurement | Result |
|---|---|
| Grants after the enable | Both rows were rewritten within the enable request: the operator's at 11:11:21.670Z, the test identity's at 11:11:21.734Z, each expiring at 11:26:21Z. Aura's log shows both "self-issued a first-party grant" lines at the same moment. |
| The test identity's `mail__list_accounts`, seconds later | It answered with its own account. Before the fix, the same call failed with `oauth2: token expired and refresh token is not set` until the keeper's next tick. |

`mail` was disabled again afterwards.

**What this does not prove**
- **The install path.** Only the enable path ran; install goes through the same `MountNow`.
- **More than two people.** Only two identities exist on the VM.
- **A failure for one identity.** When one identity's renewal fails, the mount should still go ahead, with a warning in the log. The review traced that in code; it was not reproduced live.

## Task 4: every tool answers in managed mode, and the plan's closing run (2026-12-04)

**Build under test**
- **Aura:** `69bc2a5ef`.
- **Gofer:** `0.25.0-aura.4@sha256:a472f0e61aee4b0d93e9a91a3b64434e1d16f1eee09c04b21eeb87cbe0ab0b38`, fork `aura` at `42a74c06`.
- **The update:** applied by the VM's updater, done at 16:03Z. The build has no schema change, so there was no dry run.

**How it ran**
- **The operator's identity:** turns over `/agent/run` in one conversation. Claude approved each card once, with its explicit button. Model `claude-sonnet-5-5`.
- **The mailbox:** the GreenMail account the operator's agent added in Task 2.
- **The calendar:** a disposable Radicale (`tomsquest/docker-radicale:3.5.4.0`, auth `none`) on the compose network, outside `/opt/aura`. It was reached through `set_account_services` with `caldav_url`. Its host was approved in Gofer as a private target and for HTTP plaintext, as an administrator would approve it.
- **Seeded by Claude:**
  - a short plain-text message;
  - a three-day invitation series, organized by another GreenMail user;
  - in Radicale, one event of the operator's own.
- **Mailbox folders:** GreenMail has no Drafts or Sent folder until one is created over IMAP. The first `save_draft` answered "This account has no Drafts folder", so Claude created both folders over IMAP.

| Measurement | Result |
|---|---|
| `sync_accounts`, `list_messages`, `read_message` | the body `Prova breve T4, codice FWD-4417.` |
| `save_draft` then `discard_draft` | `saved`, then `discarded` |
| `tag_messages` with `aura-misura` | `updated: 1`; the IMAP keyword is on the server's copy. `[aura-misura]` was refused, because brackets are not allowed in an IMAP keyword. |
| `save_contact` (local), then `delete_contact` | created, `deleted: true`; a search then returns nothing |
| `send_message` to the account's own address | `sent`; it arrived in INBOX, with its copy in Sent |
| `forward_message` of the short message (I1) | `sent`. The INBOX and Sent copies carry `Prova breve T4, codice FWD-4417.` under the "Forwarded message" header. Before the fix, a message whose text equalled its preview was forwarded with the header alone. |
| `set_account_services` calendar on, `list_calendars`, `list_events` | the `aura-misura` calendar; the series' three dates, `needsAction` |
| `update_event` on the operator's event, from 10:00 to 11:00 Rome | `saved: true`. In aura.3 this tool refused in managed mode. |
| `respond_to_event` accepting the whole series, without `recipients` | refused: "recipients must be exactly the addresses this change emails: organizer@…" |
| The same call, with the organizer in `recipients` | `delivery: email`. All three dates show `accepted`; Radicale's copy has `PARTSTAT=ACCEPTED`; the organizer's mailbox received `Accepted: [aura-misura] serie invito`, `METHOD:REPLY`, with the series UID. |
| `delete_event` on the operator's event | `deleted: true`; the day is empty |
| `create_event` on the Radicale calendar | refused, before any request reached Radicale, with "Could not create the event. Check the calendar permissions". This is an upstream bug; see below. |

**The test identity, with the same ids (through its own agent)**

| Call | Result |
|---|---|
| `list_accounts` | only its own account, `51a59b24…`, on the same GreenMail mailbox; it was added during the recipients plan's run. The operator's account `1c4047a2…` is absent. |
| `read_message "2"` | "no message with that ID" |
| `read_event` with the series id | "no such event" |
| `list_events`, 9-16 December | empty |
| `list_tags`, `search_contacts` | an `aura-misura` tag and two contacts, all on its own account. They come from its own sync of the same external mailbox, where the keyword lives on the server. |

**Approval cards Claude approved, each once:**
- `mail__discard_draft`;
- `mail__save_contact`, after one malformed call was declined;
- `mail__delete_contact`;
- `mail__send_message`;
- `mail__forward_message`;
- `mail__set_account_services`;
- `mail__create_event`, which then failed as described;
- `mail__update_event`;
- `mail__respond_to_event`;
- `mail__delete_event`.

**Cleanup.** Every `[aura-misura]` message was deleted from both GreenMail mailboxes. The operator's event was deleted by the agent. `mail` was disabled again afterwards.

### Findings from the closing run

- **Upstream Gofer bug: managed-mode `create_event` on a CalDAV collection whose path holds a percent-escape (`%40`, as Radicale's email logins have).**
  - **Cause:** `createCalDAVCalendarEvent` clears `RawPath` when it appends the new resource, so `%40` becomes `@`. The managed request guard then compares the escaped path with the collection's and denies the request.
  - **Evidence:** measured with a Go probe; both lines are on upstream master.
  - **Next step:** a fix goes upstream as its own pull request.
- **Aura: deferred tools loaded in an earlier run lose their schema.**
  - **What happens:** a tool loaded by `tool_search` in an earlier run, and never called, is admitted by `everLoaded`, but is not declared in the API manifest. The model then calls it without a schema, and sends arrays as strings.
  - **Evidence:** `tag_messages` failed three times this way and `save_contact` once, each with "has type string, want null, array". The same calls passed after a `tool_search` in the same run.
  - **Containment:** it fails closed; the schema validation refuses the call.
- **Aura: `recipe:mail` has no tool tiering of its own.** Gofer's writes are open-world and not idempotent, so rule D-107 puts a card on `save_contact`, `set_account_services` and `create_event`. That is stricter than "gate only destructive" asks. It fails safe. It belongs to the plan that makes Gofer the default.

### What Task 4 does not prove

- **OAuth accounts.** No Gmail or Microsoft account ran through MCP. The R2 Microsoft case stays open.
- **The cockpit's connect flows, the day view, and the risk rows.** These belong to plans 2-4.
- **`create_event` in managed mode,** because of the upstream bug above. Its fix is verified by tests only until a later image carries it.
- **A guest-bearing `update_event` live.** The live event had no guests; the fork's tests cover the recipients check for guests.
- **Isolation between identities on different external mailboxes.** Both identities used the same GreenMail mailbox. The store-level isolation (ids, events) held, while server-side state, such as IMAP keywords, is shared by design.

## Gofer 0.25.0-aura.5: upstream up to schema 161, and the CalDAV create fix live (2026-12-07)

**What changed.** The fork's `aura` branch merged upstream twice:
- the admin foundations (schema 156–158);
- admin roles, and server exceptions and proxy access moved into policies (schema 159–161).

The CalDAV create fix (upstream PR cristianadrielbraun/gofer#195) is cherry-picked on top. The fork's shared-mailbox migration moves to 162. It runs the upstream policy tables' creation, by existence checks, before upstream's 157, because a database the fork marked 156 skips only upstream's 156. Aura pins the image by its index digest (`ff87d8ceb`, manifest `918ed0929`).

**Dry run first.**
- **Method:** a copy of the lab VM's stopped Gofer volume, from a snapshot taken before the update, run under the aura.5 image.
- **Migration:** the central store and both per-user stores went from 156 to 162 in under a second. The container was healthy and listening.
- **Data:** all 6 server exceptions landed in the policies, none dropped. They were private-target and plaintext entries for the test Radicale and GreenMail hosts, over http, imap and smtp. Each landed in `mail.private_servers` and `mail.unencrypted_servers`, with its `admin_revisions` markers.
- **Live service:** it stayed on aura.4 until the operator applied the update.

**Live update.** The operator applied it from the cockpit. Aura moved to `c787bfd0a`, and `aura-gofer` to 0.25.0-aura.5, healthy. The live migration matched the dry run: 156 to 162, with the same policies.

**The agent, through the real stack** (operator identity, `mail` enabled for the run):
- `list_accounts`, `list_calendars` and `list_messages` answered. The test inbox was empty, as left by the earlier cleanup.
- `create_event` on the Radicale test calendar, whose collection path holds `%40`, wrote the event. Under aura.4 the same call failed. The `.ics` landed in the collection at 09:00Z (10:00 Europe/Rome), with the `[aura-misura]` summary.
- The first attempt was refused, because the model sent a `request_id` that was not a UUID. The retry, with a valid UUID, succeeded, and Radicale held exactly one event afterwards.
- `delete_event` removed it, and the collection was empty again.

**Cards approved by the agent:** three, all for its own `[aura-misura]` test writes in this thread: `create_event` twice (the refused attempt and the retry) and `delete_event` once.

**Cleanup.** The test event was deleted, `mail` was disabled again, and no approval card was left pending.

**Plan teardown (2026-12-07, with the operator's permission):**
- **The operator's test account:** removed through the agent with `remove_account`, after one card approved by Claude.
- **The test identity:** purged, and its Gofer user deleted.
- **Gofer's Default policy:** the six test-host entries are gone.
- **The test servers:** the GreenMail and Radicale containers are removed.

`aura-gofer` stayed healthy, with 0 restarts.

**Finding (fork, Minor).** `create_event` passes a non-UUID `request_id` to Gofer's form unchanged. Only `create_event` takes a `request_id` from the model: `update_event` uses the one stored with the event's edit data. Gofer refuses it with a message written for its web UI ("reopen New event"), which tells an agent nothing. The cost is also an approval card spent on a call that cannot succeed. The MCP layer should validate it and say "must be a UUID, or omit it". It fails closed, and it will be fixed on the next fork commit that touches the file.

### What the aura.5 run does not prove

- **Sign-in policy enforcement on MCP tokens.** Required 2FA, session lifetime and "sign them out now" are upstream's new policies. Read-through of the code says the fork's MCP tokens outlive them, which is an open question for the operator. This run did not exercise it.
- **Upstream's admin roles and the new admin console.** Neither was driven through the UI.
- **Two upstream handler tests that depend on test order.** `TestCalendarGuestCalDAVSchedulingAndDurableFallback` and `TestCalDAVInvitationAddUpdateAndCancel` fail when run alone, with and without `-race`, on the fork's HEAD 48830709 and on upstream 1d17c000. They pass only inside the full package run. The defect is upstream's, and it is the tests' order, not a race. This run does not cover it.
- **OAuth accounts, and isolation between identities on distinct external mailboxes.** These remain open, as listed under Task 4.
