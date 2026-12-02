# Gofer serves Aura's identities: live runs on the lab VM (2026-12-02)

Plan: [2026-12-02-gofer-serves-aura-identities.md](../plans/2026-12-02-gofer-serves-aura-identities.md).
Spec: [2026-12-02-gofer-replaces-pim-design.md](../specs/2026-12-02-gofer-replaces-pim-design.md), §1-3.

## Task 1: Aura mounts a managed Gofer, and its token names the Gofer user

**Build under test**
- **Aura:** `4822b7ffe` on the lab VM, applied by its updater. CI on that SHA went red on two counted inventories, the image list and the `internal/webauth` coverage baseline. Both are fixed in `b7560834f`; that fix changes no code under test.
- **Gofer:** `ghcr.io/chetto1983/gofer:0.25.0-aura.1@sha256:f9eb17ec…6d4f`, built from fork `chetto1983/gofer` branch `aura` (`c827947e`). It adds managed-mode MCP with a trusted issuer, the user created on first sight, and `GOFER_TRUSTED_HOSTS`.

**How it ran**
- **Install:** the operator's own identity, signed in with the repo's auth helper. `mail` was installed with `POST /api/governance/mcp {"name":"mail","recipe":"mail"}`. The install probe answered `ok (65 tools)`.
- **Turns:** driven over `/agent/run`. Tool calls were read from `aura.tool_invocations`, not from the reply's text.
- **Gofer's system database:** read from a copy outside the container, which was then deleted.

| Measurement | Result |
|---|---|
| `aura-gofer` after the updater's apply | healthy, `127.0.0.1:8097->8090` |
| `AURA_GOFER_SECRET_KEY` on an install that predates it | written by `appliance_posture.sh` during the update, 64 hex characters. Gofer wrote no `secret.key` of its own, so the key existed before its first start |
| Turn 1, "che account di posta ho su mail?" | `tool_search` found `mail__list_accounts`; the call answered `{"accounts":[]}` in 167 ms |
| Gofer users after turn 1 | one user: id = the operator's identity UUID, username = the UUID without dashes, `webmail`, not admin, `active` |
| Gofer identities | one row: `oidc`, issuer `http://127.0.0.1:9080`, subject = the identity UUID |
| Per-user stores | one |
| `docker restart aura-gofer` | healthy again in about 8 s |
| Turn 2 after the restart, naming the `mail` connector | `mail__list_accounts` answered `{"accounts":[]}`. No new grant was requested by hand, and no call reached the PIM |

**With two mail connectors mounted, the agent answers from the one that has data.** In turn 1,
`mail__list_accounts` came back empty, so the agent called the PIM's `calendar__list_accounts` on its
own and answered with the PIM's three accounts. It said so only in a footnote. This is expected while
the PIM keeps serving (until plan 4), but a person asking about "mail" gets the PIM's accounts.
- **Later live runs** name the `mail` connector in the prompt, and their tool calls are checked
  against the PIM.
- **Plan 4** retires the second set.

**Gofer's managed setup is unclaimed.** The managed instance prints a one-time setup token in its
log and waits for an administrator at `/setup`. MCP works without it. The token is reachable only by
someone who can read the VM's Docker logs, and the port is bound to loopback. Claiming the setup
belongs to plan 2, together with the `/admin` routes.

## What Task 1 does not prove

- **Gofer reading the key set again after its restart.** Turn 2 succeeded, but Aura mints a fresh
  token every 5 minutes, so the run does not show whether the token it sent was the one from before
  the restart.
- **Isolation between identities.** Only the operator's identity ran; the second identity is Task 2.
- **Any tool except `list_accounts` reaching the user's own store.** The other tools still read
  Gofer's system database in managed mode until Tasks 2-3. For example, `update_settings` reads back
  the old value.
- **Risk gating of Gofer's tools.** No write ran, and `recipe:mail` has no tier table yet: Gofer's
  own tool annotations decide.
- **Cost of the 65-tool listing.** Tools reach the agent through `tool_search`; the size of the
  listing was not measured on this run.
