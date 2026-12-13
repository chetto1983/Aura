# A remote MCP server's credentials as HTTP headers: Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** The operator and the model name a remote MCP server's credential as the vendor documents it, an HTTP header or a Bearer token, in the cockpit, the CLI and every message, over the env storage measured live on 2026-12-13.

**Architecture:** Two vertical slices. (1) Server side: the CLI takes `--header "Name: value"`, a header name is checked as an HTTP field name on every write, the ignored-key 400 carries a code and the key, and the refusal hint names the server and "an HTTP header or a Bearer token". (2) Cockpit: a remote server's "Modifica ambiente" becomes Header HTTP / Token (Bearer) / OAuth (avanzate), translating a header name to its stored key `MCP_HEADER_<name>` and back; the API keeps its env list.

**Tech Stack:** Go (`net/http`, `golang.org/x/net/http/httpguts`), React + TanStack Query + react-i18next + vitest.

**Spec:** `docs/superpowers/specs/2026-12-13-mcp-remote-headers-design.md`

## Global Constraints

- No file over 600 LOC; refactor on touch; no dead code; comments only for a non-obvious why.
- Model-facing and CLI text in English; cockpit text through i18n, `en` and `it` both.
- Storage, sealing, redaction, the four-state merge and the API's env list do not change. A header is stored as `MCP_HEADER_<name as typed>`; `httpAuthFromEnv` (`internal/mcp/sdkclient.go`) already sends it, and a stored `_` is sent as `-`.
- An existing row keeps its stored key verbatim on save. Only a row added in this form gets a key built from a header name (spec, decision 1).
- A header name with `_` is refused where it is typed (cockpit, CLI): it cannot round-trip. The server-side check accepts it, because old rows are stored that way.
- The ignored-key check stays on the server being written, never in `validateManagedServers`.
- Go tests in WSL: `time go test -race -count=1 -run '<names>' ./<pkg>/`. Web tests on the Windows host from `D:\Aura\web`: `npx vitest run <files>`.
- Commit from WSL with `LEFTHOOK_BIN=$HOME/go/bin/lefthook git -c core.hooksPath=.git/hooks commit …`, by pathspec: parallel sessions commit on master. No AI attribution.
- Each task ends with its E2E on the lab VM after push and the updater ("Aggiorna subito" when the edge image is green, operator's standing go-ahead of 2026-12-13), its paragraph in `docs/superpowers/verification/2026-12-13-mcp-remote-headers.md`, then a stop with the operator.
- E2E writes are named `X-Aura-Misura` or `maps-aura-misura` and removed afterwards. Claude never types a real credential.

## Review Focus

1. **Saving a form that shows an old `MCP_HEADER_X_GOOG_API_KEY` row unchanged keeps the stored key and its secret.** The row is labelled `X-GOOG-API-KEY` but submitted as `MCP_HEADER_X_GOOG_API_KEY=${MCP_HEADER_X_GOOG_API_KEY}`. Test in Task 2.
2. **A header typed twice, in two cases (`X-Key`, `x-key`), or equal to a stored `_` row's name.** Refused before saving as a duplicate: header names are case-insensitive. Test in Task 2.
3. **A row the server never reads (`GOOGLE_MAPS_API_KEY`) on a remote server.** Shown as "non inviata" with only a delete control; deleting it lets the save through. Test in Task 2.
4. **`--header` with no colon, an empty name, a space or a colon in the name, an `_`, or on a stdio server.** Each refused with a sentence that names the flag. Test in Task 1.
5. **The refusal hint for a server whose name needs quoting** (`maps-aura-misura`). The hint quotes the name exactly once and the 2048-byte error cap still holds. Test in Task 1.

## Decisions taken while writing this plan

- **The header-name check uses `httpguts.ValidHeaderFieldName`** after the stored `_`→`-` translation, inside `readsRemoteEnvKey`. `golang.org/x/net` is already in `go.mod`.
- **`RefusalError` takes the server name**: `RefusalError(server string, err error, r Refusal) error`. The bridge passes `b.srv.name`.
- **The 400 body for an ignored key is `{"error": <sentence>, "code": "remote_env_ignored", "key": <key>}`.** `HttpError.body` already carries the parsed JSON to the form.
- **The cockpit picks the remote form by `server.runtime === 'remote_http'`**, the value the detail panel already shows for `maps`.
- **The row logic both forms share moves to `web/src/governance/envRows.ts`** (row type, placeholder token, initial rows, the submitted list), so the remote form does not copy `McpEnvEditForm`. The "Segreto memorizzato" hint shows only under a stored row (`present`), in both forms.

## File structure

| File | Change |
|---|---|
| `internal/mcp/remote_env.go` + test | header-name check, reworded `RemoteEnvIgnoredError` |
| `internal/mcp/refusal.go` + test | `RefusalError(server, err, r)`, new hint |
| `internal/agent/mcptools/bridge_call.go`, `bridge_call_refusal_test.go` | pass the server name |
| `cmd/aura/mcp_add.go`, `mcp_add_test.go` | `--header` |
| `internal/agui/governance_write_api.go` + test | 400 body with `code` and `key` |
| `prd.md` §13, `docs/mcp-manager.md` | the 2026-12-13 paragraph and the auth row say "header" |
| `web/src/governance/envRows.ts` (new) + test | shared row model |
| `web/src/governance/remoteHeaders.ts` (new) + test | `headerKey`, `headerNameOf`, `isValidHeaderName`, `classifyRemoteKey` |
| `web/src/governance/McpRemoteAuthForm.tsx` (new) + test | the remote form |
| `web/src/governance/McpEnvEditForm.tsx` | uses `envRows.ts`; hint only under stored rows |
| `web/src/governance/McpServerDetail.tsx` | picks the form; read-only list shows header names for a remote server |
| `web/src/i18n/resources.governance.ts` | `governance.mcp.remote.*` en + it |
| `docs/superpowers/verification/2026-12-13-mcp-remote-headers.md` (new) | one paragraph per task |

---

### Task 1: Headers on the server side, the CLI and the model's words (sonnet)

**Files:**
- Modify: `internal/mcp/remote_env.go`, `internal/mcp/remote_env_test.go`, `internal/mcp/refusal.go`, `internal/mcp/refusal_test.go`, `internal/agent/mcptools/bridge_call.go`, `internal/agent/mcptools/bridge_call_refusal_test.go`, `cmd/aura/mcp_add.go`, `cmd/aura/mcp_add_test.go`, `internal/agui/governance_write_api.go`, `internal/agui/governance_write_api_test.go`, `prd.md`, `docs/mcp-manager.md`

**Interfaces:**
- Produces: `mcp.RefusalError(server string, err error, r mcp.Refusal) error`; the 400 body `{"error","code":"remote_env_ignored","key"}` that Task 2 reads.

- [ ] **Step 1: Write the failing tests**

In `remote_env_test.go`, extend `TestRefuseIgnoredRemoteEnv`: accepted adds `"MCP_HEADER_X-Goog-Api-Key=x"`; refused adds `"MCP_HEADER_X Goog=x"` → key `MCP_HEADER_X Goog`, and `"MCP_HEADER_X:Goog=x"` → key `MCP_HEADER_X:Goog`. Replace `TestRemoteEnvIgnoredErrorWording`'s want with:

```
MCP server "maps" is remote, so GOOGLE_MAPS_API_KEY is never sent. A remote server sends only HTTP headers (Governance → Server MCP → "Modifica ambiente" → Header HTTP, or aura mcp add --header "Name: value"), a Bearer token and the MCP_OAUTH_* settings, and a header name is an HTTP field name: no space, colon or underscore.
```

In `refusal_test.go`, `TestRefusalErrorWording` calls `RefusalError("maps-aura-misura", base, Refusal{Status: 403, Text: "Permission denied on the service."})` and wants:

```
the server refused the call (HTTP 403): "Permission denied on the service." Its credential is set by an operator in Governance → Server MCP → "maps-aura-misura" → "Modifica ambiente", as an HTTP header or a Bearer token; Aura cannot change it. (sending "tools/call": Forbidden)
```

keeps the `errors.Is(got, base)` and the sign-in pass-through checks, and adds: `len(RefusalError("maps-aura-misura", base, Refusal{Status: 403, Text: strings.Repeat("é", 300)}).Error()) < 2048`.

In `bridge_call_refusal_test.go`, `TestABridgedCallCarriesTheServersRefusal` wants `"HTTP 403"`, `"Permission denied on the service."`, `"\"maps\""`, `"an HTTP header or a Bearer token"`; `TestABridgedServerErrorIsNotACredentialRefusal` checks the absence of `"Bearer token"`.

In `mcp_add_test.go`, `parseMCPAddArgs([]string{"maps", "--url", "https://a.test/mcp", "--header", "X-Goog-Api-Key: k"})` yields `Env == []string{"MCP_HEADER_X-Goog-Api-Key=k"}`; two `--header` flags yield two entries in order. Refused rows (each an error containing `--header`): `"--header", "X-Goog-Api-Key"` (no colon), `": k"` (empty name), `"X Goog: k"`, `"X_Goog: k"`, and `"x", "--header", "X-K: v", "--", "srv"` (a stdio server).

In `governance_write_api_test.go`, `TestMCPWriteErrorMapsAnIgnoredRemoteKeyTo400` also decodes the body and wants `code == "remote_env_ignored"` and `key == "GOOGLE_MAPS_API_KEY"`.

- [ ] **Step 2: Run them to see them fail**

Run: `time go test -race -count=1 -run 'TestRefuseIgnoredRemoteEnv|TestRemoteEnvIgnoredErrorWording|TestRefusalErrorWording|TestABridged|TestParseMCPAddArgs|TestMCPWriteErrorMapsAnIgnoredRemoteKeyTo400' ./internal/mcp/ ./internal/agent/mcptools/ ./cmd/aura/ ./internal/agui/`
Expected: FAIL: the new header rows accepted or refused wrongly, the wording mismatches, `--header` unknown, `RefusalError` arity, no `code` in the body.

- [ ] **Step 3: Implement**

- `remote_env.go`: `readsRemoteEnvKey` accepts `MCP_HEADER_<h>` only when `httpguts.ValidHeaderFieldName(strings.ReplaceAll(h, "_", "-"))`; the new `Error()` text above.
- `refusal.go`: `RefusalError(server string, err error, r Refusal) error` with the hint above, server name via `%q`.
- `bridge_call.go`: `mcp.RefusalError(b.srv.name, err, refusal)`.
- `mcp_add.go`: `--header` takes `"Name: value"` (split on the first `:`, both sides trimmed; the name must be non-empty, contain no `_`, and pass `httpguts.ValidHeaderFieldName`) and appends `MCP_HEADER_<name>=<value>`; `mcpAddValueName["--header"] = "\"Name: value\""`; `checkMCPAddShape` refuses a header on a server without `--url`. Update `mcpAddUsage` to show `--header`.
- `governance_write_api.go`: the ignored case writes `map[string]string{"error": sanitizeErr(err), "code": "remote_env_ignored", "key": ignored.Key}` (take the typed value from `errors.AsType`).
- `prd.md` §13: amend the "2026-12-13 — a remote server's Env." paragraph with one sentence: the cockpit and the CLI name a header as the vendor does, stored as `MCP_HEADER_<name>` (prd.md §13, 2026-12-13). `docs/mcp-manager.md`: the "Streamable HTTP auth fails" row says "Set the header in Governance → Server MCP → Modifica ambiente → Header HTTP, or `aura mcp add --header`".

- [ ] **Step 4: Run them to see them pass**

Same command. Expected: PASS.

- [ ] **Step 5: Commit** (pathspec, the files above), subject `Name a remote MCP server's credential as an HTTP header, in the CLI and the model's words`.

- [ ] **Step 6: VM E2E**

Push, wait for "Publish Aura edge image" green, "Aggiorna subito", wait for "the appliance is healthy". Then `docker exec aura aura mcp add maps-aura-misura --url https://mapstools.googleapis.com/mcp --header "X-Aura-Misura: 1"`. The CLI writes the registry from its own process; if the cockpit does not show the server mounted, Disabilita/Abilita it there. Ask Aura in one chat to search "pizzerie a Caraglio" with it. (The spec's acceptance line used `--header "X-Goog-Api-Key: x"`: a fake key may draw a 400 instead of a 403, which is not a refusal, so the run sends a harmless header and no key.) Expected: the tool result carries `"maps-aura-misura"` and `an HTTP header or a Bearer token`. Remove the server. Write the Task 1 paragraph of the verification file, commit it, and stop with the operator.

---

### Task 2: The cockpit's Header HTTP form (sonnet)

**Files:**
- Create: `web/src/governance/envRows.ts`, `web/src/governance/remoteHeaders.ts`, `web/src/governance/McpRemoteAuthForm.tsx`, `web/src/governance/__tests__/remoteHeaders.test.ts`, `web/src/governance/__tests__/McpRemoteAuthForm.test.tsx`
- Modify: `web/src/governance/McpEnvEditForm.tsx`, `web/src/governance/__tests__/McpEnvEditForm.test.tsx`, `web/src/governance/McpServerDetail.tsx`, `web/src/i18n/resources.governance.ts`

**Interfaces:**
- Consumes: the 400 body of Task 1 (`code: "remote_env_ignored"`, `key`), read from `HttpError.body`.
- Produces, in `remoteHeaders.ts`: `headerKey(name: string): string` (`MCP_HEADER_` + name), `headerNameOf(key: string): string | null` (suffix with `_`→`-`, null for a non-header key or an empty suffix), `isValidHeaderName(name: string): boolean` (RFC 9110 tchar without `_`: `/^[!#$%&'*+\-.^`|~0-9A-Za-z]+$/`), `classifyRemoteKey(key: string): 'header' | 'bearer' | 'oauth' | 'ignored'` (`MCP_BEARER_TOKEN` → bearer, `MCP_OAUTH_` prefix → oauth, a key with a non-null `headerNameOf` → header, anything else → ignored).
- Produces, in `envRows.ts`: the `EnvRow` type, `placeholderToken(key)`, `initialRows(envKeys, requiredEnv)`, `submittedEnv(rows): string[]`, `preservedSecret(rows): boolean`, moved from `McpEnvEditForm.tsx` unchanged in behaviour.

- [ ] **Step 1: Write the failing tests**

`remoteHeaders.test.ts`: `headerKey('X-Goog-Api-Key') === 'MCP_HEADER_X-Goog-Api-Key'`; `headerNameOf('MCP_HEADER_X_GOOG_API_KEY') === 'X-GOOG-API-KEY'`; `headerNameOf('MCP_HEADER_') === null`; `headerNameOf('MCP_BEARER_TOKEN') === null`; `isValidHeaderName` true for `X-Goog-Api-Key`, false for `''`, `'X Goog'`, `'X:Goog'`, `'X_Goog'`; `classifyRemoteKey` for `MCP_BEARER_TOKEN`, `MCP_OAUTH_SCOPES`, `MCP_HEADER_X-K`, `GOOGLE_MAPS_API_KEY`.

`McpRemoteAuthForm.test.tsx` (mock `setMcpServerEnv` the way `McpEnvEditForm.test.tsx` does), with `envKeys` = `MCP_HEADER_X_GOOG_API_KEY` (redacted) and `GOOGLE_MAPS_API_KEY` (redacted):
- the Header HTTP section shows a row labelled `X-GOOG-API-KEY`; `GOOGLE_MAPS_API_KEY` shows with the "non inviata" label and a delete button, and no value field;
- saving unchanged with the ignored row deleted submits exactly `['MCP_HEADER_X_GOOG_API_KEY=${MCP_HEADER_X_GOOG_API_KEY}']`;
- adding header `X-Aura-Misura` with value `1` submits `…, 'MCP_HEADER_X-Aura-Misura=1'`; the new row shows no "Segreto memorizzato" hint;
- adding `x-goog-api-key` is refused as a duplicate; adding `X Goog` is refused as invalid; the add button stays disabled in both cases;
- the Token (Bearer) field submits `MCP_BEARER_TOKEN=<value>` when filled, and nothing when left empty and absent;
- a 400 whose body is `{code: 'remote_env_ignored', key: 'GOOGLE_MAPS_API_KEY'}` shows the Italian sentence of `governance.mcp.remote.ignored` with the key, not the English `error`.

`McpEnvEditForm.test.tsx`: a row added in the form shows no "Segreto memorizzato" hint; the existing tests stay green.

- [ ] **Step 2: Run them to see them fail**

Run: `npx vitest run src/governance/__tests__/remoteHeaders.test.ts src/governance/__tests__/McpRemoteAuthForm.test.tsx src/governance/__tests__/McpEnvEditForm.test.tsx`
Expected: FAIL: modules not found, the hint shown under a new row.

- [ ] **Step 3: Implement**

`envRows.ts` from the row logic of `McpEnvEditForm.tsx`; `remoteHeaders.ts` as in Interfaces; `McpRemoteAuthForm.tsx` with props `{serverName, envKeys, onSaved, onClose}` like `McpEnvEditForm`, three sections (Header HTTP, Token (Bearer), OAuth under a native `<details>` labelled "Avanzate: OAuth"), the ignored rows under Header HTTP. `McpServerDetail.tsx` renders `McpRemoteAuthForm` when `server.runtime === 'remote_http'`, and its read-only key list shows `headerNameOf(key) ?? key` for such a server. i18n keys under `governance.mcp.remote`: `headersHeading`, `headerName`, `addHeader`, `headerInvalid`, `headerDuplicate`, `bearerHeading`, `oauthHeading`, `notSent`, `ignored` (with `{{key}}`), in `en` and `it`.

- [ ] **Step 4: Run them to see them pass**

Same command, plus `npx vitest run src/governance/__tests__/McpServerDetail.test.tsx` if it exists. Expected: PASS. Then from `D:\Aura\web`: `npm run typecheck` and `npm run lint`.

- [ ] **Step 5: Commit** (pathspec), subject `Show a remote MCP server's credentials as HTTP headers in the cockpit`.

- [ ] **Step 6: VM E2E through Claude in Chrome**

After the update: open `maps` → "Modifica ambiente". Expected: Header HTTP shows `X-GOOG-API-KEY`, the Token field is empty. Add `X Goog` (refused before saving), then `X-Aura-Misura` = `1`, save. Expected: `mcp live mounted server=maps` right after the `edit` audit row, and a Maps search in chat still answers. Remove `X-Aura-Misura`, save. Write the Task 2 paragraph, commit, push, and stop with the operator.
