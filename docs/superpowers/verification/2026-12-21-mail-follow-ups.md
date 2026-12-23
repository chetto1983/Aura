# Mail follow-ups: live checks

Plan: `docs/superpowers/plans/2026-12-21-mail-follow-ups.md`. One section per task, run on
the lab VM through the cockpit in the operator's Chrome.

**Closed on 2026-12-23:** every CI job green on `3a0c23c41`, run 51396510059.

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

## Task 4: the reminder (2026-12-23)

Image `aura:lab-2f870a05f` with Gofer 0.28.0-aura.5, then `aura:lab-6a1ef92d3` (0193 applied,
`aura-migrate` exit 0) with Gofer built from the tag `v0.28.0-aura.6`.

| Step | What happened |
|---|---|
| Send `[aura-misura] attesa 5` to the operator's Microsoft address, follow it, then bring its deadline forward to 9:25 | The notice came on Telegram at 9:28 with "Prepara il sollecito" first |
| "Prepara il sollecito" | Toast "Preparo il sollecito". Aura drafted a short, polite reply to the right mail, and one card showed recipient, sender and text |
| "Prepara" of another follow-up while that card waited | Toast "Prima rispondi alla richiesta in sospeso"; the card stayed as it was |
| Approve once | Sent at 9:29 |
| The follow-up reopens | **Failed.** The reminder had left without `In-Reply-To`, so Gofer put it in another conversation. Gmail gives a sent message a new Message-ID, and Gofer answered with the one it had submitted |
| Fix in the fork (4a4820d6, offered upstream as cristianadrielbraun/gofer#286), new Gofer on the VM | The mail store went from schema 171 to 172 in under a second, 3632 messages, `quick_check` ok |
| "Prepara il sollecito" again, from the panel | Aura read the conversation, said that a reminder had already gone at 9:29 and drafted none |
| "Sì, prepara un secondo sollecito" | One card, approved once, sent at 10:29 in the same conversation, on the sender's side and the recipient's |
| The follow-up reopens | The first sweep after it, at 10:32, reopened it in silence, deadline Monday 28 December at 10:29 (three working days) |

The new store format is one way: Gofer 0.28.0-aura.5 refuses it. A copy of the old store was made on
the VM before the change.

Cards answered by the agent, all raised by this run: the send of `attesa 5` and the two reminders, once
each.

**Not proven:** the answer of a real person to a reminder; a reminder from a Microsoft or IMAP account.

## Task 5: the Aura panel (2026-12-23)

Image `aura:lab-2f870a05f`, and once more `aura:lab-55da6c910`, whose cockpit also holds the one-line
turns of the compact cards.

| Step | What happened |
|---|---|
| Open the panel with expired, open and answered follow-ups | "Da decidere" lists the expired ones with three buttons and the head counts them; "Aura aspetta" lists the open ones with "Non serve più" and the answered one with "Continua a seguirla" |
| "Prepara il sollecito", with half-typed text in another chat | It opened the conversation where the person had asked, with the sentence in the box and not sent; the other chat kept its text |
| "Rimandami tra 3 giorni" | The row moved to "Aura aspetta", deadline 28 December |
| The same button, and "Prepara il sollecito", on the Telegram notice | Both "Non più disponibile" |
| "Non serve più" on the three open rows | Each row left the list at once |

At the end the twelve test mails still in the mailboxes were moved to the Trash, none deleted for good.

## After the final review (2026-12-23)

The review of the whole plan found three gaps, fixed before landing: a reply that crosses the person's
own reminder, a mail server that cannot list its accounts, and a conversation whose id Gofer changes.
The second reading passed them and asked that one unreadable message no longer hold the other
deadlines of its account, which is fixed too.

**Not proven live, only by tests** (unit, and Postgres for the store): the sentence after an hour without
any account, the conversation that moved to another id or is gone, the crossing reply.
