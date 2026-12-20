# The Activity panel — Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** A side-panel tenant `activity` shows what Aura will do (the next scheduled tasks), what it did on its own today and yesterday (runs, mail alerts, decided approvals), and the active grants with **Revoca**, read from one new endpoint `GET /api/activity`.

**Architecture:**
- **The scheduler side stays in `internal/cron`.** Two identity-scoped reads are added to `cron.Store`: the upcoming tasks and the runs in a time window.
- **A new package, `internal/activity`, does the rest:**
  - it reads the approvals and the mail-alert facts in the identity's transaction;
  - it computes the day windows in the person's zone and collapses retries;
  - it caps each day, and returns one `Snapshot`.
- **`internal/agui/activity_api.go` serves it** for the caller's own identity.
- **The cockpit adds the tenant to the existing side panel.** Its words come from one module, in Italian and English.

**Tech Stack:** Go 1.27, sqlc, pgx, Postgres RLS; React 19, TanStack Query, react-i18next, vitest.

**Spec:** `docs/superpowers/specs/2026-12-20-activity-panel-design.md`

## Global Constraints

- **Kinds shown.** Exactly `cron.IdentityTaskKinds()`: `reminder`, `agent_job`, `pim_watch`, `pim_digest`, `message`, `memory_tidy`, `mail_alert`.
  - `mail_alert` runs are **never** rows.
  - No system sweep ever appears.
- **Whose activity.** Always `scopedIdentityID(r.Context())`, admins included. No query parameter selects an identity.
- **Days.** Today runs from the person's local midnight to now; yesterday is the full local day before it.
  - The zone comes from `chat.pimWatch().locale.Location(ctx, identityID)`, with its existing fallback.
- **Caps.**
  - Upcoming: 5 tasks, `status IN ('active','pending_approval')`, ordered by `next_run_at`.
  - Each day: 50 rows, newest first, plus `omitted` for the rest.
- **Wire names.**
  - `upcoming` reuses the board's `schedulerTaskRow` projection (PascalCase), so the cockpit reuses `SchedulerTask`, `taskName` and `scheduleWords`.
  - Everything else is camelCase:
    ```
    { "timeZone": "Europe/Rome",
      "upcoming": [ schedulerTaskRow… ],
      "days": [ { "date": "2026-12-20", "rows": [ row… ], "omitted": 0 },
                { "date": "2026-12-19", "rows": [], "omitted": 0 } ] }
    ```
  - A row is `{ at, kind, … }`. `kind` is one of `run | mail_alert | mail_alert_down | approval`, and the fields by kind are:
    - **`run`:** `taskId`, `taskKind`, `taskPayload` (raw JSON or absent), `status`, `summary`, `lastError`, `attempts`, `conversationId`.
    - **`mail_alert`:** `from`, `subject`, `notUseful`.
    - **`mail_alert_down`:** `cause` (`mail | model | context`).
    - **`approval`:** `status`, `scope`, `brief`, `toolName`, `conversationId`.
  - Empty fields are omitted. Text fields go through `SanitizeString`, as `schedulerRunRows` does.
- **Copy, Italian (the English mirrors it).** Every string below goes in `web/src/i18n/resources.activity.ts`, EN and IT.

  | Element | Italian text |
  |---|---|
  | Panel title | `Attività` |
  | Toggle aria (`activity.toggleAria`) | `Attività` |
  | Section headings | `Prossime`, `Oggi`, `Ieri`, `Autorizzazioni attive` |
  | Empty day | `Niente` |
  | Capped day | `Altre {{count}}` |
  | Board link | `Vedi tutte le attività` |
  | Running run | `In corso` |
  | Retries | `{{count}} tentativi` |
  | `unknown_recovery` | `Interrotta (riavvio)` |
  | Mail alert title | `Avviso mail` |
  | Mail marked not useful | `segnato non utile` |
  | Outage, cause `mail` | `Non riesco a leggere la posta dalle {{time}}` |
  | Outage, cause `model` | `Il modello non risponde dalle {{time}}` |
  | Outage, cause `context` | `Non riesco a preparare il contesto dalle {{time}}` |
  | Approval titles | `Approvata`, `Rifiutata`, `Scaduta`, `Annullata` |
  | Approval scopes | `solo questa volta`, `per questa conversazione`, `sempre` |
  | Approval lines | `in corso`, `poi non eseguita`, `non eseguita`, `la richiesta è stata annullata` |
  | Revoke button | `Revoca` |

- **The trigger.** Agreed on 2026-12-20 with the session building Aura's 3D presence disc:
  - The disc in the chat header will toggle the panel.
  - This plan exports `toggleActivity` from `useSidePanel()`, and adds two props to `ChatWorkspaceControls`: `activityActive: boolean` and `onActivityToggle: () => void`.
  - **If the disc has not landed** when Task 1 reaches that file, Task 1 adds a minimal icon button there, which the disc's plan later replaces. **If it has,** Task 1 only passes the props.
  - Message that session (ListAgents: "Aura integration with Spark") before editing `ChatWorkspaceControls.tsx`.
- **Files.**
  - Every touched file stays ≤600 LOC. `web/src/AppShell.tsx` is at 585: it gains at most the two props.
  - No comments unless the why is non-obvious.
- **Tests.**
  - Go: only the task's own, `time go test -race -count=1 -run '<names>' ./<pkg>/` from WSL. The integration tests take `-tags db_integration` and the composed `AURA_DB_URL`.
  - Web: vitest on the touched spec files only, on the Windows host from `D:\Aura\web`.
- **Commits.** One per task, by pathspec, from WSL, with the message in a file (`-F`). Use the lefthook recipe:
  `LEFTHOOK_BIN=$HOME/go/bin/lefthook git -c core.hooksPath=.git/hooks commit --only -F <msgfile> -- <paths>`.
  The shared index holds a peer's staged work, so never `git commit -a`, and never `-m` through `wsl -e bash -c` (measured 2026-12-20: the quoting broke and the commit took the peer's files).
- **Push.** Once, after the plan's last task and the final review.

## Review Focus

1. **The route answers 404 through the real daemon.** A route present only on `Server.Mux` answers 404 live (measured 2026-09-09, `cmd/aura/serve_webui_routes.go` `dataProxyRoute` comment). Task 1 registers `activityRoute` in `cmd/aura/serve_webui.go`, and its VM E2E reads the endpoint through the daemon.
2. **Another identity's rows.** `agent_job_runs` has no RLS: isolation rests on joining `scheduler_tasks.identity_id`. The integration test seeds two identities and asserts each sees only its own rows, on all four row kinds (Tasks 1–3).
3. **A day boundary in the person's zone, DST included.** Shown with `Europe/Rome` on 2026-03-29 (spring forward) and 2026-10-25 (fall back): yesterday is the whole local day before. Unit tests in Task 1.
4. **A retry storm.** Three failed runs of one task with no success between them make one row with `attempts: 3`. A success between failures splits them. Unit tests in Task 1.
5. **A malformed payload.** A task whose stored payload is not valid JSON must not break the whole response: reuse `schedulerPayload`, which drops it. The handler test in Task 1 includes one such task.

---

### Task 1: Runs and upcoming tasks, end to end

**Files:**
- Modify: `internal/cron/store_manage.go`: rename `identityTaskKinds` to exported `IdentityTaskKinds`, and update its callers in the package.
- Modify: `internal/db/queries/scheduler_tasks.sql`, `internal/db/queries/agent_job_runs.sql`; regenerate `internal/db/sqlc/` with `make sqlc`.
- Create: `internal/cron/store_activity.go` (the two reads), `internal/cron/store_activity_integration_test.go` (`//go:build db_integration`, using `migratedPool(t)`).
- Create: `internal/activity/activity.go` (types, `Days`, `CollapseRetries`, `Assemble`), `internal/activity/reader.go` (`Reader.Snapshot`), `internal/activity/activity_test.go`.
- Create: `internal/agui/activity_api.go`, `internal/agui/activity_api_test.go`.
- Modify: `cmd/aura/serve_webui_routes.go` (const `activityRoute = "GET /api/activity"` with the grants' posture comment), `cmd/aura/serve_webui.go` (`mux.Handle(activityRoute, aguiHandler)`), `cmd/aura/serve_agui.go` (wire `aguiServer.SetActivityReader(...)`).
- Create: `web/src/governance/taskName.ts` (moved from `SchedulerBoard.tsx`), and a test for it if the board's tests do not already pin it.
- Create: `web/src/activity/activityApi.ts`, `useActivity.ts`, `activityWords.ts`, `ActivityPanel.tsx`, plus `activityWords.test.ts` and `ActivityPanel.test.tsx`.
- Create: `web/src/i18n/resources.activity.ts`; register it in `web/src/i18n/i18n.ts`.
- Modify: `web/src/shell/useSidePanel.ts` (tenant, id `chat-activity`, persistence like `list`, `toggleActivity`), `web/src/shell/ChatSidePanel.tsx` (title, resize key, sizes = `list`, content, drawer), `web/src/AppShell.tsx` (the two props), `web/src/shell/ChatWorkspaceControls.tsx` (per the trigger constraint).
- Modify: `web/src/governance/GovernanceWorkspace.tsx`: the initial section honours a one-shot request (below).
- Create: `docs/superpowers/verification/2026-12-20-activity-panel.md`.

**Interfaces:**
- Produces (Go):
  - `func IdentityTaskKinds() []string` (cron).
  - `func (s *Store) ListUpcomingForIdentity(ctx context.Context, identityID string, limit int) ([]Task, error)`: `status IN ('active','pending_approval')`, `kind = ANY(IdentityTaskKinds())`, ordered by `next_run_at NULLS LAST`.
  - `type IdentityRun struct { Run; TaskKind TaskKind; TaskPayload []byte; OriginConversationID string }` and `func (s *Store) ListRunsForIdentity(ctx context.Context, identityID string, from, to time.Time) ([]IdentityRun, error)`. The runs join `scheduler_tasks` on `identity_id = $1` and `kind = ANY(kinds)` minus `mail_alert`, `started_at >= from AND started_at < to`, ordered by `started_at`.
  - Package `activity`:
    - `type Window struct { Date string; From, To time.Time }`.
    - `func Days(now time.Time, loc *time.Location) (today, yesterday Window)`. Today's `To` is `now`.
    - `type Row struct { At time.Time; Kind string; TaskID, TaskKind string; TaskPayload []byte; Status, Summary, LastError string; Attempts int; ConversationID, Scope, Brief, ToolName, From, Subject, Cause string; NotUseful bool }`.
    - `func CollapseRetries(runs []cron.IdentityRun) []Row`.
    - `type Day struct { Date string; Rows []Row; Omitted int }` and `func Assemble(w Window, rows []Row, max int) Day`.
    - `type Snapshot struct { TimeZone string; Upcoming []cron.Task; Days []Day }`.
    - `type Reader struct { Scheduler interface{ ListUpcomingForIdentity(…); ListRunsForIdentity(…) }; Pool *pgxpool.Pool; Zone func(context.Context, string) *time.Location; Now func() time.Time }`, with `func (r Reader) Snapshot(ctx context.Context, identityID string) (Snapshot, error)`. Days come out in the order today, yesterday.
  - agui:
    - `type activityReader interface { Snapshot(ctx context.Context, identityID string) (activity.Snapshot, error) }`;
    - `func (s *Server) SetActivityReader(r activityReader)`;
    - route `GET /api/activity`: 503 when unwired, a sanitized 502 on error, otherwise 200 with the Global Constraints shape.
- Produces (web):
  - `ACTIVITY_PATH = '/api/activity'` and `fetchActivity(): Promise<ActivitySnapshot>` (via `getJSON`).
  - `useActivity(open: boolean)`: key `['activity']`, `enabled: open`, `refetchInterval: open ? 60_000 : false`, `refetchOnWindowFocus: true`.
  - `rowTone(row): 'ok' | 'failed' | 'attention' | 'neutral'`, `rowTitle(row, t)`, `rowLine(row, t)` in `activityWords.ts`.
  - `taskName(task: Pick<SchedulerTask, 'Kind' | 'Payload'>, t): string` in `governance/taskName.ts`.
  - `toggleActivity` from `useSidePanel()`.
  - `requestGovernanceSection(section: GovSection): void` and `takeGovernanceSection(): GovSection | null` in `web/src/governance/sectionRequest.ts`: a module-level one-shot that `GovernanceWorkspace`'s `useState` initializer consumes. "Vedi tutte le attività" calls it, then `setSurface('governance')`.

- [ ] **Step 1: Write the failing Go tests.**
  - **`internal/activity/activity_test.go`:**
    - `TestDaysEuropeRome`: `now` = 2026-12-20 10:00 in Rome. Today is `2026-12-20`, from `2026-12-20T00:00:00+01:00` to `now`. Yesterday is `2026-12-19`, from `2026-12-19T00:00+01:00` to `2026-12-20T00:00+01:00`.
    - `TestDaysSpringForward`: `now` = 2026-03-30 09:00 in Rome. Yesterday is `2026-03-29`, a 23-hour window.
    - `TestDaysFallBack`: `now` = 2026-10-26 09:00 in Rome. Yesterday is `2026-10-25`, a 25-hour window.
    - `TestCollapseRetriesMergesConsecutiveFailures`: three `failed` runs of task T at 03:00, 03:05 and 03:10, with errors e1, e2, e3. The result is one row: `At` = 03:00, `LastError` = e3, `Attempts` = 3.
    - `TestCollapseRetriesSplitBySuccess`: failed, completed, failed. The result is three rows, each with `Attempts` = 1.
    - `TestCollapseRetriesKeepsTasksApart`: failures of T1 and T2 interleaved. The result is two rows.
    - `TestCollapseRetriesRunningAndRecovery`: `running` and `unknown_recovery` are rows of their own and never merge.
    - `TestAssembleNewestFirstAndCap`: 60 rows. `len(Rows)` is 50, they are the newest, ordered by `At` descending, and `Omitted` is 10.
  - **`internal/cron/store_activity_integration_test.go`:**
    - `TestListRunsForIdentityScopesAndFilters` seeds identity A with an `agent_job` task and 2 runs (in the window), 1 run outside the window, and a `mail_alert` task with a run. It also seeds a `retention_sweep` run, and identity B with an `agent_job` run.
    - For A, it expects exactly the 2 in-window `agent_job` runs, with `OriginConversationID` set.
    - `TestListUpcomingForIdentity`: A's active task, A's paused task, and B's active task. For A it expects only A's active one.
  - **`internal/agui/activity_api_test.go`:**
    - `TestActivityAPIUnwired`: 503.
    - `TestActivityAPIScopedToCaller`: a fake reader records the identity it was asked for. A request authenticated as A, carrying `?identity=B`, still asks for A.
    - `TestActivityAPIShape`: a snapshot with one upcoming task (its payload malformed), one run row with `attempts` 3, and an empty yesterday.
      - The JSON has `timeZone`; `upcoming[0].Kind` without `Payload`; `days[0].rows[0].attempts == 3`; and `days[1].rows == []`, not `null`.
- [ ] **Step 2: Run them and watch them fail.**
  `go test -race -count=1 -run 'TestDays|TestCollapseRetries|TestAssemble' ./internal/activity/`, then `go test -race -count=1 -run 'TestActivityAPI' ./internal/agui/`, then the cron integration pair with `-tags db_integration`.
  Expected: compile failures on the missing symbols.
- [ ] **Step 3: Implement the Go side.**
  - **The cron queries.** Each takes the kinds as a `text[]` parameter, as the existing person-kind queries do (see `personKinds`), so Go and SQL cannot drift.
  - **`Reader.Snapshot`** calls `Zone`. It computes `Days(Now(), loc)`, reads the upcoming tasks and both windows' runs in one `ListRunsForIdentity(from = yesterday.From, to = now)` call, and splits the runs by window. Then it collapses retries and assembles each day with `max` = 50.
  - **Wiring in `serve_agui.go`.** Use the same guard `serve_quiet_hours.go` uses for `chat.pimWatch()`. When it is unavailable, `Zone` returns `time.UTC`.
- [ ] **Step 4: Run the Go tests and watch them pass.** The same commands. Expected: ok.
- [ ] **Step 5: Write the failing web tests.**
  - **`activityWords.test.ts`:**
    - a `completed` run is `ok`, its title is `taskName`, and its line is `summary`;
    - a `failed` run with `attempts: 3` is `failed`, and its line is `lastError · 3 tentativi`;
    - `running` is `neutral` with `In corso`;
    - `unknown_recovery` is `failed` with `Interrotta (riavvio)`.
  - **`ActivityPanel.test.tsx`** (msw or a mocked `fetchActivity`, following the approvals tests):
    - the headings `Prossime`, `Oggi` and `Ieri` render;
    - an empty yesterday shows `Niente`, and `omitted: 3` shows `Altre 3`;
    - an upcoming task with `Status: 'pending_approval'` shows the board's awaiting-approval label;
    - a run row with a `conversationId` is a link to `/c/<id>`, and one without is plain text;
    - "Vedi tutte le attività" calls `requestGovernanceSection('scheduler')`.
  - **`useSidePanel.test.ts`:** `toggleActivity` opens the `activity` tenant, toggles it closed, and replaces an open `list`.
  - **The existing `SchedulerBoard` tests** still pass after `taskName` moves.
- [ ] **Step 6: Run them and watch them fail.** `npx vitest run src/activity src/shell/useSidePanel.test.ts src/governance` from `D:\Aura\web`.
- [ ] **Step 7: Implement the web side.** It uses the shared status colours already used for run states on the board (`ledClass`/`chipClass` in `SchedulerBoard.tsx`), not new ones. Message the 3D-presence session before touching `ChatWorkspaceControls.tsx`.
- [ ] **Step 8: Run the web tests and the touched-file lint and typecheck.** `npx vitest run <the same files>`, `npm run typecheck`, `npm run lint`. Expected: all green.
- [ ] **Step 9: Commit** by pathspec: `Show the scheduled runs and the next tasks in an Activity panel`. The body says why: the operator sees what Aura does on its own without leaving the chat.
- [ ] **Step 10: VM E2E.**
  1. Deploy with `bash scripts/lab_vm_deploy.sh aura` (coordinate with peers through ListAgents first). Confirm `aura:lab-<sha>` is healthy.
  2. In the cockpit (Claude in Chrome), ask Aura in a new chat to schedule a `[aura-misura]` reminder in an hour.
  3. On the board, press "Esegui ora".
  4. Open the panel. Check that:
     - Prossime lists the task with its next time;
     - Oggi shows the run with its summary;
     - the row opens that chat.
  5. Read `GET /api/activity` through the daemon from the browser, then confirm the 200 and that no other identity's rows appear (Review Focus 1).
  6. Delete the `[aura-misura]` task afterwards.
- [ ] **Step 11: Verification file and stop.** Write the dated file: the build, what was seen, and what it does not prove (per the spec). Commit it, then stop and evaluate with the operator before Task 2.

### Task 2: Decided approvals and the active grants

**Files:**
- Modify: `internal/db/queries/tool_approvals.sql` (+ `make sqlc`).
- Modify: `internal/activity/reader.go`, `internal/activity/activity_test.go`.
- Create: `internal/activity/reader_integration_test.go` (`//go:build db_integration`).
- Modify: `internal/agui/activity_api.go`, `activity_api_test.go`.
- Modify: `web/src/activity/activityWords.ts`, `ActivityPanel.tsx`, their tests, `resources.activity.ts`.

**Interfaces:**
- Consumes: `Reader`, `Row`, `Assemble` (Task 1); `useApprovalGrants()` and `useRevokeApprovalGrant()` from `web/src/approvals/useApprovalGrants.ts`.
- Produces:
  - sqlc `ListDecidedToolApprovals(from, to)`: `decided_at >= $1 AND decided_at < $2`, run inside `db.WithIdentityTx` so RLS applies, with `identity_id` also filtered explicitly.
  - Rows of `Kind: "approval"`, with `Status`, `Scope` (`approval_scope`, possibly empty), `Brief`, `ToolName` and `ConversationID`, at `decided_at`.

- [ ] **Step 1: Write the failing tests.**
  - **`activityWords.test.ts`:** one case per row of the spec's approval table:

    | `status` | Title | Line |
    |---|---|---|
    | `accepted`, `done` | `Approvata` | the scope word |
    | `running` | `Approvata` | `… · in corso` |
    | `not_run`, `unknown` | `Approvata` | `poi non eseguita` |
    | `declined` | `Rifiutata` | — |
    | `expired` | `Scaduta` | `non eseguita` |
    | `cancelled` | `Annullata` | `la richiesta è stata annullata` |

    The title appends `brief`, or `toolName` when `brief` is empty. An approval row with a `conversationId` links to it.
  - **`ActivityPanel.test.tsx`:**
    - the `Autorizzazioni attive` section lists `tool · action · subject`;
    - `Revoca` calls the revoke mutation with `{tool, action}`;
    - the section is absent with zero grants.
  - **`reader_integration_test.go`:** `TestSnapshotApprovalsTwoIdentities`. A has one decided-today, one decided-yesterday and one pending approval; B has one decided today. A's snapshot has exactly the 2 decided ones, in the right days.
- [ ] **Step 2: Run them and watch them fail.**
- [ ] **Step 3: Implement.**
- [ ] **Step 4: Run them and watch them pass.**
- [ ] **Step 5: Commit:** `Show decided approvals and revocable grants in the Activity panel`.
- [ ] **Step 6: VM E2E.**
  1. Raise three `[aura-misura]` cards in a chat (sends to the operator's own address only): approve one once, approve one with "sempre", and let the third expire.
  2. Check the three rows and their words, and that the grant appears.
  3. Revoke it from the panel and check that it disappears.
  4. Name every card approved in the verification file.
- [ ] **Step 7: Update the verification file and stop** for the operator's evaluation.

### Task 2b: An Approvazioni tab, titled by the tool's own words

Spec: "Amendment: an Approvazioni tab (2026-12-20, after the Task 2 VM check)". **Risky (runner, gateway grants):** opus for implementer and review.

**Files:**
- Create: `internal/db/migrations/<next>_approval_titles.{up,down}.sql`. The number comes from `ls internal/db/migrations/ | tail -1` at landing, never from this plan; aura-c9's 0185 may already sit there.
- Modify:
  - `internal/db/queries/tool_approvals.sql`, `gateway_approval_grants.sql` (+ `make sqlc`).
  - `internal/agent/tools/spec.go` (`Title`).
  - `internal/agent/mcptools/bridge.go` (fill `Title`).
  - `internal/agent/event.go` (`ParkedApproval.Title`, `.Recipients`), where the `ParkedApproval` is built.
  - `internal/runner/tool_approval_park.go`.
  - `internal/toolapprovals/store.go`, the grant insert path.
  - `internal/activity/{activity,reader}.go`, `internal/agui/activity_api.go`, the grants API item.
  - Web:
    - `web/src/activity/ActivityPanel.tsx`, `activityWords.ts`, `activityApi.ts`;
    - a new `web/src/activity/ApprovalsTab.tsx`;
    - the decide mutations in `web/src/approvals/`;
    - `resources.activity.ts`.
  - Their tests.

**Interfaces:**
- **Migration.**
  - `aura.tool_approvals` gains `title text NOT NULL DEFAULT ''` and `recipients text NOT NULL DEFAULT ''`.
  - `aura.gateway_approval_grants` gains `title text NOT NULL DEFAULT ''`.
  - The down migration drops them.
- **Spec.** `tools.Spec.Title string`, filled by `specFromToolDefWithPolicy` from `t.Title`, else `t.Annotations.Title` when `Annotations != nil`.
- **The approval record.**
  - `ParkedApproval.Title` is `spec.Title`.
  - `ParkedApproval.Recipients` is `consent.Recipients(target, args)` joined with ", ", and `""` on error or when nothing is declared. A recipient field the schema marks `writeOnly` gives `••••`.
  - The record stores both, each cut like `Brief` (`utf8cut.RunePrefix`, 120 runes).
- **The grant.** A grant created from an accepted card stores that card's `title`.
- **Wire.**
  - An approval row adds `title` and `recipients`.
  - A day adds `approvals: [row…]` and `approvalsOmitted`. Approvals leave `rows`, and each list is capped at 50.
  - A grant item adds `title`.
- **Copy (IT; EN mirrors it).**

  | Element | Italian text |
  |---|---|
  | Tabs | `Attività`, `Approvazioni` |
  | No decided approvals that day | `Niente` (existing) |
  | Recipients | `a {{who}}` |
  | Grant line | `sempre consentito`, `dal {{date}}` |
  | Expand / collapse | `Dettagli`, `Nascondi dettagli` |

- [ ] **Step 1: Write the failing tests.**
  - **Go:**
    - `bridge` test: a tool with `Title` and one with only `Annotations.Title` fill `Spec.Title`; one with neither leaves it empty.
    - `parkedCallRecord` test: title and recipients are recorded; a `writeOnly` recipient field gives `••••`.
    - `reader` tests: approvals land in `Day.Approvals`, not `Rows`, each capped at 50 with its own omitted count.
    - Extend `TestSnapshotApprovalsTwoIdentities`: title and recipients round-trip through Postgres.
    - Grant test: a grant made from an accepted card stores its title.
  - **Web:**
    - `activityWords`: the title is `title` (else `toolName`), plus `a {recipients}`; the line is the outcome word plus scope or status line; the default for an unknown status is `Scaduta` (ledger R4).
    - Grant line: only non-empty parts that differ from the tool name.
    - `ActivityPanel`: two tabs; Attività has no approval rows; Approvazioni shows the grants first, then the days; a row expands to show `brief`; each grant has `aria-label` naming it (ledger R5); a failed revoke shows an error.
    - The decide mutations invalidate `['activity']` and the grants key.
- [ ] **Step 2: Run them and watch them fail.**
- [ ] **Step 3: Implement.**
- [ ] **Step 4: Run them and watch them pass.**
- [ ] **Step 5: Commit:** `Give approvals their own tab, titled by the tool's declared title`.
- [ ] **Step 6: VM E2E.**
  1. Raise two `[aura-misura]` cards in a chat (sends to the operator's own address only): approve one once, and one with "sempre".
  2. With the panel open on Approvazioni, check that each row and the grant appear without a reload, titled "Send a message · a {address}".
  3. Expand a row and check the masked arguments.
  4. Revoke the grant.
  5. Check that Attività shows no approval rows.
  6. Name every card in the verification file.
- [ ] **Step 7: Update the verification file and stop** for the operator's evaluation.

### Task 2c: A failed run reads as failed; "Dettagli" shows the card's arguments

Spec: "After the Task 2b VM check". Measured on `aura:lab-03e735b58`:
- A card approved once was recorded `done`, although `mail__send_message` returned `failed to queue message`. Its row read `Approvata · solo questa volta`.
- "Dettagli" showed `(args: account_id: …; from: …; subj…`, cut at 120 runes.

**Risky (runner records):** opus for implementer and review.

**Inventory first (CLAUDE.md "Inventory before invention").** Before adding any column:
- Check whether the call's outcome is already recorded and linked to the approval record. Candidates:
  - `aura.tool_invocations` (`tool_call_id`, `status`, `error`), against `tool_approvals.tool_call_id`, for the resumed execution;
  - the record's own `ran_note`.
- Check whether the card's rendered arguments survive the decision. Candidate: `aura.paused_states.resume_context` → `approval_presentation.params.args`, keyed by `tool_approvals.pause_token`. Check whether paused states are pruned after resolution.
- Use what exists when it is reliable for a decided card of today and yesterday. Otherwise add a column to `tool_approvals`, numbered at landing (`ls internal/db/migrations/ | tail -1`), and fill it where the record is written:
  - the outcome where the runner marks it `done`;
  - the card arguments in `parkedCallRecord`, capped.
- Record which path was taken, and why, in the report.

**Interfaces:**
- **Wire.** An approval row adds:
  - `failed: true` when the accepted call's tool returned an error;
  - `details: string`, the card's masked arguments, one `key: value` per line (else absent, and the cockpit falls back to `brief`).
- **Copy (IT; EN mirrors it).** `non riuscita` (EN `failed`).
- **Words.**
  - `accepted`/`done` with `failed` gives the line `{scope} · non riuscita`, tone failed.
  - Every other status keeps its words.

- [ ] **Step 1: Write the failing tests.**
  - **Reader:** an accepted card whose call failed carries `Failed`; one that succeeded does not; a declined card never does.
  - **Integration (throwaway DB):** the outcome and the details round-trip for a card decided today.
  - **`activityWords`:** the failed line and tone.
  - **`ApprovalsTab`:** "Dettagli" renders `details` one line per argument, and falls back to `brief` when it is absent.
- [ ] **Step 2: Run them and watch them fail.**
- [ ] **Step 3: Implement.**
- [ ] **Step 4: Run them and watch them pass.**
- [ ] **Step 5: Commit:** `Show a failed approved call and the card's arguments in the Approvazioni tab`.
- [ ] **Step 6: VM E2E.**
  - Raise one `[aura-misura]` mail card that fails: no account, as measured. Approve it once.
  - Check that its row reads `… · non riuscita` in red, and that "Dettagli" lists the arguments one per line.
- [ ] **Step 7: Update the verification file and stop** for the operator's evaluation.

### Task 3: Mail alerts and the silence rule

**Files:**
- Modify: `internal/db/queries/mail_alert.sql` (+ `make sqlc`).
- Modify: `internal/activity/reader.go`, `reader_integration_test.go`.
- Modify: `web/src/activity/activityWords.ts`, `ActivityPanel.tsx`, their tests, `resources.activity.ts`.

**Interfaces:**
- Consumes: `Reader` (Task 1); the existing sqlc `GetMailAlertSettings`, for `failing_since` and `failing_cause`.
- Produces:
  - sqlc `ListAlertedMail(from, to)`: `verdict = 'alerted' AND judged_at >= $1 AND judged_at < $2`, inside `db.WithIdentityTx`.
  - Rows of `Kind: "mail_alert"` (`From` = `from_address`, `Subject`, `NotUseful` = `feedback = 'not_useful'`) at `judged_at`.
  - One `Kind: "mail_alert_down"` row (`Cause`) at `failing_since`, when that is not NULL. It goes in the day `failing_since` falls in, or in yesterday when it is older than yesterday, so that it is never lost.

- [ ] **Step 1: Write the failing tests.**
  - **`reader_integration_test.go`:**
    - `TestSnapshotMailAlerts`: A has two `alerted` ledger rows today (one `not_useful`), a `quiet` row and a `seen` row; B has one `alerted` row. A's today has exactly the two alerts.
    - `TestSnapshotMailAlertDown`: A's settings have `failing_since` = today 09:40 and cause `mail`. Today has one `mail_alert_down` row at 09:40. With `failing_since` NULL there is none.
    - `TestSnapshotMailAlertRunsAreSilent`: twenty `completed` `mail_alert` runs today produce no rows.
  - **`activityWords.test.ts`:**
    - a `mail_alert` row's title is `Avviso mail` and its line is `from — subject`; with `notUseful` it adds `segnato non utile`; its tone is `attention`;
    - a `mail_alert_down` row with cause `mail` and `at` 09:40 Rome reads `Non riesco a leggere la posta dalle 09:40`, with tone `failed`. One case each covers `model` and `context`.
- [ ] **Step 2: Run them and watch them fail.**
- [ ] **Step 3: Implement.**
- [ ] **Step 4: Run them and watch them pass.**
- [ ] **Step 5: Commit:** `Show mail alerts in the Activity panel, silent when nothing happened`.
- [ ] **Step 6: VM E2E.**
  1. From the operator's own address, send one mail the alert judges important.
  2. Wait for the tick, and see its row.
  3. Check that the hour's quiet ticks added none.
  4. The outage row is covered by `TestSnapshotMailAlertDown`: no outage is caused on the VM.
- [ ] **Step 7: Update the verification file and stop** for the operator's evaluation.

## Plan close

- [ ] **The PRD.** Add a dated paragraph to prd.md §12 recording the panel and what the E2E measured, and a cross-reference in §15 for the identity-scoped run read. Then commit.
- [ ] **One final whole-branch review** (opus), with fixes for Critical or Important findings only. Minors are fixed in one sweep.
- [ ] **The full Go gates and the coverage gate,** via the pre-push hook.
- [ ] **Push** from WSL with the recipe, then confirm that every CI job on the pushed SHA is green.
