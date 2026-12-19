# Remove the PIM: Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Aura has no PIM left: no `aura-pim-mcp` container, no `calendar` recipe, no PIM watch,
no PIM connect flow in the cockpit. Mail, calendar and contacts reach the agent only through Gofer.
The admin keeps one panel, "App OAuth dei provider", in Impostazioni → Posta e calendario.

**Architecture:**
- Four deletions, ordered so that the build stays green after each task, and each one checked
  live on the lab VM:
  - the cockpit's PIM surfaces;
  - the PIM watch and its tables;
  - the `calendar` recipe with everything keyed on it;
  - the container with its CI and scripts.
- Very little is moved, and nothing new is built. What moves:
  - the identity's language and zone helper, which quiet hours, mail alerts and memory tidy read;
  - a few shared helpers that live in files being deleted;
  - the provider-apps panel and its API, renamed off "pim".
- The provider apps keep their table and their encryption key, because Gofer still receives them
  from Aura.

**Tech Stack:** Go 1.27, Postgres (`aura.*`, sqlc), React and i18next, docker compose, the
appliance updater (`deploy/aura-image-update.sh`), GitHub Actions.

**Spec:**
- [docs/superpowers/specs/2026-12-02-gofer-replaces-pim-design.md](../specs/2026-12-02-gofer-replaces-pim-design.md),
  §8 "Migration and retirement" and "Plans" item 4, as amended on 2026-12-09 ("plan 4 also removes
  the cockpit's PIM connect flows").
- [docs/superpowers/specs/2026-12-16-important-mail-alerts-design.md](../specs/2026-12-16-important-mail-alerts-design.md),
  "What goes" (the PIM watch removal, that spec's plan 3, folded in here).
- The two inventories this plan was written from (2026-12-19, at `ee6831396`) were read-only
  sweeps of every file that names the PIM. Their verdicts are folded into the tasks below.

## Global Constraints

- **Keep verbatim:** the table `aura.pim_provider_app` and its HKDF info string
  `aura-pim-provider-app-key-v1` (`internal/pimprovider/store.go:17`). Changing either makes every
  stored client secret undecryptable.
- **Must keep working:**
  - the Gofer recipe `mail` (`mcp.SourceRecipeMail`, `mcpmanager.MailServerName`);
  - `internal/mailalert`, `internal/decide`, `GOOGLE_OAUTH_RELAY_URL`, `AURA_GOFER_ADMIN_SECRET`;
  - `agui/auth_refusal.go`'s mail consent return;
  - the WhatsApp draft target in `internal/messagedrafts`;
  - `agent.WatchRecordSource` (its string is part of the prompt frame, so it is not renamed).
- **Migration numbers** are taken at landing: `ls internal/db/migrations | tail -1`, then the next
  one. Never copy a number from this plan.
- **The cron kinds and their tasks ship together.** The commit that removes the `pim_watch` and
  `pim_digest` handlers carries the migration that deletes their tasks and narrows the kind CHECK.
  A task with no handler fails on every tick.
- **Repo-reading tests move in the same commit.** A test that reads a repo file (compose, ci.yml,
  the updater, the mutation gate, the coverage policy, `stryker.config.json`) changes together
  with that file.
- **Generated and counted files are regenerated, never edited by hand:** `sqlc`,
  `internal/agent/tools/testdata/deferred_manifest.json`, `internal/webui/dist`. Before changing a
  counted list, grep the tagged tests that count it.
- **Size and dead code:** no file above 600 lines, and no dead code left behind. Every file touched
  loses its PIM comments.
- **No new code and no new env var** beyond the moves named here.
- **Copy:** in Italian the surface is "Posta" (in English, "Mail").
- **Text on the VM:** `[aura-misura]` only, between the operator's own addresses, trashed
  afterwards.

## Review Focus

1. **An install that never ran the PIM.** The migrations, the updater and the cockpit must work
   when `aura-pim-mcp`, its volume, its tasks or its registry row are absent. Every removal is
   "if present".
2. **A member who is not an admin** opens Impostazioni → Posta e calendario. They see the alerts
   and the link to Posta, and never the provider apps or their values. The GET of the provider
   apps returns only `configured` to them, as it does today.
3. **Provider apps saved before the rename** are still read and pushed to Gofer at boot. The
   secret stays sealed, and a save with the secret empty keeps the stored one.
4. **The updater on a machine with the PIM still running.** It removes the container and the
   volume `aura_aura-pim-data` once, and a second run is a no-op. A record file that still names
   the PIM does not break the MCP restart logic.
5. **Quiet hours, mail alerts and memory tidy** read the same zone and language as before the
   move. That means the Profile zone, then the deployment zone, then UTC, including when the
   pool or the config is nil.

## Decisions taken while writing this plan

- **Muse (UX check, 2026-12-19).** Asked in the operator's Chrome, Muse said two things:
  - **Linking an account:** a connect card in chat when needed, plus a list of connectors in
    settings.
  - **App credentials:** they sit in a separate admin section, apart from the account list, and
    the secret is never shown again after saving.

  Aura already matches this:
  - Posta lists the accounts, and the agent can add one through Gofer's `add_account`.
  - The provider-apps panel becomes its own admin-only block in Impostazioni → Posta e
    calendario, under the alerts.
  - The secret is never prefilled.
- **LibreChat / Hermes:** nothing to compare. This removes an internal backend and designs no
  behaviour.
- **The cockpit's "Aggiungi account" goes, not moves** (operator, 2026-12-19, after seeing Gofer's
  own). Posta → Impostazioni → Account offers IMAP/SMTP, Gmail, Outlook, iCloud and JMAP. The
  cockpit pane keeps one link, to `/MailClient/settings/accounts`.
- **The agent's calendar and contact tools need no move.** Gofer's `mail` mount already exposes
  them, with no filter:
  - calendar: `list_events`, `read_event`, `create_event`, `update_event`, `delete_event`,
    `respond_to_event`, `list_calendars`, `subscribe_calendar`;
  - contacts: `search_contacts`, `read_contact`, `save_contact`, `delete_contact`.

  The `calendar` recipe has been disabled on the VM since 2026-12-13.
- **Email drafts go.** `internal/messagedrafts`' email path is keyed on `recipe:calendar`. Its
  last use was a draft on 2026-12-12, and since 2026-12-13 mail sends have gone through Gofer's
  approval cards, which show every value. Gofer has `save_draft` and scheduled sends for the rest.
  The old rows stay as history; no CHECK is narrowed.
- **The data volume `aura-pim-data` is deleted by the updater together with the container**
  (operator, 2026-12-19). Before release, the VM check confirms that Posta holds every account.
- **Renames:**
  - `internal/pimprovider` becomes `internal/providerapp`.
  - Route `/api/connect/pim/providers[/{provider}]` becomes `/api/mail/provider-apps[/{provider}]`,
    next to `/api/mail/edge-identity`.
  - The panel moves to `web/src/settings/mail/providerApps/`, with its keys under
    `settings.mail.providerApps.*`.

  The table and the HKDF string keep their names (Global Constraints).
- **Ruling 17 of the alerts plan** (the CLI opens memory by name) is resolved in Task 2. The memory
  mount is found with `mcp.IsSharedAdminGoverned` over the managed set, as `cmd/aura/main_mcp.go`
  does.
- **Deleted with their only user:** `internal/examplebank` (used only by the watch's centroid),
  `internal/pimsplit` (a one-shot rewrite of PIM tool names, run by `aura db migrate`), and their
  mutation scopes and coverage rows. The table `aura.data_upgrades` stays: it is generic and tiny.
- **The repo has no required checks** (`gh api …/branches/master/protection` answers 404, checked
  2026-12-19), so removing CI jobs touches no GitHub setting.
- **Not in this plan:**
  - a Gofer live test replacing the PIM ones;
  - renaming the generic `pim__*` and `calendar__send_email` names used as fixtures in web tests;
  - the PRD §15 amendment of the alerts' live week, written at that week's end.

## File structure

**Created:**
- `internal/locale/locale.go`, moved from `internal/pimwatch/text.go` and `watcher.go`:
  - `type Lang string`, `LangIT`, `LangEN`, `ResolveLang(raw string) Lang`;
  - `type Locale interface { Language(ctx, identityID) Lang; Location(ctx, identityID) *time.Location }`;
  - `Report(ctx, Locale) Lang`, the former `handlers.reportLanguage`.
- `cmd/aura/serve_locale.go`: `profileLocale` (the former `pimWatchLocale`) and `chatEnv.locale()`.
- `cmd/aura/serve_mcp_auth.go`: `chatEnv.mcpAuth()`, moved out of `serve_pimwatch.go`.
- `internal/agui/http_body.go`: `readCappedBody`, moved out of `connect_pim_api.go`, along with any
  other helper used outside the deleted files.
- `internal/providerapp/`: renamed from `internal/pimprovider`, without `Canonical`, `IsOwnedKey`,
  `ProviderConfig` and `account_name.go`.
- `web/src/settings/mail/providerApps/`: `ProviderAppsPanel.tsx`, `providerAppsApi.ts`,
  `providerApps.ts` (the 3 managed providers' fields), `ProviderAppField.tsx`, plus tests.
- Two migrations, numbered at landing: one in Task 2 (the watch) and one in Task 3 (the recipe).

**Deleted:**
- **Go:**
  - `internal/pimwatch/`, `internal/examplebank/`, `internal/pimsplit/`;
  - `cmd/aura/serve_pimwatch*.go`, `mail_watch_cli.go`, `serve_pim_senders.go`;
  - `internal/agui/pim_watch*_api.go`, `connect_pim_api.go`, `connect_pim_account_api.go`,
    `connect_pim_inject.go`, `idempotency_pim.go`;
  - `internal/cron/handlers/pim_watch.go`;
  - `internal/agent/tools/mail_watch.go`;
  - `internal/db/queries/pim_watch.sql`;
  - the `calendar_integration` and `pim_mail_e2e` tests and their testdata.
- **Web:**
  - `web/src/governance/mailWatch/`, `mailWatchApi.ts`;
  - the PIM connect flow (`AddMailAccount`, `OtherAccountForm`, `mailAccountCreate`,
    `mailConnectLogic`, `ImapRepair`, `PimAccountRow`, `PimConnectPanel`, `PimDeviceCodePanel`,
    `PimGoogleConnectPanel`, `pimConnect`, `CalendarConnect`, `pimApi.ts`);
  - `e2e/mcp-cockpit-live.spec.ts`.
- **Infra:**
  - the `aura-pim-mcp` service and its volume in `compose.yaml`;
  - the CI jobs `calendar-integration-test` and `pim-mail-e2e`;
  - `scripts/pim_mail_e2e.sh`, `scripts/pim_tls_mail_up.sh`,
    `.claude/skills/aura-model-in-the-loop/pim_up.sh`.

---

### Task 1: Provider apps in Impostazioni; accounts only in Posta

The cockpit stops talking to the PIM. The admin's provider apps live in Impostazioni → Posta e
calendario, and accounts are managed in Posta.

**Files:**
- **Rename** `internal/pimprovider` to `internal/providerapp`.
  - Delete `Canonical`, `IsOwnedKey`, `ProviderConfig` and `ownedKeys` from `rules.go`.
  - Keep `account_name.go` for now: messagedrafts uses it until Task 3.
  - Update `scripts/coverage_package_policy.json`.
- **Rename in agui:** `internal/agui/connect_pim_providers_api.go` becomes
  `mail_provider_apps_api.go`, with types and methods renamed off "PIM" (`SetProviderApps`,
  `SetGoferProviderApps`, `ProviderAppsRelayRedirectURI`).
  - Routes `GET /api/mail/provider-apps` and `PUT /api/mail/provider-apps/{provider}`, in
    `cmd/aura/serve_webui.go` and `serve_webui_routes.go`, still behind `identity.create`.
  - `idempotency_http.go` keeps the PUT under its new path.
- **Delete in agui:**
  - `internal/agui/connect_pim_api.go`, `connect_pim_account_api.go`, `connect_pim_inject.go`,
    `idempotency_pim.go`, with their tests. Before that, move `readCappedBody` (and any helper a
    surviving file uses) to `internal/agui/http_body.go`.
  - The Google callback public route (`PIMGoogleCallbackPath`, `serve_webui_routes.go`'s public
    predicate) and `SetCalendarMCP`.
  - `cmd/aura/pim_account_routes_test.go`.
- **Edit tests:**
  - `cmd/aura/pim_provider_routes_test.go` becomes `mail_provider_apps_routes_test.go`.
  - `cmd/aura/pim_relay_artifacts_test.go` keeps only the Gofer ↔ constant half.
  - `oauth_callback_public_route_test.go`, `governance_write_auth_sweep_test.go`,
    `mutation_coverage_test.go`.
- **Edit `cmd/aura/serve_provider_apps.go`** (renamed from `serve_pim_providers.go`), and
  `serve_deprovision_mail.go` to the new package.
- **Mutation gate:** remove the scopes `pim_account_relay` and `pim_secret_fingerprint` from
  `scripts/critical_mutation_gate.py`, its tests, `scripts/go_mutation_test_selection.json` and
  `ci.yml`'s scope list.
- **Web:**
  - Create `web/src/settings/mail/providerApps/*`, moved from `PimProviderAppsPanel.tsx`,
    `CalendarConnectFields.tsx` (`Field` and `ProviderSelect` only), the 3 managed entries of
    `pimProviders.ts`, and the provider part of `pimApi.ts`.
  - Reshape `MailAccountsSection.tsx` and rename it to `MailSettingsSection.tsx` (update
    `SettingsWorkspace.tsx`).
  - Edit `McpServerDetail.tsx`, `i18n/resources.settings.mail.ts`, `resources.governance.ts`,
    `governanceApi.test.ts`, `AppShell.memberSettings.test.tsx`, `api/sessionExpiry.test.ts`,
    `stryker.config.json` and `vitest.stryker.config.ts`.
  - Delete the web connect flow and `governance/mailWatch/` with `mailWatchApi.ts`, the
    `src/test/mailWatch*` helpers and both mailWatch i18n files. After this task, nothing renders
    them.
  - Rebuild `internal/webui/dist`.

**Interfaces:**
- Produces:
  - `providerapp.Store` (`NewStore`, `List`, `Get`, `Upsert`), `providerapp.GoferApps` (`Push`,
    `PushAll`, `PurgeMailboxes`), `providerapp.Managed()` and `Validate()`, with the same
    behaviour as today;
  - web `listProviderApps()` / `saveProviderApp(provider, input)` over `/api/mail/provider-apps`,
    with query key `['mail','provider-apps']`.

- [ ] **Step 1: Write the failing tests**
  - Go, `TestProviderAppsRoutesAreMountedUnderMail`:
    - `GET /api/mail/provider-apps` answers 200 to an admin and returns `configured` only to a
      member;
    - `PUT /api/mail/provider-apps/google` without `identity.create` answers 403;
    - `/api/connect/pim/providers` and `/api/connect/pim/accounts` answer 404.
  - Go, `TestASavedAppIsPushedToGoferUnderItsNewRoute`: a PUT with an empty secret keeps the
    stored secret, and pushes `client_id` plus the stored secret to a fake Gofer.
  - Go, `TestTheStoredSecretStillOpensAfterTheRename`: a row sealed under
    `aura-pim-provider-app-key-v1` reads back through `providerapp.Store.Get`.
  - Web, `MailSettingsSection.test.tsx`:
    - heading "Posta e calendario";
    - `MailAlertSection` rendered;
    - a link with `href="/MailClient/settings/accounts"` and the text "Gestisci gli account in
      Posta";
    - the provider-apps panel rendered for an admin and absent for a member;
    - no request to `/api/connect/pim/*`.
  - Web, `ProviderAppsPanel.test.tsx`: the existing 209-line suite, ported to the new path and
    keys. The admin gate case comes from `CalendarConnect.test.tsx`.
- [ ] **Step 2: Run them and see them fail.**
  - Go, in WSL: `go test -race -count=1 -run 'TestProviderAppsRoutesAreMountedUnderMail|TestASavedAppIsPushedToGoferUnderItsNewRoute|TestTheStoredSecretStillOpensAfterTheRename' ./cmd/aura/ ./internal/agui/ ./internal/providerapp/`.
  - Web, on Windows from `D:\Aura\web`:
    `npx vitest run src/settings/mail/__tests__/MailSettingsSection.test.tsx src/settings/mail/providerApps`.
- [ ] **Step 3: Implement.** Do the renames, the moves and the deletions listed in Files. The
  surviving behaviour of the panel stays as it is:
  - the panel collapses once every managed provider is configured;
  - the secret is never prefilled;
  - the redirect URI is shown.
- [ ] **Step 4: Run the targeted tests and see them pass.** Run the same commands as Step 2, plus
  `npx tsc --noEmit`, `npx eslint` on the touched web files and `npm run knip` on Windows.
- [ ] **Step 5: Commit.** The web, its rebuilt `dist` and the Go changes go in one commit,
  `Move the provider apps to Impostazioni and drop the PIM connect flow`. Read the pre-commit
  output.
- [ ] **Step 6: Live check on the VM.** Run `bash scripts/lab_vm_deploy.sh aura`, then use Claude
  in Chrome as the admin.
  - Impostazioni → Posta e calendario shows:
    - the alerts;
    - the link, which opens Posta's account list;
    - the panel, with Google and Microsoft marked configured.
  - Re-save the Google app with the secret empty. The aura log shows the push to Gofer answering
    2xx.
  - Governance → MCP has no PIM connect block.
  - In Posta → Aggiungi account → Gmail, Google's consent page opens through the relay, with the
    redirect shown in the panel. Stop at Google's screen and grant nothing. Do the same for
    Outlook up to Microsoft's sign-in.
  - Stop and evaluate with the operator.

### Task 2: The PIM watch goes

**Files:**
- **Create** `internal/locale/locale.go` (see File structure) and `cmd/aura/serve_locale.go`.
  - `profileLocale` keeps the current order: the Profile zone, then `tools.LocationOrUTC(cfg.Timezone)`.
    It is nil-safe when the pool or the config is nil.
  - `chatEnv.locale()` returns it.
- **Create** `cmd/aura/serve_mcp_auth.go` (`mcpAuth`).
- **Move** `bootDecideLookup` into `cmd/aura/serve_mail_alert.go`, or a sibling if that file would
  pass 600 lines.
- **Repoint to `chat.locale()` and `locale.*`:**
  - `serve_quiet_hours.go`, `serve_mail_alert.go`, `serve_memory_tidy.go`, `serve_dispatch.go`;
  - `internal/cron/handlers/memory_tidy.go`.
- **Ruling 17:** `cmd/aura/mail_alert_arms.go` finds the memory mount with
  `mcp.IsSharedAdminGoverned` over the managed set, not by `memoryServerName`.
- **Delete:**
  - `internal/pimwatch/`, `internal/examplebank/`;
  - `cmd/aura/serve_pimwatch*.go`, `serve_pimwatch_decide.go`, `mail_watch_cli.go` (with the
    `main.go` verb and its usage line);
  - `internal/agui/pim_watch_api.go`, `pim_watch_decide_api.go` (and the agui `mailWatch` field,
    `SetMailWatch`, the `/api/mail-watch*` mounts and their idempotency entries);
  - `internal/cron/handlers/pim_watch.go` and its registrations in `serve_dispatch.go`;
  - `KindPIMWatch` and `KindPIMDigest` in `internal/cron` and `handlers`, `personKinds`,
    `task_home.go`, `agent/display/native_lists.go`;
  - `serve_adapters_pause.go`'s `watchStopRefused`;
  - `serve_mail_alert.go`'s `cancelWatches`;
  - `internal/agent/tools/mail_watch.go`, its `search_keywords.go` row and its
    `runtime_tool_handles.go` field (regenerate `deferred_manifest.json`);
  - `internal/db/queries/pim_watch.sql` (run `sqlc generate`);
  - `internal/mcp/pim_contract_live_test.go`;
  - the mutation scopes `decide_floor`, `decide_tick`, `mail_repair`, `urgency_centroid`,
    `shadow_report` and `example_bank`, and the coverage rows for `pimwatch` and `examplebank`.
- **Web:** remove `pim_watch` and `pim_digest` from `governance/scheduleWords.ts`,
  `i18n/resources.governance.scheduler.ts` and the three scheduler test fixtures. Rebuild `dist`.
- **Migration (next number) `remove_pim_watch`:**
  - **Up**, in this order:
    - delete the `agent_job_runs` of tasks of kind `pim_watch` or `pim_digest`, then the tasks;
    - drop `scheduler_tasks_one_pim_watch` and `scheduler_tasks_one_pim_digest`;
    - re-create `scheduler_tasks_kind_check` without the two kinds, copying the current list from
      the latest migration that declares it;
    - drop the `pim_watch_*` tables (verdicts, rules and corrections before labels, then the
      rest, `pim_watch_accounts` included).
  - **Down:** re-creates the empty schema of 0150, 0152 and 0153, and the CHECK with the two
    kinds. Its header says that the data is not restored, as 0150's down does.
  - Update `internal/db/db_unit_test.go`'s head.

**Interfaces:**
- Consumes: nothing from Task 1.
- Produces: `locale.Lang`, `locale.LangIT`, `locale.LangEN`, `locale.ResolveLang`,
  `locale.Locale`, `locale.Report`, `chatEnv.locale()`.

- [ ] **Step 1: Write the failing tests**
  - `TestProfileLocaleReadsTheProfileZoneThenTheDeployment`: this is the old
    `serve_pimwatch_test.go:136-170` cases, ported. It covers the Profile zone, an empty Profile
    falling back to the deployment zone, an unknown zone name falling back to UTC, and nil
    profiles.
  - `TestQuietHoursAndAlertsReadTheSameZone`: quiet hours and the mail alert's zones both answer
    the Profile zone for one identity.
  - `TestTheMemoryArmFindsTheSharedMemoryMount`: with a managed set where the memory server is
    renamed, the arm opens it. Before Ruling 17, the lookup used the fixed name.
  - `migrate_<n>_integration_test.go`:
    - after up, the seven tables and both indexes are gone, no `pim_watch` or `pim_digest` task
      or run remains, and inserting a `pim_watch` task violates the CHECK;
    - a `mail_alert` task and its runs are untouched;
    - down then up round-trips on an empty database.
- [ ] **Step 2: Run them and see them fail.** In WSL, use `-run` with the names above on
  `./cmd/aura/` and `./internal/db/`. Use the `db_integration` tag on a disposable database, via
  `scripts/lib/disposable_stack.sh`.
- [ ] **Step 3: Implement.** Moves first, then deletions. Before committing, confirm that
  `git grep -l 'internal/pimwatch"\|internal/examplebank"'` prints nothing.
- [ ] **Step 4: Run the targeted tests and see them pass.** Also run the existing
  `internal/mailalert`, `internal/cron/handlers` (memory tidy) and `cmd/aura` quiet-hours and
  mail-alert tests by name, plus vitest on the three scheduler specs.
- [ ] **Step 5: Commit.** One commit, `Remove the PIM watch and its tables`.
- [ ] **Step 6: Live check on the VM.** Run `lab_vm_deploy.sh aura`.
  - The schema is at the new number, the `pim_watch_*` tables are gone, and no `pim_*` task is
    left.
  - The `mail_alert` ticks end `failing=none`.
  - A `[aura-misura]` mail that needs a reply is alerted on Telegram.
  - Pianificazione shows no PIM row.
  - In chat, the agent asked for "mail_watch" through `tool_search` finds nothing.
  - Memory tidy's report language is still Italian: run it with `aura` CLI or "Esegui ora"
    (it is off by default).
  - Trash the test mail, then stop and evaluate with the operator.

### Task 3: The `calendar` recipe and everything keyed on it

**Files:**
- **Edit the MCP wiring:**
  - `internal/mcp/manager/catalog.go`: delete the `calendar` entry and `calendarRecipeURL`.
  - `runtimeset.go` (`calendarRecipeName`), `internal/mcp/egress_policy.go`,
    `internal/sidecarurl/sidecarurl.go` (`PIM()`), `internal/config/config.go`
    (`CalendarMCPURL`); delete `config_pim_url_test.go`.
  - `internal/webauth/mcp_oauth_server.go` (the `aura-pim-mcp` resource), `internal/obs/catalog.go`.
- **Edit `cmd/aura`:** `mcp_status.go` (the doctor branch), `serve_governance.go` (the visible
  recipe list), `gateway_grants.go` (the help example).
- **Edit risk, display and consent:**
  - `internal/agent/mcptools/bridge_risk.go`: delete the calendar table, `CalendarToolNames`,
    `warnCalendarToolDrift`, the "unnamed PIM tool is destructive" branch, and `neverLoaded` if
    nothing else sets it. Edit its callers in `bridge.go` and `bridge_policy.go`, and delete
    `bridge_calendar_test.go`.
  - `internal/agent/display/sidecars.go`, `mcp_source.go`, `preview.go` (the calendar branches).
  - `internal/consent/destinations.go`: delete the `recipe:calendar` row.
- **Edit tool search:** delete the `calendar__*` rows of `internal/agent/tools/search_keywords.go`
  (grep the measure and gate tests that count them first), and update
  `testdata/blind_eval_2026-10-06.json` and `pim_heldout_2026-11-24.json`.
- **Delete the email path of messagedrafts:**
  - in `internal/messagedrafts`: `emailTarget`, `legacyEmailTarget`, `validateEmail`,
    `sender.go`, `Sender`, `SendingAccount`, the email case in `edits.go`;
  - `cmd/aura/serve_pim_senders.go` and `chat_boot.go`'s `WithSenders`;
  - the email branch of `internal/channels/telegram/hitl_message_draft.go`;
  - the `Sender` and `channel` projection in `internal/agui/message_drafts_api.go`, and its web
    reader if any;
  - `internal/providerapp/account_name.go`.
- **Delete `internal/pimsplit`** with its `cmd/aura/db.go` call and
  `runner/message_draft_upgrade_integration_test.go`.
- **Delete the PIM tests:** `internal/mcp/calendar_integration_test.go`,
  `calendar_call_integration_test.go`, `pim_mail_e2e_test.go` and the PIM testdata. Edit the PIM
  half of `oauth_resource_integration_test.go`, `sdk_integration_helpers_test.go` and
  `webauth/mcp_resources_live_integration_test.go`.
- **Edit CI and tags:**
  - remove the jobs `calendar-integration-test` and `pim-mail-e2e` from `ci.yml`, with their
    `test-ledger` needs;
  - update `scripts/go_build_tags_test.sh` and `.github/test_ledger_allow.txt`.
- **Migration (next number) `remove_calendar_recipe`:**
  - **Up:**
    - `DELETE FROM aura.mcp_server WHERE source = 'recipe:calendar'`;
    - `DELETE FROM aura.identity_mcp_oauth WHERE server_name = 'calendar'`;
    - delete the rows of `aura.gateway_approval_grants` and `aura.gateway_tool_policies` whose
      `tool` starts with `calendar__`, copying the column names from
      `internal/pimsplit/subjects.go` before deleting it.
  - **Down:** a no-op, with a header saying that the rows are not restored.
  - `aura.message_drafts` keeps its history.

**Interfaces:**
- Consumes: `providerapp` from Task 1.
- Produces: nothing new.

- [ ] **Step 1: Write the failing tests**
  - `TestTheCatalogHasNoCalendarRecipe`: `BuiltInCatalog()` and `containerDefaultOnRecipes` have
    no `calendar`, and `mail` is still there.
  - `TestAGoferSendIsBoundToItsRecipients`: the existing Gofer row in `consent/destinations.go`
    still binds `to`, `cc` and `bcc` once the calendar row is gone. Pin it if no test does today.
  - `TestAWhatsAppDraftStillReviews`: messagedrafts accepts the WhatsApp target, and refuses
    `recipe:calendar` as an unknown target.
  - `migrate_<n>_integration_test.go`:
    - after up, no `mcp_server` row with `recipe:calendar`, no `calendar` OAuth grant and no
      `calendar__*` grant or policy remains;
    - a `recipe:mail` row and its grants are untouched.
- [ ] **Step 2: Run them and see them fail.** In WSL, use `-run` on `./internal/mcp/manager/`,
  `./internal/consent/`, `./internal/messagedrafts/` and `./internal/db/` (`db_integration`).
- [ ] **Step 3: Implement.** Confirm that `git grep -n -i 'recipe:calendar\|aura-pim-mcp\|CalendarMCPURL\|sidecarurl.PIM'`
  in Go is empty, except in migrations and the history comments of applied ones.
- [ ] **Step 4: Run the targeted tests and see them pass.** Include the `bridge_*`, `display` and
  `search_keywords` tests by name.
- [ ] **Step 5: Commit.** One commit, `Remove the calendar recipe and the email draft path`.
- [ ] **Step 6: Live check on the VM.** Run `lab_vm_deploy.sh aura`, then drive the real agent in
  the cockpit chat.
  - Ask "che appuntamenti ho domani?". The answer comes from Gofer's `list_events`.
  - Ask "manda una mail di prova a me stesso con oggetto [aura-misura] calendario". The card
    shows recipient, subject and body. Accept it; the mail arrives. Then trash it.
  - Governance → MCP lists no `calendar` server, and the migration's rows are gone.
  - Name the card you approved in the verification file. Stop and evaluate with the operator.

### Task 4: The container, its CI and its scripts go; the updater cleans the machines

**Files:**
- **Edit `compose.yaml`:**
  - delete the `aura-pim-mcp` service block and the `aura-pim-data` volume;
  - delete `AURA_PIM_MCP_URL` from `aura`'s environment;
  - reword the comments that name the PIM (the `aura-gofer` relay and secret lines,
    `AURA_GOFER_ADMIN_SECRET`).
- **Edit `deploy/aura-image-update.sh`:**
  - remove the PIM from `SIDECARS` and `MCP_SIDECARS`;
  - add `AURA_PIM_MCP_PORT`, `AURA_PIM_MCP_DEV_IMAGE`, `AURA_PIM_MCP_PULL_POLICY`,
    `AURA_PIM_MCP_TRUSTED_ISSUERS` and `AURA_PIM_MCP_OAUTH_RESOURCE` to `RETIRED_ENV_KEYS`;
  - add one idempotent step that runs `docker rm -f aura-pim-mcp` and then
    `docker volume rm aura_aura-pim-data`, each only when present.
  - Edit its tests (`scripts/aura_update_mcp_restart_test.sh` swaps the PIM for another sidecar
    as its example) and `deploy/aura-image-update.service`.
- **Edit scripts and CI:**
  - `scripts/publish_images.sh` and its test, `scripts/security_scan/images_test.sh`;
  - `scripts/mcp_live_integration.sh` (the PIM container part) and `ci.yml`'s
    `mcp-live-integration-test` header;
  - `ci.yml`'s `web-e2e` PIM steps (image env, `mcp install calendar`, `aura-pim-web-ci`, the TLS
    mailbox step, cleanup);
  - `.github/dependabot.yml` (the PIM entry), `.github/upstream-watch.tsv`;
  - `.env.example` (the PIM block and the sentences that name it), `docker/aura/Dockerfile` and
    `PROVENANCE.md` comments, `scripts/appliance_posture.sh`, `scripts/install_env.sh` comments.
- **Delete:**
  - `scripts/pim_mail_e2e.sh`, `scripts/pim_tls_mail_up.sh`, `web/e2e/mcp-cockpit-live.spec.ts`;
  - `.claude/skills/aura-model-in-the-loop/pim_up.sh`. In its `SKILL.md`, the PIM step goes; that
    file is tracked, so add it with `git add -f`.
- **Edit tests that read these files:** `cmd/aura/image_pin_artifacts_test.go` (delete the PIM pin
  test), `compose_autoheal_test.go`, `container_artifacts_test.go`, `mail_edge_artifacts_test.go`,
  `cmd/arcadedb-mcp/auth_issuers_test.go`.
- **Docs:** `README.md` (the PIM lines), and `prd.md` §13 with a dated amendment:
  - **What it records:** the PIM's removal, the measurements of Tasks 1-3, and the updater's
    removal of the container and the volume.
  - **What it does not prove:** that an appliance which never updated has lost its PIM.

- [ ] **Step 1: Write the failing tests**
  - `aura_update_pim_retire_test.sh` (or a case in the existing updater test), with `docker`
    stubbed:
    - a machine with the container and the volume runs `rm -f` and `volume rm` once;
    - a second run, or a machine without them, runs neither;
    - a record file that lists `aura-pim-mcp` does not fail the restart logic.
  - `TestComposeHasNoPIM`: `compose.yaml` has no `aura-pim-mcp` service or volume, and no
    `CALENDAR_MCP_` or `AURA_PIM_` key.
- [ ] **Step 2: Run them and see them fail.** Run `bash scripts/<the updater test>` and
  `go test -run TestComposeHasNoPIM ./cmd/aura/` in WSL.
- [ ] **Step 3: Implement.** Confirm that
  `git grep -n -i 'aura-pim-mcp\|pim_up\|pim_tls\|pim_mail_e2e\|AURA_PIM_MCP_URL'` outside docs,
  `.planning`, migrations and `RETIRED_ENV_KEYS` is empty.
- [ ] **Step 4: Run the targeted tests and the edited shell self-tests and see them pass.**
- [ ] **Step 5: Commit.** One commit, `Remove the PIM container and let the updater clean it up`.
  The PRD amendment goes in a separate commit afterwards.
- [ ] **Step 6: Before the push, on the VM.**
  - Posta → Impostazioni → Account lists all three accounts, each with Email active.
  - The agent reads mail and calendar.
- [ ] **Step 7: Push, then the live check of the whole plan.**
  - Push from WSL and check that every CI job is green on the pushed SHA.
  - In the cockpit, "Aggiorna subito" on the VM: afterwards `aura-pim-mcp` and
    `aura_aura-pim-data` are gone, mail alerts tick, the agent reads mail and calendar, and
    Impostazioni → Posta e calendario is as in Task 1.
  - The mini PC follows on its own next update, checked when it happens.
  - Write `docs/superpowers/verification/2026-12-19-remove-the-pim.md`, with the four tasks' live
    results and what they do not prove.
