# Gofer replaces the PIM: Aura connects the accounts, Gofer holds them (2026-12-02)

## Intent

Aura's mail, calendar and contacts move from the PIM sidecar (`aura-pim-mcp`, a .NET fork) to
Gofer (`cristianadrielbraun/gofer`, Go, MIT, fork `chetto1983/gofer`). The operator gains a
professional mail client inside Aura and a 65-tool MCP server, and drops a fork that duplicated
what Gofer already covered (CLAUDE.md, "search the ecosystem for the whole need first").

Two things stay as they are for the person:

- **Accounts are connected from Aura's cockpit,** with Aura's own provider OAuth apps and the
  `aura-connect` relay redirect. Nobody signs in inside Gofer to add a mailbox.
- **"La mia giornata"** (the mail watch: Adesso / Oggi / Dopo and the person's labels) becomes
  Gofer tags. Gofer already has per-account tags that sync to Gmail labels, Outlook categories
  and IMAP keywords; the day is those tags, not a second store.

## Goals

1. One Gofer sidecar, `GOFER_AUTH_MODE=managed`: every Aura identity is a Gofer user with its own
   database, the same isolation the PIM gives today with its `{tenant}__{account}` ids.
2. Gofer accepts Aura's per-identity JWT on `/mcp` and on a new `/admin` API, the way the PIM does
   (`sub` = the user). The Gofer user is created the first time Aura's token names it.
3. The cockpit's connect, repair and remove flows keep working through Aura's existing forwarding
   layer (`internal/agui/connect_pim_api.go`, `connect_pim_account_api.go`), pointed at Gofer.
4. The mail watch reads new mail and events from Gofer and writes its verdicts as Gofer tags.
5. Aura mounts Gofer as a built-in recipe, with its risk, consent and draft rows.
6. The PIM is removed once Gofer passes the E2E on the lab VM.
7. **The mail is embedded in Aura's UI** (operator, 2026-12-02): the person reads and writes mail
   inside the cockpit, as the same identity, with no second sign-in. It is the last plan, and it
   gets its own design once plans 1-4 are live (below).

## Non-goals

- Moving OAuth tokens from the PIM to Gofer. The person re-links each account once (three today).
- Designing the embedded mail UI in this spec. Goal 7 is settled; how it is built gets its own
  design after plans 1-4, when the managed Gofer it embeds exists.
- Upstreaming the managed-mode MCP to Gofer. It stays in the fork until it is proven; a PR
  upstream is offered afterwards.

## Anti-goals

- **Secrets in two places.** Aura keeps holding no mailbox token or password (today it holds
  none; the PIM holds them). Gofer holds them, encrypted (AES-GCM, `internal/mailauth/credential.go`).
- **A second day store.** The day view is never rebuilt from Aura-side copies of subjects or
  bodies; Aura's watch tables keep ids and verdicts only, as now (`0150_pim_watch.up.sql`).
- **One container per identity.** Rejected below.

## What exists today

### Aura

- **Provider apps:** `aura.pim_provider_app` (`0131_pim_provider_app.up.sql`), Google with a sealed
  secret, Microsoft as public clients (`microsoft365` with a tenant, `outlook.com` always
  `consumers`), rules in `internal/pimprovider/rules.go`. Edited by an admin at runtime
  (`PUT /api/connect/pim/providers/{provider}`) and injected into each account create
  (`internal/agui/connect_pim_inject.go`).
- **Connect flows,** all forwarded to the PIM's `/admin` with the identity's bearer
  (`forwardPIM`, `connect_pim_api.go:312-373`): accounts list/create/delete/status, Google start,
  logout, Microsoft device start/status/cancel, discover, verify, provider-config PATCH.
- **Google relay:** the PIM builds the auth URL with redirect
  `https://chetto1983-aura-connect.pages.dev/google/callback/` and a `state` carrying the return
  base; the relay sends the browser to `<cockpit>/admin/auth/google/callback`, which Aura serves
  publicly and forwards to the sidecar (`connect_pim_api.go:212-247`).
- **Auth to the sidecar:** a JWT from Aura's OAuth server, split-horizon audiences
  (`compose.yaml:1401-1422`), a 15-minute grant per identity renewed every 5 minutes
  (`cmd/aura/mcp_first_party_grants.go`).
- **Mail watch:** `internal/pimwatch`, scheduler tasks `pim_watch` and `pim_digest`. It calls
  `POST /admin/changes` (cursor pages) and `POST /admin/items` (`internal/pimwatch/client.go`), the
  contract of `docs/superpowers/specs/2026-10-31-mail-calendar-watch-design.md` §5.1. Verdicts:
  tier from the rule ladder (`ladder.go`), optional label from the decision model
  (`watcher_decide.go`), per-account cloud consent (`0153_pim_watch_decide.up.sql`).
- **Recipe:** `internal/mcp/manager/catalog.go:47-69`; risk rows for 29 PIM tools
  (`internal/agent/mcptools/bridge_risk.go:41-93`), consent destinations
  (`internal/consent/destinations.go:30-43`), draft target (`internal/messagedrafts/validation.go`).

### Gofer (fork at `5ed4595`)

- **Modes:** personal, open, managed (`internal/auth/mode.go`). Managed is "very much WiP"
  (README): a system DB plus one database per user (`storage.AccountRouting`), users created by
  invitation only; OIDC login signs in identities already linked, with no auto-provisioning
  (`internal/auth/generic_oidc_identity.go:18-27`).
- **MCP is off in managed mode:** `mcpEnabled()` is `userStorage == nil`
  (`internal/handler/mcp.go:54`), so `/mcp` answers 404. The tools call personal-mode handler
  functions directly (`mcpInvoke`) and read `h.db` in about 40 places; managed mode serves the same
  handlers through wrappers that bind the user's database (`user_storage.go` `private(...)`,
  `user_message_mutations.go:146`), or through `handleUser*` variants for accounts, calendar,
  contacts and sync.
- **MCP tokens** are Gofer's own (`mcp_tokens`, Settings or Gofer's OAuth server); no external
  issuer is accepted.
- **OAuth clients are global,** read from env at boot (`internal/mailauth/service.go:45-75`); no
  client is stored per account, so a refresh token works only with the client that minted it.
  Google's redirect is `<GOFER_BASE_URL>/auth/google/mailbox/callback`; Microsoft has a built-in
  public client with device code, tenant from `MICROSOFT_OAUTH_TENANT` (default `common`).
- **No API takes an externally obtained token.** `add_account` (MCP) and `POST /api/accounts` take
  IMAP/JMAP passwords only.
- **One grant covers mail, calendar and contacts** for Google and Microsoft
  (`internal/mailauth/oauth.go:12-68`).
- **Tags** are per account (`labels`, `message_labels`, `label_mutation_queue`), synced to Outlook
  categories, IMAP keywords and Gmail labels; MCP `tag_messages` creates a missing tag.
- **New mail** is published internally as `new-mail` events with sender, subject and preview
  (`internal/mail/sync.go:1440-1460`); outsiders reach them only through the browser SSE
  `GET /api/events`.

Measured on the lab VM (2026-12-02, `docs/superpowers/verification/2026-12-02-gofer-mcp-vm-trial.md`):
Aruba IMAP, CalDAV and CardDAV green after five fork fixes; scope-filtered `tools/list`.

## Ecosystem search

Done on 2026-12-01 for the whole need ("web client for mail + calendar + contacts over the Gmail
and Graph APIs, multi-user"): Gofer covers it, which is why this spec exists. The PIM fork and the
MailCraft spec were the cost of not searching first (CLAUDE.md). No other candidate was taken
further; Zero was evaluated and left (memory `project_zero_mail_client_evaluated`).

## LibreChat / Hermes

Read at LibreChat `bb99552` and hermes-agent `208a7834`. Neither has a native mailbox
integration; both have the pieces this design needs.

- **Who owns the OAuth client.** LibreChat lets the admin configure a client per MCP server in
  `librechat.yaml` (`packages/data-provider/src/mcp.ts`), falling back to dynamic registration. It
  records whether a grant came from the configured client and **forces a re-link when the
  configured client changes** (`packages/api/src/mcp/oauth/handler.ts`). Taken: Aura's provider
  apps are that admin-configured client, and Gofer marks a grant minted by an earlier client as
  needing a re-link instead of failing refreshes (section 5), because a refresh token works only
  with its own client.
- **Token storage and refresh.** LibreChat keeps access, refresh and client rows per user,
  encrypted, and refreshes under an optimistic lock so two refreshes never overwrite each other
  (`packages/api/src/mcp/oauth/tokens.ts`). Gofer already encrypts and serialises per account
  (`internal/mailauth/user_credentials.go`); the builder keeps that guarantee when the watch and
  the agent use one account at once. Hermes keeps tokens as plaintext files for a single owner
  (`tools/mcp/oauth.py`): left.
- **Background runs.** LibreChat's scheduled runs use stored OAuth only when it refreshes without
  the person (`packages/api/src/schedules/README.md`). Taken: the watch never prompts; a grant
  that cannot refresh is reported as needing a re-link, which the cockpit already shows
  ("Ricollega").
- **Identity to a shared MCP server.** LibreChat substitutes the user's id or passes the IdP token
  through headers (`{{LIBRECHAT_USER_ID}}`, `{{LIBRECHAT_OPENID_ACCESS_TOKEN}}`,
  `packages/api/src/utils/env.ts`), one connection per user. Hermes has static headers only.
  Aura's signed per-identity JWT is the stronger of these (a header with a user id is only as
  trustworthy as the network), and it is what the PIM already accepts: kept.
- **New mail and labels.** Hermes polls IMAP every 15 s (`plugins/platforms/email/adapter.py`),
  receives Graph change notifications (`gateway/platforms/msgraph_webhook.py`) and labels through
  `gmail_modify`; its triage skill reads and drafts only. Gofer already syncs with IDLE, JMAP push
  and Outlook webhooks, so the watch reads Gofer's store rather than any provider directly, and
  labels go through Gofer's tag sync rather than provider calls from Aura.

## Approaches

### Who holds the mailbox credentials

- **A. Gofer holds them, Aura drives Gofer's flows with Aura's apps.** (Picked.) Aura pushes its
  provider apps to Gofer; the cockpit starts and polls Gofer's flows through `/admin`. One store
  of secrets, encrypted, refreshed by the process that uses them.
- **B. Aura runs OAuth and imports tokens into Gofer.** Rejected: secrets in two places, Aura
  starts holding tokens it holds none of today, and Gofer still needs the same client to refresh.

### Multi-user

- **A. One managed Gofer, Aura identity = Gofer user.** (Picked by the operator, 2026-12-02.) Same
  model as the PIM today. Cost: the fork enables MCP in managed mode and accepts Aura's JWT.
- **B. One personal Gofer per identity.** Rejected: about 40 MB and one container per person on an
  appliance, and updates multiply.
- **C. Single user for now.** Rejected: it is redone the day a second person arrives.

## Design

### 1. Deployment

A `gofer` service in `compose.yaml` beside the PIM during the migration: the fork's image pinned
by digest, `GOFER_AUTH_MODE=managed`, a named volume, `GOFER_SECRET_KEY` from the appliance's
secrets, no host port beyond loopback, reached by Aura as `http://gofer:8090`
(`AURA_GOFER_URL`). The PIM is removed in the last plan.

**Gofer's Host check, measured 2026-12-02 (plan 1, Task 1).** The service is `aura-gofer`, and Aura
dials it as `http://aura-gofer:8090`. Gofer's guard trusts only the `GOFER_BASE_URL` origin, plus
loopback names on the same port (`internal/httpguard/config.go`), so it answered that Host with 421.
`GOFER_BASE_URL=http://aura-gofer:8090` cannot be used: in managed mode a plain-HTTP base URL must
be an IP address, even with `GOFER_ALLOW_INSECURE_LAN`, so Gofer refused to start. Both were
measured on the fork's own server in a test, not yet on the VM.

The operator chose the fix on 2026-12-02. The fork adds `GOFER_TRUSTED_HOSTS`, extra `host:port`
values that only the Host check accepts; the Origin and Referer checks still trust only the base
URL. The deployment sets:
- `GOFER_BASE_URL=http://127.0.0.1:8097`, the loopback published port, so
  `GOFER_ALLOW_INSECURE_LAN` is not set;
- `GOFER_TRUSTED_HOSTS=aura-gofer:8090`.

**The threat.** The Host check defends Gofer's cookie sessions against DNS rebinding. A rebinding
page cannot make a browser send `Host: aura-gofer`, a single-label name that is not in public DNS.
The port is bound only to the VM's loopback.

**What this does not prove:** which base URL a browser and Google's redirect need. That is settled by
plans 2 and 5.

### 2. Aura's token is the identity

Threat first (CLAUDE.md): the check protects every identity's mailbox from calls made as another
identity; the attacker is a caller on the compose network or a model tool call; what already
contains it is that only Aura's OAuth server can mint a token Aura's sidecars accept, and the
model's box has no route to the sidecar network.

Gofer verifies Aura's JWT on `/mcp` and `/admin`: issuer and JWKS from Aura's metadata (the PIM's
`compose.yaml:1401-1422` settings, split-horizon audiences included), scopes from the token. The
`sub` maps to a Gofer user; on first sight Gofer creates it (managed mode's user record and
database), because Aura, not Gofer, is where identities are made. Gofer's own MCP tokens keep
working for a client outside Aura.

Scopes: Aura's grant carries the Gofer scopes the recipe needs (`mail.read`, `mail.send`,
`calendar.*`, `contacts.*`, `accounts.manage`, `settings`), so the scope-filtered `tools/list`
shows the agent only what its grant allows.

### 3. MCP in managed mode

`mcpEnabled()` becomes true in managed mode. A tool's handler call goes through the managed
routing, so it gets the same user binding and file pinning as the web request would
(builder's choice: dispatch by method and path through the managed mux, or resolve the wrapped
handler per route). Every direct `h.db` read in a tool goes through `withUserDB`. The existing
tool tests run in both modes.

### 4. Gofer's `/admin` API keeps the PIM's contract

The fork adds `/admin` with the PIM's paths and JSON shapes, so Aura's forwarding layer, the
cockpit and `internal/pimwatch` change only their base URL:

| PIM route Aura calls | Gofer behaviour |
|---|---|
| `GET/POST /admin/accounts`, `DELETE /admin/accounts/{id}`, `GET .../status` | the user's accounts; `linked` from the stored grant |
| `GET .../google/start` | auth URL with the relay redirect and the PIM's `state` format |
| `GET /admin/auth/google/callback` | exchange with the app's secret and PKCE, store the grant |
| `POST .../auth/start`, `GET .../auth/status`, `POST .../auth/cancel` | Microsoft device code with the pushed public client and tenant |
| `POST /admin/discover`, `POST .../verify`, `PATCH .../provider-config` | IMAP/SMTP discovery, a connection test, a password change verified before it is stored |
| `POST .../logout` | drop the grant, keep the account |
| `POST /admin/changes`, `POST /admin/items` | the watch contract §5.1, from Gofer's message and event store |

Account ids keep the PIM's `{tenant}__{local}` form, so `pimprovider.AccountName` and the watch's
keys stay valid. Where the PIM's shape and Gofer's model disagree, the builder records it in the
plan and the PIM's shape wins unless Aura's caller is changed in the same task.

### 5. Provider apps are a hot setting

Gofer's clients stop being boot-time env only: `PUT /admin/providers/{provider}` (admin scope)
stores Aura's app in Gofer's system DB, sealed, and refreshes use it from then on (memory
`feedback_hot_setting_no_boot_snapshot`). Aura calls it when an admin saves an app and on boot.
Google's redirect is the relay; Microsoft's public client follows `pimprovider` rules
(`outlook.com` = `consumers`). Each grant records the client that minted it; when the provider's
client changes, older grants read as "needs re-link" in `status` (LibreChat's rule, above).

### 6. The day as tags

**The tag is the day** (operator, 2026-12-02, option A over "the day stays in Aura and tags
mirror it"). The person sees and corrects the day as tags, in Gofer and in Gmail and Outlook;
Aura keeps ids and verdicts only as the watch's memory (alert cap, digest, learning).

The watch keeps its brain in Aura: the rule ladder, the decision model, the cloud consent, the
alert cap and the digest. Its output becomes Gofer tags on the message: one for the tier and one
for the decided label, in a namespace the person recognises (builder proposes the names, for
example `Aura/Ora`, `Aura/Oggi`, `Aura/Dopo` and `Aura/<label>`). Gofer syncs them to the
provider, so the day shows in Gmail and Outlook too. A correction is a tag change made by the
person; the watch reads it back as its correction signal, which therefore needs tag changes in
the `/admin/changes` feed.

**The person's labels keep today's rules** (operator, 2026-12-02; cockpit "Etichette",
`web/src/governance/mailWatch/`): each label has a name, a level (Ora / Oggi / Dopo, or none), a
description that is the only thing the decision model reads, and Tieni / Scarta. These stay
Aura's catalogue, edited in the cockpit as now; each label is one Gofer tag of the same name.
"Scarta" keeps its meaning (the mail leaves the day, the digest counts it). The "Regole" and
"Orari" tabs stay Aura's too. Whether some of this later moves onto Gofer's own rules engine
(`internal/mailrules`) is looked at in plan 3, not assumed.

Calendar verdicts stay in Aura: Gofer tags attach to messages only. "Apri la giornata" stays in
the cockpit until plan 5 brings the mail inside Aura, then becomes the mail view filtered by the
day's tags.

### 7. The recipe

`recipe:mail` (Gofer) in `catalog.go`, first-party, with rows for every Gofer tool in the risk
table, the consent destinations (`send_message`, `reply_to_message`, `forward_message`,
`respond_to_event`, event writes with guests) and the draft target. `move_messages` is tiered
destructive like the PIM's `move_email`. The fallback table in the trial file is the starting
point.

### 8. Migration and retirement

Both sidecars run until Gofer passes the E2E. The cockpit switches its connect flows to Gofer in
one plan; the person re-links each account. The watch's cursors restart from now. Then the PIM
service, recipe rows, provider-app injection paths that only it reads, and the `aura-pim-mcp`
fork references are removed.

### 9. Calls settled after the builder check (Claude's calls, for the operator to check)

- **Scopes and the instance credential.** Aura's grant carries one scope, `mcp:tools`, with a UUID
  `sub` (`internal/webauth/mcp_oauth_first_party.go:87`). Gofer maps it to the full set of a
  user's own scopes, account management included. Threat first: the harm is the model removing or
  changing an account; the attacker is a model tool call; Aura's gateway already contains it,
  because `remove_account`, `update_account` and `set_account_services` are tiered destructive in
  the recipe and need the person's approval. No per-resource scopes are added to Aura's OAuth
  server. The instance-wide routes (`PUT /admin/providers/{provider}`, user deletion) take a
  shared secret on the compose network (`AURA_GOFER_ADMIN_SECRET`, generated at install like the
  other sidecar secrets), never a person's token, because at boot there is no identity and in
  managed mode a Gofer admin owns no mailbox (`internal/storage/account_routing.go:125,305`).
- **Sync latency.** In managed mode Gofer keeps IDLE and one-minute polls only for owners with a
  browser open, and polls everyone else every 5 minutes (`internal/mail/user_imap_background.go:29-34`).
  The fork counts an account with the watch on as online for its inbox, so "Adesso" is bounded
  by the watch interval (5 minutes minimum, as today) and not by two 5-minute polls in a row. Cost:
  one IDLE connection per watched inbox; measured in plan 3.
- **The ladder's signals.** The ladder reads `bulk`, `providerCategory`, `providerImportant`,
  `authFailed`, `writtenTo` and `invitation` (`internal/pimwatch/ladder.go:152-160`). Gofer stores
  `List-Id` and Gmail label ids but not `List-Unsubscribe`, `Precedence`, `Importance` or
  `X-Priority`, and nothing computes `writtenTo`. The fork's sync stores those headers and computes
  `writtenTo` from To/Cc against the account's addresses, so the ladder keeps every rung; a weaker
  ladder would have to win again under BASELINE OR DROP. The change is generic enough to offer
  upstream.
- **Providers.** Gofer holds Aura's three apps under Aura's names (`google`, `microsoft365`,
  `outlook.com`); each grant records the app that minted it, which is also what the re-link rule
  of section 5 needs. `ics` maps to a Gofer calendar subscription (`subscribe_calendar`); `json`
  is dropped (no account on the lab VM uses it). An IMAP account created through `/admin` runs
  DAV discovery and attaches CalDAV and CardDAV when found, as `set_account_services` did for Aruba.
- **Identity deletion.** Deleting an Aura identity deletes its Gofer user, its mailboxes' local
  data and its grants, through the instance route above (anti-goal: secrets in two places).
- **Account ids.** Gofer's ids are opaque and reserved after deletion
  (`account_routing.go:300-303`). `/admin` keeps the PIM's `{tenant}__{local}` form as the
  external id and stores the mapping; the plan records which side generates it.

## Plans (each at most 6 tasks, each task a vertical slice checked live on the VM)

1. **Gofer serves Aura's identities.** Fork: Aura JWT verifier, user on first sight, MCP in
   managed mode. Aura: the `gofer` service and the recipe mount. Slice: the agent, as one
   identity, adds an IMAP account through `add_account` and reads its inbox; a second identity
   sees nothing of it.
2. **Accounts from the cockpit.** Fork: `/admin` accounts, Google relay, Microsoft device code,
   provider-app PUT. Aura: the forwarding layer pointed at Gofer. Slice: Gmail, Outlook and Aruba
   linked from the cockpit, read by the agent.
3. **The day as tags.** Fork: `/admin/changes` and `/admin/items`. Aura: the watch writes tags.
   Slice: a mail to the operator's own address arrives tagged, and shows in Gmail.
4. **Risk, consent and retirement.** Full risk, consent and draft rows; approval cards on a send;
   the PIM removed.
5. **The mail inside the cockpit** (goal 7), with its own design. The candidates to weigh then:
   Gofer's web UI served under the cockpit's origin through Aura's reverse proxy, signed in as the
   identity (Aura as Gofer's OIDC provider, or the proxy asserting the identity Gofer already
   trusts from section 2); the same in an embedded frame; or a cockpit-native mail view over
   Gofer's API. The first reuses Gofer's whole client and is the one to measure first.

## What this design does not settle (left to the builder)

- The managed-mode dispatch technique for tools (section 3).
- The exact tag names and how a correction is told apart from the person's own tagging.
- How `/admin/changes` derives its cursor from Gofer's store (message id and received time, or a
  change journal), as long as it meets §5.1: never an empty cursor, a provider failure is an error,
  `resetRequired` when the cursor is gone.
- Whether Gofer's own setup screen and invitation flow stay reachable in Aura's deployment.
