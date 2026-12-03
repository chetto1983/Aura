# Two-step sign-in from the cockpit's settings: live runs on the lab VM (2026-12-03)

Plan: [2026-12-03-cockpit-totp-settings.md](../plans/2026-12-03-cockpit-totp-settings.md).
Spec: [2026-12-03-cockpit-totp-settings-design.md](../specs/2026-12-03-cockpit-totp-settings-design.md).

## Task 1: turn it on from Settings

### Build under test

- **Aura `beddf4320`.** It carries `2034170f7` (Task 1) and was applied by the VM's updater on the
  operator's click. `GET /api/system/update` reported `state: current` and that `running_rev`.
- **CI on that SHA.** Five red jobs, none caused by Task 1:
  - **`internal/runner` `TestAnAcceptedConsentCardCreatesTheTaskOnceThroughTheRecord`.** This is the
    trial-consent session's work in progress, and it fails the Race DB tier, the coverage gate and,
    through them, the test ledger.
  - **The four Calm Prism screenshots.** They moved because `553abc3de` added the Discussions link
    to the header. The diff touched the header only. They were re-baselined from the runner's render
    in `1ebb2fc1f`.
  - **The sandbox tier.** lscr.io refused the chromium pull for its rate limit.

### How it ran

- **Who:** the operator, on their own account, through the cockpit in their browser. The plan
  allowed it ("or by the operator if they prefer").
- **What Claude did:** read the server's state before and after. The script printed only flags and
  timestamps. Claude never saw the key, the URI or the backup codes.

| Measurement | Result |
|---|---|
| Operator's `GET /api/me` before | `totp_enabled: false`, `password_change_required: false` |
| "Attiva" in Settings → Sicurezza | Authula TOTP record created 10:43:45 UTC, not yet enabled |
| First code entered on the page | record enabled 10:44:26 UTC, backup codes present |
| The page after the code (Review Focus 2) | stayed signed in and showed "attiva" (operator) |
| Operator's `GET /api/me` after | `totp_enabled: true` |
| Sign out, then password and code | signed in (operator) |

### Tests and coverage

- **The implementer's evidence.**
  - Unit and `db_integration` tests for `webauth.AccountState` and the `/api/me` fields.
  - The vitest component tests of `SecurityPanel`, `TotpSetup` and `BackupCodes`.
  - The full list is in the commit body of `2034170f7`.
- **`internal/webauth` coverage.** It went from 252/434 (58.06%) to 271/453 (59.82%), and the pin
  in `scripts/coverage_package_policy.json` moved with it.
- **The task review.** It found Spec ✅ and no Critical or Important finding. Nine minors are in the
  ledger, to be fixed on the next touch of their files.
- **`AppShell.shell` and `AppShell.memberSettings` timeouts.** These time out in WSL on `/mnt/d` at
  both `553abc3de` and `2034170f7`, on the same tests. That is local slowness that predates the task.

### What Task 1 does not prove

- **The test identity's path.** The plan's root-script run was replaced by the operator's own run.
  No headless browser drove the page.
- **A backup code completing a sign-in.** The operator signed in with the authenticator code.
- **"Attiva" pressed twice, or in two tabs.** This is Review Focus 1. Only `SecurityPanel.test.tsx`
  covers it, not the live stack.
- **Turning it off and new backup codes.** These are Task 2.
- **The session that verify replaced.** Earlier sessions of the operator stayed valid: Claude's
  API helper kept working on its older cookie. Authula issues a fresh session at verify, but it does
  not end the others, and Aura does not reap sessions (`AutoCleanup` unset). Nothing here changes that.

## Task 2: new backup codes, and turning it off

### Build under test

- **Aura `cad334f30`.** It carries `95de2d208` (Task 2) and was applied by the VM's updater on the
  operator's click. `GET /api/system/update` reported `state: current` and that `running_rev`.

### How it ran

- **Who:** the operator, on their own account, through Settings → Sicurezza, with two-step sign-in
  on from Task 1's run.
- **What Claude did:** read the server's state afterwards. Claude never saw a code.

| Step | Result |
|---|---|
| "Rigenera codici di backup" | a new set shown once, with copy and download (operator) |
| Sign out, then password and one of the new backup codes | signed in (operator) |
| "Disattiva", then confirm | the section returned to "off" without a sign-out (operator) |
| Sign out, then password only | signed in with no code (operator) |
| Operator's `GET /api/me` after | `totp_enabled: false` |
| Authula's TOTP record and trusted devices for the operator | none: disable deletes both |

### Tests and review

- **The implementer's evidence.** Five vitest files and 40 tests pass: `SecurityPanel`,
  `BackupCodes`, `SettingsWorkspace`, and the i18n parity and usage checks. Typecheck, oxlint and
  prettier are clean.
- **The task review.** It found Spec ✅ and no Critical or Important finding.
- **Task 1's minors fixed in this commit:**
  - **m1:** the config read recovers after a failure.
  - **m5:** the download's object URL is revoked after a delay.
  - **m6:** the test no longer mutates the global `URL`.

### What Task 2 does not prove

- **That an old backup code stops working.** The operator signed in with a new code. A sign-in
  with a code from the previous set was not tried.
- **Disabling from a second tab.** If another tab has already turned it off, the panel shows an
  error and keeps "on" until it reloads. This is a minor in the ledger: on a failure the panel
  should re-read `/api/me`.
- **The test identity.** Its record was left as it was.
