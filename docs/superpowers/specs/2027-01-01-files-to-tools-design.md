# Aura hands a file to a tool

Operator, 2027-01-01, on a card that showed a picture as a wall of letters: "bacone". **Status: approved by the operator on
2027-01-01**, built and
[checked live](../verification/2027-01-01-files-to-tools.md) the same day.

## What a person gets

- "Manda questa foto a Marco per mail" works with a real photo or a real PDF, not only with a tiny one. WhatsApp follows with
  [its own design](2027-01-01-whatsapp-gowa-design.md).
- The card shows the file: a small picture when it is an image, its name and its size. Never its bytes.
- What was approved is what leaves: if the file changes in the meantime, nothing is sent and Aura says so.

## How it is today

- A tool's result may carry files: `bridge_files.go` writes them into the person's box and the model reads only their paths.
- A tool's argument has no such way. A server that takes a file's bytes takes them as base64 text, so the model has to write them. Measured on
  2027-01-01 ([trial](../verification/2027-01-01-gowa-trial.md)): a picture of 1.3 KB filled the card, and a photo of 3 MB would be about
  4 million letters for the model to copy without a mistake.
- **Mail has the same fault today.** Gofer's `send_message`, `save_draft`, `reply_to_message` and `forward_message` take `attachments`, each with its
  `content_base64`. Found in the code on 2027-01-01, while planning: nobody had sent one yet on the lab VM.

## Approaches

| | How | For | Against |
|---|---|---|---|
| **A. The argument says it holds base64** (chosen) | JSON Schema already has a word for it, `contentEncoding: "base64"`. Aura shows the model a path in its place and fills in the bytes when the call runs | Any server can say it today, and a server that says nothing keeps working as now | Servers that leave it out need a small change: for GOWA and for Gofer, a line each, sent upstream |
| B. A key of our own in `_meta` | `file_fields: ["content_base64"]`, like `recipient_fields` | Same mechanics | Only servers written for Aura would have it, when the standard word exists |
| C. A shared folder or a link | The server reads the file from a volume, or downloads it from Aura | No base64 on the wire | A volume opens the box to a server; a link needs an address every server can reach, and GOWA refuses private ones |

**The protocol.** SEP-2356 and SEP-2631 were closed on 2026-06-26 and 2026-10-14 in favour of an official experimental extension,
`io.modelcontextprotocol/files` (`modelcontextprotocol/experimental-ext-file-uploads`, draft merged on 2026-11-07, "expects it to change"). Its
rules for a host are this design: the model is shown a handle in place of the bytes, and the host binds a file the agent made under its own approval.
Its marker, `x-mcp-file`, sits on an object and needs both sides to declare the extension; GOWA does not. So Aura takes its rules now and the
plain marker, and adds `x-mcp-file` as a second one when the draft is stable. A maintainer in SEP-2631 measured what happens otherwise: an agent
copied 4,312 base64 characters and lost 32 of them.

**LibreChat** (`1587bdc62`) carries files out of a result (`packages/api/src/mcp/fileTransfer.ts`) and has nothing for arguments. **Hermes**
(`19c95cd160`) sends a file by its path, through its own WhatsApp adapter, not through a tool server. Taken from Hermes: the
model says a path, never bytes. **Muse**, tried live on 2027-01-01 with a mail to self and a picture it had made: the card reads Da, A, the
subject, the text and, under "Attachments", the file's name alone. The card was declined. Taken: the order of the card. Added: the picture and the size,
since a name does not say what leaves.

## Design

- **What the model sees.** In a tool's schema, a text property with `contentEncoding: "base64"`, also inside the items of a list, is presented as "the path of a file in
  /workspace". Only the description and the marker change; the name stays.
- **What is accepted.** A path inside the caller's own box, to a regular file. Anything else, bytes included, is refused before the
  card with a sentence that says what to do: save the file, then give its path.
- **When it is read.** Three times for a call that is approved, by the host, through the same box reader `read_file` uses. Once to draw the card: name, size, kind and
  SHA-256. Once before the operation is claimed and once for the bytes that leave:
  if the SHA-256 is no longer the approved one, nothing is sent. A call that needs no approval reads it once.
- **How much.** The files of one call: at most 20, and 25 MB together (`mcp.MaxFileBytes`). One call with files runs at a time in the whole process.
  Corrected on 2027-01-01 from 50 MB a call: 50 MB of files took 397 to 559 MB of heap, in a container that has 768 MB. With 25 MB and one at a
  time a card, a check and a send in a row peak at 181 MB. The place is given back with the answer, or after three minutes if a server stalls.
- **Where the bytes never go.** The transcript, the approval's record, the idempotency ledger, the logs: all of them keep the path, the size
  and the SHA-256.
- **The card.** In the cockpit a picture of the image, or the file's icon, with name and size. On Telegram name and size.
- **No list of servers.** The marker decides, for every server.

## The threat, in three lines

It protects the person from a file other than the one they approved, and the database from holding files' bytes. The one who could
cause it is a job still running in the box, or the model. What already contains it: the box holds only that person's files, and a send is
asked. What is missing is the tie between the card and the bytes, so that is the only check added.

## What it does not do

- A marked property reached through `$ref` or `anyOf` is left as the server wrote it. No server Aura runs has one: Gofer and GOWA write theirs in
  place.
- It does not raise a server's own limit: GOWA takes 4 MB for a whole request, so about 3 MB of file
  ([design](2027-01-01-whatsapp-gowa-design.md), what we ask upstream).

## Done when

On the lab VM, in the operator's Chrome with mails to self: a photo of 3 MB and a PDF leave with the
right SHA-256, the card shows them, a file changed after the card is refused, a path outside the box is refused, and no table or log of Aura
holds the bytes.
