# Gofer MCP on the lab VM: a first direct measurement against the PIM (2026-12-02)

**What was tested:** whether Gofer's MCP server can stand in for the PIM's mail and contact tools,
measured on the lab VM before any spec. The build is `chetto1983/gofer@6498814`, branch
`mcp-calendar-contacts`: upstream PR #131 (franslabs) plus the calendar and contact tools, four new
scopes and the Italian catalog.

**How it ran:**
- **The deployment** is a throwaway compose project, `~/gofer-trial` on the VM, outside `/opt/aura`
  and the updater. It was declared to the operator as a one-time bootstrap and is removed after the
  trial. It ran in personal mode on a port of the VM's own address, from an image built locally with
  Docker and loaded on the VM.
- **The setup was scripted**, the way Aura would drive it over HTTP: the setup token from the logs,
  an owner with a generated password, then three MCP tokens. TOTP is optional in personal mode and
  was not set up.
- **The mailbox** was the operator's Aruba IMAP account, migrated from the PIM with the
  operator's go-ahead. A one-shot .NET helper read the PIM's DataProtection keyring read-only, with
  automatic key generation off, `--network none` and uid 999. It piped the plaintext by stdin into
  Gofer's `add_account` tool, all on the VM. The keyring still holds its one key of 2026-10-14, and
  the helper and the token copy were deleted after the run.

## Results

| Measurement | Gofer | PIM (same VM) |
|---|---|---|
| `add_account` for Aruba, right password: sign-in checked, account stored | 1.0 s | not timed here |
| `test_account_connection` for Aruba, wrong password | 9.4 s; IMAP `NO [AUTHENTICATIONFAILED]` and SMTP `535 … authentication failed`, each named as a sign-in failure | ran out the 12 s auth budget and read as an unreachable server (prd.md §13, 2026-11-23) |
| First sync (Inbox 2, Sent 2, Trash 4) | finished 2 s after `add_account`, IDLE watchers started | not measured |
| Container memory after the first sync | 36 MiB, one 8-message mailbox | 186 MiB, three accounts (IMAP, Google, Microsoft) and the watch: not a like-for-like figure |
| Tools listed | 65 | 29 |
| `tools/list` size | 80,765 bytes, about 20 k tokens | not measured today |
| Tool call latency on the VM's network | 0.01-0.06 s, `read_message` 0.41 s | not measured |

**Scopes:** every token lists all 65 tools, whatever its scopes. A token holding only `mail.read`,
`calendar.read` and `contacts.read` still sees `send_message`, `add_account` and `remove_account`,
and is refused only at the call: `save_draft` answered `this token does not allow it: it needs the
"mail.send" scope`. The map of 2026-12-02 said a read-only token would keep the management tools
away from the agent. That is wrong for this build: hiding them needs Aura's own filtering, or a
server that lists tools by scope.

**Tools exercised on the real mailbox**, all green unless said:
- **Reads:** `list_accounts`, `list_folders`, `get_unread_summary`, `list_messages`,
  `search_messages` ("aruba" found the one matching mail) and `read_message`.
- **A draft round trip:**
  - `save_draft` with a text attachment;
  - the draft appeared in Drafts with `has_attachments: true`;
  - `discard_draft` removed it here and on the server, and Drafts read 0 again.
- **A contact round trip:**
  - `save_contact` local, then `search_contacts`;
  - `save_contact` changed only the title, and `read_contact` kept the label `work`;
  - `delete_contact` was refused without `confirm`, then deleted.
- **Calendars:** `list_calendars` and `list_events` answered an empty list, because the Aruba
  account has no CalDAV.

The `[aura-misura]` writes were the draft and the contact, both deleted. Nothing was sent, and no
approval card was raised.

**Defects found:**
- **Dates.** Message dates are display strings in English with no year or zone (`"Nov 27, 2:09
  PM"`, `"2:46 PM"`), and `read_message` gives `"Fri, Nov 27, 2026, 2:09 PM"`. An agent can't
  compare or sort them reliably. Gofer's MCP should return RFC 3339 timestamps. This is a change for
  the fork.
- **My own calls.** Two calls failed on argument names I guessed (`id` for `message_id`, `text_body`
  for `body`). The server's strict schema refused them clearly, which is the behaviour Aura wants.

## Second run: fork fixes, and Aruba CalDAV and CardDAV

Aruba's CalDAV and CardDAV were attached to the same account with `set_account_services`, using
the URLs from Aruba's own guide. The first attempts found five defects in the fork. Each was fixed
on `chetto1983/gofer` `mcp-calendar-contacts` (`03e7f26` to `5ed4595`, handler suite green) and
measured again on the VM with image `5ed4595`:

| Defect, first run | Fix | Measured after |
|---|---|---|
| Dates were display strings | `date` is RFC 3339 with the user's offset | `list_messages` gave `2026-11-27T14:09:54+01:00` |
| Every token listed all 65 tools | `tools/list` filtered by the token's scopes | read-only token 14 tools (20,709 bytes), full token 34 (44,845), account token 22 |
| A CalDAV event could not be edited or deleted after creation: Aruba rewrites the event, so the PUT's ETag does not match a later GET (RFC 4791 §5.3.4) | read the stored event and its ETag back after the PUT | `create_event` 0.34 s, `update_event` 0.48 s, `read_event`, `delete_event` 0.31 s |
| With the read-back, creation failed on Aruba although the event was stored: Aruba also rewrites the UID (`<id>@gofer` to `<id>`) and drops Gofer's `X-` properties | the resource URL, written with `If-None-Match: *`, is the identity; the UID check went | as above |
| A new contact could not be deleted (412), and the next sync duplicated it: Aruba files the vCard under `urn:uuid:<UID>`, not under the href Gofer sent | after a create, find the card by UID when the sent href answers 404 | `save_contact` to the account, an edit, `delete_contact`, then sync: no card left |
| `sync_contacts_and_calendars` called the wrong handler, and a refusal answered 200 read as success | call the accounts' address-book sync; read `X-Gofer-Status: error` as an error | `0 imported or updated` after the delete |

A direct `REPORT` on Aruba after the run, outside Gofer, found 0 `[aura-misura]` events and 0
`[aura-misura]` cards. Every test item was deleted by its known ID.

Aruba's DAV server refuses Python's default `User-Agent` with 403 on every request; with Go's it
answers 207. A client of Aruba must send a common user agent.

## Aura cannot mount a Gofer at a private address without a code change

Measured by reading the code, not live. The VM runs `AURA_PROFILE=single_user_hardened`, a strict
profile. Under it, `internal/mcp/egress_policy.go` (`EgressPolicyForManagedServer`) refuses every
private or loopback destination for an HTTP MCP server, unless the server is one of the built-in
recipes (`recipe:calendar`, `recipe:whatsapp`, memory). An operator-installed Gofer at a private
address is therefore unreachable. A Gofer mount needs a recipe in `internal/mcp/manager/catalog.go`
plus its rows in the risk, consent and draft tables.

**Without a recipe table,** `classifyToolRisk` falls back to the annotations each tool declares.
The table below applies its rules (read-only wins; a missing destructive hint gates; an open-world
write that is not idempotent escalates) to the 65 tools `tools/list` returned. It was computed from
the listed annotations, not run through the gateway.

| Class | Count | Tools |
|---|---|---|
| read, no gate | 17 | `discover_account_settings`, `get_settings`, `get_unread_summary`, `list_accounts`, `list_calendars`, `list_events`, `list_folders`, `list_identities`, `list_messages`, `list_signatures`, `list_tags`, `read_contact`, `read_event`, `read_message`, `search_contacts`, `search_messages`, `test_account_connection` |
| mutate | 19 | `archive_messages`, `create_folder`, `mark_folder_read`, `mark_messages`, `mark_spam`, `move_folder`, `move_messages`, `rename_folder`, `rename_tag`, `reorder_folders`, `save_identity`, `save_signature`, `set_account_signatures`, `set_appearance`, `set_default_identity`, `set_folder_roles`, `set_shared_identity_enabled`, `tag_messages`, `update_settings` |
| destructive, declared | 8 | `delete_folder`, `delete_identity`, `delete_messages`, `delete_signature`, `delete_tag`, `discard_draft`, `empty_folder`, `remove_account` |
| destructive, open-world escalation | 17 | `add_account`, `create_event`, `delete_contact`, `delete_event`, `forward_message`, `rename_shared_mailbox`, `reorder_accounts`, `reply_to_message`, `respond_to_event`, `save_contact`, `save_draft`, `send_message`, `set_account_color`, `set_account_services`, `set_shared_mailbox_enabled`, `update_account`, `update_event` |
| destructive, no hint | 4 | `get_send_status`, `subscribe_calendar`, `sync_accounts`, `sync_contacts_and_calendars` |

- **Outbound tools are covered.** Every tool that reaches someone outside, `send_message`,
  `reply_to_message`, `forward_message`, `respond_to_event` and the event writes, falls under the
  open-world escalation.
- **`move_messages` is only a mutate.** It can move mail to Trash, the reason the PIM's
  `move_email` is tiered destructive in `bridge_risk.go`. A Gofer recipe table must tier it the same.
- **Too much gating:** `get_send_status`, a read, would gate for lack of hints, and so would
  `save_draft` and `set_account_color`, which only change things in the mailbox.

## What this does not prove

- **CalDAV and CardDAV beyond Aruba.** One provider, one calendar, single events: no recurring
  series, no guests or invitations, no shared address book. A retry after an uncertain create on
  Aruba would read as a conflict, because Aruba drops the `X-GOFER-CREATE-HASH` the retry checks;
  that path was not run.
- **Google and Microsoft accounts.** Not run yet. Gofer's code does have a built-in Microsoft
  client that signs in by device code (`internal/mailauth/service.go`, tenant `common` unless
  `MICROSOFT_OAUTH_TENANT` is set), which corrects the map's "no device login". Both forms require
  the account's exact address, and a mismatch with the signed-in account is refused. The PIM's
  Google client was copied into the trial unprinted; the PIM keeps its secret in plaintext in
  `appsettings.json`, while only IMAP passwords are encrypted.
- **An agent driving the tools,** or tool selection from a 65-tool server through `tool_search`. No
  model was in the loop.
- **Sending, approval cards and consent.** No send ran, and the gateway never saw a Gofer tool.
- **Scale and parity with the PIM's tools.** The mailbox holds 8 messages: no measure of search
  quality or sync time on a large mailbox. Neither the PIM's reads nor its `tools/list` were run
  side by side today.
- **More than one identity.** Personal mode is one user; managed mode still answers `/mcp` with 404.
