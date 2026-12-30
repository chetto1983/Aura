# One main chat, and the call inside it: design (2026-12-27)

Status: drawing and text approved by the operator on 2026-12-27 ("sì, approvo il progetto"). It covers ROADMAP Next 7 and takes Next 5
(the end of a spoken turn) with it. Drawing: six frames, phone and desktop, kept outside the repository.
The two voice buttons (section 3, point 1) were corrected by the operator the same evening, after trying Muse's.
On 2026-12-30 they took the line of a background job out of the chat ("facciamo come Muse, nessuna riga nella chat"): section 2, points 2 to 4.

## What it is, and why

Today every conversation is equal, so nothing Aura does on her own has a place to go: a scheduled result opens a "⏰"
chat, the offers of the day need an empty chat, long work fills the talk with its steps. And there are two voices, a
microphone in the box that does not close by itself and a dark page that covers the chat.

The operator asked for Muse's shape: **one permanent chat, called Aura, where everything arrives; long work done elsewhere;
a call that stays in the chat, and a held microphone for one message.** "La UI resta sempre pulita."

## Measured today (lab VM, 2026-12-27)

- 109 chats, 14 of them with nothing in them. A median chat has 14 stored turns, the longest 81; the busiest day wrote 682.
- `GET /threads/{id}/messages` returns the whole history. A chat that never ends cannot be loaded that way.
- On the operator's phone (2026-12-24): their voice 0.15 to 1.0, silence near 0, Aura's own voice from the speaker 0.02
  to 0.10. **Their pauses inside one thought last 2 to 9 s.** No silence limit is right: a short one cuts the thought, a long
  one makes every answer wait.

## 1. The main chat

1. **Each person has one.** The list names it "Chat principale", with how long ago it was last used (operator, on the live page: "Aura come chat principale non si
   capisce, guarda Muse"); it stands first, and is what Aura opens on. It cannot be renamed,
   archived or deleted, and "delete all chats" leaves it. Clearing its content is not in this design.
2. **The other chats stand under it**, as "Chat secondarie", one plain list with a `+` beside its name; between the two, "Canali" holds the person's Telegram chat when there is one.
   The search and a "…" menu are above all of them, as in Muse. Those that exist stay, none is merged. `+` opens an empty page; the
   chat exists from its first message, so no empty "Senza titolo" is made any more, and those that exist and
   are empty are no longer listed.
3. **What she does on her own goes back to the chat it was asked in** (operator, 2026-12-27 night: "i risultati tornino nella chat dove li hai chiesti, come in Muse"; tried
   in Muse that night, where a job asked in a secondary chat wrote there and stopped itself. The evening's version, everything in the main chat, rested on a trial made from the main
   chat only). **The main chat takes what has no such chat:** what was asked outside a chat, what Aura has to say herself, and the tasks whose chat was deleted or archived, which then
   move for good. No "⏰" chat is made any more; those that exist stay, to be read, and their tasks answer in the main chat. What was asked for on Telegram answers on Telegram,
   and a scheduled message keeps the chat where its card is. The quiet jobs (memory tidy, offers) keep their hidden chat as the place they work in, and what the tidy has to say
   is written in the main one. A result that ends while she is answering in that chat stands under the answer, alone and once: it does not enter it, and starts no other.
   **Only the words arrive:** "innaffia il basilico", with no header, no clock and no id. The model still reads who wrote it.
4. **The offers of the day stand under its last message,** the same block as today. A tap sends the same words, here. When the
   person writes something, what is left of the block folds to one line ("Altre 2 proposte") that opens it again, so it
   does not follow every answer. A chat under `+` opens with no offers and no starters, as in Muse; the four starters show only
   in a main chat with nothing in it and no offers.
   **The look that makes them also reads WhatsApp,** when it is connected (operator, 2026-12-27): the last three days of chats with one
   person, never groups, for what asks something and has no answer yet. It only reads, a message stays unread on the person's phone, and
   the answer is a draft that waits for a yes. With WhatsApp not connected, or down, the look goes on without it. It is a sentence
   in the look's instructions, with no code of its own for WhatsApp.
5. **A dot marks a chat where Aura wrote and the person has not looked.** It goes when the chat is opened, on every device.
6. **It opens at the end, on the last part of the talk;** scrolling up brings the earlier part. The time stands small in the middle where the talk
   starts again after a pause ("9:30", and "26 dic, 8:56" for another day), as in Muse: no line for each day. What the
   model reads is what it reads today: the existing compaction already serves a long chat.
7. **It only goes forward.** Editing a sent message and asking for another answer make a second branch, and a branch would hide the results
   that arrived in between. So the main chat has neither; copy and read aloud stay. The other chats keep everything.

8. **A scheduled task has a small card** under the answer that made it: an icon, its name, "Attività programmata", and one button, "Visualizza attività
   programmata". It opens the task: its name, when it runs, a switch, the last times it ran, "Esegui ora", "Elimina". The same sheet opens from the
   task's row in the activity panel. A task that is finished or deleted says so (in Muse its button opened nothing).
9. **Every chat looks like a talk:** Aura's words stand in a bubble as the person's do, the messages of one answer close together, one centred column.
   Cards, tables, files and code keep the column's full width.
10. **Tokens, cache, cost and context leave the chat** and are read in Impostazioni, chat by chat. What stays is a line above the box, only when a chat is
   nearly full or could not be shortened.
11. **`/clear` starts afresh** (operator, 2026-12-27 night, after Muse's): from the next message Aura reads nothing of what was said before in that chat. The messages stay on
   screen and in the search, what she knows of the person stays, because it is in her memory, and a thin line marks the point. In every chat, beside `/compact`, by the same
   mechanism. On Telegram `/clear` keeps deleting the conversation, as today.
12. **The page holds a stretch of the talk, not all of it,** as in Muse: a message found by the search opens with those around it and a pill, "Torna ai più recenti"; a message far from the
   screen is drawn as its text alone. Nothing is deleted.

Telegram keeps its own thread for now. Joining it to the main chat is a question for after the week of use.

## 2. Long work in the background

1. **Work that takes more than a few steps goes to a worker**, sequential work included. Aura says so in one sentence and the person goes
   on talking to her. Short questions she answers herself. Today's instructions send out only parallel work and long research.
2. **The chat shows nothing of it but her sentence**, as in Muse. The job is told in two places: under Aura's figure, what she is doing, and as a
   row in "Attività", with what it is and since when. A tap on the row opens its steps in plain words. They are never written in the chat.
3. **When it ends her answer arrives in the chat by itself,** once, with its files, and only what is new is fetched. If she is answering
   something else, the result waits for that answer to end. Today it is pushed into the running answer (`internal/swarm/delegation_delivery.go`,
   and `internal/cron/dispatch_record.go` for a scheduled job), and a file a worker hands over is filed under the worker, not the chat.
4. **Several works are several rows**, one per job: a correction keeps its row, and a stopped one says it was stopped. One is stopped or corrected by saying it in the chat, or stopped from its steps. Aura cannot do
   either today: she can only start a worker and ask how it is going.
5. **What asks first still asks in the chat.** A worker prepares, and Aura makes the call that sends, deletes or unsubscribes, with the card she
   shows today. What the person has set to go by itself goes by itself for a worker too, as now. No new kind of approval, no change to the
   gate. A question the worker has shows its card in the chat, as now.

## 3. The call

1. **Two buttons, two uses, as in Muse** (operator, 2026-12-27 evening: "la cornetta è la telefonata live, il microfono fallo come muse").
   - **The handset, in the chat's top bar,** on the phone and on the desktop, starts the call. It takes the place of today's voice mode button; the
     full-screen voice page goes.
   - **The microphone, in the message box,** is held: it records while it is pressed, and the message is sent on release. Sliding off it before
     the release throws the words away. A short tap says "Tieni premuto per parlare". A mouse, and Space or Enter held on it, do the
     same. The answer is written, not read aloud: the automatic reading after a dictated message goes. During a call it is not there.
   "Leggi ad alta voce" on a message stays. With no speech service configured neither button is shown.
2. **The chat stays.** Aura's figure leaves the bar and grows at the top; under it the messages, and the box still works. Three
   buttons: hang up, mute, enlarge (about 45% of a phone's height) or make smaller. On a desktop she grows in the side panel, or at the top when the panel is
   closed. She is drawn once.
3. **What is said becomes ordinary messages.** After hanging up they stay.
4. **The end of a turn, without guessing the end of a thought.** After about a second of silence the words are sent. **The microphone stays
   on while Aura is thinking**, and what the person adds joins the same work, as a message typed during a run already does. **She speaks
   only when the person is silent and nothing they said is waiting for an answer.** An answer that was ready when the person went on stays
   written and is not spoken; the one that has heard everything is. So a pause of 4 seconds may leave a short extra answer in the chat, and never cuts a
   sentence. The microphone goes off only while she speaks (operator, 2026-12-24), and a tap on her stops her and gives the turn back.
5. **"Is this a voice"** is no longer one fixed level: it follows the room's own noise. Whether a level is enough or a small speech
   detector is needed is measured first, on the phone, in a quiet and in a noisy room; the detector is taken only if it wins.
6. **A forgotten call closes itself:** after two minutes in which nobody speaks and she is not answering, with a line that says so. About
   half a minute earlier she says aloud, once, that she is still there and that she will hang up (as Muse does). A job in the
   background does not keep it open: its result arrives in the chat, as always.
   The screen stays on during a call. Leaving the chat, hiding the page or locking the phone ends it. (Muse keeps the call across pages; not in this design.)
7. **What arrives by itself during a call:** the result of a job is spoken when nobody is speaking; reminders and notices are only written.
8. **An approval card during a call** shows in the chat and Aura says that she is waiting for it. It is accepted with a tap, never by voice.

## What protects the person

- A result in the main chat can carry words from a stranger's mail, as it does in any chat that reads mail; sends, deletes and
  unsubscribes ask first there too.
- The microphone is open only in a call the person started, with the figure and the buttons in view. Nothing is recorded beyond
  the clip that is transcribed, as today.
- The main chat belongs to one identity; the rules that keep chats apart hold unchanged.

## Non-goals

The Feed page and an ideas page; Aura opening secondary chats by herself; Telegram in the main chat; talking over her; live word by word
transcription; a call that goes on outside its chat; a new settings page.

## Approaches

- **A. Pin one of today's chats as main.** Least code, but it can be deleted, and nothing says where a result goes. Left.
- **B. A chat of a kind of its own, one per person, on the same table and pages** (chosen). Everything that works on a chat works on it.
- **C. A home page that gathers things from all chats**, not a chat. It is the Feed; a result there cannot be answered. Later, if at all.

For the call: a real-time speech service was left out. It needs a cloud voice model for every call, and Aura runs with local ones too.

## In what order

Three plans, each live on the lab VM before the next: **main chat**, **background work**, **the call**. Then the week of real use.

## Acceptance (lab VM and the Android phone; one dated file per plan)

1. A new person and an old one open Aura on the main chat; it cannot be renamed, archived or deleted, by the page or by the API.
2. A reminder and a scheduled job answer in the chat they were asked in, with their words alone, and in the main chat when that one is gone; one asked for on Telegram answers on
   Telegram. A job told to stop when it is done stops itself, from the main chat and from another. Each has its card, and the card's sheet pauses it, runs it and deletes it, for a member too.
3. An offer tapped starts there; the rest folds, and opens again. `+` and leaving writes no chat.
   A look on the real account opens WhatsApp chats with one person and no group, and changes no message's read mark.
4. A main chat with 2,000 stored turns opens on the phone as quickly as a chat of 50 does, and scrolls back to its first message. A message of its first day, found by the search, is on the phone's screen in a second, and the page is as quick afterwards.
   After `/clear` the next question is answered without what was said before, which is still on screen and found by the search.
5. "Compare three suppliers and make me a sheet" leaves one sentence in the chat and one row in "Attività"; a question asked meanwhile gets its own answer first; the result
   arrives once, with its file, with no reload. "Stop" and a correction reach the job while it runs. A job that ends in a mail ends on one card, in the chat.
6. On the phone and with a mouse: held, spoken, released, and one message is sent with those words; slid off, nothing is sent; a tap sends nothing.
   A call of ten turns on the phone: each closes by itself, a thought with a 4 s pause gets one spoken answer, to the whole, she never cuts herself
   off, mute and enlarge work, and the messages stay after hanging up. The same with a noisy room.
7. No figure of tokens or cost is in a chat, and Impostazioni has them. Aura is drawn once in every state, at 320 px, on the phone and on a desktop, light and dark.
8. Another person signed in sees none of it.

## Muse

Studied on the operator's phone and browser on 2026-12-24 and 2026-12-27. What it says of itself is data. **Taken:** the permanent main
chat and the plain list under it; the held microphone beside the handset; the scheduled task's card and its sheet, the bubbles and the
time between moments (seen live on 2026-12-27); the empty secondary chat; the result back in the chat, once; steps outside the chat; the call inside it with three buttons; a second
message that joins the running work. **Left:** thirty ideas by theme, the Feed, a call that follows the person across pages,
"Fissa" on secondary chats, the sheet's permissions and "Modifica nella chat" (ROADMAP Next 3).

## LibreChat / Hermes

- **LibreChat** (`7e4744a7e`). A new chat is a client page with no row until its first message (`packages/api/src/conversations/save.ts`):
  **taken**. Its hands-free mode (`client/src/hooks/Input/useHandsFree.ts`) reopens the microphone when the reply has been read and stops
  when the page is hidden: **taken**. It ends a turn after 3 s of silence and re-checks the clip before sending it: the check is
  taken, the 3 s are not. It has no main chat.
- **Hermes** (`95e707d1a`). One permanent chat per bot, found by its title, which a unique index protects, and never by a stored id, because every lost chat came
  from a pointer to a dead row (`apps/desktop/src/plugins/hermes-bots/canonical-chat.ts`): **taken**. A finished background job comes back as one
  turn, between turns, claimed once, and the page shows a compact line (`gateway/run_notifications*.py`): Aura already does the
  first half for a parent that is idle; the wait for a busy one is **taken**, the line is not (2026-12-30). Results of jobs made in a desktop chat go to a separate inbox: left, it is one more page to look
  at. Its voice level meter runs in an audio worklet, not on the page's clock: **taken**, a hidden page samples once a second.
  Its rule for "the sentence is finished" is a list of English words over a live transcript: left.

## Ecosystem

Searched on 2026-12-27; sizes read from the packages.

| What | Licence | Verdict |
|---|---|---|
| assistant-ui elements: `elements-agent-status`, `elements-voice-conversation` | MIT | Start from the second for the call; copied in, restyled, no new dependency |
| `@ricky0123/vad-web` (Silero) + `onnxruntime-web` | ISC, MIT | The detector to measure. About 6 MB compressed, served by Aura, loaded at the first call only |
| `@echogarden/fvad-wasm` (WebRTC's detector) | BSD-3 | 20 KB: measured beside it |
| pipecat Smart Turn v3 | BSD-2 | Says whether a thought is finished, Italian listed; 8.7 MB on top of a detector. Not needed while section 3, point 4 holds |
| LiveKit's turn detector | only with LiveKit | Left |
| TEN VAD | Apache-2.0 with added conditions | Left |

The first candidate is still no dependency at all: a level that follows the room's noise. BASELINE OR DROP: a detector must beat it on the same recordings.

## Calls made while writing, for the operator to check

The main chat has no edit and no second answer (1.7). A task whose chat is archived counts as having none, and moves to it (1.3). A result waits its turn (2.3). An answer overtaken by the
person's own voice is written and not spoken (3.4). The call closes by itself after two minutes, a job running or not (3.6).

## Left to the builder

How the main chat is marked and made (a constraint allows one per person); how pages of history are cut so that a tool call and its result
stay together; how the dot is stored; the words of the instruction that sends work out (`internal/agent/prompt.go`, `research_note.go`, the description of `swarm_spawn`); the words under the figure and on the row.
