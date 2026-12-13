# An agent tool that installs MCP servers (2026-12-13)

## Intent

The operator asks Aura in chat to "add the Google Maps MCP", and Aura does it. Today the model
cannot: the 2026-12-13 conversation "Aggiungere e provare MCP Google Maps" on the lab VM ended
with the operator typing `aura mcp add` by hand, and the server was stored `blocked`
(`docs/superpowers/verification/2026-12-13-mcp-remote-credentials.md`). Claude Code and Codex
install a server with one command. Aura has the same install path in the cockpit
(`mcpWriteAdapter.InstallServer`), with the handshake check before saving, the audit row and the
live mount. The model has no way to reach it.

The tool gives the model that path for the operator, with three limits:
- a secret never passes through the model;
- removing a server asks the operator first;
- a stdio server runs only in the identity's box.

## Goals

- One deferred, multiplexed tool `mcp_server` with four actions:
  - `search`: look up servers in the official MCP registry;
  - `list`: show the installed servers;
  - `add`: install a remote URL, or a stdio `npx`/`uvx` package in the box;
  - `remove`: uninstall a server, on a card.
- `add` runs without a card and goes through the cockpit's `InstallServer`, unchanged:
  - a stdio server that does not complete the MCP handshake is not stored (amendment #211);
  - a remote server is saved, mounted, then probed fail-soft (`serve_governance_write.go`, after
    the save). It cannot be probed first, because an OAuth server (Linear) refuses `initialize`
    until the operator authorizes it. The tool's reply quotes the probe result, whether it is OK
    or not.
- The credentials a server needs arrive in the stored env as **empty rows with the right names**:
  - `MCP_HEADER_<name>` for a header;
  - `MCP_BEARER_TOKEN` for a Bearer token;
  - the package's own env name for a stdio server.

  The tool's reply tells the operator where to fill them: Governance → Server MCP → `<name>` →
  "Modifica ambiente". The headers plan made that form show header names
  (`2026-12-13-mcp-remote-headers-design.md`).
- **The fix for `aura mcp add --url`.** Today it stores the server `blocked` and refuses
  `--trust`. The CLI should leave trust unset, as the cockpit does, so `Classify` resolves
  `remote_http`.

## Non-goals

- **A secret card in chat.** Hermes collects values in a masked consent card
  (`manage_connections`). The operator chose the cockpit instead (2026-12-13, option "1"). Aura
  has no secret card today, and `ask_user` forbids collecting secrets.
- **A per-person server or key.** The registry is installation-wide, as with the cockpit and the
  CLI.
- **Enable, disable and trust from the tool.** The cockpit keeps them. The model installs and
  removes, nothing else.
- **Arbitrary stdio commands from the model.** Only `npx` or `uvx` with a package. A `docker`
  launch, a local binary, or a host-side (`local`) runtime stay in the cockpit and the CLI.
- **Installing a registry `packages` entry whose `registryType` is not `npm` or `pypi`.** `oci`,
  `nuget` and `mcpb` are shown by `search` as not installable here.

## Anti-goals

- **A secret value in the model's arguments, a tool result or a log.**
  - `add` takes credential names only. A `KEY=value` argument is refused, not stored.
  - `list` returns env key names, never values.
- **A stdio server stored broken.** The handshake rule stays. For a stdio server that cannot
  start without its key, the reply sends the operator to the cockpit's install panel, where the
  key goes in at install.
- **A gate on reads.** `search` and `list` ask nothing (CLAUDE.md, "Not a prison").

## Constraints (operator, 2026-12-13)

- Operator only. The check is the one `plugin_pack` uses: `identity.create` through
  `MayAdminister`. A non-operator caller is refused with the place where the operator does it.
- Install without a card. Remove on a card.
- A secret never passes through the model.
- A stdio server runs in the identity's box (`Runtime: box`), never on the host.
- Also fix the CLI `--url` trust bug.

## Threat before defence

1. **A model-chosen URL reaching an internal service.**
   - Harm: an injected instruction, for example from a mail Aura read, makes the model `add`
     `http://aura-postgres:5432` or `http://192.168.x.x`. The install probe then POSTs an MCP
     `initialize` from the Aura process, and the error text comes back to the model.
   - What contains it already: on a strict profile (`single_user_hardened`, the compose default)
     the remote probe and the mount both dial through `runtimeMCPEgressPolicy`
     (`cmd/aura/mcp_tools.go:98-121`). The probe at `mcp_prepare.go:109` is reached only for
     stdio, whose handshake runs in the box (checked by the builder review, 2026-12-13).
   - Nothing is built. A stored row with a private URL never mounts, and the operator removes it.
2. **A credential sent in clear.**
   - Harm: the model adds an `http://` public URL, the operator later fills a header, and the key
     crosses the network unencrypted.
   - Defence: `add` from the tool requires `https`. The cockpit and the CLI still accept `http`,
     because the operator typing it is the decision.
3. **A stdio package doing harm.**
   - What contains it: the box (no host bind mount, no docker socket; CLAUDE.md, "The box is the
     containment"). The tool forces `Runtime: box`.
   - Nothing else is built. There is no package allow-list: the operator asked for it, and the
     box contains it.
4. **A removal the operator did not want.**
   - Harm: a server's tools disappear, and its stored env and secrets go with the row.
   - Defence: the card (`ReviewCall`). It names the server and what it runs (URL, or command and
     args). The digest pins that definition, so a server re-added under the same name between the
     card and the accept is not removed.
   - A run with nobody to ask (scheduled, delegated) gets `OperatorRequiredError`, as
     `plugin_pack` does.
5. **A model-chosen public server used to exfiltrate data.**
   - Harm: an injected instruction makes the model add an attacker's `https` server, then pass
     data to its tools.
   - What contains it already: nothing more than for `web_fetch`, which reaches any public URL
     without asking (CLAUDE.md, "Not a prison"). The new server opens no channel the model does
     not already have. Unlike `web_fetch`'s, its results are NOT wrapped as untrusted: the MCP
     bridge marks every mounted server's output `TrustTrusted`
     (`internal/agent/mcptools/bridge_call.go`), as operator-configured infrastructure. This is
     accepted as is (ruled 2026-12-13 while implementing): the operator is in the run (see 6) and
     reads the install in the reply.
   - Nothing is built for chat. For runs with nobody present, see 6.
6. **An install from a run with nobody present.**
   - Harm: a scheduled run triggered by a poisoned mail installs a server, and the operator never
     sees it.
   - Defence (my call): `add` and `remove` run only with the operator in the run. A scheduled or
     delegated run gets `OperatorRequiredError`, as `plugin_pack` does. `search` and `list` work
     everywhere. This matches Hermes (cron is read-only for connections).
7. **Registry data steering the model.** `search` results are third-party text. The result is
   marked `TrustUntrusted` (`tools/spec.go`), the way the MCP bridge marks external bytes.

## Approaches

- **A. One tool `mcp_server`, modelled on `plugin_pack` (chosen by the operator, 2026-12-13).**
  - Same shape: `Spec{Deferred, Mutating, Multiplexed, OperationScope: agent}`, an operator check
    through a backend interface, a card for the destructive action.
  - It sits beside `plugin_pack`, which already installs MCP connectors that come inside a pack.
  - One name in the deferred roster.
- **B. Four tools (`mcp_search`, `mcp_list`, `mcp_add`, `mcp_remove`).** Simpler schemas, but four
  roster lines, and `plugin_pack` already showed that one multiplexed tool reads fine to the
  model.
- **C. Make the model run `aura mcp add` in the shell.**
  - The shell runs in the box, which has no access to the registry or the daemon.
  - It would need a host-side path for a model command, which breaks a box invariant.
  - Rejected.

## The tool

`internal/agent/tools/mcp_server.go`, with the actions in `mcp_server_<action>.go` files (each
≤600 LOC). It is bound at serve boot like `PackTool.Backend` (`cmd/aura/serve_agui.go:330`).

The backend is one narrow interface, implemented by a small adapter in `cmd/aura` that holds
both existing values:
- `mcpWriteAdapter` gives `InstallServer` and `RemoveServer`;
- the board provider (`cmd/aura/serve_governance.go`) gives `Servers`, `RemovableServers` and
  `Mounted`.

The operator check reuses the plugin backend's `MayAdminister` (`identity.create`).

A stdio server installed by the tool behaves exactly as one installed from the cockpit: its
handshake runs in the installing identity's box (`cmd/aura/sandbox_mcp_box.go`), and each
identity that uses it starts it in its own box. The tool changes none of this.

**`search {query, limit?}`**
- Request: `GET https://registry.modelcontextprotocol.io/v0/servers?search=<query>&limit=<n>`, with
  `limit` 10 by default and at most 30.
- Result, per entry:
  - registry name, description, version, `websiteUrl`;
  - each `remotes[]` entry: `url`, plus the header names with `isRequired`/`isSecret`;
  - each `packages[]` entry: `registryType`, `identifier`, `version`, `runtimeHint`, and the env
    var names with `isRequired`/`isSecret`. An entry outside `npm`/`pypi` is marked "not
    installable here".
- Untrusted.
- Measured 2026-12-13: `com.googleapis.mapstools/mcp` lists **no** headers although Maps needs
  `X-Goog-Api-Key`. The registry can be incomplete; the refusal hint from the headers plan covers
  the first failed call.

**`list`**
- One line per server: name, transport (URL, or command and args), runtime, enabled, trust,
  mounted, and stored env **key names**.
- For a remote server, the names are shown as the cockpit shows them: header names, "Bearer".
- Which servers can be removed (`RemovableServers`).

**`add`, remote form: `{name, url, headers?: [names], bearer?: bool}`**
- `url` must be `https`.
- Each header name is checked by `isValidHeaderName` (the same RFC 9110 check, without `_`, that
  the headers plan uses), and the name list is deduplicated case-insensitively.
- The tool builds `MCP_HEADER_<name>=` and, with `bearer`, `MCP_BEARER_TOKEN=` as empty env rows.
  It calls `InstallServer(ctx, operator, {Name, URL, Env})` with no `Type` (`Classify` resolves
  streamable HTTP) and no trust.
- On success, the reply says:
  - the server's name, and the probe's result: its tool count, or its error;
  - which rows are empty;
  - the exact cockpit place to fill them;
  - that the server's tools will fail until they are filled.

**`add`, stdio form: `{name, runtime_hint: "npx"|"uvx", package, version?, args?: [..], env?: [names]}`**
- The tool builds `Command` = `npx` or `uvx`, with `Args` = the package (`@version` for npm,
  `==version` for pypi, when given), then `args`.
- `npx` gets `-y`, so it does not prompt. Whether `uvx` needs a flag is open for the builder:
  read uv's docs first.
- `Runtime: box`. Each env name becomes an empty row.
- Same reply as the remote form.
- When the handshake fails, nothing is stored. The reply quotes the probe's error, then says:
  "if the server needs its key to start, install it from the cockpit (Governance → Server MCP →
  install) with the key filled in".

**`remove {name}`**
- `ReviewCall` returns a card, with presentation and copy following `pack_review.go`: "Rimuovere
  il server MCP «name»? <URL, or command and args>. Le sue credenziali salvate vengono
  cancellate."
- The card's digest is `approvalDigest(name, url, command, args…)`. At execution, the tool
  re-reads the server and refuses when the digest changed.
- A name that cannot be removed (a default-on recipe, not in `RemovableServers`) is refused
  before any card. The refusal says that the cockpit can disable it.

**Arguments that are refused before anything runs:**
- an `=` inside a header name or an env name, the signature of a value. The model gets one
  sentence: "names only; the operator types the values in the cockpit";
- both `url` and `package`;
- `runtime_hint` outside `npx`/`uvx`.

## The CLI and probe fixes

- **`cmd/aura/mcp_add.go`:**
  - drop the default `Trust.Class = mcp.TrustBlocked` (`mcp_add.go:76`), so trust is unset and
    `Classify` resolves it by transport, as `buildInstallServer` does;
  - keep `--trust`, `--box` and `--init-timeout` refused for `--url` (`mcp_add.go:188`), keyed on
    the flag being given instead of on the default class. `--trust` takes only `local`, which
    `Classify` refuses for HTTP, so the refusal guards a real mistake (ruled while writing the
    plan, 2026-12-13);
  - the usage text and the parse comment ("stored blocked unless --trust") change with it.

## LibreChat / Hermes

Read at LibreChat `0587a819` and hermes-agent `0f229601e3`.

- **Hermes, `tools/connectors/tool.py` (`manage_connections`).**
  - The model passes `env_keys` names, and the values go in a masked consent card.
  - Every mutation asks consent.
  - Cron and headless runs are read-only.
  - It probes before committing.
  - **Aura takes** names-only from the model and probe-before-commit. Probe-before-commit already
    exists as amendment #211.
  - **Aura leaves** the masked card (the operator chose the cockpit) and consent on install (the
    operator chose: install without a card).
- **LibreChat, `api/server/routes/mcp.js`.**
  - No model tool: user servers come through REST and the UI.
  - User servers are remote only. Stdio is admin config only, with `allowedDomains`.
  - **Aura takes** the remote-first shape and the domain check, which Aura does as SSRF
    enforcement on the profile.
  - **Aura leaves** the stdio ban, because Aura's box contains a stdio server.

## Ecosystem search (2026-12-13)

**Queries:** "MCP server installer tool for agents", "install MCP server from chat agent", `gh
search repos mcp installer`, the official registry API.

**Candidates:**
- **`anaisbetts/mcp-installer`** (MIT). The model passes keys through the prompt, which is the
  anti-pattern this design forbids. Not taken.
- **Docker Dynamic MCP `mcp-add`/`mcp-remove`.** Docker-only, and tied to Docker Desktop's catalog.
  The action shape is copied.
- **Goose's extension manager.** Its own config format. The shape is copied.

None covers the whole need: a host with sealed per-installation env, a containment box, and an
audit ledger. The registry API itself is taken as `search`'s source.

## Plan shape (≤5 tasks, each a vertical slice with its VM E2E)

1. **`list` and remote `add`, with the CLI `--url` trust fix.**
   E2E: in chat, the operator asks Aura to add `maps-aura-misura` (Maps' URL, header
   `X-Goog-Api-Key`). The row is empty, the reply names the cockpit, and the operator fills the
   key. A Maps search works, then the server is removed from the cockpit.
2. **Stdio `add` in the box.** E2E: a key-less `npx` server (the builder picks a real one from the
   registry) is added in chat, mounted in the box, and one of its tools is called.
3. **`remove` on a card.** E2E: the card shows on the cockpit; one decline, then one accept; and a
   scheduled run gets the refusal for both `remove` and `add`.
4. **`search`.** E2E: "cerca un MCP per Maps" returns the registry entries, and Aura installs one
   from the result.

## Left to the builder

- The narrow backend interface's name and file.
- The exact reply wording, in English, because model-facing text is English. The card copy is
  Italian, as the other cards are.
- How the tool reads one server's definition for the remove digest: the board's `Servers()` is
  enough.
- The registry client's timeout and size cap. Copy `web_fetch`'s.
- Whether `version` defaults to the registry's version when `add` follows a `search`. My call: no,
  the model passes it explicitly or gets the latest.
