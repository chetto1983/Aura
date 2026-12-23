# Compact approval and tool cards — design

- **Date:** 2026-12-22
- **Status:** done, 2026-12-23: checked on the lab VM, CI green on `3a0c23c41`
  (`docs/superpowers/verification/2026-12-22-compact-cards.md`); approved by the operator on
  2026-12-22 ("ok"). Two things changed while building: steps count tool calls only, and a call
  stopped half way counts as "senza esito".
- **Plan:** `docs/superpowers/plans/2026-12-22-compact-cards.md`, closed and read from git.
- **Comes from:** `2026-12-21-cockpit-shell-muse-layout-design.md`, "Next: compact cards".
- **Builder check:** done on 2026-12-22 against the code. It added the pause against a double click,
  the rule for calls decided elsewhere, the code name under the title, the target line and the
  outcomes on the closed line.
- **Lands:** after Plan 1 of that spec is pushed, before its Plan 2 (rail and quiet list).

## Why

The operator, 2026-12-22:
- "usa pure anche per le tool card, tutto più compatto", after seeing assistant-ui's elements next
  to our cards: "sono più belle e semplici";
- "quando il modello chiama 3 tool in parallelo che richiedono approvazione, le card si
  sovrappongono in fila e non è semplice capire".

What the thread shows today:
- An approval card spends its first lines on machine words: "Approva mail__send_message
  (rischio=destructive)?", "Questa azione mutante resta BLOCCATA finché non accetti", "argomenti:".
  Then come three radio rows, and a button that stays grey until one is chosen.
- Three parked calls draw three such cards, one under the other.
- A turn's work is one bordered row per tool, with the tool's code name in monospace. Only three or
  more finished tools fold into "N strumenti", and reasoning is always a row of its own.

## Goals

1. An approval reads in one look: what it does, to whom, with which values. One click for the
   ordinary answer.
2. Several approvals are one card, decided one at a time.
3. A turn's work is one line that opens. Closed, it still says when something failed, was refused,
   did not run, ended without a known result, or waits.
4. Tools are named in words.

**Non-goals**
- Approve all, or refuse all.
- Changing what needs an approval, the scopes, or anything on Telegram.
- `ask_user` questions, MCP forms and WhatsApp drafts. Their cards stay as they are.
- The typed displays a tool row opens (web results, tables, code). They stay as they are.
- "Why I ask" on the card. It needs text from the model and stays a later spec.

**It has failed if** a person approves something they have not seen, or no longer notices that a
step failed.

## What was measured

A throwaway copy of the cockpit, `D:\tmp\aura-spike-elements` (`trial-cards.tsx`, pictures in
`shots\cards-dark.png`, `run-dark.png`, `cards-390.png`, `run-390.png`). Fixed data, our real cards
next to the new ones, heights in px:

| Case | Today, desktop | New, desktop | Today, 390 px | New, 390 px |
|---|---|---|---|---|
| Three mails of 3 lines | 1541 | 406 | 1857 | 406 |
| One mail of 24 lines | 971 | 630 | 1077 | 630 |
| A turn's work, finished | 122 | 31 | not measured | 31 |
| A turn's work, running | 147 | 50 | not measured | 50 |

The two "today" figures for a turn's work come from the earlier trial of the same day, with five
tools and a reasoning row.

The new cards were drawn without the code name under the title, which adds one small line each.

**Not measured:** a live run, a keyboard, a screen reader, a touch device. The trial's rows were
31 px tall because it ran with a mouse pointer; on touch they are 44 px, and those heights grow.

## How others do it

**Muse** (its own app, 2026-12-22, looked at and asked directly):
- While it works, the chat shows three dots and nothing else. The current step is one line under its
  face in the side panel. A click on the activity opens the steps in order, each with its result.
  Muse says the steps are in the chat; its interface did not show them there.
- Three approvals at once are three separate cards, by its own account. It could not show one
  without a real action.
- A past approval shows its details as name and value pairs ("Action: Delete a GitHub file").
- Its example of a draft puts recipient and subject on one line and the text below, in a box.

**LibreChat** (`b3701195`, `packages/chat/src/components/approval/Review.tsx`): one tray above the
composer with a card per call, a dot per call and "N of M" selected, and one Continue that sends all
the decisions together.

**Hermes** (`fe8f6d84f0`, `apps/desktop/src/components/assistant-ui/tool/approval.tsx`): a stack that
shows one request at a time with its position and total. Answering moves on to the next. The longer
scopes are in a menu beside the main button.

**Taken**
- From assistant-ui: the plain title and the name and value pairs (`elements-approval-card`), the
  one line for a run (`elements-run-activity`), the row in words (`elements-tool-call`).
- From Hermes: one request at a time, its position, the scopes in a menu.
- From LibreChat: all the requests of the turn visible together.
- From Muse: the steps as a list opened on request.

**Left**
- LibreChat's single Continue. Each decision goes out as it is taken, as today.
- Hermes's stack, which hides the requests still to come.
- Muse's empty chat. Aura keeps one line, because the panel can be closed.

## Approaches

1. **Copy the three assistant-ui elements in and adapt them.** Fastest to draw. They bring a second
   set of surfaces and buttons (27 to 31 px against our 44), no conversation scope, no way to stop
   the run, and `SwapLabel`, which crashes under the React Compiler.
2. **Port their layout onto the cockpit's own components** (recommended). Our buttons, menu, tokens
   and approval logic stay, and only the drawing changes. It is how the question cards were made
   from Tool UI. More drawing by hand, no second style.
3. **Follow Muse: no work in the chat, only in the panel.** The quietest. With the panel closed or
   on a phone, nobody would see what Aura is doing, nor a failed step.

## The approval card

```
┌──────────────────────────────────────────────────────┐
│ ⚠ Invia un messaggio              Annulla esecuzione │
│   mail__send_message                                 │
│ ┌──────────────────────────────────────────────────┐ │
│ │ to        anna@example.com                       │ │
│ │ subject   Offerta quadri                         │ │
│ │ ──────────────────────────────────────────────── │ │
│ │ body                                             │ │
│ │ Buongiorno Anna,                                 │ │
│ │ in allegato l'offerta…                           │ │
│ └──────────────────────────────────────────────────┘ │
│                        Rifiuta   ( Approva una volta │▾)
└──────────────────────────────────────────────────────┘
```

- **Title:** the title the tool's server declares, which the approval already carries. Under it, small
  and muted, the tool's code name (`mail__send_message`): it says which server the title comes from,
  so two servers' "Send a message" are never confused. Without a title, the code name alone.
- **Values:** every value, as the standing rule wants. A short one sits beside its name; one with
  line breaks goes under its name at full width. The thread scrolls, the card never does. Masked
  values stay `••••`. The lines that follow the values today stay under them: what was left out for
  length, and the target the action works on.
  - The server already ends a name at the first `": "` and indents a value's later lines
    (`internal/gateway/approve_args.go`), so the client can split the text without a new field.
- **Answers:**
  - "Approva una volta" is the button, ready at once.
  - The menu beside it holds the other scopes the server offered, in today's words, naming what
    they cover. When the server offers only "once" there is no menu.
  - "Rifiuta" stays beside it.
- **"Annulla esecuzione"** moves to the top corner, away from the answers. It still asks for
  confirmation while the run streams.
- **Gone:** "rischio=destructive", "Questa azione mutante resta BLOCCATA" and
  "Controlla ambito e conseguenze". The red border and the icon keep saying it is a destructive
  action.
- **A shell command** (operator, 2026-12-22, after Task 1's VM check) shows pairs too: directory,
  command, and the environment names, the background run and the timeout when the call sets them.
  - Heading: "Comando nella shell", with `shell_exec` under it.
  - Under the values: the sha256 and the text on what the approval covers.
- **Other approvals** (a plugin, a scheduled task's consent) take the same frame
  and keep their present text inside. Their answers follow what the server offers:
  - scopes: the button and its menu;
  - other options: the option rows and the grey button, as today;
  - no options: the free reply, as today.

**This changes one habit:** today an approval takes two clicks, a scope and then Approva. Now "once"
takes one, and the longer scopes still take two.

## Several approvals at once

```
⚠ 3 richieste da approvare   1 di 3        Annulla esecuzione
✕ Invia un messaggio  anna@example.com          Rifiutata  ▾
◷ Invia un messaggio  bruno@example.com                    ▴
    [ values ]
                          Rifiuta   ( Approva una volta │▾)
◷ Invia un messaggio  carla@example.com                    ▾
```

- Two or more pending approvals in the conversation share one card. That means every pause of kind
  `approval`, whatever raised it. `ask_user` questions keep a card of their own.
- They are listed in the order Aura made the calls, which the thread already knows. The server's own
  order is arbitrary for calls made together.
- A single approval has no list.
- One is open at a time. Clicking a line opens that one and brings its top into view; the first
  waiting one is open at the start.
- **Deciding one** marks its line and opens the next one waiting.
  - The next opens only after the server has answered, and a line takes no answer for its first
    600 ms, whether it opened by itself or by hand. A double click then cannot approve a call nobody
    has seen. *Widened to lines opened by hand on 2026-12-23:* opening one closes the line above, its
    Approve lands under the pointer, and a double click on a closed line approved the call in 18 of
    30 runs (Chrome, mocks).
  - The keyboard focus goes to the next line, never to its Approve button.
  - The next line is brought into view, as a new card is today.
- A decided line stays, with its outcome, until the last one is decided. Opening it shows its values
  without answers.
- After the last decision the card goes and the run resumes, as today.
- A call decided elsewhere (Telegram, another tab) or expired leaves the server's list with no
  outcome. Its line stays and says "Non più in attesa". If it was the open one, no other line opens
  by itself: an Approve button never changes call under the pointer.
- "Per questa conversazione" or "Sempre" covers later calls. The others already in the card still
  ask, each on its own values.
- "Annulla esecuzione" stops the run and closes all of them, as it does today, so there is one for
  the whole card.
- After a reload the card holds only what is still waiting.
- If a decision fails, its line says why and stays open.

## A turn's work in one line

```
› Sto lavorando · 14 s                        while it works
  Lettura di una pagina: example.com/catalogo
› Mi sono fermata · aspetto te                an approval waits
› Ho lavorato 20 s · 6 passi                  finished
› Ho lavorato 20 s · 6 passi · 1 non riuscito a step failed
› Ho lavorato 20 s · 6 passi · 1 rifiutato    the person refused one
```

Opened:

```
⌄ Ho lavorato 20 s · 4 passi · 1 non riuscito · 1 rifiutato
│ ✓ Ragionamento                                            2 s
│ ✓ Ricerca sul web   listino quadri 2027    2 risultati · 1,8 s
│ ✕ Lettura di una pagina  example.com/listino…     Non riuscito
│ – Invia un messaggio  anna@example.com               Rifiutato
```

- **What it gathers:** consecutive reasoning and tool calls, running ones included. The answer's
  text ends a line and later work starts another. What is drawn in the thread today stays there and
  also ends a line: a delivered file, an image being made, the workers' report, a system notice.
- **One step alone** draws its own row, with no line above it.
- **Closed by default.** If the person opens it while Aura works, it stays open as steps arrive.
- **Every outcome that is not a success shows on the closed line,** with its count:
  - failed, in red;
  - interrupted, in amber, as "1 senza esito": the call may have run, and nobody recorded how it
    ended, so a mail may have gone out;
  - refused and not run, in grey: decisions, not faults.
- **Each row** opens what it opens today: the typed display, or request and result. An open
  reasoning row shows its text.
- **History has no tool times.** After a reload the line says "6 passi", without a duration.
- Rows are 44 px tall on touch and 32 px with a mouse.
- A form's receipt stays under the line, visible while it is closed.

## Tools in words

- **Built-in tools:** a name in the cockpit's two languages, one per tool ("Ricerca sul web",
  "Lettura di una pagina", "Comando"). The same words serve while it runs and after.
- **MCP tools:** the title their server declares, in the server's language. The route that lists
  the tools (`GET /api/approvals/policies/tools`) gains a `title` field from the tool's spec.
  Aura keeps no table per server.
- **No title,** or a tool no longer there: its name as it is today.
- The code name stays in the opened row, for whoever needs it.

## Left to the builder

- The exact length of the pause before a line that has just opened takes an answer.
- Component names and how the present files are split, under 600 lines each.
- Whether `ToolGroup` and `ToolActivityCard` become the new line and row or are replaced. Nothing
  unused stays.
- The exact Italian and English names of the built-in tools, reviewed on the VM.

## Checks

- **Units:** the split of values (a value with `": "` inside, an empty value, a value whose lines
  start with spaces, a masked one, `(none)`, values left out for length, a target); which steps a
  line gathers; the closed line for each outcome; a double click deciding one call only, with a
  server that answers at once; a call that disappears while its line is open; calls listed in the
  order they were made.
- **Playwright on mocks,** desktop and 390 px: three approvals decided one by one with a mail longer
  than the window, the next one brought into view; the line's opened state kept while steps arrive.
  The calm-prism pictures change by design and are redone once.
- **On the lab VM,** after each task, with cards the agent declines and lists:
  1. one 24-line mail to the operator's own address;
  2. three parallel mails to the same address, refused one by one, one of them from Telegram;
  3. a turn with a search, a page that fails and a command, live and after a reload.

## Tasks

Three, each ending in something seen on the VM:
1. The approval card.
2. Several approvals in one card.
3. The line for a turn's work, with the tools in words.
