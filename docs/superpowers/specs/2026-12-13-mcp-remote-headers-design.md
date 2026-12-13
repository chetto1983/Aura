# A remote MCP server's credentials as HTTP headers (2026-12-13)

## Intent

The operator types a remote MCP server's credential the way the vendor's documentation names it:
a header `X-Goog-Api-Key`, or a Bearer token. Today the cockpit asks for an environment key,
`MCP_HEADER_X_GOOG_API_KEY`, a convention nobody can guess. The lab VM measured the cost on
2026-12-13: the Maps key sat under `GOOGLE_MAPS_API_KEY` for an afternoon
(`docs/superpowers/verification/2026-12-13-mcp-remote-credentials.md`). Claude Code (`headers`
in `.mcp.json`) and Codex (`http_headers`, `bearer_token_env_var` in `config.toml`) both name the
header itself. The next plan, an agent tool that installs MCP servers, will name a missing
credential the same way.

## Goals

- For a remote (streamable-HTTP) server, the cockpit's "Modifica ambiente" shows three parts:
  **Header HTTP** (rows of header name and hidden value), **Token (Bearer)** (one hidden field),
  and the `MCP_OAUTH_*` settings under an "avanzate" fold. A stdio server's form does not change.
- `aura mcp add <name> --url <url> --header "X-Goog-Api-Key: <value>"`, repeatable.
- A header name is checked as an HTTP field name (RFC 9110 token) where it is written: the
  cockpit before saving, the server on every write (`RefuseIgnoredRemoteEnv`), the CLI.
- The words the model and the operator read name a header, not an env key: the refusal hint
  (`internal/mcp/refusal.go`) and the ignored-key error (`internal/mcp/remote_env.go`).
- The cockpit shows the ignored-key refusal in its own language, and the "Segreto memorizzato"
  hint only under a row that is stored (both found by the 2026-12-13 E2E).

## Non-goals

- A per-person key (LibreChat's `apiKey.source: 'user'`): one key per installation, as today.
- `${VAR}` references (Claude Code) or `env_http_headers` (Codex): they keep a secret out of a
  config file; here the value is already sealed in `aura.mcp_server.env_enc`.
- Headers at install time in the cockpit's install panel: install, then "Modifica ambiente", as
  the VM run did. The CLI takes `--header` at install.
- A header name containing `_`: it cannot be represented (below). Such names are rare and many
  proxies drop them.

## Approaches

- **A. Headers as a view over the stored env (chosen by the operator, 2026-12-13).** Storage,
  sealing, redaction, the four-state merge that preserves an unchanged secret, the audit and the
  remount after an edit all stay as measured live on 2026-12-13. A new header is stored as
  `MCP_HEADER_<name as typed>` (`MCP_HEADER_X-Goog-Api-Key`); `httpAuthFromEnv` already sends
  that name unchanged, and an old row written with `_` (`MCP_HEADER_X_GOOG_API_KEY`) keeps
  working and is shown as `X-GOOG-API-KEY` (header names are case-insensitive). About 2 tasks.
- **B. A `headers` field in `ManagedServer`** with its own sealing and a migration of the
  existing rows. A cleaner model, but sealing, redaction, merge and API would be rebuilt for a
  second field to give the operator the same screen. About 5-6 tasks. Not chosen.

## LibreChat / Hermes

- LibreChat `0587a819`, `packages/data-provider/src/mcp.ts`: `headers` (record), plus `apiKey`
  with `authorization_type: bearer | basic | custom` and `custom_header`, admin- or user-sourced.
  Aura takes the split it implies: free headers, and a Bearer token as its own field.
- Hermes `0f229601e3`, `hermes_cli/mcp_config.py`: `headers` dict, with a helper that saves a
  Bearer token (`_save_bearer_auth_token`). Same split.
- Neither discovers which header a server wants: the name comes from the vendor's documentation
  in every one of them. Approach A does not change that; the refusal text (plan of 2026-12-13)
  is what tells the operator a key is missing.

## Decisions

1. **The translation lives in the cockpit and the CLI; the API keeps its env list.** An existing
   row keeps its stored key verbatim on save: the form only labels it as a header. Renaming the
   key on submit would miss the stored secret in the merge and store the placeholder as the
   value.
2. **Rows of a remote server that no reader uses** (`GOOGLE_MAPS_API_KEY` stored before the
   2026-12-13 refusal) appear under Header HTTP as "non inviata" with only a delete control, so
   the authoritative save can drop them.
3. **The ignored-key 400 carries a code** (`remote_env_ignored`, with the key), and the cockpit
   renders it through i18n; the English sentence stays for the CLI and the logs.
4. **The refusal hint names the place, not the convention:** `set by an operator in Governance →
   Server MCP → <server> → "Modifica ambiente", as an HTTP header or a Bearer token`.
5. PRD §13's paragraph of 2026-12-13 and `docs/mcp-manager.md` (the "Streamable HTTP auth fails"
   row) are updated in the same commits.

## Acceptance (live on the lab VM)

- In "Modifica ambiente" of `maps`, the stored key shows as a header; a header
  `X-Aura-Misura` is added, saved, remounted, and the Maps call still answers; then removed.
- A header name with a space or a colon is refused before saving.
- `aura mcp add maps-aura-misura --url https://mapstools.googleapis.com/mcp --header "X-Goog-Api-Key: x"`
  installs a server whose call is refused with Google's text and the new hint; then removed.

## Left to the builder

The component split of the form, the i18n keys, the header-name check (`httpguts.ValidHeaderFieldName`
from `golang.org/x/net`, already a dependency, or an equivalent), and how the 400's code is carried.
