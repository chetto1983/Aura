# The card names what it touches: runs on the lab VM, 2026-12-24

- **Spec:** `docs/superpowers/specs/2026-12-24-card-names-what-it-touches-design.md`
- **How:** through the agent, in the operator's Chrome; Telegram through Telegram Web. Mail went only
  between the operator's own accounts, a Gmail and a Hotmail, marked `[aura-misura]`, and only marked
  mail was deleted. Times are the VM's, Europe/Rome.
- **Cards decided by the agent:** all of those named below. No card of the operator's own work was
  answered.

## Trash asks nothing, a deletion for good shows its subjects (Task 1)

Gofer `0.28.0-aura.12` and `aura.13`, Aura `aura:lab-6d66c836f`, 11:18 to 11:40.

| What was asked | What happened |
|---|---|
| "Cestina" one mail sent to oneself | no card; the Inbox copy went to Trash, the Sent copy stayed |
| "Cancella per sempre" two mails, one subject with a comma | one card, the two subjects on two lines, the comma readable |
| the same card declined | nothing deleted |
| asked again and approved | after a sync no copy left in Inbox, Sent or Trash |
| the same from Telegram, two mails | subjects one to a line, approved, both gone |
| a mail deleted for good right after it was sent | the Sent copy went; the Inbox copy arrived later and stayed, and Aura said so |
| the day's 16 marked mails at once (13:38, `aura.14`) | one card with 16 subjects, approved; a new search in every folder found none |

Cards: `mail__send_message` approved 5 times, `mail__delete_messages_for_good` declined once and
approved 4 times.

## Every mail shows the address it leaves from (Task 2)

Gofer `0.28.0-aura.14`, Aura `aura:lab-06eba9bda`, 13:22 to 13:37.

| What was asked | The card | What arrived |
|---|---|---|
| a mail from the Gmail to the Hotmail | `from` the Gmail | from the Gmail, in the Inbox |
| a mail from the Hotmail to the Gmail, in the same group | `from` the Hotmail | from the Hotmail, in the Gmail's Spam |
| a reply to the first | `from` the Hotmail | sent; the arrival was not opened |
| a forward of the second | `from` the Gmail, `original_subject` with the forwarded subject | sent; the arrival was not opened |
| a scheduled task made on `aura.13`, whose goal names the account by its id | the task's own card, before the change | ran at 13:36 on `aura.14`: one mail, and the result names the address |

Before the change the card of a send showed the account's id, a UUID, and no address (seen at 13:26 on
`aura.13`).

Cards: `mail__send_message` approved twice and declined once, `mail__reply_to_message`,
`mail__forward_message` and the scheduled task approved.

## The other deletions name what they delete (Task 3)

Gofer `0.28.0-aura.15`, Aura `aura:lab-857a4c22d`, 15:12 to 15:17, and Gofer `aura.16`, Aura
`aura:lab-b20756620`, 16:24 to 16:29. The objects were made for the run and marked.

| What was asked | The card | What happened |
|---|---|---|
| delete a folder inside another, on the Hotmail | the folder's whole path and the account | approved, gone |
| delete the folder that held it | the same | approved, gone |
| empty the Trash | `Trash` and the account | declined, nothing changed |
| remove an account | the account's address | declined, nothing changed |
| delete a tag (`aura.16`) | the tag's name and the account | approved, gone |
| a nested Outlook folder just created (`aura.16`) | none | listed as `aura-misura madre/figlia`; on `aura.15` its path was doubled |

Cards: `mail__delete_folder` approved twice, `mail__delete_tag` approved once, `mail__empty_folder` and
`mail__remove_account` declined.

### Drafts and mail waiting to be sent

Gofer `0.28.0-aura.17`, Aura `aura:lab-0ebe46868`, 16:40 to 16:50, on the Gmail.

| What was asked | What happened |
|---|---|
| put in Trash a mail scheduled for two days later | the deletion was refused; Aura cancelled the send, then moved the mail to Trash. The send reads `canceled` in Gofer's database. No card |
| delete a draft seen in the list | moved to Trash, no card |
| discard a second scheduled mail for good | one card with its subject, the right id at the first call; approved, the send reads `canceled`, the mail is in no folder |
| delete the day's marked mail and folders | a first request took older test mail too: its four cards were cancelled together with "Annulla esecuzione". The second one had the exact subjects, one card for each account. The folders went to Trash |

Cards: `mail__send_message` approved twice (both scheduled, both cancelled before their hour),
`mail__discard_draft` approved once, `mail__delete_messages_for_good` approved twice and cancelled four
times, `mail__delete_folder` approved twice.

The two cards of a deletion for good differ only by their mails: they do not say from which account.

Gofer `0.28.0-aura.18`, Aura `aura:lab-2d639cf4f`, 17:35 to 17:45, after the final review.

| What was asked | What happened |
|---|---|
| delete a Gmail tag that holds another one | Aura saw the inner tag and asked first. Its call did not name it, because Aura still had the tool list of `aura.17`: Gofer refused, and both tags stayed |
| delete a tag that exists in Gofer alone, with another inside | only the tag on the card went, as it said |
| the same tag again, at 17:43, on `aura:lab-72dc10858`, which had read the new tool list | the card shows `nested: aura-misura madre/figlia`; approved, both tags are gone from Gmail. The request said "with what is inside", and Aura also moved the one marked mail that had the tag to Trash; it was put back |
| delete four test folders for good, already in the Hotmail's Trash | four cards with the folder's path and the account, approved, gone |
| on the Hotmail, move to Trash with `move_messages` a mail scheduled for two days later | refused; Aura said why and offered to discard it. One card with its subject, approved: the send reads `canceled` |

Cards: `mail__delete_tag` approved three times (once refused by Gofer) and declined once,
`mail__delete_folder` approved four times, `mail__discard_draft` approved once, `mail__send_message`
approved once (scheduled, cancelled before its hour).

## Stop holds what was just approved (Task 4)

Aura `aura:lab-b20756620` (commit `60d14e323`), Gofer `aura.16`, 16:12 to 16:29.

| What was done | What happened |
|---|---|
| "Invia" and Stop at once | the line says "Non eseguito"; after a sync the mail is in no folder of either account |
| two cards, one approved, then Stop | the first is cancelled, the second stays open; approved afterwards, only the second mail arrived |
| "Invia", then Stop while Aura writes her answer | the mail had left and its line says so; the notice says part of the work was done |
| "Invia", then the page left at once | the mail left and the answer is in the conversation |

Cards: `mail__send_message` approved 6 times.

The words on a held card, Aura `aura:lab-2d639cf4f` (commit `768d6f4b0`), at 17:25: with two cards and one
approved its line reads "Approvata · parte quando rispondi anche alle altre", after Stop "Annullata", and the
other card stays open. That one was declined; Aura said that neither mail had left. Cards:
`mail__send_message` approved once and declined once.

## How often a wrong value cost a second card

Of the approved calls that reached Gofer, 32 named everything right: 12 sends, replies and forwards, 7
deletions for good, 8 folders, 3 tags and 2 drafts. Three did not, and each cost one more card or an
answer in words:

- `discard_draft`, twice on `aura.15`: the model gave the message's id for the draft's. Since the words of
  `aura.17` say which id it is, 2 of 2 are right.
- `delete_tag`, once on `aura.18`, with the old tool list still loaded.

## What this does not prove

- Days of use: how often a model writes a wrong name over many mails and long subjects.
- `delete_signature`, `delete_identity` and `mark_folder_read`: tests only. So are a folder deleted for good
  with its subfolders, and any mailbox that is not Gmail or Outlook.
- The cards of two deletions for good in two accounts look alike: they show the mails, not the account.
- Stop, with a page closed in the instant between Stop and the answer's reply, or with a reply that hangs for
  more than 12 seconds: the mail then leaves. And `/stop` or `/cancel` on Telegram right after an approval.
- Outlook showed the copy of a mail just sent only after a sync: a deletion for good right after a send can
  leave a copy that arrives later. Aura said so.
