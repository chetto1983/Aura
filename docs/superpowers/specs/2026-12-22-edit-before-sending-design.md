# Edit a message before it goes out — design

- **Date:** 2026-12-22
- **Status:** built and live since 2026-12-24 (`1292c9ebe`). Direction and the two WhatsApp changes approved by the
  operator on 2026-12-22. [What was checked](../verification/2026-12-23-edit-before-sending.md); what is left is in the
  [roadmap](../ROADMAP.md).
- **Comes from:** the operator, 2026-12-22, looking at Muse: "quello che manca è la modifica delle
  mail e delle decisioni come muse.ai", then "sì, ma non solo per le mail, per tutti i messaggi che
  vanno fuori".
- **Builder check:** done on 2026-12-22 against the code. It corrected what may be removed for
  WhatsApp, which calls count as a message, and what the history shows; it added the read of whole
  values and who makes a conversation go on after a decision in the panel.
- **Lands:** after `2026-12-22-compact-cards-design.md` is built and pushed. It uses that card.

## Why

Today a mail can only be approved or refused. To change one word the person refuses, explains the
change in chat, and waits for a second card. A WhatsApp message can be edited, but in another card,
with another store and other rules.

Measured on the lab VM on 2026-12-22 (counts only):
- **WhatsApp, sent at once:** 16 sent, 9 of them edited by the person first.
- **WhatsApp, scheduled:** 10 sent, 4 of them edited first.
- **Mail:** 30 approvals (29 new mails, 1 reply). All had a plain-text `body`, none an `html_body`.

This is one person on a test machine. It shows that editing is used where it exists, not how often
others would use it.

## Goals

1. Every message that leaves can be corrected in its card before it goes: mail, reply, forward,
   WhatsApp, a calendar invitation's text.
2. The buttons say what they do: "Invia" and "Non inviare".
3. A waiting decision can be taken where it is seen, in the thread or in the panel.
4. One kind of card and one path for all of them.

## Non-goals

- Changing who receives a message. The recipients stay as shown; a different person means a new
  card, asked for in chat. Muse does the same.
- Editing on Telegram. Its card shows the message and offers Invia / Non inviare.
- Changing a decision already taken. A refusal is asked again in chat, and a standing permission is
  revoked in Approvazioni, as today.
- Attachments. They are shown, not changed.
- Messages a scheduled run sends under its consent: there is no card at that moment. The scheduled
  WhatsApp message keeps its present review.
- Writing the mail in chat before the card. The card already shows it whole.

## How others do it

**Muse** (looked at on 2026-12-22 with a test mail to the operator's own address, then declined):
- The card asks "Vuoi consentire a Muse di inviare questa e-mail su Gmail?" and shows from, to,
  subject and body, with "Invia" and "Non inviare" and no durations.
- A pencil opens a small window. Subject and body are fields, from and to are plain text, and the
  buttons are "Salva" and "Annulla".
- The same card is in its side panel under "Da controllare", with the same buttons and the pencil.
- By its own account: saving sends nothing; replies, forwards and prepared drafts are changed in chat.

**LibreChat** (`b3701195`): a decision is `approve`, `reject`, `edit` or `respond`
(`packages/data-provider/src/types/agents.ts:501`). `edit` carries `editedArguments`, which replace
the call's arguments (`packages/api/src/agents/hitl/resume.ts:85`). The tool's policy says which
decisions it allows. The edited arguments pass the same moderation as the model's
(`protection.ts:484`).

**Hermes** (`fe8f6d84f0`): its edit approval is about file edits, not about changing a call before
it runs (`acp_adapter/edit_approval.py`). Nothing to take.

**Taken:** LibreChat's edit as part of the accept, and Muse's pencil, fixed recipients, button words
and card in the panel. **Left:** LibreChat's free editing of every argument.

## Approaches

1. **Edit on the approval, and move WhatsApp onto it** (recommended). The accept may carry new
   values for the fields the tool's server declares as its text. WhatsApp's immediate send becomes
   an ordinary approval. One card, one path, and the draft store shrinks to scheduled messages.
2. **Extend the draft store to mail and calendar.** Editing exists there. But it holds a rule per
   server (`whatsAppTarget`, `validateWhatsApp`), which the operator's rule forbids, and every new
   server would need its own code.
3. **Edit in chat only.** Nothing to build on the server. It is today's three steps.

## What counts as a message that leaves

A tool whose server declares `_meta.message_fields`: the arguments that are its text, in the order
to show them. Aura reads it as it reads `_meta.recipient_fields`
(`internal/agent/mcptools/bridge.go`): a value that is not a list of names declares nothing.
- **A list with names:** the new buttons and the pencil.
- **An empty list:** a message with no text to correct. The new buttons, no pencil.
- **No declaration:** not a message. Today's words. `delete_event` stays here, although it declares
  recipients: a deletion keeps its words.
- **A call that reaches nobody**, such as an event with no guests, keeps today's words too.

| Server | Tools | `message_fields` |
|---|---|---|
| Gofer (Aura's fork) | `send_message`, `reply_to_message`, `forward_message` | `subject` where it exists, `body`, `html_body` |
| Gofer | `create_event`, `update_event` | the event's title and description |
| Gofer | `respond_to_event` | empty: it has no text of its own |
| WhatsApp (Aura's fork) | `send_message` | `message` |
| WhatsApp | `send_file`, `send_audio_message`, `send_reaction` | empty |

- **Only a field the call carries can be edited.** Filling one the model left out would change
  something it never meant to touch, such as the description in an `update_event`.
- **A mail with both `body` and `html_body`** would go out with the old HTML after an edit of the
  text. Gofer's tools refuse the two together. A mail with HTML only is edited as source: none of
  the 30 measured had any.
- **The WhatsApp server** declares neither recipients nor annotations today. It gets both on all its
  tools. Its entries then leave Aura's two tables, `bridge_risk.go` and
  `internal/consent/destinations.go`, as the operator's rule asks.
- The two forks are changed first. Each is checked against its upstream before the work starts.

## The card

```
┌──────────────────────────────────────────────────────┐
│ ⚠ Send a message               ✎   Annulla esecuzione│
│   mail__send_message                                 │
│ ┌──────────────────────────────────────────────────┐ │
│ │ to        anna@example.com                       │ │
│ │ subject   [ Offerta quadri                     ] │ │
│ │ body                                             │ │
│ │ [ Buongiorno Anna,                             ] │ │
│ │ [ in allegato l'offerta…                       ] │ │
│ │                              Annulla     Salva   │ │
│ └──────────────────────────────────────────────────┘ │
│                          Non inviare   ( Invia    │▾)│
└──────────────────────────────────────────────────────┘
```

- **The pencil** ("Modifica") turns the declared fields into inputs, in place. The rest stays text.
  In place and not in a window, because it also has to work in the panel and on a phone.
- **Salva** keeps the changes in the card and sends nothing. The card then shows the new values and
  the word "Modificato". **Annulla** goes back to the values before the pencil.
- **Invia is off while the fields are open**, so nobody sends a text they are still writing.
- **Changes live in the open page** until Invia. A reload brings back Aura's own text, and Telegram
  shows and sends Aura's own text. The same card open in the thread and in the panel shares them.
- **A field cannot be saved empty.**
- **Whole values.** The card cuts very long arguments, says so, and drops invisible characters. The
  pencil therefore reads the whole values from the server when it opens: one read per card, for its
  owner only, with the editable fields only and never a `writeOnly` one. If the read fails, the card
  says so and stays as it was.
- **Only what changed is sent back**, so an untouched field runs exactly as the model wrote it.
- **Invia / Non inviare** replace "Approva una volta" / "Rifiuta" for messages only. The longer
  durations stay in the menu beside Invia. A deletion, a command or a plugin keeps its words.
- **A shared card** (several approvals) has the pencil on its open line. While its fields are open,
  no other line opens by itself.
- **A closed line of a shared card** also shows the start of the first field in `message_fields`: the
  subject of a mail, the text of a WhatsApp message. Three mails to the same person look the same
  today (VM, 2026-12-22).

## The accept

`POST /api/approvals/{token}/resolve` takes an optional `edits`, a map from field name to text, with
`accept` only.

- The server applies them to the stored arguments, in the same transaction that takes the decision.
  What runs is exactly the result, and its fingerprint is made from it.
- It refuses, with 400 and no decision taken: a field the tool does not declare or the call does not
  carry, a declared recipient field, a `writeOnly` one, a value that is not text or is empty,
  arguments that no longer pass the limits a parked call has to pass.
- The declared fields are read when the call is parked and kept with it. A server that changes its
  declaration in between does not widen a waiting card.
- The model is told what changed, as it is today for WhatsApp ("The operator edited your message
  before approving it…"). The note stands on the tool's result, outside any frame that marks text as
  untrusted, and carries each changed value whole up to a generous limit. Otherwise the model
  believes its own text went.
- **What stays on record is what went out.** The same transaction rewrites the stored card and its
  one-line summary, and marks the record as edited. The model's own call stays in the conversation as
  written; its row in the thread says "Modificato" and shows the values sent.
- A duration chosen together with an edit covers the tool, as always. The edit counts for this
  message only.

**Threat, in three lines.** It protects the person from sending something other than what the card
showed. The danger is a client or a second tab that changes a field nobody looked at, a recipient
above all. The owner check on the route, the declared fields and the fixed recipients contain it, so
no further check is built.

## WhatsApp

- An immediate WhatsApp send is parked as an approval like a mail. Its card, its place in the shared
  card, its Telegram message and its history are the same.
- **Lost, on purpose:** changing the recipient in the card. It exists today for WhatsApp only.
- **Gained:** the longer durations. "Approva sempre, anche nei task" then also covers scheduled runs,
  as its label says and as it does for mail.
- **What lets a send through.** One of four: the approval of exactly this call, a permission the
  person gave for longer, the review of a scheduled message, the consent of the task. Anything else is
  refused, on every profile, as today. A worker started by Aura cannot raise the card, as for mail.
- **Goes:** creating and parking a draft for an immediate send, and the draft card with its hooks
  where the scheduled review does not use them.
- **Stays:** the scheduled message's review, store, table and send, which share code with the
  immediate one (`ExecuteReviewedMessage`, `ReviewedMessageOutcome`,
  `internal/cron/handlers/message.go`). Old rows stay as history.
- **A send with an unknown result is never retried.** Today the draft path keeps that state and tells
  the model. An approval has it only for an interrupted call: an error from the transport closes as
  failed, and with a longer permission a retry would go out with no card. The approval path gets the
  same state and the same words for a message, before the old path goes.

## Decide from the panel

- A row of "Da decidere" opens, in place, on the same card as in the thread: values, pencil, answers.
  One row is open at a time, and none opens by itself. The conversation's title stays a link to the
  thread.
- Deciding there makes that conversation go on, also when another one is open. Today only the open
  thread does this for the cockpit, and Telegram does it on the server. An accepted call that nobody
  continues lapses after 30 minutes, so this is part of the task and not an extra.
  - The panel starts that conversation's run without showing it in the open thread, and tries again
    while the conversation is busy. The run does not need a reader.
  - Its answer waits in the conversation.
- Questions, forms and scheduled reviews keep their link to the thread.

## Checks

- **Go:** the accept with edits (applied, refused for each reason above, two answers racing, a
  restart between park and accept, JSON → jsonb → JSON round trip); the declaration read from
  `_meta`; the note to the model; the record after an edit; the four ways a WhatsApp send goes
  through and the refusal of any other, on each profile; a send with an unknown result.
- **Cockpit:** pencil, Salva, Annulla, Invia off while editing, whole values for a cut card, words
  for messages and for the rest, both languages, the same edit seen in thread and panel.
- **Playwright on mocks,** desktop and 390 px: edit a 40-line mail and send it; the request carries
  the new text once.
- **VM, to the operator's own addresses, `[aura-misura]`:**
  - a mail edited, sent, and read in the mailbox with the new text;
  - a WhatsApp message to the operator's own number, edited and sent;
  - a mail decided from the panel with another conversation open;
  - Aura asked afterwards what it sent, answering with the edited text.

  These are real sends: the operator says yes to them at that time.

## Order of work

At most six tasks, each one checked on the VM:
1. A mail edited in the thread and sent: Gofer's declaration, the accept with edits, the pencil.
2. The words Invia / Non inviare, in the cockpit and on Telegram.
3. WhatsApp on the same card, and the old path removed.
4. Decisions from the panel.

## Decided by the operator (2026-12-22, "va bene")

1. **WhatsApp's recipient** stops being editable in the card, as in Muse.
2. **WhatsApp gets the longer durations**, "always" included, as mail has.
