# The CMMS module: a maintenance register the agent reads and writes over MCP (2026-12-07)

## Intent

The operator asked on 2026-12-07 for a CMMS in Aura ("parti da https://github.com/Grashjs/cmms,
guarda come abbiamo fatto il CRM"). The use case behind it is an assistant for the maintenance technician at the machine, in
an Aura sold to customers. The operator then set the frame for this module:

- **Aura is sold in modules.** "Aura poi si vende a persone diverse: magari uno compra con CMMS,
  uno con CRM, uno solo con lo studio." The CMMS is a module of its own, mounted like the CRM.
- **Built in-house, not hosted.** Asked whether building from scratch is hard, the operator picked
  "A": a Go sidecar that serves MCP, mounted as a built-in recipe, with the cockpit over the same
  tools.
- **Everyone is an Aura identity** ("per il momento partiamo con tutti utenti di Aura"). Technicians
  and supervisors each sign in to Aura. Requests from people without an account, such as a QR code
  on the machine or Atlas's "request portal", are out of scope.
- **Manuals live in a team space of Aura, not in the CMMS.** The operator picked a dedicated space
  ("e se facessimo un bucket apposta?"), named for the team rather than for the CMMS, so that the
  manuals assistant can also be sold without the CMMS. That space is its own design (section 9).
  This module links an asset to its manuals once that space exists.

The technician tells the agent, in chat or on Telegram, "la pressa 3 perde olio". The agent finds
the asset and opens a work order on it. The supervisor sees the order, assigns it, and the
technician closes it with a note. Preventive maintenance plans open their work orders on time, by
themselves, and each person can ask the agent for a morning list of what falls due.

## Goals

1. A sidecar `aura-cmms` (binary `cmd/cmms-mcp`) serves MCP over streamable HTTP. It verifies
   Aura's per-identity JWT and keeps its data in its own database `aura_cmms` in Aura's Postgres.
2. One team register per installation. Every active Aura person is a user of the register:
   - Aura passes its directory to the register;
   - a token naming a user not yet in the directory creates it on first sight.
3. Locations, assets, work orders with a life cycle and a history, and preventive maintenance
   plans that generate their work orders.
4. Aura mounts it as the recipe `cmms`, with an authoritative risk table. Reads and writes run
   without asking; deletes go through the approval card.
5. Each person can schedule a recurring summary of what is due, delivered to Telegram, through
   Aura's existing scheduler.
6. A cockpit surface over the same tools, in plan 2.

## Non-goals

- **Requests from people without an Aura identity.** That covers the request portal, guest
  submissions and QR codes that open a form. Revisit if a customer asks.
- **A mobile app of its own.** Telegram, the cockpit on a phone and voice cover the technician.
- **Meter-based triggers** (machine hours, cycles) and condition-based maintenance. Plans are
  calendar-based in this design.
- **Costs, labour time, purchase orders, vendors, customers, signatures and custom fields.**
- **Webhooks and workflow automation** of Atlas's kind. Aura's agent and scheduler are the
  automation.
- **The team document space itself** (section 9).
- **The per-installation module switch.** It is its own design,
  [2026-12-27](2026-12-27-module-switch-design.md), and comes first. This module is one row of its
  table. The risk table and the default-on list described below are superseded by the tools' own
  annotations (operator, 2026-12-14) and by that switch.

## Anti-goals

- **A second agent or a second UI.** Aura is the agent; the cockpit is the UI.
- **Open-core traps.** Nothing in this module carries a usage cap or a feature gated by payment.
  Aura is MIT, and the module is too. **Amended 2026-12-27:** this line also excluded a licence key.
  The operator reversed that on 2026-12-14: whether the module may be turned on comes from a signed
  offline licence ([the module switch](2026-12-27-module-switch-design.md)).
- **Copying Atlas's code.** Atlas is AGPLv3. Its data model and states are read as a reference,
  and nothing is copied (section "Ecosystem search").
- **A gate the box already contains.** The register is team data. A write by the person or by the
  agent on the person's behalf is not a destructive action, and only deletes are gated
  (CLAUDE.md, "Not a prison").

## What exists today

### Aura (HEAD `c787bfd0a`)

All of this was read for this spec.

- **The resource-server check exists once.** `cmd/arcadedb-mcp/auth.go` (372 lines) and
  `auth_issuers.go` (136 lines) verify Aura's EdDSA JWT. They read the JWKS with a cache (5 minutes,
  1 MiB cap), check the issuer list, accept one of several audiences, require `scope` `mcp:tools`,
  and serve the protected-resource metadata. All of it is `package main`, and no `internal/`
  package offers it. `identityFromToken` (`identity.go:15-24`) and the mux, health and shutdown
  wiring in `main.go:115-169,212-215,309-355` are generic too. The handler must be `Stateless:
  true` on go-sdk v1.9.0 (`main.go:206-211`).
- **The gates a copy would trip.** `.golangci.yml` runs `dupl` at threshold 100 on every package
  but `_test.go` files, and `scripts/check-file-size.sh` caps every Go file at 600 lines. The
  coverage gate measures `./internal/...` only (`scripts/coverage_gate.sh:69-70`). Every new
  `internal/` package must be classified in `scripts/coverage_package_policy.json`, or
  `coverage_package_gate.py:113-116` fails.
- **A sidecar's database.** `aura db migrate` ends with `ensureCRMDatabase` (`cmd/aura/db.go:80,
  96-108`). It calls `db.EnsureCRMDatabase(ctx, bootstrapURL, "aura_crm", password)`
  (`internal/db/ensure_crm.go:14-44`), which ensures a login role and creates the database it
  owns. The function takes a name and a password; only the call site is the CRM's. The nightly
  backup dumps `aura_crm` as its own role (`internal/cron/handlers/backup.go:92-104`).
- **SQL in Go.** sqlc with pgx/v5 (`sqlc.yaml`: `internal/db/migrations`, `internal/db/queries`,
  `internal/db/sqlc`), migrations embedded and applied with golang-migrate iofs
  (`internal/db/migrate.go:21-56`).
- **Recipes.**
  - A recipe is mounted when it is in the registry or in the container's default-on list
    `calendar, whatsapp, browser, crm` (`internal/mcp/manager/runtimeset.go:53-54`).
  - An explicit registry entry wins, for example `aura mcp disable crm` (`runtimeset.go:96-124`).
  - No environment variable enables a single recipe.
- **Turning modules on and off.**
  - No sidecar has a compose profile tied to its recipe.
  - The CRM's three services always start (`compose.yaml:1543-1637`).
  - The installer's `--config` has no module selection (`scripts/install.sh:321-338`).
  - The spec of 2026-12-04 rejected compose profiles per sidecar as a second source of truth
    (`2026-12-04-cloud-sidecars-off-design.md:249-251`).
  - The cockpit's CRM is always listed. A missing mount answers 503 `crm_unavailable`, rendered as
    "not installed" (`internal/agui/crm_api_errors.go:28-29`, `web/src/crm/crmModel.ts:300-306`).
- **Where a new recipe touches Aura.** These are the CRM's points:
  - URL and catalog:
    - `internal/sidecarurl/sidecarurl.go:37-39`;
    - `internal/mcp/manager/catalog.go:23-28,98-113`;
    - the Source constant in `internal/mcp/managed_config.go:43-45`;
    - the default-on list.
  - OAuth and egress, as hard-coded cases:
    - `allowedMCPResource` in `internal/webauth/mcp_oauth_server.go:140-173`;
    - `isTrustedBuiltInHTTPRecipe` in `internal/mcp/egress_policy.go:69-79`.
  - Generic, with no edit needed: `FirstPartyRecipe`, `selfIssuable` and the late mount.
  - Risk:
    - `authoritativeRecipeActions` (`internal/agent/mcptools/bridge_risk.go:154-158`);
    - the CRM's own table in `bridge_risk_crm.go`.
  - Database, backup and secrets:
    - the database and backup above;
    - secrets in `scripts/install_env.sh:444-453` and `scripts/appliance_posture.sh:27-31`.
  - Images and services:
    - images in `scripts/publish_images.sh` and `scripts/security_scan/images.sh`;
    - the updater's `SIDECARS`/`MCP_SIDECARS` (`deploy/aura-image-update.sh:49,51`);
    - `internal/obs/catalog.go:245-250`.
  - Tests:
    - `cmd/aura/container_artifacts_test.go:401-443`;
    - `catalog_test.go`, `default_on_test.go`, `sidecarurl_test.go`, `mcp_oauth_server_test.go`.
- **The token's profile.** Every Aura MCP token carries `email` and `name`
  (`internal/webauth/mcp_token_profile.go`). The bridge sends `X-Aura-Actor-Run-Id` and
  `X-Aura-Actor-Role` on the agent's calls (`internal/agent/mcptools/bridge_actor.go:22-23`). The
  CRM's role travels per request in `X-Aura-Identity-Role`, never in the token
  (`internal/agent/mcptools/crm_role.go`).
- **The cockpit's CRM caller is CRM-specific.** That covers Relaticle's tool names, `crmEntities`,
  the `recipe:crm` Source check and the `/api/crm` routes. Its pattern is reusable: the mount
  looked up on each call, `servesRecipe(source)` (`crm_caller.go:64-71,163-172`), and "the browser
  never names a tool".
- **Time.**
  - The `task` tool schedules `reminder`, `agent_job` and `message` tasks on `at`, `every` or
    `cron` (`internal/agent/tools/task.go:174-180`).
  - An `agent_job` runs a fresh turn with the chat registry, MCP recipes included
    (`internal/cron/handlers/handler.go:164-205`). It needs one card when it is created
    (`task_consent.go:29-43,137-160`). At run time only destructive calls must be on that card.
  - `notify: telegram` reaches the scheduling identity's own accounts only (`task.go:201`).
  - A sidecar cannot push into Aura: there is no ingress, and the PIM watcher polls
    (`internal/pimwatch/client.go:69-79`).
  - The scheduler's zone is `AURA_SCHEDULER_TZ`, `Europe/Rome` by default (`compose.yaml:220`).
- **Documents are per identity.** That holds at every layer:
  - ArcadeDB `mem_<uuid>` with one credential per identity (`internal/arcadedb/tenant.go`);
  - Garage `aura-<identity>`;
  - one ingest worker per user identity (`internal/ingestsupervisor/supervisor.go:174-203`);
  - row-level security on `aura.assets`.

  A manual uploaded by one technician is not readable by another (section 9).
- **The consolidation spec has no maintenance ruling.** Its closest entry, on CRM Pro 360, ends
  "If ever, an MCP server Aura mounts" (`2026-10-09-consolidation-best-of-design.md:70-71`).

## Ecosystem search

**The whole need:** a self-hosted CMMS, under a licence that survives resale with no usage caps,
holding assets, work orders and preventive plans, that an agent reads and writes over its own MCP
with per-user tokens.

**Queries** (2026-12-07):
- WebSearch: "open source self-hosted CMMS MCP server work orders assets"; "Atlas CMMS MCP server";
  "open source self-hosted CMMS MIT OR Apache license REST API work orders preventive maintenance
  2026".
- `gh search repos cmms` and `gh search repos "maintenance management"`, sorted by stars.
- Activity counts are commits since 2026-09-07 from the GitHub API. The API returns at most 100 per
  page; Atlas's count reads two pages, the others fit in one.

| Candidate | Licence | Activity, 90 days | MCP | Taken / left |
|---|---|---|---|---|
| `Grashjs/cmms` (Atlas, revision `b8d4ea07`) | AGPLv3 or a commercial licence (Intelloop) | 184 commits (two pages read), most merged by one maintainer; 7 author emails on the first page | none | **Left: open core with caps in the code.** Without `LICENSE_KEY`: 50 assets, 10 locations, 10 PM schedules, 30 active work orders, 5 users, 100 parts, 10 meters, 10 checklists (`api/.../utils/Consts.java:52-62`). Enforced, for example, in `AssetService.checkUsageBasedLimit` ("You need a license to add a new asset"). API-key access needs the `API_ACCESS` entitlement (`security/ApiKeyAuthFilter.java:70`). `LicenseEntitlement.java` lists 35 entitlements, among them file attachments, asset hierarchy and low-stock alerts; where each is enforced was not read. Stack: Spring Boot, a React frontend, MinIO, Postgres 16; memory not measured. AGPL alone is not the reason: Relaticle is AGPL and ships. **Read as a reference** for the data model and states. |
| `liberusoftware/project-maintenance-laravel-filament` (`78bb76e`) | The application shell is MIT; 58 of its 62 maintenance modules are `AGPL-3.0-or-later` (read from each `modules/*/composer.json`) | 52 commits, 6 authors | none (`laravel/mcp` is a dev dependency, and the MCP route is commented out) | **Left:** the domain is AGPL despite the MIT badge. Its modules are at 0.1.x. Work orders plus preventive maintenance come to about 2,500 lines of PHP. It carries a heavy platform: Jetstream, Horizon, Reverb, Octane. |
| `puran-water/atlas-cmms-mcp` | none | 2 commits, last 2026-03-10; repository says "Consolidated into PuranOS" | a Python wrapper over Atlas | Left: no licence, abandoned, and it signs in with Atlas admin credentials |
| `AnuwatThisuka/cmms-mcp-server` | MIT | — | an MCP server on mock data | Left: no real backend |
| `SuperCMMS/Open-Source-CMMS` | MIT | 0 commits | — | Left: inactive; its own README says it is not production-ready |
| `DougTrier/trier-os` | MIT | 5 commits, 1 author | — | Left: one author, scope is a plant-floor operations platform |
| MantPro | AGPLv3 (listing) | — | none found | Left: no API found |
| `lowag/libremaint` | GPLv3 | last push 2024-08 | — | Left: inactive |
| IBM Maximo MCP servers | proprietary backend | — | yes | Left: not self-hosted open source |

**What this does not establish.** No candidate was run in a container. They were left on licence,
caps or activity, read from their code, before function mattered. Atlas's memory and Liberu's
behaviour are unmeasured.

## LibreChat / Hermes

Read at LibreChat `bb99552` (2026-12-01) and hermes-agent `208a7834` (2026-12-02). A grep for
"work order", "cmms" and "preventive maintenance" finds nothing in either. Neither has a
maintenance integration. The readings the CRM spec took from them still apply here, and this
design takes them again (`2026-12-05-crm-cockpit-view-design.md`, "LibreChat / Hermes"):

- each call runs on the identity's own MCP session, with the identity's credential;
- risk comes from the operator's table, not from the server's hints;
- the cockpit calls tools from a fixed table and never names a tool from the browser.

## Approaches

- **A. Host Atlas, write an MCP over its REST API.** Rejected, measured above: the free tier's caps
  and the API gate are in the code, and lifting them means patching out a licence check in a fork
  that ships to customers. Its memory is unmeasured; it adds a Java backend, a React app and MinIO
  next to Aura's own Garage. Its MCP would be ours anyway.
- **B. Host Liberu.** Rejected: the maintenance domain is AGPL, at 0.1.x, inside a large Laravel
  platform, with no MCP.
- **C. A Go sidecar of Aura's own, serving MCP.** **Picked by the operator.** It reuses the CRM's
  whole path: the token, the recipe, the risk table, and the cockpit over MCP. It stays MIT. It is
  a standard MCP server that another system can also mount.
- **D. Native tools inside Aura** (`internal/agent/tools`, tables in schema `aura`). Rejected:
  shorter for the agent, but the cockpit would need its own REST API, and the register would be
  locked inside Aura instead of being a module.

## Design

### 1. Deployment

- **Service `aura-cmms`.** It listens on 8080 in the container and is published on loopback at
  `127.0.0.1:${AURA_CMMS_PORT:-8099}`, the next free port after the CRM's 8098.
  - Image: `docker/cmms-mcp/Dockerfile`, on the pattern of `docker/arcadedb-mcp/Dockerfile`.
  - It is built and pushed by the workflow that builds `aura-arcadedb-mcp` today, or by a sibling of
    it. The builder reads both and follows the one that fits; the image is pinned like the others.
  - It runs as a non-root user. Its health check is a `/health` that does not touch the database.
- **Depends on** `aura-migrate` (completed), `postgres` (healthy) and `aura` (started), like
  `aura-arcadedb-mcp`, so the JWKS URL resolves.
- **Database.** `aura_cmms`, with a role of the same name, in Aura's Postgres.
  - `aura db migrate` creates it when `AURA_CMMS_DB_PASSWORD` is set.
  - `ensureCRMDatabase` becomes one function over a short list of sidecar databases, `aura_crm` and
    `aura_cmms`. It is refactored on touch, not copied.
  - The sidecar applies its own migrations at start (embedded, golang-migrate iofs), as Relaticle
    does. Aura's migrations never touch `aura_cmms`.
  - The nightly backup dumps it as its own role, next to `aura_crm`.
  - The password is generated at install and on update like the CRM's (`install_env.sh`,
    `appliance_posture.sh`).
- **On or off.** The recipe joins the container's default-on list, as the CRM did on 2026-12-07
  after the lab VM showed a running sidecar with no mount. `aura mcp disable cmms` turns it off.
  The cockpit shows "non installato" when the mount is missing. The sellable-module switch, for CRM
  and CMMS together, is its own design (Non-goals).

### 2. Aura's token is the identity

**Threat first.**
- **What it protects:** the team's register from a caller that is not an Aura identity, and each
  person's attribution from a caller posing as another.
- **From whom:** a process on the compose network, or a model's shell command.
- **What already contains it:** only Aura mints tokens with the JWKS key, and the model's box has
  no route to the sidecar network (CLAUDE.md, "The box is the containment"). The verifier is what
  makes the first true for this sidecar.

**One verifier, extracted.** The resource-server half of `cmd/arcadedb-mcp` moves to a new package
under `internal/`. The builder names it, for example `internal/mcpresource`. It holds:
- the issuer list;
- the JWKS cache;
- the audience list;
- `Verify`;
- the protected-resource metadata;
- the `RequireBearerToken` wrapper;
- `identityFromToken`.

`cmd/arcadedb-mcp` switches to it in the same commit, with its tests moving along. The new package
gets an 85% target in `coverage_package_policy.json`. Both sidecars read the same environment:
`MCP_OAUTH_ISSUER`, `MCP_OAUTH_JWKS_URL`, `MCP_OAUTH_TRUSTED_ISSUERS`, `MCP_OAUTH_RESOURCE` and
`MCP_OAUTH_SCOPE`. `aura-cmms` accepts the four audience spellings `aura-arcadedb-mcp` accepts
(loopback first, then the container names, with and without the trailing slash).

**Users on first sight.** One transaction:
1. Look up the user by `(issuer, sub)`.
2. If there is none, insert it with the token's `email` and `name`.
3. On later calls, keep the name and email in step with the token.

Two first calls for the same new `sub` must produce one user: a unique key and an upsert, not a
read-then-write. A token without `sub`, with a `sub` that is not a UUID, without `mcp:tools`, from
another issuer or signed by another key is refused with 401. A missing `email` or `name` is not a
refusal; the user keeps the last values it had.

**The team directory comes from Aura (operator, 2026-12-07: "A").** First sight alone would leave
a technician who has never used the CMMS impossible to assign. So Aura passes its people to the
register:
- **What.** `PUT /admin/users` on `aura-cmms` takes the full list of Aura's active human identities
  (`kind='user'`): identity id, email, display name. It replaces the directory idempotently.
  - Listed users are upserted, keyed by the identity id, the same key first sight uses.
  - Users missing from the list become inactive. They are never deleted, because their history
    stays theirs.
  - An inactive user cannot be assigned, and orders already assigned to them keep their assignee.
- **When.**
  - At Aura's start.
  - When an identity is created, deactivated or renamed. The builder finds those points in the
    identity store and the provisioning saga.
  - Every hour, so a change that was missed converges.
- **Authentication.** The endpoint takes a credential Aura already holds for its own calls to a
  sidecar. The builder reads how Aura's daemon calls the PIM's `/admin` (`internal/pimwatch`) and
  Garage's admin API, and follows the one that fits a call that belongs to no single person. It
  does not invent a credential model.
- **Threat first.**
  - What it protects: the directory, from a caller that would add a fake person or deactivate a
    real one.
  - From whom: a process on the compose network.
  - What contains the harm: the endpoint is not published outside the compose network, and a fake
    assignee damages no record.

  So the gate is the credential above and nothing more.
- **For the agent and the cockpit.** A read tool `list_users` (active users, searchable by name or
  email). Assignment takes a user id. The skill resolves "assegnalo a Marco" through `list_users`
  and asks when two people match.

**Who did it.** Every change records the acting user. When the call carries
`X-Aura-Actor-Run-Id`, it also records "via Aura" and the run id, as the CRM's overlay does.
`X-Aura-Identity-Role` is not used in this design: no CMMS action needs an administrator yet.

### 3. Data model

Read from Atlas as a reference (`api/src/main/java/com/grash/model`, revision `b8d4ea07`) and cut
to the goals. Codes are stable English identifiers; the cockpit and the agent translate them.

- **location**:
  - id;
  - name;
  - optional parent location, for one level of nesting such as plant → department;
  - optional address.
- **asset**:
  - id;
  - an optional human code, unique in the register when present, for example `PR-03`. The agent
    never invents one; it sets a code only when the person gives it (Claude's call);
  - name;
  - optional location and optional parent asset (a machine and its components);
  - manufacturer, model, serial number;
  - status `operational | down | standby | decommissioned`;
  - notes.
- **work_order**:
  - Identity: id and a sequential number shown as `#123`.
  - What: title, description, and the optional asset and location. Location defaults to the
    asset's.
  - Classification: kind `corrective | preventive`, priority `none | low | medium | high`.
  - Status `open | in_progress | on_hold | done | cancelled`.
  - People and dates: one assignee (a user), the due date, `created_by`, `completed_by`,
    `completed_at`, and the closing note.
  - The plan that generated it, if any.
- **work_order_event**: an append-only history. Each entry has:
  - the work order;
  - when;
  - the actor: a user, with "via Aura" when the agent acted, or the system's planner when the
    ticker opened the order (section 5). `created_by` is empty in that case (Claude's call);
  - its kind: created, a field changed (with old and new values), a status change, an assignment,
    a comment, or a plan date skipped because this order was still open (section 5);
  - the comment text.

  An asset's history is the events of its work orders.
- **pm_plan**:
  - id, name and asset;
  - instructions;
  - interval: a number and a unit `day | week | month`;
  - optional weekdays (operator, 2026-12-31), for "every Monday and Thursday" (section 5);
  - basis `scheduled | completed` (Atlas's `RecurrenceBasedOn`);
  - start date, optional end date;
  - lead time in days;
  - active flag;
  - next due date;
  - optional default assignee.
- **Deletes are soft**, with `deleted_at` on every table above but the event log. Lists and reads
  skip deleted rows. No restore tool exists, so deletes stay gated (section 4).

**Status rules.**
- Any open status can move to any other open status, to `done` or to `cancelled`.
- `done` and `cancelled` are final, except one move: a `done` order reopens to `open` with a
  comment, which is recorded.
- `done` requires a closing note.

### 4. Tools and risk

Tool names are snake_case. The agent sees them as `cmms__<name>`. Each tool declares
`readOnlyHint`, `destructiveHint` and `idempotentHint` truthfully. It also returns structured
content with an `outputSchema`. Lists are paged.

| Class | Tools |
|---|---|
| Read | `whoami`, `list_users`, `search` (assets, locations and work orders by text), `list_locations`, `get_location`, `list_assets`, `get_asset` (with open work orders and recent history), `list_work_orders` (filters: status, asset, location, assignee, `mine`, due before), `get_work_order` (with its history), `list_pm_plans`, `get_pm_plan`, `list_due` (work orders and plans due or overdue within N days, for a user or for everyone) |
| Mutate (runs without asking) | `create_location`, `update_location`, `create_asset`, `update_asset`, `create_work_order`, `update_work_order`, `set_work_order_status`, `assign_work_order`, `comment_work_order`, `create_pm_plan`, `update_pm_plan` (pausing a plan included) |
| Destructive (approval card) | `delete_location`, `delete_asset`, `delete_work_order`, `delete_pm_plan` |

The tool set grows with the plans; each plan adds its tools to the table.

- **Aura's side.** `authoritativeRecipeActions["recipe:cmms"]` names every tool, like the CRM's
  table: authoritative, and a tool missing from the table is destructive. A test pins the table
  against the sidecar's tool list, so a new tool without a class fails the build, not the user.
- **Deleting what others depend on.** Deleting a location or an asset that still has work orders,
  child assets or plans is refused, with a message that names them.

### 5. Preventive plans and time

**The sidecar owns the plans' clock.** A ticker inside `aura-cmms` (interval from
`AURA_CMMS_PM_TICK`, default 15 minutes, in the zone `AURA_SCHEDULER_TZ`) creates the work order of
each active plan whose next due date minus its lead time has arrived, and only if that plan has no
open order at all (operator, 2026-12-31; it read "for that due date" before).
- **Idempotent by construction.** A unique key on `(pm_plan, due_on)` among work orders not
  deleted means a restart in the middle of a tick, or two ticks overlapping, cannot open two. The
  ticker and the date's advance commit in one transaction.
- **Advancing the date** (Claude's calls, after the builder check):
  - **`scheduled` basis.** When the order is created, the next due date moves to the first date of
    the plan's grid (start date plus whole intervals) that is after both today and the due date
    just used, so an order opened early by the lead time does not get the same date twice. A plan
    missed for a long time therefore opens one order, for the oldest missed date, and the grid
    stays where it was.
  - **`completed` basis.** The next due date is the plan's latest completion date plus the
    interval. It is recomputed whenever one of the plan's orders becomes `done`, a reopened order
    included. If a newer order of the plan already exists, nothing changes. A cancelled order
    counts its cancellation date as a completion.
  - **A deleted generated order skips that occurrence on both bases.** It advances the date as a
    cancellation would, so the ticker never recreates it.
- **Weekdays** (operator, 2026-12-31). A plan with unit `week` may name one or more weekdays.
  - Its grid is then those weekdays in every n-th week, counted from the week of the start date,
    Monday first. The first due date is the first of them on or after the start date.
  - They need the `scheduled` basis. With another unit, or with `completed`, they are refused with a
    message that says why.
  - Without weekdays a weekly plan falls on the start date's weekday, as before.
- **One open order per plan** (operator, 2026-12-31). A daily plan nobody follows would otherwise
  open about 30 orders a month.
  - While an order of the plan is `open`, `in_progress` or `on_hold`, the ticker opens no other. If
    it closes before the next due date has passed, the next tick opens the next order.
  - Once that due date has passed with the older order still open, the date is **skipped**: the
    older order's history records it, and the next due date moves to the first grid date from today
    on. Both commit in one transaction, so a restart cannot record a date twice.
  - `get_pm_plan` and `list_due` show the plan as behind, with the dates skipped since that order was
    opened. The plan never pauses itself, and the morning summary says it is behind.
  - Reopening a `done` order can leave a plan with two open orders. That is accepted: nothing more
    opens until both are closed.
- **The planner is the actor** of an order the ticker opens. The event log records the system's
  planner and the plan; `created_by` stays empty.

**Reaching people is Aura's.** No push from the sidecar is built: Aura has no ingress for it.
- A person asks the agent for a recurring summary, for example "ogni mattina alle 7 mandami le
  manutenzioni in scadenza".
- The agent schedules an `agent_job` that calls `list_due` for that person and notifies on
  Telegram. Creating it raises the one card the scheduler already requires.
- The run calls only reads, so nothing else needs consent.
- Each person schedules their own, because `notify` reaches only the scheduling identity.

Plan 1 measures what one run costs on the model route. If that cost matters, the later option is a
no-model task kind that polls `list_due`, on the PIM watcher's pattern. It is not designed here.

### 6. The recipe `cmms`

The CRM's touch points, for `aura-cmms` (section "What exists today"):
- `sidecarurl.CMMS()`;
- the catalog entry `recipe:cmms` (`TrustTrustedRecipe`, streamable HTTP, `.../mcp`);
- the Source constant;
- the default-on list;
- the `allowedMCPResource` and `isTrustedBuiltInHTTPRecipe` cases;
- the risk table;
- the compose service and its pins in `container_artifacts_test.go`;
- `internal/obs/catalog.go`;
- the updater's lists;
- the image scripts;
- the secrets;
- the backup.

The builder greps `crm`/`CRM` across non-test Go and the scripts once more at the start, because
the list was read at `c787bfd0a`.

### 7. The skill `cmms-aura`

An embedded skill, like `crm-aura`, teaches the agent:
- **Before opening a work order, find the asset.** Search by code, then by name. Ask when two
  match, and never create an asset to hold a fault report.
- **Before creating an asset, search for it,** so it is not duplicated.
- **Read the statuses and priorities from the tool schema,** never from memory.
- **When a person reports a fault with a photo,** describe what the photo shows in the work
  order's description. Storing the photo itself comes in plan 3.
- **Offer the morning summary** the first time a person asks what is due.

### 8. The cockpit (plan 2)

A surface "Manutenzione", listed like the CRM and showing "non installato" without the mount. Its
tabs:
- **Ordini di lavoro:** a board by status, dragging a card sets the status.
- **Asset:** a list with search and a record panel showing details and history.
- **Preventive:** a list, and a calendar of due dates.
- **Sedi.**

**Backend.**
- Routes `/api/cmms/...`, each mapped from a fixed `(entity, verb)` table to one tool, called on
  the person's own session.
- Writes are strictly decoded JSON, and only human identities reach them, as for the CRM.
- When the second caller lands, the pieces the CRM's caller already has are extracted and shared,
  not copied: the mount looked up per call, `servesRecipe`, and the error mapping.

**Frontend.** SVAR Kanban and Grid are already in the cockpit. The calendar component is searched
in the ecosystem in plan 2 before anything is written. The person's clicks raise no card (CRM
spec §7).

### 9. Manuals (after the team document space)

**Measured from code.** A document belongs to the identity that uploaded it, and every layer
enforces that. ArcadeDB scopes a user's databases at creation and cannot run one query across
databases. Neither Aura nor ArcadeDB offers a shared space today.

**The operator's choice** is a team document space of Aura's. For Aura it is one more tenant:
- a database and a derived credential, as for a person;
- its own bucket;
- an ingest worker, which the supervisor starts today for user identities only;
- `document_search` reading the person's database and the team's, and merging the results.

That is its own spec. It must come before this module's manuals plan.

Once it exists, an asset gains a list of team documents, and `get_asset` returns them. The skill
then sends a question about a machine to `document_search` scoped to that asset's manuals.

### 10. Threat before defence, for the module

- **Deletes.** Soft delete, gated by the card, refused while something depends on the row. Nothing
  else is gated.
- **Another team member's work orders.**
  - Until plan 5, everyone in the team reads and edits everything, as in the CRM workspace.
    Ownership is recorded, not enforced.
  - From plan 5, roles narrow what a technician may change (section 11.3).
- **The ticker opening orders nobody wanted.** Only active plans open orders, at most one per due
  date, and pausing a plan is a write any member can make.

## Plans

Each plan has at most 6 tasks. Each task is a vertical slice that closes with its own E2E on the lab
VM and an update to the verification file, and then a stop with the operator.

1. **The register the agent writes.**
   - **Task 1, the thinnest live slice.** It covers:
     - the verifier extracted and `cmd/arcadedb-mcp` switched to it;
     - `aura-cmms` with users on first sight;
     - the `aura_cmms` database;
     - assets and work orders with `create_*`, `list_*` and `get_*`;
     - the recipe, the compose service and the image.

     On the VM, the operator says in chat "aggiungi la pressa 3 nel reparto stampaggio e apri un
     ordine: perde olio". The agent creates the asset, because it was asked to, and opens the work
     order on it in one turn with no card. A second identity lists it and sees who opened it. A
     bare fault report on an unknown machine ("la pressa 9 perde olio") must make the agent ask,
     not create an asset. That is measured from Task 5, when the skill lands.
   - **Task 2: the work order's life cycle and the team directory.** It covers:
     - status, assignment, comments, and the history with "via Aura";
     - deletes with the card;
     - Aura's directory push and `list_users`.

     On the VM, an order is assigned by name to a colleague who has never used the CMMS.
   - **Task 3: locations, asset details and hierarchy, and `search`.** Duplicates are measured
     over the slice scenarios.
   - **Task 4: preventive plans and the ticker, with `list_due`.** It is checked with a plan of a
     one-day interval on the VM. Its order is left open past the next due date: no second order
     opens and the plan shows as behind; once it is closed, the next one opens. A plan for two
     weekdays shows the right next dates.
   - **Task 5: the skill, the morning summary and the backup.** The skill `cmms-aura`, the morning
     summary scheduled from chat and run once with "Run now" to Telegram (its model cost
     recorded), and the `aura_cmms` backup. It closes with the PRD amendments that record what was
     measured (§13, and §17 for the backup).
2. **The register in the cockpit** (section 8). The ecosystem search for the calendar comes first.
3. **Photos and parts.**
   - The order's photos and files go in the module's own bucket, as the CRM's do. That covers a
     photo sent on Telegram and a file uploaded in the cockpit.
   - Parts and stock, with consumption on a work order and low stock in `list_due`.
4. **Manuals on assets**, after the team document space (section 9).
5. **What makes it a product** (section 11; operator, 2026-12-07). Checklists, asset import, roles,
   KPIs and QR labels. It needs the cockpit, so it comes after plan 2.

**Order:** 1 → 2 → 5 → 3 → the team document space → 4. Plan 5 comes before photos and parts,
because without it a maintenance manager cannot run a real department on the module.

## 11. What makes it a product (plan 5)

Added on 2026-12-07 at the operator's request ("sarebbe professionale?"). These are the five things
whose absence would stop a maintenance manager from adopting the register. Meters, costs and labour
time stay out (Non-goals).

### 11.1 Checklists

- **A plan's checklist.** A plan carries an ordered list of items (text, up to 50).
- **What an item asks for** (operator, 2026-12-31). Each item has a kind:
  - `check`: done or not, the default;
  - `number`: a measured value, with an optional unit such as `bar`;
  - `verdict`: `ok | attention | fault`, shown as "ok / attenzione / guasto".
- **The order's copy.** The work order it generates copies the items, with kind and unit. Each copy
  records its answer, by whom and when, plus an optional note.
- **Corrective orders** may get items too, added by hand.
- **Tools.** `set_checklist_item` (mutate) sets an item's answer or clears it. An answer that does not
  fit the item's kind is refused with a message that says what is expected. Zero is an answer.
- **Closing with open items.** An order still holding unanswered items moves to `done` only with a
  closing note that says why. The open items are recorded in its history (Claude's call; Atlas's
  tasks are the reference). An `attention` or `fault` is an answer and does not block closing.

### 11.2 Importing assets and locations from a spreadsheet

- **Same shape as the CRM's import** (CRM spec §8):
  - CSV parsed in the browser with papaparse;
  - a mapping step;
  - rows sent one at a time, at most 1,000, with progress, a stop button and a summary;
  - failed rows downloadable with their reason.
- **The cockpit's import components are extracted and shared,** not copied.
- **Tool `upsert_asset` (mutate).** It matches on the asset's code, otherwise on the name within the
  same location. It creates the asset when there is no match.
  - A name held by two assets in that location stops the row, with its reason. This follows the
    CRM's rule against implicit duplicates.
  - The location column is matched by name and created once per import when missing.
- **A second import updates instead of duplicating.**

### 11.3 Roles

- **Two roles in the register:** `supervisor` and `technician`.
- **Who holds which.**
  - Aura's administrators are always supervisors. The directory push carries the flag, as the CRM's
    role travels from Aura's capability (`crm_role.go`).
  - A supervisor can make other people supervisors from the cockpit.
  - Everyone else is a technician.
- **What a technician may do:**
  - read everything;
  - report a fault (create a corrective order);
  - comment on any order;
  - change the status and checklist of orders assigned to them.
- **What only a supervisor may do:**
  - assign;
  - edit or delete assets, locations and plans;
  - delete orders.
- **Enforcement.** The sidecar enforces the roles and refuses with a stable code. The cockpit hides
  what the role cannot do. The agent reads the refusal and says so.
- **Threat first.**
  - What it protects: the register's structure (assets, plans) and assignment, against a
    technician's mistake.
  - From whom: a member of the team, not an attacker.
  - What already contains the harm: soft delete and the card on deletes.

  So the roles are a working rule, not a security boundary. A role read wrong fails toward
  `technician`.

### 11.4 KPIs

- **What is new.** An asset status history (old status, new status, when, who), recorded on every
  status change.
- **The read tool `get_kpis`.** It works per asset, per location or for the whole register, over a
  period (default the last 30 days). It reports:
  - **downtime:** the hours spent in `down`, from the status history;
  - **MTTR:** the mean time from a corrective order's creation to its `done`;
  - **MTBF:** the period's hours not in `down`, divided by the count of corrective orders opened in
    the period, per asset;
  - **open and overdue orders;**
  - **preventive compliance:** the preventive orders done by their due date, as a share of those
    that fell due in the period. A skipped date (section 5) counts as fallen due and not done, so
    a neglected plan cannot look good.
- **Where it shows.** A panel on the cockpit's overview. The agent answers "come sta andando la
  pressa 3?" from the same tool.
- **The formulas are written in the tool's description,** so the numbers can be checked by hand on
  the VM's data.

### 11.5 QR labels

- **What a label is.** Each asset has a stable cockpit URL for its page. The cockpit prints a sheet
  of QR labels (asset code, name and QR) for a location or a selection.
- **What a scan does.** It opens the asset's page. It needs a signed-in Aura session, because
  people without an account remain out of scope.
- **The QR generator** is searched in the ecosystem in plan 5 before anything is written. Wanted: a
  permissive licence and active maintenance.

## Left to the builder

- **Names.** The verifier's package, the Go package layout of the sidecar's domain, and the
  sequence used for work order numbers.
- **sqlc.** A second `sql` entry in `sqlc.yaml`, or a config of the sidecar's own.
- **The image workflow.** A sibling of the arcadedb-mcp workflow, or a shared one.
- **Error text.** Error codes are stable and messages are English. The cockpit maps the codes to
  i18n strings (`en`, `it`).

## What this design does not settle

- **The per-installation module switch** for every sellable module (CRM, CMMS, the manuals
  assistant). Its own design, before a customer needs an installation without one of them.
- **Requests from people without an account,** such as a QR code on the machine.
- **Meter-based plans.**
- **A no-model reminder kind,** if plan 1's measured model cost of the morning summary calls for
  one.
- **Who may delete.** Until plan 5, any member may, behind the card, as in the CRM. From plan 5,
  supervisors alone (section 11.3).
