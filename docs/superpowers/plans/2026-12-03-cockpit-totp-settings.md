# Two-step sign-in and the first password change, from the cockpit. Implementation plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** a "Sicurezza" section in every identity's Settings turns TOTP on and off and changes the password; an identity created with an admin-set password must change it before anything else works.

**Architecture:**
- **Server:**
  - `internal/webauth` reads two facts about the signed-in session's Authula user: TOTP enabled, through Authula's exported `plugins/totp/repository.NewTOTPRepository(p.auth.DB()).IsEnabled`, and the `aura_must_change_password` metadata marker.
  - `internal/agui` exposes both on `GET /api/me`, and gates every authenticated route on the marker.
  - `POST /api/me/password` changes the password through the existing `authulaPasswordResetter.SetPassword` path and clears the marker.
- **Browser:**
  - The section calls Authula's own `/auth/totp/*` routes directly, with the CSRF header the sign-in page already sends.
  - The QR is `qrcode.react`.
  - A forced screen replaces the shell while the marker is set.

**Tech Stack:** Go 1.27; Authula v1.51.0; React 19 + TypeScript, vitest, shadcn components in `web/src/components/ui`, react-i18next (en + it); `qrcode.react` (new, ISC).

**Spec:** [docs/superpowers/specs/2026-12-03-cockpit-totp-settings-design.md](../specs/2026-12-03-cockpit-totp-settings-design.md), including its addendum (operator, 2026-12-03).

## Global Constraints

**Secrets stay in the browser**
- The TOTP key, the `otpauth://` URI and the backup codes live only in React component state.
- They are never written to `localStorage`, `sessionStorage` or the URL, and never sent to an `/api/*` route.
- Neither the server nor the browser logs them.
- The new and current passwords travel only in the body of `POST /api/me/password`. They are never logged, and never echoed in an error.

**Wire names, exact**
- `/api/me` gains `totp_enabled: bool` and `password_change_required: bool`.
- The gate answers 403 `{"error":"password_change_required"}`.
- `POST /api/me/password` takes `{"current_password","new_password"}`.
  - 204 on success.
  - 400 `{"error":"wrong_current_password"}`.
  - 400 `{"error":"same_password"}` (from `agui.ErrPasswordResetSamePassword`).
- The marker key is `aura_must_change_password`, the existing `firstLoginMetaMustChangePassword` constant.

**Fail closed**
- An error reading the marker refuses the request (503 from the gate).
- An error reading TOTP status returns 503 from `/api/me`, never a `false` that would offer "Attiva" over an enabled record. Authula's `/totp/enable` refuses an enabled record with `ErrTOTPAlreadyEnabled`, but the screen must not offer it.

**UI rules**
- The section is in the `personal` group, id `security`, icon `ShieldCheck`, `labelKey` `settings.security.heading`, `adminOnly: false`.
- It is shown only when `/api/auth/config` says `provider === "authula"`.
- Copy lives in a new `web/src/i18n/resources.settings.security.ts`, in English and Italian. Italian uses the informal "tu".
- The cockpit's premium bar, blue palette and aria rules apply: `aria-invalid` is omitted when the value is valid.

**Aura's rules**
- Stay on `master`. One atomic commit per task, by pathspec, because a peer session commits in this tree. From WSL: `LEFTHOOK_BIN=$HOME/go/bin/lefthook git -c core.hooksPath=.git/hooks commit -F <msg> -- <paths>`. Never amend, never `--no-verify`, never stage a file you did not change.
- Files stay at or under 600 LOC. Comments only for a non-obvious why.
- Go tests run in WSL with `export PATH=$HOME/.local/bin:$HOME/go/bin:$PATH`:
  - `go test -race -count=1 -run '<names>' ./<pkg>/`;
  - `-tags db_integration -p 1` for Authula-backed tests, with `AURA_DB_URL`/`AURA_DB_MIGRATE_URL` composed from `.env`.
- Web tests run in WSL from `/mnt/d/Aura/web`, the same PATH first:
  - `npx vitest run <files>`;
  - `npm run typecheck`;
  - `./node_modules/.bin/oxlint --type-aware --max-warnings=0 <files>`.
  - Never the whole suite per task.
- **Coverage.** `internal/webauth` is pinned at 252/434 in `scripts/coverage_package_policy.json`, and the gate fails on any change of the denominator.
  - A task that adds statements to `internal/webauth` measures with `bash scripts/coverage_docker.sh` (disposable `aura_cov` database, never two db_integration runs at once).
  - It re-pins the baseline to the measured figures in the same commit, never lower in percentage than 252/434.
  - The operator asked for attention to this package's coverage on 2026-12-03: new webauth code comes with its own tests.
- A new npm dependency: `npm install qrcode.react` in WSL, so `package.json` and `package-lock.json` change together. Check the lockfile for cross-platform drift.

**Live, every task**
- Push, CI green on the SHA, and the VM updated by its updater on the operator's click.
- Then the behaviour driven on the VM:
  - as the plan-scoped test identity, from a root-only script that reads `/root/aura-test-identity.json` and prints no secret;
  - and as the operator through the cockpit, confirmed by the operator.
- Then the verification file `docs/superpowers/verification/2026-12-03-cockpit-totp-settings.md` is appended, and work stops for evaluation.

## Review Focus

1. **Two tabs: "Attiva" pressed twice.** The second `/totp/enable` replaces the pending secret (Authula deletes and recreates the record), so the first QR goes stale. Expected: verifying with a code from the first QR fails with the wrong-code message and TOTP stays off. → Task 1, `SecurityPanel.test.tsx` "a stale enable shows the wrong-code error".
2. **The session replaced at `/totp/verify`.** Authula issues a fresh session cookie on verify. Expected: the section moves to "attiva" without the cockpit bouncing to sign-in. → Task 1, live step.
3. **The marker on the operator's own identity.** Expected: checked on the VM before Task 3's update; if present, the operator is told beforehand. → Task 3, Step 1.
4. **The new-password confirmation mismatching, or the new password empty.** Expected: the form refuses it in the browser and sends nothing. → Task 3, `PasswordChangeForm.test.tsx`.
5. **The gate on the agent's SSE route and on the MCP OAuth authorize.** Expected: 403 `password_change_required`, not a hang or a 500. → Task 3, `TestRequireAuthRefusesAMarkedSession` covers `/agent/run` and `/oauth/authorize`.

## Decisions taken while writing this plan

1. **One reader for both facts.** `func (v *Validator) AccountState(r *http.Request) (AccountState, error)` in `internal/webauth`, with `AccountState{TOTPEnabled, PasswordChangeRequired bool}`. `cmd/aura` adapts it into `agui`, which declares its own `agui.AccountState` and a `func(*http.Request) (agui.AccountState, error)` field, so `agui` does not import `webauth`.
2. **The gate checks only the marker.** `/api/me` reads both facts. The gate reads only the user's metadata, one primary-key lookup per request.
3. **Four tasks, ordered so the live runs work:**
   - Task 3 brings the gate, the change route and the forced screen together, so the test identity, which carries the marker, is forced on its next sign-in.
   - Task 4 then puts the same form in Settings and makes a completed reset clear the marker.

## File structure

- `internal/webauth/account_state.go` (new) and its test: the reader.
- `internal/agui/auth.go` and `audit_api.go` (`meDTO`): the gate and the two `/api/me` fields.
- `internal/agui/me_password_api.go` (new) and its test: the change route.
- `cmd/aura/serve_onboarding.go`: stop writing `aura_totp_enrollment_required`.
- `cmd/aura/serve_password_reset.go`: the marker clear, and the shared setter if it needs a hook.
- `cmd/aura/` wiring: wherever `AuthDeps` and the `ServerConfig` are built.
- `web/src/settings/settingsSections.ts`: a new `security` entry.
- `web/src/settings/SecurityPanel.tsx`, `TotpSetup.tsx`, `BackupCodes.tsx`, `securityApi.ts` (new).
- `web/src/auth/PasswordChangeGate.tsx`, `PasswordChangeForm.tsx`, `passwordChangeApi.ts` (new).
- `web/src/i18n/resources.settings.security.ts` (new), registered where the other resource files are.

### Task 1: Turn two-step sign-in on from Settings

**Files:**
- Create: `internal/webauth/account_state.go`, `internal/webauth/account_state_test.go` (`db_integration`).
- Modify:
  - `internal/agui/audit_api.go` (`meDTO`, `handleMe`) and its tests;
  - the `cmd/aura` wiring;
  - `cmd/aura/serve_onboarding.go`: delete the `firstLoginMetaTOTPRequired` constant and its write, and update the comment, which still promises enforcement "at the cutover".
- Web:
  - create `securityApi.ts`, `SecurityPanel.tsx`, `TotpSetup.tsx`, `BackupCodes.tsx`, `resources.settings.security.ts` and their tests;
  - modify `settingsSections.ts`, `package.json` and `package-lock.json`.

**Interfaces:**
- Produces:
  - `type AccountState struct { TOTPEnabled bool; PasswordChangeRequired bool }` and `func (v *Validator) AccountState(r *http.Request) (AccountState, error)` in `internal/webauth`. It returns `ErrNoSession` when the request has no valid session.
  - `meDTO.TOTPEnabled` (`json:"totp_enabled"`) and `meDTO.PasswordChangeRequired` (`json:"password_change_required"`). Both have no omitempty.
  - `securityApi.ts`: `authPost(path: string, body: unknown): Promise<Response>`, which adds the CSRF header from `/api/auth/config` as `useLogoutSession.ts` does; `enableTotp(): Promise<{totpUri: string; backupCodes: string[]}>`; `verifyTotp(code: string): Promise<void>`.

- [x] **Step 1: Write the failing tests.**
  - `TestAccountStateReportsTOTPAndMarker` (`db_integration`, `internal/webauth`):
    - a fresh user → `{false,false}`;
    - after enable+verify → `TOTPEnabled: true`;
    - with `Metadata["aura_must_change_password"]=true` set through `UserService.Update` → `PasswordChangeRequired: true`;
    - no cookie → `ErrNoSession`.
  - `TestHandleMeCarriesAccountState` (`internal/agui`, a stub reader):
    - both fields are present and true or false as stubbed;
    - a reader error → 503.
  - `SecurityPanel.test.tsx`:
    - with `totp_enabled: false` it shows the "Attiva" button;
    - clicking it calls `/auth/totp/enable` with the CSRF header and renders a QR (`<svg>`), the key as text and 10 backup codes;
    - a code accepted by a mocked `/auth/totp/verify` (200) shows the "attiva" status;
    - a 400 from verify shows `settings.security.totp.wrongCode` and keeps the form;
    - "a stale enable shows the wrong-code error" (Review Focus 1);
    - nothing is written to `localStorage` or `sessionStorage` (spy on both).
  - `settingsSections.test.ts`: `security` is in the personal group and not admin-only.
- [x] **Step 2: Run them.** All fail: no reader, no fields, no panel.
- [x] **Step 3: Implement.**
  - The reader resolves the session as `SessionIdentity` does, then reads the user's metadata with `core.UserService.GetByID` and TOTP status with `repository.NewTOTPRepository(<Authula DB>).IsEnabled`. If `Provider` does not yet expose Authula's `DB()`, add `func (p *Provider) authDB() bun.IDB`.
  - Wire the reader into the agui `ServerConfig` following the setter or config pattern used for `SetPasswordResetService`.
  - Panel: the QR is `QRCodeSVG` from `qrcode.react` on `totpUri`; the key is the `secret` query parameter, shown grouped by 4 with a copy button; the backup codes have copy and download as `aura-backup-codes.txt` (Blob, as LibreChat does); the code field has `inputMode="numeric"`, `autoComplete="one-time-code"` and a maximum length of 6.
  - Run `npm install qrcode.react` in WSL.
- [x] **Step 4: Run.**
  - `go test -tags db_integration -race -count=1 -p 1 -run 'TestAccountState' ./internal/webauth/`
  - `go test -race -count=1 -run 'TestHandleMe' ./internal/agui/`
  - `npx vitest run src/settings/__tests__/SecurityPanel.test.tsx src/settings/__tests__/settingsSections.test.ts`
  - typecheck and oxlint on the touched files.
  - The coverage measure for `internal/webauth`, with the re-pin.
- [x] **Step 5: Commit**, with the title `feat(cockpit): turn two-step sign-in on from Settings`, plus the policy re-pin if the measure moved.
- [x] **Step 6: Live.**
  - The test identity disables TOTP through the API (`/auth/totp/disable`, root script), so it starts from "off".
  - **Through the cockpit page,** driven headless in WSL Chromium as the test identity, or by the operator if they prefer:
    - the section shows "off";
    - "Attiva" shows the QR and the codes;
    - the root script computes the code from the URI on the VM;
    - the section shows "attiva" without a sign-out (Review Focus 2).
  - The test identity signs out and back in with password and code.
  - The operator opens their own section, sees "off", and confirms the screen.
  - Write the verification file, then stop.

### Task 2: New backup codes, and turning it off

**Files:** `SecurityPanel.tsx` and `BackupCodes.tsx`, plus a `securityApi.ts` addition, the i18n keys and the tests.

**Interfaces:**
- Consumes: `authPost`, from Task 1.
- Produces: `regenerateBackupCodes(): Promise<string[]>` and `disableTotp(): Promise<void>`.

- [x] **Step 1: Write the failing tests** in `SecurityPanel.test.tsx`:
  - with `totp_enabled: true` the panel shows "Rigenera codici di backup" and "Disattiva";
  - "Rigenera" calls `/auth/totp/generate-backup-codes` and shows the new 10 once, with copy and download;
  - "Disattiva" opens `confirm-dialog`. Cancel sends nothing; confirm calls `/auth/totp/disable` and the panel returns to "off";
  - an error from either route shows `settings.security.totp.actionFailed` and leaves the state unchanged.
- [x] **Step 2: Run** → fail.
- [x] **Step 3: Implement**, reusing `BackupCodes` from Task 1 for the regenerated set.
- [x] **Step 4: Run** the panel tests, typecheck and oxlint.
- [x] **Step 5: Commit**, with the title `feat(cockpit): new backup codes and turning two-step sign-in off`.
- [x] **Step 6: Live.**
  - The test identity regenerates its codes through the page.
  - It signs in with one new backup code (`/auth/totp/verify-backup-code`).
  - It turns TOTP off through the page, and its next sign-in needs no code.
  - Then it turns TOTP back on, because Task 3 needs a TOTP-enabled, marked identity as a realistic case.
  - Verification file, then stop.

### Task 3: The admin-set password must be changed before anything else

**Files:**
- Go:
  - create `internal/agui/me_password_api.go` and its tests;
  - modify `internal/agui/auth.go` (the gate after the identity check in `RequireAuth`), `audit_api.go`, the `cmd/aura` wiring and `cmd/aura/serve_password_reset.go` (the setter).
- Web: create `PasswordChangeGate.tsx`, `PasswordChangeForm.tsx` and `passwordChangeApi.ts`; modify the shell where `/api/me` is loaded so that it mounts the gate; add the i18n keys and the tests.

**Interfaces:**
- Consumes: `Validator.AccountState`, from Task 1.
- Produces:
  - `AuthDeps.AccountState func(*http.Request) (AccountState, error)`;
  - `POST /api/me/password`;
  - `changePassword(current: string, next: string): Promise<void>`;
  - `<PasswordChangeForm onDone={...} />`, reused by Task 4.

- [x] **Step 1: Measure the operator's marker on the VM** (Review Focus 3).
  - Use a root script that reads the operator's Authula user metadata with no secret printed.
  - If the marker is present, tell the operator before pushing.
- [x] **Step 2: Write the failing tests.**
  - `TestRequireAuthRefusesAMarkedSession`:
    - with a stub `AccountState` returning the marker, `GET /api/conversations`, `POST /agent/run` and `GET /oauth/authorize` answer 403 `{"error":"password_change_required"}`;
    - `GET /api/me`, `POST /api/me/password` and `/auth/sign-out` pass;
    - a reader error answers 503;
    - an unmarked session passes everywhere.
  - `TestMePasswordChange` (`db_integration` where it needs Authula, in `cmd/aura` or `internal/agui`, wherever the setter is reachable):
    - a wrong current password → 400 `wrong_current_password`, marker still set;
    - the same password → 400 `same_password`;
    - the right one → 204;
    - afterwards the old password fails to sign in, the new one signs in, the marker is gone, and the old session is gone.
  - `PasswordChangeForm.test.tsx` (Review Focus 4):
    - a mismatched confirmation, or an empty new password, sends nothing and shows its message;
    - a 400 `wrong_current_password` shows `settings.security.password.wrongCurrent`;
    - a 204 shows "Password cambiata: accedi di nuovo" and then navigates to sign-in.
  - `PasswordChangeGate.test.tsx`: with `password_change_required: true` only the form renders; with false, the children render.
- [x] **Step 3: Run** → fail.
- [x] **Step 4: Implement.**
  - The gate sits in `RequireAuth` after the identity-exists check. It exempts exactly `GET /api/me`, `POST /api/me/password` and the `AuthBasePath` subtree.
  - Read whether `/oauth/authorize` passes through `RequireAuth`. The MCP authorize step resolves the session itself in `internal/webauth/mcp_oauth_handlers.go:112`. If it bypasses `RequireAuth`, add the same marker check there, refusing with the same 403 body.
  - The change route verifies the current password with `PasswordService.Verify` against the account, then calls `SetPassword`, then clears the marker through `UserService.Update`. If the marker write fails after the password write, the route still answers 204 and logs the identity id; the next request's gate reads the marker again and the form says the password was already changed. Keep that edge out of the happy path's code.
  - The form submits only once the two new fields match and the new one is not empty.
- [x] **Step 5: Run** the new Go and web tests, the existing `RequireAuth` and password-reset tests, typecheck, oxlint, and the coverage measure with the re-pin if `internal/webauth` moved.
- [x] **Step 6: Commit**, with the title `feat(auth): an admin-set password is changed before anything else`.
- [x] **Step 7: Live.**
  - The test identity, which carries the marker from its creation, signs in. `/api/me` says `password_change_required: true`, and an API route answers 403.
  - Its new password is generated on the VM and stored in the root file.
  - It changes the password through the page, signs in with the new one (and its code), and the routes answer.
  - Verification file, then stop.

### Task 4: Changing the password from Settings, and a reset clears the marker

**Files:** `SecurityPanel.tsx` (mounts `PasswordChangeForm`), `cmd/aura/serve_password_reset.go` or `internal/agui/password_reset_api.go` (wherever the reset completes), and the tests.

**Interfaces:**
- Consumes: `PasswordChangeForm`, `POST /api/me/password`, from Task 3.

- [x] **Step 1: Write the failing tests.**
  - `SecurityPanel.test.tsx`: the section shows "Cambia password" and the form inside it.
  - `TestPasswordResetCompleteClearsTheMarker`: a reset completed for a marked identity clears `aura_must_change_password`.
- [x] **Step 2: Run** → fail.
- [x] **Step 3: Implement**, reusing the marker-clear from Task 3. Do not write it a second time.
- [x] **Step 4: Run** the tests, typecheck and oxlint.
- [x] **Step 5: Commit**, with the title `feat(cockpit): change the password from Settings; a reset clears the first-login marker`.
- [ ] **Step 6: Live.**
  - The test identity changes its password again from Settings and signs in with the new one.
  - The operator sees the "Cambia password" form in their section without using it, and confirms the screen.
  - The closing section of the verification file says what it does not prove: Telegram and the mini app, which are outside the password gate; trusted devices.
  - Then the final whole-branch review, and stop.
