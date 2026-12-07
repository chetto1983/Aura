# Gofer serves Aura's identities. Implementation plan (plan 1 of the Gofer migration)

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** One managed Gofer sidecar serves every Aura identity over MCP: Aura's own per-identity token is accepted, the Gofer user is created the first time a token names it, and the agent of one identity can add a mailbox, read it and write to it while another identity sees none of it.

**Architecture:**
- **Fork (`chetto1983/gofer`, new branch `aura` from `mcp-calendar-contacts`):** `/mcp` is registered in managed mode. A second bearer verifier accepts Aura's JWT through the MCP Go SDK's `auth.RequireBearerToken` and `coreos/go-oidc` (already in Gofer's `go.mod`). Every tool reaches the user's data the way the web app does: its handler calls go through the mode's own mux, and its direct reads go through the user's store.
- **Aura:** an `aura-gofer` compose service and a `recipe:mail` catalog entry, wired into the same three first-party gates as the PIM, so Aura self-mints a grant per identity. Not default-on: the PIM keeps serving until plan 4.

**Tech Stack:** Go 1.27 (Aura) and Gofer's `go.mod` Go; `github.com/modelcontextprotocol/go-sdk` v1.8.0 in Gofer (`auth`, `oauthex`), `github.com/coreos/go-oidc/v3` v3.20.0; Docker Compose; GHCR.

**Spec:** [docs/superpowers/specs/2026-12-02-gofer-replaces-pim-design.md](../specs/2026-12-02-gofer-replaces-pim-design.md), sections 1-3 and 9 (and its "Plans" item 1). The operator approved the spec on 2026-12-02 and asked for native MCP SDKs, no bespoke code.

## Global Constraints

**Native SDKs, nothing bespoke** (operator, 2026-12-02)
- Bearer handling is `auth.RequireBearerToken` / `auth.TokenVerifier` from the go-sdk; audience matching is `oauthex.MatchesResource`; protected-resource metadata stays `auth.ProtectedResourceMetadataHandler`.
- JWT signature, issuer and expiry are checked by `oidc.NewVerifier(issuer, oidc.NewRemoteKeySet(ctx, jwksURL), &oidc.Config{SkipClientIDCheck: true, SupportedSigningAlgs: []string{oidc.EdDSA}})`. No hand-written JWKS fetch, cache or JWT parsing. (`cmd/arcadedb-mcp/auth.go`'s 372-line JWKS cache is not the pattern.)

**Aura's token, as minted today** (`internal/webauth/mcp_token_service.go:54-59,126-139`, `mcp_oauth_first_party.go:76-87`)
- `iss` = `http://127.0.0.1:9080`; JWKS at `http://aura:9080/oauth/jwks` inside compose; EdDSA (Ed25519).
- `sub` = the identity UUID; `scope` = `mcp:tools`; `aud` = the mounted server's URL byte for byte (the self-issued grant pins it to the dial URL, `cmd/aura/mcp_first_party_grants.go:195,201`).

**Gofer's rules** (`D:/tmp/gofer-mcp/CONTRIBUTING.md`)
- Commit titles are one plain imperative sentence, no prefix, no trailing period. No AI co-author, no "Generated with".
- Every fix has a test that fails without it; invented data only (`alex@example.com`); no live services in tests.
- A new environment variable is documented (`docs/mcp.md` or the page that documents MCP). No hidden settings.

**Aura's rules**
- Stay on `master`; one atomic commit per task, staged by pathspec (a peer session commits in this tree). From WSL: `LEFTHOOK_BIN=$HOME/go/bin/lefthook git -c core.hooksPath=.git/hooks commit -m "<msg>" -- <paths>`. Never amend, never `--no-verify`.
- A byte change to `compose.yaml` needs `make payload-manifest` in the same task, as a second commit after the payload commit.
- The Gofer image is pinned by digest, resolved at landing (`docker buildx imagetools inspect`), never copied from this plan.
- Per task, run only that task's tests: Aura `go test -race -count=1 -run '<names>' ./<pkg>/`; Gofer `go test -count=1 ./internal/handler/ ./internal/auth/ ./internal/server/` (and `./internal/notifications/` in Task 4). In WSL: `export PATH=$HOME/.local/bin:$HOME/go/bin:$PATH`.

**Live, every task** (CLAUDE.md, operator 2026-12-01)
- Each task ends with a push (fork branch `aura`, a new image, then Aura `master`), the VM updated by its updater (never by hand), and the behaviour driven through the real agent with the operator's own account (`D:\Aura\.env.google`, never printed; memory `reference_vm_cockpit_e2e_api_driver`).
- Then stop and evaluate with the operator before the next task.
- No new identity is created on the VM. The isolation check uses an identity that already exists, named by the operator at the Task 1 stop.
- The test mailbox is a GreenMail container on the VM's compose network (`aura-misura-greenmail`, outside `/opt/aura`, removed at the end). Its host is approved as a private target in Gofer, as an admin would approve it (`config/accounts.go:144`, `IsPrivateTargetAllowed`). No real mailbox password ever passes through a model.
- Each task appends to `docs/superpowers/verification/2026-12-02-gofer-serves-aura-identities.md`: what was measured, what it does not prove.

**Execution rules** (operator, 2026-11-30)
- One review per task; a fix round only for Critical, Important or spec ❌; minors to the ledger, fixed in the next commit that touches their files.
- Adversarial self-test before each commit: fail closed on any verifier error (401, never a fallback to "no user"); boundary inputs (an expired token, a wrong `aud`, a `sub` that is not a UUID, a token from another issuer, a Gofer-native token in managed mode); two first calls for the same new `sub` racing; a restart between user creation and the first mailbox.

## Review Focus

1. **Two first calls for the same new identity at once.** Expected: one Gofer user, one `auth_identities` row, both calls answered. → Task 1, `TestEnsureExternalUserConcurrentFirstSight`.
2. **A token whose `aud` is the other spelling of the same server** (`http://127.0.0.1:8097/mcp` vs `http://aura-gofer:8090/mcp`). Expected: accepted; a third URL refused with 401. → Task 1, `TestExternalMCPTokenAudiences`.
3. **An identity whose Gofer user was disabled or marked for deletion.** Expected: 401, and no new user is created over it. → Task 1, `TestExternalMCPTokenRefusesInactiveUser`.
4. **A tool given another user's message, folder or account id.** Expected: "not found", exactly as for an id that does not exist. → Task 3, `TestManagedMCPToolsCannotReachAnotherUsersMail`.
5. **Gofer restarted while Aura holds a valid token.** Expected: the next call succeeds without a new grant (the key set is fetched again on demand). → Task 1, live step.

## Decisions taken while writing this plan

1. **Service `aura-gofer`, port 8097, MCP path `/mcp`.** The spec's `gofer:8090` becomes `aura-gofer` to follow compose's `aura-*` naming; 8097 is the next free loopback port after 8096 (`compose.yaml`). The recipe URL is `sidecarurl.Gofer() + "/mcp"`, so the audiences are `http://127.0.0.1:8097/mcp` (canonical, first) and `http://aura-gofer:8090/mcp`, each also with a trailing slash.
2. **Gofer's environment names:** `GOFER_MCP_ISSUER`, `GOFER_MCP_JWKS_URL`, `GOFER_MCP_AUDIENCES` (comma-separated, canonical first). Gofer-prefixed so the change can be offered upstream; unset means Gofer behaves exactly as today.
3. **The Gofer user's id is Aura's `sub`, its username the `sub` without dashes** (32 characters, inside Gofer's 3-32 `[A-Za-z0-9._-]` rule, `identity_policy.go:29,63`). The link is an `auth_identities` row, provider `oidc`, issuer `GOFER_MCP_ISSUER`, subject `sub`.
4. **Scopes:** an Aura token carrying `mcp:tools` gets every user scope in `mcp.go:24-39`, as spec §9 settles. Aura's gateway gates the destructive tools.
5. **One dispatch path for tools, in both modes.** `mcpInvoke` stops taking a handler function and dispatches by method and path through the mode's own mux (personal: the shared mux; managed: the managed mux), so a tool runs exactly what the web request runs, wrappers included. Personal mode keeps passing its existing MCP tests through the same path.
6. **Not default-on.** `recipe:mail` stays out of `containerDefaultOnRecipes` until plan 4, so an appliance does not mount two mail tool sets at once. The operator installs it from the cockpit's catalog for the E2E.
7. **Fork branch `aura`** carries Aura's integration; `mcp-calendar-contacts` stays the branch behind franslabs' #131 and our upstream PRs (#190, #191).

## File structure

**Fork (`D:/tmp/gofer-mcp`, branch `aura`)**
- Create `internal/auth/external_user.go` (+ `_test.go`): `EnsureExternalUser`.
- Create `internal/handler/mcp_external.go` (+ `_test.go`): config from env, the external verifier, the combined verifier.
- Modify `internal/handler/mcp.go`: `mcpEnabled`, `registerMCPRoutes` uses the combined verifier.
- Modify `internal/server/managed_server.go`: register `/mcp` (and its metadata route) on the managed mux; hand the mux to the handler for dispatch (Task 2).
- Modify `internal/handler/mcp_invoke.go` and every `mcp_tools_*.go` call site (Task 2); `mcp_tools_*.go` and `mcp_mailboxes.go` direct reads (Task 3).
- Create `internal/handler/mcp_managed_test.go`: a managed-mode MCP fixture built from `newUserContactPushFixture` (`user_contact_push_test.go:217`) and the managed mux, with two users.
- Modify `docs/mcp.md` (or the page documenting MCP): the three variables.

**Aura (`d:/Aura`)**
- Modify `compose.yaml`, `scripts/payload_manifest.txt` (generated), `deploy/aura-image-update.sh` (`SIDECARS`, `MCP_SIDECARS`, lines 47-49), `.env.example`.
- Modify `internal/sidecarurl/sidecarurl.go`: `Gofer()`.
- Modify `internal/mcp/manager/catalog.go`, `internal/mcp/manager/first_party.go` (if it lists sources), `internal/webauth/mcp_oauth_server.go` (`allowedMCPResource`), `cmd/aura/mcp_first_party_grants.go` (`selfIssuable`, if it lists sources), `internal/mcp/egress_policy.go` (`isTrustedBuiltInHTTPRecipe`, constants at 15-18).
- Update the tests that pin the recipe list: `internal/mcp/manager/catalog_test.go:26-27`, `first_party_test.go:23`, `cmd/aura/mcp_first_party_grants_test.go:366,404`, `cmd/aura/mcp_registry_fake_test.go:66`, `cmd/aura/mcp_oauth_provider_test.go:49`, `cmd/aura/serve_governance_test.go:20`, `internal/mcp/manager/default_on_test.go:128,261,290`, `cmd/aura/container_artifacts_test.go:26-51,429-435`, `internal/agent/tools/search_keywords_measure_test.go:79`. Grep tagged tests too before changing a counted list (memory `feedback_grep_tagged_tests_before_changing_counted_lists`).
- Create `docs/superpowers/verification/2026-12-02-gofer-serves-aura-identities.md`.

---

### Task 1: Aura mounts a managed Gofer and its token names the Gofer user

**Files:** fork `internal/auth/external_user.go`, `internal/handler/mcp_external.go`, `internal/handler/mcp.go`, `internal/server/managed_server.go`, their tests, `docs/mcp.md`; Aura `compose.yaml`, `.env.example`, `deploy/aura-image-update.sh`, `internal/sidecarurl/sidecarurl.go`, the catalog and the three gates, the egress policy, the pinned tests, the payload manifest.

**Interfaces:**
- Produces (fork): `func (m *Manager) EnsureExternalUser(ctx context.Context, issuer, subject string) (*User, error)` in `internal/auth`; `type MCPExternalIssuer struct{ Issuer, JWKSURL string; Audiences []string }`; `func MCPExternalIssuerFromEnv() (*MCPExternalIssuer, error)` (nil, nil when `GOFER_MCP_ISSUER` is unset); `func (h *Handler) verifyExternalMCPToken(ctx context.Context, raw string, r *http.Request) (*auth.TokenInfo, error)`; `func (h *Handler) verifyMCPBearer(ctx context.Context, raw string, r *http.Request) (*auth.TokenInfo, error)` (a JWT goes to the external verifier when configured, anything else to `verifyMCPToken`).
- Produces (Aura): `func Gofer() string` in `internal/sidecarurl`; catalog entry name `mail`, source `recipe:mail`.

- [x] **Step 1: Write the failing fork tests** (`internal/auth/external_user_test.go`, `internal/handler/mcp_external_test.go`). Tokens are minted in the test with an Ed25519 key and served from an `httptest` JWKS, the way `auth/generic_oidc_test.go:227-261` mints with `oidc.StaticKeySet`.
  - `TestEnsureExternalUserCreatesOnceAndReturnsTheSameUser`: two calls for `("http://127.0.0.1:9080", "5c1f0e7a-0000-4000-8000-000000000001")` return the same `ID` (= the subject), username `5c1f0e7a000040008000000000000001`, `UserType` webmail, `IsAdmin` false; one `auth_identities` row.
  - `TestEnsureExternalUserConcurrentFirstSight`: 8 goroutines, same subject: every call returns the same `ID`, one user row.
  - `TestEnsureExternalUserRejectsNonUUIDSubject`: `"alex"` → error, no row.
  - `TestExternalMCPTokenAudiences`: audiences `http://127.0.0.1:8097/mcp,http://aura-gofer:8090/mcp`; tokens for either, with or without a trailing slash, pass; `http://evil.example/mcp` → `auth.ErrInvalidToken`.
  - `TestExternalMCPTokenRefusals`: expired, wrong issuer, signed by another key, missing `mcp:tools` → each `auth.ErrInvalidToken`, and no user created.
  - `TestExternalMCPTokenRefusesInactiveUser`: the user exists with `status` disabled (or `deletion_pending=1`) → `auth.ErrInvalidToken`, still one user row.
  - `TestManagedMCPListsAccountsForAnAuraToken` (`mcp_managed_test.go`): a managed fixture with the external issuer configured; an MCP client with an Aura token for a new subject calls `list_accounts` → `{"accounts": []}`; the user now exists.

- [x] **Step 2: Run them and watch them fail** — `go test -count=1 -run 'TestEnsureExternalUser|TestExternalMCPToken|TestManagedMCPListsAccounts' ./internal/auth/ ./internal/handler/` → undefined symbols / 404.

- [x] **Step 3: Implement.**
  - `EnsureExternalUser`: in one transaction, look up `auth_identities` by `(issuer, subject)`; if absent insert the user (id = subject, username = subject without dashes, webmail, not admin, active) and the identity with `ON CONFLICT(issuer, subject) DO NOTHING`, then read back. Never `CreateOrUpdateUser` (it makes the first user an admin, `repository.go:104-107`).
  - `verifyExternalMCPToken`: `oidc.NewVerifier` per the Global Constraints, built once at handler construction with a long-lived context; `oauthex.MatchesResource` against each audience; `strings.Fields(scope)` contains `mcp:tools`; `EnsureExternalUser`; return `&auth.TokenInfo{UserID: user.ID, Scopes: <all user scopes from mcp.go>, Expiration: token.Expiry, Extra: map[string]any{"token_name": "aura", "issuer": iss}}`.
  - `mcpEnabled()` becomes true in managed mode too; `managed_server.go` registers `/mcp` and the protected-resource metadata route on the managed mux, on the `routed` handler (`h.ownedMailbox`), with `verifyMCPBearer`. In this task only the tools that need no dispatch change must work (`list_accounts` reads through the user's store: route its `GetAccounts` through `withUserDB` now).
  - Document the three variables.

- [x] **Step 4: Run the task's fork tests and the packages** — the Step 2 command, then `go test -count=1 ./internal/handler/ ./internal/auth/ ./internal/server/` → ok.

- [x] **Step 5: Commit, push the fork, publish the image.** Branch `aura`; title `Accept tokens from a trusted issuer on the MCP server in managed mode`. Push; dispatch `.github/workflows/docker.yml` on `aura` (`gh workflow run docker.yml -R chetto1983/gofer --ref aura`); if the fork's Actions are disabled, stop and ask the operator to enable them (their switch). Resolve the digest.
  - *Deviation (2026-12-02):* Task 1 ran as two dispatches, 1a (fork, Steps 1-5) and 1b (Aura, Step 6), each with its own review. Upstream was then merged into the fork three times, none planned: the first when the fork was 100 commits behind (schema 156), then the admin foundations (157-158), then admin roles and policies (159-161). The fork's migration went 151 to 162 and the image to 0.25.0-aura.5. The verification file records each merge.

- [x] **Step 6: Aura wiring, with failing tests first.**
  - Update the pinned tests above to expect `mail` / `recipe:mail` (4 sidecars, the new compose lines), and add `TestAllowedMCPResourceAcceptsGofer` beside `allowedMCPResource`'s tests: `http://aura-gofer:8090/mcp`, `http://127.0.0.1:8097/mcp`, each with and without `/` → allowed; `http://aura-gofer:8090/` → refused.
  - Run them (red), then implement: `sidecarurl.Gofer()` (compose name in a container, loopback `AURA_GOFER_PORT` default 8097 otherwise, like `PIM()`); the catalog entry (`ServerTypeStreamableHTTP`, URL `Gofer()+"/mcp"`, `TrustTrustedRecipe`, `UsesOAuth`, runtime `local`); the three gates and the egress exemption for `recipe:mail`.
  - `compose.yaml`: service `aura-gofer`, image `${AURA_GOFER_IMAGE:-ghcr.io/chetto1983/gofer:<tag>@sha256:<digest>}`, `pull_policy: ${AURA_GOFER_PULL_POLICY:-missing}`, port `127.0.0.1:${AURA_GOFER_PORT:-8097}:8090`, volume `aura-gofer-data:/data`, `depends_on: aura: service_started`, `restart: unless-stopped`, healthcheck on Gofer's health route (read it in `internal/server`), environment `GOFER_AUTH_MODE=managed`, `GOFER_ADDR=0.0.0.0:8090`, `GOFER_BASE_URL=http://127.0.0.1:8097`, `GOFER_TRUSTED_HOSTS=aura-gofer:8090` (no `GOFER_ALLOW_INSECURE_LAN`; amended 2026-12-02 after Task 1's measurement, spec §1), `GOFER_SECRET_KEY=${AURA_GOFER_SECRET_KEY}` (generated where the installer generates the other sidecar secrets; find it before choosing), `GOFER_MCP_ISSUER=http://127.0.0.1:9080`, `GOFER_MCP_JWKS_URL=http://aura:9080/oauth/jwks`, `GOFER_MCP_AUDIENCES=http://127.0.0.1:8097/mcp,http://127.0.0.1:8097/mcp/,http://aura-gofer:8090/mcp,http://aura-gofer:8090/mcp/`, `TZ`. If `GOFER_ALLOWED_CIDRS` refuses Aura's container by default, set it to the compose networks and record why.
  - Updater: add `aura-gofer` to `SIDECARS` and `MCP_SIDECARS`; run `scripts/aura_image_update_test.sh`.
  - Run the Aura tests by name (green), commit, `make payload-manifest`, commit the manifest.
  - *Deviation (2026-12-02):* the image variable is `AURA_GOFER_DEV_IMAGE`, not `AURA_GOFER_IMAGE`, to follow the dev-pinned sidecars' pattern; the secret is `${AURA_GOFER_SECRET_KEY:-}`, and `TZ` comes from `AURA_SCHEDULER_TZ`.
  - *Deviation (2026-12-02):* the base URL is the loopback `http://127.0.0.1:8097`, `GOFER_ALLOW_INSECURE_LAN` is not set, and `GOFER_TRUSTED_HOSTS=aura-gofer:8090` passes the Host check only. Measured: Gofer answered 421 for `Host: aura-gofer:8090` and refused `GOFER_BASE_URL=http://aura-gofer:8090` at startup. The operator chose this on 2026-12-02 (spec §1 amended in `5355dfc8a`).
  - *Deviation:* `AURA_GOFER_SECRET_KEY` is generated by `scripts/install_env.sh`, and written on existing installs by `appliance_posture.sh`.

- [x] **Step 7: Live on the VM.** Push Aura `master`; wait for CI green on the SHA and the VM's updater. Then:
  - the operator installs `mail` from the cockpit catalog for their identity;
  - one agent turn asks "che account di posta ho su mail?": the agent calls `list_accounts` on `recipe:mail` and gets an empty list;
  - Gofer's system DB has one user whose id is the operator's identity UUID;
  - `docker restart aura-gofer`, then the same turn again: it succeeds with the same grant (Review Focus 5).
  - Write the verification file's first section. Stop and evaluate with the operator; ask which existing identity serves the isolation checks.

### Task 2: Tools run through the mode's own routes, so the agent can add a mailbox

**Files:** fork `internal/handler/mcp_invoke.go`, every `mcp_tools_*.go` that calls `mcpInvoke`, `internal/server/managed_server.go`, `internal/server/shared_server.go`, `internal/handler/mcp_managed_test.go`.

**Interfaces:**
- Consumes: Task 1's managed `/mcp` and verifier.
- Produces: `func (h *Handler) mcpInvoke(ctx context.Context, in mcpRequest) (mcpResponse, error)` (no handler argument); `mcpRequest.Path` is the route pattern's path (`/api/accounts/{id}/edit`) and `PathValues` fill it; `func (h *Handler) SetMCPDispatch(mux http.Handler)`, called by both servers after their routes are registered.

- [x] **Step 1: Write the failing test** `TestManagedMCPAddAccountLandsInTheUsersStore`: managed fixture, Aura token for user A, `add_account` against the fixture's fake IMAP/SMTP server (the one `mcp_test.go`'s personal tests use), then `list_accounts` for A shows it and `list_accounts` for user B is empty; the account row lives in A's per-user database, not the system DB.
- [x] **Step 2: Run it** → fails (the personal-mode handler writes to the central DB or panics without user storage).
- [x] **Step 3: Implement** the dispatch: substitute `PathValues` into `Path`, build the request on `ctx` (which carries the user from `mcpBegin`), `h.mcpDispatch.ServeHTTP(rec, req)`. Remove the handler argument from every call site; a tool whose handler has no route in managed mode (none expected, `user_storage.go` was checked on 2026-12-02) fails its test, and the fix is a route, not a special case.
- [x] **Step 4: Run** `go test -count=1 ./internal/handler/ ./internal/server/` → ok, the existing personal-mode MCP tests included.
- [x] **Step 5: Commit, push, publish the image, bump Aura's pin** (digest resolved at landing; payload manifest).
- [x] **Step 6: Live.** GreenMail on the VM's compose network, its host approved as a private target in Gofer. One agent turn: "aggiungi su mail l'account aura-misura@<greenmail host> con password aura-misura" → `add_account` succeeds; `list_accounts` shows it; the existing second identity's agent lists none. Verification file, stop.

### Task 3: Reads use the user's store, so the agent reads its own mail and nobody else's

**Files:** fork `mcp_tools_read.go`, `mcp_tools_mail_write.go`, `mcp_tools_manage.go`, `mcp_tools_accounts.go`, `mcp_tools_calendar.go`, `mcp_tools_contacts.go`, `mcp_mailboxes.go`, `mcp_managed_test.go`.

**Interfaces:**
- Produces: `func (h *Handler) withMCPStore(ctx context.Context, fn func(*storage.DB) error) error` = `h.withUserDB(ctx, h.userID(ctx), fn)` (personal mode passes `h.db`).

- [x] **Step 1: Write the failing tests** in `mcp_managed_test.go`:
  - `TestManagedMCPReadsTheUsersMail`: A's account has one synced message ("Lunch on Friday?" from `alex@example.com`); A's `list_folders`, `list_messages`, `read_message`, `search_messages "lunch"` and `get_unread_summary` find it.
  - `TestManagedMCPToolsCannotReachAnotherUsersMail`: B calls `read_message`, `list_messages` (A's folder id), `tag_messages` and `mark_messages` with A's ids → each answers as for an id that does not exist; A's message is unchanged.
- [x] **Step 2: Run them** → fail.
- [x] **Step 3: Implement**: every direct `h.db.` in the listed files goes through `withMCPStore`, except the central ones (`VerifyMCPToken`, `mcp_oauth.go`, `mcp_settings.go`). `h.accountStore.GetEditData` (`mcp_tools_accounts.go:296,465,569,585`) and `h.syncer.UpdateInterval` (`mcp_tools_manage.go:636`) use the managed equivalents the web routes use; read them from the routes registered in `user_storage.go`.
- [x] **Step 4: Run** `go test -count=1 ./internal/handler/ ./internal/server/` → ok.
- [x] **Step 5: Commit, push, image, Aura pin.**
- [x] **Step 6: Live.** Send one `[aura-misura]` mail into the GreenMail mailbox from the VM. Agent A: "leggi l'ultima mail su mail" → subject and sender right, `date` RFC 3339. The second identity's agent, given A's message id: not found. Verification file, stop.

### Task 4: The whole tool set in managed mode, and the plan's closing run

**Files:** fork `mcp_managed_test.go`, any tool file a failing test points at; Aura the verification file.

- [x] **Step 1: Write the failing test** `TestManagedMCPEveryToolAnswersForAnAuraToken`: for every tool in `mcpToolScopes` (`mcp_tool_scopes.go`), call it in the managed fixture with placeholder arguments (as `TestMCPToolScopesMatchTheTools` does) and require an answer that is not a panic, a 404 from the mux, or a "user storage unavailable" error. Plus `TestManagedMCPToolsListForAnAuraToken`: `tools/list` returns every tool the user's scopes allow (the same count as a personal full token).
- [x] **Step 2: Run it** → the failing tools are the work list.
- [x] **Step 3: Fix each** in the tool or its route (no special cases in `mcpInvoke`).
- [x] **Step 4: Run** `go test -count=1 ./internal/handler/ ./internal/server/ ./internal/notifications/ ./internal/auth/` → ok.
- [x] **Step 5: Commit, push, image, Aura pin.**
- [x] **Step 6: Live, the plan's closing run.** Agent A on the GreenMail account: `save_draft` then `discard_draft`; `tag_messages` with `[aura-misura]`; `save_contact` local then `delete_contact`; `send_message` to the GreenMail address itself, approved on its card. Every `[aura-misura]` item deleted. The second identity sees none of it. Record each card approved. Final whole-branch review of both repos, then the verification file's closing section ("what this does not prove": OAuth accounts, the cockpit connect flows, the day, risk rows, all in plans 2-4). GreenMail removed. Stop.

  - *Deviation (2026-12-04):* the closing run found two things the plan did not expect (verification file, Task 4): the agent-core manifest finding, and rule D-107 putting approval cards on non-destructive writes. GreenMail was not removed at the end: the VM cleanup waits for the operator's permission and is listed under "Closing status".

---

## Self-review notes

- Spec coverage: §1 (deployment) Task 1; §2 (token = identity, first sight, scopes) Task 1; §3 (MCP in managed mode) Tasks 1-4; §9 scopes and identity-deletion: scopes in Task 1, deletion belongs to plan 2's instance routes. §4-8 are plans 2-4.
- Proportion: four tasks, each a live slice; no function bodies beyond the verifier's composition, which the operator's "native SDKs" rule fixes.

---

## Closing status (2026-12-07)

This section is the durable home of everything carried. The ledger and the final review are deleted when the plan closes.

**Status: closed.** Tasks 1-4 are done and verified live. The image is `0.25.0-aura.5`, healthy on the lab VM. The final whole-branch review (2026-12-07, both repos) found Critical 0, Important 0 and Minor 14 (fork 9, Aura 5), and ruled "ready to close, with fixes". The Aura-side fixes landed with this section. No `aura.6` image was cut: no fork minor has a victim on the stack, and an image costs a tag, a pin, a manifest and an operator click. The fork minors go to plan 2's first fork task. Evidence: `docs/superpowers/verification/2026-12-02-gofer-serves-aura-identities.md`.

### Carried to plan 2's first fork task

Fork repo `chetto1983/gofer`, branch `aura`. One image fixes them all.
- **Trusted-hosts tests and checks** (`internal/httpguard/trusted_hosts.go`, `trusted_hosts_test.go`).
  - Count only non-empty entries against the maximum: today `len(entries)` is taken before empty entries are skipped.
  - Drop the redundant whitespace check, or keep it and say why: an interior space already fails `originFromHost`.
  - Add test rows for an uppercase host (`AURA-GOFER:8090`) and an IPv6 host (`[::1]:8090`).
- **The MCP connection test skips two checks the web route applies** (`internal/handler/mcp_account_servers.go`, `mcpTestConnection`, used by `test_account_connection` and by add_account's pre-test in `mcp_tools_accounts.go`).
  - It calls `testNewAccountService` directly, so it skips `checkTypeAllowed` and the policy proxy choice (`withProxyChoice`, `netguard.ProxyFrom`).
  - Fix: send the IMAP test through `mcpInvoke` to `/api/accounts/test`, as the JMAP branch already does, and read `accountConnectionTestResultHeader` and the per-service results.
- **The `migrateV161ToV162` comment** (`internal/storage/shared_mailbox_migration.go`, about lines 56-75 and 94-99).
  - It says 162 also adds the policy tables and the allowed-list move, as if 162 repaired a fork-156 database.
  - That repair is `ensurePolicyTables`, before upstream 157. In 162 the two steps are the schema rule's existence-check guard and are normally no-ops. Say so, so no merger moves the repair.
- **Split `internal/storage/shared_mailbox_migration_test.go`** (769 LOC, cap 600). Move the fixtures and helpers (`forkDatabase`, `policyState`, `schemaShape`, `require*`, `forkSchema156Settings`) to `shared_mailbox_migration_fixture_test.go`, as a pure move.
- **Delete the dead `MCPInvocationHeader`** (`internal/httpguard/mcp.go`, set in `mcp_invoke.go`). Nothing reads it, and its comment implies a guard that does not exist.
- **`create_event`'s `request_id` validation** (`mcp_tools_calendar.go`). Run `uuid.Parse` in the MCP layer and answer "request_id must be a UUID; omit it and one is made". Only `create_event` takes the id from the model.
- **The console Network page omits the fork's extra trust** (`internal/httpguard/network_summary.go`). List `GOFER_TRUSTED_HOSTS` and the trusted MCP issuer. It can ride with the issue #194 console entry.
- **MCP edits show as "you" in Mail operations.** Give MCP its own source.
- **Shared-mailbox folders store `\Trash` and `\Sent` special-use attributes.** Leave them empty when `SharedMailbox != ""`. No victim while Aura identities have no shared mailboxes.

### Open design questions for plan 2 and upstream issue #194

- **MCP tokens outlive upstream's sign-in policies** (`mcp.go`, `auth/external_user.go`).
  - Only account status, admin, type and deletion are checked. Required 2FA, session lifetime, idle timeout, sign-in methods and "sign them out now" end web sessions only.
  - Decide which policies a trusted issuer's token must honour.
  - No victim now: Aura's sign-in is Aura's, its grants are short-lived, and disabling the Gofer user refuses the next call.
- **The connection test's proxy bypass**, if it is not fixed in the first fork task (above).

### For the per-topic upstream PRs of #131

- `set_sync_interval` bypasses upstream's minimum interval outside managed mode (`mcp_tools_manage.go`). It should post `/api/settings/sync` in every mode. Not Aura's mode.

### Before Gofer becomes default-on (plan 4, spec §7)

- **Risk rows for `recipe:mail`** are missing from the bridge risk tiers, so its tools carry no tier. Write them before default-on.
- **Rule D-107 puts approval cards on Gofer's non-destructive writes** (found in the Task 4 closing run). Decide the rule for the tools Aura should not gate ("not a prison").

### Aura carried

- `internal/mcp/manager/catalog.go` spells `"recipe:mail"` literally twice (about lines 88 and 94) although `mcp.SourceRecipeMail` exists. Use the constant on the next touch.
- `deploy/aura-image-update.sh` has a dead tick between payload sync and posture. A crash in that window, then a reboot, can leave the key blank until the next tick. On the next touch, move posture right after `sync_payload` instead of adding lines (the file is near the 600 LOC cap).
- A non-default `AURA_GOFER_PORT` breaks the audiences in the host-run dev path. Dev only, like the PIM. Fix on the next touch of the audiences or `sidecarurl`.
- `appliance_posture.sh` treats an empty or quoted `AURA_GOFER_SECRET_KEY` as present. No victim with the installer's unquoted single line. Fix on the next touch.

### Agent-core finding still open

A deferred tool loaded by `tool_search` in an earlier run, and never called, is admitted but not declared in the API manifest. The model then sends arrays as strings. It fails closed. See the Task 4 section of the verification file.

### VM cleanup (done 2026-12-07, with the operator's permission)

- **The operator's GreenMail test account:** removed by the agent with `remove_account`, after one approval card. The operator's Gofer store now lists no account.
- **The test identity:** purged with `aura identity purge`. Its credentials file on the VM was shredded.
- **The test identity's Gofer user:** disabled, then deleted in the admin console. Its per-user store is marked removed.
- **The six test-host entries:** removed from Gofer's Default policy (`mail.private_servers`, `mail.unencrypted_servers`). Neither list holds any entry now.
- **The test containers:** GreenMail and Radicale were removed, with Radicale's volumes.
- **Gofer volume snapshots:** only the one taken before aura.5 is kept, as a rollback until plan 2's image.
- **Left on the VM:** the GreenMail and Radicale images, and the earlier client scripts. Neither was on the approved list.

`aura` and `aura-gofer` stayed healthy throughout, and `mail` is disabled.
