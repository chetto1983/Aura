# Before the week of real use: what the first start showed

Run on the lab VM on 2026-12-31, in the operator's account and their Chrome, over the cockpit's public address, on Telegram
Web and on the operator's Android phone. The builds go from last night's (`keep/aura:idee-final`, Gofer 0.30.0-aura.7) to
`aura:lab-8f98d674b` with Gofer 0.30.0-aura.10.

## The notice of a followed mail

Two mails sent to the operator's own address had a deadline passed while the VM was off. It started at 14:24.

| Step | What happened |
|---|---|
| The first sweep after the start (14:31), and a second mail (15:03) | One bubble each in the main chat: who has not answered, the subject, "di ieri", and "Vuoi che prepari un sollecito?" |
| The phone | The device was reached |
| The buttons | "Prepara il sollecito", "Ricordamelo tra 3 giorni", "Non serve più". The panel counts one decision |
| "Prepara il sollecito" | The request goes by itself, and the button is off while Aura works |

**Found, and fixed the same day:**

- **For a moment the bubble said "Te lo ricordo giovedì 31 dicembre"**, the day it was, in place of the buttons: the page
  still held the list read before the notice. It now says nothing until the list has been read again: right on the second
  notice, with the buttons 0.09 s later.
- **"Prepara il sollecito" saved a draft, and nothing asked to send it**, five times out of five. Changing the words of the
  tools did not help: to the model, to prepare a mail is to save it. The button now says "Manda un sollecito per la mail
  «…»". That sentence gave the card that sends four times out of four: twice typed, once from the button, once on Telegram.
- **The row of a closed browser showed the tool's own word**, "close · gmail". It now shows the site and "Browser chiuso".

## The card of a message that leaves

The card of an answer showed "Reply", the tool's name in code, `message_id 4153`, `draft_only` and English names. Muse,
looked at the same day with the same mail, asks "Vuoi consentire a Muse di inviare questa e-mail su Gmail?" over "Da", "A",
"Oggetto", "E-mail originale" and the text, with "Rispondi" and "Non rispondere".

| Request | Title | What it shows |
|---|---|---|
| A reminder | "Risposta da inviare" on Telegram; in the cockpit "Messaggio da inviare", seen before the server said the kind | Mail originale, Da, A, Testo; Modifica (cockpit), Non inviare, Invia |
| A forward | "Messaggio da inoltrare" | The same, and it was sent after "Invia" |
| An event with a guest | "Invito da inviare" | Account, Calendario, Titolo, Inizio "7 gen 2027, 10:00", Fine, Fuso orario, Invitati |
| Deleting a draft | The server's own, "Discard a draft" | The subject, and the account's id: Gofer 0.30.0-aura.10 names the account, not seen live |

- What kind of message it is comes from the server (`_meta.message_kind`), and so does which argument names an id
  (`_meta.named_by`), which the server checks.
- A longer yes says how far it reaches: "Invia sempre in questa chat, a chiunque". The first wording was cut on Telegram's
  button and was shortened after the run.

## Typing in a paper's fields while its app opens

Excel's page takes the keyboard when it has started, some seconds after the paper's fields are there. The first fix passed
its tests and did nothing live: the field looked focused and the letters went into the sheet. The second worked only for a
field entered after the app's frame was on the page. With the third, " uno due tre" typed from the first instant stayed in
the title, and a click in the sheet took the keyboard there. The sheet drops letters typed at once after a click, also with
no field touched before: that is the app's.

## The phone

The list, a paper, its sheet, "+" and the filters of Documenti were used on the phone. "Foto e video" is Android's own name
for the choice that opens every file.

## The clean-up

33 invented papers moved to the Trash, and their twelve invented companies deleted. Eleven documents stay, none of them from
these runs.

## Cards decided by the agent

- Declined: the reminder as a draft, four times; the reminder to send, four times, one of them on Telegram; the invitation,
  twice; one question of the model.
- Approved: deleting the test draft; one forward, from the operator's address to the same address.
- By mistake: "Non serve più" on the first followed mail, a test one. A bar had come and moved the buttons (roadmap).
- In Muse: one reply, declined.

## What this does not show

An invitation, a changed event or an answer to an invitation that really leaves; the shortened words on Telegram's buttons;
an iPhone.
