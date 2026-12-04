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

## Task 3: an admin-set password is changed before anything else

### Build under test

- **Aura `8ec1ca03d`.** It carries `5ac76bfc4` (Task 3) and was applied by the VM's updater on the
  operator's click. `GET /api/system/update` reported `state: current` and that `running_rev`.
- **CI on that SHA.** The lint job was red: `modernize` (`waitgroupgo`) flagged the new
  `db_integration` test, which the pre-commit hook does not lint because it lints untagged files
  only. Fixed in `01e94057d`. The tagged lint of `cmd/aura`, `internal/agui` and `internal/webauth`
  then reported 0 issues, and the three `TestMePasswordChange*` tests passed with `-race` against a
  disposable Postgres. The run on `8ec1ca03d` was cancelled by the next push. The CI that counts is
  the one on the head that carries the fix.

### How it ran

- **Who:** Claude, through Claude in Chrome, as the plan's temporary test identity. It had TOTP on
  from the Gofer plan's runs.
- **Secrets (operator's choice, 2026-12-03).** A root script on the VM set a throwaway password on
  the test identity through `POST /api/me/password`. It then set the admin-set marker again, as
  onboarding's `EnforceFirstLogin` does. That password, the one chosen in the form, and the TOTP codes
  passed through the chat. The codes were computed on the VM, one per 30 s step. Both passwords belong
  only to this test identity, which is deleted at the end of the Gofer plan.
- **First attempt.** A headless Playwright container on the VM did not start: the image ships the
  browsers but not the Python package. It changed nothing, and the marker stayed set.

| Step | Result |
|---|---|
| Throwaway set through the API, then the marker set again | marker `true`, sessions 0: the change ends every session |
| Sign in on `/login` with the password and a TOTP code | "Scegli la tua password", the forced screen, with only the form and "Esci" |
| `GET /api/me` from that tab | 200, `password_change_required: true` |
| `GET /api/conversations` and `GET /api/settings` from that tab | 403 `password_change_required` |
| Form: current password, new password, confirm, "Cambia password" | marker gone, sessions 0, the page went back to `/login` |
| Sign in with the new password and a new code | the cockpit opened, on the profile's first-run wizard (left unfilled) |
| `GET /api/me` after | 200, `password_change_required: false`, `totp_enabled: true` |
| `GET /api/conversations` and `GET /api/settings` after | 200 |
| Sign-in with the old password (API) | 401 |
| Sign-in with the new password (API) | 200, `totp_redirect: true` |
| Sign-out of the test identity from the tab | 200, then `/api/me` 401; tab closed |

### Measurements the task review asked for

- **M3: do marked identities hold MCP grants?** On the VM the only marked identity was the test
  identity. Through its sessions it held 0 of the 15 Authula refresh tokens. No MCP grant could reach
  the cockpit around the gate.
- **M1: what the gate costs per request.** Measured with the operator's cookie, 60 sequential
  requests per route from WSL to the VM, with the gate in the build:

  | Route | p50 | p95 | max |
  |---|---|---|---|
  | `GET /api/me` | 21.3 ms | 50.4 ms | 131.1 ms |
  | `GET /api/conversations` | 31.9 ms | 71.7 ms | 1110.1 ms |

  There is no run of the same build without the gate, so this does not isolate the gate's share. It
  bounds the whole authenticated request on the appliance. The single 1.1 s outlier was not
  investigated.

### What Task 3 does not prove

- **The notice after the change.** The screenshot taken right after "Cambia password" came back grey
  (Chrome withheld it). The page was next seen on `/login`. The "Password changed" notice and its
  delay before the redirect were not seen live. They are covered by `PasswordChangeForm.test.tsx`.
- **An identity created by the real onboarding.** The marker was set by hand on an identity that
  already existed, as `EnforceFirstLogin` sets it. The onboarding path that writes it was not run.
- **The gate's own latency** (see M1).
- **Two tabs changing at once.** Only the `db_integration` race test covers it.
- **The reset path.** A completed password reset that clears the marker is Task 4.

## Task 4: changing the password from Settings, and a reset clears the marker

### Build under test

- **Aura `b4e5f9e68`.** It carries `2663975bc` (Task 4) and `36d2777b4` (its Prettier fix), and was
  applied by the VM's updater on the operator's click. `GET /api/system/update` reported
  `state: current` and that `running_rev`.
- **The push.** The first push stopped at the pre-push web gate: `prettier --check` refused two Task 4
  files, because the pre-commit hook does not run Prettier on web files. The other pre-push gates were
  run by hand and passed. The formatted files went out in `36d2777b4`.
- **CI.** The runs on `36d2777b4` and `b4e5f9e68` were cancelled by later pushes. The one failed job
  that finished was the sandbox tier: a TLS error (curl exit 35) fetching `agent-browser` from the npm
  registry. No completed run on a head carrying Task 4 is cited here yet.

### How it ran

- **Who:** Claude, through Claude in Chrome, as the plan's test identity (TOTP on, no marker). The
  passwords are throwaways for that identity only (operator's choice, 2026-12-03, see Task 3), and the
  TOTP codes were computed on the VM.
- **The operator:** signed in with their own account and opened Settings → Sicurezza without using the
  form.

| Step | Result |
|---|---|
| Sign in with the password and a code; first-run wizard closed unfilled | cockpit |
| Settings → Sicurezza | "Cambia la password" with current, new and confirm, under the TOTP block |
| Form filled and "Cambia password" pressed | button "Modifica in corso…", then sessions 0 and the page on `/login` |
| Sign in with the new password and a new code | cockpit; `/api/me` 200, `password_change_required: false`, `totp_enabled: true`; `/api/conversations` 200 |
| Sign-in with the previous password (API) | 401 |
| Sign-in with the new password (API) | 200, `totp_redirect: true` |
| Sign-out of the test identity | 200, then `/api/me` 401; tab closed |
| Operator's own Settings → Sicurezza | "Cambia la password" with its three fields (operator) |

### What the run found

- **The wrong notice after a change.** The page reached `/login?expired=1` and said "La sessione è
  scaduta", not "Password changed: sign in again". The server ends every session at the change, so a
  background request met a 401 before the form's notice timer fired. The password did change. The copy
  is wrong, and the fix is in the final review's fix wave.

### What Task 4 does not prove

- **The reset clearing the marker.** It was not run live: the test identity carried no marker by then,
  and a live reset needs a Telegram-delivered code. Only `TestPasswordResetCompleteClearsTheMarker`
  (`db_integration`, against Postgres and Authula) covers it.
- **Telegram and the mini app.** They sit outside the password gate. A marked identity's Telegram
  channel is not refused by it.
- **Trusted devices.** No device was trusted in these runs, and a trusted device's effect on the gate
  was not tried.
- **The E2E helper fix** (`web/e2e/identities.ts`, which goes through the forced screen). It needs a
  completed CI Web E2E run. This was later closed: CI run 47135486930 on `03182d804`, which carries
  `2663975bc` and `36d2777b4`, succeeded on every job, Web E2E included.

### Re-run after the final fix wave (2026-12-04)

- **Build.** Aura `92c091f47`, which carries the final review's fix wave from `edda96ba3` to
  `bc2641606`. It was applied by the VM's updater at the operator's request.
- **Who.** Claude, through Claude in Chrome, as the test identity (TOTP on, no marker). The passwords
  were throwaways, and the codes were computed on the VM.

| Step | Result |
|---|---|
| Throwaway password set through `POST /api/me/password` (API) | 204; marker absent; sessions 0 |
| Sign in with that password and a code, and close the first-run wizard unfilled | cockpit |
| Settings → Sicurezza: fill the form and press "Cambia password" | "Modifica in corso…", then `/login?password_changed=1` with "Password cambiata: accedi con quella nuova" |
| Sign in with the previous password (API) | 401 |
| Sign in with the new password (API) | 200, `totp_redirect: true` |

This closes the I1 finding from the Task 4 run above. The page no longer says "La sessione è scaduta"
after a successful change.

- **CI.** The CI run on `92c091f47` was cancelled by a later push. The completed run on a head that
  carries the whole fix wave is CI 47318364568 on `d62d10c25`: success, every job, with CodeQL,
  Skills, and the image and appliance publishers also green.

This re-run does not prove:
- the "expired" path after the fix. A real expiry, and a 401 on the change request itself, still go
  to `expired=1`, but only the web tests (`SecurityPanel.password.test.tsx`, `sessionExpiry`) cover
  that; it was not run live;
- the English copy, which was not shown live;
- `scripts/musr_live_run.sh` with its new step for identity B, which was not run live.

## Decisions recorded at the final review

- **The gate reads the whole account state, not one primary-key read.** The plan's Decision 2 had the
  gate read only the user's metadata. The build reads the same `AccountState` that `/api/me` reports
  (session, user, TOTP) on every authenticated request. It was kept on M1's measurement (Task 3): with
  the gate in the build, `/api/me` p50 21.3 ms and p95 50.4 ms, `/api/conversations` p50 31.9 ms and
  p95 71.7 ms, over 60 sequential requests. There is no run without the gate, so this bounds the whole
  request; it does not isolate the gate's share.
- **M4's mechanism was removed (threat before defence).** Task 4 had added a way out for a marker left
  set over a password the person had already written: that password typed as both the current and the
  new one. The crash window it covered already has two exits: the change screen accepts any other
  password, and a reset clears the marker. The same password while marked is now refused as
  `same_password`, and the marker stays.
- **M8: the change has no rate limit of its own.** `POST /api/me/password` needs a live session and
  the current password. A live session is already full access to the account, so guessing the current
  password through it gains the attacker nothing they do not already have.
