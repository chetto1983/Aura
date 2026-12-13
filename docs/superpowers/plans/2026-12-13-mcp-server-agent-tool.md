# mcp_server agent tool Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** The operator asks Aura in chat to search, list, add or remove an MCP server, and Aura does it through the cockpit's own install path, without a secret ever passing through the model.

**Architecture:** One deferred, multiplexed tool `mcp_server` in `internal/agent/tools/`, shaped like `plugin_pack`. It talks to a narrow `MCPServerBackend` interface. At serve boot, an adapter in `cmd/aura` implements that interface over the existing `mcpWriteAdapter` (install, remove), `mcpBoardAdapter` (servers, removable, mounted) and the `identity.create` capability check. `remove` raises a line card (`approval.mcp.remove`) through `ReviewCall`, as `plugin_pack` does. The CLI `aura mcp add --url` stops storing the server `blocked`.

**Tech Stack:** Go 1.26 (`net/http`, `golang.org/x/net/http/httpguts`), React + i18next for the card text, the official MCP registry API (`registry.modelcontextprotocol.io/v0`).

**Spec:** `docs/superpowers/specs/2026-12-13-mcp-server-agent-tool-design.md`

## Global Constraints

- **Who may call.** Operator only: `capabilities.HasCapability(ctx, id, identity.CapIdentityCreate)`. A non-operator is told to ask the operator: Governance → Server MCP.
- **Mutating actions need the operator in the run.** `add` and `remove` refuse when `tools.IsUnobservedDispatch(ctx)` (scheduled or delegated), returning `&OperatorRequiredError{Tool: "mcp_server", What: "<action> <name>"}`. `search` and `list` work everywhere.
- **Secrets.**
  - The model passes credential **names** only. Any name containing `=` is refused with: `names only; the operator types the values in the cockpit`.
  - No tool result carries an env value. `list` prints key names.
- **The cockpit place**, quoted in every reply that leaves an empty row: `Governance → Server MCP → "<name>" → "Modifica ambiente"`.
- **Remote `add`.**
  - `https` only.
  - Header names pass `mcp.HeaderEnvKey`: RFC 9110 token, no `_`, case-insensitive dedup.
  - No `Type` and no trust are set, so `Classify` resolves `streamable-http`/`remote_http`.
  - Saved, then probed fail-soft (unchanged); the reply quotes the probe.
- **Stdio `add`.**
  - `runtime_hint` is `npx` or `uvx` only.
  - `Runtime: box` is always set.
  - The handshake comes before the save (amendment #211, unchanged).
  - `npx` gets `-y`.
- **Remove card.**
  - Key `approval.mcp.remove`; header `Approve MCP server removal?`, in Italian `Approva la rimozione del server MCP?`.
  - Lines: `server: `/`server: `, `runs: `/`esegue: `, `env: `/`ambiente: `.
  - Closing line: `sha256: <digest>`.
- **Registry.**
  - `GET https://registry.modelcontextprotocol.io/v0/servers?search=<q>&limit=<n>`.
  - `limit` defaults to 10, capped at 30.
  - The result is `TrustUntrusted`.
  - Timeout and body cap are copied from `web_fetch`.
- **Copy language.** Model-facing text is in English. The card is in English, and in Italian through `RenderItalian` and the web i18n.
- **Size.** Every file ≤600 LOC. Each action lives in its own `mcp_server_<action>.go`.
- **Tests.** Only the touched tests, by `-run`, from WSL: `go test -race -count=1 -run '<names>' ./<pkg>/`. Web tests run on Windows from `D:\Aura\web` with `npx vitest run <files>`.
- **Commits.** One atomic commit per task from WSL: `LEFTHOOK_BIN=$HOME/go/bin/lefthook git -c core.hooksPath=.git/hooks commit -F <msg> -- <files>`. No AI attribution.
- **Live check.** Each task ends with its VM E2E, its paragraph in `docs/superpowers/verification/2026-12-13-mcp-server-agent-tool.md`, and a stop with the operator.
- **E2E test data.** Writes are named `*-aura-misura` and removed afterwards.

## Review Focus

1. **A model passing a value where a name goes**: `headers: ["X-Goog-Api-Key=AIza..."]`, `env: ["TOKEN=abc"]`. Expected: refused before any install; the value appears in no error, log or result. Pinned by `TestMCPServerAddRefusesValueInName`, Task 1 (headers) and Task 2 (env).
2. **The same server name installed twice.** Expected: the backend's `ErrMCPServerExists` comes back as `server "<name>" is already installed; mcp_server action=list shows it`. Nothing is overwritten. Pinned by `TestMCPServerAddExistingName`, Task 1.
3. **A server re-added under the same name between the card and the accept.** Expected: the accepted removal is refused, because the digest no longer matches. Pinned by `TestMCPServerRemoveRefusesChangedServer`, Task 3.
4. **A registry that is down, slow, or answers with junk or a huge body.** Expected: a plain error that names the registry. No panic, no partial list. Pinned by `TestMCPServerSearchRegistryFailure`, Task 4.
5. **Header names that differ only in case** (`X-Key`, `x-key`). Expected: refused as a duplicate, which matches the CLI. Pinned by `TestMCPServerAddDuplicateHeader`, Task 1.

---

### Task 1: `list` and remote `add`, plus the CLI `--url` trust fix

**Files:**
- Modify: `internal/mcp/remote_env.go`. Export the header-name check and the bearer key.
- Modify: `cmd/aura/mcp_add.go`. `headerEnvEntry` uses `mcp.HeaderEnvKey`; no `blocked` default for `--url`.
- Create: `internal/agent/tools/mcp_server.go`. Spec, args, `Execute` dispatch, operator check, backend interface.
- Create: `internal/agent/tools/mcp_server_list.go`
- Create: `internal/agent/tools/mcp_server_add.go`
- Create: `cmd/aura/serve_mcp_server_tool.go`. The adapter `mcpServerToolBackend`, and the binding.
- Modify: `cmd/aura/serve_adapters.go:294-302`. Register `&tools.MCPServerTool{}` beside `plugin_pack` and return it.
- Modify: `cmd/aura/runtime_tool_handles.go:20`. Add the `MCPServer *tools.MCPServerTool` handle.
- Modify: `cmd/aura/serve_agui.go:318`. Bind `MCPServer.Backend` after `mcpWrite` is built.
- Modify: `internal/agui/governance_write_seam.go:75-80`. The doc comment stops saying "there is NO model-facing path" and names `mcp_server`.
- Modify: `prd.md` §13. One dated paragraph: the tool, operator-only, names-only secrets, remove on a card.
- Modify: `docs/mcp-manager.md`. One row for the tool.
- Test: `internal/mcp/remote_env_test.go`, `cmd/aura/mcp_add_test.go`, `internal/agent/tools/mcp_server_test.go`, `cmd/aura/serve_mcp_server_tool_test.go`

**Interfaces:**
- Produces, in `internal/mcp`:
  - `func HeaderEnvKey(name string) (string, error)`. Returns `"MCP_HEADER_"+name`. Errors when `name` contains `_` or fails `httpguts.ValidHeaderFieldName`.
  - `const BearerTokenEnvKey = "MCP_BEARER_TOKEN"`. This replaces the unexported `envBearerToken`.
- Produces, in `internal/agent/tools`:

```go
type MCPServerBackend interface {
	MayAdminister(ctx context.Context, identityID string) (bool, error)
	Servers() mcp.ManagedConfig
	RemovableServers() map[string]bool
	Mounted(name string) bool
	Install(ctx context.Context, actor string, req MCPServerInstall) (*mcp.ProbeResult, error)
	Remove(ctx context.Context, actor, name string) error
}
type MCPServerInstall struct {
	Name, URL, Command string
	Args, Env          []string
	Box                bool
}
var ErrMCPServerExists = errors.New("mcp server already exists") // the adapter maps agui.ErrMCPServerExists to it
type MCPServerTool struct{ Backend MCPServerBackend; Registry RegistrySearcher /* Task 4 */ }
type mcpServerArgs struct {
	Action      string   `json:"action"`
	Name        string   `json:"name"`
	URL         string   `json:"url"`
	Headers     []string `json:"headers"`
	Bearer      bool     `json:"bearer"`
	RuntimeHint string   `json:"runtime_hint"` // Task 2
	Package     string   `json:"package"`      // Task 2
	Version     string   `json:"version"`      // Task 2
	Args        []string `json:"args"`         // Task 2
	Env         []string `json:"env"`          // Task 2
	Query       string   `json:"query"`        // Task 4
	Limit       int      `json:"limit"`        // Task 4
}
func (t *MCPServerTool) operator(ctx context.Context) (string, error)
func emptyRowsReply(name string, probe *mcp.ProbeResult, emptyKeys []string) string // Task 2 reuses it
```

- **The schema.** Declare all four actions now: `enum ["search","list","add","remove"]`, with every property above. An action that is not built yet returns `mcp_server: action %q is not available yet`. Tasks 2-4 replace that answer, so the deferred spec, which the prompt cache keys on, never changes.
- **The tool Spec.**
  - `Spec{Name: "mcp_server", Deferred: true, Mutating: true, Multiplexed: true, OperationScope: OperationScopeAgent, OperationNormalizer: OperationNormalizerCanonical, ReplayPolicy: ReplayToolResult}`.
  - Summary: `Search the MCP registry, list installed MCP servers, add one (remote URL or an npx/uvx package in the box), or remove one.`

- [ ] **Step 1: Write the failing tests**

  - `internal/mcp/remote_env_test.go`:
    - `TestHeaderEnvKey`. `"X-Goog-Api-Key"` gives `"MCP_HEADER_X-Goog-Api-Key", nil`. `"X_Key"`, `"X Key"`, `""` and `"X:Key"` each return an error.
  - `cmd/aura/mcp_add_test.go`:
    - `TestParseMCPAddURLLeavesTrustUnset`. `parseMCPAddArgs([]string{"maps","--url","https://mapstools.googleapis.com/mcp"})` gives `server.Trust.Class == ""`, and `mcp.Classify(server)` gives trust `mcp.TrustRemoteHTTP` (use the constant `Classify` returns).
    - `TestParseMCPAddURLRefusesTrust`. `--url … --trust local` returns an error containing `--trust`.
    - `TestParseMCPAddStdioStaysBlocked`. A stdio command without `--trust` gives `mcp.TrustBlocked`.
  - `internal/agent/tools/mcp_server_test.go`, with a `fakeMCPServerBackend` recording `Install`/`Remove` calls. The caller is set with `identityctx.WithIdentityID`.
    - `TestMCPServerRefusesNonOperator`. `MayAdminister` returns false. `add` and `list` return an error containing `Governance → Server MCP`, and `Install` is never called.
    - `TestMCPServerAddRemote`. `{action:add, name:"maps-aura-misura", url:"https://mapstools.googleapis.com/mcp", headers:["X-Goog-Api-Key"], bearer:false}`:
      - `Install` gets `MCPServerInstall{Name:"maps-aura-misura", URL:…, Env:["MCP_HEADER_X-Goog-Api-Key="]}`, with `Box` false;
      - the result text contains `X-Goog-Api-Key`, `Governance → Server MCP → "maps-aura-misura" → "Modifica ambiente"`, and the probe's `ToolCount`.
    - `TestMCPServerAddRemoteBearer`. `bearer:true` adds `MCP_BEARER_TOKEN=`.
    - `TestMCPServerAddRefusesHTTP`. `url:"http://example.com/mcp"` returns an error containing `https`, and there is no `Install`.
    - `TestMCPServerAddRefusesValueInName`. `headers:["X-Goog-Api-Key=AIzaSECRET"]` returns an error containing `names only`. The error does not contain `AIzaSECRET`. There is no `Install`.
    - `TestMCPServerAddDuplicateHeader`. `headers:["X-Key","x-key"]` returns an error, and there is no `Install`.
    - `TestMCPServerAddExistingName`. The backend returns `ErrMCPServerExists`, and the error contains `already installed`.
    - `TestMCPServerAddReportsFailedProbe`. The probe has `OK:false, Err:"401"`, and the result contains `401` and the cockpit place.
    - `TestMCPServerAddRefusedUnobserved`. With `WithUnobservedDispatch(ctx)`, `add` returns `*OperatorRequiredError`, and there is no `Install`.
    - `TestMCPServerList`. The backend has a remote server with `Env ["MCP_HEADER_X-Goog-Api-Key=secretvalue","MCP_BEARER_TOKEN=tok"]` and a stdio one:
      - the text contains `X-Goog-Api-Key`, `Bearer`, the URL, and the stdio command;
      - the text contains neither `secretvalue` nor `tok`.
    - `TestMCPServerListUnobserved`. `list` works under `WithUnobservedDispatch`.
  - `cmd/aura/serve_mcp_server_tool_test.go`:
    - `TestMCPServerToolBackendInstallMapsRequest`. The adapter turns `MCPServerInstall{Box:true, Command:"npx", Args:[…]}` into `agui.MCPInstallRequest{Runtime: mcp.RuntimeKindBox, …}` with a fake `agui.MCPWriteProvider`, and maps `agui.ErrMCPServerExists` to `tools.ErrMCPServerExists`.

- [ ] **Step 2: Run them to verify they fail**

  Run: `go test -race -count=1 -run 'TestHeaderEnvKey|TestParseMCPAdd|TestMCPServer' ./internal/mcp/ ./cmd/aura/ ./internal/agent/tools/`
  Expected: compile failure, then FAIL on the undefined names.

- [ ] **Step 3: Implement**

  - **The CLI.** `HeaderEnvKey` replaces the name check inside `headerEnvEntry`.
    - `parseMCPAddArgs` tracks a local `trust` bool the way it tracks `headers`.
    - When `server.URL != ""`, it clears `Trust.Class`. `checkMCPAddShape(server, headers, trust bool)` refuses `trust && URL != ""`, because its only value, `local`, is stdio-only.
    - Fix the parse comment and the usage text.
  - **The tool.**
    - `operator` mirrors `PackTool.operator`. The nil backend error is `mcp_server: installing MCP servers is not available here (no database)`.
    - `add` checks these in order: unobserved; operator; `name` non-empty; `url` XOR `package`, where Task 1 accepts `url` only; `https`; names.
    - The `list` lines are built from `Backend.Servers()`. Remote env keys are shown as header names (`strings.TrimPrefix(key, "MCP_HEADER_")`), `Bearer` and `oauth`; stdio keys are shown as they are.
  - **The adapter.** It holds `agui.MCPWriteProvider`, `agui.MCPBoardProvider` and an `admins func(ctx, id) (bool, error)` that calls `capabilities.HasCapability(ctx, id, identity.CapIdentityCreate)`.
    - `Install` returns `result.Probe`.
    - Bind it only when `mcpWrite != nil`.

- [ ] **Step 4: Run the tests to verify they pass**

  Run: the command from Step 2.
  Expected: PASS.

- [ ] **Step 5: Commit**

  Subject: `Add the mcp_server tool: list and remote add, CLI --url not blocked`. Commit the files above.

- [ ] **Step 6: VM E2E, then stop for the operator**

  - Push with the WSL recipe.
  - Apply the update through `/api/system/update/apply`.
  - In a cockpit chat, ask Aura to add Google Maps' MCP as `maps-aura-misura`, at `https://mapstools.googleapis.com/mcp`, with header `X-Goog-Api-Key`.
  - Expected:
    - the reply names the empty `X-Goog-Api-Key` row and the cockpit place;
    - `aura.mcp_audit` has `install maps-aura-misura`;
    - `aura.tool_invocations` has `mcp_server` `ok`.
  - The operator types the key in the cockpit. Aura then runs one Maps search, which returns results.
  - Ask Aura to `list`. Expected: no value appears.
  - Remove the server from the cockpit.
  - Write the Task 1 paragraph of the verification file.

### Task 2: stdio `add` in the box

**Files:**
- Modify: `internal/agent/tools/mcp_server_add.go`. The `package` branch.
- Test: `internal/agent/tools/mcp_server_test.go`, `cmd/aura/serve_mcp_server_tool_test.go`

**Interfaces:**
- Consumes: `MCPServerInstall`, `emptyRowsReply`, `operator` (Task 1).
- Produces: `func stdioLaunch(hint, pkg, version string, args []string) (command string, launchArgs []string, err error)`.

- [ ] **Step 1: Write the failing tests**

  - `TestStdioLaunchNpx`. `("npx","@modelcontextprotocol/server-everything","1.2.0",["stdio"])` gives `"npx", ["-y","@modelcontextprotocol/server-everything@1.2.0","stdio"]`.
  - `TestStdioLaunchUvx`. `("uvx","mcp-server-time","",nil)` gives `"uvx", ["mcp-server-time"]`. With version `"0.6.2"`, it gives `"mcp-server-time==0.6.2"`. Before writing this, read uv's docs to confirm whether `uvx` needs a non-interactive flag. If it does, add it here and cite the page in a comment.
  - `TestStdioLaunchRefusesHint`. `"docker"`, `"node"` and `""` return an error containing `npx or uvx`.
  - `TestMCPServerAddStdio`. `{action:add, name:"time-aura-misura", runtime_hint:"uvx", package:"mcp-server-time", env:["TZ_KEY"]}`:
    - `Install` gets `Box:true`, `Command:"uvx"` and `Env:["TZ_KEY="]`;
    - the reply names `TZ_KEY` and the cockpit place.
  - `TestMCPServerAddStdioRefusesValueInName`. `env:["TOKEN=abc"]` returns an error containing `names only`, without `abc`.
  - `TestMCPServerAddStdioHandshakeFailed`. The backend returns an error `verify "x": the server did not complete an MCP handshake…`. The result error quotes it, and adds `install it from the cockpit (Governance → Server MCP → install) with the key filled in`.
  - `TestMCPServerAddRefusesURLAndPackage`. Both are set, and the call returns an error.

- [ ] **Step 2: Run them to verify they fail**

  Run: `go test -race -count=1 -run 'TestStdioLaunch|TestMCPServerAdd' ./internal/agent/tools/`
  Expected: FAIL.

- [ ] **Step 3: Implement `stdioLaunch` and the package branch.**

  An env name is checked against `^[A-Za-z_][A-Za-z0-9_]*$`, the shell variable rule. It is not a header.

- [ ] **Step 4: Run the tests to verify they pass**

  Run: the command from Step 2.
  Expected: PASS.

- [ ] **Step 5: Commit**

  Subject: `mcp_server: add an npx/uvx server in the identity's box`.

- [ ] **Step 6: VM E2E, then stop for the operator**

  - Push and update.
  - In chat, ask Aura to add a key-less registry stdio server: `uvx mcp-server-time`, or another the registry lists with no required env. Name it `time-aura-misura`.
  - Expected:
    - installed with `runtime.kind=box`;
    - one of its tools is called in the same chat and answers.
  - Ask to add one that needs its key without the key. Expected: refused, nothing stored, and the reply sends the operator to the cockpit.
  - Remove the server from the cockpit.
  - Write the verification paragraph.

### Task 3: `remove` on a card

**Files:**
- Create: `internal/agent/tools/mcp_server_remove.go`. `remove`, `ReviewCall`, `requireOperatorAccept`.
- Modify: `internal/approvaltext/presentation.go`
  - Add the constant `MCPRemoveKey = "approval.mcp.remove"`.
  - Add the key to the case lists in `Valid`, `requiredParams` and `RenderItalian`, beside `PluginRemoveKey`.
- Modify: `internal/approvaltext/presentation_plugin.go`. Add the `lineCard` for `MCPRemoveKey` with the lines from the Global Constraints.
- Modify: `internal/agui/idempotency_http.go`. Only if the approval route keys card kinds there; check `PluginRemove`'s neighbours first.
- Modify: `web/src/approvals/approvalQuestion.ts`. Add `MCP_REMOVE_KEY`, rendered through `t('approval.question.mcp.remove', params)`.
- Modify: `web/src/i18n/resources.approval.ts`. Add the en and it strings for `approval.question.mcp.remove`.
- Test: `internal/agent/tools/mcp_server_test.go`, `internal/approvaltext/presentation_plugin_test.go`, `web/src/approvals/__tests__/approvalQuestion.test.ts`, or the existing spec file for that module.

**Interfaces:**
- Consumes: `operator`, `MCPServerBackend.Servers/RemovableServers/Remove` (Task 1), `approvalDigest`, `RequireApproval`, `approvaltext.LineCard`.
- Produces:
  - `func (t *MCPServerTool) ReviewCall(ctx context.Context, raw json.RawMessage) (CallReview, error)`;
  - `func mcpRemoveQuestion(name string, s mcp.ManagedServer, digest string) string`.
- **The digest** is `approvalDigest("remove", name, s.URL, s.Command, strings.Join(s.Args, "\x00"))`.
- **The question** is: header, `server: <name>`, `runs: <url | command args>`, `env: <key names comma-separated, or none>`, `sha256: <digest>`.
- **What the accepted call executes:** `{"action":"remove","name":<name>,"digest":<digest>}`. Add `Digest string \`json:"digest"\`` to `mcpServerArgs`. The schema describes it as "Aura sets it on the removal the operator approved. Leave it out."

- [ ] **Step 1: Write the failing tests**

  - `TestMCPServerReviewRemoveCard`. A removable remote server `maps-aura-misura` gives `Needed:true` and `Presentation.Key == "approval.mcp.remove"`. The question contains `server: maps-aura-misura` and the URL. The `env:` line holds names only, with no value.
  - `TestMCPServerReviewRemoveNotRemovable`. A name missing from `RemovableServers` gives `Needed:false`. `Execute` returns an error containing `cannot be removed` and `disable it`.
  - `TestMCPServerRemoveWithoutAcceptRefused`. `Execute` without an approved call returns `*OperatorRequiredError`, and `Remove` is not called.
  - `TestMCPServerRemoveAccepted`. Build the ctx with `WithApprovedCalls`, holding the review's `ExecuteArgs` and the operator id. `Remove("maps-aura-misura")` is called once.
  - `TestMCPServerRemoveRefusesChangedServer`. Accept the card, then change the backend's URL for the same name. `Execute` returns an error containing `changed since`, and `Remove` is not called.
  - `TestMCPServerRemoveRefusedUnobserved`. Under `WithUnobservedDispatch`, the call returns `*OperatorRequiredError`.
  - `TestLineCardMCPRemove` (approvaltext). `LineCard(MCPRemoveKey, question, digest)` is valid. `RenderItalian` starts with `Approva la rimozione del server MCP?`.
  - **Web test.** The key renders the i18n string in it and in en, with the server, runs and env values.

- [ ] **Step 2: Run them to verify they fail**

  Run: `go test -race -count=1 -run 'TestMCPServerReviewRemove|TestMCPServerRemove|TestLineCardMCPRemove' ./internal/agent/tools/ ./internal/approvaltext/`. On Windows: `npx vitest run src/approvals`.
  Expected: FAIL.

- [ ] **Step 3: Implement**

  Mirror `pack_review.go`:
  - `ReviewCall` answers `Needed:false` for any action other than `remove`, and for a non-operator or an unknown name.
  - `requireOperatorAccept` is the same as `PackTool`'s, with the tool name `mcp_server`.
  - Execution re-reads the server, recomputes the digest, and compares it with `a.Digest` before `Remove`.

- [ ] **Step 4: Run the tests to verify they pass**

  Run: the same commands as Step 2, plus `npm run typecheck` and `npx oxlint --type-aware --max-warnings=0 src/approvals`.
  Expected: PASS.

- [ ] **Step 5: Commit**

  Subject: `mcp_server: remove a server on the operator's card`.

- [ ] **Step 6: VM E2E, then stop for the operator**

  - Push and update.
  - Add `maps-aura-misura` in chat. Ask Aura to remove it. Expected: the card shows server, URL and env names.
  - Decline. Expected: the server is still there.
  - Ask again and accept. Expected: `mcp_audit` has `remove`, and `list` no longer shows it.
  - Create a one-shot scheduled task that asks to add and then remove a server. Expected: both refused, as `OperatorRequiredError` rows in `tool_invocations`; delete the task.
  - Name every card the agent approved in the verification paragraph.

### Task 4: `search` on the official registry

**Files:**
- Create: `internal/agent/tools/mcp_server_search.go`
- Create: `internal/agent/tools/mcp_registry.go`. The HTTP client and the JSON types.
- Modify: `cmd/aura/serve_mcp_server_tool.go`. Bind `Registry` with the real client.
- Test: `internal/agent/tools/mcp_server_test.go`, `internal/agent/tools/mcp_registry_test.go`, using an `httptest.Server`.

**Interfaces:**
- Consumes: `MCPServerTool.Registry` (declared in Task 1).
- Produces:

```go
type RegistrySearcher interface {
	Search(ctx context.Context, query string, limit int) ([]RegistryServer, error)
}
type RegistryServer struct {
	Name, Description, Version, WebsiteURL string
	Remotes  []RegistryRemote
	Packages []RegistryPackage
}
type RegistryRemote struct{ Type, URL string; Headers []RegistryInput }
type RegistryPackage struct {
	RegistryType, Identifier, Version, RuntimeHint string
	EnvironmentVariables []RegistryInput
}
type RegistryInput struct{ Name string; IsRequired, IsSecret bool }
func NewRegistryClient(baseURL string, httpClient *http.Client) RegistrySearcher
```

The JSON shape is `{servers:[{server:{name,description,version,websiteUrl,remotes:[{type,url,headers:[{name,isRequired,isSecret}]}],packages:[{registryType,identifier,version,runtimeHint,environmentVariables:[…]}]}}]}`. It was measured live on 2026-12-13.

- [ ] **Step 1: Write the failing tests**

  - `TestRegistryClientSearch`.
    - The `httptest` server checks the request path `/v0/servers`, with `search=maps` and `limit=10`.
    - It answers with a fixture copied from the live 2026-12-13 answer for `mapstools`: remote `https://mapstools.googleapis.com/mcp`, no headers.
    - The client parses one `RegistryServer` with one remote.
  - `TestMCPServerSearchRendersInstallable`. A fixture with an `npm` package carrying env `BRAVE_API_KEY` (secret, required), plus an `oci` package:
    - the text contains `npx`, the identifier and `BRAVE_API_KEY (required, secret)`;
    - it contains `not installable here` for the `oci` package;
    - the result's trust is `TrustUntrusted`.
  - `TestMCPServerSearchLimitCapped`. `limit:100` sends `limit=30`, and `limit:0` sends `limit=10`.
  - `TestMCPServerSearchRegistryFailure`. The server answers 500, then malformed JSON, then a body larger than the cap. Each returns an error containing `MCP registry`, and none panics.
  - `TestMCPServerSearchUnobserved`. `search` works under `WithUnobservedDispatch`.

- [ ] **Step 2: Run them to verify they fail**

  Run: `go test -race -count=1 -run 'TestRegistryClient|TestMCPServerSearch' ./internal/agent/tools/`
  Expected: FAIL.

- [ ] **Step 3: Implement the client and the `search` action.**

  - The client copies `web_fetch`'s timeout and body cap.
  - The base URL is the constant `https://registry.modelcontextprotocol.io`.
  - `search` is operator-only, like the other actions.

- [ ] **Step 4: Run the tests to verify they pass**

  Run: the command from Step 2.
  Expected: PASS.

- [ ] **Step 5: Commit**

  Subject: `mcp_server: search the official MCP registry`.

- [ ] **Step 6: VM E2E, then stop for the operator**

  - Push and update.
  - In chat, ask "cerca un server MCP per Google Maps". Expected: registry entries, with the Maps remote.
  - Ask Aura to install the time server it finds. Expected: installed through Task 2's path, then removed on the card.
  - Write the final verification paragraph, and what it does not prove.
  - Run the final whole-branch review (opus), then push.

## Decisions taken while writing this plan

- **`--trust` stays refused with `--url`.** The spec said to drop it from the refusal. But `--trust` takes only `local`, which `Classify` refuses for HTTP, so the refusal guards a real mistake. The fix keeps the refusal and keys it on the flag being given, not on the default class.
- **The schema declares all four actions in Task 1.** The deferred spec is in the prompt cache key, so one schema avoids three cache breaks. An action not built yet answers "not available yet".
- **The removal card is a line card**, beside `plugin_pack`'s, not a new card kind. The spec's sentence `Rimuovere il server MCP «name»?` becomes the line card's header, `Approva la rimozione del server MCP?`. This follows the existing Italian card headers.
- **The env names of a stdio server are checked by the shell variable rule.** A header name is checked by `HeaderEnvKey`.
- **The operator check calls `capabilities.HasCapability` directly** in the `cmd/aura` adapter. Reusing the plugin backend's `MayAdminister` would leave the tool unbound whenever `AURA_PLUGINS_DIR` is unset.

## File structure

- `internal/agent/tools/mcp_server.go`: spec, schema, args, dispatch, the operator check, the backend interface.
- `internal/agent/tools/mcp_server_list.go`, `mcp_server_add.go`, `mcp_server_remove.go`, `mcp_server_search.go`: one file per action.
- `internal/agent/tools/mcp_registry.go`: the registry client.
- `cmd/aura/serve_mcp_server_tool.go`: the backend adapter and the binding.
- `internal/approvaltext/presentation_plugin.go`: the line card, beside the plugin cards.
