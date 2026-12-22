# Compact approval and tool cards — VM verification

Plan: `docs/superpowers/plans/2026-12-22-compact-cards.md`.
Spec: `docs/superpowers/specs/2026-12-22-compact-cards-design.md`.

## Task 1: the short approval card (2026-12-22)

**Build.**
- Commits `dded22dcd` and `f072dc757`, deployed as `aura:lab-82aed878a` with `scripts/lab_vm_deploy.sh aura`.
  - The HEAD also carried the peers' commits up to `82aed878a`.
  - `aura-migrate` exited 0, and the container was healthy.
- Driven through the operator's signed-in cockpit at `https://192.168.101.158/`, with Claude in Chrome, in Italian and in the dark theme.

**A mail of 24 lines**, to the operator's own address, subject `[aura-misura] scheda compatta`, in a new chat.
1. The card is 628 px tall. In a thread 865 px tall its top was at 237 px, so the whole card was in view, buttons included.
2. The heading is "Send a message", with `mail__send_message` under it. The values are pairs: `to`, `subject`, `body`.
3. All 24 lines of the body are there, and the values have no scroll of their own.
4. The buttons are Annulla esecuzione, Rifiuta, Approva una volta and Altre durate, each 44 px tall.
5. "Altre durate" opens a menu with the two longer scopes: "Approva mail__send_message per questa conversazione" and "Approva sempre, anche nei task: mail__send_message". Escape closes it and decides nothing.
6. **390 px wide**, in an iframe on the same page:
   - The card opens with its top at the top of the thread, and the page does not scroll sideways.
   - The card is taller than the phone's thread. Scrolled to its end, Rifiuta, Approva una volta and Altre durate are each hit at their centre.
7. Declined with one click. The tool row says "Negata", Aura answers that the mail was not sent, and the answer is in view.

**A shell command.**
1. `rm -rf /workspace/aura-misura-prova`, on a folder made for the test, ran without a card. This is the rule: the box contains it (prd.md §5, 2026-11-30).
2. `mkfs.ext4 -V` raised the card. It matches the pattern for formatting a disk, but only prints a version. The card is 261 px tall and shows the directory, the command, its sha256 and the text on what the approval covers.
3. Declined with one click. Aura answers that the command was not run.

**Cards the agent decided:** both declined.
- the `mail__send_message` approval to the operator's own address;
- the `shell_exec` approval for `mkfs.ext4 -V`.

**Seen.** The shell card's values are still lines of prose under the heading "Approvazione richiesta", not pairs: its text comes from the shell's own review, not from the gateway's arguments.

**What this does not prove.**
- No approval was accepted, so the one-click accept on the real stack rests on the mocked tests.
- Several approvals at once were not tried. Until Task 2, a fast double click can approve two calls on two separate cards (measured on mocks), so `master` is not pushed before it.
- The 390 px check is an iframe in desktop Chrome: no touch, no phone keyboard.
- Telegram's cards are not touched by this task and were not looked at.
