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

**Amended 2026-12-09 (operator).** The first bullet is replaced. Accounts are connected in
Gofer's own UI, shown inside the cockpit (section 10), not through a PIM-shaped `/admin` contract.
The operator's decisions, in order:
- Aura becomes the OIDC provider that signs people into Gofer (2026-12-07). Section 10
  supersedes this: under one origin, the edge asserts the identity.
- The mail opens inside the cockpit, never in its own tab ("assolutamente no", 2026-12-09).
- Gofer's front end is not rewritten ("no, non rifacciamo il frontend", 2026-12-09).
- Gofer lives at `/MailClient/` on the cockpit's origin (2026-12-09).

Goals 2, 3 and 7 and sections 1, 4 and 5 are amended to match.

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

**Goals amended 2026-12-09.** Goal 2: `/admin` keeps only the watch routes and the instance
routes (sections 4 and 5). Goal 3: the cockpit's PIM connect flows are not pointed at Gofer;
they stay on the PIM until it is removed (plan 4), and Gofer's accounts are connected in Gofer's
UI. Goal 7 is no longer the last plan: it is plan 2, designed in section 10.

## Non-goals

- ~~Moving OAuth tokens from the PIM to Gofer.~~ Withdrawn 2026-12-11 by the operator ("si fa
  la migrazione dal PIM, lì c'è già tutto e nessuno deve rifare niente"): see section 8.
- Designing the embedded mail UI in this spec. Goal 7 is settled; how it is built gets its own
  design after plans 1-4, when the managed Gofer it embeds exists.
- Upstreaming the managed-mode MCP to Gofer. It stays in the fork until it is proven; a PR
  upstream is offered afterwards.

## Anti-goals

- **Secrets in two places.** Aura keeps holding no mailbox token or password (today it holds
  none; the PIM holds them). Gofer holds them, encrypted (AES-GCM, `internal/mailauth/credential.go`).
- **A second day store.** The day view is never rebuilt from Aura-side copies of subjects or
  bodies; Aura's watch tables keep ids and verdicts only, as now (`0150_pim_watch.up.sql`).
- **A second mail UI (added 2026-12-09).** The cockpit does not rebuild Gofer's client over MCP,
  as it did for the CRM (`2026-12-05-crm-cockpit-view-design.md`): the operator refused it, and
  Gofer's client is the reason Gofer was taken.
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
- **Framing another app (added 2026-12-09).** LibreChat sends `X-Frame-Options: SAMEORIGIN` by
  default and documents `X_FRAME_OPTIONS=off` for an install embedded on another origin
  (`.env.example:113-115`); its MCP Apps controller writes a configured
  `frame-ancestors <origin>` and falls back to `DENY` when none is set
  (`packages/api/src/mcp/apps/controller.spec.ts:737-760`). Hermes frames nothing:
  `frame-ancestors 'none'` (`hermes_cli/webapp_page_policy.py:56`). Not needed in the end:
  under the cockpit's own origin (section 10), Gofer's stock `frame-ancestors 'self'` already
  admits the cockpit.
- **Identity to a shared MCP server.** LibreChat substitutes the user's id or passes the IdP token
  through headers (`{{LIBRECHAT_USER_ID}}`, `{{LIBRECHAT_OPENID_ACCESS_TOKEN}}`,
  `packages/api/src/utils/env.ts`), one connection per user. Hermes has static headers only.
  Aura's signed per-identity JWT is the stronger of these (a header with a user id is only as
  trustworthy as the network), and it is what the PIM already accepts: kept. Section 10 uses the
  same idea for the browser: the edge adds a signed assertion, never a bare user id.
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

**Amended 2026-12-09.** Settled by section 10:
- The browser reaches Gofer at `/MailClient/` on the cockpit's own origin, through Caddy, with no
  path strip.
- `GOFER_BASE_URL` carries that path.
- `/mcp`, its `.well-known` metadata and `/healthz` stay at Gofer's root, outside the path:
  only Aura dials them, so the recipe URL `http://aura-gofer:8090/mcp` is unchanged.
- `GOFER_TRUSTED_HOSTS` keeps only internal names (`aura-gofer:8090`). The browser's address
  follows the request (section 10, "Every address").
- Google's redirect is the relay.

Plan 2, Task 1 replaces the loopback base URL above on the lab VM.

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

**Amended 2026-12-09.** The account rows of this table are dropped: people connect accounts in
Gofer's own UI (section 10), which already has Google OAuth, Microsoft device code and IMAP
discovery (spike 1, Q5). Only `POST /admin/changes` and `POST /admin/items` stay, for plan 3. The
watch keys accounts by Gofer's own ids; whether it still needs the `{tenant}__{local}` form is
plan 3's call.

### 5. Provider apps are a hot setting

Gofer's clients stop being boot-time env only: `PUT /admin/providers/{provider}` (admin scope)
stores Aura's app in Gofer's system DB, sealed, and refreshes use it from then on (memory
`feedback_hot_setting_no_boot_snapshot`). Aura calls it when an admin saves an app and on boot.
Google's redirect is the relay; Microsoft's public client follows `pimprovider` rules
(`outlook.com` = `consumers`). Each grant records the client that minted it; when the provider's
client changes, older grants read as "needs re-link" in `status` (LibreChat's rule, above).

**Amended 2026-12-09.** Kept, on the instance secret of section 9, because Gofer still reads
`GOOGLE_OAUTH_*` and `MICROSOFT_OAUTH_*` at boot only and the operator saves the apps in the
cockpit. The relay redirect is no longer pushed: it is the fork's `GOOGLE_OAUTH_RELAY_URL`
(fork `630fc011`), a constant of the deployment. The PUT is the one `/admin` route plan 2 adds.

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

**Amended 2026-12-13: Gofer's rules engine sorts, and the tags carry no `Aura/` prefix
(operator).** This rests on a reading of the fork's code at `15f287bb`, not on a live run.
- **What Gofer's engine does.**
  - Conditions on from, to, cc, recipients, subject, `List-Id`, folder and flag colour, with
    contains, is, starts with, ends with and regular expressions. Conditions are ANDed in groups,
    and the groups are ORed.
  - Actions: move, archive, trash, spam, mark read, star, flag colour and `label`. `label` queues
    the same provider mutation as any other tag change.
  - Rules run on the server when the mail arrives, with no browser open, on Gmail, Outlook, IMAP
    and JMAP. They can also run on demand over mail already there, and every run is logged.
    (`internal/models/mail_rule.go`, `internal/storage/mail_rules_apply.go`,
    `internal/mail/mail_rules.go`.)
- **What it lacks.**
  - No model of any kind.
  - No time of day, alert, digest or push tied to a rule.
  - No condition on the body, on headers such as `Importance` or authentication results, or on
    "the person has written to this sender".
  - No MCP tool or API route for rules: only the session-authenticated settings UI
    (`/api/settings/rules/*`).
  - Rules stay inside Gofer: they are not pushed to Gmail filters, Outlook rules or Sieve.
- **The split.**
  - The person's fixed rules move to Gofer's engine and are edited in Posta's settings.
  - The tier and label tags are named `Ora`, `Oggi`, `Dopo` and the label's own name, with no
    `Aura/` namespace.
  - Aura keeps only what the engine cannot do: the ladder's rungs it cannot express (authentication
    failed, written to, provider category and importance, invitation), the decision model for
    mail no rule tagged (written through `tag_messages`), the alert cap, the "Orari" hours and the
    digest.
  - The cockpit's "Regole" tab goes away. The rules in `aura.pim_watch_rules` (sender or domain to
    tier and/or label) move to Gofer once, and any rule that Gofer's conditions cannot express is
    listed to the person before the move.
- **Open for plan 3:**
  - **Learned rules.** Today two corrections of the same sender, outside one 15-minute burst,
    write a rule by themselves (`internal/pimwatch/service_rules.go`). With no rules API in Gofer,
    Aura cannot write that rule. Plan 3 chooses between giving the fork an MCP or `/admin` route
    for rules (an upstream PR candidate) and dropping the learning.
  - **Mail a rule tagged.** How the watch recognises it, so the decision model leaves it alone: a
    tier tag already present in `/admin/changes` is the first candidate.
  - **Name clashes.** A name that collides with a label or category the person already has.

Does not prove: that every rule in `aura.pim_watch_rules` on the VM fits Gofer's conditions (not
counted yet), how fast a `label` action reaches Gmail and Outlook, or that an Outlook category
can be created, which needs `MailboxSettings.ReadWrite` (6b).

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

**Amended 2026-12-11: the accounts move, nobody re-links them (operator).** Measured that day on
the lab VM, reading only the `scope` field and counting files in the PIM's `/app/data`:
- **Three accounts:** one `google` (a FileDataStore `TokenResponse-user` with a refresh token), one
  `imap` (password, `ENC:` under the PIM's DataProtection keyring), one `microsoft365` (one MSAL
  cache, a plaintext file on Linux: `M365AuthenticationService.cs:200-205`).
- **Same clients.** The PIM's Google and Microsoft apps are Aura's (`internal/pimprovider`), the
  ones Aura pushes to Gofer (section 5). A refresh token works only with the client that minted
  it, so the move needs that push first.
- **Same owner key.** The PIM's tenant is the `sub` of Aura's token (`McpTenantClaims.cs`), which
  is also the Gofer user's subject (section 2). No mapping table.
- **Google's grant is narrower than Gofer's.** The PIM's token holds `gmail.readonly`,
  `gmail.send`, `gmail.compose`, `gmail.modify`, `calendar.readonly`, `calendar.events` and
  `contacts`. Gofer reads Gmail over IMAP with XOAUTH2 (`internal/providers/gmail.go`), which needs
  `https://mail.google.com/`, never granted to the PIM. Google does not widen a grant without the
  person. Calendar and contacts move and work; Gmail's mail needs one consent per account.
  Operator's call, same day: one click on Google's own consent screen, from a prompt in Posta.
  Rejected: a Gmail-API sync backend in the fork (no click, but a second mail backend kept away
  from upstream).
- **Microsoft's grant is narrower too.** The PIM asked for `Mail.Read`, `Mail.Send`,
  `Mail.ReadWrite`, `Calendars.ReadWrite` and `Contacts.ReadWrite`. Gofer also asks for
  `MailboxSettings.ReadWrite` and IMAP. Gofer stores `granted_scopes` per credential; whether its
  refreshes stay inside them is the first measurement of the Microsoft task.

**Who carries the secrets.** The PIM pushes each account straight to Gofer, once, through a Gofer
admin route on the compose network (`X-Gofer-Admin-Secret`, as section 9). Aura never sees a
token or a password, so the anti-goal holds. The export code lives in the PIM, which is retired
afterwards, and the import route is generic. Until retirement both sidecars hold the secrets,
which is already true while they run side by side.

The push is idempotent on (subject, the PIM's account id), through an import ledger in Gofer's
system DB:
- a rerun neither duplicates an account nor resets its sync;
- an account the person deleted in Posta is not imported again.

The import redeems the refresh token once with the pushed client. That gives the access token
Gofer stores, the granted scopes from the provider's own answer, and the provider's account id
(Google's `sub` from tokeninfo, Microsoft's `oid`).

The instance routes of section 9, `PUT …/providers/{provider}` and the import, live under
`/MailClient/instance/`, not `/MailClient/admin/`. That path is Gofer's admin UI, and Caddy
answers 404 for `/MailClient/instance/*`. An empty secret turns them off.

**What this does not prove.** The scopes were read on one appliance with one person's accounts.
Whether Microsoft's refresh works with the narrower grant, and whether Gofer reports a Gmail
account without the IMAP scope as "needs permission" rather than as a broken account, were not
measured: the migration tasks measure them first. Nor whether Google's tokeninfo returns `sub`
for a token minted without `openid`: Task 4 of plan 2 measures it before any code.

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

### 10. The mail inside the cockpit (added 2026-12-09)

Gofer's own UI is served at `/MailClient/` on the cockpit's origin, whatever address that is (IP,
domain or remote tunnel). The cockpit shows it in a "Posta" surface. This was measured in three
throwaway spikes on local Docker on 2026-12-09, with a mock IdP and Chromium. Their reports are
not in the repo, so the facts relied on here are copied below.

**Decisions, in order (operator, 2026-12-09).**
- Mail opens inside the cockpit, never in its own tab ("assolutamente no").
- Gofer's front end is not rewritten as the CRM's was ("no, non rifacciamo il frontend").
- Gofer on an origin of its own, with mail "LAN only" through the tunnel, was refused ("una pezza
  che fa cagare").
- Gofer under a path of the cockpit was accepted, knowing it shares the cockpit's origin (below).
- The path is `/MailClient` ("vai con /MailClient").

**Why a path, and what was measured (spike 3, base path).**
- An origin of its own carried several costs, which spike 2 measured or left open:
  - a certificate the frame cannot click through on IP installs;
  - a second tunnel hostname, plus Cloudflare Access inside a frame;
  - cookies shared across ports;
  - one `GOFER_BASE_URL` that cannot match every address of the cockpit.

  A path removes all of these.
- **How the fork learns the path.**
  - `GOFER_BASE_URL` accepts a path, and Gofer strips it once, in its outermost handler. The proxy
    passes the path through, so one URL is valid for the browser, for Aura's MCP client and for
    the audiences.
  - Gofer still routes as if it lived at `/`. URLs are translated at three choke points:
    1. response headers: `Location`, `HX-*`, `Refresh`, the `Set-Cookie` `Path` and the CSP
       `report-uri`;
    2. HTML, CSS and manifest bodies, through the `x/net/html` tokenizer;
    3. an external `basepath.js`, which wraps the browser's URL sinks (fetch, XHR, EventSource,
       history, the element setters, the service worker).
  - Measured: none of about 400 template URLs, 282 redirects and 10 cookies needed an edit.
    A codemod changes 112 JS sites.
  - `auth.Config.BaseURL` stays the origin, because about 80 call sites use it as one. A new
    `PublicURL` feeds the 6 link builders.
- **Measured working under the path, in the frame:**
  - sign-in, inbox, a message body in its nested frame, an attachment download;
  - a settings write, htmx partials, live updates (SSE), search;
  - the service worker scope, print, reload and deep links;
  - an IMAP account added from Gofer's wizard, then synced;
  - Outlook's device-code page;
  - Gmail's state carrying the prefixed callback.

  Of 1070 requests, none escaped the path unexpectedly. Not working yet: a reply quoting an inline
  image drops the image, probably the regex at `assets/js/app.js:20889` (inferred).
- **The prefix must not be a Gofer first segment.** `/mail` collides with 16 of Gofer's routes,
  measured. `/MailClient` collides with none (checked against every route pattern in `internal/`).
- **Guard for upstream merges.** A lint over `assets/js` fails on a new unwrapped navigation or
  path read: 112 hits upstream, 1 deliberate opt-out. An E2E crawl in Aura's Playwright suite sits
  behind a proxy whose fallback is a tagged 404, and asserts zero requests outside the path. Go
  table tests cover the rewrites.

**One origin, threat first.**
- **What is protected:** the cockpit and the person's identity in it.
- **From whom:** a bug in Gofer's own pages.
- **Why the frame cannot isolate:** Gofer now runs as the cockpit's code. Spike 3 measured its
  frame reading `parent.document` and the cockpit's localStorage, and calling the cockpit's API
  with the person's cookie. A sandbox without `allow-same-origin` kills Gofer, because CORP blocks
  its own scripts (measured).
- **What contains it:**
  - **A hostile mail body.** It runs in an opaque origin: `sandbox` without `allow-same-origin`
    (`internal/views/mailview.templ:1249`), with a strict CSP (`handler.go:2008`). This survives the
    path, measured.
  - **Every other route that serves bytes from a mail** (read on 2026-12-09): attachment download
    and preview, inline content, remote assets, message source, print, and avatars.
    - Each sends a CSP carrying `sandbox`, plus `nosniff`. Opened top level, its content still runs
      in an opaque origin.
    - `serveMailFile` (`mail_file_response.go`) also downgrades anything that is not a raster image
      to an `application/octet-stream` attachment.
    - Plan 2 pins this with a table test over those routes.
  - **Injected markup cannot run script.** Gofer's CSP is `script-src 'self'`, so no inline script
    and no inline handler.
  - **Injected htmx attributes cannot reach the cockpit's API.** Those attributes are the remaining
    gadget: they make requests without script.
    - `basepath.js` re-roots every root path that Gofer's code requests under `/MailClient/`, so it
      lands on Gofer.
    - It refuses an absolute same-origin URL outside the path.
    - The cockpit's API never receives a request from Gofer's code.
- **Accepted by the operator on 2026-12-09:** a real script bug in Gofer's own JS could act as the
  person in the cockpit.
- **No longer needed:** `GOFER_FRAME_ANCESTORS`. Gofer's stock `frame-ancestors 'self'` admits the
  cockpit.

**Sign-in: Aura asserts the identity at the edge (Claude's call, 2026-12-09).**
- **Why not OIDC.** With Aura as an OIDC provider (spike 1), the issuer is one fixed https URL
  that the browser and Gofer must both reach. On a cockpit reached by IP, domain and tunnel, no
  single issuer serves every address. The one-origin design makes this unnecessary: the cockpit's
  own session cookie (`Path=/`) already reaches `/MailClient/` (measured).
- **How it works.**
  - Caddy runs `forward_auth` to Aura for `/MailClient/*`.
  - Aura checks the session as `RequireAuth` does. It answers 200 with a short-lived first-party
    JWT in `X-Aura-Identity`: `sub` is the identity, the audience is Gofer's web, and it is signed
    by the key Gofer already verifies on `/mcp`. Caddy copies the header to the upstream.
  - A request without a session gets Aura's 401 or the redirect to the login page.
  - Caddy strips any client-sent `X-Aura-Identity` first; the signature makes a forged one useless
    anyway.
  - On the hop to Gofer, Caddy also drops the cockpit's `__Host-authula*` cookies with
    `header_up`, after `forward_auth` has read them. Gofer's server never holds the person's Aura
    session. This is the same rule as the `:8444` proxy (prd.md §13).
  - Minting reads the identity's profile from Postgres, and `forward_auth` fires on every asset,
    so Aura caches the assertion per identity and reissues it when less than 60 s remain.
- **Gofer's own admin.** A Gofer admin is not an Aura identity and owns no mailbox (section 9). In
  edge mode, a request whose Host is a loopback name skips the edge and keeps Gofer's own sign-in.
  That is the admin door plan 1 used: through an SSH tunnel to `127.0.0.1:8097`, for first-run
  setup and private-host policy exceptions. Every other request without an assertion gets 401.
- **The fork change.** In managed mode, a request carrying a valid assertion opens or rebinds the
  Gofer session to the user whose MCP identity has that `sub`, creating the user if missing
  (`EnsureExternalUser`).
- **Not built:** Aura's OIDC provider, the issuer migration, and the login-to-MCP identity mapping.
  Spike 1's reset-guard bug only bites with two OIDC issuers, which this design does not have.
- **To measure in plan 2, Task 1:**
  - Gofer's step-up re-auth (spike 2 saw "Sicurezza" ask for a new sign-in after 10 minutes)
    against an identity with no Gofer password;
  - the cost of a `forward_auth` call on every request, SSE included.

**Every address of the cockpit.** One `GOFER_BASE_URL` names one origin. Gofer's Origin and
Referer checks and its `PublicURL` links must instead follow the address the person used.
- **The rule.** In edge mode, the fork takes the public origin from the base URL's scheme plus the
  request's `Host`. Origin and Referer must equal it, and `PublicURL` is built from it, so the
  Google relay state names the right callback.
- **Why not a list.** An IP install with on-demand TLS cannot list its addresses in advance, so
  `GOFER_TRUSTED_HOSTS` is not used for this.
- **DNS rebinding** stays contained by the edge: a foreign host carries no Aura cookie, so
  `forward_auth` answers 401.
- **Loopback hosts** take `http`.

This was not measured in spike 3, which used one origin only. Plan 2 measures it on the VM, by IP
and through the tunnel.

**Gmail.** Google refuses to be framed: spike 2 measured `X-Frame-Options: DENY` and a 403.
- The fork changes Gmail's connect, reconnect and calendar-access controls to `target="_blank"`.
  The tab runs Google, then the relay, then Gofer. It lands on a page that posts on a
  `BroadcastChannel` and closes itself; the frame then refreshes its accounts.
- The relay (fork `630fc011`, `aura-connect` `b4e1cba`, live) gains one exact path:
  `/MailClient/auth/google/mailbox/callback`. The match stays exact, so it is never an open
  redirect.
- Outlook and IMAP stay in the frame.

**The cockpit surface.** "Posta" is a plain `<iframe src="/MailClient/">` with no `sandbox` and
`allow="clipboard-read; clipboard-write"`. Gofer's storage keys already carry a `gofer:` prefix;
the cockpit keeps its own keys out of that namespace.

**What this does not prove:**
- No Aura edge assertion ran; the spikes used a mock IdP.
- No real Google or Microsoft sign-in ran, and the prefixed relay was simulated.
- Not exercised: push, compose and send beyond one reply, and the calendar and contacts UIs.
- The body rewrite's performance was not measured.
- Only Chromium was used.
- An upstream merge through the guard has not been tried.

Plan 2 measures these on the lab VM, and prd.md records them then.

## Plans (each at most 6 tasks, each task a vertical slice checked live on the VM)

1. **Gofer serves Aura's identities.** Fork: Aura JWT verifier, user on first sight, MCP in
   managed mode. Aura: the `gofer` service and the recipe mount. Slice: the agent, as one
   identity, adds an IMAP account through `add_account` and reads its inbox; a second identity
   sees nothing of it.
2. **The mail inside the cockpit** (amended 2026-12-09: plans 2 and 5 merged; section 10).
   1. **The base path.**
      - Fork: the path, the codemod and its guard, and the mail-file header table test.
      - Plan 1's minors, in a separate commit.
      - Slice: the agent still reads mail, and `/MailClient/` renders under the path through the
        loopback admin door.
   2. **Signed in by the edge.**
      - Fork: edge mode.
      - Aura: the assertion endpoint with its cache, Caddy's route, compose.
      - Slice: the person opens `/MailClient/` by IP and through the tunnel and is signed in as
        their identity.
   3. **"Posta" in the cockpit.** The surface's frame, the inline-image fix and the escape crawl.
      Slice: an IMAP account is added from the frame.
   4. **Gmail.** The provider-app PUT (section 5), the relay's `/MailClient` path, and `_blank` with
      the closing landing. Slice: Gmail linked from the frame, then read by the agent.
   5. **Outlook and the closing run,** with no code if the device code already uses the pushed
      app.

   The plan 1 minors carried in that plan's closing status go into the task whose files they
   touch.
3. **The day as tags.** Fork: `/admin/changes` and `/admin/items`. Aura: the watch writes tags.
   Slice: a mail to the operator's own address arrives tagged, and shows in Gmail.
4. **Risk, consent and retirement.** Full risk, consent and draft rows; approval cards on a send;
   the PIM removed.
5. ~~The mail inside the cockpit~~ merged into plan 2 on 2026-12-09. Of the candidates listed
   here, spike 1 found that stock Gofer refuses a base path, and spike 3 taught the fork one, so
   the path under the cockpit's origin is section 10. The operator refused the cockpit-native view.

**Amended 2026-12-09:** plan 4 also removes the cockpit's PIM connect flows, since Gofer's
accounts are connected in Gofer's UI.

## What this design does not settle (left to the builder)

- The managed-mode dispatch technique for tools (section 3).
- The exact tag names and how a correction is told apart from the person's own tagging.
- How `/admin/changes` derives its cursor from Gofer's store (message id and received time, or a
  change journal), as long as it meets §5.1: never an empty cursor, a provider failure is an error,
  `resetRequired` when the cursor is gone.
- Whether Gofer's own setup screen and invitation flow stay reachable in Aura's deployment.
