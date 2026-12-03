# The authenticator code is asked at sign-in. Implementation plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** a user who enrolled TOTP must enter the authenticator code at sign-in. Today the password alone gives them a session.

**Architecture:** one more entry in `internal/webauth/authula.go` `WithRouteMappings` runs Authula's own `totp.intercept` hook on `POST:/email-password/sign-in`. No new code path: Authula already implements the check, the pending cookie and the verify step. The cockpit and the test drivers already follow `totp_redirect`.

**Tech Stack:** Go 1.27, `github.com/Authula/authula` v1.51.0 (`plugins/totp`), Postgres (`db_integration`).

**Spec:** [docs/superpowers/specs/2026-12-03-totp-at-sign-in-design.md](../specs/2026-12-03-totp-at-sign-in-design.md).

## Global Constraints

- **Use the plugin's own constant.** The hook ID is `totpplugin.HookIDTOTPIntercept.String()`, never a string literal.
- **No change to Authula's behaviour.** No custom hook, no wrapper, no fork.
- **Stay on `master`.** One atomic commit, staged by pathspec, because a peer session commits in this tree. From WSL: `LEFTHOOK_BIN=$HOME/go/bin/lefthook git -c core.hooksPath=.git/hooks commit -F <msg> -- <paths>`. Never amend, never `--no-verify`.
- **Run only this task's tests**, in WSL with the stack up:
  - `export PATH=$HOME/.local/bin:$HOME/go/bin:$PATH`;
  - `AURA_DB_URL` and `AURA_DB_MIGRATE_URL` composed from `POSTGRES_PASSWORD`;
  - `go test -tags db_integration -race -count=1 -p 1 -run '<names>' ./internal/webauth/`.
- **Live, on the lab VM, after the push.** The updater applies the update on the operator's click. The run then uses the plan-scoped test identity (secrets in `/root/aura-test-identity.json` on the VM, never printed) and the operator's own sign-in.

## Review Focus

1. **A TOTP user with a valid trusted-device cookie.** Expected: a session without a code, as Authula's `hasTrustedDevice` grants. No test exercises it here, because the cockpit sends `trust_device: false` by default. Left to Authula's own tests.
2. **A wrong password for a TOTP user.** Expected: 401 as before, and no `totp_pending` cookie, because the hook matches only an `auth.success`. → `TestAuthulaSignInAsksTOTPWhenEnrolled` asserts it.
3. **The intercept answers 503 when the TOTP state cannot be read** (`interceptSignInHook`). Expected: no session is issued. This is Authula's behaviour; noted, not retested.

## Decisions taken while writing this plan

1. **A new `RouteMapping` entry rather than adding the hook to the csrf entry.** Each entry names one capability, as the existing two do.
2. **Only the sign-in route.** The spec lists why sign-up, the verify routes and the disabled plugins stay unmapped.

## File structure

- Modify: `internal/webauth/authula.go` (the `WithRouteMappings` block and its comment).
- Create: `internal/webauth/authula_totp_signin_test.go` (`//go:build db_integration`, next to `authula_signout_test.go`; reuses `newMultiUserProvider` and `enrollUser`).
- Append: `docs/superpowers/verification/2026-12-03-totp-at-sign-in.md`.

### Task 1: The sign-in route runs Authula's TOTP check

**Files:** as above.

**Interfaces:**
- Consumes: `newMultiUserProvider(t, ctx) (*Provider, *IdentityLinker, *pgxpool.Pool)`, `enrollUser(t, ctx, provider, suffix) string` (`authula_multiuser_test.go`), and `provider.Handler()`.
- Produces: nothing new.

- [ ] **Step 1: Write the failing tests** in `authula_totp_signin_test.go`. Drive real HTTP through `provider.Handler()`, with the same CSRF/Origin request shape `authula_csrf_test.go` uses for `/email-password/sign-in`.
  - `TestAuthulaSignInAsksTOTPWhenEnrolled`:
    - A user signs in, enrolls TOTP through `/totp/enable` and confirms it through `/totp/verify` with a code computed from the returned `otpauth://` URI's secret.
    - A fresh password sign-in answers 200 with `totp_redirect: true`, sets a `totp_pending` cookie, and sets no `SessionCookieName` cookie.
    - `/totp/verify` with that pending cookie and a code for a later 30-second step answers 200 and sets the session cookie.
    - A wrong password for the same user answers 401 and sets no `totp_pending` cookie.
  - `TestAuthulaSignInWithoutTOTPGetsASession`: a user who never enrolled signs in and gets the session cookie directly, with no `totp_redirect`.
- [ ] **Step 2: Run them.** The first fails on the missing `totp_redirect`; the second passes. The second is the regression guard.
- [ ] **Step 3: Implement.** Add `{Paths: []string{"POST:/email-password/sign-in"}, Plugins: []string{totpplugin.HookIDTOTPIntercept.String()}}` to `WithRouteMappings`. Extend the block's comment with one line saying why: without it Authula never runs its sign-in check, as measured on 2026-12-02.
- [ ] **Step 4: Run** `go test -tags db_integration -race -count=1 -p 1 -run 'TestAuthulaSignIn|TestAuthulaSignOut|TestAuthulaMultiUser|TestAuthulaCSRF' ./internal/webauth/` → ok. Then `go vet ./internal/webauth/`.
- [ ] **Step 5: Commit**, with the title `fix(webauth): ask the authenticator code at sign-in when TOTP is enrolled`.
- [ ] **Step 6: Live.**
  - Push. Wait for CI to be green on the SHA. The operator applies the update.
  - On the VM, the test identity's password-only sign-in answers `totp_redirect: true` with no session cookie.
  - Its code at `/totp/verify` gives a session, and `/api/me` resolves its UUID.
  - The operator's own sign-in (`vm-login.sh`) still works without a code.
  - Write the verification file. Stop and evaluate.
