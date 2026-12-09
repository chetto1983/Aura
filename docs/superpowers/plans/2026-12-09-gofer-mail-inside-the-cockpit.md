# The mail inside the cockpit. Implementation plan (plan 2 of the Gofer migration)

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** a person opens "Posta" in the cockpit and uses Gofer's own UI at `/MailClient/` on the
cockpit's origin. This works whatever address they reached the cockpit by (IP, domain or remote
tunnel), they are signed in as their Aura identity with no Gofer password, and they connect
Gmail, Outlook and IMAP accounts there.

**Architecture:**
- **Fork (`chetto1983/gofer`, branch `aura`).** It gains:
  - a base path: Gofer strips it once and rewrites URLs in headers, in HTML/CSS bodies and in a
    browser shim;
  - an edge mode: every browser request carries a signed `X-Aura-Identity` assertion, which binds
    the Gofer session to the Aura identity, and the public origin follows the request's host;
  - Gmail's consent in a new tab;
  - a hot provider-app route.
- **Aura.**
  - Caddy routes `/MailClient*` through `forward_auth` to a new Aura endpoint, which mints the
    assertion with the same first-party issuer that already signs Gofer's MCP tokens.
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
- **Fork env:**
  - `GOFER_BASE_URL` may carry the path;
  - `GOFER_EDGE_IDENTITY_HEADER=X-Aura-Identity`;
  - `GOFER_EDGE_IDENTITY_AUDIENCE=http://aura-gofer:8090/MailClient/edge`;
  - `GOOGLE_OAUTH_RELAY_URL` (fork `630fc011`).
- **Aura:**
  - the endpoint `GET /api/mail/edge-identity` answers 204 with header `X-Aura-Identity: <jwt>`;
  - the MCP recipe URL is `http://aura-gofer:8090/MailClient/mcp`;
  - the edge audience is `http://aura-gofer:8090/MailClient/edge`.
- **Relay path added:** `/MailClient/auth/google/mailbox/callback`, matched exactly.
- **Cockpit surface:** `posta`, labelled "Posta" in both `it` and `en`. The frame is
  `<iframe src="/MailClient/" allow="clipboard-read; clipboard-write">`, with no `sandbox`.

**One origin (operator, 2026-12-09)**
- Gofer runs as cockpit code. The containment the spec names is mandatory:
  - the opaque message-body sandbox and Gofer's `script-src 'self'` stay untouched;
  - `basepath.js` refuses any fetch, XHR, EventSource or `sendBeacon` from Gofer's code to a
    same-origin URL outside `/MailClient/`.
- In edge mode, a browser request without a valid assertion is refused:
  - an HTML navigation gets 401 with a page asking the person to open the cockpit;
  - anything else gets 401.
  - The exceptions: `/mcp` (bearer), `/healthz`, and `/assets/*` (public static files).

**Fork rules** (`D:/tmp/gofer-mcp/CONTRIBUTING.md`)
- Commit titles are one plain imperative sentence, with no AI attribution.
- Every fix has a test, using invented data only.
- Every new env var is documented in `.env.example` and `docs/`.
- Work in WSL at `/mnt/d/tmp/gofer-mcp`, with `export PATH=/usr/local/go/bin:$PATH GOTOOLCHAIN=go1.27.3`.
- The fork's `-race` IDLE test fails upstream (memory `reference_gofer_fork_race_suite`); it is
  not ours to fix.
- Push the branch and tag only after the task review. Tags continue from `v0.25.0-aura.7`.

**Aura rules**
- Commits go on `master`, by pathspec from WSL:
  `LEFTHOOK_BIN=$HOME/go/bin/lefthook git -c core.hooksPath=.git/hooks commit -F <msg> -- <paths>`.
  Never amend, never `--no-verify`, never stage a peer's file.
- A byte change to `compose.yaml` or `caddy/*` is followed by `make payload-manifest`, as its own
  commit.
- The Gofer image is pinned by tag and digest, resolved at landing
  (`docker buildx imagetools inspect`).
- Go tests are run per task:
  `go test -race -count=1 -run '<names>' ./<pkg>/`.
- Web tests are run with vitest on the Windows host only through the project's `npm` scripts, as
  memory `reference_web_tests_windows_go_tests_wsl` describes.

**Live, every task** (CLAUDE.md)
- Push, then the VM updates through its updater on the operator's click. Never update by hand.
- The behaviour is driven on the lab VM with the operator's own account (`D:\Aura\.env.google`,
  never printed).
- A verification file is updated in `docs/superpowers/verification/2026-12-09-gofer-mail-inside-the-cockpit.md`.
- Then stop and evaluate with the operator.
- Writes go to the operator's own addresses, tagged `[aura-misura]`, and are deleted afterwards.
- `mail` is disabled again at the end of each run unless the operator says otherwise.
- Coordinate VM use and pushes with peer sessions.

## Review Focus

1. **Signing out of Aura while "Posta" is open.** The next Gofer request must fail (no assertion,
   so 401), even though `gofer_session` is still in the jar. → Task 1,
   `TestEdgeModeRefusesSessionWithoutAssertion`.
2. **Two identities, one after the other, in one browser.** The Gofer session must rebind to the
   new `sub` and never show the previous person's mail. → Task 1,
   `TestEdgeAssertionRebindsSessionToNewSubject`.
3. **One cockpit, two addresses** (IP page and tunnel page). A write whose `Origin` names the other
   address is refused, and Origin equal to the request's own host passes. → Task 1,
   `TestEdgeModeOriginMustMatchRequestHost`.
4. **A forged or replayed assertion** (wrong signature, wrong audience, an MCP token sent as the
   assertion, expired). It is refused, and Caddy strips a client-sent header. → Task 1,
   `TestEdgeAssertionRefusesForeignTokens`. The live run also checks the Caddy strip with curl.
5. **An injected htmx attribute in Gofer's DOM** pointing at `/api/...` of the cockpit. The shim
   refuses the request. → Task 2, `basepath.test` in the escape crawl:
   `fetch('/api/conversations')` from the Gofer frame rejects.

## Decisions taken while writing this plan

- **Edge mode instead of OIDC** (spec section 10, Claude's call). The assertion is Aura's existing
  first-party JWT with its own audience, so the fork reuses its MCP verifier (issuer, JWKS,
  EdDSA). Each valid assertion counts as a fresh sign-in, so Gofer's step-up re-auth never asks
  for a Gofer password: Aura is the authority on who is signed in. Task 1 measures that on the VM.
- **The public origin per request.** In edge mode, httpguard takes the origin as the base URL's
  scheme plus the request's `Host`, and Origin and Referer must equal it.
  - DNS rebinding is contained by the edge: a foreign host carries no Aura cookie, so
    `forward_auth` answers 401.
  - The loopback port `127.0.0.1:8097` stays for host-side dev; a request through it carries no
    assertion, so it is refused, except `/mcp`.
- **The assertion is minted on every `forward_auth` call, with no cache.** Task 1 measures p50 and
  p95 on the VM. If p95 exceeds 20 ms, Task 2 adds a per-identity cache that reissues the token
  when less than 60 s of it remain.
- **The recipe URL moves to `/MailClient/mcp`,** because Gofer answers nothing outside its base.
  Task 1 measures whether an identity's installed `mail` mount reads the URL from the catalog at
  mount time or from a stored row. If the URL is stored, Task 1 adds the Postgres migration that
  rewrites it, numbered at landing (`ls internal/db/migrations/ | tail -1`).
- **Plan 1's carried fork minors** (plan `2026-12-02-gofer-serves-aura-identities.md`, "Closing
  status") ride with Task 1's fork commits, and each is fixed with its own test.
- **The PIM's connect flows in Settings stay** until plan 4.

## File structure

- **Fork**
  - `internal/httpguard/basepath.go`, `basepath_test.go` (new);
  - `internal/httpguard/config.go` (the path in the base URL, edge origins);
  - `internal/httpguard/edge.go`, `edge_test.go` (new: per-request public origin);
  - `internal/auth/auth.go` (`PublicURL`);
  - `internal/handler/edge_identity.go`, `edge_identity_test.go` (new: assertion verify and session
    bind);
  - `internal/server/managed_server.go`, `shared_server.go` (wiring);
  - `assets/js/basepath.js` (new), the 13 codemodded JS files, `assets/js/sw.js`;
  - `scripts/basepath_guard.sh` (new) and its Makefile/CI line;
  - Task 3: `internal/views/settings.templ` and the Gmail JS sites, `internal/handler/oauth_tab_landing.go` (new);
    `internal/handler/admin_providers.go`;
  - `.env.example`, `docs/mcp.md`, `docs/gmail.md`.
- **Aura**
  - `internal/agui/mail_edge_api.go`, `mail_edge_api_test.go` (new);
  - `cmd/aura/serve_webui_routes.go` (registration);
  - `internal/webauth/mcp_oauth_server.go` (`allowedMCPResource`);
  - `internal/mcp/manager/catalog.go` (`mailRecipeURL`);
  - `caddy/Caddyfile`, `caddy/Caddyfile.domain`;
  - `compose.yaml`, `scripts/payload_manifest.txt`, `cmd/aura/container_artifacts_test.go`;
  - Task 2: `web/src/mail/PostaWorkspace.tsx` (new), `web/src/shell/modes.ts`, `web/src/AppShell.tsx`,
    `web/src/i18n/resources.*`, `web/e2e/mailclient-escapes.spec.ts` (new);
  - Task 3: Aura's provider-app push next to its existing PIM injection;
  - `D:/tmp/aura-connect/google/callback/relay.js` and its test.

---

### Task 1: Gofer at `/MailClient/`, signed in by the edge

**Interfaces:**
- **Produces (fork):**
  - `func (c *Config) BasePath() string`;
  - `func (c *Config) ServeUnderBasePath(next http.Handler) http.Handler`;
  - `func (c *Config) RewriteBasePathBodies(next http.Handler) http.Handler`;
  - `func (c *Config) PublicOrigin(r *http.Request) string`: in edge mode, the base URL's scheme
    plus the request's host; otherwise the base origin;
  - `func (c *Config) PublicURL(r *http.Request) string`: `PublicOrigin(r) + BasePath()`;
  - `func (h *Handler) EdgeIdentity(next http.Handler) http.Handler`;
  - `window.goferURL`, `window.goferPath`, `window.goferNav` in `basepath.js`.
- **Produces (Aura):**
  - `func NewMailEdgeIdentityHandler(issue func(ctx context.Context, resource, identityID string) (string, error)) http.Handler`;
  - `const MailEdgeAudience = "http://aura-gofer:8090/MailClient/edge"`.

- [ ] **Step 1: Fork, failing tests for the base path.**
  - In `internal/httpguard/basepath_test.go`:
    - `TestBasePathStripsAndRefusesOutside`: `/MailClient/folder/inbox` reaches the handler as
      `/folder/inbox`, `/folder/inbox` gets 404, `/MailClient` gets 308 to `/MailClient/`, and
      `/healthz` is still served.
    - `TestBasePathRewritesHeaders`: `Location: /settings` becomes `/MailClient/settings`;
      `Set-Cookie ... Path=/` becomes `Path=/MailClient`; the same for `HX-Redirect`, the JSON
      `HX-Location` and the CSP `report-uri`. An absolute `https://accounts.google.com/...` is
      untouched.
    - `TestBasePathRewritesHTMLAndCSS`: `<a href="/x">` and `<img src="/y">` gain the prefix;
      `hx-get="/z"` and `data-url="/w"` do not; CSS `url(/f.woff)` gains it.
      - The meta tag and `basepath.js` are injected only when the CSP has `script-src 'self'`; a
        nonce-CSP message body is untouched.
      - Each case holds when the base is empty, too.
    - `TestBasePathPassesStreams`: SSE (`text/event-stream`) is flushed unbuffered; 204 and 304
      pass through.
    - `TestValidateBaseURLAcceptsCleanPath`: `https://h/MailClient` is accepted; `/a/../b`, a
      query, a fragment and a trailing double slash are refused.
- [ ] **Step 2: Fork, failing tests for edge mode** (`internal/handler/edge_identity_test.go`,
  `internal/httpguard/edge_test.go`).
  - `TestEdgeAssertionBindsSession`: a valid assertion (test issuer key, `sub` = a UUID, aud = the
    edge audience) on a request with no cookie creates the user (`EnsureExternalUser` with the MCP
    issuer), creates a session, sets `gofer_session` and serves the inbox.
  - `TestEdgeAssertionRebindsSessionToNewSubject`: a cookie for user A plus an assertion for B
    serves B, and A's session is not used.
  - `TestEdgeModeRefusesSessionWithoutAssertion`: a valid `gofer_session` with no header gets 401.
    An HTML navigation gets the "open the cockpit" page.
  - `TestEdgeAssertionRefusesForeignTokens`: each of these gets 401, and no user is created:
    - a bad signature;
    - the MCP audience instead of the edge audience;
    - an expired token;
    - a non-UUID `sub`.
  - `TestEdgeAssertionSatisfiesStepUp`: a step-up-protected route (the Security settings) is
    served to an assertion session with no password prompt.
  - `TestEdgeModeOriginMustMatchRequestHost`:
    - Host `10.0.0.5` with Origin `https://10.0.0.5` passes.
    - Host `10.0.0.5` with Origin `https://tunnel.example` is refused.
    - Host `tunnel.example` with Origin `https://tunnel.example` passes.
  - `TestEdgeModeKeepsMCPBearer`: `/MailClient/mcp` with a bearer and no assertion is served.
  - `TestGoogleStateUsesRequestPublicURL`: the relay state decodes to
    `https://<request host>/MailClient/auth/google/mailbox/callback`.
- [ ] **Step 3: Fork, run them** in WSL:
  `go test -count=1 ./internal/httpguard/ ./internal/handler/ ./internal/auth/ ./internal/mailauth/`.
  Expected: FAIL.
- [ ] **Step 4: Fork, implement.**
  - **Base path.** Port `src/basepath.go` into `internal/httpguard/basepath.go`.
    - Wire `ServeUnderBasePath` outermost, inside `withHealth`, and `RewriteBasePathBodies` just
      inside `CompressResponses`, in both `managed_server.go` and `shared_server.go`.
    - `auth.Config.BaseURL` stays the origin. The 6 link builders the spike changed
      (`admin_users.go:494,642`, `mcp_settings.go:33`, `mcp_oauth.go:34`, `setup_notice.go:24,57`)
      use `PublicURL(r)`.
  - **Edge mode.** It is on when `GOFER_EDGE_IDENTITY_HEADER` is set. It requires
    `GOFER_AUTH_MODE=managed` and `GOFER_MCP_ISSUER`, and refuses to start otherwise.
    - `EdgeIdentity` verifies the assertion with the MCP issuer's verifier
      (`mcp_external.go:94`). The audience is compared exactly to `GOFER_EDGE_IDENTITY_AUDIENCE`.
    - It then binds or rebinds the session (`CreateSession`), and marks the session's
      authentication time as now.
  - **googleState** takes the callback base from `PublicURL(r)`.
  - **The browser side.**
    - Add `assets/js/basepath.js`. It is loaded on every page, so `goferNav` and `goferPath` exist
      even when the base is empty.
    - Its request wrappers refuse a same-origin URL outside the base (spec section 10).
    - Run `01-codemod-js.sh` over `assets/js`, and apply the `sw.js` scope edit.
  - **The guard.** Add `scripts/basepath_guard.sh` from `60-guard.sh` and run it in the fork's CI.
    It must print zero findings, apart from `// basepath-guard: ok` lines.
  - **Docs.** Document the env vars.
  - **Plan 1's carried minors.** Fix each one, with its own test.
- [ ] **Step 5: Fork, run the tests again,** then the whole `go test ./...` without `-race`.
  Expected: PASS, apart from the known upstream IDLE `-race` test, which is not run here.
- [ ] **Step 6: Fork, commit** in one or more plain imperative commits.
  - Controller: tag `v0.25.0-aura.7` after the review, and wait for the image.
- [ ] **Step 7: Aura, failing tests.**
  - `internal/agui/mail_edge_api_test.go`:
    - `TestMailEdgeIdentityMintsForSignedInHuman`: 204, `X-Aura-Identity` decodes with
      `aud == MailEdgeAudience` and `sub ==` the identity.
    - `TestMailEdgeIdentityRefusesNonHuman`: a `kind != 'user'` identity gets 403.
    - Without a session, the handler is not reached: `RequireAuth` answers.
  - `internal/webauth`: `TestAllowedMCPResourceMailClient`.
    - `http://aura-gofer:8090/MailClient/mcp` and `/MailClient/edge` are allowed, and so is the
      loopback `127.0.0.1:8097/MailClient/mcp`.
    - `/mcp` alone is no longer allowed for `aura-gofer`.
  - `cmd/aura/container_artifacts_test.go`:
    - `aura-gofer`'s env carries the edge vars, `GOFER_BASE_URL=https://${AURA_PUBLIC_HOST:-localhost}/MailClient`
      and the `/MailClient/mcp` audiences.
    - Both Caddyfiles route `/MailClient*` with `forward_auth` and strip a client
      `X-Aura-Identity`.
- [ ] **Step 8: Aura, run them.** Expected: FAIL.
- [ ] **Step 9: Aura, implement.**
  - **The handler.** Register it in `serve_webui_routes.go`, behind `RequireAuth`. The `issue`
    closure wraps `OAuthServer.IssueFirstPartyToken` and returns the access token.
  - **The catalog.** `mailRecipeURL()` returns `sidecarurl.Gofer() + "/MailClient/mcp"`. Measure
    how an installed mount gets its URL (see Decisions) and migrate if it is stored.
  - **Caddy.** In `aura_frontdoor`, in both files, before the catch-all:

    ```
    redir /MailClient /MailClient/ 308
    handle /MailClient/* {
    	request_header -X-Aura-Identity
    	forward_auth aura:9080 {
    		uri /api/mail/edge-identity
    		copy_headers X-Aura-Identity
    	}
    	reverse_proxy aura-gofer:8090 {
    		flush_interval -1
    	}
    }
    ```

  - **compose.yaml.** Set the env vars and the new pin. Then run `make payload-manifest`.
- [ ] **Step 10: Aura, run the tests.** Expected: PASS. Then commit: the code, then the payload
  manifest.
- [ ] **Step 11: Push and live** (lab VM, after the operator's update click).
  1. Enable `mail`.
  2. Open `https://<VM>/MailClient/` in the browser, signed in to the cockpit. Expected: the inbox
     of the identity's Gofer user, with no Gofer password, and the GreenMail account the agent adds
     through `add_account` visible.
  3. curl with a forged `X-Aura-Identity` and no cookie. Expected: 401.
  4. Sign out of the cockpit, then reload `/MailClient/`. Expected: the "open the cockpit" page.
  5. Measure the `forward_auth` p50 and p95 from Caddy's access log, over 200 requests.
  6. Check Gofer's step-up page.
  7. Through the tunnel hostname, open `/MailClient/`. Expected: the same inbox.
  8. Record everything in the verification file, then stop for the operator.

### Task 2: "Posta" in the cockpit

**Interfaces:**
- **Consumes:** Task 1's `/MailClient/`.
- **Produces:** the surface `posta` in `MODES`, `SURFACE_LOADING.posta = 'posta.loading'`, and
  `PostaWorkspace` (`web/src/mail/PostaWorkspace.tsx`).

- [ ] **Step 1: Failing tests.**
  - `web/src/mail/PostaWorkspace.test.tsx`:
    - it renders one iframe, with `src="/MailClient/"`, `allow` containing `clipboard-write`, no
      `sandbox` attribute, and the title "Posta";
    - `modes.ts` lists `posta` after `chat`.
  - `web/e2e/mailclient-escapes.spec.ts` (Playwright, against the mock cockpit setup in memory
    `reference_mock_cockpit_under_vite_playwright_route`, or the VM run only if a mock cannot serve
    Gofer):
    - open Posta, walk inbox, message, settings and search;
    - assert that every request the frame makes is under `/MailClient/`;
    - assert that `fetch('/api/conversations')` from the frame rejects.
  - Fork: `TestComposeKeepsPrefixedInlineImage` reproduces the inline-image loss at
    `assets/js/app.js:20889`. Because the fork has no JS test runner, the reproduction is a Go test
    over the sanitizer's allow-list, or the e2e step "reply to a message with an inline image keeps
    the img", whichever the implementer can make fail first.
- [ ] **Step 2: Run them.** Expected: FAIL.
- [ ] **Step 3: Implement.**
  - The surface, in `it` and `en`, with the label "Posta".
  - The fork fix: `goferPath(src)` before the regex at `app.js:20889`. Then audit the other DOM URL
    reads the spike counted (71), and fix any that tests a root regex.
  - The assertion cache, only if Task 1 measured a p95 above 20 ms.
- [ ] **Step 4: Run the tests.** Expected: PASS. Commit the fork, tag, pin, the payload manifest,
  then Aura.
- [ ] **Step 5: Live.** On the VM, by IP and through the tunnel:
  1. Posta shows the inbox.
  2. An IMAP account (GreenMail) is added from Gofer's wizard in the frame, and syncs.
  3. Replying to an `[aura-misura]` mail with an inline image keeps the image.
  4. The escape crawl runs against the VM.

  Record, then stop.

### Task 3: Gmail from the frame

**Interfaces:**
- **Consumes:** `PublicURL(r)` (Task 1), the relay at fork `630fc011`.
- **Produces (fork):**
  - `PUT /MailClient/admin/providers/{provider}`, where `provider` is `google`, `microsoft365` or
    `outlook.com`;
  - a header `X-Gofer-Admin-Secret` equal to `AURA_GOFER_ADMIN_SECRET`;
  - a body `{"client_id","client_secret","tenant"}`;
  - the response: 204, or 401 on a wrong secret.

- [ ] **Step 1: Failing tests.**
  - Fork:
    - `TestAdminProvidersPutIsHot`: after the PUT, the next authorize uses the new client id
      without a restart, and the stored secret is sealed.
    - `TestAdminProvidersRefusesWrongSecret`.
    - `TestGrantFromEarlierClientNeedsRelink`: spec section 5, LibreChat's rule.
    - `TestGmailControlsOpenNewTab`: the rendered settings has `target="_blank"` on
      `#gmail-form`, the Gmail reauth form, the Gmail reconnect button and
      `GoogleCalendarManageAccess`.
    - `TestOAuthTabLandingPostsAndCloses`: `/settings/accounts?oauth_tab=1` serves the landing
      that posts `accounts-changed` on the `BroadcastChannel` `gofer-accounts` and calls
      `window.close()`.
  - Aura: `TestMailProviderAppsPushedOnSave`. Saving the Google app in the cockpit, or booting,
    PUTs it to Gofer with the admin secret.
  - Relay (`D:/tmp/aura-connect`): a test that `/MailClient/auth/google/mailbox/callback` is
    forwarded, and that `/MailClient/x` and `/mailclient/auth/google/mailbox/callback` are refused.
- [ ] **Step 2: Run them.** Expected: FAIL.
- [ ] **Step 3: Implement.**
  - **Fork:** the route, the `_blank` sites (spike 2's list: `settings.templ` ~4034, ~1407, ~2299,
    ~5693; `app.js` ~18249 and ~28472; `settings-page.js`), the landing, and the frame's channel
    listener, which refreshes the accounts.
  - **Aura:** the push. `AURA_GOFER_ADMIN_SECRET` is generated at install like the other sidecar
    secrets (`scripts/appliance_posture.sh`), and is set in compose for both containers.
  - **Relay:** the one path. Deploy it as the earlier relay deploy did (Cloudflare Pages), after
    the operator's go-ahead in chat.
- [ ] **Step 4: Run the tests.** Expected: PASS. Commit, tag, pin, the manifest, push.
- [ ] **Step 5: Live.**
  1. The operator links their Gmail from Posta. Consent opens in a new tab, the tab closes, and the
     account appears in the frame.
  2. The agent reads the newest message through `list_messages`.
  3. The account is removed afterwards if the operator says so.

  Record, then stop.

### Task 4: Outlook from the frame, and the plan's closing run

**Interfaces:** consumes Task 3's provider PUT for `microsoft365` and `outlook.com`.

- [ ] **Step 1: Measure.**
  - Does Outlook's device code use the pushed public client and tenant (`outlook.com` =
    `consumers`, memory `reference_microsoft_personal_account_needs_consumers`)?
  - If it does, this task has no code: go to Step 3.
- [ ] **Step 2: Only if Step 1 found a gap.** Write a failing test for it, fix it, then commit,
  tag, pin and push.
- [ ] **Step 3: Live.**
  1. The operator links their Outlook from Posta through the device code.
  2. The agent reads it.
  3. The closing run, by IP and through the tunnel:
     - sign-in;
     - the three providers;
     - the escape crawl;
     - signing out of Aura locks Posta;
     - a second existing identity (named by the operator) sees none of the first's mail.
  4. Write the verification file's verdict and its "what this does not prove" section. Record the
     measurements in prd.md §13 (PRD-first), then stop.

---

## Self-review notes

- **Spec coverage, section 10.** Each design item has a task:
  - the base path (Task 1);
  - the guard (Tasks 1 and 2);
  - one origin and its containment (Tasks 1 and 2, Review Focus 5);
  - edge sign-in (Task 1);
  - every address of the cockpit (Tasks 1 and 2, live through the tunnel);
  - Gmail and the relay (Task 3);
  - Outlook (Task 4);
  - the cockpit surface (Task 2);
  - section 5's PUT (Task 3).
- **Section 10's "does not prove" list.** Each item is measured live in Tasks 1 to 4.
- **Proportion.** Four tasks, each with signatures and test names. The algorithms are in the spike
  sources, not repeated here.
