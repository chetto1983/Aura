# Chat side panel, plan 1 (one slot, the browser in it): live run on the lab VM

Plan: [2026-12-16-chat-side-panel-browser.md](../plans/2026-12-16-chat-side-panel-browser.md).
Spec: [2026-12-16-chat-side-panel-design.md](../specs/2026-12-16-chat-side-panel-design.md).

Tasks 1 and 2 were checked together, as the operator asked ("fai il task 2 poi validiamo tutto
assieme"). The run drove the operator's Chrome with Claude in Chrome. Every prompt carried
`[aura-misura]`. The agent raised no approval card.

## Build under test

- **Aura:** `aura:lab-e35ad7a5f`, put on the VM with `scripts/lab_vm_deploy.sh aura`, with no push.
  - Plan 1's web commits: `19e106d12`, `23f93cf4e`, `11dfae091`, `cb4b9b605`.
  - The panel-size change: `58097ca3d`.
  - The restore fix: `ddf6b0c1b`, `c44951c59`.
  - The `taken_over` signal: `e35ad7a5f`.
- **Browser box:** `aura-sandbox:lab-c44951c59`.
  - It is a child of `ghcr.io/chetto1983/aura-sandbox:edge` with the new
    `docker/aura-sandbox/agent-browser.sh` and nothing else.
  - The lab overlay sets it as `AURA_SANDBOX_IMAGE`. `scripts/lab_vm_deploy.sh` does not build
    the sandbox image, so after each deploy the line was added back by hand.
  - Agent-browser is 0.45.1.

## What broke first

On the first run, every `browser__agent_browser_open` failed with "Tool arguments may not set
--profile". The image had moved to agent-browser 0.45.1 the day before (`af7a013ce`), and 0.45
refuses the per-session `--profile` the bridge sent in `extraArgs`.

The fix keeps the login through agent-browser's restore, measured first (prd.md §12, 2026-12-16):

- **One key for every session was wrong.** The first version set one restore key, `aura`. A
  review read upstream's `state.rs`, and the VM confirmed it: a reopened session loaded the
  state of whichever session saved last.
- **The bridge now keys the state by session.** It sends `restore: true`, so the state file is
  `v2@.<session>.<session>.json.enc`.

## Scenarios

| # | Scenario | Result |
|---|---|---|
| 1 | "Apri https://example.com … con la sessione esempio, dimmi il titolo e lascia il browser aperto" | PASS. The box was recreated on the new image, and the agent answered "Example Domain". The panel opened by itself during the turn, at full panel width. The state file is `v2@.esempio.esempio.json.enc`. |
| 2 | Click on the page in the panel | PASS. The header showed "Stai guidando tu · Aura aspetta", the click reached the page at 639×321, and "Lascia guidare Aura" gave control back. |
| 3 | A second turn on the same session opens iana.org | PASS. The panel followed the new page in the same view. |
| 4 | `/browser/esempio` opened in a second tab while the panel showed the session | PASS on `e35ad7a5f`. The page view went live, and the panel showed "Questo browser ora è aperto in un'altra finestra.". On `c44951c59` the panel had shown the generic "connessione interrotta": the server never told a replaced viewer why its stream ended. |
| 5 | The card's button after the takeover | PASS. The panel reconnected and showed the page, and the `/browser` tab then showed the takeover message. |
| 6 | "Chiudi la sessione esempio" | PASS for the card: "Browser chiuso", with no open button. Partial for the panel: it showed "Il browser della sandbox non è in esecuzione" (`stream_unreachable`), not the plan's `stream_closed`. |
| 7 | 390px window, the agent reopens the session | PASS. The drawer opened by itself with the live view at full width. Closing it freed the slot, and the card went back to "Apri". |
| 8 | Viewport 1026px with the nav rail | PASS. The chat stayed at 380px and the panel sat beside it. At a 1024px window the viewport is 1008px, so the panel is the drawer. |
| 9 | The list icon with the browser in the slot | PASS. The artifacts list replaced the browser in the one slot, and the card went back to "Apri". |

Screenshots: the operator's machine, `claude-chrome-screenshots-MrMwDq/` (not in the repository).

## Restore measurements (lab VM, browser box, agent-browser 0.45.1)

- **A Google login.** The operator signed in to their own account through the live view. The
  login came back after close and open, after a `kill -9` of the daemon, and after a box
  restart: 24 Google cookies, `SID`, `SAPISID` and `LSID` among them.
- **Two sessions.** `alpha` and `beta` each set their own cookie, and `beta` saved last.
  - With one key in the environment, the reopened `alpha` read `who=beta`.
  - With `restore: true` on each call, `alpha` read `who=alpha` and `beta` read `who=beta`.
- **Cleanup.** The measurement's state files were deleted afterwards, with the operator's yes.

## Not shown

- The worker in the slot: it needs a sub-agent run, and none was started.
- Switching conversation with the browser shown; the unit test covers it.
- A Google login after the change to per-session keys. The mechanism was measured with the
  cookie probe, and the login with the shared key before it.
- A login lasting days, and sites that keep their login in IndexedDB or a service worker.
- The image contract test and the browser sidecar integration test were not run here. CI runs
  them on the push.

## Noticed, not this plan's

- **ArcadeDB.** During the run the cockpit's status turned "Degradato: la memoria non risponde".
  Aura's log had one `context deadline exceeded` on an ArcadeDB command, while `aura-arcadedb`
  stayed healthy.
- **The top bar.** At a 1026px viewport the status chip overlaps the last nav labels.
