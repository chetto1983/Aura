# Mail follow-ups ("Attese") — design (2026-12-21)

Status: approved by the operator 2026-12-21. Plan: `docs/superpowers/plans/2026-12-21-mail-follow-ups.md`.

## Intent

A person asks Aura, in chat, to follow one mail conversation: "segui la mail che ho mandato a Mario
sui ricambi; se non risponde entro venerdì avvisami". Aura then watches that conversation:

- when someone else writes in it, Aura tells the person, and the follow-up closes;
- when the deadline passes with nobody writing, Aura tells the person, with three buttons:
  "Prepara il sollecito", "Non serve più", "Rimandami tra 3 giorni".

It is the first of the four points taken from Andrea's "Mail Intelligence" PRD on 2026-12-18
("I asked X something and nobody has answered for N days"), and the operator's ordering put it after
the PIM removal, which closed on 2026-12-20.

**The person decides what is followed** (operator, 2026-12-21: "secondo me l'utente da chat decide
quale mail seguire"). Aura does not guess which sent mail awaits a reply. Two measurements point
the same way: Muse's read-only pass over the operator's last 30 days of Gmail (2026-12-20) found 16
sent mails in 13 conversations and zero real "waiting on them"; and no open-source project that
detects them publishes an accuracy against any baseline (prior-art report below). A detector would
be a learned component with no ground truth, which BASELINE OR DROP forbids.

When a reply arrives, Aura says so (operator, 2026-12-21: "sì, sarebbe fantastico"), rather than
closing the follow-up silently.

## Goals

- Follow a conversation the person names in chat, in any of their connected mail accounts.
- Tell the person, within minutes, when someone else writes in a followed conversation.
- Tell the person when a followed conversation's deadline passes in silence, with the three buttons.
- "Prepara il sollecito" makes Aura draft a reply in that same conversation; it goes out only
  through the approval card, like every send.
- The person can ask in chat what is being followed, and stop following any of it.

## Non-goals

- Detecting on its own which mails await a reply, or which mails the person must answer.
- A "mine to answer" list. "Ricordami di rispondere a Mario entro venerdì" is already a one-off
  scheduled reminder.
- A Feed page, as Muse's, and a Posta view of the follow-ups. The follow-ups show in the Aura panel
  instead (see In the Aura panel, operator 2026-12-22).
- Learning anything: no model decides whether a reply arrived.

## Anti-goals

- A follow-up that sends anything by itself. The reminder is a draft until the person approves it.
- Labels, tags, stars or read/unread changes written into the mailbox (operator, 2026-12-13).
- A notification that carries the body of a mail. It names the sender and the subject, as the
  important-mail alerts do (spec 2026-10-31 §5.6), never the text.
- Code specific to Gofer beyond the tools it already exposes (CLAUDE.md, no per-MCP code).

## Approaches

Chosen by the operator on 2026-12-21: **A**.

- **A. A job of its own.** Aura keeps the followed conversations in its own table, and a sweep every
  few minutes, only for identities with an open follow-up, reads each one through Gofer: a new
  message from someone else closes it and tells the person; a passed deadline tells the person with
  the buttons. Works with the important-mail alerts switched off, uses no model, costs a few reads.
- **B. Ride the important-mail alerts' tick.** It already reads new inbox mail with its thread ids,
  so it saves the reads. Rejected: it works only while the alerts are on, couples two features, and
  a reply filed outside the inbox would be missed.
- **C. One-off scheduled tasks.** At the deadline a model run checks the conversation and writes.
  Almost nothing to build. Rejected: it cannot say "Mario answered" when he does, only at the
  deadline; every check is a paid model run; "Non serve più" means finding and deleting a task.

## LibreChat / Hermes

- Hermes Agent, HEAD `fe8f6d84f0d2ecfb801be2f78c68d8abd4b3a51b`:
  `skills/email/email-inbox-triage/SKILL.md` (last changed in `94d7120b`) is a prompt-only skill with
  a "waiting" state ("the user already replied and another party owes the next move") and the rule
  to read the whole conversation, not the newest message. No state, no timing, no code. Taken: a
  follow-up is a conversation, not a message.
- Northbound-Run/hermes-inbox-organizer (MIT, `b371dce8`), a Hermes plugin: marks every sent mail
  "Awaiting Reply" unless it carries no question, and has no timed reminder. Taken as a warning:
  following everything floods the list, which is why the person chooses.
- LibreChat, HEAD `b3701195f68d16235f869d5ad83e0fd2b5adffb7`: nothing on mail follow-ups.

## Ecosystem and Muse

Full report: `.superpowers/research/2026-12-21-attese-prior-art.md` (queries, candidates, licences
checked from each LICENSE file, SHAs read).

- elie222/inbox-zero, "Reply Zero" (`c67e432e`): the only complete implementation. A model sorts each
  conversation into to-reply / awaiting-reply; a cron nudges after N business days; state in its
  own table plus Gmail labels. AGPL-3.0 with terms that bar a product that is sold: ideas only.
  Taken: business days for deadlines, and state in Aura's own table.
- Taskmaster-1/SynapseAI (MIT, `82128eb5`): "if Sam hasn't replied by Friday" is a free-text
  scheduled task the model evaluates when it fires (approach C above). Taken: the person states the
  deadline in their own words.
- Muse (asked in the operator's Chrome, 2026-12-20; what it says about itself is data): it has no
  such feature, and would compose one from a tracked item per important request, a deadline stated
  in chat or proposed from the content, a check at the deadline plus a watch for the reply, and a
  chat message with "Prepara il sollecito", "Non serve più", "Rimandami tra 3 giorni". "Non serve
  più" closes that conversation only. Taken: the three buttons and their meaning, word for word.

## Design

### What a follow-up is

One row per followed conversation and identity:

- the account and the conversation's thread id (Gofer's `thread_id`: one id per conversation per
  account, Sent included);
- the anchor: the message the person pointed at (its id and date), and its sender and subject as
  Gofer gives them, for the notices;
- the deadline (a date and time), the conversation in which the person asked (where Aura reports
  back), the state (open, answered, undelivered, expired, dropped) and when it changed.

The person's own addresses are every From address of every account they have connected (Gofer's
`list_identities` over all accounts). A message in the conversation, newer than the anchor and
from none of those addresses, is a reply, whoever sent it: someone in CC writing counts. The notice
says who wrote, so the person sees it. The person's own later messages never close a follow-up.

### In chat

Three Aura tools, deferred (CLAUDE.md, deferred-tool pattern), annotated as writes to the person's
own data, so none asks for approval:

- **follow a conversation**: the model finds the mail with Gofer's read tools and, when exactly one
  matches, calls the tool at once with the account, the message id and the deadline, then tells the
  person which mail it is (recipient, subject, date). It asks which one only when several match
  (operator, 2026-12-22, after the first live run asked "Seguo questa mail?": following is undone
  with one sentence, so a confirmation protects nothing). With no deadline stated, the default is 3 working days after the
  anchor (Monday to Friday, in the person's time zone). Following a conversation already followed
  moves its deadline.
- **list the follow-ups**: those still watched (open, expired, undelivered), with state and deadline;
  on request also the answered and stopped ones of the last 30 days.
- **stop following** one of them.

### The sweep

A scheduler job, every 5 minutes as the important-mail alerts' tick, that does nothing for an
identity with no open follow-up. For each open follow-up it reads, through the identity's `mail`
session, the messages of that account newer than the anchor and keeps those of the conversation;
the tool that does it is the builder's choice after an inventory of Gofer's read tools (today
`list_messages` with `folder_id: all`, `after`, `by_message` gives rows that carry `thread_id`; if a
thread filter in the fork proves cleaner, it is a fork change offered upstream, not code in Aura).

- **A reply**: the follow-up becomes answered, and the person gets "Mario Rossi ha scritto in
  «Ricambi pressa 3»" with one button, "Continua a seguirla", which reopens it with the same
  deadline. That button covers an out-of-office reply and a colleague's note in CC.
- **The deadline passes in silence**: the follow-up becomes expired, and the person gets
  "Nessuna risposta da Mario Rossi su «Ricambi pressa 3»" with the three buttons.
- A deadline that falls outside working hours is told at the first 9:00 of a working day after it, in
  the person's time zone.
- **The mail comes back undelivered** (operator, 2026-12-22, after the first live notice read "ha
  scritto Mail Delivery Subsystem"): a message from `mailer-daemon`, `postmaster` or an address
  starting with `microsoftexchange` is a delivery report, not a reply. The follow-up becomes
  undelivered, and the person gets "«Ricambi pressa 3»: non risulta consegnata." with "Continua a
  seguirla". "Non risulta" because the same senders also report a delay the server is still retrying.
  When the same read holds a person's message too, that is a reply and it wins.
- Expired and undelivered follow-ups are still read for the 30 days they are kept. A late reply is
  told like any other; a message the person wrote again themselves after the deadline (or after the
  report), found in Sent, reopens the follow-up in silence with 3 working days.
- Only someone else's message moves the line a follow-up reads from. A reply and the person's own
  reminder can cross: the reply, downloaded later and dated earlier, must still be told.

Each notice goes where the important-mail alerts go (the identity's Telegram, with the buttons) and
is recorded there (call 2 below).

### The buttons

- **"Prepara il sollecito"** starts a turn in the person's Telegram thread (in the panel, it opens the
  conversation where they asked with the request ready to send): Aura drafts a
  short reminder as a reply in the followed conversation, and `reply_to_message` raises the approval
  card as every send does. Once it is sent, the follow-up reopens with a new deadline of 3 working
  days.
- **"Non serve più"** drops that follow-up only.
- **"Rimandami tra 3 giorni"** reopens it with the deadline moved by 3 working days.
- **"Continua a seguirla"** (on a reply or non-delivery notice) reopens it with its deadline
  unchanged, or 3 working days from now when that has passed.

A button pressed on a follow-up that has since changed state answers with a short toast and does
nothing, as the alerts' "Avviso non più disponibile".

### Words and buttons (operator, 2026-12-30)

The operator approved a drawing after the first live line ("«Preventivo tetto»: nessuna risposta da …") read as
a machine's. It replaces the sentences above, "Rimandami", and the choices to type back of call 6.

| Case | Words | Buttons |
|---|---|---|
| Deadline passed | Elena Conti non ha ancora risposto alla tua mail **Preventivo tetto** di lunedì. Vuoi che prepari un sollecito? | Prepara il sollecito · Ricordamelo tra 3 giorni · Non serve più |
| Answered | Elena Conti ha risposto alla tua mail **Preventivo tetto**. | Apri la mail · Continua a seguirla |
| Undelivered | La tua mail **Preventivo tetto** a Elena Conti non risulta consegnata. | Apri la mail · Continua a seguirla |
| Deadline passed, not known to be the person's mail | Elena Conti non ti ha ancora scritto dopo la mail **File** di lunedì. Vuoi che prepari un messaggio? | Prepara il messaggio · Ricordamelo tra 3 giorni · Non serve più |
| The same, answered | Elena Conti ti ha scritto: **File**. | Apri la mail · Continua a seguirla |
| Undelivered, not to one person alone | La tua mail **Preventivo tetto** non risulta consegnata a tutti. | Apri la mail · Continua a seguirla |

- **"La tua mail" is only a mail the person sent.** The sweep reads the followed mail when it tells of it, and compares
  its sender with the person's addresses. A received mail, an alias no identity lists and a failed read all get the
  words that are true whoever sent it. A delivery report does not say here which address failed, so a person is named
  only when the mail went to nobody else (To, Cc and Bcc), and the person has written nothing since in that
  conversation.
- **A push that failed is a sentence.** Under any record of Aura's, a reminder or a result too, a person reads "Non sono
  riuscita ad avvisarti su Telegram.", in the cockpit's language there. The record names the route alone; the error,
  which can carry an account or an id, is in the log.

- **Data beside the words.** The sweep's record keeps the words and, in a second frame (`mail_follow`), which
  follow-ups they tell and how. Only the model and the cockpit read that frame. A subject cannot forge it: the
  frame is read only at its place in the sweep's own record, and names and subjects are folded before they enter.
- **Buttons follow the follow-up, not the message.** The chat offers them on the newest message about a follow-up,
  from its state in `/api/mail-follows`. A choice already made, here or elsewhere, leaves a grey line saying what
  holds; a state that cannot be read leaves neither. An expired follow-up is deleted after 30 days too: its message
  then keeps the question without the buttons, and typing the answer still works.
- **With no network a choice fails at once and says so.** It never goes by itself later. A request for a reminder whose
  chat is no longer on screen stays in that chat's message box.
- **One text per place.** Telegram and the phone get the same sentences with the subject in «» and the day as a
  date, because they are not redrawn later. The lock screen leaves the question out: it has no buttons.
- **"Prepara il sollecito" sends the request at once in the chat.** The panel's button leaves the same words in the
  message box, and the person sends them. They hold the subject, in quotes it cannot close, and neither a number nor a
  name: the model reads them as the person's own. It finds the number in the record, or in the list of follow-ups.

### In the Aura panel (operator, 2026-12-22)

Added after the approval, when the operator asked how the cockpit shows the follow-ups ("come
https://muse.ai/feed?") and then "guarda anche openbots come fa". Muse's Feed is a stream of posts
to scroll; OpenBot's is a list of things with a state: "Needs you", "Being handled" (what a Bot
is working on and what it waits on) and "Done", with "Now" pushed and the rest kept for the list
(`CopilotKit/OpenBot` `7fce7ae`, `docs/proactivity.md`, "Your Tasks list"). A follow-up has a
state, so the operator chose OpenBot's shape ("ok"): no Feed page, and the follow-ups go in the
right column the cockpit shell spec built (`2026-12-21-cockpit-shell-muse-layout-design.md`).

- **Da decidere** (Approvazioni tab) lists the expired follow-ups, the only ones waiting for a
  choice, with the same three buttons as Telegram.
- **Aura aspetta**, a new section of the Attività tab, lists the open follow-ups (sender, subject,
  deadline) with "Non serve più", and those answered or come back undelivered in the last 3 days,
  marked "ha risposto" or "non consegnata", with "Continua a seguirla".
- A row opens the conversation where the person asked. "Prepara il sollecito" opens it with the
  same synthesised message the Telegram button sends already in the message box (the cockpit's
  existing composer draft, `useComposerDraft`), and the person presses Invia; a deleted
  conversation gets a new one.
- Telegram stays the "Now" channel: reply notices at once, deadline notices in working hours.

The panel is the parallel session's work; this part starts after its plan is pushed.

### Failures

- An account that cannot be read: the follow-up stays open and the sweep retries; the person is told
  once per account per day, as the alerts' failure notice does, and a deadline is never declared
  passed on an account that could not be read at that moment.
- No account can be listed at all (the mail server down, the mail app removed): nothing changes, and
  after an hour the person is told once a day "Non riesco a leggere la posta: le mail seguite restano
  in attesa."
- An account removed: after an hour its open follow-ups are dropped and the person is told once.
- Gofer's conversation id is not permanent: archiving the mail from a phone on an IMAP account, or an
  older mail synced later, gives the conversation another one. Before a deadline is told, the anchor
  is read again: a new id is followed from there; an anchor that no longer exists drops the follow-up
  and the person is told once "«…»: non trovo più questa conversazione nella posta, quindi smetto di
  seguirla."
  The anchor is read only when a deadline is about to be told. A reply in a conversation that moved is
  therefore told at the deadline, and one that comes after it, in a conversation that moved since, is
  not told.
- At most 50 open follow-ups per identity; the tool refuses the 51st with a sentence saying so.
- Closed follow-ups are deleted 30 days after closing.

### Data and isolation

A new Postgres table in schema `aura`, under RLS by identity like the alerts' ledger, and a new
scheduler task kind. The migration number is taken at landing (`ls internal/db/migrations | tail -1`).

## Constraints

- Every send goes through the approval card, which shows its values (CLAUDE.md).
- No labels or mailbox writes (operator, 2026-12-13).
- Notices name sender and subject, never the body (spec 2026-10-31 §5.6).
- Plans of at most 5-6 tasks, each a vertical slice checked live on the lab VM.

## Measurement

No learned piece, so BASELINE OR DROP does not apply. The acceptance is live, on the lab VM, with
`[aura-misura]` mail between the operator's own addresses:

1. Follow a sent mail from chat; reply to it from another of the operator's accounts; the reply
   notice arrives on Telegram within one sweep, and the follow-up is answered.
2. Follow one with a deadline a few minutes away; with no reply, the deadline notice arrives with the
   three buttons; "Prepara il sollecito" leads to an approval card in the right conversation.
3. "Rimandami tra 3 giorni" and "Non serve più" change the list as asked in chat.
4. In the cockpit, the expired follow-up is in Da decidere and the open ones in Aura aspetta; a
   button there changes the same row Telegram changes.

What this will not prove: a reply sent by phone or WhatsApp, which no mail can see (the person
presses "Non serve più"); providers other than those on the VM.

## Calls made after the builder check (2026-12-21)

A builder check raised eight questions; none needed the operator, so each is settled here as the
author's call.

1. **"Prepara il sollecito" starts a turn.** No existing button starts a model turn, but a
   conversation can be woken from a non-chat event: `Runner.WakeWithSteer` / `agui.Server.WakeWithSteer`
   (`internal/runner/runner_steer_wake.go`). The button wakes the conversation where the person asked
   with a steer naming the follow-up. If that conversation is gone, it wakes the identity's Telegram
   thread instead. This is the riskiest task of the plan (gateway and runner), so it gets the
   stronger model under the review rules.
2. *(Superseded 2026-12-22: a notice is recorded where it is delivered, the person's Telegram thread
   or the conversation the task opens, as the alerts do. The Aura panel shows the follow-ups in the
   cockpit, so the asking conversation gets no second record.)* **Recording a notice in a conversation** uses the recorder scheduled runs already use
   (`AppendAssistantTurn`, `cmd/aura/serve_task_conversations.go`). A deleted conversation falls back
   to the Telegram thread. The row keeps the conversation id only.
3. **Reading a conversation.** `list_messages`' `after` is a date, so the sweep filters by date-time
   and thread id on Aura's side. A `thread_id` filter added to the fork's `list_messages` (offered
   upstream, fork aligned first) is allowed and preferred if the inventory shows the date-wide read
   is costly. The plan's first task measures which.
4. **The key is the conversation, not the message.** A follow-up is keyed on account + `thread_id`,
   with the anchor's date-time as the "newer than" line; the anchor's message id is kept only as the
   reply target. A message is the person's own when its From is one of their `list_identities`
   addresses or the account's address, or when it sits in the account's Sent folder, so a send-as
   alias missing from the identities does not count as a reply. A follow-up is dropped only when its
   account is removed, never because one read missed the anchor.
5. **Deadlines.** The tool takes an RFC 3339 date-time; the model turns "entro venerdì" into the end
   of that day in the person's time zone (the same zone the important-mail alerts use, `Zone` in
   `internal/mailalert/tick.go`). The default is 3 working days from the moment of following, not
   from the anchor, so following an old mail never fires at once. A deadline notice outside 9:00-19:00
   or on a weekend waits for the first 9:00 of a working day after it. A reply notice goes at once, as the
   important-mail alerts do.
6. **No Telegram linked.** The follow-up is still accepted; its notices are recorded in the
   conversation where the person asked, with the buttons' choices written as sentences the person
   can type back ("prepara il sollecito", "non serve più", "rimandami tra 3 giorni").
7. **The job follows the alerts' pattern**: one scheduler task per identity, created with the first
   follow-up and kept while the identity has any row; the builder picks the lifecycle details.
8. **Buttons, sweep and chat race on state**: every change is a compare-and-swap on the row's state
   (and deadline), and the loser gets the "no longer available" toast or sentence.

## Left to the builder

- The Gofer read path for a conversation (above), after an inventory of the fork's tools.
- Names of the package, table, tools and task kind, following the alerts' patterns.
- How the "Prepara il sollecito" turn is started from a button, following how the existing buttons
  reach the agent.
- The working-day arithmetic (no holidays in this spec).
