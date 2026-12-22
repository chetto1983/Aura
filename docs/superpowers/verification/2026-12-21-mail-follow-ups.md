# Mail follow-ups: live checks

Plan: [2026-12-21-mail-follow-ups.md](../plans/2026-12-21-mail-follow-ups.md). One section per task, run on
the lab VM through the cockpit in the operator's Chrome.

## Task 1: follow, list and stop from chat (2026-12-22)

Image `aura:lab-7b2bee98c`, deployed with `scripts/lab_vm_deploy.sh aura`; `aura-migrate` applied 0190
and exited 0.

| Asked in chat | What happened |
|---|---|
| Send `[aura-misura] attesa 1` from the operator's Gmail to their Microsoft address | One approval card with recipient, subject and body; sent |
| New chat: "segui la mail [aura-misura] attesa 1 che ho mandato; se non risponde entro venerdì avvisami" | `tool_search` found `mail_follow` at the first try, `mail__search_messages` found the mail, a card showed recipient, subject, date and deadline and asked; on "sì" the tool stored follow-up 1, deadline Friday 25 December 23:59 |
| "cosa stai seguendo?" | One row: subject, who is awaited, deadline |
| "smetti di seguirla" | `mail_follow stop`, follow-up 1 dropped, the mail untouched |
| "e adesso cosa stai seguendo?" | Nothing |

Cards answered by the agent, all raised by this run: the test mail's send (once), the "Seguo questa
mail?" question (sì).

Seen on the way:
- Aura says "ti avviso entro venerdì 23:59", but the deadline notice waits for working hours (Monday
  9:00 here). Task 3 puts that in the tool's description.
- The confirmation is a text box to type "sì" in, not buttons: the model asked with `ask_user` and no
  options. The operator then removed the question: following is undone with one sentence (Task 2).

**Not proven:** any notice (Tasks 2 and 3); a mail the person received; two mails with the same
subject; a chat from Telegram.
