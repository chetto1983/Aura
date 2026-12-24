# The card says which mail, and from which address — design

- **Date:** 2026-12-24
- **Status:** approach 1 chosen by the operator on 2026-12-24, with moves to Trash asking nothing and
  with Stop holding an approved message. The document itself waits for their approval.
- **Comes from:** the operator, 2026-12-23: "la scheda che cestina le mail mostra solo i numeri, non gli
  oggetti", and a mail that left from another account than the one they meant.
- **Lands:** after the Gofer fork is aligned with upstream (it was 143 commits behind on 2026-12-24).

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
   this for the recipients of a reply and the guests of an event. Nothing new in Aura: the card shows
   arguments already. Cost: the model rewrites every subject, and a wrong one is refused only after the
   card was answered, so a second card follows.
2. **The server describes the call before the card.** Aura would call a read-only tool the server
   declares and show its answer. Better for long lists and for other servers, but a new mechanism to
   build and keep.
3. **The server asks by elicitation.** Standard, but the question ends after five minutes, cannot wait
   in the panel, and has nobody to ask in a scheduled run.

## Design

### One rule in Gofer

An argument that names something is compared with the real value, after trimming and joining runs of
white space, letter case included. A difference, a missing name or a different count refuses the whole
call, changes nothing, and answers with the real values, so the next call is right. One helper does it
for every tool below. Each description says where to read the value.

### Deleting mail

- **`delete_messages`** only moves to Trash and declares what `move_messages` declares: not
  destructive. It loses `permanent` and `confirm`. It refuses, for the whole call, a message that is
  already in Trash or whose mailbox has no Trash, and names the other tool. It never deletes for good,
  whatever the state of the mailbox when it runs.
- **`delete_messages_for_good`** is new and destructive: `message_ids` and `subjects`, one for each id
  in the same order. A message without a subject is named `(no subject)`. It has no `thread` option:
  the card would not name the rest of the conversation. At most 50 messages a call.
- The new name matters. A standing "always" given to `delete_messages` must not reach the permanent
  deletion.

### Sending mail

- `from` becomes required in `send_message`, `reply_to_message` and `forward_message`: the address the
  mail leaves from, an account's own or one of its identities. For a reply the answer to a wrong value
  says which address Gofer would use.
- `account_id` leaves the three tools. What it alone could do, sending as an address that belongs to no
  account or identity, takes `through`: the address of the account that sends it.
- `forward_message` takes `original_subject`, checked.
- `save_draft` sends nothing and does not change.

### The other deletions

`delete_folder`, `empty_folder` and `mark_folder_read` take `folder`, the folder's name, and `account`,
the account's address. `discard_draft` takes `subject`. `delete_tag` takes `name`, `delete_identity`
and `remove_account` take `email`, and `delete_signature` takes `name`. All required and checked.

### Stop after "Invia"

Today Stop cancels a run by its id. Between "Invia" and the first event of the run the page has no id:
it only drops its request, and the server goes on by itself 12 seconds later.

- With no run id, Stop tells the server to stop the conversation. The server ends its wait and closes
  the approved calls that have not begun as cancelled, with the words "Annulla esecuzione" uses.
- A run that started meanwhile is cancelled as with its id. A call already begun is not taken back:
  its line says how it ended, or "Senza esito".
- A request of the page that arrives after Stop starts nothing.
- Stop reaches only the caller's own conversations, and pressing it twice is harmless.

## Failure cases to test

1. A message moved to Trash by someone else between the list and the call: `delete_messages` refuses.
2. A mailbox without Trash: refused, nothing deleted.
3. A subject changed only in spacing passes; another mail's subject does not, and nothing is deleted.
4. Two subjects swapped, one missing, one too many: refused as a whole.
5. A scheduled run whose consent predates `from`: it asks or fails with words the person understands,
   and never sends from another address.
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

- How often a model writes a wrong subject, and so how many second cards appear. The run on the VM gives
  a first number. If it is high, approach 2 is taken up again.
- Whether upstream wants the split of `delete_messages`. It is offered as a pull request once it works
  here; until then the fork carries it.
