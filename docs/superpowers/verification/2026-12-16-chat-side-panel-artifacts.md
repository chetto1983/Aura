# Chat side panel, plan 2 (the artifact beside the chat) — live on the lab VM

Plan: `docs/superpowers/plans/2026-12-16-chat-side-panel-artifacts.md`. Spec: `docs/superpowers/specs/2026-12-16-chat-side-panel-design.md`.

## Task 1 — the artifact opens in the panel (2026-12-16)

**Build under test.**
- `aura:lab-3073f9945`, put on the lab VM (192.168.101.158) with `scripts/lab_vm_deploy.sh aura`. It carries d92403aff and 3073f9945, with no push.
- The box runs `ghcr.io/chetto1983/aura-sandbox:edge`, revision a2476b212, which already holds plan 1's restore fix. The `AURA_SANDBOX_IMAGE` override from plan 1 is no longer needed.

**How it was driven.**
- The operator's Chrome, through Claude in Chrome, at a 1435 px viewport and then at the 500 px minimum width of Chrome's window.
- Conversation "Dashboard HTML con tre KPI vendite" (`01a27fa1-b4d7-76ef-a1d7-56163e97b610`). The prompt was "[aura-misura] Costruisci una piccola dashboard HTML con tre KPI di vendite inventati e mandamela".

**What the agent did.**
- It loaded the web-artifacts-builder skill, then initialised `/workspace/kpi-vendite-dashboard` (32 s) and wrote `src/App.tsx`.
- It bundled `bundle.html` (269 099 bytes), copied it to `/workspace/artifacts/dashboard-vendite.html`, and delivered that copy with `send_file`.
- It ran its own checks: build, desktop and mobile console, the selector, a screenshot, and lint (0 errors, 6 warnings from the template's components).
- The whole turn took about 3.5 minutes.

**pnpm.** `pnpm --version` in the identity box (`aura-box-448ddbe1-…`) answers **12.29.0**, and the template's install and bundle completed under it.

| Scenario | Result |
|---|---|
| The expand control on the chat card opens the artifact in the slot, at about half the width, with the chat (about 490 px) beside it | PASS |
| The chat composer accepts text while the artifact is open (typed, then cleared; nothing sent) | PASS |
| The artifact is live in the panel: its "3 mesi" control changes revenue from € 613k to € 376k | PASS |
| The viewer's X on an artifact opened from the chat empties the slot | PASS |
| The list's HTML row opens the artifact in the slot; its X brings the list back | PASS |
| At 500 px the chat card opens the artifact in the right drawer at full width, with only the viewer's header; its X closes the drawer | PASS |
| Changing conversation with the artifact open closes the slot | PASS |

**Not shown.**
- **A 390 px viewport.** Chrome's window does not go below 500 px; the unit tests cover the drawer below that.
- **Escape and the backdrop on the drawer.** Not exercised. The review's minor says they empty the slot even for an artifact opened from the list.
- **The e2e spec.** `web/e2e/artifact-render-live.spec.ts`, rewritten for the panel, was not run against this stack.

**Noticed.**
- **An open during the build.** One screenshot showed the artifact open in the panel before any click of mine. The operator confirmed it was their own click in the same window. The code has no path that opens the `artifact` tenant on delivery: only the chat card's click and the list row call `openArtifact`. The delivery's auto-open targets the list, as before.
- **Where the agent delivered from.** The agent delivered a copy in `/workspace/artifacts/`, not the bundle's own path. Task 2's grouping keys on the delivered path, so a rebuild that copies to the same name groups correctly. The skill line Task 2 adds must name the path it sends, not only the folder it builds in.

## Task 2 — versions recorded, one row per artifact (2026-12-16)

**Build under test.** `aura:lab-06d961599`, put on the lab VM with `scripts/lab_vm_deploy.sh aura`. It carries 3092b376a and 06d961599, with no push. The box image is the same as in Task 1.

**How it was driven.**
- A fresh conversation, "Dashboard HTML KPI magazzino inventato" (`01a27fc3-5fd5-7ac2-ae45-51e64d7542c5`). It had to be fresh because an asset delivered before this build carries no `box_path`, so it stays a group of its own.
- First prompt: "[aura-misura] Costruisci una piccola dashboard HTML con tre KPI di un magazzino inventato (scorte, ordini in uscita, resi) e mandamela".
- Second prompt: "[aura-misura] Nella stessa dashboard aggiungi un grafico a barre dei resi mensili e rimandamela".

**What `GET /api/assets?thread_id=` returned**, read from the cockpit's own session:

| Asset | `metadata.box_path` | `content_hash` (prefix) | `created_at` |
|---|---|---|---|
| `88810c50…` | `/workspace/artifacts/dashboard-magazzino.html` | `2b91355805` | 16:52:33Z |
| `0b8fe1bd…` | `/workspace/artifacts/dashboard-magazzino.html` | `4614506b65` | 16:54:40Z |

| Scenario | Result |
|---|---|
| `send_file` records the delivered box path in `metadata.box_path` | PASS |
| The agent rebuilds and sends the same path the second time. Its reply says it did so "so it should appear as a new version", which is the skill's new line at work | PASS |
| The list shows one row for the two deliveries, labelled `v2`, with the accessible name "Versione 2 di 2" | PASS |
| The row opens the newest version in the panel: the dashboard with the "Resi mensili" bar chart | PASS |

**Not shown.**
- **Two identical deliveries in a row.** Collapsing them into one version is covered by the unit test `collapses consecutive equal content hashes` only.
- **Deleting a version.** Not exercised live.
- **An artifact delivered before this build.** Its row stays a group of its own. This is expected, not a defect: the old row has no path to group on.

## Task 3 — the version stepper (2026-12-17)

**Builds under test.**
- `aura:lab-f5e62215b`: it carries 1e361e688, 22fc62705, d1f4f2ab6 and 758426c78.
- `aura:lab-93b2814b5`: it adds the fix for the failure found by this run.

Both were put on the lab VM with `scripts/lab_vm_deploy.sh aura`, with no push.

**How it was driven.**
- The Task 2 conversation (`01a27fc3-5fd5-7ac2-ae45-51e64d7542c5`), at a 1568 px viewport.
- Two more prompts:
  - "[aura-misura] Nella stessa dashboard cambia il nome del deposito in "Deposito Sud" e rimandamela" (v3);
  - "[aura-misura] Nella stessa dashboard aggiorna la data dell'intestazione a oggi e rimandamela" (v4).
- All four deliveries carry `metadata.box_path` `/workspace/artifacts/dashboard-magazzino.html`, with four distinct content hashes.

| Scenario | Result |
|---|---|
| The first chat card opens "v1 di 2": previous is disabled and focus moves into the panel | PASS |
| From the keyboard (Enter on "Versione successiva"), the stepper goes to "v2 di 2". Next is then disabled, and focus stays inside the panel instead of dropping to `<body>` | PASS (after fix round 1) |
| v1 ends with the "Resi" card; v2 adds the "Resi mensili" bar chart | PASS |
| Escape inside the panel closes it, and focus returns to the chat card that opened it | PASS |
| The second chat card opens "v2 di 2"; the third opens "v3 di 3" | PASS |
| A new delivery while the newest version is shown moves the panel to it | **FAIL on f5e62215b, PASS on 93b2814b5** |

**The failure and its fix.**
- On f5e62215b the v3 delivery replaced the open artifact with the artifacts list.
- The cause: each delivery calls `autoOpen({ kind: 'list' })`, and that auto-open was blocked by a held worker or browser but not by a held artifact. That gap dates from Task 1.
- 93b2814b5 makes a held artifact block the list's auto-open.
- On that build, with "v3 di 3" open, the v4 delivery moved the panel to "v4 di 4" by itself. The dashboard then showed "Deposito Sud" and "Aggiornato al 17/12/2026".

**Not shown live.**
- **Staying on an older version when a new one arrives.** It is covered by the unit test `follows a new version only from the newest` only.
- **Focus after sending a prompt.** After the agent's turn, `document.activeElement` was `<body>`. That is the composer's existing behaviour (the send control becomes the stop control during a run), not the panel's, and it was left as it is.

## Final review fixes (2026-12-17)

**Build under test.** `aura:lab-9f4cd2d02`, put on the lab VM with `scripts/lab_vm_deploy.sh aura`, with no push. It carries 6bf375b05 (web) and 9f4cd2d02 (Go).

| Scenario | Result |
|---|---|
| With "v4 di 4" open on desktop, the operator asks the agent to open example.com in browser session "esempio". The agent opens it and answers "Example Domain"; its card shows "Apri"; the panel keeps the artifact at "v4 di 4" | PASS |
| At an 804 px viewport, in the drawer: Enter on "Versione successiva" goes from v1 to v2 of 4, and focus lands on the new "Versione successiva" inside the drawer | PASS |
| Two more Enters reach "v4 di 4". "Versione successiva" is disabled there, and focus lands on the viewer's root inside the drawer, not on `<body>` | PASS |

**Not shown live.**
- **One file under four spellings.** The fix stores `metadata.box_path` the same whether `send_file` is given `workspace/x`, `/workspace/x`, `/workspace//x` or `/workspace/./x`. Only its Go tests show this: the agent used the canonical spelling in every run.
