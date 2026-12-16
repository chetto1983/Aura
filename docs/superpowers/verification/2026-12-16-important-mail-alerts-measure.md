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
