# Gofer is the agent's mail: live runs on the lab VM

Plan: [2026-12-14-gofer-is-the-agents-mail.md](../plans/2026-12-14-gofer-is-the-agents-mail.md).
Spec: [2026-12-02-gofer-replaces-pim-design.md](../specs/2026-12-02-gofer-replaces-pim-design.md), section 9.

One section per task, newest last.

## Task 1: Removing an identity removes its Gofer user (2026-12-14)

### Build under test

- **Gofer:** `ghcr.io/chetto1983/gofer:0.27.0-aura.6@sha256:b31213f7…f479`, fork commit `6b96cd7e`
  (route `DELETE /instance/users/{subject}`).
- **Aura:** `7511e010f` (the `mailboxes` saga step), `5becd9c01` (the pin), `0c5ab4317` (the payload
  manifest), pushed as `d6e7db224`. The VM's updater applied it; Gofer and Aura came up healthy.
- **Disk:** the VM's root grew from 57 GB to 67 GB before the update (the operator added 10 GB and
  extended the LV); 16 GB were free during the pre-pull.

### How it ran

Gofer's state was read with a read-only SQLite open of its volume, from a throwaway container
(`docker run --network none … -v aura_aura-gofer-data:/d:ro`), before and after each step.

1. **Before.** Gofer held 3 users: the operator's, an administrator with no store, and
   `551a918c`, the test identity removed earlier today with the old code. Its Aura identity was gone,
   its Gofer user was still `active` with its store file: the gap this task closes.
2. **A fresh test identity.** The operator created one in the cockpit and opened Posta with it in
   Chrome. Gofer created user `e8334dd2` with its own store: 4 users, 3 store files, 3
   `auth_identities` rows.
3. **Removal from the cockpit (first try).** The operator removed it in Impostazioni → Identità e
   permessi. The cockpit showed "Impossibile completare la rimozione". The saga journal stopped at
   `openrouter_key` (`failed`, 10 s after `deactivate`); every later step was untouched. The route
   logged nothing: it answered 502 and dropped the error. Fixed in the commit that records this run
   (`slog.Error` with the sanitized error).
4. **Removal (second try, same button).** The saga resumed and finished:
   `openrouter_key`, `scheduled_tasks`, `sandbox`, `mailboxes`, `conversations`, `memory`,
   `objectstore`, `dirs`, `identity_row`, `authula`, all `done` between 10:20:31 and 10:20:32 UTC.
5. **Gofer after it.** User `e8334dd2` gone; its `gofer_user_store_directory` row `removed` at
   10:20:31; its store file gone (3 files → 2); no `auth_identities` row for it; a row in
   `instance_removed_subjects`.
6. **The orphan.** The new route was called from inside Gofer's network namespace with the admin
   secret (read from the container's environment, never printed):
   - `551a918c` → `202 {"status":"deleting"}`; seconds later its user, identity link and store file
     were gone (2 users, 1 store file) and its subject was tombstoned.
   - `e8334dd2` again → `200 {"status":"absent"}`.
   - `not-a-uuid` → `400 {"error":"invalid-subject"}`.
7. **The operator.** Their Posta still opened with every account (the local folders, GreenMail,
   Gmail and Outlook trees) in the same Chrome.

### Findings

- **The removal route swallowed its error** (step 3): fixed in the same commit as this file.
- **Gofer retries an IDLE select on `[Gmail]/Sent Mail` forever** for one account whose server has
  no such folder (`NO [NONEXISTENT] Unknown Mailbox`, backoff 1 s, 2 s, 4 s …). It predates this
  task; noted for the fork.

### What this does not prove

- Why OpenRouter's key revocation failed the first time: the error was not logged then. A
  network timeout is the likely cause (Telegram's TLS handshake timed out on the same VM minutes
  earlier), not shown.
- The PIM's next hourly push for a removed subject: Gofer answers it 410 by test
  (`TestImportRefusesRemovedSubject`), not yet seen on the VM.
- A removal while Gofer is down: the step fails and the saga stops before `conversations`
  (`TestPurgeMailboxFailureResumes`); not run live.
- An identity with an imported mail account: the test identity had none, so the deletion of
  `gofer_mailbox_credentials` rows was shown by the fork's tests only.
