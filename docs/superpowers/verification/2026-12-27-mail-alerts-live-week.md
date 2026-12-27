# Important-mail alerts: the live week (2026-12-19 to 2026-12-24)

Spec: `docs/superpowers/specs/2026-12-16-important-mail-alerts-design.md`. The lab VM, the operator's own mail on four
accounts, the decision model on, threshold 0.5, memory and documents both on. Read from `aura.mail_alert_ledger` and
`aura.agent_job_runs` with a read-only session on 2026-12-27. Mail carrying `[aura-misura]`, the sessions' own tests, is
left out: 31 rows, 3 of them alerted.

The week was five days, 2026-12-19 22:45 to 2026-12-24 20:30 in Rome. The watch ran in 65 separate hours of them, because
the lab VM is switched off with the workstation. An appliance stays on.

## What it did

| Real mail | Count | Judged within 12 minutes of arriving |
|---|---|---|
| Skipped as list mail, no model call | 155 | 141 |
| Judged quiet | 45 | 31 |
| Alerted | 2 | 2, both in about 5 minutes |

- **The two alerts.** One at 0.91, which the operator marked useful. One at 0.57, marked not useful.
- **Missed mail.** Asked on 2026-12-27, the operator said that no important mail went by without an alert.
- **Near the threshold.** Three quiet mails scored between 0.20 and 0.43. None was marked.
- **The runs.** 620 completed and 3 failed, each while the mail server's mount was not configured. No mail was dropped,
  none met the day's cap of 200 calls, and none was settled by the baseline.
- **The late ones.** The mail judged after more than 12 minutes had arrived while the VM was off.

## Kept as it is

A tick reads the last 48 hours. The VM was off for 62 hours up to 2026-12-27, and its first tick left out the one
ordinary mail and the one list mail that had arrived in the first 14. The operator ruled the same day that this is not
worth code: servers stay on, and only the lab VM is switched off. An account that cannot be read is named in an alarm
after an hour.

## What this does not prove

- **Precision.** Two alerts, one of them right, are too few for a rate. The held-out measurement of 2026-12-17 stays the
  evidence for the model.
- **Recall.** It rests on the operator's memory of five days, holidays included, not on marked mail.
- **A better threshold.** Two answers do not retune it, and they come from the mail it would be tuned on.
- **Another person's mail.**
