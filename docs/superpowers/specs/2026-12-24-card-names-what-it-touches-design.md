# The card says which mail, and from which address — design

- **Date:** 2026-12-24
- **Status:** approved by the operator on 2026-12-24, with moves to Trash asking nothing and with Stop
  holding an approved message.
- **Comes from:** the operator, 2026-12-23: "la scheda che cestina le mail mostra solo i numeri, non gli
  oggetti", and a mail that left from another account than the one they meant.
- **Builder check:** done on 2026-12-24 against the code, after the approval. It showed that Stop does
  nothing at all while a conversation goes on from an approval, that a move to Trash can delete for good
  in a race, and that a list of subjects would read as one line. What it changed is below.
- **Lands:** after the Gofer fork is aligned with upstream (it was 16 commits behind on 2026-12-24).

## Why

A person cannot approve what they cannot see. Read in the fork at `8ba0bb75`:

- `delete_messages` carries message ids only.
- `send_message` may name no sender, and then the first account that can send is used. When it names
  one, it can be an opaque `account_id`. `reply_to_message` and `forward_message` have the same optional
  `from`. A forward names the mail it passes on by id only.
- `delete_folder`, `empty_folder`, `mark_folder_read`, `discard_draft`, `delete_tag`,
  `delete_identity`, `delete_signature` and `remove_account` name their object by id only.

And one card should not exist. Moving mail to Trash can be undone and is not gated (operator,
2026-12-14), but `delete_messages` does both that and the permanent deletion, so it declares itself
destructive and asks every time.

## Goals

1. Moving mail to Trash asks nothing.
2. The card of a permanent deletion shows the subject of every mail it deletes.
3. The card of every mail that leaves shows the address it leaves from.
4. The other deletions of the mail server show the name of what they delete.
5. Stop pressed right after "Invia" holds the message, unless its sending has already begun.

## Non-goals

- A new protocol between Aura and its servers, and any code in Aura that knows the mail server.
- Hiding the ids. A card shows every argument (operator, 2026-12-16); the ids stay beside the names.
  **Replaced (operator, 2026-12-27):** what a person reads shows no internal id, so a call's `id` is
  not shown once its target is named.
- Changing the sender from the card. As with recipients, a different one is asked for in chat.
- Translating argument names on the card: they read as today.
- Calendar events' `calendar_id`. The operator asked about mail; it goes to the roadmap.

## How others do it

- **Muse** (seen on 2026-12-22): the card of a mail shows from, to, subject and body.
- **LibreChat** (`b3701195`): the review shows the call's arguments. It has nothing that resolves an id.
- **Hermes** (`8b57a81693`): it builds previews with one function per tool of its own
  (`agent/display.py`). That is the per-server code Aura does not take.
- **MCP:** no accepted proposal for a preview of a call was found on 2026-12-24. Elicitation exists.

## Approaches

1. **The call names it, the server checks it** (chosen). The model writes the subjects, or the sender,
   as an argument, and the server refuses the call when they are not the real ones. Gofer already does
   this for the recipients of a reply and the guests of an event. No new mechanism in Aura: the card
   shows arguments already, and only learns to print a list one item to a line. Cost: the model
   rewrites every subject, and a wrong one is refused only after the card was answered, so a second
   card follows.
2. **The server describes the call before the card.** Aura would call a read-only tool the server
   declares and show its answer. Better for long lists and for other servers, but a new mechanism to
   build and keep.
3. **The server asks by elicitation.** Standard, but the question ends after five minutes, cannot wait
   in the panel, and has nobody to ask in a scheduled run.

## Design

### One rule in Gofer

An argument that names something is compared with the real value. A subject or a name is compared after
trimming and joining runs of white space, letter case included; an address without regard to letter
case, as Gofer compares recipients today. Something with no subject is named `(no subject)`, however it
is stored. A difference, a missing name or a different count refuses the whole call, changes nothing,
and answers with the real values of what differs, so the next call is right. Each description says where
to read the value.

### Deleting mail

- **`delete_messages`** only moves to Trash and declares what `move_messages` declares: not
  destructive. It loses `permanent` and `confirm`. It refuses, for the whole call, a message that is
  already in Trash or whose mailbox has no Trash, and names the other tool. It never deletes for good:
  the bulk delete itself gets a mode that only moves, because it looks the messages up again after the
  tool's own check, and today a message that reached Trash in between is gone.
- **`delete_messages_for_good`** is new and destructive: `message_ids` and `subjects`, one for each id
  in the same order. A blank or repeated id is refused, because it would break the pairs. It has no
  `thread` option: the card would not name the rest of the conversation. At most 20 messages a call, so
  that a card shows every subject whole on Telegram too. It deletes every copy of the message in one
  mailbox, the person's own first; a copy in a shared mailbox stays, and the answer says so.
- **A mail waiting to be sent is discarded, not deleted.** Deleting it leaves the send in place, and the
  mail goes out at its hour. Both deleting tools, and a move to Trash, refuse it and name `discard_draft`,
  which cancels the send.
- **The card prints a list one item to a line** when it has more than one item and any holds a comma or
  a space. This is Aura's, for every server.
- The new name matters. A standing "always" given to `delete_messages` must not reach the permanent
  deletion.

### Sending mail

- `from` becomes required in `send_message`, `reply_to_message` and `forward_message`: the address the
  mail leaves from, an account's own or one of its identities. For a reply the answer to a wrong value
  says which address Gofer would use, and naming that address sends exactly as naming none did.
- `account_id` leaves the three tools. What it alone could do, sending as an address that belongs to no
  account or identity, takes `through`: the address of the account that sends it, refused when two
  accounts have it.
- `forward_message` takes `original_subject`, checked.
- `save_draft` sends nothing and does not change.

### The other deletions

`delete_folder`, `empty_folder` and `mark_folder_read` take `folder`, the folder's `path` as
`list_folders` gives it, and `account`, the account's address, or its name when it has none, as the
local folders do. The path and not the name, because a shared mailbox's Trash and one's own have the same
name. `remove_account` takes `account` too. `discard_draft` takes `subject`. `delete_tag` takes `name` and
`account`, `delete_identity` takes `email`, and `delete_signature` takes `name`. All required and checked.
What goes with the object is named too: a tag that holds other tags takes `nested`, and a folder deleted
for good takes `subfolders`; with something inside and no such list, the call is refused. The ids stay and
say which object it is; the names are only compared. `delete_folder` keeps asking also when it moves to Trash: a
whole folder goes, and one card for it is no burden.

### Stop after "Invia"

Today Stop cancels a run by its id, and the page never learns the id of a run that goes on from an
approval: during all of it Stop only drops the page's request, and the server's run continues.

- While a conversation goes on from an answer, Stop tells the server to stop the conversation, not a run
  by its id: cancelling the run alone would leave the approved mail accepted, to leave later. The server
  cancels a run that has started and waits for it to let the conversation go. Then it ends its own wait
  and closes as cancelled the approved calls that have not begun.
- A request of the page that arrives after that starts nothing.
- A call already begun is not taken back: its line says how it ended, or "Senza esito". One that its
  run dropped before beginning reads as not run, which is as true as cancelled.
- Cards nobody answered, questions and drafts stay open. "Annulla esecuzione" is what ends them.
- Stop reaches only the caller's own conversations, and pressing it twice is harmless.
- A new message whose request is still on its way when Stop is pressed is not held, as today.
- A page closed in the instant between Stop and the answer's reply does not hold the message either, nor
  does a reply that hangs for more than 12 seconds, because Stop waits for it.

## Failure cases to test

1. A message moved to Trash by someone else between the list and the call: `delete_messages` refuses.
2. A mailbox without Trash: refused, nothing deleted.
3. A subject changed only in spacing passes; another mail's subject does not, and nothing is deleted.
4. Two subjects swapped, one missing, one too many: refused as a whole.
5. A scheduled mail task created before the change still sends, now naming its sender, and its result
   says which address it left from.
6. Stop racing the page's run and the server's: the message goes once or not at all, and its line tells
   the truth.

## Acceptance, on the lab VM

Driven through the agent in the operator's Chrome. Mail goes only to the operator's own addresses,
marked `[aura-misura]`.

1. "Cestina questa mail": it goes to Trash and no card appears.
2. "Cancella per sempre queste due mail": one card with both subjects; after the approval both are gone.
3. "Manda una mail", with more than one account: the card shows the address, and the mail that arrives
   comes from it.
4. A forward shows the subject of the mail it passes on.
5. Emptying a folder shows the folder's name and its account.
6. "Invia" and Stop at once: after a minute nothing has arrived, and the card says it was cancelled.

## What this does not settle

- Which address a scheduled run sends from. Its consent holds the recipients, not the sender. A task that
  named none used the first account; now the model chooses, with no card, and the result says which.
- How often a model writes a wrong subject, and so how many second cards appear. The run on the VM gives
  a first number. If it is high, approach 2 is taken up again.
- Whether upstream wants the split of `delete_messages`. It is offered as a pull request once it works
  here; until then the fork carries it.
