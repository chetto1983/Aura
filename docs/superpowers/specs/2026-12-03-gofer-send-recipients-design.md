# Gofer's sends declare their recipients, and a run's consent binds them (2026-12-03)

## Intent

A scheduled run may send only to the recipients on its consent card. This is the rule in
`2026-12-01-scheduled-task-trial-consent-design.md`: "the consent binds destructive calls only".
It holds for the PIM: on 2026-12-03, on the lab VM, a send to an address not on the card was
refused with `recipient` (`docs/superpowers/verification/2026-12-01-trial-consent-core.md`,
Task 4b).

It does not hold for Gofer (`recipe:mail`).
- **Why.** `internal/consent/destinations.go` `outboundFields` has no row for Gofer's sends.
- **At scheduling.** `task schedule` refuses to take recipients for them ("sends nothing to a
  person"), so the card cannot show who gets the mail.
- **In the run.** The gateway never checks the recipient. A run steered by injected content could
  send mail to anyone.

The gap was found by the trial-consent session and handed to the Gofer session by the operator.
Until it is closed, Gofer stays disabled on the lab VM (operator, 2026-12-03).

## Decisions (operator, 2026-12-03)

- **The fix lives in Gofer, not in more hand-written rows in Aura** ("è da fare in gofer, basta
  mettere pezze in Aura").
- **`save_draft` is a plain write.** It sends nothing, so it needs no card ("Scrittura normale").
- **The design below was approved** ("ok vai con il design").

## Threat before defence

- **What it protects:** the people a scheduled run can send mail to.
- **From whom:** content the run reads, for example a mail carrying instructions that steer the
  model to send or reply to an attacker.
- **What already contains it:** nothing for Gofer. The sandbox box does not cover a send made
  through an MCP server.

`reply_to_message` is the worst case. Its recipients are computed by Gofer from the original
message, so a reply to an injected mail goes back to its sender, the attacker. Aura cannot see
that address in the call's arguments.

## What exists (inventory, 2026-12-03)

**Aura**
- **The recipient check.** `consent.Recipients` and `RecipientsOutside` read a call's recipients
  from argument fields chosen by a hand-written table keyed by (recipe, tool).
- **Callers.** `internal/agent/tools/task_consent_subjects.go` (`ConsentTarget`, plus three
  calls) and `internal/gateway/consent.go:105`.
- **The bridge.** `internal/agent/mcptools/bridge.go:175` builds each tool's `tools.Spec`.
- **How Gofer's tools are graded.** `recipe:mail` has no risk table, so they are graded by their
  annotations (`classifyToolRisk`). Gofer's `sends` annotation (`DestructiveHint:false`,
  `OpenWorldHint:true`, not idempotent) meets `unsafeToRepeatBeyondAura`. So `send_message`,
  `reply_to_message`, `forward_message` and `save_draft` are all Destructive.

**go-sdk v1.9.0**
- `mcp.Tool` has `Meta` (`_meta`).
- The MCP spec's `ToolAnnotations` has only the readOnly, destructive, idempotent and openWorld
  hints. Nothing in it names recipients.

**Gofer fork** (`mcp_tools_mail_write.go`)
- `send_message` and `save_draft` take `to`, `cc` and `bcc`. A send uses the arguments' addresses
  even with `draft_id`, and refuses a send with none.
- `forward_message` takes `to` and `cc`.
- `reply_to_message` takes only `cc`. Its `To` is computed from the original's sender, plus its
  `To`/`Cc` with `reply_all`, or the original's `To` when the user sent it.

## LibreChat / Hermes

- **Hermes Agent** (`D:/tmp/hermes-agent`): a send plugin declares how its target is checked
  (`validate_target_ref_fn`, `tests/gateway/outbound/test_send_message_plugin_extensibility.py`).
  The core gateway calls that check with no per-platform code. Its unbroker emailer refuses a
  recipient outside an allowlist (`optional-skills/security/unbroker/scripts/emailer.py:128`).
  **Aura takes:** the sender declares where its recipients are, and the core checks them
  generically.
- **LibreChat** (`D:/tmp/LibreChat`): its mail is the server's own `sendEmail` for password resets.
  It has no agent send bound to recipients, so there is nothing to take.

## Approaches considered

1. **The tool declares its recipient fields in `_meta`, and Aura reads them generically
   (chosen).** It works for any MCP server that declares them, and adds no per-recipe row.
2. **More rows in `outboundFields` for `recipe:mail`.** Rejected by the operator. It also cannot
   fix `reply_to_message`, whose recipients are not in its arguments.
3. **Aura resolves a reply's recipients by reading the original message first.** This makes a
   second, cross-tool call inside the gateway, and copies Gofer's reply logic into Aura.
4. **Refuse `reply_to_message` in every run.** Automatic replies would lose their threading.

## The design

**Gofer (fork `aura`, on top of the upstream merge with migration 156)**

1. **Declared fields.** Each tool that sends to people carries
   `_meta: {"recipient_fields": [...]}`, listing the argument fields whose values are addresses.
   A value is `"Name <a@b>"`, `"a@b"`, or a list of them.
   - `send_message`: `["to","cc","bcc"]`.
   - `forward_message`: `["to","cc"]`.
   - `reply_to_message`: `["recipients","cc"]`.
   - A calendar tool that makes Gofer email attendees (an invitation, an update, a cancellation, an
     RSVP) declares the fields that name them. Whether any does is measured in the fork before the
     tag. The result goes in the verification file.
2. **`reply_to_message` gets a required `recipients` field.** It holds the addresses the reply goes
   to, as read from the message (`get_message`).
   - Gofer computes the recipients as it does today and compares them, as lower-cased address sets,
     with `recipients`. On any difference it refuses before sending, and names the addresses it
     would have used.
   - The field is required on every call, not only in runs. If it were optional, a call with only
     `cc` would leave the computed sender unchecked, and that is the attack.
3. **`save_draft` carries `OpenWorldHint:false`.** Aura's annotation fallback then grades it
   Mutating, not Destructive. `reply_to_message` and `forward_message` with `draft_only` keep their
   send annotation, and stay bound.
   - **Corrected 2026-12-03 by the Task 1 review, measured in the fork.** "A draft stays in the
     owner's mailbox" is false for a draft with a scheduled send. `save_draft` on the `draft_id` of a
     `send_message` with `send_at` rewrites the queued envelope: `refreshPendingOutgoingSend`, and
     the managed twin `user_compose.go`.
   - So `save_draft` refuses a `draft_id` whose message has an outgoing send that is pending or
     sending. To change the send, first cancel it (`get_send_status` with `cancel`), or send the
     draft with `send_message`, whose recipients are bound. With that refusal, a draft really does
     stay in the owner's mailbox, and the plain-write grade holds.

**Aura**

4. **The bridge reads the fields.** It copies `_meta.recipient_fields` into a new runtime-only
   `tools.Spec.RecipientFields []string` (`json:"-"`), for every server.
   - A malformed value is refused at mount, for that tool. Failing closed here means the tool
     stays Destructive. A malformed value is a key that is present but not a list of non-empty
     strings.
5. **Consent reads the fields generically.**
   - `consent.Target` gains `RecipientFields []string`. `tools.ConsentTarget` fills it from the
     spec: one line, in the trial-consent session's file, agreed with them.
   - `IsOutbound`, `Recipients` and `RecipientsOutside` keep their signatures. They use the
     declared fields when present, and otherwise the existing table, which stays for the PIM and
     WhatsApp until those servers declare.
   - The table's key becomes an internal (recipe, tool) struct, because a `Target` holding a slice
     is no longer comparable.
6. **The image pin.** `compose.yaml` moves Gofer to the new fork tag and its digest, and
   `scripts/payload_manifest.txt` is regenerated.

**Calendar tools email people too (measured 2026-12-03, operator's decision the same day).**
- **What was measured.** Task 1 found that Gofer's calendar tools send mail to people:
  - On CalDAV and JMAP without server scheduling, Gofer queues iTIP REQUEST and CANCEL over its
    own SMTP (`calendar_meeting_caldav.go`, `calendar_notification.go`).
  - On Google and Outlook, Gofer asks the provider to send.
- **Where the recipients are.**
  - `create_event` and `update_event` name the people in `guests`.
  - Three calls email people their arguments do not name:
    - `delete_event` cancels to every guest;
    - `respond_to_event` answers the organizer, who can be an attacker who sent the invitation;
    - `update_event` without `guests` notifies the existing guests.
- **The operator chose the reply's pattern** ("Campo 'recipients'").
  - Each calendar call that would email anyone takes a `recipients` field. Gofer computes everyone
    it will email, cancellations to removed guests included, and refuses on any difference.
  - `create_event` declares `["guests"]`.
  - `update_event`, `delete_event` and `respond_to_event` declare `["recipients"]`.
  - A calendar call that emails nobody (an event with no guests) needs no `recipients`.
- **Aura's side changes with it.** For a tool with declared fields, a call that names no recipient
  is not an error. The server has already refused any call that would email someone not named.
  The `errNoRecipient` refusal stays for the hand-written rows (PIM, WhatsApp).
- **The user's own addresses** may appear in `recipients` without being refused. The reply does
  not go to them, so naming one widens nothing.

## Calls made here (the operator can overturn them)

- **The `_meta` key is `recipient_fields`, with no prefix.** The MCP spec allows unprefixed
  `_meta` keys. A vendor prefix would tie Gofer's upstream to Aura.
- **A reply's `recipients` is required, which changes Gofer's chat behaviour.** In chat, the model
  must also read the message before replying. That is the price of a check that cannot be skipped.

## Acceptance

**Gofer, in the fork**
- `tools/list` shows `_meta.recipient_fields` on the three sends.
- A reply whose `recipients` differ from the computed set is refused, and nothing is sent.
- A reply whose `recipients` match is sent.
- `save_draft` advertises `OpenWorldHint:false`.

**Aura, unit**
- A bridged tool with `_meta.recipient_fields` reaches `Spec.RecipientFields`. A malformed value
  leaves the tool Destructive and without fields.
- `consent.Recipients` reads the declared fields.
- `task schedule` takes recipients for Gofer's `send_message`.

**Live on the lab VM**
- The tasks run as the plan-scoped test identity, through the real agent.
- A scheduled run's card lists `send_message` with a test recipient, then:
  - a send to that recipient goes out;
  - a send to another address is refused `recipient`.
- A reply in a run whose `recipients` are not on the card is refused.
- `save_draft` in a run raises no card.
- Writes are `[aura-misura]` on GreenMail only, and are deleted afterwards.

## What this does not cover

- **The PIM and WhatsApp rows.** They stay in the table until their servers declare
  `recipient_fields`.
- **A server that sends to people without declaring anything.** The check cannot see that send.
  It stays Destructive, so a run needs it on the card, but the card cannot bind its recipients.
  This is the same as today for any undeclared server.
