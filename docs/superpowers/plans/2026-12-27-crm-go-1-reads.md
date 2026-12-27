# The CRM in Go, Part 1: It Reads. Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** on the lab VM, the cockpit's CRM and the agent read companies, people, deals, tasks, notes, the pipeline and the history from a Go service that stands in Relaticle's place, on the same database.

**Architecture:** `internal/mcpresource` takes the token check and the MCP server skeleton out of `cmd/arcadedb-mcp`. `internal/crm` reads Relaticle's tables, `internal/crm/crmserver` serves the MCP tools and REST routes, `cmd/aura-crm` wires them. Relaticle's answers to a fixed list of questions are recorded once, with the database they came from, and every test replays them against the Go service.

**Tech Stack:** Go 1.27, go-sdk v1.9.1, jwx v4, pgx v5, sqlc, golang-migrate v4, `oklog/ulid/v2`, PostgreSQL 18, Docker.

**Spec:** `docs/superpowers/specs/2026-12-27-crm-go-design.md`

## Global Constraints

- **No installation runs the Go image in this plan.** `compose.yaml`, the updater, the module's row and Aura's CRM code do not change. Only the lab VM swaps, and it goes back to Relaticle at the end of each task.
- **Existing rows are never rewritten.** The only writes are a person's first sight, their name, email and role, and the service's own migration table.
- **Written from answers, not from PHP.** The implementer works from the recorded answers, the database's structure and this plan, and does not open Relaticle's source. Its descriptions, hints and error texts are ours, in our words.
- **Same tool names, arguments and JSON** as `internal/agent/mcptools/testdata/crm/relaticle.json` for the 16 read tools kept: `list-*`, `get-*` of the five entities, `get-crm-schema-tool`, `get-crm-summary-tool`, `aggregate-opportunities-tool`, `list-activity-tool`, `search`, `who-ami-tool`. Not served: `fetch`, `list-custom-fields-tool`, any write.
- **Limits:** `per_page` at most 25, 20 filter conditions, 3 levels, search `limit` at most 20 per entity.
- **Every value is a query parameter; every column and field name comes from a fixed table or from `custom_fields` by id.**
- **Tool annotations:** `readOnlyHint: true`, `destructiveHint: false`, `idempotentHint: true`, `openWorldHint: false`.
- **Env of the service:** `AURA_CRM_DB_URL` (no password in it), `AURA_CRM_DB_PASSWORD`, `AURA_CRM_ISSUER`, `AURA_CRM_JWKS_URL`, `AURA_CRM_AUDIENCES`, `AURA_CRM_BASE_URL` (what record links start with), `AURA_CRM_LISTEN` (default `0.0.0.0:8080`). The three middle names are Relaticle's own today.
- **Files under 600 lines, coverage 85% per new package,** each with its line in `scripts/coverage_package_policy.json`.
- **Tests:** Go in WSL, `go test -race -count=1 -run '<names>' ./<touched package>/`. Database tests carry `db_integration`, run on a throwaway database made with `dbtest.DrillDatabase`, never on `aura_crm`, and learn their environment through `internal/testenv`.
- **Commits:** on `master`, one per task, by pathspec, no AI attribution, no push before the end.
- **The VM is shared.** Before each deploy ask the other sessions (`ListAgents`); synthetic records are marked `[aura-misura]`.
- **Models:** `opus` for Tasks 1, 2 and 4 with their reviews and for the final review, `sonnet` for Tasks 3, 5 and 6.

## Review Focus

1. **Aura restarts while someone uses the CRM or the memory:** its keys cannot be fetched for some seconds. The answer is 503, never 401, and the next call works with no new sign-in. Task 1.
2. **A person changes email in Aura to one another person already has in the CRM:** they still get in, with the old email kept, and nobody gets the other's records. Task 2.
3. **A value whose custom field was hidden, or a stage that was deleted while deals still carry it:** the record opens, the list does not fail, and the deal is still counted. Tasks 3 and 5.
4. **Search text with `%`, `_`, `\`, accents, an apostrophe or 255 characters of emoji:** taken literally, no error and no list of everything. Task 4.
5. **Late evening in Rome, already the next day in UTC:** "overdue" and "due this week" follow the person's time zone. Task 5.

## Decisions taken while writing this plan

- **Recorded once, replayed for ever.** The spec wanted a comparison job in CI. Relaticle's image is pinned by digest, so its answers do not change: they are recorded once with the database they came from, and the replay is an ordinary `db_integration` test. The recorder stays as a script for plans 2 and 3.
- **Error answers are compared as errors, not word for word.** The replay checks that both refuse; our text has its own test.
- **`oklog/ulid/v2` is a new direct module.** The one already in `go.mod` is the old v1.3.1, pulled in by something else.
- **The seed of a new installation is in Task 6,** where the live tests need an empty database to work. Until then the service runs only where Relaticle has made the tables.
- **The Go image has its own folder,** `docker/aura-crm-go`, until the cutover gives it the name. It is built by tests and by the lab deploy, and published nowhere.
- **Aura is restarted at each swap in the lab,** because it reads a server's list of tools when it mounts it.
- **Relaticle opens a person the Go service created:** its sign-in completes a missing token by itself. Read in our own overlay (`AuraUserResolver.php`), and checked in Task 2.

## File structure

- **New, shared:** `internal/mcpresource/{issuers,verifier,http,serve}.go`, moved from `cmd/arcadedb-mcp/{auth,auth_issuers,main}.go` with their tests.
- **New, database:** `internal/crm/crmdb/{migrate,columns}.go`, `internal/crm/crmdb/migrations/0001_relaticle_tables.{up,down}.sql`, `internal/crm/crmdb/queries/*.sql`, `internal/crm/crmdb/sqlc/` (generated, second entry of `sqlc.yaml`), and in Task 6 `seed.go`.
- **New, domain:** `internal/crm/{store,signin,entities,fields,records,list,filter,filter_sql,search,schema,pipeline,summary,history,stages}.go`.
- **New, server:** `internal/crm/crmserver/{server,tools_records,tools_overview,rest}.go`, `cmd/aura-crm/main.go`, `docker/aura-crm-go/Dockerfile`.
- **New, recorder:** `scripts/crm_oracle.sh`, `internal/crm/oracle/{issuer,dataset,questions,record}_test.go` (build tag `crm_oracle`).
- **Recorded:** `internal/crm/testdata/relaticle/{structure.json,rows.sql,recorded.json}` and `answers/{account,records,filters,overview}/*.json`.
- **Changed:** `cmd/arcadedb-mcp/*`, `scripts/lab_vm_deploy.sh`, `scripts/mcp_live_integration.sh`, `internal/webauth/mcp_crm_live_integration_test.go`, `scripts/coverage_package_policy.json`, `sqlc.yaml`, `go.mod`, `.github/workflows/ci.yml`.

---

### Task 1: The shared server foundation, with the memory running on it

**Files:** create `internal/mcpresource/`; modify `cmd/arcadedb-mcp/{main,auth,auth_issuers}.go` and their tests, `scripts/lab_vm_deploy.sh`, one comment in `.github/workflows/ci.yml`.

**Interfaces — Produces:**
- `type Issuer struct { Name, JWKSURL string }`; `func NewIssuer(name, jwksURL string) Issuer`; `func ParseIssuers(raw string) []Issuer`.
- `type Config struct { Issuers []Issuer; Resource string; Audiences []string; Scope string; RequiredClaims []string }`.
- `var ErrKeysUnavailable error`; `func NewVerifier(cfg Config, client *http.Client) *Verifier`; `(*Verifier).Verify(ctx context.Context, raw string, r *http.Request) (*auth.TokenInfo, error)`. `TokenInfo.UserID` is what `tenantIdentity` gives today; `Extra` holds `iss`, `sub`, `client_id` and each of `RequiredClaims`. A token without one of them, or with it blank, is `auth.ErrInvalidToken`.
- `func Handler(cfg Config, verify auth.TokenVerifier, maxBody int64, next http.Handler) http.Handler`: the bearer check with the resource metadata address, the body cap, and 503 with `Retry-After: 5` for `ErrKeysUnavailable`.
- `func Mux(cfg Config, verify auth.TokenVerifier, maxBody int64, server *mcp.Server) *http.ServeMux`: `/mcp`, `/mcp/`, the three metadata addresses, `/health`.
- `func Serve(ctx context.Context, addr string, handler http.Handler, logger *slog.Logger) error`: 15 s to read headers, 120 s to write, 10 s to stop.

- [ ] **Step 1: failing tests** in `internal/mcpresource/http_test.go`:
  - `TestKeysOutOfReachAnswer503`: a JWKS server that refuses connections → 503, `Retry-After: 5`, no `WWW-Authenticate`; the JWKS server comes back → the same token gets 200.
  - `TestMissingRequiredClaimIs401`: `RequiredClaims: ["email", "name"]`, a token with no email, and one with `"  "` → 401.
  - `TestRequiredClaimsReachTheHandler`: `Extra["email"] == "anna@example.test"`.
- [ ] **Step 2: run them red**, then move the code: `git mv` the three auth tests first so history follows, export what `cmd/arcadedb-mcp` uses, keep every existing assertion. The verifier wraps a failed fetch in `ErrKeysUnavailable`. `Handler` calls the verifier once itself, answers 503 on that error, and hands the result to `auth.RequireBearerToken` otherwise.
- [ ] **Step 3: `cmd/arcadedb-mcp` uses it.** Its environment names, defaults and log lines stay. The comment in `ci.yml` near line 1008 that says `initialize` answers 500 is corrected to 503.
- [ ] **Step 4: run** `go test -race -count=1 ./internal/mcpresource/` and, in `cmd/arcadedb-mcp`, the tests whose files changed. Expected: PASS.
- [ ] **Step 5: the lab can replace a sidecar.** `lab_vm_deploy.sh` gains the target `memory`: it builds `cmd/arcadedb-mcp`, makes a child of the running image and writes `/opt/aura/lab/compose.memory.yaml`. `compose()` adds every `/opt/aura/lab/compose.{memory,crm}.yaml` that exists, so another session's `aura` deploy keeps it. `lab_vm_deploy.sh memory-back` removes the file and brings the published image up.
- [ ] **Step 6: commit**, then on the VM: `lab_vm_deploy.sh memory`. In the cockpit ask Aura to remember a `[aura-misura]` fact and recall it in a new chat; restart `aura` and recall again. The log of `aura-arcadedb-mcp` shows no error. Delete the fact, then `memory-back`.
- [ ] **Step 7: write** `docs/superpowers/verification/2026-12-27-crm-go-1-reads.md` and stop with the operator.

### Task 2: Relaticle's answers on file, and a person signed in by Go

**Interfaces — Consumes:** Task 1's `Config`, `NewVerifier`, `Mux`, `Serve`.

**Produces:**
- `scripts/crm_oracle.sh record` and `scripts/crm_oracle.sh back`.
- An answer file: `{"person","role","call","arguments","is_error","answer"}`, `call` a tool's name or `GET /api/v1/…`. `recorded.json`: `{"at","image","base_url"}`.
- `crmdb.Migrate(ctx context.Context, url string) error`; `crmdb.CheckColumns(ctx context.Context, pool *pgxpool.Pool) error`.
- `crm.New(pool *pgxpool.Pool, opts crm.Options) *crm.Store`, `Options{ Now func() time.Time; BaseURL string }`.
- `type Claims struct { Issuer, Subject, Name, Email string }`; `type Role string` with `RoleAdmin = "admin"`, `RoleMember = "member"`; `func ParseRole(header string) Role`.
- `type Caller struct { UserID, WorkspaceID, Name, Email, Timezone string; Role Role }`; `(*Store).SignIn(ctx context.Context, claims Claims, role Role) (Caller, error)`; `ErrEmailTaken`, `ErrNoWorkspace`; `(*Store).Account(ctx context.Context, caller Caller) (Account, error)`.
- `crmserver.New(store *crm.Store, cfg mcpresource.Config, verify auth.TokenVerifier) http.Handler`.
- In tests: `replay(t *testing.T, folder string)`, which every later task calls.

- [ ] **Step 1: the recorder.** The script starts a disposable Postgres (`scripts/lib/disposable_stack.sh`) and Relaticle as `scripts/mcp_live_integration.sh` does, with the recorder's own token issuer in place of `aura serve`, and removes both at the end. `dataset_test.go` writes through Relaticle's own tools: 12 companies, 30 people, 30 deals over every stage, 20 tasks, 20 notes. Among them: every custom field type; empty values; `Società Àgorà & Figli`, `D'Amico`, `100%_ok\`, emoji, a 255-character name; two people without a company; a note linked to three kinds of record; five deleted records; a hidden field with values; tasks overdue, due today, due in three days and done; two people, one administrator and one member; edits that fill the history from both sources (`mcp`, `api`).
- [ ] **Step 2: the questions**, `questions_test.go`, about 150 in four folders: every kept tool with no arguments, with each argument, at its limit and past it; every filter the spec keeps, alone and combined; ids that do not exist, are deleted or belong to another kind; both roles; `GET aura/stages`, `GET aura/fields/{people,company,opportunity}` and their options. Calls rotate over five people, because Relaticle allows 120 a minute for each.
- [ ] **Step 3: record** and commit the files. `rows.sql` is data only, of the spec's 18 tables, with `users.password` emptied. `structure.json` holds each column's name, type, nullability and default, and each unique rule and index. Check by eye that no secret and no real name is in them.
- [ ] **Step 4: failing database tests:**
  - `TestMigrateMakesRelaticlesTables`: on an empty database, the result equals `structure.json`.
  - `TestMigrateLeavesAnInstallationAlone`: on a database already holding the tables and `rows.sql`, structure and rows are the same after two runs.
  - `TestCheckColumnsNamesWhatIsMissing`: drop `people.company_id` → an error containing `people.company_id`; change `tasks.title` to `integer` → an error naming it.
- [ ] **Step 5: implement** the migration (`CREATE … IF NOT EXISTS`, migration table `aura_crm_migrations`), then the column check, run them green.
- [ ] **Step 6: failing tests for the sign-in:**
  - `TestFirstSightRace`: eight at once → one row in `users`, one in `aura_identities`, one in `workspace_user`.
  - `TestRoleFollowsEachCall`: `admin`, `member`, `""`, `owner` → admin, member, member, member, in the table and in `Caller`.
  - `TestEmailHeldByAnotherAccount`: a new person → `ErrEmailTaken` and no new row; a known person → signed in, the old email kept, the name updated.
  - `TestSignInReadsOnly`: a second call by the same person with nothing changed writes no row.
- [ ] **Step 7: implement** `signin.go`. The lock is `pg_advisory_xact_lock(hashtextextended('aura-identity ' || issuer || ' ' || subject, 0))`, Relaticle's own, so the two never race each other. Emails are stored trimmed and lower-case; ids are lower-case ULIDs. `ErrEmailTaken` answers 401, `ErrNoWorkspace` 503.
- [ ] **Step 8: `who-ami-tool`, the server and the image.** `cmd/aura-crm/main.go` checks the environment, migrates, checks the columns, serves. The Dockerfile follows `docker/arcadedb-mcp/Dockerfile`. `replay(t, "account")` is green. It sets the clock to `recorded.json`'s `at`, compares JSON by meaning and not by key order, and holds the only list of accepted differences, each with its reason.
- [ ] **Step 9: the way back.** `crm_oracle.sh back`: the Go service signs a new person in, stops, Relaticle starts on that database, and the same person gets 200 and their own name from `who-ami-tool`.
- [ ] **Step 10: the lab.** `lab_vm_deploy.sh crm` builds the image on the VM, writes `compose.crm.yaml` (image, environment, health check on `/health`, no volume), brings `aura-crm` up and restarts `aura`; `crm-back` undoes it.
- [ ] **Step 11: commit**, then on the VM: `crm`; ask Aura "chi sono nel CRM?": the right name, role and colleagues. `crm-back`; the cockpit's CRM works as before. Update the verification file and stop with the operator.

### Task 3: Lists and records

**Produces:**
- `type Entity struct { Type, Table, Title, List, Get string }` for `company`, `people`, `opportunity`, `task`, `note`; `func EntityOf(morph string) (Entity, bool)`.
- `type ListQuery struct { Filter map[string]any; Sort Sort; Include []string; Page, PerPage int }`; `type Sort struct { Field string; Desc bool }`.
- `(*Store).List(ctx context.Context, c Caller, e Entity, q ListQuery) (Page, error)`; `(*Store).Get(ctx context.Context, c Caller, e Entity, id string, include []string) (Record, error)`; `ErrNotFound`; `(*Store).Schema(ctx context.Context, c Caller, e Entity) (Schema, error)`.
- `type InputError struct { Text string }`: what the person or the agent can correct; anything else is logged and answered as an internal error without its text.

- [ ] **Step 1: failing replays:** `TestReplayRecords` = `replay(t, "records")`. Accepted differences: the schema's explanatory texts, and in `filterable_fields` the conditions on a related record's fields.
- [ ] **Step 2: failing tests:**
  - `TestListCostsTheSameForOneAndTwentyFive`: a pgx tracer counts the queries of a list with every include: equal for 1 and 25 records, at most 6.
  - `TestHiddenFieldAndLostOptionStillRead`: a value of a hidden field, and a stage option deleted by hand → the record is answered, no error.
  - `TestUnknownIncludeAndSortAreRefusedByName`: the text lists the accepted ones.
- [ ] **Step 3: implement** `entities.go`, `fields.go` (the custom fields of an entity, read once per call), `records.go`, `list.go`, `schema.go` and the tools. Order: the asked field, then `id`; by default newest first, then `id`. Custom values come in one query for the page.
- [ ] **Step 4: run green**, commit, deploy `crm`. On the VM with the synthetic records: the three lists, their second page and their order; a company, a person and a deal open with their notes, tasks and people; a note keeps its formatting. Then `crm-back`, verification file, stop.

### Task 4: Filters and search

**Produces:** `func ParseFilter(raw map[string]any, fields FieldSet) (Filter, error)`; `(Filter).SQL(args *[]any) string`; `(*Store).Search(ctx context.Context, c Caller, query string, limit int) (SearchResult, error)`.

- [ ] **Step 1: failing replays:** `TestReplayFilters` = `replay(t, "filters")`, searches included.
- [ ] **Step 2: failing tests:**
  - `TestUnknownConditionIsRefused`: an unknown field, an operator the field does not take, a condition on a related record's field, 21 conditions, 4 levels, `{"name": {}}` → `InputError` naming the wrong part and what is accepted. None returns a list.
  - `TestSearchTakesTextLiterally`: `%`, `_`, `\`, `100%_ok\`, `D'Amico`, 255 emoji → only true matches; 256 characters and an empty text → `InputError`.
  - `TestFilterNeverWritesAValueIntoSQL`: a fuzz test over names and values: the SQL text holds only words from the fixed tables and `$n`.
  - `TestPhoneFoundHoweverWritten`: `+39 02 123456`, `02123456` and `02-123456` find the same person, as far as the recorded answers do.
- [ ] **Step 3: implement.** The filter becomes a tree of typed conditions first and SQL after. A custom field's condition is an `EXISTS` on `custom_field_values` by field id and the column of its type.
- [ ] **Step 4: run green**, commit, deploy `crm`. On the VM: the cockpit's filters by stage, owner and text, "assegnati a me", the search box; and three questions to Aura with a real model ("quali trattative sono ferme da un mese?", "chi abbiamo da Àgorà?", "le mie attività aperte"), noting each filter it writes and each refusal. Then `crm-back`, verification file, stop.

### Task 5: Pipeline, summary, history and stages

**Produces:** `(*Store).Aggregate(ctx context.Context, c Caller, by string, from, to *time.Time) (Aggregate, error)`; `Summary(ctx, c) (Summary, error)`; `Activity(ctx context.Context, c Caller, q ActivityQuery) (ActivityPage, error)` with `type ActivityQuery struct { RecordType, RecordID string; Days, Page int }`; `Stages(ctx, c) ([]Stage, error)`; `Fields(ctx context.Context, c Caller, e Entity) ([]FieldSetting, error)`; `FieldOptions(ctx context.Context, c Caller, e Entity, fieldID string) ([]Option, error)`; the three `GET` routes under `/api/v1/aura/`.

- [ ] **Step 1: failing replays:** `TestReplayOverview` = `replay(t, "overview")`. Accepted difference: `days` above 30, or absent with a record, gives the whole history.
- [ ] **Step 2: failing tests:**
  - `TestDueFollowsThePersonsDay`: clock at `2026-12-27T23:30:00Z`, time zone `Europe/Rome`: a task due on the 27th is overdue; with `UTC` it is due today.
  - `TestDealsOfADeletedStageAreCounted`: they appear in the total, under no stage, and nothing fails.
  - `TestAmountsAddUp`: `0.1 + 0.2` over a thousand deals equals the sum in cents, with no tail of digits.
  - `TestStagesRouteForAMember`: the answer recorded for a member.
- [ ] **Step 3: implement**, each as SQL that sums in the database, never by reading every deal.
- [ ] **Step 4: run green**, commit, deploy `crm`. On the VM: the pipeline with its columns, colours, counts and amounts beside a screenshot taken on Relaticle a minute before; the summary; the history of a record edited by Aura and by hand; "com'è la pipeline?" asked to Aura. Then `crm-back`, verification file, stop.

### Task 6: An empty installation, the live tests, and the measures

**Produces:** `crmdb.Seed(ctx context.Context, pool *pgxpool.Pool, now time.Time) error`: the owner, the workspace `aura`, the sections, fields, options and stages of a new installation in Italian, only when no workspace exists.

- [ ] **Step 1: failing test** `TestSeedIsWhatRelaticleMakes`: the recorder adds `answers/new/`, the schema of the five entities and the stages of an installation just born; a database seeded by Go gives the same, ids aside. `TestSeedOnce`: two services starting together make one workspace, and a second start changes nothing.
- [ ] **Step 2: implement**, under an advisory lock, in one transaction, after the migration.
- [ ] **Step 3: the live tests on the Go image.** `AURA_CRM_LIVE_SERVER=go` makes `scripts/mcp_live_integration.sh` build and start it, and runs the scenarios that only read: refusals, racing first calls (no `personal_access_tokens` row is asked of Go), roles, Italian schema. CI's job runs the tier once per server. Expected: PASS for both.
- [ ] **Step 4: at a larger size.** A generator fills a throwaway database with 20,000 companies, 50,000 people and 10,000 deals and runs the ten calls of the spec's table; the numbers and the query plans that read a whole table go in the verification file. An index is added only if a measure asks for it, in the service's own migration.
- [ ] **Step 5: the VM's measures.** With the 220 synthetic records, the spec's calls five times each through the cockpit on the Go service, and memory and image size, beside its targets. A target missed is written as missed, with the reason.
- [ ] **Step 6: close.** `scripts/coverage_package_policy.json` holds the four new packages at 85%; `bash scripts/coverage_docker.sh`; PRD §13 gets the dated paragraph with what was measured and what it does not prove; the final review by `opus` on the whole diff. Push from WSL, CI green on that SHA. The roadmap's row goes, and what is owed moves to "Owed by closed plans". Plan 2 is written after the stop with the operator.
