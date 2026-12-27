# Phone notifications, part 2: runs on the lab VM and the phone, 2026-12-27

- **Plan:** `2026-12-27-push-notifications-2`, closed the same day and read from git.
- **How:** the operator's Android phone over ADB, only while Aura was the page in front, and the cockpit in
  the operator's Chrome on the computer. Times are Europe/Rome. Of the phone's notices only Aura's were read.
- **Decided by the agent:** three questions, answered "uno", and two cards, the creation of its own two one-shot
  jobs, approved. All were raised by its own `[aura-misura]` messages.

## See the devices, remove one, back after a sign-in (Task 1)

Aura `aura:lab-1432a16e1`: a throwaway merge of master `20241a1de`, `strumenti-1`, the proposals and this
branch at `5c198ac6d`, its migration as 0200.

| What was done | What happened |
|---|---|
| the list on the computer before the phone opened the new cockpit | "Dispositivo senza nome · Mai raggiunto": saved before names were kept |
| Aura closed and opened on the phone | "Chrome · Android" |
| a question from Aura, the phone on its home screen (13:40) | the notice on the phone about 20 s later; the list: "Raggiunto oggi, 13:40" |
| "Rimuovi" on the computer, confirmed | the question names the device and sends to Sicurezza; the row left at once |
| a second question (13:42) | no new notice in 50 s |
| Aura closed and opened on the phone | still off, "Spente", not in the list |
| "Attiva" on the phone (13:44) | on, one "Notifiche attive", the row "Questo dispositivo · Raggiunto oggi, 13:44" |
| signing out on the phone (13:45) | the sign-in page; the device left the list on the computer |
| the operator signed in again on the phone and touched nothing else | the device was back in the list, with no second "Notifiche attive" |
| a third question (13:58) | the notice on the phone, 13:58:18 |

**What this does not prove:** an iPhone or an iPad; two people on one browser; a push service that hangs
or refuses for seven days; a sign-out during a start. The last four are covered by tests only.

## Reminders, finished work, and notices that go away (Tasks 2 and 3)

Aura `aura:lab-6e086bccb`: a throwaway merge of master, the module switch and Tasks 2 and 3. Scheduled jobs of
one `[aura-misura]` conversation.

| What was done | What happened |
|---|---|
| a test page in the phone's Chrome, the screen locked | the page's "no longer in front" request left 0.6 s after the lock, 0.7 s after Home |
| two reminders for 16:03, the phone in use until 16:02:49, then locked | **one of the two arrived**, 16:03:29. Both runs completed, the queue was empty, no warning in the log. It was the first push after the deploy |
| three reminders at 16:10, the phone locked | three notices, 16:10:28 |
| two reminders at 16:15, the phone locked 11 s before | two notices, 16:15:29 |
| Aura opened from its icon on that conversation | its notices gone |
| a card waiting (16:17), answered on the computer, then Aura opened on the phone | "Aura aspetta la tua conferma" gone |
| a job at 16:22, the cockpit closed everywhere, the phone locked | "Attività finita", with no detail on the lock screen; the tap opened the conversation with its result |
| a job at 16:26, the cockpit in front and touched on the computer | the run completed, no notice on the phone |

**The one that did not arrive is not explained.** The next first push after a deploy, below, delivered both.

## Reminders always told, the open chat, no ids (after the final review)

Aura `aura:lab-547c2f7a1`: this branch at `910ae21ac` with the first task of the main chat on top.

| What was done | What happened |
|---|---|
| two reminders for 17:30, the first push after the deploy, the phone locked, the cockpit in use on Impostazioni | both on the phone, reached at 17:30:47 |
| the answer to that request, in a chat whose older answers list task ids | the two reminders' words and time, no id |
| a reminder at 17:43, its chat open and not touched | written 17:43:21, on the screen by itself at 17:43:56, as "⏰ prova uno" with no line above it |
| a second at 17:45, the page's looks held back, then a message sent about 20 s after it was written | Aura answered with that reminder's words; the page showed it before the message, with no "1 / 2" |
| Aura opened on the phone, a card having been declined on the computer | "Aura aspetta la tua conferma" gone, the two reminders of another chat still there |
| that chat opened on the phone | its two reminders gone |

The operator had deleted every chat between the request and 17:30, so those two reminders each opened a "⏰" chat of its
own, as today. The main chat's plan ends that.

**What this does not prove:** the quiet hours over a finished task (they are the operator's own setting); a task that
fails; an iPhone or an iPad; two people on one browser.

## A message typed while Aura answers (after the push)

Aura `aura:lab-89c313a46`: `557162ac5` with more of the main chat on top, 18:41, a chat of three messages, the
third sent in the middle of a long answer.

- **What the fix promised holds:** the six turns are on one line in the database, and Aura answered the third
  message knowing the story she had just told ("Faro.").
- **Two faults seen, and corrected in `efbc83875`:** the stored message began with a sentence in
  English meant for the model, and because of it the page no longer knew its messages, so the first one of the chat
  showed "2 / 2" until a reload. Tried twice, the same both times.
- **Corrected, seen on `aura:lab-c895c2b12`** (that commit with the main chat on top), the same steps: the message as it
  was typed, "Mulino" as the answer, and no "2 / 2" at any moment of the run.
