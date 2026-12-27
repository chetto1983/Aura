# The Module Switch Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** an administrator turns the CRM on or off for the installation, within what a signed offline licence allows, and off means no containers, no tools, no skill and no page.

**Architecture:** `internal/modules` holds the fixed table of modules and a gate that computes "is it on?" from one row, `aura.installation`, on every read. The MCP runtime set, the container loop, the skill loader and the cockpit ask the gate. The licence and the settings page are added on top of a switch that already works.

**Tech Stack:** Go (`crypto/ed25519`, `encoding/pem`, pgx/sqlc), PostgreSQL, React 19, TanStack Query, vitest 5.

**Spec:** `docs/superpowers/specs/2026-12-27-module-switch-design.md`

## Global Constraints

- **Computed on every read, never written into another store:** no registry row, no `aura.settings` row, no `.env` value, no compose profile decides a module.
- **A failed read turns nothing off:** the last answer holds; before any answer a module is on.
- **Nothing deletes data.** The backup of `aura_crm` does not depend on the switch.
- **Container names are compiled in.** Only the appliance (`AURA_IN_CONTAINER=1`) stops containers.
- **Trial:** 30 days from `created_at`. **Grace after expiry:** 30 days. Both in code, no env var.
- **No new dependency.** One migration, numbered at landing with `ls internal/db/migrations/ | tail -1`; the branches `push-notifications-2` and `proposals` each carry one too.
- **The private key** never enters the repository, a log, a test or a chat.
- **Copy:** Italian and English, plain, no "Relaticle", no container name on the page.
- **Tests:** Go in WSL, `go test -race -count=1 -run '<names>' ./<touched package>/`; web on Windows, vitest on the touched files, then typecheck and lint.
- **Commits:** one per task, by pathspec, no AI attribution. Files under 600 lines. Push once, at the end.
- **Models:** `opus` for Tasks 1 and 2 and their review, `sonnet` for Task 3, `opus` for the final review.

## Review Focus

1. **Postgres does not answer while the loop ticks:** the CRM's containers keep running. Task 1.
2. **An explicit registry row enables `crm`** (`aura mcp enable crm`, or the MCP board) while the module is off: no tool mounts, at once or by the late mount. Task 1.
3. **Off and on within seconds,** or two administrators at once: the last switch wins, and the tools and containers end up matching it. Task 1.
4. **A licence pasted with spaces, Windows line ends or a mail's quoting,** or one for another installation: read when it is whole, otherwise refused with the reason, and the stored one stays. Task 2.
5. **The person is on the CRM page when it is turned off:** they land on the chat, not on an error. Tasks 1 and 3.

## Decisions taken while writing this plan

- **The row stores what is off,** not what is on: a module bought is on without a second step.
- **Task 1 allows every module,** because there is no licence yet. Task 2 narrows it. Neither is pushed before both are done, so no installation sees the state between.
- **The module's containers reuse `localsidecars`' loop** with the module's name as the `Backend`. The loop, its settling and its status stay as they are.
- **A module turned on mounts through `scheduleLateMount`.** Its first attempt comes after 30 s, about what the container needs. Task 1 measures it.
- **Task 3 builds on the settings' list of `strumenti-1`,** on master since the afternoon of 2026-12-27.
- **Two findings of the final review are left as they are.** A colleague writing a CRM note when an administrator turns the CRM off lands on the chat with no word about it: turning it off is rare and announced by who does it. `aura mcp disable crm` with the module on leaves the page saying "on": it is an operator's explicit command.
- **The work is in a worktree,** `D:/tmp/aura-module` on the branch `module-switch`: two other sessions land from `D:/Aura` the same day. The migration is 0202 there, after the proposals' 0199 and the notifications' 0200 and 0201, and takes the next free number at landing.
- **The lab VM is shared by those sessions:** its database is already at 0200, so this branch is deployed there only once both are on master and in it.

## File structure

- New, Go: `internal/modules/{modules,gate,store}.go`, `internal/modules/{licence.go,licence.pub}` (Task 2), `internal/agui/modules_api.go`, `cmd/aura/serve_modules.go`, `internal/db/queries/installation.sql`, `internal/db/migrations/NNNN_installation.{up,down}.sql`.
- Changed, Go: `cmd/aura/{mcp_registry,serve_sidecars,serve_agui,serve_webui_musr,skills_roots}.go`, `internal/skills/loader.go`, `internal/agui/{audit_api,crm_api,server,server_routes}.go`, `scripts/coverage_package_policy.json`.
- Changed, web (Task 1): `shell/modes.ts`, `AppShell.tsx`, `admin/{adminApi,useAdmin}.ts`, the drawer that lists `PHONE_DRAWER_PAGES`.
- New, web (Task 3): `settings/admin/ModulesPage.tsx`, `settings/modulesApi.ts`; changed: `settings/settingsSections.ts`, `i18n/resources.settings.ts`.

---

### Task 1: The switch, live on the VM

**Interfaces — Produces:**
- `type Module struct { Name, Recipe, Skill string; Containers []string }`; `func All() []Module`; `func ByName(name string) (Module, bool)`.
- `type Row struct { InstallationID string; CreatedAt time.Time; Licence string; Off []string }`.
- `type Reader interface { Installation(ctx context.Context) (Row, error) }`; `Store` implements it, with `SetOff(ctx, name string, off bool, by string) error` (one `UPDATE`, so two administrators never lose each other's switch).
- `func NewGate(r Reader) *Gate`; `(*Gate).On(ctx, name string) bool`; `(*Gate).Names(ctx) []string` (those on, never nil). An unknown name is off. A nil `*Gate` answers on.
- `GET /api/admin/modules` → `{"modules":[{"name","on","state"}]}`, `state` as `localsidecars` reports the first container. `PUT /api/admin/modules/{name}` with `{"on":bool}` → 204; 404 unknown; 409 `module_not_allowed` (Task 2). Both behind `identity.create`.
- `GET /api/me` gains `modules: string[]`, never omitted.

- [x] **Step 1: failing tests for the gate**, in `internal/modules/gate_test.go`:
  - `TestGateKeepsTheLastAnswerWhenTheReadFails`: off, then an error: still off; on, then an error: still on.
  - `TestGateIsOnBeforeAnyAnswer`, `TestNilGateIsOn`, `TestUnknownModuleIsOff`.
- [x] **Step 2: run them red**, implement `modules.go` and `gate.go`, run them green.
- [x] **Step 3: migration, queries, store.** `aura.installation (singleton boolean PRIMARY KEY DEFAULT true CHECK (singleton), id uuid NOT NULL DEFAULT gen_random_uuid(), created_at timestamptz NOT NULL DEFAULT now(), licence text NOT NULL DEFAULT '', modules_off text[] NOT NULL DEFAULT '{}', updated_at timestamptz NOT NULL DEFAULT now(), updated_by text)`, the principal as in `aura.settings`, the row inserted by the migration, the grants of its neighbours. `db_integration` test: the row exists after the migration, its id survives `SetOff`, turning off twice stores the name once, and two concurrent `SetOff` on two names keep both.
- [x] **Step 4: tools.** `mcpRuntimeSetContext` removes, from both maps, every server whose source is the recipe of a module that is off. Tests: `TestRuntimeSetDropsAModuleThatIsOff` with no row, and with an explicit enabled row under the name `crm` and under another name with the same source.
- [x] **Step 5: containers.** `serve_sidecars.go` appends the modules' containers to `DefaultSidecars()` and merges their wanted state. Test: a failing settings read and a failing installation read leave the modules wanted.
- [x] **Step 6: skill.** `skills.Config` gains `Hidden func(name string) bool`, applied in `List` and `Get`, not in `scan`, so a switch shows at once. Every loader built in `cmd/aura` passes it. Tests in `internal/skills` for both methods.
- [x] **Step 7: routes.** `modules_api.go`, the two admin routes in `registerMUSRRoutes`, `modules` in `meDTO`, and `crmRoute` answering 404 `{"error":"module_off"}` first. After the store accepts a switch, `cmd/aura/serve_modules.go` calls `live.Unmount` or `live.scheduleLateMount`. Tests: a member gets 403; `modules` is `[]` and not `null`; `/api/crm/summary` answers 404 when off.
- [x] **Step 8: cockpit.** `visibleModes(modes, isAdmin, modules)` drops `crm` unless `modules` holds it, and the phone's drawer goes through it. While `/api/me` has not answered, nothing is dropped (`PasswordChangeGate` waits for it already). `['me']` is read again after a switch. Tests: `modes` with and without the module; a stored surface `crm` opens the chat when it is off.
- [x] **Step 9: commit**, then `bash scripts/lab_vm_deploy.sh aura` from WSL.
- [x] **Step 10: E2E on the lab VM**, in the operator's Chrome and through the real agent, written to `docs/superpowers/verification/2026-12-27-module-switch.md`:
  1. The CRM as it is: containers, tools, page, memory of the three containers.
  2. Off: seconds until the tools go, the containers stop, the page goes. "Quante aziende ho nel CRM?" gets an honest answer with no CRM tool.
  3. `aura mcp enable crm` while off: no tool.
  4. `docker compose up -d` while off: how long the containers run. Then an update that changes the payload, while off: the updater waits on a container the loop stops (review M5), and it skips the images of a stopped module (M6). Fix there what the run shows.
  5. On: seconds to the first tool, whether the worker and scheduler start after `aura-crm` is healthy, and the same record as in 1.
  6. The nightly backup's `aura_crm` dump while off.
- [x] **Step 11: review** (`opus`), then stop and evaluate with the operator.

### Task 2: The licence

**Interfaces — Consumes:** `Row`, `Gate`, `Store` from Task 1. **Produces:**
- `type Licence struct { Customer, Installation string; Modules []string; Issued time.Time; Expires *time.Time }`.
- `func Parse(text string, key ed25519.PublicKey) (Licence, error)`; errors `ErrMalformed`, `ErrSignature`; `Accept` adds `ErrOtherInstallation` and `ErrExpired`.
- `type Reason string`: `licensed`, `trial`, `grace`, `expired`, `other_installation`, `not_included`, `none`, `invalid` (a stored licence today's key does not verify).
- `func Allowed(row Row, key ed25519.PublicKey, module string, now time.Time) (bool, Reason, time.Time)`; the time is when it ends, zero for never.
- `NewGate(r Reader, key ed25519.PublicKey, now func() time.Time)`.
- `GET /api/admin/modules` gains `reason` and `until` per module, plus `installation` and `customer`. `PUT /api/admin/licence` with `{"licence":string}` → 204, or 422 `licence_malformed`, `licence_signature`, `licence_other_installation`, `licence_expired`.

- [x] **Step 1: failing tests** in `licence_test.go`, with a key pair made in the test: a round trip; one changed byte is `ErrSignature`; text around the block, CRLF and trailing spaces still parse; another installation; a table for `Allowed` at day 29 and day 31 of the trial, at expiry, at 29 and 31 days after it, with no expiry, and with the module missing from the licence during the trial (allowed) and after it (not).
- [x] **Step 2: implement**, green. The signature is checked on the bytes before `json.Unmarshal`.
- [x] **Step 3: the page that signs,** in the private repository `chetto1983/aura-licence` (operator, 2026-12-27, in place of a command in this one). `licence.golden` is in both, with a throwaway key.
- [x] **Step 4: the real key,** made with `openssl` on the operator's machine. Only `internal/modules/licence.pub` is committed. The operator keeps a protected copy elsewhere.
- [x] **Step 5: route and gate**, with a test that a refused licence leaves the stored one.
- [x] **Step 6: commit, deploy, E2E:** the VM in trial; a licence for another installation refused; the VM's own licence accepted; the row's `created_at` moved back 31 days with no licence, and the CRM goes off by itself. The row is put back afterwards.
- [x] **Step 7: review** (`opus`), then stop with the operator.

### Task 3: The page "Moduli"

**Consumes:** the routes of Tasks 1 and 2.

- [x] **Step 1: failing tests** for `ModulesPage`: one row per module with its switch and reason; the switch reads `starting` until the module runs; a module that is not allowed has its switch disabled with the reason beside it; a refused licence says why and keeps the text; the installation's code copies.
- [x] **Step 2: implement** the page as an admin page after `backends`, icon `Blocks`, Italian and English.
- [x] **Step 2b: the warning** (operator, 2026-12-27): `web/src/shell/ModulesEnding.tsx`, one line for administrators in the last 7 days before a trial, a licence or its grace ends.
- [x] **Step 3: gates:** vitest on the touched files, `npm run typecheck`, `npm run lint`, `npm run deadcode`, then rebuild `internal/webui/dist`.
- [x] **Step 4: commit, deploy, E2E** in the operator's Chrome at desktop and phone width: off, on, paste a licence. Pictures in the verification file.
- [ ] **Step 5: review** (`sonnet`), the final review of the whole plan (`opus`), the PRD amendment that records what was measured, the roadmap, then the push and its CI.
