# WhatsApp with several numbers, on GOWA

Asked by the operator on 2027-01-01 for a user who needs more than one number. They chose GOWA after the
[trial](../verification/2027-01-01-gowa-trial.md), and to send upstream whatever others can use too: "così non veniamo matti nei
riallineamenti". **Status: approved by the operator on 2027-01-01**, no plan yet. Nothing
here is built.

## What a person gets

In Strumenti, WhatsApp:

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
- **One GOWA for everybody**, as in the trial. Its store holds all the chats, told apart by the number they belong to.
- **A key for each number**, with read, send and linking rights and nothing else. GOWA itself then refuses another number, a delete or a
  privacy change. The gateway makes the keys anew when it starts and never writes them down. Who owns which number, and its name, is a small
  table in Aura's Postgres.
- **What the key may do and the list does not say** is refused by the gateway: of `whatsapp_app`, the one tool with linking rights, only the state passes. A
  tool or an action the gateway does not know is refused too, and a test walks GOWA's list at each new version.
- **The list of tools** comes from a slot that is never linked and whose key may only read and send. GOWA then declares as reads what
  only reads, and Aura asks nothing for them.
- **`device_id` is the number's name.** One number: it may be left out. Several: GOWA is not called, and the answer lists the names.
- **One tool of the gateway's own**, `whatsapp_numbers`: the person's names with their phone numbers and state.
- It declares `recipient_fields` and `message_fields`, as today's sidecar does, and a new `sender_fields`. `message_fields` names `caption` too: a caption equal to the file's name
  would otherwise be left off the card as a repetition (final review of files-to-tools, M6).

### One GOWA or one for each person

What is protected: a person's chats, from another person's Aura. Who could cross: a mistake in the gateway or in GOWA's queries. What contains it: the
gateway picks the number from the signed-in person, and GOWA refuses any other number to that number's key, seen in the trial with both stores
full. So a second wall, a process and a folder for each person, is not built. It would cost 11-17 MB a person before the first number. The price of this
choice: whoever reads the server's disk reads one file instead of many, which Postgres already allows today.

### Aura

- The cockpit's three routes become a small list: numbers, add, rename, code, remove, and which one the reminders use. The page is as drawn
  above.
- The card calls the declared sender "Da" and the declared recipient "A", for every server that declares them.
- The reminder's route sends through `whatsapp_send`, from the chosen number to itself.
- Files go through [the files' design](2027-01-01-files-to-tools-design.md), built on 2027-01-01.

### Moving over

Linked numbers cannot move between the two programs. After the update the WhatsApp page says "Ricollega il tuo numero: WhatsApp in Aura è
nuovo", and whoever had a number linked gets one notice. Reminders on WhatsApp go to Aura's own notices until then. The history comes from the phone at linking. The old
sidecar leaves the compose file in the same change; its volume is deleted one release later.

## What we ask upstream

Each is useful without Aura. An issue first where the public behaviour changes, as their rules want; the operator reads the texts first. 1, 3 and 4 were
posted on 2027-01-01 with their yes.

| | What | Why | If they say no |
|---|---|---|---|
| 1 | Search the messages of all chats (issue [#1159](https://github.com/aldinokemal/go-whatsapp-web-multidevice/issues/1159), then a change) | At least one call for each chat to find one word | The gateway searches the person's own store, read only |
| 2 | `contentEncoding: "base64"` on `content_base64` (a one-line change) | The client can tell which argument is a file | The gateway adds it to the list |
| 3 | Downloading a file counts as a read (a [comment](https://github.com/aldinokemal/go-whatsapp-web-multidevice/issues/1090#issuecomment-8279264445) on their #1090) | It lives in the same tool as edit and revoke, so it asks | Aura asks before downloading |
| 4 | The size of a tool request, 4 MB, as a setting (issue [#1160](https://github.com/aldinokemal/go-whatsapp-web-multidevice/issues/1160)) | A photo over 3 MB cannot be sent | The gateway sends big files through GOWA's file route, which takes 50 MB |

Sign-in, people and the names of numbers stay in the gateway: they are Aura's.

## Two plans

1. [Files to tools](2027-01-01-files-to-tools-design.md).
2. This one, each task tried on the lab VM: the gateway with one number in place of today's; several numbers and the page; card, reminders and the notice; search
   and big files, with what upstream has answered; the old sidecar removed.

## Done when

On the lab VM, two people with two sign-ins, one of them with two numbers: each finds their own messages and never the other's; a send names the
number it leaves from; a photo arrives and one that arrived is opened; a word is found in all the chats with one call; a reminder arrives; a restart
and a night leave every number linked; the memory with each number is written down.
