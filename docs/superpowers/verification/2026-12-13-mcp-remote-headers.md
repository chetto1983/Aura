# A remote MCP server's credentials as HTTP headers, live on the lab VM (2026-12-13)

The tasks of `docs/superpowers/plans/2026-12-13-mcp-remote-headers.md` on the lab VM's real Aura.

## Task 1: the CLI and the model's words

Aura ran `17c532238`. The updater pulled it at 18:54 UTC and held it for an admin; the operator
clicked "Aggiorna subito" (applied 18:55:32, "the appliance is healthy" at 18:59:24). The CLI ran
in the `aura` container (`docker exec aura aura mcp …`), the trust step and the chat in the
operator's own Chrome, signed in as the operator. The test writes were the server
`maps-aura-misura` with the header `X-Aura-Misura: 1` (no key) and the chat
`01a270c7-4935-73fa-89b2-4e2ec9469fc4`, whose message carried `[aura-misura]`. Both were removed
afterwards. No approval card was raised.

| Check | Result |
|---|---|
| `--header "X_Aura_Misura: 1"` | refused: `--header value "X_Aura_Misura: 1" must be "Name: value", with an HTTP header name (no space, colon or underscore)` |
| `--header "X-Aura-Misura: 1" -- npx x` | refused: `mcp add: --header applies to a --url server, not to a stdio command` |
| `--url … --env X_AURA_MISURA=1` | refused with the new sentence: `… so X_AURA_MISURA is never sent. A remote server sends only HTTP headers (Governance → Server MCP → "Modifica ambiente" → Header HTTP, or aura mcp add --header "Name: value"), a Bearer token and the MCP_OAUTH_* settings, …` |
| `--url https://mapstools.googleapis.com/mcp --header "X-Aura-Misura: 1"` | `ok: added maps-aura-misura`; `GET /api/governance/mcp` lists the env key `MCP_HEADER_X-Aura-Misura`, the name as typed; probe `ok (6 tools)` |
| Aura calls `maps-aura-misura__search_places "pizzerie a Caraglio"` | `aura.tool_invocations.error` at 19:00:43: `the server refused the call (HTTP 403): "Permission denied on the service." Its credential is set by an operator in Governance → Server MCP → "maps-aura-misura" → "Modifica ambiente", as an HTTP header or a Bearer token; Aura cannot change it. (calling "tools/call": sending "tools/call": Forbidden)` |
| What the model did with it | quoted it word for word in the chat, used only that server, made one call and no retry |
| Cleanup | `ok: removed maps-aura-misura`, no `aura.mcp_server` row left; the chat deleted (`DELETE /api/conversations/…` → 204) |

### What it showed that the tests did not

- **A server added from the CLI with `--url` is stored `blocked`, and the CLI cannot unblock it.**
  `parseMCPAddArgs` sets `TrustBlocked` and `checkMCPAddShape` refuses `--trust` with `--url`, while
  `mcp.resolveTrust` gives an unset remote server `remote_http`, and the cockpit's install of the
  same URL comes out `remote_http`. The run unblocked it with the cockpit's trust endpoint
  (`POST /api/governance/mcp/maps-aura-misura/trust {class: remote_http}`, `startupState` went from
  `blocked` to `ready`). The CLI help still calls `aura mcp add <name> --url <url>` the cockpit
  install's equivalent. This was already so before the plan; it is not fixed here.
- **The log redactor rewrites "Bearer token".** The ERROR log line and `result_preview` read
  `a Bearer [REDACTED]`; the `error` column and the text the model quoted read `a Bearer token`.
  The redaction applies to the log and the preview only, so the model got the full sentence.

### What it does not prove

- A real key sent as a header: the run sent a harmless header and no key, so Google's 403 is a
  refusal of a missing key, not proof that a stored `X-Goog-Api-Key` header reaches Google. The
  earlier run (`2026-12-13-mcp-remote-credentials.md`) showed the `MCP_HEADER_` path sending one.
- The cockpit form: Task 2.
