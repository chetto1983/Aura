# Important-mail alerts, plan 1 (the measurement): live runs on the lab VM

Plan: [2026-12-16-important-mail-alerts-measure.md](../plans/2026-12-16-important-mail-alerts-measure.md).
Spec: [2026-12-16-important-mail-alerts-design.md](../specs/2026-12-16-important-mail-alerts-design.md).

## Task 1: what Gofer's mail tools give (2026-12-16)

### Build under test

- **Aura:** master `c339a709e` (Task 1 `018727e35`, fix round `926eb8fbb`). Pushed at 14:36 UTC.
  The operator applied it from the cockpit, and `aura` was healthy on it at 14:55 UTC.
- **Gofer:** `ghcr.io/chetto1983/gofer:0.27.0-aura.12`, fork commit `8b55d7c6`.

### The probe

`docker exec aura aura mail-alert probe --identity=<operator>`, exit 0:

```
accounts: 4
inbox_2d: 32
window_mails: 200
window_from: 2026-12-02
window_to: 2026-12-16
has_thread_id: false
has_bulk: false
tag_filter: false
tagged_rows: 0
thread_rows: 0
sample_failures: 0
sent_search: false
stable_ids: true
failing: none
```

### Ground truth from Gofer's own store

Four of the probe's answers are false. To tell what the mail lacks from what the MCP tools do not
return, the same numbers were counted in a copy of Gofer's per-user SQLite store (read with
python3 on the VM, then the copy deleted; counts only).

| Account kind | Inbox / Sent folder | Mail in the last 14 days | With `in_reply_to` | In a thread of >1 | With `list_id` |
|---|---|---|---|---|---|
| local | none / none | 0 | – | – | – |
| imap | yes / yes | 0 | – | – | – |
| gmail | yes / yes | 569 | 227 | 258 | 345 |
| outlook | yes / yes | 172 | 20 | 10 | 65 |

Over the 200 newest inbox mails (the probe's window): 36 carry `in_reply_to`, 23 sit in a thread of
more than one mail, and 92 carry a `list_id`. Over the 10 newest: none carries `in_reply_to`, none sits
in a thread, and 5 carry a `list_id`.

### Go/no-go, read against the store

- **`stable_ids: true`: go.** The window's ids survive a `sync_accounts`.
- **`tag_filter`: go.**
  - At the first run, `tag_filter: false` came with `tagged_rows: 0`: no mail carried a tag, so there
    was nothing to find.
  - At 15:30 UTC the operator asked for test tags: the failed-run notifications from GitHub and the
    mail from one named sender, since 2026-12-02. Aura's agent tagged them in the cockpit with
    `mail__search_messages` and `mail__tag_messages`: 12 and 1. Gofer's store holds 13 `avviso`
    labels.
  - The probe, run again, read `tag_filter: true` and `tagged_rows: 13`.
  - These were a test of the tagging, not the operator's marking, and they are removed before the
    real marking.
- **`has_thread_id: false`: a sampling artefact. Go, through `read_message`.**
  - `read_message` returns `in_reply_to` (fork, `mcp_tools_read.go`).
  - The probe sampled the 10 newest mails, and none of those is a reply. Across the window, 36 of
    200 are.
  - `thread_rows: 0` is also an artefact. The reader lists with `by_message: true`, and then
    Gofer's `thread_count` is the row's own count, 1, which the summary drops.
  - The thread arm stays. Task 2 decides how "answers the operator's own thread" is read from
    `in_reply_to`.
- **`sent_search: false`: an artefact of the "local" account. Go.**
  - Gofer's local account has no folders at all.
  - Every account that has an inbox also has a Sent folder.
  - The probe's rule ("every account has a Sent folder") should only count accounts that have an
    inbox.
  - The "written to" arm stays.
- **`has_bulk: false`: true of the MCP tools, not of the mail.**
  - Gofer stores `list_id` on 46% of the window (92 of 200), but neither `list_messages` nor
    `read_message` returns it.
  - Until the fork exposes it, the "skip bulk mail" step has no signal, and the baseline and the
    model see newsletters as well.
  - The fix belongs in Gofer's MCP summary, not in Aura: no per-MCP code (CLAUDE.md, 2026-12-14).
  - The operator approved it the same day, in the fork and as an upstream PR.

### The window to tag

- **Range:** the 200 newest inbox mails across the accounts, received from 2026-12-02 to
  2026-12-16.
- **How:** the operator tags `avviso` in Posta on the mails that deserved an alert.

### What this does not prove

- That `in_reply_to` tells the operator's own threads apart from other people's threads. It only
  shows that a mail is a reply.
- Anything about the operator's other identities, or about accounts that receive no mail.
- The probe's own fixes:
  - drop `thread_rows`;
  - sample spread across the window instead of the 10 newest;
  - count Sent folders only for accounts that have an inbox.

  These are in the ledger and land with Task 2's first commit on these files. They do not change
  the decision recorded here.

## Task 2: context and baseline, live (2026-12-17)

### Setup

- Aura `edge` at `7ac2da8fb`, applied through the updater by the operator's "Aggiorna subito".
- Gofer `0.27.0-aura.13`. Its MCP rows now carry `thread_id` and `list_id` (fork commit
  `305e316d`, upstream PR #235). Both Gofer databases moved from schema 167 to 168 at start.
  A backup of `/data` was taken first, on aura.12.
- The ground truth is the `avviso` tag on the operator's real inbox: every mail from one
  correspondent the operator named. Trash and Sent are never tagged, and the window is the inbox
  only (operator, 2026-12-16). The 13 test tags of Task 1 were removed before this run.
- Command: `aura mail-alert measure --identity=<operator> --tag=avviso --from=2026-10-13
  --to=2026-12-16`. It ran in 6.6 s and printed counts only.

### Counts

| | yes | no |
|---|---|---|
| mails | 8 | 421 |
| in CRM | 0 | 0 |
| open deal | 0 | 0 |
| wrote to the sender before | 8 | 42 |
| answers the operator's own thread | 0 | 8 |
| list mail (`list_id`) | 0 | 200 |

There were no context errors and no mails gone.

### Baseline on the test half

Split: tune 214, test 215.

| TP | FP | FN | TN | precision | recall | F0.5 |
|---|---|---|---|---|---|---|
| 4 | 21 | 0 | 190 | 0.160 | 1.000 | 0.192 |

### What this shows

- **The two arms that were empty on aura.12 now read data.**
  - `own_thread` and `list` are now filled.
  - Not one of the 8 `yes` mails is list mail.
  - 200 of the 421 `no` mails are list mail.
- **"Wrote to the sender before" catches every `yes`**, but it also catches 42 `no` mails.
  Precision 0.16 means about one alert in six would be right.
- **The CRM arm says nothing yet.** The operator's CRM holds no people, companies or deals, so
  `in_crm` and `deal_hits` are 0 on both sides.

### What this does not prove

- **Too few `yes` mails.** There are 8 here, below the 30 the plan asked for, so precision and
  F0.5 on 4 test positives are noisy. A second correspondent or a longer window would be needed
  for a stable number.
- **Recall 1.000 is four out of four.** It is not evidence that the baseline never misses.
- **The skip and weigh question is still open.** That every `yes` mail lacks `list_id` here
  suggests that skipping list mail would cost no recall on this ground truth. Task 3 measures it
  with the model arms.
- **One identity only.** This is one operator's mail, tagged by one rule: "all of one
  correspondent's mail".

### Second run: four more correspondents (2026-12-17)

- **Why.** 8 positives were too few. Claude listed the window's non-list senders, and the
  operator picked four more correspondents whose mail deserves an alert: two business contacts,
  one colleague (both of his addresses), and a garage.
- **Tagging.** Aura's own agent, asked in the cockpit chat, added `avviso` to their 18 inbox
  mails. Trash and Sent were not touched. The count matches Claude's own count from Gofer's
  store.
- **Window.** 2026-10-13 to 2026-12-17.

| | yes | no |
|---|---|---|
| mails | 26 | 415 |
| wrote to the sender before | 15 | 36 |
| answers the operator's own thread | 9 | 0 |
| list mail | 0 | 206 |

There were no context errors. The CRM is still empty.

Split: tune 220, test 221.

| TP | FP | FN | TN | precision | recall | F0.5 |
|---|---|---|---|---|---|---|
| 8 | 19 | 5 | 189 | 0.296 | 0.615 | 0.331 |

- **"Answers the operator's own thread" is the cleanest arm.** It holds on 9 yes mails and on no
  no mail.
- **"Wrote before" has lost its recall.** Only 15 of the 26 yes mails carry it. The baseline now
  misses 5 of the 13 test positives.
- **Still no list mail among the yes mails.**
- **What this does not prove:**
  - 26 positives are still below the plan's 30.
  - They come from five correspondents, so the test half is mostly "these people", not "this
    kind of mail".
  - The baseline here still sees list mail. The skip decided on 2026-12-17 lands in Task 3.

## Task 3: the decision model against the baseline, live (2026-12-17)

### Setup

- Aura `aura:lab-9012b724c`, put on the lab VM with `scripts/lab_vm_deploy.sh aura`, not pushed.
- Gofer `0.27.0-aura.13`.
- Decision route: the VM's `AURA_DECIDE_MODEL`, an OpenRouter model (`liquid/d1.3-ultra`). The
  operator agreed (2026-12-17) that sender, subject and the first 600 characters of each marked
  mail go to it, for this measurement only.
- Ground truth: the 26 `avviso` mails of the second Task 2 run. The window is 2026-10-13 to
  2026-12-17.
- List mail is skipped before every arm (spec step 2, 2026-12-17): 206 no mails and 0 yes mails.
- Sentence (the operator chose Claude's proposal): "Avvisami per le mail di clienti, colleghi e
  persone con cui sto trattando qualcosa, e per scadenze o problemi che richiedono una mia
  azione."
- Command: `aura mail-alert measure … --model --sentence="…"`. It ran in 3 min 29 s, with no read
  errors and no failed calls.

### Scores on the test half

Split: tune 117, test 118 (13 yes).

| arm | threshold | TP | FP | FN | TN | precision | recall | F0.5 | input tokens |
|---|---|---|---|---|---|---|---|---|---|
| baseline | – | 8 | 17 | 5 | 88 | 0.320 | 0.615 | 0.354 | – |
| model + examples | 0.70 | 5 | 0 | 8 | 105 | 1.000 | 0.385 | 0.758 | 325,840 |
| model + examples + sentence | 0.45 | 7 | 0 | 6 | 105 | 1.000 | 0.538 | 0.854 | 337,355 |

### Verdict

- **The model ships.** Both model arms beat the baseline's F0.5 on the held-out half, with
  0.758 and 0.854 against 0.354: the gate the plan set (Global Constraints).
- **The sentence earns its place.** It raises the model's F0.5 from 0.758 to 0.854, two more true
  alerts at no false alarm, for about 3.5% more input tokens.
- **Precision is what the model buys.** It sent no false alert on 105 no mails, where the
  baseline sent 17. Recall is what it costs: it still misses 6 of the 13 test positives.

### What this does not prove

- **The test half holds 13 positives.** One alert more or less moves recall by 0.077. The
  ranking of the arms is clear, but the exact figures are not.
- **The positives are five correspondents.** The examples can match on the sender, so this
  measures "learns this user's people" more than "recognises an important mail it has never
  seen the like of".
- **The thresholds come from 13 tune positives,** so they are coarse.
- **Cost is not measured.** The run used about 660k input tokens for 470 calls. The price per
  token of the route is not recorded here.
- **The memory and document arms of the spec were not run.**
