# GOWA in place of the WhatsApp sidecar: a trial on the lab VM, 2027-01-01

Asked by the operator after a user of theirs could not add a second WhatsApp number. Today one person has one number by construction:
the sidecar keeps one store per identity (`tenant_context.tenant_store`).

**What ran.** Published Aura `3442c79e6`, unmodified. GOWA v10.11.1 (`aldinokemal/go-whatsapp-web-multidevice`, MIT, its own image
by digest, unmodified). Between them a trial gateway of about 250 lines, not kept: it checked Aura's token with the present
sidecar's code, mapped the person to their numbers, and forwarded each call with that number's Device API key (scopes read and send).
The gateway answered under the name `whatsapp`; the present sidecar was stopped, its volume untouched. The operator linked two
numbers of theirs by QR code. Aura was driven in the operator's Chrome.

## Measured

| What | Result |
|---|---|
| Aura mounts GOWA through the gateway | 8 tools, protocol 2026-07-28, no change in Aura |
| A read | No approval asked; 3.9 s for the whole answer |
| One person, two numbers | 467 chats (111 and 356) in 8.8 s. The first call, without a number, was refused with the two names; the model then called once for each |
| A send | The message card, with the sending number, the recipient, the text and "Modifica". Two sends delivered: to self, and from the second number to the first |
| Separation | The key of one number on the other number: `ACCESS_DENIED` by argument, 403 by header, with both stores full |
| History at linking | 17,738 messages in 70 chats from 2023-06-29, and 7,885 in 301 chats from 2023-11-15, within minutes (`WHATSAPP_FULL_HISTORY_SYNC`, 365 days asked) |
| Memory | GOWA 11-17 MB with no number, 38-60 MB with two; the trial gateway 67 MB (Python). The present sidecar: 203-215 MB with one person |
| Calls | About 430 in `aura.tool_invocations`; 71 refused for a missing number, 69 of them in one second, when the numbers were given to one person while the search below was running. The other two are the first call of a chat, and the model went on by itself |

## What failed

1. **A file.** Asked to send a 600x400 picture it had just made, the model wrote the file's base64 into the call, and the card showed it.
   Aura writes the files of a result into the box, and has nothing for the way back. Declined, not sent. Read in the code, not tried:
   the present sidecar's `send_file` takes a path inside its own container, so it cannot send Aura's files either.
2. **One word in all the chats.** `get_messages` requires `chat_jid`, so it takes at least one call for each chat. Aura made more than 300 before the
   agent stopped it; the exact figure is not clean, because the numbers changed while it ran. The present sidecar's `list_messages` searches them all.
3. **Words.** The card says `device_id`, `phone` and `type`; the steps say "Chat Management".
4. **The person's own numbers.** No tool says which phone number a name stands for; the model looked for it in the chats.

## Cards approved by the agent

Two sends between the operator's own numbers, both `[aura-misura]`. One card declined (the picture).

## Left behind

Both messages revoked, both numbers logged out, containers, image, the folder with the messages and the picture in the box deleted. The
present sidecar runs again with its 15 tools and answers paired and connected; the updater's timer is on. Three chats named `[aura-misura]` stay in
the cockpit, one with the picture.

## Not proven

Two people with two sign-ins (the second person was a made-up identity), receiving a file, groups, voice messages, reminders,
a connection of several days.

# The same evening: GOWA with its store in Postgres

On the operator's PC, 20:13-20:25, apart from Aura: GOWA v10.11.1 unmodified with `DB_URI`, and the Postgres image Aura runs (18.7). A database of its own, a role that
owns it and nothing else, a second role that only reads. The operator linked the two numbers of the morning beside their present link. Only counts and
times were looked at. Two hand-written pieces stood in for the gateway: the linking page and the searches below.

## Measured

- **Everything is in Postgres.** 34 tables, and no file written beside them. The history of the two numbers arrived within about a minute: 17,763 and 7,881
  messages, as in the morning. The database takes 45 MB, GOWA 18 to 32 MB of memory.
- **One word in all the chats of both numbers:** 8 to 63 ms for the newest 20, without an index for words. In the morning more than 300 calls did not end it.
- **The wall.** With a row-level rule on the reading role: nobody named, no rows; the second number asking for the first one's, no rows; both named, both.
  It cannot write, nor read the sessions.
- **Contacts come too:** 1,052, of whom 960 with the name saved in the phone; 405 of 457 one-to-one chats get a name from them, counting the 546 known pairs of a
  person's two identities.
- **The database killed under GOWA:** a send is refused (`DEVICE_API_UNAVAILABLE`) and does not leave later; 6 s after the database is back both numbers are linked, GOWA not
  restarted. GOWA killed and started: linked after 3 s.
- **A message that arrived while the database was off** (written by the operator from a phone) was in the store of both numbers 5 s after it came back.
- **A copy** of the whole store: 7 MB, made and restored beside it in 2 s with every message, both sessions and the rules.

## Found

- A message names its number by WhatsApp's own id, not by the name Aura gives (`device_id`): the gateway keeps the pair.
- **Unlinking leaves the messages.** After a logout, contacts and sessions were gone and 25,646 messages stayed, also after the number was then removed: GOWA no longer knew
  whose they were. Removing it in one step, while linked, cleans them by the code (`PurgeDevice`); not tried.

Sent between the operator's own numbers, through the API and with no card: "[aura-misura] prova Postgres" 1, 3 and 4, taken back. Both numbers were unlinked, and the containers, volumes and
keys deleted.

## Not proven here

The mini PC or the lab VM; Aura's own Postgres under its daily load; an upgrade of GOWA's tables from one version to the next; media; days of use.
