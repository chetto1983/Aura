# Gofer is the agent's mail. Implementation plan (retirement plan 1 of 3)

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** the agent reads, sends and organizes mail, calendar and contacts through Gofer
(`recipe:mail`) and no longer sees the PIM's tools:
- its sends and what cannot be undone are gated, by the annotations Gofer declares;
- the morning briefing reads mail and calendar through whatever tools `tool_search` finds;
- Aura's own email routes are removed: a mail sent later is one Gofer send with `send_at`, and
  Telegram and the cockpit stay the notification channels;
- removing an identity removes its Gofer user and that user's mail.

Aura gains no code that names Gofer or its tools (operator, 2026-12-14), and removes the email code
it touches.

The PIM container keeps running, because the mail watch (`internal/pimwatch`, scheduler kinds
`pim_watch` and `pim_digest`) still reads its `/admin/changes` and `/admin/items`. Retirement plan 2
moves the watch onto Gofer's rules engine. Retirement plan 3 removes the PIM, its cockpit connect
flows, its CI and its docs. This plan does neither.

**Architecture:**
- **Fork (`chetto1983/gofer`, branch `aura`).** One new instance route, `DELETE /instance/users/{subject}`,
  behind the instance secret, which queues Gofer's own user-removal worker (Task 1). Honest MCP
  annotations on the tools whose current ones miss the approved tiers, and one test pinning all 65
  tools' annotations (Task 2). A built-in style `aura` that follows the cockpit's light and dark
  mode inside Posta (Task 6).
- **Aura, in task order:**
  1. a `mailboxes` step in the deprovision saga;
  2. `mail` default-on and visible on the governance board;
  3. the briefing skill names no tool;
  4. the email notification route and the scheduled-message email channel are removed, with a
     migration for the rows that use them;
  5. the calendar recipe kept for the watch but withheld from the agent, and its dead keyword rows
     removed.

**Tech Stack:** Go (Aura and the fork), Postgres (one migration, the email route's rows and CHECKs),
React 19 (two route pickers lose "Email"), Docker Compose and GHCR (the fork image pin).

**Spec:** [docs/superpowers/specs/2026-12-02-gofer-replaces-pim-design.md](../specs/2026-12-02-gofer-replaces-pim-design.md),
sections 7, 8 and 9 ("Identity deletion"), and "## Plans" item 4. Also
[2026-12-03-gofer-send-recipients-design.md](../specs/2026-12-03-gofer-send-recipients-design.md)
for how consent reads Gofer's declared `recipient_fields`.

## Global Constraints

**Names, exact**
- **The fork route:** `DELETE /instance/users/{subject}`, reached by Aura as
  `http://aura-gofer:8090/MailClient/instance/users/{subject}`, header `X-Gofer-Admin-Secret`
  compared with `GOFER_ADMIN_SECRET` (Aura's `AURA_GOFER_ADMIN_SECRET`). Caddy already answers 404
  for `/MailClient/instance/*` on the browser path.
- **Its answers:** `202 {"status":"deleting"}` (started, resumed or queued); `200 {"status":"absent"}`
  (no Gofer user has that subject); `400 invalid-subject`; `401`; `404` with no secret configured;
  `409 not-deletable` (an administrator or the setup owner); `503 deletion-unavailable`.
- **The saga step:** `sagaStepMailboxes = "mailboxes"`.
- **The recipe:** source `recipe:mail` (`mcp.SourceRecipeMail`), server `mail`, namespace `mail__`.
- **The fork tags:** `v0.27.0-aura.6` (Task 1) and `v0.27.0-aura.7` (Task 2), after `v0.27.0-aura.5`.
- **The verification file:** `docs/superpowers/verification/2026-12-14-gofer-is-the-agents-mail.md`.
- **The test identity removed in Task 1:** `551a918c-a775-499f-9c5e-f5d0f5aac585`.

**No per-MCP-server code in Aura** (operator, 2026-12-14). No table, branch, keyword row, draft
target or test in Aura names Gofer or its tools. What Gofer's tools do is said by Gofer: its
annotations, its descriptions, its declared `recipient_fields`.

**Gate only sends and what cannot be undone** (CLAUDE.md, operator 2026-12-03 and 2026-12-14)
- Gated: anything that emails someone (including event invitations, updates, cancellations and
  replies), and what cannot be undone.
- Not gated: moves (Trash included: recoverable), reads, writes to the operator's own data, memory.
- Threat before defence: every new check states in three lines what it protects, from whom, and
  what already contains it. If something already contains the harm, the check is not built.

**Fork rules** (`D:/tmp/gofer-mcp/CONTRIBUTING.md`)
- Aligned with upstream before Tasks 1 and 2 (Step 0). Commit titles are one plain imperative
  sentence, no AI attribution; every fix has a test, with invented data only.
- WSL at `/mnt/d/tmp/gofer-mcp`, `export PATH=/usr/local/go/bin:$PATH GOTOOLCHAIN=go1.27.3`. The
  upstream IDLE `-race` failure is not ours (memory `reference_gofer_fork_race_suite`).
- **The instance routes are fork-only:** upstream issue #194 refused their header and edge shapes for
  now. **The annotation fixes are upstreamable:** they go to `cristianadrielbraun/gofer` as a PR.

**Aura rules**
- Commits on `master`, by pathspec from WSL, one atomic commit per task:
  `LEFTHOOK_BIN=$HOME/go/bin/lefthook git -c core.hooksPath=.git/hooks commit -F <msg> -- <paths>`.
  Never amend, never `--no-verify`, never stage a peer's file. No file over 600 LOC.
- Go tests per task, only the task's own, in WSL: `go test -race -count=1 -run '<names>' ./<pkg>/`.
  Web tests on the Windows host from `D:\Aura\web`, touched specs only. Mutation in CI only.
- **Migrations:** the number is taken at landing with `ls internal/db/migrations/ | tail -1`.
- **Compose:** a byte change is followed by `make payload-manifest` as its own commit. The Gofer image
  is pinned by tag and digest, resolved at landing (`docker buildx imagetools inspect`).
- **Models:** Tasks 1 and 2 (identity removal, approvals) on `opus` for implementer and review; Task
  4 (the scheduler and a data migration) on `opus` too; Tasks 3 and 5 on `sonnet`; the final
  whole-branch review on `opus`.
- **The implementer brief** carries the adversarial self-test: fail closed on any error; boundary
  inputs; Go JSON → jsonb → Go round trips; two removals or two resumes racing; a restart midway.

**Every pushed master works on an appliance with defaults only** (Decision 14). Appliances install
updates on their own at night, so no task leaves master depending on a recipe that is not yet
default-on, or withholds one that something still calls.

**Live, every task** (CLAUDE.md)
- Push; the lab VM updates through its updater on the operator's click, never by hand. Cockpit checks
  go through Claude in Chrome, on the operator's signed-in Chrome.
- Writes are tagged `[aura-misura]`, go to the operator's own addresses, and are deleted afterwards.
  The agent may approve or decline its own run's cards; the verification file names every one it
  approved. After each run: record it, then stop and evaluate with the operator.
- From Task 2 to Task 5 the agent holds both tool sets. A send step passes only when the run's call
  was `mail__…`; a green result through `calendar__send_email` is a failed step.

## Review Focus

1. **Gofer answers 202 and never removes anything.** Gofer's removal worker refuses a user whose
   `deletion_started_by` is empty (`RecoverPendingUserDeletion`, `CompleteAdministratorUserDeletion`).
   The column is a foreign key to `users(id)`, so a sentinel string fails too. → Task 1:
   `TestInstanceDeleteUserRemovesEverything` runs the worker to completion, and
   `TestInstanceDeleteUserSurvivesRestart` completes it after a restart.
2. **A removed person comes back.** The PIM keeps pushing its accounts every hour, and
   `handleInstanceImport` creates the user on first sight. → Task 1: `TestImportRefusesRemovedSubject`,
   and live after the PIM's next run.
3. **A send or a delete runs as a plain write.** An upstream merge or an edit that flips one
   annotation silently lowers its tier, and the bridge then also drops its `recipient_fields`
   (`internal/agent/mcptools/bridge.go:92`), so the consent no longer binds who receives it. → Task 2:
   the fork's `TestMCPToolAnnotationsArePinned`, and the live cards on `mail__send_message` and
   `mail__delete_messages`.
4. **A task that used the email route fails at run time, or goes quiet without the operator
   knowing.** A row keeps `notify_route='email'` after the route is gone, or is converted with no
   word to the operator. → Task 4: `TestEmailRouteMigrationConvertsRows` (`db_integration`),
   `TestNotifyRouteRejectsEmail`, and the live count before and after.
5. **The withhold breaks the watch, or leaves a caller of a withheld tool.** The watch's token is
   `AccessToken("calendar")`, which resolves only an enabled server
   (`cmd/aura/mcp_oauth_provider.go:173`). The email routes resolved a *mounted* tool
   (`Registry.ByTrustedRecipe`); Task 4 removes them first. → Task 5:
   `TestCalendarGrantStillResolvesWhileWithheld` and `TestBootMountWithholdsCalendarWhileMailIsOn`,
   then the next digest live.

## Decisions taken while writing this plan

1. **The cockpit removal purges at once.** `internal/agui/deprovision_route.go:90-98` runs
   `Deactivate` then `PurgeOne` in the same request. The 7-day window (`defaultDeprovisionGrace`)
   applies only to `aura identity deactivate` followed by the `identity_purge` sweep. So Task 1's live
   run removes the identity from the cockpit and checks Gofer right after.
2. **A new auth-manager method, `PrepareInstanceUserDeletion`.** `PrepareAdministratorUserDeletion`
   needs an administrator actor, a session, `authz.UsersDelete`, a disabled target and a typed
   confirmation; on the instance route the secret is the authority and none of those exists. The new
   method resolves the user through `auth_identities` (edge issuer, subject), the link
   `EnsureExternalUser` writes; disables it, which revokes its sessions; and marks it pending in one
   security transition. `deletion_started_by` is the user's own id, the one user row sure to exist.
   The auth event's reason is a new `instance_action`; the audit actor is `audit.ActorSystem`. The
   mark-pending half is extracted from `PrepareAdministratorUserDeletion` into one shared helper.
   Cost if wrong: the audit reads as if the person started their own deletion; `instance_action`
   tells the two apart.
3. **202 is the saga step's postcondition.** Gofer's intent is durable (`users.deletion_pending=1`),
   and its worker recovers pending users at start and every 10 s (`internal/handler/user_deletion.go`).
   So Aura marks `mailboxes` done on 202 and does not poll. Cost if wrong: a Gofer that fails forever
   leaves a disabled, login-less user that Aura never sees; Gofer's admin console shows it, and the
   live run checks it.
4. **A removed subject cannot be imported again.**
   - *Protects:* a removed person's mailbox credentials re-entering Gofer and syncing again.
   - *From:* the PIM's hourly `GoferImport`, which still holds that tenant's accounts.
   - *Already contains it:* the import ledger, but only for pairs already imported.

   So the route writes the subject into a new fork table, `instance_removed_subjects`, and the import
   answers 410 `subject-removed` for it, after the ledger check. The ledger rows (`instance_imports`,
   no foreign key) stay. Cost: the PIM logs 410 hourly for that tenant until plan 3.
   Not covered: a run in flight when the purge starts holds a token that lives up to 15 minutes. Its
   next `mail__` call would recreate an empty Gofer user (no accounts, no login) through
   `EnsureExternalUser`. Task 1's run records whether that happens.
5. **The step runs right after the sandbox, in Purge only.** During the CLI's grace window the data is
   retained by design, and login is already blocked: Deactivate kills the Authula sessions, so the
   edge cannot mint an assertion.
6. **No secret means no step.** `mailboxPurgerFor` returns a true nil interface when
   `AURA_GOFER_ADMIN_SECRET` is empty, and logs one WARN at wiring. Without the secret Gofer's
   instance routes are off, so the call could never succeed, and failing the saga would block every
   removal on a dev host. Every appliance has it (`scripts/appliance_posture.sh`). Cost if wrong: an
   appliance missing the secret leaves Gofer users behind; the WARN names it.
7. **The provider grants are not revoked.** The PIM holds the same Google and Microsoft grants, minted
   with the same clients, and still runs. Gofer deletes its own sealed credentials
   (`gofer_mailbox_credentials`) and the user's store. The provider-side grant ends with the PIM in
   plan 3.
8. **Aura carries no per-MCP-server code, so Gofer gets no risk table, draft target or keywords.** The
   existing classifier (`mcpToolRisk` and `unsafeToRepeatBeyondAura` in
   `internal/agent/mcptools/bridge_risk.go`, unchanged) tiers every Gofer tool from its annotations:
   read-only is a read; a missing `DestructiveHint` or `DestructiveHint:true` is gated; a write that is
   neither idempotent nor closed-world is gated (D-107); anything else is a plain write. The approved
   tiers are reached by fixing the annotations in the fork, and the live step is what proves them in
   Aura. Plan 1's carried item, "D-107 puts approval cards on Gofer's non-destructive writes", closes
   the same way. The existing per-recipe tables in `bridge_risk.go` (calendar, WhatsApp, memory, CRM,
   Craft) contradict the rule. The next plan, "No per-MCP code in Aura", removes them (about 1,490
   LOC) and the dead code around them (about 470 LOC, `internal/pimsplit` included). This plan adds
   none and removes what it touches.
9. **The target tiers, approved by the operator on 2026-12-14** (17 read, 19 gated, 29 writes
   after Task 2's review; see the last paragraph):
   - **Read (17):** `list_accounts`, `list_folders`, `list_messages`, `read_message`,
     `search_messages`, `get_unread_summary`, `list_tags`, `list_identities`, `list_signatures`,
     `get_settings`, `list_calendars`, `list_events`, `read_event`, `search_contacts`, `read_contact`,
     `discover_account_settings`, `test_account_connection`.
   - **Gated (17):** `send_message`, `reply_to_message`, `forward_message`, `create_event`,
     `update_event`, `delete_event`, `respond_to_event` (they email guests or the organizer);
     `delete_messages` (can delete for good), `empty_folder`, `delete_folder`, `remove_account`,
     `delete_contact`, `discard_draft`, `delete_identity`, `delete_signature`, `delete_tag`;
     `mark_folder_read` (the PIM's bulk mark-read precedent, 2026-10-31 audit A3).
   - **Plain writes (31):** `move_messages`, `archive_messages`, `mark_spam`, `mark_messages`,
     `tag_messages`, `create_folder`, `rename_folder`, `move_folder`, `reorder_folders`,
     `set_folder_roles`, `rename_tag`, `set_appearance`, `add_account`, `update_account`,
     `set_account_services`, `set_account_color`, `set_account_signatures`, `reorder_accounts`,
     `set_shared_mailbox_enabled`, `rename_shared_mailbox`, `save_identity`, `set_default_identity`,
     `set_shared_identity_enabled`, `save_signature`, `save_draft`, `save_contact`,
     `subscribe_calendar`, `sync_accounts`, `sync_contacts_and_calendars`, `get_send_status`,
     `update_settings`.

   The rule: gate sends (anything that emails someone) and what cannot be undone. A move, Trash
   included, is recoverable and is not gated. This deliberately departs from the PIM's `move_email`
   row, whose reason (a move to Trash bypassing the delete gate) does not hold in Gofer, where
   `delete_messages` itself only moves to Trash unless `permanent`. `update_account` and
   `set_account_services` become plain writes, departing from spec section 9. `create_event` is gated
   as a whole even without guests, because a tier is per tool; accepted. Every tool that declares
   `recipient_fields` is gated, so the bridge keeps them all and the consent binds the recipients.

   **Changed after Task 2's review (operator, 2026-12-14).** `update_account` and
   `set_account_services` stay gated, as spec section 9 had them: both can make Gofer sign in with
   the stored mailbox password to a host or URL named in the call (a new IMAP/SMTP host; a
   `carddav_url` or `caldav_url`), so an injected instruction could send the password to an
   attacker's server. Their honest annotation is destructive (a non-additive update, in the MCP
   spec's words), idempotent and open-world (fork `0c978a36`). Final tally: 17 read, 19 gated, 29
   plain writes.
10. **Measured from the fork's code at `v0.27.0-aura.5`** (each annotation run through the
    classifier's rules by hand; no running stack):
    - Every target-gated tool is gated today except `mark_folder_read`: it shares
      `mcp_tools_manage.go:268`'s `changes` (closed-world, not destructive), so it is a plain write.
    - Nine target-writes are gated today, as open-world and not idempotent: the seven on
      `mcp_tools_accounts.go:371`'s `changes` (`add_account`, `update_account`,
      `set_shared_mailbox_enabled`, `rename_shared_mailbox`, `set_account_services`,
      `set_account_color`, `reorder_accounts`), plus `save_contact` (`mcp_tools_contacts.go:209`) and
      `subscribe_calendar` (`mcp_tools_manage.go:709`).
    - The other target-writes are already plain writes: `mcp_tools_manage.go`'s `changes` is
      closed-world, `mcp_tools_mail_write.go:189`'s `organize` is closed-world and idempotent, and
      the two sync tools are idempotent.

    What this does not prove: the tiers a running Aura assigns. Task 2's live step measures that.
11. **How the fork reads "open world", for all 65 tools.** The closed world is Gofer and the user's
    own mail, calendar and contact servers. The open world is anything else: recipients, guests and
    organizers, a third-party `.ics` feed, autodiscovery services. `IdempotentHint` is set only where
    repeating the call with the same arguments has no further effect. The fixes this gives:
    - accounts' `changes` becomes closed-world: those tools change Gofer's settings or the user's own
      server;
    - `save_contact` and `delete_contact` become closed-world: the user's own contacts;
      `delete_contact` stays gated by its `DestructiveHint`;
    - `mark_folder_read` gets its own annotation with `DestructiveHint:true`, which is honest: which
      mails were unread does not come back, a non-additive update;
    - `add_account` finds server settings from the address when none are given (its description,
      `mcp_tools_accounts.go:405`), which reaches autodiscovery services: it stays open-world. It
      becomes idempotent only if the handler refuses a second add of the same account;
    - `subscribe_calendar` fetches a third-party feed: it stays open-world. It becomes idempotent only
      if the subscriptions API keeps one subscription per URL.

    The implementer reads each handler before setting a hint. A tool with no honest annotation that
    makes it a plain write stays gated, and the verification file lists it for the operator as "gated
    by its honest annotation". `add_account` and `subscribe_calendar` are the expected candidates. No
    hint is chosen to reach a tier.
12. **The fork pins every tool's annotations.** One fork test lists all 65 tools with
    `readOnly`/`destructive`/`idempotent`/`openWorld`, and fails on any difference or on a tool
    missing from either side. An upstream merge that changes one annotation fails loudly in the fork,
    before an image exists.
13. **Gofer's sends get Aura's generic approval card, as they are.** No message-draft target, no
    `message_drafts` migration, no recipe branch in the cockpit or Telegram cards, no sender lookup.
    The generic card shows the call's own arguments, and they are what Gofer sends: `send_message`
    with a `draft_id` builds the message from the call's `to`/`cc`/`bcc`/`subject`/`body`, and the
    draft id only names the draft the send replaces (fork `mcp_tools_mail_write.go:726-737`,
    `handler.go:6842`; read 2026-12-14). `reply_to_message` shows the body and the message replied
    to; its recipients are that message's sender (and, for reply-all, its other addressees), people
    already in the operator's own thread. Threat: an injected mail asks for a reply that leaks data to
    its sender; the leak is the body, which the card shows. So no fork change. Task 2's live step
    records what the card shows for a reply.
14. **The order follows the nightly updates.** No pushed master may depend on `recipe:mail` before it
    is default-on, and nothing may withhold `calendar`'s mount while something still calls it. The
    email routes resolve the *mounted* PIM tool: `selfSendResolver.Resolve` and
    `scheduledMessageDrafts` call `Registry.ByTrustedRecipe` (`internal/agent/tools/spec.go:305`,
    `cmd/aura/serve_notify.go:57`, `cmd/aura/serve_scheduled_message.go:33`), which walks only the
    agent's registry. So:
    - `mail` becomes default-on in Task 2, with the annotation fixes that are its precondition;
    - the briefing (Task 3) stops naming tools;
    - Task 4 removes the email routes, the last system callers of a mounted `calendar` tool;
    - `calendar` is withheld last (Task 5).

    The chat-time PIM email draft (the agent calling `calendar__send_email`, and the draft card's sender
    lookup in `cmd/aura/serve_pim_senders.go`) also reads mounted PIM tools. It stays until Task 5,
    because the agent can still call `calendar__send_email` before it; after Task 5 it is unreachable,
    a pending PIM draft fails closed (Decision 21), and the next plan removes it with the PIM draft
    target. Cost: every appliance holds both tool sets from Task 2 until Task 5.
15. **Aura's email routes are removed, not moved to Gofer.**
    - **A mail to send later** is one gated `mail__send_message` call with `send_at`: approved when it
      is made, queued by Gofer, cancellable through `get_send_status`. No Aura scheduled task and no
      Aura email channel.
    - **A mail whose content is computed at send time** ("every morning at 8, mail me today's
      summary") is a scheduled task the agent runs with Gofer's tools. Its recipients are bound by
      consent at creation (`docs/superpowers/specs/2026-11-30-scheduled-task-consent-design.md`),
      through the `recipient_fields` Gofer declares.
    - **Notifications** go to Telegram and the cockpit, which stay the notification channels.
    - **Removed:** the `email` notify route (`internal/cron/notify.go`'s `RouteEmail` and its
      `selfSendRoutes` row, `notify_email.go`, `serve_notify.go`'s email case,
      `serve_notify_account.go`); the scheduled-message `email` channel
      (`serve_scheduled_message.go`'s row, `task_message.go`'s email payload and its account rule);
      the `email` value in the `task` tool's `notify` enum, in its delivery-choice directive, and in
      the cockpit's two route pickers. Scheduled messages stay, for WhatsApp.
16. **Existing rows follow the 0109 pattern: rows first, then the constraint.** One migration:
    - `scheduler_tasks.notify_route` and `pending_notifications.notify_route` `'email'` become
      `'stdout'`, the owning conversation in the cockpit. Telegram is not chosen, because it needs
      recipients the row does not hold;
    - `identity_profiles.default_notify` `'email'` becomes `''`, so the delivery-choice directive asks
      again;
    - an active, paused or pending-approval `kind='message'` task whose `payload->>'channel'='email'`
      is cancelled: its content was approved for the PIM's send and is not resent through another
      tool without a new approval;
    - the three CHECKs (0109's two, 0154's one) drop `'email'`. The down migration restores the CHECKs
      only.

    Task 4's Step 1 counts these rows on the VM before any code, and Step 8 tells the operator, by
    task label, what was converted and what was cancelled, with the `send_at` way to recreate a
    cancelled message.
17. **The briefing names no tool.** The skill asks the agent to read today's calendar and the unread
    mail, finding the tools with `tool_search`, and forbids writes, sends, marking mail read and
    opening a message, in words rather than tool names. No `mail__` keyword rows; the held-out query
    set and baseline existed only for keywords and are not built. If `tool_search` does not find
    Gofer's tools from Gofer's descriptions, the fix is those descriptions, in the fork. While both
    sets are mounted (Tasks 3 and 4) the briefing may read either; Task 5's live run requires `mail__`.
18. **The `calendar__` keyword rows go in Task 5, because the withhold makes them dead.** After it the
    agent never sees a `calendar__` tool. The same commit deletes the two PIM gates
    (`TestEveryPIMQueryFindsItsToolInTopFive`, `TestHeldOutPIMQueriesKeepTheirFloor`) and the
    `calendar__` gold rows (one in `gateCases`, `search_gate_test.go:166`; the blind eval's four;
    one in `bm25_variants_measure_test.go:46`), and re-dumps the deferred-manifest fixture with the
    new code (`aura toolpipe --manifest-json`). Their subject is gone; the evidence stays in git.
19. **Task 5 withholds `calendar` from the agent and keeps it in the runtime set.** The watch and the
    cockpit's PIM routes need the recipe *enabled*, not *mounted*: their token is
    `AccessToken("calendar")`, which reads only the runtime set's policies
    (`cmd/aura/mcp_oauth_provider.go:173`, `effectiveManagedMCPServer`), and the first-party keeper
    mints and renews grants for every self-issuable policy, mounted or not
    (`cmd/aura/mcp_first_party_grants.go`, `firstPartyMCPServers`; tokens live 15 minutes, the keeper
    ticks every 5). So disabling `calendar` would stop both. Task 5's Step 1 confirms the "enabled"
    half on the VM; the "not mounted" half shows only once the code withholds it, in Step 5.
    `mcpmanager.WithheldFromAgent(server)` is true for every `recipe:calendar` server, unconditionally;
    the boot mount and the live mount skip it; its policy, grant and renewal stay. The MCP board shows
    `calendar` enabled and not mounted, which is the truth. Temporary code, removed with the PIM in
    plan 3.
20. **No registry migration.** `injectDefaultOn` lets any explicit row win (D-09). If the VM holds an
    explicit `mail` disable from plans 1 and 2, the operator enables it in Task 2's run. A migration
    must not override an operator's explicit disable elsewhere.
21. **Rows keyed on `calendar__*` are not translated:** standing grants, approval policies,
    scheduled-task consents, and pending PIM email drafts. A grant on one tool never covers another
    (`internal/gateway/scope.go`), and a mapping from PIM verbs to Gofer verbs would be a guess. After
    Task 5 they are inert: a pending PIM draft or a consented PIM send fails closed. Task 5's Step 1
    counts them; an `ask` or `deny` policy on a `calendar__` tool would be silently lost, so if one
    exists the task stops for the operator.
22. **The chat's rich previews for mail reads are not in this plan.** `internal/agent/display` renders
    PIM reads as tables; Gofer's reads fall back to the generic card. Task 3's run records whether that
    card is readable.
23. **A send through Gofer is queued, not delivered.** Gofer's `send_message` answers
    `status: "sending"` (or waiting, with `send_at`); Gofer's sender delivers and retries it. Live steps
    check arrival in the recipient's mailbox, not the tool's answer.
24. **No task is merged.** Each of the six has its own live check.
25. **Posta wears the cockpit's look, light and dark (operator, 2026-12-14; Task 6).** Inventory:
    Gofer already ships styles as shadcn CSS variables under `[data-theme="<style>"]`
    (`assets/css/themes/classic.css`, `minimal.css`, `express.css`), with a light/dark mode
    (`prefs.theme`) and a style (`prefs.theme_style`, choices `classic`, `minimal`, `express`). The
    cockpit uses the same shadcn token names (`web/src/styles/shadcn.css`), keeps its mode in
    `localStorage` under `aura.theme`, and shows Posta in a same-origin iframe
    (`web/src/mail/PostaWorkspace.tsx`, `src="/MailClient/"`). So:
    - the fork adds a built-in style `aura` (`assets/css/themes/aura.css`), its light and dark
      values copied from the cockpit's tokens, blue accent included (memory: the cockpit's palette is
      blue, not graphite); it joins `ThemeStyle`'s choices;
    - in managed mode (an edge issuer configured) the default style is `aura`, and the mode follows
      the cockpit: Gofer's page reads `aura.theme` and listens to the `storage` event, so a toggle in
      the cockpit repaints Posta without a reload. A person's own explicit style choice in Gofer still
      wins; the mode is not saved into Gofer's preferences;
    - Aura adds no code: same origin makes the key readable. The coupling lives in the fork, which is
      fork-only like the instance routes.

## File structure

- **Fork, Task 1:** `internal/auth/instance_user_deletion.go`, `_test.go` (new), with the shared
  mark-pending helper out of `admin_user_deletion.go` (349 LOC); `contracts.go`
  (`AuthEventReasonInstanceAction`); `internal/handler/instance_users.go`, `_test.go` (new);
  `instance_routes.go` (105 LOC): one route line; `admin_users.go` (1065 LOC, upstream's size, not
  ours to split): the owned enqueue in `startUserDeletion` moves into a shared helper;
  `instance_import.go` (326 LOC): the 410; `internal/mailauth/instance_imports.go`: the
  `instance_removed_subjects` table; `docs/mcp.md`.
- **Fork, Task 2:** `internal/handler/mcp_tools_accounts.go`, `mcp_tools_contacts.go`,
  `mcp_tools_manage.go` (annotations only); `internal/handler/mcp_tool_annotations_test.go` (new).
- **Aura, Task 1:** `internal/agui/deprovision.go` (432 LOC → about 450), `saga_journal.go`,
  `deprovision_mail_test.go` (new); `internal/pimprovider/gofer_users.go`, `_test.go` (new), sharing
  one request helper with `gofer.go` (114 LOC); `cmd/aura/serve_deprovision_mail.go`, `_test.go` (new);
  `cmd/aura/serve_provisioning.go` (588 LOC, at the cap: one field line, no more); `compose.yaml`,
  `scripts/payload_manifest.txt`.
- **Aura, Task 2:** `internal/mcp/manager/runtimeset.go`, `catalog.go`; `cmd/aura/serve_governance.go`;
  `compose.yaml` (the pin and the `aura-gofer` comment), `scripts/payload_manifest.txt`.
- **Aura, Task 3:** `internal/skills/embed/briefing-aura/SKILL.md` and its test.
- **Aura, Task 4:**
  - deleted: `internal/cron/notify_email.go` (29 LOC), `cmd/aura/serve_notify_account.go` (79 LOC)
    and their tests;
  - `internal/cron/notify.go` (226 LOC), `cmd/aura/serve_notify.go` (122 LOC),
    `cmd/aura/serve_scheduled_message.go` (52 LOC);
  - `internal/agent/tools/task.go` (453 LOC), `task_message.go` (213 LOC), `task_directives.go`;
  - `internal/db/migrations/<next>_drop_email_route.{up,down}.sql`;
  - `web/src/governance/SchedulerEditDialog.tsx`, `web/src/settings/ProfilePanel.tsx`,
    `web/src/settings/profileApi.ts`, and their tests.
- **Aura, Task 5:** `internal/mcp/manager/runtimeset.go` and its test, `catalog.go` (comment);
  `cmd/aura/main_mcp.go`; `cmd/aura/mcp_live_mount.go` (529 LOC: two call lines only);
  `internal/agent/tools/mail_watch.go`; `internal/agent/tools/search_keywords.go`,
  `search_gate_test.go`, `search_keywords_measure_test.go`, `bm25_variants_measure_test.go`,
  `testdata/deferred_manifest.json`; `cmd/aura/gateway_grants.go` and `internal/gateway/scope.go`
  (text examples naming `calendar__` tools).

---

### Task 1: Removing an identity removes its Gofer user

**Interfaces (fork), produced:**
- `func (m *Manager) PrepareInstanceUserDeletion(ctx context.Context, issuer, subject string) (*PrepareAdministratorUserDeletionResult, error)`.
  It returns `ErrInstanceUserAbsent` when no `auth_identities` row links (issuer, subject), and
  `ErrAdministratorUserDeletionTargetInvalid` for an administrator, the setup owner or a non-webmail user.
- `const AuthEventReasonInstanceAction AuthEventReason = "instance_action"`.
- `func (h *Handler) handleInstanceUserDelete(w http.ResponseWriter, r *http.Request)`, registered in
  `RegisterInstanceRoutes`.
- `func (s *UserCredentials) MarkSubjectRemoved(ctx context.Context, subject string) error` and
  `SubjectRemoved(ctx context.Context, subject string) (bool, error)`.

**Interfaces (Aura), produced:**
- `type MailboxPurger interface { PurgeMailboxes(ctx context.Context, identityID string) error }`, and
  `DeprovisionDeps.Mailboxes`.
- `func (g *GoferApps) PurgeMailboxes(ctx context.Context, identityID string) error`: 202 and 200 are
  success; any other status is an error naming the status, never the secret.
- `func mailboxPurgerFor(cfg *config.Config) agui.MailboxPurger`: a true nil without the secret.

- [x] **Step 0: Fork alignment.** `git fetch upstream` and count the commits behind. If any, align
  first as its own commit, with the fork suite green.
- [x] **Step 1: Fork, failing tests.**
  - `internal/auth/instance_user_deletion_test.go`:
    - `TestPrepareInstanceUserDeletionMarksActiveUser`: an active webmail user linked as (issuer,
      subject). After the call: `status='disabled'` and its sessions revoked; `deletion_pending=1`
      and `deletion_started_by` is the user's own id; one `auth_events` row `user_deletion_started`
      with reason `instance_action`; the per-user store is `removing`.
    - `TestPrepareInstanceUserDeletionAbsentSubject`: `ErrInstanceUserAbsent`, and no row changes.
    - `TestPrepareInstanceUserDeletionRefusesAdministratorAndOwner`.
    - `TestPrepareInstanceUserDeletionResumes`: a second call gives `Resumed == true` and no second event.
  - `internal/handler/instance_users_test.go`, on the managed fixture:
    - `TestInstanceDeleteUserRemovesEverything`: a user made by `EnsureExternalUser` with the edge
      issuer, holding one imported IMAP account. The DELETE answers 202. After the worker drains: no
      `users` and no `auth_identities` row; no `gofer_mailbox_credentials` row for the account;
      `gofer_user_store_directory.state='removed'` and the store file gone; the `instance_imports`
      row still there.
    - `TestInstanceDeleteUserSurvivesRestart`: intent committed, the worker never run, then a fresh
      handler's `StartUserDeletionCleanup` completes the deletion.
    - `TestInstanceDeleteUserIsIdempotent`: an unknown subject answers 200 `absent`; two DELETEs while
      pending both answer 202; after completion, 200 `absent`.
    - `TestInstanceDeleteUserGuards`, a table: no secret 404, a wrong secret 401, a non-UUID subject
      400, an administrator target 409.
    - `TestInstanceDeleteUserLeavesOthers`: a second subject's user, accounts and store are untouched.
    - `TestImportRefusesRemovedSubject`: after the deletion, an import with a new `source_id` answers
      410 `subject-removed` and creates no user; the old `source_id` answers 200 `already-imported`.
- [x] **Step 2: Run** in WSL:
  `go test -race -count=1 -run 'PrepareInstanceUserDeletion' ./internal/auth/` and
  `go test -race -count=1 -run 'InstanceDeleteUser|ImportRefusesRemovedSubject' ./internal/handler/`.
  Expected: FAIL.
- [x] **Step 3: Fork, implement.** The handler resolves the issuer with `h.edgeVerifier()`, as the
  import does. The order of its writes is the one thing the signatures do not fix:
  1. write the tombstone first, so a crash leaves a tombstone and a retry resumes;
  2. call `PrepareInstanceUserDeletion`;
  3. stop the user's IMAP and enqueue the owned removal job through the helper shared with
     `startUserDeletion`. `errUserRemovalBusy` still answers 202: the intent is durable and the
     recovery pass picks it up.

  Document the route in `docs/mcp.md`. Run Step 2's commands and expect PASS (only
  the changed code's tests, by `-run`; the full suite is CI's). Commit.
- [x] **Step 4: Aura, failing tests.**
  - `internal/agui/deprovision_mail_test.go`:
    - `TestPurgeRemovesMailboxesAfterSandbox`: the recorded order is `scheduled_tasks`, `sandbox`,
      `mailboxes`, `conversations`.
    - `TestPurgeMailboxFailureResumes`: the first `PurgeMailboxes` fails, so Purge returns the error and
      `conversations` is not called. A second Purge skips `sandbox` (journal done), calls
      `PurgeMailboxes` again, and completes.
    - `TestPurgeWithoutMailboxPurgerSkipsStep`: a nil port writes no `mailboxes` journal row.
  - `internal/pimprovider/gofer_users_test.go`:
    - `TestGoferPurgeMailboxesSendsSecretAndSubject`: the server sees `DELETE` on
      `/MailClient/instance/users/<uuid>` with the header; 202 and 200 both return nil.
    - `TestGoferPurgeMailboxesRefusalIsError`: 401, 409 and 500 each return an error that holds the
      status and not the secret.
  - `cmd/aura/serve_deprovision_mail_test.go`:
    - `TestMailboxPurgerForIsTrueNilWithoutSecret`: `mailboxPurgerFor(&config.Config{}) == nil` as an
      interface.
    - `TestDeprovisionDepsWiresMailboxes`: with the secret set, `Mailboxes` is non-nil.
- [x] **Step 5: Run** `go test -race -count=1 -run 'PurgeRemovesMailboxes|PurgeMailboxFailure|PurgeWithoutMailbox' ./internal/agui/`,
  then the `pimprovider` and `cmd/aura` names likewise. Expected: FAIL.
- [x] **Step 6: Aura, implement.** The step goes in `Purge` right after `sagaStepSandbox`, and the
  header comment's plane list is updated. Wire `Mailboxes: mailboxPurgerFor(chat.cfg)` in
  `deprovisionDeps`. Run Step 5's commands and expect PASS. Commit.
- [x] **Step 7: Controller.** Push the fork branch and tag `v0.27.0-aura.6`. Pin it in `compose.yaml`
  by tag and digest, run `make payload-manifest` as its own commit, and push.
- [x] **Step 8: Live.**
  1. *Before.* Through Gofer's loopback admin door, record that the test identity has a Gofer user and
     how many accounts it holds. With `docker exec aura-gofer`, record that its store file
     `gofer.db.users/<uuid>.db` exists.
  2. *Remove.* In the cockpit, Impostazioni → Identità e permessi, remove
     `551a918c-a775-499f-9c5e-f5d0f5aac585`. Expected: 200, and `aura.provisioning_saga` holds
     `kind=deprovision, step=mailboxes, status=done`.
  3. *Within a minute.* The admin console no longer lists the user, the store file is gone, and no
     `gofer_mailbox_credentials` row names its accounts.
  4. *The PIM's next hourly run.* No Gofer user reappears for that subject. The PIM log shows `410` or
     nothing for that tenant.
  5. *The operator.* Their own Posta still reads, with every account.
  6. Record in the verification file, then stop. Amend prd.md §3 with the measured removal, citing
     date and evidence.

### Task 2: Gofer's tools carry honest annotations, and `mail` is default-on

**Interfaces (fork), produced:** honest annotations per Decision 11, and
`TestMCPToolAnnotationsArePinned` in `internal/handler/mcp_tool_annotations_test.go`: a table of all
65 tool names to `{readOnly, destructive, idempotent, openWorld}`, compared with what the MCP server
actually registers.

**Interfaces (Aura), produced:** `containerDefaultOnRecipes` gains `MailServerName`;
`governanceVisibleContainerRecipes` gains `"mail"`; `catalog.go` uses `mcp.SourceRecipeMail` in
place of its two literals (plan 1's carried minor).

- [x] **Step 0: Fork alignment,** as in Task 1.
- [x] **Step 1: Fork, failing test.** `TestMCPToolAnnotationsArePinned` holds the annotations Decision
  11 sets. It fails on any difference, and names a tool served but not listed, or listed but not
  served. Before writing each row, read the tool's handler: for `add_account`, whether a second add
  of the same account is refused; for `subscribe_calendar`, whether the subscriptions API keeps one
  subscription per URL. Record both answers in the commit message.
- [x] **Step 2: Run** `go test -race -count=1 -run 'TestMCPToolAnnotationsArePinned' ./internal/handler/`.
  Expected: FAIL on the rows Decision 11 changes, and on nothing else.
- [x] **Step 3: Fork, implement.** Change only those annotations; `mark_folder_read` gets its own
  value instead of the shared `changes`. Run Step 2 and expect PASS (only the
  changed code's tests). Commit, and open the upstream PR with this commit only.
- [x] **Step 4: Aura, failing tests.** `internal/mcp/manager`: `TestMailDefaultOnInContainer` (with
  `AURA_IN_CONTAINER=1` and an empty doc, both `mail` and `calendar` are in the policies) and
  `TestExplicitMailDisableStillWins`. `cmd/aura`: `TestGovernanceShowsMailRecipe`.
- [x] **Step 5: Run** each package's names with `-run`. Expected: FAIL.
- [x] **Step 6: Aura, implement.** The default-on and governance lists, the catalog literal, and the
  `compose.yaml` comment on `aura-gofer` ("not default-on"). Run Step 5 and expect PASS. Commit.
- [x] **Step 7: Controller.** Push the fork branch and tag `v0.27.0-aura.7`. Pin it in `compose.yaml`
  by tag and digest, run `make payload-manifest` as its own commit, and push.
- [x] **Step 8: Live.** This is what proves the tiers in Aura. Every step passes only on `mail__…`.
  1. After the update, the boot log has `mcp mounted server=mail`. If the VM holds an explicit `mail`
     disable from plans 1 and 2, the operator enables it on the MCP board first (Decision 20). The
     board lists `mail` among the governed recipes.
  2. In chat: "send an `[aura-misura]` mail from my Outlook account in Posta to my own Gmail". The call
     is `mail__send_message` and raises the generic approval card; approved, the mail arrives.
  3. "Move that mail to Trash" raises NO card (`mail__move_messages`). "Move it back to the inbox"
     raises none, and the message is back in the inbox.
  4. "Delete it" raises a card (`mail__delete_messages`), declined.
  5. "Mark all of the `[aura-misura]` folder read" raises a card (`mail__mark_folder_read`), declined.
  6. Raise none: "mark it read", "archive it", "create a folder `[aura-misura]`", "save this contact",
     "change my Outlook account's color" (then back).
  7. "Reply to it" raises the card for `mail__reply_to_message`, declined. Record what the card shows
     about the recipients (Decision 13's open item).
  8. Each tool Decision 11 leaves gated against its target (expected: `add_account`,
     `subscribe_calendar`) is listed in the verification file as "gated by its honest annotation".
  9. Delete the test mail, folder and contact through their cards. Record every card approved, then
     stop. Amend prd.md §5 with the tiers and how they are reached.

### Task 3: The briefing names no tool

The skill today loads `select:board,calendar__get_calendar_events,calendar__get_emails` and forbids
`calendar__` tools by name (`internal/skills/embed/briefing-aura/SKILL.md`). After this task:
- "The three reads" asks for the board (`board` is Aura's own tool and stays named), today's calendar
  events and the unread mail in the inbox, loading the mail and calendar tools with `tool_search` in
  the operator's words, in parallel;
- the skip line becomes "When `tool_search` finds no mail or calendar tool, no mailbox is connected";
- "Forbidden" says, in words: no write to the board, the calendar or the mail; no send; nothing that
  marks mail read; no opening a message, the briefing works from the list it read.

- [ ] **Step 1: Failing test.** `internal/skills`: `TestBriefingSkillNamesNoMCPTool`: `SKILL.md`
  holds no `calendar__` and no `mail__`, and still names `board` and `tool_search`.
- [ ] **Step 2: Run** `go test -race -count=1 -run 'TestBriefingSkillNamesNoMCPTool' ./internal/skills/`.
  Expected: FAIL.
- [ ] **Step 3: Implement.** Rewrite the two sections. Run Step 2 and expect PASS. Commit, then push.
- [ ] **Step 4: Live.**
  1. Run the scheduled briefing now. Its events match Posta's calendar for today, and its unread mail
     matches Posta's inbox. Record which family it read through (both are mounted until Task 5) and
     its `tool_search` queries.
  2. Record whether the generic card renders Gofer's reads legibly (Decision 22).
  3. Record, then stop.

### Task 4: Aura's email routes are removed

**Interfaces, removed:** `cron.RouteEmail`, `selfSendRoutes[RouteEmail]`, `emailArgs`,
`pimSelfSendTool`, `sendingAccountFor`, `scheduledMessageChannels["email"]`, the email branch of
`messagePayload` (`To`, `Account`, `Subject`, `errMessageNeedsAccount`), and `"email"` in the
`task` tool's `notify` enum and delivery-choice directive.

- [ ] **Step 1: Count on the lab VM before any code**, read-only, with the operator's go-ahead:
  - `aura.scheduler_tasks` with `notify_route='email'`, by `kind` and `status`;
  - `aura.pending_notifications` with `notify_route='email'`;
  - `aura.identity_profiles` with `default_notify='email'`;
  - `kind='message'` tasks with `payload->>'channel'='email'`, by `status`, with their labels.

  Record counts and labels only. They are the "before" of Step 8.
- [ ] **Step 2: Failing tests.**
  - `internal/cron`: `TestNotifyRouteRejectsEmail`: `ValidNotifyRoute("email")` is false, and
    `selfSendRoutes` has no email row.
  - `internal/agent/tools`: `TestTaskNotifyEnumHasNoEmail` (the schema and the directive's choices);
    `TestScheduledMessageRefusesEmailChannel`: a `kind=message` with `channel=email` is refused with
    an error that points to `send_at` on the mail tool, in words, naming no tool.
  - `cmd/aura`: `TestScheduledMessageChannelsWhatsAppOnly`.
  - `internal/db` (`db_integration`): `TestEmailRouteMigrationConvertsRows`. Seeded rows: a task and a
    pending notification on `email` become `stdout`; a profile's `email` default becomes `''`; an
    active email message task becomes `cancelled`, a WhatsApp one is untouched; after the migration
    an insert with `email` is refused by each CHECK; the down migration accepts it again.
  - `web/src/governance/SchedulerEditDialog.test.tsx` and `web/src/settings/ProfilePanel.test.tsx`:
    neither picker offers "Email".
- [ ] **Step 3: Run** each package's names with `-run`, and the two web specs. Expected: FAIL.
- [ ] **Step 4: Implement.** Delete the files and branches the interfaces list; write the migration
  (Decision 16); update the `task` description text so a later mail is a mail send with `send_at` and
  a computed one is a scheduled agent job. Run Step 3 and expect PASS. Commit, then push.
- [ ] **Step 5: Live, a mail sent later.** In chat: "mail my own Gmail `[aura-misura]` in 4 minutes".
  The agent calls `mail__send_message` with `send_at` four minutes ahead: one approval card, approved.
  `mail__get_send_status` shows it waiting. The mail arrives at that time, not before.
- [ ] **Step 6: Live, a mail computed at send time.** In chat: "in 3 minutes, mail my own Gmail how
  many unread mails I have". The task is created with its consent card naming the Gmail address. At
  run time the agent reads the count and calls `mail__send_message` with no new card; the mail
  arrives with the count of that moment.
- [ ] **Step 7: Live, notifications.** The cockpit's scheduler editor and profile panel offer no
  "Email". A one-shot `agent_job` at now+2 min notifying the cockpit delivers there.
- [ ] **Step 8: Live, the rows.** Re-run Step 1's counts: no `email` row is left. Tell the operator, by
  task label, which tasks now notify in the cockpit, which profile defaults were cleared, and which
  scheduled email messages were cancelled, with how to recreate each through `send_at`. Delete the
  test mails. Record, then stop. Amend prd.md §13.

### Task 5: The calendar recipe is withheld from the agent

**Interfaces, produced:**
- `func WithheldFromAgent(server mcp.ManagedServer) bool` in `internal/mcp/manager/runtimeset.go`,
  true for every `recipe:calendar` server (Decision 19).

- [ ] **Step 1: Measure on the lab VM before any code.** With the operator's go-ahead:
  1. **The registry.** Record `aura mcp list`: the `mail` and `calendar` rows and the active profile.
  2. **Rows keyed on the PIM.** Count, read-only, the standing grants, approval policies,
     scheduled-task consent subjects and pending `message_drafts` that name `calendar__` or
     `recipe:calendar`. Record counts only. If any `ask` or `deny` policy names a `calendar__` tool,
     stop and bring it to the operator (Decision 21).
  3. **The "enabled" half.** Disable `calendar` from the board for one watch tick (at most 5 minutes).
     Read the `pim_watch` log line and open Impostazioni's PIM accounts, then re-enable. This separates
     "needs the recipe enabled" from "needs only the PIM container"; it cannot separate "enabled" from
     "mounted", which Step 5 shows.

  Expected outcomes:
  - **A (the code's prediction).** The tick fails with
    `MCP server "calendar" is not configured or is disabled`, and the accounts panel answers
    "calendar authorization required". Go to Step 2 as written.
  - **B.** The watch and the panel keep working while disabled. Then Step 2 drops
    `WithheldFromAgent`: `calendar` leaves `containerDefaultOnRecipes` and the governance list, and its
    VM row is disabled by the operator's click. Record why A did not hold.
- [ ] **Step 2: Failing tests (outcome A).**
  - `internal/mcp/manager`: `TestCalendarWithheldFromAgent`: true for the catalog's `calendar` recipe,
    false for `mail`, `memory` and `whatsapp`.
  - `cmd/aura`:
    - `TestBootMountWithholdsCalendarWhileMailIsOn`: the fake `openBootMount` never sees `calendar`.
    - `TestLiveMountWithholdsCalendar`: `MountNow` on `calendar` mounts nothing and logs one INFO.
    - `TestCalendarGrantStillResolvesWhileWithheld`: with `calendar` withheld and never mounted, the
      keeper's `EnsureNow` (fake issuer, one active identity) mints a `calendar` grant, and
      `mcpAuthService.AccessToken(ctx, "calendar")` returns that token.
  - `internal/agent/tools`: `TestMailWatchAccountIDNamesNoTool`: the `account_id` description names
    no tool, because the PIM's ids are not Gofer's. It reads "as status or a notification record
    names it". The deletions of Decision 18 are made in the same step, and the re-dumped fixture's
    readers (`search_keywords_test.go`, `search_always_loaded_test.go`, `relay_texts_test.go`) run
    with `-run` on their own names.
- [ ] **Step 3: Run** each package's names with `-run`. Expected: FAIL.
- [ ] **Step 4: Implement.** The predicate is called in `main_mcp.go`'s boot loop and in
  `mcp_live_mount.go`'s reconcile and `MountNow`. The catalog and runtimeset comments say `calendar`
  stays only for the watch and the cockpit's PIM routes until plan 3. The `calendar__` keyword rows
  go; the text examples in `gateway_grants.go:30` and `scope.go:41` name a `mail__` tool. Run Step 3
  and expect PASS. Commit, then push.
- [ ] **Step 5: Live.**
  1. Update the VM through its updater. The boot log has `mcp mounted server=mail`, one withheld INFO
     for `calendar`, and no `mcp mounted server=calendar`.
  2. In chat, `tool_search` for "leggi la posta non letta" ranks a `mail__` tool in the top 3. If it
     does not, record the ranking: the fix is Gofer's descriptions (Decision 17).
  3. Run the scheduled briefing: its reads are `mail__` only and match Posta.
  4. At least 20 minutes after the boot, past one 15-minute token lifetime, so a token minted before
     the update cannot carry it: the keeper's log shows a `calendar` renewal; a watch tick and the next
     `pim_digest` run; the digest reaches the operator's notification channel.
  5. The cockpit's PIM accounts panel still lists the accounts.
  6. Write the verification file's verdict and its "what this does not prove" section: a work or
     school Microsoft account; an appliance whose `mail` row is explicitly disabled; a removal while
     Gofer is down for longer than one retry; Gofer's descriptions for every query an operator may
     phrase.
  7. Amend prd.md §13, citing the date and the evidence. Stop.

### Task 6: Posta wears the cockpit's look, light and dark

**Interfaces (fork), produced:** style `aura` in `assets/css/themes/aura.css` (light block under
`[data-theme="aura"]`, dark block under the selector Gofer's other styles use for dark); `"aura"` in
`policy.ThemeStyle`'s choices; in managed mode the default style is `aura` and the page follows
`localStorage["aura.theme"]` (`light` or `dark`) at load and on `storage` events.

- [ ] **Step 0: Fork alignment,** as in Task 1.
- [ ] **Step 1: Fork, failing tests.**
  - `TestManagedModeDefaultsToAuraStyle`: a managed fixture's first page renders with
    `data-theme="aura"`; a person who chose `classic` keeps `classic`.
  - `TestStandaloneDefaultStyleUnchanged`: with no edge issuer the default stays `classic`.
  - `TestAuraStyleCoversEveryToken`: every CSS variable `classic.css` sets, in light and in dark, is
    set by `aura.css` too.
- [ ] **Step 2: Run** them in WSL with `-run`. Expected: FAIL.
- [ ] **Step 3: Fork, implement.** Copy the token values from Aura's `web/src/styles/shadcn.css`
  (light and dark) into `aura.css`, by token name; a token Gofer has and the cockpit lacks takes the
  nearest cockpit token, named in a comment. The mode script runs before first paint (no flash),
  reads `aura.theme` only in managed mode, and ignores any other value. Run Step 2 and expect PASS,
  with no full-suite run. Commit. Controller: tag the next `v0.27.0-aura.N`, pin it in `compose.yaml`
  with `make payload-manifest`, push.
- [ ] **Step 4: Live, in the operator's Chrome.**
  1. After the update, Posta in the cockpit has the cockpit's colours: screenshots of the cockpit and
     of Posta side by side, light and dark.
  2. Toggle the cockpit's mode: Posta repaints without a reload.
  3. The message body, the composer and the settings page are readable in both modes.
  4. Record in the verification file, then stop.


- **Spec coverage.** Section 7: Task 2 (tiers from the fork's annotations; every tool with
  `recipient_fields` is gated, so the consent binds them). The spec's draft-target row is dropped by
  the operator's rule of 2026-12-14 (Decision 13). Section 8: the PIM keeps running; its removal is
  plan 3. Section 9, "Identity deletion": Task 1. "## Plans" item 4: Task 2, and Task 4 for the
  scheduled sends.
- **Plan 1's carried items closed in Task 2:** the tiers before default-on (now the fork's
  annotations), D-107 cards on writes, the catalog literal.
- **Per-MCP code:** this plan adds none in Aura. It removes the email routes' PIM self-send and the
  `calendar__` keyword rows; the per-recipe tables, the PIM draft target and its sender lookup are the
  next plan's.
