# Outlook sends over SMTP. Implementation plan (plan 2, Task 6b)

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** a personal Outlook account in Posta sends mail that arrives. Today every send through
Microsoft Graph from this account is accepted and then bounced (`550 5.7.501 … AS(130)`). One
consent, asked in Posta, gives the account SMTP sending, instant delivery and categories.

**Architecture:** all in the fork (`chetto1983/gofer`, branch `aura`).
- **Consent.** An Outlook account whose grant lacks `SMTP.Send` shows a "needs permission" note
  with a button, as Gmail's mail access does (`internal/views/gmail_mail_access.templ`). The button
  runs the existing reconnect (`POST /api/accounts/oauth2/authorize`, `flow_action=reconnect`)
  through device code with the pushed app that issued the grant (`provider_app`), not Gofer's own
  client.
- **Sending.** The per-user send (`UserProviderMail.Send`, `internal/mail/user_provider_mail.go`)
  sends an Outlook message over SMTP when the grant holds `SMTP.Send`. It uses the existing SMTP
  client and its XOAUTH2 (`internal/mail/smtp/client.go`, `internal/mail/oauth2sasl`) with a token
  for `https://outlook.office.com/SMTP.Send`, the way IMAP already gets its token
  (`GetMicrosoftIMAPTokenForAccount`, `internal/mailauth/tokens.go`).

**Tech Stack:** Go (the fork), templ, Docker Compose and GHCR for the pin in Aura.

**Spec:** [docs/superpowers/specs/2026-12-02-gofer-replaces-pim-design.md](../specs/2026-12-02-gofer-replaces-pim-design.md)
section 10, and plan 2's Task 6 with its measurements of 2026-12-12
([docs/superpowers/plans/2026-12-09-gofer-mail-inside-the-cockpit.md](2026-12-09-gofer-mail-inside-the-cockpit.md)).

## Global Constraints

- **Fork aligned first.** `git fetch upstream` and 0 commits behind before each task (CLAUDE.md).
- **SMTP endpoint:** `smtp-mail.outlook.com:587`, STARTTLS, XOAUTH2. The username is the
  account's address. The token scope is `https://outlook.office.com/SMTP.Send`.
- **Consent scopes, Graph names only.** Device code refuses mixed resources (AADSTS70011, upstream
  `14df54e3`). The consent asks for:
  - the grant's own Graph scopes;
  - `SMTP.Send` and `IMAP.AccessAsUser.All` under their Graph names;
  - `MailboxSettings.ReadWrite`;
  - `offline_access`.

  The SMTP and IMAP tokens are then each refreshed for `outlook.office.com`.
- **No second Sent copy.** Microsoft files the Sent copy of an SMTP send by itself (measured
  2026-12-12).
- **Never two sends.** A send falls back to Graph only when Microsoft refuses SMTP authentication,
  before `MAIL FROM`. A failure after `DATA` is ambiguous, never retried on another channel.
- **Tests:** only the touched packages, `go test -race -count=1 -run '<names>' ./<pkg>/`.
- **Writes on the real accounts:** only `[aura-misura]` messages between the operator's own
  addresses, deleted after.
- **No secrets in output:** tokens, refresh tokens and device codes are never printed.

## Review Focus

1. **A grant from before the consent** (no `SMTP.Send`): the send stays on Graph as today, and the
   note shows. It does not fail closed into a send that never leaves.
2. **A work account whose tenant disables SMTP AUTH** (`535 5.7.139`): it falls back to Graph,
   with no message data sent.
3. **A connection dropped after `DATA`:** the send is `SendAmbiguous`, as Graph's undefinitive
   answers are today, never resent.
4. **The reconnect consents with a different account** than the grant's: refused, as
   `saveGrant` refuses another identity today.
5. **A token refresh racing the send** (`ErrMailboxAuthorizationChanged`): retryable, no mail sent.

## Decisions taken while writing this plan

- **SMTP when the grant holds `SMTP.Send`, not when the account is personal.** The grant says what
  is allowed. A personal account cannot be told apart reliably, because the PIM's import records
  `microsoft365` on `common`. Cost if wrong: a work account that consents to `SMTP.Send` sends over
  SMTP; it falls back to Graph if its tenant refuses.
- **The pushed app, not Gofer's built-in client.** The 2026-12-12 SMTP send used the PIM's app,
  which is the pushed `outlook.com` app (public client, `consumers`). Gofer's built-in client was
  never measured for `SMTP.Send`.
- **Unmeasured:** whether a Graph-named `SMTP.Send` consent yields an `outlook.office.com` SMTP
  token. Upstream relies on the same shape for IMAP. Task 1's live run measures it before Task 2.

## File structure

- `internal/mailauth/`: an SMTP scope constant and `MicrosoftSMTPToken` on the per-user
  credentials, next to the IMAP token; a "has SMTP" check on the grant's scopes.
- `internal/handler/user_account_oauth.go` and `internal/mailauth/microsoft_device.go`: a
  reconnect's device code uses the grant's pushed app and the consent scopes above.
- `internal/views/`: an `outlook_mail_access.templ` note and button beside Gmail's.
- `internal/mail/user_provider_mail.go` (or a new `user_provider_smtp.go` if it passes 600 lines):
  the SMTP branch.

---

### Task 1: One consent, in Posta, with the grant's app

**Behaviour:** the operator's Outlook account shows "needs permission". One click opens
Microsoft's device sign-in for the grant's own app. After the consent, the grant holds `SMTP.Send`,
`IMAP.AccessAsUser.All` and `MailboxSettings.ReadWrite`, the note is gone, and mail, calendar and
contacts still read.

- [ ] **Step 1: Failing tests** (fork, `internal/mailauth`, `internal/handler`):
  - `TestOutlookGrantWithoutSMTPNeedsMailAccess`: a grant without `SMTP.Send` marks the account as
    needing mail access; one with it does not.
  - `TestOutlookReconnectUsesTheGrantsPushedApp`: a reconnect of an account whose grant has
    `provider_app = outlook.com` starts device code with that app's client and the `consumers`
    tenant.
  - `TestOutlookReconnectAsksTheConsentScopes`: the device request asks for exactly the Global
    Constraints' list, Graph names only.
  - `TestOutlookReconnectWithAnotherAccountIsRefused` (Review Focus 4).
- [ ] **Step 2: Implement until green.** Then gofmt, vet and the touched packages with `-race`.
- [ ] **Step 3: Commit, tag `v0.27.0-aura.3`, pin in Aura** (`compose.yaml` and the payload
  manifest), push, and update the VM with "Aggiorna subito".
- [ ] **Step 4: Live, with the operator:**
  - the operator clicks the button and consents (the agent never clicks a provider's consent);
  - the grant's `granted_scopes` hold the three new scopes (read without printing a token);
  - a refresh of an `outlook.office.com` SMTP token succeeds (this answers the plan's unmeasured
    decision);
  - Posta still reads the Outlook mail, calendars and contacts;
  - whether instant delivery (IMAP IDLE) starts by itself is recorded.

  Then write the verification section and stop for the operator.

### Task 2: The send goes over SMTP

**Behaviour:** a message written in Posta from the Outlook account reaches the operator's Gmail,
with no bounce, and one copy sits in Outlook's Sent.

- [ ] **Step 1: Failing tests** (fork, `internal/mail`), against a fake SMTP server:
  - `TestOutlookSendGoesOverSMTPWhenGranted`: STARTTLS, XOAUTH2 with the address and the SMTP
    token, then the MIME; `SendSuccess`; no Sent copy queued.
  - `TestOutlookSendStaysOnGraphWithoutSMTPGrant` (Review Focus 1).
  - `TestOutlookSendFallsBackToGraphWhenSMTPAuthIsRefused` (Review Focus 2): a `535` at AUTH, then
    the Graph request, with no `MAIL FROM` sent.
  - `TestOutlookSMTPDropAfterDataIsAmbiguous` (Review Focus 3).
  - `TestOutlookSMTPTokenRaceIsRetryable` (Review Focus 5).
- [ ] **Step 2: Implement until green.** gofmt, vet, `-race` on `internal/mail` and
  `internal/handler`.
- [ ] **Step 3: Commit, tag `v0.27.0-aura.4`, pin, push, update the VM.**
- [ ] **Step 4: Live:**
  - an `[aura-misura]` message from Posta's Outlook account to the operator's Gmail arrives in
    Gmail's inbox, with no bounce within 10 minutes;
  - Outlook's Sent holds exactly one copy;
  - a reply from Gmail comes back to Outlook;
  - every `[aura-misura]` message is then deleted for good, with the operator's yes.

  Then write the verification section and record the measurement in prd.md §13. Stop for the
  operator.
- [ ] **Step 5: Upstream.** Open a PR to `cristianadrielbraun/gofer` for the SMTP send and the
  consent, with the measurements. No AI attribution.

**Not in this plan:** Outlook categories through `MailboxSettings.ReadWrite` (the consent asks for
them, so the rules work of plan 3 can use them), and new Outlook accounts connected in Posta with
the pushed app.
