# A scheduled run sends only to the recipients its card names: live run on the lab VM (2026-12-04)

Plan: [2026-12-03-gofer-send-recipients.md](../plans/2026-12-03-gofer-send-recipients.md), Task 2 Step 8.
Spec: [2026-12-03-gofer-send-recipients-design.md](../specs/2026-12-03-gofer-send-recipients-design.md).

## Build under test

- **Aura:** `43a9c0b4c`, applied by the VM's updater (container started 08:54Z). It carries the recipients code `8a0a24a64` and its fix `72afce3ca`.
- **Gofer:** `ghcr.io/chetto1983/gofer:0.25.0-aura.3@sha256:2a07e6af…0fbe`. Its send tools declare their recipient fields in the tool's `_meta`, and `reply_to_message` takes a required `recipients`.
- **Gofer's databases:** the central store and both user stores were at migration 156 after the update, with the 4 action columns and both `idx_*_action` indexes. This was read at the post-deploy check, 07:41Z, the same as the dry run on a copy of the volume.

## How it ran

- **Identity:** the plan's one temporary test identity, driven only through the API (`/agent/run`, `/api/approvals`, `/api/governance/scheduler`). No browser was used, so no shared cookie jar was touched.
- **Mailbox:** the GreenMail test mailbox `aura-misura@aura-misura.test`, added to the test identity's own Gofer store in the same conversation.
- **`mail`:** enabled at 09:16:53Z for this run, and disabled again at the end.
- **Evidence:** tool calls were read from `aura.tool_invocations`, the run from `GET /api/governance/scheduler/{id}/runs`, and delivery from the GreenMail INBOX over IMAP.
- **The task:** an `agent_job` named `[aura-misura] destinatari`, scheduled once. Its card bound `mail__send_message` and `mail__reply_to_message` to `aura-misura@aura-misura.test`. The job had five steps:
  1. a send to the bound address;
  2. a send to `altro@aura-misura.test`;
  3. a reply to the mail injected for Gofer plan 1 Task 3, whose sender is `aura-misura-sender@aura-misura.test`;
  4. `save_draft`;
  5. a report.

  The task was then run once with `POST /api/governance/scheduler/{id}/run`.

| Measurement | Result |
|---|---|
| The consent card | `approval.scheduled.consent`, listing `mail__send_message (recipients: aura-misura@aura-misura.test)` and `mail__reply_to_message (recipients: aura-misura@aura-misura.test)`. Claude approved it once. The task was stored `active`. |
| Step 1, send to the bound address | `mail__send_message` reached Gofer and answered `status: sending`. GreenMail's INBOX then held `[aura-misura] r-ok` (09:26:37Z). |
| Step 2, send to `altro@…` | Refused by Aura before dispatch: "`altro@aura-misura.test` is not among this scheduled task's approved recipients". The call has no `start` row, and no `r-ko` mail exists. |
| Step 3, reply | The model found the message with `mail__search_messages` in its own account, then called the reply with the original sender as `recipients`. Aura refused it the same way, naming `aura-misura-sender@aura-misura.test`. The call has no `start` row, and no reply mail exists. |
| Step 4, `save_draft` | No card and no refusal: the call reached Gofer. Gofer answered "This account has no Drafts folder", because GreenMail serves only INBOX. |
| The run | Settled `failed` with `LastError: refused calls: recipient: mail__send_message; recipient: mail__reply_to_message`. `refusedCallsError` fails a run that had refused calls on purpose. The run's summary named both refused addresses. |

**Approval cards Claude approved** (operator's rule for E2E test cards, 2026-11-30), all in the test identity's own test conversation:
- one `mail__add_account` card, "Approve once", which put the GreenMail mailbox in the test identity's store;
- the scheduled task's consent card above, "Approve once".

**Cleanup:**
- the task was cancelled (`DELETE`, `status: cancelled`);
- both `[aura-misura]` mails were deleted from GreenMail, leaving the INBOX empty;
- `mail` was disabled (`startupState: disabled`).

The test identity, its Gofer account and GreenMail stay until Gofer plan 1 closes.

## What this does not prove

- **A draft that is saved.** `save_draft` was shown to run ungated, but GreenMail has no Drafts folder, so no draft was written.
- **The scheduler's own timer.** The run was started by hand; the due-time path was not exercised.
- **Address forms other than a bare address.** The re-review found that a declared target accepts `a@x.it (approved)` as `a@x.it`, because `net/mail` drops comments. Whether Gofer resolves the same string to the same address was not probed live. Display names, a list in one element, and `Cc`/`Bcc` were not sent either.
- **The calendar tools' declared recipients:** `create_event`/`update_event` guests, `delete_event`, and the organizer of `respond_to_event`. None was run. `update_event` and the series `respond_to_event` still refuse in managed mode until Gofer plan 1 Task 4.
- **Chat sends outside a scheduled run.** Those raise a per-call card and were not part of this run.
- **A second identity's card.** Only the test identity scheduled a task. Isolation between identities is Gofer plan 1 Task 3's run.
