# Strumenti for a member, on a real stack

Date: 2027-01-01. Tree: `89da1813` and the commit that adds this file. Decision: prd.md §3, 2027-01-01.

Not the lab VM. A cloud container: `aura serve` built from the tree, `AURA_PROFILE=single_user_hardened`, the
compose Postgres, ArcadeDB and embedder, and the pinned `whatsapp-mcp:0.4.0` reaching WhatsApp through the
container's proxy. The WhatsApp connector was installed with `aura mcp install whatsapp`. Two people signed in
through Authula: the bootstrapped operator, and a member inserted with exactly `identity.UserSet()`. The cockpit
was driven in Chromium as the member, at 390 px (iPhone 14) and at 932 x 430.

| What | Member | Operator |
|---|---|---|
| Pages of Strumenti | Connettori, Competenze, Pacchetti, Attività programmate | not opened |
| WhatsApp pairing | `waiting_qr`, a 584 px code drawn on the page | `waiting_qr`, a bridge of their own |
| WhatsApp stores on disk | `tenants/<member>` | `tenants/<operator>` |
| `GET /api/governance/skills/catalog?q=pdf` | 200, results | 200, results |
| `POST /api/governance/skills` | 200, written in the member's root | the member's skill is not in their list |
| `POST /api/governance/skills/install` | reaches the handler: 502, no sandbox image here | the same 502 |
| `POST /api/governance/mcp`, `…/whatsapp/disable` | 403 | reached |
| `GET /api/admin/audit`, `/api/governance/skills/audit` | 403 | 200 |

The run found one fault, fixed in the same commit: with no packages, a member was told to review one "above",
where they have no panel.

## What this run does not prove

- A phone that scans the code and the messages that follow.
- A skill fetched from the catalog by a member: the sandbox images were not built here.
- The provisioning of a member: this one was inserted, with no box and no Telegram link.
- A turn of the agent for the member. No model was used.
