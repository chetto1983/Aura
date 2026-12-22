# The Aura panel — VM verification

Plan: `docs/superpowers/plans/2026-12-21-aura-panel-and-cards-in-thread.md`.
Spec: `docs/superpowers/specs/2026-12-21-cockpit-shell-muse-layout-design.md`.

## Task 1: Da decidere, and no bell (2026-12-21)

**Build.**
- Commit `517864735`, deployed as `aura:lab-b82f920e7` with `scripts/lab_vm_deploy.sh aura`.
  - The HEAD also carried the peer commit `b82f920e7`, a Gofer pin the VM already ran.
  - `aura-migrate` exited 0, and the container was healthy.
- Driven through the operator's signed-in cockpit at `https://192.168.101.158/`, with Claude in Chrome. Desktop window, 1568 px wide.

**What was seen.**
1. The header has no bell. Its other items are unchanged: the update button, the Pronto chip, theme, language, the chat link and logout.
2. Conversation A, "Messaggio WhatsApp di test a me stesso":
   - Aura was asked for a WhatsApp message to the operator's own chat, `[aura-misura] pannello Da decidere`.
   - It found the operator's own number through memory and `whatsapp__search_contacts`.
   - It raised the review card "Rivedi il messaggio WhatsApp prima dell'invio".
3. Conversation B, "Invio email di prova a se stessi":
   - Aura was asked for a mail to the operator's own address, subject `[aura-misura] pannello`.
   - It raised the gateway card "Approvazione richiesta" for `mail__send_message`.
4. Conversation C was a new, empty chat. The panel opened from the presence disc. The Approvazioni trigger carried the amber dot, with the accessible name "Approvazioni 1 da decidere" after the first card was declined.
5. The Approvazioni tab showed **Da decidere** with both rows, each beside its conversation's title:
   - the mail approval;
   - "Messaggio a …@s.whatsapp.net" (the operator's own number).

   The WhatsApp row can only come from the new `GET /api/message-drafts/pending`, so the route answers through the real daemon.
6. Clicking the WhatsApp row opened conversation A with its card, and the panel stayed open.
7. **Declining.**
   - **WhatsApp draft.** Declined from its card. Aura replied that nothing was sent. The row left Da decidere within the 5 s poll (review minor M2: the draft's resolve does not invalidate the pending key).
   - **Mail approval.** Clicking its row opened conversation B. It was declined from its card, and Aura replied that nothing was sent. Da decidere emptied at once, and the dot went away.
   - The Approvazioni history then showed "Send a message · a dvdmarchetto@gmail.com — Rifiutata" under Oggi.

**Cards the agent decided:** both declined, nothing sent.
- the WhatsApp draft to the operator's own number;
- the `mail__send_message` approval to the operator's own address.

**Seen, to fix.**
- **The mail row's title is the whole gateway question.** It runs to a dozen lines in a narrow column:
  - "Approva mail__send_message (rischio=destructive)? …";
  - then account id, from, to, subject and body.

  The conversation title takes the other half of the row. The history row for the same card reads "Send a message · a dvdmarchetto@gmail.com".
- **The mail card is clipped by the composer in conversation B**, before Task 4 moves the cards into the thread.

**Correction recorded in the spec.**
- Message drafts exist only for WhatsApp (`messagedrafts.TrustedOutboundTarget`).
- A mail send is a gateway approval, which `/api/approvals`, and so the old bell, already listed.
- The operator's question had said "mail drafts". The commit body of `517864735` says "a mail or WhatsApp draft", which is wrong for mail.

**What this does not prove.**
- **Another identity.** It was not driven. Isolation rests on the integration test with two identities and on RLS.
- **The cap.** It counts every pending pause (`parseApprovalsLimit`, default 100), approvals and questions included, sorted by priority. With more than 100 pauses pending, some drafts may not be listed.
- **A phone or a drawer-width window.** Row clicks were not checked there.
- **An MCP elicitation form.** It is not stored, so it is never in Da decidere, by design.

## Task 1b: a pending row in the tool's own words (2026-12-21)

**Build.**
- Commits `c47216e87` and `ff62a2501`, deployed as `aura:lab-ff62a2501` with `scripts/lab_vm_deploy.sh aura`.
  - `aura-migrate` exited 0, and the container was healthy.
- Driven through the operator's signed-in cockpit at `https://192.168.101.158/`, with Claude in Chrome. Desktop window, 1568 px wide.

**What was seen.**
1. In a new chat, "Invio email di prova con titolo corto", Aura was asked for a mail to the operator's own address, subject `[aura-misura] riga corta`. It raised the gateway card "Approvazione richiesta" for `mail__send_message`.
   - The card still showed every value: to, subject and body.
2. A second, empty chat. The Approvazioni tab of the panel showed **Da decidere** with one row:
   - first line: "Send a message · a dvdmarchetto@gmail.com";
   - second line: the conversation title "Invio email di prova con titolo corto".

   The row now reads like the history rows below it. Before this task it was a dozen lines.
3. Clicking the row opened the card's conversation with the card in it.
4. **Declining.** The card was declined. Aura replied that nothing was sent. Da decidere emptied at once, and Oggi gained "Send a message · a dvdmarchetto@gmail.com — Rifiutata, 21:42".

**Cards the agent decided:** one, declined, nothing sent: the `mail__send_message` approval to the operator's own address.

**Seen, not changed.** The title is the tool's own words, as its server declares them ("Send a message"), so in the Italian cockpit it stays English. The history row has shown the same since 0186.

**What this does not prove.**
- **The two-line clamp.** A title long enough to wrap was not seen live; it rests on the CSS class and the unit test.
- **An `ask_user` question.** It has no `tool_approvals` row, so its row keeps the question, clamped to two lines. It was not raised live.
- **Another identity.** It was not driven. The titles read is scoped by identity, and the integration test covers two.

## Task 2: the panel's head (2026-12-21)

**Build.**
- Commits:
  - `bde442a6e`: the head;
  - `ee43991da`: the drawer's single head, and the controls-row placeholder;
  - `5f7ef913f`: one rule sizes the disc and its placeholder;
  - `fcf274ae1`: the head's state line gets its full width.
- Deployed with `scripts/lab_vm_deploy.sh aura` three times:
  - `aura:lab-ee43991da`;
  - `aura:lab-92a476cf7`, which also carried the peer commit `92a476cf7`, a Telegram change outside the cockpit;
  - `aura:lab-fcf274ae1`.
- Every deploy was `--no-deps`. The peer's `aura-gofer` stayed on `0.28.0-aura.5`.
- Driven through the operator's signed-in cockpit at `https://192.168.101.158/`, with Claude in Chrome. Desktop window, about 1568 px wide; root font size 15.5 px.

**What the live runs found, and fixed before closing.**
1. **The controls row jumped when the panel opened.** On `ee43991da` it measured 90.6 px closed and 83.3 px open, and the voice, share and artifacts buttons moved 3 px.
   - Cause: the placeholder was a 3.5rem estimate, while the real disc box measured 61.5 px, because of the button's inline strut.
   - Fixed in `5f7ef913f`. On `92a476cf7` the row measured 83.3 px with the panel closed, open, and with a card pending, and the buttons stayed at top 83.5 px.
2. **The head's state line was clipped.** With the line under the disc, the waiting state read "• Aspetto la tua…".
   - Fixed in `fcf274ae1`: the head is one grid, with the disc on the left and the title, count and state line stacked beside it.
   - Seen live: "Sto lavorando… 1 s", then "1 decisione ti aspetta" with "Aspetto la tua approvazione" under it, both whole.
3. **The drawer had two heads.** The operator asked for this pre-existing double title to be fixed and not left behind; `ee43991da` fixes it.
   - The cockpit was loaded in an 800 px iframe on the same origin, since Chrome refused to resize the window.
   - The drawer showed one head, one `h2` "Attività" and one close button, and focus landed on the close button.

**What was seen.**
1. With the panel open on an empty chat, the head showed the disc idle ("Aura"), and the controls had no disc.
2. A turn asking for a mail to the operator's own address:
   - the panel's presence went `working`, then `awaiting-approval`;
   - the head read "1 decisione ti aspetta".
3. Closing the panel put the disc back in the controls, still `awaiting-approval`. Its click reopened the panel.
4. Declining the card cleared the count, and the disc went back to idle.

**Cards the agent decided:** two `mail__send_message` approvals to the operator's own address, all declined, nothing sent. Their subjects:
- `[aura-misura] testata pannello`;
- `[aura-misura] riga di stato`.

  On the first, one click missed after the viewport changed; the card stayed pending and was declined on the next click.

**What this does not prove.**
- **A real narrow window or a phone.** The drawer was seen in an iframe, not in a narrow window or on a phone.
- **A panel narrower than its default width.** The state line wraps there, and the head grows; this was not seen.
- **Another identity.** It was not driven.

## Task 3: the panel as the right slot's base (2026-12-21)

**Build.**
- Commits:
  - `95c1a70ec`: the base tenant and `DesktopChatLayout`. `AppShell.tsx` went from 584 to 523 lines.
  - `d4b7dbae1`: the Calm Prism shell fixture routes the base panel's reads, and three review minors.
- Deployed as `aura:lab-d4b7dbae1` with `scripts/lab_vm_deploy.sh aura`, `--no-deps`.
  - `aura-migrate` exited 0, and the container was healthy.
  - The peer's `aura-gofer` stayed on `0.28.0-aura.5`.
- Driven through the operator's signed-in cockpit at `https://192.168.101.158/`, with Claude in Chrome. Desktop window 1920 px wide.

**What was seen.**
1. **Clean storage.** `aura.shell.side-panel` was removed and the cockpit reloaded. The Activity panel was open, with the presence in its head, and the key stayed absent.
2. **An artifact.** A new chat asked for `[aura-misura]` a small HTML artifact, "Prova slot". Aura built it with the web-artifacts tool.
   - The artifact list opened by itself in the slot (`{"kind":"list"}`), replacing the base, and the disc moved back to the chat's controls.
   - Opening `prova-slot.html` from the list showed the viewer.
   - Closing the viewer returned to the list. Closing the list returned to the Activity panel, with the presence in its head and the key absent.
3. **Collapsing.** The panel's close stored `{"collapsed":true}` and put the disc in the controls. After a reload the panel stayed collapsed.
4. **Reopening.** Clicking the disc reopened the panel and cleared the key.
5. **Narrow window.** In an 800 px iframe on the same origin, with clean storage (viewport 796 px), no drawer opened and the chat and composer were free. The disc was in the controls.

**Cards the agent decided:** none. The artifact run raised no card. Its file `/workspace/artifacts/prova-slot.html` is in the operator's own box, marked by the `[aura-misura]` conversation.

**Known, not covered by this task.** With the panel collapsed, a decision waiting in another conversation has no mark outside the panel. Following the spec, the list's amber dots in Plan 2 cover it.

**What this does not prove.**
- **The Calm Prism Playwright cases.** They need `aura serve` and run in CI. The two desktop screenshot baselines change by design, because the panel is now open, and are refreshed from CI's own render after the push.
- **A real narrow window or a phone.** The narrow window was an iframe, not a real narrow window or a phone.
- **Two tabs.** Collapsing is not synchronised between tabs. The hook never listened to the storage event.
- **An auto-open while collapsed.** It shows its tenant and closes back to collapsed; this was not driven live.

## Task 4: cards inside the thread (2026-12-21 and 2026-12-22)

**Build.**
- Commits:
  - `6f24693a4`: the cards move into the thread's scroll;
  - `6854b5d50`: a search hit keeps the view when a card arrives;
  - `b8100bf5c`: the arguments lose their own scroll box;
  - `f4cdf0bd5`: a thread opens at its pending card's top.
- Deployed three times with `scripts/lab_vm_deploy.sh aura`: `aura:lab-6854b5d50`, `aura:lab-b8100bf5c`, `aura:lab-f4cdf0bd5`. `aura-migrate` exited 0 and the container was healthy each time.
- Driven through the operator's signed-in cockpit at `https://192.168.101.158/`, with Claude in Chrome, desktop window. Test case: a mail to the operator's own address with a 24-line body.

**What the live runs found, and fixed before closing.**
1. **The arguments had a second scrollbar.** On `6854b5d50` their box was 310 px tall for 573 px of text, and it was scrolled to its end, so the recipient, the subject and lines 1-10 were hidden. On `b8100bf5c` there is no inner scroll and all 24 lines show.
2. **A card taller than the thread opened at its bottom.**
   - assistant-ui's follow-the-bottom ran after the card's own scroll. `b8100bf5c` fixed it for a card arriving in an existing conversation: the card's top was at the thread's top, and a trace of every scroll write showed nothing after it.
   - Two cases still failed there: the first reply of a new chat (top at -325 px) and a reload with the card pending (top at -473 px).
   - On `f4cdf0bd5` both opened with the card's top at 0 px. The card was 971 px tall.

**What was seen.**
1. The card is the last thing in the thread, above the composer, which no longer covers it. Its buttons can be clicked.
2. At 390 px, in an iframe on the same origin, "Rifiuta" is reached by scrolling the thread.

**Cards the agent decided:** four `mail__send_message` approvals to the operator's own address, all declined, nothing sent. Their subjects:
- `[aura-misura] scheda lunga`;
- `[aura-misura] scheda intera`;
- `[aura-misura] scheda intera 2`;
- `[aura-misura] apertura scheda`.

**Correction, 2026-12-22: these runs missed two defects.** Every conversation used above had a card, and none on the last build was new and long.
1. **A conversation without a card opened at its first message** on a desktop window. `6f24693a4` introduced it: the empty cards region and the thread's spacing used up assistant-ui's opening jump. The final review found it.
2. **The first card of a new chat was not brought into view.** The history hook left a chat that takes its id from its own run at "loading", so the thread never held the card. The re-review found it on mocks (the card's top at 574 px in a 551 px view, composer locked), and the live run on `aura:lab-55908dd9a` found it at the same time (top at -65 and -121 px).

**Fixes:** `ed3fb623a` (one hold keeps the waiting card in view until the reader's first input), `82d4fefe8` (minors of the final review), `55908dd9a` (a card that arrives is brought to a reader who is up the thread), `e1fac870e` (a new chat is ready at once).

**Live re-check** on `aura:lab-21dd16db7`, which contains `e1fac870e`, in the same cockpit. The card was a 24-line mail, 971 px tall.

| Case | Result |
|---|---|
| Conversation with no card, loaded directly (on `aura:lab-55908dd9a`) | at its last message, 580 of 580 px |
| First message of a new chat raises the card | card's top at 0 from its first frame |
| Page reloaded with the card pending (on `aura:lab-55908dd9a`) | card's top at 0 |
| Card opened from Da decidere, coming from another conversation | card's top at 0, no page reload |
| Reader 1000 px above the bottom when the card arrives | card's top at 0 |
| Reader then scrolls up | still where they left it 6 and 8 s later |
| Card declined | the reply is followed to the bottom, 1996 of 1996 px |
| 390 px, iframe on the same origin, four loads with the card pending | card's top at 0 in all four |

**Headless Chrome on mocked APIs:** `approval-card-placement.spec.ts` gained the new-chat case, under a reply taller than the window. It failed 6 of 6 runs on the bundle before `e1fac870e`. On the committed bundle the placement and reach specs passed 18 of 18, on the desktop and phone projects.

**Cards the agent decided in the re-check:** five `mail__send_message` approvals to the operator's own address, `[aura-misura] posizione scheda` and the same subject numbered 2 to 5. All declined, nothing sent.

**What this does not prove.**
- **Why one 390 px load was 220 px off** on `f4cdf0bd5`. It did not happen again; the likely cause, a card placed before the history was drawn, is an inference.
- **One page reload during the re-check.** The cockpit reloads itself when the serving build changes; that this was the reason was not confirmed. A click in the panel does not reload, which was checked.
- **A search hit with a card arriving late.** Tested on mocks only.
- **A real phone, Safari, Firefox or a screen reader,** several cards pending at once, and an MCP form in the thread.
- **The Playwright suite.** It runs in CI after the push.
