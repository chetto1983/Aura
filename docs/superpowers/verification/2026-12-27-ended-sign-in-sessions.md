# Ended sign-in sessions are deleted: the lab VM

2026-12-27, the published edge image of `43814a0ef`, which holds the change of `00f55fcdc` (Authula's own cleanup, once an
hour, no cap on a person's sessions). Rows counted in `authula.sessions` and `authula.verifications`, read only.

| When | Aura running since | Sessions | Of which ended | Verifications | Of which ended |
|---|---|---|---|---|---|
| 21:40 | 21:36 | 593 | 588 | 4 | 4 |
| 22:41 | 21:36, the same process | **5** | **0** | 0 | 0 |

- **What went is what had ended.** 588 rows were past their expiry and 588 went. The five live sessions stayed.
- **The first cleanup comes one hour after Aura starts, not at the start.** Looks at 21:24 and 21:40 still found 588:
  Aura had started at 21:08 and at 21:36.

## What it does not prove

- The second and later rounds: one round was seen.
- A server restarted more often than once an hour deletes nothing until it stays up for an hour.
- A sixth device of one person staying signed in: the cap was removed in the code, and nobody signed in a sixth time here.
