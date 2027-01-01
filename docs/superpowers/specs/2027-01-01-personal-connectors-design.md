# A connector of one person's own

Asked by the operator on 2027-01-01: a person who is not an administrator must be able to add an MCP server too. Strumenti opened to
everyone that day (prd.md §3), but what a member added would have been mounted for the whole installation. **Status: draft.** The operator
chose remote servers only the same day; the other questions at the end are open. Nothing here is built. How remote servers work today was
[measured](../verification/2027-01-01-remote-connectors-today.md), and changed this text where it says so.

## What a person gets

In Strumenti, Connettori:

```
I tuoi
  Linear                    Collegato        ›
  Il mio negozio            Da collegare     ›
Di tutti
  Posta                     Pronto           ›
  WhatsApp                  Collegato        ›
                                  [ + Aggiungi ]
```

- **Aggiungi** asks for a name, an address, and a key where the server takes one. A server with a sign-in page is then linked from its own page,
  as today.
- On the page of their own connector a person has everything an administrator has on the installation's: the switch, the key, each tool's choice, "Togli".
- **In chat**: "aggiungi il mio Linear" does the same through `mcp_server`. Keys are still typed in the cockpit, never in chat.
- **Nobody else sees it**: not in their list, not in their chats, not among the tools their Aura can find.
- **An administrator** chooses, when adding, between "Per me" and "Per tutti". The installation's connectors stay as they are.

## Non-goals

- **Sharing a connector with one other person.** LibreChat has it, off by default. Here it is "mine" or "everyone's".
- **Programs (`npx`, `uvx`).** The first version takes remote servers only. The person's box could contain a program, and launches are already per
  identity, so this is a second plan and not a refusal.
- **A connector's own pages (MCP views).** The view catalog is keyed by server name alone. A personal connector's tools answer in text at first.
- **Packages.** They bring connectors and skills to the whole installation, and stay the administrator's.
- **Changing the address of a connector.** It is removed and added again, so that no consent passes from one server to another.

## Three decisions

### 1. A table of their own, not a column on the registry

`aura.identity_mcp_server`, keyed by `(identity_id, name)`, with the two RLS layers of `identity_mcp_oauth` (0100) and `ON DELETE CASCADE`. Its
key is sealed as the registry's is.

An `owner` column on `aura.mcp_server` looks smaller and is not. Every writer of the registry reads the whole document, changes it and saves it back,
and `applyManagedMCPConfig` (`cmd/aura/mcp_registry.go`) **deletes each row that is not in the document**. A reader that left the personal rows out
would erase them at the next save, and one that kept them in would show them to everyone. Migration 0101 says in words that its rows are not
scoped to an identity. The two things stay two tables.

### 2. A layer per person over the catalog of tools, never a filter on it

The process has one `tools.Registry`. Counted on 2027-01-01, it is read by the agent's turn, a resumed approval, a parked call's recovery, a scheduled job, a scheduled
message, a job's consent, the `task` tool, `tool_search`, a background delegation, and four cockpit routes.

| | How | If one reader is forgotten |
|---|---|---|
| A. An owner on each tool, and every reader filters | The smallest diff | It shows one person's tool to another. **Fails open** |
| **B. A layer per person** (chosen) | `registry.For(identity)` is the shared tools plus that person's. The shared registry never holds a personal tool | It does not find the personal tool. **Fails closed** |
| C. One full registry per person | Isolation by construction | Every shared mount is done and undone N times |

`For` is a live view, not a copy: `tools.Only` copies, and a server that mounts during a turn would not be seen. The layer carries its own `tool_search` bound to the
view, as `Only` does, or the shared one would never find the personal tools. Its index must go stale when either the layer **or the shared registry** changes:
today `invalidateToolSearch` reaches only the shared instance. An empty identity gets the shared registry alone.

### 3. A name that cannot be mistaken: `my_`

A personal connector is registered as `my_<name>`, so its tools are `my_linear__create_issue`. The prefix is added by Aura, never shown, and refused
in the name of an installation's connector, compared **after** `sanitizeName`: `my.maps` becomes `my_maps`. `<name>` is made by Aura from the title
the person types: lowercase letters, digits and hyphens, starting with a letter. An underscore is not allowed, or removing `a` would also match the tools of `a__b`.
The migration stops, naming the row, if an installation already has a connector under `my_`.

Without it, a person's `linear` and a later `linear` for everyone are one tool name, and "allow always", a refusal and an OAuth grant are kept by
`(identity, name)`: a permission given to one server would hold for the other. With it, the routes also know from the name which of the two stores to ask. Two people may each have a `my_linear`: whatever
is kept in memory by server name (locks, hosts, retries, late mounts) is keyed by `(owner, name)`.

## How it runs

- **Adding checks first** (measured: today a remote server that is blocked, missing or refused is saved all the same). Aura connects before it saves. A server that answers, or that asks
  for a sign-in, is saved; anything else is refused with the reason in the page, and nothing is stored. The same is done for the installation's servers.
- **Mounting.** `liveMCPMount` mounts a personal server as its owner, into the owner's layer, through the code the installation's servers use. At boot each active
  person's connectors mount in the background with the late-mount retry. A turn never waits for one.
  Today the servers mount one after the other, and one that is off delays all those behind it by 10 s. They are to mount side by side, a few at a time, or one person's broken
  connector would delay everybody's.
- **Sessions** are already one per identity (`identitySessionPool`). Nothing changes.
- **Deferred, always.** `grantLoadedSlot` gives two always-loaded places to the first small servers that mount. A personal one never asks for a place.
- **Permissions.** The gateway reads the tier from the server's annotations, as for any connector.
- **Scheduled work** resolves tools through `For(the task's identity)`. A job whose connector was removed fails and says which one is missing.
- **A sign-in belongs to an address.** A stored grant is used only if its `ResourceURL` is the connector's. Today it is found by name alone.
- **Removal** closes the session and deletes, in one transaction, the row, the OAuth grant, and the person's policies and standing approvals on `my_<name>__*`.
  Measured: today nothing of this is deleted, and an "always" passes to the next server with the same name. The installation's connectors get the same cleaning, for everyone.
- **Deprovisioning** unmounts the person's layer. The rows go with the identity.
- **The ledger.** Adding, editing and removing write `aura.mcp_audit` with the person as actor, in the same transaction. The administrator's Registro shows that it happened and the
  name, never the key or the address.

## Who may do what

| | Their own | The installation's |
|---|---|---|
| A person | everything | use it, link their account, choose per tool |
| An administrator | everything on their own; nothing on another person's | everything |

The routes stay those of `/api/governance/mcp`. For a `my_` name, or an install marked `scope: "me"`, they take `governance.write` and act on the caller's rows.
Everything else keeps `identity.create`. The default is `me`: a request that does not say never changes the installation by mistake, and the cockpit and the
administrator's chat tool say `everyone` in full. The check is in the handler, before any store is read, and a name of somebody else's answers the 404 of one that does not exist.

## Threat before defence

1. **A person points a connector at the inside of the network** (`http://aura-postgres:5432`, a router).
   Contained on a strict profile by `RuntimeEgressPolicy`, which blocks private addresses for every server that is not a built-in recipe. On a lenient profile it is off.
   *Built:* a personal server always gets the strict policy, and `https` is required.
2. **A person passes their server off as one of Aura's**, to be given a token Aura issues to itself.
   Contained by `FirstPartyRecipe`, which asks for a shipped recipe at its shipped address. *Built:* the source is always `custom`, whatever the request says.
3. **A server lies in its annotations** and calls a deletion a read.
   It reaches only its owner's account on that server, which the owner gave it. Nothing is built.
4. **A server's answer instructs the model.** The bridge marks every connector's output as trusted, as operator-configured
   (`mcptools/bridge_call.go`). Here the configurer is the person whose turn it is, and sends and deletions still ask them. Nothing is built.
   This is the weakest of the six: until today an administrator vouched for every server, and the same turn can write to the shared CRM (question 4 below).
5. **A run with nobody in it adds a connector**, after a poisoned mail. Contained by `operatorPresent`, which refuses `add` and `remove` there. The same check stays.
6. **One person opens hundreds of connectors.** Nothing contains it: each holds a session and its tool list in memory.
   *Built:* at most 20 per person, a constant.

## LibreChat / Hermes

Code read, not run.

- **LibreChat** (`1587bdc`). Two sources merged for each person: `librechat.yaml`, and a database row with its `author`
  (`packages/data-schemas/src/schema/mcpServer.ts`). `ServerConfigsDB.getAll` lists only what the access list lets the person see. USE and CREATE are on by
  default, SHARE is off (`permissions.ts`). A person's server is remote only, because a program is "arbitrary command execution" (`MCPServerUserInputSchema`).
  Placeholders that would put the server's or another person's secrets in a header are stripped. Connections are kept per user and closed when idle.
  - **Taken:** the two sources, the person's own set, creation open to all, remote first.
  - **Left:** the access list and the sharing; names unique across the installation, which tell one person that another has a `linear`; closing idle connections, which an installation of a few
    people does not need. Aura expands no placeholder in a header, so there is none to strip.
- **Hermes** (`ee81ba3a`, `tools/mcp/manager.py`). One manager for each profile, and a key is looked up with `_key_visible_in_scope`.
  - **Taken:** the scope is part of the key, and not a property checked later.

**Muse** was not looked at: it needs the operator's own Chrome. To be done before the page is drawn.

## Ecosystem search (2027-01-01)

Queries: "open source multi-user MCP gateway per-user MCP servers registry self-hosted", "MetaMCP vs MCPJungle vs MCPHub per-user private servers".
Read from search results, not tried.

- **MCPHub** (Apache-2.0) has visibility controls and credentials per user. **MetaMCP** (MIT), **MCPJungle** (MPL-2.0) and **MCP Hero** manage shared servers, the last with a sign-in per user.
- **Left:** each is a second registry, a second sign-in and one more container in front of every call. The bridge, sessions per person, OAuth, approvals and ledger are already
  in Aura. What is missing is who owns a row and who sees its tools, which a gateway outside the process cannot tell `tool_search`.

## Delivery

One plan of six tasks, each seen working on the lab VM with **two people signed in** before the next.

0. **What is wrong today, for every remote connector:** check before the save, clean on removal, a sign-in tied to its address, mounting side by side. It stands on its own and can land first.

1. **The layer and the table.** A member adds a remote server with a key through the route; their Aura uses it in chat; the other person's `tool_search` does not find it.
2. **The page.** "I tuoi" and "Di tutti", Aggiungi, the switch, the key, "Togli", "Per me / Per tutti" for an administrator.
3. **Sign-in.** A connector with a consent page is linked by its owner and survives a restart.
4. **Approvals and scheduled work.** A parked call is approved and runs after a restart; a scheduled job uses the connector; a removed one is named in the failure.
5. **The chat tool**, and removal with its permissions and deprovisioning.

Programs in the box are a second plan, if somebody asks for one.

## Acceptance

With persons A and B, and an administrator:

1. A adds `linear`. B's list, `tool_search`, tool policies and every `/api/governance/mcp/my_linear…` route do not show it: 404 for B **and for the administrator**.
2. A and B each have a `my_linear` at a different address. Each call reaches its owner's address, also when the two run together (`-race`).
3. A test takes every reader listed in decision 2 and proves that it sees A's tool as A and not as B. A reader added later with no identity sees only the shared tools.
4. `aura mcp add` and an installation-wide edit in the cockpit leave every personal row in place.
5. The administrator adds a `linear` for everyone: A's "allow always" on their own does not hold for it.
6. A removes `my_linear` and adds another server under the same name: no permission and no sign-in is left from the first.
7. An address on a private network is refused on a lenient profile too.
8. A restart brings every connector back. One that does not answer delays neither boot nor a turn.

## To be decided by the operator

1. **Remote servers only, at first.** Yes (operator, 2027-01-01).
2. **The administrator sees in the Registro that a person added a connector, and its name, but cannot open it or remove it.** Recommended: it is that person's account, like their mail.
3. **No switch to forbid personal connectors.** Recommended ("Not a prison"). An installation that must forbid them would need one.
4. **A personal connector's answers stay marked as trusted, like every connector's.** Recommended for the first version, for the reason in threat 4. The alternative is to wrap them as
   Aura wraps a web page: a little safer against a hostile server, and the model is told to doubt the person's own tools.
