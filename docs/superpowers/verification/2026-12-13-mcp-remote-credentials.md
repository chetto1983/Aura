# A remote MCP server's credentials, live on the lab VM (2026-12-13)

The three tasks of `docs/superpowers/plans/2026-12-13-mcp-remote-credentials.md` and the final
review's fixes, on the lab VM's real Aura. Aura ran `c11b8589f`, applied by the updater after the
operator's go-ahead with the cockpit's "Aggiorna subito" (13:41:08 UTC, "the appliance is healthy"
at 13:44:20). Everything was driven in the operator's own Chrome, signed in as the operator, through
Governance → Server MCP and one chat. The test writes were the env key `MCP_HEADER_X_AURA_MISURA`
on `maps`, the server `maps-aura-misura` and the chat "Verifica errori ricerca pizzerie Caraglio"
(`01a26fa7-6859-73fa-b6b8-0bfed8ca07c8`), whose message carried `[aura-misura]`. The key and the
server were removed afterwards; the chat stays as the record. No approval card was raised.

## What was measured

| Check | Result |
|---|---|
| T2: save `GOOGLE_MAPS_API_KEY` (a fake value) on `maps` | refused in the form: `MCP server "maps" is remote, so GOOGLE_MAPS_API_KEY would never be sent. A remote server reads only MCP_HEADER_<NAME> (… MCP_HEADER_X_GOOG_API_KEY is sent as X-Goog-Api-Key), MCP_BEARER_TOKEN and the MCP_OAUTH_* settings.` |
| T2: nothing saved | no `mcp_audit` row for the refused save; the next row is T1's edit |
| T1: add `MCP_HEADER_X_AURA_MISURA=1` on `maps` | audit `edit maps` 13:45:20, `mcp live mounted server=maps tools=6` 13:45:21; no disable/enable |
| T1: the remounted server answers | `maps__search_places "pizzerie a Caraglio"` returned places (Silver Bar, Il Portichetto, La Grotta) at 13:46:25 |
| T1: remove the test key | audit `edit maps` 13:47:10, `mcp live unmounted` 13:47:10, `mcp live mounted tools=6` 13:47:12; the form said "I segreti non modificati sono stati preservati" and kept `MCP_HEADER_X_GOOG_API_KEY` |
| T3: install `maps-aura-misura` (same URL, no key) | mounted with 6 tools at 13:45:54: `tools/list` needs no key, so "Integro" is no proof of a working credential |
| T3: Aura calls `maps-aura-misura__search_places` | the tool result was `the server refused the call (HTTP 403): "Permission denied on the service." Its credentials are set by an operator in Governance → Server MCP → "Modifica ambiente", as MCP_HEADER_<NAME> (an HTTP header) or MCP_BEARER_TOKEN; Aura cannot change them. (calling "tools/call": sending "tools/call": Forbidden)` |
| T3: what the model did with it | reported it word for word, made one call and no retry, invented no configuration field, and said it cannot change the credential |
| Cleanup | audit `remove maps-aura-misura` 13:47:28, `mcp live unmounted` 13:47:28, no `aura.mcp_server` row left |

## What it showed that the tests did not

- **"Integro · 6 strumenti" means nothing about the key.** `maps-aura-misura` had no key and showed
  the same green state as `maps`: Google answers `initialize` and `tools/list` without one. Only a
  `tools/call` shows the credential, which is why the refusal text matters.
- **The refusal message is English in an Italian cockpit,** and the row of a refused key shows
  "Segreto memorizzato" although nothing was stored. Both are copy, both are minors for the next
  plan, which replaces the env rows of a remote server with explicit headers.

## What this does not prove

- **An OAuth server's sign-in error keeps its own text** (the review's Important finding). No OAuth
  server without a grant was called live; `TestRefusalErrorWording` pins it.
- **A blocked trust unmounts the server.** The cockpit no longer exposes trust; the API path is
  pinned by `TestTrustApproveBlockedUnmountsTheServer` only.
- **Concurrent refusals, the slot cleared by a later answer, a body cut inside a rune**: unit tests
  only (`TestConcurrentRefusalsStayInTheirOwnSlot`, `TestALaterAnswerClearsTheRefusal`,
  `TestRefusalTextShapes`).
- **A remount that fails after an edit** is still silent in the cockpit: deferred minor.
- `calendar` showed "Errore — dial failed" during the run. It is the PIM sidecar, which this plan does
  not touch.
