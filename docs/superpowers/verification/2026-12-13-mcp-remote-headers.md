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
- The cockpit form: Task 2, below.

## Task 2: the cockpit's Header HTTP form, and the final review's fix

Aura ran `2f270c328`, which carries Task 2 (`1b32b8695`) and the final review's fix (`e862f5cfc`):
the updater saw it at 20:39:00 UTC, an admin consent was given through the cockpit's own update API
(`POST /api/system/update/apply` → 202), and "the appliance is healthy" came at 20:43:34. Everything
was driven in the operator's own Chrome, signed in as the operator, on the real `maps` server
(`remote_http`, the operator's Google key stored as `MCP_HEADER_X_GOOG_API_KEY`). The test writes
were the header `X-Aura-Misura: 1` and the chat `01a27126-eb5d-7c53-998b-958245305838`, whose
message carried `[aura-misura]`; both were removed. No approval card was raised.

| Check | Result |
|---|---|
| `maps` → "Modifica ambiente" | "Header HTTP" shows `X-GOOG-API-KEY` with "Segreto memorizzato", "Token (Bearer)" is empty, "Avanzate: OAuth" is closed |
| Header name `X Goog` | refused before saving: "Il nome di un header è un nome di campo HTTP: lettere, cifre e "-", senza spazi, due punti o trattini bassi."; "Aggiungi header" disabled |
| Header name `x-goog-api-key` | refused as a duplicate of the stored `_` row: "Questo header c'è già." |
| Add `X-Aura-Misura`, value `1`, save | the new row showed no stored-value hint; audit `edit maps` 20:44:22, `mcp live mounted server=maps tools=6` 20:44:23; the keys are now `MCP_HEADER_X_GOOG_API_KEY` (unchanged, redacted) and `MCP_HEADER_X-Aura-Misura` (the name as typed) |
| Reopen and save untouched (the final review's Important) | `X-Aura-Misura` showed "Valore memorizzato — lascia vuoto per conservarlo"; the PATCH body carried `MCP_HEADER_X-Aura-Misura=${MCP_HEADER_X-Aura-Misura}`, not `=`; audit `edit maps` 20:44:52, remounted 20:44:53 |
| Maps search after both saves | `maps__search_places "pizzerie a Caraglio"` returned places at 20:45:14: the stored key survived two saves of the new form |
| Remove `X-Aura-Misura`, save | audit `edit maps` 20:45:37, remounted 20:45:39; only `MCP_HEADER_X_GOOG_API_KEY` is left; the chat deleted (204) |

### What it showed that the tests did not

- **The push gates need the Linux native packages.** A peer session's `npm install` from Windows
  (21:07 local) left `web/node_modules` with only the win32 bindings, so the pre-push `web` and
  `web-deadcode` gates in WSL failed on `@oxlint/binding-linux-x64-gnu`. Nine linux-x64 packages
  were added beside the win32 ones, each checked against the lockfile integrity, the mirror of
  `web/scripts/windows-tooling.mjs`. The repo has no script for this direction.

### What it does not prove

- That the merge kept `1` under `X-Aura-Misura`: the value is sealed and no API returns it. The run
  shows the cockpit sent the placeholder; `TestSetServerEnvKeepsAnUntouchedNonSecret` covers the
  merge, and the Maps search shows the untouched secret row was kept.
- The "non inviata" row and the Italian 400 on the real stack: `maps` has no ignored key any more
  (it was removed on 2026-12-13 by the earlier plan). The vitest suite covers both.
