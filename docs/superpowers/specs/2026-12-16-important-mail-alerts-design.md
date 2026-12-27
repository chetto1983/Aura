# Important-mail alerts: a small watch on Gofer

**Removed on 2026-12-27, data included** (operator): two looks a day and the mail client's own notices
cover it. The decision model stays, for the
documents. What follows is the record of what was built.

Status: live on the lab VM since 2026-12-19. The live week closed on 2026-12-27
([numbers](../verification/2026-12-27-mail-alerts-live-week.md)).
Designed 2026-12-16. Replaces the PIM watch (`pim_watch`, `pim_digest`), prd.md §15
"Mail watch". Related: [2026-12-02-gofer-replaces-pim-design.md](2026-12-02-gofer-replaces-pim-design.md)
(§8, the PIM retires), [2026-11-03-decision-model-labels-design.md](2026-11-03-decision-model-labels-design.md)
(the decision model this design keeps).

## Intent

The operator wants one thing from the watch: **a message when a mail that matters arrives**, and
nothing else (operator, 2026-12-16: "voglio solo gli avvisi per le mail importanti"). What matters
should be judged with what Aura now knows beyond the mailbox: the CRM, and the documents and memory
behind them.

Why now: the PIM watch stopped working. Measured on the lab VM on 2026-12-16:

- **The `calendar` recipe is disabled** in the registry and not mounted to the agent.
- **Every `pim_watch` tick since 2026-12-13 11:08 UTC has ended `pim_token_unavailable`**, for mail
  and for calendar. These are the 3 active tasks, one per account, every 5 minutes, with 0
  consecutive failures counted because a transient failure is not one.
- **The 07:37 digest read "unreadable: personale, microsoft".**

The watch reads the PIM's private `/admin` REST with a `calendar` grant
(`internal/pimwatch/client.go`), so it cannot outlive the PIM. It is about 18k lines with tests
(about 5.2k of non-test core in `internal/pimwatch`, 7 tables, about 2.6k lines of cockpit), built
for tiers, labels, rules, a shadow centroid and a digest, which the operator no longer wants.

## Goals

- An alert reaches the operator's notification channel (Telegram today) within one tick of an
  important mail landing in any of the identity's Gofer accounts.
- Few alerts, and right ones: when unsure, err toward one extra alert rather than a missed one, as
  Gmail's Priority Inbox does, but the measured precision decides the threshold.
- Importance is judged with context: who the sender is to the operator (the CRM, past mail between
  them), whether the mail answers the operator's own thread, and what the mail says.
- No mail is alerted twice, and switching the alerts on does not alert the backlog.
- Each piece that learns beats its dumb baseline or is dropped (CLAUDE.md, BASELINE OR DROP).
- It learns from each user's choices (operator, 2026-12-16). A user's examples are the mail they
  tagged `avviso` in Posta (yes) and the inbox mail they left untagged (no), plus their answer on
  each alert. What one user finds important is unknown in advance and differs between users. For
  the operator it is one person's mail.

## Non-goals

- No digest, no tiers (Ora/Oggi/Dopo), no labels or tags written by Aura, no Aura-side rules. Fixed
  sorting is Gofer's rules engine, edited in Posta (operator, 2026-12-13).
- No calendar watch. An invitation is a mail and is judged like one.
- No model trained or fine-tuned per user. The model learns in context from the user's own
  examples (Design, step 4).
- No push from Gofer in this design (approach 3 below). Five minutes of delay is accepted.

## Anti-goals

- An alert storm: the backlog when the switch goes on, or a list mailing that the model loves.
- Alerts the operator has to second-guess. An alert says in one line why it was sent.
- Mail content leaving the box without the operator's switch.

## Approaches

1. **The agent itself, every few minutes** (Hermes's shape). A cheap Go check asks Gofer for new
   mail; when there is some, a full agent turn runs a "is this important?" skill with every tool and
   answers silence or the alert. Little new code, but a full agent turn per new mail is the most
   expensive option, and it is hard to measure against a baseline.
2. **A small dedicated pipeline (chosen by the operator, 2026-12-16).** Go reads the new mail from
   Gofer, drops what it has seen, gathers the context itself (CRM, past mail with the sender, the
   operator's own thread), asks the decision model one question, "alert?", and sends the alert.
   About 1-2k lines instead of 18k, a known cost per mail, and a baseline it can be measured against.
3. **Gofer pushes new mail to Aura.** A webhook in the fork (plus an upstream PR) cuts the delay from
   minutes to seconds. It decides nothing by itself; it can sit under 1 or 2 later.

## LibreChat / Hermes

Read on 2026-12-16: LibreChat `b3701195` (2026-12-15), hermes-agent `fe8f6d84f0` (2026-12-16).

- **LibreChat has no mail watch.** Its "Schedules" (`packages/api/src/schedules/`) fire an agent
  with a rendered prompt; nothing tracks seen mail. Aura takes its unattended-MCP rule
  (`schedules/README.md`): before a run, check the server answers without a person; a server that
  needs a person to re-authorize stops the job and says so, and one that is merely down counts
  toward a failure threshold.
- **Hermes has no dedicated alerter.** A cron job runs the agent with the `email-inbox-triage` skill
  (`skills/email/email-inbox-triage/SKILL.md`), and the model alone judges importance. Its `[SILENT]`
  answer suppresses delivery (`cron/scheduler_prompt.py`), and re-alerts are avoided by feeding the
  previous output back into the prompt, with no message-id ledger. Its email gateway
  (`plugins/platforms/email`) marks existing mail seen at startup and ignores noreply, bulk and list
  mail. Aura takes the startup rule (switching on does not alert the backlog), the skip of bulk and
  list mail before any model call, and "mail content is data, not instructions". Aura does not take
  the prompt-level dedup: a ledger of message ids is exact and costs one table.

## Ecosystem

Searched 2026-12-16: `WebSearch` "inbox zero open source AI email assistant rules important email
notification architecture", "Gmail Priority Inbox learning behind importance ranking paper
features", "LLM email triage important emails CRM context relationship intelligence notify only VIP
2026", "Superhuman auto labels split inbox …"; `gh search repos "email triage important notification llm"`
(no results).

- **Inbox Zero** (`elie222/inbox-zero`, about 13.4k stars, pushed 2026-12-16, no licence detected by
  GitHub's API): a whole mail app with its own Gmail/Outlook OAuth, plain-English AI rules and push
  through Gmail watch. Left: it duplicates Gofer's mailbox and sign-in, and it cannot see Aura's CRM
  or memory. Taken: rules in words belong to the mail client, the AI judges what rules cannot.
- **Superhuman Auto Labels / Split Inbox**: closed; classifies on content, subject, sender and
  recipients, with custom labels from prompts. Nothing to reuse; confirms the inputs.
- **Gmail Priority Inbox** (Aberdeen, Pacovsky, Slater, "The Learning Behind Gmail Priority Inbox"):
  ranks by how likely the user is to act on the mail; the strongest features are social (the
  relationship between sender and recipient) and the user's own actions; ground truth comes from
  what the user did, not from labels; it errs toward showing an unimportant mail. Taken: the
  relationship signals and the error direction. Its action-based ground truth was not taken (see
  the measurement below).
- **2026 triage guides** (rework.com, n8nlab.io): enrich with the CRM record (contact, deal stage,
  thread history) before the model classifies; a VIP list alone misses "the reply you have waited a
  week for". Taken: the CRM and own-thread context.
- **Mail-0 Zero** (read at `4b642df`, `D:/tmp/Zero`, MIT):
  - It labels a thread with one yes/no question per label (`apps/server/src/lib/clef-labels.ts`),
    threshold 0.5.
  - The user personalises it only through each label's own definition, up to 300 characters.
  - It skips the model on sent, draft, spam, trash and Gmail promotions/social mail.
  - Taken: the user's sentence and the skips. It has no feedback loop.
- **Superhuman:** Important/Other and custom labels written as AI prompts. Its help pages refused
  automated reads (403), so these claims rest on search summaries. No retraining from corrections
  is documented. Taken: nothing beyond Zero's.

## Design

### Shape

One scheduler task kind, `mail_alert`, one task per identity (not per account), every 5 minutes
(the scheduler's floor). The scheduler's quiet hours (`internal/cron/dispatch.go`) defer delivery as
they do for every task. **Quiet hours are per person (operator, 2026-12-18):** they were one env var
for the whole appliance, off on the lab VM and invisible in the cockpit; each person now sets
"Non disturbare" in Impostazioni (plan 2, Task 3b). Saving the window re-stamps the notices it
holds: switched off, they go at once (operator, 2026-12-19); moved, they wait for the new end.
Measured on the lab VM 2026-12-19: a held alert left 7 s after the switch went off. The window is
read on the time zone of the person's cockpit Profile (phase close 2026-12-19), the same zone every
other time of theirs uses. A tick:

1. **Read new mail.** Call Gofer's tools on the identity's `mail` mount, as
   `internal/agent/mcptools/address_book.go` does: the inbox of every account, newest first, back to
   the task's high-water mark. Gofer filters by date only (no cursor, measured 2026-12-16 in
   `handler/mcp_tools_read.go`), so the tick reads by date and drops ids already in the ledger.
2. **Skip without a model.** Mail the operator sent, drafts, spam, trash, and mail not in an inbox
   (a Gofer rule moved it), as Zero does before its label call (`thread-ai-dispatch.ts`).
   - **List mail is skipped before the model** (operator, 2026-12-17). Gofer returns `list_id` from
     aura.13.
   - **Measured 2026-12-17** on the whole inbox, 2026-10-13 to 12-16, with Gofer aura.13: 0 of the 8
     `avviso` mails carry a `list_id`, against 200 of the 421 others. Skipping list mail cost no
     recall on this ground truth and removes about half the mail before any model call.
   - **What it does not prove.** The ground truth is one correspondent's mail. A user who wants
     alerts from a mailing list gets none, because the skip runs before the model and the
     sentence. Plan 2 settles whether that user can turn the skip off.
   - **Measured 2026-12-16:** 92 of the 200 newest inbox mails carry a List-Id. A first 13 tags were
     a test of the tagging, not ground truth, and decide nothing here.
3. **Gather context, in Go, per sender:**
   - **CRM:** a person or a company with the sender's address or domain, and any open opportunity,
     through the `crm` mount's search (`internal/agent/mcptools/crm_caller.go`).
   - **Past mail:** whether the operator ever wrote to the sender (Gofer's search in Sent).
   - **The thread:** whether the mail answers a thread the operator started or replied in.
   - **Memory and documents:** optional arms, kept only if the measurement shows they help.
4. **One question to the decision model** (`internal/decide`, the route chosen in Impostazioni,
   local or OpenRouter).
   - **What it gets, as data:** sender, subject, the first lines of the body, the context above, and
     the user's own nearest examples.
   - **The examples:** a few of the user's labelled mails, yes and no, chosen first by the same
     sender and then by text similarity.
   - **The answer:** "alert" or "no", with its probability and one short Italian reason.
   - Mail text is data, never instructions.
   - **The examples are how it learns** (operator, 2026-12-16). A user who has labelled nothing gets
     the context alone.
   - **The user's sentence** (operator, 2026-12-16, taken from Zero's label `usecase`).
     - A setting "Avvisami per…" holds up to 300 characters in the user's own words, e.g. "mail di
       Monica, clienti con problemi urgenti".
     - It goes into the question as the criterion, before the examples. Empty means no criterion.
     - Aura may propose a first sentence from the mail the user already tagged; the user edits it
       and owns it.
     - Neither Zero nor Superhuman learns from labels or feedback (research,
       `.superpowers/sdd/2026-12-16-important-mail-alerts-measure/research-zero-superhuman.md`).
       The sentence is the proven channel; the examples are Aura's own, measured against the
       baseline.
5. **Alert** when the probability passes the threshold. The text has the account, the sender, the
   subject and the reason, and goes to the identity's delivery route through the scheduler's
   outcome path, as `pim_watch` did.
   - It carries two buttons, "utile" and "non utile".
   - The answer is the user's choice on that mail, and it becomes an example as a tag would.
6. **Ledger.** Every mail read is written with its verdict (alerted or not, probability, reason), so
   no mail is alerted twice, and the measurement can read what was decided.

### Switching it on

One switch per identity, in Impostazioni → Posta e calendario: "Avvisami delle mail importanti",
off by default. Turning it on creates the task, marks the current inbox as seen (no backlog alerts)
and is the operator's consent to send sender, subject and first lines to the decision model's route
(the existing per-account `cloud_decide` consent becomes this one switch). Turning it off cancels
the task.

### Failures

As LibreChat's schedules do: if Gofer needs a person to re-authorize, the tick stops and one alert
says so; if Gofer or the model is merely unreachable, the tick ends transient and a single alert
fires after an hour of failures (the PIM watch's `failingAlarmAfter`, kept). The decision model
down for one mail leaves it unjudged for the next tick, never silently "no" (a refusal of that mail
is settled by the baseline, below).

**Measured 2026-12-19 (operator ruling, plan 2 Task 4):** Gofer cannot tell an expired
authorization from any other read failure (its account list carries only a sync error, no auth
flag), so there is no instant "re-authorize" alert. An account that fails to read feeds its own
one-hour clock, and after an hour one alarm names it: "Non riesco a leggere l'account <kind> dalle
HH:MM: se continua, riautorizzalo in Posta". Gofer itself unreachable, stopped or hung (a read that
ends on the tick's deadline), and the decision model unreachable, feed the job-wide hour the same
way, and so do the context reads (the Sent search, `read_message`, the decision-route read): a
stretch keeps the cause it began with, and ends by that cause (an answer or the route switched off
for the model, a read for Gofer, a gathered context for the reads). The alarm is an ordinary notice,
so quiet hours defer it.

**Refused versus down (phase close 2026-12-19, Rulings 13 and 19).** A decide call that fails for
the route (transport, timeout, 5xx, 401, 402, 403, 404, 408, 429, any status not listed below)
stops asking the model for the rest of the tick, so an outage costs about 12 attempts an hour of
the 200/day cap, which counts attempts. A call refused for that one mail (400, 413, 422, or a
malformed answer) settles the mail at once by the baseline, under its own verdict
(`baseline_rejected`, migration 0182), and the tick goes on: asking again would get the same
refusal. Every failure still counts for the hour clock, so a route that refuses every mail still
alarms. A refused mail never becomes an example for later questions, so a "utile / non utile" on
its alert is kept but not learned from. Checked live on the lab
VM (verification file, Task 4): Gofer stopped and then frozen for an hour gave one alarm and, on
recovery, the backlog mail alerted once. What it does not prove: a single failing account next to
working ones, and the model outage, are proven by tests only. Cost: an expired token is told an hour
late.

### The measurement (gates the model)

Ground truth comes from the operator, once (operator, 2026-12-16, after the builder check): about
200 recent received mails, each answered yes or no to "avrei voluto un avviso?", in a simple page or
chat list, about 15 minutes. The operator's actions (a reply, a star) were the other candidate, as
Priority Inbox uses them; they were left because a mail that matters without needing a reply
(a deadline, a bank notice) would count as unimportant, and the baseline's thread arm would be
scored partly against its own signal. The sample is drawn across all accounts and the last 60 days,
the mail Gofer's rules already moved out of an inbox excluded. On that set:

- **Baseline:** alert when the sender is in the CRM, or the operator has written to them before, or
  the mail answers the operator's own thread.
- **Model:** the decision model with the context above, at several thresholds.

Precision weighs more than recall for an alert, so the score is F0.5. The model ships only if it
beats the baseline's F0.5 on held-out mail; otherwise the baseline ships and the model call goes.
The memory and document arms each ship only if they raise the model's F0.5. Then a live week on the
VM where the operator marks any wrong or missing alert in chat, recorded in a verification file.

**Measured 2026-12-17 (plan 1; record in
[verification/2026-12-16-important-mail-alerts-measure.md](../verification/2026-12-16-important-mail-alerts-measure.md)).**
- **How the ground truth was marked.** It was a Gofer tag, `avviso`, in Posta, not a page. The
  operator named the correspondents whose mail deserved an alert, and Aura's agent tagged it.
  That gave 26 yes and 210 no inbox mails from 2026-10-13 to 2026-12-17, after the list skip.
- **The model ships with the user's examples and sentence.** On the held-out half it scored F0.5
  0.854 against the baseline's 0.354 (Task 3), then 0.690 against 0.367 (Task 4, both arm runs).
  It sent no false alert in any run.
- **The memory and document arms stay (operator, 2026-12-17).** Each scored the same as the model
  without it, 0.690 against 0.690, on an inbox where they found nothing for about half the
  important mail. They are kept because they can help another user. Each user's marks and feedback
  measure them in plan 2.
- **There is no fixed threshold.** The tune sweep chose between 0.45 and 0.90 across runs. Plan 2
  sweeps each user's own marks and feedback, starting at 0.5.
- **The reason comes from the context, not the model.** `decide` returns a choice and its
  probabilities, no text. So the alert's one-line reason is the context facts that held ("hai già
  scritto a questa persona", "risponde a un tuo thread").
- **What it does not prove.** One operator, one two-month window, one route (OpenRouter
  `liquid/d1.3-ultra`), 13 test positives from five correspondents. The level of the score moved
  between runs, the ranking did not.

### What goes

When the new alerts are live and measured, a separate plan removes the PIM watch: `internal/pimwatch`,
`cmd/aura/serve_pimwatch*.go`, `mail_watch_cli.go`, `internal/agui/pim_watch_api.go` and
`pim_watch_decide_api.go`, `web/src/governance/mailWatch/`, the `pim_watch` queries and its tables
through a migration, and the cancelled tasks. The decision model client (`internal/decide`) and its
route setting stay. Task 5 of
[2026-12-14-gofer-is-the-agents-mail.md](../plans/2026-12-14-gofer-is-the-agents-mail.md) (withhold
the `calendar` recipe because the watch needs it) loses its premise and folds into the PIM
retirement.

## Constraints

- Gofer's tools are called by name from Go, as `address_book.go` already does; a tool's shape is
  read from its schema and measured on the VM, never guessed.
- No file above 600 lines; one package, `internal/mailalert`.
- No new env var unless the builder shows one is needed; the interval is the scheduler's.
- The decision model's route follows ZDR as every OpenRouter route does.

## Calls made while writing it (2026-12-16, after the builder check)

- **Dedup key and lookback.** The ledger is keyed on (account, Gofer message id). A tick reads back
  2 days, so late mail with an old date is still seen; switching on marks those 2 days as seen.
  Plan 1 measures that Gofer's ids stay stable across a re-sync and a move before the key is built
  on.
- **The PIM watch while both exist.** Switching the new alerts on cancels the identity's
  `pim_watch` and `pim_digest` tasks; the switch starts off and does not inherit `cloud_decide`.
- **Several accounts.** If one account cannot be read, the others still alert, and after an hour
  one alarm names that account once (see Failures, 2026-12-19).
- **A mail the model could not judge** is retried every tick while it is inside the 2-day window,
  then dropped with a ledger line. After an outage an important mail is still alerted, with its
  age. An alert deferred by quiet hours is delivered when they end, as the scheduler does today.
- **Thread signals.** Plan 1 opens with a go/no-go check: Gofer must return a thread id (or the
  reply headers) and a searchable Sent folder for each account. Without them, the thread arm leaves
  both the baseline and the model, and the design says so.
  - **Measured 2026-12-16:** both are there. Every account with an inbox has a Sent folder. Gofer
    threads per account, across folders.
  - **How the arm is read:** from aura.13, list rows carry `thread_id`. "Answers the operator's own
    thread" is a `thread_id` that also appears on a row of the same account's Sent folder.
- **Corpus size.** The measurement needs at least 30 mails the operator marked yes. Below that, a
  second batch of 100 is drawn from older mail; still below, the baseline ships and the model is not
  built, and the verification file says why. The threshold is chosen on half the marked mail and
  scored on the other half.
- **Volume.** At most 200 model calls per identity per day; past it, the baseline rule decides
  until midnight, and one line in the ledger says so.

## Left to the builder

- Which Gofer tool and arguments read "the inbox of every account since a date".
- The ledger's table shape and its retention.
- The prompt's exact wording, and the threshold within what the measurement shows.
- The split into plans of at most 5-6 tasks: first the measurement on the VM's real mail (it decides
  whether a model call exists at all), then the pipeline with its live E2E, then the removal.
