# The authenticator code is asked at sign-in: live run on the lab VM (2026-12-03)

Plan: [2026-12-03-totp-at-sign-in.md](../plans/2026-12-03-totp-at-sign-in.md).
Spec: [2026-12-03-totp-at-sign-in-design.md](../specs/2026-12-03-totp-at-sign-in-design.md).

## Build under test

- **Before:** Aura `e1336cedb`, the build the VM was running.
- **After:** Aura `17736f355`, which carries `17ebe6bb2`, applied by the VM's updater on the
  operator's click.
- **The fix:** `POST:/email-password/sign-in` mapped to Authula's own `totp.intercept` hook in
  `internal/webauth/authula.go`. No other change.

## How it ran

- **TOTP identity:** the plan-scoped temporary test identity, which enrolled TOTP on 2026-12-02.
  - Its sign-in and code ran on the VM, as root, from a script that reads its secrets file and
    prints only statuses and booleans.
  - Codes were computed from its enrolled secret, each for a step later than the last one used.
- **Operator:** signed in with the repo's auth helper (`vm-login.sh`). Their account has no TOTP
  enrolled.

| Measurement | Before (`e1336cedb`) | After (`17736f355`) |
|---|---|---|
| Test identity, password only: `POST /auth/email-password/sign-in` | 200, session cookie set, no `totp_redirect` | 200, `totp_redirect: true`, `totp_pending` cookie, **no session cookie** |
| `GET /api/me` with what the password-only sign-in returned | 200 | 401 |
| `POST /auth/totp/verify` with the pending cookie and a valid code | not reached | 200, session cookie set |
| `GET /api/me` after the code | not reached | 200, the test identity's UUID |
| Operator, no TOTP, fresh sign-in | 200, session | 200, session directly; `/api/me` resolves the operator |

## Tests and coverage

- **Tests:** `TestAuthulaSignInAsksTOTPWhenEnrolled` and `TestAuthulaSignInWithoutTOTPGetsASession`.
  Both are `db_integration` and run real HTTP through `provider.Handler()`. The first failed before
  the mapping, on the missing `totp_redirect`. The CSRF, sign-out and multi-user tests stayed green.
- **Coverage:** `internal/webauth` was 252/434 before and 252/434 after, measured by
  `scripts/coverage_docker.sh` on the disposable `aura_cov` database. The baseline did not move. The
  owned-source aggregate was 88.7%.
- **To reach 85%:** the package needs 369 covered statements, 117 more. All ten functions with the
  most uncovered statements are in the MCP OAuth server (`mcp_oauth_handlers.go`,
  `mcp_oauth_server.go`).

## What this does not prove

- **A trusted-device cookie.** The run sent `trust_device: false`, so Authula's pass-through for a
  trusted device was not exercised.
- **A backup code completing a sign-in.** Only the TOTP code was used.
- **Sessions are never reaped.** `MaxSessionsPerUser: 5` is inert, because Authula's session cleanup
  runs only with `AutoCleanup`, and Aura does not set it. Each TOTP sign-in therefore leaves one
  unusable session row, which is never deleted, like every expired session. This was found in review
  and predates the fix; nothing here measured it live.
- **Other identities.** Only the test identity has TOTP enrolled on the VM.
