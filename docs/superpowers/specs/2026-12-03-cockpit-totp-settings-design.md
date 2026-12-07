# Two-step sign-in from the cockpit's settings (2026-12-03)

## Intent

Since `17ebe6bb2` (2026-12-03, live on the lab VM), Aura asks for the authenticator code at sign-in
from anyone who has enrolled TOTP. Nobody can enroll, though: the cockpit has no screen that calls
Authula's `/auth/totp/*` routes. The only way in is the API by hand.

The operator wants each person to be able to turn the second step on and off from the cockpit, on
their own (operator, 2026-12-03).

## Goals, non-goals, anti-goals

- **Goal:** a "Sicurezza" (Security) section in every identity's Settings. In it a person:
  - sees whether two-step sign-in is on;
  - turns it on: scans a QR code (or types the key), confirms with a first code, and saves the
    backup codes;
  - makes new backup codes;
  - turns it off.
- **Goal:** remove the dead `aura_totp_enrollment_required` marker. Provisioning writes it on every
  identity an admin creates (`cmd/aura/serve_onboarding.go` `EnforceFirstLogin`), but nothing reads
  it.
- **Non-goal: making it mandatory.** The operator chose optional. No first-login gate, no admin
  policy.
- **Non-goal: Authula's trusted devices.** The sign-in page already has its own checkbox for them.
- **Anti-goal: the key or the backup codes leaving the person's browser.** They must not reach
  Aura's logs, the agent, or any server other than Authula's own route that returns them once.
  Nothing re-shows them later.

## What exists (inventory, 2026-12-03)

**Authula v1.51.0 `plugins/totp` routes, all session-authenticated and CSRF-protected:**

| Route | What it does |
|---|---|
| `POST /totp/enable` | Returns `{totp_uri, backup_codes}` and sets a `totp_pending` cookie. Not enabled until verified. |
| `POST /totp/verify` | Takes `{code, trust_device}` with the pending cookie. Enables TOTP and issues a fresh session. |
| `POST /totp/disable` | Disables TOTP. It needs only the session: no password, no code. |
| `POST /totp/generate-backup-codes` | Returns a new set of backup codes. |
| `GET /totp/get-uri` | Returns the URI of an existing record. |

**What Authula lacks:** no HTTP route says whether TOTP is on. Its repository has `IsEnabled`.

**What the cockpit has:**
- the sign-in step (`web/src/routes/LoginPage.tsx`);
- the CSRF header plumbing for `/auth/*`;
- a Settings rail with per-identity sections (`web/src/settings/`);
- shadcn components in `web/src/components/ui`;
- i18n in English and Italian.

**What the cockpit lacks:** a QR library.

## LibreChat / Hermes

- **LibreChat** (`danny-avila/LibreChat`, commit `bb99552`):
  `client/src/components/Nav/SettingsTabs/Account/TwoFactorAuthentication.tsx` and
  `TwoFactorPhases/`.
  - The phases are setup → QR → verify → backup codes → done, and a disable phase when it is on.
  - The QR is `qrcode.react` (ISC).
  - The status comes from the user object (`user.twoFactorEnabled`).
  - Backup codes can be downloaded as a text file.
  - Its disable step keeps a token field it never sends.
  - **Aura takes:** the phase sequence, the QR library, status on the user object, and the text-file
    download.
- **Hermes Agent** (commit `208a7834`): no web sign-in with a second factor, so nothing to take.

## Approaches considered

1. **A Settings section over Authula's own routes, with status from `/api/me` (chosen).**
   - The browser calls `/auth/totp/*` directly, as `LoginPage.tsx` already does.
   - Aura adds one boolean, `totp_enabled`, to `GET /api/me`.
   - The key and the codes go from Authula to the browser and nowhere else.
2. **Aura endpoints that wrap Authula's use cases** (`/api/security/totp/*`). This would add a second
   API for the same thing and route the secret through Aura's handlers. It was left out because the
   routes already exist and are already mounted.
3. **A CLI command** (`aura identity totp enable`). The key would end up in a terminal, the
   operator's machine is not where people sign in, and it does nothing for the other identities.

## The design

- **Status.** `GET /api/me` gains `totp_enabled: bool` for the signed-in identity, read through
  Authula. Before writing any SQL against the `authula` schema, the builder enumerates Authula's
  public Go surface (the plugin's `API`/`UseCases` and the repository). If no public path reads
  `IsEnabled`, it stops and asks.
- **The section.** "Sicurezza" in the Settings rail is visible to every identity, not only admins.
  - **When off:** one button, "Attiva la verifica in due passaggi".
  - **Activation:** it calls `/totp/enable`, then shows:
    - the QR code of `totp_uri`;
    - the key as text with a copy button, for apps that cannot scan;
    - the 10 backup codes, with copy and download as a `.txt` file;
    - a 6-digit code field. A correct code calls `/totp/verify` with `trust_device: false`, and the
      section shows "attiva".
  - **When on:** a status line, "Rigenera codici di backup" (shows the new set once, with the same
    copy and download), and "Disattiva", behind a confirm dialog that calls `/totp/disable`.
  - **Leaving mid-activation:** TOTP stays off, because Authula enables it only at verify. The next
    "Attiva" starts over.
- **The secret stays in the browser.** The key and the codes live only in the component's state.
  They are never written to local storage or the URL, never logged, never sent to Aura's own API,
  and they are gone when the section is left.
- **The dead marker.** `EnforceFirstLogin` stops writing `aura_totp_enrollment_required`. The
  sibling marker `aura_must_change_password` is enforced instead: see the addendum below.

## Calls made here (the operator can overturn them)

- **Disabling needs only the session,** as in Authula and in LibreChat in practice.
  - **Threat:** someone holding a live session turns the second step off.
  - **What contains it:** that session already has full access to the account. And a later sign-in
    from elsewhere still needs the password.
  - **So:** there is no extra code check, which Authula does not offer anyway.
- **`qrcode.react` is a new dependency.** It is ISC, it is what LibreChat uses, and the cockpit has no
  QR code today.
- **The verify step issues a fresh session.** The cockpit keeps working on whichever cookie the
  browser holds. The live run checks that the page does not sign the person out.

## Addendum: the admin-set password must be changed at first sign-in (operator, 2026-12-03)

The operator decided that `aura_must_change_password` is enforced, not removed ("da mettere").
Today `EnforceFirstLogin` writes it on every identity an admin creates. Nothing reads it, so a person
keeps the password the admin chose for as long as they like.

**Threat before defence.**
- **What it protects:** an identity whose initial password the admin knows, and which may have
  travelled by chat or on paper.
- **From whom:** anyone who saw that password, the admin included.
- **What already contains it:** nothing. The password works until someone changes it, and nothing
  asks anyone to.

**What exists.**
- Authula's `/email-password/change-password` takes an emailed reset token. Aura sends no mail, so
  that route cannot serve here.
- Aura already sets passwords through Authula's own services in
  `cmd/aura/serve_password_reset.go` `authulaPasswordResetter.SetPassword`:
  - argon2id through `PasswordService.Hash`;
  - it refuses the same password;
  - it deletes every session before it writes the account.

**The design.**
- **Marker read.** The marker is read from the Authula user's `Metadata`.
- **`GET /api/me`** gains `password_change_required: bool`.
- **The gate.** While the marker is true, Aura refuses every authenticated route with 403
  `{"error":"password_change_required"}`. That covers the `/api/*` routes, the agent and the MCP
  authorize step. Three routes stay open:
  - `GET /api/me`;
  - the new change route;
  - Authula's own `/auth/*`, so sign-out still works.
  - The check sits where `RequireAuth` already resolves the session, and fails closed: if the
    marker cannot be read, the request is refused.
- **The change route.** `POST /api/me/password` takes `{current_password, new_password}`. It:
  - verifies the current password with `PasswordService.Verify`;
  - sets the new one through the same `SetPassword` path the reset uses;
  - clears the marker.
- **Order of writes.** The marker is cleared only after the account write succeeds. `SetPassword`
  deletes every session, so the person signs in again with the new password. The screen says so
  before it sends them to the sign-in page.
- **The forced screen.** While `password_change_required` is true, the cockpit shows one screen
  in place of everything else: the current password, the new one twice, and a submit button.
- **Settings.** The same change form lives in the "Sicurezza" section for anyone who simply wants a
  new password.
- **A completed reset also clears the marker.** A completed password reset
  (`/api/auth/password-reset/complete`) is a change the person made themselves.
- **Existing identities.** Any identity that already carries the marker, among them the plan's
  temporary test identity, meets the screen at its next sign-in. The operator's identity is checked
  on the VM before the update goes out. If the operator's identity carries the marker, the operator
  is told before the update.

**What it does not cover.** Telegram and the mini app authenticate by their link, not by the
password, so they are outside this gate. This is noted in the verification file.

## Acceptance

- **Unit:** `/api/me` reports `totp_enabled` true and false from Authula's state.
- **Component tests** for the section: off → activation → code accepted → on; a wrong code shows an
  error and stays off; disable after confirmation; regenerate shows new codes.
- **Live on the lab VM, through the cockpit:**
  - The test identity turns TOTP off, then on again from the section, scanning nothing: Claude
    computes the code from the key on the VM.
  - It signs out and back in with the code.
  - It regenerates its codes and signs in with one backup code.
  - The operator's own section shows "off", and the operator confirms the screen.
- **Password change:**
  - **Integration:** a marked identity gets 403 `password_change_required` on an API route and 200 on
    `/api/me`.
  - **Integration:** `POST /api/me/password` with a wrong current password gets 400 and leaves the
    marker set.
  - **Integration:** with the right current password the route succeeds, the old password stops
    working, the new one signs in, and the marker is gone.
  - **Live:** the test identity is forced to the screen, changes its password, and signs in again
    with the new one.
