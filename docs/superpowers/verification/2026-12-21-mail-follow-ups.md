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

## Task 2: the sweep tells when someone writes (2026-12-22)

Image `aura:lab-87135d86f` (master, 0191 applied, `aura-migrate` exit 0), Gofer 0.28.0-aura.5.

| Step | What happened |
|---|---|
| "segui la mail [aura-misura] attesa 1 che ho mandato" | Followed at once, no question; Aura named the mail and the default deadline (Friday 25 December) |
| Send `[aura-misura] attesa 1b` to an address on `example.com`, and follow it | One approval card, then followed |
| Reply "Confermo" to `attesa 1` from the person's own Microsoft account | Told to nobody: that follow-up stayed open over the next sweep, which had the reply in Gofer |
| The mail server's "not delivered" answer to `attesa 1b` | On Telegram: «[aura-misura] attesa 1b»: ha scritto Mail Delivery Subsystem. The row became answered |
| "Smetti di seguire tutto" and the test mails to the Trash | Eight test mails, checked by id before approving |

**Times.** The answer reached Gmail at 16:13:44, Gofer downloaded it at 16:18:43 and the notice was
sent by the sweep of 16:23:14: about ten minutes. Gofer checks Gmail every 30 seconds while a person
has the mail page open and every 5 minutes otherwise, and the sweep runs every 5, so the notice comes
within about twelve minutes of the mail. The two sweeps took 0.91 and 0.22 seconds with two open
follow-ups on one account: the Gofer `thread_id` filter is not needed.

Cards answered by the agent, all raised by this run: the send of `attesa 1b`, the reply "Confermo",
the move of the eight test mails to the Trash. Each approved once.

Seen on the way:
- Aura said the reply from the person's own account "should count as an answer". It does not, by
  design, and the tool's description now says so.
- Gofer's log repeats `idle [Gmail]/Sent Mail: Unknown Mailbox` for the Gmail account, probably
  because the mailbox's folders have Italian names. The periodic download still brings the Sent mail.
- The first sweep ran one minute before Gofer had the answer and rightly told nothing.

**Not proven:** a reply from a real person; an account that cannot be read, or removed; a sweep on a
follow-up that has waited for weeks, whose read covers about 17 days of the account; the notice
without Telegram.

## Task 3: the deadline and its buttons (2026-12-22 and 23)

Image `aura:lab-5409afc75` (master, 0192 applied, `aura-migrate` exit 0), Gofer 0.28.0-aura.5.

| Step | What happened |
|---|---|
| Send `[aura-misura] attesa 2` and `attesa 3` to the operator's Microsoft address, `attesa 4` to an address on `example.com` | One card holding the three sends, each approved once |
| "Segui tutte e tre. Per attesa 2 e attesa 3 avvisami se nessuno risponde entro le 17:31 di oggi, per attesa 4 il termine normale." | Three follow-ups with the right deadlines. Aura said that answers from the person's own addresses do not count, and that the third deadline falls on Christmas Day |
| The mail server's answer to `attesa 4` | Three minutes after the send, on Telegram: «[aura-misura] attesa 4»: non risulta consegnata. with "Continua a seguirla" |
| "Continua a seguirla" | Toast "La seguo ancora"; open again with its deadline, and the same report was not told again by the next five sweeps |
| The deadline of 17:31 | The host went off at about 17:30 with no sweep in between. Back on at 8:33 the next day, the sweeps of 8:39, 8:44, 8:49 and 8:55 told nothing; the one of 9:00:58 told both on Telegram, numbered, with two buttons each |
| "2 · Rimandami tra 3 giorni" | Open again, deadline Monday 28 December at 9:01 (three working days) |
| The same button again | Toast "Non più disponibile", nothing changed |
| "1 · Non serve più" | Toast "Non la seguo più"; dropped |

The sweeps took between 0.07 and 0.22 seconds with three rows on one account, but for the one of 8:44:
7.25 seconds, while the host was building in WSL and starting Docker. Its cause was not looked into.

Cards answered by the agent, all raised by this run: the three sends, once each.

**Not proven:** the toast of the first "Rimandami" was not seen, only its effect; a reply after a
passed deadline or after a non-delivery; a delay report followed by an answer; the notice without
Telegram, whose typed choices no person has tried.
