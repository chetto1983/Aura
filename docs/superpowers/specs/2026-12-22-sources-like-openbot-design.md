# Web sources in the chat, the way OpenBot shows them: design (2026-12-22)

Status: approved by the operator on 2026-12-22, then corrected the same day while the plan was being
written (see "Correction"). "La ui delle fonti è da rifare", then, asked where the sources
should go, "come openbot" (operator, 2026-12-22).

## Intent

The person who reads an answer from the web can see which page a claim comes from and open it, without
a window that lists everything Aura's searches returned.

## What is wrong today

Seen on the lab VM on 2026-12-22, on an answer built from seven searches:

- "Fonti (73)" opens a full-height window with a 73-row table, nine rows a page, titles cut, half the
  window empty.
- Every row says "Consultata". Aura had opened none of those pages. The label can say nothing else for a
  web source: no server code ever marks one as cited (`internal/agent/display/web.go` passes `false`).
- A `[5]` in the answer is plain text: it opens nothing. Only the numbers inside a search step or a page
  read are buttons, and they open the window on a Metadata tab, not the page.
- A page Aura read that has its own `[1]` footnotes shows them as Aura's source 1, a different page.
- A page Aura could not open carries the reason (`unread`), and no component shows it.

## Correction (2026-12-22)

The approved text said the answer's `[n]` already showed a preview card "as today". It does not:
`rehypeCitations` is applied only to a page read (`DocumentDisplay`), never to the answer. What the
operator approved does not change; the work does, because the numbers must first be right:

- **Numbers after a reload.** Live, sources are numbered from 1 at each question. On a reload the server
  numbers them across the whole chat (`rederiveDisplaysWithFacts`), so the second answer's `[1]` would
  open the first answer's page.
- **Numbers after an approval.** A run resumed after a card starts its numbering again at 1, with the
  turn's earlier sources forgotten.
- **Pages that could not be opened.** The failure is recorded, but it leaves the server only if another
  web call follows it.

How often it matters, on the lab VM, counts only: of 7 answers that used the web in the last 60 days, 4
carry `[n]`. It does not say how often the numbers were the right ones.

## Prior art

- **OpenBot** (`CopilotKit/OpenBot` `10f50bb`). No sources window and no sources button. A search step in
  the conversation opens to the pages it found (`research-results.tsx`): title as a link, site and date
  under it, a few lines of the page, five results and then "Show N more". A page read opens the same way.
  A page that failed is never drawn as a source. The conversation's file list also has "Sites read",
  grouped by site.
- **Muse** (muse.ai, 2026-12-22). In its Feed the words that make the claim are the link. A chat answer
  full of web figures had no source at all. It could not be asked: its account was at its usage limit.
- **assistant-ui `elements-sources`.** A pill that unfolds cards under the answer. Not used: it is an
  answer-level list, which OpenBot does not have.

LibreChat and Hermes were not read for this: the operator named the reference.

## Approaches

1. **OpenBot's way (chosen).** Results live in their step; the citation opens the page; the window goes.
   Aura already draws results in the step, so this is mostly removal.
2. **A list under each answer,** cited pages first. Closer to ChatGPT. It adds a second place for the same
   pages.
3. **The same list in the right panel.** Visible while reading, but it covers the Aura panel and is a
   window again on a phone.

## Design

An opened `web_search` step:

```
● Ha cercato sul web   sciopero treni Italia                    ⌃
  Italo fermo 23 ore, dalle 3 del 16 alle 2 del 17           ↗  [1]
  businessonline.it · 16 dic 2026
  Stop di 23 ore del personale Italo: treni garantiti e…
  ─────────────────────────────────────────────────────────────
  … four more …
  Mostra altri 10
```

- **Result list** (`WebResultDisplay`). One flat list with dividers in place of bordered cards. Per
  result: the whole title, wrapping, as a link to the page in a new tab; site and date ("16 dic 2026", in
  the cockpit's language); at most four lines of excerpt; the citation number. Five results, then
  "Mostra altri N" / "Mostra meno" instead of pages. The thumbnail stays when there is one. The relevance
  meter goes: nothing sends a score since 4get.
- **Citation `[n]` in the answer.** The number becomes a button. Hover, a tap or Enter shows a preview card
  whose title is the link to the page, so a tap on a phone shows the preview first. A number inside code
  stays text, and so does one that matches no source. Inside a page Aura read, `[n]` is the page's own
  text and is never a button. The "Citata / Consultata" badge goes. When Aura tried to open the page and could not,
  the card says "Aura non è riuscita ad aprire questa pagina".
- **A source with no address** (a document passage) keeps the preview, with no link.
- **Removed.** The "Fonti (N)" button, the window with its Table, Metadata and Configuration tabs, its
  provider and data helpers, and the `cited` and `score` fields on both sides.
- **Graph.** "Apri fonte" on a node uses the same window. With an address it becomes a plain link to the
  page. Without one it is not shown: the window only repeated the node's name.

## Non-goals

- "Siti letti" in a side list. OpenBot has it; here the opened pages are already steps in the
  conversation. It can follow on its own.
- Changing how the model writes citations, the labels of the other steps, or Telegram.

## Acceptance

On the lab VM, in the operator's Chrome:

- the train-strike question: the search step opens to five results with title, site and date, and "Mostra
  altri" shows the rest;
- a `[n]` in the answer shows its card, and the card's title opens the right page;
- a page that refuses Aura shows the sentence above on its citation;
- no "Fonti" button is left; keyboard and a 390 px width work.

## Left to the plan

Which existing "show more" component to reuse, the date helper, and the order with the other sessions
that hold `web/src` and `internal/webui/dist`. This takes over Task 2, Step 5 of the 4get plan (the
relevance meter).
