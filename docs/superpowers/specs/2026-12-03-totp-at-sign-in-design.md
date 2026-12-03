# The authenticator code is asked at sign-in (2026-12-03)

## The measurement

On 2026-12-02, on the lab VM, a temporary test identity enrolled TOTP. Both `POST /auth/totp/enable`
and `POST /auth/totp/verify` answered 200, and Authula's `totp` table shows it enabled. The identity
then signed in twice with its password alone (`POST /auth/email-password/sign-in`). Both times the
answer was 200, with a session cookie and no `totp_redirect`. The authenticator code was never asked.

**Cause, read in the source of the pinned Authula, v1.51.0:**
- `plugins/totp/hooks.go` registers its sign-in check as a hook with `PluginID: "totp.intercept"`.
- `router.go` `runHooks` skips any hook whose plugin ID is not in the route's `plugins` metadata.
- Aura fills that metadata in `internal/webauth/authula.go` `WithRouteMappings`, and maps
  `POST:/email-password/sign-in` only to `csrf.protect`. The same filter is already in v1.43.0, so the
  check never ran on any Aura build.
- `docs/cockpit-overhaul/05-authula-auth-SPEC.md` §4.1 step 3 assumed the hook would run. That was
  never measured.

**What the measurement does not prove:**
- That any identity other than the test one is affected today. The operator's account has no TOTP
  enrolled.
- That a trusted-device cookie is honoured. No run used one.

## Threat before defence

- **What it protects:** an account whose password has leaked. The cockpit is reachable from outside
  through the remote-access tunnel.
- **From whom:** anyone who has the password but not the authenticator.
- **What already contains it:** nothing. Before this fix, a person who enrolled TOTP believes the
  second factor protects them, and it does not.

## Decision

Map `POST:/email-password/sign-in` to Authula's `totp.intercept` hook in the same
`WithRouteMappings` block, using the plugin's exported `totpplugin.HookIDTOTPIntercept`. Nothing else
changes:
- **The cockpit:** `LoginPage.tsx` already handles `totp_redirect`, the code step and the backup
  code.
- **The test drivers:** `scripts/musr_live_run.sh`, `web/e2e/auth.ts` and `cmd/aura`'s smoke test
  already follow the redirect when it comes.

**Routes left unmapped, on purpose:**
- **`/email-password/sign-up`:** sign-up is disabled (`DisableSignUp: true`), and a new user cannot
  have TOTP.
- **`/totp/verify` and `/totp/verify-backup-code`:** the hook skips them itself, since they complete
  the check.
- **oauth2, magic-link and admin impersonation:** these plugins are not enabled.

## LibreChat / Hermes

- **LibreChat** (`danny-avila/LibreChat`, commit `bb99552`, read 2026-12-03),
  `api/server/controllers/auth/LoginController.js` and its spec. A user with 2FA gets
  `{twoFAPending: true, tempToken}` from the login, and no session. The session is issued only by the
  verify step (`TwoFactorAuthController.js`). This is the same model as Authula's intercept: the
  password step never issues a session to a 2FA user. Aura takes it as it is, through the hook
  Authula already ships.
- **Hermes Agent** (`NousResearch/hermes-agent`, commit `208a7834`) has no web sign-in with a second
  factor. Its TOTP mentions are vault backends. There is nothing to take.

## Acceptance

- **Test 1, a TOTP-enrolled user:** a `db_integration` test in `internal/webauth` signs in with the
  right password. It gets 200 with `totp_redirect: true`, a `totp_pending` cookie and no session
  cookie. The same flow then verifies a correct code at `/totp/verify` and gets a session.
- **Test 2, a user without TOTP:** the same sign-in still gets a session cookie directly.
- **Live, on the lab VM:**
  - The test identity's password-only sign-in answers with `totp_redirect: true` and no session.
  - Its code completes the sign-in.
  - The operator's own sign-in, which has no TOTP, is unchanged.
