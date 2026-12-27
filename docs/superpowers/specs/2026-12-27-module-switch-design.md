# The module switch: what an installation has, and what is turned on (2026-12-27)

## Intent

Aura is sold in modules: one customer takes the CRM, another the CMMS, another neither (operator,
2026-12-07 and 2026-12-14). On 2026-12-27 the operator asked to start the CRM's rewrite in Go "with
all the modules shared by the next applications already in place (licence, sidecar, and so on)", and
confirmed that every application lives inside Aura. None is sold on its own.

This spec is the first piece: one place that knows which modules an installation may use and which
are on, and that every part of Aura asks. The CRM in Go and the CMMS each become one row of it.

## Goals

1. An administrator turns a module on or off from the cockpit, with no terminal and no restart
   ("basta l'interruttore, non sono tutti sistemisti", operator, 2026-12-14).
2. Off means off everywhere: its containers are stopped, the agent has none of its tools or its
   skill, and the cockpit does not list its page. Its data stays, and is still backed up.
3. Only the modules named in a signed licence can be on. The licence is a file, checked offline.
4. A new module is one row in a table, plus its own code.

## Non-goals

- Online activation, usage caps, seats, or a check of the machine's hardware or clock.
- Installing a module's image on demand. Compose creates every container, as today.
- Choosing modules per person. A module is on for the installation.
- The shared code of the Go sidecars (token check, MCP skeleton, import). Each piece is extracted
  in the plan of its first caller, the CRM: a package without a caller is dark code.

## Anti-goals

- **A second source of truth.** No compose profile, `.env` value or registry row decides whether a
  module is on.
- **Losing a customer's data or their working day.** Nothing here deletes anything, and a database
  that does not answer turns nothing off.

## What this reverses

The CMMS spec of 2026-12-07 lists "a licence key" among its anti-goals. The operator reversed it on
2026-12-14: a licence says which modules may be turned on. Aura and its modules stay MIT. The key is
a deterrent and the proof of a contract, not a protection against someone who rebuilds from source.
That spec is amended in the same commit as this one.

## What exists today (read at `fdb07d641`)

- **Containers.** `internal/localsidecars` stops and starts containers Compose created, from a
  function that says what is wanted, every 60 s. It handles only `aura-stt` and `aura-tts`.
- **Tools.** `mcpRuntimeSetContext` (`cmd/aura/mcp_registry.go`) is what the boot mount, the late
  mount, the grant keeper and the MCP board all read. `RuntimeSet` adds the `crm` recipe by default,
  and an explicit registry row wins over that default. `liveMCPMount` mounts and unmounts a server
  while Aura runs.
- **Cockpit.** `web/src/shell/modes.ts` lists the CRM always. `GET /api/me` already tells the
  cockpit what the signed-in person may see.
- **Settings.** Rows of `aura.settings` on the allowlist are exported to the process environment at
  boot and writable by the generic settings route.
- **Missing.** There is no licence, no installation id, and no page of modules.

## Ecosystem search

**The need:** a self-hosted Go application that reads offline which of its modules a customer
bought, under a licence that survives resale.

**Queries** (2026-12-27): WebSearch "open source offline license file ed25519 signed entitlements
self-hosted Go library modules on-premise" and "self-hosted open source license server feature flags
entitlements offline air-gapped license verification Keygen alternative MIT Go"; `gh search repos`
with six phrasings, which returned one unrelated project.

| Candidate | Licence | Last push | Taken or left |
|---|---|---|---|
| `drone/go-license` | BSD-3-Clause | 2018-08 | Left as a dependency: abandoned, one 90-line file. **Its format is taken**: PEM around signature plus JSON |
| `hyperboloide/lk` | MIT | 2025-12 | Left: 424 stars, but it adds its own key format where the standard library is enough |
| `openbkn-ai/licverify` | MIT | 2026-08 | Left: 11 stars, tied to its own licence server |
| `tabloy/keygate` | AGPL-3.0 | 2026-12 | Left: a licence server with seats and billing, one more service to run |
| `keygen-sh/keygen-api`, `keygen-go` | source-available, MIT | 2026-12, 2025-12 | Left: the client needs Keygen's server to issue |

Verification is `crypto/ed25519` plus `encoding/pem`, both in the standard library. No candidate was
run in a container: none was left for a reason that running it would change.

## LibreChat / Hermes

Read at LibreChat `7e4744a7` (2026-12-26) and hermes-agent `2b95d3b9ea` (2026-12-27).

- **LibreChat** switches features in `librechat.example.yaml`, under `interface:`. A feature set to
  `false` is hidden and its routes are refused (`projects`, same file). The navigation reads the
  same configuration (`client/src/hooks/Nav/useSideNavLinks.ts`). **Taken:** hidden and refused from
  one source. **Left:** a file edited by hand and read at start.
- **Hermes** turns plugins on with a list, `plugins.enabled`. When the list became mandatory, the
  update added the plugins already installed (`hermes_cli/config_migrations.py:541-557`).
  A skill whose plugin is off is not offered (`agent/skill_commands.py:794-818`). **Taken:** both,
  the second as it is, the first as the trial below.
- Neither has a commercial licence of its own.

## Muse

Looked at on 2026-12-27 in the operator's Chrome. Muse sells no modules and has no page to turn one
on. Its rail holds only what the person has, with a "+" at the end; nothing is shown greyed out.
**Taken:** a module that is off is absent from the navigation, for everyone. Muse itself was not
asked.

## Approaches

- **A. One gate, computed on every read.** A small package answers "is this module on?" from one
  database row and the licence, and four readers ask it. **Picked.**
- **B. Write the state into what exists:** disable the registry row, edit the settings row. Rejected:
  `aura mcp enable crm`, the MCP board and the settings route could each turn an unlicensed module
  back on, and the containers and the page would not follow.
- **C. Compose profiles.** Rejected on 2026-12-04 as a second source of truth, and it needs a
  terminal.

The operator settled the shape on 2026-12-14 (a switch in the cockpit, a signed offline licence) and
on 2026-12-27 told Claude to go ahead. A over B and C is Claude's call. The same day the operator
confirmed the three calls on the licence: the 30-day trial, the 30-day grace and where the private key
lives. They also asked for the generator to be a page in a private repository.

## Design

### 1. The table of modules

`internal/modules` holds a fixed list. A row has the module's name, its MCP recipe, its containers in
start order, its skill and its cockpit page. The first row is `crm`: recipe `crm`, containers
`aura-crm`, `aura-crm-worker`, `aura-crm-scheduler`, skill `crm-aura`, page `crm`. The names are
compiled in: no request, setting or model supplies a container name.

### 2. What is stored

One table with one row, `aura.installation`: `id` (a random UUID made by the migration),
`created_at`, `licence` (the file's text, or empty), `modules_off` (names), `updated_at`,
`updated_by`. The row travels with a database backup, so a customer who changes machine keeps the
licence.

### 3. When a module is on

A module is on when it is **allowed** and not in `modules_off`. It is allowed when either holds:

- the licence is valid, names this installation and this module, and has not expired, or expired
  less than 30 days ago;
- the installation is in its **trial**: the first 30 days after `created_at`, for every module.

A bought module is therefore on without a second step, and the administrator can turn it off.

- **The trial also covers the update.** An installation that uses the CRM today has no licence. On
  the night it updates, its row is created and it has 30 days to receive one. Without the trial the
  update would take the CRM away.
- **A licence without an expiry** never expires.
- **"Cannot read" is not "not allowed".** When the database does not answer, the last answer holds.
  Before any answer, modules count as on: a customer's CRM matters more than a minute of deterrence.
- **A licence that does not verify,** is for another installation or is past its grace is refused
  when it is pasted, and the stored one stays.
- **The end comes by itself.** Every minute the daemon compares what is on with what it last applied,
  so a trial or a licence that ends takes the tools away with nobody switching anything.

### 4. The four readers

1. **Tools:** `mcpRuntimeSetContext` drops a module's recipe when it is off, after the registry is
   read, so an explicit row does not win. Turning a module off unmounts it at once; turning it on
   schedules the late mount, which retries while the container starts.
2. **Containers:** `localsidecars` takes the modules' containers beside the two for the voice.
3. **Cockpit:** `GET /api/me` carries `modules`, the names that are on. A page that belongs to a
   module that is off is not listed and its address falls back to the chat, as an admin page does for
   a member. The module's own routes answer 404 `module_off`.
4. **Skill:** a module's skill is not offered while the module is off.

The MCP board does not list a module that is off: it is turned on from Moduli, not from there.

### 5. The licence

- **The file** is a PEM block `AURA LICENCE`: a 64-byte Ed25519 signature, then the JSON it signs:
  `customer`, `installation`, `modules`, `issued`, `expires` (optional). The signature is checked on
  the bytes before anything is parsed.
- **Keys.** Aura carries the public key. The verifier takes it as a parameter, so tests sign with a
  key of their own.
- **The operator's tool** is a page in the private repository `chetto1983/aura-licence` (operator,
  2026-12-27). It signs in the browser with WebCrypto, from a file opened on the disk: no server, no
  build, no request. The key pair was made with `openssl genpkey -algorithm ed25519`. One sample file,
  `licence.golden`, is in both repositories, so a change of the format on one side turns a test red.
- **The private key** is made on the operator's machine, readable only by
  them. It never enters the repository, a log or a chat. Losing it means a new public key in a new
  release and a new file for every customer, so the operator keeps a copy elsewhere.

### 6. The page "Moduli"

In the settings, for administrators, on the list Strumenti rebuilds.

```
Moduli

CRM                                             [ acceso ]
Aziende, persone, trattative e attività del team.
In prova fino al 26 gennaio.

Licenza
Nessuna licenza. Codice di questa installazione:
3f0c…  [ Copia ]
[ Incolla o scegli il file ]
```

One row per module: name, one sentence, the switch, and one line that says why it can or cannot be
on. While it starts, the line says so. Turning off asks nothing: it can be undone and deletes
nothing.

**The warning (operator, 2026-12-27).** The final review showed that a customer who uses the CRM
every day would lose it on day 31 with the date written only on this page. So in the last 7 days of
a trial, of a licence, and of the 30 days after it, administrators read one line under the bar at the
top, on every page but the settings, with the date and a link here. It cannot be closed: it goes when
the licence is in place. Members see nothing: they can do nothing about it.

## Threat before defence

- **What it protects:** the sale of a module.
- **From whom:** an administrator who turns on something the customer did not buy.
- **What already contains it:** nothing. MIT source means a rebuild without the check is possible and
  allowed; the operator accepts it. So there is one signature check and nothing more.

## Left to measure on the lab VM

- Whether the CRM's worker and scheduler, started by Docker without Compose's `depends_on`, settle.
- What `docker compose up -d` and the updater do to a module that is off, and how long its containers
  run before they are stopped again.
- How long a module takes from the switch to its first tool, and what memory turning it off frees.

## Order

1. This switch, in one plan of three tasks.
2. The CRM in Go: its own spec, then small plans. The token check, the MCP skeleton, the sidecar
   databases and the CSV import are extracted there, each with its first caller.
3. The CMMS, on the same pieces.

The operator moved this ahead of the week of real use agreed the same morning. Strumenti and the
proposals continue in their own sessions.
