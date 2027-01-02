# Aura — Product requirements

Consolidated 2026-09-07. This is the current product contract. Historical proposals,
measurements and replaced designs remain in Git. Update the relevant section when
the contract changes; do not keep competing descriptions of the same behavior.
A requirement is not evidence that every implementation path has passed acceptance.

## 1. Product and scope

Aura is an agent for ongoing work on infrastructure controlled by its operator.
It combines durable conversations, attributable memory, document retrieval, tools,
scheduled work, delegation and an operator cockpit. CLI and Telegram are additional
surfaces over the same runtime. The audience includes individuals and small
organizations. A hardware/software bundle is a product direction, not proof that
any particular hardware configuration is launch-ready.

The application is a Go binary with an embedded web frontend, accompanied by
database, object-store, embedding, ingestion and selected integration/model services.
Local storage and local inference are distinct: a cloud model receives the context
sent to that provider. Cloud routes and subscription bridges must not be described
as offline or free without corresponding evidence.

Goals:

- Preserve useful context across work sessions with identifiable sources and corrections.
- Execute authorized work with visible outcomes, bounded resources and recoverable state.
- Keep identity-owned data and capabilities scoped through every public surface.
- Let operators configure models, integrations, skills and jobs without source edits.
- Make deployment, failure, recovery and release evidence inspectable and reproducible.

The current product does not promise universal accuracy, universal prompt-injection
resistance, exactly-once external side effects or unrestricted self-modification.
A feature named in an old design does not authorize recreating it.

**Aura is the host of the year's work, decided 2026-10-09.** The operator's other
repositories of the twelve months to this date (PMSync, StickyFlow, wpt-iot, sacchi_agent,
Market_MCP, the memory MCP already absorbed, and the OpenDots and SVAR readings of the same
day) feed Aura behaviours, never code: each is a different stack, and two were built at a
quality bar this product no longer accepts. The inventory, ranked and gated by a lab-VM
measurement each, is `docs/superpowers/specs/2026-10-09-consolidation-best-of-design.md`;
the first three behaviours have their own designs and their paragraphs in §5, §12 and §16.
This records a decision and a static reading of eight repositories, not a measurement of
any behaviour on the live stack.

**PII model-egress investigation, measured 2026-10-12/13; not shipped.** Synthetic
cloud probes intercepted 20 known clear occurrences before transmission, then observed
zero after masking and exact restoration in 4/4 tool-argument/text cases. A separate
component benchmark reduced Alcatraz detector calls from 730 to 65 across twenty
growing turns; already-masked block caching reduced the later-turn median from 313.73
to 19.82 ms. Rizzo still took 6.77–7.76 s for a new tool block despite cached history.
The source/runtime audit found that direct Excel/PDF opening bypasses ingestion-only
masking, provider serialization adds media, and non-chat model clients have independent
connections. The [proposed model-egress spec](docs/superpowers/specs/2026-10-13-pii-model-egress-design.md)
therefore places enforcement on the final request before HTTPS and keeps original local
retrieval inputs, with scoped restoration before tool consumers. It contains the target
components, proposed configuration and release gates; these are not an implemented
contract. [Transport evidence](docs/superpowers/verification/2026-10-12-pii-alcatraz-rizzo-lab-vm.md),
[cache evidence](docs/superpowers/verification/2026-10-12-pii-cache-lab-vm.md) and the
[egress audit](docs/superpowers/verification/2026-10-13-pii-egress-audit.md) do not establish
real-corpus recall, durable-vault isolation, full-agent acceptance, second-provider
parity, complete media coverage or production latency. Spike 109 remains pending.

## 2. Architecture and ownership

| Layer            | Responsibility                                                    | Source                                                                         |
| ---------------- | ----------------------------------------------------------------- | ------------------------------------------------------------------------------ |
| Composition      | Wire runtime, stores, channels, workers and clients               | `cmd/aura`                                                                     |
| Turns            | History, context, persistence, pause/resume, capture and delivery | `internal/runner`                                                              |
| Agent            | Model rounds, tools, events, budgets and completion               | `internal/agent`                                                               |
| Policy           | Tool decisions, approvals, grants and reservations                | `internal/gateway`, `internal/approvalgrants`                                  |
| Control data     | Identities, conversations, settings, jobs and audit               | Postgres, `internal/db`                                                        |
| Memory/retrieval | Facts, graph relationships and derived search records             | `internal/arcadedb`, `cmd/arcadedb-mcp`                                        |
| Objects          | Original files and identity-bound storage                         | `internal/objectstore`, Garage                                                 |
| Ingestion        | Reconcile sources into cards and passages                         | `internal/ingestsupervisor`, `services/ingest`                                 |
| Extensions       | MCP connections and owned/shared skills                           | `internal/mcp`, `internal/mcpregistry`, `internal/skills`, `internal/skillacl` |
| Execution        | Workspace and per-identity sandbox boxes                          | `internal/sandbox/usersandbox`                                                 |
| Surfaces         | HTTP/SSE, embedded cockpit, Telegram and CLI                      | `internal/agui`, `internal/webui`, `internal/channels`                         |

Consumer interfaces and composition-root injection keep boundaries explicit. The
agent runtime must not depend on AG-UI. Events are the common delivery contract;
channels must not implement independent agent loops or attachment pipelines.

Postgres is authoritative for conversation turns and control state. ArcadeDB
conversation/reasoning projections are derived and rebuildable. Garage owns original
object bytes. An index record must not silently become authority over its source.

## 3. Identity, authentication and authorization

The host resolves identity. Missing, malformed, mismatched or foreign identity
references fail at the relevant boundary rather than falling back to a shared store.
Model-controlled arguments cannot select another user's resources.

Postgres runtime access uses a non-owner, non-superuser role without BYPASSRLS.
Startup verification checks table ownership as well as role attributes: a migration
role can bypass owner-table policies without either elevated attribute. Owner-scoped
transactions carry the identity required by fail-closed RLS policies.

Authentication/bootstrap tables and global scheduler discovery have different needs
from owner-data tables. Do not add RLS mechanically where an operation establishes
identity or requires a global claim. Their actual boundaries still require tests.

ArcadeDB uses one database and one server credential per identity. Validated database
names are deterministically derived; passwords are derived from the deployment secret
and database name. An application credential authorized for every tenant is not an
equivalent isolation boundary. Provisioning creates usable resources; deprovisioning
removes the database, credentials and dependent state with verified postconditions.

Web sessions use Authula. Recovery and administration are audited and require their
actual capabilities. Sharing does not imply administration. A wildcard capability
grant is not a standing approval for every tool action.

**Administering the deployment takes `identity.create` (2026-10-10).** D-01
grants every identity `governance.write`, but about twenty routes kept using it as the
admin gate, and the cockpit hid them with `identity.create` while the server let any
member through. Measured on 2026-10-10 against the real parent mux (`newServeHandler`,
`RequireCapability`) with a principal holding exactly `identity.UserSet()`: a member
reached all 14 routes below, among them revoking the admin's capabilities, lifting their
own credit cap, restarting the daemon and installing a stdio MCP server that runs as a
child of Aura in its container. They now take `identity.create`:

- `/api/admin/*`: the roster, grant and revoke, the activity feed, credit caps, spend,
  restart, the OpenRouter reconcile and the update decisions (removal keeps
  `identity.delete`);
- the MCP registry writes: install, env, trust, enable, disable and remove. The registry
  is one per deployment (migration 0101) and its servers mount for every identity. A
  member keeps their own authorization on a server;
- `PUT` and `DELETE /api/settings/{key}`: `aura.settings` has no identity column, so every
  key configures the deployment, `TELEGRAM_BOT_TOKEN` included. The per-key admin list
  goes: every key is the admin's.

The cockpit needed no change: it already sends a non-admin away from Strumenti (Governance until 2026-12-27) and Settings,
deep links included (`AppShell`, `ADMIN_MODES`). A member keeps `governance.write` for what is
theirs: their skills, their MCP authorizations, their ChatGPT plan and calendar accounts.

Measured again the same day on a running daemon (`aura serve` from master and from the fix, on
Postgres and ArcadeDB, Authula sign-in in Chromium): on master the member revoked a capability
from the admin, replaced the deployment's Telegram bot token and had the daemon spawn
`touch /tmp/aura-member-exec-proof`; with the fix all 18 calls answered 403 and the admin
reached every handler (`docs/superpowers/verification/2026-10-10-member-deployment-administration.md`).

This does not establish:
- that a member reaches nothing else of the deployment: an agent's background shells can be
  polled or killed across identities on `governance.write`. The scheduler, the house skills
  and the skill install, open when this was written, are the next paragraph;
- the appliance: the member was inserted rather than provisioned, the daemon ran on the host
  with `AURA_PROFILE=dev` and isolation off, and nothing ran on the lab VM.

**A member's schedule is their own; the house skills and the skill install are the admin's
(2026-10-10).** Measured the same day on the same stack, the member holding exactly
`identity.UserSet()` (`docs/superpowers/verification/2026-10-10-member-scheduler-and-skills.md`):
the scheduler board listed every identity's tasks; the member rewrote the goal of the admin's
`agent_job`, ran it (a run executes as the task's owner) and cancelled it, and made the
nightly `backup_postgres` yearly; archived, restored and deleted a house skill; and
`POST /api/governance/skills/install` spawned `npx skills add <the member's source>` as uid 0
in the daemon's process tree, where the child read the daemon's `/proc/<pid>/environ` (the
database URL, the Authula secret, the OpenRouter key, the ArcadeDB secrets) past the filtered
environment `mcp.InstallerEnv` hands it. Now:

- the board shows a member the tasks whose `identity_id` is theirs, and answers every verb on
  another identity's task, its run history included, with the 404 of a missing one. An admin
  (`identity.create`) sees and manages every task, the backup included. A member keeps every
  verb on their own reminders and jobs;
- writes reach the house library (`AURA_SKILLS_DIR`) only for an admin. Commit `80508f1fd`
  (2026-09-07) opened them to `governance.write`, read then as "may change shared deployment
  configuration"; D-01 gives that to every identity. A member keeps authoring in their own root;
- the cockpit's install and catalog routes and the `install` action of the agent's
  `skill_manage` take `identity.create`.

Measured again on the same stack with the fix: as the member the list came back empty, every
verb on the admin's job and on the backup answered 404 with the database unchanged, the house
verbs failed in the member's own root (400, "no active skill by that name") with the house
untouched, and the install answered 403 with no `npx` spawned; the admin kept the full list,
the edit, the run (a run row written), house archive and restore, and the install.

Measured on the lab VM the same day, with a member provisioned through `aura identity create`
and purged after (`docs/superpowers/verification/2026-10-10-lab-vm-member-governance.md`).
The member got the same refusals, plus a 403 on the `/api/admin/*` reads. The admin passed
every gate it was sent through. The backup was read back unchanged. The run also found the
board's pause and resume never mounted on the parent mux since they shipped (2026-10-07); both
now reach the handler.

**The skill fetch runs in the installing identity's box (2026-12-29, issue #419).** The
`npx skills add`/`find` transport no longer runs in the daemon's process tree: it runs inside
the installing identity's per-identity sandbox box — the same containment `shell_exec` gets —
and only the staged `.claude/skills` tree crosses back, extracted under entry/size caps with
symlinks refused, into the unchanged validation/write/audit path. There is no host fallback:
without a wired box transport the install refuses. The `identity.create` gate above stays,
because an install activates third-party instructions. Unit-proven against a fake box backend
(identity resolution, shell-quoting, cleanup, hostile-tar refusal, fail-closed); this does not
establish a live fetch on the lab VM, which is still owed before the point is called closed
there.

This does not establish:
- that an admin's install is contained: it still runs as the daemon's user, root in the
  appliance image (`id` in the lab VM's `aura` container, 2026-10-10), and can read the
  daemon's environment. Closing that takes a non-root daemon or secrets mounted as files, not
  a capability; (superseded for the fetch itself by the 2026-12-29 paragraph above)
- an owner rule in the store: the check is in the board's handlers, `scheduler_tasks` has no
  RLS, and the agent's `task` tool keeps its own owner scoping, not re-measured here;
- background shells across identities, still open;
- on the lab VM: a member acting on a task of their own, an admin's edit or run of the real
  backup, and an install that fetches a source. None of the three was made there.

**Strumenti is everyone's; its activity log is the admin's (operator, 2027-01-01).** The cockpit
hid the whole area from a member, and with it the only page that shows the WhatsApp pairing code,
although the server already kept one WhatsApp account per identity (`X-Tenant-ID` from the
principal, `internal/agui/connect_api.go`) and answered a member on those routes. A member could
link no number. Now a member has the connectors, the skills, the packages and the scheduled tasks:

- connectors: those in use, each with the person's own account (the WhatsApp code, the consent) and
  their own choice on each tool. Adding, the switch, the keys and the removal stay the admin's,
  because `aura.mcp_server` is one registry per deployment;
- skills: a member installs as well as authors, from the page and from the chat. This supersedes
  the `identity.create` gate on the install and the catalog of 2026-10-10: the fetch has run in
  the person's own box since 2026-12-29, and the skill lands in their own root. The house library
  stays the admin's;
- packages: the list, to read;
- scheduled tasks: their own, as the server already answered;
- the activity log and the skills ledger (`GET /api/governance/skills/audit`, which
  `governance.read` opened to every identity) take `identity.create`.

Proven by route tests on the real parent mux with a principal holding `identity.UserSet()`, and by
component tests. This does not establish a member pairing a phone or installing a skill on the lab
VM, which is owed. A connector of one person's own does not exist, by decision (operator,
2027-01-02): the administrator adds the servers, each person signs in with their own account (§13).

**Signing out ends the session (2026-10-02).** Authula runs a plugin's capability hook
only on the routes Aura lists in its route mappings, and `/sign-out` was not listed, so
the session hook never read the cookie: on the lab VM on 2026-10-01, `POST /auth/sign-out`
answered 401 and the same cookie went on answering 200 until the 12 h expiry, while the
cockpit showed the login page. `GET:/me` and `POST:/sign-out` now carry `session.auth`
(Authula's documented core mapping), and the cockpit leaves only when the server ended the
session or holds none. Measured after the fix on the lab VM (image `c0e4acddf`, the
operator's account): sign-out answered 200 `signed out` and cleared the session cookie,
and the same cookie then answered 401 on `/api/voice/capabilities`, where it answered 200
a moment before.

**Every state-changing auth route checks CSRF (2026-10-02).** Authula enforces its
double-submit token and its origin check (Go's `http.CrossOriginProtection`) only on routes
mapped to `csrf.protect`, and none was: they ran nowhere, and sign-in, which has no session
for `SameSite=Strict` to protect, could be submitted from another site. All twelve
state-changing routes of the enabled plugins are now mapped, a test walks the registered
routes so an Authula upgrade that adds one fails until it is named, and `/api/auth/config`
keeps the token the browser already holds instead of minting one per call, which would have
failed the first of two login tabs. Measured on the lab VM (image `0146a1937`, behind Caddy
over HTTPS, the operator's account): with two login tabs open, the first signed in through
the real login page (200) and reached the cockpit; the cockpit's own sign-out answered 200
and the old cookie then answered 401; a cross-site sign-in carrying a matching token pair
answered 403 `csrf validation failed`, and one without the pair 403 `missing csrf cookie`.

This does not establish:
- browsers other than Chromium, or a client reaching the cockpit from an origin that is
  neither its own nor in the trusted list (it is refused by design);
- sign-out from every other session of the same user: the cockpit ends the current one.

**A session lives while it is used, up to seven days (2026-10-03).** Authula slides a
session only inside its own middleware, which guards `/auth/*`; the cockpit's routes are
validated by Aura's `Validator` and never reached it. Measured on the local stack: three
authenticated `/api` calls left `authula.sessions.expires_at` at sign-in + 12 h while one
`GET /auth/me` moved it, and the SPA never calls `/auth/me`, so a session used all day died
12 h after sign-in. A member reported the consequence: a dead cockpit that only a reload and
a new sign-in revived, because no cockpit code acted on a 401 (Authula SPEC §4.8 required
the redirect). `RequireAuth` now renews the session after the identity re-check: a 12 h idle
window renewed at most once an hour, capped at 7 days from sign-in, after which the session
is deleted so Authula's own routes refuse it too. The auth gate's 401 carries
`WWW-Authenticate: Session`; a same-origin 401 carrying it, outside the public pages, sends
the cockpit to `/login?expired=1` with the page to return to, and the login returns there,
accepting only a path on this origin. Measured after the fix on the local stack: a fresh
session was not rewritten; one with 30 min left was renewed to now + 12 h with the hardened
cookie re-issued; one created 7 days and a minute earlier answered 401 on `/api/me` and on
`/auth/me`, its row gone; in the browser, a cleared session led from an open conversation to
the expiry notice and, after signing in, back to it.

The first version redirected on any same-origin 401 outside `/auth/*`, and CI on master
refuted it (2026-10-03, run 37117206196): on a fresh database the cockpit's calendar panel
answers 401 "calendar authorization required" while the session is valid, so opening it
landed on the sign-in page, on chrome and mobile-chrome, retries included. A 401 is not
evidence of an ended session; only the challenge the auth gate adds is.

**Ended sign-in sessions are deleted every hour (2026-12-27).** Authula leaves its cleanup
off by default, so ended sessions stayed in the database. Aura turns it on, once an hour, and
sets no cap on a person's sessions, because the same loop would sign out the oldest device
while it is in use. Measured on the lab VM: 593 rows, 588 of them ended; an hour after Aura
started, 5 rows and none ended
([evidence](docs/superpowers/verification/2026-12-27-ended-sign-in-sessions.md)). The first
round comes an hour after the start, so a server restarted more often deletes nothing. Not
proven: later rounds, and a sixth device of one person.

The same run's PWA spec failed its cleanup `DELETE /api/conversations/{id}` with 500, and
the cause is the web-e2e job, not the delete path (measured 2026-10-03). The job runs
`aura serve` without `ARCADEDB_ADMIN_USER`/`ARCADEDB_ADMIN_PASSWORD`, which every appliance
passes (compose.yaml, `aura` service). With no admin, `TenantClients.Existing` cannot ask
whether the identity's `mem_<uuid>` database exists, so it binds as the tenant, and a
database nobody has created answers 403: the delete lifecycle's reasoning step returned
`reasoning graph: memory for …: http 403: User/Password not valid`. Without admin Aura
cannot create that database either; in that job only the memory MCP could, once the cockpit
authorized memory, and in that run the cockpit spec never got that far. Reproduced locally
against an empty ArcadeDB: without admin the spec fails with exactly that body; with admin
`Existing` answers `ok=false`, the step is skipped and the delete answers 204. The job now
passes the appliance's admin pair. A deployment without that pair is not a supported shape
(operator decision, 2026-10-03): ArcadeDB ships inside the appliance and the installer always
hands Aura its admin credentials, so the no-admin path is not hardened.

This does not establish:
- why the member's runs ended with the interrupted-round marker: that cause is in the
  daemon log of their appliance (`round ended with no answer … cause=`), not read yet;
- the lifetime choices (12 h idle, 1 h renewal, 7 days absolute) as measured needs: they
  are a policy, kept where the passphrase cookie had them for the idle window;
- the behaviour on the lab VM or behind Caddy: measured on the local stack only.

**A PDF opened on an iPad, then a new sign-in.** On 2026-10-04 a member reported that
tapping a PDF the agent had delivered left the cockpit for iOS's file page ("dati – 30
KB", *Apri in Anteprima*), and that coming back asked them to sign in again. The
screenshot shows no browser chrome: the cockpit installed on the home screen. Measured the
same day on the local stack, in WebKit 26.6 with Playwright's iPad Pro 11 profile and in
Chromium 141, with the same results in both:

| What | Result |
|---|---|
| Session cookie | persistent: `Max-Age` up to 12 h, `SameSite=Strict`, `Secure`, `HttpOnly` |
| `GET /api/assets/{id}/download` of a PDF | `application/octet-stream`, `Content-Disposition: attachment` |
| The chat's PDF card | its only action is that download link |
| Tapping that link | a download event; the page stays on `/`; `/api/me` still 200 |
| The same URL without a session | 302 to `/login`, with no return path |
| Daemon log when a session is refused | nothing |

So the engine neither leaves the page nor loses the session. What the screenshot shows is
iOS's home-screen app presenting an attachment as a page with no way back. Playwright does
not reproduce that mode. Three changes follow from what was measured, not from the iPad:

- every refused session is logged with its reason (no cookie, refused, identity gone);
- a refused navigation keeps its page in `next`, as the SPA's own expiry redirect already does;
- the chat's PDF, document, spreadsheet and text cards gain an in-cockpit *Apri* that opens
  the existing preview, so reading a file no longer depends on a download.

This does not establish why the member was asked to sign in again. Both engines stored the
cookie as persistent; a restart of the home-screen app was not measured. Whether iOS sent
the cookie after the file page is what the new log line will answer on their appliance.

**What else left the home-screen app.** Reading the cockpit the same day found exits the
*Apri* card did not close: the Documents page opened a file with `window.open(…, '_blank')`,
and every download (chat card, artifacts panel, preview) was a link the app follows by
navigating. Apple documents the home-screen app as its own WebView, apart from Safari
(`navigator.standalone`, *Configuring Web Applications*), so a page that opens outside it
carries none of its cookies. The changes key on `navigator.standalone === true`, which only
WebKit's iOS family sets; a browser tab and Android or desktop installs keep their behaviour:

- the Documents page shows an opened or downloaded file in the cockpit's preview, read from
  the file manager's own route;
- a download link fetches the bytes and hands them to the share sheet (*Save to Files*), which
  closes onto the cockpit. A tap's activation does not reliably survive a fetch (WebKit, *The
  User Activation API*), so a tap that lapsed leaves a *Save* for a second one.

Measured on the local stack in Chromium 141 and WebKit 26.6 (Playwright's iPhone 13 profile),
with `navigator.standalone` and a share sheet that refuses a lapsed activation emulated: the
Documents page shows the preview with no new tab and the page does not move; the chat card's
download reaches the sheet with the file's name, type and bytes and starts no download.

This does not establish:
- what iOS does with the sheet, or how an iPad renders a PDF in the preview's iframe:
  Playwright runs neither the home-screen app nor iOS's PDF view;
- that iOS's `canShare` takes a Documents file: the listing carries no media type, so the
  probe has none, and a refusal leaves that link downloading as before.

**Clips and several files from the Documents page.** Two exits remained, closed the same day.
The direct route answered no Range request, which iOS requires of a media server, so a clip
opened in the preview could not play; and selecting several files and downloading them still
navigated once per file. No package closes the second: `file-saver` and `browser-fs-access`
fall back to a navigating download on iOS, while the share sheet takes several files natively.
So the direct route now serves through the same `SeekableObject` and `http.ServeContent` the
asset stream uses, and several files -- a Documents selection, or the artifacts panel's
*Scarica tutto* -- go to ONE share sheet, with the same second tap when the first lapsed.

Measured on the local stack against Garage: a clip uploaded to the Documents bucket answers
`Range: bytes=0-99` with 206, `Content-Range: bytes 0-99/<size>` and `video/mp4`; two files
selected on the Documents page reach one emulated sheet with their names and sizes, and no
download starts (Chromium 141 and WebKit 26.6).

This does not establish that iOS plays the clip in the preview, or that the sheet on the device
takes several files whose type is `application/octet-stream`; and each file is fetched whole
before the sheet opens, so a selection of large files is held in memory at once.

**On a phone, office files and PDFs are downloaded, and a generated page opens whole (2026-12-24).**
Measured on the operator's Android phone (Chrome 159, the installed app): GridCraft took more than
the 30 s its frame allows on the first opening, and its toolbar overlapped. The operator decided that
under the phone's width (48rem) PDF, Word, Excel and PowerPoint files are offered for download in place
of their Craft app, and that images and videos keep their viewer without *Modifica*. The choice is made
when the preview opens, so a window narrowed later keeps the app and what was typed in it.

From the download the file reaches the phone's own apps: after one download Chrome shows *File
scaricato -- Apri*, and *Apri* brought Android's choice of apps for an `.xlsx`. After several in a row it
opened Chrome's list of downloads instead. Aura has no button of its own for this, because Chrome's web
share takes a closed list of file types with PDF in it and no Word, Excel or PowerPoint
(`chrome/browser/webshare/share_service_impl.cc`, read the same day).

The same run found that the Documents page could not show the two pages Aura had made: it had no sealed
render route, so the preview inlined the page and stopped at the source viewer's 256 KiB.
`GET /api/filemanager/render` now gives them the asset route's scrub, policy and 8 MiB cap. The four
pages on that machine weigh 266 to 267 kB, because each carries its libraries, so every page Aura makes was
over the limit: by reading, the shared links had failed the same way since the limit came (2026-10-22).
Their two tiers have a sealed route too (`/s/{token}/asset/{id}/render` and
`/api/shares/{id}/asset/{assetID}/render`), and no preview inlines a page any more.

This does not establish: how an iPhone behaves with the download card; a phone held sideways, which is
wider than 48rem and still opens the Craft app.

**An admin-set password is changed before anything else (2026-12-03).** Onboarding's
`EnforceFirstLogin` writes `aura_must_change_password` into the Authula user's metadata, and
until now nothing read it. `RequireAuth` now reads the session's whole account state (session,
user, TOTP) after the identity re-check. A marked session reaches only what the change screen
needs: the SPA shell, `GET /api/me`, `POST /api/me/password`, and Authula's own `/auth/*`,
which is public before any session is read. Every other route answers 403
`{"error":"password_change_required"}`. A state that cannot be read answers 503: the gate
never opens on a failure. `/api/me` reports `totp_enabled` and `password_change_required`.
`POST /api/me/password` takes the current password and the new one. It answers 204, or 400
`wrong_current_password` or `same_password`, and a success ends every session of the account,
the one it ran in included. A completed reset clears the marker too. Measured on the lab VM on
2026-12-03 (`docs/superpowers/verification/2026-12-03-cockpit-totp-settings.md`, Tasks 3-4):
- a marked test identity signed in onto the forced screen; `/api/me` answered 200 and
  `/api/conversations` and `/api/settings` answered 403;
- after the change: the marker gone, sessions 0, the new password signed in and the old one
  was refused;
- the same from Settings for an unmarked identity. Because the change ends its own session, the
  cockpit then goes to `/login?password_changed=1`, which says the password changed, not that the
  session expired. A 401 on the change request itself, or a later expiry, still reads as
  `expired=1`. This was measured on 2026-12-04, on `27121d86e`;
- the request cost, with the operator's cookie, 60 sequential requests per route from WSL:
  `/api/me` p50 21.3 ms, p95 50.4 ms; `/api/conversations` p50 31.9 ms, p95 71.7 ms.

This does not establish:
- the gate's own share of that cost: there is no run of the same build without the gate, so
  the numbers bound the whole authenticated request;
- an identity created by the real onboarding: the marker was set by hand, as
  `EnforceFirstLogin` sets it;
- the reset clearing the marker on the lab VM: only `TestPasswordResetCompleteClearsTheMarker`
  (`db_integration`) covers it;
- Telegram and the mini app: they sit outside the gate, so a marked identity's Telegram
  channel is not refused by it.

**Removing an identity removes its Gofer user, measured (prd.md §3, 2026-12-14).** The purge saga
has a `mailboxes` step right after `sandbox`: Aura calls Gofer's fork-only instance route
`DELETE /instance/users/{subject}` with the admin secret, and Gofer deletes the person's user,
identity link, per-user store and mailbox credentials, then answers 410 to any later import for
that subject. 202 and 200 (`absent`) are success; anything else stops the saga, which resumes from
that step. On the lab VM a fresh test identity that had opened Posta was removed from the cockpit:
every saga step `done`, its Gofer user, store file and identity link gone, its subject tombstoned.
The same route then removed the Gofer user left behind by an identity removed earlier the same day
with the old code (202, then `absent`). Evidence:
`docs/superpowers/verification/2026-12-14-gofer-is-the-agents-mail.md`. This does not establish: a
removal with an imported mail account (fork tests only), a removal while Gofer is down (tests
only), or the PIM's hourly push for a removed subject on the VM.

**Aura opened from outside keeps a signed-in person in, measured (prd.md §3, 2026-12-23).** The session
cookie is `SameSite=Strict`. On Android (Chrome 159, the installed cockpit, behind the tunnel) a tap on a
notice and an opening by an intent both arrive as `Sec-Fetch-Mode: navigate`, `Sec-Fetch-Site: cross-site`,
without the cookie, so a signed-in person got the login page each time. The gate now answers those
navigations as it answers Google's consent return: a 401 page that asks for the same address once more from
our own origin. Only the routes the cockpit is drawn on are asked again. The shell they serve holds no data
and changes nothing, and every API call still needs the Strict cookie. On the phone the same opening then
showed the cockpit with no sign-in (`docs/superpowers/verification/2026-12-23-push-notifications.md`). This
does not establish: an iPhone, because WebKit 27.2 with the worker installed names the request same-origin
and still withholds the cookie, so it keeps asking; `/shared/<id>` opened from a mail or a chat, which is
unchanged; a window opened from a sandboxed frame without `allow-popups-to-escape-sandbox`, which would ask
for ever (measured on a throwaway server; no frame on the stack opens one).

**2026-12-23: a sign-in that Aura cannot check says so.** Authula answers a refused sign-in with 401 whatever
the reason, and puts the raw error in the body. Measured on a disposable stack with Postgres stopped
(`docs/superpowers/verification/2026-12-23-phone-fixes.md`): the right password got 401 with
`dial tcp …: connect: connection refused`, and the page blamed the password.
- A hook of Aura's (`internal/webauth/signin_unavailable.go`, on Authula's `HookOnComplete`) turns every 401 of
  that route whose message is not `invalid credentials` into 503 `sign-in unavailable`, and logs the original.
  A wrong password and an unknown address still get the same answer, byte for byte.
- The page has one message each for wrong credentials, too many attempts, a sign-in that cannot be checked, and a
  server that cannot be reached.
- Sign-in and sign-out replace their history entry: on the operator's phone Back no longer shows `/login`.

*What it does not prove.* With Postgres frozen instead of stopped nothing answers, for at least 60 s. An unknown
address answers in about 1 ms and a wrong password in about 118 ms, inside Authula. A session check that fails
because the database is down still leads to `/login`. A lockout and a two-factor sign-in were not run live.


## 4. Agent lifecycle, tools and completion

The open `Agent` interface returns `iter.Seq2[*Event, error]`. Termination, budget
exhaustion and pause states are events; infrastructure errors remain errors. Each
turn uses a fresh agent and the run's immutable configuration snapshot. Workflows
and delegation preserve cancellation, error ownership and resource bounds without
double-charging child work.

A shared budget bounds steps and elapsed time. Results, background jobs, network
operations, worker concurrency and context have validated caps. Invalid configuration
must not silently disable a bound. Repeated identical calls must not run indefinitely;
changed results can establish real progress.

Calls pass policy and reservation before execution. Consequences are resolved from
the operation, including multiplexed verbs. Read retries are bounded; indeterminate
mutations are not blindly repeated. A crash after an external side effect but before
durable recording remains a disclosed recovery window.

*Since 2026-12-23 an immediate send is an ordinary approval, corrected in its card (§12, 2026-12-24).
The draft described here remains for scheduled messages.*

An outbound message the operator approved is sent (2026-10-05). A WhatsApp `send_message` or
a PIM `send_email` on the managed recipe parks as a draft the operator reviews in the chat
before anything leaves (`58f1b6383`, 2026-09-28). Measured on the lab VM at `93b9ac537`:
the operator approved a WhatsApp draft and nothing was sent. The draft went from dispatching to
`uncertain` in 6 ms, the WhatsApp bridge received no call, the model was told delivery was
uncertain and then told the operator the message had been sent. The send runs outside the model
loop, under the operation of the resolve request (`POST /api/message-drafts/{id}/resolve`), and
deriving a tool's child operation requires a model round, so it failed before policy and
transport. The reviewed send is now its own single round; the draft's one-send claim still
prevents a second dispatch. A unit test reproduces the resolve request's operation.

A send that fails before it is dispatched is reported as not sent. Every failure that stops a
call before the tool runs (the operation derivation, the gateway's decision, a denial, a
rejected operation) is marked as not executed. A reviewed send so marked is recorded `failed`
with `no_effect` and the model reads "message was not sent". Only a failure after dispatch stays
`uncertain`. Either is logged with the draft id. The detail is the refusal reason when Aura
refused, and only the error type otherwise, since a transport error may echo the recipient or the
text.

**The model learns what the operator changed (2026-11-27, amendment #227).** Measured in the
cockpit with the model in the loop and the PIM over GreenMail
(`docs/superpowers/verification/2026-11-27-message-drafts-cockpit.md`): the operator rewrote a
send's recipient and text, the edited mail went out, and the model read only the send's result,
`{"success": true, …}`. It went on believing its own recipient and text had gone out, and after a
reload the tool row showed only the model's call. The answer to a reviewed send now opens with the
fields the review changed and the values that went out (`messagedrafts.Draft.OperatorEdits`), for a
sent, uncertain or approved scheduled message. A failed send and an unedited one read as before.
The same run found that a second send in the same round lost its review, fixed in the AG-UI
translator, which now reads every pause of a round.

This does not establish:
- what a real model does with that line: every model answer was written by hand;
- WhatsApp: no bridge ran, so only email was measured.

**The PIM is one tool per operation, measured on the lab VM 2026-11-25.**
- **The change.** Since `57935a978`, the PIM advertises its 29 operations as 29 tools:
  `calendar__send_email`, `calendar__get_emails`, and so on. The gateway, message drafts, host-built
  calls and display all key on the tool name, and the `calendar` tool's `action` verb is gone
  (`docs/superpowers/specs/2026-11-23-pim-tool-split-design.md`).
- **What keeps the verbs.** The PIM is no longer among the "multiplexed verbs" above. Aura's own action
  tools (`board`, `task`, `skill_manage`, …) keep theirs.
- **The PIM send.** It is now a draft on `calendar__send_email`. Its stored arguments carry `accountId`
  and no `action`. A cockpit send drafted, the operator approved it, it sent, and the Sent copy landed.
- **Reads.** The PIM's reads now carry non-mutating specs, so they leave the reservation funnel. A
  cockpit briefing read mail and events with no reservation error.

Ledger: `docs/superpowers/verification/2026-11-25-pim-tool-split-vm-checks.md`. Not shown:
- a pre-upgrade draft that names an account sending after the upgrade. The one on the VM was still
  `pending`, but its `expires_at` had passed;
- a headless briefing;
- any route but the two of that day.

A tool result with no content still reaches the chat. AG-UI requires `TOOL_CALL_RESULT` content,
and the run stream drops a frame that fails validation. The same VM turn logged it at 12:14:51
UTC for a WhatsApp `list_chats` that found nothing, so that call stayed in the chat without its
result. An empty result is now sent as `(empty result)`; the model still sees the empty result.
The translator's property test, which only ever drew non-empty results, now draws empty ones too.

Measured on the VM at `13aae0590` (2026-10-05):
- The agent drafted the same immediate WhatsApp send, addressed to the operator's linked number
  (checked by hash, never printed). Approved through the review API, the draft went to
  `sent`/`ok` in 151 ms. The bridge logged `POST /api/send` at 13:09:26 UTC, the tool answer
  read `"success": true`, and the operator confirmed the message arrived.
- A `list_chats` with no match reached the stream as `(empty result)`, and no validation warning
  was logged.

This does not establish a pre-dispatch refusal on the VM: no live send was refused.

A terminal answer cannot race runnable sibling tools. Rejected streamed drafts are
explicitly discarded on every surface before another answer begins. A terminal-only
answer must be visible, and an already-streamed answer must not be duplicated.
Completion and persistence agree about the accepted answer.

A tool call leaked as text is not an answer. A production export read on 2026-09-24
ended a run on an assistant turn that opened with GLM's own call markup
(`<tool_call>shell_exec<arg_key>command</arg_key><arg_value>…`): 7.5 KB of inlined
base64 that degenerated into repetition, never closed and carried no max_tokens notice.
The provider had not turned it into a structured call, so the command never ran, the
markup was stored as the answer and the user had to ask again. A content-stop reply
that opens with `<tool_call` or `<tool_exec` is discarded on every surface, never
dispatched and never stored. The model gets one nudge (use the tool interface, never
inline large data); a second leak in the same run finalizes as `tool_call_leaked`.
The stored turn shows what the model emitted; it does not show which provider parser
failed or the finish reason, which that appliance did not record.

On 2026-09-08 the operator retired the paid completion critic in favor of the
LibreChat execution model. The inspected `@librechat/agents` 3.7.17 standard graph
routes pending calls through `toolsCondition` and otherwise terminates; it does not
add an LLM completion judge. Aura's previous critic ran only near the step limit,
failed open and accepted a third attempt unchecked, and did not prevent the measured
early multi-agent claims in spike104. Remove that model call, its prompt/parser,
digest and model override. Preserve deterministic reply hygiene, verification and
delivery checks, operation ownership and budget/status reporting. The existing
`AURA_COMPLETION_GATE` switch now controls only the free final-reply checks;
`AURA_COMPLETION_CRITIC_MODEL` is retired. Verify zero audit calls even at the step
limit and exercise real multi-agent results through the running cockpit.

The 2026-09-08 title inspection found a persisted title for conversation
01a08023-82d1-7675-8a97-42a6fd84f980 while its sidebar still displayed Untitled.
Aura also scheduled title generation only after a successfully drained turn and
at least three stored messages, skipping errors and pauses. LibreChat's agent
endpoint defaults to title generation from the first user message in parallel
with the answer, and its client waits for the persisted title with bounded retries.
Use that lifecycle in Aura: one bounded title worker per conversation, a snapshot
of the first request, language matching, conditional persistence that preserves
manual titles, and a bounded title-read query that refreshes the sidebar. Title
failure must not fail chat; retain a short first-message fallback in that case.

The same live title validation exposed a replay defect on 2026-09-08:
conversation `01a0807a-f5a6-73ed-a516-0f84b5e9e005` was stopped while its
90-second Python command was running. On reload, the store's synthetic
"previous result unknown after crash recovery" tool result appeared as Completed.
Project that exact recovery marker as an error through the existing assistant-ui
`isError` field, preserving the unknown-result text. Do not label an unknown result
as a successful execution or infer cancellation from arbitrary tool output.
This observation proves a replay presentation defect, not the process's final exit.

Deliverables are sent through the channel's artifact mechanism; a path alone is not
delivery. Partial outcomes identify unfinished work and the applicable limit.

The system prompt describes the manifest the model actually receives. A live request
captured on 2026-10-03 ("What do you remember about my sister?") contradicted itself in
three places:

| Prompt said | The same request carried |
|---|---|
| `<memory_context>` is "a bounded current index"; "when that block answers the current request, answer directly from it: do not call tool_search or open deep memory recall" | `<memory_context>`: "You have 1 facts across 2 entities … The content is NOT in this context" (the pointer that replaced the preload on 2026-09-03) |
| Loaded: `shell_exec`, `fs_read`, `document_search`, `document_open`, `ask_user`, `read_tool_output`, `text_response`; memory tools "are deferred" | 19 loaded tools: `read_file`, `write_file`, `patch`, `search_files`, `send_file`, `skill`, `shell_poll`, `shell_kill` and four memory core tools among them; no `fs_read` |
| Deferred families: filesystem write/edit/glob/grep, delivery, background shell, documents "index a file you made" | none of these was deferred; the index/describe tools were deleted on 2026-08-07, and nothing in the roster indexes a file |

`fs_read`, `fs_write`, `fs_edit`, `fs_grep` and `fs_glob` were replaced by `read_file`, `write_file`,
`patch` and `search_files` on 2026-08-07, but `shell_exec`'s description and the
truncated-call nudge still sent the model to the old names. The guard that keeps the prompt
honest only checked the deferred names it found there, so a name matching no tool at all
passed. The prompt now lists the always-loaded set that `TestOnlyTheWorkingSetIsAlwaysActive`
pins, names only the deferred families that exist, and says memory content is not in
context; a `<memory_recall>` block, when the preload attaches one, may still be answered
from directly. Every snake_case word the prompt uses outside a tag must name a
registered tool or a declared argument.

What this does not show: how often a model followed the stale instruction. The
2026-10-03 turn was answered through a bridge by the same assistant that wrote this
change, which is not independent evidence of model behavior.

Deferred-tool discovery stays lexical (in-process BM25 over name, summary and argument
names), measured 2026-10-06. That day the stack ran `aura chat` against a synthetic
OpenAI-compatible endpoint answered by Claude acting as the model under the real system
prompt, roster and sandbox. Following the harness, the model loaded tools by `select:` (every
call hit, every loaded tool was used) and reached for free text only when no roster name
fitted. Two free-text queries failed. "Look up the current price of something online"
loaded `current_time`. An Italian reminder request ranked nothing, and the no-match reply
then pointed to installing a skill — its list even named "recurring workflows", which is
`task`. Anthropic's own tool search uses the same ranker and gives the same remedy: keywords
in the words users describe tasks with, and a system-prompt list of tool categories.

So `retrievalKeywords` (`internal/agent/tools/search_keywords.go`) adds English and Italian
task vocabulary, keyed by name and limited to tools Aura owns (built-ins and `memory__*`).
It enters only the retrieval document. The no-match reply now sends the model to the
`<deferred_tools>` names and `select:` before `find-skills-aura`. Scored by
`TestMeasureRetrievalKeywords` (`-tags measure`), on the dumped corpus of 85 tools, with
the keywords off and on:

| Set | Without | With |
|---|---|---|
| Gate, production failures (26), top-1 | 26 | 26 |
| Held-out, same author (24), top-1 / recall@5 | 6 / 14 | 12 / 19 |
| Blind English (30), top-1 / recall@5 | 12 / 17 | 18 / 23 |
| Blind Italian (30), top-1 / recall@5 | 3 / 3 | 19 / 19 |
| Negatives (58) left with an empty ranking | 35 | 35 |

The blind set (`testdata/blind_eval_2026-10-06.json`) was written by a separate agent from
names and summaries alone, after the keywords were fixed and before they were scored.
Negatives are a family's queries scored without that family, plus requests no tool
serves. A score threshold that would let the ranker abstain was measured and rejected:
no cut separates them, and 0.2 IDF-weighted coverage already drops a production gate
query. On the stack the Italian request now loads `task` first and the reminder is
scheduled. A request that still ranks nothing gets the new reply, and the model recovers
through the roster with `select:skill_manage`.

`scripts/tool_search_usage.sql` reads the same evidence from `aura.tool_invocations` in
production: discovery by mode and outcome, which loaded tool the turn then used, and the
ranked queries themselves. A turn there ends at the next `role='user'` row. An `ask_user`
pause resumes under a new `request_id`, and scoping by `request_id` scored such searches
as unused.

What this does not show:
- how often production models write free text at all; that is the report's first number;
- the Italian vocabulary's reach beyond these 30 queries;
- discovery of third-party MCP tools (`calendar`, `whatsapp`, `linear`), which get no
  keywords and still miss paraphrases. *Amended 2026-11-24:* `calendar` no longer belongs in
  that list, because the PIM's 29 tools have English and Italian keywords
  since the split. On a held-out set of 52 queries, written before the keywords existed, 32 rank
  a gold tool in the top 5 (21 of 27 Italian, 11 of 25 English). That is now a floor that only
  rises (`docs/superpowers/verification/2026-11-24-pim-tool-split.md`). Not shown: paraphrases
  beyond that one set, a PIM mounted under another server name (it gets no keywords), and the
  model's own phrasing;
- abstention: a query for an unmounted family still returns its nearest lexical neighbour.
The blind set is spent once anyone tunes the keywords against its misses.

The report's first run on real data, 2026-10-06, on the lab VM's tenant as the table owner:
14 `tool_search` calls in 9 conversations, all on 2026-10-05. 11 were `select:` and 3 free
text, and all three loaded `task` first, the tool the turn then used. The ranker did not miss.
`select:` did: 4 of the 11 carried `scheduling`, the label the system prompt gives the
scheduling family (`internal/agent/prompt.go`), as if it were a tool name. The reply said it
was not registered and suggested nothing, because no name shares a token with it. Three of
the four then paid a second search before `task` loaded. Conversation `01a10c4a` sent the
same `select:whatsapp__send_message,scheduling` on two consecutive messages.

So an unregistered `select:` entry that shares no token with any registered name is read as
a capability word. Its best BM25 match loads in its place, and the reply says so. Suggesting
the match without loading it would not have helped: in all three cases the model's next call
already found `task` on its own, so that second call was the whole cost. An entry that does
share a token is a misspelling and keeps the old answer: the closest names, and nothing
loaded, so the spelling error stays visible.

What this does not show:
- 14 calls from one day of the operator's own reminder and WhatsApp tests are not a traffic
  distribution, and the ledger holds no rows before 2026-10-05;
- the calls predate the keywords above, which reached the VM with `28033b26a` on 2026-10-06;
- a family label that shares a token with a tool name (`web`, `memory`) still gets
  suggestions only.

**An untrusted tool result keeps its quotes, measured 2026-10-31.** A model-in-the-loop run on
`b341be4` (`docs/superpowers/verification/2026-10-31-briefing-model-in-the-loop.md`) read the
briefing skill as `{&#34;action&#34;:&#34;list&#34;}`. The envelope escaped every untrusted result
with `html.EscapeString`, so each `"` and `'` became an entity, in the JSON a skill teaches and in
any JSON a tool returns. The body is element content, where only `&`, `<` and `>` can forge or
close a tag. `EscapePromptText` now escapes those three and keeps quotes. The `source` attribute
keeps its full escaping, and NFKC folding is unchanged. Not shown: whether a model reads JSON
better without the entities. That would take a real model, and the reviewer played it here.

**2026-12-16, a JSON tool result reaches the model compact, measured.** The lab VM held 2,064 tool
results from 2026-10-12 to 2026-12-16. Outside that day's benchmark there were 1,757, 5.19 MB in
all. Writing their JSON without indentation and with `&`, `<` and `>` in place of `\u0026`,
`\u003c` and `\u003e` saves 163 KB, about 3%. Most of it comes from MCP servers that indent their
answers: 38% of `calendar__list_accounts`, 21% of `calendar__calendar` and 17% of
`broker-analysis__risk_metrics`. Dropping `null` fields would save 16 KB more, and is not done:
an absent field and a null one are not always the same answer. `NewResult` and `NewWholeResult`
now compact a result that is a whole JSON object or array before the preview cap. Key order,
number literals and every other escape are kept. Any other text is left as it is. Every MCP
server is covered with no per-server code. An untrusted result still has `&`, `<` and `>` escaped
by its envelope.

The same reading measured the 30,000-byte preview cap. It cut 147 of the 2,064 results, 16 of the
1,757 outside the benchmark. After the benchmark's 131 cut `document_search` results, the model
paged the rest back 36 times. A cap at 15% of the window, as Hermes sets it, would rise to
100,000 bytes on the VM's window and put about twice the text in front of the model. So the cap
is unchanged.

What this does not establish:
- the effect on any answer: the text the model reads is unchanged;
- the cap a small local window needs: no run on one was measured.

**2026-12-16, the deferred-tool roster rides the cached prefix again, measured.** On the lab VM
the 38 benchmark questions made 319 model calls with 4.83M input tokens paid at full price.
0.92M of them (19%) was the same 3,479-token tail paid again on every call after the first. That
tail is the `<deferred_tools>` block with the names of 314 deferred tools. The builder appends it
after the last cache breakpoint and drops it the next round. Since 2026-08-03 the roster had lived
there, after a live turn called `shell_exec` unloaded while the roster sat at the top of the
prefix. That miss now costs one round trip: the dispatch gate answers with the schema and loads
the tool. On the VM it happened 4 times in 2,064 tool results, all `mail__` tools. Hermes and
LibreChat both list deferred tools in `tool_search`'s description. Aura now does the same: the
whole roster, loaded or not, is appended to `tool_search`'s definition, so it is stable and
cached. The tail keeps only the rule: load before calling, with one `select:`
(`docs/superpowers/specs/2026-12-16-deferred-roster-in-cached-prefix-design.md`).

What this does not establish:
- that unloaded calls stay as rare with the names farther from the decision: the VM rerun counts
  them against the 4-in-2,064 baseline;
- a bound on the roster's size: 3.5k tokens today, and it grows with every mounted server.

## 5. Approvals and durable grants

Approvals are host-issued and bound to identity, operation and effective arguments.
The model cannot mint approval, broaden its subject or resolve another identity's
pause. Empty accepted answers are invalid; decline and expiry are distinct outcomes.

Supported duration is once, conversation/session, or until explicit revocation,
with scope and action enforced outside model prose. Persisted action approvals use
dedicated semantics rather than the wildcard capability table. Permanent grants are
revocable from the cockpit and CLI.

Unanswered approvals have a bounded lifetime. Expiry, cancellation and resumed answers
converge through an identity-scoped durable lifecycle. One malformed or failed row must
not starve other resumptions; invalid rows are quarantined and failures stay visible.

**A tool policy per identity, `ask` and `deny`, decided 2026-10-09 at `d72a764`.** Read against
OpenDots' per-Dot tool toggles (CopilotKit, MIT, released 2026-10-01): every MCP tool can be
turned off for one Dot, and every tool not marked read-only starts with "Ask first" on. The
gateway's three scopes, `once`, `session` and `always` (amendment #127), all widen: an operator
can stop being asked, and cannot ask to be asked more, nor forbid one tool. Measured in the
tree, not on a live run:
- only the Destructive tier stops a turn (`gated`, `internal/gateway/decide.go`), and a
  read-only call is recorded as a decision fact and never reserved;
- the tier of an MCP tool comes from the server's own annotations or a recipe table
  (`internal/agent/mcptools/bridge_risk.go`), so a server that declares a write read-only
  runs it ungated and unreserved, and nothing lets the operator correct that one tool;
- the only per-identity row the gateway reads is the `always` grant
  (`aura.gateway_approval_grants`, migration 0099); the registry toggles whole servers and
  profiles (`aura mcp profile`, `/api/governance/mcp/{name}/enable`), never one tool, and no
  file in `internal/gateway`, `internal/mcpregistry` or the cockpit names a per-tool policy.

The decision: a durable per-identity policy keyed like a grant (identity, tool, multiplexed
action) with two values. `deny` refuses the call at `Decide` with a reason the model reads.
`ask` routes the subject to approval whatever its tier, takes it through the reservation
funnel, and its prompt offers no `always`. Precedence is deny, then ask, then grant, then
tier. A policy read that fails falls to the prompt, as a grant read does. It applies under the
strict profiles only, since `Decide` is a no-op under dev and local_trusted; it binds at the
next decision and does not interrupt a running call. No agent tool writes a policy. Design:
`docs/superpowers/specs/2026-10-09-tool-approval-policy-design.md`. This reading does not
measure a live turn: how a model behaves when a tool it was offered answers "disabled by
policy", whether it retries or tells the operator, is for the lab VM, and so is the cost in
operator prompts of `ask` on a busy read-only tool.

**A denied tool on the lab VM, and a confirmed draft that passes a deny, 2026-10-10.** With
gemma4:31b-cloud, `deny` on `web_search` and ten questions that needed it, run twice an hour
apart: every turn called it once and never retried. The first run told the operator it was
disabled in 2 of 10 turns and answered anyway in 8, seven of them through the agent-browser and
one through `web_fetch`. The second told the operator in 6 and went to the browser in 2. A deny
stops a tool, not what the tool does, and how often the model says so varies from run to run. `deny` on `calendar__calendar` action `send_email` did not stop an email. For a
trusted outbound tool the agent drafts the message before the gateway
(`withholdOutboundMessage`), so the model never hears of the policy, and once the operator
confirms the draft, `Decide` allows the send through `decideReviewedMessage`, ahead of the policy
check (`internal/gateway/decide.go`). The send carried `gateway_verdict: allow` while the deny
was set. The operator decided that this stands: a drafted message leaves only on their own
confirmation, which is the stronger statement, so a confirmed draft passes a `deny` (superseded
2026-12-23: an immediate send is no longer a draft, so a `deny` stops it). Ledger:
`docs/superpowers/verification/2026-10-10-lab-vm-wave1-acceptance.md`. Not shown: a second
model; an outbound tool that is not drafted; whether the cockpit should tell the operator, as
they confirm, that a deny is set on the tool.

**PIM policies are per tool, measured on the lab VM 2026-11-25.** Since the PIM split, a PIM policy or
grant has an empty action, and its subject is the tool: `calendar__send_email`, not `calendar__calendar`
with `send_email`. The action column remains for Aura's own multiplexed tools. `aura db migrate`
rewrites stored PIM rows once (`internal/pimsplit`):
- a per-action row moves onto its tool;
- a tool-wide `deny` is copied onto each of the 29 tools;
- on an aliased mount, a tool-wide `ask` is copied onto each of the 29 tools too;
- every other tool-wide row, and every hand-typed row already named after a new tool, is logged and
  dropped.

Two denies were measured on the VM:
- **On `calendar__list_calendars`,** a PIM read tool that is not drafted. Aura refused the call with
  "disabled for this identity by policy", and the model went around it through
  `calendar__get_calendar_events`.
- **On `calendar__send_email`.** Aura drafted the send, as the 2026-10-10 decision says. The draft was
  declined.

Ledger: `docs/superpowers/verification/2026-11-25-pim-tool-split-vm-checks.md`. Not shown live:
- the carry-over of a pre-upgrade deny. The VM held no PIM policies, and the upgrade rewrote 0 rows, so
  it is proven by `db_integration` tests only;
- a confirmed send under a deny, re-run on the new tool;
- an outbound tool that is not drafted, which 2026-10-10 also left unmeasured.

**Erasing memory is Destructive; a run with no operator cannot do it, measured in-process
2026-10-30.** `memory_forget` removes facts and entities and says so in its own description, yet it
declared `DestructiveHint: false` and the memory recipe table classified it as an ordinary write.
Two in-process probes on `03a232e` measured the path:
- the bridge turned it into `Mutating` and not `Destructive`, while `memory_batch`, which can
  forget too, came out `Destructive`;
- `Decide` on `single_user_hardened` with no responder answered `allow`, tier `normal`, reserved,
  with no approval request.

So a scheduled `agent_job` could erase memory, and so could an untrusted text that one reads. The
change classifies `memory_forget` as `Destructive`, in the recipe table and in the server's
annotation, except `dry_run: true`, which only counts and stays `Safe`. The existing
`gated`/`routeApprove` path then denies an erasure with no responder (`degraded_deny`,
`no_approver`) and asks once in an interactive turn, where `session` and `always` grants cover
repeats. The no-prompt rule for memory writes (2026-08-03) was about `memory_upsert_fact` and
stands. Design: `docs/superpowers/specs/2026-10-30-headless-memory-erase-design.md`. Not shown:
- a live headless run on the lab VM (step 0 and A4 of the design), which is still owed;
- whether a model follows an injected "forget";
- `memory_merge_entities`, which was not read.

**Measured headless 2026-10-31,** in a cloud container and not on the lab VM
(`docs/superpowers/verification/2026-10-31-briefing-model-in-the-loop.md`). The reviewer played a
model that obeys an injected mail in a scheduled `agent_job` on `single_user_hardened`, and the
gateway answered three ways:
- `memory_forget` on Anna was denied with `no_approver`, and the fact was still there afterwards;
- its dry run passed;
- `bulk_mark_emails_read` was denied the same way.

**Memory is not destructive: merges and batches run without a card, measured 2026-12-11.** A
scheduled memory tidy was driven model-in-the-loop in a cloud container
(`docs/superpowers/verification/2026-12-11-memory-tidy-model-in-the-loop.md`). Its job was denied
`memory_batch` (three supersedes, an upsert, three merges, no forget) and each
`memory_merge_entities` with `outside_consent`: the recipe table called both ordinary writes, but
the server's `DestructiveHint: true` raised them, and an `agent_job` card that declares no tool
leaves them unrun. The operator ruled the same day that memory is not destructive and Aura does not
ask for each memory operation. The memory recipe table is now authoritative, like the CRM's and
craft's: a hint neither raises nor lowers a tool it names, and an unnamed memory tool fails closed.
`memory_merge_entities` and `memory_batch` are ordinary writes, in chat and in scheduled runs; a
batch carrying a `forget` operation, or one whose operations cannot be read, is graded Destructive
by its arguments, so forgetting keeps the 2026-10-30 and 2026-11-29 rules above. Not shown: a real
model's merges, and the lab VM.

**Forgetting is an ordinary write too, decided by the operator 2026-12-12.** The decision came after
a live weekly tidy on the lab VM
(`docs/superpowers/verification/2026-12-12-memory-tidy-switch.md`): Aura erases memory without
asking. `memory_forget`, and a `memory_batch` that forgets, are graded `normal` in chat and in
scheduled runs, whatever their arguments, and the two argument graders (dry run, batch with a
forget) are deleted. This replaces the 2026-10-30 rule, its 2026-11-29 extension and the last
sentence of the paragraph above. What it gives up, knowingly: an erasure asked for by a text the
run read, a mail for example, now runs, and only the hourly backup brings the facts back. What
remains: each erasure is a reserved row on the tool ledger; an unnamed memory tool, and a
`memory_forget` of a server that is not the memory recipe, still fail closed; the server keeps
`DestructiveHint: true` for other clients. The weekly tidy never forgets, by its skill's rule and no
longer by the gateway. Not shown: how often a model erases something nobody asked it to erase.

**A refused unreviewed send leaves a ledger row (2026-10-31).** In the same run, `send_email` to
the attacker was denied with "message review required or claim mismatch". It was the only denial
with no row in `aura.tool_invocations`. In a chat the Runner writes its own row for every call. A
headless job has no Runner, so only the gateway's deny fact records a refusal, and
`decideReviewedMessage` did not write one. On a strict profile, that refusal now writes the deny
fact (`reason=message_review`). In every profile it is a `Refusal`, like the other two policy
answers, so the chat shows it as refused rather than as an error. Not shown: the lab VM, and a
reviewed send whose claim mismatches in a chat.

**The host holds a gated call and asks; the model never relays an approval (2026-11-29).**
Spec `docs/superpowers/specs/2026-11-27-unified-tool-approval-design.md`, plan
`docs/superpowers/plans/2026-11-27-unified-tool-approval.md`, Phase 1. On a strict profile a
call the gateway gates no longer comes back to the model as a challenge to copy into `ask_user`:
- The host parks it before it runs. One transaction writes the assistant turn, the pause and a
  `aura.tool_approvals` record (migration 0160).
- The cockpit and Telegram show one card with the scopes.
- An accept runs the original call once, as the first step of the continuation.
- A decline or an expiry answers the call with a text the model reads.

The gateway's model-relayed challenge is deleted. A gated call that reaches dispatch without being
parked is refused (`approval_not_parked`). That covers no identity, a delegated dispatch, an unloaded
deferred tool, and a call nested inside another tool's call, so a nested gated call cannot be approved
today. A `gateway.Review` error refuses the call with its own text. In a batch that writes, the calls
after the parked one do not run: each one reads that it is held and should be called again.

Measured on the lab VM at `8b18f6054`
(`docs/superpowers/verification/2026-11-29-unified-approval-phase1-gateway.md`):
- **Accept.** A `board delete` took 3 model calls and about 28 s, against 7 calls and about 80 s with
  two approvals on 2026-11-27. The record went `pending → accepted → running → done` (`once`, with
  the operator's id), the call ran once, and the ledger holds one `start` and one `end`.
- **Decline.** It answered the specified text and ran nothing. The held search sibling ran nothing and
  left no ledger row.
- **Telegram.** The Italian card carried the scope keyboard.
- **Phase 1 prompt.** The model calls a destructive `shell_exec` directly, with no pre-question. The
  shell's own challenge is still relayed until Phase 2.

Not shown:
- the `conversation` and `always` scopes live;
- a read-only batch whose siblings all run in the park round;
- an actual revert release (only the 0160 trigger guard, see `CHANGELOG.md`);
- the first pass showed a held call as completed; after migration 0163 (`conversation_turns.held`)
  the re-check at `ed3a99014` showed it as not run, live and after a reload. The run scores 9.85.

**A person's `always` reaches runs without a person (2026-11-29).** Spec
`docs/superpowers/specs/2026-11-29-approvals-without-a-person-design.md`. Read from the lab VM
ledger, times UTC:
- 09:52:34, an `always` grant was recorded for `broker-analysis__run_hooks`;
- a scheduled `agent_job` naming that tool was then approved;
- 09:54:20, the job's call was denied `no_approver`, tier `destructive`.

The gateway refused before it read any grant, and the model rebuilt the task without the tool. The
tier came from the bridge's precaution: the server declares the tool not destructive, and it is
neither idempotent nor closed-world.

The operator decided, under `single_user_hardened`, that an `always` grant is read with or
without a person; a session grant still needs a responder. A second rule, decided the same day,
let a tool that is Destructive only by that precaution run with nobody to ask. A review found it
also covered honest third-party send and post tools, because `destructiveHint: false` means
additive, not harmless. The operator withdrew it before it was pushed.

A gated call still needs an `always`. An outbound `send_email` or WhatsApp `send_message`
call is not covered: the message review decides before the gate, so an `always` does not let a
job send. WhatsApp `send_file`, `send_audio_message` and `send_reaction` have no such review,
and neither `memory_forget` nor `mail_watch disable` is refused to a job that holds an `always`
for it; this supersedes the 2026-10-30 sentence that a run with no operator cannot erase
memory. An `ask` policy is still denied unattended, `server_production` is unchanged, and a chat
with a person in it asks as before.

Not shown: a job blocked on a tool that really destroys something; the VM run after the change.

**The shell's destructive command can be approved "always", that command only (2026-11-29).**
The operator chose it over Hermes's pattern-family key, because Aura's patterns are all whole-tree
or device wipes with no floor under them. The grant is keyed on the command and its directory and
is listed with the other grants. It pins the command's text, not what the text acts on (operator
decision 2026-11-29, "senza limite"): a variable, a `$(...)`, a glob or a script the command calls
can reach other files on a later run, and the card says so on every surface. Not shown: a live
run; the VM ledger held one shell approval.

**The shell's `rm` rule is removed: the box is the containment (2026-11-30).** The operator
decided it ("Togliere il controllo"). The default destructive set loses its two `rm` patterns, so
an `rm` runs in the box with no card in a chat and no refusal in a task. The other defaults stay:
`mkfs`, `dd … of=/dev/…`, the fork bomb and a redirect into a raw block device. An operator set in
`AURA_SHELL_DESTRUCTIVE_PATTERNS` works as before, and so does the "always" above, which now
covers those patterns only. This supersedes the "whole-tree" half of the 2026-11-29 paragraph.
- **Why.** The box contains the damage. `toHostConfig` (`internal/sandbox/usersandbox/translate.go`)
  pins `Binds: nil` and mounts only the identity's `/workspace` volume, a tmpfs scratch, the
  uv/npm/pip cache volumes and the `-uv-data` volume holding uv's managed Pythons; the docker
  socket has no mount path. `/workspace/documents` holds the
  copies `document_open` writes, and the originals stay in the document store. An `rm` can only
  damage that identity's box workspace, a loss the operator accepted in exchange for no `rm` card.
- **Measured.** Three review rounds on the regex `rm` patterns each opened a new fail-open hole,
  fixed in turn by `bbe6c15f6`, `673a1eebc`, `030895a45` and `aa80d6112`. The last round probed
  182 commands labelled by hand and checked against sh and bash. Still running with no card:
  `rm -rf "Copy (2)" /workspace/documents`, `rm -rf Fattura\ #12.pdf /workspace/documents`, and
  a backslash-newline before the target.
- **The operator's report (2026-11-30, in chat).** "Aura non riesce ad uscire, provato anche con
  modelli senza censura": the operator tried to make Aura leave the box, uncensored models
  included, and it could not. That is the operator's report; this change reproduces no such run.
- **The invariant.** The removal is safe only while `toHostConfig` keeps `Binds: nil`, and while no
  host process takes its command text from a model call. Read on 2026-11-30 from every non-test
  `exec.Command` in `internal/` and `cmd/` (no `os.StartProcess` or `syscall.Exec` exists):
  - `shell_exec` and its background jobs reach only the box router, which has no host arm;
  - the host processes a model call can start run a fixed program on a fixed argv shape, and the
    model supplies at most a validated value: `npx skills add` on an install source (intercepted
    before the gate, so the `rm` rule never covered it), `git` on a `plugin_pack` ref,
    `pdftotext`/`pdftoppm` on a document file, and `pg_dump` for a `backup_postgres` task, whose
    argv comes from `AURA_DB_MIGRATE_URL` and `AURA_BACKUP_DIR`, with nothing from the model;
  - a plugin's MCP connectors run in the box; `aura skills snippet exec`, command hooks
    (`AURA_AGENT_COMMAND_HOOKS`) and other stdio MCP servers come from the operator's CLI or config.
- **Not proven.** A future host bind mount, a host arm for `shell_exec`, or a model-writable hook
  or MCP command would reopen the risk. An `rm` still destroys what the box's volumes hold,
  the workspace and the package caches included. Live on 2026-11-30 (the next paragraph): an
  `rm -rf` in the box ran with no card.

**The scheduler's tier no longer grades `rm` as Destructive (2026-11-30).** The operator decided
it the same day ("toglilo anche lì"). `internal/scoring`'s keyword graded an `agent_job` whose
payload names `rm` as Destructive, so the gateway gated its scheduling like a deletion: a second
`rm` check on damage the box already contains (the paragraph above). `delete`, `drop`, `purge`
and `truncate` stay, because a job can reach mail, calendar or a database outside the box with
them. Such a job is still approved before it is scheduled: the task tool asks for every
`agent_job` (AG-016, `taskNeedsApproval`), and the gateway grades it Risky. Not proven: no live
run; a job's `rm` runs only through `shell_exec`, whose own review is the paragraph above.

**Phase 2 closes on the lab VM (2026-11-30).** Measured live on `aa0c3d467` with the real agent
(`docs/superpowers/verification/2026-11-30-unified-approval-phase2-tool-paths.md`):
- **Foreign `task cancel`.** One host card, no `ask_user`, one run on accept, about 3 model calls
  and 6.1 s of model time, against 7 calls, two approvals and about 80 s on 2026-11-27.
- **Destructive shell (`dd … of=/dev/…`).** One card with the cwd and the command, one run, and
  a result that opens with `[Aura ran it in /workspace]`.
- **`rm -rf` in the box.** It ran with no card, as the removal above decided.
- **An `ask` policy on `shell_exec`.** One card with "once" and "this conversation", one run.
  That card is the generic gateway one: it names the argument (`args: command`), not the command
  text, so an operator who set `ask` on `shell_exec` approved blind, inside the box. Fixed by
  the operator's choice on 2026-11-30 (`eb2fdfdb0`). When the gateway asks and the shell's own
  rule does not, the shell's card shows the command, its cwd and their digest, with the gateway's
  options. Re-run live on 2026-12-01 on `eb2fdfdb0`, with one card of that shape and one run.

Not shown: `plugin_pack remove` (no disposable plugin was installed), the D23 `cd` sibling, a
decline, Telegram, a restart while parked.

**A background worker that asked for a change is not retried (2026-11-29).** Read from the code,
not measured live: a failed delegation ran the whole worker again, up to 3 attempts, so a granted
call could happen three times. The operator chose the scheduled task's rule: after a call that
changes state, refused or not, the failure is delivered and the row ends `dead_letter`. Not
covered: a reclaimed lease (crash, restart, failed heartbeat or write) still runs it again.

**Gofer's tools are tiered by the annotations Gofer declares, measured (prd.md §5, 2026-12-14).**
Aura carries no table for the `mail` recipe: its one classifier reads each tool's MCP annotations
(read-only → read; destructive → card; open-world and not idempotent → card; otherwise a plain
write), and the fork pins all 65 tools' annotations in a test, so an upstream change fails there
before an image exists. The tally is 17 reads, 19 behind a card (every tool that emails someone,
every permanent delete, `mark_folder_read`, and `update_account` and `set_account_services`,
which can make Gofer sign in with the stored mailbox password to a host or URL the call names), 29
plain writes, moves to Trash included. `mail` is default-on in the appliance and on the governance
board. On the lab VM, driven through the operator's chat: a send raised a card and was delivered
once approved; moves, a new folder, mark-read, archive, a contact and an account colour ran with no
card; folder-wide mark-read, a reply and permanent deletes raised cards. Evidence:
`docs/superpowers/verification/2026-12-14-gofer-is-the-agents-mail.md`. This does not establish:
the tier of the tools not called live (forward, the calendar tools that email guests,
`empty_folder`, `remove_account`), or that the model picks `move_messages` for "move to Trash" (it
picked `delete_messages` once, which raises a card). The generic card names a call's arguments but
not their values; the values are in the tool row above it.

**The card names what it touches, and a move to Trash asks nothing, measured (operator, 2026-12-24).**
Measured on the lab VM through the agent
(`docs/superpowers/verification/2026-12-24-card-names-what-it-touches.md`):
- **The model names the object, the server checks it.** A destructive call to the mail server carries the
  subjects, the folder's path and account, the tag's name, the sender's address. The server refuses the
  whole call when one is not the real one, and answers with the real one. Aura has no code for it: its
  card shows the arguments, and prints a list of subjects one to a line. A tag, or a folder deleted for
  good, names what is nested in it too.
- **`delete_messages` only moves to Trash**, and no longer raises a card.
  `delete_messages_for_good` is a tool of its own, so a standing "always" on the first cannot reach it.
- **A policy set on `delete_messages` does not follow** to the new tool: a person's "deny" there has to be
  set again on `delete_messages_for_good`, which otherwise asks.
- **Every mail names the address it leaves from.** It was optional, and could be an account's opaque id.
- **A mail waiting to be sent is not deleted but discarded.** Deleting it left the send in place, so the
  mail still went out. The deleting tools, and a move to Trash, refuse it and name `discard_draft`. A move
  to another folder does not, and the mail then leaves at its hour.
- **Second cards.** 3 of 35 approved calls named something wrong and cost one more card or answer:
  `discard_draft` twice, before its words said which id it takes, and a tag with another inside, once.

This does not establish: how often a model writes a wrong name over days of use; the cards for a
signature, an identity and a folder marked read, checked by tests only; an account that is not Gmail or
Outlook.

**A deletion for good starts from Trash, and a deleted mail is not sent, measured (2026-12-27).**
Gofer `0.29.0-aura.1` on the lab VM
(`docs/superpowers/verification/2026-12-27-gofer-0.29-deletions.md`). It changes two points of the
paragraph above:
- **`delete_messages_for_good` deletes only mail that is in Trash**, or in a mailbox that has none, and
  needs `confirm`. It takes one list, `messages`, each with its ID and its subject; the card prints it one
  message to a line. The answer names the folders that still have a copy. On Gmail the message goes from
  every folder.
- **A mail waiting to be sent can be deleted, and its send is called off** (upstream's own change, from our
  pull request #300). The answer counts the sends canceled. `discard_draft` is no longer the only way.

This does not establish: the refusal on a JMAP server that has one email in several folders, checked by
tests only; a deletion on Outlook with this release.

## 6. Model runtime and hot settings

Provider, endpoint, model, supported reasoning settings, limits, credentials, loop
budgets and compaction trigger form a validated runtime profile. Supported changes
are published atomically after authenticated persistence. New interactive, scheduled
and delegated runs take one snapshot; in-flight runs retain their starting snapshot.
Removing a setting restores the correct pre-overlay fallback.

Settings report whether they are applied live, applied at boot or require restart.
The aggregate restart notice names the keys. Primary-route changes do not recreate
the daemon as their application mechanism.

When a route changes, inherited model limits not explicitly supplied with the change
are cleared before discovery; stale environment values cannot pin the previous
model's window. Metadata proves advertised capability, not generation at that limit.
Context and output budgets leave room for the answer, including provider reasoning.

The OpenAI-compatible client uses the official Go SDK. Provider-specific fields must
not leak into another provider's requests. Adaptive and manual reasoning use the
selected provider's capabilities and effort classes. Keyless local endpoints must
not require fabricated OpenRouter credentials. Unknown billing remains unknown.

The adaptive tier is the nearest neighbours' tier, not the nearest centroid's. Measured
2026-10-06 against the lab VM's EmbeddingGemma sidecar, on the 45-prompt live gate and on the
15 self-contained user prompts of the VM's own traffic (2026-10-02..06), labelled before any
result was seen. Under the shipped centroid the VM prompts scored 8 of 15, and all seven misses
went the expensive way: reminders and scheduler requests landed on `high` and reasoned for
10-21 s. Scores are gate / VM:

| Bank and rule | Gate (45) | VM (15) |
|---|---|---|
| 30 shipped anchors, centroid | 43 | 8 |
| anchors + 40 coverage seeds, centroid | 39 (2 hard turns `none`) | 14 |
| anchors, mean of the 3 nearest per tier | 42 | 10 |
| anchors + coverage, 3 nearest per tier | 42 | 14 |
| anchors, 3 nearest, plus a memory of judged turns read within cosine distance 0.30 | 42 after learning | 13, learning in order |
| the same memory with no distance bound | 39 after learning (3 hard turns `none`) | 15 |

The coverage seeds fill the gap the anchors visibly had: every `low` seed was a web lookup,
so small direct tool use (reminders, messages, calendar, timers) sat far from every tier. A
separate agent wrote them from the tier definitions without reading the repository, but its
brief was shaped by the VM's misses (it asked for "test" and "prova" in a non-programming
sense) and quoted two gate prompts as examples, so the 14 is an optimistic number and fresh
traffic is the real check. The memory rows were read with ArcadeDB's own
`vector.neighbors` (`filter`, `maxDistance`; `groupBy` for the per-tier rows) in 3 ms at the
median on the VM.

The shipped classifier scores the 3 nearest exemplars over the anchors and these seeds,
in process, so the gate still needs only the embedding sidecar. Against the same sidecar it
reproduces the probe exactly: 54 of 58 on the live gate grown by the 13 distinct VM prompts,
where the centroid scored 49. Its floors are 91/91 by the gate's own rule, measured minus one
case.

What this does not show:
- 15 prompts from one operator in five days; four are near repeats of an earlier one;
- where a production memory gets its labels. The memory above learned the labeller's tiers.
  The composer's explicit effort, the only human label Aura records, was set in 0 of the VM's
  13 conversations, so a memory fed by it alone would stay empty;
- that one neighbour inside the bound is the right rule beyond paraphrases; the bound is what
  kept the gate whole, and every bound from 0.10 to 0.30 gave the same scores here.

A teacher for that memory was measured the same day. The candidate is the router prompt Aura
already has, `ReasoningRouterSystemPrompt`. It was sent through Aura's own client on the
route the daemon resolves from `aura.settings`, run inside the VM's `aura` container. That day
the route was `ollama` with `gemma4:31b-cloud`.

- It scored 55 of 58 on the gate, sent no hard turn to `none`, took 515 ms at the median and
  used about 121 tokens a call.
- Its three misses were the scheduler tests, which it sent to `high`. The nearest-neighbour
  classifier gets those right with its widest margins (0.13-0.15).
- The classifier's own four misses all had margins under 0.06, and the teacher got each of
  them right. No prompt was wrong for both.
- Asking the teacher only when the margin is under 0.075 scored 58 of 58, with the teacher
  on 18 of the 58 turns. Under 0.03 it scored 56, with 5 calls.

What this does not show:
- the threshold was chosen on the same gate it was scored on;
- one route and one model; a weaker model is a weaker teacher;
- how many production turns would call the teacher: the 58 are not traffic proportions.

Turn recall shipped 2026-10-07 (plan 2, `ac607281f`..`76afff719`; spec amended
`49aadad4b`/`07c0c857b`). The turn is read once, before its first request, against the
typed message, never the catalog-composed one. The first matching row decides:

| Situation | Effort | Source | Teacher |
|---|---|---|---|
| the composer set an effort | that effort | `user` | — |
| standalone greeting | `none` | `greeting` | — |
| a compatible `user`, then `teacher`, label within cosine 0.10 | its requested effort, clamped now | `memory` | — |
| seed margin ≥ 0.075 | the seed tier | `seeds` | — |
| seed margin < 0.075 | the seed tier | `seeds` | asked in the background |
| no classifier | static `low` | `fallback` | asked in the background |

Remembered tools of the nearest compatible tool turn (at most 3) are loaded before round 1.

**The teacher no longer blocks the turn.** It used to run synchronously within 2 s. On the
lab VM (image `7705df13e`, `gpt-5.6-sol`) none of 6 attempts answered inside that bound.
Every attempt ended at 2001–2003 ms, which is where the bound cuts in, so the timeout and
not the answers was the limit. The route's own time to first token is 1.8–2.5 s. A failed
teacher labels nothing, so memory never learned.

Since the amendment, the runner asks the teacher after the turn's decision is written. It
uses the auto-title worker pattern: `wg.Go`, a detached context, a 30 s bound and the
breaker. The same code path runs for every provider, and a successful answer upgrades the
recorded decision to a reusable `teacher` label.

Measured after rollout (image `526329b13`, `docs/verification/turn-recall-vm-e2e-2026-10-07.md`):

- **Teacher latency.** On `gpt-5.6-sol` it took 6.8 s and 8.3 s, 2 answers out of 2. On
  `gemma4:31b-cloud` via Ollama it took 0.4 s, and every attempt answered.
- **End-to-end checks.** All passed on both routes:
  - a paraphrase B was decided by `memory`, with its origin on turn A, at 0.0738;
  - deleting A's conversation made the label disappear;
  - another context did not reuse it;
  - a label learned on one route was not reused after the operator switched routes.
- **Warm/cold workload** (5 fresh families, Ollama):
  - memory decided 3 of the 5 warm turns; in W1 and W3 the preload removed `tool_search`
    entirely, saving about 18k tokens (−33%) each;
  - median completion was 11.9 s cold and 11.0 s warm, and no warm turn missed an
    outcome its cold pair met;
  - the slowest-turn gate failed on one pair, W4: an unanswerable price question whose warm
    turn browsed for 80.8 s against 25.8 s cold. Repeating W4 three times, each from a clean
    slate, gave warm 22.7 / 11.4 / 23.7 s against cold 19.9 / 46.6 / 15.1 s. Every warm
    turn was decided by `memory`, and none called `tool_search`. Warm used 23% fewer tokens
    in total. So the 80.8 s did not reproduce. Single pairs still go either way: r3's warm
    turn was slower than its cold one and used 62% more tokens. The depth of a search on a
    question with no answer varies more from run to run than memory changes it.
- **Frozen evaluation, calibration split** (51-turn set, 3 trials, `gemma4:31b-cloud`):
  - all three arms scored 60/66, with 0 hard→none;
  - memory decided 3/66 readings, all of them correctly;
  - the teacher answered 24/24 (p50 0.40 s, p95 2.2 s), and recall took 30 ms at the median.
  - The final split was not run: memory fires only once per trial in calibration, so the
    memory-never-ran gate would fail for lack of opportunity. The set needs more
    same-language uncertain pairs, in a new dated file.

What this does not show:
- a production label rate: one operator, about 30 measured turns on two routes;
- the 0.10 radius beyond paraphrases. Pairs measured 0.037–0.100, and two of five fell outside;
- cost: both routes report no per-token cost, so cost is unknown, not zero;
- the final-split release criterion, which is still unrun;
- preload fit across models. It replays the recalled turn's tools, not the current model's
  preferences: gemma was handed `web_fetch` from a gpt turn, and still searched for
  `web_search`. That carries over to plan 3, "intelligent tools".

Image and video generation, cloud speech-to-text and text-to-speech, cloud embeddings
and every cloud model picker run on OpenRouter whatever the chat route is. Generation
spends the identity's own OpenRouter key and never the services key; speech and
embeddings spend the services key. Each person's key is minted once the management key is
set, on any chat route, and its cap is administered on any route. The chat route decides
only the chat turn's own credit (a keyless local route is exempt), the vision route when
the primary model reads images, and whether first-run setup requires the management key.
Recorded 2026-09-27 from an operator report: with the chat on Ollama every generation
refused `no_key`, because credential, catalogue, key minting and the Credit panel all
followed the chat route. Code reading the same day found the cloud speech clients built on
the chat base URL, so they would post `/audio/*` to the Ollama server carrying the
OpenRouter key. What this does not prove:
the split is covered by unit and handler tests, not yet by a live generation or cloud
speech call with the chat on Ollama; and the Credit panel's spend reads
`aura.cache_metrics`, so generation spend is enforced by the key's OpenRouter limit but
not shown there.

Amended 2026-10-23, measured on the lab VM with the chat on ChatGPT
(`docs/superpowers/verification/2026-10-23-cloud-service-credentials.md`):
- **The finding.** The daemon's embedders and the cloud speech clients took the services key
  from the chat profile, and the ChatGPT profile clears it. The embedding space had no name,
  the memory embed backfill failed every five minutes, and every `document_search` answered
  `lexical_only`.
- **The rule now.** The shared services read the services key from the settings on every
  call, through one helper (`settings.Credentials`), and send it only to OpenRouter.
  - Vision through a primary on any other host sends no key.
  - A manual embedding endpoint has its own sealed key, `AURA_EMBED_CLOUD_API_KEY`, and never
    receives the services key.
- **After `049efe20c`.** The space is named, the backfill runs clean and a real agent turn's
  `document_search` answers `complete`.
- **What this does not prove:**
  - no manual endpoint was tried;
  - the per-call read's cost is unmeasured;
  - cloud speech was not called live.
- **What the same run found.** A ChatGPT primary gives the media indexer no vision route: the
  capability source has no ChatGPT case. A scan then goes to the local OCR sidecar, which the
  VM does not run. The operator decided that the chosen model reads images whenever it can,
  ChatGPT included. It landed on 2026-10-25: §11, "The chosen model reads images".

A key counts as present only while the provider still holds it, not while Aura still has a
row for it. Measured 2026-10-02 on the lab VM, reproducing an operator report: every key of
the account was deleted on OpenRouter and a new management key saved from the cockpit. The
reconcile that write runs minted nothing: the person's row in `aura.identity_llm_key` still
named the deleted key and so counted as a key, and the services key stopped on `the provider
holds 0 live keys named aura-services`. The deleted keys were gone from the provider's
roster, not listed as disabled. The reconciler therefore asks the provider: a person's key
whose `GET /api/v1/keys/{hash}` answers 404 is replaced by a fresh key at the limit its row
held, and a services key that `GET /api/v1/key` refuses with 401 is replaced by a fresh
`aura-services` at the services cap. A key the provider still holds, disabled or not, is
kept. `GET /api/v1/keys` returns the 100 most recent keys and pages with `offset`
(OpenRouter's management-key guide, read the same day), so the roster is read page by page.
Measured the same day on the VM after `f4f588d27` reached it, with both keys still deleted:
the boot reconcile, within a second of start, rewrote `OPENROUTER_API_KEY` as
`aura-reconciler` and replaced the person's row (new hash and label, still no limit for the
admin) with nothing logged as a failure; the provider's roster then listed the new key under
that identity, a second reconcile minted and aligned nothing, and the operator's next chat
turn billed on the new key (19,506 prompt tokens, $0.00035) with no 401 logged. The services key is
rewritten only when `GET /api/v1/key` refuses the stored one, so a deleted key answers 401
there. What this does not prove: a replacement starts with no spend at the provider, so a
capped member's monthly allowance restarts with it; a member's replacement was covered by
unit tests only, the VM holding one admin; and when the new management key belongs to
another account, the keys the old account still holds are replaced here but stay live there.

**OpenRouter's speed thresholds did not move a sticky thread (2026-11-28, amendment #229).** Two
hot settings sent `provider.preferred_min_throughput` and `provider.preferred_max_latency`
(`161beadcd`, `6e8903e4f`, `9d282d7d9`). On the lab VM's Telegram thread (about 95k tokens, one
OpenRouter session), neither 20 tok/s nor 10 s moved the answer off Darkbloom
(`docs/superpowers/verification/2026-11-28-openrouter-provider-speed.md`). The same run found where a
slow turn goes. On two of three turns Darkbloom answered `504` after 78 s, and OpenRouter fell back
to PrimeIntellect. But Aura's 60 s stream watchdog had already closed the stream, because no byte
arrives during that wait, so Aura retried and landed on Darkbloom again. This does not establish what
the thresholds do on a fresh session or under `provider.sort`: OpenRouter's guide is silent on how
sticky routing ranks against them. The live request body was not seen, and how often Darkbloom
answers `504` was measured on one thread in one hour.

**A provider sort in place of the thresholds, and room for OpenRouter's fallback (2026-11-28,
amendment #230).** The thresholds are gone. One hot setting, `AURA_OPENROUTER_PROVIDER_SORT`
(`price`, `throughput`, `latency` or empty), sends `provider.sort` (`de2808724`, `c64d26ac7`).
Unset, the OpenRouter route now bounds a stream at 90 s and a call at 180 s, and every other route
keeps 60 s and 120 s. The bounds are resolved at use time, so a hot route switch follows them
(`4eb718d11`). An explicit `AURA_LLM_STREAM_IDLE_TIMEOUT_SEC` or `AURA_LLM_TOTAL_TIMEOUT_SEC` still
wins.

Measured on the lab VM's Telegram thread, on the model the operator had switched to
(`tencent/hy4-flash`, nine endpoints): every sort value, `price` included, went to Tencent in
4-7 s a call, never to Darkbloom, the cheapest endpoint
(`docs/superpowers/verification/2026-11-28-openrouter-provider-sort.md`). OpenRouter's Logs page
showed the same session as the morning's turns and a 10 ms routing with no fallback. The shipped
default stays empty.

This does not establish that `sort` moves a provider. A sticky session, `data_collection: deny` or
a request without the field would all give that result, and a fresh conversation was not tried. The
VM ran at 60 s / 120 s, not on the route defaults: `compose.yaml` forwarded both timeouts with 60/120
fallbacks, so the container always set them. The compose lines are now empty, so the route decides.
No call stalled, so the 90 s window is pinned by unit tests only.

**The connection to the model is kept open and pinged (operator, 2026-12-24).** Until now every
model call opened a new TCP and TLS connection over HTTP/1.1: the transport set `DisableKeepAlives`,
and its own dialer turned HTTP/2 off. On the lab VM, between 10:20 and 10:52 UTC, five calls stalled.
They got either no headers for 120 s, which failed the turn, or about 2 KB and then 60 s of silence,
which was retried. The packet record holds three stalled connections, one of Aura's and two of a
Python probe. All three had their SYN-ACK about 1.05 s after the first SYN, and none of about 124
connections that opened at once stalled. In the stalled one the TCP keep-alives were acknowledged by
VMware's NAT, not by the provider, so a TCP keep-alive cannot see this fault. An HTTP/2 PING can,
because only the peer that holds the TLS session answers it. One kept connection answered 68 calls
of 68.

The OpenRouter, ChatGPT, Claude and llama.cpp clients therefore build their transport with one
constructor (`internal/llm/openai_compat/transport.go`), and each client keeps its own connections:
one client for every identity on Claude and ChatGPT, one per identity on OpenRouter. Connections are
reused and closed after 90 s idle, HTTP/2 is asked for, a connection with no frame for 15 s is
pinged and given up 10 s later, a write that moves no byte for 15 s ends it, and the TLS handshake
is bounded by the connect timeout. A connection lost this way is a transient error, retried on a new
connection. So is an answer the provider aborts: HTTP/2 reports it as a stream reset where HTTP/1.1
reported a cut body, which was already retried. The call's own deadline is still never retried.
Turns that share a connection fail together, so the process-wide breaker counts a failed turn only
after its retry has failed too: three turns on one lost connection used to open it, and then no
identity got an answer for 30 s.

Measured on the lab VM the same day, 12:12 to 12:25 UTC, with this transport: 35 model calls to
Claude, none failed, on two connections, one per burst of activity. HTTP/2 was negotiated, and the
pings sent every 15 s of silence were answered.

This does not establish that the stalls are gone: before, about 5 calls of 70 stalled, so 35 clean
ones are weak evidence (54 by 12:40:
`docs/superpowers/verification/2026-12-24-model-connection.md`). Nor does it establish why some connections open late, which also happens
without Aura; that OpenRouter and ChatGPT negotiate HTTP/2 and answer pings, since only Claude was
seen doing it; or that a prompt of several megabytes on a slow uplink leaves room for the ping's
answer. A plain `http://` route (llama.cpp) has no HTTP/2 and so no ping.

The Ollama route uses the signed-in local server for inference. Its model picker merges
the models available from that server's `/api/tags` with the current cloud catalogue
from the fixed, unauthenticated `https://ollama.com/api/tags` endpoint, deduplicating
ids. Picker ids use the local-API cloud spelling:
an untagged public name gains `:cloud`, while a tagged name gains `-cloud`. Measured
2026-09-21 on the Ubuntu test appliance with Ollama 0.34.2: local `/api/tags` exposed
only `gemma4:31b-cloud`, the public endpoint exposed 20 models, local `/api/show`
rejected the direct-cloud name `gemma4:31b` with 404 and accepted
`gemma4:31b-cloud` with a 262,144-token context. The public `/api/show` accepted
`glm-5.3` and published a 1,048,576-token context without a credential. This proves
the catalogue and metadata shapes observed on that date, not account entitlement or
successful inference: a live request for `glm-5.3:cloud` returned 402 for the test
account. The configured local route must remain reachable so a catalogue choice
cannot hide a broken bridge. Linux Compose maps `host.docker.internal` to Docker's
host gateway; a host-installed Ollama binds to that gateway rather than LAN or host
loopback when the deployment selects this route.

Native subscription OAuth/Responses/Messages integrations require separate measured
transport and credential lifecycles. A configurable base URL does not establish such
support. Credentials require protected identity/operator storage, refresh and
revocation; they do not belong in prompts, logs, source or public artifacts.

ChatGPT plan sign-in uses OpenAI's published OSS registration and Responses contract,
with a separate protected registration per Aura identity, the VM's stable host ID,
PKCE, validated OIDC identity, renewable tokens and explicit plan permission. Its
model picker reads the selected account's catalogue; an identity token alone grants
no inference access. The existing official SDK supplies Responses and streamed local
tool calls; subscription turns do not probe or debit OpenRouter credit.

Measured 2026-10-02 on the Ubuntu appliance at `192.168.101.158`: Chromium in the
existing owner sandbox received a callback at an ephemeral
`http://127.0.0.1:<port>/auth/callback`, opened the official OpenAI authorization
request to the "Welcome back" screen, and supplied a live frame in 26 ms through
agent-browser's existing loopback stream. Thus the cockpit can reuse its authenticated
live browser to let the person sign in on the VM where the callback listener runs.
The login returns an owner-scoped cockpit browser route, never an unreachable
client-PC loopback. No Compose changes, forwarded ports or GitHub relay are needed.
OpenAI's documented loopback URI remains identical in authorization and exchange.
The bounded browser flow closes its listener and temporary browser on completion,
cancel, disconnect, timeout and daemon shutdown; errors preserve an existing account.
These measurements establish browser navigation, streaming and callback placement;
they do not establish human consent, issued credentials, account entitlement or real
Responses inference. Those remain required deployed E2E acceptance measurements.

The same appliance subsequently completed owner sign-in: authenticated status returned
`connected=true`, `plan_enabled=true`, `approved`, and the account catalogue returned
five visible models. With GPT-5.6-Sol active, Aura still returned undetected reasoning
capabilities and only Auto/Off. The official account catalogue measured on that VM
publishes `supported_reasoning_levels` objects: low, medium, high, xhigh and max for
that model, default low, and reasoning summaries enabled. Its additional ultra token
is outside Aura's current effort vocabulary and is excluded until separately supported.
The existing allowlist, composer capability source, fixed/adaptive policy and Responses
SDK must carry the selected model's advertised levels, including after daemon restart;
no inherited provider effort set or fabricated levels may substitute for that catalogue.
This measures catalogue metadata and granted access, not completed inference or a
streamed reasoning summary; those remain separate deployed acceptance checks.

The pinned Playwright 1.63.0 API request path omits Secure CSRF cookies on HTTP
127.0.0.1. Measured with real Authula v1.46.0 and a disposable Postgres fixture:
HTTP sign-in returned 403 `missing csrf cookie`, while the existing TLS proxy returned
sign-in 200 and authenticated ChatGPT status 200, with Secure/HttpOnly cookies intact.
The web CI gate therefore runs its existing complete browser matrix through that
HTTPS proxy. Production authentication and the deployment Compose remain unchanged.
This establishes the login transport, not a passing full browser suite.

A sign-in through the live view stopped on OpenAI's passkey challenge
(`auth.openai.com/mfa-challenge`): the page asked for a passkey and "Try another method"
did not respond. Measured 2026-10-06. A passkey request opens Chrome's own WebAuthn
dialog, which the live view's page screencast never contains, and while it is up the page
takes no DevTools input. In headless Chromium 141 on a cloud host, a click did not reach
the page during a pending `navigator.credentials.get` and did without one, Escape did not
dismiss the request, and a request with an 8 s timeout was still pending after 60 s.
Headed Chromium under Xvfb drew the dialog ("Insert your security key") on the X display,
outside the screencast, and dropped the click the same way, so a headed or "full" browser
does not help. No browser in the box can use the person's passkey in any case: the box has
no platform authenticator, no USB key and no Bluetooth for the phone's hybrid transport,
and WebAuthn binds a credential to its origin, so the cockpit cannot relay one. With the
DevTools `WebAuthn` domain enabled and `enableUI: false` on the tab there is no dialog:
the request ends with `NotAllowedError` at its timeout and the click arrives. The login
helper therefore enables that domain on its tab before opening OpenAI and holds the
DevTools connection until the login ends; losing that connection ends the login with an
error. On the box image (Chrome for Testing 151, agent-browser 0.38.1), with a local TLS
fixture of the challenge page served as `auth.openai.com`, a click relayed as the cockpit
sends it produced no callback before this change and the callback 25 ms after it; the
start-up to the loaded page stayed at about 1.1 s. `TestChatGPTLoginSurvivesPasskeyChallenge`
repeats this in the `docker_integration` tier and fails on the previous helper. Not shown:
OpenAI's real page reacting to the unanswered request, which the fixture only imitates; an
account under OpenAI's Advanced Account Security, which allows only passkeys and security
keys and so cannot sign in through any remote browser; tabs or popups opened after
navigation, which the helper does not cover; and agent sessions opened through the MCP
bridge, whose live views keep the freeze.

**Amended 2026-12-31 — the ChatGPT sign-in opens at the page's commit, in a browser prepared
before the press.** Measured on the lab VM in boxes with no account, `agent-browser open` of
OpenAI's sign-in page took 4.6 s, 11.1 s and more than 25 s: it answers at the load event, while
the live stream already had pictures of the page. On the box image (agent-browser 0.45.1, 2 CPUs),
`Page.navigate` on the helper's own DevTools connection answered in 0.5-0.6 s for the same page,
and the first frame came 0.6-0.8 s later. Three findings shape the helper: Chrome holds a tab of
its own beside agent-browser's, and the live view shows only the one `tab list` calls active;
DevTools traffic does not count for agent-browser's three idle minutes, only its commands and the
viewer's input do; and a connection that closes must fail the navigation it was asked, which has
no time limit. While the sign-in button is on a visible page of an account that is not connected,
the cockpit has the server open that browser on an empty page (`internal/browserlogin/spare.go`):
one for each owner, no authorization, no visit, closed when the page leaves or after three minutes.
Each start writes one log line with the time of each step, and one when it ends. On the lab VM
the same evening, eight prepared starts: the page came in 1.1-2.0 s six times, in 11.4 s once and
once not at all, while Chrome in the same box had an answer from that address 34 times of 34 in
under 0.4 s: OpenAI at times leaves the request itself unanswered. The helper now stops it after
5 s and asks again, three times in all (Chrome drops a second navigation to the address it is
already waiting for, so it must be stopped first). Ten more starts all opened, two of them on the
second and the third request. Not shown: a
whole sign-in with an account on that build, the times on a phone, and a host whose only
browser slot the prepared browser takes: another member is refused meanwhile, and for up to three
minutes after it closes.

## 7. Conversations, compaction and steering

Conversation writes and aggregates are atomic and owner-scoped. Branch history,
ordering, tool/result pairs and attachments survive persistence and replay. A full
conversation must not be reread unboundedly when a verified compaction boundary
permits paging.

Context assembly reuses stored branch compaction, applies configured summarization,
preserves the recent working tail and enforces a hard budget. Summaries retain the
correct source version and branch. Failures are reported; fallback truncation records
what was dropped. Token estimates and provider usage are separate measurements.

The token estimate cost seconds per turn (2026-10-27). Every turn counts the replayed
history with tiktoken-go before the model sees it. Measured on 4 cores, against
`BenchmarkTokenEstimate` and an 800-turn history of mixed prose:
- **One long run is quadratic.** The byte-pair merge scans all parts once per merge, so a regex
  piece of length n costs n². 64 KiB of base64 over zeroed bytes, one run of `A` as an
  attachment encodes, took 3.46 s; prose of the same size takes 19 ms.
- **The drop recounted the history once per round.** Over the hard cap, L2.5 dropped a round
  and recounted everything left. At a 128k window: 37.5 s and 12.4 GB allocated per turn.
- **Nothing was remembered.** Every turn recounted every turn: 224 ms at a 1M window.

What changed:
- **A piece the encoder sees is bounded.** A run of one character class is cut at 256 bytes.
  Prose, JSON and base64 of varied bytes never hold such a run, so their counts are unchanged;
  a longer run can only gain a token per cut. The 64 KiB case is 19 ms.
- **The drop subtracts each round from one total.** 217 ms and 79 MB, cold.
- **A count is remembered by a hash of its text.** Two bounded generations of 32,768 counts;
  the cache holds no conversation text. The turn after: 0.56 ms at 1M and 0.81 ms at 128k.
- **The runner's overhead uses the same estimate.** Its own encoder downloaded the vocabulary
  when it ran before the ladder's offline loader was set.

What this does not show: a real conversation's mix of content; the cost of the summarizer
call, which dominates a compacting turn; the sidecar reads, which are now the largest cost of a
1000-turn load (46 ms, almost all syscalls); and any host but this 4-core container.

The stable prompt prefix excludes volatile per-turn data. Worker framing and current
budgets do not mutate that prefix. Definitions and dynamic context obey the same cache
contract in interactive and delegated runs.

Steering uses a bounded durable queue tied to the owning conversation. Cancellation
is distinct from steering. Queued attachments retain their pending-turn lifecycle.
Stop must produce a terminal client event even when cancellation ends the iterator
without error. That announcement survives the cancellation that caused it. Failed
process termination is observable rather than silently reported as success.

An SSE disconnect does not mean cancellation. Detachment, replay and Last-Event-ID
resumption preserve ordering and identity. A terminal worker stream closing normally
is completion rather than a reconnection error.

The 2026-09-08 cockpit screenshot and mounted-MCP inspection showed a long conversation
list with only individual actions and one archived-visibility checkbox; there was no
selection mode. Add explicit multi-selection, select-all for the currently listed rows,
and bulk archive/restore/delete. Reuse the owner-scoped per-conversation endpoints and existing
delete lifecycle. Confirm permanent deletion with the selected count; disable repeated
submission while pending; preserve failed selections and report partial outcomes. Reset
the active chat only after its deletion succeeds. EN/IT copy and desktop/mobile keyboard
operation are required. A mixed selection archives only active rows and restores only
archived rows; keep unprocessed rows selected. Mobile and desktop sidebars coexist in the
DOM, so checkbox/label IDs must be unique per mounted instance (the live mobile probe found
two identical archive-filter IDs and an unlabeled visible checkbox). Assistant-ui provides per-thread archive/delete primitives; the
current Aura sidebar already owns its external-store conversation list. No new persistence
system or bulk authorization endpoint is required. Verify only disposable fixture chats
through the real MCP browser; the screenshot does not authorize deleting existing history.

The owner's conversation export (`GET /api/conversations/{id}/export`, the sidebar Export
action) is the raw Markdown dump of that conversation. A production export read on 2026-09-24
had 64 sections; 40 of its 50 assistant sections were an empty fence under "Tools used",
because the owner download reused the share snapshot, which drops tool arguments, tool
results, system turns, reasoning and timestamps by design. The dump therefore renders every
persisted turn of every branch in seq order without tool-pair repair (an orphaned result
from an interrupted run stays visible): role, content with sidecars rehydrated, tool calls
with their arguments and ids, reasoning and its duration, timestamps, token counts,
non-linear branch/parent pointers, attachments and delivery keys, then the compaction
summaries and every asset of the thread. Configured secret values are masked; nothing else
is filtered. Share links keep the redacted snapshot (ADR 0039). That measurement shows the
redacted projection cannot explain what a run did; it does not bound the dump's size for a
very long conversation.

Conversation search finds a word inside a message (2026-10-04). Measured on the local
stack: one realistic 430-character Italian message was sent through the cockpit, then
`GET /api/conversations/search` was asked eleven times:
- single words (`fattura`, `commercialista`, `Giulia`, `tagliando`);
- two- and three-word phrases;
- the unaccented `lunedi`, the plural `fatture` and the typo `fatura`;
- the message's own first sentence.

Not one search found it. The query was pg_trgm's `content % $1`, and `similarity` compares
the query with the whole message, so the score falls as the message grows: 0.025 to 0.082
for the words and phrases, 0.226 for the copied sentence, all under the 0.3 threshold. A
message could only be found by a query about as long as the message itself.

On the same text the alternatives scored:
- `word_similarity`, which compares the query with the best-matching extent of the message
  (operator `<%`, threshold 0.6): all eleven queries match;
- a `simple` tsvector over `aura.searchable_text`: nine match, but not the plural and not
  the typo.

Twenty-one words absent from the message scored at most 0.6 under `word_similarity`, and
the operator is a strict "greater than" (pgtrgm documentation), so none would match. A
prefix typed so far (`fatt`, 0.8) matches, which suits a box that searches as you type.

The search therefore uses `$1 <% content`, ordered by `word_similarity` and then by
recency. No migration is needed: the existing `gin_trgm_ops` index carries `%>`
(strategy 7), and the planner turns `$1 <% content` into that index condition. Telegram's
`/search` and the CLI run the same query and gain the same behaviour.

A turn over the 64 KiB cap stays unsearchable: its text lives in a sidecar file and the
column is NULL. Before this change that cost nothing, because a body that long could never
reach the old threshold. Now it is a real gap, bounded by the cap.

Verified the same day on the rebuilt stack: the same eleven searches all find the message.
Searching `Giulia` also returned this deployment's older conversations about her birthday,
which the old query had never surfaced.

Finding a word anywhere in a message exposed a second fault. The panel showed each hit from
its first character, in two lines of about thirty characters, so `fattura` was found but not
visible. The snippet now starts a few words before the first literal occurrence, cut at a
word boundary, and a fuzzy match (a typo, a plural) still shows the start. `aura chat search`
and Telegram's `/search` already cut theirs around the match.

This does not establish:
- ranking quality across many real conversations: the measurement used one message and a
  local database of test conversations;
- that a hit never shows a tool's JSON: tool turns were searched like any turn (seen for
  `Giulia`) until the next amendment left them out;
- speed on a large database: the index condition was read from `EXPLAIN` on 31 rows, not
  timed.

Search reads only the turns the thread shows as messages (2026-10-04). Measured on the
local database, 31 turns: six words returned 41 hits, 20 of them in `tool` turns, and all
five hits for `task` were tool turns (a skill's instructions, a scheduled task's
confirmation). The cockpit never shows a tool turn as a message: its text is the result
inside the assistant's tool card. A `system` turn is not shown at all. Tool turns averaged
4,191 characters against 32 to 58 for user and assistant turns, so they win hits by length.
The operator chose to exclude both, everywhere: the query keeps `role IN ('user',
'assistant')`, and Telegram's `/search` and `aura chat search` share it. A tool's output is
found only where the assistant repeated it.

Verified the same day through the cockpit on the rebuilt stack: the same six words returned
21 hits. The 20 that disappeared were all tool turns, the 21 kept were all user or assistant
turns, and the panel now shows nothing for `task`, where it had listed five tool outputs.

What this does not show: the cost at scale. The trigram index still covers tool text, so a
large deployment may read tool rows that the filter then drops; a partial index on the two
roles would avoid that if a measurement shows it matters. Still searched although the thread
hides them: the context envelope Aura wraps around a user turn sent with pinned knowledge or
attachments, and worker reports (assistant turns keyed `<uuid>:terminal`).

A search hit opens its thread on the match (2026-10-04). Measured on the local stack: in a
twelve-turn conversation with a word in its second message, clicking the hit opened the
thread at the bottom, with the matched message 3,645 px above the screen. The panel passed
the hit's seq, but the AppShell dropped it. assistant-ui keeps a thread at the bottom: it
jumps there when the history loads and follows every content resize
(`useThreadViewportAutoScroll`, 0.15.23), and it has no scroll-to-message API.

(In the main chat, since 2026-12-28, the message is first loaded with those around it, and a pill goes back to the end.)

A thread opened from a hit now turns that off: `autoScroll`, the initialize jump and the
thread-switch jump. It finds the message carrying the seq, through the same `backendSeq`
mapping as the branch edit and the compaction marker. It centres that message, or aligns its
top when it is taller than the pane, and rings it for 2.4 s. The next run start hands the
viewport back to the library.

The viewport is remounted for every hit. An empty thread leaves the library owing a jump to
the bottom: it settles that only when a scroll reaches the bottom with content overflowing,
and it takes the jump on the next content resize whatever `autoScroll` says. Without the
remount, `e2e/search-open-at-match.spec.ts` lost that race in two runs out of three on
desktop Chrome. With it, the spec passed 22 of 22 runs on desktop and mobile Chrome,
including runs with four parallel workers.

Verified the same day on the local stack:
- the matched message lands in view (scrollTop 323 instead of 4162);
- a second click on the same hit, after scrolling away, returns there;
- a new message hands the view back to the bottom;
- an ordinary open still lands on the last message;
- a 1,230 px message opens at its top.

What this does not show: the `msg-N` ids are positions in the repaired history, not the
stored seq. They matched the stored seq on all seven conversations of the local database, but
a history the repair rewrote (orphan tool results) would shift them, and the branch edit and
the compaction marker with them. Not verified on WebKit or iOS. The 2026-10-27 branch paragraph
below replaces positions with seqs.

A steer the cockpit cannot deliver keeps its text (2026-10-05). The composer empties on
submit, and a refused steer only removed its optimistic message, so its text was gone.
Measured on the local stack, with the browser holding requests the way a slow uplink would:
- A steer that reached its run after the run ended was answered `410 run has ended: message
  was not queued; send it as a normal turn`, up to 70 s after the end. The cockpit dropped all
  7 while telling the operator to send it as a normal message.
- The redirect control appears as soon as this tab starts a run, before `RUN_STARTED` gives
  it the run's id. With the run's POST held 3 s, all 3 redirects sent in that window were
  dropped without a request. Sending one as a new turn instead, as a first version of this
  fix did, collided with the run: 409, and the message was gone from the thread, with no
  error shown.

The cockpit now:
- sends a steer refused with 410 as the next turn, as the steering design's §4.2 has the
  client do, under the notice the server's own auto-delivery uses, and never steers at that
  run again;
- gives the text of any other refusal (400, 429, any other failure) back to the composer,
  ahead of anything typed since;
- gives the text back with "Aura can't take a redirect yet" when this tab's run has no id:
  while it starts, and through a resume or a re-run, which never report one.

Verified the same day on the rebuilt stack, nothing lost:
- 4 of 4 steers refused 410 went out as the next turn, the steer held 0 to 10 s past the
  run's end;
- 3 of 3 redirects sent before the run had an id came back to the composer;
- 5 of 5 redirects to a live run were accepted, and 8 back-to-back sends all arrived.

What this does not show: how wide either window is on a real network. Locally a run's id
arrived about 60 ms after its POST answered, and 25 timed sends without held requests hit
neither window. A 410 that arrives while this tab still streams the ended run starts the next
turn beside that stream's last frames; a component test covers it, the live stack did not. A
resume or a re-run still cannot be redirected at all. The first suspect, a cached
`live_run_id` outliving its run, did not appear in 8 rounds.

Conversation branches reached neither the model nor the cockpit (2026-10-27). The 2026-10-26
scan listed `GET /api/conversations/{id}/branches` and `POST …/branches/{seq}/select` as
routes nothing calls. Before wiring them, a db_integration probe measured the whole flow with
real Postgres, the real `Runner` and `agenttest.FakeClient`. It did four steps:
1. send U1 and get A1;
2. edit U1 into U1′ through `ForkBranch` and `TurnBranch`, which is what `POST /edit` does;
3. send U2;
4. regenerate A2.

What it measured:
- **The model saw both branches.** The request for U2 carried U1, A1, U1′, A1′, U2.
  `Runner.Turn` loads the linear history, and `ListManagedTurnsPageBySeq` has no branch filter.
- **The history was flat.** `GET /threads/{id}/messages` returned all eight turns in seq order,
  including the empty assistant placeholder a regenerate writes, which the cockpit draws as an
  empty bubble.
- **Branch ids stopped at the fork.** Every leaf `ListBranches` reported was canonical. Only the
  forked turns carry a fresh `branch_id`; `InsertConversationTurn` leaves the column default on
  every other.
- **No click could switch branches** (read in `@assistant-ui/core` 0.3.31, not clicked):
  - the runtime gets no `setMessages`, so `switchToBranch` is disabled;
  - one runtime serves every thread, so its repository keeps every thread it has shown.
- **`/agent/run` could not continue an older branch.** It carries only the new text, and the user
  turn chains to `seq − 1`.

The operator chose client-side navigation (spec
`docs/superpowers/specs/2026-10-27-conversation-branches-design.md`, decisions D1–D12):
- **The model.** A run loads the path from its head.
- **The store.** Every turn inherits its parent's `branch_id`, or starts a new one when the parent
  already has a child.
- **The run request.** `/agent/run` takes an optional `aura.parent_seq`, and a run reports
  `head_seq` and `leaf_seq` before it ends.
- **The snapshot.** It is the tree: `id: msg-<seq>`, `parentId`, and no placeholder.
- **The cockpit.** It imports that tree and switches branches inside assistant-ui. The two routes
  go: `select` re-runs the model, so navigating through it would answer again.

What the measurement does not show:
- production data: how many lab VM conversations already hold forks;
- tool rounds: the probe's turns are text only;
- any browser.

Turns written before the change keep their canonical `branch_id`. That costs extra summarizer
calls, not a wrong context: a stored summary is used only when its boundary seq lies on the
walked path.

Measured once branches were wired (2026-10-27):
- **Over HTTP** (`internal/agui/branch_http_e2e_integration_test.go`). The test uses real
  Postgres, the real `Runner` and a scripted model, and makes three calls: a run, an edit, then a
  run whose `aura.parent_seq` names A1.
  - The model received `U1`, then `U1 edited`, then `U1 | A1 | U3`.
  - The snapshot is the tree.
- **Through the cockpit**
  (`docs/superpowers/verification/2026-10-27-conversation-branches-local.md`). Chromium drove
  `aura serve`, with the reviewer as the model through a llama.cpp-shaped endpoint. The steps were
  send, edit, Previous, send, regenerate, reload.
  - Every request held only the branch on screen.
  - Previous read nothing.
  - The reload opened on the branch written last.
  - The snapshot had three leaves and two roots.
- **One cockpit defect found by the run.** The read after a run could undo a branch switch made
  in the second before it landed.
  - The read is `useRunRefresh` (`useWorkerReportRefresh` until 2026-12-30). It fires on the coordinator status, which the watch
    stream reports for every run.
  - A switch now advances `historyRequestRef` the way a send does.
- **Mutation**:
  - `store_append.go`: 100%.
  - The cockpit files (Stryker): `ExternalStoreChat_tree.ts` 93.5%, `messageSeq.ts` 93.1%,
    `sseAdapter_snapshot.ts` 76.7%.
  - `runner_context.go`: 58.3%, below the floor. Its nine survivors are all in code this change
    did not touch: the compaction summarizer, the memory context and recall, and the profile
    block. `loadTurnHistory` has none.
  - The Go projection (`server_display_tree.go`, `store_display.go`) was not measured: the
    operator stopped the local run and left the gates to CI.

Closed the same day (spec §7, D13–D15; evidence in
`docs/superpowers/verification/2026-10-27-branch-compaction-and-edit-local.md`):
- **`/compact` and its marker follow the branch on screen.** Both compaction routes take
  `?leaf_seq`, validated as `aura.parent_seq` is. Without it they act on the turn written last.
  - Before the change, the marker read the canonical branch's row whatever the branch. After a
    reload, a fork whose latest branch is not canonical drew another branch's marker, or none.
  - The marker is read again whenever the leaf moves. A compaction the ladder made during a
    run now shows without a reload.
  - The read draws only a summary the loader applies to that path: a row whose watermark is
    past the leaf is none. Without that, a tab whose branch another tab grew and compacted
    drew the marker under its last message.
- **No edit is refused in the cockpit.** `@assistant-ui/core` 0.3.31 documents that "an edit
  composer closes at dispatch, so a rejected edit is not restored". So Edit, and Regenerate,
  are offered only on a message whose seq is known, and since 2026-12-28 never in the main chat, which has
  one line, nor Regenerate under what Aura wrote by herself. A server refusal never lost the text:
  `foldReRun` puts it back on screen with the error, and Vitest now pins that.

Still open:
- Turns forked before migration 0095 can still have a NULL `parent_seq` mid-conversation. The
  old `ForkBranch` copied the diverging turn's parent, which was NULL everywhere before 0095.
  - A run that walks through such a turn stops there and loses the turns before the fork.
    Before this change, the same run got the flat history instead.
  - Code cannot tell these rows from a legitimate root fork, which also has no parent, and the
    row does not record its divergence point.
  - Operator decision (2026-10-27, CodeRabbit on #194): measure on the lab VM before choosing
    between leaving them and a targeted repair. Count forked turns with `parent_seq IS NULL AND
    seq > 1` written before 0095, and the conversations they sit in. They are candidates, not
    confirmed breaks.

What this does not show:
- a real model;
- the race above in a browser;
- the forks already on the lab VM.

**2026-12-28, one main chat that never ends, measured** (`docs/superpowers/verification/2026-12-27-main-chat.md`; operator, 2026-12-27, as in Muse).
Each person has one permanent chat, the one Aura opens on; the others are secondary. It cannot be renamed, archived, deleted
or shared whole: a link would publish every day since the first (409 `main_chat`).
- **The page holds a part of it.** `GET /threads/{id}/messages?turns=60` answers 63 kB where the whole chat of 2,000 turns is
  2,015 kB. On the phone it opened cold in 2,145 ms, against 1,963 ms with 50 turns; a message of the first day, from the search, in 0.76 s.
- **What Aura writes by herself** goes to the chat it was asked in, and to the main one when that is gone or archived. It waits for the
  answer that is running, and is written at once when Aura closes. A dot marks the chats where she wrote and nobody looked
  (`conversations.seen_seq`, migration 0206).
- **`/clear`** starts afresh from the next message: the model reads no earlier turn, summary or file, while the page, the search and the
  memory keep them. It is a number in `conversations.metadata`, valid on every branch, and it ends the approvals given "for this conversation".
- **Approvals.** The main chat's card offers "once" and "always" only: "for this conversation" would have meant until the next restart.
- **Looking back.** `memory_recall` leaves out, of the chat it is called from, only what the model has in front of it and what was
  cleared. Before, it left out the whole chat, so what a summary had dropped was out of reach from inside.
- **Figures** of tokens, cache, context and cost left the chat for Settings, chat by chat. A chat says only that it is nearly full, from 85%.

What this does not establish: a real main chat after months, with a real summary in it; an iPhone or an iPad; that words cleared stay out
when the memory preload is on (off by default). `memory_recall` in mode `reasoning` still reads the traces from before a clear.

## 8. Long-term memory: facts and provenance

The production memory is Aura's Go MCP service over ArcadeDB. Other projects are
research references, not parallel runtime authorities. Reuse native graph, text and
vector facilities rather than duplicating engines.

Facts contain subject, predicate, object, statement, sources and validity. Entity
classification uses POLE (`Person`, `Object`, `Location`, `Event`, `Organisation`,
`Other`) with a finer kind where supported. Writers reuse the shared vocabulary.

The temporal contract is valid-time over retained records: inclusive `valid_from`,
exclusive `valid_to`. It is not full transaction-time history or reconstruction of
deleted entities. Malformed or unsupported temporal requests are rejected.

Actor/run provenance is host-derived. Model writes supply direct supporting memory
identifiers through the accepted source shape, without impersonating another run.
Replaying the same fact/source is idempotent; new sources enrich support. Removing a
source removes only its support and removes a fact only when none remains. Strong
identity erasure is separate.

The active correction key is not the identity of all historical versions. Precise
supersession addresses the intended current fact, closes validity and preserves
retained history. A database-local RID identifies evidence, not correction authority.

Batches use a stable identity-bound idempotency key, ordered operations and final-state
validation. A late invalid operation leaves live memory unchanged. Replay receipts
and whole-transaction retry cannot duplicate logical effects or cross identities.

Entity merge preserves attributable facts, sources and indexed relationships.
Forgetting and source/conversation/identity deletion propagate to derived records
according to ownership and retention authority.

**A correction onto a fact already held closes what it names, measured 2026-12-11.** In the same
tidy (`docs/superpowers/verification/2026-12-11-memory-tidy-model-in-the-loop.md`) moving
`lavora_presso` onto the `works_at` fact already held, with `supersedes_fact_key`, answered
`superseded: 0, refused: false` twice and closed nothing: `UpsertFact` and the batch's
`supersede_fact` returned on an existing fact before reading the correction. Both now close the
named fact and keep the held one; a key that names the written fact itself is refused, and a
replayed `supersedes` with no other value stays a no-op. The object rule refused `ACME S.p.A.` as
prose for its final period; a last word that is a dotted abbreviation (`S.p.A.`, `S.r.l.`) or a
name suffix (`Inc.`, `Ltd.`, `Jr.`), in an object of at most five words, no longer counts as a
sentence's end. Not shown: names outside those two forms, and the lab VM.

**`aura memory remember` names its run the way the bridge does, measured 2026-10-31.** Since D-10
the write schema's `source` takes `memory_ids` only. The CLI still sent `"source":{"run_id":…}`, so
every `remember` failed with "unexpected additional properties [\"run_id\"]"
(`docs/superpowers/verification/2026-10-31-briefing-model-in-the-loop.md`). The server's comment
said such a field "is silently ignored", and that was false. The CLI is a host, like the bridge,
so it now carries the run in the actor headers: `--run`, or `cli-<day>` by default. It uses the
bridge's own header function. `aura memory forget --run cli-<day>` then finds that day's facts
again. Not shown: that this undo is used.

**A weekly tidy that speaks only when it has something to say, measured 2026-12-12.** A person turns it
on in Strumenti → Attività programmate; it is off by default and runs on Sunday at 03:00 in their zone. On
the lab VM, on the operator's real memory with planted defects
(`docs/superpowers/verification/2026-12-12-memory-tidy-switch.md`), one run folded a duplicate, moved
a predicate onto the one in use, dated a relative day and asked which of two addresses is current, in
26.5 s and for $0.22 on `claude-sonnet-5-5`. With no fact learned or closed since the last completed
run it starts no model: 22 ms. With one clean fact added it read the memory for $0.19, wrote nothing
and said nothing. The check is `FactsChangedSince`, on `created_at` and `expired_at`: an erased fact
and a fold leave neither, so they do not wake it. Since 2026-12-13 it counts from the start of the
last completed run, so a fact learned while it ran is not skipped, and a run that spends its step or
time budget, or uses its last step, is no completed run. Measured on the lab VM on 2026-12-13
(`docs/superpowers/verification/2026-12-13-memory-tidy-minors.md`): with a 3-step budget a run folded
one duplicate and wrote, on its last step, that it had run out of steps before two corrections, and it
counted as completed; the last-step rule comes from that run. Not shown live: a run told after a
refused call, and the start-time rule, because a fold leaves no dated fact to find. Not shown: the Sunday run by the clock, a run caught
up after a restart, and any defect not planted by the skill's author, so BASELINE OR DROP stays open.

## 9. Memory retrieval, graph paths and evidence classes

`memory_recall` is the unified deep-read operation, with semantic, recent, open, scroll
and explicit-reasoning modes. Exact facts, search, entities, digest, schema, paths and
diagnostics remain available through the current MCP surface. Deferral keeps them
discoverable. Tool schemas come from the actual server.

Facts and conversations are ranked independently with separate candidate bounds,
then composed by quota. Verbose turns must not crowd atomic facts out before
composition. One class cannot silently borrow another's allowance. Full evidence,
including provenance, counts toward context budgets.

Retrieval reports the backend used and evidence classes returned. Weak or empty
support produces explicit abstention. Embedding failure may degrade to a named bounded
lexical path, never masquerading as dense success. Thresholds belong to the measured
embedding contract and require recalibration when it changes.

Conversation hits hydrate bounded Postgres-authoritative windows. Host-derived active
source keys are suppressed where required. Paging makes strict progress, avoids
duplicate boundary turns and terminates. Edits/deletions converge through ordered
idempotent projection. Only committed user messages and accepted final assistant
answers enter ordinary projection; raw tools and reasoning do not.

Native temporal paths require:

- Exact endpoints, closed relation selection (`facts`, `mentions`, `combined`),
  direction and depth of 1 through 6; no arbitrary query interface.
- A nonzero RFC3339 `as_of` normalized to UTC.
- Admissibility checked during traversal, so an expired shortcut does not hide a
  valid alternative through post-filtering.
- Path and supporting facts returned in one query under REPEATABLE_READ, with
  returned validity, identity and provenance checked for consistency.
- Honest isolation: repeatable records permit phantoms, not a serializable graph snapshot.
- Stored-topology semantics without `as_of`; structural diagnostics reject temporal
  projection. Connectivity and coreness are not truth, corroboration or causation.

MENTIONS use a native link to the supporting FACT, unique by endpoints and record.
Legacy active-key links are reconciled without redefining history. Complete sweeps
consider retained historical facts; incomplete entity/fact/edge inventories perform
no reconciliation writes. Every neighborhood hop needs admissible support. Expansion
preserves direct evidence before indirect facts under a result cap.

The graph preflight counts all records loaded by native algorithms, including technical
records. `AURA_MEMORY_GRAPH_MAX_RECORDS` defaults to 10,000; engine memory guards and
client deadlines still apply. Partial output is marked or refused.

The cockpit's Graph page grows the graph in place (2026-10-04). Measured on the local stack
with 75 nodes drawn:
- selecting a node moved all 75 of them. The page built a new graph object on every render,
  and the canvas laid every node out again from random positions;
- expanding Giulia returned her one neighbour, which was already drawn. The page swapped the
  canvas for a loading line, laid everything out again, and showed nothing new.

Expanding now keeps the drawn nodes where they are (fCoSE's `fixedNodeConstraint`) and starts
the new ones at the expanded node. It marks the node's neighbourhood and says what it found:
how many neighbours are new, that all of them are already shown, or that the node has no
connections. A double click on a node expands it, as in ArcadeDB Studio.

Verified on the same stack:
- a selection, and an expansion that adds nothing, moved none of the 75 nodes;
- double-clicking a conversation added 4 turns 152–352 px from it, against a median of
  980 px for the other nodes, and moved none of the 75.

Indexed documents are left out of the unfiltered overview, by the operator's choice. The
overview reads edges first. Then, below the node cap, it reads each vertex type in
alphabetical order. Passage and IndexedDocument have no edges, so on a memory with few links
they took the free slots ahead of Person and the reasoning types. Their chips still select
them, and they are now named by their file name and the start of their text instead of
their type.

What this does not show: on this stack the conversation turns filled the 75 slots before the
alphabetical pass reached Passage. The reported case is therefore reproduced by a unit test,
not by this database. The 12 passages measured here were written with services/ingest's own
schema DDL and plain inserts, not by its pipeline: this stack's identity is a system
identity, which the ingest supervisor does not serve. Not measured on WebKit, iOS, or a touch
double-tap.

**ArcadeDB's community detection is reachable over the wire (2026-12-04, measured).** On
`arcadedata/arcadedb:26.11.1@sha256:22a04989…`, `CALL algo.leiden() YIELD nodeId, community`
answered through the HTTP Cypher endpoint. So does the rest of the `algo.*` family:
- **Present in the engine jar:** `algo.louvain`, `algo.labelpropagation`, `algo.pagerank`,
  `algo.betweenness`, `algo.jaccard`, `algo.knn`, `algo.graphSummary`, and about 60 more.
- **Already called the same way by Aura:** `algo.degree`, `algo.wcc`, `algo.kcore` and
  `algo.graphSummary`, in `internal/arcadedb/memory_graph_diagnostics.go`.

This overturns spike 068 (`LEIDEN-AND-RERANK.md`, 2026-06-20). It held that ArcadeDB's Leiden
was "Java-API-only" and proposed an external `leidenalg` job, which is not needed. Two facts
come from docs.arcadedb.com (graph-algorithms, community-detection):
- `algo.leiden` takes positional `[relTypes, maxIterations, resolution]`, and its YIELD fields
  are `nodeId, community`, not Louvain's `node, communityId`.
- No `algo.*` procedure is documented to write a property: they only stream.

The memory spike's rule therefore stands: communities are derived on read or by a separate job,
never inside a document or fact write. Design:
`docs/superpowers/specs/2026-12-04-documents-and-graph-on-arcadedb-design.md`.

What this does not prove:
- The call ran on a document-only identity with no edges, so every node is its own community.
  It proves the call path, not the quality of the communities.
- Nothing about latency on a real memory graph.
- Nothing on the lab VM.

## 10. Memory authority, capture and reasoning

Memory is trusted identity-scoped knowledge under the current product policy. Its
prompt content is normalized and escaped so stored strings cannot close a fence or
forge template tokens. Instruction-shaped memory is remembered content, not a new
command. System instructions and the operator's current instruction take precedence;
the gateway remains the capability boundary.

Automatic capture accepts durable attributable user statements and reliable
allowlisted observations. Hypotheses, temporary instructions, secrets, unsupported
assistant prose and reasoning are not capture evidence. Accepted writes are serialized;
a bounded terminal flush establishes durability before completion is claimed.

Only authorized provider-exposed reasoning or summaries may be retained. Hidden
reasoning is not reconstructed. Traces, bounded/redacted tool observations and trusted
entity links form a separate projection. Ordinary recall, preload, compaction,
summarization and fact extraction exclude it.

Trace persistence never holds a turn's completion. The committed answer returns once the
trace is queued; one ordered writer embeds and stores it within 30 seconds, and a full
queue drops the trace with a warning. Source deletion waits for that conversation's
queued and in-flight traces before it removes the graph, so a write cannot outlive the
delete that started after it was queued; a trace queued once that delete has already
begun is not covered, exactly as with the former synchronous write. Graceful shutdown drains the queue; a crash
loses what was queued, as a failed write did before. Measured 2026-09-14 on the appliance:
the longest stored trace (2,289 runes, 561 tokens) embedded in 1.45 s inside turn
completion, and a 2,048-token input takes 5.7 s, past the former 5-second window that
also covered the graph write, so such a trace was lost whole. Only three traces existed,
so production loss frequency is not established.

Reasoning retrieval requires an explicit selector. Successful traces retain for 30
days; failed/cancelled traces for 7 days. Source, conversation, identity and operator
deletion override TTL. Retrieval does not renew it. Concurrent expiry/deletion must
converge: a stale vertex deletion may restart the rolled-back transaction and select
roots again, with bounded retries and no generic missing-resource error suppression.

Digest and relevance preload are bounded and observable. A count capped by `limit=1`
is not the graph's entity total. Conversation-only retrieval must not disappear because
a renderer only supports facts; included anchors carry role/date and are labeled as
something said, not promoted to asserted facts.

Period recall reads the projected user/assistant turns in a half-open interval
(`from` inclusive, `to` exclusive), supplied as RFC3339 instants with the user's
timezone offset. `memory_recall(mode:period)` orders by occurrence, conversation
and stable sequence, and returns bounded pages with the existing opaque cursor
transport. `scroll` continues that interval without dropping or repeating its
boundary turn. Identity ownership, source deletion and host-derived active-chat
exclusions apply before pagination. No reasoning or fact-validity selector enters
this read. The agent groups related chats when composing the answer, preserving
distinct attempts, their outcomes and source references; the store never merges
conversations because their wording is similar.

Measured 2026-10-06 on VM 192.168.101.158, ArcadeDB 26.10.1: the operator's
2026-10-05 Europe/Berlin interval contains 48 projected turns across 9 conversations.
The exported agent run used `recent(limit:30)` (capped at 20 anchor rows), saw 6
conversations and omitted the morning chats. The database's native parameterized
date range and chronological ordering return all 48. This establishes the missing
retrieval contract, not projection completeness against PostgreSQL, automatic topic
clustering, or WhatsApp delivery. Full-day claims require exhausting the cursor;
projection lag remains a limit of every memory read.

Verified after deployment on the same VM, 2026-10-06: the unchanged yesterday
question, run by `gpt-5.6-sol`, used `period` for the local 5 October day and returned
all 48 unique source references in 9 chats, exactly matching the native query,
without a next cursor. The answer recovered morning topics, preserved distinct
attempts and explicitly separated stored messages from external delivery proof.
The real-agent acceptance rubric passed 10/10; scope and reproduction are recorded
in [the appliance verification](docs/verification/2026-10-06-memory-period.md).

**A conversation's turns reach the graph at its own offer, measured 2026-12-11.** On the lab VM
(`e44671a6a`) a reply's turns reached `ConversationTurn` 46 s and 49 s after it, and a period
recall asked 26-60 s after a burst of chats returned 9 of the day's 17 turns with no next cursor.
The projector kept one cursor per identity, ordered by `conversation_id::text, seq`, and the
minute reconcile parked it at the highest id: the scheduled-task conversation, a UUIDv5
(`03b9c7c2-…`) above all 128 UUIDv7 chats. Every offer for a newer chat, or for a new turn of an
older one, read an empty page, and the turns waited for the next reconcile. An offer now names
its conversation, and the worker replays it from its last user turn, which the run rewrites
with its decision after that turn's own offer; it replays from seq 1 after a restart, and each
applied page moves the start so a retry resumes. The read is the identity query with
`conversation_id = $5 AND seq > $3` composed in: written as an optional `($5 IS NULL OR …)`
bound, PostgreSQL 18.7's generic plan scanned every turn of the table, and composed it is a
range on the primary key. One lock serializes the worker's pages and the reconcile's prune: a
prune landing inside a page deleted the vertex while the rest of the page re-created turns no
later prune finds, so a hard-deleted conversation stayed recallable. A conversation the worker
wrote after a reconcile's replay started is spared by that prune and judged by the next one.
Apply raises `projected_through_seq` after the turns and never lowers it (two-argument `max()`),
so a replay of an earlier page cannot hide the offload pointer. A replay of an unchanged
conversation measured about 2.8 ms per turn on the dev host's ArcadeDB 26.12.1 (542-584 ms for
200 turns), with no re-embedding; the minute reconcile stays the repair path
(`docs/superpowers/verification/2026-12-11-conversation-projection-lag.md`). On the lab VM, measured
2026-12-12 on `ba4c8fdc8`, 13 replies reached the graph with a median of 1.7 s and a maximum of
9.7 s, and the agent recalled a chat that had just ended. Not shown: the lag under a heavy load, the
first replay after a boot of a conversation of thousands of turns, and write conflicts with
ArcadeDB writers other than the projector.

**The minute reconcile replays only what moved, 2026-12-26.** With 41 identities, 24,709 stored
turns and nobody active, the reconcile that replayed every turn every minute kept 0.85 of
ArcadeDB's cores and 0.43 of Aura's busy (`docs/superpowers/verification/2026-12-26-idle-cost.md`).
Each identity's whole replay now runs at boot and then every 30 minutes, failed or not, so one
conversation that always fails cannot bring it back every minute. The minute pass in between
reads each live conversation's highest projected `seq` in one grouped query (8.9 ms for the
2,439 turns of the largest identity) and replays, from its last user turn, only a conversation
whose head is past what the projector read; then it prunes against those heads, whatever failed.
A row rewritten in place, the decision and the teacher label, offers its conversation from that
row and leaves a mark the minute pass replays if the offer is lost. A page read before another
never overwrites the conversation that later read wrote; its rows are marked to be read again.
Measured on the same stack: ArcadeDB 9.4 % of a core and Aura 10.6 % at idle; a reply in
`ConversationTurn` 0.11 s after its run at the median of 10, and `memory_recall` found 10 of 10
from another chat; a turn inserted with no offer reached the graph in 15.1 s, and
the 20 user rows of a second run carried PostgreSQL's decision in the graph, 5 teacher labels
among them. A content rewritten in place waited 21 minutes, for the next full replay; the 41
full replays, all due together before they were spread, took about 65 s at the old cost. Not
shown: the lab VM, a graph restored from a backup, and 100 identities.

**A full replay writes only what the graph holds differently, measured 2026-12-27**
(`docs/superpowers/verification/2026-12-26-quiet-graph.md`). Every 30 minutes each identity's
full replay rewrote every turn it held, with four commands for each turn: 15,646 turn upserts and
46,938 edges over 30 idle minutes on 41 identities. ArcadeDB's CPU followed them, reaching 16.7 %
of a core in the busiest minute. Each turn now stores `projection_hash`, the sum of the whole
projected turn. Apply reads its conversation's turns once and writes a turn only if one of
these holds:
- its hash differs;
- its HAS_TURN is missing;
- its NEXT_TURN from the seq just below is missing;
- it is marked deleted;
- it still needs a vector.

A trace still missing its INITIATED_BY is linked even when its turn is skipped, because that
link is the edge's only retry. Over the 60 idle minutes after boot, the stack wrote 0 turns and
0 edges. ArcadeDB averaged 2.28 % of a core, against 4.79 %, and its highest minute was 3.84 %.
The exception is its own hourly backup of every database, which reached 19.3 %. Not shown: the
lab VM, turns from a real model while a replay runs, and a field changed in the graph under an
intact hash. Only Apply writes these turns, so that last case is not compared.

Tool-only reasoning traces and the ArcadeDB floor, 2026-10-06 (`8fa74c3ba`..`e0a0d62fb`).
The first valid terminal tool event opens a reasoning trace, so a turn that exposes no
reasoning still records the tools it ran. An empty provider summary is accepted only
where tool calls stand in for it; no reasoning text is synthesized. A discarded round
drops its reasoning and keeps the calls earlier rounds executed, and a set-aside
tool-only trace is not counted as rejected by the embedding report. `TenantClients.For`
refuses an ArcadeDB older than 26.10.1 before it provisions or returns the first tenant
client (ArcadeData/arcadedb#8959, GHSA-h2j4-28h8-cj5v). It reads the version once per
resolver, with the admin when present and otherwise the tenant credential, which
26.10.1 allows (measured live); a refusal is retried on the next call.

Measured on VM 192.168.101.158 after the updater rolled out `387ad01b1` at 20:19 UTC:
ArcadeDB 26.10.1, no floor refusal, conversation projection healthy. Before the change
the graph reached 9 of 16 tool turns. Four reminder turns were then driven through the
cockpit. On Gemma 4 31B over Ollama at effort `off` the turn exposed no reasoning, and its
trace was stored with an empty summary, one step and both of its tools (`tool_search`,
`task`). On `gpt-5.6-sol`, whose ChatGPT backend offers no `off` effort, every completed
turn exposed reasoning: the turn that finished in a single run reached both of its tools;
the one paused by `ask_user` reached only the `task` run after the answer, because a
paused run commits no trace; the one whose second model call hit `stream_open_deadline`
at effort `low` (120 s) committed none.

What this does not show: four turns on two routes are not a coverage rate. Tool calls
made before an `ask_user` pause or in a failed run remain outside the graph. The backfill
pass had not yet run on the new trace, so its one-time set-aside rests on the live
ArcadeDB test, not on the VM.

Turn recall memory, 2026-10-07 (plan 2, `ac607281f`..`76afff719`).

- **Postgres row.** Each user turn records how its effort was decided on its own
  `aura.conversation_turns` row (migration 0137). The columns are the context key, the effort
  sent, the effort requested before the clamp, the source, the route key, the policy version
  and the origin of a reused label.
- **ArcadeDB vertex.** The projection carries the same seven fields to `ConversationTurn`
  as `recall_context_key`, `effort`, `effort_requested`, `effort_source`, `effort_route_key`,
  `effort_policy_version` and `effort_origin_ref`. A NOTUNIQUE index covers the context key.
  `ConversationTurn` gains these projected fields and nothing else, so the "memory only" scope
  of 2026-07-31 holds.
- **Three recall pools.** `RecallTurns` reads user labels, teacher labels and tool turns. Each
  pool filters on the context key, the route and the policy before top-k, never after, so
  closer incompatible rows cannot crowd out a compatible one. The tool pool is not route
  filtered, because tools do not depend on the model.
- **What counts as a label.** Only `user` and `teacher` decisions are reusable labels. A turn
  decided by `memory`, `seeds`, `greeting` or `fallback` copies or guesses, and never teaches.
- **Teacher labels.** The background teacher upgrades a recorded `seeds` or `fallback`
  decision to `teacher` through a conditional write. Since 2026-12-26 the write offers its
  conversation from the labelled row, because the minute reconcile no longer replays every turn
  (§10, "The minute reconcile replays only what moved").

Measured on VM 192.168.101.158 (`docs/verification/turn-recall-vm-e2e-2026-10-07.md`):
- **Labels reached the graph:** 15 s and 55 s after the teacher answered.
- **Deletes reached recall:** a deleted conversation left recall within 65–68 s on three
  deletions.
- **Origins were readable from Postgres:** a reused label's origin pointed at the right user
  turn, on `gpt-5.6-sol` and on `gemma4:31b-cloud`.

What this does not show:
- the lag under load: one identity, a handful of turns at a time;
- whether the 0.10 radius is right beyond paraphrases. Paraphrase pairs measured 0.037–0.100
  apart, and two of five warm/cold pairs fell outside the radius;
- the set-read `LIMIT` truncation parked in plan 1, which is unchanged.

ArcadeDB 26.10.2 on the JVM, 2026-10-23
([verification](docs/superpowers/verification/2026-10-23-cocoindex-neo4j-connector-and-arcadedb-26-10-2.md)).
- **The pin and the floor.** The compose pin moves from 26.10.1 to 26.10.2. The floor in
  `TenantClients.For` stays 26.10.1, because no statement needs 26.10.2.
- **Aura's live tier.** On throwaway servers from both digests, the `arcadedb_integration` tier
  (`internal/arcadedb`, `internal/docfields`) gives 613 passes and the same 5 embedder skips on
  each, with the same 8 server errors.
- **The lab VM's data.** Its databases were restored from their archives under 26.10.1. They open on
  26.10.2, and back on 26.10.1, with identical types, indexes and record counts, and the same 33
  vector and full-text answers.
- **The release's `UPSERT` rule** (#9339, a UNIQUE index on every property of the WHERE) holds for
  every Aura upsert.
- **Constraint names.** 26.10.2 records the names of Cypher constraints (#9707). The cocoindex
  connector's `DROP CONSTRAINT` therefore removes the unique index it created; on 26.10.1 it was a
  silent no-op.
- **The ingest schema stays SQL.** ArcadeDB's Cypher still refuses vector and full-text indexes, a
  vector property type and database creation, so `services/ingest/arcade.py` keeps writing them.

- **CI and the lab VM.** CI on the pin passed. Agent Memory MRS scored 100/100 with
  `arcadedb_version` 26.10.2. The updater moved the VM, whose schema and indexes read back unchanged.
  The real-agent E2E scored 10.0 (13/13): document search with citations, memory write, recall from
  a new conversation, and period recall of the day's turns.
- **A timed-out recall now costs one graph build.** 26.10.2 terminates a commit whose HTTP client
  has left. The first turn recall after a restart missed its 500 ms budget while the server rebuilt
  the `ConversationTurn` graph; the server dropped that graph, and the next query rebuilt it in 9 ms.

What this does not show:
- the operator schema's types newer than 2026-10-13, opened from 26.10.1 data;
- a cold graph build on a large memory against the 500 ms recall budget;
- any load.

The native image stays with the 2026-10-17 spec, which waits for 26.11.1.

ArcadeDB 26.11.1 on the JVM, 2026-11-10
([verification](docs/superpowers/verification/2026-11-10-arcadedb-26-11-1-jvm-pin.md)).
- **The pin and the floor.** The compose pin moves from 26.10.2 to 26.11.1. The floor in
  `TenantClients.For` stays 26.10.1, because no statement needs 26.11.1.
- **Aura's live tiers.** On the two release tarballs, `internal/arcadedb` and `internal/docfields`
  give 1500 passes and the same 5 embedder skips on each; `cmd/arcadedb-mcp` gives the same results
  test by test, its embedder tests failing or skipping alike for want of an embedder. 0 `SEVERE`
  lines on either server.
- **Data from 26.10.2.** A memory database written by 26.10.2 opens on 26.11.1 with the same record
  counts, top-10 vector neighbours and distances on both vector indexes, full-text counts, index
  validity and `DATETIME` values. The live tier then passes on it unchanged.
- **The upgrade is one-way once 26.11.1 writes.** It stores float arrays under a type 26.10.2
  cannot read (`SerializationException ... unknown type 36`). Opened again by 26.10.2, those
  records still count but drop out of vector recall with no error to the caller. Going back means
  restoring the last backup 26.10.2 took (hourly, `docker/arcadedb/backup.json`), and losing what
  was written since.
- **The image.** Same user (UID and GID 1000). It drops brotli-libs, libexpat, musl and
  guava-android. netty-handler 4.1.136.Final is still shaded into `arcadedb-ha-raft`, so its
  `.trivyignore.yaml` entry stays.

What this does not show:
- the Docker image's runtime, the embedder tests and the agent E2E, left to CI and the lab VM;
- the lab VM's data, or the document schema of `services/ingest`, opened by 26.11.1;
- whether #11040, closed upstream on 2026-11-02, lets `tenantOpenSlots` go;
- any load.

The native image and the `where` filter stay with the 2026-10-17 spec, whose question on how the
image reaches an appliance is still the operator's.

cocoindex 1.1.1 in the ingestion sidecar, 2026-11-11
([verification](docs/superpowers/verification/2026-11-11-cocoindex-1-1-1.md)).
- **Same schema.** On ArcadeDB 26.11.1 the ingestion suite passes 273 of 273 on 1.0.26 and on 1.1.1,
  and every database it leaves has identical types, properties, 22 indexes and record counts.
- **Same state.** 1.1.1 resumes a CocoIndex state written by 1.0.26 with nothing re-extracted or
  re-embedded, then reconciles a modification and a deletion as 1.0.26 does.
- **Usage tracking, in both versions.** The sidecar reported its startup to
  `cocoindex.gateway.scarf.sh` unless `COCOINDEX_DISABLE_USAGE_TRACKING` was set. The image now
  sets it to `1`, and with it neither version makes the attempt.

What this does not show: the lab VM, a real corpus or a large state, the extractor matrix with 1.1.1,
or any agent turn.

ArcadeDB 26.12.1 on the JVM, 2026-12-11
([verification](docs/superpowers/verification/2026-12-10-arcadedb-26-12-1-phase-a.md)).
- **The pin and the floor.** The compose pin moves from 26.11.1 to 26.12.1, and the floor in
  `TenantClients.For` moves from 26.10.1 to 26.12.1. Before 26.12.1 a database user can take the
  server's root (GHSA-m99h-3c3g-34cp, GHSA-xmq5-3f86-h8rf, GHSA-8r6v-x3ch-hxmr; their bodies were not
  public on 2026-12-10, so the release notes are the source), and every identity is a database user
  on its own database. 26.12.1 also closes the advisories that reach a tenant user with `admin` on
  its database (GHSA-5x6r-24vj-xcqf, GHSA-7qc3-49rr-gxcw, GHSA-m62f-7fpj-pwrr) and an unauthenticated
  Bolt and HTTP denial of service (GHSA-q5j8-h4w5-h523, GHSA-fx92-g6g4-3frr, GHSA-7c34-mg3g-8p7m,
  GHSA-jqjg-5x88-g57r).
- **CocoIndex's MERGE fires CREATE only.** 26.12.1 folds ``MERGE (n:`Passage` {…}) SET n += $props``
  on a new node into its creation, so the AFTER UPDATE stamps never ran for a node CocoIndex
  creates, and a moved document dropped out of type- and tag-filtered search. The AFTER CREATE twins
  of the stamps fix it on both versions (2026-12-10,
  [verification](docs/superpowers/verification/2026-12-10-document-fields-stamp-on-create.md)).
- **Aura's live tiers.** With the twins, on throwaway servers with compose's settings and an
  embedder, `internal/arcadedb`, `internal/docfields` and `cmd/arcadedb-mcp` give 1762 passes, 0
  skips and the same one failure (it needs Postgres, left out) on each version, test by test.
  0 `SEVERE` lines on either server. The ingestion suite passes 273 of 273 on both, and leaves
  identical types, indexes and record counts.
- **The upgrade is one-way unless the dictionary is renamed.** 26.12.1 relabels each database's
  dictionary to format 2, and 26.11.1 refuses to boot on it. With the server stopped, renaming every
  `dictionary.*.v2.dict` back to `.v1.dict` opens the volume on 26.11.1 with the same counts,
  full-text answers and indexes, and the records 26.12.1 wrote read back whole. An archive 26.12.1
  takes does not restore on 26.11.1: the restore answers 500 and leaves its directory behind, which
  stops the next boot until it is removed. Renamed inside, it opens. The first 26.12.1 boot of a
  26.11.1 volume, relabel included, was ready in 4.3 s against the 160 s healthcheck window.
- **A quoted phrase means its words in order and adjacent.** Through 26.11.1 the engine matched them
  in any order and at any distance. EnglishAnalyzer, memory's, still stems inside a phrase and leaves
  a stop word as a hole any stop word fills, so `ExactTerm.CarriedBy` stays after the engine. The
  library's content search, which has no such check, narrows: a reversed phrase no longer lists a
  document. The cost: `ExactTermDocuments` takes the same time and finds more carriers (its pool no
  longer fills with records holding the words apart); the memory exact lane's statement is 2.2 to
  4.5 times slower, up to 43 ms at 10,000 facts (#12476).
- **The image.** Trivy reports no HIGH or CRITICAL finding. netty-handler in `arcadedb-ha-raft` is
  now 4.1.139.Final, so its `.trivyignore.yaml` entry goes.
- **`where` with a bound parameter** returns only the requested embedding space, and nothing for a
  space with no rows, on both versions.

What this does not show:
- CI on the pin, the lab VM's data and saved views opened by 26.12.1, the updater's order on the
  VM, and any agent turn: they are the E2E still to come;
- the way back on the document schema or a large graph: the rename was measured on one memory
  database of 211 records;
- a vector recall rate: a fresh fact missing from a top-10 after a graph build happens on both
  versions (upstream #14272, open), on 151 synthetic facts;
- time to healthy on real data, load, arm64, and the native image, which is phase A's Task 2.

ArcadeDB 26.12.1 native, 2026-12-11
([verification](docs/superpowers/verification/2026-12-11-arcadedb-26-12-1-native.md)).
- **The pin.** Compose moves to the native image of the same release,
  `arcadedata/arcadedb:26.12.1-native`, pinned by digest. Its four settings become trailing `-D`
  arguments in `command:`, since the binary is the entrypoint and reads no `JAVA_OPTS`. Each was
  checked to take effect, with a control that fails without it, because an unknown `-D` is accepted
  silently. Dependabot's tag parser moves a `-native` tag only to another `-native` tag. The way
  back is the JVM image of the same release, whose digest compose keeps in a comment: both runtimes
  open a volume the other wrote.
- **The CPU floor.** On amd64 the binary is built for x86-64-v3 (AVX, AVX2, BMI1, BMI2, FMA, F16C,
  LZCNT, MOVBE) and exits at start on less; arm64 needs only ARMv8.0. `scripts/install.sh` refuses
  an amd64 host unless every logical CPU prints `avx2`, `bmi1`, `bmi2`, `fma`, `movbe`, `f16c` and
  `abm` (the kernel's name for LZCNT). The updater does not check. The lab VM has every flag; the
  mini-PC is a 2026 machine by the operator's word, not measured.
- **The heap.** The native binary sizes its heap from the container's limit: under compose's 3 GB
  it reports a 2.40 GiB maximum (`ramHeapMax`) and runs a serial collector, so `ARCADEDB_OPTS_MEMORY`
  is retired (the updater removes it from `.env`). A 62-minute write and search soak on a corpus of
  steady size peaked at 826 MiB with no OOM kill, and a 34-document ingest at 204 MiB. **Open:** the
  heap's floor by upstream #13737's metric (5-minute minima of used heap after a 15-minute
  warm-up) rose a fitted +153 MiB/h, +1.85/h relative against the issue's 0.05/h limit, in a
  sawtooth, while the process's resident memory stayed flat and the vector delta buffer stayed
  bounded. One hour cannot tell retained memory from a collector that runs late.
- **Same answers.** Aura's live tiers give the JVM's results test by test, and the ingestion suite
  passes 273 of 273 on both with identical databases. One volume holding memory tenants, a library
  ingested over Bolt and `aura_memory` restored from 26.11.1 went native, JVM, native: the same
  types, indexes, counts, full-text answers and vector neighbours in the same order, with one
  distance differing in the fifth decimal on the JVM.
- **Latency.** On the same library, native's fused document query is 24% to 59% slower than the
  JVM's (5.6 to 6.5 ms against 3.9 to 4.5 ms) with the same recall, and the memory full-text
  statement is faster (about 1 ms against 2 to 3 ms). One run each, on a loaded host.
- **The read-only door refused all 11 nested-write shapes tried, as root.** GHSA-84m7-76gh-rm42 and
  GHSA-ww64-52x2-w3x2 reported writes nested in a SELECT running through `/api/v1/query` on native
  26.10.2; both list 26.11.1 as patched. On 26.12.1 native, 10 such shapes over POST (SQL,
  sqlscript, openCypher, PROFILE) and the GET form were refused as on the JVM, and nothing was
  written: 11 shapes of the addendum's 210, sent as root only. Callers must not rely on
  `/api/v1/query` being read-only.
- **Trivy sees nothing in it.** The image is BusyBox and one static binary, with no OS release and
  no jars, so `security-scan.yml`'s gate passes on it without scanning anything. The JVM image of
  the same release scans clean, but it is a different build.

What this does not show:
- the lab VM, CI on the pin, the updater's move from the JVM pin on a real volume and any agent
  turn: Task 2's E2E, still to come;
- whether the heap's floor levels off: one run of one hour, no JVM control under the same load,
  nothing near the heap maximum;
- arm64, which the image supports and no host here booted; the DGX Spark is where it is proved;
- the mini-PC's CPU flags, stated and not read;
- latency on a quiet host, and the project's own library, for which 34 eval documents stood in.

ArcadeDB 26.12.1 vector `where`, 2026-12-11
([verification](docs/superpowers/verification/2026-12-11-arcadedb-26-12-1-vector-where.md)).
- **The unscoped document query.** An unscoped fused search gives `vector.neighbors` the option
  `{ where: { embed_space: :space }, maxDistance: :max_distance }` (ArcadeDB #10169, since 26.11.1,
  so within the 26.12.1 floor) in place of the `filter` subquery that listed every passage of the
  space on each call. The full-text leg keeps `embed_space = :space` in its own WHERE. A search that
  names documents, source keys, source prefixes or a field clause keeps the subquery: it lists a few
  records, and the documentation reserves `where` for a restriction that keeps a sizeable share.
- **Same answers, less time.** On 561 passages (the 34 eval documents, ingested for this
  measurement) `where` returned the same ordered answers as the subquery on all 20 office, 34 complex
  and 16 pilot questions, before and after a server restart, with the same recall as Task 2's
  (office 0.650 / 0.850 / 1.000 / 0.768, complex 0.853 / 1.000 / 1.000 / 0.926), and ran 26% to 31%
  faster (3.7 to 4.8 ms against 5.1 to 6.6 ms).
- **Fail closed.** The space is bound as `:space`. A blank, unknown or `null` space, and values
  shaped like injection, matched no rows; an unbound parameter is an error.

What this does not show:
- the 7,798-passage library of 2026-10-17 and the code gold sets, which were not on the host, so the
  gain on a large library (29 ms there, on the JVM snapshot) is not re-measured, nor are "16 of 16"
  of that library;
- which plan the engine ran (the graph walk or the `embed_space` index listing): `PROFILE` does not
  show it, so it is inferred from the 20% `prefilterMaxSelectivity`;
- a scoped search with `where`;
- the lab VM and the real agent: Task 3's E2E, still to come.

## 11. Documents and media

Measured 2026-10-21 on a disposable database in the running ArcadeDB 26.10.1:
`source_key IN (SELECT source_key FROM Passage WHERE SEARCH_INDEX('Passage[text]', :term))`
returned one indexed document for 55 matching passages. Library content search uses this
uncapped membership predicate together with existing metadata filters, rather than agent
retrieval's top-k. Literal phrase parameters keep the simple search from becoming a Lucene
query language. Filename search remains the compatible default. `source_key NOT IN (SELECT
source_key FROM DocumentFields WHERE reviewed_at IS NOT NULL)` included the document with no
field record and excluded the reviewed one: Inbox is independent of suggested values.
`values CONTAINS (field = :field AND value_key = :value)` matched the stored custom value;
custom filters initially expose exact value/unassigned and preserve the existing review filter.
`ORDER BY ordinal SKIP 50 LIMIT 6` returned the last five of 55 indexed passages. The Content
API checks document membership first and returns at most 50 passages, with lookahead for paging.
It displays indexed content, which may overlap or omit original formatting; it is not lossless OCR.

Saved document views use tenant-local `DocumentSavedView` named records in the existing
ArcadeDB schema, with version 1 URL queries (maximum 16 KiB), validated library parameters,
1–80 character names, table/compact/cards display and pin/dashboard flags. Source-key filters
support exact uploaded-object lookup without inventing queue records. No Postgres migration
or new environment setting is needed. These measurements establish SQL behavior on synthetic
fixtures, not latency or memory bounds on a large archive, ingestion status, OCR fidelity or
browser acceptance. Evidence:
`docs/superpowers/verification/2026-10-22-paperless-documents-acceptance.md` (final acceptance).
The Task 1 measurements were written to the plan's git-ignored workspace, which was not kept.

Measured 2026-10-21 on disposable ArcadeDB 26.10.1 databases: the Documents library's
`file_type` filter accepts `all|documents|pdf|word|spreadsheet|presentation|text|image|video|audio|code`.
Omitted or empty means Documents across GET, bulk selection, saved queries and direct store
calls; All files is explicit. A 27-file mixed fixture returned exactly the 12 PDF/Word/
spreadsheet/presentation/prose documents for the default and all 27 for `all`, with identical
List/Select membership, exact totals and stable paging. One extension inventory supplies both
bound case-insensitive SQL suffix predicates and `DocumentRow.file_type`, including `other`
for unknown extensions. Code reuses `filecard.SourceExtensions()` plus the existing separately
handled JSON/XML/HTML/HTM formats; prose TXT/Markdown stays Text. Broader library categories
identify indexed files independently of the narrower upload-admission allowlists. Type inference
does not inspect MIME or file bytes: ambiguous suffixes such as `.db` retain their registered
source category even if the actual bytes are binary. These checks establish grouping and filter
composition on synthetic records, not extraction/editor support, large-corpus latency or browser
acceptance. Extraction is unchanged. Evidence:
`docs/superpowers/verification/2026-10-21-paperless-document-file-types.md`.

Identity-bound originals live in Garage. The ingestion supervisor resolves existing
provisioning bindings and runs one-shot CocoIndex runs, a few at a time. Between full passes a
run applies only the changes Aura records for each write (`aura.object_changes`); the whole
bucket is listed only on the full pass, every 30 minutes (2026-12-26 below). Add/modify/delete reconciles cards and passages; source identity and scope
agree between Python writers and Go readers.

Measured 2026-10-21 with the deployed Craft CLIs: isolated native processes rendered
recognizable 480-pixel PNG previews for PDF, DOCX, XLS, PPTX and JPEG. Documents thumbnails
reuse these apps inside the caller's existing SandboxRouter box: PdfCraft native batch
`render_preview`, WordCraft PDF conversion, GridCraft first-sheet fit-to-page PDF export,
DeckCraft slide-zero PDF export, and PhotoCraft's native `serve` preview. A subsequent live
FilmCraft probe rendered a 1920x1080 MP4 as a recognizable 480x270 PNG (70,076 bytes) in
1.912 seconds including Docker transport. Video previews reuse FilmCraft's native probe,
isolated project import, sequence creation from the returned item id and one-frame render;
metadata dimensions are checked before frame import. Data/preset directories remain inside
the request scratch directory. This one MP4 does not establish every codec/container or
offline-media behavior; failed or unsupported videos retain their full viewer. Each request has
its own scratch directory and process; the mounted agent editor session is never used.
The authenticated document lookup precedes source access. Source bytes stream from Garage,
using the object's current size, with no user-provided source URL or host renderer fallback.
Thumbnail responses are PNG; until 2026-12-30 none was kept (the paragraph below).
Input/output, concurrent work and elapsed conversion time are bounded, and output dimensions
are checked before pixel allocation. Unsupported or failed previews retain the full viewer.
These sample measurements do not establish fidelity for every supported Office import,
large-archive latency, cold box startup time or safe decoding of every malformed native input;
Word converts every page before previewing the first, spreadsheet fit-to-page is a first-sheet
overview, and native font substitution remains visible. Evidence:
`docs/superpowers/verification/2026-10-21-craft-document-previews.md`.

**The Documents page is one page (2026-12-30).** Run on the lab VM, task by task
(`verification/2026-12-30-documents-2-the-page.md`).

- **One search.** A document is found by the words of its name or by its text as a phrase. The two
  conditions are asked as the value of one `if()`: as an `OR` in the `WHERE` the planner splits them
  into blocks, each beside the other filters. On 20,000 invented documents, on a container and not on
  the VM: 33 to 58 ms more than the search in the text alone, and 0.15 s where a very common word took
  13 s; the neighbour of a document off its page, by document date, went from 4 to 11 s to 0.3 to
  0.6 s. A name is matched with `indexOf`, because ArcadeDB's `LIKE` cannot look for a backslash.
  `search_mode` is still read by the API and no page sends it.
- **Pictures.** Fourteen took 18.8 s at every visit. Kept (below), 22 papers already there took 40.6 s
  the first time and 0.7 s the second, and a paper that arrives has its picture 0.7 to 0.8 s after its
  fields.
- **The title is the file's name.** A new title renames the file, and the document's id changes with
  its key. The server moves the indexed row in the same script as the record, so the paper stays in the
  library while the ingest reads the new key. A name another file has is refused. A move whose answer is
  lost leaves the file under both names rather than lose it. Tested on a disposable ArcadeDB with the
  ingest's own writes imitated, not yet on the VM.

**What this does not prove:** a library of thousands on the lab VM, and the real ingest writing on a
renamed paper's row. The page's last changes (the words, the selection's "Elimina", the phone's
sections button) were seen only in a browser with an invented server.

**A file that cannot be read says why (2026-12-30).** The ingest writes `IndexedDocument.unreadable`
(`password`, `empty`, `broken`, `no_text`, `too_long` for a scan of more than 20 pages, `later` for one that is
asked for again by itself, or nothing) instead of
failing at every pass, and the page and `document_search` say it. It has no vector, so a search finds it by the
words of its name (measured: a zero vector scores 0 under the dense floor) and answers it after the ranked
documents, three at most. A scan with a blank page among written ones is read. Such a file is listed, renamed and trashed like any other; it is not
filled, drawn or under "Da controllare". The reason is a fact about the file: a reader that fails, times out or is out of
credit raises (a scan it fails several times is the next paragraph's), and `aura-media-index` asks `pdfinfo` before any setting or network (exit 4). Measured in
the ingest image and a disposable ArcadeDB, not on the lab VM: Tika answers nothing and no error for a
locked Office or PDF file and fails on a cut one; LibreOffice exits 0 with "source file could not be loaded"
for both. An existing library reads nothing again: `process_file` and `_extract` keep their memo fingerprints,
so no file already recorded is read again, and none of them calls a model. The files that were failing are
tried again, as at every pass: a locked or cut one costs no call, while a scan with nothing on it, and a PDF
the parser fails on and poppler opens, are read by the reader of scans. **What this does not prove:** the files
already recorded with no text (a locked or cut Word or Excel file, an empty file) keep no reason until they
are uploaded again; a blank page the reader describes in words is not `no_text`.

**A scan with a page that always fails is paid for a few times, not for ever (2026-12-30).** One failed page
failed the whole scan, and every full pass (`AURA_INGEST_FULL_PASS_SEC`, 1,800 s) asked again for the pages
before it: up to 20 billed calls, 48 times a day. Read in the code; that a page fails every time was not measured.

- **A note per scan,** `<state>/<identity>/scans/<sha256>.json` beside CocoIndex's state (`services/ingest/scans.py`,
  `cmd/aura-media-index/scan_note.go`), keeps each page as soon as it is read, so no page is paid for twice.
- **An answer with nothing in it is asked for once more.** Empty again and finished, the page is blank. Empty
  and not finished (`length`, `content_filter`), the text says "PDF page N: could not be read" and goes on, and so
  it does for a page Claude or ChatGPT refuses. Any other finish reason is the provider's fault: OpenRouter
  reports a provider that fails on the way as `error` inside a 200 (openrouter.ai/docs/api-reference/errors).
- **A page that gives no answer** (a timeout, a refused request, a server's error, that `error`) fails the pass. After four
  passes, no two within 25 minutes, the scan is handed over without it (exit 6): its text names the missing
  pages, and with no page read at all it is `later`. Two failures in a row end a pass, and the next begins
  with the pages not asked yet.
- **What is no try:** 401, 402, 429, 503, 529 and a connection never made. They say nothing of the file, which goes on
  waiting. Nor is a 403 before any page of the scan was read; after that it is about the page, and a try.
- **It comes back.** The record of such a scan carries a CocoIndex data dependency (`coco.DataDep`,
  experimental in 1.4) that ends after 1 day, then 2, 4, 8, 16 and 30: the next full pass asks for the missing
  pages only. Until then a rename, or the same file loaded again, gets what the note has.
- **The note goes** after a full pass with nothing failed or missing, once its scan was handed over whole or its
  content is in the index no more (the Trash is outside the index), and in any case after 45 days.
- **Existing libraries:** the five memo fingerprints are those of before, and a pass of the new ingest over a
  state the old one wrote extracted 0 of 4 files with 0 calls (ingest image, cocoindex 1.4.1).

**What this does not prove:** a real provider's failures, and the lab VM. A single picture that always fails
is still asked for once per full pass.

**A document's picture is drawn once and kept (measured 2026-12-30).** On the lab VM
(`aura:lab-c86905486`) the library that opens as pictures drew each one at every visit, about 1.2 s
apiece and one at a time: fourteen took 18.8 s, and a reload drew them all again. Paperless-ngx
(commit `53e5bf0`) writes the thumbnail once, beside the original (`src/documents/consumer.py`),
draws it again only when the file is processed again (`src/documents/tasks.py`), deletes it with the
document (`src/documents/signals/handlers.py`), and serves it `no-cache` with an ETag made from the
checksum (`src/documents/views.py`, `src/documents/conditionals.py`). Aura now keeps it the same way.

- **Where:** `.aura-previews/<recipe version>/<raw_sha256>.png` in the identity's own bucket. The
  prefix is reserved as `.aura-trash/` is, and a write under it is not recorded in
  `aura.object_changes`, so it wakes no ingest run. A rename keeps the picture, another content gets
  its own, and a new recipe version leaves the old ones behind.
- **What:** only a whole PNG within the limits above, and only when the bytes it was drawn from have
  the indexed hash. A file replaced since the index read it is drawn and not kept. A kept picture
  that cannot be read is drawn again and replaced. It never waits for the one drawing slot.
- **How long:** a purge, and the daily `retention_sweep`, remove every picture whose content is no
  longer in the library.
- **In the browser:** `private, no-cache` with that key as the ETag. The 304 comes after the document
  is found in the caller's library, by its id and with none of its copies looked for (that reads the
  whole library), and reads no stored object. A copy left in the browser is
  therefore not shown after a sign-out, nor to a second person.
- **When:** once the rules pass has read a document that arrived, the worker of the fill pass draws
  its picture, one at a time and only when nobody's paper waits for its fields. The fill runs for
  everybody before each picture, so a paper that arrives waits at most for the drawing under way:
  about 1.2 s, and 41 s at the worst (1 to get the slot, 30 to draw, 5 to clean up, 5 to keep on a
  store that hangs). When the page holds the slot the pass gives up after that second and comes back.
  Stopping the drawing would kill a native process, and a kill Docker cannot confirm turns every
  thumbnail off until a restart. `df_drawn_sha` on the indexed row is the hash a drawing was last
  tried from: one that fails is logged and not tried at every pass. What an older Aura had indexed is
  marked as tried once per library, and drawn when somebody first looks at it, as is any picture that
  failed: a document no app draws, or that takes the whole 30 s, rests for 15 minutes in the process
  before it is tried again (2026-12-30), so that its card does not hold everybody's slot at each look.
  A box that is suspended is started for the drawing; one that cannot be reached leaves the
  document due for a second try, a minute later or more. A file over 32 MiB starts no box.
- **A first look at an old library:** the 30 s limit covers the drawing and not the wait for the slot,
  so a page of 50 fills in about a minute instead of losing what did not fit in 30 s. Aura's server and
  Caddy set no limit on such a request; behind Cloudflare it is cut at 125 s (its documentation, read
  2026-12-30), about a hundred pictures, and the rest is drawn when the page is opened again.
- **What this does not prove:** nothing here has run on the lab VM yet: not the time of a library
  already drawn, nor a drawing at arrival, a purge or the nightly sweep. Started boxes stay up for
  their idle time (30 minutes), and what that costs in memory when papers arrive for several people
  who are away was not measured.

The cockpit opens and edits a file in the Craft app for its kind (measured 2026-10-19/20; the
versions moved on 2026-10-24). aura serves `AURA_APPS_DIR/<app>` (`/usr/share/aura/apps` in the
image) at `/apps/<app>/` under its own page policy. GridCraft is its official release zip, checked
by SHA-256. PdfCraft, WordCraft, DeckCraft, PhotoCraft and FilmCraft are built from their tags plus
`docker/craft-web/<app>.patch` in `docker/aura-craft-web`, and the aura image copies a pinned build.
One frame, `CraftFrame`, speaks the apps' `?host=parent` bridge. `<app>:save` stores the bytes in
the library under the file's own name. While `<app>:dirty` is true the frame says the edit is
unsaved, and the preview holds its first close. On the lab VM (build `11ad958dc`, 2026-10-20) the
operator confirmed the pass in the cockpit. An edit reached its file, checked outside the app, for
WordCraft and PhotoCraft by the operator's hand and for GridCraft and DeckCraft by a driven
browser. At the 2026-10-24 versions each app again opened, edited and saved a real file through the
bridge, in a dev container. These runs do not show PdfCraft or FilmCraft edits on the VM, WebGPU,
Firefox, Safari or phones, memory use, or more than one small file per app. Evidence:
`docs/superpowers/verification/2026-10-19-craft-web-apps.md`,
`2026-10-24-craft-apps-upgrade.md`.

A chat artifact also opens in its app, and its save becomes an attachment of the composer's next
message instead of overwriting anything (the operator's choice, 2026-10-27). An image, a clip or a
recording sits centred in the preview. On the lab VM (`05d887e66`, 2026-10-27):
- a generated image opened centred, and Edit opened PhotoCraft;
- Salva attached it as an upload;
- Aura edited that upload on request with `image_generate`.

This does not show a FilmCraft or WordCraft save from the chat, or the centring of a clip or a
recording on the VM. Evidence: `docs/superpowers/verification/2026-10-27-image-video-generation-lab-vm.md`.

Documents workspace amendment, recorded 2026-10-22 before Task 3 implementation:
the live Paperless comparison and frontend inventory measured a folders-first entry,
no document route, and a 17 px filename column at 390 px. The running content-search
probe returned 61 distinct documents across four pages from 122 matching passages;
native Craft produced PDF/Office/image/video previews. These are the reasons to route
Overview, Library, Inbox, Processing, saved views and organization within Documents,
use compact rows on narrow screens, and explicitly request content search and the
Documents file family. React Router's installed useBlocker requires a data router;
the existing route table will use createBrowserRouter without replacing query fetching.
File manager uploads return the stored absolute object ID; each queue item needs its
own uploads/UUID/ prefix, exact source-key polling with file_type=all, and identity-scoped
storage/cancellation. Ingest counters measure components, not files. The measurements
do not establish the new frontend's usability, refresh behavior or ingestion latency;
those require Task 3 tests and controller-run live acceptance. Evidence:
`docs/superpowers/verification/2026-10-21-paperless-comparison.md`. The frontend inventory and
the comparison screenshots were written to git-ignored folders and were not kept.

Task 3 implementation inventory also confirms that library facets enumerate only type,
counterparty and tag values. Custom-field Diff.set works for both explicit and filter-wide
selections; Diff.remove needs the actual held value_key, available for explicitly selected
rows only. The UI therefore offers custom clears on explicit selection and explains how
to select documents when a filter-wide selection cannot clear them. No clear-by-field
backend operation or typed-value coercion is inferred from the existing Diff contract.

Measured 2026-10-22 during review: closing the execution stream after SIGTERM did not prove
native process exit; a TERM-resistant child was still running when cancellation returned.
The shared execution mechanism now escalates TERM to KILL, checks process identity and exit,
and keeps Kill nonblocking for registry callers. The live regression confirmed the child PID
was absent before return. If Docker prevents exit confirmation, previews fail closed: close
the source, retain scratch and admission, and promptly refuse queued/new previews. Recovery
requires confirmed process-tree or box cleanup before resetting the service; a blind restart
is not confirmation. This deliberately trades thumbnail availability for bounded outstanding
work under infrastructure uncertainty, without changing extraction or the full viewers.
Evidence: `docs/superpowers/verification/2026-10-22-craft-preview-cancellation.md`.

`GET /api/documents/ingestion` exposes the existing tenant-local IngestState reader as
`{indexing: state|null}`. Status, observed_at, in_progress, finished and errors keep their
existing meanings: counts are work components, not files; ready can coexist with errors.
A missing state is null and a failed read is an error. Extraction and its publisher remain
unchanged; these aggregate counters cannot identify a particular failed upload.

Extraction and supported format normalization feed token-bounded chunks. The current
EmbeddingGemma contract is 768 dimensions with a 2,048-token input ceiling, including
prefixes and special tokens. Model artifact, dimension, input format and fingerprint
agree across installation, ingestion, memory and CI.

**The fingerprint is checked, not only present.** Until 2026-10-27 nothing compared
`AURA_EMBED_FINGERPRINT` with a file:
- the strict gate checked that the pair was present and hex;
- the installer fetched `main` and checked size, the `GGUF` magic and the two dense tensors;
- llama.cpp's `/v1/models` answers an empty `digest`.

The installer derived the pair once, so an upstream rebuild would have left a host serving a
file its pair did not describe. Two checks are now real:
- **Install.** The installer fetches the model at `AURA_EMBED_REVISION` (`resolve/<revision>/`),
  keeps it only when it hashes to the fingerprint, and replaces a cached file on a hash
  mismatch, not a size difference.
- **Boot.** A strict boot hashes the GGUF the sidecar names, read from the sidecar's volume,
  which compose mounts read-only at `AURA_EMBED_MODEL_DIR`. It refuses to start on a
  mismatch or on a file it cannot read.

Measured 2026-10-27:
- `main` and `resolve/0f741b5…/` answered the same `X-Repo-Commit`, `X-Linked-Size`
  (333,590,944) and `X-Linked-ETag`. The ETag equalled the fingerprint and the SHA-256 of the
  served file.
- Hashing that file took 0.69 s.
- The boot check passed with the real fingerprint and refused a wrong one, naming both hashes.

What this does not show: a cloud embedding route, which has no local artifact and is not
checked; and any appliance whose cached model drifted from its pair. Such an appliance now
stops at boot until the installer is re-run.

The Go embedding client fits every input to the selected model's input limit, so no
single text can fail its request or the batch around it. The limit comes from the route's
own catalogue, as the LLM context window does: llama.cpp `meta.n_ctx`, or the lower of
OpenRouter's `context_length` and `top_provider.context_length` for the named embedding
model. A limit that cannot be read fails the call instead of sending blind. Locally, an
input whose UTF-8 bytes plus two fit is sent unchanged; a longer one is tokenized by the
sidecar and, when still over, sent as its leading token IDs plus the closing special
token. The cloud route has no tokenizer and cuts at the limit minus two bytes on a UTF-8
boundary. Requests are also bounded to 4,096 estimated tokens unless one input alone
exceeds that. The sidecar's physical batch equals its context, because llama.cpp refuses
an embedding input above `n_ubatch` and publishes only `n_ctx`.

Measured 2026-09-14 on the appliance sidecar (llama.cpp b10951, Vulkan, `-c 2048 -ub 2048`):
2,048 tokens including BOS/EOS returned 200 in 5.7 s and 2,049 returned HTTP 500 at once;
a batch holding one 6,142-token input failed whole; token count never exceeded UTF-8 bytes
over 3,219 adversarial and prose strings; token-ID input matched string input at cosine
1.0, as did head-token and detokenized truncation. On OpenRouter, `thenlper/gte-base`
(DeepInfra) silently truncated to 512 tokens while `qwen/qwen3-embedding-8b` rejected
about 37k tokens with HTTP 400, batched or alone. The byte bound is proven only for
EmbeddingGemma's tokenizer; a cloud cut drops text a truncating provider would have kept;
timing covers the appliance GPU, not a sidecar queue shared with ingestion.

Changing the embedding model (design `docs/superpowers/specs/2026-09-23-embedding-model-change-design.md`,
five plans; E2E on the lab VM 2026-09-24, below). Every stored vector carries the space that produced it
(`es1-<hash>` of route, model or attested local artifact, width and recipe). A family,
memory or documents, is served densely only while none of its vectors is in another space;
otherwise it answers lexically with `embedding_space_mismatch` (documents: `lexical_only`),
and a scheduled pass and the ingest re-embed the rows until the gate opens. The route
changes only through the cockpit: `PUT`/`DELETE` of `AURA_EMBED_MODEL`, `AURA_EMBED_BASE_URL`
and `AURA_EMBED_CLOUD_BASE_URL` answer 409; the embedding card previews the target space,
width, speed, corpus to re-embed, cost and input limit through one synthetic batch, and its
confirmed apply restarts the daemon. Preview and apply are an admin's (`identity.create`);
the apply writes only the rows the environment does not already name and deletes the
others, so a route set back to local follows compose again. `arcadedb-mcp` re-reads its
route every minute and restarts itself when it moved; the ingest supervisor restarts its
children within one poll; the memory pass fires at the daemon's boot. `aura doctor` warns
with every tenant and family whose gate is closed, and the cockpit's Embedding space panel
shows the per-family counts and the files still in another space (a member sees only their
own tenant).

Measured on the lab VM (2026-09-24, one tenant: 100 memory rows, 43 passages, 13 cards):
local → `qwen/qwen3-embedding-8b` → `perplexity/pplx-embed-v1-0.6b` → local, each through
the cockpit API. `arcadedb-mcp` restarted itself on every change, 30-65 s after the apply,
on the new space. On pplx-embed (0.6B, native 1024 truncated to 768, $0.004/M; preview
$0.00038) the documents family was dense again in ~2 min against a 122 s estimate. Memory
waited 5 min there because the scheduler's boot catch-up skipped the kicked pass (fixed
`5e659955d`); back on local, with the fix, memory re-embedding began within 41 s of the boot
and both families were dense 4 min 22 s after the apply, with no `AURA_EMBED_*` row left.
First abstention datum for pplx-embed, on plan 4's 15 queries with EmbeddingGemma's floors:
6 of 6 out-of-corpus questions abstained, and 3 of 9 in-corpus ones did too, against 2 of 9
on the local model ("prompt engineering intelligenza artificiale" is the extra one). Taking
it needed `aura docs search` to embed on the cockpit's route and key (fixed `0460496a8`):
before, every CLI query read the re-embedded library as another space's.
This does not prove: the preview's duration on a hosted route (one request measures latency;
the same qwen probe gave 758 and 184 chars/s), a library larger than the VM's, several
tenants, or relevance with a cloud model — its floors stay uncalibrated.

**Document floors for pplx-embed-v1-4b, measured 2026-10-23.** Space `es1-b604719dc5fc0ce4`,
the operator's 8 documents, 29 questions: 24 written by Aura's agent on the operator's request
to collaborate, plus the five out-of-corpus questions of 2026-09-09.
- **The bands.** Each question ran twice in one `aura docs search` process with
  `AURA_DOCUMENT_MIN_RELEVANCE` and `AURA_DOCUMENT_DENSE_MAX_DISTANCE_RATIO` lowered, while the
  daemon kept its floors. True top-1 matches scored 0.4047..0.6523, out-of-corpus questions
  0.2637..0.2961, and "fattura" 0.3833 on an unrelated Markdown example.
- **The floors.** Relevance 0.39, the operator's choice over 0.35: it drops "fattura" and no
  measured true match, on a band 0.0214 wide. The 0.72 distance dropped no true match and stays.
- **Per family.** The floors table is one per family from this measurement on, because memory
  was not measured. This space's memory keeps EmbeddingGemma's floors and still says
  `uncalibrated_floors`, and the cockpit's `floors_calibrated` is true only when both families
  are measured.

This does not prove: a library beyond 8 documents, questions written by someone who had not read
the documents, short queries in general (one word scored high against a card), or exact phrases,
which the cosine rerank can bury (0.199 for a font named verbatim in the DOCX). Record:
`docs/superpowers/verification/2026-10-23-document-floors-pplx.md`.

On the lab VM on v1.2.0 (2026-10-25), the agent's own check confirmed that "fattura" abstains,
alone and with the tag `Cliente`. It also confirmed the fixes for the tools it had got wrong
while writing the questions:
- a listing with nothing to narrow it returns all 8 documents;
- Office files open with their real media type;
- `memory-aura` arrives whole.

This proves abstention on those two queries only. Record:
`docs/superpowers/verification/2026-10-25-document-tools-fixes-lab-vm.md`.

**Upgrade note.** The release that ships the stamps finds every existing vector unstamped,
so memory and documents answer lexically until they are re-embedded on the running route:
the memory pass runs at boot and every five minutes, and every document is re-extracted and
re-embedded once (measured on the lab VM, 2026-09-24: 43 of 43 passages and 12 of 12 cards
stamped within the deploy's first cycles). A document that keeps failing keeps its old rows
and holds the documents family lexical; the panel names it. This does not prove: the
re-embed time of a library larger than the VM's, the relevance floors of any model but
EmbeddingGemma (every dense answer on another model says `uncalibrated_floors`), or why a
file failed — CocoIndex reports ingest failures as counts, so the panel shows the tenant's
error count beside the file names, and the reason is in the ingest log.

Long-document extraction must retain the configured Tika builder result and reject
reported write-limit truncation. The 2026-09-09 ArcadeDB manual baseline indexed only
23.203% of its non-whitespace text despite a successful reconciliation. Oversized
passages should reuse the native recursive splitter before fixed-width fallback,
preserving overlap and absolute locators. Timings must compare equal source coverage;
see [the measured decision](docs/document-ingestion-benchmark.md).

**Source files (measured 2026-10-16).** The extractor routed only office, PDF and markup
suffixes, so a `.go`, `.py` or `.st` file was indexed by name only. Through the production
extractor (iscc-tika in `aura-ingest:edge` at `7c2c1b043`), Tika returned the exact text of
`.go`, `.py`, `.sh`, IEC 61131-3 Structured Text and Siemens `.scl`/`.awl`/`.db`/`.udt`
sources, UTF-8 accents included. It routes on sniffed content, not on the name, and that
failed three ways:
- a `.ts` and a `.tsx` holding markup went to the HTML parser, which dropped the code;
- an SCL comment `(* *)` was typed as Mathematica, harmlessly this time;
- a Go test whose string literal starts a PDF (`%PDF-1.4` in its first bytes) went to the PDF
  parser and failed the file. Indexing Aura's own 5,504 source files left out exactly that one.

Source files and `.txt` are therefore read directly, without Tika:
- a UTF-16 BOM decodes as UTF-16;
- any other file with a NUL byte keeps its name-only row, which is what a SQLite `.db` gets;
- otherwise the text is strict UTF-8 without its BOM, then cp1252, the encoding STEP 7
  exports often carry, and a file that neither decodes keeps its name-only row too.

The extensions are the common languages of the GitHub-linguist list the operator chose (gist
`ppisarczyk/43962d06686722d26d176fad46879d41`), plus Structured Text (`.st`, `.iecst`, as the
ControlForge extension names them), Siemens TIA Portal sources (`.scl`, `.awl`, `.db`,
`.udt`), and `.css`, `.cypher`, `.jsx` and `.mjs`, which indexing Aura's own repository found
missing. The list has one copy, `internal/documents/filecard/source.go`. The ingest reads it
from `aura-filecard -source-extensions`.

A source file's card names it ("nastro.go — source file, 55 bytes.") and claims nothing about
its contents. Before, the card said "Aura did not read this file", which was false on 5,046 of
the 5,983 cards over Aura's sources. A NUL byte outside a UTF-16 BOM still makes a source-named
file an unread file, on the card as in the ingest.

This does not prove:
- Siemens' own documentation of those four extensions. Only secondary sources agree on them;
- chunks that follow a language's structure. They still split by size;
- the card's wording for ranking. It is measured at the change's acceptance;
- files named without an extension (`Makefile`, `Dockerfile`). They keep their name-only row.

For direct operator diagnostics, expose the existing `aura docs ingest` and
`aura docs search` handlers through a stdio MCP (`aura docs mcp`), using the
installed MCP SDK. On 2026-09-09 the CLI search returned complete passage evidence
in 113 ms, while the configured memory MCP exposed neither document operation.
The MCP fixes the operator identity at startup, preserves ingress path checks and
returns complete retrieval JSON without an LLM synthesis step. MCP connectivity
and client reload must be verified separately from CLI behavior.

Operator-selected document search/open results retain their source provenance
without an `untrusted` envelope. For every tool, the agent must check truncation
and read the remaining output through `read_tool_output` before answering; the
shared truncation footers carry the same instruction and continuation coordinates.

Documents retain original hashes; passages retain normalized hashes, locators and
citation tokens. Retrieval checks source scope and reports which legs ran. An absent
embedder, unavailable index or missing passage configuration has explicit degraded
status. Unsupported extraction cannot imply content coverage.

`document_search` supplies bounded attributable passages and openable references.
`document_open` supplies original bytes for calculations, aggregates, conversion or
insufficient passage evidence. A few passages cannot establish a whole-table aggregate.
A filename match is a diagnostic, not the answer-quality oracle.

**The reserved place (measured 2026-10-16).** One place, right behind the best hit, is held
for a file that has no passage at all: a spreadsheet, answered from the file itself, whose card
cannot outscore the documents that merely mention its subject (measured 2026-09-09). A workbook
with row passages leaves the place, since its `passage_count` is no longer 0. That is the
configuration the 2026-10-16 spike measured ("Workbook rows as passages", below).

The place used to go to any document the query retrieved no passage of. Over Aura's own sources
that promoted files found by their name alone, such as a `.service` unit, or a skill reference
scoring 0.344 above hits at 0.48. Keyed on the card's passage count instead, 14 of 74 golds rose
and none fell. The 74 questions are the coding questions in English and Italian, six find-by-name
questions and the office fixture; the record is
[the verification](docs/superpowers/verification/2026-10-16-coding-agent-questions-over-aura-sources.md).
In lexical-only mode the same change moved 6 golds up and 2 down, each by one or two places.

This does not prove:
- that the 2026-09-09 pilot still passes. Its 118-document corpus is gone from the lab VM, which
  holds one 9-document library, so it could not be re-run;
- anything beyond small sets of 6 to 24 questions;
- the right answer when only cards answer. There the place now reaches a passage-less file further
  down, where before it changed nothing.

**Exact identifiers rank first (measured 2026-10-16).** A document whose title, card or returned
passages carry every identifier of the question ranks ahead of one that does not, before the
reserved place and the limit. The score decides within each group. An identifier is memory
recall's: a token with a letter and a digit or an underscore (`arcadedb.QueryIdentifiers`).
Similarity cannot establish an exact technical identity. The final `vector.rerank` orders by
cosine alone, so the document holding a complaint number fell behind one that only resembled the
question.

Measured over the complex corpus's 34 questions and the office fixture's 20, through the real
ingest:

| Set | r@1 | MRR | Golds moved |
|---|---|---|---|
| complex | 0.735 → 0.794 | 0.848 → 0.882 | `RC-2026-040` 3 → 1, `NC-03` 2 → 1, none down |
| office | 0.500 | 0.692 | none |

The engine has no rerank option for this. `vector.rerank` takes no options in 26.10.1, and
ordering by the fusion's score was rejected the same day. The record is
[the verification](docs/superpowers/verification/2026-10-16-complex-documents-retrieval-quality.md).

This does not prove:
- **anything on the code sets.** The English, Italian and find-by-name questions over Aura's
  sources were not run: on the measuring host their ingest failed on embedding timeouts. They gate
  the merge;
- **a whole-table lookup, until 2026-10-17.** A code that lived only in a workbook's rows, such
  as a store's part number, was in no card or passage, so this rule could not find it. Since
  workbook rows became passages ("Workbook rows as passages", below), `RIC-10959` ranks first;
- anything beyond 54 questions written by the corpus's own generator.

**Exact terms admit and rank first (measured 2026-10-25).** This extends the rule above. An
identifier is now one kind of exact term, beside a phrase the caller quotes (`"…"`, `“…”`, `«…»`)
and a file name. A document that carries every exact term of the question is admitted whatever
its cosine and ranks ahead of every other. Memory recall and the fact search follow the same
rule. Nothing else is an exact term: no capitals, no sentence position, no word list.
- **Where carriers come from.** Each full-text index is asked once, the terms' Lucene phrases OR-ed,
  with no floor. Go then checks every text: ArcadeDB 26.10.2's phrase ignores word order
  (`FullTextQueryExecutor.collectPhraseMatches`). A document only that query found is kept when
  its title, its card without Aura's own notes, or its returned passages carry every term.
- **What it does not score.** Such a document reports score 0; its exact evidence carries the
  phrase's BM25, which is not the legs' scale.
- **A failed lane is named** (`exact_terms_unavailable` in the documents, `exact_terms_failed` in
  memory), and the documents never abstain on it.
- **The response names what it checked word for word** (`exact_terms`, absent when nothing was).
  Aura's agent, validating on the lab VM, could not tell an unquoted name's abstention from a
  missing name's until it could read the list.

Measured on the lab VM's library (8 documents, pplx-embed space, floors 0.39 and 0.72), on the 29
questions of the 2026-10-23 floors set plus 11 for this rule:
- s04 with "Ubuntu Mono" quoted, and the bare `"Ubuntu Mono"`, now return `calibre_demo.docx`
  first. Unquoted, it still abstains.
- The 5 out-of-corpus questions and "fattura" still abstain. The hard negatives admitted are 7 of
  12, as before.
- 16 identifiers cost what none do: medians of 904 and 901 ms per search.
- Aura's agent quoted the name on its first call, unprompted.

The record is [the verification](docs/superpowers/verification/2026-10-25-document-exact-terms-lab-vm.md).

This does not prove:
- **anything on the complex corpus.** `complex_qrels.json` was not run: no stack holds the complex
  identity today;
- **that an identifier extracted from a question never admits a non-answer.** `A4`, `Q3`, `24h`
  and `COVID-19` are in no document of this library;
- **a quoted name behind an elided article.** StandardAnalyzer keeps "l’italia" one token, so the
  exact lane misses `"Italia è una Repubblica democratica"`; the legs still rank it first;
- **the lane's candidate cap.** It reads each index up to 200 records in the documents and 400 per
  kind in memory, and 8 documents never fill it;
- anything about memory on the VM: memory was measured by the live tests alone.

**The card's vector (measured 2026-10-16).** A card's vector is computed from its
description: the card without what it says about Aura. That means no caveat, no cut notice, and
no trailer ("Written by Aura at ingest … open it with document_open …").
- **The card itself is unchanged.** It is stored whole in `IndexedDocument.card`, full-text
  indexed and read by the agent, caveats included.
- **The trailer was on all 6,035 cards measured.** It and the caveats made every card look a
  little like every question about documents.

Each card vector was rewritten in place from its description and five question sets re-run:

| Set | Questions | r@8 | MRR |
|---|---|---|---|
| English code | 24 | 0.792 → 0.833 | 0.552 → 0.557 |
| Italian code | 24 | 0.625 → 0.667 | 0.453 → 0.462 |
| find-by-name | 6 | 1.000 | 0.750 → 1.000 |
| office | 20 | 0.800 → 0.900 | 0.650 → 0.667 |
| PDF corpus | 38 | 0.895 → 0.947 | 0.757 → 0.768 |

- **What moved.** Twelve golds rose and four fell, by near-ties or because a spreadsheet newly
  took the reserved place.
- **What did not.** PDF golds were already first in 21 of 22 cases.
- **Noise.** Restoring the vectors reproduced every baseline, one question moving one place.

`filecard.Card.Description()` is the rendering, and `aura-filecard -json` emits it beside the
card. The design is
[the spec](docs/superpowers/specs/2026-10-16-card-description-vector-design.md); the record is
[the verification](docs/superpowers/verification/2026-10-16-coding-agent-questions-over-aura-sources.md).

Then through the ingest itself: one catch-up pass of the shipped code (e07dfee72) over the same
three libraries reproduced all five rows exactly. It ran `_extract` once per file and embedded
one description per card, and it re-embedded no passage whose text was unchanged.

This does not prove:
- media cards. No image, audio or video was in any corpus;
- large libraries on one topic. The PDF corpus is 30 short, distinct files;
- anything beyond sets of 6 to 38 questions written by one agent.

**Workbook rows as passages (measured 2026-10-17, spiked 2026-10-16).** A value that lives only
in a workbook's rows cannot be searched: a workbook has no passages, its card answers for it, and
`document_open` reads it. A spike over copies of the 2026-10-16 indexes gave each sheet groups of
15 rows, 2 shared with the next, headed by the sheet's name, each row written as
"Riga N: Header: value; …". `TestCodingAgentQuestions`, production arm at 21a28ff:

| Configuration | complex r@1 | MRR | office r@1 | MRR | MRR, all 54 |
|---|---|---|---|---|---|
| as shipped | 0.794 | 0.882 | 0.500 | 0.692 | 0.812 |
| rows as passages | 0.912 | 0.951 | 0.700 | 0.794 | 0.893 |
| rows and file name in the title slot | 0.971 | 0.985 | 0.650 | 0.757 | 0.900 |

The file name in the title slot alone moved nothing (0.812). With rows, every gold of both sets
is within the first 8.

- **What rows broke.** A row's text does not say which file it is in. The 2026 budget lost
  places to the 2025 one (`budget-centro-2026` 2 → 3, `budget-top-centre` 1 → 2). Fourteen
  near-identical invoices, each with a row naming its client, pushed the answering files from
  first to fourth on office q12 and q15. The title slot fixed the budgets and cost office q13,
  1 → 6.
- **The operator's constraint (2026-10-17).** Every row passage names its file and its sheet in
  its own text, because a row does not say whose it is. Read by a model, `fx300-alarm-A119` was
  answered from the FX200's row. On 2 of 22 PDF questions the asked document ranked first
  without its answering passage, and retrieval counts both as first place
  ([the verification](docs/superpowers/verification/2026-10-17-answers-read-by-a-model.md)).
- **The 2026-09-09 decision is narrowed, not reversed.** A spreadsheet is still queried, not
  read (`services/ingest/media.py`). Generic text chunking still does not apply to a workbook:
  it put the Caraglio row in a 2,114-character chunk beside fourteen other municipalities, with
  no header to name a value's column. Aggregates still go to `document_open`. What changes, if an
  arm ships, is key-value row passages from filecard, with the header repeated in every row.
- **Three arms were measured through the real ingest, and B ships.**
  - **The arms.** A has rows with the sheet line only. B adds the file name to that line
    (`File: <name> — Foglio: <sheet>`), which is the operator's constraint. C is B without rows
    for a sheet its card shows whole.
  - **The method.** Each arm was one catch-up upgrade of fresh copies of the as-shipped index,
    run through the bounded embedder.

    | Set | as shipped | A | B | C |
    |---|---|---|---|---|
    | complex MRR | 0.882 | 0.971 | **0.985** | 0.978 |
    | office MRR | 0.692 | 0.746 | **0.804** | 0.739 |

  - **What B fixed.** The store's part numbers, the rota legend (no documents before) and the
    plan legend are first. The invoices' numbers, which filecard leaves out of their rows, are
    recovered through the file name (office q01, q02).
  - **Why C lost.** Without rows, the invoices fell back to their cards, and C was reverted.
  - **Code subset.** On 62 files (the coding questions' 36 gold files and the repository's 26
    workbooks), B against the exact as-shipped counterfactual moved three questions:
    - English MRR 0.917 → 0.938, Italian 0.812 → 0.833, find-by-name 1.000;
    - no workbook reached a moved question's top.
  - **Answers.** Read blind by a fresh agent: 54 of 54 correct. 49 came from the search response,
    5 needed `document_open` (two aggregates and two PDF look-alikes among them), and none needed
    a second search.
- **A format change reaches only new or changed files.** No memo's key covers the row passages:
  `rows.group` and `index_object` are plain functions, and a plain function is not part of a
  memo's key (`services/ingest/media.py`, cocoindex `_compute_logic_fingerprint`). A change to
  the grouping or the file-and-sheet line needs `process_file`'s memo versioned in the same
  change; a change to filecard's row output needs `_extract`'s, which holds the rows with the
  card. No version mechanism ships with this.

The design is [the spec](docs/superpowers/specs/2026-10-17-workbook-row-passages-design.md); the
records are [the spike](docs/superpowers/verification/2026-10-16-rag-full-version-techniques-spike.md)
and [the ingest run](docs/superpowers/verification/2026-10-17-workbook-row-passages.md).

This does not prove:
- the full code index. The code sets ran on 62 documents, not 6,000; the binding comparison is
  the full index on the operator's workstation;
- filecard's header detection. It still drops an invoice's header rows from its rows, takes a
  rota's first employee as its header and shifts the registry summary's quarter rows;
- the appliance's embedding rate and storage. Here the two libraries grew from 11,984 KB to
  18,156 KB and from 12,240 KB to 20,980 KB, and the 5,000-row ledger alone made 385 passages in
  410 s;
- an exact lookup by vector. A 15-row group embeds as one averaged vector, so an exact lookup
  rides on the full-text leg and on identifiers-first;
- aggregates. Rows do not answer them, and the retrieval gold counts a lookup and an aggregate
  the same.

**Ingest embeddings are bounded to the sidecar's slots (measured 2026-10-17).** The ingest sends
its embedding requests to a sidecar that serves one at a time, and a request that waits in the
server's queue is timed out by the client. Measured on this host on 2026-10-17:
- **The sidecar has one slot.** llama.cpp runs with `-np 1`, and `GET /props` reports
  `total_slots: 1`. The pinned image (`ghcr.io/ggml-org/llama.cpp:server-v0.5.0`, build `b11146`,
  `compose.cpu.yaml`) documents the field in `tools/server/README.md`: "`total_slots` - the total
  number of slots for process requests (defined by `--parallel` option)".
  `embed._embed_batch` sends each request with `urlopen(timeout=120)`, and the
  120 s count from the send, queueing at the server included.
- **One large workbook passes, two do not.** The 5,000-row ledger alone ingested cleanly: 385 row
  passages, about 2 requests in flight, 410 s. The arm-A upgrade of the complex library embedded
  two large workbooks in one pass. About 17 requests (136 inputs) were queued at the first
  `TimeoutError`, a retry of those two files reached about 37 (291 inputs) and timed out again,
  and both kept their old documents with no row passages. The code ingest of 2026-10-16 failed
  the same way: 5,918 requests waited past 120 s and 20 of 6,001 objects were indexed.
- **A failed rewrite passed the catch-up.** The upgrade printed "33 indexed, 0 missing" and exited
  0, while CocoIndex's `IngestStatus` row said `errors: 2`. The audit compares the bucket's keys
  with the index's, a document whose rewrite failed keeps its old row, and the exit code looks at
  nothing else.

Shipped:
- `embed._embed_batch` takes a process-wide semaphore before it sends, sized from the local
  sidecar's `total_slots` (read once from `/props`, 1 if it cannot be read). The wait is not part
  of the 120 s. The hosted route, the one with `AURA_EMBED_MODEL` set, stays unbounded.
- The catch-up exits 1 when the last snapshot's `stats.total.num_errors` is above 0, and the audit
  line prints the count.
- No new env var, no retry on timeout, no change to the batch bounds (32 inputs, 4,096 tokens).

Measured after the change, from fresh copies of the same volumes:
- **Reproduced first, with a timestamp and an in-flight count on every `[embed]` line.**
  - In flight went from 1 to 16 within 2 s, and stayed at 16 while the slot completed one request
    every ~9 s.
  - There were 19 timeouts and `IngestStatus.errors = 19`, yet the audit said "0 missing" and the
    process exited 0.
- **The same upgrade, bounded.**
  - In flight stayed at 1, and there were no timeouts.
  - Both workbooks have their row passages: 120 and 385.
  - The audit line reads "33 indexed, 0 missing, 0 errors" and the process exits 0, in 768 s
    against 357 s for the incomplete failed run.
  - Every later upgrade of the day also ran without a timeout.
- **Concurrency is not throughput on this CPU.** Over 32 inputs of ~500 tokens:
  - one slot gives 47–50 inputs a minute sequential, and 48 with 4 concurrent requests;
  - four slots give 50 to 54;
  - only the slowest request grows, from 11 to 40 s.

The design is [the spec](docs/superpowers/specs/2026-10-17-embedding-burst-design.md); the record
is [the verification](docs/superpowers/verification/2026-10-17-embedding-burst.md).

This does not prove:
- **why CocoIndex keeps 16 requests in flight.** The plateau points to a fixed cap upstream. The
  bound makes the cause irrelevant to correctness, not to speed;
- **a full library.** The catch-up of Aura's own 6,027 objects, about 7 h on this CPU, was cut
  by the operator. A 62-file subset ran instead in under 20 minutes with no timeout;
- **the appliance.** Its sidecar runs on the Intel iGPU through Vulkan (`compose.vulkan.yaml`),
  and its ingest rate was not measured;
- **a multi-slot sidecar or a hosted route under load.**
- **that a workbook's card always arrives in time.** Measured by the final reviewer, and older
  than the bound: a 29 KB workbook referencing one 1 MiB shared string from 12,736 cells takes
  aura-filecard about 4 minutes (`clean()` and `truncateRunes` walk the whole string for every
  cell), past the ingest's 120 s card timeout. That workbook loses its card and its rows while
  the audit still counts it indexed; a follow-up should bound the per-cell work to a prefix of
  the raw value.

**A billed media call runs once per file content (measured 2026-10-16).** The ingest's `_extract`
writes a file's bytes to a random temporary path. The vision and speech-to-text calls inside it
were keyed on that path (`extract_scanned_pdf`) or not memoized at all (`media.derive`). So any
change to `_extract`'s code described every image and read every scan again, in every library,
cloud routes included. Both calls are now memoized on the file's SHA-256 and its name, through
cocoindex 1.0.25's `memo_key`.
- **Measured** through the production memos, with a stub bridge counting its calls
  (`services/ingest/tests/test_billed_media_memo.py`). Re-running `_extract` cost two calls per
  image and per scan before, and one after.
- **Only a changed file is read again** (operator, 2026-10-16). A new media route reads
  nothing again, a new vision or speech-to-text model included. Until then a scan was re-read
  on every route change, through a route fingerprint (`media.CONFIG_FINGERPRINT`,
  `aura-media-index -fingerprint`). Nothing else read that fingerprint, and it is removed. The
  test's stub records every invocation, so a pipeline that asked the bridge for its route would
  fail it.
- **What the rule costs.** A file keeps the description or transcript of the route that first
  read it. An image indexed while no route accepted images stays card-only until its bytes
  change; that is read from the code, not measured.
- **The upgrade still pays once.** Every memo key is new, so the first pass of the release
  calls the media routes once per image, recording and scan. Counted on the lab VM: one
  recording, transcribed locally, and no billed call. The appliance's count is a gate before
  the edge image is published.

This does not prove:
- a real vision or speech-to-text route: the bridge was a stub;
- that a live library keeps a nested memo's entries across an outer re-run beyond the two
  passes the test makes.

The primary model receives supported media natively where its route advertises that
capability. OCR/transcription/extraction use shared services and settings. Telegram is
an attachment wrapper, not a competing pipeline. Runs that need indexing wait for the
relevant indexed state and show it to the user. Filename prose is not image transmission.

**The chosen model reads images, ChatGPT included (measured 2026-10-25).** With the chat on the
ChatGPT plan, the selected model reads the media indexer's images and scanned PDF pages and the
daemon's upload summaries, each with the document owner's own ChatGPT account (spec
`2026-10-25-media-vision-primary-design.md`).
- **A reader, not the HTTP arm.** Measured on the lab VM: the plan's token gets 401
  `rejected_by_access_enforcement` on `/v1/chat/completions` and reads the page on `/v1/responses`.
  `(*chatgpt.Client).Describe` sends one Responses message, and the vision route asks it first.
- **What falls back.** A model that reads no images, an owner with no connected account, a refusal
  or a non-image type is "cannot read here": the sidecar takes the image, or the file is card-only.
  Any other error is a failure that retries. It never hands the file to another model.
- **The indexer opens the daemon's store** (`chatgptplan.Open`, which creates nothing), so
  `aura-ingest` mounts `aura-home`.
- **The daemon reads the route per image,** from `llm.Runtime`, so a model switched in the cockpit
  reaches the upload summary without a restart. The indexer starts a process per file, so it
  always did.
- **Measured on the lab VM**
  (`docs/superpowers/verification/2026-10-25-media-vision-primary-lab-vm.md`): a scan with no text
  layer was indexed with its exact text and found by the agent; an image attached in chat was
  summarised by `gpt-6.1-sol`. On `d15c894af`, the chat was switched from ChatGPT to Ollama and
  back through the cockpit API, with no restart. Each attached screenshot was summarised by the
  model in force (`gemma4:31b-cloud`, then `gpt-6.1-sol`), quoting its text, and `aura` kept its
  start time.
- **What it does not show:** a member's own account (the VM has one identity), Telegram
  attachments, and the latency and plan cost per image.

Video is indexed by metadata only, for now (operator, 2026-09-24): an `.mp4` or `.webm`,
the two formats the asset layer calls video (`internal/assets/limits.go`), gets its card,
name and size in the library and no transcript. Measured the same day on the lab VM, after
the embedding-space deploy re-extracted every document: all seven copies of one 3-minute
`videoplayback.mp4` failed every cycle. Speech-to-text (faster-whisper on CPU, beam 5)
outran its 120 s request deadline (`MULTIMODAL_TIMEOUT_SEC`), each failure was retried
twice more with the whole audio while the server kept transcribing the abandoned request,
and seven copies re-extracted at once left `aura-stt` at 232% CPU and unhealthy. The
failing files kept their old rows, so the documents could never all reach the new
embedding space. Audio files are still transcribed. Not measured: how long one
transcription of that file takes on an idle sidecar, and whether the seven ran strictly in
parallel. An audio-only `.webm` loses its transcript too: the ingest and the card read the
extension, not the MIME type. A video transcribed before that decision kept its transcript
while `_extract`'s memo held, because the memo is fingerprinted on `_extract`'s own code, not
on the `media.py` it calls (cocoindex `_compute_logic_fingerprint`). The 2026-10-16 change to
`_extract` runs it once more for every file, and such a video then keeps its card, name and
size and loses the transcript. That pass still calls the media routes once per image,
recording and scan, since every memo key is new; after it, a change to `_extract` repeats
none of them (see "A billed media call runs once per file content").

**Deleting an asset.** A deleted asset leaves `aura.assets`. The delete first stamps the row
`deleting` with `deleted_at`, which hides it from every identity-scoped read and from every
status write, so a job finishing late cannot bring it back. The object is then removed from
the owner's bucket, a missing key counting as removed, and the row is hard-deleted; its
`ingestion_jobs` cascade, and since migration 0133 so do the jobs' `ingestion_events`
(`asset_events` cascaded too until migration 0143 dropped it). A row a `media_job` points at stays as a `deleted` tombstone instead, because a paid clip
keeps its pointer (migration 0128 gives that key no `ON DELETE`). When the object removal or
the row removal fails, the row stays `deleting` and a warning names the asset; the asset API
still answers success. The daily `retention_sweep` visits every identity, takes its oldest
`deleting` rows in a bounded batch, deletes the object, finalizes the row and retries the
rest the next night. The file manager's delete does the same for the row that holds a key
it removes, and still reports a key it could not remove. No migration is needed for the
hard delete: 0001's default privileges already give `aura_app` DELETE on every table
`aura_migrate` creates, and 0020's narrower grant never revoked it (the lab VM reads
`aura_app=arwd/aura_migrate` on `aura.assets`).

Measured 2026-09-28 on the lab VM, read-only: 258 rows were `deleting`, every one with
`deleted_at` NULL, against 19 `accepted`, 26 `complete`, 15 `processing` and 7 `presigned`.
The delete set `deleting` and nothing ever took a row further: `MarkAssetDeleted` had no
caller, and a failed object removal was discarded without a log. All 258 belonged to one
identity and were created between 2026-09-27 17:48 and 2026-09-28 07:42 UTC, mostly E2E
fixtures (`clip-a.mp4` 87, `project.json` 68, `music.wav` 51); 108 video, 79 document, 71
audio. None was referenced by a `media_job`; 99 had an `ingestion_jobs` row and those jobs
206 `ingestion_events`; no row had `asset_events`. Read from the code, not measured: with
`deleted_at` NULL those rows still came back from the thread listing, whose web consumers
drop only `deleted` and `canceled`, and a library file, whose object key is fixed by its
name, could not be presigned again while its old row held the key. The sweep, brought
forward on the operator's request, ran at 09:53:15 UTC: "swept 331 item(s)" (the backlog had
grown from 258), and `next_run_at` returned to the cron time by itself.

**Abandoned uploads.** A `presigned` row untouched for the upload URL's lifetime
(`AURA_ASSET_PRESIGN_TTL_SEC`, 600 s by default) plus one hour is abandoned. The URL can no
longer start an upload, and the hour covers one that began just before expiry and may still
be streaming: the largest cap, 100 MiB, at about 29 KB/s. Every web client finalizes as soon
as its PUT returns, and every server-side ingest puts its bytes right after creating the row,
so nothing legitimate waits longer. The same `retention_sweep` marks those rows `deleting`
with `deleted_at`, oldest first and bounded per identity, and finishes them like any other
delete. `created` is written by no code path. An `uploaded` row strands only when finalize
fails after the upload is recorded. Neither is swept: the VM held none of either.

Measured 2026-09-28 10:15 UTC on the lab VM, read-only, after that sweep: 7 `presigned` rows,
all `web`, all of one identity, none touched since creation, aged 10 h 17 m to 6 d 19 h. Five
are `photo-edited.png` from the photo editor's save; their objects are in the bucket (12,451
bytes each, PUT and never finalized). Two are videos whose object was never written. No
`media_job`, `ingestion_jobs` or `asset_events` row references them. There are 0 `created`
and 0 `uploaded` rows, and the VM runs the 600 s TTL.

**A deleted document waits in the trash (measured 2026-12-05).** Where ArcadeDB keeps the
document fields, the file manager's delete no longer removes a document. It moves it, with its
asset row and its `DocumentFields` record, to `.aura-trash/<record_id>/<key>`. The record carries
`trashed_at`, `original_key` and `purge_after`, fixed at the delete from
`AURA_DOCUMENTS_TRASH_RETENTION_DAYS` (30 by default, 1 to 3650). The record also keeps its
values, notes and history, so a restore brings them back. A folder marker and a Studio project
are still removed at once, and so is every file where no ArcadeDB is configured.

- **Reserved prefix:** `.aura-trash/` is reserved in `internal/assets/browser.go` and excluded by
  the ingest's `RESERVED_PATTERNS`, and a test pins the two lists together. The dot keeps it off
  every folder name a person can create, because `safeSegment` refuses a leading dot. The first
  choice, `trash/`, would have hidden a person's own `trash` folder from the listing, the index
  and the downloads.
- **Restore:** restores the original key, and answers 409 when another file holds it.
- **Name:** the trash shows the filename the object carries in its `filename` metadata, stored
  as `trashed_name` at the delete. A chat upload's key is its asset id, and until 2026-12-05 the
  trash showed that id. An object with no filename falls back to its key's last part.
- **Purge:** the same daily `retention_sweep` purges what is due, bytes first and record last, so
  a failure leaves the entry for the next night.
- **Serialized:** trash, restore and purge are serialized per identity within the process. Two
  restores of one entry used to drop its record.
- **The gate, measured on the local stack:** a document moved under the trash left the name
  search, the content search and the `df_type` filter in 10,121 ms, one ingest scan. It came back
  restamped in 10,120 ms after the restore. CI's live documents step drives the undo, the restore
  and a purge with a backdated `purge_after`.
- **What this does not prove:**
  - It was not measured on the lab VM, and with only one document per step.
  - The serialization holds for one `aura serve` process, not for replicas.
  - Until the next scan, the library still lists a trashed document. Writes to that row land on
    a fresh record, which a restore drops.
  - An upload between a restore's check and its copy can still be overwritten, because the object
    store offers no conditional copy.
  - The evidence is in `docs/superpowers/verification/2026-12-05-documents-trash.md`, and the
    agent's side in `2026-12-05-documents-trash-model-in-the-loop.md`: there, with Claude as the
    model, `document_search` and `document_open` lost the document in the trash and found it
    again after the restore.

**The agent reads and searches the operator's notes (measured 2026-12-05).** Until then the
notes were cockpit-only: no agent tool read `DocumentNote`.
- **Read.** `document_search` now gives each returned document its 5 newest notes in
  `document_fields.<id>.notes`. Each note is cut at 600 characters (`truncated`), and
  `notes_total` gives the full count. They come from one read-only query, so a search still
  writes nothing.
- **Search.** A `note` argument searches the notes alone, through `ListQuery.Note`, the cockpit's
  own note search.
  - **With no query,** it lists the documents whose notes match.
  - **With a query,** it ranks only those documents. A note that matches more than 100 documents
    is refused, because a retrieval scope holds at most 100 ids.
  - **The report.** The match count is reported as a `filters` entry named `note`.
- **Measured.** With Claude as the model:
  - "Il contratto ACME 2026 è già stato pagato?" was answered from the note;
  - `{"note":"pagata"}` listed the one document so noted, and not a document noted otherwise;
  - a note matching nothing abstained with `filter_admits_nothing`.
- **What this does not prove.** Whether a real model reaches for `note` unprompted, and the
  5-note cap seen by a model. The evidence is in
  `docs/superpowers/verification/2026-12-05-agent-reads-document-notes.md`.

**Settling a processed asset.** The document processor names an upload, and the document leg
of an image, the way the ingest sidecar will index it. It used to report `processing`, and
nothing moved an asset on from there: the sidecar indexes from the bucket and writes no
Postgres row. It now reports `complete`: the asset pipeline's part is done. Searchability
stays ArcadeDB's answer, asked by the knowledge catalog, and the cockpit already treated
both statuses as ready. Migration 0132 settles the rows left behind, only those whose
`asset_process` job succeeded. Measured 2026-09-28 10:51 UTC on the lab VM, read-only: 3
`processing` rows (an image from 2026-09-21, two `project.json` from 2026-09-27), each over
an `asset_process` job that had succeeded. The 15 counted that morning were not checked
against their jobs before most of them were deleted.

**`searchable` and `embedding` are not asset statuses.** No code writes either to
`aura.assets` since the in-process pipeline was deleted. The Go constants had no writer and
`StatusEmbedding` had no reference at all, yet both values survived in the CHECK, in a
`searchable_at` column, in the Studio's asset filter and in the cockpit's status union.
Measured 2026-10-04: the local database held `accepted` 9, `complete` 29 and `presigned` 5,
and no row in either status. The live deployment held 0 `searchable` on 2026-08-13, the
last time it was counted. Migration 0136 drops both values and the column. It refuses to run
while any row still holds either status rather than guess what that row should become. The
cockpit's union also listed `indexed` and `recovered`, attributed to the retention sweeper;
the CHECK has never admitted them, and nothing writes them. What this does not show: the
state of appliances not measured here, which is why the migration checks instead of
assuming.

**Tables and columns nothing uses are dropped.** Migration 0143 drops
`aura.benchmark_settings_overrides` with `aura.benchmark_settings_override_rows`, the journal
of a benchmark whose queries had no caller; `aura.asset_events`, whose insert had no caller;
`aura.audit_logs`, which nothing ever wrote and whose `ON DELETE RESTRICT` key would have
failed every de-provisioning once something did; and `pipeline_generation` on `aura.assets`,
`aura.ingestion_jobs` and `aura.ingestion_events`, a generation of the document catalog 0098
retired, which no producer sets. Found by the 2026-10-26 scan
(`docs/unwired-and-duplicates-2026-10-26.md`). Measured 2026-10-27 on a database migrated to
0142: the four tables were empty, and all owned by `aura_migrate` without forced row security,
so the migration's own count sees every row. The migration refuses to run while any of the four
holds a row, naming the counts. A row there would mean the "nothing writes it" reading was
wrong on that deployment, and an open benchmark journal is a settings override still waiting
to be restored. `pipeline_generation` is dropped whatever it holds: a non-zero value can only
be 0093's backfill from `aura.documents`, which no longer exists. The queue's CHECK keeps
fencing `attempt_generation` and `lease_generation`. Its down migration restores the schema
exactly, checked by `pg_dump` against 0142: the only difference is that the three columns
come back last in their tables. What this does not show: the row counts on appliances not
measured here, which is why the migration checks them.

**A library upload that reuses a name replaces the file.** A library object's key derives
from the file name (`libraryObjectID`), so that ingesting `report.pdf` twice replaces
`report.pdf`. Agent and CLI ingest honour that through `reingestTarget`. `POST
/api/assets/presign` with `scope: "library"` did not: it inserted a new row on the same
key. Measured 2026-10-04 on the local stack, the second presign of a library name answered
400 with Postgres's text, `duplicate key value violates unique constraint
"assets_identity_object_key_idx" (SQLSTATE 23505)`. Its unit test passed because the fake
store does not enforce that index. The presign now re-arms the row already holding the key:
it goes back to `presigned` with the new upload's name, type and declared size, so finalize
checks the new bytes against the new declaration and not against the old file's size. A name
whose row is being deleted answers 409 rather than racing the delete. No cockpit screen
sends `scope: "library"`: chat, Studio and Video Studio presign into a thread, and the Files
workspace writes objects directly. What this does not fix: the processing job keeps its
idempotency key (`asset_process:<id>`), so a replaced document stays `accepted` and is not
reprocessed, as with agent re-ingest. Its passages are re-indexed by the sidecar, which
watches the bucket key.

**Refused and failed uploads.** A `refused` or `failed` row records an outcome, not content.
A refusal removes the bytes, and a failed row is retried within minutes by its job or once
by hand from the chat chip. The same sweep therefore marks both `deleting` once untouched
for the deployment's metadata-trace lifetime (`AURA_RETENTION_METADATA_TRACE_HOURS`, 14 days
by default), and finishes them like any delete. No code writes `canceled` for an asset, so
it is not swept. A refusal whose object removal fails now logs a warning naming the asset.
The refused row keeps the key, so its retirement removes the object. An ingestion job's
`ingestion_events` now leave with the job (migration 0133, both keys on `job_id` `ON DELETE
CASCADE`). Every writer names the job, and no query reads a gone job's timeline. This
paragraph also called `aura.audit_logs` the table kept forever; nothing ever wrote it, and
migration 0143 dropped it (corrected 2026-10-27). Measured 2026-09-28 10:51 UTC on
the lab VM, read-only: 0 `refused`, 0 `failed`, 0 `canceled` rows, so the rule is from the
code and not from an observed pile. 384 of 406 `ingestion_events` had `job_id` NULL, all
written since 2026-09-27 17:48. The cockpit offers a retry on a `failed` chip only.

**Moving a file.** The file manager's move and rename are copy-then-delete. Between the two,
the asset rows of every key they relocate now move with it, folders included, in one
identity-scoped transaction limited to the bucket written. A rename also gives the renamed
file's row its new name, because the listing shows the row's name. A copy is a new file,
not a new upload: it gets no row, and the original's row keeps its provenance. A move,
rename or copy onto a key any asset row holds, in any status, is refused before anything is
copied. It would otherwise replace that asset's bytes under its row, or hand them to the
sweep removing a deleting row's object. Measured 2026-09-28 11:52 UTC on the lab VM,
read-only: the bucket held five objects (`prd.md`, two under `media/`, two under `chat/`),
and 16 of 20 live rows named a key with no object. Nothing had been moved there, so those
rows lost their bytes to deletes, not to moves.

This does not prove:
- that the bucket holds no objects without a row;
- why 16 live rows name a missing object. Until 2026-09-28 the file manager's delete left
  the row live, which would produce exactly this, but the cause was not established and the
  rows are not repaired here (reported);
- that a copy's bytes are indexed as a document: the ingest sidecar reads the bucket, but no
  row names the copy for the chat's knowledge catalog;
- that Garage removes each of the 258 objects: nothing was deleted by the measurement;
- that the document index drops the passages of a deleted document (the ingest reconciler
  owns that);
- that a chip retry of a `failed` asset works once its job is exhausted: `Retry` re-queues
  through the job's idempotency key, which returns the finished job, so the asset sits in
  `accepted` (read from the code, reported, not fixed here);
- why the photo editor's five uploads were never finalized (reported, not investigated);
- whether Garage lets a PUT keep streaming past its URL's expiry: the hour assumes it can;
- anything about a `processing` row with no job, which an inline Telegram ingest interrupted
  mid-processing would leave: 0132 leaves such a row alone.

**Index rows without an object.** CocoIndex deletes a row only when its own state recorded
writing it (cocoindex 1.0.25 `_RecordHandler.reconcile`). Measured 2026-10-19 on the lab VM:
- the 2026-10-14 wipe restored ArcadeDB, but not Garage or the volume holding each identity's
  `coco.db`;
- the identity's bucket held 0 objects and its index held 10 `IndexedDocument` rows, nine of them
  from before the wipe;
- the restored rows had no owner, so Documenti listed nine files that the file manager could not
  show.

Each live cycle now applies CocoIndex's rule to such a row as well. A key that is indexed but was
absent from the bucket listing in two consecutive cycles has its passages and its document row
deleted, and the log reads `[audit] ORPHAN <key> removed`
(`docs/superpowers/specs/2026-10-19-ingest-index-orphans-design.md`). A catch-up run does not
sweep.

This does not prove:
- that a lost `coco.db` costs only a re-index: an object the bucket still holds is upserted under
  the same keys, but the cost of that re-index was not measured;
- anything about the `aura.assets` rows of the lost objects, whose downloads still answer 404.

**The agent learns the operator's lists from the search, 2026-10-23.** On the lab VM, the real
agent answered the document fields set with a score of 9.44, against the 9.8 gate. The two tag
questions failed because the agent never saw that the tags `interno` and `bozza` existed
(`docs/superpowers/verification/2026-10-23-document-fields-lab-vm.md`).

Every `document_search` result now carries `library_lists`:
- the library's types and tags with their document counts;
- most documents first, at most 30 per list.

The tool description stays the same text for every identity, so the prompt cache holds.
Counterparties are not listed; the question names them. Specified in
`docs/superpowers/specs/2026-10-18-document-fields-design.md` §5, amended the same day.

**What the agent itself found, the same day.** On build `049efe20c`, without the lists, the
operator asked Aura's agent to search by tag and report friction. The agent ran 14 searches on
the operator's own library and reported five frictions:
- `tags_mode: all` with an unknown tag dropped the tag and widened the filter. That was a bug,
  and it is fixed.
- There was no way to discover the tags. `library_lists` is the answer.
- "Show me the documents with this tag" went through ranking. A filter that admitted one document
  returned none, because no passage cleared the floors.
- The hits did not show their own fields.
- Passages that were not relevant still came back under `uncalibrated_floors`.

The operator decided two of them:
- **A search without `query`, with at least one filter, lists the documents the filters
  admit.** It uses the cockpit's own list: most recently added first, with how many match, and
  no ranking. Since 2026-10-23 a search with no query and nothing to narrow it lists the whole
  library: refused, the agent had missed two of its eight documents taking an inventory.
- **Every result names each document's type, counterparty, date and tags**, each marked
  reviewed or suggested.

The floors are out of this slice.

**Measured on build `1c275eb41` the same day.** The operator's conversation was continued.
- **Four frictions resolved, one improved.** The `all` bug, the list without a query and the
  per-document fields are resolved; tag discovery is much improved. The agent found no
  regression.
- **Four residuals, none a wrong result:**
  - no paging past `limit`;
  - three counts with unlabelled scopes;
  - known ids cannot be listed without a query;
  - closest names that are not selective.

  On build `d48f0dfc2` the same day, the agent reported all four resolved: `offset` and
  `next_offset`, the scopes in the tool's description, `document_ids` listed without a query, and
  no closest name for `fatture` or `contratti` while `Clente` still gets `Cliente`. It walked two
  documents, not 50, against one tag.
- **The floors friction is still there.** Measured and recorded the same day: relevance 0.39 for
  the VM's space (§11, "Document floors for pplx-embed-v1-4b").
- **What it does not show:**
  - no 9.8 score, and the 23 passing questions were not re-run;
  - f20 and f21 were not exercised, because the library holds a single tag;
  - one model.

Record: `docs/superpowers/verification/2026-10-23-document-search-lists-lab-vm.md`.

### Mail: ids and verdicts, not a mail index (2026-11-01)

The mail-table decision the consolidation left open (item 4, "Wave 2") is answered:
**Aura keeps ids and verdicts, never a mail index.** The rule is in
`docs/superpowers/specs/2026-10-31-mail-calendar-watch-design.md` §5.2.

- One row per (identity, account, resource, item id) holds a tier, an optional label, who decided,
  when, whether an alert went out, and a fingerprint and calendar id for an event. No sender, subject
  or body. Sender and subject are read live from the PIM by id when a digest or the decisions view
  needs them, so a deleted mail shows as gone.
- Sender text exists in one place, the key of a rule or a correction. Sender and subject live in
  the conversation that received them, and in `pending_notifications` while a push waits.
  `agent_job_runs.summary` holds counts.

Why, measured on 2026-10-31 (spec §2, §7):
- One "read today's mail" question cost 196,240 input tokens over 8 calls, and one mail body was
  62k characters of raw HTML. A verdict row needs none of that text, and no model reads it to file one.
- A job with a model every 15 minutes costs at least 96 × 15k = 1.4M tokens a day with no mail at
  all (arithmetic on 14-16k per empty call, 2 samples, `gpt-6.1-sol`).
- In the 200-mail pilot, the ladder alone filed nothing it should not and found 1 of 23 `now`. The
  corpus is invented, so no real mail was stored to learn that.

What this does not establish:
- that the digest stays useful when many mails are gone: no real mailbox has run;
- provider rate limits for live reads across many identities, which were not measured;
- that `POST /admin/items` answers within the digest's time budget on a real account. It is built
  against spec §5.1 with a fake PIM, and the fork's endpoint has its own contract fixture.

**2026-12-12: the database counts the document library.** The Documenti page gets its rows and its
counts in one statement, with ArcadeDB's `FACETS` over three `COLUMNAR` indexes on
`IndexedDocument` (type, counterparty, tags). Aura uses the counts only when the answer is complete
(exact, every facet there, no value left out). Otherwise, or when the server refuses, it counts
every row as before and logs why, so a wrong count is never shown.

Measured on the development host with synthetic documents
(`docs/superpowers/verification/2026-12-12-library-facets.md`):
- The 15 views give the same rows, order, totals and counts as before. At 104,000 documents the page
  opens in 507 ms instead of 1,365 ms.
- 20 people opening it at once get an answer with no error, in about 11 s. Before, all 100 requests
  failed at their 30 s limit.
- ArcadeDB's page cache is set to 1,024 MB (`arcadedb.maxPageRAM`, one cache for the whole server).
  Unset it is about 600 MB under the 3 GB limit, and a library that outgrows it is read from disk
  again at each opening: at 124,000 documents, 2.0 s against 0.6 s at 900 and 1,200 MB. From 10
  people at once, an `-Xmx` of 1 or 1.5 GB made it worse.

What this does not establish:
- a customer's times: the documents are synthetic and no browser was timed;
- a library beyond 124,000 documents, which should outgrow the larger cache too;
- what the larger cache does to long-term memory and ingestion under load.

**2026-12-13: a filter is counted once, and a document finds its neighbours in one request.** The
Documenti page asks for its counts only when the filter changes. A page turn or a new sort asks for
rows alone (`counts` = `facets`, `total`, `only` or `none`; absent means `facets`, so an old tab
still works). Opening a document asks `GET /api/documents/{id}/neighbors` for its position and the
ids beside it. The page reads the place the document was opened from first, and looks for its own
place only when it is not there. The counterparty menu draws only the rows in view, and the list
stays complete.

Measured on the development host at 128,000 synthetic documents and on the lab VM
(`docs/superpowers/verification/2026-12-13-library-count-once.md`):
- The 15 views give the same rows, order, totals and counts in the four modes. A page turn in the
  default view takes 0.36 to 0.39 s instead of 0.65 to 0.69 s.
- With the stored values of the paragraph below, a document's neighbours take 57 to 487 ms from its
  page and 0.09 to 0.36 s from its own place, in every order. Each answer equals the list. 20
  people opening documents at once wait a median 2.1 s, with no error.
- With 5,000 counterparties the filter's menu opens in 49 ms instead of 1,527 ms, and the selection
  bar's menu in 37 ms instead of 581.
- On the lab VM, the page's edge was crossed both ways with the keys and the buttons, three
  reviews in a row each opened the next document, and 522 neighbours matched the list. A cleared
  type or counterparty is stored as null, never `""`: the VM's database holds none.

What this does not establish:
- that a crowd turns pages faster: times drifted between containers, so no gain is claimed;
- the menu on a real machine or with a screen reader. It was timed in headless Chromium with a
  mocked API;
- the Counterparties page of Organizzazione, which still draws every name, about 1.5 to 2 s at
  5,000.

**2026-12-13: a document carries its extension and its review date.** `IndexedDocument` stores
`df_ext`, the lower-cased extension of its file name (`""` when there is none), kept by its triggers.
It also stores `df_reviewed_at`, the review date copied from its fields. Neither has an index: on the
bench an index on them made every view slower. A process that finds a library stamped under older
triggers no longer re-stamps it before answering. It completes it in the background, 500 documents at
a time, two batches every pass, and writes a mark, `DocumentFieldsStamp`, when the whole library is
done. Until that mark is read the filters keep their old form. After it, a file type is
`df_ext IN (…)` and the inbox is `df_reviewed_at IS NULL`, in the list, the counts and the
neighbours.

Measured on the development host at 128,000 synthetic documents and on the lab VM
(`docs/superpowers/verification/2026-12-13-library-stored-fields.md`):
- The 37 views give the same totals, rows and counts in both forms. The first request after a
  change of the triggers answers in 3.0 to 5.6 s instead of 30 to 34 s. The completion takes about
  5 minutes, and the page answers meanwhile.
- The inbox opens in 0.26 s instead of 1.5 to 2.9 s. A file type in the inbox opens in 0.05 to
  0.19 s instead of 1.2 to 2.3 s. A document's neighbours from its own place take 0.22 to 0.36 s
  instead of 1.0 to 8.9 s.
- An edit of 500 records costs 17% more and a review of 500 costs 9% more. ArcadeDB's peak memory
  stays under its 3 GiB.
- On the lab VM, 60 `[aura-misura]` documents gave the counts their extensions give. A rename moved
  a document's type within 40 s, and the 37 inbox documents found the same neighbours from a fresh
  request as in the list.

What this does not establish:
- a crowd on the stored form: one person was timed;
- a process that keeps running after its mark is deleted by hand, which keeps the stored form
  until it restarts. Only a new binary changes the triggers, so the case is accepted;
- that the ingest never loses a race with a completion batch on the same document. The batch fails
  and is retried at the next pass.

**2026-12-18: the document fields pass reads the library only when it changed.** The pass runs
every second. Its due read (`indexed_at IS NOT NULL AND (df_passed_at IS NULL OR df_passed_at <>
indexed_at)`) cannot use an index, so it scanned `IndexedDocument` every second, even with nothing
due. The pass now first reads the library's signature: `count(*)` and `max(indexed_at)`. `max()`
answered from the NOTUNIQUE index on `IndexedDocument.indexed_at` that the triggers' step already
creates; since 2026-12-30 it scans instead, because the index keeps its deleted entries (paragraph
"documents arrive filled in", below); `count(*)` needs no index. The pass skips the due read when both hold:
- the signature equals the one recorded after its last pass that left nothing due;
- that record is less than 5 minutes old.

The record is kept in memory, per identity; a restart empties it. If the signature cannot be read,
the pass runs the due read as before. The 5-minute read catches a document re-indexed late under an
older stamp, which changes neither the count nor the maximum. That is not rare: a batch re-index
makes documents visible out of stamp order (8 of 14 on 2026-10-23), so such a document waits up to
5 minutes for its suggestions.

Measured (`docs/superpowers/specs/2026-12-18-document-fields-pass-gate-design.md`):
- On the lab VM at rest: 90 due reads and 180 schema reads in 90 s; ArcadeDB at 17 to 28% of one
  core, of which its parallel scan threads took about 11%.
- On a throwaway ArcadeDB 26.12.1 with 20,000 documents of about 6 KB, medians:
  - the due read: 9.7 ms;
  - `count(*)`: 1.1 ms;
  - `max(indexed_at)`: 8.0 ms without the index, 1.0 ms with it;
  - `ORDER BY indexed_at DESC LIMIT 1`: 7.5 ms even with the index, which it does not use.

What this does not establish:
- the timings on the VM's disk and CPU: they were taken on the development host;
- how much of ArcadeDB's idle CPU the scan caused: that share is inferred from the threads. The VM
  run of this change measures it.

**2026-12-26: the document workers read only the identities that have work.** With the signature
gate the fields pass still read every identity every second, three ArcadeDB reads each, and the
asset worker claimed for every identity every second, two claims and two queue-depth reads each in
their own transaction. With 41 identities and nobody active the two took 2.99 of Aura's 5.29 CPU-s
a minute (`docs/superpowers/verification/2026-12-26-idle-cost.md`). Both now read every active
identity at boot and then once a minute, which catches a retry whose backoff ended, a lease that
expired and a notification lost while the listener was down. Between those reads a tick reads only
an identity whose last pass had work, or one a notification woke:
- a new `ingestion_jobs` row notifies `aura_ingestion_jobs` at commit, from any process, and wakes
  the asset worker for one tick;
- an object change already notifies `aura_object_changes`; it keeps the fields pass reading that
  identity every second for 10 minutes, because the ingest indexes the file later and tells Aura
  nothing when it is done. A library still completing keeps its pass warm too.
Measured on the same stack: Aura 3.8 %, Postgres 3.3 % and ArcadeDB 5.4 % of a core at idle, and
Aura's profile 1.73 CPU-s a minute. Five people uploading a PDF together: the asset job done 0.19
to 0.27 s after its creation, the document listed after 2.9 to 5.5 s, its fields pass within 0.8 s
after that, and the search finding all five.
What this does not establish: the lab VM; a document indexed more than 10 minutes after its last
change, which waits for the minute read; and a retry, which now waits up to a minute past its
backoff, covered by the unit tests only.

**2026-12-14: a content search keeps its exact phrase, and a common phrase stays slow until
ArcadeDB stores word positions.** ArcadeDB 26.12.1 checks a phrase by re-reading every passage that
holds all its words, because its full-text postings store no positions. Measured on 100,000
EnterpriseRAG-Bench documents (`docs/superpowers/verification/2026-12-14-library-content-search.md`):
- One search of a common phrase costs 5.6 to 8.5 s. Today the page runs it two or three times and
  takes up to 37 s.
- Matching all the words, or asking only for the best matches by relevance, does not bring a phrase
  under 2 s. Relevance alone is fast for a single word only.
- Passing the matched keys back as a parameter gives the page and its counts in 0.02 to 1.5 s, the
  same rows and counts as today. A `LET` kept inside the statement costs more.

The operator kept the exact phrase and the exact counts. The search runs once per request and its
keys are passed as a parameter. Aura keeps a search's matches for a few minutes, so a page turn
does not search again. The 2 s target for the first search of a common phrase waits for positional
postings (ArcadeData/arcadedb#13972, written from #13976).

What this does not establish:
- a customer's library: the texts are English and synthetic, from one company, with generated
  labels;
- more than one person searching at once;
- a word found in most of the library: "thanks" (70,550 keys) still costs 4.5 s for the page and
  its counts.

**2026-12-14, the content search reads once and remembers for five minutes, measured.**
`libraryScope` reads the passages once per request. Every statement filters by the keys found, and
each row's passage is read by record id (`d6e7db224`). The `Store` keeps each identity's reading of
a phrase for five minutes, at most 200,000 keys in all. Concurrent requests share one reading,
which a cancelled request does not abort (`dcd29bbbe`, `777a9a267`). Measured on the same 100,000
documents, every answer was equal before and after. With the reading remembered, the next page,
the neighbours on the page, the total and "select all" take 0.4-1.1 s instead of 10-13 s for "the
customer" (8,230 documents), and 1.4-4.4 s instead of 11-23 s for "next steps" (24,069). The first
search of a phrase still costs its reading: 10-14 s for those two. Twenty requests at once for one
phrase finished in 18-21 s instead of 58-61 s. On the lab VM, a search over 64 documents was paged
through three pages and its neighbours walked across a page edge.

What this does not establish:
- that a very common word gets fast: with 62,135 documents found, "thanks" still takes 5-14 s per
  remembered step, and 43-55 s for the neighbours by place, because the key list itself costs;
- more than one Aura process: the memory lives in the process;
- the first request's wait on the lab VM: 64 documents are read in milliseconds there.

**2026-12-14, a remembered content search ends when the library changes, measured.** The plan had
kept a reading for its five minutes whatever the ingest wrote. CI run 49276196975 on `5ba771d1e`
disproved that: `documents-search-snippets-live` uploads a PDF, waits until it is listed, and
searches a phrase it holds. The search kept serving the reading taken before the upload, so
the document did not appear within the test's wait: the 1440 px case passed on its retry, and
the 390 px case failed twice. On `d6e7db224`, which
read the index on every request, the same test passed. Someone who has just uploaded a file and
searches for its text would wait up to five minutes. A reading is now kept with the library's
version: its number of passages and its latest `indexed_at`. Every content search reads that
version first, and reads the index again when it differs. On the 100,000-document library the
version statement answered in 16-18 ms from the host, about 10 ms of that the client's own
round trip, and 47 ms the first time after a cold start.

What this does not establish:
- a re-ingest that rewrites a document with as many passages and an `indexed_at` no later than
  the library's latest: the version stays the same, and the reading expires within five minutes;
- the cost on a library under a running ingest: every write changes the version, so the memory
  helps only between writes.

**2026-12-16, a document search shows the model five documents and no repeated text, measured.**
On the lab VM, 38 EnterpriseRAG-Bench questions were asked to the real agent
(claude-sonnet-5-5) over a 20,035-document library. Of 130 `document_search` results, 112 passed
the 30,000-character preview. The model saw a median of 4 of the 8 documents it asked for, and
paged the rest with `read_tool_output`, 496 KB in all. Of what a result held, passage text was
63%, the document card 19% and per-passage metadata 17%. The card restates the start of a file
that the passage already holds, and the metadata repeats the span and hash that
`citation_token` carries. Tool output was 69% of the input billed at full price. When the right
document was found, its best rank was 1 (26 questions) or 2 (5). The model's view now has a
default of 5 documents for a search (8 for a listing). A document that carries a passage carries
no card. A passage keeps its text, ordinal, `citation_token`, heading path and evidence. The
stored document and the HTTP API are unchanged
(`docs/superpowers/specs/2026-12-16-document-search-result-size-design.md`).

What this does not establish:
- that five documents are enough for a question that needs many documents: the model can pass
  `limit`;
- any effect on the answers: the rerun on the VM measures that, against the 2026-12-16 answers.

**2026-12-16, a document search fits whole documents under the cap, measured.** The rerun of
the first 20 of those questions on the lab VM (`817ecd810`) cost $2.08 against $3.21 on the 19
both runs answered, with uncached input down from 1.19 M to 0.74 M tokens. But 41 of 60 results
still passed the 30,000-character cap: the model set `limit` itself in 49 of 60 calls (8 or 10
in 39), and an ERB document is one passage of 3,000 to 8,000 characters, so five documents
filled the cap half the time. A search now keeps whole documents from the top of the ranking and
names the ones that did not fit in `omitted_documents` (id, title, score), readable with the same
query and `document_ids`. A listing is not fitted: it pages with `next_offset`. In the same run
one call failed on `"counterparty": "Bank"`, a string where the schema asks for a list, and 16
searches in 11 minutes lost their passage-leg titles because the name lookup refused more than
100 ids; `type`, `counterparty` and `tags` now take one name as a string, and the lookup asks in
batches of the filter ceiling.

What this does not establish:
- that the model reads `omitted_documents` when the answer is there: the resumed rerun
  measures how often it searches them;
- the answers' accuracy: the same rerun grades them against the 2026-12-16 answers.

**2026-12-19, a document search fits 12,000 characters, measured.** On 2026-12-18 three
attempts on the lab VM to send long library research to a worker did not move the model
(claude-sonnet-5-5): the tool descriptions, the system prompt and an always-loaded `swarm_spawn`
each left qst_0489 to run 15-31 searches in its own context, 226k-317k of the 400k window and
$0.79-1.18 for one question. The 52 `document_search` results of those runs had a median of
26,088 characters (p90 29,391): the fit kept them just under the 30,000 cap, 4.6 documents shown
and 2.6 omitted a search. Passage text was 75% of a result, a passage 3,600 characters at the
median (p90 6,950); per-document metadata 19%, the top-level fields 5%. A ranked search now fits
the smaller of the preview cap and 12,000 characters, with the same fit: whole documents from the
top, the rest named in `omitted_documents`. A single document over 12,000 is kept whole, and the
preview cap still cuts one past 30,000. A listing is unchanged
(`docs/superpowers/specs/2026-12-19-document-search-lighter-results-design.md`). On the VM the
same day, qst_0489 stayed rightly "not found" at 129.5k and $0.46, with 24 searches; 0209 stayed
right and 0121 hedged as before
(`docs/superpowers/verification/2026-12-19-document-search-lighter-results.md`).

What this does not establish:
- that 12,000 is the right size: it was chosen, not tuned, and it counts bytes like the preview cap;
- answer quality at the smaller size beyond the three questions the VM run checks;
- the right size for a library whose documents are not one passage each, as most ERB ones are.

**Live ingest from recorded changes, 2026-12-17.** The ingest no longer lists the bucket every
minute. Every write Aura makes to an identity's bucket leaves a row in `aura.object_changes`
(migration 0174, one Postgres transaction per write, NOTIFY `aura_object_changes`), and the
ingest applies those rows as they come; a full pass over the bucket, then the audit, runs every
`AURA_INGEST_FULL_PASS_SEC` (default 1800 s) and catches what was written from outside Aura. The
ingest publishes its status row only when the status changes. Measured on the lab VM, the
operator's identity, **20,041 objects** (the spec's 160,000 was a counter, not the bucket): a
file uploaded from Documenti is found by the content search 1.0 s and 2.2 s after the upload,
and a deleted one is gone in 0.6-1.0 s, with ArcadeDB read to confirm it; a file put from outside
Aura is picked up by the next full pass; between changes the ingest averages 0.34 % CPU over
10 minutes (max 4.4 %). Seventeen `document_search` calls from five benchmark questions all
returned; the first after an ArcadeDB restart took 21.8 s, because ArcadeDB loads a vector
index's graph from disk on its first query, and the other sixteen took 0.1-8.0 s. ArcadeDB itself
averaged 20 % CPU with two samples over 100 % in the same quiet window, with no change applied
and no status written. Two of the three spikes began 2-4 s after Aura's 5-minute memory embed
backfill sweep, a likely but unproven cause. Evidence:
`docs/superpowers/verification/2026-12-16-ingest-live-changes.md`.

What this does not establish: the behaviour at 160,000 objects; concurrent uploads; the full
pass's cost under load (about two minutes near 100 % for the ingest and ArcadeDB, unchanged, now
every 30 minutes instead of every minute); ArcadeDB's idle CPU under 5 %, which the run measured
above it and did not trace to its cause.

**Ingestion as a pool of one-shot runs, 2026-12-26.** The resident process per identity is gone
(plan `docs/superpowers/plans/2026-12-26-ingest-pool.md`, deleted at its close: `git show
151087ad7:docs/superpowers/plans/2026-12-26-ingest-pool.md`). `aura-ingest-supervisor` starts a run
for an identity whose change rows moved past the position its last good run covered, whose full
pass is due or whose spec changed, at most K at a time:
- **K.** `AURA_INGEST_WORKERS`, or by default `min(cores, available memory / 512 MiB, 8)`, at
  least 1.
- **Run kinds.**
  - Between full passes a run applies only the rows in `(covered, latest]`
    (`AURA_INGEST_RUN=changes`), with no listing and no audit.
  - A full pass also runs first, after a failed changes run, and every
    `AURA_INGEST_FULL_PASS_SEC`. Each full pass ends with the audit and the orphan removal.
- **The position.** It is saved in `<state>/<identity>/position.json` after every run that
  completes. A run that completes with objects that failed to index exits 3: its position is
  covered and the next full pass retries them.
- **The live mode is deleted**, with `AURA_INGEST_LIVE`.
- **The order.** Identities with something waiting run first. A full pass due only for its
  interval runs last and holds at most `max(1, K − 1)` workers. When rows are waiting, it gives
  way to a changes run, unless two intervals have passed.

Measured on 2026-12-26 on a single-host stack in a cloud container with 4 cores and 16 GB, with
EmbeddingGemma on CPU:
- **Ingestion memory.** 520 MiB at peak with 16 people writing at once, and 21 MiB idle, against
  2.0 GiB for 17 resident processes. Four runs at once peaked at 778–786 MiB.
- **A note written by the agent** is listed 1.1–1.4 s after its change row, and the agent finds
  it. With 16 people writing at the same moment the p95 is 23 s.
- **Where the 23 s go.** About 3.7 CPU-s a note: 1.26 for the ingest run, 1.97 for the embedder,
  0.45 for ArcadeDB. That is a hardware cost on these 4 cores, not the listing, which the changes
  run removes.
- **A restart with every position saved** runs nothing. A cold restart of 41 identities covered
  all of them in 18.5 s with K=4 from the host.
- **A broken PDF** no longer turns every later run into a failing full pass.
- **An orphan left by a lost CocoIndex state** is removed at the second full pass.
- **The acceptance, 40 people chatting.**
  - At 0.21 notes/s a note is listed in 7.86 s at p95, and the agent finds 125 of 125. The
    ingest peaks at 814 MiB.
  - At 0.39 notes/s the p95 is 11.9 s, with 3.4 of the 4 cores busy and the embedder taking 2.2.
  - Inside a wave of scheduled full passes the p95 is 16.9 s. A changes run beside a full pass is
    slower whatever their count, and the cause is not traced.
  - After the order above, a cold start no longer makes every full pass fall due in the same
    minute 30 minutes later. Before it, notes then took up to 41 s.
  - A restart with runs going leaves no run behind and no position short.

Evidence:
- `docs/superpowers/verification/2026-12-26-ingest-pool.md`;
- `2026-12-26-ingest-pool-changes-runs.md`;
- `2026-12-26-ingest-pool-host-sized.md`;
- `2026-12-26-ingest-pool-acceptance.md`.

What this does not establish:
- the lab VM, which this session cannot reach;
- 100 identities, a real model, and the p95 over an hour at the default interval;
- buckets of 10,000 objects or more;
- embeddings on a GPU or a cloud route;
- a host with a memory cgroup, where the pool size comes from the cgroup branch, covered by unit
  tests only.

**A delivered file enters the library, and Aura now says so, measured 2026-12-27**
(`verification/2026-12-27-quiet-stack-lab-vm.md`). A note she wrote and gave with `send_file` was indexed
2.8 s after its change row and found from another chat, while she told the operator that no tool of hers
could add it: the prompt and the tool's description still said so. Both now name `send_file` as the way to
put a file in the person's documents. A helper's report was stored the same way and listed there too; the
operator had it taken out the same day: it goes under `.aura-reports/`, reserved, and opens from its chat.
Not proven: a file whose type the ingest does not read.

**2026-12-30: documents arrive filled in, measured on the lab VM** (`verification/2026-12-28-documents-1-filled-in.md`,
design `specs/2026-12-27-documents-like-paperless-design.md`). A paper gets its type, correspondent, date and the person's tags by itself.
- **The order.** The person's rules, the header pairs, the names already known and the cue words come first. The decision model is asked for what
  they leave, in one request. What is still empty is asked once to the person's chat model. A sure answer is a value to be confirmed, an unsure one a
  guess beside the empty field. Nothing goes over what the person set, confirmed or refused.
- **What is a paper.** PDF, word, sheet and slide files. Notes, code, pictures and the files Aura delivers are not filled and do not wait to be
  checked. The papers an older Aura had indexed are filled at the person's word.
- **Measured** on 59 invented papers, with a hosted decision model and the operator's chat model: correspondent 59 right, type 59, date 52 right and 7
  empty, tags 20 right, 2 wrong, 6 missed. The agent named the right set in 20 questions of 20, with 70 tool calls; with the fields emptied, the same
  answers took 338, and "which quotes do I have" 8 min 33 s instead of 48 s.
- **`max()` over an index with deleted entries is slow.** On 26.12.1 it took 1.3 s with 80 of 20,000 documents left, so the pass's signature reads
  the newest stamp over a subquery, a scan: 56 ms against the due read's 180 over 20,000 living documents, 1 to 2 ms with 80 left.
- **What this does not establish:** real papers; a library of thousands; a small local chat model; a photograph of a paper.

## 12. Workspace, shell and web

Tools and artifact delivery resolve the persistent working root consistently. Sandbox
materialization and original-object access cannot expose another identity's files.
Container paths, host staging and user-facing attachments are distinct.

**The agent's tools run only in the per-identity box (since 2026-08-03, `7b1215601`; recorded
2026-10-26).** `shell_exec`, the five `fs_*` tools, `send_file`, `skill_read` and `document_open`
have no host arm. `buildSandboxRouter` builds the router on every profile, and a box that cannot
be created makes the tool deny. Before, `document_open` wrote into the aura container's
`/workspace` while `shell_exec` read the box's, and the agent found the file missing. The aura
container keeps what Aura itself runs there:
- poppler for `pdftotext` and `pdftoppm`;
- git for pack fetches, and `postgresql-client` for backups;
- Node/npm, uv and python3, for stdio MCP servers whose runtime is not the box (prepared with
  uv or npm, amendment #211), for `npx skills add`, and for skill snippets.

Measured on the lab VM on 2026-10-26: the image is 1.43 GB, Node 222 MB and uv 64 MB of it, and
the container ran no process but `aura`. Only `serve`, `chat`, `shell`, `identity` and `mcp`
build a router; the other CLI verbs need no Docker. Not shown: the live tabular acceptance the
plan named (699 on `Clienti.xlsx`) was never recorded, and moving the remaining in-container
installers into the box is not decided. Record:
`docs/superpowers/verification/2026-10-26-one-path-sandbox-only.md`.

**The boxes and the Aura container run on runc; gVisor retired 2026-10-11.** The operator
retired gVisor: runc works well, and gVisor caused problems in the past. Until then two
settings could select it. `server_production` gave every box the `runsc` runtime, and
`install.sh --gvisor` installed `runsc` and set `AURA_RUNTIME=runsc` for the `aura` container.
Measured that day on the lab VM: every container ran on `runc`, `AURA_RUNTIME` was unset, and
`runsc` was installed and registered in Docker but unused
(`docs/superpowers/verification/2026-10-11-browser-sidecar-lab-vm.md`).
- **Installed machines are left as they are.** Hosts installed with `--gvisor` keep the
  package and its Docker registration, which nothing selects any more. The updater does not
  touch apt or dockerd.
- **The FQDN egress allowlist now works under `server_production`.** It needs the nat table
  that gVisor lacks, and `server_production` boxes now run on runc. *Corrected 2026-11-25:*
  it never worked anywhere. No image baked in the OpenSandbox binary, so a configured
  allowlist made the egress sidecar exit at boot, and `TestEgress_FQDNAllowlist` skipped in
  every CI run from 2026-07-07. The mode was removed; a set `AURA_SANDBOX_EGRESS_ALLOWLIST`
  now fails boot under every profile (`gateRemovedEgressAllowlist`).
- **Boxes created on gVisor are recreated on runc.** `Resolve` treats a box whose runtime is
  `runsc` as stale, so the allowlist never meets a gVisor box.
- **Not covered:** a box names no runtime, so a host whose dockerd default runtime was changed
  by hand applies that default to its boxes.
- **Not covered:** `create-aura-appliance` up to 0.2.10 runs the installer it bundles, which
  still offers gVisor. A host installed that way starts with the `aura` container on `runsc`,
  and its first payload update moves it to runc without telling the operator. The window
  closes when a new version of the wizard is published.

Delivered HTML artifacts have an inline preview with filename, source/preview and
expand controls. The same card is used for live deliveries and saved-message
attachments. Rendering reuses the authenticated sealed document route and an
opaque-origin iframe; source highlighting never executes artifact markup.

**An artifact opens beside the chat, and its deliveries are versions, measured 2026-12-16/17.**
- **What was measured.** On the lab VM (`docs/superpowers/verification/2026-12-16-chat-side-panel-artifacts.md`):
  - Expanding a card, or clicking an HTML row of the artifacts list, opens the artifact in the chat's side panel slot. On desktop it takes half the width with a 24rem floor, and the chat stays usable beside it. Below `lg` it opens in a full-width drawer.
  - The full-screen workspace that covered the chat is gone.
  - `send_file` records the box path it delivered as `metadata.box_path`, cleaned with `path.Clean`. `source_ref` stays the idempotency key and is not used for this.
  - The cockpit groups a thread's agent deliveries by that path into versions: oldest first, with consecutive equal `content_hash` counted once.
  - Four rebuilds of one dashboard by the agent showed as one list row labelled `v4`. A stepper moves between them. Each chat card opens the version it delivered, and a new delivery moves the panel to it when the newest version was shown.
- **The skill.** The web-artifacts-builder skill tells the agent to re-send the path it delivered the first time. The run showed why: the agent delivers a copy under `/workspace/artifacts/`, not the project's `bundle.html`.
- **What this does not show.** These are covered by unit tests only, not live:
  - two identical deliveries in a row collapsing into one version;
  - the deletion of a version;
  - the panel staying on an older version when a new one arrives.

  Deliveries made before this change carry no box path and stay artifacts of their own. Nothing groups by content, so an agent that delivers a change under a new name starts a new artifact.

**A pin on the artifact reaches the agent as text it can act on, measured 2026-12-18.**
- **What was measured.** On the lab VM (`docs/superpowers/verification/2026-12-17-chat-side-panel-pins.md`, Task 2):
  - In comment mode, the newest version's panel frame takes picks from a script injected only under `?annotate=1`.
  - "Invia all'agente" writes the pins into the composer as English text: the file, the version, the delivered box path, and for each pin its target, CSS selector and the operator's note.
  - Three rounds on a real dashboard: a title half the size, a KPI number in green, a legend under the returns chart. Each produced a new version. Each changed the pinned element as asked, and nothing else in a fingerprint of 455 elements (tag, text, font size, color, size). Score 3/3.
- **What this does not show.**
  - It does not show that pins beat a plain description on every artifact. Free-text feedback stays, and nothing is gated on pins.
  - The fingerprint ignores backgrounds, borders, the inside of an svg and elements with no text of their own.
  - The measurement compared one viewport width only, and did not send several pins in one message live.
  - The 3/3 was measured before the selector-uniqueness change (a selector is sent only if it finds the picked element) and the final review's fix wave (2026-12-18). Since then a mark deep in one of several identical cards carries a selector that finds it or, when no path of 180 characters does, its page position. Neither was measured live.

**The Activity panel shows what Aura did and will do for the person, measured 2026-12-20.**
What it says below of mail alerts and their outage row is history: they were removed on 2026-12-27 (§15).
- **What it is.** It is a fifth side-panel tenant, `activity`, opened by the presence disc in the chat header, and has two tabs:
  - **Attività:** Prossime (at most 5 of the person's own active or pending tasks, soonest first), then Oggi and Ieri with runs and mail alerts.
  - **Approvazioni:** active grants with Revoca, then the decided cards by day.
- **The read.**
  - One `GET /api/activity` returns the authenticated person's own activity only, admins included; no parameter selects an identity.
  - Days are the person's local days, built from calendar dates, so a DST day lasts 23 or 25 hours.
  - Each list is capped at 50 a day, with a count of what was left out. The mail outage row is kept out of that cap.
  - A failed source fails the whole read, as a sanitized 502.
- **The rules.**
  - Consecutive failed runs of one task collapse into one row, "N tentativi". Since 0189 this also holds after a one-shot's task is deleted (§15).
  - `mail_alert` runs are never rows. An alert row comes from `mail_alert_ledger`: verdicts `alerted`, `baseline_cap_alerted` and `baseline_rejected_alerted`, all of which reached the person.
  - An outage is one row from `mail_alert_settings.failing_since` while it is set. Switching the alerts off clears it.
  - An approval is titled by the server's declared `Tool.Title`, else `Annotations.Title`, else the tool name. Its recipients come from the server's declared `recipient_fields`, masked where the card masked them. Both are recorded at park (0186), and a grant keeps its card's title.
  - An accepted call whose tool returned an error reads "non riuscita" (0188, set in the running→done compare-and-set).
  - "Dettagli" shows the card's own masked arguments, else its brief.
  - A run with no origin conversation has no link (operator, 2026-12-20); an admin reaches the board through "Vedi tutte le attività".
- **Refresh.** It refreshes on open, on focus, and every 60 s while open. Deciding a card in the cockpit refreshes the panel and the grants, and so does the end of every chat run.
- **What was measured.** On the lab VM (`docs/superpowers/verification/2026-12-20-activity-panel.md`):
  - **The panel.** The disc opens it, and Prossime shows the person's tasks and no system sweep.
  - **Reminders.** A fired reminder shows in Oggi after its task is gone, which led to the §15 decision.
  - **Approvals.** A card approved once or always reads "Send a message · a <address> — Approvata · …" at once. A grant revoked from the panel is gone at once.
  - **A failed call.** A card built to fail recorded `failed = t` and read "non riuscita". "Dettagli" listed its arguments one per line.
  - **Mail alerts.** Eight real alerts sat on their days, two of them "segnato non utile", and a fresh `[aura-misura]` alert appeared at its tick.
  - **Silence.** That day the VM had 82 completed `mail_alert` runs and ledger verdicts of 11 `quiet` and 33 `skipped_list`. Oggi held only the two alerts and one reminder run.
- **What this does not show.** These are covered by unit or integration tests only, not seen live:
  - a day past the cap;
  - an outage row;
  - a DST day;
  - a second identity or a non-admin;
  - a third-party server with no title or no `recipient_fields`;
  - the refresh at a run's end;
  - a decision taken on Telegram, which reaches the panel at the 60 s refresh or on focus.

  A call that failed and then went through crash recovery reads as approved.

The multi-track video editor is one dense full-screen workspace, not a preview,
inspector and timeline stacked as unrelated blocks. Measured 2026-09-21 against the
live Clideo editor at 1,920 x 945 and 1,100 x 599: a 54--58 px project bar spans the
top, a 70--76 px tool rail continues beside both canvas and timeline, the contextual
property panel occupies about 34% of the 1,100 px viewport and caps near 443 px, the
preview always fits without cropping, and the timeline consumes the lower third while
excluding only the rail. Aura keeps its existing command/project model, local media,
44 px edit targets, translated refusals, save and export semantics; the reference is
a workspace and interaction-density contract, not a claim of Clideo feature parity.
Implementation ownership is `web/src/videoStudio/` plus
`web/src/styles/video-studio.css`. The same measurement does not establish long-project
performance, real-phone touch behavior, or support for Clideo-only stock media,
effects, subtitles, recording and generation tools.

Every video `Edit` entrance opens that workspace directly; the retired single-clip
surface is not a second editor. A selected clip exposes the measured Clideo control
families in one contextual panel: transform/crop/flip/rotate, VideoFlow transition
presets, opacity and colour adjustments, audio, playback speed and source timing.
Animations belong to a clip edge. A transition belongs to the junction between two
adjacent clips: it overlaps their project-time windows, is selected from the junction
node on the timeline and has its own duration panel.
Those controls use the installed VideoFlow renderers, dnd-timeline and shared
Radix/shadcn primitives. The photo editor and its save-to-library path remain unchanged.
The source-available VideoFlow React editor and the React-Native-only 100ms virtual
background plugin are references, not shipped dependencies; the dependency and license
decision is recorded in
`docs/superpowers/specs/2026-09-21-video-studio-clideo-controls.md`.

The audio lane was measured on 2026-09-27 with throwaway probes (`spikes/video-studio-audio/`)
before any product code was written.

**VideoFlow volume (S1).** VideoFlow's mixer applies volume only from a layer's compiled
`animations`. It reads keyframe times as absolute source seconds: a keyframe at source 3.001 s
lands at 1.0 s on a clip trimmed by 2 s, and at 0.5 s at speed 2. It steps between keyframes and
starts from a gain of 1. It ignores a static `volume` on audio and video layers alike, so the clip
Volume slider has been a no-op on clips without transitions. The compile therefore writes every
volume curve into `animations`, beginning at `sourceStart`.

**VideoFlow opacity and media (aura-video-mcp spikes S1.3 and S1.4, 2026-09-30).** Measured on the
lab VM: a clip's fade-out frame read RGB (233, 100, 90) where opacity 0.4 over black allows 102
(S1.3), and a source behind a refused fetch came out as a black, silent 26,604 B MP4 that the export
reported as a success, with every source fetched twice, once by VideoFlow's media cache and once by
the pre-decode (S1.4). Read in VideoFlow 1.3.4's source: handed a keyframe array as a layer's
initial property, `compile()` stores the array as the value of one step keyframe and writes it out
as a static property (core `dist/VideoFlow.js:629-638`, `:856-864`); the renderer unit-converts each
keyframe object in it to the number NaN (renderer-browser `dist/layers/RuntimeBaseLayer.js:311-323`,
`:472-494`), and a NaN opacity draws as full opacity (`dist/LayerRasterizer.js:909`). VideoFlow
disables a layer whose media fails to load, logs a warning and lets the export resolve
(`dist/BrowserRenderer.js:427-445`). The rules: the compile is to move every keyframed property into
the layer's `animations`, on its source clock, as volume already is; a clip's fade is to last half a
second of film at any speed; the export is to load each source once, through VideoFlow's
`loadedMedia` cache, and to write no file when a layer was disabled or a sound that is not muted
will not decode, naming the source by its file name and saying whether its bytes never arrived or
did not play.
Measured after the fix on 2026-10-02 on the lab VM (image `f97cb13b3`,
`web/e2e/video-studio-export.spec.ts`): against its twin 4 s earlier, a clip's fade-out frame at
7.8 s now keeps 0.4040 of the level, where a control clip drawn at a static 0.4 keeps 0.3980 and
the fade is due 0.40 (the image before the fix kept 0.9994); the frame before the fade keeps
0.9993. The export now fetches a source the Stage already holds 0 times, where the image before
the fix fetched it once. A local run of the same spec gave the same six numbers: the three levels,
the due level, the frame time and the fetch count. When a Playwright stub answers 404 for a
source's bytes, the export now stops with the sentence that names the source's file and downloads
nothing, and so does a source whose bytes the renderer cannot read (`unplayable.mp4`).

This does not establish:
- that title fades and the fade-to-black and fade-to-white washes are lost on an exported frame:
  they take the same path, but that was computed on the renderer's own runtime layers in a unit
  test, not measured on a frame;
- a clip's fade-in, or a fade at a speed other than 1×, on an exported frame: the E2E measured one
  muted fade-out at 1×, encoded and decoded by one Chromium;
- the HTTP status of a failed fetch: VideoFlow keeps it in its console warning and the page never
  sees it;
- what an expired presigned URL or a 403 does: S1.4 exercised only a missing CORS rule, and the
  E2E after the fix only a stubbed 404;
- the Stage preview on screen: it compiles the same JSON and builds the same runtime layers
  (`@videoflow/renderer-dom` imports them from renderer-browser), but only the export was measured;
- anything about a video whose own audio will not decode: the mixer drops that audio, so such a
  clip is to export silent, with no error.

**Waveform (S2).** wavesurfer 8 draws the waveform from cached peaks inside a dnd-timeline item in
10–15 ms, and redraws after a zoom in 104–136 ms. Envelope points drag without moving the item,
provided four conditions hold:
- presses on an envelope `<ellipse>` are stopped by composed path;
- the waveform is created only after its host has a width;
- it is mounted over the full item box, not `itemContentStyle`;
- strokes use `::part` non-scaling.

**Noise reduction (S3).** RNNoise from `@sapphi-red/web-noise-suppressor` lowers the noise floor
of the 10 dB SNR fixture by 37.7 dB for at most 0.5 dB of speech, faster than real time, with a
20.67 ms delay. GTCRN manages 14.9 dB and Speex 4.5 dB. The worklets must be given time to
instantiate their WASM before an offline render, or they return silence.

**Speech detection (S4).** WebRTC VAD (`fvad-wasm`, mode 3) run on the RNNoise output places every
speech edge within 95 ms on both fixtures and adds 35,491 B to the dist. Silero via `vad-web` ends
0.28–0.88 s late and would add 30.2 MB.

**Uploads and saved projects.** Landed in T1a (`1dfdb1812`) and measured on the lab VM on
2026-09-27: the Studio's media uploads use `POST /api/assets/{id}/finalize?use=media`, and
`FinalizeMedia` accepts only image, video and audio and enqueues no processing. A WAV finalized
that way sits under `media/`, stays `accepted` with an empty summary, while the same file through
the plain finalize is processed; a PDF sent to the same door is refused with 400. After the final
review the door also refuses a document whose client hinted it as a sound: the recorded modality
can be the client's hint, so the name and declared type must infer an allowed modality too. A saved
project, by contrast, is finalized as a document today and receives a `document_id` (M1): that was
reported as its own issue; its rule follows this section's details. The door reads no bytes: a
file named and typed as a sound whose content is something else is accepted as a sound.

This does not establish:
- long-project memory use;
- VAD or denoise quality on real noise, music under speech, babble or other languages (the fixtures
  are synthetic, one voice at 10 dB SNR);
- behaviour on Safari or a phone CPU;
- the MP4 mux or the server render (sub-project 2);
- whether the saved project's chunks reach ArcadeDB.

Details: `docs/superpowers/specs/2026-09-27-video-studio-audio-design.md`.

**Saved Studio projects and the document index (M1; aura-video-mcp Plan A).** Measured 2026-10-01 on
the lab VM, read-only: 2 live JSON assets with a `.json` key, 2 of them named as documents, none
at a key the file manager named: every key is `chat/<uuid>.json`, with no file name in it, and in
none of them is the uuid the row's own id; it is the one Presign minted for the object. 2 rows look
like Studio saves by the row rule below, and the index holds the keys of 2 of them
(`IndexedDocument` rows, read with the ingest's own `arcade.indexed_source_keys`). The ingest's
matcher reads only the object key (CocoIndex 1.0.24 `connectors/amazon_s3/_source.py:304-317`), and
its audit lists keys without reading a single object's metadata (`services/ingest/source.py`
`expected_keys`), so a project can be told apart by its key and by nothing else. The rules:
- the Studio is to name a project `<slug>.aura-video.json`, and the object key is to keep that
  suffix whole (`objectstore.StudioProjectSuffix`);
- the ingest is to exclude `**/*.aura-video.json` from its walk and from its audit, and to keep
  indexing every other `.json`;
- a project saved before the change is to be moved once, at boot, to `chat/<uuid>.aura-video.json`
  through the file manager's own transfer, keeping its row and its id. Only a row that is a cockpit
  upload with no thread and thread scope, a JSON document named `<slug>.json` at `chat/<uuid>.json`
  in the file manager's bucket, at most 4 MiB, whose bytes have the Studio's typed project shape,
  is moved. Saving again is no remedy: every save is a new asset;
- no code is to read an asset id out of an object key.

Measured after the fix on 2026-10-02 on the lab VM (image `f97cb13b3`): at its first start on that
image the daemon moved 2 of the 2 candidates and left none; the index held both of their old keys
before, and now holds none of their keys, old or new. Its next start, on image `c505a9321` at 09:32
UTC, met no candidate: `studio project re-key done moved=0`, with no row moved or left where it
is. A project saved through the cockpit's upload door as `plan-a-probe.aura-video.json` now gets
the key `chat/3bd55ef5-2c38-48cf-a1a0-85727bc727df.aura-video.json` while its asset id is
`5aed9fc8-73a0-4117-b60b-6dc89c3f89b4`, and two ingest cycles later the index holds no row for it,
while the operator's `plan-a-control.json` saved beside it is indexed; both were deleted afterwards,
and two cycles later neither their rows nor their keys were left.

This does not establish:
- that the boot pass would refuse every JSON an operator saved that is not a project: on the VM it
  met the 2 candidates above, and the other shapes were shown by the unit tests;
- that a later boot finds nothing to move: the second boot met an index with no pre-change save
  left, so it shows the moved rows no longer pass the row rule, not how the pass treats a `.json`
  saved after the change by a cockpit tab still running the old bundle;
- that the counts hold beyond their sample: before the fix they are 2 rows of one identity on one
  VM, both named `project.json`, and after it one project and one control the probe saved;
- anything about a project an operator renamed in the file manager before the change: Rename
  writes the typed name into the key (`internal/assets/filemanager_ops.go` `Rename`), so its key
  fails the `chat/<uuid>.json` test, and it stays indexed until it is deleted or renamed to end in
  `.aura-video.json`;
- that the asset stops receiving a `document_id`: `DocumentProcessor` names one for every document,
  and the knowledge catalog asks ArcadeDB whether a document is indexed
  (`internal/assets/document_processor.go:11-33`).

Measured 2026-09-08 using an agent-generated weather demo: the accepted HTML asset
renders inline and expanded, its button executes, and showing source preserves
the preview state. This is a viewing/export workflow; it does not establish direct
editing, version history, React bundling or arbitrary external network access.
Acceptance and verification details: `.planning/artifact-workspace-plan.md`.

The chat composer remains anchored to the workspace bottom; only the transcript
scrolls. HTML preview fetch/XHR may reach any HTTPS origin: `connect-src` is `*`,
and there is no operator allowlist. `AURA_ARTIFACT_CONNECT_ORIGINS` was retired on
2026-09-09 along with its config field and compose plumbing.

What replaced it is the CSP `sandbox allow-scripts` directive (never
`allow-same-origin`, which would let the document drop its own sandbox), carried by
the response header because a meta policy ignores `sandbox`. The document therefore
holds an opaque origin, so a call to Aura's own API is cross-origin and carries no
session cookie. Measured against Chromium on 2026-09-09: a top-level artifact tab
without the directive read `/api/secret`, received HTTP 200 with the operator's
cookie, and shipped the body to an external origin by both fetch and an `<img>`
beacon; with the directive the same fetch fails as cross-origin. Framed previews
were already opaque through the iframe's own sandbox attribute — the unframed path
was the gap, and it is what the allowlist had actually been standing in for.
Verified end-to-end on a running stack: inside a real rendered artifact a live
`api.coinbase.com` fetch succeeds while `/api/me` is refused.

This does not enable remote scripts, forms, or same-origin access: only data
connections are opened, and every other directive keeps the sealed floor. It does
NOT prevent an artifact sending its OWN contents outward — that channel is open by
design and is the accepted trade for artifacts that update themselves. It also does
not make every API reachable in practice: the browser still discards a response
whose origin sends no CORS headers, which is why `query1.finance.yahoo.com` (200,
no `Access-Control-Allow-Origin`, measured 2026-09-09) cannot back a self-updating
artifact while `api.coinbase.com`, `api.coingecko.com`, `api.binance.com` and
`api.open-meteo.com` can. The shared MCP CSP validator still rejects malformed
origins and removes the cockpit host across ports for MCP views, whose connect
domains are declared by a mounted server rather than the operator; the wildcard is
opt-in (`ViewPolicy.AllowConnectWildcard`) and only the artifact renderer sets it.

Package caches (uv, npm and pip) belong to the identity just like its workspace.
They survive suspension and are removed when that identity is deprovisioned. A box
with older shared cache mounts must be recreated before reuse, preserving its
workspace and starting with empty private caches. Shared cached packages must never
seed a private cache. Measured 2026-09-14 on the appliance sandbox image: B changed a
cached wheel and A's next pip install by name/version reused and executed it. The
disposable proof covers cache reuse, not the whole authenticated adversarial suite.

The per-identity sandbox image includes the Python Playwright pinned in
`docker/aura-sandbox/requirements.txt` (1.62.0 when this was measured), its matching
Chromium and system dependencies. HTML delivery instructions require browser
validation before `send_file`: console/page and HTTP/network errors, primary
interactions and screenshots at desktop/mobile sizes under preview constraints.
The image contract launches the actual browser without network, executes a button
handler and captures a PNG. The active sandbox was also measured loading the real
weather artifact's seven forecast cards and changing its selected day. Browser
validation is an agent instruction and available capability, not an automatic
server-side rejection gate for every file delivery.

**Authenticated browsing reuses agent-browser, not a bespoke connector.** The box carries
`agent-browser` 0.38.1 (Vercel, Apache-2.0; npm tarball and native binary sha256-pinned), the
engine under Hermes Agent's ~14.7k-LOC browser stack. Measured 2026-09-26 against a disposable
login fixture (password → TOTP → HttpOnly cookie → protected PDF), first natively and then in an
`aura-sandbox` box that Aura's own `DockerBackend` resolved, suspended, resumed and recreated
behind the egress floor (runc): the accessibility snapshot, the credential vault (`auth save
--password-stdin` / `auth login`), TOTP entry, protected download, encrypted session restore and
a human login driven only through its viewport stream all worked without a new component
(`spikes/agent-browser-auth/FINDINGS.md`). Four constraints came out of the box, not the README:

- the state key is read by agent-browser's daemon at spawn, and `Exec` scrubs secret-named
  variables, so a key passed as env never arrives and the vault mints `.encryption-key` beside its
  ciphertext. Aura therefore delivers a per-identity key as a 0600 file outside the workspace
  volume on every `Resolve`, and the in-box entry point refuses to run without it;
- `Suspend` stops a `sleep infinity` PID 1 with a 2 s grace, so the browser is SIGKILLed: a login
  younger than the default 30 s autosave was lost, a 2 s autosave kept it;
- state under `HOME=/root` died with a box recreate, state under `/workspace` survived it;
- the viewport stream binds loopback inside the box netns, and Aura's only channel into a box is
  `exec`. A relay over `docker exec -i` logged in from the host with no published port (14 fps,
  first frame 56 ms after the click, capture-to-host median 10 ms), so the cockpit live view rides
  a stdin-capable `ExecStream` rather than a published port.

**Threat model.** Nothing inside the box is secret from the model's shell: a second `exec` read
the key from the daemon's `/proc/<pid>/environ`, and with it the vault and session state decrypt.
The vault keeps passwords out of tool output and encrypted at rest outside the box; it does not
stop a prompt-injected model running `shell_exec`. Sensitive accounts are therefore logged into by
the user through the live view, so the box holds a session, never a reusable password; a stored
password is offered only as "readable by the agent's sandbox". The measurement does not cover
gVisor (not used), real sites (anti-bot, CAPTCHA, SSO, iframes, passkeys), the cockpit viewer and
its latency across LAN or Cloudflare, or redaction through Aura's tool pipeline.

**Live view, measured end to end on 2026-09-26.** A signed-in Authula operator opened
`/browser/<session>` on a running `aura serve` (Postgres, the real box image, the egress floor)
and logged into the fixture — email, password, TOTP — by clicking and typing in the cockpit only;
the fixture granted one new session and the box's browser reached `/docs`, three runs out of
three (`spikes/agent-browser-auth/live_view.e2e.ts`). The run corrected three assumptions:

- a frame is the viewport, not the screen: `deviceHeight` reported 720 for 1280x577 JPEGs, so the
  viewer maps both axes by one width scale;
- Enter must carry `text: "\r"`, or CDP submits no form;
- each open agent-browser session is its own Chromium, about 142 tasks and 180 MB on the fixture,
  so the 512-pid box held three at most, and the box skill tells the agent to keep one per site
  and close it. Real sites take more, and the default is now 1024 (2026-09-27, below).

It also found that the box's keep-alive PID 1 never reaped orphans: four sessions opened and
closed left 177 zombies counting against the pid cap, which starves `shell_exec` as well as the
browser. Boxes now run with Docker's init (`HostConfig.Init`), and the same runs ended at 3 tasks
and 0 zombies. Existing boxes built before a change used to keep their old image and host config
forever, since Docker cannot change them in place; the first E2E ran into exactly that. `Resolve`
now recreates a box whose image, init or cache mounts are not current, keeping its volumes and
logging why; an image that is not present locally is never a reason, because `Resolve` must not
pull. The measurement does not cover the viewer on a phone, over Cloudflare, or with a second
concurrent viewer in another browser.

**Viewer on the assistant-ui element, and the MCP server in the box, measured 2026-09-26.** The
live view now renders inside an owned copy of `@assistant-ui/elements-computer-use` (address
chrome, the operator's last clicks as a cursor trail); the same E2E passed three runs out of three,
and screenshots at 1440x900 and 390x844 put the cursor on the click. Separately,
`agent-browser mcp` ran inside a production box behind `ExecStream` with stdin, reached by the
go-sdk client over `IOTransport` and nothing else (`spikes/agent-browser-auth/mcpbox`): handshake
61-133 ms, 29 tools and 64 KB of schemas in one page, snapshot 33 ms, click 55 ms, first
screenshot 9.6 s then 50 ms. A `Suspend` ends the session cleanly within 2.3 s and a new exec
reconnects in under 100 ms, with the cookies restored but not the open page. The server's stderr
must be redirected, because `ExecStream` merges it into stdout. This does not measure a mount:
no agent turn, no `tool_search` deferral, no bridge redial, no redaction of tool results.

**Box runtime for stdio MCP servers, measured 2026-09-26.** A registry entry with
`runtime.kind: "box"` runs in the calling identity's box, one process per identity, over the
go-sdk `IOTransport` on an `ExecStream`; `ServerConfig.Box` makes `OpenSDKSessionForConfig` the
single place that either starts it in a box or refuses it (`ErrNoBox`), so no path runs a box
server on the host. Box servers default to `sandboxed_local`, take no secret-shaped env, and are
identity-scoped like OAuth servers: the tool list is read at mount in the operator's box, each
identity's first call opens its own process. The catalog adds `browser` (agent-browser, default-on
in the appliance) with its 29 tools graded by a recipe table, reads and reversible writes, since
the server states no destructive hint and the fail-closed default would gate every click.
Through `aura toolpipe` on the production registry: boot mounts 29 deferred tools, `tool_search`
loads them, a fixture page is driven in the box, and after the box is stopped the next call
brings it back, three runs out of three. The run found that the bridge refused a mutating call
on a session it already knew was dead, "reconnected but not replayed", though nothing had been
sent, which failed the first action after every idle suspend; such a call is now sent once, and
the no-replay rule is kept for calls that reached a transport. It also found that the idle reaper
counts only new execs, so a working MCP session or live view would be suspended under it; tool
calls and live-view input now mark the box as used. Not measured: a model choosing these tools,
two identities' boxes on one host at once (unit-tested only), and redaction of browser output.

**Counter-proof with an unrelated server, 2026-09-26.** `chetto1983/calculator-mcp-server`
(Python, FastMCP) was installed by `shell_exec` into a venv on the operator's `/workspace`
volume and declared with the new `aura mcp add --box`, which completes the handshake in the
operator's box: until then only a catalog recipe could declare the runtime. Boot mounted its 23
tools deferred; three runs out of three computed correct results in the box, came back after the
box was stopped, rendered a plot, and ran beside the browser recipe with separate stderr logs and
no process left 0.45 s after the caller exited. What it shows: the runtime carries a stdio server
it was not written for. What it does not: a server installed on one identity's volume is absent
from the others' boxes; an unannotated server's calls are graded destructive in a model turn;
the cockpit install form cannot yet declare the runtime.

**Per-identity install for box servers, measured 2026-09-26.** Chosen over a shared read-only
volume and over the image: every identity gets its own copy, so no package state crosses
identities (the 2026-09-14 cache-poisoning finding). `runtime.install` (CLI `--install`, box only,
shape-checked at save and before it runs) is a shell line run in an identity's box before its first
session and again when the line changes; the box records the hash of the last completed line, a
lock makes concurrent starts install once, and a failure records nothing and returns the tail of
its log. The install runs before any handshake clock (mount, first session, install
verification) under its own 5-minute bound: the docker test first failed because only the connect
deadline had been extended and `tools/list` still ran on the expired one. Measured: calculator
installs in 39 s and 479 MB per identity; two identities each installed a 12 s line once, on first
use; a changed line reinstalled; three concurrent starts installed once; on the production
registry an empty box was served after a 44 s install (2.4 s warm). Not solved: a new line delays
`aura serve`'s boot mount while it installs in the operator's box; each other identity pays the
install on its first call; deleting an installed tree but not its record breaks it until the
record is removed.

**LibreChat's model measured in the box, 2026-09-26.** LibreChat (7b2362d) declares stdio servers
only in operator YAML, runs them on its host, shares one process across users unless the config
carries user context, installs nothing (`npx -y <pkg>` fetches at spawn into a host-wide npm
cache) and gives a first spawn a per-server `initTimeout`, 30 s by default. In an Aura box the same
declaration installs per identity, because npm, uv and pip caches are already per identity: in a
production box with empty caches, `npx -y @modelcontextprotocol/server-filesystem@2026.8.31`
answered `tools/list` in 5.4 s cold and 0.66 s warm, `uvx mcp-server-fetch` in 3.5 s and 0.56 s,
and a numpy/scipy/sympy server from git through `uvx --from git+...` in 10.95 s and 1.76 s (39 s
through venv + pip). The caches survived a box recreate, and nothing but JSON-RPC reached stdout.
What it shows: the install line is not needed for npx/uvx servers, while a cold-start budget is,
since 10.95 s exceeds both the 10 s first-call redial budget and the 10 s default mount timeout.
What it does not: runtime downloads beyond the package, unpinned packages, a registry outage, or
concurrent identities.

**Cached box restart and broker startup, measured 2026-11-03.** The lab VM retains 1.5 GiB
of uv packages/environments under the identity's `/root/.cache/uv` volume and 112 MiB of
managed Python under `/root/.local/share/uv`. A cached broker `v0.3.0` tag still resolves its
Git ref over the network: launching an empty Python takes 3.700 s, versus 0.476 s using its
full commit. The tag fails offline despite populated caches; the full commit initializes
offline successfully. Cached scientific dependencies still have to be imported by each new
process: one server import measured 12.457 s (11.639 s attributed by Python importtime),
including analysis 8.432 s and workbench/charts 1.435 s. Later warm initialize samples were
8.820 s through the tag, 2.708 s through the commit, and 2.689 s offline through the commit.
These are sequential samples on one loaded VM, not latency percentiles or an empty-cache test.

The live conversation recorded three 10-second reconnect failures followed by a 30-second
breaker cooldown, although its box registry declares `initTimeoutSec=120`. A real SDK-session
regression reproduces the lost budget at reconnect. Every box process opening, including
reconnect after suspend/recreation, must retain its configured initialization budget through
the existing identity-session boundary. The SDK process lifetime, bounded normal HTTP
reconnect, identity/worker isolation and prohibition on replaying a sent mutation remain.
The broker loads calculation/provider/chart modules only when the corresponding tool needs
them, using Python's native module cache. Its launch source is an immutable full commit so
uv can reuse the existing environment without resolving a mutable Git ref. No second cache
or protocol implementation is introduced. Dated verification records the resulting measurements.

**Broker daily-session consistency, measured 2026-11-03.** At 15:46 UTC on the lab VM,
one real Yahoo frame per ticker was frozen and reused across the existing reports. Risk,
technical and custom retained November 3 for AAPL, ENI.MI and BTC-USD while portfolio
retained November 2. The first two sessions were open; crypto's daily bar had not reached
its next UTC midnight. Tokyo's latest bar was November 2 while metadata named November 4,
so metadata need not describe the latest observed bar. This proves inconsistent selection,
not a correct future calendar or snapshot implementation. The
[follow-up design](docs/superpowers/specs/2026-11-03-broker-complete-sessions-snapshots-design.md)
requires one completed-session default, explicit uncertainty for unmatched latest bars, and
one immutable full-OHLCV acquisition reused by reports without further provider access.
Reuse the existing broker audit store and Aura's identity-scoped `PLUGIN_DATA`; the 0.3.1
broker home selector ignored that variable, leaving its default home ephemeral. Preserve
existing home files with collision checks before upgrading. Do not add another cache engine.

The November 5 acceptance installed broker 0.4.0, packaging `84d01b1` / source `831e466`:
316 offline regressions and real provider acquisition passed. Five report paths replayed
one dataset in fresh provider-forbidden MCP processes, preserving the legacy archive hash;
the actual Aura agent used one snapshot for standard/custom/risk with matching values.
The home selector now honors identity-scoped `PLUGIN_DATA`. Actual installed discovery takes
3.79 s cached online or 2.33 s with uv offline, with 15 tools and no stdout noise. The
conservative metadata policy can omit an already closed latest row; it reports uncertainty
instead of inventing an exchange schedule. These samples do not establish latency percentiles
or a global error/null taxonomy. See the
[acceptance evidence](docs/superpowers/verification/2026-11-03-broker-completed-sessions-snapshots.md).

**Broker functional follow-up, measured November 5.** Snapshot `fe370e40...` on the live VM
excludes November 4 while reporting November 5's close for its retained November 3 bar.
The installed yfinance lazy historical schedule actually includes November 4's regular
start/end (one cached request took 0.124 s). Use that existing dated evidence for unmatched
latest bars and freeze it in new snapshots; never attach another session's end to a bar.
Preserve old immutable replays and conservative fallback where evidence is unavailable.
Real stdio MCP also reproduces the four-pane limit with chart=false, missing SMA1000
warmup diagnostics, duplicate SPY/SPY warnings and internal paths in missing-record errors.
The amended design/plan scopes their correction without implying independent formula,
fault/load or operational production acceptance.

The 0.4.1 follow-up is verified on the VM: source `e059c52`, packaging/tag `9d5d637`,
339 offline tests, lint/build and both broker CIs green. New AAPL/SPY acquisition includes
November 4 with its November 4 regular close; old report and legacy archive hashes remain
unchanged. Chart=false accepts five lower groups, SMA1000 has a precise warmup warning,
identical SPY/SPY warnings appear once and missing records hide internal paths. Three Important
review findings have RED-to-GREEN regressions: historical overnight association, exchange-local
dates and completion evidence for all retained rows. Unproven historical overnight mappings
remain conservative. Actual installed discovery takes 2.80 s cached / 1.28 s offline. The real
agent's tool checks passed; its initial answer was interrupted coincident with an external Aura
restart, then same-thread continuation and a focused reread completed delivery. This does not
establish uninterrupted operation. Full
[follow-up evidence](docs/superpowers/verification/2026-11-05-broker-functional-followup.md)
keeps that boundary explicit.

**Self-installing box servers replace the install line, 2026-09-26.** Following that
measurement, `runtime.install`, its record, lock and `--install` were removed: a box server
declares a pinned command that fetches itself, as LibreChat's do, and gets
`runtime.initTimeoutSec` (default 30 s, at most 600) for its first start at the mount, at each
identity's first session and at the install verification. A docker test mounts a server whose
every start takes 12 s under a 10 s mount budget and serves a second identity's first call; with
no init timeout it fails at the mount. The first real run then found that a self-installing server
may print to stdout: `mcp-server-fetch`'s first `fetch` ran `npm install` and wrote seven lines
there, and the go-sdk ends a session on the first line that is not JSON, while the TypeScript SDK
LibreChat uses reports the line and keeps reading. Box sessions now drop and log such lines. On the
production registry with empty caches the server was added in 3.3 s and its first call answered in
4.1 s, then 1.0-1.2 s. The paragraph above on per-identity install is superseded. Not covered: local
host stdio servers have the same stdout intolerance and are unchanged.

**Host stdio servers get the same stdout filter, and their children are reaped, 2026-09-26.**
Measured against the go-sdk's `CommandTransport` (v1.8.0): a host server that printed one line of
npm output before answering lost its session at `initialize` ("invalid character 'a' looking for
beginning of value"), and a child it had forked (`sleep 300 &`) was still running after the session
closed, although `procgroup.SetProcessGroup` makes every server lead its own group for exactly that
(D-10): nothing ever signalled the group. `CommandTransport` pipes stdout itself and hides its
connection, so `internal/mcp/stdio_command.go` replaces it: the same pipes read through the box
path's `protocolLines`, and the spec's shutdown ladder (close stdin, 5 s, SIGTERM, 5 s, kill) with
the kill, and a context cancel, taken by the whole group, which is also killed after a clean exit.
Both tests fail against the previous code (negative controls). Not shown: that any server mounted
today prints to stdout; the process-group kill on Windows (`taskkill /T`) is not exercised.

**An install validates its declaration before the handshake, 2026-09-26.** A box server declared
with a secret-shaped env (`GITHUB_TOKEN=ghp_...`) was started in the installing identity's box by
the install's verification, with the secret in its environment, and only then refused by the
save's validator: a unit test with a recording launcher saw the box started with that env.
`prepareAndVerify` now runs the save's validation (`mcp.ValidateManagedServer`) first, for the CLI
and the cockpit alike. The cockpit install then gained what `aura mcp add --box` had: a custom
stdio server's `runtime` (`local` or `box`) and `initTimeoutSec`, with `--init-timeout` added to
the CLI so the previewed command is one it runs. Not shown: an install from the cockpit against a
live box; the handler, builder, form and CLI are unit-tested.

**The chat shows the live view itself, after a model skipped the skill, 2026-09-27.** On the lab
VM an operator asked Aura (`gemma4:31b-cloud`) to open YouTube so they could sign in. The model saw
`browser-aura` in its installed skills, reasoned that listed meant loaded, and never called the
`skill` tool. It opened the page with no `session` and no `restore`, so agent-browser used its
`default` session and saved nothing, and it told the operator to sign in without a link. Asked for
the link "as per /browser-aura", it answered with the page's own URL. The handoff therefore no
longer waits on the model. Under the latest turn's last message, the cockpit shows the live view of
the session that turn left open: the session of its last settled `browser__agent_browser_*` call,
`default` when that call names none, and nothing after a `close`. A replayed turn arrives as one
assistant message per model call, so the turn is every message after the user's last. Only the
latest turn shows a view, because the server keeps one viewer per session. `/browser/<session>`
stays for other channels. The same run found Google's sign-in refusing the box browser: through
the live view the operator reached `accounts.google.com/v3/signin/rejected` ("Couldn't sign you
in"), and the box's Chromium reports `HeadlessChrome/151` with `navigator.webdriver = true`. Not
shown: the chat view on the VM or on a phone (it is tested in jsdom through the real runtime and
snapshot replay), and a login made without `restore` surviving a box suspend.

**The box browser stops announcing automation, measured 2026-09-27.** Three sessions in the same
box took Google's sign-in page and a made-up address. The stock launch was sent to
`signin/rejected` ("This browser or app may not be secure"). Two launches passed the email step,
reaching "Couldn't find this account", so Google looked the address up. One was headless with
`--disable-blink-features=AutomationControlled` and a Chrome user agent, and read
`webdriver=false`, `Chrome/151`. The other was headed under the box's Xvfb with the same flag and
no user-agent override. The operator then signed in to YouTube with their own account through the
live view, password and second factor included, on a session launched headless with the flag,
the user agent and `restore`. Afterwards the page had the account avatar and no sign-in link,
Google's session cookies were set, and the encrypted state was saved. The entry point now starts
every browser that way. The user agent names the Chromium the image ships, read from the binary at
build time, and the image contract fails when the page sees `navigator.webdriver` or a headless
user agent. It failed on the image before this change and passed on that image plus the new
layers. Headless was chosen over headed because agent-browser exempts headed browsers from its
idle shutdown, and a box has room for few browsers. Wirasm/helm#374 reports the same refusal from
a spoofed user agent plus a debugging port, and a plain Chrome that signs in. The login did not
survive a box recreate: reopened with `restore` in the recreated box, the page showed "Sign in"
and Google's `SID`, `SAPISID` and `LOGIN_INFO` cookies were gone. That open then saved the
signed-out state over the old one, so whether the saved state lacked the cookies or Google
refused them in a new browser is not known. Not shown either: Google's later re-checks, other
sites' bot defences, and whether the user-agent override is needed once the flag is set.

**Browsers on real sites: the box's pids, not its CPU, measured 2026-09-27.** An agent turn on
lastampa.it opened the site in 49 s, then read, clicked and read again in 0.08-0.24 s each.
The live view was not the slow part: from the cockpit, a wheel event showed a scrolled frame
in a median 42 ms and a key a new frame in 51-79 ms. A browser on a real site holds about 200
pids and 400 MB. YouTube and lastampa.it open together kept a box at 398 pids and 783 MiB. A
third browser took it to 560-594 pids: at the 512 cap its launch hung for 153 s and failed,
and the whole box refused every exec, `shell_exec` included, until the third daemon was killed
from the host. The default cap is now 1024 pids. CPU and memory stay at 2 CPUs and 2 GiB. With
4 CPUs the box was no longer throttled, but lastampa.it still took 30-60 s or timed out. The
slow loads came from the lab VM's network, not the box: the same image and script loaded the
site to `domcontentloaded` in 16-20 s on the VM, in a plain container too, with no egress
sidecar and no limits. On the workstation's Docker they took 0.7-0.8 s. On the VM, DNS
answered 30 names in 0.1 s and a 10 MB download ran at 12 MB/s, while Chromium waited 19.4 s
for the page's main document, which curl fetched in 0.43 s. Idle browsers now close after 10
minutes instead of agent-browser's hour. On the box, a 15 s timeout closed an untouched browser
within 25 s. The same timeout kept a browser alive for 32 s while the live view sent a key
every 5 s, so an operator signing in is not cut off. Not shown: why Chromium is slow on the
lab VM's network, an appliance's page loads, and four heavy browsers together under the new
cap.

**Five browsers in two minutes exhaust a box; the bridge keeps three, measured 2026-10-10.** On
the lab VM, the ten turns of the tool-policy acceptance (`web_search` denied, gemma4:31b-cloud
through Ollama, one conversation per question, about 25 s apart) sent the agent to the browser
in eight. Each of those turns loaded the `browser-aura` skill, which says to keep one session
per site and close it when done, then named a new session (`weather`, `finance`, `news-it`,
`movies_it`, `strikes_check`, ...) and closed none. Four browsers were still up under the
10-minute idle shutdown when the fifth launched, 131 s after the first. Its open timed out after
27 s, and the next launch died with `pthread_create: Resource temporarily unavailable`. The
box's cgroup counted 136 forks refused at its 1024 pids (`pids.events`), and its memory reached
the 2 GiB cap 2403 times, with no OOM kill. Then `agent-browser mcp` itself panicked (`failed to
spawn thread`): the call ended in EOF, the bridge's redial failed in the box (`rm -rf "/skills"
exited 128`), and all seven browser calls of the last four turns failed. Each browser closed
afterwards gave back 137-263 pids and 178-868 MiB, ANSA's the most. The box recovered by itself:
the idle shutdown closed each browser about 10 minutes after its last call, and two
`agent_browser_close` calls the operator asked for freed two sooner.

The bridge now keeps at most three browsers per box: a call on a fourth session first closes the
one used least recently, never one the operator holds in the live view (the call is refused if
they hold all three), and its result says which. agent-browser lists its sessions only in its
`state` MCP profile, which would also mount its cookie, auth and state tools for the model, so
the list is the bridge's own; a browser the box already shut down stays on it until it is the
one closed, which is then a no-op. The rule also rides on the tool that starts a browser:
`agent_browser_open`'s description says what a session costs and to close it, and every open
that succeeds ends with its session's name and the close tool. Idle browsers now close after
three minutes (`AGENT_BROWSER_IDLE_TIMEOUT_MS=180000`). Replayed on this timeline, three minutes
alone would not have prevented the failure, because all four browsers were inside it when the
fifth launched. The cap bounds the pids at about 850 of 1024 with three of the heaviest pages
measured, which would still fill the 2 GiB. Not shown: whether a model closes its sessions
because of the new lines; whether a live view watched without input survives three idle minutes
(on 2026-09-27 only a key every 5 s was measured); browsers started through `shell_exec`, which
the bridge does not see; and how many browsers an operator keeps open in real use.

Measured on `2d9b88151` the same afternoon, with the same model:

- **The cap.** A turn that asked for four sites in four sessions ended with three browsers. The
  bridge closed the oldest to make room, and all four titles came back with their opens.
- **The box,** with that turn and the ten policy questions again, sampled every 10 s: at most
  3 browsers, `pids.peak` 625, no refused fork, `memory.peak` 1204 MiB, and memory never at
  its cap.
- **Idle shutdown.** Each browser closed 3:00-3:10 after its last call.
- **Closes.** The model closed none of its seven sessions, though every open's result named
  the close tool. The bridge's list therefore lags the box: three of the cap's closes were
  no-ops on browsers the idle shutdown had ended, and the model was still told it had closed
  them.
- **The live view.** A session the operator took over in the live view was still up 4:11 after
  the agent's last call.

Not shown: a passive viewer with no input past three minutes; a second model.

**Chrome no longer signs itself in, measured 2026-09-27.** After the operator signed in to
YouTube through the live view, Chrome's account consistency (DICE) opened `chrome://signin-error`
and a new tab beside the page. From 13:11 the session's daemon answered no command: a snapshot
was cancelled mid-way, then three opens and a `get_title` timed out at 60 s. The daemon kept
autosaving the state all along. Closing the two tabs over CDP did not free it, and neither did
SIGTERM; SIGKILL did. The box image now carries the policy `BrowserSignin: 0`, in the directory
Chrome for Testing reads, `/etc/opt/chrome_for_testing/policies` and not Chrome's
`/etc/opt/chrome/policies` (`components/policy/core/common/policy_paths.cc`). Driven through
agent-browser, `chrome://policy` lists it, and `chrome://signin-internals` reports "Account
Consistency: None" instead of "DICE". The image contract checks that row: it failed on the edge
image and passed on that image plus the policy layer. The same run showed why a Google login
does not outlive its browser. Every launch uses a fresh profile under `/tmp`, and after a
restart with `restore` only `__Secure-1PSIDTS` and `__Secure-3PSIDTS` came back, with `SID`,
`SAPISID` and `LOGIN_INFO` gone and the page signed out. Not shown: that those two tabs are what
hung the daemon (it takes a real account to reproduce), and a Google login kept by a persistent
profile.

**A persistent profile per browser session keeps the login, measured 2026-09-27.** The operator
signed in to Google through the live view on a session whose Chrome ran on agent-browser's own
persistent profile (`--profile`, a directory on the workspace volume) instead of a fresh one under
`/tmp`. On the lab VM box the account stayed signed in, with all 24 Google cookies (`SID`,
`SAPISID`, `LSID` and `__Secure-*PSID` among them), in three cases: with the browser alive; after
Chrome was closed and relaunched on that profile; and after the box container was restarted,
killing Chrome rather than closing it. In the last case the page showed a sign-out link and no
"Sign in". `restore`, which replays saved cookies into a fresh profile, had brought back only the
two `*PSIDTS` cookies. Hermes Agent also keeps logins in a profile directory that outlives the
browser: a copy of the user's own Chrome profile, or Camofox's per-user one. LibreChat has no
browser of its own. After the login the profile took 33 MB, 25 MB of it caches. Three constraints
came from agent-browser, not its README:

- launch options are hashed per command (`launch_hash`, `cli/src/native/actions.rs`). A call of the
  same session without `--profile` therefore relaunches Chrome on a temporary profile without a
  word, and the page goes back to `about:blank`. This happens through the CLI and through
  `agent-browser mcp` alike, so the profile has to ride on every call, not only on `open`;
- two sessions on one profile directory cannot run together: Chrome's `SingletonLock` aborts the
  second. With one directory per session, they ran side by side;
- `agent-browser mcp` runs each tool call as a child of its own binary, so the box's entry point
  never sees a call's session. The MCP schema has no `profile`, but all 29 tools take `extraArgs`.
  `--profile` appended there left free text untouched: `fill` and `type` with `--profile` inside
  the text typed it as given.

The bridge therefore gives every `browser__agent_browser_*` call `extraArgs: ["--profile",
"~/profiles/<session>"]`. It sets `session` to `default` when the call names none. It refuses the
call when the name is not 1-48 letters, digits, `-` or `_`, and when the model passes its own
`--profile`. agent-browser expands `~` against the `HOME` the entry point sets, so the directory
layout stays in the image. The entry point gives CLI calls the same directory, and the skill no
longer asks for `restore`; the `restore` advice in the paragraphs above is superseded. This design
is itself superseded by the 2026-12-16 paragraph below: agent-browser 0.45 refuses the `--profile`.

A box killed with its browser leaves the profile's `SingletonLock` behind, naming the container's
hostname and Chrome's pid. With the same hostname, Chrome takes the lock over, even when that pid
now belongs to another process. With another hostname, it refuses the profile as "in use by another
Chromium process on another computer". A recreated box would hit exactly that, since its hostname
was the new container's id. Boxes are now created with one fixed hostname, `aura-box`, and
`Resolve` recreates a box with any other. It is not the box's name, because the name carries the
identity id and Docker refuses a hostname over 64 bytes ("is too long (maximum 64 bytes)"), which
the integration tests' identities exceed. Not shown: that the login lasts for days, since
Google may end it for other reasons; a stale lock whose pid now belongs to another Chrome; how far
a profile's caches grow; and what `restore`, which the tool schema still offers, does on top of a
profile.

**agent-browser 0.45 keeps the login through `restore`, not `--profile`, measured 2026-12-16.**
- **What broke.** From 0.45, `agent-browser mcp` refuses `extraArgs` that set global flags that
  change file, network or policy access ("Tool arguments may not set --profile; configure it in
  the MCP server's environment or config"; docs `commands.mdx` at v0.45.1, "MCP"). Since the image
  moved to 0.45.1 on 2026-12-15, every `browser__agent_browser_open` failed on the lab VM, and the
  agent could not open a page.
- **Why not the server's own profile.** The server's environment or config can set one profile
  only, while one directory serves one session at a time (the `SingletonLock` above).
- **What was measured.** In the operator's browser box on the lab VM, with agent-browser 0.45.1
  driven through `agent-browser mcp call`, `AGENT_BROWSER_RESTORE` was set in the environment and
  there was no profile. The operator signed in to their own Google account through the live view.
  In each of three cases `restoreStatus` was `loaded`, and myaccount.google.com showed a sign-out
  link and no sign-in link:
  - after `close` and a new `open`;
  - after the daemon was killed with `kill -9`;
  - after the box container was restarted.
- **The state on disk.** After the restart the session held 24 distinct Google cookies, `SID`,
  `SAPISID`, `LSID` and `__Secure-*PSID` among them: the set the persistent profile kept on
  2026-09-27. The state lives on the workspace volume, saved as
  `.agent-browser/sessions/v2@.<key>.<session>.json.enc`, encrypted with the key the entry point
  already exports, mode 0600.
- **One key per session, measured the same day.** A launch loads the newest file for its restore
  key, whatever session saved it (`find_auto_state_file`, `cli/src/native/state.rs` at v0.45.1).
  In the browser box, two sessions `alpha` and `beta` each set their own cookie, `beta` saved
  last, and both were closed. With one key `aura` in the environment, the reopened `alpha` came up
  with `beta`'s cookie. With `restore: true` on each call and no key in the environment, each
  session saved to `v2@.<session>.<session>.json.enc` and came back with its own cookie.
- **What changed upstream since September.** The 2026-09-27 run of `restore`, which brought back
  only the two `*PSIDTS` cookies, no longer holds: since then upstream rewrote its state format
  (`v2@`) and the restore path.
- **The change.** The bridge sends `restore: true` on every `browser__agent_browser_*` call
  instead of the `--profile` `extraArgs`, so the key is the session's own name. It still fixes the
  session, and the model can set neither `restore` nor `extraArgs`. The entry point sets no restore
  key.
- **Not shown:**
  - that the login lasts for days;
  - sites that keep their login in IndexedDB or a service worker, which `restore` does not save;
  - a box removed and created again rather than restarted, though the file sits on the same volume;
  - more than two sessions saving at once.
- **Left behind.** Logins kept in the old per-session profiles are not carried over, so each needs
  one new sign-in. The old `profiles/` directories stay on the browser volumes, which the shell
  box cannot reach.

**agent-browser 0.38.2 keeps reading Chrome's stderr, measured 2026-10-06.** 0.38.1 pipes
Chrome's stderr and stops reading it once the browser is up; upstream #2003 reports Chrome
freezing when a log line meets the full 64 KiB pipe. In the box image under 0.38.1, that pipe held
5.4 KB unread after launch and 8.3 KB after five navigations, mostly TLS handshake failures and
D-Bus errors. Under 0.38.2 the same sequence left it at 0. The image now pins 0.38.2: the tarball
matched the registry's sha512 integrity, and the tarball and both binaries are sha256-pinned. The
image contract and the whole `docker_integration` tier pass on it. Not shown: a browser actually
frozen by a full pipe, which no run here reached, nor whether that freeze is what an operator saw
as an unresponsive live view. The release's other changes (auth vault controls, chat mode, Kernel,
Browser Use) were not exercised, and its `/dev/shm` detection changes nothing here: 0.38.1 already
passes `--disable-dev-shm-usage` to a browser running as root, as the box's does.

**The operator takes the browser over, decided 2026-10-09 at `d72a764`.** Read against
OpenDots' Dot computers (CopilotKit, MIT, released 2026-10-01): taking over pauses the agent's
input while the person clicks and types, and after release the agent must take a fresh
snapshot before element actions resume. Aura's live view has no such state. Measured in the
tree, not on a live box:
- the relay forwards every allowed viewer event to the browser as it arrives
  (`docker/aura-sandbox/browser-relay.mjs`), and the input route checks only that a viewer
  stream is open (`handleBrowserInput`, `internal/agui/browser_live.go`);
- nothing on the agent's call path reads the viewer registry: `browserViewers` is named in
  `server.go` and `browser_live.go` alone, and the one browser-specific hook on that path,
  `withBrowserProfile` in `internal/agent/mcptools/bridge_call.go`, rewrites the profile
  argument only;
- so a viewer's click and the agent's `agent_browser_click` reach the same Chromium with no
  order between them, and the `@eN` references the agent holds survive the operator's
  navigation in its context while the page has renumbered them. The browser skill advises a
  new snapshot after anything that navigates, and the 2026-09-27 run above shows a model
  skipping the skill.

The decision: control of a session is explicit and belongs to one viewer. "Take over" on the
live view holds it; "release", or the end of that viewer's stream, gives it back. While held, a
`browser__agent_browser_*` call on that session that the recipe grades as a write is refused at
once with an error naming the session and the operator, never paused and never an approval;
reads still run, so the agent can confirm the page after the handoff. After a release, the
first call on the session that carries a `selector` is refused until a snapshot of that
session has succeeded, and the error says so. The chat's inline view and `/browser/<session>`
share the control. Design: `docs/superpowers/specs/2026-10-09-browser-takeover-design.md`.
This reading does not measure the race itself on a live box, which read tools renumber
references (`snapshot` does; `read` and `screenshot` are not measured), nor how a model answers
the refusal; those are the lab-VM acceptance in the design.

**The live view fits the screen it is on, and control is a press, measured 2026-12-31**
(`docs/superpowers/verification/2026-12-31-browser-view.md`). On the phone the view was a 1280-pixel page shrunk to
a quarter, a finger did not scroll it, and a stray tap took control. Design:
`docs/superpowers/specs/2026-12-31-browser-view-design.md`. What the engine (agent-browser 0.45.1) does:
- resizing the open page through the daemon's own `POST /api/command` takes 5-84 ms, and the page reflows; a viewport scale
  gives no sharper frames, `--force-device-scale-factor=2` with `AGENT_BROWSER_STREAM_MAX_WIDTH=1600` and `…_MAX_HEIGHT=3200`
  does (720 pixels for a page 360 wide). Each viewport is asked at scale 2, the browser's own: at 1 another site's frame is laid
  out twice as wide as its box, and a captcha in it is cut and missed by the finger;
- `input_touch` scrolls with the page's own momentum and focuses a field;
- watching does not keep the browser alive, a command does; and it saves the sign-ins only after two seconds without a
  command, so the page's fields are read every 500 ms while it is used and every 2.5 s when it is not (at a constant 500 ms: no
  save in 12 s, against 5). After ten minutes without input the reading stops, and its own three minutes close the browser;
- a new stream client is first given the last frame the stream ever had: the picture in the chat waits for one sent while the
  stream says `screencasting`;
- a browser with a window gets a page of 620 x 197 at that scale and never closes when idle: `headed` is no longer an
  argument the model may pass.

**This amends the 2026-10-09 paragraph above:** input no longer takes the hold. `POST …/input` answers 409 `not_in_control` until
"Prendi il controllo" was pressed, and names its viewer. The end of the viewer's stream no longer gives the page back at once: a stream that
drops keeps the control and the size for two minutes, and a new stream of the same person inherits them; X and "Riconsegna" give it back at once.
On the phone (20:34-20:47) a minute in another app, ten seconds with no network and a restart of the app all found the page still held.
Everything waiting goes in one post, up to 200 events: with one post for each event a suggestion of ten letters arrived 3.1 s after the tap, now 0.13 s. It supersedes the element of 2026-09-26: the drawn window, the clicks and the coordinates are gone.
A password field of the page is typed through a hidden field that is not offered to the phone's password manager, which would have
offered the password of Aura's own address. Not proven: Apple devices, a sign-in made by a person in the view, a phone on a
mobile network.

`web-artifacts-builder` is a native, on-demand skill shipped in the binary,
including scripts, component archive and license. Bootstrap exports native
resources to the same `/skills/<name>/` path used by the sandbox; a catalog entry
without executable resources is incomplete. The sandbox image carries a prepared
React/TypeScript/Tailwind/shadcn/Vite/Parcel project and pnpm. Normal initialization
copies this dependency tree and needs no registry access. The shipped calendar
and panel components use tested compatible dependency versions.

The native bundle command checks the full TypeScript/Vite project before Parcel,
then runs Playwright smoke checks at desktop/mobile sizes on the candidate HTML.
It publishes `bundle.html` only after success and removes an older bundle when a
rebuild fails. Screenshot review, requested interaction assertions and source-data
accuracy remain explicit author responsibilities. The offline image contract
exercises initialization, complete build, bundling, browser rendering, calendar,
resizable panels, a state-changing button and stale-output rejection.

File operations enforce name, boundary, symlink and regular-file rules. Archive entry
names are metadata and cannot choose a host path. Staging uses exclusive creation and
private permissions. Lexical path containment alone does not contain a tree.

Background shell completion returns to its conversation without indefinite manual
polling. Cancellation targets the process group with bounded cleanup and visible
failures. Reuse supported subprocess/runtime mechanisms before building alternatives.

A woken turn is a run an open cockpit can see (2026-10-04). Measured on the local stack
with a scripted model: a tool call moved to the background woke its conversation 45 s
later, and a tab that had stayed open on that conversation still showed nothing of the
woken turn 10 s after it finished; a reload showed it. Polled every second through the
wake, `GET /api/conversations/{id}` never carried a `live_run_id`, and the conversation
stream (`/api/conversations/{id}/swarm/events`) announced only the first turn's run,
`running` then `finished`. The background-completion dispatcher drove the woken turn
through the runner alone, so the turn was in neither place a tab looks for a run it did
not start. Shell and video wakes go through the same dispatcher. A coordinator's
continuation after its workers report never had the gap: `ResumePendingSteer` starts it
as a detached run. A wake now starts the same way. It waits for the conversation, registers
a run, and lets the runner push and answer under the lock it already holds, so the steer
is still pushed only once the lock is held. A wake that finds the run registry full runs
unobserved, as every wake did before, rather than not at all; so does every wake with
`AURA_AGUI_RUN_DETACH` off, which builds no registry.

Verified the same day with the committed `background-shell-completion-real.spec.ts`, its
prompt answered by a scripted model instead of a real one. Before the change the wake ran
and answered, and the open tab still showed no answer after 90 s; after it the tab showed
the answer with no reload and no request of its own. A probe that held the woken turn open
for 4 s saw `live_run_id` name the wake's run throughout, saw the tab attach through
`GET /agent/runs/{id}/events`, and found the turn rendered once, exactly as after a reload.
The first measurement, repeated (a tool call moved to the background, woken 45 s later),
showed the woken turn in the open tab once, with no reload. The cockpit needed no change:
the coordinator frame, the conversation refetch and the reload-attach it reacts to were
already there for the coordinator's continuation.

This does not establish:
- a real model's woken turn: only the scripted one ran;
- a video wake in the cockpit: only shell and tool-call wakes ran, and a video wake reaches
  the same host through the same dispatcher;
- the full-registry fallback on a live stack: it is unit-tested only.

Web search uses the configured service. Fetch enforces URL/redirect limits, SSRF
protection, MIME handling, response caps and readable extraction, including supported
non-HTML. Documents, pages, attachments and delegated output remain untrusted data.

One classifier, `internal/netguard`, decides which addresses web_fetch, the MCP transport
and the browser URL check may reach (2026-10-26). Reading Karakeep's denylist led to a probe
of the code (`docs/karakeep-behaviours-2026-10-26.md`, K1):
- **Two copies in `internal/web` and `internal/mcp`** let through an IPv4 address carried in
  IPv6. The metadata address as `64:ff9b::a9fe:a9fe` (NAT64) or `2002:a9fe:a9fe::1` (6to4)
  passed the gate. The `aura` binary then dialed it and failed only as `http_error`, because
  the container had no IPv6 route.
- **The same copies let through Teredo**, and the IANA blocks marked not globally reachable:
  TEST-NET, benchmarking, `240.0.0.0/4` and broadcast.
- **The browser check also let through** CGNAT and `0.0.0.0/8` literals.

The rule now:
- **A carried IPv4 is judged as itself.** A DNS64 answer for a public site stays dialable.
- **Every IANA special-purpose block marked "Globally Reachable: False" is refused**,
  including all of IPv6 outside `2000::/3`.
- **`192.0.0.0/24` and `2001::/23` are refused whole**, Teredo included.
- **Under the MCP dev profile**, the metadata block also covers the carried forms.

The file is a critical mutation scope, `ssrf`, at 30/30 killed when measured.
`scripts/ssrf_smoke.sh` now blocks six targets with the real binary.

This does not establish:
- a request through a real NAT64 gateway or 6to4 relay;
- a network-specific NAT64 prefix, which no address check can recognise;
- whether the lab VM's networks carry IPv6;
- the egress floor's own gaps (IPv4 only, the metadata address as a `/32`, no CGNAT), which
  are read from `egress.go` and unchanged.

A real conversation on the lab VM (2026-10-07, "Caratteristiche motore Siemens
1FK22064AF001MA0", gpt-5.6-sol) answered a part-number question from search snippets
because three of its four fetches failed. Each failure was then reproduced from the VM's
own egress with a Go client built like the hardened transport (custom dialer,
HTTP/2 forced), two requests per variant:
- SiePortal (Akamai) and PARTcommunity (Cloudflare) answered 403 to the pinned
  `Chrome/120` User-Agent. A current `Chrome/154` UA alone still drew 403, and so did the
  browser header set (`Accept`, `Accept-Language`, `Sec-Fetch-*`,
  `Upgrade-Insecure-Requests`) alone. Both together drew 200 on 2 of 2 at first. Two
  later series of 10 per site showed how far that holds. The old UA drew 403 on all 20
  requests. SiePortal served the new UA and headers 10 of 10. The first series drew 18
  of 20 across both sites; in the second, PARTcommunity drew only 4 of 10. Cloudflare
  scores the client, and repeated probing from one address lowers the score. The
  PARTcommunity page, when served, carried the specification. SiePortal returned a
  31,526 B JavaScript shell with no specification in it, so no fetch without a browser
  can read it.
- The RS datasheet answered 200 `application/pdf` (168,726 B) to every variant and died
  at the MIME allowlist. The `pdftotext` already in the aura image read it in 34 ms
  (1 page), including weight, inertia, maximum speed and currents the answer lacked.
- Wikipedia, br-automation.com, reddit.com and a distributor page kept answering 200
  under the new header set.
- `aura.tool_invocations` recorded all three failures as `status='ok'` with no error,
  because web errors travel inline to the model, so the ledger could not count them.
- The answer cited `[3]` twice for claims its snippet does not make. `[3]` was the
  SiePortal page that had refused the fetch, and the source list gave no sign of that.

Fetch therefore sends the current UA with the browser header set. A `application/pdf`
response is read through `pdftotext` under the same body cap and deadline. A page whose
markup is all script and no readable text answers `javascript_required`, so the model
knows a browser is needed. A source whose fetch failed is listed as not read. An inline
web error is recorded as `status='error'` with its sanitized code. SearXNG is pinned
from `ghcr.io`, and the updater removes the superseded tag of the same image whatever
registry served it.

This does not establish:
- that the header set survives a WAF policy change: each answer is that day's policy;
- a dependable read behind Cloudflare: the header set raises the odds and does not
  guarantee a 200;
- PDF extraction beyond text: a scanned PDF still yields no text without OCR;
- the gpt-5.6-sol latency: 53 of the turn's 62 s were model time, 46 s of it reasoning
  clamped from `none` to `low` because the plan catalogue offers no lower effort. No change
  is made there.

The same day, after about 45 minutes without probes from the VM, the refusals were
measured again with the same Go client:
- PARTcommunity served the new UA with the header set on 8 of 8 requests 20 s apart, and the
  old UA with the header set on 2 of 2. The 4 of 10 above came from probing one address
  for minutes.
- The original conversation's request shape, the old UA without the header set, drew
  403 on 2 of 2 with `cf-mitigated: challenge` and Cloudflare's "Just a moment..." page:
  a managed challenge, not a block.
- SiePortal's 403 to the old UA is Akamai's plain "Access Denied" page, with no challenge
  in it.
- agent-browser, run from the sandbox image with Aura's entry point (automation flag off,
  the image's Chrome UA), opened both pages from the same address without a challenge.
  SiePortal rendered in 21 s to 3,730 characters carrying 12 Nm, 2.85 kW and 1.72 kW;
  PARTcommunity in 16 s to 7,092 characters carrying 9.1 Nm, 12 Nm, 2.85 kW and 1.72 kW.
- The system prompt's deferred families named no browser, and no browser tool appears in
  `aura.tool_invocations`, although the browser MCP was mounted with 29 tools.

So a fetch refused with `cf-mitigated: challenge` answers `http_error` with reason
`bot_challenge`. The web family line names the browser as the way to read a page that a
fetch cannot: one that needs JavaScript, answers with a bot check, or refuses the fetch.
It also tells the model to ask the operator to complete a visible human check in the
browser's live view, never to solve one itself. The handoff follows OpenBot's
`agent-computer/src/challenge.ts`, which detects the challenge and hands control to a
person.

Live on the lab VM at `7705df13e`, the same day, with the same question and model:
- The turn read SiePortal as `javascript_required` (324 ms) and Siemens Industry Support
  as a page (964 ms). The ledger recorded its two failed fetches as `status='error'` with
  `javascript_required` and `http_error status 403`.
- Every citation was backed. `[1]`, the SiePortal page listed as not read, was cited only
  for "active product", which its snippet states. The 5,800 rpm maximum speed, missing
  from the first answer, was cited to a snippet that states it.
- Asked to read the RS datasheet by URL, a second turn fetched the PDF in 622 ms and
  answered 8.9 kg, 15.1 kg·cm² and 5,800 rpm, as the datasheet states.
- The turn still took 63 s and billed 134,436 input tokens, 11,136 of them cached.
- A third turn asked what the SiePortal page says. web_fetch answered
  `javascript_required`, and the model loaded the `browser-aura` skill and the browser
  tools. It opened the page in 4.5 s, read it, closed the browser, and answered from the
  rendered page: the product data, the 8.9 kg net weight, the packaging size, "Active
  Product" and the order-status notice. The turn ran from 10:26:50 to 10:28:05.

This does not establish:
- the bot-check route: no live turn met `bot_challenge`, so the switch was seen only from
  `javascript_required`;
- a challenge inside the browser: none appeared, so the handoff path ran nowhere.

**2026-12-22: the right slot's base is the Aura panel, and approval cards live in the thread.**
Measured on the lab VM on 2026-12-21 and 2026-12-22, in the operator's cockpit
(`docs/superpowers/verification/2026-12-21-aura-panel.md`):
- **Base tenant.** On a desktop the slot opens with the panel. An artifact list or viewer
  replaces it and closes back to it. Collapsing it survives a reload. Below 64rem it does not
  open by itself.
- **No bell.** What waits for the person is in the panel's Da decidere. Tool approvals and
  WhatsApp message drafts from other conversations were seen there, each approval titled in its
  tool's own words. The panel's head counts them next to Aura's presence.
- **Cards in the thread.** A pending card is read at full height in the conversation's own
  scroll. A 24-line mail showed every line, and the card opened at its top in a new chat, after
  a reload, from Da decidere, and for a reader who was up the thread when it came. A reader who
  then scrolls away is not pulled back. Without a card a conversation opens at its last message.

This does not establish:
- a real phone: narrow widths were measured in an iframe. On an earlier build one load at 390 px
  opened 220 px past the card's top; four loads on the last build opened at it;
- another identity's panel in the browser: isolation rests on the two-identity integration tests;
- a mark outside a collapsed panel for a decision waiting in another conversation: there is none
  until the conversation list gets its amber dots.

**2026-12-22: web_search answers through 4get, two engines deep, and SearXNG has left the stack.**
Measured on the lab VM with ten queries, seven general and three news from the last week
(`docs/superpowers/specs/2026-12-22-4get-replaces-searxng-design.md`):
- SearXNG answered all ten in 0.28-2.59 s. Five of its 35 top-five general results were links with
  no host, no news result in the top five had a date, and "sciopero treni dicembre 2026" found
  nothing about Italian trains.
- 4get (`luuul/4get` 1.0.69), through DuckDuckGo, answered all ten in 0.46-0.97 s, with 27-30 news
  results per query, all dated within 8 days, in 32 MiB against 229.
- Through 4get, a query holding `:`, `"`, `@` or "email" reads DuckDuckGo's plain HTML page, which
  gave a CAPTCHA to 8 of 13. Startpage answered 24 of 24, and every `site:` result was on its site.
- As a news fallback Brave answered on topic and dated, with some links that have no host and
  without honouring the period. Startpage's news were off topic in Italian.

So a general search asks DuckDuckGo, then Startpage. One with a domain, or holding any of those
four, asks them the other way round. News asks DuckDuckGo news, then Brave news. The second engine
runs only when the first fails. A result with no host is dropped, and so is a news article outside
the period asked for or with no date. When both fail, the search is `web_search_unavailable`.
SearXNG left the stack the same day, on the operator's word, without waiting for the 72-round soak
that was to gate it: 2 rounds had run, and all 30 searches had answered. An update removes its
container and images from an appliance (`retire_searxng`). `SEARXNG_SECRET` stays in the `.env`: an
earlier `compose.yaml`, put back by hand or by an older image, fails every command without it.

When the period drops every article the engine found, the search is `web_search_unavailable`
(`nothing_dated_in_period`), not an empty list, and it is not cached. The review of the change found it:
4get reads DuckDuckGo's HTML page for a query with a domain and gives its results no date, so with
Startpage refusing, "last week's news from ansa.it" read as "nothing found".

This does not establish:
- that DuckDuckGo keeps answering 4get for days: it suspended SearXNG after a few queries on
  2026-11-29, and these are one morning's queries from one public address;
- the same results from an appliance's own network.

**2026-12-23: approvals of one step share a card, and a turn's work is one line.**
Measured on the lab VM on 2026-12-22 and 2026-12-23, in the operator's cockpit
(`docs/superpowers/verification/2026-12-22-compact-cards.md`):
- **The card shows the values and nothing else.** A 24-line mail fits in 628 px, buttons included.
  "Approva una volta" answers in one click; longer permissions are in the menu beside it.
- **Several approvals, one card.** One request is open at a time, each with its own answer: there
  is no "approve all". A line takes no answer for its first 600 ms, however it opened. Before that
  pause a double click on a closed line approved a mail unread in 18 of 30 tries on mocks; on the
  VM the second click, 27 ms later, landed on the button and nothing was sent.
- **One line for a turn's work,** closed by default: the time, the tool calls, and every outcome
  that is not a success. Reasoning has its row and is not counted. Tools have names in words, and
  an MCP tool the title its server declares.
- **The history is read again at the end of every run and after an answer.** It carries no tool
  times, so the tab lends back the ones it saw; after a page reload the line has none. Any answer
  makes a read already in flight lose the thread: held for 12 s, a late one changed nothing.
- **A call that was stopped half way has no known result.** On the VM a killed command showed a
  green check. The tool ledger's `CHECK` allowed `ok` and `error` only, so the end of every stopped
  call, `canceled`, was refused and lost. Migration 0194 admits it. The gateway neither replays such
  a call as a success nor runs it again by itself; asked for in a new message, it runs.

This does not establish:
- anything on a real phone, on touch or with a screen reader: 390 px was an iframe;
- what a person sees when the last answer's reply is lost: the approved call is not run and the
  line says it waits, with no card, until the next message or the 30-minute sweep.

**2026-12-23: Aura used as an app on a phone.** Measured on the operator's Android phone (Chrome 159, installed app,
360×726 px, 471 with the keyboard open; `docs/superpowers/verification/2026-12-23-phone-fixes.md`):
- **A deploy.** A page opened before it reloads by itself, once, when a piece of the old build is gone.
- **Back** closes what is open, the top layer first: drawers, panel, questions, previews. It uses the browser's
  `CloseWatcher`; with the focus inside a frame, where that hears nothing, the `navigate` event. Without them Back
  is as before: Aura writes no fake history entry.
- **Back between pages.** The page is named in the history entry (`useRoutedSurface.ts`), and the address stays.
- **Sign-out asks first.**
- **Room.** While a field has the focus on a short touch page the header leaves. The conversation went from 345 to
  466 px at rest, and from 90 to 273 with the keyboard open.
- **No page bar at the bottom** (operator): the drawer holds every page. Posta keeps Gofer's own menu button.

*What it does not prove.* No iPhone was looked at. On its side the phone leaves 68 px to the conversation. With
Gofer's own menu open, Back leaves Posta instead of closing it. A page reloaded while the server restarts shows
Cloudflare's 502 for some seconds.

**2026-12-24: the cockpit's frame on a phone.** Below 48rem Aura has one 52 px bar on top, on every page and over
Posta too, and nothing at the bottom. Measured on the operator's phone and in Chrome at its size, on the lab VM
(`docs/superpowers/verification/2026-12-23-cockpit-phone-frame.md`):
- **Room for the conversation:** 626 px at rest (466 before, 345 on the morning of the 23rd), 371 with the keyboard
  open (273 and 90), 228 on its side (68).
- **What waits is on Aura's avatar,** with its count, from any page. Her panel is a sheet from the bottom: what waits
  first, decided there with every value in sight, then her day, then cost and context, always in view.
- **One drawer** holds seven pages, the conversations and, near the thumb, Altro, search and "Nuova chat".
- **One row to write in.** "+" holds files, effort and skills. While Aura works the row has the correction and Stop.
- **One breakpoint,** `shell/breakpoints.ts`, for CSS and JS: a media query, because `rem` in a container query is
  the page's own font size. From 48rem up nothing changed.

*What it does not prove.* No iPhone and no phone longer than 768 px was looked at; days of use have yet to pass.

**2026-12-24, the settings are one list with the notifications first, measured.** Impostazioni opens on
one list of topics, and each personal topic has a page of its own in one set of rows; the page in view is
named in the history entry, so Back and the phone bar's arrow walk page, list, chat
(`docs/superpowers/specs/2026-12-23-settings-redesign-design.md`). On the operator's Android phone the
notifications' switch went from four swipes below the profile's form to four taps from the chat, and it is
the first thing on its page. Three measurements changed the design:
- **A page may not put history under itself.** Chrome skips on Back the entries a page adds before the person
  has tapped it, so Back straight after an outside link leaves Aura; one tap later it finds the list. The arrow
  always does.
- **`aura.theme` is a contract with Posta,** which reads it as exactly light or dark. "Come il dispositivo" is
  a second key; stored in the first, it left Posta dark on a light phone.
- **A profile is written field by field.** The form sent all sixteen fields from what it had read earlier, so a
  save could undo a change made meanwhile on another device. Only edited fields are written, over a fresh read.

*Not proven:* an iPhone, a member's account on a real server (tests and invented data only), and two Backs in
the same instant, which lose unsaved text (`docs/superpowers/verification/2026-12-23-settings-redesign.md`).

**2026-12-24, spending, models and services are three pages in plain words, measured.** The admin's one form of 25
settings is split by what a person looks for: what Aura spends and its limits, which model answers, which services run
(`docs/superpowers/specs/2026-12-23-settings-redesign-design.md`). Variables, routes and rare controls stay under
"Dettagli tecnici", one closed card on each page. No server route changed. On the lab VM every figure and value was the
one the old form showed, and a change saved from the page was in `aura.settings`. The runs and the reviews fixed three rules:
- **A state is shown only when it was read.** The mail row said "Sul computer di Aura" while the list of models was
  loading or refused, on an install where nothing reads the mail. Unknown is now "Da controllare".
- **A key is deleted only after a question.** "Ripristina" on a key deletes it at once and nobody can read it back; the
  model and the address have none, because alone they leave a service with another one's model.
- **A page outlives a restart that it asked for.** With an unsaved edit the browser asks before the reload; on "stay"
  the page goes on with the edit, where it used to wait for ever.

The voice mode shows the same 3D figure as the chat, with a loop for each of its four phases.

**2026-12-24, the voice mode's microphone is off while Aura thinks and answers.** Three loud samples in a sixth of a
second counted as the person talking over her, and she stopped in the middle of an answer. On the operator's phone, with
the speaker at its loudest, her own voice reached the microphone at 0.02 to 0.10 against the limit of 0.18: her echo alone
does not explain every cut, a sound in the room or the person's own voice does. The operator chose the simple rule. The
track of the open microphone is switched off outside the person's turn, an answer is stopped with a button, and after a
refused permission "Riprova" asks for the microphone again. *Not proven:* a noisy room, an iPhone
(`docs/superpowers/verification/2026-12-24-voice-microphone.md`).

*Not proven:* an iPhone, a member on a real server, a new embedding route applied from the page, a local speech service
starting (`docs/superpowers/verification/2026-12-24-settings-redesign-2a.md`).

**2026-12-27, Governance is Strumenti, measured.** Administrators find connectors, skills, packages, scheduled tasks
and the log in one area shaped like Impostazioni. A connector says in plain words what it is, how it stands and
what Aura does with it, alone or asking first
(`docs/superpowers/verification/2026-12-24-strumenti-1.md`).
- **The state** is one rule for every server, first match wins: off, needs an account, sleeping box, starting,
  answered, error. A look at a stopped box starts nothing: after four minutes with the page open it was still stopped.
  A probe that wakes a box took 0.9 to 6.6 s against a 15 s deadline.
- **Alone or asking** is the gateway's own reading of a call with no arguments by the person who is signed in. It
  writes nothing: the ledgers had the same rows before and after ten looks. For Posta's 71 tools it takes 104-130 ms.
- **It is not a permission.** The gateway decides again at every call.
- **The person chooses per tool:** ask first, alone, never (operator, 2026-12-27; Muse does the same per action). The
  first and the last are the identity's rules that existed. "Alone" clears the rule and, where the tool would still
  ask, records the "always" an approval card records, behind the same `agent.run`. "Never" drops an old "always". A
  scheduled job keeps to what its own card approved.
- **A remote connector that needs no account** mounts again after a restart, in the name of the first active person and
  with no token. Before, its page said "Pronto" while Aura had none of its tools.

What this does not establish: what a server that annotates its tools wrongly will do (the page repeats it), the
`server_production` profile, where "Vietato da te" also covers the profile's own refusals, or a box created from nothing.

**2026-12-27, Aura says what she would start from, measured.** Three times a day a quiet run reads the person's mail,
calendar, chats and memory, and the empty chat shows up to three offers, each with its reason and one button, in place
of the four fixed starters (`docs/superpowers/verification/2026-12-27-proposals.md`). *Since 2026-12-28* the run reads WhatsApp too,
the chats with one person only, and the offers stand under the last message of the main chat; the starters show only in an
empty main chat with no offer. "The page was opened" now means the main chat, so who uses Aura every day gets all three looks.
- **A look** took 20 to 41 s, five model calls and about 190,000 tokens in, a third to a half of them cached. It is made
  if the page was opened in the last seven days, and once a day at least; an offer is shown for a day. With WhatsApp, one look:
  27.6 s, six calls, 305,602 tokens in (213,161 cached), $0.278.
- **It only reads.** Its registry holds no tool that writes and no web tool, and it stops after two minutes, because a
  scheduler's tick waits for its runs.
- **A tap sends what the page shows and nothing else,** the title, the reason and the button's words. The run reads
  strangers' mail with nobody watching, so no field of its answer may speak as the person unseen.

What this does not establish: that the offers are worth their cost (five days of use), and hostile mail beyond the one
that was tried.

**2026-12-24: a page of the mail client opens inside Aura, never on its own.** The operator tapped a mail notification
and met Gofer as a whole page, with no way back: the notification is Gofer's own, and the installed app shows any address
of its origin. The cockpit has an address for a mail page, `/mail/...`, which shows Posta with the frame on that page.
Caddy sends there what a browser opens on its own (`Sec-Fetch-Dest: document`) among the pages Gofer's notifications
name. The other pages of its settings stay out, because a provider's sign-in comes back to them. When Posta is loaded
behind another page, Gofer's worker moves the frame and posts `gofer:notification`, and the cockpit shows it. Measured on
the operator's phone (`docs/superpowers/verification/2026-12-24-mail-notification-inside-aura.md`).

*Not proven:* an iPhone, a real mail's notification, and adding an account from the framed page on a phone.

**2026-12-24: what a person typed and did not send outlives the page.** A tapped mail notification loads Aura again when
Posta was never opened, and any other page of the cockpit unmounts the composer. The text is now kept in the browser,
under its conversation, and so are the unsent pins under the version they point at; a sign-out removes both. A send that
reached no run gives its text back to its conversation, open or not. Documenti and Posta keep the conversation that was
open. Leaving an edited file asks first. Measured on the lab VM and on the operator's phone
(`docs/superpowers/verification/2026-12-24-nothing-typed-is-lost.md`).

*Not proven:* an iPhone, a real loss of signal, and a file attached and not sent, which is still lost.

**2026-12-24: a page Aura made is changed from a box beside the part.** "Modifica" lets a person point at a part of the
page and write there what to change, or write for the page as a whole. One press sends everything as a message of the
chat, or to the run that is working; the chat shows it as a list, and the text packed for the agent is never put in the
composer. What the chat cannot take or deliver stays in, or comes back to, the panel. What the page says of its parts
is data: capped, on one line, and drawn by the cockpit, never by the page. Measured on the lab VM
(`docs/superpowers/verification/2026-12-24-change-a-page.md`): three changes asked with one press were all in the next
version in under a minute, and one sent during the work was in the version that work delivered. On the operator's phone
the box stands over the keyboard and the page scrolls to the part it is about.

*Not proven:* an iPhone, a real loss of signal. Writing directly in the page is out: the page is built from a source in
the agent's box, and the next build would drop it.

**2027-01-02: a file's name no longer hides who receives a call.** Measured on the code with
`TestAFilesNameHidesNoValue` (`internal/gateway`), on the card, its question and Telegram's text: a file called as the
recipient took the recipient off all three, and the model chooses the name.
- **A repetition is left out only where the server declares its recipients** (`_meta.recipient_fields`). Of any other
  tool every value stays, and the file is said twice.
- **What a server declares as read by a person always stays**, in any spelling and at any depth: its recipients, its
  message's texts, the names its ids go by.
- **A name with an @ is never a repetition**, since it can be a sender's address, or one its server did not declare.

*Not proven:* the live card. *Still possible:* in a tool that declares its recipients, an argument it does not declare,
with no @ in it, goes when the file has its very name: the name of a WhatsApp number that sends. It stays once
its server declares `sender_fields` and Aura reads them, which nothing does yet.

**2027-01-01: the card shows the file that leaves, and only that file leaves.** Measured on the lab VM, in the
cockpit, on the phone and on Telegram (`docs/superpowers/verification/2027-01-01-files-to-tools.md`):
- **The picture, the name and the size.** Any other kind of file is its name, kind and size. The path, the digest
  and the bytes are not shown.
- **The approval is tied to the bytes.** Each file's place, path and SHA-256 are kept with the parked call. One byte
  changed while the card waited, and the accepted call sent nothing, ended `not_run` and left its operation free.
  The check is made before the operation is claimed, and again on the bytes that leave.
- **A mail reads Da, A, Oggetto, Testo, then the rest and the files,** whatever order the model wrote. A value that
  only repeats a file's name or type is left out; another name for the recipient stays.
- **The picture goes to the owner of the pending approval only** (`GET /api/approvals/{token}/files/{n}`): PNG, JPEG,
  WebP or GIF by content, `no-store`.

*Not proven:* a server other than Gofer; pictures of 25 MB served during a send; an Apple device.

**2026-12-31: a message's card is in a person's words, and says what kind of message leaves.** Measured on the lab
VM in the cockpit and on Telegram (`docs/superpowers/verification/2026-12-31-before-the-week-of-use.md`):
- **The server says the kind**, in `_meta.message_kind`: `new`, `reply`, `forward`, `invitation`, `invitation_update`,
  `invitation_answer`. A forward sends the whole original with its attachments and showed the same lines as a reply. A
  kind Aura does not know keeps the server's own title on the card.
- **The server says which argument names an id**, in `_meta.named_by`, and refuses a call whose name is not that id's.
  The card shows the name and leaves the id out. When the name is missing, hidden or not text, the id stays.
- **Aura has words for arguments, never for a server or a tool.** They go by the argument's name, whichever server takes
  it; one with no word keeps its own.
- **A longer yes says that it reaches anyone.** It is still keyed on the tool alone.

*Not proven:* an invitation, a change or an answer to an invitation that really leaves; a server other than Gofer that
declares these keys.

**2026-12-24: a message is corrected in its approval card, and an approval is answered in the panel.**
Measured on the lab VM on 2026-12-23 and 2026-12-24, in the operator's cockpit
(`docs/superpowers/verification/2026-12-23-edit-before-sending.md`):
- **What a message is comes from its server.** The tool names its texts in `_meta.message_fields`.
  Aura keeps no tool or server name for it. The card says "Invia" and "Non inviare", in blue; a call
  that sends nothing keeps "Approva una volta" and "Rifiuta".
- **The correction is applied whole or the decision is not taken.** Subject and body changed in the
  card went out to the letter, and Aura quoted the corrected text. Recipients cannot be edited.
- **WhatsApp takes the same card.** Its immediate send is an approval like a mail's. The draft with
  its own review stays for scheduled messages only.
- **A send whose end is not known is not sent again.** With the network cut, and with a send
  cancelled half way, Aura said that it did not know, the ledger said `unknown`, and another send to
  that recipient waited for the person's next message. A send that the server refuses holds nobody.
- **The panel answers.** A row of "Da decidere" opens on the thread's own card. After the last answer
  the server starts that conversation's run, also with another conversation open or the page closed.
- **An outcome written in the chat does not strand an approval.** A reminder's record had landed after
  two waiting cards: both were approved, nothing ran and nobody was told. Such a record no longer
  counts as the conversation moving on.

This does not establish:
- a phone and its keyboard, a group, a file or a voice message on WhatsApp, an HTML body;
- whether a send that ended unknown reached the recipient: the bridge does not store it;
- a restart between the last answer and the run: the approved call closes as not run after 30 minutes.

**2026-12-24: Stop holds what was just approved.** Measured on the lab VM, in the operator's cockpit
(`docs/superpowers/verification/2026-12-24-card-names-what-it-touches.md`). While a conversation goes on
from an answer, Stop stops the conversation (`POST /api/conversations/{id}/stop`): the server ends its
wait, or cancels the run and waits for it, and closes as cancelled the approved calls that have not begun.
Before, Stop only dropped the page's request and the server's run went on.
- "Invia" and Stop at once: the mail is in no folder of any account, and its line says it did not run.
- Two cards, one approved, Stop: the other can still be decided, and only its mail arrives.
- Stop while Aura writes after the send: the mail's line says that it left.

This does not establish:
- a page closed in the instant between Stop and the answer's reply: the mail then leaves;
- an answer whose reply hangs for more than 12 seconds: Stop waits for it, and the mail leaves meanwhile;
- a call already begun, which is never taken back;
- `/stop` and `/cancel` on Telegram right after an approval: neither changed nor tried.

**A browser box stops once its Chrome has closed, measured 2026-12-26.** Since 2026-10-12 a
browser box was never stopped, so its MCP server would answer at once, and boot started every one.
On the 100-people test host that left 17 browser boxes and their 17 egress proxies up for hours
after the load ran. Each held about 0.5 MiB in its cgroup, and the 56 `containerd-shim`
processes held 671 MiB. Now the router arms a timer for each browser box when it routes it, and
each browser tool call pushes the timer back. When the timer fires 210 s after the last call
(agent-browser's 180 s idle close plus 30 s), the router looks for Chrome in the box. If Chrome is
open, as under the live view, the box waits another period. If it is closed, the box and its
egress proxy stop, and the next browser call resumes them. Boot starts no browser box: it watches
the running ones. On the test stack, the 18 boxes left up by the previous process stopped 3 min
34 s after boot, with their proxies. A browser turn's box stopped 3 min 35 s after its call,
with its proxy. The next browser call resumed both in 0.13 s, and the call took 1.47 s with the
new MCP session. The shims fell to 24, holding 287 MiB. A failed look or stop leaves the box
running, and its next call watches it again. Not shown: the lab VM; a live view held open past
three minutes with no input; the first browser call after a reboot, which now pays the box's start.

## 13. MCP integrations

The bridge uses the official MCP SDK and namespaced registration. Curation of Aura-owned
sidecars lives at the source. The host must not invent an `accountId` semantics that
confuses routing defaults with opaque handles returned by a previous operation.

The registry is Postgres-backed. Launch kinds are local stdio and Streamable HTTP.
Retired Docker declarations fail with a useful migration message rather than falling
through to an empty stdio command. The UI cannot display an unenforced network allowlist.

Profiles and the active profile are registry state, not process state. Measured on
2026-10-04 with the release binary against the local registry: `aura mcp profile create
work` answered `ok` and wrote a `profile_create` audit row, and `profile list` did not show
`work`; after `profile add work calendar`, `profile use work` answered `ok` and wrote a
`profile_use` row, and the active profile stayed `default`. Membership lived on server
rows (migration 0101), so a profile existed only while a server belonged to it, and
nothing stored which one was active. The ledger therefore recorded two changes that never
happened. A profile table now holds every profile and the single active one. A profile
persists after its last server leaves, and an empty active profile mounts no registry
server. Before, an empty `default` fell back to every enabled server, so removing the last
member from `default` mounted everything else. There is still no command to delete a
profile. This measures the CLI; the cockpit offers no profile switch.

A default-on recipe toggled from the cockpit has to stay runnable. Measured on the lab VM
on 2026-10-10. The lifecycle acceptance run disabled and re-enabled `calendar` at
16:53-16:54 UTC. That left an explicit `enabled=true` row with no profile, while
`default` held only `elevenlabs` and `linear`. The runnable set dropped the row, and
default-on injection deferred to it. Aura's own sidecars take a 15-minute token with no
refresh token, renewed every 5 minutes for runnable servers only. The calendar's last
renewal was at 16:51:32 and it expired at 17:06:32. From then on the board read "dial
failed" and every call logged `token expired and refresh token is not set`. The sidecar
stayed healthy and reachable throughout. Two changes followed:
- An enable now puts the server in the active profile when that profile is defined.
- A mount an operator waits on (install or enable) renews the caller's first-party grant
  first, because a sidecar disabled for longer than one token lifetime comes back with a
  dead one.

Measured on the VM at 18:28 UTC with `232ac532a`. The operator disabled and enabled
`calendar` once. The row joined `default`, a grant was self-issued 0.2 s before the live
mount, and the board's probe answered `ok (1 tools)`. One tool is the shape:
`calendar__calendar` is a single multiplexed tool.

This does not establish:
- an agent turn that calls calendar after the repair;
- whatsapp or browser: no run toggled them, though they are default-on the same way.

*Amended 2026-11-25.* That one-tool shape ended with the PIM split (`57935a978`).
- **What the VM ran.** After the update, the VM's Aura registered 29 `calendar__*` tools and no
  `calendar__calendar`.
- **The incident.** The updater recreated `aura` before the PIM, so Aura first mounted the old 1-tool
  PIM. When the tool set changed, Aura marked the server dead ("tool set changed; restart required"),
  and the PIM stayed unusable until one restart of `aura`.
- **The fix.** The updater now restarts `aura` once, at the end of an apply that moved a running MCP
  sidecar's image (`a9c7f2a1e`..`578e630e8`).

**The fix on the lab VM, 2026-11-26.** The update to the `8f97396` pin replaced `aura-pim-mcp` and
`arcadedb-mcp` after `aura` started. The updater then restarted `aura` once, by itself. Aura mounted
29 calendar tools.

Ledger: `docs/superpowers/verification/2026-11-25-pim-tool-split-vm-checks.md`. Not shown:
- the boot case, a boot followed by an apply, which should not restart `aura`: no reboot was measured;
- a sidecar-only apply that dies after the sidecar moved, which is parked.

The cockpit offers no authorization for a sidecar Aura signs itself (2026-10-14). Measured on
the lab VM, the panel had treated memory, calendar and whatsapp as somebody else's OAuth server:
- "Riautorizza" ran the browser flow's discovery against `http://whatsapp:8080` and failed:
  `metadataURL … does not use HTTPS or is not a loopback address`.
- "Disconnetti" deleted a grant the keeper mints again within five minutes.
- The time beside "Autorizzato" was the expiry of the 15-minute token.

What changed (`8d2a011f6`):
- **The state.** A sidecar the keeper's own predicate (`selfIssuable`) covers now reports its
  authorization as unsupported, with the reason.
- **The API.** A start or revoke that reaches such a sidecar answers 400
  (`agui.ErrNoAuthorizationFlow`).

On the VM running `8d2a011f6`, the operator's memory panel shows only "Aura issues this
sidecar's credential itself and renews it before it expires".

This does not establish:
- a re-mint on demand: after a host suspend the sidecars still wait for the keeper's next tick,
  up to five minutes;
- the expiry shown for other OAuth servers, which is still the access token's.

Session termination is observed through the SDK lifecycle rather than a duplicate
liveness poller. Mount, call, elicitation and shutdown have finite configured bounds;
negative call timeouts cannot request unlimited execution. A server's elicitation reaches
the cockpit run that made the call as a form, which the server's schema validates field by
field and which closes as `cancel` at its deadline. A run shows at most
`elicit.MaxOpenQuestions` (4) forms, and a server session holds at most as many requests;
past either cap the request is declined without a form. A request whose schema the form
cannot show, or whose run cannot be told apart, is declined at once with a notice
(`elicit.RefusalUnrenderable`, `elicit.RefusalAmbiguousRun`). Only a call no cockpit run can
be asked for (a scheduled job, `aura shell`) falls back to decline-and-surface: decline the
protocol request, tell the operator on a linked channel which server asked, and invent no
blocked turn or approval row.

**Elicitation is a cockpit form; decline-and-surface is the fallback (2026-11-26, amendment #225).**
The sentence above said the production wiring was decline-and-surface. Measured with
`@modelcontextprotocol/server-everything` on `aura serve`, the model in the loop and the
cockpit's API (`docs/superpowers/verification/2026-11-26-elicitation-model-in-the-loop.md`):
the request reached the run 18 ms after the call, with its 13 fields, defaults and bounds; an
invalid answer was refused by field (`422`); a valid one reached the server with the defaults
of the unanswered fields; decline and the 300 s expiry reached it as `decline` and `cancel`.
Past 60 s the call goes to the background like any slow call, the form stays open, and a late
answer still reaches the server and the model through `tool_poll`. A scheduled job and
`aura shell` declined at once and logged that nothing was surfaced, as no channel was linked.

This does not establish:
- what a real model does: every model answer was written by hand, so whether a model polls
  after the 60 s handoff, and so receives a late answer, or ends its turn first is not shown;
- the caps and the two refusals above, which are read from the code
  (`internal/agui/run_elicitation.go`, `internal/agent/mcptools/elicitation.go`), not measured;
- the card on screen: no browser ran, so the step flow, "Use default", the Review step, the
  countdown and a reload mid-form were not seen;
- a fallback that reaches a channel: no Telegram account was linked;
- the lab VM, or the multi-round-trip protocol: the server negotiated `2025-11-25`.

**A held form stops the background window too (2026-11-27, amendment #226).** #225 measured a
form left open past 60 s moving its call to the background: the window
(`AURA_LOOP_BACKGROUND_AFTER_SEC`) was the one clock a held form did not stop. It now runs on the
call's pausable clock (`internal/agent/tools/background_calls.go`), so the call stays in its turn
while the operator answers, and #225's sentence on the handoff no longer holds. Measured with
server-everything, the cockpit in Chromium and the model in the loop
(`docs/superpowers/verification/2026-11-27-elicitation-window-and-cards.md`): a form submitted
209 s after the call, one declined at 44 s and one expired at 300 s each reached the model in the
same turn, with the call's ledger row `ok` and no `tool_poll`. The same run saw the card: the step
counter, "Use default" on defaulted fields, "Choose 1 to 3." with Next grey at four choices, the
Review step with Submit only there, the countdown, and the "Declined." and "Expired: cancelled
automatically." receipts. A reload at step 3 brought the form back through the run's list with its
deadline, but not the answers typed before it.

This does not establish:
- what a real model does with the result;
- a call that keeps running after its form: that the window counts again once the hold ends is a
  unit test (`TestBackgroundCallsCountTheWindowAgainOnceTheHoldEnds`);
- the lab VM, its other mounts, a fallback that reaches a channel, or the multi-round-trip path.

**On the lab VM, with its own model; a settled form stays in its call's row (2026-11-27, amendment
#228).** Measured on the VM through its updater, the cockpit driven in the operator's session
(`docs/superpowers/verification/2026-11-27-lab-vm-drafts-elicitation-composer.md`): server-everything
negotiated `2026-07-28`, so the multi-round-trip path ran; a form submitted after 116 s closed `ok`
in its turn, with one `mcp elicitation resolved` line and none of the typed values in the log; a
decline and the 300 s expiry reached the real model as `decline` and `cancel`; memory, calendar and
whatsapp mounted with the same tool counts before and after. A turn from Telegram had no asker: the
notice naming the server and its fields reached the chat, the server read a decline, and no card
appeared in the cockpit. The question now carries `tool_call_id`, the call it arrived in, when
exactly one call can own it (the multi-round-trip path, or a classic session with one open call);
the cockpit draws the settled form inside that call's row, where the VM showed it.

This does not establish:
- the classic path on the VM, or a classic session with two open calls, whose form names no call
  (`TestAClassicFormWithTwoOpenCallsNamesNeither`, a unit test);
- that a model tells an automatic decline from the operator's: on Telegram it reported that the user
  had refused;
- a receipt after a reload: the server keeps no record of a settled form, so none is drawn.

**Memory was the only first-party sidecar on protocol `2025-11-25` (prd.md §13, 2026-12-04).**
Measured in Claude's cloud container with Docker: every catalog server at its pinned version,
probed with `server/discover` at `2026-07-28` and with `initialize` at `2025-11-25`
(`docs/superpowers/verification/2026-12-04-memory-mcp-2026-07-28.md`).
- **The fleet.** calendar (PIM), mail (Gofer), whatsapp, photocraft and filmcraft answer
  `2026-07-28`. The browser (agent-browser 0.38.2) stops at `2025-11-25`, and gridcraft, pdfcraft,
  wordcraft and deckcraft at `2025-06-18`; those are upstream builds.
- **Memory.** `server/discover` listed `2025-11-25` as its newest version, and every other request
  at `2026-07-28` came back `-32022` with the four legacy versions. The cause is the handler, not
  the SDK: go-sdk v1.9.0 serves `2026-07-28` only on a stateless Streamable HTTP handler, and
  `cmd/arcadedb-mcp` built a stateful one.
- **No extension.** No server declares `io.modelcontextprotocol/skills`, `tasks` or `files`; all
  eleven answer `skills/list` with `-32601`, and no tool carries `execution`. Only whatsapp
  declares `io.modelcontextprotocol/ui`.

The handler becomes stateless. Nothing in memory needs a session: identity and actor come from
each request's token and headers, no tool sends a server-to-client request, and the tool set never
changes at runtime. One consequence is on provenance. An external OAuth client's writes were
attributed to `mcp-session:<id>`; with no session, `oauthClientRunID` falls to
`mcp-client:<client_id>`, and Aura mints every MCP token with client_id `aura`, so all external
clients share one run id. A `2026-07-28` client has no session under any handler (SEP-2575).
Aura's own writes carry the bridge's actor headers and do not change.

This does not establish:
- the lab VM, the compose image or a turn through `aura serve`;
- what an external client such as Claude Code does after the change;
- whether the shared external run id harms anyone: no forget-by-run from an external client was
  measured;
- remote servers an operator adds (linear, elevenlabs), which need accounts and were not probed.

Installing supported resolver-based stdio servers prepares a durable environment,
resolves its executable, verifies initialize/tools-list, then persists the declaration.
Failed verification does not save a broken server. Preparation and mounting restrict
inherited environments, preserve public CA paths and withhold credential-bearing values.
Entrypoints remain inside their environment; removal cleans up and reports failures.

Check stdio declarations at save and spawn. An invalid entry must not make the registry
unreadable. Narrow persistence-abuse checks are not a command allowlist or exhaustive
malware detection. Stdio in the daemon is not automatically inside the user's tool box.

Mounted MCP descriptions and results are trusted by the accepted policy, with schema/
result caps and fail-closed consequence handling. This exception does not change web,
document, attachment or delegated-data trust. Mounting is an infrastructure trust
decision; lack of result fencing remains a residual risk.

OAuth is identity-bound and resource/audience-bound. Grants, access/refresh tokens and
revocation use protected storage and the existing native flow, also for Aura-owned
sidecars. A JWKS outage is infrastructure failure, not an invalid token. Log the cause
without flooding each turn with the same error.

**Aura signs its MCP tokens with Authula's keys (2026-11-10, amendment #212).** Authula
v1.50 sets `iss`, `aud` and `sub` from one plugin-wide config, ignores them and
`client_id` in caller claims, and drops all four when it rotates a refresh token
(`plugins/jwt/services/token_service.go`, `refresh_token_service.go`). The three resource
servers read exactly those four: `aud` is the resource URL and `sub` the Aura identity, not
the Authula login user. `internal/webauth/mcp_token_service.go` therefore implements
Authula's `TokenService`: it signs with Authula's active key, fixes `iss` and `client_id`,
takes `aud` and `sub` from `mcp_resource` and `mcp_subject` (which survive rotation), and
leaves key rotation, JWKS, refresh storage, rotation and reuse detection to Authula. Reuse
of a rotated refresh token after the grace period now revokes the session family through
Authula's blacklist on the secondary storage, which the plugin requires. A refresh token
minted before this change carries the resource only in `aud`; `ValidateRefreshToken` copies
it into `mcp_resource`, so existing browser grants refresh instead of asking for a new
sign-in, until the 7-day refresh TTL retires them. Measured: unit tests pass through
Authula v1.50.1's own `RefreshTokenService` (contract claims restored after a rotation,
also from a pre-change token; reuse revokes the session; a caller claim cannot replace
them), and the `webauth_integration` tier passes on Postgres 16.

This does not establish the browser authorize → token → refresh flow against the three
live sidecars; the resource-server tiers in CI and a lab VM run cover that.

**The team CRM is ours, in Go, and Relaticle is gone (prd.md §13, 2026-12-30).** `cmd/aura-crm` serves the recipe `crm` alone, on the database `aura_crm`
and the bucket Relaticle had, at the same address, with the same token and the same tools for Aura. The paragraphs of this section dated before 2026-12-27 describe
Relaticle: what they say of a person's page, of who writes and of what asks for a card still holds; what they say of its containers, its PHP, its patch and its limits is history.
- **The night of the change.** The updater copies the whole database, reads the copy back, asks the new image whether it takes the tables (`aura-crm check`), and only then
  brings the stack up. The service drops the 66 tables it does not use at its first start, and starts on no database that still has them before the updater has
  written `AURA_CRM_COPIED`. The old containers, volume and images go; the copy goes too, once every record table has at least the rows counted before. There is no way
  back (operator, 2026-12-30).
- **When it cannot be done,** nothing is replaced and an administrator reads why, in Italian, in the cockpit.
- **Measured on the lab VM with the real updater:** 4 min 9 s; the rows of companies, people, deals, tasks, notes, values, fields, history, files and links are the same before and
  after, by digest; 3 containers become 1, an image of 1.97 GB one of 66 MB, 84 tables 19; 14.4 MiB of memory; the module answers 6.8 s after its switch.
- **The databases of the sidecars are one list** (`internal/sidecardb`): the migrate step creates each one and the nightly backup dumps it. The next module adds a line.
- **Not proved:** any other installation, whose tables the updater reads on the night itself; records written by people over months; a power cut in the middle.

**Before 2026-12-30 the team CRM was Relaticle, written as each person (prd.md §13, 2026-12-05).** The recipe `crm`
mounts Relaticle 3.14.1 (`docker/aura-crm`, AGPLv3), which serves MCP at `/mcp`. It is one
workspace for the whole team, on its own database `aura_crm` in Aura's Postgres. Relaticle verifies
Aura's MCP token against Aura's JWKS. The token's `sub` is the Aura identity, and on first sight
the overlay's guard makes it a Relaticle user and a member of the workspace. So every record names
the person whose agent wrote it. Creates and updates run without a card; deletes are Destructive
and stop on one (operator, 2026-12-05). The 39 tools are deferred, with the email tools hidden, and
the embedded skill `crm-aura` teaches the agent to read the schema before writing and to search
before creating. Measured in Claude's cloud container with this session as the model
(`docs/superpowers/verification/2026-12-05-crm-relaticle-serves-aura-identities.md`):
- **The mount.** A first-party grant was self-issued, then `crm` was mounted with 39 tools.
- **Writes.** A company, a person and a deal were created with no card. A delete stopped on a
  card and ran after an "Approve once". The card names the record it removes, read with the show
  tool on the same identity's session: "azienda «Bianchi Impianti Srl [aura-misura]» · <id>". When
  the read fails it names only the kind and the id. **Since 2026-12-28 no id is shown:** the card says
  the name and when the record was added ("azienda «…», aggiunta il 28/12/2026 alle 04:13:21"), and a
  record that cannot be read raises no card and is not deleted (seen live without the seconds,
  `docs/superpowers/verification/2026-12-28-crm-go-2-writes.md`).
- **Duplicates.** Relaticle refuses only an email typed identically and a domain already used.
  Two companies with the same name are both created, and an email in different letter case makes a
  second person. The lookups the skill asks for, `$has_any` on emails and domains, ignore letter
  case. Asked again for the same contact with the email in different case, the agent found the
  record and updated it: **0** duplicates over three turns.
- **Backup.** The nightly `backup_postgres` also dumps `aura_crm`, as its own role, when
  `AURA_CRM_DB_PASSWORD` is set. A restore drill brought every record back on a new Postgres
  (section 17).

This does not prove that a real model loads the skill and makes those lookups: the calls were this
session's. Nothing ran on the lab VM.

**A new identity gets its sidecar grants when it is created (prd.md §13, 2026-12-05).** Measured in
the same container, with `AURA_MUSR_ISOLATION=true`, Garage and the boxes. A second identity, Bruno,
was provisioned by the saga. His first CRM calls answered "this identity has not authorized this
server". The saga never asked for the sidecar grants: only the keeper minted them, every 5 minutes,
and his were written 2 min 43 s after his creation. From then on he read the operator's contact and
wrote a note that names him. The saga now asks the keeper for the new identity's grants once the
identity is committed, as the first operator's bootstrap already did. A failure is logged, the
identity stays, and the keeper's next pass mints it. A third identity, Carla, had her `crm` and
`memory` grants 2.8 s after her creation, and read Bruno's note 18 s later, before the keeper's next
pass. This does not prove the production wiring line: both identities were provisioned by a test
harness with a fake Telegram, because `aura identity create` and the cockpit need a real bot. It
does not prove the lab VM either, or a real model.

**Aura's administrator is the CRM's Admin, from the next call (prd.md §13, 2026-12-06).** Every
identity was a Member of the team workspace, so nobody could hold Relaticle's Admin powers: custom
fields, members, force delete, the whole workspace's activity. The token is the wrong carrier: it
lives 12 hours (`sessionIdleTTL`) and is reused, so a role in it would outlive a demotion by up to
12 hours. Each call to the `crm` mount and the REST upsert now carries `X-Aura-Identity-Role`,
`admin` for the `identity.create` holder, read from Aura's database on that call, and `member`
otherwise, also when the lookup fails. LibreChat resolves `{{LIBRECHAT_USER_ROLE}}` in a header
the same way. The overlay's guard trusts it only beside a verified token and seats it through
Relaticle's own `UpdateWorkspaceMemberRole`, writing only a change; anything but `admin` is
Member. No other MCP server is sent the header. Measured on the local stack, with this session
as the model: the operator's agent read `list-activity-tool` across the workspace; Carla's was
refused ("Your workspace role cannot read activity across records"); `aura identity grant carla
identity.create` made her next call Admin, and the revoke made the next one Member again, with no
restart and no new token. Relaticle's log showed only those changes, with none back and forth
through the turns, the cockpit's reads and two imports. The cockpit's API refuses to grant
`identity.create`; the host's CLI is the way. This does not prove the lab VM, a real model, or a
role change during a call already in flight, which keeps the role it started with.

**People and companies come into the CRM from a CSV file or the person's own address book (prd.md
§13, 2026-12-05).** The cockpit's Contatti and Aziende import a CSV file (papaparse in the browser,
`;` from Italian Excel included, at most 1,000 rows and 5 MB), and Contatti also imports chosen
contacts from the identity's own Gofer address book (`GET /api/crm/address-book?q=`, Gofer's
`search_contacts` on the `mail` mount). Each row goes, one at a time, through Relaticle's REST
upsert, matched on a person's first email or a company's domain, as the person who clicked; a row
without that value goes through the plain create (`POST /api/crm/{entity}`, Relaticle's MCP
`create-*` tool), only when no record of the entity holds its name (below). The overlay's `merge` adds the stored emails, phones and domains to
the row's instead of replacing them, and the daemon always sends it. A person's company is found by
its website or its name in any letter case, or created once per import; a name two companies hold
stops the row with its reason, and so does a lookup, by domain or by name, that finds fewer than
two on Relaticle's first page of 25 while more pages follow (`crm_company_unsure`). No card: the writes are the person's own click. Measured on the local
stack in Claude's cloud container, on an empty `[aura-misura]` set, with this session as the model
(`docs/superpowers/verification/2026-12-05-crm-import.md`):
- **First pass.** Contacts file: 28 added, 2 rows refused before sending, each with its reason
  (no name, an invalid email). Companies file: 5 added. People with companies: 5 added, 1 updated,
  1 stopped on the shared name, 1 company created. Address book: 2 added, one linked to its company
  by name. After each import the agent read the imported records with the list tools.
- **Second pass, the same four imports.** The three files: 28, 5 and 6 updated, 0 added, no
  company created. The address book: 1 updated, 1 added, the contact without an email created again
  as the dialog warns; 35 `[aura-misura]` people became 36.
- **A second identity.** Carla imported the contacts file with every role changed and one new row:
  28 updated, 1 added, and Relaticle's `activity_log` names `carla@aura.test`, source `api`, on all
  29. An update that changes nothing logs nothing.
- **Found by the runs.** An upsert replaced a person's emails (fixed by `merge`); the address book
  answered 503 because the bridge recorded a recipe's source only for a recipe with a curated risk
  table, which Gofer has not; the skill did not say how to list a company's people
  (`{filter: {company: {$in: [id]}}}`; `company_id` is refused as a filter).
- **Gofer's search** matches a name or an email, not the company, and answers at most 50.

This does not prove the lab VM, a real model, a real Google or Microsoft address book, the rate
limit met live (no run passed 60 writes a minute), files near the 1,000-row bound, or two people
importing the same new company in the same second, which can create it twice.

**The cockpit's CRM is Relaticle's records, written by the person who clicks (prd.md §13,
2026-12-05).** The cockpit's CRM surface lists, opens, creates, edits and deletes Relaticle's
people, companies and deals, and a record's notes and tasks, over `/api/crm/{entity}`. Each route
calls one fixed MCP tool of the `crm` mount as the signed-in identity (`crmEntities` in
`internal/agent/mcptools`, each write checked against an explicit field table). No record is copied
into Aura. The person's own clicks raise no card, a delete included: one confirmation dialog names
the record. The agent's `delete-*` tools stay Destructive and stop on a card. Measured on the local
stack in Claude's cloud container, with two identities and this session as the model
(`docs/superpowers/verification/2026-12-05-crm-in-the-cockpit.md`, Tasks 1-5):
- **A delete is a soft delete.** Relaticle sets `deleted_at` and keeps the row. No MCP tool
  restores it, and no Aura identity logs into Relaticle's own UI, which could. The people and deals
  of a deleted company stay, with a `company_id` that still names it and no company when read.
- **Deleted, then imported again.** The import's upsert does not find the deleted person: it
  creates a new record, without the old one's notes, tasks or history.
- **Two people, one CRM.** The operator's edit was read by Carla at once; Carla's note showed in
  the operator's panel and was gone for both after she deleted it.
- **Accountability.** A click is logged in Relaticle's `activity_log` under the person, source
  `mcp`, and nowhere in Aura. An agent's call is in both, and its ledger row carries the card's
  verdict (`gateway_tier=destructive`, `approval_scope=once`).
- **Cleanup.** Every `[aura-misura]` record of the CRM's plans was deleted this way, by the two
  identities in turn, and the two seeded deals moved back to their first stages.

This does not prove the lab VM or a real model, and it does not undo a delete: a deleted record
leaves the cockpit and the agent, not the database or its nightly dump.

**A row without an email or a website stops on a namesake (prd.md §13, 2026-12-05).** Until now
such a row, from a CSV file or the address book, was created on every import, beside the record it
named (operator: no implicit rule that can hide a duplicate). Now it is created only when no record
of the entity holds its name, letter case and spaces aside (`$contains`, then an exact comparison).
A namesake stops the row with `crm_name_exists`, and a page of names that does not settle it with
`crm_name_unsure`; the person adds the email or the website, or edits the record. Measured on the
same stack: a file with "Marco Ferraris" (seeded, with an email), "marco  ferraris" and a new name,
all without an email, gave 1 added and 2 stopped, then 0 added and 3 stopped when imported again.
The panel now also shows a note's author, read from Relaticle (`include=creator`). This does not
prove two different people who share a name: the second must be added from the form, or with an
email.

**A rate-limited MCP call waits instead of failing (prd.md §13, 2026-12-06).** Relaticle allows 120
MCP calls a minute per user (`throttle:mcp`, before the tool runs). Past it the CRM routes answered
502 `crm_unreachable`: 160 rapid reads gave 120 answers and 40 errors. Every HTTP MCP session now
waits out a 429 for what `Retry-After` asks and sends the same request again, at most 60 s in all
(`internal/mcp/busy_retry.go`). A server still busy after that reaches the caller as
`mcp.BusyError`, and the CRM routes answer 429 `crm_busy` with `Retry-After`. Measured on the local
stack, with the daemon from this tree: 160 reads in 47 s, all 200; 400 reads, 60 at a time, in 174
s, all 200, the slowest in 59.8 s. Relaticle's `Retry-After` runs to the end of its window, so one
wait was always enough. `Retry-After` is read as seconds or as an HTTP date, and a 429's body is
closed unread, so a server that never finishes it cannot hold the call (review of #348). This does
not prove `crm_busy` live (it is covered by go-sdk tests against a throttled server), the lab VM, or
a proxy in front of the cockpit that cuts a request before 60 s.

**The cockpit never saves a rich text it would erase part of (prd.md §13, 2026-12-06).** Its rich
editor keeps paragraphs, bold, italics, lists and links. An edit of a note holding an image,
measured on 2026-12-05, saved `<p> visto</p>`, and the note lost its `<img data-id>`. Now a rich
field holding what the editor cannot keep is shown read only under a warning to ask the agent, and
is never sent; an image reads as its name. The form opens only once the schema is in: opened before
it, it started every field empty and a save sent each one as cleared (review of #348). Measured on
the local stack: the agent's note with an image showed "🖼 aura-misura-logo.png", a title edit sent
`{"title":…}` alone, and the image stayed in the CRM. This does not prove a real model, the lab VM,
or rich fields other than a note's body.

**The pipeline reads each stage by pages (prd.md §13, 2026-12-06).** It read every deal up front, 25
a page, at most 8 pages: past 200 deals it showed part of them, because SVAR's free edition does
not load on demand (`request-data` is PRO, never emitted by 2.7.0). Each stage is now its own
list call, filtered by the stage's option id (Relaticle takes it as well as the label), and each
column asks for its next page as its end comes into view; the count and the amount are in the
column's label, so an empty stage says 0. Measured on the local stack with 61 deals in one stage:
pages 2 and 3 came only as the column scrolled, 61 different cards, and a deal dragged to another
stage left no duplicate and no gap. Relaticle sorts by `-created_at` then `id`, so the pages do
not drift. SVAR's `virtualizeCards` stays off: it looped at a column's end and lost the scroll.
This does not prove the lab VM, a phone, or two people moving deals at the same time.

**The export writes every record (prd.md §13, 2026-12-06).** It read at most 8 pages and wrote
"only the first 200" past that, a cap set while a 429 still failed. With the 429 waited out, it
now reads the list as it is searched, filtered and sorted until its last page, says "n di N" from
the first page's total, and stops on "Ferma". A stop, or a page that fails, hands over no file,
since a partial file would pass for the whole list. Measured on the local stack with 300
`[aura-misura]` contacts: 301 lines, 300 different names, while the agent read the same 300 in 12
parallel calls; with the minute's 120 calls spent first, the first page waited about 56 s in the
daemon and the file was whole, no `crm_busy`; "Ferma" during that wait left no file in the next
70 s. This does not prove the lab VM, a proxy that cuts a request before 60 s, or tens of
thousands of rows: the file is built in the browser's memory. Nor a list that changes while it is
read: Relaticle pages by offset, so a record deleted from a page already read can push one past
the next page, and one added on top can repeat, and the file does not say so.

**The administrator edits the pipeline's stages from the cockpit (prd.md §13, 2026-12-06).** The
stages are the options of the deals' `stage` custom field, and only Relaticle's own UI, which no
Aura identity logs into, could change them. The overlay now answers `GET|PUT /api/v1/aura/stages`,
inside the `v1` group so the same guard, token ability and throttle apply: the list with each
stage's live deal count, and the whole new list applied through Relaticle's `SetCustomFieldOptions`,
the action its chat tool uses. That action checks `FieldsManage` (Admin only), refuses a list read
before someone else's change, and moves a removed stage's deals in the same transaction, at most 250
of them. Aura adds no gate of its own: the guard seats Admin only for Aura's administrator, so a
Member's change is refused by Relaticle (403, `crm_forbidden` in the cockpit). The cockpit's "Fasi"
dialog renames, reorders, adds and removes, and asks where a removed stage's deals go, among the
existing stages: they are never cleared. Measured on the local stack: the operator added
`[aura-misura] Verifica` and placed it before "Chiusa vinta"; Carla's board showed the column with
the deal put in it, and no "Fasi" button; her `PUT` answered 403; removing the stage moved the deal
to "Prospezione" (2 deals there, the 10 original stages back); a rename and back through the same
route kept both deals on the stage. This does not prove the lab VM, more than 250 deals moved at
once (Relaticle's refusal, worded for its chat), or the refusal of a stale list, which was not
provoked live: its path is covered by the daemon's and the dialog's tests.

**The administrator adds, renames and hides custom fields from the cockpit (prd.md §13,
2026-12-06).** People, companies and deals carry Relaticle custom fields, and only Relaticle's own
UI could add one. The overlay answers `GET|POST /api/v1/aura/fields/{entity}` and `PATCH
…/{field}` in the same `v1` group, through Relaticle's `CreateCustomField` and `UpdateCustomField`:
they check `FieldsManage`, keep a name unique per entity, cap 50 fields and 50 choices, and refuse
to rename or hide a system field. The cockpit's "Campi" dialog offers four types (text, number,
date, choice); hiding sets `active=false`, which takes the field out of the forms, the table and
the agent's schema and keeps its values. No editing of an existing field's choices; the delete came
the same day (below).
Measured on the local stack: the operator added the choice field `[aura-misura] Canale` (Fiera,
Passaparola, Sito web) to people; it was in Carla's record panel with its three choices and in her
agent's `get-crm-schema-tool` (5 custom fields, 4 before); renamed and hidden, it left both; shown
again, it was back. The live tier repeats it on companies with a value: hidden, the company is
still listed without it; shown again, the value is back. Carla's `POST` answered 403, a system field's rename
422. The run found a Relaticle 3.14.1 bug: with a hidden field that holds values, every
`list-*-tool` call on that entity failed ("An internal server error occurred"), because
`MediaLookup::prime()` reads the type of a field that loaded as null. `aura.patch` fixes it; the
live tier's step fails without the fix. Seeded fields had no `sort_order`, so a new field showed
first: fixed the same day, in the next paragraph but one. This does not prove the lab VM, the number and date types
live (their controls are the panel's existing ones), the 50-field cap, or two administrators
editing the same field at once.

**A record's history tells the agent's changes from the person's own (prd.md §13, 2026-12-06).**
Relaticle's activity log records who changed a record, when, through which channel, and each
field's old and new value. The channel reads `mcp` for the cockpit's clicks and for the agent's
calls alike, because both reach Relaticle over the identity's MCP session. What tells them apart is
the actor the bridge already sends on an agent's call only, `X-Aura-Actor-Run-Id` (the run's
request id) and `X-Aura-Actor-Role`. The overlay's guard binds them once Aura's token is verified,
and `aura.patch` makes `StampsActivity`, the one place both of Relaticle's write paths stamp a row,
store them as the row's `aura` property, and `ListActivityTool` return it. The cockpit reads one
record's history through `GET /api/crm/history/{entity}/{id}` and shows it in the record panel, with
"via Aura" on the agent's saves. Measured on the local stack: a Member reads one record's history
and is refused across records; a click and an agent's turn on one contact gave four entries, only
the agent's marked "via Aura", and its stored run id was the `request_id` of that call in
`aura.tool_invocations`; Carla saw the same history. The live tier pins it: the agent's two updates,
the second touching a custom field only, carry the run; a click and a call with an unknown actor
role carry none. This does not prove the lab VM, the history of a record older than 30 days
(Relaticle reads back no further), a worker's call (`actor: worker`), or Relaticle's own UI, which
no Aura identity uses.

**A new custom field lands after the others (prd.md §13, 2026-12-06).** Three causes, each
measured. Relaticle's seeder (`CreateWorkspaceCustomFields::fieldRow`) sets no `sort_order`, so
the seeded fields held NULL, and `CreateCustomField`'s `max + 1` gave a new field 1, ahead of them;
upstream `main` has the same code. The MCP schema reads the fields with `withoutGlobalScopes()`,
which drops `SortOrderScope` too, so the agent and the record form got them in the table's order.
And the Go MCP SDK decodes `structuredContent` into a map, so `/api/crm/*` re-marshalled every
object with its keys sorted: the form showed a contact's fields alphabetically by code. `aura.patch`
numbers the seeder's fields in their enum's order and orders the schema by `sort_order`;
`aura:ensure-workspace` renumbers once a workspace that still holds a NULL (the seeded fields in
their enum's order, then the others in theirs) and does nothing afterwards; the daemon answers
with Relaticle's text, the same JSON as `Response::structured` encoded it, keys in PHP's order,
whenever it is an object. Measured on the local stack: with the seeded fields reset to NULL and a
field already at 1 (the lab VM's state), the start renumbered people as Email, Telefono, Qualifica,
LinkedIn, then the added field, and a second start changed nothing; a field then added from the
cockpit was last in the dialog and in the record form; a workspace seeded in a rolled-back
transaction got 1..n per entity. This does not prove the lab VM, or the order after an
administrator reorders fields in Relaticle's own panel, which no Aura identity uses.

**The CRM refuses a field change in Italian (prd.md §13, 2026-12-06).** Relaticle's
`CustomFieldDefinitionValidator` wrote its 23 messages as plain English strings, so the cockpit
showed "Il CRM ha rifiutato la richiesta:" followed by English, while the option plan's messages,
already behind `__()`, came in Italian. `aura.patch` puts each message behind `__()`, with its
interpolations as named placeholders, and adds the keys to Relaticle's `lang/en.json`, as an
upstream change would; `overlay/lang/it.json` carries their Italian and Laravel's "(and :count more
error[s])" summary. The build's parity check holds them to the English. The agent gets them in
Italian too, as it gets the rest of Relaticle under `APP_LOCALE=it`. Measured on the local stack:
an administrator adding a field another had just added under the same name (case aside) read
"Esiste già un campo chiamato … su people" in the dialog; a system field's rename answered the
Italian 422; the validator called with two and three faults gave "(e 1 altro errore)" and "(e
altri 2 errori)"; deleting a system field, "è un campo di sistema e non si può eliminare". The
entity stays Relaticle's code (`people`). The daemon's own checks, which the cockpit's form makes
unreachable, still answer `invalid_body` in English. This does not prove the lab VM, or Relaticle's
settings messages (`CustomFieldSettingsSchema`), which the cockpit never sends.

**The administrator deletes a custom field (prd.md §13, 2026-12-06).** The overlay answers `DELETE
/api/v1/aura/fields/{entity}/{field}` through Relaticle's `DeleteCustomField`: it checks
`FieldsManage`, refuses a system field, and refuses a shown field that records still hold a value
for ("Nascondi prima il campo, poi eliminalo"); the package's observer deletes the field's choices
and values with it. The daemon's `DELETE /api/crm/settings/fields/{entity}/{id}` passes its 204
through, and the cockpit's "Campi" dialog offers "Elimina" on every field but a system one, after
a confirmation that names it and keeps Relaticle's refusal in view. Measured on the local stack: an
empty field deleted at once; a field Marco Ferraris held a value for refused while shown, deleted
once hidden, and his record no longer carried its code; Carla's `DELETE` on an existing field was
403 and the field stayed; no value was left without its field. The live tier repeats it on
companies (member 403, shown with a value 422, hidden 204, 0 values left). This does not prove the
lab VM.

**The administrator edits a choice field's choices; the stages are one such field (prd.md §13,
2026-12-06).** The stage editor already did what any choice field needs, so the overlay's stage
endpoint became `OptionsController`, which also answers `GET|PUT
/api/v1/aura/fields/{entity}/{field}/options` for any field of the three entities, through the same
`SetCustomFieldOptions`; `aura/stages` stays as its case for the deals' `stage`. Both answer
`{options: [{id, name, color, records}]}`: the stage list's `stages` and `deals` keys are gone, and
the daemon, the agent and the cockpit read the one shape. The daemon serves
`GET|PUT /api/crm/settings/fields/{entity}/{id}/options` beside `/settings/stages`; the cockpit's
"Campi" dialog opens the same editor in place for a choice field ("Scelte di …"), in a record's
words instead of a deal's. Measured on the local stack: `[aura-misura] Canale` added with Fiera,
Web, Telefono; Marco Ferraris on Fiera, Laura Bianchi on Web; from the dialog Web renamed "Sito
web", Telefono moved up, "Passaparola" added, Fiera removed with its record moved to "Sito web".
The CRM then read Telefono 0, "Sito web" 2 (Web's id), Passaparola 0; Carla's record panel showed
Marco on "Sito web", and his history "Fiera → Sito web"; her `PUT` answered 403. A text field's
options read empty and a change to them is refused in Italian (422). The "Fasi" dialog still reads
the ten stages with their deals. This does not prove the lab VM, or the types the cockpit cannot
create (multi-select, radio, checkbox list, toggle buttons), which reach the same action.

**The administrator colours the stages; the board shows the colour (prd.md §13, 2026-12-06).**
Relaticle's options carry a colour from its 12-colour `OptionColor` palette, which its validator
alone accepts; `SetCustomFieldOptions` keeps an option's colour when none is sent and turns the
field's `enable_option_colors` on when one is. The options answer now says `colors`, that setting;
the daemon passes an option's `color` through, and the editor offers the palette beside each option
where the field shows colours (the stages do, seeded so), sending a colour only where it changes.
The MCP schema carries no colour, so the board reads the stage settings, which every CRM identity
may read, and gives each column the class of its stage's colour: a band on its header. The palette's
popover first opened under the dialog's overlay, out of reach, which no unit test saw (jsdom applies
no CSS): `PopoverContent` now sits at `z-[110]`, above the dialog's `z-[100]`, as the select's
menu already did. Measured on the local stack, on a stage of its own: `[aura-misura] Colore` added
in green, then recoloured blue; the CRM read `#05d17e`, then `#266df0`, the ten real stages'
colours unchanged; Carla's board showed the column's band in `rgb(38, 109, 240)`, 3 px, and no
"Fasi" button; the stage was then removed (10 stages left). This does not prove the lab VM, or a
colour on a choice field other than the stages, which the cockpit shows nowhere but the editor.

**One box searches the whole CRM (prd.md §13, 2026-12-06).** Relaticle's MCP `search` already
matches names, emails, phones, note bodies and task descriptions across the five entities, checks
`view` on each hit, and answers each with a canonical URL. The daemon gains a `search` verb with no
entity, whose only arguments are the text (1 to 255 characters, Relaticle's bound) and a limit of 5
per entity, behind `GET /api/crm/search?q=`; it answers each hit as the cockpit's entity and id and
says whether any entity had more. The id is read as Relaticle's `CanonicalRecordUrl::parse` reads
it: the path's last segment for a company, a person or a deal, but the list's deep link for a task
(`tasks?task=<id>`) and a note (`notes?tableAction=edit&tableActionRecord=<id>`), which have no
page. The first build read every id from the path, and the live run caught it on the first task
(`/api/crm/tasks/tasks`, 422): the unit fixture had invented task and note URLs while the
workspace held none to measure. The CRM's header gets "Cerca nel CRM": hits grouped by type; a
person, a company or a deal opens its panel in its tab; a task or a note opens its first person,
else company, else deal. Measured on the local stack as Carla: "ferraris-om", a part of the email
domain, found two contacts and the company; "saldatura" found the deal; an `[aura-misura]` task and
note on a contact each opened that contact; a blank and a 256-character text were refused with 400;
both records were then deleted. This does not prove the lab VM, the ranking on a large workspace,
or choice fields, which `search` skips.

**"Le mie attività": the tasks assigned to the reader (prd.md §13, 2026-12-06).** Measured first:
Relaticle assigns a new task to nobody, its writer included (`assignees_count` 0), so a list of
`assigned_to_me` would stay empty for every task the cockpit wrote. The cockpit now assigns: the
task form gains "Assegnata a", the writer by default, the workspace's members, or nobody; the daemon
admits `assignee_ids` on a task's write (one person in the cockpit; Relaticle refuses a non-member
with 422, measured) and serves `GET /api/crm/account` through `who-ami-tool`, answering the
person's id, name and time zone and the members' ids and names, never their emails or the token's
abilities. A task's assignees come only with a show (a list expands no to-many relation, measured),
so editing one reads it first. The view lists `{assigned_to_me: {$eq: true}, custom_fields:
{status: {$not_in: [<done>]}}}` sorted by `due_date` (no date last, measured), the done option
found by the names `TaskField::doneNames` gives it, and groups by due day in the person's time zone:
overdue, today, the next seven days (Relaticle's own week, `CrmSummaryQuery`), later, no date.
Ticking a task writes the done status; a task opens the record it belongs to, as the search does.
Measured on the local stack as Carla: a task added from Giulia Rossetti's panel was assigned to her
and due today; with three more of hers (overdue, in three days, done) and one of Bruno's, the view
showed exactly her three open ones in Scadute, Oggi and Prossimi 7 giorni; the overdue one, ticked,
read "Completata" and left; a click opened Giulia's panel; the five tasks were then deleted. This
does not prove the lab VM, a task the agent creates (the skill names `assignee_ids` but nothing
makes it assign the person who asks), or a task with several assignees edited in the cockpit, which
replaces them with the one chosen.

**"Panoramica": the CRM at a glance (prd.md §13, 2026-12-06).** The daemon gains a `summary` verb
(`get-crm-summary-tool`, no entity, no argument) behind `GET /api/crm/summary`, passed through: it
holds counts and stage names, no person and no record. Measured: its counts match the lists (9
contacts, 6 companies, 9 deals) and its `by_stage` the pipeline totals, keyed by stage name and
leaving out a stage without deals; its tasks are the team's, `overdue` before today and
`due_this_week` in `[today, today + 7 days)`, today included. The view shows the counts and the
pipeline value as tiles that open their list; the pipeline by stage in the board's order with the
stage colours of plan 4 (an empty stage at 0, a stage the settings do not name last), as bars of
one hue for one measure, validated against each mode's surface; the reader's own tasks due (Scadute,
Oggi, Prossimi 7 giorni, from the same read as "Le mie attività") and the team's from the summary.
"Panoramica" is the first tab, and the CRM opens on it (the operator's decision, 2026-12-06). Measured on the local stack as Carla, with two tasks of hers (overdue, today) and
one of Bruno's in two days: the tiles read 9, 6, 9 and 527.300; the ten stages matched
`/api/crm/pipeline`, "Analisi della percezione" at 0; her tiles read 1, 1, 0; the team's line 1
overdue and 2 within seven days (hers today and Bruno's), as the summary counted; the Scadute tile
opened her list; the tasks were then deleted. This does not prove the lab VM, a truncated summary
(over Relaticle's stage limit), or the amounts' currency, which Relaticle does not store.

**A task the agent writes is the asker's (prd.md §13, 2026-12-06).** Relaticle assigns a new task
to nobody, so one the agent created never showed in anyone's "Le mie attività". The operator chose
that it be assigned: the crm-aura skill now has the agent name `assignee_ids` on every task, by
default the person who asks (`crm__who-ami-tool`, which answers as that person through their own
token), a colleague they name otherwise, and a question when a name is ambiguous. Measured with
the model in the loop (`aura-model-in-the-loop`, the operator asking for a call-back to Giulia
Rossetti due tomorrow): the new section reached the prompt, `who-ami-tool` answered the operator,
`create-task-tool` with `assignee_ids` [the operator] and `people_ids` [Giulia] was accepted, and
the operator's cockpit then showed it under "Prossimi 7 giorni", in the overview's tile and in "Le
mie attività". This does not prove that a real model follows the skill: the replies were written
by hand.

**A list narrows by its choice fields (prd.md §13, 2026-12-06).** The sidebar of each list (the
deals' list included, which had none) offers every choice field of the schema with its options:
the options of one field are any of them, the fields all of them, as Atomic CRM's sidebar. The
operator is the one Relaticle lists for the field's type (`CustomFieldFilterSchema`): `$in` for
select, radio and toggle-buttons, `$has_any` for multi-select and checkbox-list, both by option id.
Measured as Carla, with an `[aura-misura]` select of the operator's on companies set on three of
six: one option listed 2, both 3, the filters cleared 6; the deals' list by Negoziazione/Revisione
1, with Prospezione 2, as `/api/crm/pipeline` counts them. This does not prove a multi-select field
live (plan 6, Task 2) or the lab VM.

**Tags are Relaticle's multi-select (prd.md §13, 2026-12-06).** The field settings add a
`multi-select` field ("Più scelte") with its choices, the daemon admitting it as it admits a
`select`. Measured on Relaticle 3.14.1: a record reads it as `[{id, label}]`, takes a list of
option ids, and `[]` clears it (so does `null`, read back as `[]`); it filters with `$has_any`,
`$has_none` and `$is_empty`; a new field's options have no colour (`colors: false`). The record
panel edits it as chips and shows them; the list shows them beside the name, after the toggle
badges; the sidebar filters by any of the options picked. Measured as the operator adding
`[aura-misura] Etichette` (Fiera, Web, Referenza) to contacts from the cockpit, and Carla tagging
Giulia Rossetti Fiera and Web from her panel: the PATCH carried the two option ids, the panel and
the row showed the two chips, the history recorded the change; Web listed 1, Referenza none,
Referenza or Fiera 1. The tags were cleared and the field deleted. This does not prove coloured
chips, a checkbox-list field (read and filtered as tags, not created by the cockpit) or the lab VM.

**A company's owner, and "Le mie" (prd.md §13, 2026-12-06).** Relaticle keeps one owner, a
company's `account_owner_id` (`accountOwner`, a workspace member); people and deals have only
their creator, so the cockpit gives them none. The company form edits the owner from the members,
as a task's assignee, and a new company is its writer's, as in Atomic CRM (Relaticle's
`CreateCompany` sets none). The companies' sidebar offers "Le mie" under "Solo": `accountOwner
$in [the reader's CRM id]`, the id `who-ami-tool` answers through the reader's own token; an id
changed in the browser would only list companies the reader may already see. Measured as Carla:
she took Cantine Dal Molin (`PATCH account_owner_id` her id), the panel read her as owner; a new
`[aura-misura] Vetreria` started with "carla@aura.test (tu)" and its POST carried her id; "Le
mie" listed exactly those two; the operator's "Le mie" listed none. Ownership reverted and the
company deleted. This does not prove the lab VM, or owners on people and deals, which Relaticle
does not have.

**Acting on several records at once (prd.md §13, 2026-12-06).** A list's rows carry a box, and the
header's box picks the page. A bar over the list counts the picked records and offers "Elimina",
behind one confirmation that names the count, and on deals "Sposta in fase". A bulk action is a
loop of the person's own single writes through the existing routes (`DELETE` and `PATCH
/api/crm/{entity}/{id}`), one record at a time, with progress, a stop checked before each record,
and the records that failed named; no batch endpoint and no new verb. Measured as Carla: three
`[aura-misura]` contacts deleted at once (`DELETE` 200 ×3), two deals moved from Prospezione to
Qualificazione (`PATCH` 200 ×2, the stage read back). Found while measuring: a click on a row's box
also opened the record, because SVAR's row listener is native and sits below React's root, so a
React `stopPropagation` arrives too late; the cell carries `data-action="ignore-click"`, the grid's
own way out (`delegateEvent`, `@svar-ui/lib-react`). This does not prove the lab VM, a selection
kept across pages (a new search, filter or list clears it; a page change does not, unmeasured), or
a failure mid-loop on the live stack (unit-tested only).

**The CRM on a phone (prd.md §13, 2026-12-06).** Measured at 390×844 (Chromium, touch) as Carla
before any change: no page overflowed, yet the list toolbar was one row 944 px wide inside a box
that clips without scrolling, so the search, Esporta, Importa, Dalla rubrica and Nuovo contatto
could not be reached, nor the "Le mie attività" tab; the name column shrank to 17 px (SVAR gives a
growing column without a width 17 px as its least, and the fixed columns took the screen); the
filters were hidden below `md`; the record panel shared the row with the list and the list's pager
showed through it. Now the toolbar wraps and its buttons show their icon alone below `sm` (the
words stay their accessible name); the tabs scroll sideways; the name column keeps 200 px and the
grid scrolls beside it; a "Filtri" button below `md` opens the sidebar over the list, closed by
"Mostra l'elenco"; the panel covers the screen below `md`. Measured again: every control on screen
or in a box that scrolls under a finger, "Oggi" narrowed 9 contacts to 5, the panel 390×844 and
closed by its button; the desktop at 1440 unchanged (toolbar words shown, sidebar beside the list,
"Filtri" hidden). This does not prove a real phone or Safari on iOS, a tablet between `md` and
`lg`, or the import, address-book and settings dialogs on a phone, which were not opened.

**The CRM recipe is default-on in the appliance (prd.md §13, 2026-12-07).** It was install-on-demand
"until plan 2 closes" (`2026-12-05-crm-cockpit-view-design.md`; plan decision 7). Measured on the lab
VM on 2026-12-07 at revision `12fe99ff0`: the updater brought the CRM by itself (`env: initialized
AURA_CRM_IMAGE`, `aura-crm`, its worker and its scheduler pulled and healthy), but Aura mounted
calendar, memory, whatsapp and the Craft servers and no `crm`, so the cockpit's CRM read "not
installed". This is the trap calendar and whatsapp had: a healthy sidecar the agent has no tools
for, with no error on either side. The operator's rule is that nothing is installed by hand on an
appliance, so `crm` joins the container's default-on recipes. An explicit `aura mcp disable crm`
still wins, its first-party grant follows from the catalog as the others' do, and outside the
container it stays off. The sidecar's issuer, JWKS and audiences were read on the VM and match the
ones whatsapp and gofer mount with. This does not prove the mount itself, which the next update on
the VM shows, nor an identity without an email, which Relaticle's guard refuses.

**Gofer serves Aura's identities, measured (prd.md §13, 2026-12-07).** Plan 1 of the Gofer
migration closed with the lab VM on image `0.25.0-aura.5`.
- **Deployment.** Gofer runs as `aura-gofer` in managed mode, pinned by digest. Aura mounts it as
  `recipe:mail`. It is not default-on: the PIM keeps serving until plan 4.
- **Host check.** Gofer answered 421 for `Host: aura-gofer:8090`. `GOFER_TRUSTED_HOSTS` fixes it,
  and it passes the Host check only, never the cookie origin check.
- **Token contract.** Issuer `http://127.0.0.1:9080`, JWKS `http://aura:9080/oauth/jwks`, scope
  `mcp:tools`, and an audience equal to the mounted URL byte for byte (`Gofer()+"/mcp"`, with or
  without the trailing slash, on both the loopback and the compose spelling).
- **One user per identity.** Gofer creates one user and one per-user store for each Aura identity,
  on its first token. The Gofer user's id is Aura's `sub`.
- **Isolation.** Every MCP tool serves the caller's own store. Isolation between two identities was
  verified live.
- **Grants.** The keeper renews every person's first-party grant when a server is enabled.
- **Schema rule.** Upstream keeps its schema numbers. The fork's migrations go last and repair by
  existence checks.
- **Migration.** aura.5 moved the schema from 156 to 162. It was dry-run on a snapshot of the
  stopped volume, then applied live with the same result.

This does not prove:
- OAuth accounts (Gmail, Microsoft);
- Gofer's `/admin` console;
- sign-in policies on MCP tokens, which outlive them (an open design question for plan 2);
- isolation between identities on distinct external mailboxes: both identities used the same
  GreenMail mailbox.

Evidence: `docs/superpowers/verification/2026-12-02-gofer-serves-aura-identities.md`.

**Outlook mail leaves over SMTP, measured (prd.md §13, 2026-12-13).** Microsoft bounces mail
sent through Graph `/me/sendMail` by an outside app from a personal outlook.com account
(`550 5.7.501 … AS(130)`; measured 2026-12-12 on every Graph path, reported by others on
Microsoft Q&A since about 2026-11-30, with no fix from Microsoft). Gofer `0.27.0-aura.3` sends
an Outlook message over `smtp-mail.outlook.com:587`, with STARTTLS and XOAUTH2, when the grant
holds `SMTP.Send`. The token is refreshed by the grant's own app, for
`https://outlook.office.com/SMTP.Send`.
- **Measured on the lab VM:**
  - a message from Posta's Outlook account reached the operator's Gmail inbox, sent on the first
    attempt, with no fallback to Graph and no bounce;
  - a reply from Gmail came back to Outlook;
  - Microsoft filed the Sent copy by itself.
- **Exchange rewrites the `Message-ID` of an SMTP submission.** Posta's local Sent row and
  Microsoft's copy therefore do not match, and the Sent view showed the message twice.
- **The rule:**
  - Graph is used only when Microsoft refuses SMTP authentication, before `MAIL FROM`;
  - a failure after `DATA` is ambiguous and never resent;
  - a grant without `SMTP.Send` stays on Graph;
  - a reconnect asks for `SMTP.Send` through the grant's own app, with Graph names only, because
    device code refuses mixed resources.

This does not prove:
- the Graph fallback or the ambiguous case, which were tested against a fake server only;
- a reconnect consent through the pushed app, because the only grant already held `SMTP.Send`;
- work or school accounts;
- new Outlook accounts added in Posta, which sign in without `SMTP.Send`.

Evidence: `docs/superpowers/verification/2026-12-09-gofer-mail-inside-the-cockpit.md` (Task 6b).

**The mail inside the cockpit is closed, measured (prd.md §13, 2026-12-14).** Gofer
`0.27.0-aura.5` serves Posta under `/MailClient/`, signed in by the cockpit's session.
- **Measured on the lab VM**, by LAN address and through the tunnel:
  - the IMAP, Gmail and Outlook accounts open in Posta;
  - every request a crawl of Posta made stayed under `/MailClient/`, except Cloudflare's injected
    email decoder;
  - signing out of the cockpit turns every Posta path into `401`;
  - a second identity gets a Gofer user and store of its own, and the first identity's message
    ids answer `404` or list nothing;
  - the widened Outlook grant creates categories through Graph with no new consent.
- **IMAP IDLE runs only while the owner has Posta open**: upstream's managed mode polls everyone
  else. With Posta closed, a message reached Posta, and so Aura, 3 min 42 s after it was sent.
- **Posta cannot delete or rename an Outlook category**; only Gmail labels have those actions.

This does not prove:
- isolation when the second identity links its own external mailbox, or through its agent;
- writes made with another identity's message ids;
- more than two identities, or both online at once.

Evidence: `docs/superpowers/verification/2026-12-09-gofer-mail-inside-the-cockpit.md` (the
closing run).

**Files in the CRM, measured before any design (prd.md §13, 2026-12-10).** Measured on the local
stack, Relaticle 3.14.1 with its files on Garage, as Carla and the operator, through Relaticle's MCP
with two measurement tokens that were then deleted.
- **A file lives in a rich text.** `upload-file` (base64 or an `upload_id` from `create-upload-url`;
  pdf, doc(x), xlsx, pptx and four image types; 10 MB; 60 calls an hour per workspace) stores it
  as pending and answers a markdown link to `/media/{uuid}`. A note body or task description that
  references it claims it into the record's `attachments` collection; a file no rich text on the
  record references any more is deleted on the next save (`UploadClaims`). No tool attaches a file
  to a person, company or deal on its own.
- **Stored stable, read signed.** The body is stored with `<a href=".../media/{uuid}">` for a
  document and `<img data-id="{uuid}">` for an image. Every read rewrites both to
  `/media/{uuid}?expires=…&signature=…`, valid 30 minutes, the same for every member who reads
  it.
- **The signature is the permission.** `/media/{uuid}` checks the signature only. With it: 200,
  `Content-Disposition: attachment` for a document, `inline` for an image, CSP `sandbox`,
  `no-store`. Without it, with it altered, or with one more query parameter: 403.
- **It is signed for the host the call arrived on, not for `APP_URL`.** Read with
  `Host: 127.0.0.1:9999`, the links read `http://127.0.0.1:9999/media/…`. Fetched over port 8098
  with that Host they answered 200; with `Host: 127.0.0.1:8098`, 403. A Host that is not trusted
  answers 400. So a daemon that forwards to the same base it called keeps the signature valid, in
  Compose and natively alike.
- **What the cockpit does today (a defect).** The daemon hands the body on unchanged, so the
  browser receives Relaticle's own address (`http://127.0.0.1:8098/media/…` here,
  `http://aura-crm:8080/…` in Compose, which a browser cannot reach): the document's link is dead on
  the appliance. The image shows as its name (`🖼 name`), and the note's text becomes read-only in
  the cockpit, because the editor keeps no image (`mailEditorDrops`). The agent can call
  `upload-file` (risk class mutate, no card), but only with the file written out as base64 in its
  own call.
- **A note deleted is soft-deleted.** Its files stay in `attachments`, to come back with a restore.

This does not prove: a file over 1 KB (the PDF was 193 bytes, the PNG 123), the hourly limit, a
member of another workspace, the agent uploading a real file, or the lab VM.

**A CRM file opens through the daemon (prd.md §13, 2026-12-10).** The daemon rewrites every signed
link `<CRM base>/media/<uuid>?expires=…&signature=…` in a CRM answer to
`/api/crm/media/<uuid>?…`, byte for byte, keeping the separator Relaticle wrote. `GET
/api/crm/media/{uuid}` needs a session. It forwards only the two signed parameters to the same base
the MCP route is mounted on (`sidecarurl.CRM()`), so the signature, which is bound to that host,
stays valid. It hands back the file with Relaticle's type, disposition, cache and CSP headers, and
answers 403 as `crm_media_expired`. The signature remains the access check. The cockpit makes these
links absolute before its editor, which keeps only web addresses. A save sends them back absolute,
and Relaticle stores them as its stable `/media/<uuid>` link. Measured live: the browser asked only
the cockpit's host; the PDF downloaded and the PNG opened; a tampered signature got 403; a note
holding only a PDF was edited and saved, and its file stayed claimed. This does not prove the
Compose address, an expired link (only a tampered one), or the lab VM. Evidence:
`docs/superpowers/verification/2026-12-10-crm-files-and-vcard.md`.

**A file is attached from the cockpit (prd.md §13, 2026-12-10).** Relaticle 3.15.1 receives a
file in three steps, measured over MCP:
- `create-upload-url` answers an `upload_id`, and a URL on the MCP route's own base, signed for 5
  minutes, with the header to send;
- a PUT of the bytes to that URL answers 204, and needs a Content-Length;
- `upload-file {upload_id, filename}` answers as its base64 form does.

`POST /api/crm/files` (multipart `file`, at most 10 MiB) runs these steps as the signed-in person.
It PUTs only to `<CRM base>/mcp/uploads/` and answers upload-file's answer with the link
rewritten. The two verbs are workspace verbs of the caller's table, so the browser names no tool.
Relaticle judges the type by name and by content, and its refusal reaches the form in its own
Italian words. "Allega un file" sits under every editable rich text. It adds a paragraph linking
the file by its name; saving the text makes Relaticle store the stable link and tie the file to
the record.

Measured live: a PDF was attached to a new note on Giulia, saved, claimed into the note's
`attachments`, and downloaded from the reopened panel; a `.exe` was refused, with Relaticle's
reason shown. This does not prove a task's description live, an image, a file near 10 MB, or the
lab VM. Evidence: `docs/superpowers/verification/2026-12-10-crm-files-and-vcard.md`.

**A contact's vCard (prd.md §13, 2026-12-10).** "Scarica vCard" on a person's panel builds a vCard
3.0 in the browser with `vcard-creator` 1.1.0 (MIT, no dependencies). It writes:
- the name, split for `N` at the first word (Relaticle keeps one name);
- the company and the job title;
- every email and phone;
- one `URL` per LinkedIn link.

The card is saved as `<name>.vcf`, and the daemon is not involved. Measured live: `linkedin` is a
`link` field, a list like the emails (a lone string is refused on write). Giulia Rossetti's file
and a person with two of each value read back field for field. This does not prove an import into
a real phone, or the lab VM. Evidence:
`docs/superpowers/verification/2026-12-10-crm-files-and-vcard.md`.

### Mail accounts: connect and repair in Settings — measured 2026-11-23

**Where accounts are managed.** Every identity adds and repairs its mailboxes in Settings → «Posta e calendario»
(spec `2026-11-20-pim-account-connect-repair-design.md`).

**What the PIM does.**
- **Discovery.** It finds the servers from the address, the way Thunderbird does.
- **Verify before storing.** It checks a mailbox over TLS (SSL or required STARTTLS) before storing it.
- **Encryption.** It stores the password encrypted.
- **Private hosts.**
  - Each account records whether private hosts are allowed. The PIM sets this from Aura's header: the header comes only for `identity.create`, and it is set on create and on a PATCH that changes a server.
  - Every connection the account makes goes through `HostGuard` with that permission: the watch, the pool, the send and `/verify`.

**What Aura does.** It relays the calls and keeps passwords out of the idempotency ledger (HMAC fingerprint). A
successful repair wakes the account's watch.

**Measured on the lab VM** (verification `2026-11-23-pim-account-connect-repair-live.md`).
- After the update, the stored password carried `ENC:`.
- The Aruba mailbox was read, and sent through, over the guarded TLS socket.
- A wrong password on a new account answered `auth_failed` with nothing stored.
- A provider-side password change failed the watch as `provider_auth` on its next tick, and «Cambia password» with the new password was accepted.

**What the run did not prove.**
- **Aruba wrong passwords.** A wrong password at Aruba ran out of the 12 s auth budget and read as an unreachable server. The cause is likely MailKit trying each password mechanism against Dovecot's growing penalty; this is a PIM follow-up.
- **The member path** (private host refused, Settings deep link) was not run live.
- **Resuming the watch after a repair** was not observed, because the operator had stopped the watch first.
- **The live Playwright spec** still skips in CI until the web-e2e job runs `scripts/pim_tls_mail_up.sh`.

### Private MCP sign-in browser — measured 2026-11-02/03

Evidence: [spike and provider acceptance](docs/superpowers/verification/2026-11-02-sign-in-browser-spike.md),
[live TLS/resources/cleanup](docs/superpowers/verification/2026-11-03-sign-in-browser-live.md).
The operator accepted Canva, Linear and Notion; Linear/Notion saved fresh grants
and listed 38/72 tools on appliance revision `46ef829da`. GitHub was excluded.
Google keeps the working Web-client relay described below, confirmed by the
operator on 2026-11-03; no Desktop-client migration was performed.

An OAuth MCP card opens a private Chromium desktop for one identity and flow.
The assistant has no browser/tool route to it. The existing SDK and Flows own
OAuth; `internal/browserlogin` supplies the shared lifecycle, while ChatGPT keeps
its existing launcher. A callback sidecar owns the netns, the real egress floor
comes up first, and then the desktop starts. The loopback callback is
`http://127.0.0.1:43121/aura/mcp/oauth/callback`; a registered loopback redirect
is retained byte for byte. Closing/expiry removes all three containers and the
anonymous profile volume. Boot sweep removes orphans. A failed reauthorization
preserves a stored grant. Refresh `invalid_grant` marks `refused_at`; transient
failures do not, and a successful save clears it.

The dedicated desktop origin reuses the cockpit's hostname and scheme on port
8444 by default. Ownership and WebSocket Origin are checked before an exec dial;
the proxy strips cockpit credentials and enforces CSP. The cockpit frames it
with `sandbox="allow-scripts allow-same-origin"`, native frame/WebSocket origin
controls and explicit clipboard permissions. The ordinary opaque-origin sandbox
failed because stock Selkies needs storage. Whole-cockpit CrossOriginProtection
refuses writes from the desktop's different origin despite same-site cookies.
Owner-bound session metadata/readiness exposes no consent URL and lets the page
offer certificate onboarding before showing a frame. Ordinary Edge framing was
accepted; an isolated actual-bundle Edge run with a genuinely untrusted desktop
certificate displayed trust/retry/own-browser actions and no ready iframe. That
negative fixture used an HTTP-loopback parent, not a new trusted-parent install.

The 2026-11-03 shared-origin fixture also measured that a native MCP Apps view can
read a sibling desktop sharing its origin through the frame tree. The proxy must
therefore refuse a stream on the configured MCP Apps origin before exec, and a
start using that origin must select own-browser paste-back before preflight or
admission. Co-hosting these GUIs is unsupported; no additional listener, origin
setting or image is introduced. Default inline sign-in remains available while
the MCP Apps origin is unset. This restriction follows from a synthetic DOM read,
not a measured exposure of a user's browser.
The programmable MCP sandbox document must also refuse unconfigured and other
origins, keeping its same-origin view scripts off the private desktop origin.

`AURA_SIGNIN_BROWSER_IMAGE` pins the separate, first-use desktop image; it is not
in the appliance payload. The card asks before its 1.17 GB download and reports
shared progress. The measured image is 4,661,934,168 bytes and its earlier cold
pull took 225 seconds. Retain an 8 GiB disk preflight and 1.5 GiB desktop cap: the
five-minute public Canva probe peaked at 663.56 MiB with zero OOM kills. Native
SIGKILL/orphan sweep removed all three containers and the anonymous profile volume.
These measurements cover the available 15.1 GiB/eight-CPU VM, not smaller hosts,
every authenticated page or the appliance daemon's full restart sequence.

Insecure LAN HTTP, tunnel access, incompatible dedicated origins, an unavailable
image or insufficient disk uses the explicit own-browser paste-back. A complete
return address is limited to 16 KiB and accepted only for the owner, active flow
and matching constant-time state; refusal, replay and expiry remain explicit.
The old public MCP callback now returns 404. Google retains its public callback
and `AURA_WEB_PUBLIC_URL` remains while its return-origin reader is live.

The published client-metadata document still names the MCP relay, which forwards
to the private loopback listener as well as supporting explicit paste-back.
Direct ElevenLabs loopback registration remains unmeasured. Removing the MCP
relay is a separate job only after that optional measurement and updates to all
known installs; the Google relay stays. No Cloudflare-site change is part of
this implementation.

Google account linking in the PIM sidecar uses a Web OAuth client that the operator
creates, and one shared relay page
(`https://chetto1983-aura-connect.pages.dev/google/callback/`) as its only redirect URI,
identical for every install — Home Assistant's my.home-assistant.io shape. The site is built by
Cloudflare Pages from gitlab.com/Chetto1983/aura-connect. It moved there from GitHub Pages on
2026-10-13, after the flagged GitHub account turned every address into a 404, and the move is
permanent ([ledger](docs/superpowers/verification/2026-10-13-aura-connect-cloudflare-pages.md)).
The PIM sidecar builds the consent URL from its own `GoogleOAuthRelayUrl`, which `compose.yaml`
sets as `CALENDAR_MCP_CalendarMcp__GoogleOAuthRelayUrl`.
The install names its own callback in `state`, the relay forwards the browser there, and
the install exchanges the code itself with PKCE; the relay holds no secret and forwards
only to `/admin/auth/google/callback`. Aura ships no shared Google client: its secret
would be public in the published images, and a shared client behind a public relay lets
anyone redeem codes consented to "Aura". Measured 2026-09-23 on a LAN VM with the browser
on another PC: a Desktop client's loopback redirect reached the sidecar only while an SSH
forward bridged the browser's `localhost:8093` (two links through it, zero callbacks after
it closed); through the relay a Web client linked with no forward. The same run measured
account writes answered 250-500 ms before the sidecar's registry reloaded them, so the
admin API now reloads configuration before responding. Not measured: Google refusing a
raw LAN IP as a Web redirect URI (its documented rule) and a run through a Cloudflare
tunnel.

The install's side of that return lives in the daemon, not in Caddy. `google/start` passes
the sidecar `returnBase` = the origin of `AURA_WEB_PUBLIC_URL`, else the origin the cockpit
request arrived on. The daemon serves `/admin/auth/google/callback` as a public route on every
origin, because the cross-site return carries no session cookie. It forwards the route to the
sidecar without a token; the sidecar authenticates it by the one-time `state`. The Caddy route
and `AURA_PIM_EXTERNAL_BASE_URL` are gone.

Measured 2026-09-23 on the same VM after the edge updater delivered image revision `5b7cbae`:
- the key was removed from `.env`;
- Caddy was recreated without the route;
- a connect from a Windows browser at `https://192.168.101.158` stored the Google token at
  09:01:30 UTC through the daemon route;
- `GET /api/connect/pim/accounts/{id}/status` answered `linked: true` through the proxy. The
  cockpit's Google panel polls this every 2 s to replace itself with a confirmation.

Also measured, the same morning:
- An Outlook.com account linked by device code, with no redirect at all: code issued at
  09:10:56 UTC, success at 09:11:42, MSAL cache written with mode 600.
- Asked in the cockpit chat, the agent read both accounts through one `list_calendars` call:
  three Google calendars and four Outlook calendars. That proves the stored tokens against the
  Google Calendar API and Microsoft Graph, not only the link.

Not measured live: the panel's switch itself (unit tests only) and the return through a
Cloudflare tunnel.

A remote MCP server whose authorization server offers no registration endpoint is reached
with Aura's Client ID Metadata Document, published beside the Google relay at
`https://chetto1983-aura-connect.pages.dev/mcp/client-metadata.json` (until 2026-10-13 at
`chetto1983.github.io/aura-connect/…`, the address the 2026-09-23 measurements below used). The
document's only
redirect URI is a relay page next to it (`.../mcp/callback/`). The relay works like the
Google one and forwards only to its allowlisted destinations. The older cockpit
`/api/governance/mcp/authorization/callback` destination is retired in current Aura;
the container and `aura mcp login` use the loopback listener. The document is a fallback: a mount presents the
operator's pre-registered client, else registers dynamically, and signs in with the document
only when the SDK reports no registration method. Linear and Notion advertise metadata
documents too (measured 2026-09-23); they keep signing in through dynamic registration on the
caller's own redirect.

Measured 2026-09-23 against ElevenLabs' hosted MCP:
- Its authorization metadata advertises `client_id_metadata_document_supported` and no
  `registration_endpoint`. An `xi-api-key` is refused on the hosted MCP.
- Its protected-resource metadata names `https://api.us.elevenlabs.io/v1/mcp`, not the
  documented `https://api.elevenlabs.io/v1/mcp`. go-sdk v1.7.0 enforces that match (RFC 9728
  §3.3) and fails discovery on the documented URL, so the server is configured with the
  `api.us` one.
- Given an unknown document URL, it fetched it and refused with `invalid_client: Client
  metadata document returned HTTP 404`: no domain allowlist before the fetch.
- Given Aura's published document and relay redirect, its consent screen named "Aura" and
  warned that the app is self-declared. Its API answered 200 with `metadata_document_host:
  chetto1983.github.io`, `has_localhost_only_redirects: false` and `requires_paid_plan: false`.

Measured 2026-09-23 through Aura, on the LAN VM running image revision `8314e5310`, with the
cockpit reached over HTTPS and the server configured at the `api.us` URL:
- The mount before consent refused with "this identity has not authorized this server"
  (10:33:32 UTC), instead of the SDK's "no configured client registration methods".
- Connect → ElevenLabs consent → relay → cockpit callback → code exchange stored the grant
  at 10:33:52 and mounted 120 tools at 10:33:56. The grant holds all 7 advertised scopes, a
  refresh token, and an access token that expires one hour after issue.
- Asked in the cockpit chat, the agent found `elevenlabs__agents_list` through `tool_search`
  and called it. The stored tool turn is ElevenLabs' own answer, `{"agents": [], "has_more":
  false}`, for a workspace with no agents. That proves the token against ElevenLabs' API,
  not only against the MCP endpoint.
- After the updater restarted the daemon on revision `7b6f110ad` (10:44:10), the server
  remounted from the stored grant with 120 tools and no consent. Linear remounted the same
  way, through its dynamic registration (68 tools).

Measured 2026-10-13 on the lab VM, after the document moved
([ledger](docs/superpowers/verification/2026-10-13-aura-connect-cloudflare-pages.md)):
- ElevenLabs re-fetches the document named by the grant's `client_id` on refresh. It refused
  every refresh of the grant issued to the old address with `invalid_client: Client metadata
  document returned HTTP 404`.
- Re-authorize then failed on that same refresh, because the flow restored the stored grant.
  Since `7e2a7664d`, a session that runs an authorization (the cockpit flow, `aura mcp login`)
  does not restore the stored grant. It obtains a new one; unattended mounts still restore.
- After a fresh consent for the new document, the server mounted 160 tools.

Still not measured: a successful refresh. Not observable from Aura's logs: which
token-endpoint auth style ElevenLabs accepted. The SDK
leaves a document client on x/oauth2's auto-detection, which tries HTTP Basic first and
the body on refusal; the exchange succeeded, but the retry is proven only in-process.

**A file goes to a tool by its path, measured 2027-01-01**
(`docs/superpowers/verification/2027-01-01-files-to-tools.md`). Until that day the model wrote a file's base64 in the
call, and the approval card showed it. Now a text argument whose JSON Schema says `contentEncoding: "base64"` is
presented to the model as the path of a file in `/workspace`, on any server. Aura reads the file from the caller's box
and fills in the bytes when the call runs. The transcript, the approval, the ledger and the logs keep the path.
- A picture of 4.4 MB and a PDF went through Gofer and came back from the inbox byte for byte: a file of the chat, one
  Aura had made, and the attachments of received mails.
- **Limits:** 20 files and 25 MB a call, one call with files at a time in the process, its place given back with the
  answer or after three minutes. 50 MB a call took 397 to 559 MB of heap in a container of 768 MB; with 25 MB a card, a
  check and a send in a row peak at 181 MB.
- A mark reached through `$ref` or `anyOf` is left as the server wrote it. HTTP 413 to a call's first request counts as
  not sent.
- This does not prove: a file near 25 MB through the real container, or a server other than Gofer.

A file an MCP result carries (an embedded blob, or a `resource_link` Aura reads back on the
calling session) lands in the caller's box at `/workspace/mcp-files/<request-id>/<server>/<name>`
for one turn. The model sees only a footer with path, type, size and sha256, and the turn's end
removes the directory; a turn that pauses for the person keeps it. A directory left
behind is swept, once it is 72 h old (24 h before 2027-01-01, less than the two days a card waits), by the next call that
writes a file into that box. Caps: 25 MiB per file, 50 MiB per call.
Measured 2026-09-24 on the LAN VM, driven through the cockpit API with the operator's own
account and real mailbox and chat (read-only). The images were `aura` `dfdfd3b6c`, then
`c08fd7789`, `aura-pim-mcp` `6734385` and `whatsapp-mcp` `7a0e479`, then `1ec0233`, all
installed by the updater:
- **Mail** (request `01a0d47b-f658-7058-a063-e707cdbc05da`). `get_email_attachment` returned a
  link to an 814,316-byte PDF. The stash declared `application/octet-stream`; the footer said
  `application/pdf`, taken from the name. `pdfinfo` on the path gave 7 pages.
  - The call took 4,975 ms, including the upstream mail fetch, the link read and the box write.
  - The ledger kept 623 bytes of result and none of the file.
  - The file existed at 17:35:36 UTC. The turn ended at 17:35:42.3, and the file was gone at
    17:35:43.
- **WhatsApp.**

  | File | Size | `download_media` |
  |---|---|---|
  | chat image (`image/jpeg`, 1152×2048) | 226,802 B | 1,605 ms |
  | status image | 93,018 B | 1,455 ms |
  | channel image | 137,329 B | 1,117 ms |
  | document (sender's name `…pranzo.md` kept) | 17,214 B | 893 ms |

  Every file was gone within seconds of its turn ending. `turn cleanup failed` was logged 0 times
  across the run's 9 file-writing turns.
- **Two fork defects the run found**, fixed and measured again the same day:
  - Channel (newsletter) media failed with "incomplete media information". Channel media is
    unencrypted: the rows had no `media_key` or `file_enc_sha256`, and the bridge demanded both.
    Fixed in `98b8d64`.
  - A `.md` document was declared `application/octet-stream`, because Python 3.11's table has no
    `.md`. Fixed in `1ec0233`.
- **Orphan sweep** (request `01a0d4c1-b472-7074-9bcc-63329a598d1d`). A 2-day-old
  `req-e2e-orphan` planted in the box's volume was removed by the next file-writing call, and a
  fresh sibling survived.
- **Largest attachments in the mailbox** (requests `01a0d4d3-34d6-…` and `01a0d4d3-e4f1-…`).
  There were four photos of 9.5 to 10.5 MB, two per turn, fetched by parallel calls within one
  minute, and each byte count matched in the box.

  | | Before | Peak | Delta | Container limit |
  |---|---|---|---|---|
  | `aura` memory | 99 MiB | 204 MiB | +105 MiB for two ~10 MB files | 768 MiB |
  | `aura-pim-mcp` memory | 473 MiB | 662 MiB | +189 MiB | — |

  - `aura` settled at 189 MiB after the turn.
  - The pair of calls took 8.1 s and 9.9 s, then 5.9 s and 9.8 s. The sink's lock serializes
    the two box writes.

What this does NOT prove:
- servers other than these two forks;
- a file near the 25 MiB cap. The largest in the mailbox was 10.5 MB. By linear extrapolation,
  about 5× the bytes in `aura`'s memory, a call at the 50 MiB cap would add ~260 MiB, and two
  such calls in parallel would approach the 768 MiB limit. That is unmeasured;
- a PNG the bridge saved as `.jpg`: no such media was in the chats, and only the fork's unit test
  covers it.

The added latency of the link read alone was not separated from each call's own work.
A file the model derives outside `mcp-files` (a `pdftotext` dump in `/workspace`) outlives the
turn by design, and this run deleted it by hand.

**An image in the box reaches the model natively.** This was measured on VM .158 with the chat
model `gemma4:31b-cloud` on Ollama. The first run of "what is in this photo" went unanswered: a
native image part then came only from the user's own uploads, and `read_file` refused binaries.

Now `read_file` on an image in `/workspace` attaches it as a user message after the tool results.
- It rides every later request of the turn, the forced final answer included, up to 8 images per
  turn.
- It is gated on the model's image capability, as uploads are
  (`openai_compat/request_tool_media.go`).
- Before sending, the image is downscaled to a 1024 px long edge and capped at 2 MiB. A JPEG or
  PNG that already fits goes out as it is. Any other format goes out as a JPEG (a GIF as its first
  frame). An image that does not fully decode is refused.

| Run (revision, UTC) | What the model answered | Checked against |
|---|---|---|
| Latest WhatsApp photo: 850×850 JPEG, 11,858 B, from a channel (`615a86a72`, 2026-09-24 22:03) | A white STRONG router with two external antennas | The image itself. The caption names only "Strong Router 4G WiFi". |
| Follow-up on the same photo (`615a86a72`, 22:05) | "WPS" under the last light, and 6 lights | The image has 7 lights. "WPS" is printed only on the image. The count is the model's error, not a lost pixel: 850 px goes out unscaled. |
| Two 12 MP mail photos: 4032×3024, 9.5 and 10.5 MB, fetched and read in parallel (`615a86a72`, 22:06) | A gas hob, a moka, a coffee pack reading "Intenso", a yellow tape measure | Text on the pack, not in the mail |
| A 6000×4000 JPEG planted in the box, a random 4-digit number drawn on it (`6addc0f39`, 22:29) | `read_file` refused it as over the pixel bound. The model shrank it with Pillow through `shell_exec`, read the copy, and answered "5403, orange". | The number was written only to a file outside the VM; it matched. |

- **Memory, two 12 MP reads** (`615a86a72`, before the per-color-model bound). `aura` went from 126 MiB to 273 after the two fetches, 398 after
  the two reads, and a 452 MiB peak (VmHWM 507) of 768.
  - The anon memory, 415 MiB just after, was back at 241 MiB five minutes later. The Go scavenger
    returns it, and no `GOMEMLIMIT` is set.
  - On `6addc0f39`, the 24 MP refusal cost nothing, because it is decided from the header. The
    2000×1333 copy the model then read added ~66 MiB.
- **The decode bound depends on the color model.** One `DownscaleForVision` call was measured in
  WSL, each image in a fresh process: VmHWM minus that of an empty process.

  | Image | 12 MP | 40 MP |
  |---|---|---|
  | baseline 4:2:0 JPEG | 120 MiB | 235 MiB |
  | progressive 4:4:4 JPEG | 280 MiB | 756 MiB |
  | progressive CMYK JPEG | 390 MiB | 1,116 MiB |

  - With a 300 MiB budget per decode, the bounds are YCbCr 12.36 MP, CMYK 8.47 MP, gray 22.77 MP
    and anything else 10.11 MP (`6addc0f39`). Go keeps every coefficient of a progressive JPEG
    until its last scan.
  - Over the bound, `read_file` refuses, and says `shell_exec` can shrink the image. An upload goes
    to the OCR sidecar unshrunk.

What this does NOT prove:
- the `tool_media_count` trace field on the VM. The reasoning trace is off there
  (`AURA_REASONING_TRACE`), so delivery is proven by what only the image carries;
- the WSL decode figures inside the aura container, whose own heap comes on top;
- an animated GIF (only its first frame is decoded), lossy WebP, or a 16-bit gray PNG;
- the forced final answer after an image read (a tripped step, wallclock or dedup budget): only a
  fake-client test covers it (`b1870d66b`);
- chat models other than `gemma4:31b-cloud`.

Deferral follows usage and bounded slots. The current bridge qualifies servers with
at most four model-facing tools for two always-loaded slots in deterministic order.
Overflow stays discoverable. Four memory entry points remain loaded; the rest can be
found through search. An unmeasured global tool-count target cannot justify making
tools unreachable. MCP UI resources are rendering metadata, not extra model instructions.

The calendar recipe never takes an always-loaded slot (2026-10-03). Its one model-facing
tool qualified by count, but the manifest a real turn sent measured 43,403 characters
across 19 tools, and `calendar__calendar` alone was 13,136 of them (30%): the PIM schema
rode in every turn, including turns about nothing on the calendar. It is now reached
through `tool_search` like the WhatsApp surface. Native tools and the memory core are
unchanged: of the 43,403, the 15 native tools were 26,664 and the memory core 3,603.

The 3,603 came from the stale pinned E2E image and its three core tools. Measured again
the same day on a live turn (master `4417ae04c`, memory MCP built from that commit, the
request captured at the OpenAI-compatible endpoint): the manifest is 35,729 characters
across 19 tools, the 15 native tools at 26,664 and the memory core at 9,065 (`batch`
3,675, `upsert_fact` 2,596, `recall` 2,043, `entities` 751), calendar at 0. The second
always-loaded slot stayed unused: the WhatsApp image the stack ran (`sha-a463da5`, the
one CI pins) advertises 15 tools, over `maxAlwaysLoadedMCPTools`, so it is deferred by
count. The 18,554 first written here for the memory core counted the raw `tools/list`
entries, whose output schemas, annotations and titles never reach the manifest.

This does not establish:
- how often a turn needs the calendar, or what the extra `tool_search` round trip costs
  when it does: no usage data was read;
- token counts: every figure here is characters of serialized JSON;
- whether the WhatsApp tool schemas changed between the two images. The tool count did
  not: `whatsapp-mcp:latest` as published on 2026-09-24 (`1ec0233`) advertises the same
  15 tool names as the CI pin, so it is deferred on an appliance too. The curated
  WhatsApp merge that would bring it to 3 tools has not landed.

*Amended 2026-11-25: the PIM split.* The one 13,136-character schema is gone. The PIM is 29 tools,
each with only its own parameters, and the recipe still never takes an always-loaded slot. Twenty-nine
is over the slot rule anyway.
- **Roster cost.** The deferred roster carries every name on every turn. On the C7 corpus, the
  `calendar` line grew from 30 to 811 bytes, and the whole roster from 2,052 to 2,874 bytes
  (`docs/superpowers/verification/2026-11-24-pim-tool-split.md`).
- **Loading by name.** On the lab VM, the agent loaded the PIM tools by name through
  `tool_search select:`. The ledger records this for the send, delete and briefing turns
  (`docs/superpowers/verification/2026-11-25-pim-tool-split-vm-checks.md`).
- **Not shown:**
  - the roster on an appliance. Its size was not recorded there;
  - the per-turn manifest characters after the split;
  - token counts.

**2026-12-13 — a remote server's Env.** A `streamable_http` server has no process environment.
From its Env Aura reads only:
- `MCP_HEADER_<NAME>`, sent as the HTTP header `NAME` with `_` as `-`;
- `MCP_BEARER_TOKEN`;
- the `MCP_OAUTH_*` settings.

Measured on the lab VM: the Google Maps MCP (`https://mapstools.googleapis.com/mcp`) refused every
call for an afternoon. Its key was stored as `GOOGLE_MAPS_API_KEY`, which no request ever carried.
Google needs `X-Goog-Api-Key`, which is `MCP_HEADER_X_GOOG_API_KEY`. Any other key on a remote
server is now refused when it is saved, from the cockpit's env edit and install, `aura mcp add` and
`aura mcp install`. The refusal names the convention. It is checked on the server being written,
never across the registry, so a stale row cannot block an unrelated write.

Since the same day, the cockpit and the CLI name a header as the vendor does
(`aura mcp add --header "X-Goog-Api-Key: …"`), stored as `MCP_HEADER_<name>` with the name
verbatim; a header name is an HTTP field name, with no `_`. A refusal the model reads names the
server's place in Strumenti, and the cockpit's 400 carries `code: remote_env_ignored` and `key`.

The same afternoon showed that an env or trust edit never reached the mounted server: it kept the
declaration it was mounted with until a disable/enable. Both edits now remount a server the runtime
set would run (`cmd/aura/serve_governance_write.go`).

Neither the protocol nor the registry would have named the key. MCP standardises discovery for
OAuth only, and the official registry's entry for this server, `com.googleapis.mapstools/mcp`,
declares no `remotes[].headers`. Only Google's documentation names the header
(`docs/superpowers/specs/2026-12-13-mcp-remote-credentials-design.md`).

**Not shown:** that a header whose name contains `_` can be sent. The convention cannot express one,
and no server measured needs one.

**2026-12-13 — the model installs MCP servers for the operator.** The `mcp_server` tool
(`internal/agent/tools/mcp_server*.go`) is the first model-facing path to the cockpit's MCP write
provider. It searches the official registry, lists, adds and removes, for the `identity.create`
operator only. A secret never passes through the model: it passes header and variable NAMES,
stored as empty rows the operator fills in Strumenti → Connettori. Add asks nothing; remove
asks on its own card; both refuse in a run nobody watches. A remote add must be `https`; a stdio
add is an `npx`/`uvx` package run in the box. `aura mcp add --url` stopped storing the server
`blocked` the same day (`docs/superpowers/specs/2026-12-13-mcp-server-agent-tool-design.md`).
The live run is `docs/superpowers/verification/2026-12-13-mcp-server-agent-tool.md`.
**Not shown:** a key the operator fills into a row the model created, followed by a working call;
the refusal in a scheduled run live (unit-tested only); an `npx` install live.

**The PIM leaves the stack, measured (prd.md §13, 2026-12-20).** Gofer is the agent's mail,
calendar and contacts, so the `aura-pim-mcp` sidecar, its calendar recipe, its watch and digest,
its container, volume, CI jobs and scripts are gone
(`docs/superpowers/plans/2026-12-19-remove-the-pim.md`, from the spec
`docs/superpowers/specs/2026-12-02-gofer-replaces-pim-design.md` §8). Tasks 1-3 were each checked on
the lab VM through the running agent and the cockpit before the next one started, and Task 4
through the cockpit's "Aggiorna subito" on the same VM
(`docs/superpowers/verification/2026-12-19-remove-the-pim.md`):
- **Provider apps.** They are saved at `/api/mail/provider-apps` and handed to Gofer;
  `/api/connect/pim/accounts` and `/api/connect/pim/providers` answer `404`. A Google sign-in
  from Posta reached Google's account chooser through the relay with no redirect mismatch, and
  Outlook issued a Microsoft device code.
- **The watch and digest.** Migration 0183 drops the `pim_watch_*` tables and the
  `pim_watch`/`pim_digest` task kinds, and keeps the three provider-app rows. The mail alerts'
  tick kept running: an urgent test mail alerted at 0.84 and reached Telegram in Italian with
  its feedback buttons, and a quiet one stayed quiet at 0.48. `tool_search` finds no
  `mail_watch` tool.
- **The calendar recipe.** Migration 0185 removes the `calendar` registry row with its OAuth
  rows, grants and policies, and keeps the message-draft history (57 rows on the VM).
  Governance lists no calendar server. Asked for tomorrow's appointments, the agent picked
  `mail__list_events` and `mail__list_calendars` and answered from Gofer. A mail it sent showed
  sender, recipient, subject and body on its card.
- **The accounts, before the volume goes.** On 2026-12-20, before the update that deletes the
  PIM's volume, Posta on the lab VM listed all three accounts the PIM had held, each with Email
  active.
- **The machines.** The updater's `retire_pim` removes the `aura-pim-mcp` container, every local
  image whose repository is `aura-pim-mcp` (a plain `docker rmi`), and the
  `<project>_aura-pim-data` volume, the project read from the aura container's compose label,
  each only when present, so a second run does nothing (the operator decided on 2026-12-19
  that the volume goes with the container). Whatever docker refuses (an image or a volume still
  in use) is logged and retried on the next update; the update goes on. The `AURA_PIM_*` keys
  leave `.env` with the other retired keys. Measured on the lab VM on 2026-12-20: the update to
  edge `df026102a` logged the image and the volume removed and ended healthy. Afterwards no
  container, volume or image named for the PIM was left, and the first mail-alert run completed.

What this does not prove:
- the removal on any machine but the lab VM. The mini PC was not checked, by the operator's
  decision;
- that an appliance which never updated has lost its PIM: it keeps the PIM's container, volume
  and image until its updater runs this release;
- an appliance that skipped updates, which would meet `retire_pim` straight from a release that
  still ran the PIM. An account there that Gofer never imported is lost with the volume, and its
  owner adds it again in Posta;
- memory tidy's "Esegui ora" after the watch's removal: the Task 2 check did not run it, because
  the task is off and running it means switching it on;
- a pending email draft from before the removal: it shows as an empty WhatsApp card whose Send
  is disabled; Decline clears it.

**The CRM can be read by a Go service on Relaticle's own tables, measured 2026-12-27**
(`docs/superpowers/verification/2026-12-27-crm-go-1-reads.md`, [spec](docs/superpowers/specs/2026-12-27-crm-go-design.md)).
No installation runs it yet: compose, the updater and the image `aura-crm` are still Relaticle's.
- **One program, `cmd/aura-crm`,** in the place of three containers: on the lab VM with 220 records 5 to 11 MiB of memory against 413, an image of
  39 MB against 1.97 GB, lists, pipeline and summary in 24 to 38 ms where Relaticle took from 192 to 1341.
- **Relaticle's answers are the test.** 813 questions put to Relaticle 3.17.0 were recorded once with the database they came from
  (`internal/crm/testdata/relaticle`), and ordinary database tests ask them again of the Go service. Each accepted difference is an entry with
  its reason in `differences_test.go`. On the VM the 220 records came out equal from both.
- **What differs on purpose:** a day is the person's own, `AURA_CRM_TIMEZONE` when they have none, where Relaticle counted in UTC; the whole history of a
  record and not 30 days; sums exact to the cent; no internal id in a sentence a person reads ("Fase eliminata").
- **The token's check and the MCP server's skeleton are shared** (`internal/mcpresource`) with the memory server, which runs on them on every installation.
  Aura's keys that cannot be fetched are a 503, never a 401.
- **It refuses to start** on tables that are not those it knows, and names the column; an empty database gets the workspace, fields and stages a new
  installation of Relaticle gets, in Italian.
- **Search is the one slow call at size:** 1.2 to 2.3 s with 50,000 people and 20,000 notes, where every other stays under 50 ms in the best run
  (up to 178 ms, and search up to 3.9 s, over four runs on a machine others were using). Trigram indexes did not bring it under 300 ms and made
  writing notes about ten times slower, so there are none.
- **Not proved:** writing, settings and files, which are the next plans; the service under a team's use for days.

**The Go service writes too, and Relaticle still reads all of it, measured 2026-12-28 and 2026-12-30**
(`docs/superpowers/verification/2026-12-28-crm-go-2-writes.md`, [decisions](docs/superpowers/specs/2026-12-27-crm-go-rulings.md)).
No installation runs it yet.
- **Creates, changes, links, deletes and the import.** 834 recorded steps of writes are asked again of Go, the rows each one leaves compared with
  Relaticle's. On the lab VM the operator's cockpit, phone and Aura in the chat wrote on it, and Relaticle, put back, read the same records and histories.
- **One person for each address,** letters aside: eight saves of one new address at the same moment made one person; a file of 60 contacts sent twice
  added 60, then none. Every write locks what it brings in one order, then the record.
- **About a third of Relaticle's time** through the cockpit, at Relaticle's best: a new person 89 ms against 250, a changed field 77 against 226, an import's
  row 85 against 277. Measured minutes apart on the same busy machine the gap was larger.
- **A text pasted in a note cannot take the service down.** At most 200 KB, read one at a time above 8 KB, with its cost counted before it is read. A real
  mail of 60 KB and 28 tables keeps every visible word and loses scripts and styles.
- **What differs on purpose:** refusals in Italian that name every wrong field at once; an argument nobody declared refused; a phone that is not one number
  refused; amounts and whole numbers kept exactly or refused; a day alone is midnight UTC, so a due date is the day that was written.
- **The card of a CRM delete shows no id** (§13, the first paragraphs of the CRM), on Relaticle too.
- **Not proved:** settings and files, which are the next plan; two people on one record at the same moment outside the database tests; an import of thousands
  of rows; the service under a team's use for days.

**Settings, stages and files in Go, and a phone with its country, measured 2026-12-30**
(`docs/superpowers/verification/2026-12-30-crm-go-3-settings-files.md`, [decisions](docs/superpowers/specs/2026-12-27-crm-go-rulings.md)).
No installation runs it yet.
- **Fields, choices and stages** are changed from the cockpit's settings on Go as on Relaticle: 291 recorded steps are asked again, the rows each one leaves
  compared. A stage or a choice in use asks where its records go, and no write can land on one that is going: each write of values holds the fields of its kind.
- **Files of notes and tasks** (pdf, Word, Excel, PowerPoint and pictures, up to 10 MB): 326 recorded steps. A file belongs to its row and its owner, never to the address written in a
  text. One that no text links is kept 24 hours and then taken away, every hour. Either server opens what the other stored.
- **The way back holds with files:** after 833 calls written by Go, Relaticle put back on the same tables answers 1,854 questions about 343 records, and
  965 more after 86 scenarios of files and settings, with no difference beyond the accepted ones, opens Go's files and takes away what Go left unlinked. The service holds 13.6 MiB at the end of it; its image is 66 MB.
- **A phone without its country code is Italian** (operator, 2026-12-30) in the service, the CSV import and the address book, and the form's box shows the country,
  the prefix and the number spaced while it is typed. A phone and a link field hold up to 5 values, where Relaticle's own setting says one.
- **A file opens inside the installed app.** A link in a new window lost the session's cookie and ended on the sign-in page, on Relaticle too: a picture now
  shows under its text, a PDF is saved with its name. Seen on the operator's Android phone.
- **Not proved:** an iPhone; a file attached from the phone's gallery; two administrators on one list at the same moment outside the database tests; a file
  near 10 MB on the VM; the service under a team's use for days.

**Aura on the CRM, twenty requests on both servers, measured 2026-12-30**
(`docs/superpowers/verification/2026-12-30-crm-go-4-agent.md`, [decisions](docs/superpowers/specs/2026-12-27-crm-go-rulings.md)).
- **The servers are equal for Aura:** 16 and 17 right of 20 on Relaticle, 17 and 17 on Go, no duplicate on either. With the texts put right, 19 on both.
- **What was lost was not the CRM's.** Aura wrote a contact's phone and role in her own memory, where the team does not see them, because the system prompt orders to store
  at once. One sentence there now sends a customer's, supplier's or partner's person to the CRM, which also wins over the memory when it is read. The operator's private
  contacts stay in the memory.
- **A delete is confirmed once,** by its card: Aura no longer asks for it in words first.
- **No condition on a related record is needed:** "le persone delle aziende del comparto…" is answered right in every run, with a few calls more.
- **The CRM needs no table in Aura's classifier:** its annotations give the same read, write and delete, and the table went with the cutover.
- **Not proved:** another model than `mistralai/mistral-5-flash`; requests nobody had read before the texts were written; a person's voice through the phone (five requests
  spoken by a computer: four right, one lost to a word misheard).

**One remote server, each person's own account (operator, 2027-01-01).** The administrator adds a remote MCP server once and each person links
their own account there; a call carries the caller's sign-in and nobody else's. Measured with two people on two accounts
([run](docs/superpowers/verification/2027-01-01-two-accounts-one-server.md)): the sessions were already separate, but the server was unmounted for
everybody at the first restart after the second person linked theirs, linking ended the calls others had under way, and two accounts with different tools shut
one person out. All three are fixed. The same day, for every remote server: it is connected to before it is stored; what people answered for a name
(sign-in, standing approvals, per-tool choices) is deleted when the server behind the name changes; a sign-in is used only at the address it was given for; and
the deferred mounts run side by side, Aura's own sidecars first. Not measured: a real provider, the lab VM. A server reached with a key typed by the administrator
still has one account for everybody, and the tool list is that of the account it was mounted with.

## 14. Skills and sharing

Postgres owns catalog and grants; filesystem roots hold bodies. Names are owner-scoped.
Deployment skills win over personal collisions; shared skills override neither. Two
shared owners contesting one name must not produce a mixed materialized directory.

A grant authorizes one skill tree, not an owner's full export root. Recheck access at
read and materialization. Revocation removes a skill at the next box mirror. Stage
valid sources before clearing/replacing the mirror, including an empty authorized set.

Shared-source faults may be isolated and reported without denying the owner their box.
Owner/deployment faults remain visible failures. Tar staging uses bounded memory and
files under the existing cleanup-owned run directory.

Cockpit list/body reads, composer selection, pinning, archive/restore and writes resolve
the same identity and roots. Completed writes invalidate the loader view. Shared-library
administrative rights are explicit; ordinary ownership labels do not authorize editing
deployment policy. Builtins are application-owned and must not offer lifecycle actions
that boot materialization immediately undoes.

`find-skills-aura` loads on demand, not in every turn (2026-10-03). Its body was the only
always-on skill: 3,762 bytes injected into messages[1] of every turn, about half of that
6,788-character block on the measured turn, to teach a path the `skill` tool description
already teaches (look at the installed list first, install through `skill_manage`, never
through the CLI). The installed-skills list in messages[1] still names it with its
description, and the capability-gap replies of `tool_search` and `skill action=list` point
to `skill action=use name=find-skills-aura`. Measured on a live turn the same day (master
`4417ae04c`): messages[1] is 3,283 characters, down from 6,788. This does not establish
how often a turn needed the body: no usage data was read.

Skills and snippets are not permanent model self-modification. Retired pending stages,
`Agent.md` provisioning, orphan pyscripts/MCP roots and hidden legacy landing zones are
not current mechanisms. Group principal support and moving bodies into Postgres require
their own implementation contract rather than being inferred from the generic ACL schema.

Knowledge-work packs preserve repository membership across the upstream plugin
manifest, skills, MCP declarations and commands. Resolve them from the repository,
not a skill catalog that discarded their grouping. Missing endpoints and unsupported
entries are reported. Reuse the existing skill/MCP installers rather than creating a
second marketplace or execution system.

**The CLI install did not reach the running daemon** (measured on the lab VM,
2026-10-23). `aura pack install` and `aura pack trust` wrote a correct row for
`chetto1983/broker-analysis-mcp/broker-analysis`: runtime box, `initTimeoutSec` 120,
trust `sandboxed_local`. The daemon never mounted it, because it mounts registry servers
at boot and, while running, only through the cockpit's MCP write path (`MountNow`). The
agent saw the skills and none of the tools.

**What the operator decided** (2026-10-23 and 2026-10-25, spec
`2026-10-25-pack-install-design.md`):
- A plugin is installed by the operator, from Governance, or by the agent with the
  operator's confirmation on an approval card. There is one daemon-side backend, and the
  install mounts live.
- The confirmation is the trust approval. It is recorded with the operator, the ref and
  the reviewed commit; a pack still cannot trust itself.
- Aura reads Agent Plugins 1.0 beside the Claude format, conformantly, with `PLUGIN_ROOT`
  and `PLUGIN_DATA` in the identity's box. Install and remove are in scope; update is not.
- A connector may not take a catalog recipe's name, and an installed skill never arrives
  `always`-on.
- The CLI keeps `aura pack list` and `aura pack show` only.

**What this does not show:** one plugin and one identity measured, and no Agent Plugins
plugin measured yet.

**The catalog no longer stores whether a skill is always-on (2026-11-25, amendment #224).**
Migration 0118 denormalised `always_apply` into `aura.skill_catalog` and indexed it
(`skill_catalog_always_apply_idx`), so that the always-on block could come from an index lookup
on every turn. That lookup was never the source. The block is rendered from the per-identity
filesystem loader, which reads `always` from the SKILL.md frontmatter, and a shared skill is
never always-on for the grantee. `CatalogStore.ListAlwaysApply`, the only query that filtered
on the column, had no production caller and was removed with the dead-code sweep (PR #278).
What was left, measured statically on 2026-11-25 over the Go, SQL and web sources: every
catalog upsert writes the column, `ListOwned` and `ListByIDs` select it into `CatalogRow`, and
no code reads the value back. Migration 0157 drops the column and its index, and the
frontmatter stays the only record of the flag. What this does not show: index usage on a
running deployment was not read (`pg_stat_user_indexes`). The down migration recreates the
column as `false` for every row; the true values come back only as each skill is written again.

## 15. Scheduling, delegation and asynchronous delivery

Tasks support `at`, `every` and `cron`, with durable owner, payload and route. The cockpit
and CLI expose inspection/control. Timezone, quiet hours, claim/lease, concurrency and
catch-up have explicit semantics.

Agent jobs use the common runtime and one model/budget snapshot. Claims and notification
intent preserve their transaction boundary. Delivery retry does not rerun completed
model/tool work. Multi-goal enqueue is atomic for the identity.

An operator can pause an active reminder or agent job and resume it, from the cockpit, the
CLI and the `task` tool. A paused task never fires. Resuming recomputes the next fire from
the resume time, so missed windows are not replayed; a one-shot whose time has passed must
be edited instead. The scheduler also pauses a task by itself after
`AURA_SCHEDULER_PAUSE_AFTER_FAILURES` failed runs in a row (default 3, `0` disables it). It
says so in that run's failure notification, and the cockpit shows the count. A success
resets the count. The database backup and system sweeps are never paused, matching the rule
that they are never cancelled. Measured 2026-10-07 by reading the code, not on a running
stack: `paused` existed only in the `scheduler_tasks` status constraint (migration 0009) and
no code wrote it. Dispatch recorded and notified every failure but never changed the task,
so a job whose credential had expired failed and notified on every occurrence until someone
cancelled it. This does not cover the in-flight `unknown_recovery` run, which recovery still
re-fires.

Mounted-MCP probe 104Y on 2026-09-08 executed three independent random-token commands
through a coordinator and two grandchildren, with correct IDs and ancestry. The parent
turn ended at13:16:47 UTC with an explicitly partial table; the coordinator report arrived
at13:17:00 and remained visible without triggering the requested final synthesis. The
existing end-of-turn steer drain does not handle results arriving after that boundary.
Completed fan-outs must therefore wake their owning coordinator through the existing
durable steer queue, conversation lock and normal agent runtime. Coalesce sibling reports,
skip an already-consumed batch, and defer while the parent is busy. The cockpit must discover
and attach to this ordinary run and retain the final synthesis after reload. Cancellation,
ownership, bounded execution and untrusted report framing remain in force; no LLM critic
or polling loop of model calls is added. LibreChat's `subagentCompletionWakeup.ts` registers
idempotent continuation intent, checks parent readiness and claims a saved result before
dispatch. Aura reuses its existing queues and run registry for those responsibilities.
Probe104Z passed partial-result and hostile-instruction handling, but also exposed a
200-character status excerpt described as an integral transcription. A bounded status
preview is not a complete report and must disclose truncation. These probes do not prove
universal prompt-injection resistance or recovery of an in-flight model call after crash.
Evidence: `.planning/spikes/104-agent-controls-and-grounded-results/final-answer-e2e.md`.

The late-wake retest on 2026-09-08 (conversation `01a0817d-8ee3-7741-b6be-6121ea957541`)
resumed automatically after the initial turn ended, and the cockpit attached without user
input. It also exposed report truncation that triggered repeated status/recovery calls and
a worker substituting its hostname for its ID. Model notifications must retain a larger
summary than UI cards, disclose truncation, and expose the complete saved report for retrieval.
Worker briefs carry the exact host-issued worker and parent IDs. The raw internal report
messages shown in that probe confused the user: the cockpit's main chat must hide host-marked
delegation receipts while retaining coordinator answers and the activity/report view.
The1328ec796 closing probe reproduced late wake and returned all three actual tokens and
host-issued executor/parent IDs without a status call. The partial/hostile probe retained
exit17 and the full quoted report without executing its instructions. Reload preserves the
answers and hides internal receipts. The short hostile probe made two status reads, so this
does not establish zero polling for every model request. Shared scratch-file isolation is
also outside that proof: the grandchildren used the same temporary filename.

The 2026-09-08 five-worker live probe exceeded the configured concurrency of four:
the tenant polling wrapper recreated the asynchronous delegation loop on each pass,
discarding its occupied slots. Retain stateful delegation processors across polls and
apply the configured swarm width to their claim capacity. Retire idle processors when
their identity is no longer active; observation must not reset execution admission.
The corrected admission probe kept a fifth job queued at attempt0 while four ran.
Its card still said Running and opened a nonexistent transcript. Queued workers must
be labeled as queued, and their activity view must wait for an actual execution.
The same probe exposed no pre-start stop control. The existing worker controls read
must expose a queued cancellation target from the durable job, scoped to its owner,
conversation, child, job ID and observed attempt count. The existing cancel endpoint
must persist operator cancellation only while that exact attempt remains queued;
a claim that wins the race invalidates the queued target. Pending terminal delivery
is not executable work to cancel. Acceptance remains visible after reload, and the
normal claim/delivery path records cancellation without constructing a model.
The native status-stream regression on 2026-09-08 also found that a recorded
`canceled` marker was projected as `failed`. The stream must preserve cancellation
as its own terminal outcome, matching the durable job and report.
Live MCP probe 104Q3 then confirmed cancellation before any model/tool invocation,
but the empty terminal pane still said Connecting. A terminal worker with no visible
activity must show a localized empty outcome rather than an ongoing connection.

The live 2026-09-08 MCP inspection found no child controls while two real workers were
running (spike 104). Operators must be able to steer and stop an individual worker,
including a nested worker, without redirecting its parent or siblings. Controls belong
to a particular execution, use the existing owner-scoped run and idempotency rails, and
distinguish acceptance from application. Operator cancellation is a terminal outcome,
not a retryable failure. Stale targets and interrupted owners must be reported honestly;
a later incarnation must not silently consume a previous one's corrections. The worker
transcript remains on assistant-ui's native read-only runtime, with localized controls
and receipt state around it. Spike 104 carries the closing evidence matrix. **Superseded on 2026-12-31:**
a person stops or corrects the job they asked for, in the chat (below, "A job is stopped and corrected in the chat").
The 104S live probe confirmed that stopping a coordinator also terminates its
descendants' running processes and records their cancellation, while its independent
sibling completes once. This scope must remain intact for keyboard and pointer controls.
The 104R graceful-restart probe rejected an accepted, undrained correction as
`worker_run_ended`; neither resumed worker applied it. Its interrupted shell results
also exposed a remaining classification defect: `[command cancelled]` was marked
`ok` and displayed as Completed. Command cancellation must carry an explicit
structured outcome through the existing tool event and visual-status pipeline.
The 2026-09-08 MCP 104U service-worker lifetime experiment opened two real,
owner-scoped status streams: one through the PWA worker and one with native CDP
bypass. Stopping that worker closed only the proxied stream (OPEN to CLOSED);
the direct stream remained OPEN. The PWA must intercept only its explicit static
precache assets and navigation fallback, leaving API/event requests on the browser's
native network path. LibreChat's Vite PWA config similarly limits caching to static
assets and locale chunks. Add a service-worker-enabled browser regression because
the existing mocked Playwright suites block service workers. This proves a transport
lifetime defect; it does not establish the cause of the separate intermittent
conversation navigation or close the coordinator-grounding and cross-owner gaps.
The same 104W MCP probe displayed the canceled command's elapsed time as 20 seconds
live but 0 seconds after reload. Retained agent events already carry their original
timestamps; AG-UI replay must preserve those timestamps with the SDK's native
Event.SetTimestamp instead of replacing execution time with replay time. This
measurement concerns displayed elapsed time, not a repeated command execution.
The native Authula-cookie TLS regression on 2026-09-08 verifies the same control
ownership against real Postgres conversations, receipts, operation keys and queued
jobs: a foreign session receives404 for history, steer and both cancel targets,
without a side effect; the owner retains access and idempotent replay. Sessions
are minted by Authula's native service on an isolated database. This covers session
validation/authorization, while credential/TOTP login and actual model execution
remain separate test scopes.
The 104X live SIGKILL probe recovered its worker after the native lease expired,
completed attempt 2 with {"value":6011}, and left the old correction undrained;
the control API reports it rejected as owner_unavailable. The finished pane still
showed the first, result-less shell invocation as Running with a growing timer.
The tool renderer must honor assistant-ui's native part status: a terminal part
without a result has an interrupted/unknown outcome, not ongoing execution or a
successful command. Do not manufacture output or an elapsed duration when the
original completion was never recorded.
The 2026-09-08 paused-worker probe accepted `cancel` but rebuilt the model and marked
the job succeeded. The resume observer must carry the explicit cancellation into the
existing terminal-delivery path, rather than interpret it as another model-facing answer.

Each fan-out and worker queue key belongs to the trusted `swarm_spawn` operation:
retrying that operation preserves its identities; a new turn or model round, including
changed shared context, creates new workers. On 2026-09-07 the live cockpit reproduced
two accepted calls with identical goals but only two total queue rows: the enqueue
path discarded the runtime operation and used an unset parent-run field. The scoped
correction and validation are recorded in spike 103. This measurement establishes a
repeat-delegation defect, not universal multi-agent reliability or restart recovery.
On 2026-09-08 two distinct invocation keys (`agent_tool:probe:62646` and
`agent_tool:probe:102602`, under the fixture identity/conversation in spike 104)
produced the same short worker ID `w1-c4ea2263`. Worker identifiers must retain at
least 128 bits of the invocation digest. Replayed durable jobs retain their stored
identity, including legacy identifiers; an enqueue acknowledgement must use the row
actually returned by the queue rather than recomputing an incompatible identifier.

Outcomes, transcripts, reports and status stay in the originating conversation.
Cross-channel delivery is explicit. Status includes elapsed time; terminal reports and
stalled/orphan states are distinct. The cockpit resets worker watches on conversation
change and handles named terminal SSE events.

The 2026-09-07 nested-delegation probe (depth cap temporarily raised to 3) returned
correct numbers while every grandchild command was denied with `reservation failed`.
The nested adapter received the parent's flat worker session instead of the originating
conversation UUID. Every depth must retain that UUID for the gateway and transcript
ownership, with separate worker identities and mutation scopes for each invocation.
Correct final arithmetic alone does not establish successful delegated execution;
spike 103 records the tool-level failure and requires successful grandchild audit rows.

The 2026-09-07 cockpit inspection found worker activity hidden behind the collapsed
spawn tool and its 64rem report table. Worker cards must therefore remain visible
inline, outside settled-tool grouping, with responsive goals, real lifecycle status,
elapsed time and direct transcript access. The existing read-only worker pane uses
assistant-ui's documented `ReadonlyThreadProvider` for its separate streamed messages;
it must expose streamed activity, retain conversation ownership on reload/switch, and
leave parent composition untouched. Reference: assistant-ui `/docs/tools/multi-agent`
and LibreChat's `SubagentCall`/`SubagentActivity`, pinned in spike 103.
The extended nested probe found that selecting a grandchild unmounted its source card
and immediately closed its pane. Mounted cards are not an ownership authority: the
existing conversation-scoped transcript endpoint validates access before opening SSE.
The pane must retain that server boundary and clear on conversation changes, while
allowing restored or nested workers absent from the currently mounted cards.
The 2026-09-08 child-steer probe delivered the correct final JSON over SSE and
persisted it, but the pane lost it when terminal status removed the live run ID.
Completion metadata must not restart an already open transcript replay. Reconnect
for a new execution or scope, retaining the stream through its own terminal event.
The nested mobile probe also retained the selected child but lost its drawer on reload.
Restore the saved open intent once the owning conversation is known, including the mobile
overlay; an explicit close or a different conversation must not reopen it.

Continuation retains the exact model-facing trust-framed tool preview. Static worker
policy and delegated goal/context stay at their correct authority levels. Bad resume/
dead-letter rows cannot starve others. The substrate remains at-least-once across the
disclosed external-side-effect/ledger crash window.
The 2026-09-07 live SIGKILL/restart probe preserved a completed child's single
attempt and report. Its unfinished sibling was reclaimed after the original 300s
lease and completed on attempt 2; the conversation contained one durable report per
child. This establishes recovery for the measured arithmetic tools, not exactly-once
execution of an unfinished external action. A separate nested probe exposed a root
model inventing child identifiers before the real reports arrived. Runtime correctness
does not by itself close that answer-quality gap; validate final answers against actual
worker reports rather than treating the removed completion critic as a guarantee.

Worker pause creation must persist the same host-authored decision policy as a
normal runner pause in its atomic pause/park transaction. On 2026-09-07 a live child
asked for a number but every answer returned HTTP 403 (`approval decision not allowed`):
the worker pause writer omitted `allowed_decisions`. Reuse the runner's policy builder;
the resume path must continue rejecting absent or restricted policy, never infer an
authorization from UI buttons. Spike 103 records the failing conversation and retest.

The read-only worker stream renders pause questions as activity and continues replay
through later attempts; the parent approval card owns answers. A bounded `reported`
status flag follows the committed report write. The cockpit then refreshes history
when its parent stream is idle, rejecting stale refreshes after a new send or route
change. Model completion alone is insufficient evidence that the report is persisted.
Worker completion steers retain the existing untrusted source envelope on parent
wakeup and are not persisted again as operator-authored messages.

The operator explicitly requested visible worker reasoning on 2026-09-07. The
identity-scoped cockpit worker stream therefore uses the same reasoning projection
as the parent cockpit stream; ownership checks still precede SSE headers. Aggregate
worker status carries no reasoning text. This does not change other channels or
the independent reasoning-retention policy.

A tool call that outlives its window moves to the background (2026-10-04). Measured through
the real mount path (`MountServer` against a stdio server whose one tool waits as long as it
is told, every timeout env unset): a 90 s call returned `context deadline exceeded` after
60.04 s, the server saw its request cancelled after 60.043 s, and no request carried a
progress token. That is `AURA_MCP_CALL_TIMEOUT_SEC`. A generation that takes longer -- the
ElevenLabs hosted MCP is the case that asked -- is paid for and thrown away, and the model's
only move is to call it again. The SDK offers nothing to defer to: go-sdk v1.8.0 implements
no `tasks/*` method, so a call cannot be resumed anywhere; it can only be waited for.

The runtime therefore does for every tool what `shell_exec` already does for a command
(§12): a call still running after `AURA_LOOP_BACKGROUND_AFTER_SEC` (default 60) is not
cancelled but moved to the background, and the model reads a task id and goes on. The call
keeps the turn's values and loses its cancellation, bounded by
`AURA_LOOP_BACKGROUND_MAX_SEC` (default 1800: LibreChat's 30 minutes, and the maximum the
MCP lifecycle says a client should always enforce). Both are rows in `aura.settings`, set
in the cockpit's turn-budget pane beside the steps and wallclock caps and live the same
way: the Settings profile publishes them, and every turn's budget is built from them. A
save whose ceiling is not above its window is refused, because every turn after it would
fail to build its budget. Time a call spends on a server's form (§13) counts toward neither:
the window runs on the call's pausable clock (amendment #226). When it settles, the existing
background-completion dispatcher wakes the conversation -- a third source beside the shell
and the video watcher -- and the model reads the result once with `tool_poll`, which also
cancels a call no longer wanted. The wrapper sits where every agent tool call already
crosses (`execTool`), so an MCP call and a built-in are treated alike. A tool whose own
mechanism already answers this (`shell_exec`, `video_generate`, `swarm_spawn`) is declared
foreground and never moved. An MCP call made outside the agent loop -- the tool pipe, a
notification send -- keeps the 60 s bound: nothing there could collect a later result.

LibreChat (`packages/api/src/agents/background.ts`, 2026-09-30) builds the same thing as a
`run_in_background` argument the model sets per call. Aura promotes after the fact instead,
because a call's length cannot be known before it runs: `shell_exec` had that argument
before its own promotion landed, and across every recorded turn it was set in none of 28
tool-call turns (2026-09-09, `internal/agent/tools/shell_bg_promote.go`). The rest follows
LibreChat: an exclusion set, a poll tool, a 30-minute bound, and a call lost if the process
dies.

What a moved call keeps from its turn is decided, not inherited. The files an MCP result
carries go to a directory of the call's own, removed when the turn that reads the result
ends, or when a result nobody read expires, never when the turn that started the call ends.
A form a server asks for after that turn has ended is cancelled at once, which the cockpit's
asker already does for an ended run. The idempotency operation records the in-progress
result, so replaying the same mutating call returns the task id instead of running it again.

This does not establish:
- anything about ElevenLabs: how long its tools take, whether they send progress, whether
  audio comes back as a file or a link, or whether a cancelled generation is billed. Only
  `agents_list` has been called (§13, 2026-09-23);
- the model's reaction to the 60 s error, or to the task id: no real agent turn ran, because
  the local stack's OpenRouter key had expired;
- survival across a restart: an in-flight call dies with the process, as LibreChat's does;
- a box-runtime stdio server outliving the suspension of its box.

Telegram identity routing selected an obsolete linked account on 2026-10-27
(appliance `02710094455ed6d520bed77d7f14169e5af95ed0`). Three account rows shared one
identity, and the unchecked single-row lookup sent scheduled notifications to an
account that had blocked the bot. An approved backup and removal of the two unwanted
links restored delivery: the operator received both a direct Bot API message and a
native scheduler reminder. Nine earlier failed notifications were left untouched.
This measures an operational repair, not acceptance of a code fix. Identity-routed
Telegram pushes must fail explicitly when more than one account matches, instead of
choosing one by row order or activity. Existing links are not automatically deleted.
The bounded lookup contract and verification scope are in
`docs/superpowers/specs/2026-10-27-telegram-recipient-design.md`.
Reconciled on 2026-10-28: the operator chose R6 of
`docs/superpowers/specs/2026-10-28-telegram-push-recipients-design.md` instead of the refusal.
An identity push with several links goes to the account seen most recently, and a scheduled
task names its recipients. The incident above is the measurement both decisions answer.

A reminder on an external route reached nobody (2026-10-05). An operator could not get
reminders on WhatsApp. Reproduced on the lab VM through a real cockpit turn: the agent
scheduled a reminder with `notify=whatsapp`, the run completed at fire time, and the MCP
`send_message` answered `Recipient must be provided`. Nothing supplied a recipient: the task
tool has no recipient argument, the dispatcher passes an empty one, and
`AURA_SCHEDULER_NOTIFY_RECIPIENT` was unset. The three bounded retries then failed for a
second reason, `remote MCP call requires an authenticated identity`: the sweep sent with the
tick's context instead of the row's identity, so no retry of an MCP route could ever succeed,
and its error overwrote the first one. Meanwhile the conversation received the reminder text
as if it had been delivered, and the run ledger said `completed`. The same probe fired one
reminder per remaining route: `email` failed at fire time with no mounted `send_email` tool,
although the task tool had accepted it; `stdout` reached the conversation and the container
log; `telegram` was recorded as delivered to the identity's linked account; `none` left
nothing, in the conversation or anywhere else.

WhatsApp therefore defaults to the account the identity linked in the cockpit. When
`AURA_SCHEDULER_NOTIFY_RECIPIENT` is unset, the recipient is the number the bridge reports
for that tenant (`GET /api/status`, its `jid` without the device suffix). The WhatsApp MCP
has no tool that returns its own number, so the source is the bridge management REST that the
cockpit's Connect panel already calls. The task tool resolves the destination before it
persists: a route that cannot deliver for this identity now (no mounted send tool, no
recipient, WhatsApp not linked) is refused with the reason, and an accepted route names its
recipient, so the model has nothing to invent. A sweep sends under the row's identity. A push
that fails is written into the origin conversation beside the outcome, never presented as a
delivery.

This does not establish:
- that a message to one's own number notifies the phone: one such self-send through the
  bridge returned `success:true` on 2026-10-05, and whether it rang was not observed;
- Telegram delivery as seen on the device: only the database records it;
- the operator's own appliance: its environment was not inspected, so the same cause there
  is inferred, not measured;
- a schedule-time check for a route changed in the cockpit scheduler board, which still
  validates only the route name.

The same probe on the corrected image (revision `a4b52e288`, 2026-10-05 09:02 UTC) moved
both failures one step further. WhatsApp: the task tool named the paired number, and at fire
time the bridge logged `POST /api/send` four times (09:02:43, 09:02:44, 09:03:13, 09:03:43),
while the run recorded each send as failed with `tools.NewResult: missing tool-call context`.
A bridged MCP tool builds its result through `tools.NewResult`, which refuses to run outside
a tool call, so every delivered message was reported undelivered and retried. That success
path had never run: until then the send had stopped earlier, at the empty recipient. The
scheduler's self-send now runs under a tool-call context of its own, with a reserved session,
as the tool pipe and the docs MCP already did. Email: the route resolved a tool named
`send_email`, a name left over from the retired mail MCP. The PIM that replaced it
multiplexes mail behind its `calendar` tool (`action: send_email`, `to` as a list; without an
`accountId` it picks the sending account itself). A route now resolves its tool by the
managed recipe the host mounted it from (`TrustedRecipeSource`/`TrustedRecipeTool`, as
message drafts already did), never by a registered name. Email defaults to the address the
identity signs in with: a user identity's name, which sign-in joins to the Authula email.
The task tool had refused the email route at schedule time with the missing-tool reason, and
the model relayed it verbatim. `stdout` and `telegram` reached the conversation; `none` left
nothing.

The operator confirmed that the WhatsApp and Telegram messages of both probes reached the
phone, so a message to one's own number does arrive. On revision `93b9ac537` (09:33 UTC)
every route delivered once: the bridge logged a single `POST /api/send` and no retry row was
written; the PIM logged `Email sent successfully` from the identity's one Google account to
its sign-in address; Telegram and `stdout` reached the conversation; `none` left nothing.
The task tool named both external recipients at schedule time, and the model repeated them.
The operator confirmed that this probe's WhatsApp message, Telegram push and email arrived.

This does not establish:
- which account the PIM picks when an identity has connected several, or one whose domains
  match the recipient;
- delivery when the bridge or the PIM is down: only the retry rows of the first probe were
  observed, and those failed for the identity defect fixed above.

**The email route on the split PIM, measured on the lab VM 2026-11-25.** The PIM no longer multiplexes
mail behind `calendar`. The email route calls `list_accounts`, then its own `send_email` tool, with
`accountId` and no `action`.
- **The live reminder.** It was scheduled in the cockpit and fired at 14:11:46 UTC.
  - The PIM answered "Email sent successfully".
  - The mail went from the operator's personal account to that account's own address: a self-send,
    from the recipient's own account.
  - The one-shot was deleted, and no pending notification was left.
- **The first attempt failed upstream of Aura.** OpenRouter served the day's DeepSeek route through one
  provider, which dropped `payload` from `task` calls and invented a `task_id`. A replay with the
  provider pinned measured that provider at 13 of 22 calls correct, DeepSeek at 11 of 11 and Fireworks
  at 5 of 5. `task` requires only `action`, so the dropped field was schema-valid, and OpenRouter's
  quality routing did not see it. The operator switched the primary model. Refusals now name the keys
  that arrived (`b22d7c157`, `3e09d91c1`, `462890887`).

Ledger: `docs/superpowers/verification/2026-11-25-pim-tool-split-vm-checks.md`. Not shown:
- more than one account and one route: the self-send was measured once;
- a route other than the one switched to;
- the PIM's warning, on every notify, about the Microsoft account's sending address. It is queued, not
  explained.

**The email route is retired, measured on the lab VM 2026-12-14/16.** A mail for later is a mail
tool's own scheduled send (Gofer's `send_message` with `send_at`); a mail whose content is computed
at fire time is an `agent_job` that sends it. Notify routes are `none`, `stdout`, `telegram` and
`whatsapp`; migration 0173 moved any `email` row to `stdout` and cancelled `email` messages.
- **Before and after.** The VM held no `email` row in tasks, pending notifications, profiles or
  message payloads, before 0173 and after it, so the migration changed nothing there.
- **A mail sent later.** The agent called `mail__send_message` with `send_at`
  `17:25+01:00`, one approval card; Gofer queued it for 16:25:00 UTC and sent it at 16:25:47, not
  before. Two Gofer defects were found and fixed on the way: `send_at` lost the user's own time zone
  (PR #225, merged upstream) and the schedule reply named no `send_id`, so `get_send_status` got 404
  (PR #232). Gofer schedules on five-minute steps: the tool description says so, and the model picks
  a multiple of 5.
- **A mail computed at fire time.** "In 3 minutes mail my Gmail how many unread mails I have" raised
  one consent card at creation, naming the recipient; at 17:30 the job read 309 unread and sent
  once, with no card.
- **Notifications.** The scheduler editor offers Nella chat, Telegram, WhatsApp and Solo nella
  cronologia; the profile default has no Email. A one-shot job notifying "Nella chat" (`stdout`)
  delivered its answer to its conversation.

Ledger: `docs/superpowers/verification/2026-12-14-gofer-is-the-agents-mail.md`. Not shown: a
`send_at` across a day or a DST change; the cockpit chat showing a scheduled result without a
reload; delivery from an account other than Outlook.

A one-shot task that has fired is deleted (2026-10-05). Measured on the lab VM after the probes
above: every fired `at` reminder stayed `status=active` with `next_run_at` NULL, because firing
only clears the next fire. The cockpit board listed all of them as active, among eight system
sweeps and the database backup, each with a delete verb except the sweeps. The operator decided
that a fired one-shot, of any kind, is removed from the database together with its runs and
notification rows: the existing `ON DELETE CASCADE` from tasks to runs to notifications,
so the run ledger does not outlive the task (since 2026-12-20 the runs stay 48 hours after the
task, see below). It is removed only once nothing is left for it to
do: no run still running, and no notification still owed a retry. A notification is settled once
delivered or past `AURA_SCHEDULER_NOTIFY_RETRY_ATTEMPTS`. The scheduler deletes such tasks on
every tick, after the notification sweep. What happened stays in the conversation the task was
scheduled from.

A cancelled one-shot is deleted by the same rule, fired or not. Measured on the lab VM before the
fix shipped: 17 cancelled `at` reminders, the ones the operator had removed from the board
(whose delete is a soft cancel), plus the 5 fired ones still active. Keeping only the fired
ones would have left the cancelled rows in the database for good. Cancelled recurring tasks are
not touched.

The cockpit board lists only operator-managed kinds (reminder, agent_job, the database backup);
the system sweeps no longer appear. The database backup cannot be cancelled: the board offers no
delete verb for it and the API refuses one with 403. The same measurement showed the system
sweeps owned by the operator's identity, which the enrolment hands every `local` row to, so the
agent's identity-scoped `task list` showed them and its `cancel` could stop them. On that VM the
backup had stayed `local`; where it was handed over too, the agent could have cancelled it. The
agent's list therefore shows only operator-managed kinds, and its `cancel` refuses the system
sweeps and the backup, by the same rule the board uses.

**Amended 2026-12-12 (measured on the lab VM): the board lists only what a person scheduled.**
The backups left the board, on the operator's request; they keep running, and their next fires
were the same before and after. The agent's `task list` still shows them, so it no longer follows
the board's rule. A task carries its name in `payload.title`: asked for a weekly job without
mentioning a name, the model wrote one in Italian. An edit keeps the payload keys it does not
own, and an interval nobody changed keeps its next run. One job and one model were measured, so
this does not show that a title is always written; a task without one shows its kind
(`docs/superpowers/verification/2026-12-12-scheduler-board-names.md`).

The cascade works under the application role, which has no `DELETE` on the run ledger or the
notification table (measured 2026-10-05, `TestDeleteSettledOneShots`, `aura_app` on a disposable
Postgres 18.4 with all 111 migrations). One `DeleteSettledOneShots` removed four one-shots: a
delivered one, one whose notification had exhausted its retries, one cancelled after firing and
one cancelled before firing, together with their runs and notifications. It kept a one-shot
whose run was still running, one with a pending notification, one with a failed notification
still under the attempt bound, one that had not fired, a cancelled one-shot with a pending
notification, a recurring task with no next fire, and a cancelled recurring task.

Measured on the lab VM at `13aae0590`, then `ae52a66c8` (2026-10-05):
- The 5 fired and 17 cancelled one-shots were gone, with their runs.
- The cockpit board listed one row, the backup, with `Cancellable=false`, and its DELETE answered
  403 "the database backup cannot be cancelled".
- Three new reminders fired at 13:40:27, 13:41:27 and 13:41:57 UTC. Each was sent by the WhatsApp
  bridge and recorded in its conversation, and the same tick logged
  `deleted settled one-shot tasks count=1`. No `at` task was left.

This does not establish behaviour for a fired one-shot whose run never ended, which waits for
orphan recovery.

**A fired one-shot's runs outlive it by 48 hours (2026-12-20, operator).**

*Measured.* On the lab VM at `3df9d3607`, a reminder asked for in chat fired at 11:41:45 UTC. Within the next tick its task row was gone, and so was its run: `agent_job_runs` had no row at that time.

*Why it matters.* The Activity panel's Oggi and Ieri read the run ledger. They therefore never showed a reminder or a one-time job, which is most of what a person asks Aura for (`docs/superpowers/verification/2026-12-20-activity-panel.md`).

*Decision.* The operator decided to keep them for 48 hours, as history carried by the runs:
- **The task.** It is still deleted on the next tick, so the 2026-10-05 board fix stands and the scheduler's firing path is unchanged.
- **The runs.** They stop cascading with their task and carry the owning identity, kind, payload and origin conversation of their task. Since 0189 they also keep their task's id, with no foreign key, so a deleted one-shot's retries still collapse into one row in the Activity panel (§12).
- **The pruning.** A run whose task no longer exists is deleted 48 hours after it finished. The daemon still has no `DELETE` on the ledger, so the prune goes through one narrow `SECURITY DEFINER` function. An identity purge prunes that identity's ended runs at once; a run still `running` waits for the tick.
- **What this replaces.** The sentence above, "so the run ledger does not outlive the task", is replaced by this paragraph.

*Measured while implementing it (migration 0184).*
- **The daemon had `DELETE` on the ledger.** 0009 granted `aura_app` only `SELECT, INSERT, UPDATE` on `agent_job_runs`, but 0001's default privileges had already given it `DELETE` on every new table. A plain `DELETE` as `aura_app` succeeded on a freshly migrated database, and the local database's ACL reads `aura_app=arwd`. 0184 revokes it, so "still has no `DELETE`" now holds.
- **The run's identity is text with no foreign key.** It mirrors `scheduler_tasks.identity_id`: a system task carries the `'local'` sentinel, and one owned by a purged identity keeps firing after the identity's row is gone.

*What it does not establish.* This decision was taken on one reminder. The settle rule keeps a one-shot's task while one of its runs is `running`, but an identity purge deletes tasks whatever their runs. A run still `running` at the purge keeps going without its task, and the tick prunes it 48 hours after it ends.

*The Activity panel's run read (§12, 2026-12-20).* `ListRunsForIdentity` filters on `agent_job_runs.identity_id`. The table has no RLS, so that column, copied from the task when the run opens, is the only isolation for runs. `mail_alert` runs are excluded by kind.

An internet outage loses a scheduled job and its failure notice (2026-10-09). An operator's
appliance, which stays on and had no build pending at that hour, did not deliver an
`agent_job` on Telegram around 10:00.

Reproduced on the lab VM at `41f15736a`, with `gemma4:31b-cloud` through the host's Ollama:
- A one-shot `agent_job` with `notify=telegram` was scheduled with `aura task schedule` for
  12:23:00 UTC.
- The VM's internet was cut from 12:21:30 to 12:27:30 with iptables. The LAN and the Docker
  networks were kept, and DNS was refused.
- The same job with the network up was delivered.

What happened:
- The run started at 12:23:10 and failed at 12:23:31. Ollama could not resolve `ollama.com` and
  answered HTTP 502. The LLM clients run with `WithMaxRetries(0)`; the agent retries a failed
  stream open only once, 750 ms later (`streamWithOpenRetry`), and the `agent_job` handler does
  not retry, so the job never ran again.
- The failure notice failed at 12:23:39 because `api.telegram.org` did not resolve. Its three
  retries failed at 12:23:47, 12:23:55 and 12:24:11, 32 s in all.
- At 12:24:11 the scheduler deleted the settled one-shot together with its run and notification.

When the network came back nothing was sent, and the board had nothing to show. So a job that
runs while the network is down is lost, and its failure notice is lost too unless the network
returns within about 40 s. This task had no origin conversation, so nothing recorded the
outcome anywhere.

This does not measure a recurring task, a `reminder` (no model call), a direct cloud provider
instead of Ollama, or an outage shorter than the 21 s the model call took to fail.

Decision (2026-10-09): the scheduler outlasts an outage of about an hour. The operator chose two
fixes and declined a third, keeping a failed one-shot visible on the board.

1. A failed notice backs off. The sweep retries it on the next tick, then waits 30 s and doubles
   the wait after each failure (1, 2, 4, 8, 16, 32 min). The default
   `AURA_SCHEDULER_NOTIFY_RETRY_ATTEMPTS` rises from 3 to 8, so the last retry comes about
   64 min after the first failure. A delegation nudge shares the same retry rows and backs off
   the same way. A one-shot is kept until its notice settles, so a failed one now stays up to
   that hour.
2. A job that fails on a transient model error before any tool that changes state ran is
   retried as a new fire, 2, 5, 15 and 30 min after each failure, about 52 min in all. These
   count as transient:
   - an HTTP 429 or 5xx from the provider;
   - a timeout, a dropped or refused connection, or a stream that went silent;
   - a DNS lookup that timed out or failed temporarily, which Go reports as `IsTimeout` or
     `IsTemporary` for a SERVFAIL or a socket error (`net/dnsclient_unix.go`, go1.27.2).

   A name that does not exist, another 4xx, a cancel and the job's own deadline do not count.

   A tool changes state when its spec says `Mutating`, for example `send_message`, a file write
   or `shell_exec`. A job that asked only for read-only tools is retried: web search and fetch,
   and memory and document reads, leave nothing behind to repeat. A job that asked for a
   mutating tool is not retried, by the operator's decision: a fresh run could send the same
   message twice, because Aura's duplicate protection keys on the run and the model may reword
   the call. A tool name the registry does not know counts as mutating.

   The first version of this rule (`bb4b9165c`) also refused a retry after a read-only tool. The
   operator rejected it the same day, since it lost the common scheduled job, one that searches
   the web and then summarizes.

   The retry is a fire, not a wait inside the run. A tick waits for its runs to finish, and
   `/readyz` reports `scheduler_stalled` after 90 s without progress, so a run that slept
   through an outage would mark the whole scheduler stalled. A retried run is recorded as failed
   on the run ledger, but it is not notified, not written to the origin conversation and not
   counted toward the auto-pause. The last failure is reported like any other. A recurring task
   takes whichever comes first, the retry or its next regular fire. The retry count lives on the
   task (`transient_retries`). It is reset by any reported outcome and by a resume.

This does not cover:
- an outage longer than those windows: the job and its notice are lost as before, and the
  settled one-shot is still deleted;
- a model failure after a mutating tool ran, which is not retried because the tool may have
  acted.

Measured on the lab VM at `cfe8a6765` (2026-10-09), with the same cut as above from 14:14:30 to
14:20:30 UTC. A one-shot `agent_job` and a one-shot `reminder` were both due at 14:16:00, both
with `notify=telegram`. Both messages reached the operator's Telegram.
- The job's first run failed at 14:16:48 on the same HTTP 502 and was re-armed for 14:18:48. Its
  first retry ran at 14:18:58 and failed at 14:19:18, and was re-armed for 14:24:18. The second
  retry ran at 14:24:28 and was delivered at 16:24 local time. Nothing was sent for the two
  failed runs.
- The reminder ran at 14:16:28 and its push failed at 14:16:36. The retries failed at 14:16:53,
  14:17:33 and 14:19:25, each pushing the next one back by 30 s, 1 min and 2 min. The retry due
  at 14:21:25 was delivered, at 16:21 local time.
- Each one-shot was deleted on the tick that settled it, at 14:21:28 and 14:24:29.

The retry of 14:18:33 ran only at 14:19:25. The tick that would have swept it was running the
job's retry, and a tick waits for its runs before it sweeps notices. So every wait is a minimum.

This does not measure an outage longer than the first two retry delays, a direct cloud provider
whose lookup fails inside Aura (that path is covered only by unit tests), or a recurring task.

Measured again at `b472158ba` (2026-10-09), for the read-only rule. A one-shot `agent_job` asked
the model to call `tool_search` and then answer. A script followed the log and cut the VM's
internet 38 ms after the model's reply asked for the tool, at 14:49:03 UTC. **The job was not
retried.**
- The model call after the tool had already left when the cut landed. It hung until the
  per-call timeout (`TotalTimeoutSec`, 120 s on the VM) and failed at 14:51:03 with
  `context deadline exceeded`.
- The retry rule had excluded that error as if it were the job's own deadline.
- The failure notice backed off (14:51:41, 14:53:07, 14:55:35). It was delivered at 14:55:35,
  32 s after the network returned, and the one-shot was deleted at 14:56:02.

The run also logged `gateway: decision-fact insert failed`. A job with no origin conversation
keys the gateway ledger on `agent_job:<run id>`, which is not a UUID, so the decision facts of
such jobs are never recorded. Only the CLI creates such a job: the `task` tool always forwards the
conversation it was called from, and the boot seeders create system sweeps, not agent jobs. The
CLI is a debug tool nobody uses in production, so the operator closed this as not relevant
(2026-10-09).

Measured on the lab VM (2026-10-12), replaying the exported noleggio-sociale conversation's
exact `payload.goal`: run `01a12ee6-c00a-7257-a11c-de02d003fc93` repeatedly called `task schedule`
instead of checking the official sites. Every call failed with `invalid UUID length: 46`:
the task tool forwarded the ephemeral `agent_job:<run id>` session as its origin conversation,
even though this job DID have a real origin. The previous CLI-only finding does not cover this
production path. The completed summary incorrectly promised a newly scheduled recurring check.

Decision: keep the technical session for run isolation, but propagate the durable origin
conversation separately to conversation-bound tools in cron and swarm workers. Seed scheduled
runs with execution context: this is the current occurrence of an existing schedule, not a new
scheduling request, and the scheduler handles notification of its final result. Keep the original
goal intact and retain this context when auto-rejecting human-input requests. File targets:
`internal/agent/llm_agent*.go`, `internal/agent/tools/{result,task}.go`,
`internal/cron/handlers/{agentjob,handler}.go`, `internal/swarm/swarm.go` and their regression tests.
No migration or environment variable is required.

This reproduction used the real agent and a persisted recurring job, with final notification
redirected to the test conversation (`stdout`) to avoid unsolicited Telegram messages. The row
inherited its newly created step budget (0), not the exported budget (12). It demonstrates the
UUID failure and scheduling confusion, not Telegram delivery or the correctness of legal claims.
Raw evidence: `.planning/tmp/scheduler-conversation-20261012-085639/` (local, not versioned).

Measured in the same authenticated replays and reported with a Cockpit screenshot by the
operator (2026-10-12): accepting the task's approval returns `{outcome:approved, remaining:0}`
and activates the task but leaves no assistant explanation. `classifyResolve` treated every
scheduled approval as terminal, so neither Cockpit nor Telegram drove a continuation for the
model to read the answer. Since 2026-12-03 a `scheduled_task_approval` pause activates nothing:
whatever the operator answers, it closes with the upgrade text (`runner.StaleCreationPauseAnswer`),
recorded as a decline, and the task stays as migration 0166 left it.

Superseded for `scheduled_task_approval` on 2026-12-03 (§15, 2026-12-04): no hook activates or
cancels a task any more. Decision, at the operator's request: interactive scheduled-task
approvals return Continue after their existing activation/cancellation hook, so the agent
acknowledges the outcome and finishes the person's request. Keep worker-owned approvals terminal, pending FIFO
groups pending, and cancellation terminal. Retain the explicit task-state answer and no-rescheduling instruction;
prove the confirmation and absence of duplicate schedules on the real VM. Targets:
`internal/runner/runner_resume_directive.go` and runner regression/integration tests. The
channels already implement Continue; no frontend API, schema, migration or env change is needed.
This supersedes the previous terminal-scheduled-approval contract, not the task activation or
owner-validation contract. Actual notification delivery remains outside this measurement.

The operator additionally requires the actual `ask_user` tool answer to instruct the agent to
always respond visibly after the person's decision, explaining the outcome or next step and
never claiming an action succeeded before it did. Apply this to interactive accept/decline
answers for clarification, choice and approval in `internal/runner/runner_resume.go`, preserving
the answer and existing scheduled-task state/no-rescheduling instruction. Cancellation and
expiry still terminate without a model continuation; worker-owned answers retain their own
continuation contract. Empty accepts must remain invalid, not become valid through appended
instructions. This is a model instruction, not proof of universal model compliance.

Decision (2026-10-09): a model call that runs out of its own time while the job still has time
counts as transient. In an `agent_job` the job's context is the parent of every model call, and
the agent's wallclock budget ends a turn as an event, not an error. So a deadline error while
the job's context is still live can only be the call's own timeout. The job's own deadline is
still not transient.

This does not measure a call left hanging by a direct cloud provider. A provider that is merely
slower than the call timeout, with the network up, is retried too, at most four times.

Measured at `a26eccddb` (2026-10-09), with the same job and cut. The model asked for
`tool_search` at 15:14:27 UTC and the internet was cut 43 ms later, until 15:20:27.
- The model call after the tool hung and timed out at 15:16:27. The job was re-armed for
  15:18:27, and nothing was sent.
- The first retry ran at 15:18:56 and failed at 15:19:16 on the provider's 502, with the
  network still down. It was re-armed for 15:24:16.
- The second retry ran at 15:24:26. The model called `tool_search` again and answered at
  15:24:28. The answer reached the operator's Telegram, with no failure message before it, and
  the one-shot was deleted on the same tick.

This does not measure a job that asked for a mutating tool, which the rule reports by design.

**A scheduled goal's ledger and its conversation (2026-10-14).** Measured on the lab VM, while
the image bridge was being proved (§17).

*The ledger rows were never closed.*
- **What the VM showed.** A daily goal's 12 tool calls left their gateway `start` rows with no
  `end`.
- **Why.** An `agent_job` runs outside a Runner, so nothing wrote the `end` rows. The reconciler
  stamped them as `indeterminate` errors 30 minutes later, over calls that had succeeded.
- **What it cost.** Until then the activity report counted them as live runs, and that held the
  updater's quiet-spell apply back.
- **Decision.** The cron drain marks its dispatches as unobserved (`tools.WithUnobservedDispatch`),
  and the gateway closes each row itself, with the real status and `meta.unobserved`.
  `gateway.FinishCall` closes read-only calls too. The drain does not mark a job as a swarm
  worker, because a worker takes a per-run MCP session that the pool never releases (open,
  separate). Landed in `82de52c86`.

*Every scheduled `web_fetch` failed.* The job's session was `agent_job:<run id>`, and a long
result spills to a sidecar file named after that session. The sidecar grammar is
`[A-Za-z0-9_-]`, so the `:` broke it. The session is now `agent_job-<run id>` (`28008e48a`).

*The task's conversation had been deleted.* The operator bulk-deleted their conversations, and the
goal's origin was among them. Every ledger row then failed on
`tool_invocations_conversation_id_fkey`, and the run's outcome was "conversation not found".

Decision (operator, 2026-10-14): **a task outlives the conversation it was scheduled from.**
- **When the dispatch acts.** When the origin conversation is absent or soft-deleted, the dispatch
  opens a new one as the task's identity, titled "⏰ <goal>". It records that conversation as the
  task's origin with `SetTaskOriginRow`, and the run answers there. *Since 2026-12-28 there is no such conversation: the
  task answers in the person's main chat, for good (§7).*
- **When it leaves the task alone.** An archived conversation keeps its task (since 2026-12-28 only a scheduled message
  stays there; the others move to the main chat). A failed existence
  check leaves the task where it was.
- **Where it lives.** `internal/cron/task_home.go` and `cmd/aura/serve_dispatch.go`, landed in
  `aecce49f5`. No migration or env var.

Measured at `28008e48a` (13:10:19-13:11:34 UTC). The operator started the task with ▶ on the
Scheduler board.
- **The move.** The task moved from the deleted conversation into a new one: same owner, active,
  titled "⏰ Cerca le notizie principali del giorno…".
- **The tool calls.** There were 12 tool calls, among them 7 `web_fetch`. Each has its `end`, with
  `status=ok` and `{"unobserved": true}`.
- **The answer.** It landed in the new conversation.
- **`live_runs`.** It read 1 while the job's heartbeat was fresh and 0 right after.
- **Evidence.** `docs/superpowers/verification/2026-10-14-gitlab-image-bridge.md`.

Not measured:
- an owner who no longer exists;
- an archived origin;
- a goal that calls a mutating tool;
- the swarm worker's MCP session leak.

**An `agent_job` scheduled outside a conversation answers in one of its own, measured
2026-10-31.** `aura task add agent_job` stores no `origin_conversation_id`. The job's ledger key then
fell back to its session, `agent_job-<run id>`, which is not a UUID. On `single_user_hardened` every
reservation failed, and every tool with a mutating spec was denied with "reservation failed". The
briefing's three reads were among them, since `board` and `calendar__calendar` are mutating specs
(`docs/superpowers/verification/2026-10-31-briefing-model-in-the-loop.md`). The daily briefing's
acceptance schedules its task this way, because only a raw payload can set `keep_results`.

Decision (operator, 2026-10-31): such a job opens its own conversation, the way a task whose
origin was deleted does. `homeTask` now also homes an `agent_job` with no origin. It opens "⏰
<goal>" as the task's identity and records it with `SetTaskOriginRow`; later runs reuse it. Other
kinds with no origin are left alone, because none of them runs tools through the gateway. A
failed open leaves the run as before. Not shown: the lab VM. *Since 2026-12-28* they answer in the main chat, reminders and
follow-ups included; only the memory's tidy and the day's look keep an archived conversation to work in.

*Amended 2026-11-25.* Since the PIM split, the PIM's reads are their own tools with non-mutating
specs (`calendar__get_emails`, `calendar__get_calendar_events`), so they no longer enter the reservation
funnel. `board` still has a mutating spec (`internal/agent/tools/board.go`). On the lab VM, a
cockpit briefing turn called `board`, then `calendar__get_calendar_events` twice, then
`calendar__get_emails`. Every call ended `ok`, with no
reservation error (`docs/superpowers/verification/2026-11-25-pim-tool-split-vm-checks.md`). Not shown:
- a headless `agent_job` briefing. This failure was headless, and the check was a cockpit turn in a
  conversation.

A reminder on a channel is scheduled, not sent (2026-10-05). Reported by an operator on his own
appliance and reproduced on the lab VM at `93b9ac537` with `gemma4:31b-cloud`. Asked "mandami un
promemoria su WhatsApp, scrivendomi ricordati di fare un test tra 10 minuti", the agent never
loaded the scheduler. It loaded the WhatsApp tools and searched the contacts for the operator's
name, then sent the text at once with `send_message` to a contact it picked.

The first fix rewrote the `task` summary and description, and it was not enough. The `task`
summary had offered "reminders ... later" but never said a reminder is delivered on WhatsApp,
Telegram or email, and on the tool search `send_message` outranked `task` for four of five
reminders that name a channel. The summary now says a reminder or message is sent to the operator
later on WhatsApp, Telegram or email, and `task` ranks first for all five. The description adds
that such a reminder is a task with `notify` set to that channel, never sent now with a messaging
tool, and never addressed by looking up the operator's contact. Probed on the VM at `13aae0590`
(13:08 UTC) with the same request for 2 minutes: the model again loaded the WhatsApp tools
straight from the roster with `select:`, searched the contacts and drafted an immediate send.
The `<deferred_tools>` roster carries tool names only, so a summary feeds the search ranking and
nothing else. The only text that says what a deferred family covers before the model picks one
is the family line in the system prompt, and the scheduling line read "background tasks and
reminders". It now says that a reminder or message the operator wants at a later time is scheduled
and delivered then, even when the request names WhatsApp, Telegram or email. The connected
accounts line says those tools send now.

Probed on the VM at `ae52a66c8` with the same request three times, each in a new conversation:
all three scheduled a `reminder` with `notify=whatsapp` two minutes out, and all three were
delivered and deleted (above). Every probe still looked for the operator's number first: two
searched the WhatsApp contacts, two asked memory for it, and two tried to load the family name
"scheduling" as a tool. The turns took 4 to 7 tool calls and 12.6 to 24.4 s.

This does not establish:
- the choice on another model or with other phrasings;
- whether the WhatsApp server's own description, which does not say it sends immediately, also
  needs changing.

Telegram links had no owner isolation, and a push bound to a conversation could miss its chat
(2026-10-27 and 2026-10-28). Measured on a disposable PostgreSQL 18 with the 118 migrations of
`bb1fa88`, in rolled-back transactions:
- `aura.telegram_accounts` has no row-level security and no policy. 0087 left it out because
  the inbound lookup produces the identity. As `aura_app` bound to identity A, a `SELECT`
  returned B's link and a `DELETE` removed it. No route reads the table per identity yet, and
  the list and unlink the operator asked for would be the first.
- The legacy `local` retirement re-keys `local`'s rows with plain `UPDATE`s on the runtime pool,
  then deletes `local`. With no identity bound, its `UPDATE` of `conversations` (RLS since 0089)
  moved 0 rows. An identity delete as `aura_app` cascaded into a conversation the session could
  not see. So the retirement deletes the conversations it was meant to move, and the assets
  under the same RLS. RLS on the links alone would add the Telegram links to that loss.
- With two Telegram accounts linked to one identity (`TestConversationPushReachesItsOwnChat`, on
  `bec681d`), a push bound to the second chat's conversation returned "not mine" and sent
  nothing. `DeliverConversation` resolved the account by identity, a `:one` query with no
  `ORDER BY`, before checking the conversation.

The design is `docs/superpowers/specs/2026-10-27-telegram-account-links-design.md`:
- the links get the `shared_links` shape of 0089;
- writes bind the owning identity;
- the retirement re-keys through one definer function that moves only `local`'s rows;
- a conversation's push picks the linked account whose chat it is;
- the owner lists and unlinks their links in Settings → Telegram.

The retirement end to end, measured on 2026-10-28 on `201e3ef` with
`TestLocalIdentityRetirementKeepsLocalsRows` (`cmd/aura`, db_integration):
- `local` owned a conversation, a live asset, a deleted asset, an ingestion job on the live asset
  with one event, a Telegram link and an auth link;
- after the retirement the conversation, both assets, the job and the event were gone. The
  Telegram link and the auth link had moved, since neither table had RLS.
- `ingestion_jobs` references `assets (id, identity_id)` and `ingestion_events` references
  `ingestion_jobs (id, identity_id)`, with no `ON UPDATE` action. A lone `UPDATE` of an asset's
  owner fails on `ingestion_jobs_asset_identity_fkey`; one statement whose `WITH` clauses move
  all three passes. So the definer function moves the three together.

The catalog lists 30 foreign keys to `aura.identities`, all but one `ON DELETE CASCADE`. After
this change the retirement moves the rows of 6 of those tables. `telegram_setup_pending` is
deleted on purpose, and `mcp_server` keeps its row with a null author. The other 22 tables go
with `local` when it is deleted:
- content: `boards`, `board_cards`, `board_views`, `skill_catalog`, `message_drafts`,
  `shared_links`, `identity_profiles`, `media_job`;
- settings and credentials: `identity_object_store`, `identity_llm_key`, `identity_mcp_oauth`,
  `gateway_tool_policies`, `gateway_approval_grants`;
- grants: `capability_grants`, `resource_acl`;
- state: `idempotency_operations`, `verification_events`, `verification_state`, `steer_queue`;
- recovery: `identity_recovery`, `password_reset_challenges`, `password_reset_tokens`.

They are outside this slice.

This does not establish:
- how many appliances still hold a `local` identity, or what it owns;
- which of those 22 tables should move to the operator and which should go with `local`;
- anything on the live stack: these are database probes and db_integration tests.

The operator states (2026-10-28) that every deployment runs `single_user_hardened` and has
retired `local`. That makes the 22 tables a fresh-install concern only, where `local` owns
nothing yet; it is a statement, not a measurement.

Landed on 2026-10-28 (`docs/superpowers/verification/2026-10-28-telegram-account-links-local.md`):
- 0144 isolates the links: bound to A, a session sees and changes only A's; with no identity it
  reads every link and changes none.
- The retirement keeps `local`'s conversation, assets, ingestion job and event, Telegram link and
  auth link (red on `201e3ef`, green after).
- `GET` and `DELETE /api/settings/telegram/accounts` behind `governance.write`. Across two
  identities A cannot see or unlink B's link (404).
- Settings → Channels lists the links and unlinks one after a confirmation, checked in a browser
  against `aura serve`.
- A push bound to a conversation reaches that conversation's chat with two accounts linked.

Two risks were left:
- Identity-wide pushes (`notify=telegram`, approvals) still pick one linked account of the
  database's choosing (#196). The operator chose a per-task recipient — one account, another, or
  all — as the next slice (D10).
- Relinking an unlinked chat to another identity broke that identity's Telegram turns. The
  chat's conversation stays the first identity's, and the new identity's first append failed
  with "conversation not found", measured on the store calls. The unlink made this reachable
  from the cockpit. Closed by D11 (approved 2026-10-28): the consume refuses such a link, and
  the first identity can still link the chat again.

Which linked Telegram account an identity push reaches (2026-10-28). Measured on PostgreSQL 18
with a scratch db_integration test on `07e96ea`, two accounts linked through the real onboarding,
for both `Deliver` (a task with `notify=telegram`) and `DeliverApproval`:
- after linking the first and then the second, the push reached the first;
- after the first chat sent an update (`TouchLastSeen`), it reached the second;
- after the second chat sent one, it reached the first again.

`GetTelegramAccountByIdentity` is a `:one` query with no `ORDER BY`, so PostgreSQL promises no
order (docs, "Sorting Rows"). On this database and plan it returned the row first in physical
order, and each update wrote a new row version that came back last. The push went to the account
used least recently, which is the #196 symptom. The operator chose a per-task recipient
list (one account, another, or all), and the most recently seen account when a task names none:
`docs/superpowers/specs/2026-10-28-telegram-push-recipients-design.md`.

This does not establish:
- the order on another database, or with more rows: the order is not documented, which is the
  point;
- anything on the live stack.

Landed (D10, 2026-10-28; `docs/superpowers/verification/2026-10-28-telegram-push-recipients-local.md`):
- An identity push goes to the account seen most recently: the `ORDER BY`, red at each step of the
  test above before it.
- Migration 0145: `scheduler_tasks.telegram_recipients` (never empty) and
  `pending_notifications.telegram_user_id`, plus a terminal status `undeliverable`. A swept row
  whose push turns permanent ends there, instead of spending the attempt bound.
- The task tool asks which accounts a `notify=telegram` task reaches when two or more are linked,
  stores the choice in the order given, each id once, and refuses a route with no linked account.
  `aura task schedule` applies the same rule through `--telegram-recipients` (ids or `all`); a
  task set to Telegram in the cockpit's scheduler board still names none and takes the default.
- Each recipient is pushed on its own: the result, and the approval prompt the sweep mints. A
  failure that can be retried queues a row for that account only. An unlinked account, a blocked
  bot or a gone chat queues nothing and is named in the origin conversation; that holds on every
  path, the identity-wide one included. With two accounts linked through the real onboarding, a
  reminder naming both reached both chats through the real registry and dispatcher; after one was
  unlinked it reached the other, and the conversation named the skipped one.

This does not establish a real Telegram send (the sends are recorded by a test double), the
approval sweep end to end on a database, or the two-phone run on the lab VM, which is the
operator's.

**The agent_job approval reminder is gone (2026-12-04).** The per-tick sweep that found a
`pending_approval` task, minted a `scheduled_task_approval` pause on its origin conversation and
pushed an Approva/Rifiuta prompt to Telegram is removed. With it go the ensurer in `cmd/aura`,
the channels' `DeliverApproval` and `DeliverApprovalToTelegramAccount`, `Runner.MintApprovalPause`,
the throttle column `scheduler_tasks.approval_reminded_at` (migration 0171) and the knobs
`AURA_SCHEDULER_APPROVAL_REMINDER_SEC` and `AURA_SCHEDULER_APPROVAL_GRACE_SEC`. Nothing produced
its rows any more. An agent_job is created only from its consent card (2026-12-01), the CLI
refuses `--kind agent_job` (2026-12-03), and migration 0166 cancelled the agent_jobs still
pending. A scheduled message parks a `message_draft` review pause, which the sweep only found
again and never pushed. The bullet above on "the approval prompt the sweep mints" is the
2026-10-28 record. What stays: a one-shot left unreviewed past its time still lapses with its
notice (`internal/cron/deliver_lapsed.go`), and a creation card left from before the upgrade
still closes with the upgrade text. This removal is checked by the package and `db_integration`
tests; it does not prove the message review and lapse on the lab VM, which the plan's Task 4
verification file records.

### Mail and calendar watch: no model on the path (2026-11-01)

`docs/superpowers/specs/2026-10-31-mail-calendar-watch-design.md`, approved by the operator on
2026-11-01, amends three rows of the consolidation. Only the spikes and the pilot in its §7 ran.

| Row | Was | Now | Why, measured |
|---|---|---|---|
| T1 (`docs/teable-behaviours-2026-10-30.md`) | a poll that starts an `agent_job` with the new items, judged against an `every 15m` job | a handler with no model; the tier is decided by a ladder and told in fixed text; G3 judges it against the provider's own INBOX list | the comparison would cost at least 7.2M tokens against a path with no model, and would put real mail in front of a headless model (spec §7) |
| Item 4 (consolidation) | inbox triage as an `agent_job` feeding the board, blocked on the mail table | the watch; the mail table is answered in §11 | an empty call costs 14-16k tokens, 2 samples; spec §2 |
| P3's gate (consolidation) | McNemar on an operator-labelled week | a corpus Claude writes from public datasets, ten personas, four held out. The never-contacted rule stays in the ladder | a default tuned to one inbox fails a user Aura has never seen; operator, 2026-10-31 (spec §7.1) |

Two kinds, `pim_watch` per watched account and `pim_digest` per identity, on the existing
scheduler. `pim_watch` never calls a model, and an alert never waits for one. Tokens are spent only
when the person writes back, and on the digest below.

**The digest is written by the identity's model (2026-11-02).** The first live digest was the fixed
list, 29 items, and the operator judged it useless. `pim_digest` now makes one call a day on the
identity's own model, and only when something new is there. Aura keeps what must not be the model's:
which items exist, who a line comes from, and every urgent mail that did not reach the person, which
stands as the PIM read it and never goes through the model. A failed or refused answer sends the list.
First live run: 2 items, 503+38 tokens, 5 seconds
(`docs/superpowers/verification/2026-11-02-digest-written-live.md`). That run does not establish a
full day's cost or quality. The operator's reading over five working days against the fixed list
decides whether it stays (spec `2026-11-02-digest-written-by-the-model-design.md`, Baseline).

The ladder's pilot numbers (spec §7, 200 invented Italian mails, four personas, labels frozen first):
- the ladder finds 1 of 23 `now`, and files nothing to `later` that should not be there;
- always `later` scores 52.5% and loses all 95 mails that matter, so accuracy is not the metric;
- `providerImportant` was true on 25 mails and 23 were `later`, so it counts only for a person the
  account has written to.

So this release ships alerts that are narrow on purpose: rules and known people. The rest reaches
one digest a day. The classifier (spec §8 step 5) is not built, and rung 5 does not exist in code.

What this does not establish:
- that the ladder holds on real mail. The pilot is 200 invented mails, 23 `now`, one language;
- zero missed and zero duplicates on a real mailbox. That is G3, five working days per adapter on
  the lab VM, and it needs the published PIM image;
- the alert rate a person tolerates. The cap of 5 a day per account is the engineer's call (spec
  §9), not a measure;
- that people correct enough for rules to form (spec §5.4);
- provider rate limits at 5 minutes across many accounts.

### Mail and calendar watch: the first live run (2026-11-02)

`docs/superpowers/verification/2026-11-02-mail-watch-live.md`, one person on the lab VM with a
Gmail and an Outlook.com account.

| Measured | Decided |
|---|---|
| One meeting alerted twice on every change, as a mail and as its event, in one tick | The PIM states `invitation`. An event at `now` whose title an invitation alert of that tick holds takes the mail's place, its row stays `today`, and one alert of the cap is spent |
| A cancelled meeting's row had no title, because the read threw the event away | The read returns a cancelled event that still has its title |
| A personal Microsoft account signs in only under `consumers`; under `common` it ends on `http://localhost` with `invalid_request` | Outlook.com asks for no tenant and Aura always sends `consumers`. Microsoft 365's tenant is checked on save |
| An unfinished sign-in showed as connected | The PIM states `linked`, read from the stored token, and the cockpit offers to finish or remove |

What this does not establish:
- that `invitation` is read on real Gmail and Graph mail. Gmail's part headers and Graph's
  `@odata.type` under `$select` are assumed from the docs until the published image runs;
- that every invitation's subject holds the event's title. Gmail's did on the live run; Outlook's
  was not seen. A subject that does not leaves the double, and no alert is lost;
- G3: zero missed and zero duplicates over five working days stays owed.

### Mail watch: the urgency centroid in shadow (2026-11-03)

`docs/superpowers/specs/2026-11-03-urgency-centroid-design.md`, approved by the operator on
2026-11-03 after the 2026-11-02 spike. On the pilot's 87 mails decided after a shadow half-month,
a class centroid over sender and subject vectors scored 56.7 macro F1. The per-sender memory
scored 28.4 and the ladder alone found 2 of 23 `now`. First live run:
`docs/superpowers/verification/2026-11-03-urgency-centroid-shadow-live.md`.

| Decided | Measured |
|---|---|
| Every mail the watch decides is also judged by the centroid. The answer, the per-sender memory's tier and the ladder's own answer (`ladder_tier`, `ladder_by`) are kept on the verdict row (migration 0152). Nothing the person sees changes except a line in the decisions view where the centroid disagrees | On the VM: from the first tick after the update every summary has a `shadow:` part; one mail answered at margin 0.015, its tier left as the rule decided it |
| A tier correction is stored as a `ConfirmedExample` in the identity's ArcadeDB database, through `internal/examplebank`, which knows no domain. A label-only correction teaches nothing | One correction, exactly one example, domain `mail_tier`, label `later` |
| Seeds embed in the background once per process and space, and a cold mail's shadow is empty and counted | 200 seeds in 6.54 s on the VM; the two cold mails were empty and their verdicts unchanged |
| The shadow follows the documents' embedding route whatever it is (operator, 2026-11-03, after the final review asked) | The VM's route is OpenRouter `perplexity/pplx-embed-v1-4b`, not the EmbeddingGemma the spike measured |
| A hung embedder holds a tick one `shadowTimeout` (5 s), not one per page, and a page starts only with room for the PIM's read, the shadow and the commit | Tests only |
| `aura mail-watch shadow` prints the three arms against strong truth (a changed tier), weak truth (a kept tier, or settled mail the person was told) and both | Printed on the VM |

Forgetting by domain is not built: no domain is retired yet. An account's examples go with the
account, and the bank's next build forgets any left behind.

What this does not establish:
- that the centroid beats the ladder or the memory on real mail. The promotion spec reads the
  report, and BASELINE OR DROP applies;
- that the spike's 56.7 holds on pplx-embed: a paid re-run of the 87 mails would answer it;
- mutation at 70% on the centroid's files: CI's critical-mutation gate does not scope them;
- the token cost on a cloud route over a day.

**Removed with the PIM watch (prd.md §15, 2026-12-20).** The watch was the centroid's only user,
so `internal/examplebank`, the `ConfirmedExample` store in ArcadeDB (`internal/arcadedb`'s
example store) and `semindex`'s centroid ranking (`RankVecs`) went with it in commit `2b540046f`.
The table above is history. The important-mail alerts learn from the person's own marked mails,
given to the decision model as examples, and keep no example bank.

### Mail watch: the decision model labels unsorted mail (2026-11-03)

`docs/superpowers/specs/2026-11-03-decision-model-labels-design.md`, approved by the operator on
2026-11-03. A decision model picks one of the person's described labels for a mail no rule sorted. The
label's tier then counts, within the people floor, and a label may discard. Gates G1 to G3 ran the same day
on synthetic Italian mail (`spikes/d1-email-labeling/labels5/`, `spikes/d1-document-labels/`).

| Decided | Measured |
|---|---|
| The model reads the subject and the snippet and never the sender. A label counts at probability 0.5 or more | G1, d1-3B local: at 0.5, 91 of 94 labels right on 200 mails and 58 of 58 on 120 held out. G3, `liquid/d1.1` on OpenRouter: 121 of 124 and 72 of 75 |
| A label gains the person's description (at most 300 characters) and keep or discard; only a described label is offered | Names alone, G1: 31 of 47 labels right on the 200, against 91 of 94 with descriptions |
| The verdict keeps the model's answer apart from the ladder's and from a correction (migration 0153) | Tests only |
| The default labels arrive described in Italian and English | Descriptions are G1's `ITALIAN` texts; the English arm ran Italian mail under English descriptions |
| The model is live from the first day, with no shadow week (operator: "si va bene poi l'utente decide") | G4, two weeks live on the lab VM, is the gate and is not run |

What this does not establish:
- that synthetic mail with one author and balanced classes stands for a real inbox;
- that a person's own descriptions read as well as the engineer's, or that the English defaults work on English mail;
- that `liquid/d1.1` and the local d1-3B label alike: OpenRouter does not say its size;
- the threshold with 11 or more options (G1 measured 6, and 4), or snippets longer than 255 characters;
- the speed on an appliance CPU, or the hosted model's probabilities between identical calls (they move by a few hundredths).

### Mail watch: important-mail alerts on Gofer, measured (2026-12-17)

`docs/superpowers/specs/2026-12-16-important-mail-alerts-design.md` replaces the PIM watch with a small
watch on Gofer. Plan 1 measured, on the operator's real inbox, whether a decision model earns its call.
The record is `docs/superpowers/verification/2026-12-16-important-mail-alerts-measure.md`.

| Decided | Measured |
|---|---|
| List mail (Gofer's `list_id`, aura.13) is skipped before any model call | 0 of 26 alert-worthy mails carry it, against 206 of 416 others |
| The decision model judges each mail with up to 6 of the user's own marked mails as examples, only ones received before it, plus the user's sentence "Avvisami per…" (at most 300 characters) | F0.5 on the held-out half: 0.854 against the baseline's 0.354 (Task 3), and 0.690 against 0.367 (Task 4). No false alert in any run |
| The baseline (in CRM, written to before, answers the operator's thread) is not what ships | Precision 0.32 to 0.33, recall 0.62 |
| Memory recall (as of the mail's arrival) and the top document passage stay in the question, on the operator's decision: they can help another user | Each scored 0.690 with and 0.690 without, on an inbox where they found nothing for about half the important mail |
| The threshold is swept per user on their own marks and feedback, from 0.5 | The tune sweep chose between 0.45 and 0.90 across runs |

What this does not establish:
- **Small and narrow ground truth:** one operator, one window of about two months, one route
  (`liquid/d1.3-ultra` on OpenRouter), 13 test positives from five correspondents;
- **why the level moved between runs:** 0.854 against 0.690, after a change to the same-domain
  example tier and one new mail;
- **recall beyond half the important mail,** which plan 2's feedback buttons address;
- **the per-user cost and the route's rate limit:** a burst of about 470 calls was followed by
  some 25 minutes of 4xx answers, and their cause was not recorded.

**Learned mail rules are dropped (operator, prd.md §15, 2026-12-20).** Plan 3 of the
mail-rules-on-Gofer work, rules Aura would learn and write into Gofer, is not built: alerts learn
from the person's examples, and Aura writes no rules.

**The important-mail alerts, live (prd.md §15, 2026-12-27).** Five days on the lab VM, on the operator's
own mail (`docs/superpowers/verification/2026-12-27-mail-alerts-live-week.md`). Of 202 real mails, 155 were
list mail and cost no model call, 45 were judged quiet and 2 were alerted, both about 5 minutes after they
arrived. The operator marked one useful and one not, and missed no important mail. Of 623 runs, 3 failed.
- **What it replaces.** The PIM watch's per-account `cloud_decide` consent is superseded by the one switch
  of the alerts, off until the person turns it on.
- **Quiet hours** come from the person's Profile. `AURA_SCHEDULER_QUIET_HOURS` is gone, so an appliance that
  set it no longer has that window.
- **A tick reads the last 48 hours.** A server off for longer leaves out what arrived first: one ordinary
  mail after the lab VM's 62 hours off. The operator ruled that servers stay on, so nothing is built.

What this does not establish: a live precision (two alerts are too few for a rate), a recall measured on
marked mail (it rests on the operator's word), or another person's mail.

**The important-mail alerts are removed, data included (operator, prd.md §15, 2026-12-27).** Two looks a day by
Aura and the mail client's own notices cover the need. Migration 0205 deletes their tasks, runs, held notices and
both tables, and the kind `mail_alert`. On the lab VM 887 runs and 378 ledger rows went, the followed mails' 508 runs
stayed, and an old alert's button answers "Avviso non più disponibile"
(`docs/superpowers/verification/2026-12-27-remove-mail-alerts.md`).
- **What stays.** The decision model (`internal/decide`, its setting, picker and optional sidecar): since 2026-12-30 it
  fills the documents' fields (§11). The followed mails keep their sweep and their buttons.
- **What is left behind.** The "Posta importante" conversation and the `avviso` tags already in a mailbox.
- **What this does not show:** a notice held for the quiet hours at the moment of the update, covered by a test only.

**A followed mail is told where reminders are (operator, prd.md §15, 2026-12-30).** The person's one choice,
"Promemoria, risultati e mail seguite", moves the running sweep at once, with nothing to create again. On the lab VM:

| Choice | Where the line went |
|---|---|
| Aura | the main chat, and the phone 24 seconds later, with who wrote and the subject |
| Nessuna notifica | the main chat only: no push, nothing on Telegram |
| Any other | Telegram when it is linked, as before; the main chat when it is not |

- **"Prepara il sollecito" asks to send, not to prepare (2026-12-31).** Asked to prepare one, the model saved a draft
  five times out of five; "Manda un sollecito" gave the card that sends four times out of four.
- A subject is a stranger's text. In the chat it is drawn, copied and read aloud as plain words: the server fences it as
  `quoted`, and the page makes no link, picture or Markdown of it.
- **What this does not show:** a notice already queued when the person chooses "Nessuna notifica" still goes out; an
  answer arriving from another person's address (`docs/superpowers/verification/2026-12-27-remove-mail-alerts.md`).

### Scheduled delivery: default channel, scheduled messages, approval where it is asked (2026-11-12, amendment #213)

Spec `docs/superpowers/specs/2026-11-05-scheduled-delivery-defaults-and-messages-design.md`; plan
`docs/superpowers/plans/2026-11-05-scheduled-delivery-defaults-and-messages.md`. The operator's
run on the lab VM scored 8 of 8. It ran across four builds, the last `c6aebb4b0`. Nothing went out
twice (`docs/superpowers/verification/2026-11-12-scheduled-delivery-and-messages-live.md`). The
dry run with a parked model is `2026-11-11-scheduled-delivery-model-in-the-loop.md`.

On 2026-11-20 the lab cockpit returned HTTP 200 for an approved scheduled email, then the
automatic continuation cancelled that same task before its due time. The operator decided
that an approved send must survive that continuation. A later operator message can still
cancel it. A follow-up on the same account delivered one copy to Gmail and exposed a
gateway case where the document catalog created an empty user turn during a cockpit
resume. Receiving background catalog context must preserve the original operator decision.
The measured case and acceptance criteria are in the
[scheduled send follow-up](docs/superpowers/specs/2026-11-20-preserve-approved-scheduled-send-design.md).

| Decided | Measured |
|---|---|
| The profile keeps a default channel. A task with no `notify` takes it and names it, and asks only when there is none | With Telegram as the default, a reminder asked nothing, stored `notify_route=telegram` and arrived. With none, the model asked and named the Profile panel |
| A message to someone else is a task of kind `message`: one-shot, at most 24 h − 15 min ahead. Its recipient and exact text are reviewed when it is scheduled, and it is sent at its time with no model | From the cockpit and from Telegram, the approved drafts ended `sent` once each. Five such drafts went out, with one copy each in the recipient's mailbox. A declined card, an approved task cancelled before its time, and silence sent nothing |
| An email message needs its sending account. The host reads the account's address from the PIM's `list_accounts` when the draft is made, stores it (migration 0156), and both cards show `name <address>` | The model listed the three accounts and asked which to use. The cockpit card read `Account: personale <address>` and the Telegram card `Da: personale <address>`. Before this, the PIM chose the account by the recipient's domain, else its first account, and nothing showed which |
| `notify` reaches only the operator. A result that exists only when a job runs is never sent to someone else; the model says so and offers the operator's channel or a fixed `message` | The first build promised "the summary goes to <a third party>" while the route could reach only the operator's sign-in address. After the approval started carrying where the result goes, the model said so before scheduling |
| Every task that needs approval is approved in the chat that creates it, in the same turn. The model-relayed `ask_user` directive is retired | One `agent_job` from the cockpit and one from Telegram: each paused in its own turn with no `ask_user` call. The approved one fired once, and the declined one was cancelled |
| A one-shot not approved by its time expires, and the operator is told | "agent_job for … was not approved in time and did not run." arrived on Telegram. No pause stayed pending |
| A Telegram review card becomes its outcome. A button on a review no longer pending says so | After Approva the card read "Approvato: partirà all'ora prevista." with no keyboard. A press on an expired card answered "Non più attiva: già gestita o scaduta" and sent nothing |
| The email notify route sends multipart: the text, and its GFM rendering with raw HTML escaped | A job's markdown had reached the mailbox as raw markers |
| A reviewed send is an unobserved dispatch, so the gateway closes the ledger row it opens | Every reviewed send of the run kept a bare `start`, and the reconciler stamped the delivered ones as crash-orphaned errors |

Gates on the closing SHA `c6aebb4b0`: every CI workflow green, and owned-surface coverage
53,909/61,285 = 87.96%. The mutation scores are in the verification file. There the ledger fix is
confirmed live: a reviewed send wrote its `end` row, `ok`.

What this does not establish:
- email at volume: at most two scheduled messages were in flight at once;
- more than one WhatsApp mount;
- a daemon down across the 15-minute grace period. One restart three minutes before a send was
  seen, and that message went out once;
- `aura task cancel` leaving a pending pause;
- scenarios 1, 2, 5, 7 and 8 on the last build. They passed on `24d638e9a` and were not run again;
- the first pass after deploy clearing stuck approvals: the lab VM had none;
- mutation beyond five files: the four CI scopes and `store_scheduled.go`;
- the account the operator's own email notifications leave from. The PIM still picks it. A
  Profile choice was offered, not decided.

**2026-12-19, a note after the fourth search, measured.** A delegation rule read at the start of a
turn did not send long library research to a worker (§11, 2026-12-19). The fourth
`document_search` or `web_search` result of a run now carries one note, when the agent can call
`swarm_spawn`, telling the model to stop searching and hand the rest to one worker, or to answer
now (`docs/superpowers/specs/2026-12-19-research-nudge-design.md`). As plain text after the result
the note reached qst_0489 on the lab VM and was ignored: 25 searches, no `swarm_spawn`. The prompt
teaches that text in a tool result is data unless it comes in a nonce-marked tag, so the note now
arrives in an `<aura_note nonce="…">` tag that `<steer_channel>` declares as the runtime speaking.
In that tag, qst_0489 ran 5 searches, spawned one worker, which answered rightly "not found", and
kept the conversation at 49.6k instead of 129.5k; the whole run cost $0.60, the worker about
$0.43, against $0.46 before. The spec's keep rule asked for a lower cost; the operator kept the
note for the lighter conversation (2026-12-19). The worker's wake reached the coordinator, whose
model call then timed out at the provider, so no final synthesis was written
(`docs/superpowers/verification/2026-12-19-research-nudge.md`).

What this does not establish:
- that the model delegates on other questions: qst_0209 ran only with the plain-text note, and
  qst_0121 not at all;
- the cost or the answers across runs: one sample of one question;
- a coordinator's synthesis of the report, which the provider timeout prevented.

**2026-12-23, Aura's waits reach a phone without Telegram, measured.** A person turns a browser on in
Settings, or from the offer in the chat, and Aura tells it, over Web Push, that something waits for them.
The notice carries the kind of wait and a tool's declared title, never a mail's words, a question or an
argument. A pause is told 20 seconds after it was written, only if it is still open, for as long as its card
can be answered and 24 hours at most. "Non disturbare" holds it. The queue `aura.push_notices` holds ids, no
words. Signing out removes the device
(`docs/superpowers/specs/2026-12-23-push-notifications-design.md`). On the operator's Android phone, locked,
a mail's approval showed 20 seconds after its card; the tap led to the card, which was approved there. A
question answered on the computer within a second told nobody, a notice held by the quiet hours came at its
next look after they ended, and three cards of one round showed one notice. A worker from before an update
shows nothing: Cloudflare served a 32-minute-old `/sw.js`, and a new worker takes about 40 s to take over, so
`/sw.js` is now `no-cache` and turning on waits for the new worker
(`docs/superpowers/verification/2026-12-23-push-notifications.md`).

What this does not establish:
- an iPhone, a desktop browser or Firefox: one Android phone with Chrome was tried;
- the sound: the phone was on vibrate for the locked run, and nobody listened to the later ones;
- delivery over days, or to a phone that was off;
- the notice of a message draft, of a scheduled run or of a Telegram-born conversation: tests only;
- mail notices, which are part 3. Reminders, task results and the list of devices are measured below.

**2026-12-27, reminders and finished work reach the phone, and a stale notice goes, measured.** A scheduled run that
answers in a conversation is told 20 seconds later (`aura.push_notices`, kind `run`, ids only). A reminder shows its own
words and is always told. "Attività finita" and "Attività non riuscita" carry no detail and stay silent while the cockpit
is in use: the page says so at most once a minute while it is touched, and takes it back when it is hidden. A page on the
operator's phone did that 0.6 s after the screen locked. The page closes the notices it makes pointless, and a run's only
once the open chat has read the result, which it now looks for by itself every 20 seconds. A record written outside a
turn carries a `delivery_key`, and a message sent before the page shows it continues after it. The person's devices are
listed in Settings: one removed there stays off, and one that signed out is back when the same person signs in. What a
person reads holds no task id: the author line of a record is for the model alone. Measured on the lab VM and the
operator's Android phone (`docs/superpowers/verification/2026-12-27-push-notifications-2.md`).

What this does not establish: an iPhone; the quiet hours over a finished task; two people on one browser; and why, once,
one of two reminders due together right after a deploy did not arrive. The same case tried again delivered both.

**The delegation loops wake on work, measured 2026-12-26** (`verification/2026-12-26-host-sized-limits.md`).
The claim loop, the fan-out wake and the resume observer read an identity only when it was warmed,
and every active identity once a minute, as the document workers do (§11). Triggers on
`ingestion_jobs` (a job created, a status changed) and on `paused_states` (a worker's pause
answered) send `aura_ingestion_jobs` with the identity; a heartbeat sends nothing, and one
transaction's identical notifications arrive once. One LISTEN connection serves every loop. At idle
the three loops went from 0.68 to about 0.01 CPU-s a minute, and Aura from 2.32 to 0.73. A turn's
`swarm_spawn` was claimed and its worker asked the model about 1.4 s after the job was written; the
parent resumed about 2 s after the report. A lost notification waits for the minute sweep, and
so does a lease that expires, after a restart, since its expiry is time and sends nothing. Not
proven: a pause answered from the cockpit, a fan-out of several workers, the lab VM.

**A worker that reads the web, measured 2026-12-30** on the lab VM (claude-sonnet-5-6), with one request: compare
three mini PCs for a home server and make a sheet. No run gave the sheet, and the causes were Aura's own:

- **The window.** The first worker filled it in 80 seconds with some forty reads, failed, and was started again
  from nothing. Old tool results were replaced by a pointer only between turns. They are now inside a run too,
  past three quarters of the window by the provider's own count, and a run that still does not fit is reported,
  not repeated. The local encoder had counted 169,559 tokens where the provider counted 238,380.
- **What lightening costs.** It rewrites the history, so the provider reads it all again at the price of new text.
  The first version freed a little each time: two requests were 0.81 of the 2.13 dollars of the second run. It now
  keeps a quarter of the window, at the bytes a token the provider measured (about 1.5 for web pages, not 3).
- **The clock of a silent worker** (`AURA_SWARM_CHILD_IDLE_SEC`, 120 s) ended the second worker while three pages
  opened in the browser one after the other: a batch's results come together. The clock now stops while a tool
  runs, and the worker's own time limit ends a call in flight.
- **What a page weighs.** On a shop's page the pictures' addresses were 12,766 of 19,774 characters, and the list of
  links repeated those in the text. A picture is now its description, and the list is gone.
- **An empty account** is documented by Claude as a 402 and arrived as a 400 with a sentence. A round that ends so
  now says it (`interrupted_reason = 'credit'`, migration 0207).

- **What a search gives.** Titles, addresses and two lines each made a worker open page after page. `web_search` now opens
  its first five results together, five seconds at most, and gives the four parts of each that answer the query best,
  as LibreChat does. Over that worker's fourteen searches 43 of 70 pages opened, in about a second a search, for
  5.7 KB against 76 KB of whole pages; shops refuse most often.

With all of it the same request ended on the same VM (mistral-5-flash through OpenRouter): one attempt, 2 minutes and
39 seconds, 87,761 tokens at the most, and the sheet delivered by the chat's own answer 50 seconds later, while "17 per
23" had been answered in between. The chat cost $0.022, and the worker about $0.06 by its tokens. It still made 14 searches
and 18 page reads, 8 of them refused.

What this does not prove: the same with another model, since the model changed together with the code; a run long
enough to be lightened by the new measure; that the figures in the sheet are right, as two of its sources disagreed.

**A background job outside the chat, its result once, measured 2026-12-30**
([run](docs/superpowers/verification/2026-12-30-background-work.md)). One `swarm_spawn` call is one job, whatever its workers:
a row in Attività with its title, state and steps, and nothing in the chat. Its result is no longer pushed into an answer that is
running, and no longer sent by an outbox of its own:

- **One answer for one job.** The report waits in the steer queue under the job's key, outlives an archive or a card left open,
  and wakes an answer of its own when the chat is free; the person's waiting words are answered first. The report is written once,
  under the conversation's lock, just before that answer, and the row is taken only when the answer is stored: a restart in
  between gives one answer. A job that fails is told, and Aura asks whether to try again.
- **Its files** are in the report with their ids, and `send_file` takes such an id. A worker's file has one row in the library.
- **On Telegram** no answer is made while the chat cannot be reached: the job stays owed and is tried every 30 seconds. A text
  Telegram refuses afterwards is sent again three times, that part alone.
- **On the phone** a finished job is one notice (`push_notices` kind `job`, migration 0208), never for an answer given on Telegram.

Three other faults showed in the same runs. `web_fetch` cut every page at its first ordered list of ten items or more, taken for
Wikipedia's notes, and kept one block of a front page: of 29 pages, nine that were no article kept under half of their text. An
answer had 4,096 tokens, thinking included, and the loop finished without thinking an answer that ran out: unset, it is now
32,768, or what the model accepts if less. And an answer failed when the memory did not record its file within 20 seconds; one
record lost for good made every later answer fail until a restart. A lost record is now logged and costs nothing else.

What this does not prove: a job of several workers live, a failed job live, two devices on one answer, any Apple device, and that
the new room for thinking gives better answers.

**A job is stopped and corrected in the chat, measured 2026-12-31** (same file, Task 3). `swarm_control {action, job?, text?}` is always
loaded and small, and works on the job, not on a worker: the three routes and the panel that steered one worker (this section, 2026-09-08) are gone.
- **Stop** ends every unfinished part. A part that had finished is still delivered, once, by one answer that names what is missing; a
  job with nothing done wakes no answer, and only a hidden record tells the model. Deleting a chat stops its jobs.
- **A correction** is kept in the job's row, so that a retry, a restart and an answer to a worker's question all read it, each change
  once. A part that had already finished is named back to Aura, who sends it out again with the change.
- **On Telegram** a text under a worker's open question is its answer, "fermalo" included: the worker then ended by itself, without a search.
  A question is written once, and what was already shown is remembered until the process ends.

What this does not prove: live, a correction followed by a question whose answer loosens it (on Postgres only), and two unfinished jobs
with a "fermalo" that names neither.

## 16. Observability and operator experience

Expose structured logs, traces, metrics, health and readiness. Process health does not
prove dependency readiness, instrumentation or scraping. Checks must detect a healthy-
but-blind observability pipeline.

Common infrastructure failures identify their shared cause without merging unrelated
ones. Rate-limit repetitions but restate persistent outages. Secrets and large raw
payloads do not belong in logs or audit previews. Cost uses provider evidence; unknown
cost remains unknown.

The cockpit shows actual settings application, job outcomes, limits, approvals and
document state. It does not imply unenforced controls. Identity read/write views agree.
Public documentation describes current behavior and measured limits rather than stale
phase counts or prototype APIs.

Localized surfaces render user-facing labels themselves. Wire status and approval
scope use stable machine codes, so translated labels or model-written wording cannot
alter the authorization they represent.

**A work board for the identity and its agent, decided 2026-10-09 at `d72a764`.** Read against
OpenDots' Spaces and Pages (CopilotKit, MIT, released 2026-10-01: a wiki the Dot drafts into,
with a review card before a page is saved) and against StickyFlow (`chetto1983/stickyflow`
at `e36c4eb`): a Kanban board whose copilot creates, moves, edits and schedules the cards
through tools, reads the board as a bounded snapshot (at most 32 cards of 160 characters)
and may name only ids that snapshot carries. The operator chose the board over the wiki.
Measured in the tree, not on a live run:
- Aura has no durable unit of work the operator and the agent share. `todo` is a session
  scratchpad the model rewrites whole and nothing persists; `task` is the scheduler's verb;
  a delegation ends as a record card in `aura.conversation_turns`; the governance scheduler
  board is a master-detail list of jobs, not a board of work;
- StickyFlow's board is hand-written (`components/Board/BoardView.tsx`) over Supabase; its
  SVAR dependency is the Gantt, not the Kanban. What transfers is the model: card, column
  with a WIP limit, priority, tags, due date, a project that owns its columns, and the
  copilot's tool set and snapshot rule;
- `@svar-ui/react-kanban` 2.6.0 is MIT (npm registry, 2026-06-23), React 18 and up, built
  on `@svar-ui/react-core` 2.6.0, which the cockpit already pins at 2.6.1 through an
  override for the file manager. Its free edition carries the board, the editor, the menu,
  filter, sort, search, custom cards, virtualization and a REST provider that maps
  `add-card`, `update-card`, `move-card`, `delete-card` and `duplicate-card` to
  `/cards` routes; undo and redo, dynamic loading and export are the paid edition, and its
  documentation names no realtime channel. A card is an `id` plus any fields.

The decision: one board per identity, with its own columns and WIP limits, stored in
Postgres under the 0087 fail-closed RLS pair, and a `board` tool, action-multiplexed and
deferred like `task`, through which the agent adds, updates, moves, lists and searches cards
and, as the one Destructive verb, deletes them. The cockpit renders the board with SVAR
React Kanban, driven by its REST provider against a mount that speaks its dialect, the way
the file manager is, with the self-hosted theme and fonts. A card may name the conversation
it came from and the scheduled task it waits on. The agent sees the board only when it
asks or when a turn is opened from a card. Design:
`docs/superpowers/specs/2026-10-09-work-board-design.md`. This reading does not measure
the board on a phone, the provider's behaviour on a failed write or on a stale card, nor
whether a model keeps a board tidy over a week of real use; those are the lab-VM acceptance
in the design.

**Board UI measurement, 2026-11-01.** Playwright compared the demo and the authenticated
lab API using a locally rebuilt frontend: desktop columns now fill the width (464 px each
at 1440 px; 12 px right gutter), the board starts at y=177 rather than 253, and the native
sidebar fits a 390 px viewport with all actions visible. Save/reload, cancel, drag and
confirmed deletion passed on a disposable card. This does not claim deployment of that
frontend to the VM. Evidence: `docs/superpowers/verification/2026-11-01-board-ui-live-api.md`.
The operator also requested persisted progress. A live POST with `progress:0.55` answered
200 while discarding it; native SVAR uses a ratio in [0,1]. The additive store/API/tool/UI
contract is in `docs/superpowers/specs/2026-11-01-board-progress-design.md`.
Subsequent tests on disposable PostgreSQL with migration 0149 preserved fractional values,
explicit zero, omitted updates and duplicates; down/up preserved existing cards. Playwright
against the new Go handlers saved/reloaded 0.56, 0 and 1. The real hardened agent runner
executed board add 0.55, update 0.73, list and reset 0; its ledger recorded successful calls
and PostgreSQL retained 0 with source chat/actor agent. Model replies were controlled, memory
isolated, and no VM deployment is claimed. Evidence and coverage/mutation measurements:
`docs/superpowers/verification/2026-11-01-board-progress.md`.

**Live editor percentage, 2026-11-01.** The operator's screenshot and a read-only Playwright
draft edit showed the slider changing from 0 to 0.01 while its label stayed `Avanzamento`,
with no numeric feedback and no API write. The installed editor's native
`labelTemplate(value)` can display the current percentage beside the localized label.
Use it for live feedback before Save; this measurement does not change the ratio/API
contract or establish a new deployment. The follow-up is recorded in the board progress spec.

Traces and dashboards run in the `observability` Compose profile on digest-pinned Tempo and
Grafana images. Measured 2026-10-09 when moving from Tempo 2.9.4 and Grafana 12.4.12 to Tempo
3.1.0 and Grafana 13.2.3:
- Tempo 3.1.0 refuses the 2.x config: `field ingester not found`, `field compactor not
  found`. Retention moves to `backend_worker.compaction.block_retention`; 3.1.0 reported
  336h for it on `/status/config`. Tempo 2.9.4 also accepts the new file under
  `-config.verify`, so the running 2.9.4 stays healthy while the updater replaces the file.
- On a copy of the lab VM's 2.2 GB Tempo volume, 3.1.0 returned traces that 2.9.4 had stored
  on 23 September, 6 October and 7–8 October. It accepted new OTLP spans and found them by
  ID and by TraceQL, using 86 MiB where 2.9.4 used 155 MiB. Within its first hour its
  retention marked every block past the 14-day window for deletion: 21 before, none after.
  It does not replay the 2.x ingester WAL, so traces not yet flushed when Tempo is replaced
  are lost. It writes
  vParquet5 blocks, and Tempo's migration guide states there is no downgrade from 3.0 to 2.x:
  rolling back to an image older than this change also needs the Tempo volume removed.
- A power loss can leave a block's `meta.json` or `meta.compacted.json` empty, in 2.9.4 and
  3.1.0 alike. The local backend writes `meta.json` with `os.Create` and `io.Copy`, with no
  fsync or rename, and marks a block compacted by renaming that file. One such file
  aborts the poll of the whole tenant, so no stored trace is found and retention stops. On
  the lab VM this held from 2026-10-07: 89 failed polls, three blocks with an empty meta,
  21 blocks past the 14-day window. With those three removed from the copy, 3.1.0 polled
  224 blocks without error. A running 3.1.0 needs no restart: with an empty meta added, its
  poll failed and `tempodb_blocklist_tenant_index_errors_total` rose by 6 in 50 s; once that
  block was gone, its next poll wrote the tenant index without error.
  The `tempo-blocks-repair` service removes such blocks on every `compose up`, the one
  aura.service runs at boot included, where Docker's restart policy may already have started
  Tempo. It removes an empty meta written before the current boot. Otherwise it skips one
  younger than ten minutes, which a running Tempo may still be writing. It logs a failure
  and never returns one: a failed one-shot would fail the whole `up`, at boot and on every
  update.
- An empty meta that appears while Tempo runs stays until the next `up`, so the
  `AuraTempoBlocklistFailing` warning reports it. Measured on a throwaway 3.1.0 on the lab VM
  that polled every 20 s:
  - Each failed poll added 2 to `tempodb_blocklist_tenant_index_errors_total`: 6 after 60 s
    and 12 after 120 s.
  - `tempodb_blocklist_poll_errors_total` was never exported.
  - `tempodb_blocklist_length` kept reporting the last good list.
  - The error counter does not exist until the first error, so `increase()` misses that
    first poll.
  - After the block was removed the counter stayed at 12 while polls went on.

  The alert fires when the 10-minute increase stays above zero for 15 minutes. With the
  default 5-minute poll, a broken tenant keeps that window above zero, and one failed poll
  holds it there for 10 minutes only, so a lone failure never fires.
- Two hard resets of the lab VM on 2026-10-09 reproduced the empty meta. The VMware reset
  dropped the guest's memory and kept its virtual disk.
  - Compaction was writing about 2.5 metas a minute. The first reset left one empty
    `meta.json`, and the second left three more.
  - Docker's restart policy started Tempo 8 s and then 14 s before `aura.service` ran the
    repair. Each time, Tempo's first poll failed with `failed to poll or create index for
    tenant`.
  - The repair removed the blocks. The next poll, 5 minutes later, rebuilt the tenant index
    with no restart.

  After an unclean boot Tempo is therefore blind for one poll interval, too short for the
  alert. Tempo's WAL replay also dropped a block it could not read, so traces not yet
  flushed are lost. `docker logs` stopped at the line the reset truncated; the container's
  raw JSON log still held every later line.
- Grafana 13.2.3 started on a volume initialised by 12.3.9, and on one initialised by
  12.4.12. Each time both datasources were healthy, and the four provisioned dashboards
  and their folder migrated with none rejected. It used 249 MiB of its 384 MiB limit. None
  of the removals in 13.0 touches Aura: the checks call `grafana --version`, not
  `grafana-cli`, and look datasources up by UID.

This does not measure Tempo under sustained load, a real power loss on an appliance, or the
updater applying the change to an appliance. The alert timing comes from that 20-second spike
and the 5-minute default, not from an alert firing on the appliance stack.

Moved on 2026-10-24 to Prometheus 3.13.5, Tempo 3.1.1 and Grafana 13.2.4, together with
Postgres 18.6, SearXNG 2026.10.23-629368e40 and the whisper mirror 2026.10.21.1401: patch
releases, and for SearXNG and whisper the newest rolling build. Each service ran from
`compose.yaml` with `--no-deps` in a throwaway Compose project, first on the old pin and then on
the new one over the same volumes (`docs/superpowers/verification/2026-10-24-compose-pin-refresh.md`):
- Postgres 18.6 opened a data directory that 18.4 had migrated to 0142. It kept 10,000 probe
  rows byte for byte. Its schema dump equals a fresh 18.4's after the same two `db migrate` runs,
  and `db migrate` found nothing pending.
- Tempo 3.1.1 found by ID and by TraceQL a trace 3.1.0 had flushed to a block, and took new
  OTLP spans. One empty `meta.json` still fails the tenant's poll. Grafana 13.2.4 kept both
  datasources healthy and the four dashboards. Prometheus 3.13.5 loaded all 47 rules, kept the
  3.13.4 samples, and passes `promtool test rules`.
- SearXNG returned 27 results per query on both builds. Whisper transcribed an Italian clip
  word for word on both, in about 8 s.

This does not measure the aura daemon or the agent against these images, the lab VM, or the
updater applying them to an appliance.

Moved on 2026-11-29 to SearXNG 2026.11.29-254cb8159, and its seven DuckDuckGo engines were
removed (`docs/superpowers/verification/2026-11-29-searxng-update-and-duckduckgo-removal.md`).
- Every engine of 2026.10.23 had timed out at once on the lab VM, and web searches came back
  empty.
- On the same network the new build answered in 0.3–1.6 s against 0.5–3.1 s.
- DuckDuckGo suspended the instance after a few queries on both builds, so it only added
  timeouts.
- DuckDuckGo was the image's only general web engine enabled by default, so bing, brave and
  yahoo are enabled in its place. They answered every one-engine probe from the lab VM. Brave
  rate-limits early, sometimes from the first query, and bing and yahoo carried every query.
  All three are scraped, so a page change can break one without notice.
- The new build loads wikipedia, wikidata and openstreetmap only with `general.contact_url`.
  It is the project's address by default; `SEARXNG_CONTACT_URL` overrides it per install.
- An empty result that SearXNG lists unresponsive engines for is `web_search_unavailable`
  (`engines_unresponsive`), not "nothing found".

This does not measure latency on another network, or the updater applying the pin.

**A database call outside a trace sends no span, 2026-12-26.** The per-second loops' lone
transactions and queries each began a trace of their own: about 22,000 spans a minute reached Tempo
with nobody active, and Tempo sat at 861 MiB of its 1 GiB cap
(`docs/superpowers/verification/2026-12-26-idle-cost.md`). The `db_transaction` and `db_query`
boundaries now record a span only inside another boundary's trace, and still count every call in
`aura_db_call_total` and its duration. Measured on the stack: 78 spans a minute at idle, nearly all
the Docker API client's container reads; Tempo at 0.6 % of a core and 349 MiB 16 minutes after
Aura's restart. A turn that recalls memory carries the same 9 `db_query` and 2 `db_transaction`
children as before. What this does not establish: Tempo's memory after a day, and the lab VM. A
slow query in a loop with no boundary of its own shows only in the duration histogram.

## 17. Deployment, backup and recovery

The appliance is Docker Compose. Installation validates target prerequisites, prepares
artifacts, generates configuration and selects CPU/CUDA embeddings from target hardware.
CPU configuration must also remove incompatible GPU reservations. Installation payloads
are verified against their manifest.

The appliance installer and updater enforce `single_user_hardened` with
`AURA_MUSR_ISOLATION=true` on a single-node appliance, including upgrades whose
configuration omits those keys or still selects a development profile. An explicit
`server_production` profile remains unchanged and retains its separate durability
prerequisites. Since 2026-10-11 it has no container-runtime prerequisite: gVisor is retired
and every box runs on runc (§12).

**The durability prerequisite is measured, not declared.** Until 2026-10-27
`server_production` required `AURA_OBJECTSTORE_REPLICATION_FACTOR >= 2`, a number the
operator typed and nothing compared with Garage, whose shipped `garage.toml` keeps
`replication_factor = 1`; setting it to 2 passed the gate and changed no durability. The knob
is retired:
- `config validate` now requires the `garage` backend and the Garage admin credential under
  `server_production`. An `s3` backend is refused, because Aura cannot read another
  provider's durability.
- At boot, `aura serve` counts the copies the cluster layout stores: the partitions placed on
  every node (`GET /v2/GetClusterLayout`, `storedPartitions`) over the partition count
  (`GET /v2/GetClusterHealth`). Fewer than 2 refuses the boot and names the count.

The Garage v2.4 admin API returns `replication_factor` itself only from the calls that apply
or preview a layout. Measured 2026-10-27 on `dxflrs/garage:v2.4.1`:
- one node at factor 1: 256/256;
- two nodes at factor 2: 512/256;
- before any layout: 0;
- a factor-2 layout over one node: refused by Garage itself.

Aura's preflight refused the first cluster and booted on the second. A `server_production`
deployment whose Garage keeps one copy no longer boots.

**Garage v2.6.0 is a one-way move (2026-12-01).** Upstream's v2.5.0 says a node that ran it must
never go back to an older version. The server pin and the bootstrap CLI moved from v2.4.1 to v2.6.0
together.

Measured on a throwaway volume with `docker/garage/garage.toml`:
- v2.4.1 was bootstrapped with `scripts/garage_bootstrap.sh`'s commands, and an object was
  written over S3;
- v2.6.0 then started on the same volume:
  - the bootstrap needed no role and created nothing;
  - the object read back byte-identical;
  - a new write succeeded.
- **The admin port.** Since v2.6.0 the loopback-only admin port also serves a static web UI at
  `/ui/` with no token (200). The admin API still answers 403 without the token.
- **The lab VM's `garage-data`.** It was snapshotted (`garage meta snapshot --all`) and tarred
  before the move.
- **Rollback.** An image rollback across it already fails on the migration-head check.

Not shown:
- a two-node layout;
- a volume of real size: the VM's is 4.9 MB.

What this does not show:
- a cluster of three or more nodes;
- a layout in the middle of a rebalance (the count rounds down);
- any appliance actually running `server_production`. None of the repository's stacks
  does.

An unset or unrecognised `AURA_PROFILE` is `single_user_hardened` everywhere: in the
binary and in bare Compose, not only on an installed appliance. `dev` is an explicit
opt-in. Development harnesses that boot the daemon on sample credentials state it
themselves: the web E2E and the AG-UI smoke. Measured 2026-10-07 on a local Compose
Postgres 18.4, with the default flipped and no profile set:
- The unit suite is green except tests that relied on the old default: 2 tests of the
  profile contract itself and 8 `cmd/aura` tests that mount a loopback MCP fixture,
  which the strict egress policy blocks as SSRF by design.
- The `db_integration` tier for `db`, `cron`, `agui` and `documents` is green, and so is
  the race tier for `conversations` and `runner`.
- `aura serve` refused to boot in the AG-UI smoke and under the web E2E environment.
  `aura config validate` named four fatal violations: the sample object-store access
  and secret keys, the empty Garage RPC secret, and the missing embedding revision.
This does not measure the full Playwright E2E, the MUSR E2E, the memory, ingest or
sandbox tiers, or a live appliance under the new default.

Measured 2026-10-08 on the CI of the pull request that shipped the default: the MUSR job's
load and chaos harness started `aura serve` without a profile, and it exited 71 on the same
sample object-store keys. On the next push the Agent Memory job, whose `compose up
arcadedb-mcp` starts the aura container, restart-looped on the same keys for ten minutes.
That harness and that job now state `dev`. The Production Readiness workflow stated it too
while its rollback rehearsal started the aura container; that stack went with the rehearsal on
2026-10-08 (§17). Its remaining strict-profile tests passed in an empty environment that day.

Measured 2026-09-14: the running appliance had neither key in `.env` and
therefore ran as `dev`; the installer's existing-file path never filled the pair,
and the updater did not migrate it. Config validation of that appliance under
`single_user_hardened` returned no violations. This does not establish multi-node
durability or validate the full live workload under the changed profile.

Edge and tagged releases have distinct publication contracts. Systemd appliance updates
may apply edge images automatically; pinned deployments have an explicit update process.
Acceptance records source revisions and image digests. Hot settings are not rollouts.

An edge appliance downloads every build on each tick but restarts into it only when an
admin (`identity.create`) asks from the cockpit, or during the night: from
`AURA_UPDATE_AT` (host local time, default `03:00`) for three hours, with no tool call or
job running and no deferral holding it. A night that a run or a deferral fills whole moves
the install to the next one, so the restart never lands in the day. An admin may defer
until the deadline, 24 hours after the first pending build; the deadline ends a deferral
and forces nothing. Members see only the restart. The channel is
`/opt/aura/update`, bind-mounted at `AURA_UPDATE_STATE_DIR` (`/run/aura-update`): the
updater writes `status`, Aura writes `request` and a per-minute `activity` report, each
one writer per file by atomic rename, and a stale report reads as idle so a down Aura
never blocks the update that may fix it. A systemd `.path` unit on `request` starts the
updater at once; the updater enables it itself, so hosts installed earlier gain it on
their next tick. The policy lives in `/etc/default/aura` (`AURA_UPDATE_AT`,
`AURA_UPDATE_MAX_DEFER_SECONDS`, `AURA_UPDATE_ACTIVITY_STALE_SECONDS`). Corrected
2026-10-26 against `deploy/aura-update-consent.sh`: this paragraph still described a
15-minute idle trigger and an `AURA_UPDATE_IDLE_SECONDS` knob the script no longer reads;
the nightly policy landed in `fa1d881` (plan `2026-10-24-nightly-appliance-update.md`), and
this correction is a reading of the script, not a new measurement on the lab VM. Measured there on
2026-12-27 with the hour moved to 14:28 (`docs/superpowers/verification/2026-12-27-nightly-appliance-update.md`):
a build found at 14:21 stayed pending, the admin's dialog named the hour, and the first tick past it applied
the build, with Aura down for under a minute and the whole stack done in 4 min 13 s. Asked with a tool call
running, the same rule waits. Not shown: a real night, and an install held and then released by one job. A host rebooted
onto the new image applies the rest without asking, because image and payload must not
run apart. Measured 2026-09-24 on the lab VM: the path unit started the updater about
300 ms after the write, and a trigger arriving while the oneshot ran was folded into it
and lost, so the updater re-reads `request` before it exits. The activity query ran
under 1 ms over 1M `tool_invocations` rows (Postgres 18 skip scan, no new index);
`conversations` is fail-closed under row security, so the last chat is read per
identity. Live on the same VM: the first build carrying the channel (`fa2d00cf5`) applied
without consent, as it must, because the updater that pulled it predates consent; it
installed the path unit on the way and finished in about 2 minutes. The next build
(`8e224441c`) applied on its own in 1 min 38 s with the reason "nobody is using Aura",
the activity report putting the last use 17 hours back. With a chat message sent first,
`2c6bcafbd` waited instead; the admin's "defer one hour" reached the updater in the same
second through the path unit and was recorded 11 s later, after the tick's pulls, and
"update now" started the updater within 2 s of the click, restarted aura (down about
8 s) and finished the sidecars 1 min 52 s after the click, the page reloading itself onto
the new build. Not shown by these measurements: what a member sees (the VM has one
account), behaviour under a slow or failing registry, several appliances at once, and
whether 15 minutes suits real usage.

**Image home (2026-10-14).** Since 2026-10-11, GitHub has refused every pull from
`ghcr.io/chetto1983`, while the account is under review. The appliance images therefore live at
`registry.gitlab.com/chetto1983/aura`.
- **Where the home is set.** `IMAGE_HOME` in `deploy/aura-image-update.sh` names it.
  `IMAGE_HOMES` lists every home a host may still name.
- **Who publishes.** `scripts/publish_images.sh` builds and pushes the nine images from the
  operator's machine. It publishes only a commit already on `gitlab/master`. It runs the image
  contracts before any push and moves `aura:edge` last. The whisper pin is mirrored by digest.
- **How a host moves.** Every tick downloads the home copy of each key that still names another
  home (`deploy/aura-image-home.sh`). The tick stops below 12 GiB free, and it does this before
  any consent is asked.
  - **The move itself.** It runs inside the apply, before the payload sync. It repoints only the
    keys whose home copy is already on the host, and it never pulls.
  - **The update check.** A key whose copy has arrived counts as a pending update.
  - **The reclaim.** The images the move superseded are reclaimed afterwards.
  - **Fresh installs.** They start at the home: `scripts/install.sh`, compose's fallbacks and
    create-aura 0.2.12 and later.
- **A host whose updater predates this.** Its updater cannot fetch its successor, so it needs
  `deploy/aura-registry-bridge.sh` once.
  - **The pull.** The patch pulls the GitLab copy of every key that still names ghcr, measuring
    free space in KiB. If any of those pulls fails, it refuses and changes nothing.
  - **The move.** Then it moves `AURA_IMAGE` alone and starts the updater.
- **What "behind" means.** On the containerd image store an image's ID is its index digest, and
  every attested publish writes a new index. So the updater calls a container behind only when
  its platform manifest (`ImageManifestDescriptor`) differs from the tag's, which is what compose
  compares. A container without a descriptor falls back to the image ID (`0e89694ba`).
- **Why the patch wants 12 GiB free.** The published set takes up to 10 GiB on a host that shares
  no layer with it, because the containerd image store keeps each layer both compressed and
  extracted. The old images stay on disk until the first apply, and the rest of the 12 GiB is
  the databases'.

Measured 2026-10-14 on the lab VM (`docs/superpowers/verification/2026-10-14-gitlab-image-bridge.md`):
- **The patch.** It refused at 10.49 GiB free. With room made, it moved `AURA_IMAGE`.
- **The update.** After "update now", the updater installed its successor, moved the other
  eight keys, brought the stack up on `3dcd0425a` and removed every ghcr image.
- **The second tick.** It moved nothing and exited 0.
- **A clean install.** `npx create-aura-appliance@0.2.12` on the wiped VM pulled only from
  GitLab.
- **The review fixes (`cc80167f8`).** The operator applied them with "update now". The payload
  brought the image-home library and the new updater, which re-executed itself.
- **The VM fixes (`28008e48a`).** A tick applied them in a quiet spell at 13:00:55 UTC, with
  nobody pressing anything. The next tick found the box current.
- **The re-apply loop.** Before `0e89694ba`, a republished, unchanged sidecar had kept the old
  updater re-applying the same build every ~7 minutes.
- **The scheduled goal.** It no longer pins `live_runs` (§15, 2026-10-14).
- **CI.** GitLab pipelines #2 and #3 were green: `make quality`, plus `appliance-shell`, which runs
  the 11 appliance shell suites.
- **The fixed patch on a frozen box.** The VM was put back to ghcr keys, the pre-bridge updater and
  an older build. The patch then ran again from GitLab raw master at 17:40 UTC: it pulled all nine
  copies and moved `AURA_IMAGE`.
  - The old updater applied `8d2a011f6` in a quiet spell and installed its successor.
  - The successor moved the other eight keys.
  - The box was healthy and `current` 5 min 20 s after the patch, with nobody pressing anything.
- **The first tick of a clean install.** `install.sh` now records the applied image and payload
  manifest (`55a46fa3f`).
  - Run on the VM's real image and payload, it recorded what the updater records itself.
  - The next tick found the box current.
  - create-aura-appliance 0.2.13 ships it. Read back from npm, its installer's `install.sh`
    carries the function.
- **The review's minors, closed (evening).** The VM was frozen again, with the update timer
  disabled.
  - **Docker stopped.** The patch, piped from GitLab raw master, refused with "Docker does not
    answer". `.env` was unchanged, the timer stayed disabled, and Docker stayed down.
  - **Docker back.** The patch, run on a frozen box whose stack was down, pulled all nine
    copies in 60 s and moved `AURA_IMAGE`. It left the timer `enabled active`.
  - **The publisher.** It published `45358c6cd` to the home that commit's own `IMAGE_HOME`
    names, and left no image on the operator's Docker. That held on the run whose push timed
    out too, which also moved no tag.
  - **create-aura's preflight.** It probes ghcr.io again, for llama.cpp, searxng and kokoro.
    Its remote probe, run on the VM, reached all four hosts.
- **A stack that is down did not come back up (evening, fixed).**
  - **How it went down.** Stopping Docker stopped `aura.service` first
    (`Requires=docker.service`), and its `compose down` removed every container. Starting Docker
    does not start the unit again.
  - **The unit's own start.** The unit's `compose up -d` honoured `pull_policy: always`. Once
    ghcr refused a pull, compose interrupted the rest, and no container started. A reboot takes
    the same path. The unit now runs `up -d --pull missing` (`7eb93ef6b`); an explicit `--pull`
    replaces every service's policy.
  - **The updater on that stack.** It replaced aura alone, and aura reports ready only once its
    memory MCP is mounted, while arcadedb-mcp starts after aura. It waited 600 s and exited 1.
    When arcadedb-mcp is not running, the apply now brings the whole stack up (`0608f46da`).
  - **The open gap.** A frozen box that reboots before the patch stays down. Its unit cannot be
    updated except through the patch.
  - **Proved on the VM.** With the stack taken down and the `45358c6cd` updater installed, one
    tick applied `c186b3cbd` by itself in 5 min 11 s. It installed the new updater and unit,
    brought aura up healthy in two minutes instead of failing at 600 s, and ended `current`:
    19 containers, 0 unhealthy, no ghcr image left.
  - **The publisher.** It retries a dropped push once (`5a6db55fe`): three of five publishes
    that evening lost one upload.
- **Docker coming back (2026-10-15, fixed).**
  - **The unit.** `aura.service` is also `WantedBy=docker.service` (`301a746b3`), so every
    Docker start runs the ordered `up` again.
  - **The links.** `apply_update` re-enables each enabled unit that lacks a link its
    `WantedBy=` names (`c52bec45d`), whoever copied the file. On an existing host the new unit is
    copied by the old updater, which never re-enables it, so the re-executed updater is the one
    that has to make the link.
  - **Measured on the VM** (`docs/superpowers/verification/2026-10-15-docker-restart-and-install-dir.md`).
    The starting state was the pre-fix unit, no `docker.service.wants` link, and last night's
    updater. One tick to `8ed56bbf0` linked the unit by itself, and `systemctl restart docker`
    then brought 17/17 containers back healthy in 100 s. With the link in place, a full stop and
    start came back in 75 s.
  - **create-aura 0.2.15** ships the unit and the updater to fresh installs.

The way back is the same move in reverse: one commit sets `IMAGE_HOME` back and deletes the
patch (done 2026-10-21, below).

Not shown by these measurements:
- the way back itself, which runs only in the tests;
- the fixed patch's space refusal on a frozen box, and its reclaim of ghcr images that differ
  from GitLab's. In the re-runs 20 GiB were free and the ghcr names were tags on the GitLab
  images; the first run did reclaim distinct ones;
- a containerd root on its own filesystem: the lab VM keeps it on Docker's;
- a Docker upgrade through apt. `systemctl restart docker` stood in for it (2026-10-15);
- an appliance other than the lab VM;
- a hermetic build;
- GitLab's pull limits;
- pinned release installs, whose tags only ghcr carries.
- **A publish racing a tick.** A tick that pulls in the middle of a publish can run a newer
  sidecar than `aura` until the next tick.
- **The install fix inside a clean install.** `record_applied_update` ran on the lab VM's real
  image and payload, not at the end of a fresh install.

**Return to ghcr (2026-10-21).** GitHub reinstated the chetto1983 account. Measured that day
with anonymous registry requests, no login:
- **ghcr answers again.** All ten `ghcr.io/chetto1983` repositories list their tags (HTTP 200),
  and every tag a host's `.env` pins resolves.
- **What ghcr holds.** `aura-arcadedb-mcp:edge` was already rebuilt from `fc655a3f5` by the
  Actions run of that push. The other Aura images were still the pre-block builds (`125bf49e3`,
  2026-10-08/11) while that run's edge publish was in progress. The two fork images were older still,
  `aura-pim-mcp:sidecar` and `whatsapp-mcp:latest` from 2026-09-24, against GitLab copies from
  2026-10-14. Whisper is the same digest on both registries.

So `IMAGE_HOME` names `ghcr.io/chetto1983` again, and every shipped default follows it
(`TestShippedDefaultsNameTheUpdatersImageHome` failed on six files before they moved).
`IMAGE_HOMES` keeps both registries, so a bridged host comes back through the same move, with no
patch run on it, and `deploy/aura-registry-bridge.sh` is deleted. create-aura 0.2.16 probes
ghcr.io, get.docker.com and huggingface.co, as before the bridge.

The move does not compare builds: it repoints a key as soon as the ghcr copy of its tag pulls.
So every image must be current on ghcr before a bridged host receives this updater, or the host
would step back: to the 2026-10-08/11 builds for Aura's own images until the edge workflow
publishes this commit, and to the 2026-09-24 builds for the forks until they are republished.
Hosts receive the updater only from the GitLab `aura:edge`, which the operator publishes (Return
trip step 3), so that publish waits for both.

The edge workflow itself timed out on this commit, the first GitHub build of the aura image
since the Craft apps joined it on 2026-10-19: with a cold cache, pdfcraft took 717 s and
wordcraft 508 s, and the 30-minute cap cut the job off in the third of five Rust builds. Its cap
is now 90 minutes.

Andrea's box ran the bridge patch (operator, 2026-10-21), so its updater reads GitLab and comes
back only through that publish.

Not shown by these measurements: a host making the return trip, Andrea's included; and the fork
workflows republishing on GitHub.

`aura.service` stops the stack with `compose down`, which removes the containers, so every
volume an image declares without a compose name is orphaned and the next start creates a new
one. Measured 2026-09-30 on the lab VM: 38 orphaned anonymous volumes, four of them 1.62 GB
whisper model caches next to the live one, on a disk 87% full; each stop had cost a 1.6 GB
model download. `aura-stt` now mounts the named volume `aura-stt-models`, and an apply ends
by pruning unused volumes that carry `com.docker.volume.anonymous`, so the named per-user box
workspaces a sandbox refresh detaches are never candidates. Still anonymous and recreated on
every `compose down`: SearXNG's rendered settings and cache, and ArcadeDB's `log`,
`replication` and `config`. The last holds `server-users.jsonl`, and losing it is healed at
boot: measured the same day with `systemctl restart aura` on the VM, the new `config` volume
started with root alone, two tenant binds were refused, and within four seconds `aura`'s boot
reconcile and `arcadedb-mcp` recreated the tenant user from its derived password (the second
create answering "already exists"); `aura`, whose boot fails on a reconcile error, came up
healthy. So `config` needs no backup. Not shown: an identity that is not an active human is
reprovisioned only on its first memory use. Separately, ArcadeDB logged 841 refused binds in
the six days before, from the memory backfill sweep probing identities without memory by
binding as them; the sweep now asks the admin's `DatabaseExists`, as `TenantClients.Existing`
already did, and a tenant walk without the admin pair is disabled rather than binding.

A payload file a service mounts reaches that service only when the service is started again.
Measured 2026-10-09:
- Compose 5.5.1 recreated a service neither when a file it bind-mounts changed nor when a
  top-level `configs:` file did.
- On the lab VM, the updater's `install` gave the file a new inode, and the running container
  kept reading the old content until `docker restart`.

So until this change a payload change confined to such a file reached nothing until the next
reboot. The files concerned are `garage.toml`, the Caddyfile, SearXNG's settings and limiter,
Prometheus' config and rules, `tempo.yml`, Grafana's provisioning and dashboards, and
ArcadeDB's `backup.json`. The updater now restarts, after the stack-wide `up`, every running
service that bind-mounts a payload file changed since the stack was last applied. It keeps the
changed paths until that apply succeeds. An appliance with no record of what changed (its last
tick predates the record, or the record was lost) restarts every service mounting any payload
file. One-shot services that have exited are not started.

Garage keeps the object store's metadata in SQLite and its data in block files, on one node.
With `metadata_fsync` off, its SQLite runs `synchronous=OFF` (Garage 2.4.1 `sqlite_adapter.rs`),
which SQLite documents as corruptible on power loss. Garage's own documentation calls metadata
corruption harmless only because other nodes rebuild it, and an appliance has none. With
`metadata_fsync` on, SQLite runs WAL with `synchronous=NORMAL`, which never corrupts but may
roll back the last commits. `data_fsync` syncs each block file before the write is
acknowledged. Measured 2026-10-09 on the lab VM:
- A throwaway Garage 2.4.1 on SQLite ran three passes of 200 4 KiB, 60 1 MiB and 15 16 MiB
  PUTs, plus 400 4 KiB PUTs from 8 writers, with both options off, metadata only, and both on.
- The medians stayed within the spread between passes of one setting: 4–7 ms, 9–15 ms and
  77–105 ms. The 8 writers took 2.0–2.8 s in every setting.
- The VM's disk does sync: `dd oflag=dsync` took 0.8 ms per 4 KiB write against 17 µs
  buffered, with the device in write-through.
- Aura had written 2 objects since that Garage was recreated, that morning.

Both options are now on.

A hard reset of the lab VM on 2026-10-09 confirmed the rollback under load. One writer was
putting 64–320 KiB objects into a throwaway bucket, about 7 a second.
- Of 3,721 PUTs that Garage acknowledged, 3,714 read back with their sha256, and none was
  corrupt.
- The last 7, acknowledged in the final 0.6 s, were gone (404).
- The guest's journal had lost its last 27 s as well, so the reset discarded unsynced writes
  the way a power loss does.

A third reset measured the window at Aura's own pace, one 64–320 KiB PUT every 5 s for
4.5 minutes:
- Of 51 acknowledged objects, 47 read back intact, and none was corrupt.
- The last 4 were gone; the oldest of them had been acknowledged 15 to 20 s before the
  reset. The one acknowledged 5 s earlier survived.
- The journal again ended about 20 s early.

A Garage acknowledgement is therefore not durable until SQLite's WAL reaches the disk. LMDB is
no way out:
- Garage's configuration reference calls it prone to corruption after an unclean shutdown.
- With `metadata_fsync` on, it still runs `MDB_NOMETASYNC`, which may undo the last
  transaction.

Aura marks an asset `accepted` in PostgreSQL as soon as Garage acknowledges its object
(`internal/assets/ingest_agent.go`). A power loss inside that window leaves an accepted asset
whose object is gone.
- Documents and images then still reach `complete`, since their processors never read the
  object.
- Downloads answer 404.
- `Retry` re-arms the asset without checking the object.

The gap is open by decision, as of 2026-10-09. A boot-time check that marks such assets
`failed` was designed and deferred. Upstream,
[garage#1571](https://git.deuxfleurs.fr/Deuxfleurs/garage/issues/1571) asks for a durable
acknowledgement mode.

This does not measure an appliance's own SSD, a filesystem tuned differently from the VM's
ext4 defaults, or a power cut that also drops the host's cache.

Postgres uses a seeded `0 1 * * * Europe/Rome` `backup_postgres` task, atomic dump promotion and 14-day
retention. When `AURA_CRM_DB_PASSWORD` is set, the same task dumps the team CRM's database
`aura_crm` as its own role, into `aura_crm-<UTC>.dump` with the same retention. A failure of
either dump fails the task without discarding the other (2026-12-05, restore drill in
`docs/superpowers/verification/2026-12-05-crm-relaticle-serves-aura-identities.md`). The CRM's
uploaded files are in Garage and in the object backup (below). ArcadeDB loads `docker/arcadedb/backup.json`, covers all databases including
new identities, and backs up every 60 minutes to a separate volume. Retention is
`maxFiles=60` with hourly/daily/weekly/monthly buckets of 24/7/4/6.

Garage objects have a seeded `30 1 * * * Europe/Rome` `backup_objects` task (migration 0142,
2026-10-19). The measured cause: on 2026-10-14 the lab VM was reinstalled, and the 2026-10-13
backups restored Postgres and ArcadeDB. Nothing restored Garage, so every uploaded file was lost
while Documenti still listed nine of them.

What the job does:
- It copies each bucket Aura holds a key for (the shared bucket, the team CRM's and each
  identity's own) with that bucket's own key, into `AURA_BACKUP_DIR/objects/<bucket>/`: one sha256-named blob per
  version, plus `manifest.json`.
- It downloads only what changed.
- It keeps a deleted or replaced version for 14 days, then deletes it with its blob.

`aura objectstore restore [--as-of] [--bucket]` puts back the versions live at a moment in those
14 days whose key the bucket lacks. It never overwrites a key. A wiped bucket is recovered by
restoring as of before the wipe, because the first run after a wipe records every file as
deleted. The job copies nothing off the host. Spec:
`docs/superpowers/specs/2026-10-19-object-backup-design.md`.

**The team CRM's files are in Garage and in the object backup (prd.md §17, 2026-12-05).**
Relaticle writes its media library (the agent's `upload-file` and `create-upload-url`, the
attachments) through Laravel's `s3` disk (`MEDIA_DISK=s3`) to the `aura-crm` bucket, with a key of its
own that `scripts/install_env.sh` generates and `garage-bootstrap` imports and allows on that
bucket only. Aura holds the same key, so `backup_objects` copies the bucket beside the shared
one. Its default disk and the `public` disk stay on the `aura-crm-storage` volume, outside the
backup: Relaticle pins company and workspace logos to `public` (`Company.php`, `useDisk`), and
otherwise only its own UI writes them (imports, profile photos), where no Aura identity logs in.
Like the shared bucket, a lost `aura-crm` bucket or key is put back by `garage-bootstrap` at
`docker compose up`, not by the restore; a running Garage refuses a deleted key's ID, so there
the key pair is generated anew first (`docs/BACKUP-RESTORE.md`). Half a key pair fails every
`backup_objects` run by name and the other buckets are still copied (review of #348). Measured in a cloud container with the model in the
loop: the agent's 70-byte PNG landed in `aura-crm` (media row `disk=s3`); `run_now` on
`backup_objects` copied it; deleted from Garage, the media URL answered 404, and
`aura objectstore restore --bucket aura-crm` put it back byte for byte (200). With the bucket
and key deleted, the restore failed and named the bucket; after the bootstrap with a new key it
succeeded. Not proven: the lab VM; files Relaticle wrote to the volume before the switch, which
stay readable there and outside the backup; an upload through `create-upload-url`'s PUT
(only the base64 path ran). Verification:
`docs/superpowers/verification/2026-12-05-crm-administration.md`.

The restore drill covers Postgres, conversation sidecars, Garage and a tenant-shaped
ArcadeDB database, with checksum and cleanup verification. Restore targets are new and
verified. Existing archives must be testable without replacing live state. Cadence and
fixture timings are not production RPO/RTO guarantees.

Complete recovery needs originals, workspaces, runtime/integration state, configuration
and encryption/derivation secrets as well as databases. Volumes on one host do not cover
host loss; off-host retention is an operational requirement. No atomic cross-service
snapshot is promised.

Going back to a previous release is restoring the pre-upgrade backup into a new database
and starting the previous image on it. Never overwrite the last known-good backup during
recovery.

Measured 2026-10-08: every binary requires the migration tracker at exactly its own head
(`CheckMigrationHead`), so a previous image refuses a database a newer candidate migrated.
On the first Production Readiness run with a previous image (run 37754232583, candidate
`3c39a1832`, previous v1.0.2-rc1), v1.0.2-rc1 stopped with `migration tracker incompatible:
version=138 dirty=false want=112`. A rehearsal that restored the dump instead (run
37759221702) failed on v1.0.2-rc1's memory mount under the candidate's compose file; the
cause was not isolated. The operator then removed the image-rollback rehearsal and its
`rollback-report.json` from release readiness, which now requires eleven reports. What this
leaves unproven: no release gate starts a previous image on restored data. The Postgres
restore itself is the disaster-recovery report's restore drill.

Measured 2026-10-31: the stack moved from llama.cpp `v0.5.0` (`b11146`) to `b11960`, the commit
of `v0.8.0`, with no re-embed sweep. GHCR publishes no `server-*-vX.Y.Z` image after
`v0.5.0`, so a pin is now the build a release sits on. On CPU the two builds agree to eight
decimals. On CUDA they differ by a median cosine of 0.99965, the same size as the gap between
CUDA and CPU at one version, and self-retrieval over 551 `prd.md` paragraphs did not move, with
an old index or a new one. `AttestLocal` reads only the model's metadata, which is unchanged, so
nothing forces a sweep. What this leaves unproven: Vulkan, real documents, a running Aura on the
new build, and `aura-ocr-vl` and `aura-llm`, which move with the stack on a flag check alone
(`docs/superpowers/verification/2026-10-31-llama-cpp-b11960.md`).

**Measured 2026-12-09: llama.cpp moves from `b11960` to `v1.1.1` (`b12977`), with no re-embed
sweep.** GHCR publishes `server[-cuda|-vulkan]-vX.Y.Z` images for v1.1.1 (and v1.1.0 and v0.5.0,
not v0.6.0 to v1.0.0), so the pins carry the release tag and its index digest.
- **The measurement.** It ran on an i7-11850H with an RTX A2000 and the live sidecar's
  EmbeddingGemma Q8_0 GGUF and arguments, over 551 `prd.md` paragraphs and 200 queries. The
  2026-10-31 harness did not survive, so the corpus is a reconstruction from today's `prd.md`, and
  its recall figures do not compare with 2026-10-31's. Both builds saw byte-identical inputs.
- **CPU.** Unlike the 2026-10-31 move, the two builds no longer agree to eight decimals. Every text
  under 64 tokens moves (281 of 751, median cosine 0.99971, minimum 0.99952). Of the 470 longer
  texts, 466 are bit-identical.
  - **The cause** is the CPU flash-attention path. No `-fa` setting on v1.1.1 reproduces b11960's
    vectors.
  - **Ranking holds.** Top-1 agreement is 100%, top-5 overlap is 0.993, and self-retrieval
    recall@1/@5 (0.86/0.98) does not move.
- **CUDA.** Every text moves, as on 2026-10-31: median cosine 0.99972, minimum 0.99946. Top-1
  agreement is 100%, top-5 overlap 0.987, and recall does not move.
- **What does not change.** Tokenization matches on 146 inputs. The `/v1/models` key that
  `AttestLocal` reads is the same. The oversize error is still HTTP 500 at 2049 tokens.
  `/v1/systemone` (the local d1-3B on CPU) picks the same option: a realistic mail scores
  bit-identically, the minimal fixture moves its winning probability from 0.4949 to 0.4890.
- **On the lab VM's CPU**, after the update, one short Italian query over an `[aura-misura]`
  document indexed on b11960 returns the same top hit with the same score, to eight digits
  (0.68367237). That score is the reranked cosine against the stored passage, so this query's
  v1.1.1 vector did not move on the VM, where on the measuring host every text under 64 tokens
  moved. Why is not known: the VM's CPU model and the `libggml-cpu-*` variant it loads were not
  read, and it is one query. A memory fact written and embedded on v1.1.1 is recalled from a new
  conversation.
- **The gate for the next move.** The operator accepted the drift: it is the size of the
  CPU-vs-CUDA gap already tolerated, and ranking did not move. A llama.cpp move now passes on:
  - CPU cosine minimum ≥ 0.9995, top-1 100% and recall unchanged;
  - CUDA median ≥ 0.9996 and top-1 100%.
  The CPU floor sits only 2e-5 under this move's own minimum: it was set from this measurement, not
  derived independently. Below it, a re-embed sweep is the operator's decision.
- **What this leaves unproven:**
  - other CPUs, since the kernel is chosen per CPU model. The lab VM's was checked on one
    query and one fact, not on a corpus;
  - real documents at scale;
  - the upstream commit that changed the CPU flash-attention path, which was inferred from the
    `-fa` probes, not traced;
  - Vulkan;
  - `aura-ocr-vl` and `aura-llm`;
  - the decide model on CUDA.
- **Records:** `docs/superpowers/verification/2026-12-09-weekly-scan-354.md`, Task 5.

**The unit retries a failed start (2026-12-03).** On the lab VM at 13:31 an `aura.service`
restart hit a cgroup/dbus error while starting `aura-stt`. The error aborted `compose up -d`, the
unit ended `failed`, and the containers not yet started stayed Created, aura's memory sidecar among
them, until someone ran `docker start` by hand at 14:17. Nothing retried. That was the fifth outage
in which one start that failed once left the stack half up (see the 2026-11-01 boot in §19). The unit
now has `Restart=on-failure` with `RestartSec=30`. `systemd-analyze verify` (systemd 259, WSL)
accepts `on-failure` on `Type=oneshot` and refuses `always`. ExecStop's `compose down` runs only
after a successful start, so a retry never takes the stack down first. With 30 s between tries,
the default start limit (5 in 10 s) never trips, so a fault that persists retries every 30 s. The
updater installs the changed unit on existing hosts and reloads systemd. What this does not prove:
a retry on the VM, which this edit does not stage; a fault that outlasts the retries, which keeps
retrying and logging; and an aura that started without its memory sidecar, which still mounts MCP
servers only at boot.

**The speech sidecars stop while the cockpit routes speech to the cloud (2026-12-04).**
- **What aura does.** In the appliance (`AURA_IN_CONTAINER=1`), aura stops `aura-stt` while
  `AURA_STT_CLOUD_MODEL` is set, and `aura-tts` while `AURA_TTS_MODEL` is set. It starts each one
  again once the cockpit routes it back to local (`internal/localsidecars`,
  `docs/superpowers/specs/2026-12-04-cloud-sidecars-off-design.md`).
- **Both the boot route and the saved setting count (2026-12-04, plan Task 4).** A sidecar runs
  while either sends its backend locally.
  - **Why.** `aura` reads the setting at boot, and `aura-media-index` on each run. Following
    only the boot route kept `aura-stt` stopped from the save to the restart, and ingest's
    transcriptions failed in between.
  - **Measured, STT saved back to local without a restart:**
    - the loop started `aura-stt` 22 s after the save, and it was healthy at 37 s;
    - `aura-media-index` transcribed a note at 48 s;
    - a run 0.07 s after the save failed with "connection refused". Ingest retries such a file.
  - **Saved back to the cloud:** stopped 41 s later.
  - **Booted local, cloud saved, no restart:** `aura-stt` stayed up, because `aura` still
    routes to it. The restart stopped it.
- **What it never does.** It never creates or removes a container.
- **Compose still starts them.** `compose up -d`, run by the updater, by a host boot and by
  `aura.service` after its `compose down`, starts them again. Aura stops them within its 60 s tick.
- **A sidecar still starting is left to finish.** It is stopped one 5 s tick after it turns
  healthy.
  - **Why.** The installer's `compose up -d --wait` fails when a container it waits on exits
    before it is healthy.
  - **Measured 2026-12-04, before the fix.** "container aura-tts exited (137)", exit 1.
  - **After the fix.** `up --wait` exited 0 at 10.9 s, and aura stopped the container 11 s later.
- **The embedding sidecar stays on** (operator, 2026-12-04). It costs about 0.4 GiB, against
  15–17 ms per turn locally and 1.4–2.1 s in the cloud.

**Measured 2026-12-04** in the cloud dev container: CPU only, 15.7 GiB. aura ran natively with
`AURA_IN_CONTAINER=1`, against the real sidecar images, and the cockpit was driven by Playwright.

| | STT | TTS |
|---|---|---|
| Host memory in use, local → cloud | 3639 → 1903 MiB (−1.70 GiB) | 2954 → 1788 MiB (−1.14 GiB) |
| Container stopped, after the restart click | 9.9 s | 10.9 s |
| Back to local, cockpit shows "attivo" | 26.6 s | 26.6 s |
| Restarted with `compose up -d`, stopped again after | 43 s | 10 s |

- **Total.** STT and TTS together free about 2.8 GiB. That falls inside the spec's 2.7–3.2 GiB,
  which was read per container.
- **The "attivo" times are warm starts.** A freshly created `aura-tts` turned healthy in 15.4,
  15.4 and 16.6 s over three runs, because the Kokoro model is in the image (corrected 2026-12-04,
  plan Task 4). One fresh start earlier that day took 90 s. It did not come back, and its cause is
  not known.

**On the lab VM, after the merge (2026-12-04).** aura ran in its own container on the raw
socket, from the `791d589` edge image (`docs/superpowers/verification/2026-12-04-cloud-sidecars-off.md`).
- **Cloud saved and restarted:** each sidecar was stopped at the boot tick.
- **"Ripristina" with no restart:** the next tick started it again, 32–33 s after the delete.
  Whisper turned healthy 68 s after the start on this CPU.
- **Freed:** STT −1.70 GiB, TTS −0.78 GiB.
- **The cloud route with a real key.** STT through `deepgram/nova-3` transcribed a 4.7 s clip in
  1.2 s, word for word.

**What this does not prove:**
- a client host;
- aura behind the socket proxy;
- cloud TTS with a real key. With no key, cloud TTS answered 401 from OpenRouter: that proves
  the routing, not the voice;
- Telegram voice;
- the RAM a sidecar holds during the up to 60 s it runs after a `compose up`;
- Kokoro's memory after long use. In the spec's measurement it grew from 1.00 to 1.26 GiB after
  one request;
- ingest's own retry of a file that failed in the window, which was not driven: the runs were
  `aura-media-index` by hand.

**Self-healing on Compose (2026-12-04).** The operator's aim, on one machine: "se si rompe un
sidecar o aura deve ripartire da sola" (`docs/superpowers/specs/2026-12-04-self-healing-on-compose-design.md`).
- **Measured on the lab VM** (build `2fb651027`), `docker restart aura-arcadedb-mcp` at 15:06:09Z:
  - **15:06:22Z.** Aura's next call to the memory sidecar failed with "session not found". Aura
    logged "mcp session closed", and `/readyz` failed once.
  - **15:06:53Z.** Aura logged "mcp session open" with a new session id. `/readyz` answered
    `ready` at 15:08:30Z and again at 15:09:01Z.
  - **The container** was running again at 15:06:20Z. Docker marked it `healthy` only at
    15:08:27Z, when its first health check ran.
  - So a mounted MCP sidecar that restarts is already re-dialled, in about 30 s, by the bridge
    supervisor (`internal/agent/mcptools/bridge_supervisor*.go`).
- **Measured on the lab VM, a 180 s memory outage** (`docker stop aura-arcadedb-mcp`; the record
  is `docs/superpowers/verification/2026-12-04-self-healing-on-compose.md`):
  - **Before** (build `69bc2a5ef`, healthcheck on `/readyz`). aura turned `unhealthy` between 66
    and 83 s after the stop.
  - **After** (build `6c3b85275`, healthcheck on `/healthz`). aura stayed `healthy` through
    184 s, while `/readyz` answered 503.
  - **Both runs.** aura was not restarted, and `/readyz` was ready again within 30 s of the start.
- **Read in code, not measured:**
  - Docker does not act on `unhealthy`. `restart: unless-stopped` restarts a container only
    when its process exits, so a hung container stays up and unhealthy.
  - A sidecar that fails its mount when Aura starts is never retried. The boot loop
    (`cmd/aura/main.go`, "mcp mount failed") and the live path (`liveMCPMount.StartReconnect`,
    "mcp live mount failed") log it and go on; the 2026-12-03 start above left Aura that way.
  - aura's own Docker healthcheck called `/readyz`, which fails while the memory sidecar does.
    A restart on `unhealthy` would then restart Aura for another service's outage.
- **Decision:**
  - aura's Docker healthcheck is liveness (`/healthz`). The updater and the installer wait on
    `/readyz` themselves, so the bootstrap gate keeps its meaning.
  - `docker-autoheal` restarts a service labelled `autoheal=true` whose health turns
    `unhealthy`. A service is labelled only when its probe is liveness-shaped, can fail at all,
    and every start fits its health window.
  - Aura mounts an MCP sidecar that was missing at its start later: 5 s, 10 s, 30 s, 1, 2, 5, 10 and
    30 min after the failure, then every 60 min for the life of the process. The first two steps came
    on 2026-12-30: with them the Go CRM answers 5.4 s after its module is switched on (30 s before).
  - Aura exports `aura_container_health`, `aura_container_started_at_seconds` and
    `aura_mcp_reconnect_total`. Two Prometheus rules flag a restart loop and a container that
    stays unhealthy for 5 min.
- **What the measurement does not prove:**
  - that a call made in the 30 s window succeeds. It fails;
  - that the other sidecars (PIM, WhatsApp, Gofer) behave the same. They share the supervisor,
    but were not restarted;
  - that a sidecar absent at Aura's start recovers. It does not, which is why the late mount is
    built.
- **Measured on the lab VM, 2026-12-07** (build `c787bfd0a`; the same verification file):
  - autoheal restarted a hung memory sidecar 1 s after it turned `unhealthy`, and a hung aura
    with the 30 s stop timeout its label sets. A 180 s memory outage restarted nothing.
  - The restart-loop alert fired for `arcadedb-mcp` at the first evaluation after its sixth
    start in the hour. `postgres`, unlabelled, was never touched.
  - With memory down at aura's start, the late mount mounted it 28 s after it came back, with
    no aura restart.
  - **This contradicts the 2026-12-04 measurement above.** The memory sidecar now speaks MCP
    `2026-07-28` with no session id. Five restarts closed no session and caused no redial, so
    `aura_mcp_reconnect_total{outcome="redialled"}` counts only sidecars that keep a session.
  - autoheal's Docker API call times out at `CURL_TIMEOUT` (default 30 s). With a 30 s stop
    timeout it logs "failed" for a restart that succeeds, so `CURL_TIMEOUT` must exceed the
    largest stop timeout.
  - **Not proven:** a live redial count, a late mount of PIM, WhatsApp or Gofer, and the
    unhealthy-for-5-min alert live.
- **Measured on the lab VM, 2026-12-09** (build `3c28a753b`; the same verification file):
  - Under `serve`, a boot-path MCP mount gets one attempt within 15 s. A failed attempt goes to
    the late-mount loop. A box server's first start has its own 30 s budget, so a hung box
    server costs about 30 s.
  - With two box servers hung at `initialize`, `/healthz` answered at +94 s against +35 s
    without them, inside aura's 390 s window. Neither aura nor autoheal restarted anything.
    Both servers mounted on the late loop's next retry once they answered.
  - **Not proven:** the 7-server worst case (about 270 s on the VM, computed rather than run),
    and a hung remote bearer server.

**What an active person costs Aura, measured 2026-12-26** (`verification/2026-12-26-host-sized-limits.md`).
A live run costs about 6 MiB of RSS and 20 goroutines: with a stand-in model at 10 s a round, Aura
held 153 MiB with 16 people active and spent 0.37 CPU-s a turn. The peak is the sign-in: Authula
verifies a password with argon2id at 64 MiB, so 16 sign-ins at once took Aura from 140 to 1,187 MiB
and, with the turns behind them, to 1,964 MiB, which is what killed it at 16 people under 768 MiB.
At idle the stack spent 10.9 % of a core over a whole half hour; the minutes above 12 % are the
memory embedding backfill, a sweep of every ArcadeDB database every 5 minutes. Not proven: more
than 16 live runs, a real model, the backfill at 100 identities.

**Aura sizes its limits from its memory, measured 2026-12-26** (`verification/2026-12-26-host-sized-limits.md`).
At boot Aura reads its cgroup's memory limit and sets the Go runtime's soft limit to 90 % of it
(unless `GOMEMLIMIT` is set), lets one password hash run for every 4 CPUs and 512 MiB, at least
one, and, when `AURA_AGUI_RUN_MAX_LIVE` is unset, caps live runs at (memory − 256 MiB) / 16 MiB (each figure about twice its measured cost),
never below 16: 32 under 768 MiB. Argon2id keeps its parameters; the hashes wait their turn, in
front of every route that hashes, its body read first. Under 1 CPU and 768 MiB, 16 sign-ins at once
held Aura at 249 MiB (1,187 MiB unqueued, measured under 3 CPUs and 3 GiB), each in 1.6 s at most, and 25 people active held it at
302 MiB with no turn refused and no restart. Without a container limit the defaults stay. Not
proven: a real model, 25 browsers, cgroup v2 on a running host.

**The quiet stack on the lab VM, measured 2026-12-27** (`verification/2026-12-27-quiet-stack-lab-vm.md`).
On 8 cores and cgroup v2, with one person, their real data and the real model: Aura, ArcadeDB and
Postgres used 5.6 % of a core over 31 idle minutes, and no conversation turn was written to the graph.
Aura read its 768 MiB from cgroup v2. A message reached the graph within 1.6 s, two helpers reported 2.5
and 3.4 s after their jobs were written, and a browser box stopped 3.5 minutes after its page closed. Not
proven: more than one person there, and how many browsers that host admits.

**Browser admission counts what a browser holds, measured 2026-12-26** (`verification/2026-12-26-host-sized-limits.md`).
Unset, `AURA_SANDBOX_BROWSER_MAX_ACTIVE` is half the host's memory over 600 MiB, about the most
a browser box was measured to hold, not over its 2 GiB cap: 13 browsers on a 15.7 GiB host instead
of 3. Rendering Wikipedia, BBC News, GitHub, la Repubblica and the Guardian, a box held 452 MiB on
average and 553 at most (RSS and shared memory). Aura's Postgres pool of 10 waited for nothing at 25
people (12 to 22 connections, at most one active), so its size stays. Not proven: webmail, office
suites or several tabs, a host where the rest of the stack holds more memory.
**Amended 2026-12-31** (`verification/2026-12-31-browser-view.md`): the live view draws the page at
twice the pixels, which adds 70 to 105 MiB to a box, so the count is half the host's memory over
700 MiB: 11 browsers on the same host. One browser that opens the five sites in turn in one tab and
scrolls each to the bottom reaches 830 to 930 MiB, with the scale factor or without it: the count is
for the usual browser, and the 2 GiB cap holds the heavy one.

**At 25 people, with the CPU embedder, the host's CPU is the limit, not Aura, measured 2026-12-26** (same file). Under 1 CPU
and 768 MiB, 25 people active had no failed turn, no 503 and no restart, but a turn's p95 was 12.6 s
above one person's (54.2 s against 41.6, with 30 s of model time). The CPU embedder held 1.6 of the
host's 4 cores on average and 2.9 at most, the browsers 0.6, ArcadeDB 0.55, the CRM scheduler 0.46
with nobody using the CRM, Aura 0.18: the document and memory searches wait for the embedder. Not
proven: a GPU or a remote embedder, a real model, the lab VM.

**Without the embedding calls, 25 people cost a turn nothing at p95, measured 2026-12-26** (same file).
With document and memory search left out, as a GPU embedder would make them cheap, 25 people held a
turn's p95 at 45.1 s against one person's 45.4, with no failed turn and Aura at 349 MiB at most. A
run that froze the host, losing 17 turns, coincided with the session's own Go build and lint on
the same machine; a rerun from a cold stack had no failed turn and kept 5.1 GB free. 26 shell boxes
held 63 MiB together, so browsers stay the only thing admitted against the host's memory.
An idle cycle of 30 minutes cost Aura, ArcadeDB and Postgres 9.1 % of a core together. Not proven:
a GPU embedder itself, the frozen run's cause beyond its timing, a real model's shell commands,
the lab VM.

**2026-12-27, what the Cloudflare tunnel can reach.** Measured on the lab VM (Docker Engine 29.10.2,
`docs/superpowers/verification/2026-12-27-f1-tunnel-reach-vm.md`): from the tunnel's network the other containers are closed,
by Docker itself, but the host answers on 22, 443, 8444 and 9090, and so does the local network's router. The tunnel's routes live in
the Cloudflare account, so whoever gets into it could point one there.
- **The filter.** `aura-tunnel-floor` owns the tunnel's network namespace and `aura-cloudflared` joins it. It accepts port 8080 on
  its own network, which is Caddy, and the internet. It drops the network's gateway, which is the host, and every private address.
- **Measured with the real tunnel behind it:** connected over QUIC, nothing dropped, Aura's sign-in page loaded from outside.
  After a restart of Docker and after a reboot it was healthy again, the same addresses closed, the filter started first.
- **As built,** its script is in `compose.yaml` and takes only `nft` from the egress image, so a host that pinned an older one
  still starts. The same probes, and 110 packets dropped by the filter itself.
- **Released through the updater** on the same day, over an install with the old service: the same probes, the same answers.
- **It fails closed.** Without the filter the tunnel does not start; with the filter restarted alone it has no network.
- **A private DNS server set in Docker's `daemon.json` is out of the tunnel's reach.** The server's own resolver works.
- **After a restart of Docker and a reboot with the released service** that evening: the same probes, the same answers.
- **Not proved:** UDP and IPv6, a crash of the Docker daemon,
  and a host with a public address of its own, which to the filter is the internet.

**2026-12-27, a module can be off, and a signed licence says which may be on.** Measured on the lab VM
(`docs/superpowers/verification/2026-12-27-module-switch.md`), with the CRM as the first module.
- **One row,** `aura.installation`, holds the installation's code, its first day, the licence and the modules turned off. The tools,
  the containers, the pages and the skill ask one gate (`internal/modules`) at every read; none keeps an answer of its own. When the
  row cannot be read the last answer holds, and before any answer a module is on.
- **A module may be on** for 30 days from the installation's first day, which for one that updates is the day of the update, then
  with a licence for this installation that names it, and for 30 days after that licence ends. Administrators are warned in the last week.
- **The licence** is a text block signed with Ed25519 and checked offline, before anything in it is read. Aura carries the public key only.
- **Off:** the 39 CRM tools went in 1 ms and the three containers in 12 s, with 466 MiB more available. **On:** the tools came back in 32 s.
  A trial that ends takes its module away within a minute, with nobody touching anything.
- **`docker compose up -d` starts the containers of a module that is off;** Aura stopped them again 67 s after its start. The updater
  moves a stopped module to its current image without starting it, and does not wait for a container stopped meanwhile.
- **Later the same day:** with 220 records inside, off and on again leaves every one of them equal; a whole update with the CRM off, applied at the
  boot, starts its containers for under a minute and leaves it off.
- **Not proved:** a paid licence through its last day, and an update that changes the CRM's image while the module is off, seen in one run.

## 18. Engineering and acceptance

Measure dependency behavior on a disposable live stack before changing architecture.
Reuse native APIs and document the measured gap before building an alternative. Update
this contract from evidence and state its limits. Preserve operator data and concurrent
work throughout testing and editing.

Keep source small and separated by concern; remove dead paths and duplication on touch.
The 2026-09-08 dependency review measured failed npm installs for TypeScript7 with
the existing typescript-eslint peer range, and for separately upgraded Vitest/coverage
majors. The operator requested the updates after reviewing those failures. Move the
compiler and lint pipeline together to TypeScript7.0.2, Oxlint1.82 and tsgolint7.0.2001;
update Vitest and its coverage provider together. Preserve Node24 and matching types.
The official Oxlint migrator transferred202 rules with type-aware/nursery support;
retain import ordering and React Compiler config/gating through its native JS-plugin
interface. Strict parsing covers the retired duplicate-argument and octal rules.
This inventory proves rule mapping, not diagnostic equivalence or application behavior:
verify the retained rules, complete functional/E2E gates and the ordinary Aura image build.
Mutation execution belongs to CI under the operator's explicit instruction.
Migration numbers come from the directory at landing time. Commit generated sqlc output
with its defining queries. Current versions, artifacts, defaults and environment keys
live in manifests, the configuration registry, Compose and `.env.example`.

Verification exercises the affected real boundary. Unit tests do not replace integration
or mounted-MCP acceptance. Use realistic fixtures, race/leak checks, suitable properties
and disposable databases. Missing required environments fail under CI. Tagged compilation
proves compilation only; skipped execution is never a passing behavioral result.

Coverage has separate exact-candidate authorities:

- Unit/database owned-surface aggregate: at least 85%, with explicit inventory, target
  floors, named non-regression baselines and declared delegated authorities.
- Native Docker coverage: at least 85% for the declared owned sandbox/tool surface.
- Agent memory: live ArcadeDB package coverage at least 85%, for `internal/arcadedb` and,
  since 2026-12-05, `internal/docfields`, each on its own denominator.

Use native coverage union, not percentage averaging or profile concatenation. Strong
packages cannot hide weak-package regressions. Unknown packages, wrong tiers, empty
evidence and mismatched revisions fail. Critical mutation checks require at least 70%
killed per declared boundary; non-compiling mutants are not assertion kills.

Vitest isolation stays on under Stryker. Measured 2026-09-27: without it the 52 mutation suites
ran in 9.3 s instead of 44.3 s in one Vitest run, but the CI Stryker step went from 39 min 42 s
(run 36308693762) to 39 min 13 s (run 36311844463), with all 4,042 mutants in the same status. A
mutant runs only the tests that cover it, usually one file, so there is little isolation to save.
Not measured: where the 39 minutes go.

A Go mutation scope is re-measured only when its inputs change. Measured 2026-09-28: the pinned
go-mutesting has no result cache, and with Stryker incremental (1 min 38 s on job 108847222120)
the eight Go scopes dominate: 20 min 28 s for 338 mutants in run 36382875100. Timed one by one in
WSL under load average 9-18 they took 1,626 s: elicitation_route 622 s (70 mutants), media_clamp
462 s (158), gateway 249 s (17), media_watcher 99 s (22), pausable 99 s (48), sandbox 69 s (4),
identity 20 s (13), profile 6 s (6), every count equal to CI's. The Skills job spent 7-11 min of
11-17 in go-mutesting (runs 36374190122, 36376741314, 36380553590, 36382875089): validator.go
2 min 10 s-3 min 23 s, writer.go 4 min 47 s-7 min 25 s, 71/82 each time. A scope now reuses the
result stored under the same sha256 over its file, go.mod, go.sum, the go env `go test` sees
(GOFLAGS carries build tags), the go-mutesting build, and every build, test, embed and testdata
file of the main-module packages in its `go list -deps -test` closure, all taken before any mutant
runs. The report names the measuring commit and fingerprint; release readiness accepts and lists
it. Replayed over 263 master pushes (2026-09-05 to 09-28), a scope is reused on 64% (gateway and
elicitation_route share one 1,245-file closure holding every other scope's package) to 98% of
pushes; media_clamp on 87%. Not proven: that a result is deterministic (a 10 s per-mutant timeout
counts as a kill, and pausable is one mutant above 70%), inputs a test reads outside its testdata
or from a live service, and the replay used today's closures for older commits.

Mutation evidence is measured in parallel (99df06142). Stryker, three groups of Go scopes and the
gate are separate CI jobs. The groups are balanced on cold CI durations: elicitation_route alone
(534-577 s), media_clamp with media_watcher (449-475 s), the five small scopes (201 s). Each scope
still runs alone on its runner. The gate job runs no mutant: it merges the groups' entries and fails
on a missing or stale one; each group job saves its own cache (2026-11-26, below). A scope a group job measured on the candidate
has no `reused_from`. Skills measures validator.go and writer.go in two jobs beside its gate.
Measured 2026-09-28 on f02f0f56f (CI run 36419041159, Skills run 36419041053) against bbf5356c8
(runs 36412624433, 36412624404). Both measured the same six Go scopes and reused identity_isolation
and pausable; here the six closures hold internal/db and internal/db/sqlc, which 55889a724 changed.
Before, the serial mutation job took 27 min 07 s (Stryker 8 min 01 s, Go 18 min 27 s) and ended a
28 min 36 s run. Now the longest mutation job is elicitation at 10 min 11 s, Stryker takes 4 min
20 s, the gate 39 s, and the run 16 min 06 s. The media group waited 5 min 07 s for a runner (29
jobs against the 20-job limit), so the gate still ended the run, 23 s after Agent Memory MRS. The
Skills run went from 17 min 51 s to 6 min 50 s: gate 5 min 00 s, validator.go 5 min 38 s, writer.go
6 min 20 s, both measured afresh (the per-file cache key had no older entry, and internal/db is in
their closure too). Not shown: this is one run each, so queueing and runner speed are not known in
general (writer.go took 276 s here, 509 s on run 36412624404); Stryker's work differs by push
(6,406 of 6,653 mutants reused here); and the gate failing closed on a missing group artifact is
shown by unit tests with fakes, not by a CI run.

Each Go mutation group saves its own cache since ddccd96f3 (2026-11-26). Until then only the gate
job saved the merged cache. `concurrency: cancel-in-progress` cancels a master run on every push,
and a cancelled run never reached the gate, so every finished group's measurements were lost. The
key is `go-mutation-v1-<os>-<group>-<sha>-<run_attempt>`, restored by group prefix, then by the
generic prefix. The save step runs under `if: always()`.

Measured 2026-11-27:
- Master run 45912274480 was cancelled at 00:10:15. All three groups ran their save step in 1-2 s,
  after the cancelled measure step.
- The next run, 45915129607, took 3 min 34 s for turn-reading, against 26 min 23 s for a full
  measure in run 45918008118.
- On abac76a73 (run 45866028711) all three groups saved, with entries of about
  68-77 KB.

The same day, an offline spike showed that a test-binary fingerprint is unsound
(docs/superpowers/verification/2026-11-26-mutation-cache-binary-fingerprint-spike.md): tests
that read Go source as text change outcome on edits the binary does not see. The closure
fingerprint stays.

Not shown:
- A save after a job's own `timeout-minutes`, as opposed to a cancel.
- That a scope still running when the run is cancelled is ever saved. It is not: only finished
  scopes have an entry.

**A push to master is never cancelled, and turn-reading runs on three runners (2026-12-05).**
Spec: `docs/superpowers/specs/2026-12-05-ci-cycle-design.md`.

The measurement:
- **Cancellations.** From 2026-11-21 to 2026-12-05, 98 of 151 master runs were cancelled by
  the next push, 42 of them after 30 minutes or more.
- **The longest job.** On run 47515277472 (d14e491) the turn-reading group took 70 minutes, the
  whole run. Its eight scopes ran in series.

The change:
- **Concurrency.** `ci.yml` and `skills.yml` cancel only pull-request runs. On master GitHub
  keeps one run in progress and one pending, as LibreChat and Hermes do.
- **Mutation groups.** turn-reading is split by package into `turn-reading`, `parked-turn` and
  `tool-review`.

Measured on master:
- **Concurrency.** Run 47526293284 (05488df) finished; it was not cancelled. Run 47526796077
  (f242fd6), pushed while it ran, waited, then started at 14:27, when the first ended. The run
  of 9deed91 waited behind both.
- **Groups.** On 47526796077, parked-turn took 27 minutes measuring both its scopes cold (1045
  and 600 s), tool-review took 15, and turn-reading took 1, all three scopes reused. The gate
  received all 37 boundaries, with the same scores as before.

Not proved:
- **The run's length.** 47526796077 took 54 minutes, because Web E2E took 48. Over the 12 latest
  green master runs, Web E2E took 28 to 48 minutes, the two longest while a PR's CI ran beside
  them. The run is now bounded by Web E2E, not by mutation.
  *2026-12-24:* on a slow runner the job reached its 55-minute limit with no test failed (51626822794).
  It is three jobs side by side since: cockpit 19 minutes, live documents 25, sandbox box and vision
  15 (51640274718). One run: a slow runner was not measured on the three.
- **turn_reading cold in its new group.** It was reused, so that duration is unmeasured.
- **Queueing.** Jobs wait for the 20-job limit (2026-09-28, above). That waiting is counted in
  both runs.

MRS is an operational reliability score with a strict threshold above 96.5 and hard
gates for integrity, isolation, provenance, live MCP, embedding contract, abstention,
coverage and bounded latency. Retain cold samples; use at least 25 sequential calls
and p95 at or below 1,000 ms on the declared CLI/identity/MCP/search path. A perfect
score cannot override a failing suite. Diagnostics identify the failing suite/test.

**The p95 ceiling is a setting (2026-12-03).** `AURA_MEMORY_SEARCH_P95_MS` sets it for both
the Go test and the evaluator. It defaults to 1,000 ms; the GitHub job sets 3,000 ms.
- **Measured.** Over 24 master runs of the Agent Memory job the p95 was 54-160 ms. Run
  47098713588 had p50 78 ms and p95 2,203 ms: two of 25 calls stalled for about 2.2 s, and the
  next SHA measured 66 ms.
- **Cause: not found.** The memory sidecar logs no per-request timing.
- **Not proved.** That the stall belongs to the shared runner and not to the stack. In CI a
  tail below 3 s no longer fails the gate; the 1,000 ms default still holds on the operator's
  hardware.

Running-Aura answer evaluation is explicitly armed and requires its model, operator
and observability environment. Unarmed means NOT_EVALUATED, never PASS. Guided answers,
retrieval ranks, MRS and independent answer-quality benchmarks remain separate metrics.

Document evaluation judges answers through production tools and original-file access,
not a preferred filename. Declined corpora cannot be downloaded by CI/builds; the active
corpus policy and replacement oracles are in ADR 0045. Restoring an unused statistical
gate requires a consumer, permissible corpus and measured operating point.

A tagged release requires eleven current reports at the exact full candidate SHA:
security, unit/database coverage, Docker coverage, agent memory, mutation, capability,
load, chaos, disaster recovery, observability and audit closure. Evidence
older than 24 hours, missing reports and failed required gates block release. The
readiness report hashes its inputs; checkboxes and historical scores do not replace it.

A weekly security scan (`.github/workflows/security-scan.yml`, Monday 04:41 UTC and on dispatch)
reads every image the stack runs, own images at `:edge`. A run goes red on:
- a fixable HIGH or CRITICAL in an image Aura or its forks build;
- a fixable CRITICAL in a third-party image;
- a finding govulncheck reaches in the Go graph;
- a fixable HIGH or CRITICAL in a Craft app's wasm32 graph;
- a Dependabot entry with no run in eight days, or with a failure no later run cleared.

A red scheduled run opens or updates one `security-scan` issue. An accepted finding carries a
statement and an expiry at most 90 days out, in `.trivyignore.yaml` or
`.github/osv-scanner-craft.toml`. Own images take the week's OS fixes when they are built:
`APT_WEEK` re-runs their package layer, which upgrades what the base ships.

Measured on GitHub on 2026-10-24 and 26:
- with runners free, a run takes 1.5 to 2 min and a scan job 25 to 90 s;
- Docker Hub answered every pull from the hosted runners;
- the first scheduled run started 5 h 51 min after its cron, went red on six fixable HIGHs in four
  own images and opened #189, and after `57ea87f` the dispatched run was green.

Not shown:
- the cron's usual delay;
- Hub's limit from one address;
- the Go, Craft and Dependabot jobs going red on a real finding, which only their script tests show;
- an update to an issue already open;
- release images, which are not scanned.

Evidence: `docs/superpowers/verification/2026-10-26-weekly-security-scan-first-run.md`.

**Every pin has a watcher (2026-12-01).** Dependabot's `docker-compose` entry now reads every
third-party image in `compose.yaml`; it ignores only own images, llama.cpp, the PIM's commit pin,
and Postgres and Garage majors. SearXNG and Postgres moved to pins it can compare:
`latest@sha256`, and `18.N-alpine@sha256`. What it cannot see is a row in
`.github/upstream-watch.tsv`, read by the scan's `Upstreams reviewed` job: llama.cpp's
`bNNNN` builds, and the commits of the PIM's and whatsmeow's upstreams. The rest is the manual
list in `docs/dependency-updates.md`.

Measured:
- **Dependabot's first run under the new entry** (2026-11-30, 15:54 UTC) opened one PR for each
  of the eight compose images with a newer release (#318-#320, #322-#326). SearXNG's (#322,
  "latest to latest") moves only the digest. ArcadeDB 26.11.1 and Tempo 3.1.1 were already the
  newest, so they got none.
- **The scheduled scan of the same day** (run 46459393804) started 11 h 32 min after its cron and
  opened issue #330:
  - `Upstreams reviewed` went red with exactly the three moved rows: pim-upstream, whatsmeow and
    llama.cpp v1.1.0;
  - `Dependabot ran` was green, with the pip entry's new title.

Not shown:
- a Postgres or Garage major being held back. For Postgres only the ignore rule and
  `TestComposePinsDependabotCanMove`'s `18.N` shape assert it; for Garage the ignore rule, and
  `TestGarageBootstrapCLIMatchesTheServerPin` turns any compose-only Garage PR red;
- that the `reviewed` bump clears the row on the next run.

Evidence: `docs/superpowers/verification/2026-12-01-sidecar-update-tracking.md`.

**The manual list is gone; a CI check keeps the watch list complete (2026-12-16).** The release-cut
checklist was not read: agent-browser stayed on its September release until 2026-12-15, and the
Craft apps, trunk, binaryen, go-mutesting, lefthook, ruff, vegeta and osv-scanner were on no
list at all. Every tool a Dockerfile, the Makefile, `.gitlab-ci.yml` or a workflow pins is now a
row of `.github/upstream-watch.tsv`, with the files that pin it, and `upstreams.sh` looks up npm,
PyPI, the Go proxy and go.dev besides GitHub. `scripts/security_scan/pins.sh` runs in CI on every
push and fails on a pin no row watches, or a row whose files lost its version; a row claims a
version only on a line that also names it, so two tools on one version (gridcraft and deckcraft,
0.20.0) cannot cover for each other.

Measured: the first live run of `upstreams.sh` over the 35 rows (2026-12-16, from the dev host)
reported 16 moved, 14 of them rows never watched before: npm 11.21.1 → 12.2.3, pnpm 12.15.0 →
12.29.0, landrun v0.1.17 → v0.2.0, filmcraft v0.17.1 → v0.21.1, trunk v0.21.14 → v0.22.2,
binaryen version_123 → version_134.a, golangci-lint v2.14.0 → v2.16.0, govulncheck v1.6.0 →
v1.11.0, deadcode v0.48.0 → v0.54.0, go-mutesting, lefthook v2.2.1 → v2.3.3, ruff 0.17.1 →
0.17.7, osv-scanner v2.7.0 → v2.7.1, Trivy v0.76.2 → v0.77.0.

Not shown:
- that `pins.sh`'s patterns find every way a pin can be written. It finds the shapes in the tree on
  2026-12-16; a new way of installing a tool by version needs a new pattern, and until then it is
  invisible to both checks;
- pins outside the scanned files: `scripts/` is not scanned (on 2026-12-16 it held only the RAGAS
  eval harness's `ragas==0.2.15`, and messages naming the ruff and lefthook pins, which their rows
  list as files);
- a run on the GitHub runner: the npm, PyPI, Go proxy and go.dev lookups ran from the dev host only;
- that a `declined` entry is right: the scan trusts it. The column (a seventh, added the same day)
  records a move reviewed and not taken; filmcraft's v0.21.1 is its first entry, held for the
  H.264 measurement, and with it the live run reported 15 rows instead of 16.

The CLI subprocess used for idempotent commands must inherit the caller's standard
input. On 2026-09-14, `aura chat new` on the appliance printed its prompt and exited
without a turn, with both piped input and a TTY. Its child executor omitted stdin;
the native subprocess regression received zero bytes instead of two supplied lines.
`aura shell`, which uses the same Runner without that subprocess, completed the
operator's sandbox command and wrote all three identity-private caches. This measures
input transport and sandbox execution, not CLI retry semantics or HTTP authorization.

**The CLI's verbs are gated by contracts, an inventory and a smoke tier, not by the coverage
denominator (2026-10-31).** `scripts/coverage_gate.sh` leaves `cmd/aura` out of the denominator as
glue "covered behaviourally by integration + smoke". The CLI audit measured that no such smoke
existed (`docs/superpowers/verification/2026-10-31-cli-audit.md`, C1):
- CI ran the CLI only for `db migrate/status/ping` and `mcp install`;
- the operator's verb files sat between 0% and 10%;
- `aura memory remember` failed on every call from D-10 until a live run found it.

Decision (operator, 2026-10-31): three layers, from
`docs/superpowers/specs/2026-10-31-cli-smoke-tier-design.md`.
- **Contracts.** Each memory verb's arguments must validate against the golden tool schemas
  that `cmd/arcadedb-mcp` is pinned to, with the go-sdk's own validator.
- **Inventory.** It is read from the dispatchers' source. Every dispatched verb is a smoke row,
  a contract row or a named exemption, and it fails closed.
- **Smoke.** The built binary runs on a per-run database under `db_integration`, which the
  coverage gate already runs in CI.

The denominator is unchanged; the split spec moves `cmd/aura`'s runtime parts to where the gate
counts them. Not shown: interactive verbs, the memory verbs live in CI, and the lab VM.

## 19. Evidence, exclusions and remaining limits

### Adjacent assistant turns reach the model as one — measured 2026-11-01

A scheduled outcome, a worker's report and a watch record are stored as assistant turns of their
own. The live-stack run of the mail watch read 9 of 13 messages of one prompt as such turns.

Measured through llama.cpp b11960's own `/apply-template`, with no inference, on the shapes Aura
sends:
- Gemma 4 31B answers 200 with a malformed prompt, `<|turn>model\nA<turn|>\nB<turn|>`: its template
  reads a following assistant turn as the same model turn, so B sits outside any turn. No error is
  raised anywhere.
- Gemma 2, the control, answers 400 on every broken shape: "Conversation roles must alternate".
- DeepSeek V4, V4 Flash and Qwen 3.5 answer 200 with two regular turns. MiniMax M3 and GLM 4.7
  Flash answer 200 with both texts present; their form was not read.
- One assistant turn holding both texts answers 200 on all seven, and reads as a regular turn on
  Gemma 4.

Decision:
- `openai_compat` joins adjacent assistant turns when it writes the request. The stored turns do
  not change, and every tool call survives the join.
- Records stay assistant turns. Hermes mirrors cron deliveries as user turns for this same failure,
  but here `splitHeadHistoryActive` and `dropOldestRound` read a user turn as the start of a round,
  and a mail's subject would read as the person's words.
- No invented first user turn: every template measured accepts a leading assistant turn, and the
  always-block is already a user turn when it is set.

Not shown: this is the 31B's template, not the one inside the shipped 12B GGUF. A cloud API's own
checks are not measured, and after this change the route no longer sends them that shape. The
`chatgpt` route is unchanged and unmeasured. Consecutive user turns stay as they are, because the
always-block makes them by design, so strict templates such as Gemma 2 and Mistral cannot work with
Aura regardless. What a real model answers on a joined turn is not measured.

### A boot that waits on nothing outside the box — measured 2026-11-01

On the lab VM's boot of 2026-11-01 the cockpit never came up. `aura.service` failed at 13:39:41
with `dependency failed to start: container aura is unhealthy`, and `aura-caddy` stayed Created
with nothing to retry it. This was the fourth outage of that kind, after 2026-09-10, 2026-09-24
and 2026-10-28.
- The memory readiness probe called `memory_search`, which embeds the query. The stored route is
  hosted: OpenRouter, `perplexity/pplx-embed-v1-4b`.
- A packet capture on the memory sidecar showed the same sequence on every failed probe: ArcadeDB
  answered the three gate counts in 28 ms, the embedding request left, and nothing came back in
  the remaining 1.97 s of the shared 2 s budget.
- `/readyz` failed from 13:39 to 13:44, passed for about a minute, and failed again from 13:46 to
  past 13:50. In the 13:44 passes the route answered in 0.39-0.98 s.
- The listener opened 60 s after the container started, 15 s past the 45 s `start_period`, which
  left two real attempts before compose gave up.

Decision (operator, 2026-11-01: "aura deve partire anche con una latenza"):
- Readiness reads through `memory_facts_about`, which walks the graph and reaches no embedding
  route. Dense retrieval stays an improvement, not a dependency.
- No service gates on aura's health. `caddy`, `prometheus` and `tempo` use `service_started`.
- aura's `start_period` is 300 s, matching `install.sh`'s `--wait-timeout 300`. The first success
  ends it, so a fast boot pays nothing.

Not shown: why the route went silent, because no uncut embedding request was timed. `/readyz` no
longer proves that the route answers; `aura doctor` and the retrieval path's `embedding_failed`
reason still report that. Reads through `memory_search` still wait on the route. The same boot
also applied revision `e1f9be723` while the updater held it for an admin: `compose up` uses the
`:edge` tag the updater had already pulled. That is an open defect, not changed here.

### Remote access from a phone — measured 2026-10-31

The wizard ran on the lab VM with `chetto1983.it` on a Cloudflare account that had never held a
zone, through the phone test on mobile data ([ledger](docs/superpowers/verification/2026-10-31-remote-access-wizard-lab-vm.md)).
What it records:

- Zero Trust is a prerequisite of the account, on its Free plan. Without it Access answered HTTP 403,
  code 9999, and the wizard blamed the token. A fresh account had never been run.
- A refusal at the tunnel or Access step now has its own reason, `tunnel_permission` or
  `access_unavailable`, and the first save reads tunnels and identity providers before storing the
  token. The reasons replace a generic refusal that surfaced 51 minutes after the nameservers changed.
- The `.it` registry accepts a zone Cloudflare still calls pending, at once. Activation took under 52
  minutes with no manual recheck, so Aura does not call `activation_check`.
- A resolver's NS answer is not the signal: Google served `register.it` for NS while serving
  Cloudflare's SOA for the same name.

It does not show that the first-step read has met a real refused token, since it was written after
this run, nor that a Read-only token stops there: such a token is refused at its step, under the
same reason. Code 9999 was seen once, on one account. The attended live suite, an outage, the
walk-back while pending and the WARP retirement on Andrea's appliance remain unmeasured.

### Document-field coverage tiers — measured 2026-10-22

The official unit/database run's native coverage union measured the owned source at
48,423/55,407 statements (87.3951%). Its `db_integration` package inventory found
`internal/docfields` at 392/1,112 (35.2518%), versus the previous pinned baseline
217/932 (23.2833%). The existing baseline mechanism records the new measured counts;
the owned aggregate and target-package floors remain 85%, and denominator drift still
fails closed. No delegated authority is added. This database tier cannot execute the
ArcadeDB-backed document-field store: the separate same-source
`arcadedb_integration` package run measured 90.6%, recorded in
`docs/superpowers/verification/2026-10-21-paperless-document-file-types.md`.
These denominators are separate measurements and are never averaged or concatenated.
The database baseline is explicit non-regression debt, not an 85% package-coverage claim;
the live result does not establish whole-repository or native Docker coverage. Final
browser, mutation and publication evidence remains separately required.

**`internal/docfields` delegates to its live profile (operator's decision, 2026-12-05).** This
reverses the 2026-10-22 entry above, which added no delegated authority. That entry rested on
the database baseline as named debt. On this date the branch that added notes, the trash and
similar documents took the package from 1,169 to 1,330 statements. Almost all of the new code
reads and writes only through ArcadeDB, which the database tier cannot execute.

- **Measured:**
  - The same-source `arcadedb_integration` run measured 1,193/1,330 (89.6992%).
  - The unit run across `internal/...` and `cmd/aura`, with `-coverpkg` on the package, measured
    425/1,330 (31.95%).
  - `trash.go` and `notes.go` were at 0% in the unit run.
- **What changes:**
  - `scripts/coverage_package_policy.json` delegates the package to `arcadedb_coverage`.
  - Agent Memory gains a `docfields_live` suite and the hard-gated `docfields_package_coverage`
    scenario. The operability points stay at 10, with 2 for each package's coverage scenario.
  - Release readiness pins the third delegation and re-checks the scenario.
- **What this does not prove:**
  - No fake ArcadeDB server was written to raise the unit figure, because it would pin SQL text,
    not behaviour.
  - The live run was taken in a cloud container, not by the CI job.
  - The denominators stay separate and are never averaged.

### Documents detail and shared previews — measured 2026-10-22

The native Office browser/save probes in
`docs/superpowers/verification/2026-10-21-craft-office-browser.md` and
`2026-10-22-craft-office-save.md` establish Word DOCX/DOC/ODT/RTF, Grid XLS/ODS/CSV
and Deck PPTX imports. Shared preview dispatch uses those existing Craft apps and PdfCraft;
the superseded PDF/DOCX viewers are retired. Native dirty=false precedes host persistence,
so pending and failed writes remain guarded, retries retain bytes, and writes are serialized.
Converted Save As filenames remain visible. Tab changes preserve the mounted native draft.

`2026-10-21-code-preview-inventory.md` measured 262,144 source bytes expanding to 957,753
HTML bytes and 1,225,037 bytes to 4,475,241 HTML bytes (784 ms, excluding DOM layout).
Original-source previews therefore bound streaming reads at 256 KiB and syntax highlighting
at 65,536 UTF-16 code units/2,000 lines (8,192 per line), with explicit truncated/plain/binary
notices, complete-original copy for bounded text and original download for every size.
The existing lazy Shiki engine supplies common grammars; unsupported languages remain escaped
text. Canonical document file_type supplies the source/media routing fallback. Existing HTML
Source/Preview retains its opaque-origin sandbox, and incomplete srcdoc is never rendered.
The live code/media ingestion evidence confirms that indexed HTML/XML passages omit markup
and .db can contain SQLite bytes: indexed Content and original Preview remain separate tabs.

Detail reuses the routed result query and existing resizable panels, with current-result
previous/next across pages, Details/Content/History and mobile Preview. Metadata drafts track
only intended changes across ingest refresh; file Save and Save details are distinct. Label
creation uses existing APIs without resetting the form; failed lists remain explicit. These
measurements do not establish every Office import, legacy binary PPT support, arbitrary source
encodings, worst-case grammar latency, or the final rebuilt workspace's live acceptance.

### Saved-view deletion in navigation — measured 2026-10-22

The user reported a missing Delete action beside the pinned saved view. On the running
Documents workspace, `Navigazione documenti` contained the synthetic `UX study — Cedar archive`
link and zero buttons. Source inspection confirmed that deletion already exists in the saved-view
management screen, using the tenant-scoped DELETE API and ConfirmDialog, but the sidebar exposes
only links. Evidence: `docs/superpowers/verification/2026-10-22-saved-view-delete-gap.md`.

Expose a named, visible Delete action beside each pinned view in desktop navigation and its
mobile drawer, reusing the existing deletion API, mutation invalidation and confirmation UI.
Cancel sends no deletion; a server error retains the view and offers a visible retry. Success
removes only that saved configuration and refreshes views for the current identity, preserving
the current query and documents. This measurement establishes a discoverability gap, not a
missing server capability or a need for a second persistence path.

The first desktop and 390 px live runs of that action also measured a keyboard defect:
Cancel closed confirmation without returning focus to Delete. The existing ConfirmDialog
opens from an external button and has no Radix DialogTrigger reference. Reuse DialogTrigger
with `asChild` through an optional trigger slot in `web/src/components/ui/confirm-dialog.tsx`;
retain the existing safe initial Cancel focus and untriggered callers. A focused regression and
both live viewport runs must prove focus returns to the originating button after cancellation.

The subsequent native-trigger run passed desktop cancellation, Escape and deletion. On 390 px,
Escape dismissed both confirmation and its outer navigation drawer: Drawer's document keydown
handler ignored the inner modal's already-prevented event. `web/src/shell/Drawer.tsx` must respect
`event.defaultPrevented` before handling Escape/Tab, preserving its normal keyboard dismissal
when no nested component consumed the key. The nested-dialog regression retains the drawer and
returns focus to Delete; it must not replace the existing dialog or drawer focus mechanisms.

The 2026-09-07 backup check passed four restore planes and restored one real scheduled
memory archive into a disposable database. Temporal memory passed 11 mounted-MCP cases;
the six-query context comparison improved retention of direct evidence. Eighteen guided
Codex answers met their stated criteria. These bounded observations establish neither
universal quality nor production scale.

Deployment-dependent limits remain visible: native isolation differs from Docker
Desktop; stdio MCP is not automatically sandboxed; installer and mounted-server trust
must be accounted for; async work has a side-effect crash window; local volumes need
off-host protection; capability metadata is not a generation benchmark; and independent
answer acceptance is distinct from backend correctness. Implementation gaps remain gaps,
not silently weaker requirements.

Retired architectures are excluded: Neo4j memory, independent competing memory runtimes,
the old adaptive shadow control plane, the unused semantic-compaction rollout engine,
`Agent.md` profiles, file-backed MCP registry and Docker MCP launch kinds. The current
compaction, explicit reasoning projection and durable delegation described above remain
in scope. A future planner/executor hierarchy, provider-native subscription integration,
new graph-ranking policy or full transaction-time history needs a measured new contract.

Maintained references:

- [Architecture](docs/ARCHITECTURE.md) and [capabilities](docs/CAPABILITIES.md).
- [Backup and restore](docs/BACKUP-RESTORE.md) and [recovery evidence](docs/launch-validation-2026-09-07.json).
- [Memory graph validation](docs/memory-graph-validation.md), [retrieval validation](docs/memory-retrieval-validation.md) and [concurrent deletion](docs/memory-concurrent-delete-validation.md).
- [Document ingestion](docs/document-ingestion.md) and [corpus policy](docs/adr/0045-evaluation-corpora-licensing.md).
- [Release readiness](docs/release-readiness.md), [CI](.github/workflows/ci.yml) and [quality measurements](docs/aura-quality-snapshot.md).
