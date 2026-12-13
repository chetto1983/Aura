# A remote MCP server's credentials take effect, and a refusal says why: Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** An env or trust edit reaches the mounted server at once, an env key a remote server would ignore is refused when it is saved, and a 401/403 from a remote server reaches the model with the server's own words and where the credential is set.

**Architecture:** Three vertical slices on code that already exists. (1) The governance write adapter remounts after an env or trust edit, as it already does after enable. (2) A pure check in `internal/mcp` refuses an Env key that `httpAuthFromEnv` and `OAuthSettingsFromEnv` would not read. It runs on the server being written (cockpit edit, cockpit install, CLI). Its error maps to a 400 whose sentence the env form shows. (3) A RoundTripper on the streamable-HTTP client records the body of a 401/403 into a slot carried by the call's context. The MCP bridge reads that slot when a call fails and rewrites the error the model sees.

**Tech Stack:** Go (go-sdk v1.9.0 streamable client, `net/http`), React + TanStack Query + vitest for the env form.

**Spec:** `docs/superpowers/specs/2026-12-13-mcp-remote-credentials-design.md`

## Global Constraints

- No file over 600 LOC. Refactor on touch, and no dead code.
- Model-facing text is in English. The cockpit labels it names are the Italian UI strings: `Governance → Server MCP → "Modifica ambiente"`.
- Accepted Env keys on a `streamable_http` server: `MCP_BEARER_TOKEN`, `MCP_HEADER_<NAME>` with a non-empty `<NAME>`, `MCP_OAUTH_CLIENT_ID`, `MCP_OAUTH_CLIENT_SECRET`, `MCP_OAUTH_SCOPES`, `MCP_OAUTH_AUTHORIZATION_URL`, `MCP_OAUTH_TOKEN_URL`, `MCP_OAUTH_REDIRECT_URL`, `MCP_OAUTH_DISABLED`. Read the list from the constants in `internal/mcp/oauth_config.go`, never retype it.
- The ignored-key check runs on the server being written, **never** inside `validateManagedServers`. That function validates every row on every write, so one stale row would block every unrelated write.
- The OAuth path is unchanged. The go-sdk hands a 401/403 to `OAuthHandler.Authorize` before any error forms (`mcp/streamable.go`, go-sdk v1.9.0, the `resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden` branch). Nothing in this plan reads `WWW-Authenticate` or alters the status code.
- Go tests run in WSL: `time go test -race -count=1 -run '<names>' ./<pkg>/`. Web tests run on the Windows host from `D:\Aura\web`: `npx vitest run src/governance/__tests__/McpEnvEditForm.test.tsx`.
- Commit from WSL with `LEFTHOOK_BIN=$HOME/go/bin/lefthook git -c core.hooksPath=.git/hooks commit …`, by pathspec, because a parallel session has uncommitted work in `internal/arcadedb` and `internal/docfields`. No AI attribution.
- Every task ends with an E2E on the lab VM, through the real agent, after push and the updater. The task's paragraph in `docs/superpowers/verification/2026-12-13-mcp-remote-credentials.md` is written, then you **stop and evaluate with the operator** before the next task.
- E2E writes are named `[aura-misura]` or `X_AURA_MISURA` and are removed afterwards. Claude never types an API key: the operator types any real credential.

## Review Focus

1. **A refused env edit saves nothing.** The check returns inside the `update` closure before the transaction commits, so there is no registry change and no `edit` audit row. The test lives in Task 2.
2. **A disabled server stays unmounted after an env or trust edit.** An edit must not bring back a server the operator switched off. The test lives in Task 1.
3. **A 401/403 body that is not JSON, empty or huge.** The recorder reads at most 4096 bytes, always hands the SDK a body that replays exactly what it read, and records an empty text, not garbage, for a non-UTF-8 body. The test lives in Task 3.
4. **Two calls failing at once on one session.** Each call's refusal lands in its own slot (the slot rides the call's context), with `-race` clean. The test lives in Task 3.
5. **A server that keeps refusing after OAuth's retry.** The second 403, the one after `Authorize` returned, is what gets recorded, and the error still wraps the SDK's own (`errors.Is` keeps working). The test lives in Task 3.

## Decisions taken while writing this plan

- **"Runnable" is decided by `mcpmanager.RunnableManagedServers` on the document just saved, not by `Enabled` alone.** A server outside the active profile is not mounted at boot, and an edit must not mount it either.
- **The refusal slot rides the call's context.** The go-sdk builds the POST with `http.NewRequestWithContext(ctx, …)` from `Write(ctx, msg)` (`mcp/streamable.go`, go-sdk v1.9.0). A context value therefore reaches the RoundTripper without shared state. Task 3's first test proves that the context reaches the transport in practice. If that test cannot be made to pass, stop and ask: do not fall back to per-session state.
- **The ignored-key error is a typed error, `*mcp.RemoteEnvIgnoredError`.** `internal/agui` maps it with `errors.As` to a 400 carrying the JSON `{"error": …}` shape. The web client already reads that shape into `HttpError.reason`, and `McpInstallPanel` already shows it.
- **`TrustApprove` keeps its probe after the remount.** The probe still answers with the live tool count, so an enabled server is started twice: once to mount, once to probe.
- **No new i18n strings.** The env form shows `HttpError.reason` when there is one, and otherwise the existing `governance.error`.

## File structure

| File | Change |
|---|---|
| `cmd/aura/serve_governance_write.go` | `SetServerEnv`, `TrustApprove` remount; `SetServerEnv`, `InstallServer` run the ignored-key check |
| `cmd/aura/serve_governance_write_test.go` | remount tests, refused-edit test |
| `internal/mcp/remote_env.go` (new) | `RemoteEnvIgnoredError`, `RefuseIgnoredRemoteEnv` |
| `internal/mcp/remote_env_test.go` (new) | the check's table test |
| `cmd/aura/mcp_add.go`, `cmd/aura/mcp.go` | CLI `add` / `install` run the check |
| `internal/agui/governance_write_api.go` | `writeMCPWriteError` maps the typed error to 400 |
| `web/src/governance/McpEnvEditForm.tsx` + its test | show `HttpError.reason` |
| `internal/mcp/refusal.go` (new) | `Refusal`, `WatchRefusals`, `withRefusalWatch`, `refusalText`, `RefusalError` |
| `internal/mcp/refusal_test.go` (new) | transport-level tests against an httptest SDK server |
| `internal/mcp/sdkclient.go` | wrap the HTTP client with `withRefusalWatch` |
| `internal/agent/mcptools/bridge_call.go` + a test | watch the call, rewrite the error |
| `prd.md` §13 | one dated paragraph (Task 2) |
| `docs/superpowers/verification/2026-12-13-mcp-remote-credentials.md` (new) | one paragraph per task |

---

### Task 1: An env or trust edit remounts the live server

Model: `sonnet` (implementer and review).

**Files:**
- Modify: `cmd/aura/serve_governance_write.go` (`SetServerEnv` at :108, `TrustApprove` at :128)
- Test: `cmd/aura/serve_governance_write_test.go`

**Interfaces:**
- Consumes: `(*liveMCPMount).MountNow(ctx, name string, server mcp.ManagedServer)` (it already replaces an existing mount); `mcpmanager.RunnableManagedServers(mcp.ManagedConfig) (map[string]mcp.ManagedServer, error)`; the test helpers `withMemoryMCPRegistry`, `seedMCPRegistry`, `newTestLiveMount`, `dyingStdioServer`, `withBootMountBudget`.
- Produces: `runnableAfter(doc *mcp.ManagedConfig, name string) (mcp.ManagedServer, bool)` in `serve_governance_write.go`, used by both methods inside their `update` closure.

- [ ] **Step 1: Write the failing tests** in `serve_governance_write_test.go`, modelled on `TestSetEnabledMountsWithoutTheBootBudget`:
  - `TestSetServerEnvRemountsARunnableServer`: seed `dyingStdioServer` as `"slow"` (Enabled nil), call `SetServerEnv(ctx, "admin", "slow", []string{"FLAG=1"})` on `mcpWriteAdapter{live: newTestLiveMount()}`, and assert `starts() == 1`.
  - `TestSetServerEnvLeavesADisabledServerUnmounted`: the same with `Enabled = &false`, and assert `starts() == 0`.
  - `TestTrustApproveRemountsARunnableServer`: seed it enabled, call `TrustApprove(ctx, "admin", "slow", mcp.TrustTrustedLocal, "e2e")`, and assert `starts() == 2` (the mount and the probe).
  - `TestTrustApproveLeavesADisabledServerUnmounted`: the same with it disabled, and assert `starts() == 1` (the probe only).
- [ ] **Step 2: Run them and see them fail.** Run `time go test -race -count=1 -run 'TestSetServerEnv(Remounts|Leaves)|TestTrustApprove(Remounts|Leaves)' ./cmd/aura/`. Expected: FAIL, with starts 0 where 1 is wanted (env) and 1 where 2 is wanted (trust).
- [ ] **Step 3: Implement.** Write `runnableAfter` using `RunnableManagedServers(*doc)`, and return its error out of the closure. In both methods, capture `(server, runnable)` inside the `update` closure, and call `a.live.MountNow(ctx, name, server)` after the update when `runnable`. In `TrustApprove` this goes before the probe. Update the file's header comment, which lists who remounts.
- [ ] **Step 4: Run the Step 2 tests plus the existing `TestSetEnabled*`. Expected: PASS.**
- [ ] **Step 5: Commit** `cmd/aura/serve_governance_write.go cmd/aura/serve_governance_write_test.go`: "Remount an MCP server when its env or trust changes".
- [ ] **Step 6: E2E on the lab VM.** Push, then wait for "Publish Aura edge image" green and the updater. In the cockpit (Claude in Chrome), open Governance → Server MCP → maps → Modifica ambiente, add `MCP_HEADER_X_AURA_MISURA` = `1` and save. In the VM log, `mcp live unmounted` and `mcp live mounted` for `maps` follow the `edit` audit row within seconds. Ask Aura for "una pizzeria a Caraglio con maps": it answers with places. Remove the key, and the same remount lines appear. Write the Task 1 paragraph of the verification file, then stop for the operator.

### Task 2: An env key a remote server would ignore is refused, and the form says why

Model: `sonnet` (implementer and review).

**Files:**
- Create: `internal/mcp/remote_env.go`, `internal/mcp/remote_env_test.go`
- Modify: `cmd/aura/serve_governance_write.go` (`SetServerEnv`, `InstallServer`), `cmd/aura/mcp_add.go` (the end of the add parse, beside `checkMCPAddShape`), `cmd/aura/mcp.go` (recipe install, the line after `server.Env = append(…)` at :165), `internal/agui/governance_write_api.go` (`writeMCPWriteError`), `web/src/governance/McpEnvEditForm.tsx` (the `mutation.isError` alert at :273), `prd.md` §13
- Test: `cmd/aura/serve_governance_write_test.go`, `internal/agui/` (the existing write API test file that covers `writeMCPWriteError`), `web/src/governance/__tests__/McpEnvEditForm.test.tsx`

**Interfaces:**
- Produces:
  - `type RemoteEnvIgnoredError struct{ Server, Key string }` with `Error() string`.
  - `func RefuseIgnoredRemoteEnv(name string, server ManagedServer) error`. It returns nil for a server that is not `streamable_http`. For an HTTP server it returns `*RemoteEnvIgnoredError` for the first Env entry whose key is not accepted. An entry with no `=` is judged by the whole entry as its key.
  - Exact `Error()` copy: `MCP server %q is remote, so %s would never be sent. A remote server reads only MCP_HEADER_<NAME> (sent as the HTTP header NAME, with "_" as "-": MCP_HEADER_X_GOOG_API_KEY is sent as X-Goog-Api-Key), MCP_BEARER_TOKEN and the MCP_OAUTH_* settings.`

- [ ] **Step 1: Write the failing table test** `TestRefuseIgnoredRemoteEnv` in `remote_env_test.go`:
  - an HTTP server with `GOOGLE_MAPS_API_KEY=x` → `errors.As` gives `Key == "GOOGLE_MAPS_API_KEY"` and `Server == "maps"`, and the message contains `MCP_HEADER_X_GOOG_API_KEY`;
  - `MCP_HEADER_X_GOOG_API_KEY=x`, `MCP_BEARER_TOKEN=x`, `MCP_OAUTH_DISABLED=true` and every other `MCP_OAUTH_*` constant → nil;
  - `MCP_HEADER_=x` → refused (empty header name);
  - `NOEQUALS` → refused with `Key == "NOEQUALS"`;
  - a stdio server carrying `GOOGLE_MAPS_API_KEY=x` → nil.
- [ ] **Step 2: Write the failing adapter test** `TestSetServerEnvRefusesAKeyARemoteServerIgnores`: seed `"maps"` as `{Type: streamable_http, URL: "https://mapstools.googleapis.com/mcp"}`, then call `SetServerEnv(…, []string{"GOOGLE_MAPS_API_KEY=x"})`. Assert that `errors.As` finds the typed error and that `readMCPRegistry(t).MCPServers["maps"].Env` is still empty. The audit row shares the registry write's transaction, so a refused closure writes neither; the VM check in Step 10 reads `aura.mcp_audit`.
- [ ] **Step 3: Write the failing API test** `TestMCPWriteErrorMapsAnIgnoredRemoteKeyTo400`: `writeMCPWriteError` with a wrapped `*mcp.RemoteEnvIgnoredError` answers 400, and its JSON body's `error` equals the sanitized `Error()`.
- [ ] **Step 4: Write the failing vitest.** In `McpEnvEditForm.test.tsx`, make the mocked `setMcpServerEnv` reject with `new HttpError(400, 'MCP server "maps" is remote, …')`. After submit, the alert shows that reason. A rejection without a reason still shows `governance.error`.
- [ ] **Step 5: Run all four and see them fail.** Go, in WSL: `time go test -race -count=1 -run 'TestRefuseIgnoredRemoteEnv|TestSetServerEnvRefuses|TestMCPWriteErrorMapsAnIgnoredRemoteKeyTo400' ./internal/mcp/ ./cmd/aura/ ./internal/agui/`. Web, on Windows: `npx vitest run src/governance/__tests__/McpEnvEditForm.test.tsx`. Expected: FAIL.
- [ ] **Step 6: Implement.**
  - `remote_env.go`: the accepted prefixes and keys come from `oauth_config.go`'s constants plus `"MCP_BEARER_TOKEN"` and `"MCP_HEADER_"`. If the bearer and header names are still string literals in `httpAuthFromEnv`, lift them to constants and use them in both places.
  - The adapter's `SetServerEnv` calls the check inside the `update` closure, after `mcpmanager.SetServerEnv`, on `doc.MCPServers[name]`. `InstallServer` calls it right after `buildInstallServer`. `mcp_add.go` and `mcp.go` call it where their server is complete.
  - `writeMCPWriteError` gets an `errors.As` case → `writeJSONStatus(w, http.StatusBadRequest, map[string]string{"error": sanitizeErr(err)})`.
  - The form uses the alert copy `error instanceof HttpError && error.reason !== '' ? error.reason : t('governance.error')`, following `McpInstallPanel.installFailureMessage`.
- [ ] **Step 7: Run Step 5's commands again, plus the existing `TestSetServerEnv*` in `internal/mcp/manager` and the existing form tests. Expected: PASS.**
- [ ] **Step 8: PRD.** Add one dated bold paragraph to `prd.md` §13, `**2026-12-13 — a remote server's Env.**`. It says which keys a `streamable_http` server reads, that any other key is refused at write time (cockpit, install, CLI) and why (the Maps afternoon, a key stored as `GOOGLE_MAPS_API_KEY`), and that an env or trust edit remounts. It also says what this does not prove: header names containing `_` cannot be expressed.
- [ ] **Step 9: Commit** the files above by pathspec: "Refuse an env key a remote MCP server would never send".
- [ ] **Step 10: E2E on the lab VM.** Push, then the updater. In the cockpit, on maps, add `GOOGLE_MAPS_API_KEY` = `x` and save. The form shows the sentence above, nothing is saved, no `edit` audit row appears, and a maps call through Aura still works. Write the Task 2 paragraph, then stop for the operator.

### Task 3: A 401/403 reaches the model with the server's words and where the credential lives

Model: `opus` (implementer and review): transport, body handling, concurrency.

**Files:**
- Create: `internal/mcp/refusal.go`, `internal/mcp/refusal_test.go`
- Modify: `internal/mcp/sdkclient.go` (`openSDKHTTP`, after `withBusyRetry`), `internal/agent/mcptools/bridge_call.go` (`Execute`, around `b.srv.CallTool` at :83)
- Test: `internal/mcp/refusal_test.go`, and a bridge test in `internal/agent/mcptools/` beside `managed_mount_test.go`

**Interfaces:**
- Produces (in `internal/mcp`):
  - `type Refusal struct{ Status int; Text string }`
  - `func WatchRefusals(ctx context.Context) (context.Context, func() (Refusal, bool))`: the returned func reports the last 401/403 recorded on requests made with that context. It is safe to call concurrently with the transport.
  - `func withRefusalWatch(base *http.Client) *http.Client`, the same wrapping style as `withStaticHeaders`.
  - `func refusalText(body []byte) string`: from a JSON-RPC response, `result.content[*].text` joined with a space, or `error.message`. Otherwise valid UTF-8 text, trimmed and capped at 300 runes. Otherwise `""`.
  - `func RefusalError(err error, r Refusal) error`. It wraps `err` (`errors.Is` keeps working), and its text is:
    `the server refused the call (HTTP 403): "Permission denied on the service." Its credentials are set by an operator in Governance → Server MCP → "Modifica ambiente", as MCP_HEADER_<NAME> (an HTTP header) or MCP_BEARER_TOKEN; Aura cannot change them.`
    The quoted part is omitted when `Text == ""`. The status is `r.Status`. The SDK's error follows after `: `.
- Constant: `refusalPeekBytes = 4096`.

- [ ] **Step 1: Write the fixture and the failing transport tests** in `refusal_test.go`. The fixture `startRefusingSDKServer(t, status int, body string)` follows `startThrottledSDKServer`: initialize and `tools/list` pass through the real SDK handler, while every `tools/call` gets `status` and `body`. The tests:
  - `TestARefusedCallRecordsTheServersText`: status 403 with Google's measured body `{"id":2,"jsonrpc":"2.0","result":{"content":[{"text":"Permission denied on the service.","type":"text"}],"isError":true}}`. Open with `OpenSDKSession` on `{Type: streamable_http, URL: ts.URL, Env: ["MCP_OAUTH_DISABLED=true"]}`, then `CallTool` on the `WatchRefusals` context. Expect an error, and `Refusal{403, "Permission denied on the service."}`.
  - `TestARefusalSurvivesTheAuthorizationRetry`: the same with no env, so the OAuth handler is present and `Authorize` runs on the 403. The refusal is still recorded with the same text.
  - `TestRefusalTextShapes`, a table over `refusalText`: a JSON-RPC `error.message`; plain text `Forbidden by policy\n` → `Forbidden by policy`; 10 KB of text → 300 runes; invalid UTF-8 → `""`; empty → `""`.
  - `TestTheSDKStillReadsARefusedBody`: a 403 whose body is a JSON-RPC **error** still reaches the caller's error as the SDK formats it today (the peek replays the body).
  - `TestConcurrentRefusalsStayInTheirOwnSlot`: two goroutines call on one session with two watched contexts. Each slot holds a refusal, and `-race` is clean.
  - `TestRefusalErrorWording`: the exact copy above, with and without `Text`, and `errors.Is(RefusalError(err, r), err)`.
- [ ] **Step 2: Run and see them fail.** Run `time go test -race -count=1 -run 'Refus' ./internal/mcp/`. Expected: FAIL, undefined.
- [ ] **Step 3: Implement `refusal.go`.** The RoundTripper calls the base. On 401/403, when the request's context carries a watch, it reads up to `refusalPeekBytes`, replaces `resp.Body` with a ReadCloser over `io.MultiReader(bytes.NewReader(peek), resp.Body)` that closes the original, and records the refusal under the slot's mutex. Wire it in `openSDKHTTP` as `httpClient = withRefusalWatch(httpClient)` after `withBusyRetry`, which is after the OAuth handler is built, so the authorization server's own requests are never watched. Update that function's comment on the order.
- [ ] **Step 4: Run Step 2's command. Expected: PASS.**
- [ ] **Step 5: Write the failing bridge test** `TestABridgedCallCarriesTheServersRefusal` in `internal/agent/mcptools`. Mount the refusing fixture through `MountManagedServerWithOptions`, as `mountFixtureURL` does, then `Execute` the bridged tool from the registry. The returned error text contains `Permission denied on the service.` and `MCP_HEADER_<NAME>`. A second case, a 500 instead of a 403, leaves the error as it is today.
- [ ] **Step 6: Run** `time go test -race -count=1 -run 'TestABridgedCallCarriesTheServersRefusal' ./internal/agent/mcptools/`. Expected: FAIL.
- [ ] **Step 7: Implement in `Execute`.** `callCtx, refused := mcp.WatchRefusals(callCtx)` goes right before `b.srv.CallTool`. On error, if `refused()` reports one, set `err = mcp.RefusalError(err, r)` before `boundedMCPError`.
- [ ] **Step 8: Run Steps 2 and 6, plus `./internal/mcp/` tests named `Busy|Header|Auth` (the neighbours of the wrapped client). Expected: PASS.**
- [ ] **Step 9: Commit** by pathspec: "Carry a remote MCP server's refusal and where its credential lives".
- [ ] **Step 10: E2E on the lab VM.** Push, then the updater. In the cockpit, install a custom server `maps-aura-misura` with URL `https://mapstools.googleapis.com/mcp` and no env. Ask Aura to use `maps-aura-misura` to find a pizzeria in Caraglio. The tool error card shows `Permission denied on the service.` and the hint. Aura's reply points to "Modifica ambiente" and `MCP_HEADER_…` and invents no field. Then remove `maps-aura-misura` and check that `maps` still answers. Write the Task 3 paragraph and the file's "what this does not prove", then stop for the operator.

---

## After the last task

One whole-branch review on `opus`. Then the push recipe from WSL, CI green on the pushed SHA, and the verification file complete. Minors found along the way are fixed in the next commit that touches their file, or in one sweep before the final review.
