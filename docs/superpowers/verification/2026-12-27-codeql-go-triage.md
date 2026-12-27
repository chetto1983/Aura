# CodeQL Go alerts: the 26 open on 2026-12-27

Spec: `docs/superpowers/specs/2026-12-09-codeql-go-triage-design.md`. The plan is closed and read from git. Read on
`435cb03bc`, whose analysis is the last one read: 26 CodeQL alerts open, all in Go. Each was traced to its source with the
code flows of the analysis (`codeql-sarif-go`). All 26 were false positives, dismissed one by one with the reason. After
that, no CodeQL alert was open.

| Alerts | Rule | Why no one is harmed |
|---|---|---|
| 1522, 1523, 1525, 1531-1533, 1797, 1798, 1803-1805, 1807-1809, 1811 | log-injection | A constant message with the value as a `slog` attribute. The JSON handler escapes it and the boot-time text handler quotes it, so no line can be forged |
| 1520, 1521, 1524, 1529, 1800, 1801, 1810 | clear-text-logging | Every flow starts at the model key, enters the run's context, and leaves it through `identityctx.IdentityID`. What is logged is the person's id, or an error naming ids |
| 717, 718 | allocation-size-overflow | `colIndex` saturates since `7a503980d`, and a column past 256 is skipped before the slice is sized |
| 1518 | allocation-size-overflow | The sum of the lengths of two maps already in memory, used as a capacity hint |
| 1799 | weak-sensitive-data-hashing | No password: a fingerprint in memory that tells whether an ingest run's settings changed. It is never stored or logged |

- **Checked apart: the Telegram token.** Its API address holds the bot's token, and `internal/redact` has no pattern for it,
  so an error of `dispatch.go:412` could have carried it. telebot 4.0.1 already hides it in every error it returns
  (`errors.go`, `redactToken`), and the lab VM's log named that address 0 times.
- **The plan's code, live.** Aura made a workbook with cells `A1`, `C1` and `AA2`, read it with `read_file`, and named the
  three values in their columns (`aura:lab-d8fb571af`).

## What this does not prove

- The `nosniff` header on a replayed answer was not seen on the VM: it rests on its unit tests.
- A dismissal answers today's code. The rule follows any value that passes through the run's context, so a new log line
  raises a new alert: 24 of these 26 were opened after the triage of 2026-12-09.
