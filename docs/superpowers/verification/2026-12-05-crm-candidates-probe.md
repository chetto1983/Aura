# A CRM the agent reads and updates: ecosystem search and container probe

Date: 2026-12-05. The operator asked whether `trycompai/crm` could be connected to Aura "come già
facciamo con le Craft App", then set the need and asked for alternatives: "L'agente deve leggere e
aggiornare contatti e trattative, cerca alternative CRM utilizzabili". Run in a cloud dev container
(Docker 29.9.3, cgroup v1, no IPv6 inside containers). Every tool call went over MCP streamable HTTP;
the tool lists went through Aura's own classifier (`mcpToolRisk`, `internal/agent/mcptools/bridge_risk.go`)
with a zero `bridgePolicy`, which is how a user-added remote server is graded today.

**Verdict: two candidates VALIDATED for the need, Twenty and Relaticle.** Both ran from their
published images, answered MCP with a bearer token, and passed create → update → read → search →
delete on a company, a person and a deal. Neither is usable as is with Aura: the integration needs a
built-in recipe in Aura (below), for both.

## The need, and how it was searched

The need: a self-hosted CRM, open source, holding contacts and deals, that an agent reads and
updates over MCP (native, so that no adapter is ours), with a token Aura can hold per identity.

Queries (WebSearch, 2026-12-05): "open source self-hosted CRM with built-in MCP server contacts
deals"; "Twenty CRM MCP server self-hosted"; "EspoCRM MCP server OR Odoo MCP server OR Frappe CRM
MCP"; "Atomic CRM marmelab MCP server"; "Krayin CRM MCP server OR Relaticle CRM MCP OR Overdrive CRM";
"NextCRM nextcrm-app MCP server github license"; "Warpdrive CRM github MCP"; "Macro CRM open source
AGPL MCP github". Also read: Marmelab's benchmark (2026-01-09, written by Atomic CRM's authors, who
say so). GitHub's API is scoped to this repository in the session, so stars were not read; activity
is measured from blobless clones instead (commits and distinct non-bot author emails since
2026-09-05).

| Candidate | Licence | Commits / authors, 90 d | MCP | Auth to MCP | Taken / left |
|---|---|---|---|---|---|
| `trycompai/crm` | MIT | n/a (shallow) | none: it is an MCP *client* | — | Left: no MCP server; its value is its own agent on Vercel (eve, AI Gateway, Blob); single tenant |
| `twentyhq/twenty` | AGPLv3, some files commercial (`@license Enterprise`; none in `engine/api/mcp`) | 4787 / 60 | native, `POST /mcp`, modes generic, direct, meta | API key with a role, OAuth, session | **Measured** |
| `Relaticle/relaticle` | AGPLv3; `packages/Cloud` under a separate cloud licence | 4313 / 5 | native (laravel/mcp), `/mcp` | Sanctum personal token with abilities, OAuth (Passport) | **Measured** |
| `pdovhomilja/nextcrm-app` | MIT | 666 / 5 | native, `/api/mcp/mcp`, 127 tools | `nxtc__` bearer token | Left: no tool carries annotations (`server.tool(name, desc, shape, handler)` in `app/api/mcp/[transport]/route.ts`), so Aura grades all 127 destructive, reads included; scope (campaigns, orders, projects) far beyond the need |
| `sneg55/warpdrive` | MIT | 86 / 2 | native, `/api/mcp`, no delete tools | OAuth only (DCR, PKCE) | Left: small (2 authors), single tenant, two-way Gmail duplicates Gofer |
| `marmelab/atomic-crm` | MIT | 342 / 11 | native as a Supabase edge function (`supabase/functions/mcp`), SQL under RLS | Supabase JWT | Left: needs the Supabase stack self-hosted |
| `customermates/customermates` | Sustainable Use Licence + `ee/` enterprise | — | native | OAuth | Left: not an open-source licence |
| `espocrm/espocrm` | AGPLv3 | 508 / 6 | community or paid extensions only | — | Left: no native server |
| `krayin/laravel-crm` | MIT | 77 / 4 | none | — | Left |
| `frappe/crm` | AGPLv3 | — | community server only | — | Left: no native server in the repo |
| Odoo, Macro | LGPL / AGPL | — | community / hosted | — | Left: an ERP for this need; Macro's MCP documented on its hosted endpoint |

## What was measured

Images: `twentycrm/twenty@sha256:7e65ad8a…` (v2.67.0; Docker Hub answered 429 first, then served
it), `ghcr.io/relaticle/relaticle@sha256:bb99ea61…`; Postgres and Redis from `mirror.gcr.io`.
All test records were named `[aura-misura]` and deleted.

- **Start.** Twenty: official compose, healthy in under 2 min. Relaticle: official compose failed
  health, because the image's nginx listens on `[::]` and the container has no IPv6; healthy with
  `NGINX_LISTEN_IP_PROTOCOL=ipv4`.
- **Provisioning without a browser.** Twenty: `signUp` → `signUpInNewWorkspace` →
  `getAuthTokensFromLoginToken` → `activateWorkspace` → `createApiKey` + `generateApiKeyToken` on
  `/metadata`. Of the three default roles only Admin can be assigned to an API key. Relaticle:
  `CreateNewUser`, `CreateWorkspace` and `createToken` in tinker; two tokens, one with abilities
  `read, create, update, delete`, one without `delete`.
- **Tool lists, graded by Aura.**
  - Relaticle: 39 tools; the server defines 50, and the 11 email tools were not listed in this
    install, which has no mailbox connected (why they are hidden was not checked). 18 read,
    8 write, 13 gated. Creates are free; every update is gated, because Relaticle declares updates
    `destructiveHint: true`.
  - Twenty, generic mode (the default): 106 tools, 33 read, 0 write, 73 gated. Records go through
    `find_records`, `create_records`, `update_record`, `delete_records`. Every write is gated:
    Twenty sets `openWorldHint: true` on every non-read tool and never `idempotentHint`, which meets
    `unsafeToRepeatBeyondAura`. The list includes administration: roles, object and field metadata,
    webhooks, workflows, views, `send_email`.
  - Twenty, direct mode: 291 tools (per-object names such as `update_one_person`); meta mode: 9.
- **The cycle.** Both CRMs passed it: company, person with an email, deal with amount and stage,
  then an update of stage and amount and a job title, a read, a search by surname and a delete.
  Every call took 60–200 ms. The update persisted in both: Twenty returned stage `PROPOSAL` and
  18,000 EUR on a filtered `find_records`; Relaticle matched the deal on a stage filter
  (`Negotiation/Review`).
  - Twenty's delete is soft ("Soft deleted 1 records").
  - Relaticle's delete with the token without `delete` was refused by the server ("Invalid ability
    provided."); with the full token it succeeded.
- **Memory at rest** (`docker stats`, cgroup v1, page cache included): Twenty server 1.49 GiB and
  worker 1.30 GiB. Relaticle app 115 MiB, reverb 140 MiB, scheduler 139 MiB; Horizon 3.3 GiB by the
  cgroup, which is several PHP workers of about 170 MB RSS each.

## What Aura needs, for either one (read from code, not built)

- **Reaching it.** Under a strict profile a remote server may not dial a private or loopback
  address. Only the built-in HTTP recipes (memory, calendar, mail, WhatsApp) get their own authority
  (`EgressPolicyForManagedServer`, `internal/mcp/egress_policy.go`). A CRM on the compose network is
  therefore a new built-in recipe, or it sits behind a public HTTPS name.
- **Grading it.** The operator's rule is that writes to the operator's own data run without asking
  and deletes and sends are gated. Neither server's hints give that through the generic branch, so
  the recipe needs a `trustedRecipeActions` table, and for Twenty a hidden-tools list (as
  `craftHiddenTools` in `bridge_craft.go` does for Craft) for the administration tools.
- **Identity.** Relaticle tokens are per user and per workspace, with abilities; an Aura identity
  maps to a Relaticle user. Twenty API keys belong to the workspace and carry a role, not a user;
  per-person attribution there would go through Twenty's OAuth, which Aura's MCP OAuth client
  supports (`internal/mcp/oauth_flows.go`). Not measured.

## What this does not establish

- No Aura stack ran: no cockpit, no approval card, no identity, no recipe. The grading is Aura's
  function on the real tool lists, not a turn of the agent.
- No real data volume and no model turn: whether a model picks the right tool among 106, or with
  Relaticle's custom-field codes, is not measured.
- Twenty with a custom, non-admin role for the API key, Twenty's OAuth from Aura, and Relaticle's
  OAuth were not tried. Relaticle's delete may be a scheduled purge (`PurgeScheduledDeletionsCommand`
  exists); not checked.
- Stars and release cadence were not read (GitHub API out of scope here). The 90-day counts measure
  commits, not quality; Relaticle's 4313 commits come from 5 authors.
- Upgrades, backup, and the LibreChat / Hermes reading the spec will need were not done.

## Second run, same day: Relaticle without Redis, ArcadeDB's Redis, Italian

Run after the operator picked Relaticle. Spec: `docs/superpowers/specs/2026-12-05-crm-cockpit-view-design.md`.
Same image, same container host.

- **Minimal stack.** App, a `queue:work` worker and `schedule:work` ran on one Postgres 17
  (`mirror.gcr.io`). The drivers were Laravel's `database` cache, session and queue, with
  `BROADCAST_CONNECTION=log` and `MAIL_MAILER=log`. There was no Redis, Horizon or Reverb.
  - The MCP cycle passed again:
    - creates took 188–262 ms and updates about 150 ms;
    - the token without `delete` was refused, and the full token's deletes succeeded.
  - Memory at rest (`docker stats`, page cache included): app 125.1 MiB, worker 136.5 MiB,
    scheduler 136.9 MiB, Postgres 43.1 MiB.
- **Queues.** Five scheduled jobs on the `imports` queue were still waiting after their
  `available_at` under a bare `queue:work`, which listens to `default` only. Relaticle's
  `config/horizon.php` gives `imports` and four email queues their own supervisors. With
  `--queue=default,imports` all five ran in 11.5–18.1 ms each, and `failed_jobs` stayed 0.
- **Deletes are soft.** After the deletes, the company, the person and the deal each still had
  its row, with `deleted_at` set.
- **Host check.** `POST /mcp` with Host `127.0.0.1` while `APP_URL` was `http://localhost:8089`
  answered 400 `{"message": "Bad request."}`. With Host `localhost` it answered.
- **Tool list.** 39 tools, each with an `outputSchema`. The hints:
  - reads: `readOnlyHint` and `idempotentHint`;
  - creates and uploads: no hint;
  - updates and detaches: `destructiveHint: true`, with `idempotentHint`;
  - task tools: also `openWorldHint`.

  The 11 email tools are not hidden by chance. Each `shouldRegister()` asks
  `holdsAnyEmailGrant`, and the probe's tokens held no email grant.
- **Relaticle's own assistant** (`packages/Chat`, "Rela"). No AI key was set. Its onboarding
  job `OpenDataArrivedTurn` ran (DONE, 46.9 ms) and left one row in `agent_conversations` and
  none in `agent_conversation_messages`.
- **ArcadeDB's Redis protocol** (asked by the operator: "ArcadeDb ha il driver Redis").
  - Setup: `arcadedata/arcadedb:26.11.1`, the version `compose.yaml` pins, from
    `mirror.gcr.io`, with `Redis:com.arcadedb.redis.RedisProtocolPlugin` enlisted on the
    Relaticle network. Driven with phpredis from Relaticle's container.
  - **OK:** AUTH (root), PING, SET, GET.
  - **"Command not found":** SETEX, DEL, EXPIRE, RPUSH, ZADD, EVAL, MULTI.
  - **Refused:** `SET … NX EX` returned false.
  - The documentation read first says the same: "transient keys in ArcadeDB have no expiry",
    and it lists the transient commands DECR, DECRBY, EXISTS, GET, GETDEL, INCR, INCRBY,
    INCRBYFLOAT and SET (docs.arcadedb.com, Redis Protocol, 2026-12-05).
  - Laravel's Redis cache, session, lock and queue drivers need the missing commands.
  - A run of the same calls through Laravel's own Redis cache and queue under `artisan tinker`
    hung and was killed. Its cause was not looked into; the raw calls above settle the question.
- **Italian, the size of the work.** Relaticle's `available_locales` is `en, de, es, fr`.
  - Its own strings: 80 PHP files with 2,771 strings, plus 701 in `lang/en.json`.
  - Its packages, English only: custom-fields 456, flowforge 28, activity-log 17.
  - Filament's packages already ship `it`. Relaticle's `de` overrides of Filament are 45 keys.
  - The stage options are stored as text in the workspace's then-current locale:
    `Prospecting | … | Closed Lost`, written through `__('enums/custom-fields…')` at creation.
  - `SetUserLocale` runs in the `web` middleware group only, so `/mcp` answers in `APP_LOCALE`.

What this second run does not establish:
- Relaticle on Postgres 18.7, Aura's version.
- The fork's guard or Aura's token; nothing here ran with Aura.
- A browser.
- Whether the arrival turn would call a model if a key were set.
