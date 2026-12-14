# The mail inside the cockpit. Implementation plan (plan 2 of the Gofer migration)

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** a person opens "Posta" in the cockpit and uses Gofer's own UI at `/MailClient/` on the
cockpit's origin. This works whatever address they reached the cockpit by (IP, domain or remote
tunnel), and they are signed in as their Aura identity with no Gofer password. The accounts the
PIM already holds are there without being linked again; Gmail asks for one click, because its
mail needs a permission the PIM never had (spec section 8, amended 2026-12-11). New accounts are
connected in Posta.

**Architecture:**
- **Fork (`chetto1983/gofer`, branch `aura`).** It gains:
  - a base path: Gofer strips it once and rewrites URLs in headers, in HTML/CSS bodies and in a
    browser shim. `/mcp` and `/healthz` stay at the root.
  - an edge mode: every browser request carries a signed `X-Aura-Identity` assertion that binds the
    Gofer session to the Aura identity, and the public origin follows the request's host;
  - Gmail's consent in a new tab;
  - a hot provider-app route, and an account import route, both behind the admin secret.
- **PIM (`chetto1983/aura-pim-mcp`).** A one-way push of its accounts into Gofer's import route,
  which dies with the PIM.
- **Aura.**
  - Caddy routes `/MailClient*` through `forward_auth` to a new Aura endpoint, which mints the
    assertion with the first-party issuer that already signs Gofer's MCP tokens.
  - The cockpit gains a "Posta" surface: a plain iframe.
  - Aura pushes its provider apps to Gofer.

**Tech Stack:**
- Go: Aura and the fork; the fork uses `golang.org/x/net/html` and `coreos/go-oidc/v3`.
- Caddy 2: `forward_auth`.
- React 19 and i18next: the cockpit.
- Playwright: the escape crawl.
- Docker Compose and GHCR.

**Spec:** [docs/superpowers/specs/2026-12-02-gofer-replaces-pim-design.md](../specs/2026-12-02-gofer-replaces-pim-design.md),
section 10 (and sections 1, 4 and 5 as amended on 2026-12-09). Read section 10 first.

**Spike sources:** the reference implementation measured on 2026-12-09 is kept in
`D:/tmp/gofer-basepath-spike/`:
- `src/basepath.go`, `src/basepath.js`, `src/sw.js`;
- `fork.diff`;
- `01-codemod-js.sh` and `60-guard.sh`;
- `40-escapes.sh` and `Caddyfile`;
- `report.md`.

It is a starting point, written without tests. Every piece taken from it gets its tests in the
task that lands it.

## Global Constraints

**Names, exact**
- **Path:** `/MailClient`, case as written. `/MailClient` (no slash) answers 308 to `/MailClient/`.
- **Stay at Gofer's root, outside the path:**
  - `/mcp` and `/mcp/`;
  - `/.well-known/oauth-protected-resource*` and `/.well-known/oauth-authorization-server*`;
  - `/healthz`.

  The recipe URL `http://aura-gofer:8090/mcp` and its audiences are unchanged.
- **Fork env:**
  - `GOFER_BASE_URL` may carry the path;
  - `GOFER_EDGE_IDENTITY_HEADER=X-Aura-Identity`;
  - `GOFER_EDGE_IDENTITY_AUDIENCE=http://aura-gofer:8090/MailClient/edge`;
  - `GOOGLE_OAUTH_RELAY_URL` (fork `630fc011`);
  - `AURA_GOFER_ADMIN_SECRET`, read by the fork as `GOFER_ADMIN_SECRET`.
- **Aura:**
  - the endpoint `GET /api/mail/edge-identity` answers 204 with header `X-Aura-Identity: <jwt>`;
  - the edge audience is `http://aura-gofer:8090/MailClient/edge`.
- **Relay path added:** `/MailClient/auth/google/mailbox/callback`, matched exactly.
- **Cockpit surface:** `posta`, labelled "Posta" in `it` and "Mail" in `en` (operator, 2026-12-11). The frame is
  `<iframe src="/MailClient/" allow="clipboard-read; clipboard-write">`, with no `sandbox`.

**One origin (operator, 2026-12-09; spec section 10)**
- Gofer runs as cockpit code. The containment is mandatory:
  - the opaque message-body sandbox, the mail-file CSP `sandbox` plus `nosniff`, and Gofer's
    `script-src 'self'` stay untouched;
  - `basepath.js` re-roots root paths under `/MailClient/` and refuses an absolute same-origin URL
    outside it;
  - Caddy drops the `__Host-authula*` cookies on the hop to Gofer.
- **Edge mode:**
  - a browser request without a valid assertion gets 401;
  - the exceptions are `/mcp` (bearer) and `/healthz`;
  - a request whose Host is a loopback name skips the edge and keeps Gofer's own sign-in, which is
    the admin door.

**Fork rules** (`D:/tmp/gofer-mcp/CONTRIBUTING.md`)
- Commit titles are one plain imperative sentence, with no AI attribution.
- Every fix has a test, using invented data only.
- Every new env var is documented in `.env.example` and `docs/`.
- Work in WSL at `/mnt/d/tmp/gofer-mcp`, with `export PATH=/usr/local/go/bin:$PATH GOTOOLCHAIN=go1.27.3`.
- The upstream IDLE `-race` failure is not ours (memory `reference_gofer_fork_race_suite`).
- The controller pushes the branch and tags after each task review, continuing from
  `v0.25.0-aura.7`.

**Aura rules**
- Commits go on `master`, by pathspec from WSL:
  `LEFTHOOK_BIN=$HOME/go/bin/lefthook git -c core.hooksPath=.git/hooks commit -F <msg> -- <paths>`.
  Never amend, never `--no-verify`, never stage a peer's file.
- A byte change to `compose.yaml` or `caddy/*` is followed by `make payload-manifest`, as its own
  commit.
- The Gofer image is pinned by tag and digest, resolved at landing
  (`docker buildx imagetools inspect`).
- Go tests are run per task with `go test -race -count=1 -run '<names>' ./<pkg>/` in WSL. Web tests
  follow memory `reference_web_tests_windows_go_tests_wsl`.

**Docs first** (CLAUDE.md)
- Before writing the Caddy block, read Caddy's `forward_auth` and `header_up` pages
  (https://caddyserver.com/docs/caddyfile/directives/forward_auth,
  https://caddyserver.com/docs/caddyfile/directives/reverse_proxy#headers). Cite them in the
  Caddyfile comment.

**Live, every task** (CLAUDE.md)
- Push, then the VM updates through its updater on the operator's click. Never update by hand.
- The behaviour is driven on the lab VM with the operator's own account (`D:\Aura\.env.google`,
  never printed).
- The verification file is
  `docs/superpowers/verification/2026-12-09-gofer-mail-inside-the-cockpit.md`.
- Then stop and evaluate with the operator.
- Writes go to the operator's own addresses or to GreenMail, tagged `[aura-misura]`, and are
  deleted afterwards.
- `mail` is disabled again at the end of each run unless the operator says otherwise.
- Coordinate VM use and pushes with peer sessions.

## Review Focus

1. **Signing out of Aura while "Posta" is open.** The next Gofer request must not be served, even
   though `gofer_session` is still in the jar.
   - Through Caddy, `forward_auth` answers with Aura's own 401 or 302.
   - Straight to Gofer, the missing assertion gives 401.
   → Task 2, `TestEdgeModeRefusesSessionWithoutAssertion`, and live.
2. **Two identities, one after the other, in one browser.** The session rebinds to the new `sub`
   and never shows the previous person's mail. → Task 2,
   `TestEdgeAssertionRebindsSessionToNewSubject`.
3. **One cockpit, two addresses** (IP page and tunnel page). A write whose Origin names the other
   address is refused; Origin equal to the request's host passes. → Task 2,
   `TestEdgeModeOriginMustMatchRequestHost`.
4. **A forged, foreign or expired assertion** is refused, and Caddy strips a client-sent header.
   → Task 2, `TestEdgeAssertionRefusesForeignTokens`, and live with curl.
5. **A mail attachment opened top level on the cockpit's origin** (HTML, SVG or PDF). Its bytes run
   in an opaque origin, or download. → Task 1, `TestMailFileRoutesAreSandboxed`.
6. **Gofer's code requesting the cockpit's API** (an injected `hx-get="/api/..."`). The request
   lands under `/MailClient/` and the cockpit never sees it. → Task 3, the escape crawl.

## Decisions taken while writing this plan

- **Edge mode instead of OIDC** (spec section 10, Claude's call; the operator was told on
  2026-12-09).
  - The assertion is Aura's existing first-party JWT with its own audience, so the fork reuses its
    MCP verifier (issuer, JWKS, EdDSA).
  - Each valid assertion counts as a fresh sign-in, so Gofer's step-up never asks for a Gofer
    password. Task 2 checks that live.
- **The assertion is cached from the start.** Minting reads the identity profile from Postgres
  (`webauth/mcp_token_profile.go:30`), and `forward_auth` fires on every request. The cache is per
  identity and reissues when less than 60 s remain.
- **The public origin per request** (spec section 10, "Every address").
  - The base URL's scheme plus `Host`.
  - Loopback hosts take `http`.
  - `GOFER_TRUSTED_HOSTS` keeps only `aura-gofer:8090`.
- **Plan 1's carried fork minors** (plan `2026-12-02-gofer-serves-aura-identities.md`, "Closing
  status") are one fork commit of their own in Task 1, each fixed with its own test.
- **The PIM's connect flows in Settings stay** until plan 4. The hourly push of Task 4 carries any
  account connected there in the meantime into Gofer.
- **The accounts move from the PIM (operator, 2026-12-11).** The old Tasks 4 and 5 asked the
  operator to link Gmail and Outlook again in Posta. They are replaced by Tasks 4 to 6:
  - Task 4 moves the accounts;
  - Task 5 adds Gmail's one click, chosen by the operator over a Gmail-API backend in the fork;
  - Task 6 handles Microsoft.

  The PIM pushes the accounts straight to Gofer, so Aura never holds a mailbox secret.

## File structure

- **Fork**
  - **Task 1:**
    - `internal/httpguard/basepath.go`, `basepath_test.go` (new);
    - `internal/httpguard/config.go`, `internal/auth/auth.go` (`PublicURL`);
    - `internal/server/managed_server.go`, `shared_server.go`;
    - `assets/js/basepath.js` (new), the 13 codemodded JS files, `assets/js/sw.js`;
    - `scripts/basepath_guard.sh` (new);
    - `internal/handler/mail_file_routes_test.go` (new).
  - **Task 2:** `internal/httpguard/edge.go`, `edge_test.go` (new);
    `internal/handler/edge_identity.go`, `edge_identity_test.go` (new).
  - **Task 3:** `assets/js/app.js` (the inline-image fix).
  - **Task 4:**
    - `internal/views/settings.templ` and the Gmail JS sites;
    - `internal/handler/oauth_tab_landing.go` (new);
    - `internal/handler/admin_providers.go` (new).
  - **Docs:** `.env.example`, `docs/mcp.md`, `docs/gmail.md`.
- **Aura**
  - **Task 2:**
    - `internal/agui/mail_edge_api.go`, `mail_edge_api_test.go` (new);
    - `cmd/aura/serve_webui_routes.go`;
    - `internal/webauth/mcp_oauth_server.go` (`allowedMCPResource`: the edge audience);
    - `caddy/Caddyfile`, `caddy/Caddyfile.domain`;
    - `compose.yaml`, `scripts/payload_manifest.txt`, `cmd/aura/container_artifacts_test.go`.
  - **Task 3:**
    - `web/src/mail/PostaWorkspace.tsx`, its test (new);
    - `web/src/shell/modes.ts`, `web/src/AppShell.tsx`, the i18n resources;
    - `web/e2e/mailclient-escapes.spec.ts` (new).
  - **Task 4:** the provider-app push beside the existing PIM injection; the install secret in
    `scripts/appliance_posture.sh`; `D:/tmp/aura-connect/google/callback/relay.js` and its test.

---

### Task 1: The base path

**Interfaces (fork), produced:**
- `func (c *Config) BasePath() string`;
- `func (c *Config) ServeUnderBasePath(next http.Handler) http.Handler`;
- `func (c *Config) RewriteBasePathBodies(next http.Handler) http.Handler`;
- `func (c *Config) PublicURL(r *http.Request) string`. In this task it returns base origin plus
  path; Task 2 makes the origin per request;
- `window.goferURL`, `window.goferPath`, `window.goferNav` in `basepath.js`.

- [x] **Step 1: Failing tests.**
  - `internal/httpguard/basepath_test.go`:
    - `TestBasePathStripsAndRefusesOutside`: `/MailClient/folder/inbox` reaches the handler as
      `/folder/inbox`, `/folder/inbox` gets 404, and `/MailClient` gets 308 to `/MailClient/`.
      `/mcp`, `/.well-known/oauth-protected-resource/mcp` and `/healthz` are served at the root,
      unchanged.
    - `TestBasePathRewritesHeaders`: `Location: /settings` becomes `/MailClient/settings`;
      `Set-Cookie ... Path=/` becomes `Path=/MailClient`; the same for `HX-Redirect`, the JSON
      `HX-Location` and the CSP `report-uri`. An absolute `https://accounts.google.com/...` is
      untouched.
    - `TestBasePathRewritesHTMLAndCSS`: `<a href="/x">` and `<img src="/y">` gain the prefix;
      `hx-get="/z"` and `data-url="/w"` do not; CSS `url(/f.woff)` gains it.
      - The meta tag and the script are injected only under a `script-src 'self'` CSP; a
        nonce-CSP body is untouched.
      - With an empty base, everything passes byte-identical, and `basepath.js` is still loaded.
    - `TestBasePathPassesStreams`: `text/event-stream` is flushed unbuffered; 204 and 304 pass.
    - `TestValidateBaseURLAcceptsCleanPath`: `https://h/MailClient` is accepted; `/a/../b`, a
      query, a fragment and `//` are refused.
  - `internal/handler/mail_file_routes_test.go`: `TestMailFileRoutesAreSandboxed`, a table over
    these routes:
    - `/api/attachments/{id}/download`, `/api/attachments/{id}/preview`;
    - `/api/inline-content/{m}/{c}`, `/compose/attachments/{id}/preview`;
    - `/api/remote-assets/{m}/{f}`, `/api/messages/{id}/source`;
    - `/email/{id}/body`, `/email/{id}/body/translated`, the print body;
    - `/api/avatars/{hash}`, `/api/provider-avatar`.

    Each is fed an HTML, an SVG and a PDF fixture. Every response carries a CSP containing
    `sandbox`, plus `X-Content-Type-Options: nosniff`, and anything other than a raster image
    without `Sec-Fetch-Dest: image` is `Content-Disposition: attachment`.
- [x] **Step 2: Run** in WSL:
  `go test -count=1 ./internal/httpguard/ ./internal/handler/ -run 'BasePath|ValidateBaseURL|MailFileRoutes'`.
  Expected: the base-path tests FAIL. The mail-file test may already PASS: it pins today's
  behaviour, so it passing first is expected and is recorded in the report.
- [x] **Step 3: Implement.**
  - **Port `src/basepath.go`,** with the root exemptions above.
    - Wire `ServeUnderBasePath` outermost, inside `withHealth`, and `RewriteBasePathBodies` inside
      `CompressResponses`, in `managed_server.go` and `shared_server.go`.
    - `auth.Config.BaseURL` stays the origin; `PublicURL` feeds the 6 link builders
      (`admin_users.go:494,642`, `mcp_settings.go:33`, `mcp_oauth.go:34`,
      `setup_notice.go:24,57`).
    - `googleState` takes its callback base from `PublicURL(r)`.
  - **Add `basepath.js`,** loaded on every page. Run `01-codemod-js.sh`, apply the `sw.js` scope edit,
    and add `scripts/basepath_guard.sh`, running it in the fork's CI. It finds zero, apart from
    `// basepath-guard: ok` lines.
  - **Document the path** in `.env.example` and `docs/`.
- [x] **Step 4: Run the tests again, then `go test ./...`.** Expected: PASS. Commit.
- [x] **Step 5: Plan 1's carried minors.** One fork commit, each with its own test. The list is in
  plan 1's "Closing status": trusted hosts, the MCP connection test, the `migrateV161ToV162`
  comment, the split of `shared_mailbox_migration_test.go`, `MCPInvocationHeader`, `create_event`'s
  `request_id`, the console Network page, MCP's source in Mail operations, and the shared-mailbox
  special-use attributes.
- [x] **Step 6: Controller.** Tag `v0.25.0-aura.7` and pin it in `compose.yaml` with
  `GOFER_BASE_URL=http://127.0.0.1:8097/MailClient`, for now. Then commit, run the payload manifest,
  and push.
- [x] **Step 7: Live.**
  1. Enable `mail`.
  2. The agent lists the GreenMail inbox through `list_messages`. Expected: unchanged, because
     `/mcp` stays at the root.
  3. Through an SSH tunnel to `127.0.0.1:8097`, open `/MailClient/`. Expected: Gofer's admin
     sign-in renders, its assets come from `/MailClient/assets/`, and none of its requests in the
     network log fall outside the path.
  4. Record, then stop.

### Task 2: Signed in by the edge

Risk tier: security. Use the strongest implementer model, with the CLAUDE.md adversarial
self-test (fail closed, boundary tokens, two identities racing, a restart mid-session).

**Interfaces:**
- **Consumes:** Task 1's `PublicURL(r)` and `BasePath()`.
- **Produces (fork):**
  - `func (c *Config) PublicOrigin(r *http.Request) string`;
  - `func (h *Handler) EdgeIdentity(next http.Handler) http.Handler`.
- **Produces (Aura):**
  - `func NewMailEdgeIdentityHandler(mint func(ctx context.Context, identityID string) (token string, expires time.Time, err error)) http.Handler`,
    caching per identity;
  - `const MailEdgeAudience = "http://aura-gofer:8090/MailClient/edge"`.

- [x] **Step 1: Fork, failing tests** (`internal/handler/edge_identity_test.go`,
  `internal/httpguard/edge_test.go`).
  - `TestEdgeAssertionBindsSession`: a valid assertion (test key, a UUID `sub`, the edge audience)
    with no cookie creates the user (`EnsureExternalUser` with the MCP issuer), creates a session,
    sets `gofer_session` and serves the inbox.
  - `TestEdgeAssertionRebindsSessionToNewSubject`: a cookie for A plus an assertion for B serves B.
  - `TestEdgeModeRefusesSessionWithoutAssertion`: a valid `gofer_session` with no header gets 401.
  - `TestEdgeAssertionRefusesForeignTokens`: each of these gets 401, and no user is created:
    - a bad signature;
    - the MCP audience;
    - an expired token;
    - a non-UUID `sub`;
    - an empty header.
  - `TestEdgeAssertionSatisfiesStepUp`: the Security settings are served with no password prompt.
  - `TestEdgeModeOriginMustMatchRequestHost`:
    - Host `10.0.0.5`, Origin `https://10.0.0.5`: passes.
    - Host `10.0.0.5`, Origin `https://tunnel.example`: 403.
    - Host `tunnel.example`, Origin `https://tunnel.example`: passes.
  - `TestEdgeModeLoopbackIsAdminDoor`: Host `127.0.0.1:8097` with no assertion gets Gofer's own
    sign-in page, and its origin is `http://127.0.0.1:8097`.
  - `TestEdgeModeKeepsMCPBearer`: `/mcp` with a bearer and no assertion is served.
  - `TestEdgeModeNeedsManagedAndIssuer`: edge mode without managed mode or without
    `GOFER_MCP_ISSUER` refuses to start.
  - `TestGoogleStateUsesRequestPublicURL`: the relay state decodes to
    `https://<request host>/MailClient/auth/google/mailbox/callback`.
- [x] **Step 2: Run them.** Expected: FAIL.
- [x] **Step 3: Fork, implement.**
  - Edge mode is on when `GOFER_EDGE_IDENTITY_HEADER` is set.
  - `EdgeIdentity` verifies the assertion with the MCP issuer's verifier (`mcp_external.go:94`).
    The audience is compared exactly to `GOFER_EDGE_IDENTITY_AUDIENCE`.
  - It then binds or rebinds the session (`CreateSession`) and marks its authentication time as
    now.
  - httpguard uses `PublicOrigin(r)` for the Origin and Referer checks in edge mode.
  - Commit.
- [x] **Step 4: Aura, failing tests.**
  - `internal/agui/mail_edge_api_test.go`:
    - `TestMailEdgeIdentityMintsForSignedInHuman`: 204, and the header decodes with
      `aud == MailEdgeAudience` and `sub ==` the identity.
    - `TestMailEdgeIdentityCachesPerIdentity`: two calls mint once; a third, when less than 60 s
      remain, mints again; two identities never share a token.
    - `TestMailEdgeIdentityRefusesNonHuman`: `kind != 'user'` gets 403.
  - `internal/webauth`: `TestAllowedMCPResourceMailEdge`. The edge audience is allowed; Gofer's
    `/mcp` stays allowed.
  - `cmd/aura/container_artifacts_test.go`:
    - `aura-gofer`'s env carries `GOFER_BASE_URL=https://${AURA_PUBLIC_HOST:-localhost}/MailClient`
      and the two edge vars;
    - both Caddyfiles route `/MailClient*` through `forward_auth`, strip a client
      `X-Aura-Identity`, and drop `__Host-authula*` with `header_up`.
- [x] **Step 5: Run them.** Expected: FAIL.
- [x] **Step 6: Aura, implement.**
  - **The handler.** Register it in `serve_webui_routes.go` behind `RequireAuth`. `mint` wraps
    `OAuthServer.IssueFirstPartyToken(ctx, MailEdgeAudience, identityID)`.
  - **Caddy.** In `aura_frontdoor`, in both files, before the catch-all. This is the shape; the
    exact syntax is checked against the docs first:

    ```
    redir /MailClient /MailClient/ 308
    handle /MailClient/* {
    	request_header -X-Aura-Identity
    	forward_auth aura:9080 {
    		uri /api/mail/edge-identity
    		copy_headers X-Aura-Identity
    	}
    	reverse_proxy aura-gofer:8090 {
    		header_up Cookie "__Host-authula[^;]*;?\s*" ""
    		flush_interval -1
    	}
    }
    ```

  - **compose.yaml.** The env vars and the new pin (the controller tags `v0.25.0-aura.8`), then
    `make payload-manifest`.
  - Commit.
- [x] **Step 7: Live.**
  1. Signed in to the cockpit, open `https://<VM>/MailClient/`. Expected: the identity's own
     inbox, with no Gofer password.
  2. Open the same through the tunnel hostname. Expected: the same inbox.
  3. Save a setting from each address. Expected: 200.
  4. curl with a forged `X-Aura-Identity` and no cookie. Expected: Aura's 401.
  5. Sign out, then reload. Expected: the cockpit's login.
  6. Gofer's Security page opens without a password prompt.
  7. Measure `forward_auth` p50 and p95 from Caddy's log over 200 requests.
  8. Record, then stop.

### Task 3: "Posta" in the cockpit

**Interfaces:**
- **Consumes:** Task 2's `/MailClient/`.
- **Produces:** `posta` in `MODES`, `SURFACE_LOADING.posta = 'posta.loading'`, and
  `PostaWorkspace` (`web/src/mail/PostaWorkspace.tsx`).

- [x] **Step 1: Failing tests.**
  - `web/src/mail/PostaWorkspace.test.tsx`:
    - one iframe, with `src="/MailClient/"`, an `allow` containing `clipboard-write`, no `sandbox`,
      and the title "Posta";
    - `MODES` lists `posta` right after `chat`.
  - `web/e2e/mailclient-escapes.spec.ts`. It runs against the VM, because Gofer is not mocked.
    - Open Posta and walk inbox, message, settings and search.
    - Every request from the frame is under `/MailClient/`.
    - `frame.evaluate(() => fetch('/api/conversations'))` lands on `/MailClient/api/conversations`,
      and the cockpit's `/api/conversations` gets no request from the frame (checked in the network
      log).
  - The inline-image loss: a reproduction that fails first, either a Go test over the compose
    sanitizer's allow-list or the e2e step "a reply to a message with an inline image keeps the
    img".
- [x] **Step 2: Run them.** Expected: FAIL.
- [x] **Step 3: Implement.**
  - The surface, in `it` and `en`.
  - The fork fix: `goferPath(src)` before the regex at `assets/js/app.js:20889`.
  - Audit the DOM URL reads the spike counted (71), and fix any that tests a root regex.
- [x] **Step 4: Run the tests.** Expected: PASS. The fork commits, the tag, the pin and the
  manifest, then the Aura commits.
- [x] **Step 5: Live.** On the VM, by IP and through the tunnel:
  1. Posta shows the inbox.
  2. A GreenMail IMAP account is added from Gofer's wizard in the frame, and syncs.
  3. Replying to an `[aura-misura]` mail with an inline image keeps the image.
  4. The escape crawl passes.

  Record, then stop.

### Task 4: the PIM's accounts appear in Posta

Spec section 8, amended 2026-12-11. The operator's ruling: nobody re-links an account the PIM
already holds.

**Interfaces (fork), produced.** These are instance routes under `/MailClient/instance/`, not
`/MailClient/admin/`, because that path is Gofer's own admin UI (`internal/handler/admin_users.go:23`).
- **Both routes:**
  - Aura and the PIM reach them as `http://aura-gofer:8090/MailClient/instance/...`, with Host `aura-gofer:8090`;
  - the header `X-Gofer-Admin-Secret` is compared with `GOFER_ADMIN_SECRET` in constant time;
  - an empty `GOFER_ADMIN_SECRET` turns both routes off (404), and is never compared;
  - edge mode exempts them;
  - both Caddyfiles answer `respond 404` for `/MailClient/instance/*`, so the browser cannot reach them.
- **`PUT /MailClient/instance/providers/{provider}`:**
  - `provider` is `google`, `microsoft365` or `outlook.com`;
  - the body is `{"client_id","client_secret","tenant"}`, where `client_secret` may be empty for a Microsoft public client and `outlook.com` carries `tenant=consumers`;
  - it answers 204, 400 on a bad body and 401 on a wrong secret;
  - the app is stored sealed in the system DB, and every later authorize and refresh reads it (hot).
- **`POST /MailClient/instance/users/{subject}/imports`:**
  - `subject` must be a UUID, else 400;
  - the body is `{"source_id","provider","email","display_name","oauth":{"refresh_token"},"imap":{"imap_host","imap_port","imap_tls","smtp_host","smtp_port","smtp_tls","username","password"}}`, with exactly one of `oauth` and `imap`;
  - `provider` is `gmail`, `microsoft365`, `outlook.com` or `imap`.
- **What the import route does, in order.**
  1. **Checks the import ledger.** A new system-DB table `instance_imports(subject, source_id, account_id, imported_at)` is the idempotency key. A pair already there answers 200 `{"account_id","status":"already-imported"}` and does nothing, even when the person has since deleted the account. An account deleted in Posta never comes back.
  2. **Finds or creates the Gofer user** with `EnsureExternalUser(issuer, subject)`. The issuer is the one the edge verifier is configured with (`internal/handler/edge_identity.go:98`), so the person's later sign-in reaches the same user.
  3. **For OAuth: redeems the refresh token once** with the pushed client, which gives the access token `UpsertForUser` requires. It records the scopes from the provider's token response as granted. With no pushed app it answers 409 `provider-app-missing`. If the provider refuses, it answers 502 with the provider's error code only.
  4. **Resolves `provider_account_id` from the provider:**
     - Google: `sub` from `https://oauth2.googleapis.com/tokeninfo` on the fresh access token (Step 1 measures that it is there without `openid`);
     - Microsoft: `oid`, the way Gofer's own Microsoft sign-in reads it.
  5. **Creates the account** with `UserAccountStore.CreateAccount(owner, *models.CreateAccountRequest)`. OAuth accounts get `AuthMethod="oauth2"`, the resolved `ProviderAccountID` and the provider's IMAP and SMTP hosts. IMAP accounts get the password. If the (owner, provider, `provider_account_id`) key already exists because the person linked the account in Gofer first, nothing is created: the existing account goes into the ledger.
  6. **Writes the credential** with `UserCredentials.UpsertForUser`, and the ledger row in the same request. It answers 201 `{"account_id","status":"imported"}`.
  7. **Records the client.** Each credential records the client id that minted it, in a new `client_id` column set at import and at every sign-in. When the provider's client changes, `status` reads "needs re-link" (spec section 5).
- **Later changes in the PIM do not propagate.** A re-linked token or a changed password stays in the PIM, which is being retired.

**Interfaces (PIM, `D:/tmp/aura-pim-mcp`), produced:** a hosted service, `GoferImport`.
- **When it runs.**
  - It is registered with `AddHostedService`, next to the existing services (`Program.cs:107`).
  - It runs at start, and then every hour, when `CalendarMcp:GoferImport:Url` and `CalendarMcp:GoferImport:Secret` are both set.
  - The hourly run only carries accounts connected later in the PIM's own flows; the ledger makes reruns free.
- **What it pushes.** Every account in `CalendarMcp.Accounts[]` (`AccountConfigurationService.cs:259-275`), under its `TenantId` as `subject` and its account id as `source_id`:
  - Google: the refresh token from `GetGoogleTokenFilePath(accountId)`;
  - IMAP: the password, through `PasswordProtector.Unprotect`;
  - Microsoft: the refresh token from `msal_cache_{accountId}.bin`.
- **What it logs.** One line per account and run, `gofer-import tenant=<uuid> provider=<p> status=<http status>`. Never a token, a password, an address or a response body.

- [x] **Step 1: Measure, before any test.**
  - Read Google's tokeninfo documentation. Then, in a fork test against a recorded response, decide whether an access token minted without `openid` returns `sub`.
  - If it does not, stop and bring the measurement to the operator: the account's identity then needs another source.
  - Count the PIM's tenants on the VM (only the count and whether each is a UUID).
- [x] **Step 2: Failing tests.**
  - Fork:
    - `TestInstanceProvidersPutIsHot`: the next authorize uses the new client id without a restart, and the stored secret is sealed;
    - `TestInstanceRoutesOffWithoutSecret` (404) and `TestInstanceRoutesRefuseWrongSecret` (401);
    - `TestImportCreatesUserAndAccount`: an unknown subject gets a user and the account, a later edge sign-in with that subject and the configured issuer sees it, and the first sync uses the redeemed access token;
    - `TestImportIsIdempotentByLedger`: a second identical import answers 200 `already-imported`, and leaves the credential and the sync cursor untouched;
    - `TestImportAfterDeleteDoesNotResurrect`;
    - `TestImportAdoptsAccountLinkedFirstInGofer`;
    - `TestImportWithoutProviderAppIs409` and `TestImportRejectsBothOrNeitherAuth`;
    - `TestGrantFromEarlierClientNeedsRelink`, on the new `client_id` column.
  - PIM:
    - `GoferImportPushesEachAccountOnce`, against a fake Gofer: three accounts, three POSTs, with the right subject and `source_id` each;
    - `GoferImportNeverLogsSecrets`. Sentinel token, password and address values go in, and the captured log contains none of them, only the stated line format;
    - `GoferImportOffWithoutConfig`.
  - Aura: `TestMailProviderAppsPushedOnSave`. Saving a provider app, or booting, PUTs it to Gofer with the secret.
  - Caddy: the existing Caddyfile test asserts the 404 for `/MailClient/instance/*`.
- [x] **Step 3: Run them.** Expected: FAIL.
- [x] **Step 4: Implement.**
  - **Fork:** both routes, the ledger table and the `client_id` column.
  - **PIM:** `GoferImport`. It is code that dies with the PIM: no new abstraction, and it reads the files the providers read.
  - **Aura:**
    - the push;
    - `AURA_GOFER_ADMIN_SECRET` (already generated by `scripts/appliance_posture.sh:25-31`), given to `aura`, to `aura-gofer` as `GOFER_ADMIN_SECRET`, and to `aura-pim-mcp` as `CALENDAR_MCP_CalendarMcp__GoferImport__Secret`;
    - `CALENDAR_MCP_CalendarMcp__GoferImport__Url: http://aura-gofer:8090/MailClient` on the PIM;
    - the Caddy 404.
- [x] **Step 5: Run the tests.** Expected: PASS. Then, in this order:
  - the fork commits, the tag and its image;
  - the PIM commit and its image;
  - the Aura commit with both pins and the env;
  - `make payload-manifest` as its own commit;
  - push.

  Order on the VM: Aura pushes the apps at boot. Until it has, an import answers 409, and the PIM's next run retries.
- [x] **Step 6: Live.** The operator only opens Posta.
  1. The PIM's accounts are in Gofer, under the operator's identity, with no action from them.
  2. The IMAP account reads its newest message in the frame.
  3. The Google account's calendar and contacts read in the frame.
  4. Gmail's mail does not sync yet. What Gofer shows for it is recorded: Task 5 starts from there.
  5. The Microsoft account's import status is recorded: Task 6 starts from there.
  6. Restarting the PIM changes nothing: the same accounts, the same ids, `already-imported` in its log.
  7. The PIM's log holds no secret.
  8. `/MailClient/instance/` from the browser answers 404.

  Record, then stop.

### Task 5: Gmail's one click

**Consumes:** the Google account imported by Task 4, without `https://mail.google.com/`.

**Measured 2026-12-11 (Task 4's live run):** the imported Gmail account already reads its mail, because Gofer syncs Gmail through the Gmail API with the PIM's `gmail.modify` grant. Before Step 1, measure on the VM what still fails without `https://mail.google.com/` (sending, labels, spam actions, IMAP-only paths). The click and its tests cover only what fails. If nothing fails, this task shrinks to the `_blank`/landing/relay path and the calendar discovery that Gofer's own managed Gmail connect (`finishUserAccountOAuth`) lacks.

**Measured 2026-12-11 on the VM:** sending (Gmail API `messages/send`) and moving to Trash work with the PIM's grant. Only a permanent delete fails: Google answers 403 `ACCESS_TOKEN_SCOPE_INSUFFICIENT` on `BatchDeleteMessages`, and Gofer shows it as a generic failed background operation ("Elimina 1 messaggio — non riuscita"). An `[aura-misura] gofer-t5` mail was left in the Gmail Trash, with that failed operation, as Step 5's fixture. So "needs permission" is raised by that 403, on the failed operation and the account, not by the stored scopes, and reading and sending never show it. The consent is the same as below. After it, "Riprova" on the operation deletes the fixture for good. Step 1's first fork test becomes `TestGmailScopeInsufficientNeedsPermission`: a Gmail 403 `ACCESS_TOKEN_SCOPE_INSUFFICIENT` on a queued mutation marks it "needs permission", not failed, and calendar, contacts, reading and sending keep working. Also call `startGoogleAccountServices` from `finishUserAccountOAuth`, so a Gmail connected or re-consented in managed mode reads its calendars.

- [x] **Step 1: Failing tests.**
  - Fork:
    - `TestGmailMissingIMAPScopeNeedsPermission`: a Gmail credential whose `granted_scopes` lacks `https://mail.google.com/` reads as "needs permission", not as an error, and calendar and contacts keep working;
    - `TestGmailControlsOpenNewTab`: `target="_blank"` on `#gmail-form`, the Gmail reauth form, the Gmail reconnect button and `GoogleCalendarManageAccess`;
    - `TestOAuthTabLandingPostsAndCloses`: `/settings/accounts?oauth_tab=1` serves the landing, which posts `accounts-changed` on the `BroadcastChannel` `gofer-accounts` and calls `window.close()`.
  - Relay (`D:/tmp/aura-connect`): `/MailClient/auth/google/mailbox/callback` is forwarded, and `/MailClient/x` and `/mailclient/auth/google/mailbox/callback` are refused.
- [x] **Step 2: Run them.** Expected: FAIL.
- [x] **Step 3: Implement.**
  - **Fork:**
    - the "needs permission" state, with one button, "Concedi l'accesso alla posta" ("Allow mail access" in `en`). It runs Gofer's existing reconnect with `include_granted_scopes`, so calendar and contacts stay granted;
    - the `_blank` sites: spike 2's list, in `settings.templ` ~4034, ~1407, ~2299 and ~5693, `app.js` ~18249 and ~28472, and `settings-page.js`;
    - the landing, and the frame's channel listener, which refreshes the accounts.
  - **Aura:** `GOOGLE_OAUTH_RELAY_URL` in compose.
  - **Relay:** the one path. Deploy it as the earlier relay deploy did, after the operator's go-ahead in chat.
- [x] **Step 4: Run the tests.** Expected: PASS. Commit, tag, pin, the manifest, push.
- [x] **Step 5: Live.**
  1. The operator presses the one button in Posta. Google's consent opens in a new tab with the account already chosen, the tab closes, and the mail syncs in the frame.
  2. The agent reads the newest message through `list_messages`. `mail` is enabled for this step only.

  Record, then stop.

### Task 6: Microsoft 365, and the plan's closing run

**Operator, 2026-12-11: the same as Gmail.**
- The Microsoft account moves in from the PIM, and nobody re-links it.
- Aura pushes the Microsoft app saved in "App OAuth dei provider" to Gofer, as it does Google's. That panel moves to Impostazioni with the PIM's retirement.
- Step 1 measures live what works with the PIM's grant: read, send, trash, permanent delete, calendar, contacts.
- A consent is asked only for what fails, raised by Microsoft's own insufficient-scope error on that operation, in a new tab, as Task 5 does for Gmail.

**Measured 2026-12-12 on the VM,** read-only, with the PIM's own refresh token and the output masked:
- The account is personal (`tid` `9188040d-6c67-4c5b-b112-36a304b66dad`), linked by the PIM as `microsoft365` with tenant `common`.
- Microsoft refuses the whole refresh when one scope was never granted: 400 `invalid_grant`, code 70000.
  - Accepted, under `common` and `consumers`: `openid profile offline_access` with Graph `Mail.ReadWrite Mail.Send Calendars.ReadWrite Contacts.ReadWrite`.
  - Refused: any set with `email`, `MailboxSettings.*`, `User.Read`, IMAP or `.default`.
- A new refresh token comes back only when `offline_access` is asked.
- A chain of narrow refreshes keeps the whole grant (measured after 6a's review asked for it): contacts only, then mail, then calendar, then mail again, each with the refresh token the previous one returned, all answer 200 and read from Graph. The PIM's own refresh token still works afterwards.
- `Calendars.Read` is refused on a grant that has `Calendars.ReadWrite`: 400 `invalid_grant`, code 70000. Asking for the granted name is therefore required, not only prudent.
- The answer's `scope` lists the whole grant, not what was asked, with full Graph URLs for the mail, calendar and contacts scopes, plus `Mail.Read` and `profile`. The order changes from one answer to the next.
- The `id_token` has `sub`, `oid`, `tid`, `preferred_username` and `name`, and no `email`.
- Graph reads: messages, mail folders, calendars, contacts and master categories answer 200. `mailboxSettings` and the inbox `messageRules` answer 403 `ErrorAccessDenied`.
- Aura's two Microsoft rows (`microsoft365` on `common`, `outlook.com` on `consumers`) hold the same client id, the one that issued the PIM's grant. The client id alone therefore does not say which app a grant belongs to.
- Gofer stores both pushed apps but signs in and refreshes with its own configured client. Its mail refresh always asks for `MailboxSettings.ReadWrite`, so it would fail on this grant.

**Measured 2026-12-12 on the VM, after 6a: sending.** The operator's rule: the Microsoft account must be able to send.
- **Microsoft refuses what an outside app sends through Graph from this personal account.** Graph answers 202, then a bounce arrives: `550 5.7.501 Service unavailable. Spam abuse detected from IP range. AS(130)`.
  - Refused: Posta to the same account, Posta to Gmail, a plain Graph JSON send without Gofer, and the PIM's send from Aura's chat.
  - Delivered: the same kind of message written in outlook.com in the browser. So the account is not blocked; the channel is.
  - Other developers have reported the same since about 2026-11-10 (Microsoft Q&A 6098099, 6098495, 6074232), with no official fix.
- **SMTP delivers.** With the PIM's app (public client, `consumers`) and one device-code consent for `https://outlook.office.com/SMTP.Send` and `https://outlook.office.com/IMAP.AccessAsUser.All`:
  - `smtp-mail.outlook.com:587` with STARTTLS and XOAUTH2 put the message in Gmail's inbox, with no bounce;
  - Microsoft files the Sent copy by itself, so Gofer must not add a second one;
  - `outlook.office365.com:993` with XOAUTH2 opens the mailbox and offers IDLE, so the same consent also gives instant delivery.

So 6b starts with sending: a personal Outlook account sends over SMTP, and one click asks for SMTP and IMAP together. It is built after the fork is aligned with upstream, which changed the Outlook sign-in.

Does not prove: that every personal account may use SMTP (some report it disabled), a work account's sends, or the same refusal a month from now. One message was sent over SMTP.

So the task is two slices, each checked on the VM:
- **6a, the account arrives:** the import, the app recorded on each grant, a refresh that asks only for granted scopes.
- **6b, what 6a's live run shows failing:** expected are the creation of an Outlook category (`MailboxSettings.ReadWrite`) and instant delivery (IMAP), with the consent raised on the refused operation; and new accounts signing in with the pushed app, where a personal one needs `consumers`.

Does not prove: a work or school account, a tenant that requires an admin's consent, or any write.

- [x] **Step 1: Measure.** The Microsoft account imported by Task 4:
  - does its refresh succeed with Aura's client and tenant;
  - do Gofer's refreshes stay inside `granted_scopes` (the PIM never asked for `MailboxSettings.ReadWrite` or IMAP);
  - does device code for a new account use the pushed public client (`outlook.com` = `consumers`, memory `reference_microsoft_personal_account_needs_consumers`)?

  If all three hold, there is no code; go to Step 3.
- [x] **Step 2: Only if Step 1 found a gap.** A failing test, then the fix: refresh asks only for the granted scopes, and a feature whose scope is missing reads as "needs permission", as in Task 5. Then commit, tag, pin, push.
- [x] **Step 3: Live.**
  1. The operator's Microsoft 365 account reads mail and calendar in Posta with no action, and the agent reads it.
  2. The closing run, by IP and through the tunnel:
     - sign-in;
     - the three accounts;
     - the escape crawl;
     - signing out locks Posta;
     - a second identity sees none of the first's mail (the operator chose a test identity created for the run, 2026-12-14).
  3. Write the verification file's verdict and its "what this does not prove" section, and record the measurements in prd.md §13.
  4. Stop.

---

## Self-review notes

- **Spec coverage, section 10.** Each design item has a task:
  - the base path and its guard (Task 1);
  - the mail-file containment (Task 1, Review Focus 5);
  - edge sign-in, the admin door and every address (Task 2);
  - the shim's containment (Task 3, Review Focus 6);
  - the surface (Task 3);
  - section 5's PUT and the PIM's accounts moved, section 8 as amended 2026-12-11 (Task 4);
  - Gmail's one click and the relay (Task 5);
  - Microsoft 365 and the closing run (Task 6).
- **Section 10's "does not prove" list.** Each item is measured live in Tasks 1 to 6.
- **Proportion.** Six tasks, with signatures and test names. The algorithms are in the spike
  sources.
