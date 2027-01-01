# A file given to a tool: live checks

Spec: `docs/superpowers/specs/2027-01-01-files-to-tools-design.md`. Lab VM, the operator's signed-in Chrome, their Android phone (360 px wide) and
Telegram Web, model mistral-5-flash, Gofer `0.31.0-aura.1`. Every mail went from the operator's own Gmail address to the same address.

The test picture is a PNG of 4,377,616 bytes (SHA-256 `38b24826…`). The PDF, 795 bytes (`45673756…`), was made by Aura as `aura-misura d'esempio.pdf`, with a
space and an apostrophe in its name. Every digest below was computed on the VM, on the files saved from the mails received, not taken from Aura's answer.

## Task 1: a path in place of the bytes (`aura:lab-4195048f0`, 12:55-12:59)

- "Mandami questa foto per mail": the model wrote the path, the card showed the path where the day before there was a wall of base64, and the
  mail left. The same for the PDF.
- Both came back from the inbox with the digest of the original. Before Gofer's own change, a request over 4 MB was refused.

## Task 2: the card shows the file, and only that file leaves

First build, `aura:lab-1c4745e87`, 19:14-19:21:
- The picture, its name and "4,2 MB" on the card. Two attachments of two received mails, one under the other on one card, sent on.
- **One byte added to the picture from outside while its card waited, then "Invia":** nothing left, the record ended `not_run`.
- On the phone: both files and the three buttons on the screen; accepted there, sent.
- **Found there and corrected:** the card said each file twice, the second time as "filename: … content_type: image/png"; it followed the model's order, so on the
  phone the attachments came before the sender; told of the change, Aura showed two digests and asked in words; after "Invia" on the phone the keyboard
  opened over the answer.

Second build, `aura:lab-7eb9d6962`, 19:45-19:48:
- The card reads Da, A, Oggetto, Testo, Allegati, on the desktop, on the phone and on Telegram ("Allegati: aura-misura-tramonto.png, 4,2 MB", then the PDF).
- **The PDF changed by one byte while the card waited, accepted on the phone:** nothing left, and a new card came with 796 B. Accepted, it sent that version:
  the received file has the digest of the changed one (`1d7b5cf4…`).
- The keyboard stays closed after "Invia".
- Four mails read back, eight attachments, all with the digest of what their card showed.

Last build, `aura:lab-416ad0f12`, 19:55-20:00: a received PDF sent on under another name, which the card shows, beside the picture; sent. The same again with the PDF
changed by one byte while the card waited: nothing left and the new card said 796 B. Declined, and Aura then said in words what had happened.

**No bytes at rest,** looked for after each build: a dump of Aura's schema (23 MB), the logs of Aura and Gofer and the run directory hold none of four pieces of
the picture, two in base64 and two in hexadecimal. The dump names its path, as designed.

**Memory:** a card, a check and a send of 25 MB in a row peak at 181 MB of heap in a probe outside the container, which has 768 MB.

## Published

`30a348819` on 2027-01-01 at 20:54, every CI job green on it. The first push (`5b32f8383`) had two red tests, both corrected there: the sweep's test on a real box still planted a two-day-old
directory as one to remove, and the new test over a real MCP server left a row in the shared test database that stopped a later rollback. The lab VM took the published images at
21:26, healthy.

## Cards

Approved by the agent, all `[aura-misura]`, operator to themselves: "foto", "pdf", "foto 2" (refused by Aura, the file had changed), "tutti e due", "dal telefono"
(on the phone), "terzo giro" twice (on the phone; the first refused, the file had changed), "da Telegram", "ultimo", "ultimissimo" (refused by Aura, the file had changed). Declined: Aura's question
after "foto 2", the second card of "ultimissimo".

## Not proven

- A server other than Gofer. GOWA is asked to take the same mark (pull request #1162 there), not tried with it.
- A file near 25 MB through the real container, two people sending large files at once, and pictures of 25 MB served during a send.
- An attachment sent on from a card that waited more than a day: the sweep is now at 72 hours, by tests only.
- **After a refused file the new card comes without a word on why,** in both tries, although the refusal asks the model for a sentence first. Nothing wrong leaves, and the card shows
  the file as it is. Left as it is: a file that changes while its card waits is rare.
- Apple devices.
