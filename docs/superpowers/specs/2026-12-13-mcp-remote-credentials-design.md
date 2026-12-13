# A remote MCP server's credentials take effect, and a refusal says why: design

**Date:** 2026-12-13. **Asked by the operator** after the Google Maps MCP (`maps`, custom
`remote_http`, `https://mapstools.googleapis.com/mcp`) refused every call on the lab VM for an
afternoon: "controlla perchè non funziona la chiave", then "fatto e non funziona", then "prepara
il piano per il fix e come facciamo a scoprire le variabili mancanti senza andare per tentativi?".
Of three approaches shown (A: fix the three faults; B: A plus a headers section, a `maps` recipe
and a refused-credentials status; C: B plus the official MCP registry), the operator chose **A**.

## What was measured (lab VM, 2026-12-13)

- **A key under any other name is ignored.** The operator stored the key as
  `GOOGLE_MAPS_API_KEY`. An HTTP server's Env is read only for `MCP_HEADER_<NAME>` (a header,
  `_` → `-`), `MCP_BEARER_TOKEN` and `MCP_OAUTH_*` (`internal/mcp/sdkclient.go`,
  `httpAuthFromEnv`; `internal/mcp/oauth_config.go`). Nothing said so. With no key, Google
  answers every `tools/call` with a 403.
- **An env edit never reaches the mounted server.** After the rename to
  `MCP_HEADER_X_GOOG_API_KEY` (audit rows `edit` at 12:30:24 and 12:31:08 UTC), the 12:31:28 call
  opened a fresh session and was still refused: no `mcp live unmounted/mounted` line followed
  either edit. `mcpWriteAdapter.SetServerEnv` (`cmd/aura/serve_governance_write.go`) saves and
  returns. `InstallServer`, `SetEnabled` and `RemoveServer` all call the live mount, and the
  mounted server keeps the `ManagedServer` it was opened with, so every reconnect reused the
  old Env. `TrustApprove` has the same gap. A disable/enable from the cockpit (12:34:17 unmount,
  12:34:24 mount) made the calls work, as the operator confirmed.
- **The refusal loses the server's words.** Google answers `403` with the body
  `{"jsonrpc":"2.0","id":2,"result":{"content":[{"text":"Permission denied on the service.","type":"text"}],"isError":true}}`.
  go-sdk v1.9.0 surfaces a non-2xx body only when it holds a JSON-RPC *error*
  (`mcp/streamable.go`, `checkResponse`), so the model saw `sending "tools/call": Forbidden`.
  With nothing to go on, it invented configuration instructions ("Aura la manda come header
  X-Goog-Api-Key") and told the operator to configure a field Aura does not have.
- **"Esito verifica: ok (6 tools)" was green throughout**, because `tools/list` needs no key on
  this server. Out of scope for A (it was B's refused-credentials status).

## Can the missing variables be discovered? (the operator's question)

Not from the protocol, and not from the official registry for this server:

- MCP standardises discovery for OAuth only (a 401 and the protected-resource metadata), which
  Aura already runs. A static API key in a header has no standard declaration.
- The official MCP registry's `server.json` declares a remote's headers
  (`remotes[].headers[]`, `isRequired`, `isSecret`), and some publishers fill it (hasdata
  declares `x-api-key`). Google's entry, `com.googleapis.mapstools/mcp`, declares none
  (`GET registry.modelcontextprotocol.io/v0/servers?search=com.googleapis.mapstools`,
  2026-12-13). Only Google's documentation names `X-Goog-Api-Key`.

So the answer has two parts. Where a source declares the header, use it: a curated recipe, or
the registry when the publisher filled it in. That is B and C, deferred. Where none does, the
first refused call must say so plainly, with the server's own text and where the credential is
set. That is part of A.

## LibreChat / Hermes

Shallow clones, code read, not run: LibreChat `0587a819`, Hermes `0f229601e3`.

- **LibreChat** declares the credential in the server's config, not by discovery:
  `apiKey: { source: admin|user, authorization_type: basic|bearer|custom, custom_header }` and
  `customUserVars` (title, description, `sensitive`) that a header template references
  (`packages/data-provider/src/mcp.ts`).
- **Hermes** stores header templates such as `Authorization: Bearer ${MCP_X_API_KEY}` and
  resolves `${VAR}` before connecting, the probe included (`hermes_cli/mcp_config.py`).
- **Aura takes** the principle common to both: a credential is declared under a name the
  transport actually reads, and a name it will not read is refused at write time, not ignored.

## Decisions (approach A)

1. **An env or trust change remounts the live server.** `SetServerEnv` and `TrustApprove` call
   `a.live.MountNow(ctx, name, server)` when the server is runnable, as `SetEnabled` does.
   `MountNow` already replaces an existing mount (`mountHeld` → `unmountLocked`). A disabled
   server stays unmounted.
2. **An env key a remote server would ignore is refused at write time, naming the right form.**
   The rule applies to a `streamable_http` server's Env. The accepted keys are
   `MCP_HEADER_*`, `MCP_BEARER_TOKEN` and the `MCP_OAUTH_*` keys `OAuthSettingsFromEnv` reads.
   The message names the key and the fix, for example: `server "maps" is remote, so
   GOOGLE_MAPS_API_KEY would never be sent; to send it as the header X-Goog-Api-Key, name it
   MCP_HEADER_X_GOOG_API_KEY (or use MCP_BEARER_TOKEN for a bearer token)`. The check runs on
   the server being written (env edit, install, `aura mcp add`), **not** in
   `validateManagedServers`. That function validates every row on every write, so one stale row
   would block every unrelated write. This follows `refuseBoxSecrets`, which says the same about
   write time: "the only honest place". The cockpit form shows the refusal it gets back. Today
   the `warnings` field the API returns is never shown, and the refusal must not go the same way.
3. **A 401 or 403 on a remote call reaches the model and the cockpit with the server's own text
   and where the credential lives.** Example: `the server refused the call (HTTP 403): "Permission
   denied on the service." Its credentials are set by an operator in Governance → Server MCP →
   Modifica ambiente, as MCP_HEADER_<Header_Name> or MCP_BEARER_TOKEN.` The wording is in
   English, as every model-facing text is. The SDK drops the body, so Aura reads it on its own
   side of the transport. The OAuth flow must keep working: the SDK hands a 401/403 to
   `OAuthHandler.Authorize` before the error forms, and that path stays as it is. The builder
   picks the mechanism after reading that path, and the plan names it.

**Threat before defence:** none of the three is a gate. (1) and (3) remove silent failures, and
(2) refuses only a write that could have no effect.

## Non-goals

- The headers section in the form, a `maps` catalog recipe, a refused-credentials status on the
  board (B), and reading the official registry at install (C).
- Making "Esito verifica" call a tool. A probe that calls a tool has effects, and B owns the honest
  status.

## Acceptance (lab VM, through the real agent)

- Change `maps`'s key in the cockpit, without disable/enable, and the next agent call succeeds.
  The log shows `mcp live mounted` right after the `edit` audit row.
- Saving `GOOGLE_MAPS_API_KEY` on `maps` is refused with the message above, and the form shows it.
- With a wrong key, the agent's tool error carries Google's `Permission denied on the service.`
  and the credential hint. Aura's reply to the operator names `MCP_HEADER_X_GOOG_API_KEY` instead
  of inventing a field.
- Verification file: `docs/superpowers/verification/2026-12-13-mcp-remote-credentials.md`.

## What this does not prove

That every remote server's 401/403 body is readable text: the cap and the fallback to the status
line are the builder's call. That a header name containing `_` can be sent: the `_` → `-`
convention cannot express one, and no server measured so far needs one.
