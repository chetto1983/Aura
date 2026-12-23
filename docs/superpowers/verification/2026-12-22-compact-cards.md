# Compact approval and tool cards — VM verification

Plan: `docs/superpowers/plans/2026-12-22-compact-cards.md`, closed on 2026-12-23 and read from git. CI is
green on `3a0c23c41` (run 51396510059).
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

## Task 2: a turn's approvals in one card (2026-12-22)

**Build.**
- Commit `a71c63ae8`, on the VM in `aura:lab-5409afc75`, deployed by the peer session whose commits it also carries (migration 0192). The container was healthy.
- Driven through the operator's signed-in cockpit with Claude in Chrome, in Italian and in the light theme. Thread 865 px tall.

**Three mails in one step**, 24 lines each, to the operator's own address, subjects `[aura-misura] gruppo uno`, `due`, `tre`, in a new chat.
1. One card: "3 richieste da approvare", "0 di 3", "Annulla esecuzione" once. The first mail is open with all its values, and its buttons are in view.
2. **A real double click on Rifiuta** decided one mail only. The card says "1 di 3", the first line "Rifiutata", and the second mail is open with its buttons at the same place on the screen. The focus is on the second line's button, not on Approva.
3. **A page opened halfway** on the same chat shows "2 richieste da approvare", with the second mail open.
4. **The second mail declined from that other page.** In the first page its line says "Non più in attesa" and keeps its values, the counter says "2 di 3", the third line stays closed, and the thread's scroll is unchanged (274 px before and after).
5. The third line opened by hand, with its values and its answers. Declined.
6. Aura answered once, in view: none of the three mails was sent.

**A shell command of two lines** (`mkfs.ext4 -V`, which prints a version, and an `echo`), with a timeout.
1. The heading is "Comando nella shell" with `shell_exec` under it. The pairs are `cartella`, `comando` with both lines, and `timeout_ms`. The sha256 and the text on what the approval covers stand under them.
2. At 390 px, in an iframe, the card is 366 px tall and whole in view with its buttons. The page does not scroll sideways.
3. Declined: not run.

**Seen by the peer session on the same image:** three mail sends came as one card, each "Approva una volta" opened the next, and all three were sent. This is its report, not a check of this session.

**Cards the agent decided:** all four declined.
- three `mail__send_message` approvals to the operator's own address;
- one `shell_exec` approval for `mkfs.ext4 -V` and `echo`.

**Seen, to improve.** Closed lines show the tool's title and the recipient. Three mails to the same person look the same until one opens them. The subject would tell them apart, but Aura cannot know which argument is the subject until the server says so: this goes with `message_fields` in `2026-12-22-edit-before-sending-design.md`.

**Correction to the plan.** Step 8 asked to decline the second mail from Telegram. An approval raised in a cockpit chat does not reach Telegram, so another page did it: the same path in the card, a call that leaves the server's list with no outcome.

**What this does not prove.**
- That a second click 80 to 200 ms after the first is harmless on Approva: the double click here was on Rifiuta. The browser tests on mocks cover it at the same pixel.
- Several approvals at once on a phone, on touch or with a screen reader.
- An `ask_user` question waiting between two approvals.

### After the review's fix (2026-12-23)

Task 2's review measured, on mocks, that a double click on a closed line opened it and approved the call unread. The fix is `aa4b7127c`. Checked on `aura:lab-9c61511ea`, in the light theme, with three mails of six lines to the operator's own address (`[aura-misura] clic uno`, `due`, `tre`).

1. **A real double click on the second, closed line**, 27 ms apart. The first click opened the line. The second landed on "Approva una volta" of that same mail. No request left the page, and the line stayed open.
2. **A real double click on "Approva una volta"**, 12 ms apart. One request left. The card says "1 di 3", the first line "Approvata", and the second mail is open with its Approva at the same place, untouched.
3. The other two were declined.

4. **The approved mail did not go out.** Gofer answered "failed to queue message", and again on a second try. Aura showed the failure and said so. The card and the approval did their part. The cause is an old default in Gofer, found the same morning: a send that names no account takes the first one in the person's order, on this VM "Local folders", which cannot send. A send that names an account works.

**Cards the agent decided:** `mail__send_message` to the operator's own address, approved twice (both failed in Gofer) and declined three times.

**A reload, explained.** During the check the page reloaded by itself, as it had on 2026-12-22. It is the cockpit following the server's version (`web/src/update/useSystemUpdate.ts`): the updater wrote the new version after the page had opened, so the next poll saw a change. It happens in the first minutes after a deploy. The three calls were still waiting after it.

## Task 3: a turn's work in one line (2026-12-23)

### First run, before the review's fixes

`aura:lab-dc77ed3b9`, which holds `bb010319d` and `aa6d01566`. Driven with Claude in Chrome in the operator's cockpit, in Italian, in the dark theme. The line was sampled every 200 ms.

**A web search, a page that answers 403 and a command of 12 s.**
1. While Aura works, the line says "Sto lavorando" with the time, and under it the current step in words: "Lettura di una pagina: https://httpbin.org/status/403".
2. The failure is on the closed line as soon as it happens: "1 non riuscito".
3. Opened halfway, it stays open as steps arrive and when the run ends.

**A calendar read** shows the title its server declares, "List calendar events".

**Two mails to approve after a command.** The line says "Mi sono fermata · aspetto te" above the card, then "1 rifiutato" after the first answer, then "2 rifiutati". Nothing was sent.

**390 px,** in an iframe: the lines are whole and the page does not scroll sideways.

**Found, and sent back:**
- At the end of every run the cockpit reads the history again. "Ho lavorato 24 s · 7 passi" was on screen for 0.4 s, then became "5 passi".
- A "Ragionamento" row said 22 s: the server's time runs from the first to the last thought of the turn, tools included.
- While the model thought for a minute, the line still named a command that had ended in 0.45 s.
- The running time showed hundredths of a second.

**Cards the agent decided:** two `mail__send_message` approvals to the operator's own address (`[aura-misura] riga 1` and `riga 2`), both declined.

### After the review's fixes

`aura:lab-36617930c`, then `aura:lab-d42d73db5`.

1. **The same search, 403 page and command.** The line ends as "Ho lavorato 18 s · 4 passi · 1 non riuscito" and stays so after the cockpit reads the history again. The number of steps does not change. Between two steps it says "Ragionamento", and the running time is in whole seconds.
2. **The page reloaded while a mail waits.** The line and the card come back as they were. Approved after the reload: the line works again and ends as "5 passi". The mail arrived.
3. **"Annulla esecuzione" while the history is being read.** The read that follows the pause was held for 12 s in the page. The line says "2 passi · 1 non eseguito" as soon as the run is cancelled, does not change when the late read lands 5 s later, and says the same after a page reload.
4. **"Ferma" during a command failed the check.** `sleep 60 && echo due`, stopped after 5 s, read "1 senza esito", then "2 passi" with a green check. The server's history took a stopped command for one that had ended well.

**Cards the agent decided,** all on `[aura-misura]` mails to the operator's own address: `dopo ricarica` approved, `da annullare` cancelled with its run, and `mail__delete_messages` approved to put both copies of `dopo ricarica` in the Trash.

**Seen, to improve.** The card of `mail__delete_messages` shows two message numbers and nothing about the mails they name. Here the search result above it told them apart.

### After the final review's fixes

`aura:lab-f286b51da`.

1. **A mail declined, then another chat opened, with the server's reply held for 6 s.** The second chat keeps its own messages and no run starts in it. Back in the first chat the mail reads "Rifiutato".
2. **The last line of a chat, opened by hand,** comes whole into view above the composer.
3. **"Ferma" during a command still failed the check.** The line went back to "2 passi" with a green check. The fix read a `canceled` outcome that the database never held: the ledger's `CHECK` allows `ok` and `error` only (migration 0011), so the end of every stopped call was refused and lost.

**Card the agent decided:** `[aura-misura] cambio chat` to the operator's own address, declined.

### The stopped command, fixed

`aura:lab-fd3ecc7be`, with migration 0194.

1. `sleep 45 && echo due` stopped after 6 s: "2 passi · 1 senza esito". It stays so after the history is read again and after a page reload.
2. The same command asked for again in a new message ran and was reported as done.

### What Task 3's checks do not prove

- Anything on a real phone, on touch or with a screen reader. 390 px was an iframe with a mouse, where the lines are 32 px tall.
- An approved call whose last reply is lost, or whose chat is left before the reply: by reading, the call does not run and the line says it waits, with no card, until the next message or the 30-minute sweep.
- Calls stopped before migration 0194: they have no end row, so they keep their green check, as one did on this VM.
- A tool other than the shell stopped half way: by reading, it says "Non riuscito", even if it may have acted.
- A server restart while an approval waits.
