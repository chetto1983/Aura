# The CRM in Aura: Relaticle hosted, read and edited over MCP (2026-12-05)

## Intent

The operator set the need on 2026-12-05: "L'agente deve leggere e aggiornare contatti e
trattative". Two candidates were measured in containers and VALIDATED for that need, Twenty and
Relaticle (`docs/superpowers/verification/2026-12-05-crm-candidates-probe.md`).

The operator then took four decisions:
- the UI: "Vista nativa nel cockpit sopra MCP";
- the host: "Ospita Relaticle";
- sharing: "Un CRM di team condiviso";
- access: "JWT di Aura, come Gofer".

Two more requests came while this spec was being written: "Aggiungiamo anche l'italiano a
Relaticle", and "ArcadeDb ha il driver Redis".

Aura hosts one Relaticle for the team. Each Aura identity is a Relaticle user in one shared
workspace and signs in with Aura's per-identity JWT, the way Gofer does. The agent reads and
writes through Relaticle's MCP server. The person reads and edits the same records in a native
cockpit surface, whose backend calls the same MCP tools as the same identity.

This amends the ruling of 2026-11-23, "a CRM comes back as a source to read, never as a host"
(`2026-10-09-consolidation-best-of-design.md`, Not taken). That ruling was about
`trycompai/crm`, which is bound to Vercel, single-tenant and a second agent platform. Relaticle
is self-hosted and multi-user. It does ship an assistant of its own, which stays inert here:
it gets no model key and its panel is not published (section 1). Aura is the agent. The amendment is recorded there with today's date.

## Goals

1. One Relaticle service on the appliance, `aura-crm`, built from a fork (`chetto1983/relaticle`)
   and pinned by digest, with no Redis.
2. Relaticle accepts Aura's per-identity JWT on `/mcp` (`sub` = the identity). The Relaticle user
   is created the first time a token names it, and joins the team workspace.
3. Aura mounts Relaticle as the built-in recipe `crm`, with a risk table that applies the
   operator's rule: reads and writes run without asking, deletes are gated.
4. A cockpit surface lists and edits contacts and companies, and shows deals as a pipeline by
   stage. Every read and write goes through Relaticle's MCP tools, as the signed-in identity.
5. Relaticle speaks Italian: its UI strings, its MCP messages, and the field and stage names it
   seeds when the workspace is created.

## Non-goals

- Relaticle's mail integration. It stays off: Gofer is Aura's mail.
- Syncing Gofer's address books with the CRM's people. They are two sources, and the agent reads
  both.
  **Amended 2026-12-05 (operator):** still no sync, but the person may copy chosen address-book
  contacts into the CRM once, from the cockpit (section 8).
- Relaticle's own web panel (Filament) as the person's UI. It is not published (section 1).
- Twenty. It stays VALIDATED in the ledger and is not hosted.

## Anti-goals

- **A Redis for one sidecar.** Measured: Relaticle runs on Laravel's `database` drivers, and
  ArcadeDB's Redis protocol cannot host Laravel's (section 1).
- **A generic "call any tool" route from the browser.** The cockpit names an entity and an
  action; the server maps it to one tool from a fixed table (section 6).
- **Approval cards for the person's own clicks.** A card asks the person about the agent's
  action. A click in the cockpit is already the person's (CLAUDE.md, "Not a prison").

## What exists today

### Aura (HEAD `8e68c5e`)

These were read for this spec; the paths are the ones the plans touch.

- **The pattern to copy is Gofer's `mail` recipe.** Plan
  `docs/superpowers/plans/2026-12-02-gofer-serves-aura-identities.md` lists its touch points:
  - the sidecar address, `internal/sidecarurl/sidecarurl.go`;
  - the catalog entry, `internal/mcp/manager/catalog.go`;
  - the first-party gate, `internal/mcp/manager/first_party.go` and `selfIssuable` in
    `cmd/aura/mcp_first_party_grants.go:100`;
  - the token audiences, the `allowedMCPResource` switch in
    `internal/webauth/mcp_oauth_server.go:136`;
  - the egress allowance, the `isTrustedBuiltInHTTPRecipe` switch in
    `internal/mcp/egress_policy.go:67`;
  - the compose pin tests, `cmd/aura/container_artifacts_test.go`.
- **The token.** `IssueFirstPartyToken` mints an EdDSA JWT:
  - `iss` is `http://127.0.0.1:9080`, the JWKS is at `http://aura:9080/oauth/jwks`;
  - `sub` is the identity UUID, `aud` is the server's URL byte for byte, `scope` is `mcp:tools`;
  - it is renewed every 5 minutes by `firstPartyGrantKeeper`.

  It carries no email and no name (`internal/webauth/mcp_token_service.go:44-69`).
- **Risk.**
  - `trustedRecipeActions` (`internal/agent/mcptools/bridge_risk.go:41`) is a per-recipe table.
    An entry wins over the server's hints, but `destructiveHint: true` can only raise it.
  - Without a table, `classifyToolRisk` falls back to the hints.
  - `TestMCPToolRiskRecipeTablesUnchanged` pins every table.
  - Hidden tools are a separate table, `craftHiddenTools` (`bridge_craft.go:17`). Those tools are
    dropped, not deferred.
- **Calling a tool as the identity, outside a turn.** `MountedServer.CallTool`
  (`bridge_supervisor.go:270`) is called with `identityctx`, and its per-identity session uses
  the identity's grant. The same path serves `memory_digest` (`cmd/aura/serve_memory_context.go`).
- **The one cockpit route that calls MCP tools today.** `POST /api/mcp/view/call` refuses every
  tool that is not read-only (`CallReadOnlyTool`). Its reason is that the request "comes
  from a document the server itself wrote, with no human in the loop" (`bridge_views.go:182-190`).
  That reason does not hold for a surface Aura writes itself (section 7).
- **The cockpit.**
  - React 19, shadcn/ui (new-york), TanStack Query 5, i18next with `en` and `it`.
  - Surfaces are listed in `web/src/shell/modes.ts`.
  - SVAR Kanban is used by the board, bound to `/api/board`; SVAR Grid by documents.
- **Postgres.** 18.7 (`compose.yaml:566`). There is no Redis or Valkey anywhere in the stack.

### Relaticle

Source read at `1487ffa5e` (main, 2026-12-05). The image measured was
`ghcr.io/relaticle/relaticle@sha256:bb99ea61…`.

- **Stack.** Laravel 13, Filament 5, `laravel/mcp` 1.3.0, Passport, Sanctum, and
  `firebase/php-jwt` 7.2.2 (all in `composer.lock`).
- **The MCP route.** Its middleware chain is `auth:sanctum,api` → `SetApiWorkspaceContext` →
  `throttle:mcp` (`routes/ai.php`). The workspace comes from:
  - the token's `workspace_id`;
  - otherwise the `X-Workspace-Id` header;
  - otherwise the user's current workspace.
- **Tools.** 39 are visible, each with an `outputSchema` and structured results.
  - Lists are paged at 15 by default, 25 at most.
  - `aggregate-opportunities-tool` groups by stage or company.
  - The 11 email tools register only when the token holds an email grant (`shouldRegister` →
    `holdsAnyEmailGrant`). With no token object at all, `heldEmailGrants()` returns
    `EmailGrant::offered()`, every grant (`ChecksTokenAbility.php`). That is the trap the guard
    must close (section 2).
- **Roles.**
  - Member can view, create, update and delete records, import and export.
  - Admin adds force delete, members, fields and activity (`WorkspaceRole::capabilities`).
- **Deletes are soft.** After the probe's deletes, the company, the person and the deal kept
  their rows with `deleted_at` set. No MCP tool restores a deleted record.
- **Languages.**
  - `available_locales` is `en`, `de`, `es`, `fr` (`config/app.php:185`).
  - The app's own strings are 80 PHP files with 2,771 strings, plus 701 JSON strings. On top of
    that come Relaticle's packages: custom-fields 456, flowforge 28, activity-log 17.
  - Filament's own packages already ship `it`.
  - Field names and stage options are written through `__()` when the workspace is created, and
    stored as text. The measured workspace holds `Prospecting … Closed Lost`.
  - `SetUserLocale` runs only in the `web` group, so MCP answers in `APP_LOCALE`.
- **Its own assistant.** "Rela" (`packages/Chat`, its providers in `config/ai.php`) lives in the
  Filament panel. Measured with no provider key: the onboarding "arrival turn"
  (`OpenDataArrivedTurn`) ran in 47 ms. It left one conversation with no message.
- **Licence.** AGPLv3, with `packages/Cloud` under a separate cloud licence, gated by
  `RELATICLE_CLOUD`. The published image already leaves it out: its `packages/` holds Chat,
  Documentation, EmailIntegration, ImportWizard, OnboardSeed and SystemAdmin.

## Ecosystem search

**The whole need** ("a self-hosted CRM an agent reads and updates over its own MCP, with
per-user tokens") was searched and measured on 2026-12-05. The queries, the eleven candidates and
the reasons are in the verification file. Twenty and Relaticle were VALIDATED. Relaticle is
taken over Twenty for four reasons, the first three measured:
- **Users and tokens.** Relaticle's tokens are per user with abilities. Twenty's API keys belong
  to the workspace, and only Admin can be assigned to one.
- **Tool surface.** Relaticle exposes 39 record tools with no administration. Twenty exposes 106,
  and the roles, metadata, webhooks and `send_email` would all have to be hidden.
- **Memory.** About 400 MiB for Relaticle's three containers, against 2.8 GiB for Twenty's two.
- **Fit to the JWT pattern.** Laravel's guard is one function away from Gofer's.

**The cost of the choice.** Relaticle has 5 authors over 90 days, against Twenty's 60.

**The UI** (searched 2026-12-05 for "React CRM UI for contacts, companies and a deal pipeline
over a pluggable API").
- **`marmelab/atomic-crm`** (MIT, `3db4d5b`, 2026-12-02) covers it.
  - It has contacts, companies, a deals kanban, notes, tasks and an activity feed: 432 TS files.
  - It uses React 19, `ra-core` 5 (headless, with a pluggable `dataProvider`), Tailwind 4,
    TanStack Query 5 and lucide, which is close to the cockpit's stack.
  - The differences:
    - `react-router` 7 against the cockpit's 8;
    - `@base-ui/react` against Radix;
    - English and French only;
    - a data model of `first_name`/`last_name` and `sales` against Relaticle's `name` plus
      custom-field codes.
  - Not run. Plan 2 Task 1 measures it before any page of Aura's own is written (CLAUDE.md,
    "Stop before bespoke").
- **Relaticle publishes no MCP App** (no `ui://` resource in the image). So there is no view to
  render through `/api/mcp/view`.
- **Relaticle's Filament panel.**
  - Serving it behind Aura's proxy needs Aura as its identity provider. Aura's auth server is
    OAuth only, not OIDC (answered to the operator on 2026-12-05).
  - The panel would also be a second UI with its own sessions and its own design.
  - Left.

## LibreChat / Hermes

Read at LibreChat `7b580c4` (2026-12-04) and hermes-agent `3de79b0` (2026-12-05). Neither has a
CRM integration. Neither has a page outside the chat that lists or edits MCP-backed records.

- **Rendering MCP data.**
  - LibreChat renders MCP Apps only inline in the transcript, after a model tool call. Its tool
    calls from the frame:
    - go through `POST /api/mcp/app-tool-call` (`api/server/routes/mcp.js:948-959`), on the
      user's own MCP connection with the user's own credentials;
    - are refused for a tool whose `_meta.ui.visibility` excludes the app;
    - ask the person on every call (`client/src/hooks/MCP/approval.tsx`), because the frame
      runs the server's code.

    **Taken:** the server runs the call on the identity's own session, with the identity's
    credential, from a fixed allowance. **Left:** asking on every call. Aura's surface runs
    Aura's code, so the click is the person's.
  - Hermes does not render MCP Apps (`plugin-catalog/fxmacrodata.yaml:4`).
- **Identity to a shared MCP server.**
  - LibreChat passes the user's id or email in headers (`{{LIBRECHAT_USER_*}}`,
    `packages/api/src/utils/env.ts`), or forwards the identity provider's token, or exchanges it
    on-behalf-of. It never mints its own JWT.
  - Hermes is single-owner by design ("Everyone who signs in acts as you",
    `website/docs/user-guide/features/web-dashboard.md`).
  - **Kept:** Aura's signed per-identity JWT, as for Gofer. A header holding a user id is only as
    trustworthy as the network it crosses.
- **Risk.**
  - LibreChat never reads `readOnlyHint` or `destructiveHint` to decide. Risk is the operator's
    table: `toolApproval` allow/ask/deny globs, scoped `mcp:<server>:*`
    (`packages/api/src/agents/hitl/policy.ts`), plus a per-server `toolFilter`.
  - Hermes trusts per server and ignores `readOnlyHint` on an untrusted one
    (`tools/mcp/policy.py`).
  - **Taken:** a per-recipe table that overrides the server's hints, which Aura already has for
    the calendar and the Craft servers. Relaticle's hints mark every update destructive, so
    without the table the operator's rule could not be applied.

## Approaches

### The person's UI

- **A. Native surface over MCP.** (Picked by the operator.) Aura's backend calls the recipe's
  tools as the identity. The cockpit renders with its own components and i18n. One contract
  serves the agent and the person.
- **B. Relaticle's panel behind Aura's proxy.** Rejected: it needs SSO Aura does not have, and
  it is a second UI.
- **C. A frame.** Rejected for the same reasons, plus the frame's own sign-in.

### Queues, cache and sessions

- **A. Laravel's `database` drivers on Postgres.** (Picked.) Measured on the minimal stack.
- **B. ArcadeDB's Redis protocol** (the operator's question). Rejected after measuring it on
  `arcadedata/arcadedb:26.11.1`, the version Aura pins, with the Redis plugin enlisted. Probed
  with phpredis from Relaticle's container:
  - **What works:** AUTH, PING, SET and GET.
  - **Missing ("Command not found"):** SETEX (cache `put`), DEL (cache `forget`), EXPIRE, RPUSH
    (queue push), ZADD (delayed jobs), EVAL (queue pop and lock release), MULTI.
  - **Refused:** `SET … NX EX` (lock acquire).

  This matches the documentation: "transient keys in ArcadeDB have no expiry", and the transient
  commands are DECR, DECRBY, EXISTS, GET, GETDEL, INCR, INCRBY, INCRBYFLOAT and SET
  (docs.arcadedb.com, Redis Protocol, read 2026-12-05). Its persistent commands store records,
  not queues.
- **C. A Redis or Valkey container.** Rejected: A already works, and C adds a service Aura does
  not run today.

### Where Relaticle's database lives

- **A. Aura's Postgres, own database and role.** (Picked, Claude's call for the operator to
  check.) One fewer container, and the appliance's `pg_dump` (prd.md §17) can cover it.
  - Cost: Relaticle was measured on Postgres 17, and Aura runs 18.7. Plan 1 Task 1 measures it
    on 18.7.
  - If it fails there, Relaticle gets its own `postgres:17` container, and the backup gains a
    second dump.
- **B. Its own Postgres container.** The fallback above.

## Design

### 1. Deployment

**Services.** Three services share the fork's image:
- `aura-crm`: nginx and php-fpm, listening on 8080. It is published only on loopback, at
  `127.0.0.1:${AURA_CRM_PORT:-8098}`, the next free port after Gofer's 8097.
- `aura-crm-worker`: `php artisan queue:work --queue=default,imports --tries=3`.
- `aura-crm-scheduler`: `php artisan schedule:work`.

**Environment, measured on the minimal stack:**
- `CACHE_STORE`, `SESSION_DRIVER` and `QUEUE_CONNECTION` set to `database`;
- `BROADCAST_CONNECTION=log`, `MAIL_MAILER=log`;
- `NGINX_LISTEN_IP_PROTOCOL=ipv4` (the image listens on `[::]`, and the containers measured had
  no IPv6);
- `APP_LOCALE=it`.

The service has no Horizon, no Reverb and no Redis. `DB_*` points at Aura's Postgres with the
`relaticle` database and role. Their password is generated at install like the other sidecar
secrets (`scripts/install_env.sh`).

**Why the worker names its queues.** Relaticle's Horizon config runs separate supervisors for
`default`, `imports` and four email queues. A bare `queue:work` listens to `default` only.
Measured: five scheduled `imports` jobs waited past their time under a bare worker. The same jobs
ran in 11-18 ms each, with no failure, once the worker listed `default,imports`. The email
queues stay unlisted because mail is off.

**Host check.** Measured: Relaticle answers 400 "Bad request." to a Host that is not `APP_URL`'s
(`127.0.0.1` against `localhost`). The check is Laravel's `trustHosts` (`bootstrap/app.php`).
It already takes extra hosts from `TRUSTED_HOSTS` (`config/app.php:63`), so unlike Gofer's,
this needs no change in the fork:
- `APP_URL=http://aura-crm:8080`, the name Aura dials in a container;
- `TRUSTED_HOSTS=127.0.0.1`, for an Aura that dials the loopback port (WSL development).

The check defends browser sessions against DNS rebinding. A rebinding page makes the browser send
the attacker's own name as Host, never `127.0.0.1`, and the port is bound only to loopback.

**Image and licence.**
- The fork's image, like the published one, has no `packages/Cloud`, and `RELATICLE_CLOUD`
  stays unset.
- No AI provider key is set, so Relaticle's own assistant stays inert. Its panel is not
  published either.
- The image is pinned by tag and digest, like Gofer's: `ghcr.io/chetto1983/relaticle:<upstream>-aura.N@sha256:…`.
  It has an `AURA_CRM_DEV_IMAGE` override.
- AGPLv3 §13 applies, because the team uses the modified program over a network. The fork's
  source is public, and the cockpit's CRM surface links to it.

**Memory.** At rest, by `docker stats` with the page cache included: app 125 MiB, worker 137 MiB,
scheduler 137 MiB, against 43 MiB for a dedicated Postgres.

### 2. Aura's token is the identity

**Threat first.**
- **What the check protects:** the team's records from a caller who is not an Aura identity, and
  each person's attribution from a caller posing as another.
- **Who attacks:** a process on the compose network, or a model tool call.
- **What already contains it:** only Aura's OAuth server can mint a token Aura's sidecars accept,
  and the model's box has no route to the sidecar network. The guard is what makes the first of
  these true for Relaticle.

**The guard.** The fork adds an `aura` guard and puts it first on the MCP route
(`auth:aura,sanctum`; Passport's `api` guard was dropped, plan 1 Decision 1) and, since
2026-12-05, on the REST group (section 8). Relaticle's own Sanctum tokens keep working for a
client outside Aura.

The guard verifies the token with `firebase/php-jwt`, already a dependency: EdDSA, with the key
set from `AURA_CRM_JWKS_URL`, cached. It checks:
- the issuer, which must be `AURA_CRM_ISSUER`;
- the audience, which must be one of `AURA_CRM_AUDIENCES`, canonical first, each with and
  without the trailing slash;
- `exp`;
- that `sub` is a UUID;
- that `scope` contains `mcp:tools`.

Any failure is 401. The refusals mirror Gofer's plan (§Task 1): an expired token, a wrong
audience, a non-UUID `sub`, another issuer, another key.

**User on first sight.** In one transaction:
1. Look up the user by the link `(issuer, sub)`, never by email.
2. If there is none, create the user with an unusable password and the email verified, and
   attach it to the team workspace as Member.

It never calls Fortify's `CreateNewUser`, which sends mail and validates a typed password.

**Name and email.** Aura's token carries neither today. Claude's call, for the operator to
check: `IssueFirstPartyToken` adds `email` (the identity's sign-in name, which is an email for
`kind='user'`) and `name` (`identity_profiles.display_name`, else the email). The guard keeps
the Relaticle user's name and email in step with the token.
- The claims reach only Aura's own sidecars, over the compose network. Gofer and the PIM ignore
  them.
- The alternative is a synthetic `<sub>@aura.invalid` user, which would show UUIDs as owners and
  assignees in a team CRM.

**The token object.** The guard attaches a token whose abilities are exactly
`read, create, update, delete`, with no email grant, pinned to the team workspace. Without it,
`heldEmailGrants()` falls to its default branch, `EmailGrant::offered()`. Then the 11 email
tools would register, the send tools included, the day anyone connected a mailbox.

An unsaved `PersonalAccessToken` does not close this. `ChecksTokenAbility` tests
`$token->getKey()` before it reads abilities or grants, and a model with no key falls to the
same default branch. So the token is one of two things, the builder's choice:
- a stored personal access token, one per Aura user, created on first sight;
- an explicit Aura token branch in `ChecksTokenAbility`.

The fork's test pins the outcome: an Aura token lists 39 tools, and a call to an email tool by
name is refused.

**The workspace.** A console command `aura:ensure-workspace` runs before the app starts. It
creates the team workspace "Aura" once, owned by a system user that cannot sign in. Every
identity joins it as Member. `SetApiWorkspaceContext` then takes the workspace from the
token's `workspace_id`, as it does for Relaticle's own pinned tokens.

**Admins.** Fields, stages and members need Admin, which no identity holds. Who edits stages is
left open (below).

### 3. Italian

The fork adds `it`:
- `lang/it/*` (80 files) and `lang/it.json`;
- `lang/vendor/{custom-fields,activity-log,flowforge}/it`;
- `it` in `available_locales`.

Filament's packages already ship `it`, so only Relaticle's own override keys are added there
(the `de` overrides, for comparison, are 45 keys).

The translation is drafted by Claude. The operator checks what the person reads in the cockpit:
the field names, the stage names, and the errors the MCP tools return. The fork offers it
upstream as a pull request, since Relaticle already ships `de`, `es` and `fr`. It
stays in the fork until that is merged.

**Order matters.** Stage and field names are stored as text when the workspace is created, in
that moment's locale. So the Italian lands before the workspace that holds real data is created.
On the VM, plan 1 recreates the workspace once Italian lands; until then, only `[aura-misura]`
test records exist.

### 4. The recipe `crm`

The `mail` recipe's touch points, for `aura-crm`:
- `sidecarurl.CRM()`: `http://aura-crm:8080` in a container, otherwise loopback 8098.
- A catalog entry: `recipe:crm`, `TrustTrustedRecipe`, streamable HTTP, URL
  `sidecarurl.CRM()+"/mcp"`.
- The `allowedMCPResource` cases.
- The `isTrustedBuiltInHTTPRecipe` case.
- The compose pin test.
- The first-party grant. It follows from the catalog (`FirstPartyRecipe`), so the tests that list
  the first-party servers gain `crm`.
- Not default-on until plan 2 closes, like `mail` was.

**The risk table**, `trustedRecipeActions["recipe:crm"]`, covering all 39 tools:

| Class | Tools |
|---|---|
| Read | `who-ami-tool`, `search`, `fetch`, `get-crm-schema-tool`, `get-crm-summary-tool`, `aggregate-opportunities-tool`, `list-activity-tool`, `list-custom-fields-tool`, and `list-*` / `get-*` for companies, people, opportunities, tasks, notes |
| Mutate (runs without asking) | `create-upload-url`, `upload-file`, `create-*` and `update-*` for the five entities, `attach-task-to-entities-tool`, `detach-task-from-entities-tool`, `attach-note-to-entities-tool`, `detach-note-from-entities-tool` |
| Destructive (approval card) | `delete-company-tool`, `delete-people-tool`, `delete-opportunity-tool`, `delete-task-tool`, `delete-note-tool` |

**The table must win over the hint.** Relaticle declares updates and detaches
`destructiveHint: true`. In `trustedRecipeActions` that hint raises any entry to destructive
(`classifyToolRisk`, `bridge_risk.go:235`), and a tool absent from the table falls back to the
hints. So `recipe:crm` takes the authority the Craft tables already have (`craftToolRisk`): the
table is authoritative, and a tool absent from it is destructive, failing closed.

**Deletes stay gated** even though they are soft: the person has no restore, in MCP or in the
cockpit.

**The email tool names go in a hidden table** like `craftHiddenTools`. If a grant ever leaked,
they would be dropped, not deferred.

**A skill.** `crm-aura`, embedded like the Craft skills, teaches the agent:
- read the schema before writing a custom field;
- search by exact email or name before creating a person or a company (consolidation CR3);
- read the stage names from the schema, never from memory.

### 5. Requirements §14, answered for this design

- **Authoritative data.** Relaticle is authoritative for the companies, people, deals, tasks and
  notes it holds. Aura's memory may hold facts about the same people, but no record is copied
  either way.
- **States managed by Aura.** None inside the CRM. Pending items and reminders stay Aura's
  (requirements §10-11).
- **Duplicates and circular sync.** Nothing is synced, so nothing circulates. Duplicates are
  prevented by the skill's search before create. The plan's E2E counts the duplicates the agent
  creates over the slice scenarios.
- **History.** Notes and tasks attach to the records they concern. Linking mail threads waits on
  Relaticle's mail integration, which is off.
- **Authorised reads and writes.** The table above. The person's own edits go through section 6.

### 6. The cockpit surface

**Backend.** `internal/agui/crm_api.go` serves `/api/crm/{entity}` for `companies`, `people`
and `opportunities`:
- list and search: GET, with `query`, `filter`, `page`;
- one record: GET `/{id}`;
- create: POST;
- update: PATCH `/{id}`;
- delete: DELETE `/{id}`.

Beside them: `/api/crm/schema/{entity}` for fields and stage options, and `/api/crm/pipeline`
for `aggregate-opportunities-tool` by stage.

A fixed table maps each `(entity, verb)` to one tool. The handler then calls
`MountedServer.CallTool` on the `crm` mount, with the identity RequireAuth put in context. It
returns the tool's structured content. Notes and tasks follow in plan 2 with the same table.

These rules come with the routes:
- The browser never names a tool.
- A tool error (`isError`) comes back as 422 with Relaticle's own message, in Italian. A
  transport or token failure comes back as 502.
- Writes decode their body with `strictDecodeJSON`, as the board's do.
- Only human identities (`kind='user'`) reach the routes.

**Frontend.** A `crm` surface in `MODES`, labelled "CRM" in both languages, with three tabs:
- **Contatti and Aziende:** a list with search and paging (25 per page, Relaticle's maximum), and
  a record panel built from the schema's fields, editable in place.
- **Trattative:** a kanban whose columns are the stage options. A card moves with
  `update-opportunity-tool`. A column pages its cards on request.

The components are Atomic CRM's or Aura's own, whichever plan 2 Task 1 measures better (section
"Ecosystem search"). i18n lives in `resources.crm.ts`, `en` and `it`.

### 7. Threat before defence, for the surface

- **What it protects:** the team's records from writes the person did not intend.
- **Who would cause them:**
  - a page other than the cockpit, by CSRF;
  - the person, by a misclick.
- **What already contains it:**
  - CSRF: the board's floor, an `application/json` body that a cross-origin form cannot send
    (`decodeBoardBody`, `board_api.go:102-104`). A form cannot send PATCH or DELETE at all;
  - other servers' tools: the fixed route table;
  - a misclick: Relaticle's soft delete, plus a confirm dialog on delete, which is the board's
    `confirm-dialog`.

The cockpit raises no approval cards and keeps no audit of its own. Relaticle's activity log
attributes every change to the person's Relaticle user. Telling the agent's writes apart from
the person's in that log is left open (below).

### 8. Import: a CSV file, and the person's Gofer address book (2026-12-05)

The operator asked for import "so all the features come together" and chose, among the options
put to them: a one-off import of chosen Gofer contacts (no sync), papaparse with a mapping UI of
the cockpit's own, and Relaticle's own upsert for duplicates. Measured on 2026-12-05, local stack:

- **Relaticle 3.14.1 already ships the upsert.** `POST /api/v1/people/upsert` and
  `companies/upsert` take `{"match":{"field","value"}, name, company_id?, custom_fields?}`. The
  match field must be a custom field marked unique; on the seeded workspace that is `emails` for
  people and `domains` for companies (`unique_per_entity_type: true`), and anything else answers 422
  "must be a custom attribute (custom field) marked unique: emails". Measured: a new email answers
  201, the same email in upper case 200 on the same record; a domain sent as
  `https://www.cantinedalmolin.it/` matched the stored `cantinedalmolin.it`. Two records holding the
  value answer 409 with their ids. A lock per match value serialises concurrent upserts
  (`ResolvesUpsertMatch`).
- **A plain create cannot make a duplicate email**: `POST /api/crm/people` with an email already
  held answered 422 "Il valore … è già assegnato a un altro record." So without upsert an import
  of known people fails row by row; it does not duplicate.
- **The upsert is REST, not MCP**, and the overlay's `aura` guard sits only on the MCP route
  (`routes/ai.php`). The REST group runs `auth:sanctum,api` upstream. Its writes are recorded with
  `creation_source` `api`, which tells an import apart from the agent's `mcp`.
- **Throughput.** The workspace's plan is `free`: 60 REST writes a minute per token (120 a minute
  over MCP), 600 a minute per workspace. 500 rows take about 8.5 minutes.
- **Aura already has the seam** for a REST call beside an MCP server:
  `mcp.StoredOAuthAccessToken` "resolves the current bearer from the same identity-scoped grant
  … for adjacent HTTP surfaces exposed by the same resource server, so they cannot grow a second
  credential model". The guard checks the token's `aud` against its configured audiences, not the
  request path, so the MCP token is expected to pass on `/api/v1`: Task 1 of plan 2b measures it.
- **The ecosystem** (2026-12-05: WebSearch "open source React CSV import component column mapping
  validation preview MIT", npm metadata): `react-spreadsheet-import` 4.7.1 (MIT, last release
  2024-08, Chakra + emotion + framer-motion), `react-csv-importer` 0.8.1 (MIT, 2023-05),
  `csv-import-react` 1.0.18 (MIT, Chakra). None fits a shadcn + Tailwind cockpit; `papaparse` 5.7.1
  (MIT, released 2026-11) parses, the mapping and preview are the cockpit's (operator's choice).
- **LibreChat `7b580c4` / Hermes `3de79b0`.** Neither imports into a CRM. Taken: LibreChat's
  bounded, cancellable export (`MAX_AUDIT_EXPORT_ROWS`, `isCancelled`) and its per-item failure
  reasons on skill import; Hermes reads contacts read-only with a `--max` bound.

The design:
- **The guard joins the REST group**: `auth:aura,sanctum` in `routes/api.php` (`aura.patch`), as on
  the MCP route: Passport's `api` guard answers 500 with no Passport keys (plan 1, Decision 1).
  Threat before defence: the token carries the same user, workspace and abilities on REST as on
  MCP, so the second door grants nothing the first does not. Aura's daemon calls only the two
  upsert routes, from a fixed table.
- **`POST /api/crm/{entity}/upsert`** for `people` and `companies`: the server sets the match
  field from the table (`emails`, `domains`); the browser sends the value. 409 and 422 come back
  per row; 429 carries `Retry-After`.
- **An update adds to a list, it does not replace it (2026-12-05, measured).** Upstream's upsert
  replaces a multi-value field: a person with two emails, upserted with one, lost the other.
  Relaticle's own import merges them, by its documentation ("Multi-value fields merge. Emails, phone
  numbers, tags, and multi-select values are added to what's already on the record") and its code
  (`ExecuteImportJob::mergeWithExistingMultiChoiceValues`). `aura.patch` gives the upsert an
  optional `merge` that does the same inside the upsert's lock, the stored spelling winning over one
  that differs only in case or form (`CanonicalValue::of`); the daemon always sends it and the
  browser cannot. Measured after the patch: stored `misura.due@`, `misura.due.casa@`, upserted with
  `MISURA.DUE@` and `misura.due.lavoro@`, kept all three once; `+39 011 555 9001` matched the stored
  `+390115559001`. Proposable upstream with the Italian.
- **Rows without the match value** (a contact with no email) are created through the existing
  `POST /api/crm/{entity}`, only when no record of the entity holds their name; a namesake stops
  the row (`crm_name_exists`, 2026-12-05, the operator's rule against implicit duplicates).
- **A people file's company column links the person (2026-12-05, measured).** A cell that reads as
  a web address is matched on the company's `domains` (`$has_any`, which canonicalises a full URL);
  anything else on its name. Relaticle's `$eq` on a name minds letter case and `$contains` does
  not, so the cockpit asks for the names containing the cell and keeps the equal ones, spaces
  collapsed. Not found: the company is created, once per import. Relaticle's own import creates a
  company for every name ("Choosing Match by Name always creates a new company"), which a second
  import would duplicate; here a name two companies hold stops the row with its reason, and so does
  a name whose equal may sit past the first page of 25.
- **The import runs in the browser, one row at a time**, at most 1,000 rows, with progress, cancel,
  and a summary (created, updated, failed with Relaticle's reason, the failed rows downloadable as
  CSV). A server-side job is not built: the rate limit, not the transport, sets the pace.
- **The address book** is read through Gofer's `search_contacts` on the identity's own `mail`
  mount, from a fixed table like the CRM's; the person ticks contacts and they go through the same
  upsert. Gofer's answer shape is measured in that task before the mapping is written.
  **Measured 2026-12-05:** `search_contacts` matches a name or an email, not the company, so the
  dialog says so; a contact becomes a file row (name, emails, phones, title, company link) and
  takes the CSV import's checks and upsert. The mount is recognised by the recipe's source, which
  the bridge now records for every trusted recipe, curated risk table or not.
- **No card**: an import writes the person's own team data from their click (section 7).

## Plans (each at most 6 tasks, each task a vertical slice checked live on the VM)

1. **Relaticle serves Aura's identities.**
   - Fork: guard, user on first sight, workspace command, token object, Italian.
   - Aura: the service on Postgres 18.7, the recipe, the table, the hidden names, the skill.
   - Slice: on the VM, the agent as the operator creates a company, a person and a deal in one
     turn with no card, and a delete raises one. A second identity sees the same records and
     Relaticle attributes them by person.
   - Also: the PRD amendment (prd.md §13) records the measured run.
2. **The CRM in the cockpit.**
   - Task 1 measures Atomic CRM on an `ra-core` data provider over `/api/crm` against Aura's own
     components, and stops for the operator's choice.
   - Then: contacts and companies; the pipeline; notes and tasks; delete with confirm.
   - Slice per task: the operator edits in the cockpit and the agent reads the change, then the
     reverse.
2b. **Import** (section 8, 2026-12-05): contacts from a CSV, companies from a CSV, the Gofer
   address book, the closing run. Slice per task: the person imports, the agent reads the
   imported records; a re-import updates instead of duplicating.

## What this design does not settle

- **Who edits stages and custom fields.** Admin is needed, and Relaticle's panel is not
  published. The options:
  - an Aura admin identity mapped to Relaticle's Admin role;
  - an artisan command;
  - a short-lived loopback session.

  **Settled 2026-12-05 (operator):** Aura's administrator is Relaticle's Admin. The token Aura
  mints carries the role, and the overlay seats the identity as `WorkspaceRole::Admin`, back to
  Member when the role is withdrawn. Stages and fields are edited on a cockpit page, "Impostazioni
  CRM", over an overlay endpoint built on Relaticle's own custom-field actions; the Filament panel
  stays unpublished. This is plan 3, after plan 2b (import) and plan 2 Task 3 (the pipeline reads
  the stages from the schema, so it does not wait for their editor).
- **The agent's writes in Relaticle's activity log.** The bridge already sends
  `X-Aura-Actor-Run-Id` and `X-Aura-Actor-Role` (`bridge_actor.go:22-23`). The fork could record
  them so the log says "via Aura". Not designed here.
  **Settled 2026-12-06 (plan 3, Task 5):** the overlay records them, beside Aura's token only, as
  the activity's `aura` property, and the record panel shows "via Aura".
- **`list-activity-tool` for Members.** Member lacks `activity.view`. Whether that refuses the
  tool is unmeasured. **Measured 2026-12-06:** a Member reads one record's history
  (`record_type` and `record_id`) and is refused across records.
- **Backup.** Whether the appliance's backup dumps every database in Aura's Postgres, or only
  `aura`, is unchecked (prd.md §17). Plan 1 makes it dump `relaticle` too.
- **IPv6 on the lab VM.** Unmeasured. The `ipv4` setting is harmless either way.
- **Updates.** An upstream release reaches the fork by rebase, and the image digest moves in
  one commit, like Gofer's.
