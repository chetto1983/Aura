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
   - "Messaggio a 393248682022@s.whatsapp.net".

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
