# The mail inside the cockpit: live runs on the lab VM

Plan: [2026-12-09-gofer-mail-inside-the-cockpit.md](../plans/2026-12-09-gofer-mail-inside-the-cockpit.md).
Spec: [2026-12-02-gofer-replaces-pim-design.md](../specs/2026-12-02-gofer-replaces-pim-design.md), section 10.

One section per task, newest last.

## Task 1: Gofer under `/MailClient` (2026-12-10)

### Build under test

- **Gofer:** `ghcr.io/chetto1983/gofer:0.25.0-aura.7@sha256:af5babac…c87d`, fork commit `3895b243`.
  - The fork serves its web client under the path of `GOFER_BASE_URL`.
  - It merges upstream `master` `9fa36970`: the admin console's Jobs and Configuration pages, service accounts, and the bearer admin API.
  - The fork's shared-mailbox migration was renumbered to 163, because upstream took 162.
- **Aura:**
  - `0748d9910`: the pin, plus `GOFER_BASE_URL=http://127.0.0.1:8097/MailClient`;
  - `b121bf29a`: the payload manifest.

  The VM's updater applied the update on the operator's click at 09:20:41Z.
- **Before the update:** the Gofer data volume was copied to `/var/backups/aura-gofer/` on the VM, as a hot copy with its WAL. The upgrade is one-way, because aura.6 refuses a database at 163.

### How it ran

- **Identity:** the operator's own, driven through the API (`/agent/run`, `/api/approvals`).
- **Mailbox:** the GreenMail test mailbox `aura-misura@aura-misura.test`. Its container had been removed after the previous plan, so it was recreated with the same name and user.
- **`mail`:** enabled at 09:22:15Z for the run, and disabled again at the end.
- **Gofer's administrator:** the lab's separate Gofer administrator signed in at the loopback admin door, under `/MailClient`, from a script on the VM. The script reads its credentials there and never prints them.

### Measurements

| Measurement | Result |
|---|---|
| Schema upgrade at start | Gofer's log: `upgrading /data/gofer.db from schema version 162/1 to 163/1`, and the same for the operator's user database, `162/3 to 163/3`. Then `listening on [::]:8090`, healthy. |
| The addresses, by curl on the VM | `/MailClient` gives 308 to `/MailClient/`. `/MailClient/` gives 303 to the sign-in page. `/healthz` gives 200. `/mcp` without a token gives 401. `/` gives 404, so nothing answers at the root but the exempt paths. |
| Aura's MCP mount | `mcp live mounted server=mail tools=65` at the recipe URL `http://aura-gofer:8090/mcp`, which is unchanged. |
| Agent, turn 1 ("leggi l'ultima mail…") | The agent called `sync_accounts` and `list_accounts`. Both answered: no account was connected, so the MCP path works and the operator's Gofer store was empty. |
| Agent, turn 2 (add the GreenMail mailbox) | Card approved. `add_account` was refused by Gofer: "plaintext connections require an admin-approved server exception". The plan-1 exceptions no longer existed, because upstream had moved them into the Default policy (schema 160). |
| Admin door under `/MailClient` | Every step ended under `/MailClient`:<br>• sign-in: `POST /MailClient/admin/login` gave 303 to `/MailClient/login/mfa`, and TOTP gave 303 to `/MailClient/admin`;<br>• the policy: `/MailClient/admin/policies/default` rendered with 59 links under `/MailClient/` and 0 left at the root;<br>• the exceptions: four `POST …/settings/mail.private_servers` and `…/mail.unencrypted_servers` (IMAP 3143, SMTP 3025) each gave 303 back under the path, with a success flash read from the rewritten cookie;<br>• logout: gave 303 to `/MailClient/admin/login`. |
| Agent, turn 3 (retry) | Card approved. `add_account` answered with the account in the operator's store. `sync_accounts` started. `list_messages` and `read_message "12"` returned the subject `[aura-misura] base path check` and the body with the code `T1-092422`. |
| Browser, `http://127.0.0.1:8097/MailClient/` through an SSH tunnel | Gofer's sign-in page rendered in Italian. All 19 requests were under `/MailClient/`, with no console error:<br>• `/MailClient/` gave 303 to `/MailClient/login`;<br>• `basepath.js`, CSS, JS, i18n, logo, manifest and the floating-ui modules all came from `/MailClient/assets/…`. |
| Browser through a tunnel on port 18097 | Refused: "L'host della richiesta non è attendibile". The trusted-host check accepts only the base URL's own host and port. |

**Approval cards Claude approved** (operator's rule for E2E test cards, 2026-11-30): two `mail__add_account` cards, both "Approve once", in the run's own conversation `01a25f44-a0aa-7c16-9680-f8b7f2180781`. The first was refused by Gofer, and the second added the mailbox.

**Cleanup:**
- both `[aura-misura] base path check` mails were deleted from GreenMail's INBOX, which then held 0 messages;
- `mail` was disabled again.

These stay in place for the next tasks:
- the GreenMail container;
- the account in the operator's Gofer store;
- the four policy exceptions.

### Findings

- **The model typed numbers and booleans as strings** (`limit: "5"`, `by_message: "true"`). Gofer's schema refused them twice, and the third call left them out. This is the model's slip, not the base path, and Gofer's refusal is correct.
- **Reasoning leaked into the reply.** The reply began with a stray English sentence, "Latest is id 12 (10:24:22).", before the Italian answer. This is model-side and has nothing to do with this plan; it is recorded only.
- **The first run was cancelled by the update.** It started while the updater was still restarting the stack (Aura was restarted again about two minutes after the click). The run ended `canceled` 44 ms in, and GreenMail lost its first test mail at its restart. The runs above all started after the stack settled.

### What this does not prove

- **The cockpit origin.** Gofer was reached only at the loopback admin door. Caddy, the edge sign-in and the cockpit's iframe are Tasks 2 and 3. Task 3's escape crawl covers the rest of the shim's sinks.
- **Pages behind the user sign-in.** The browser check covered the sign-in page only. Mail, settings and the compose window under the path are exercised in Task 3, through the cockpit.
- **The admin console's other upstream pages.** Jobs, Configuration and service accounts are covered by the fork's tests under `/MailClient`, not by this run.
- **Upgrades of other appliances.** The 162 → 163 upgrade ran on one central database and one user database, the VM's.

## Task 2: the cockpit's person signed in through Caddy (2026-12-10)

### Build under test

- **Gofer:** `ghcr.io/chetto1983/gofer:0.25.0-aura.8@sha256:cb471b6c…0140`, fork commit `fdec0acf`.
  - Edge mode: `GOFER_EDGE_IDENTITY_HEADER=X-Aura-Identity`, with audience `http://aura-gofer:8090/MailClient/edge`.
  - `GOFER_BASE_URL=https://localhost/MailClient`. The public origin is taken from each request's `Host`.
- **Aura:**
  - `868aee3a0` and `9c4184310`: `GET /api/mail/edge-identity`, plus the `forward_auth` route in both Caddyfiles;
  - `1cc8474e6`: the pin;
  - `1724d7947` and `87279b2cf`: the payload manifests;
  - `be43b7028`: the coverage baseline.

  The VM ran `71e356ef2`, which also carries a peer session's ArcadeDB commit. The operator clicked the update, and the updater reported "the appliance is healthy" at 13:10:42 local time.

### How it ran

- **Identity:** the operator's own.
  - Scripted checks used separate cockpit sessions, signed in through the Authula API from WSL against the VM's LAN address, so signing them out did not touch the operator's browser.
  - Browser checks ran in the operator's Chrome through the tunnel hostname, which sits behind Cloudflare Access. The operator passed Access themselves.
- **Mailbox:** the GreenMail account the agent added in Task 1, which was still in the operator's Gofer store. Gofer's sign-in by edge found the same Gofer user the MCP path had created, because the subject is the same.
- **Test mail:** three `[aura-misura]` messages put into GreenMail by SMTP, then deleted.
- **`mail`:** stayed disabled. No agent turn ran, and no approval card was raised.

### Measurements

| Step | Result |
|---|---|
| 1. `/MailClient/` with the cockpit cookie, LAN address | 200 with no redirect: the `Gofer - Mail` page, with the inbox. A `gofer_session` was issued with `Path=/MailClient; HttpOnly; Secure; SameSite=Lax`, and there was no Gofer sign-in step. |
| 2. The same through the tunnel hostname, in Chrome | The Italian `Gofer - Posta` page, with the GreenMail account in the sidebar and no Gofer password. Sync and opening a message worked. The event stream `/MailClient/api/events` stayed open (pending). |
| 3. Save a setting from each address | `PATCH /MailClient/api/settings/ui`, rewriting an existing key with its own value, returned 200 `{"ok":true}` from the LAN address (curl) and from the tunnel (the page's own `fetch`). |
| 4. Forged `X-Aura-Identity` and no cookie | `GET /MailClient/` returned 401 `unauthorized`. `/MailClient/api/events` with a forged header returned 401. |
| 5. Sign out, then reload | The Authula sign-out returned 200. Afterwards:<br>• `GET /MailClient/inbox` (HTML) returned 302 to `/login?next=%2FMailClient%2Finbox`;<br>• `/MailClient/api/events` returned 401;<br>• `/api/me` returned 401. |
| 5b. An event stream open across the sign-out | Measured 2026-12-11 on a fresh session. `/MailClient/api/events` opened at 13:15:21 and the sign-out came 3 s later. The stream kept delivering until 13:30:21, then ended cleanly (curl: 200, 899.3 s), with no client timeout (the client's limit was 1500 s). That is 900 s after it opened: the 15-minute life of the assertion minted at sign-in. Its reconnect then meets the 401 above. An open stream therefore outlives a sign-out by at most one assertion's life, as fix round 1 accepted. |
| 6. Gofer's Security page | `GET /MailClient/settings/security` returned 200, `Gofer - Security settings`, with no password or re-authentication prompt. |
| 7. `forward_auth` cost, 200 requests each, from WSL over the LAN, each a new TLS connection | • `/api/mail/edge-identity` (the call Caddy makes): all 204, p50 12.7 ms, p95 15.8 ms;<br>• `/MailClient/api/settings/ui` (through `forward_auth` and Gofer): all 200, p50 18.5 ms, p95 25.8 ms;<br>• `/api/me` (Aura, no `forward_auth`): p50 18.4 ms, p95 31.8 ms.<br>Each run had one outlier of about 1 s, its first request. |
| Mail body and an inline image, in Chrome through the tunnel | An HTML message with an inline `cid:` PNG and an attachment rendered: the body text, the blue image and the attachment card. |
| The signed image link, by curl with no cookie | `GET /MailClient/api/message-file/inline/<id>/<cid>?<signed>` returned 200 `image/png`. On the same path:<br>• `POST` returned 401;<br>• a tampered signature returned 404;<br>• `/MailClient/api/message-file/../settings/ui`, sent as is, returned 401. |
| The loopback admin door (`http://127.0.0.1:8097/MailClient`, from a script on the VM) | Admin sign-in, TOTP, `/MailClient/admin/overview` 200, and logout all worked under edge mode. |

### Findings

- **The admin door's cookies are marked `Secure` over http.** All four Gofer cookies (`gofer_session`, `gofer_pre_auth`, `gofer_passkey_login`, `gofer_auth_return_to`) carry `Secure`, because the base URL is now https. The scripted client does not enforce `Secure`. Browsers treat `127.0.0.1` and `localhost` as trustworthy origins and accept such cookies over http, but no browser was used at the admin door in this run.
- **The PWA manifest is stopped by Cloudflare Access.** On the tunnel, `manifest.webmanifest` is fetched without credentials, gets Access's 302, and fails CORS. It is a console error only; the page works. It is specific to Access, and adding `crossorigin="use-credentials"` to the manifest link would fix it.
- **A test-message slip, not Gofer.** The first test mail's image was built with Python's `add_related(..., filename=…)`, which marks the part `Content-Disposition: attachment`. Gofer correctly left its `cid:` unresolved. With `disposition="inline"` the image rendered.
- **The Aura session's slide.** No `Set-Cookie` came back on `/api/me`, `/api/mail/edge-identity`, or a `forward_auth`-guarded request. So in this sample Caddy had no cookie to drop.

**Cleanup:**
- the three `[aura-misura] gofer-t2 …` mails were deleted from GreenMail's INBOX, which then held 0 messages;
- the scripted cockpit sessions were signed out. The ones not signed out during the run already answered 401 on `/api/me` the next day;
- the admin door session was logged out.

The rewritten UI setting kept its own value.

### What this does not prove

- **The SPA's return to `/MailClient/` after signing in.** `next` came back as `/MailClient/inbox` in the redirect. But nobody signed in through the cockpit's login page in a browser to watch the full navigation back.
- **Two people in one browser.** Rebinding a session to another subject, and the revocation of the previous one, are covered by the fork's tests, not by this run. The lab has one human identity.
- **The MFA-required Gofer user.** Gofer opens no session when a policy or the person's own second factor requires more than one step. No such user was set up on the VM.
- **The session slide.** Whether Authula extends a session server-side on `forward_auth` calls was not measured.
- **The `Secure` admin-door cookies in a real browser.** See Findings.
- **Latency on other links.** The numbers were measured on the lab LAN. They include TLS setup per request, and they are not a gate.

## Task 3: "Posta" in the cockpit (2026-12-11)

### Build under test

- **Gofer:** `ghcr.io/chetto1983/gofer:0.25.0-aura.9@sha256:f5ee79fd…025ef`, fork tag `v0.25.0-aura.9` at `78a22dc6`. It carries Task 3's fork commits `ab67c279`..`46cad3c4` and fix round 1's `aa27fc3d` and `78a22dc6`.
- **Aura:**
  - `11a04f757`: the Posta surface, the escape-crawl spec and the rebuilt `internal/webui/dist`;
  - `5b83ec105`: the pin;
  - `6284914f4`: the payload manifest.

  The operator clicked the update, and the VM came back on `6284914f4` with `aura-gofer` healthy and the updater state `current`.

### How it ran

- **Identity:** the operator's own, in their Chrome. They opened the cockpit both at the LAN address and at the tunnel hostname (behind Cloudflare Access, which they passed themselves).
- **Mailboxes:** GreenMail only. The account from Task 1 was already in the operator's Gofer store. A second GreenMail user was added in step 2. The operator typed its password in the wizard, as the agent does not type passwords into forms on these hosts.
- **Test mail:** `[aura-misura] gofer-t3 …` messages put into GreenMail by SMTP.
- **`mail`:** stayed disabled. No agent turn ran, and no approval card was raised.
- **The escape crawl ran by hand, not as `web/e2e/mailclient-escapes.spec.ts`.** The spec signs in with a password, which nobody types for a script on these hosts. The crawl was driven in the operator's Chrome instead. Each step read the frame's `performance` resource and navigation entries and the page's network log.

### Measurements

| Step | Result |
|---|---|
| 1. Posta shows the inbox, LAN address | The Posta tab opened Gofer's inbox in the frame, with the GreenMail account in the sidebar. There was no Gofer sign-in. |
| 1. The same through the tunnel | The inbox, with both accounts once step 2 had run. A "Nessuna email" empty state once showed above a message card. It was gone after a reload. |
| 2. Add a GreenMail IMAP account from Gofer's wizard in the frame | IMAP 3143 and SMTP 3025 with no encryption (Gofer's admin exception for this host was already approved). Gofer said "Account aggiunto, sincronizzazione iniziale partita", and the `[aura-misura] gofer-t3 seconda casella` mail sent to the new user appeared in its inbox. |
| 3. Reply to an `[aura-misura]` mail with an inline image | The compose window quoted the blue inline PNG. The reply arrived at a third GreenMail user as `multipart/related`, with an HTML `<img src="cid:…">` and an `image/png` inline part carrying the matching `Content-ID`. |
| 4. Escape crawl, LAN address: inbox, message, search, settings | 100 requests from the frame, all under `/MailClient/`. `frame.fetch('/api/conversations')` went to `/MailClient/api/conversations` (Gofer's 404). The network log had no cockpit `/api/conversations` request. The only requests outside `/MailClient/` were the cockpit's own pollers (`/readyz`, `/healthz`, `/api/approvals`, `/api/system/update`). |
| 4. Escape crawl, tunnel: inbox, message, forward, discard | 107 entries from the frame. One was outside `/MailClient/`: `/cdn-cgi/scripts/…/cloudflare-static/email-decode.min.js`. Cloudflare's Email Address Obfuscation injects it into Gofer's HTML, and Gofer's code does not request it (see Findings). After the decoder ran, no `__cf_email__` element was left. |

### Findings

- **Cloudflare rewrites the mail client's HTML.** On the tunnel, the zone's Email Address Obfuscation replaces addresses in Gofer's pages with `__cf_email__` spans and adds its decoder script. The script is served from the same origin, so it runs as cockpit code. Turning the feature off for the zone, or a Configuration Rule for `/MailClient/*`, removes it. That setting belongs to the operator.
- **The sent copy failed on GreenMail.** GreenMail users have no Sent folder. After the reply was sent, Gofer's background operation "Copia in Inviata" failed with "This account has no Sent folder.". That error is English in the Italian UI. The account showed a red "!", and the page polled `/MailClient/api/outgoing-sends/<id>` about every 10 s.
  - A `Sent` folder was created by IMAP. "Riprova ora" still failed until Gofer's sync had listed the new folder.
  - The "Crea una cartella Inviata" link in Folder roles showed nothing, no folder and no toast, when a `Sent` folder already existed.
  - Once the folder was listed, "Riprova ora" emptied the queue.
- **A test-message slip, not Gofer.** The first `T3` mail reused Task 2's generator, whose PNG is fully transparent, so its image looked missing. The second mail used a visible PNG and rendered.

**Cleanup:**
- **GreenMail:** the `[aura-misura] gofer-t3 …` mails (two in the first inbox, one in the second, the reply at the third user, and the sent copy in `Sent`) were deleted by IMAP, and every folder then held 0 messages.
- **Gofer:** the second account was deleted from Settings → Account, which removes only Gofer's local copy. No draft was left: the account has no Drafts folder, and the composes were discarded. The background operations queue was empty.
- **Chrome:** the agent's tabs were closed.

### What this does not prove

- **The Playwright spec.** `mailclient-escapes.spec.ts` was never executed. Its checks were done by hand, as above.
- **Mobile.** The tab bar's horizontal scroll and the frame on a phone were not tried on the VM.
- **Gmail and Outlook.** Only GreenMail over plain IMAP. Real providers are Tasks 4 and 5.
- **The admin door's `Secure` cookies in a browser.** Task 2's open point was not exercised in this run.
- **Folder-role detection.** Only the missing-Sent case on GreenMail was seen. A server that advertises SPECIAL-USE folders was not used.

## Task 4: the PIM's accounts appear in Posta (2026-12-11)

### Build under test

- **Gofer:** fork tag `v0.25.0-aura.10` at `cb16de33` for the first run, then `v0.25.0-aura.11` at `1fe07b13` (`ghcr.io/chetto1983/gofer:0.25.0-aura.11@sha256:bf552f1f…553e`) after fix round 1. aura.11 adds `b9763469` and `1fe07b13`: an imported Gmail account reads its calendars.
- **PIM:** `ghcr.io/chetto1983/aura-pim-mcp:b6d1db6c…`, whose GoferImport service pushes its accounts at start and every hour.
- **Aura:**
  - first run on `a7ee58b2e`: `e513913d0` (admin secret, Caddy 404), `8d8c5bcf3` (provider apps pushed to Gofer), pins `bb059a7b8` and `a7ee58b2e`;
  - second run on `e44671a6a`: pin `c4e96101a` and manifest `e44671a6a`.

  Both updates were applied from the cockpit's update dialog, with the operator's go-ahead, and the updater reported "the appliance is healthy" each time.

### How it ran

- **Identity:** the operator's own, in their Chrome at the LAN address. The operator did nothing but open Posta: no sign-in to Gofer, no account added, no consent.
- **Accounts:** the PIM's own, real ones: one IMAP mailbox at a hosted provider, one Google account (mail, calendar and contacts), one Microsoft 365 account. Every action on them was a read. Nothing was sent, moved or deleted.
- **Probes:** the PIM's and Gofer's container logs, with addresses masked, and a read-only copy of Gofer's SQLite store, deleted right after.

### Measurements

| Check | Result |
|---|---|
| 1. The PIM's accounts are in Gofer under the operator's identity | The IMAP account and the Gmail account appeared in the operator's Gofer store (provider `imap` and `gmail`), created by the import. The import ledger holds one row per PIM source for the operator's subject. |
| 2. The IMAP account reads its newest message | Its inbox listed 2 messages, and the newest one, an earlier `[aura-misura]` test, opened with its body. |
| 3. Google calendar and contacts | Contacts: 4884 in the account's "Google Contacts" book. Calendar, first run (aura.10): **failed**. The Calendar view said "Nessun account di calendario ancora configurato". Calendar, after fix round 1 (aura.11): the account is listed as a Google account with its primary calendar selected, 2 other calendars listed unselected, the month's events shown, and "Ultima sincronizzazione" set. |
| 4. Gmail's mail | **Better than planned.** The plan expected no mail until a consent for the `https://mail.google.com/` scope. The mail syncs anyway: Gofer reads Gmail through the Gmail API (`internal/mail/user_gmail_poll.go`) with the PIM's `gmail.modify` grant. 83 messages were in the unified inbox, and an HTML message opened with its remote content blocked. |
| 5. Microsoft 365 | The import answers 422 `provider-not-importable`, as ruled for Task 6. The PIM logs it and retries every hour. |
| 6. A PIM restart changes nothing | After a restart, IMAP and Gmail answered 200 `already-imported` with the same account ids. No account was duplicated. |
| 7. No secret in the PIM's log | 40 lines. None of the 3 secret values in the PIM's config, nor Gofer's admin secret, appear, and there is no bearer header. |
| 8. `/MailClient/instance/` from the browser | 404 for `/MailClient/instance/provider-apps` and `/MailClient/instance/import/<uuid>`, both from the operator's signed-in browser and through Caddy on the host. |

### Findings

- **The first import of Gmail hit 409 `provider-app-missing`.** The PIM had started before Aura pushed the Google provider app to Gofer. A PIM restart imported it (201). Without the restart, the PIM would have retried an hour later.
- **The imported Gmail account had no calendars (fixed in aura.11).** Gofer counts an account in the Calendar view only when one of its calendars is selected, and calendars exist only after a discovery. Gofer's own Gmail connect runs that discovery, and the import did not. aura.11 runs it after every Gmail import, in the owner's own store. It also heals an account imported earlier with no calendar rows at the next `already-imported` push. A deleted account is never touched.
- **An update applied in between was not this one.** The operator first saw no calendar on `fbc3080a0`, a peer's commit, which still pinned aura.10. The calendar appeared once `e44671a6a` was applied and the PIM had pushed again.
- **Task 5's premise is wrong for reading Gmail.** No extra consent is needed to read Gmail. Task 5 has to measure what still needs the `https://mail.google.com/` scope before it builds a consent click.

**Cleanup:** nothing was written to the real accounts, so nothing had to be removed. The SQLite copy was deleted on the VM. The agent's Chrome tab stays the operator's.

### What this does not prove

- **Microsoft 365.** Not imported. That is Task 6.
- **Sending from the imported accounts.** No mail was sent from the IMAP or the Gmail account.
- **The hourly push by itself.** The heal and the second import were triggered by PIM restarts, not by the hourly timer.
- **A second person.** Only the operator's identity had PIM accounts.
- **Gofer's own Gmail connect in managed mode.** It does not discover calendars either (`finishUserAccountOAuth`). Task 5 changes that path.

## Task 5: Gmail's one click (2026-12-12)

### Build under test

- **Gofer:** fork tag `v0.25.0-aura.12` at `0513a221` (`ghcr.io/chetto1983/gofer:0.25.0-aura.12@sha256:afafc8ad…061d`).
- **Relay:** `aura-connect` `1e887e1`. The published `relay.js` was compared with the commit: identical.
- **Aura:** `e39c055c0`, with `fb8df4f87` (the consent's return), `7a308b2da` (`GOOGLE_OAUTH_RELAY_URL`), the pin `9a913a1b2` and its manifest. Applied from the cockpit's update dialog with the operator's go-ahead. The updater reported "the appliance is healthy".

### How it ran

- **Identity:** the operator's own, in their Chrome at the LAN address, on the real Gmail account imported from the PIM.
- **Fixture:** one `[aura-misura]` mail from the account to itself, in Gmail's Trash since 2026-12-11, with its failed "Elimina 1 messaggio" operation.
- **Who did what:** the operator pressed "Concedi l'accesso alla posta" and gave Google's consent. The agent did the rest: the two retries, the checks and the agent turn.

### Measurements

| Check | Result |
|---|---|
| 1. Google's refusal becomes "needs permission" | On aura.12 one retry failed again with Google's 403 `ACCESS_TOKEN_SCOPE_INSUFFICIENT`. The card then read "Serve il permesso", said that Google asks for the permission first, and showed "Concedi l'accesso alla posta" (a form with `target="_blank"`). |
| 2. The consent comes back to Gofer | Aura logged exactly one cookie-less navigation on the edge check, at the return from Google. No login followed. Two seconds later Gofer opened the mailbox over IMAP, which had been refused until then. The tab closed by itself, as the operator confirmed. |
| 3. The operation succeeds after it | One retry, and the operation left the list (0 operations, no attention badge). A search for the fixture's subject finds nothing in the Trash or in all accounts. |
| 4. Calendar and contacts stay granted | The calendar lists its 3 calendars and the month's events, synced at the minute of the consent. Contacts: 5387. |
| 5. The agent reads the newest mail | With `mail` enabled for this step, one `tool_search` and one `list_messages` gave the subject, sender and time of the newest inbox message: Google's own security notice about this consent, received in the same minute. |
| 6. Nothing sensitive in the logs | 0 lines with a `code=` or `state=` query in the logs of Aura, Caddy and Gofer. |

### Findings

- **The consent would have ended on Aura's login page (fixed before this run, `fb8df4f87`).** The session cookie is `SameSite=Strict`, so the browser withholds it on the way back from Google, and `forward_auth` saw nobody signed in. The review found it in the code and a browser measurement confirmed it. For that one path, Aura now answers a 401 page that asks for the same URL again from our own origin.
- **The grant also turns on instant delivery.** With the PIM's grant, Gmail refuses Gofer's IMAP login, so new mail arrives only by polling. After the consent, Gofer watches the inbox.
- **An older failure needs one more retry.** The refusal is recognised when it happens. A failure recorded by aura.11 or earlier shows the button only after another retry.
- **Gofer watches a Sent folder that does not exist.** It opens `[Gmail]/Sent Mail` over IMAP, a name Gmail translates with the account's language. Here Gmail answers `NONEXISTENT`, and Gofer retries with a growing delay. Sent mail still syncs through the Gmail API. To fix in the fork.
- **The card still prints Google's raw JSON** under the plain sentence. To fix in the fork.

**Cleanup:** the fixture is deleted for good, by the check itself. `mail` is disabled again. The agent's test chat is archived. No approval card was raised.

### What this does not prove

- **The tunnel's address.** The consent ran from the LAN address only.
- **Other browsers.** Chrome here, and Chromium and WebKit in the lab measurement. Firefox was not tried.
- **A refused or partial consent.** Neither was tried with the real Google.
- **A new Gmail account** connected from Posta instead of imported.

## Task 6a: the Microsoft account arrives, and Gmail's attachments show (2026-12-12)

### Build under test

- **Gofer:** fork tag `v0.25.0-aura.13` at `2a02f0c2` (`ghcr.io/chetto1983/gofer:0.25.0-aura.13@sha256:3c101a15…6b6f`), then `v0.25.0-aura.14` at `9e15a78a` (`@sha256:6b981567…d300`).
- **Aura:** `a64ffca9a` with aura.13, then `847c7e016` with aura.14. Both applied from the cockpit's update dialog.

### How it ran

- **Identity:** the operator's own, in their Chrome through the tunnel, on the real Gmail and Microsoft accounts.
- **Who did what:** the operator signed in and gave Microsoft's consent for the SMTP test. The agent did the rest.
- **Approvals:** the operator approved the one card raised, for the PIM's test send from Aura's chat.
- **Writes:** only `[aura-misura]` messages between the operator's own addresses.

### Measurements

| Check | Result |
|---|---|
| 1. The Microsoft account moves in with no action | The PIM's hourly push created it (201). Nobody signed in again. 370 messages, 543 contacts and 4 calendars; mail, calendar and contacts active on the account card. |
| 2. Trash on Outlook | A test conversation moved to the trash from Posta. |
| 3. Sending from Outlook | **Failed, on every path through Graph.** Posta to the same account, Posta to Gmail, a plain Graph JSON send without Gofer and the PIM's send from the chat: each was accepted, then bounced with `550 5.7.501 … Spam abuse detected from IP range. AS(130)`. The same kind of message from outlook.com in the browser was delivered. |
| 4. Sending from Outlook over SMTP | **Delivered to Gmail's inbox, no bounce.** A script used the PIM's app and a consent for `SMTP.Send` and IMAP. Microsoft filed the Sent copy itself, and IMAP opened with IDLE. The tokens were not stored. |
| 5. Gmail's field mask | 24 real messages read with `format=full` and the mask: the same headers, labels, snippet, date and size as `metadata`, and no body data. |
| 6. Gmail's attachments on mail already synced | Flagged messages went 1, 21, 82, 216 in about an hour, on 2,635 messages, newest first and by itself. |
| 7. Attachments in the reader | The conversation the operator had reported lists its PDF, and the download answers 200 with the whole file. A message never opened before got its file at the first opening. The filter lists only messages with files. |
| 8. The empty sender icon | The sender's row went back to lookup after the start, and no row points to the 0-byte file any more. |
| 9. A first opening marks the message read (aura.14) | With the wait set to 5 seconds for that page only, an unread Gmail message never opened before asked for its attachment list, then became read 5 seconds after the opening. Only `…/3043/read` was sent, and no `…/attachments/read`. |
| 10. The agent reads the Microsoft mail (aura.14) | With `mail` enabled for this step, the agent named the newest inbox message's subject, sender and time, and counted the 4 calendars. Both match Posta. |

### Findings

- **Microsoft refuses mail sent through Graph by an outside app from this personal account.** 6b starts by moving these sends to SMTP. The measurement is in the plan's Task 6.
- **A first opening no longer marked the message read (found on aura.13, fixed in aura.14).** The new request for the attachment list was taken for another opening, so the wait of the first one was dropped, and a request for `…/attachments/read` got a 404.
- **The red "!" on the two IMAP accounts** means that no folder has the Archive role. It is not an error of the sync.
- **The imported Microsoft account polls for mail.** The PIM's grant has no IMAP, so instant delivery waits for 6b's consent.
- **Through the tunnel, Cloudflare hides mail addresses** in the bodies ("[email protected]"). The LAN address is not affected. Open since Task 3.

**Cleanup:** `mail` is disabled again and the two test chats are archived. With the operator's yes, the 12 `[aura-misura]` messages and bounces of this run were deleted for good from Posta (`permanent=1`, all 200), and none was left in the real Gmail and Outlook mailboxes. That also exercised permanent delete on Outlook.

### What this does not prove

- **A work or school Microsoft account**, or a second personal one.
- **Writes on Outlook other than trash, send and permanent delete.** The creation of a category was not tried.
- **SMTP from Gofer.** One message was sent by a script. Gofer still sends through Graph, so Outlook sends from Posta keep failing until 6b.
- **The end of Gmail's correction.** When last read it had flagged 320 messages and was back to July 2019.

## The fork aligned with upstream v0.27.0 (2026-12-13)

### Build under test

- **Gofer:** fork tag `v0.27.0-aura.1` at `56f62ac5` (`ghcr.io/chetto1983/gofer:0.27.0-aura.1@sha256:b903d1d1…9eb2`). It is 0 commits behind upstream `acfc1b6a`, which includes the v0.27.0 release.
- **Aura:** `e93e3a832`, applied from the cockpit's update dialog.

### How it ran

- **Copy first.** The VM's Gofer volume was copied with SQLite's backup API. A test image of the merge was then started on the copy, with the real settings and no network. Only after that was the real volume updated.
- **Then the real data**, through the normal update.

### Measurements

| Check | Result |
|---|---|
| 1. Migration on the copy | Both stores went from schema 163 to 166 in under a second. The container was healthy, with no error, panic or fatal line in the log. |
| 2. Nothing lost on the copy | No table was dropped; the only new one is upstream's `mcp_oauth_spent_refresh`. Messages stayed at 3,041. Accounts (5), users and the MCP tables kept their rows. The only rows gone were 6 of 2,347 conversations: exactly the 6 the live store held with no message in them. The empty-conversation cleanup already in aura.14 removes those. |
| 3. Migration on the real data | Both stores went from 163 to 166 in under a second. Gofer was healthy, with no panic or fatal line in the log. |
| 4. Posta after the update | `/MailClient/` answers 200 through the edge with the operator's session, and the sync walked the folders again. |

### Findings

- **The merge kept the fork's read-only mark on `get_send_status`.** Upstream drops the mark because the tool can cancel a waiting send, and upstream's test caught it. Fixed in `56f62ac5`: the tool now declares itself not destructive. Without that, Aura's annotation fallback would ask before every status check.
- **`TestMicrosoftAlreadyImportedHealsMissingCalendars` was flaky before the alignment too** (2 of 5 red on the first merge). A re-imported Microsoft account could stay without calendars. The cause: the post-import discovery ended on "mailbox authorization changed during refresh" when a mail sync refreshed the same token, and it never tried again. Fixed in `v0.27.0-aura.2` (`15f287bb`): the listing runs again, up to four times, on the three "changed, try again" errors. The test then passed 10 runs out of 10. Aura `30b9ab140` runs it on the VM. There Gofer is healthy with no panic or fatal line, no calendar discovery failed, and the Outlook account keeps its 4 calendars and Gmail its 3. A live re-import racing a token refresh was not provoked.
- **A disabled `mail` row says "Errore — dial failed" in the cockpit.** Aura stops minting the identity token for a disabled server, but the status path still dials it. This is a minor in the ledger.

### What this does not prove

- **An agent turn through the aligned `mail` MCP.** `mail` stays disabled on the VM.
- **Upstream's new features** (v0.26 and v0.27) were not driven one by one in the UI.
- **A database at a fork schema other than 163.** The repair is unit-tested for 162 and for upstream's own numbers; only 163 was measured live.

## Task 6b: Outlook sends over SMTP (2026-12-13)

Plan: `docs/superpowers/plans/2026-12-13-outlook-sends-over-smtp.md`.

### Build under test

- **Gofer:** fork tag `v0.27.0-aura.3` at `00eef818` (`ghcr.io/chetto1983/gofer:0.27.0-aura.3@sha256:cb7815c6…c360`). It carries the plan's two tasks: `da0d9913` (a reconnect asks for `SMTP.Send` through the grant's own app) and `00eef818` (the send goes over SMTP when the grant holds `SMTP.Send`). It is 0 commits behind upstream.
- **Aura:** `efc23d274`, applied through the updater's API with the operator's session.

### How it ran

- **Identity:** the operator's own, on the real Gmail and Outlook accounts.
- **Who did what:** the operator said yes to the test send and to the deletion, and confirmed that the message reached Gmail. The agent did the rest.
- **Not through the browser:** Claude in Chrome was not connected. The send, the reply and the deletion went to Posta's own endpoints (`POST /MailClient/compose`, `POST /MailClient/api/messages/delete`) with the operator's cockpit session, the same requests the compose and delete buttons make. The checks read Gofer's store on the VM read-only.
- **No consent click:** before the run, the Outlook grant already recorded `SMTP.Send` (under both its Graph and `outlook.office.com` names), `provider_app=outlook.com` and the subject of its account. So the note stayed hidden and no reconnect was needed. Task 1's live check therefore ran together with Task 2's.
- **Writes:** only `[aura-misura]` messages between the operator's own addresses.

### Measurements

| Check | Result |
|---|---|
| 1. The update | `state=current` on `efc23d274`. Gofer is healthy on aura.3, with no panic or fatal line and no error in the first 10 minutes. |
| 2. Outlook to Gmail from Posta | `202` from compose, then `sent` on the first attempt with no error. Gofer logged no "refused the SMTP sign-in", so it did not fall back to Graph. The message reached Gmail's inbox (Posta's store, and the operator in Gmail), and no bounce came back within the run. |
| 3. The Sent copy | Microsoft filed one copy by itself. Posta shows **two** rows in Outlook's Sent: its own local row (`Message-ID …@gofer`) and Microsoft's (`…@…PROD.OUTLOOK.COM`). |
| 4. Gmail to Outlook from Posta | `sent` on the first attempt. The reply reached Outlook's inbox. |
| 5. Cleanup | With the operator's yes, the 5 `[aura-misura]` rows were deleted for good (`for_good`, `updated: 5`). All five were marked deleted and synced with the providers 2 seconds later, and no delete was left waiting in the queue. |

### Findings

- **Outlook mail from Posta is delivered again.** On 2026-12-12, every Graph path bounced with `550 5.7.501 AS(130)`. Over SMTP, the same account's mail reaches Gmail.
- **Exchange gives an SMTP submission a new `Message-ID`**, so Posta cannot match its local Sent row to Microsoft's copy, and the Sent view shows the message twice. Only one message left the account.
  - **The header Exchange keeps.** A second `[aura-misura]` send measured it. Microsoft's copy carries `X-Microsoft-Original-Message-ID: <…@gofer>`, equal to Posta's local Message-ID.
  - **The fix.** `v0.27.0-aura.4` (`16f77b05`, `9c3c233a`) matches the copy to the local row by that header, exactly and within the same account, through Gofer's existing reconciliation of a provider copy with its local row.
  - **Checked live.** Aura `3cf60223e` runs it on the VM. A third send (`sent` on the first attempt, no fallback) left **one** Sent row: the local row, now carrying Microsoft's remote id. The message reached Gmail.
  - **Cleanup.** Both later test messages were deleted for good after the checks, with the operator's yes.
- **The plan's close (`v0.27.0-aura.5`, Aura `ff3e2b952`).** The final review's fixes are live:
  - the consent asks for `SMTP.Send` only from the "needs permission" button, or when the grant already holds it;
  - Graph is used only when Microsoft answers 5.7.139 (SMTP AUTH off for the tenant).

  A fourth send went from Outlook to Gmail with a Bcc to Outlook itself:
  - `sent` on the first attempt, with no fallback.
  - One Sent row, adopted by Microsoft's copy, still listing the Bcc.
  - Gmail's copy carries no Bcc.
  - A reply from Gmail, answering the Message-ID Gmail received, landed in Outlook in the same conversation as the sent message.

  Once the self-Bcc copy reached Outlook's inbox, Posta merged it into the same row and the row's recipients lost the Bcc; the stored original still has it. Gofer already merges copies by Message-ID, so this does not come from the SMTP change.

  A bulk delete given the same message in two folders deleted one copy; a second call deleted the other. That is Gofer's existing per-message dedupe. All five test rows were then deleted for good, with the operator's yes.
- **An IMAP account's IDLE on `[Gmail]/Sent Mail` fails** with `NONEXISTENT`, and Gofer keeps retrying it. A mailbox in another language names that folder differently. This is unrelated to SMTP and goes in the ledger.

### What this does not prove

- **The fallback to Graph** (`535` at AUTH) and the ambiguous send after `DATA`. Both are tested against a fake server only.
- **A reconnect through the pushed app:** the device-code consent, whether Microsoft's answer lists `SMTP.Send`, and whether the app allows public-client flows. The only Outlook grant already held `SMTP.Send`.
- **A work or school account**, or a new Outlook account added in Posta (it signs in without `SMTP.Send`).
- **Delivery to other domains**, or attachments over SMTP.

## Task 6b: Outlook categories and instant delivery (2026-12-14)

### Build under test

- **Gofer:** `v0.27.0-aura.5` (`28b53e13`), unchanged since the SMTP plan's close.
- **Aura:** `ff3e2b952`. The VM had rebooted at 07:17 UTC.
- **The grant:** the Outlook account's consent of 2026-12-13 widened it to `SMTP.Send`, IMAP and `MailboxSettings.ReadWrite`, so 6b's two expected gaps were measured with no new consent.

### How it ran

- The agent sent an `[aura-misura]` message from Gmail to Outlook through `POST /MailClient/compose`, then labelled the Outlook copy through `POST /MailClient/api/messages/{id}/label`, with the operator's cockpit session. These are the requests Posta's own buttons make. The checks read Gofer's store and logs on the VM read-only.
- With the operator's yes, both copies were then deleted for good, and the `aura-misura` test account left from 2026-12-10 was removed (`DELETE /MailClient/api/accounts/{id}`, `202`).

### Measurements

| Check | Result |
|---|---|
| 1. Creating an Outlook category | `200`, `{"updated":1,"remote_failed":0}`. Gofer checked Outlook's master category list, created `aura-misura` and set it on the message through Graph; the label is stored with provider `outlook`. Removing it answered `200` the same way. |
| 2. Instant delivery with Posta open (2026-12-13, 22:38-22:49) | Gofer watched Outlook's `Inbox` and `Sent` over IMAP IDLE and logged notifications for both within seconds of the test sends. |
| 3. Instant delivery with Posta closed (2026-12-14) | Gofer started no IDLE watcher after the reboot. The message reached Outlook's copy in Posta 3 min 42 s after it was sent, on the next scheduled poll. |

### Findings

- **Categories need no new code.** The widened grant is enough.
- **IDLE runs only while the owner has Posta open.** This is upstream's design for managed mode (`internal/mail/user_imap_background.go`, `reconcileWatches`: "Only owners with Gofer open are watched; others are polled"), the same for every account. When nobody has Posta open, mail reaches Gofer, and so Aura, on the poll interval. Nothing is built for it: a delay of minutes is not a harm the plan's acceptance names.
- **Posta cannot delete or rename an Outlook category.** `handleDeleteLabel` and `handleRenameLabel` handle only Gmail labels (`ownedGmailLabel`). The `aura-misura` category is therefore removed in outlook.com by the operator. This goes in the ledger as a gap for upstream.

### What this does not prove

- A category on a work or school account, or on an account whose grant lacks `MailboxSettings.ReadWrite`. There, the consent would have to be raised on the refused operation, and that path was not exercised.
- How long the poll interval is under load, or IDLE with more than one owner online.

## The plan's closing run (2026-12-14)

### Build under test

- **Gofer:** `v0.27.0-aura.5` (`28b53e13`).
- **Aura:** `ff3e2b952`, on the lab VM after its 07:17 UTC reboot. An update (`8cc1acf8f`) was waiting and was not applied.

### How it ran

- **Browser:** the operator's own Chrome, driven by the agent through Claude in Chrome, by LAN address and through the tunnel. Each crawl read the page's `performance` resource and navigation entries after clicking through Inbox, Sent, Archive, Starred, a message, compose, contacts and calendar, and on the LAN address also the settings.
- **Second identity:** with the operator's word, a test identity was created for this run through the cockpit's "Crea identità" wizard. The operator typed its password and security answer and enrolled its TOTP; the agent then used its session on the LAN address.

### Measurements

| Check | Result |
|---|---|
| 1. Sign-in | The operator's session opened Posta by LAN address and through the tunnel. |
| 2. The three accounts | Posta lists the IMAP account, Gmail and Outlook, each with its folders, plus the local folders. |
| 3. Escape crawl, LAN address | 93 requests, all under `/MailClient/`. |
| 4. Escape crawl, tunnel | 94 requests. One was outside `/MailClient/`: Cloudflare's injected `email-decode.min.js`, as on 2026-12-11. No `__cf_email__` element was left. |
| 5. Signing out locks Posta | After "Disconnetti" on the tunnel, the cockpit showed `/login`, and `/MailClient/`, an inbox, `/MailClient/api/accounts` and a message each answered `401` with no mail in the body. |
| 6. A second identity sees none of the first's mail | Gofer created a user of its own for the test identity on its first visit, with its own store: one local account, 0 messages. The operator's store kept its 4 accounts and 3118 messages. With the test identity's session, the operator's message (`/MailClient/email/{id}` and its source) answered `404`. Inbox, Outlook and Gmail folders opened by their real ids listed 0 messages and named none of the operator's accounts; contacts, calendar, settings and `/MailClient/api/accounts` carried none of the operator's data. |
| 7. The Microsoft account reads with no action | Covered by Task 6a (measurement 10, the agent) and Task 6b (sends, categories, IDLE). No new action was needed today. |

### Findings

- **The VM's disk filled up during the run.** The updater had pre-pulled about 10 GB of images for the waiting update, and the 57 GB disk reached 100%. ArcadeDB then could not create the first attempt's memory database (`No space left on device`), the onboarding saga stopped at "memory provision" and rolled back cleanly (no identity row, no database directory left), and Postgres restarted. 6.5 GB of images no container used, plus 0.36 GB of journal, were removed, and every container came back healthy. The disk is too small for an update that pulls before it frees; this goes in the ledger.
- **The cockpit's old "Posta e calendario" panel** under Impostazioni still says the PIM's accounts are not configured. It goes with the PIM's retirement.

### Verdict

Plan 2 is closed. The mail lives inside the cockpit under `/MailClient/`, signed in by the cockpit's session, for the three accounts the operator uses, and a second identity sees none of the first's mail.

### What this does not prove

- Isolation when the second identity links its own external mailbox. It had only Gofer's local folders.
- Isolation through Aura's agent: the test identity's agent was not asked to read mail.
- Writes made with another identity's message ids (label, delete). Only reads were tried.
- More than two identities, or two identities online at the same time.
