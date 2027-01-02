# WhatsApp with several numbers, on GOWA

Asked by the operator on 2027-01-01 for a user who needs more than one number. They chose GOWA after the
[trial](../verification/2027-01-01-gowa-trial.md), and to send upstream whatever others can use too: "così non veniamo matti nei
riallineamenti". **Status: approved by the operator on 2027-01-01**, no plan yet. Nothing
here is built. The same evening they asked about writing the whole of it on Postgres, and chose GOWA on Aura's Postgres with a search of our own
(approach A, below).

## What a person gets

In Impostazioni, a page "WhatsApp" under "Posta", for everybody (operator, 2027-01-02: "sposterei la parte di collegamento da MCP a impostazioni"). A number belongs to a person, as their
mail accounts do, and who links one does not look for it among the tools. On 2027-01-01 a member could not link theirs because it stood in Strumenti, closed to them. In Strumenti
the WhatsApp connector keeps what is a tool's: on or off for the whole installation, and what Aura may do with it; its page has one row, "I tuoi numeri", that opens this one. Where the
connector is off, the page is not in the list. Before it is built, Muse is looked at again for where it links a person's accounts.

```
WhatsApp
Aura legge le tue chat e, se confermi, scrive per te.

I tuoi numeri
  Lavoro       +39 ··· ··· ···    Collegato        ›
  Personale    +39 ··· ··· ···    Da ricollegare   ›
  Aggiungi un numero

Promemoria     arrivano su        Lavoro           ›
```

- **Aggiungi un numero** asks for a name ("Lavoro"), then shows the code to scan. A number's page has its name, to change, and "Scollega",
  which says that Aura's copy of that number's chats is deleted too.
- **Reading.** "Ho messaggi da Marco?" looks in every number and says which one it came to.
- **Sending.** The card says **Da** Lavoro, **A** the recipient, and the text. With several numbers and no hint, Aura asks which.
- **One number** is as simple as today: no name to choose, nothing to say.
- Each person sees only their own numbers, as today.

## Approaches

| | How | For | Against |
|---|---|---|---|
| **A. GOWA as it is, behind a small gateway of Aura's** (chosen by the operator) | GOWA's own program, pinned; a Go service does the sign-in, the person's numbers and the declarations | No fork to keep aligned. Many more features, several releases a week | Everybody links again. What GOWA lacks must be accepted there |
| B. Several numbers in our present fork | One more level under each person's folder | Small, nobody links again | More of our own on a fork of 11,000 lines, to be thrown away when GOWA comes |
| C. A fork of GOWA | Our changes inside it | Full control | The alignment work the operator does not want |
| D. A service of our own on whatsmeow and Postgres | What GOWA does for us, written in Aura | Search, large files and people are ours from the start | The hard part of WhatsApp becomes ours: history, reconnections, one person under two identities, edits, reactions, groups, media. GOWA is about 64,000 lines without its tests; today's fork is under 8,000. About five plans against two (an estimate) |

**A leaves the door to D open.** Aura speaks only to the gateway, and the chats are already in Postgres, so a later change of engine is not seen by a
person, apart perhaps from linking again.

The search of 2026-12-21 compared eight projects. Of those with several numbers and a tool server, WAHA gives separate keys only in its paid
version, BrOrlandi's needs a licence and five more containers, and wamcp stands on Baileys with one shared key. GOWA is the one that was tried.

**Hermes** (`19c95cd160`, `features/tool-gateway.mdx`) has named accounts of one app, with the rules we take: no account is the
default; a call that names none, or a wrong one, fails and lists the names; a new account is linked under the same name when it breaks; only the
person removes one. **LibreChat** (`1587bdc62`) has one account for each server. **Muse**, seen live on 2027-01-01: the Gmail page
lists the accounts and ends with "Aggiungi account"; its WhatsApp is a channel to talk to Muse, not the person's own chats. Taken: the list and the
button.

## Design

### The gateway

- `cmd/aura-whatsapp`, in Go, with the token check every server of Aura shares (`internal/mcpresource`). Its image is GOWA's own, by
  digest, plus this one program: an update of GOWA is a changed digest, and Dependabot proposes it.
- **One GOWA for everybody**, as in the trial.
- **Its store is a database of its own in Aura's Postgres,** `aura_whatsapp`, owned by a role that reaches nothing else, as `aura_crm` is. One setting, `DB_URI`, puts
  sessions, keys, chats and schedules there (GOWA's `docs/neon.md`, v10.11.1), and the nightly copy takes it with the rest. Downloaded media stay in a volume.
  [Tried the same evening](../verification/2027-01-01-gowa-trial.md) with the operator's two numbers: it survives the database dying under it and loses no message.
- **A key for each number**, with read, send and linking rights and nothing else. GOWA itself then refuses another number, a delete or a
  privacy change. The gateway makes the keys anew when it starts and never writes them down. Who owns which number, and its name, is a small
  table in Aura's Postgres.
- **What the key may do and the list does not say** is refused by the gateway: of `whatsapp_app`, the one tool with linking rights, only the state passes. A
  tool or an action the gateway does not know is refused too, and a test walks GOWA's list at each new version.
- **The list of tools** comes from a slot that is never linked and whose key may only read and send. GOWA then declares as reads what
  only reads, and Aura asks nothing for them.
- **`device_id` is the number's name.** One number: it may be left out. Several: GOWA is not called, and the answer lists the names.
- **Two tools of the gateway's own.** `whatsapp_numbers`: the person's names with their phone numbers and state. `whatsapp_search`: a word in all the chats of all the
  person's numbers, or of one, in one call, newest first, each result with its number, chat, sender and time.
- **The search reads GOWA's `chats` and `messages`, never writes them,** with a role that may only read. Every row names its number (`device_id`), and a row-level rule
  on that role lets through only the signed-in person's numbers: a mistake in our query finds nothing of another person. GOWA owns the tables and is not
  touched by the rule. In 25,644 messages a word takes 63 ms at most, so no index for words is added.
- **A name is looked for before a word.** "Cosa mi ha scritto Marco della fattura?" finds Marco in the number's contacts, under either of his identities, and searches his
  chats. A result shows the saved name.
- **Removing a number removes its chats.** GOWA leaves them when it is unlinked first. The gateway removes the number in one step and then checks that no row
  of it is left.
- **Their tables can change with a version.** A test reads the columns the search needs from the pinned image, and a new image whose tables differ does not pass.
- It declares `recipient_fields` and `message_fields`, as today's sidecar does, and a new `sender_fields`. `message_fields` names `caption` too: a caption equal to the file's name
  would otherwise be left off the card as a repetition (final review of files-to-tools, M6).

### One GOWA or one for each person

What is protected: a person's chats, from another person's Aura. Who could cross: a mistake in the gateway or in GOWA's queries. What contains it: the
gateway picks the number from the signed-in person, and GOWA refuses any other number to that number's key, seen in the trial with both stores
full. So a second wall, a process and a folder for each person, is not built. It would cost 11-17 MB a person before the first number. The price of this
choice: whoever reads the server's disk reads one database, as for the rest of Aura.

### Aura

- The cockpit's three routes become a small list: numbers, add, rename, code, remove, and which one the reminders use. The page is as drawn
  above.
- The card calls the declared sender "Da" and the declared recipient "A", for every server that declares them.
- The reminder's route sends through `whatsapp_send`, from the chosen number to itself.
- Files go through [the files' design](2027-01-01-files-to-tools-design.md), built on 2027-01-01.

### Moving over

**Linked numbers move by themselves, as Gofer's accounts did** (operator, 2027-01-02: "io farei la migrazione come in gofer"). Until that day this section said they could not; nobody
had checked. Read on 2027-01-02, not yet tried: both programs keep a link in the same library's tables (`whatsmeow_*`, `go.mau.fi/whatsmeow/store/sqlstore`), today's sidecar at `a05cc9d`
in SQLite and GOWA at `64f7de6` in Postgres, and the two versions of that store, schema included, differ only in `clientpayload.go`.

- **What is copied,** for each person, once: the link with its keys and contacts, and the chats and messages kept so far, calls included if GOWA has a place for them. A link is a device row (`devices`)
  with the person it belongs to. Nobody takes their phone in hand, and the history is not asked again.
- **Order:** the old sidecar stops first and does not start again, then the copy, then GOWA starts. The same link must never be online from two programs: WhatsApp closes one, and the
  keys move forward with each message, so an old copy used later breaks the chats. So there is no way back to the old sidecar without linking again.
- **All or nothing for each number:** counted on both sides before GOWA starts. A number that does not pass, or that WhatsApp refuses afterwards, falls back to "Ricollega il tuo numero", with one
  notice to its owner, and reminders on WhatsApp go to Aura's own notices until then. The others are not touched.
- **The plan's first task proves it** on a real number of the operator's on the lab VM: the phone still shows one linked device, a message arrives and one leaves, in a chat and in a group, a picture received
  before the move opens, and the counts agree. If it fails, the fallback above is the way for everybody.

The old sidecar leaves the compose file in the same change; its volume is deleted one release later.

## What we ask upstream

Each is useful without Aura. An issue first where the public behaviour changes, as their rules want; the operator reads the texts first. 1, 3 and 4 were
posted on 2027-01-01 with their yes.

| | What | Why | If they say no |
|---|---|---|---|
| 1 | Search the messages of all chats (issue [#1159](https://github.com/aldinokemal/go-whatsapp-web-multidevice/issues/1159), then a change) | At least one call for each chat to find one word | Nothing to wait for: the gateway searches by itself. The issue stays open for others |
| 2 | `contentEncoding: "base64"` on `content_base64` (a one-line change) | The client can tell which argument is a file | The gateway adds it to the list |
| 3 | Downloading a file counts as a read (a [comment](https://github.com/aldinokemal/go-whatsapp-web-multidevice/issues/1090#issuecomment-8279264445) on their #1090) | It lives in the same tool as edit and revoke, so it asks | Aura asks before downloading |
| 4 | The size of a tool request, 4 MB, as a setting (issue [#1160](https://github.com/aldinokemal/go-whatsapp-web-multidevice/issues/1160)) | A photo over 3 MB cannot be sent | The gateway sends big files through GOWA's file route, which takes 50 MB |

Sign-in, people and the names of numbers stay in the gateway: they are Aura's.

## Two plans

1. [Files to tools](2027-01-01-files-to-tools-design.md).
2. This one, each task tried on the lab VM: GOWA on Postgres with one number, its restart and its copy, behind the gateway; several numbers and the page; the search;
   card, reminders and the notice; big files, with what upstream has answered, and the old sidecar removed.

## Done when

On the lab VM, two people with two sign-ins, one of them with two numbers: each finds their own messages and never the other's; a send names the
number it leaves from; a photo arrives and one that arrived is opened; a word is found in all the chats with one call; a reminder arrives; a restart
and a night leave every number linked; the memory with each number, and what Postgres takes, are written down; a copy restored elsewhere holds the chats.
