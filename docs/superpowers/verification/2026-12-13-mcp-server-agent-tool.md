# The model installs MCP servers for the operator, live on the lab VM (2026-12-13)

The four tasks of `docs/superpowers/plans/2026-12-13-mcp-server-agent-tool.md` on the lab VM's
real Aura, run once after all four (operator ruling 2026-12-13: the code is small).

Aura ran `d02e5635f`. The updater pulled it at 21:57 UTC and held it for an admin. The approval
was clicked in the cockpit ("Aggiorna subito", under the operator's "aggiorna pure quando edge è
verde"); it applied at 21:58 and logged "the appliance is healthy" at 22:01:09. The chat ran in
the operator's own Chrome, signed in as the operator, on the model `claude-sonnet-5-5`. The test
writes were the servers `maps-aura-misura`, `time-aura-misura` and `cli-aura-misura` and the
chat `01a2716c-bc42-7b85-b944-44c5b880b008`. All three servers were removed, and the chat was
archived.

| Check | Result |
|---|---|
| "Installa un server MCP remoto chiamato maps-aura-misura, URL https://mapstools.googleapis.com/mcp, header X-Goog-Api-Key" | `tool_search select:mcp_server`, then `mcp_server add` ok at 22:01:32: `Installed MCP server "maps-aura-misura". It answered with 6 tools. Stored EMPTY, for the operator to fill: header X-Goog-Api-Key…`. The reply named Governance → Server MCP → "maps-aura-misura" → "Modifica ambiente" and said not to paste the key in chat. `aura.mcp_audit`: `install maps-aura-misura` at 22:01:29 |
| "Elencami i server MCP installati" | `mcp_server list` ok. Removable servers shown with launch line and credential NAMES only: `broker-analysis` `uvx --from git+https://github.com/… broker-analysis-mcp (in the box)`, `maps-aura-misura` "header X-Goog-Api-Key". No value anywhere in the result |
| "installa nella mia sandbox mcp-server-time con uvx, chiamalo time-aura-misura, e dimmi che ore sono a Tokyo" | `mcp_server add` ok at 22:02:25 (`It answered with 3 tools`). Log: `mcp session open … transport:box`, `mcp live mounted … tools:3`. Then `time-aura-misura__get_current_time Asia/Tokyo` → `2026-12-14T07:02:27+09:00`, the right time for 22:02 UTC. `uvx mcp-server-time` (the bare form) works on the box's real uv |
| "Rimuovi il server time-aura-misura" → **declined** | The card, in Italian: `Approva la rimozione del server MCP?`, `server: "time-aura-misura"`, `esegue: "uvx mcp-server-time"`, `credenziali eliminate: nessuna`, `sha256: c40a7720…`. Declined at 22:02:55 (`aura.tool_approvals.status = declined`). The resumed turn then hit a provider timeout: `anthropic request failed … error_class:timeout`, `kind: stream_open_deadline` at 22:05:12. No model call opened in 2 minutes. The cockpit showed "Il modello non ha risposto in tempo" |
| "Riprova a rimuovere time-aura-misura" → **declined** | Same card, same digest. Declined at 22:05:23. The model said the server is still installed, that it did not retry, and that it can be removed from the cockpit. The server stayed |
| "Riprova, stavolta approvo" → **approved** | Same card. Approved once (`done`, 22:06:02). `Removed MCP server "time-aura-misura" and its stored credentials.` `aura.mcp_audit`: `remove time-aura-misura` at 22:06:18. No `server-time` process left in the box's `/proc` |
| "Cerca nel registro MCP ufficiale un server per Google Maps … Non installare niente" | Six `mcp_server search` calls in 0.7–1 s each, some answering `No MCP server in the official registry matches.` and some with `Official MCP registry entries (third-party text). A registry can omit a credential a server needs.` The model grouped about 30 entries into remote and stdio, with URL and stated credential, and installed nothing |
| "Ora rimuovi maps-aura-misura, approvo io la scheda" → **approved** | The card: `esegue: "https://mapstools.googleapis.com/…"` (scheme and host only), `credenziali eliminate: header X-Goog-Api-Key`, `sha256: dab45b8e…`. Approved once (`done`, 22:08:44). `aura.mcp_audit`: `remove maps-aura-misura` at 22:09:01. The operator's own `maps` server was left alone, as asked |
| `aura mcp add cli-aura-misura --url https://mapstools.googleapis.com/mcp --header "X-Aura-Misura: 1"` (in the `aura` container) | `ok: added cli-aura-misura`. `config->'trust'` is `{}`, and `GET /api/governance/mcp` gives `trust: remote_http`. Before this plan, the same command stored it `blocked` (`2026-12-13-mcp-remote-headers.md`). Removed with `aura mcp remove` |
| `aura mcp add … --url … --trust remote_http` | refused: `--trust value "remote_http" must be local` |
| Cleanup | `select count(*) from aura.mcp_server where name like '%aura-misura%'` → 0. The chat archived |

## Cards the agent approved

Two cards were approved, both `mcp_server` removals of the run's own test servers. Two other
cards were declined on purpose.

- 22:06:02, remove `time-aura-misura`, approved once.
- 22:08:44, remove `maps-aura-misura`, approved once.
- Declined: 22:02:55 and 22:05:23, both remove `time-aura-misura`.

## What it showed that the tests did not

- **A timeout after a decline looks like a hang for two minutes.** The first decline's resumed
  turn waited on Anthropic's stream until `stream_open_deadline`. Nothing in Aura's code was
  waiting: the log shows the turn start at 22:03:12, then the provider error at 22:05:12, and
  the next decline resumed in about one second. It is the provider, not the tool, and it is not
  chased (standing rule: no provider-timeout chasing).
- **The model searched six times for one request.** It tried `google-maps`, `google`, `maps` and
  others, and read a spilled result once with `read_tool_output`. It cost about 3 s of tool
  time. Nothing to fix: the registry search is lexical and returns nothing for some words.
- **A remote add probes before the key is there.** Google's server lists its 6 tools without
  a key. The empty header does not stop the mount; only a call fails.
- **The `--trust` refusal with `--url` comes from the value check first.** `--trust remote_http`
  is refused as `must be local`, before the shape check could say `--trust` does not apply to
  `--url`. The command is refused either way, and the message is accurate for what `--trust`
  accepts.

## What it does not prove

- **A real key filled in by the operator, then a working Maps call through `maps-aura-misura`.**
  The operator was not at the cockpit for this run. The empty-row-then-fill path is the same
  `Modifica ambiente` path `2026-12-13-mcp-remote-headers.md` measured, but not on a server the
  model added.
- **The refusal in a scheduled or delegated run.** It was not driven live. `operatorPresent`
  and its tests (`TestMCPServerMutationsRefusedUnobserved`, `TestMCPServerRemoveRefusedUnobserved`)
  cover it.
- **A non-operator identity being refused.** Only the operator was signed in.
  `TestMCPServerRefusesNonOperator` covers `MayAdminister`.
- **An `npx` server.** Only `uvx` was installed live. The `npx` launch line is unit-tested.
- **Any other model.** The run used `claude-sonnet-5-5` only.
