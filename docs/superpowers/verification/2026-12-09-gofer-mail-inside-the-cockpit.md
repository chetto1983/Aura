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
