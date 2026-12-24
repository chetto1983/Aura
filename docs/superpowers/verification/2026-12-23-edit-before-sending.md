# Edit a message before it goes — VM verification

Plan: `docs/superpowers/plans/2026-12-23-edit-before-sending.md`, closed on 2026-12-24 and deleted (read it from git, see the [roadmap](../ROADMAP.md)). CI is green on `1292c9ebe`.
Spec: `docs/superpowers/specs/2026-12-22-edit-before-sending-design.md`.

## Task 1: a message has its own words (2026-12-23)

**Build.**
- Aura: `aura:lab-6e2c6a011`, whose HEAD holds Task 1 (`253e633c8`, `07fbde90f`, `60465152e`, `b7a8b7d5e`) and the peers' commits up to `6e2c6a011`.
- Gofer: an image built by hand from the fork's `c822d00f` and loaded on the VM, before its tag. Its data was copied first. The store stayed at schema 172, and the container was healthy.
- Driven through the operator's signed-in cockpit with Claude in Chrome, in Italian and in the dark theme.

**A first try showed the old words.** Gofer was replaced by hand at 14:04 UTC while Aura kept running, and the three cards still said "Approva una volta", in red. Aura reads a server's tools when it mounts it, and a stateless server (protocol 2026-07-28) replaced in place breaks no session, so nothing makes Aura read them again. The three cards were declined, and Aura, restarted at 14:08 UTC, read the new list. An appliance does not meet this: its updater restarts Aura when an MCP sidecar was replaced after Aura started (`refresh_boxes_and_mounts` in `deploy/aura-image-update.sh`). A hand-made swap on the lab VM needs `docker restart aura`. A remote server updated by its owner keeps its old descriptions until Aura restarts; its cards then keep the words of any other call, which are never wrong. A fix was written (`4e52a1805`) and taken back (`2a9d3946f`) for these reasons.

**Three mails in one step**, four lines each, to the operator's own address, subjects `[aura-misura] invio uno`, `due`, `tre`.
1. The header is neutral: a message icon and no red frame. The answers are "Non inviare" and "Invia", which is blue.
2. The closed lines show the recipient and, under it, the subject, so the three are told apart without opening them.
3. After a decline the line says "Non inviata", and the next one opens.
4. All three declined. Aura answers that no mail was sent.

**Two events in one step**, one with a guest (the operator's second address) and one with none.
1. With the guest: "Non inviare" and "Invia". The closed line shows the guest and the event's title.
2. With no guest: "Rifiuta" and "Approva una volta", in red, because nothing leaves.
3. The header stays red while the second waits.
4. Both declined. No event was created.

**A deletion.** One old test mail to the Trash: "Rifiuta" and "Approva una volta", with the red frame. Declined, and the mail stayed where it was.

**The published Gofer** (`0.28.0-aura.7`, tag on the fork's `1299315e`), put on the VM at 14:45 UTC with Aura on `lab-1cd27cb55`. Subject `[aura-misura] bozza sette`, to the operator's own address.
1. A draft was saved, then sent by its `draft_id` with its subject and no text. The card showed no text. Approved: Gofer refused it ("this would send an empty message: the draft's own subject and text are not used, so give the text to send"), and nothing left.
2. The same draft sent with its text: approved, sent and received. The draft was gone.
3. A reply with `html_body` alone: approved and sent. Its plain text part, read back from the mailbox, holds the answer above the quote.
4. The two mails went to the Trash, through an approved deletion.

**Seen on the way, not part of the task.**
- The first request for the events got no answer from the model's provider, and the cockpit said so. The line of steps said "Ho lavorato 1,5 s" after about three minutes.
- The deletion card shows only the number of the message (`message_ids 100`), not its subject.

**Cards the agent decided,** all on `[aura-misura]` content.
- Declined: six `mail__send_message` to the operator's own address, two `mail__create_event`, one `mail__delete_messages`.
- Approved: two `mail__send_message` (one refused by Gofer, one sent) and one `mail__reply_to_message`, all to the operator's own address, and one `mail__delete_messages` for the two mails sent.

**What this does not prove.** "Inviata" on a line of a shared card was not seen live: the mails that were sent had a card each. Telegram's words were checked by tests only. WhatsApp declares its messages from Task 3 on.

## Task 2: correct a mail in its card and send it (2026-12-23)

**Build.** `aura:lab-417e7c36f`, with Gofer `0.28.0-aura.7`. Desktop, Italian, dark theme, the operator's signed-in cockpit with Claude in Chrome. Every message went only to the operator's own address.

**A mail corrected in subject and body.**
1. The card offers "Modifica" beside "Non inviare" and "Invia". It opens the subject and the body where they were, with the cursor in the subject. The recipient stays plain text. The body grows with its text, and "Annulla" and "Salva" stay in view.
2. A word added to the subject, and the body written again with accents, an emoji and line breaks. "Salva": the card shows the new text, with "Modificato" beside each of the two. It still did 13 s later, after two or three reads of the list.
3. "Invia". Aura answers that the mail left "nella versione che hai modificato prima di approvarla", and quotes the corrected text, not its own.
4. Read back from the Gmail inbox: subject and body are the corrected ones, to the letter.

**Two pages on one reply.** With the fields open and a sentence typed but not saved in the first page, the second page sent the reply as it was. The first page closed the card and says "Reply · … · Non più in attesa". The unsaved sentence went nowhere.

**A second message corrected in the body alone.** Only the body reads "Modificato". Sent, and Aura quotes the corrected text again.

**After a reload** both sends read "Completato · Modificato" among the steps, with the corrected fields and their text. `GET /api/activity` gives the same edits.

**Seen on the way, not part of the task.**
- The first mail left from another account of the operator than the one they had in mind, and its card did not say from which: the model had named no account. The card shows what the call says, and the call did not say it.
- The plain reply of the two pages was refused by the mail server: it left through one account with the other's address as its sender. Aura said so, cancelled it and asked again from the right account, as a new message.
- A step whose call begins with an account number shows that number on its line, where the recipient would help.
- In the first seconds after a deploy a text typed in the cockpit was lost, because the page was still loading.

**Cards the agent decided:** approved, three sends to the operator's own address (one refused by the mail server) and one `mail__delete_messages` for the three copies, after reading in the search result what each number was.

**What this does not prove.** A phone and its keyboard. A body longer than the card shows. An answer from Telegram during a correction. An HTML body. These are covered by tests only.

## Task 3: WhatsApp on the same card (2026-12-23)

**Build.** `aura:lab-90936cb62`, with the WhatsApp server `0.4.0` and Gofer `0.28.0-aura.9`. Desktop, Italian, dark theme, the operator's signed-in cockpit with Claude in Chrome. WhatsApp messages went only to the operator's own number, mails only to their own address, all marked `[aura-misura]`. The new WhatsApp server kept the paired session: no new pairing.

1. **Reading asks nothing.** The list of the last chats came with no card.
2. **A message corrected and sent.** The card has "Modifica", "Non inviare" and "Invia". The text was changed in the card, with accents and an emoji. The bridge's store holds the corrected text, to the letter.
3. **One card for two WhatsApp messages and a mail.** One message sent ("Inviata" on its line), the other message and the mail declined ("Non inviata"). Aura reported the three as they went.
4. **A reaction** has no text, and its card has no "Modifica".
5. **The network cut during a send.** After a minute the send went to the background and ended "Senza esito". Aura said that it did not know, did not send again and asked to look at the phone. The ledger says `unknown`. After the person's next message a new send to the same number was possible.
6. **A send cancelled while it ran** (the server was frozen). Aura said that it had cancelled the call but could not promise that the message had not gone. The ledger says `unknown`.
7. **A scheduled message** asked with `kind=message` still has its own review: recipient, text and time. The text was changed there, "Approva per quell'ora" was pressed at 21:39 for 21:44, and the message left once, at 21:45:06, with the changed text.
8. **A reminder to oneself on WhatsApp** has no card, by design: it reaches only the operator.
9. **A mail that the server refuses** (an account that does not exist) does not hold its recipient. In the same turn Aura asked to send it again from the right account, and the card came.
10. **The bridge's log** holds neither the number nor the text.

**Found: an approval that never ran.** Two cards were waiting when a reminder of the same conversation fired and wrote its outcome in the chat. Both were approved. Nothing ran and nobody was told: `prepareParkedTurn` runs the approved calls only when their turn is the last one, and the reminder's record had come after it. The two calls ended "Non eseguito" at the next message. The defect is older than this plan.

**Fixed and checked** (`b3ffe2ba6`, on `aura:lab-b3ffe2ba6`). The same scene again: two reactions waiting, a reminder of the conversation written after them at 22:30, both approved at 22:54. Both ran, once each, the turn went on, and Aura reported the reminder and the two reactions.

**Seen on the way, not part of the task.**
- A model that did not answer for two minutes leaves "rimandala per riprovare" under a send that had already gone.
- A message typed while a run is failing is kept, but it is not shown until the next turn.
- The panel says "Message sent to … at 21:45." in English.

**Cards the agent decided.**
- Approved: five `whatsapp__send_message` or scheduled messages to the operator's own number (one corrected, one sent, one cut, one cancelled, one scheduled), one `whatsapp__send_reaction` and one `mail__send_message` that never ran, two `whatsapp__send_reaction` after the fix, and one `mail__send_message` that Gofer refused.
- Declined: one `whatsapp__send_message` and two `mail__send_message`.

**On the phone (2026-12-24, 08:30).** The message cut from the network and the cancelled one are not in WhatsApp on the operator's phone: a search for each finds nothing, while the same search finds four other test messages of that day. So "Senza esito" was a message that never arrived.

**What this does not prove.** A group, a file or a voice message. An answer from Telegram. A consent stored for a phone number that meets the same person's `@lid` address.

## Task 4: decide from the panel (2026-12-24)

**Build.** `aura:lab-1f74629cf`, with Gofer `0.28.0-aura.9`. Desktop, Italian, dark theme, the operator's signed-in cockpit with Claude in Chrome. Mails went only to the operator's own address.

1. **Two mails waiting in conversation A, conversation B open.** "Da decidere" shows two rows, told apart by their subjects, none open. A row opens in place on the thread's card: values, "Modifica", "Non inviare" and "Invia".
2. **Corrected in the panel.** Subject and body changed there and saved: both read "Modificato". Opening conversation A shows the same correction in its card.
3. **Both answered with B open.** The first sent, the second declined. After the first answer nothing ran; after the second, one run started. B did not move. A held Aura's answer: the first mail left with the corrected text, quoted, and the second did not. The mailbox has the corrected text.
4. **The page closed at once after "Invia".** The run started and ended without a reader, the mail left once, and A held the answer when it was opened again.
5. **The conversation of the row is the open one.** A deletion approved from the panel: the open thread went on by itself, once.
6. The panel's history says "Approvata · solo questa volta · Modificato" and "Rifiutata".

**The updater's clean-up, on the same VM.** The disk had filled at 23:14 the evening before and Postgres stopped for four minutes: every tick pulls the moving tags, also while an update waits for consent, and the builds they replace were removed only after an apply (`3067ee937`). The new clean-up, run once by hand from the committed script: untagged images from 15 to 6, free space from 2.4 to 6.8 GB. The images in use were refused by Docker and kept.

**Cards the agent decided.** Approved: two `mail__send_message` to the operator's own address, one `mail__delete_messages` for the two test mails, after reading in the search result what each number was. Declined: one `mail__send_message`.

**What this does not prove.** A phone. A conversation that is busy, or a full registry, when the last answer comes: tests only. A restart between the answer and the run: the accepted call closes as not run after 30 minutes, by design. The clean-up inside a real tick of the timer.

## After the final review (2026-12-24)

**An invitation the calendar server refuses.** Gofer `0.28.0-aura.10` (fork `8ba0bb75`, image digest `sha256:c68fcf17…`), swapped on the VM at 01:53 with Aura unchanged. Aura was asked for an event with a guest in a calendar that does not exist. The card was approved and Gofer refused the call before writing anything. Aura said that the server had refused it, not that it may have gone out, and a second card with the right calendar came at once. That one was declined, and no event was created. Before this version the same refusal read "may have gone out" and held the guest's address.

**The last fixes.** `aura:lab-e6c79f6a9` at 04:20: this plan's `a451038fd` with the phone frame and the first part of the settings on top, Gofer `0.28.0-aura.10`, WhatsApp `0.4.0`. Desktop, Italian, dark theme, the operator's signed-in cockpit with Claude in Chrome. Mails went only to the operator's own address.

1. **Words that do not promise.** Two mails in one turn. After "Invia" on the first, its line in the thread and the panel's history both said "Approvata · parte quando rispondi anche alle altre". After the second, the history said "Approvata · non ancora partita" until the run, then "Approvata · solo questa volta".
2. **The page gone before it asked the server to go on.** The page's request to `/agent/run` was held back in the browser, "Invia" was pressed on the second mail and the page left. The answer was given at 03:21:25 UTC. The server started the run at 03:21:37, twelve seconds later, once. Each mail arrived once, and the conversation held Aura's answer when it was opened again.
3. **The page that stays.** Two deletions approved with the thread open: each went on at once, and no second run followed.
4. **"Annulla esecuzione" after one approval.** Two mails, the first approved, then the run cancelled. The history says "Annullata" for both, the ledger holds both as cancelled, no run started in the minute after, and nothing left.

After the first deletion the search still showed one of the two test mails under Sent, so Aura asked to delete it again. Gofer refused that second call, because the mail was already in the Trash and deleting it there is for good. Aura said so, and both mails are in the Trash.

**Cards the agent decided.** Approved: one `mail__create_event`, refused by Gofer; three `mail__send_message` to the operator's own address, two sent and one cancelled with its run; two `mail__delete_messages` for the two test mails, after reading in the search result what each number was, the second refused by Gofer. Declined: one `mail__create_event`. Cancelled unanswered: one `mail__send_message`.

**What this does not prove.** A phone. A conversation that is busy, or no free slot, when the page asks to go on, and a second tab: tests only. A restart inside the twelve seconds: the message does not leave and closes as not run. "Invia" and then Stop before the run has an id: the message can still leave.
