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

- [ ] **Step 1: Write the failing fork tests** (`internal/auth/external_user_test.go`, `internal/handler/mcp_external_test.go`). Tokens are minted in the test with an Ed25519 key and served from an `httptest` JWKS, the way `auth/generic_oidc_test.go:227-261` mints with `oidc.StaticKeySet`.
  - `TestEnsureExternalUserCreatesOnceAndReturnsTheSameUser`: two calls for `("http://127.0.0.1:9080", "5c1f0e7a-0000-4000-8000-000000000001")` return the same `ID` (= the subject), username `5c1f0e7a000040008000000000000001`, `UserType` webmail, `IsAdmin` false; one `auth_identities` row.
  - `TestEnsureExternalUserConcurrentFirstSight`: 8 goroutines, same subject: every call returns the same `ID`, one user row.
  - `TestEnsureExternalUserRejectsNonUUIDSubject`: `"alex"` → error, no row.
  - `TestExternalMCPTokenAudiences`: audiences `http://127.0.0.1:8097/mcp,http://aura-gofer:8090/mcp`; tokens for either, with or without a trailing slash, pass; `http://evil.example/mcp` → `auth.ErrInvalidToken`.
  - `TestExternalMCPTokenRefusals`: expired, wrong issuer, signed by another key, missing `mcp:tools` → each `auth.ErrInvalidToken`, and no user created.
  - `TestExternalMCPTokenRefusesInactiveUser`: the user exists with `status` disabled (or `deletion_pending=1`) → `auth.ErrInvalidToken`, still one user row.
  - `TestManagedMCPListsAccountsForAnAuraToken` (`mcp_managed_test.go`): a managed fixture with the external issuer configured; an MCP client with an Aura token for a new subject calls `list_accounts` → `{"accounts": []}`; the user now exists.

- [ ] **Step 2: Run them and watch them fail** — `go test -count=1 -run 'TestEnsureExternalUser|TestExternalMCPToken|TestManagedMCPListsAccounts' ./internal/auth/ ./internal/handler/` → undefined symbols / 404.

- [ ] **Step 3: Implement.**
  - `EnsureExternalUser`: in one transaction, look up `auth_identities` by `(issuer, subject)`; if absent insert the user (id = subject, username = subject without dashes, webmail, not admin, active) and the identity with `ON CONFLICT(issuer, subject) DO NOTHING`, then read back. Never `CreateOrUpdateUser` (it makes the first user an admin, `repository.go:104-107`).
  - `verifyExternalMCPToken`: `oidc.NewVerifier` per the Global Constraints, built once at handler construction with a long-lived context; `oauthex.MatchesResource` against each audience; `strings.Fields(scope)` contains `mcp:tools`; `EnsureExternalUser`; return `&auth.TokenInfo{UserID: user.ID, Scopes: <all user scopes from mcp.go>, Expiration: token.Expiry, Extra: map[string]any{"token_name": "aura", "issuer": iss}}`.
  - `mcpEnabled()` becomes true in managed mode too; `managed_server.go` registers `/mcp` and the protected-resource metadata route on the managed mux, on the `routed` handler (`h.ownedMailbox`), with `verifyMCPBearer`. In this task only the tools that need no dispatch change must work (`list_accounts` reads through the user's store: route its `GetAccounts` through `withUserDB` now).
  - Document the three variables.

- [ ] **Step 4: Run the task's fork tests and the packages** — the Step 2 command, then `go test -count=1 ./internal/handler/ ./internal/auth/ ./internal/server/` → ok.

- [ ] **Step 5: Commit, push the fork, publish the image.** Branch `aura`; title `Accept tokens from a trusted issuer on the MCP server in managed mode`. Push; dispatch `.github/workflows/docker.yml` on `aura` (`gh workflow run docker.yml -R chetto1983/gofer --ref aura`); if the fork's Actions are disabled, stop and ask the operator to enable them (their switch). Resolve the digest.

- [ ] **Step 6: Aura wiring, with failing tests first.**
  - Update the pinned tests above to expect `mail` / `recipe:mail` (4 sidecars, the new compose lines), and add `TestAllowedMCPResourceAcceptsGofer` beside `allowedMCPResource`'s tests: `http://aura-gofer:8090/mcp`, `http://127.0.0.1:8097/mcp`, each with and without `/` → allowed; `http://aura-gofer:8090/` → refused.
  - Run them (red), then implement: `sidecarurl.Gofer()` (compose name in a container, loopback `AURA_GOFER_PORT` default 8097 otherwise, like `PIM()`); the catalog entry (`ServerTypeStreamableHTTP`, URL `Gofer()+"/mcp"`, `TrustTrustedRecipe`, `UsesOAuth`, runtime `local`); the three gates and the egress exemption for `recipe:mail`.
  - `compose.yaml`: service `aura-gofer`, image `${AURA_GOFER_IMAGE:-ghcr.io/chetto1983/gofer:<tag>@sha256:<digest>}`, `pull_policy: ${AURA_GOFER_PULL_POLICY:-missing}`, port `127.0.0.1:${AURA_GOFER_PORT:-8097}:8090`, volume `aura-gofer-data:/data`, `depends_on: aura: service_started`, `restart: unless-stopped`, healthcheck on Gofer's health route (read it in `internal/server`), environment `GOFER_AUTH_MODE=managed`, `GOFER_ADDR=0.0.0.0:8090`, `GOFER_BASE_URL=http://127.0.0.1:8097`, `GOFER_TRUSTED_HOSTS=aura-gofer:8090` (no `GOFER_ALLOW_INSECURE_LAN`; amended 2026-12-02 after Task 1's measurement, spec §1), `GOFER_SECRET_KEY=${AURA_GOFER_SECRET_KEY}` (generated where the installer generates the other sidecar secrets; find it before choosing), `GOFER_MCP_ISSUER=http://127.0.0.1:9080`, `GOFER_MCP_JWKS_URL=http://aura:9080/oauth/jwks`, `GOFER_MCP_AUDIENCES=http://127.0.0.1:8097/mcp,http://127.0.0.1:8097/mcp/,http://aura-gofer:8090/mcp,http://aura-gofer:8090/mcp/`, `TZ`. If `GOFER_ALLOWED_CIDRS` refuses Aura's container by default, set it to the compose networks and record why.
  - Updater: add `aura-gofer` to `SIDECARS` and `MCP_SIDECARS`; run `scripts/aura_image_update_test.sh`.
  - Run the Aura tests by name (green), commit, `make payload-manifest`, commit the manifest.

- [ ] **Step 7: Live on the VM.** Push Aura `master`; wait for CI green on the SHA and the VM's updater. Then:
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

- [ ] **Step 1: Write the failing test** `TestManagedMCPAddAccountLandsInTheUsersStore`: managed fixture, Aura token for user A, `add_account` against the fixture's fake IMAP/SMTP server (the one `mcp_test.go`'s personal tests use), then `list_accounts` for A shows it and `list_accounts` for user B is empty; the account row lives in A's per-user database, not the system DB.
- [ ] **Step 2: Run it** → fails (the personal-mode handler writes to the central DB or panics without user storage).
- [ ] **Step 3: Implement** the dispatch: substitute `PathValues` into `Path`, build the request on `ctx` (which carries the user from `mcpBegin`), `h.mcpDispatch.ServeHTTP(rec, req)`. Remove the handler argument from every call site; a tool whose handler has no route in managed mode (none expected, `user_storage.go` was checked on 2026-12-02) fails its test, and the fix is a route, not a special case.
- [ ] **Step 4: Run** `go test -count=1 ./internal/handler/ ./internal/server/` → ok, the existing personal-mode MCP tests included.
- [ ] **Step 5: Commit, push, publish the image, bump Aura's pin** (digest resolved at landing; payload manifest).
- [ ] **Step 6: Live.** GreenMail on the VM's compose network, its host approved as a private target in Gofer. One agent turn: "aggiungi su mail l'account aura-misura@<greenmail host> con password aura-misura" → `add_account` succeeds; `list_accounts` shows it; the existing second identity's agent lists none. Verification file, stop.

### Task 3: Reads use the user's store, so the agent reads its own mail and nobody else's

**Files:** fork `mcp_tools_read.go`, `mcp_tools_mail_write.go`, `mcp_tools_manage.go`, `mcp_tools_accounts.go`, `mcp_tools_calendar.go`, `mcp_tools_contacts.go`, `mcp_mailboxes.go`, `mcp_managed_test.go`.

**Interfaces:**
- Produces: `func (h *Handler) withMCPStore(ctx context.Context, fn func(*storage.DB) error) error` = `h.withUserDB(ctx, h.userID(ctx), fn)` (personal mode passes `h.db`).

- [ ] **Step 1: Write the failing tests** in `mcp_managed_test.go`:
  - `TestManagedMCPReadsTheUsersMail`: A's account has one synced message ("Lunch on Friday?" from `alex@example.com`); A's `list_folders`, `list_messages`, `read_message`, `search_messages "lunch"` and `get_unread_summary` find it.
  - `TestManagedMCPToolsCannotReachAnotherUsersMail`: B calls `read_message`, `list_messages` (A's folder id), `tag_messages` and `mark_messages` with A's ids → each answers as for an id that does not exist; A's message is unchanged.
- [ ] **Step 2: Run them** → fail.
- [ ] **Step 3: Implement**: every direct `h.db.` in the listed files goes through `withMCPStore`, except the central ones (`VerifyMCPToken`, `mcp_oauth.go`, `mcp_settings.go`). `h.accountStore.GetEditData` (`mcp_tools_accounts.go:296,465,569,585`) and `h.syncer.UpdateInterval` (`mcp_tools_manage.go:636`) use the managed equivalents the web routes use; read them from the routes registered in `user_storage.go`.
- [ ] **Step 4: Run** `go test -count=1 ./internal/handler/ ./internal/server/` → ok.
- [ ] **Step 5: Commit, push, image, Aura pin.**
- [ ] **Step 6: Live.** Send one `[aura-misura]` mail into the GreenMail mailbox from the VM. Agent A: "leggi l'ultima mail su mail" → subject and sender right, `date` RFC 3339. The second identity's agent, given A's message id: not found. Verification file, stop.

### Task 4: The whole tool set in managed mode, and the plan's closing run

**Files:** fork `mcp_managed_test.go`, any tool file a failing test points at; Aura the verification file.

- [ ] **Step 1: Write the failing test** `TestManagedMCPEveryToolAnswersForAnAuraToken`: for every tool in `mcpToolScopes` (`mcp_tool_scopes.go`), call it in the managed fixture with placeholder arguments (as `TestMCPToolScopesMatchTheTools` does) and require an answer that is not a panic, a 404 from the mux, or a "user storage unavailable" error. Plus `TestManagedMCPToolsListForAnAuraToken`: `tools/list` returns every tool the user's scopes allow (the same count as a personal full token).
- [ ] **Step 2: Run it** → the failing tools are the work list.
- [ ] **Step 3: Fix each** in the tool or its route (no special cases in `mcpInvoke`).
- [ ] **Step 4: Run** `go test -count=1 ./internal/handler/ ./internal/server/ ./internal/notifications/ ./internal/auth/` → ok.
- [ ] **Step 5: Commit, push, image, Aura pin.**
- [ ] **Step 6: Live, the plan's closing run.** Agent A on the GreenMail account: `save_draft` then `discard_draft`; `tag_messages` with `[aura-misura]`; `save_contact` local then `delete_contact`; `send_message` to the GreenMail address itself, approved on its card. Every `[aura-misura]` item deleted. The second identity sees none of it. Record each card approved. Final whole-branch review of both repos, then the verification file's closing section ("what this does not prove": OAuth accounts, the cockpit connect flows, the day, risk rows, all in plans 2-4). GreenMail removed. Stop.

---

## Self-review notes

- Spec coverage: §1 (deployment) Task 1; §2 (token = identity, first sight, scopes) Task 1; §3 (MCP in managed mode) Tasks 1-4; §9 scopes and identity-deletion: scopes in Task 1, deletion belongs to plan 2's instance routes. §4-8 are plans 2-4.
- Proportion: four tasks, each a live slice; no function bodies beyond the verifier's composition, which the operator's "native SDKs" rule fixes.
