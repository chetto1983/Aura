# Changing a page Aura made, by pointing at it

Date: 2026-12-24. Asked by the operator the same day: "la UI non va bene della modifica della pagina", then "guarda come
fa muse.ai", then the address of a page on Claude's design canvas with "guarda".

## The problem

Aura delivers a page, the panel shows it, "Commenta" lets a person point at its parts. What follows is hard to use:

- each point becomes a row in a list under the page, `<h1> "Indicatori…"` over an empty box that says nothing;
- the list takes the page's room, up to 40% of the panel;
- "Invia all'agente (1)" sends nothing: it puts an English technical text (`Pinned comments on kpi.html. Delivered
  file: … Selector: …`) in front of the message being written, for the person to read and send;
- once sent, the same text is the message in the chat, with `<h1>` eaten by the markdown.

## What the others do

**Claude's design canvas** (looked at on 2026-12-24, nothing sent). "Chiedi a Claude" opens a box at the bottom,
"Descrivi una modifica". The part under the mouse gets an outline. A click opens a small box beside that part, ready to
type in, with one round arrow to send. Escape keeps a written note as a mark on the page, and a click on the mark opens
it again; an empty one leaves nothing. The person never sees how the part is addressed. A second tool selects a part and
changes its text, size and colour by hand.

**Muse** (looked at on 2026-12-24). A page fills the window; one button puts the chat beside it, and changes are asked
for there. No way to point at a part was found. Asked the same day, Muse says the same: a change is asked for in the chat,
naming where the part is, its text now and the result wanted, or with a screenshot marked by hand; there is no visual
editor; several changes are best sent together as one list, which it applies as one piece of work and then checks that
nothing else moved.

**Hermes** (`NousResearch/hermes-agent` at `8b57a81693`, `apps/desktop/src/app/chat/right-rail/preview-annotate-card.tsx`
and `src/lib/preview-annotate/`, MIT). The same idea as Claude's: a one-line box beside the marked part, Enter saves the
note as a numbered mark, Escape drops it. The batch goes into the composer as text. Aura's picker is a port of its
`in-page.ts`, which has not changed since.

**LibreChat** (`danny-avila/LibreChat` at `b3701195`). The code of an artifact can be edited; nothing points at a part.

**Open Artifacts** (`openartifactsai/open-artifacts`, v0.35.0 at `19e21de`, Apache-2.0; the operator's pointer the same
day). Run in a container on the development host on 2026-12-24 and used on a small page. A click opens a box beside the
part, headed with the part's own words; "Send to Agent" keeps the thread on the page with "Waiting for the agent".
"Ask Agent" is a side box, "What should change?", for the whole page. The agent reads the part's selector, kind, words
and place over MCP. Its docs also promise slides, docs, sheets and design canvases edited by hand, several people with
roles, OIDC and a remote MCP: read, not tried. Against taking it now: five weeks old and nearly all by one author
(1466 commits), no Italian (English, Chinese, Brazilian Portuguese), its tools do not declare what is destructive, and
a server needs a second address with a name per artifact. The operator chose the same way of working inside Aura, and
Open Artifacts as a study of its own in the roadmap.

**Taken:** the box beside the part and the marks from Claude and Hermes, the box for the whole page and the direct send
from Claude. No new dependency: the picker, the button, the text area and the send path are already in the tree.

## The design

```
 ✕  </>  kpi.html                      ‹ v2 di 2 ›  [✎ Modifica]  ⧉ ⤓
┌──────────────────────────────────────────────────────────────────┐
│  ①┌─────────────────────────┐                                    │
│   │ Indicatori di vendita   │   the part pointed at              │
│   └─────────────────────────┘                                    │
│   ┌──────────────────────────────────┐                           │
│   │ Titolo «Indicatori di vendita»  ✕│                           │
│   │ Cosa cambio qui?              (↑)│                           │
│   └──────────────────────────────────┘                           │
├──────────────────────────────────────────────────────────────────┤
│  Descrivi una modifica, o indica un punto della pagina       (↑) │
└──────────────────────────────────────────────────────────────────┘
```

1. **"Modifica"**, a pencil, takes the place of "Commenta". It is on the newest version, as before. It shows the box under
   the page and lets the person point; pressed again, or with Escape, it ends.
2. **Pointing** at a part opens its box beside it, with the cursor in it. The box names the part in words: "Titolo
   «Indicatori…»", "Pulsante «Salva»", "Grafico", "Una zona". The code name and the selector are never shown.
3. **Another point**, Escape or the same mark again closes the box. With words in it, it stays as a numbered mark, and as a
   one-line row above the page's box; either opens it again. Without words, the mark goes.
4. **Sending** is the arrow or Enter, in either box, and sends everything written: the page's note and every mark's. The
   arrow says how many when they are more than one. It goes to the agent as a message of the conversation; what is being
   written in the chat's composer is not touched. During a run it redirects the run, as a message typed then does.
5. **In the chat** the message reads as what was asked: "Modifiche a kpi.html" and a numbered list, part and note.
6. **On a phone** there is no room beside a part: its box takes the place of the page's box, above the keyboard, and the
   page scrolls when the keyboard would cover the part. After
   sending, the panel closes and the chat shows the message, as before.
7. **When the chat cannot take a message** (Aura waits for an answer there, or Stop stands where Send is), nothing is
   sent and nothing is lost: the panel says so. **When it took them and could not deliver them** (no signal, a run that
   cannot be redirected yet), they come back to the panel as they were, ahead of any written since. The chat's composer
   never gets the text packed for the agent.

What does not change: the text the agent reads (`packPins`, measured three times out of three on 2026-12-18), with one
block more for a note on the whole page; the 20 marks and 2000 characters; notes kept until sent, with their version; a
new version that waits while something is unsent; the frame's sandbox.

## How

- **The picker** (`internal/agui/artifact_picker.js`, in the page) learns two messages. `at {n, rect}`: where the open
  mark is in the frame now, sent when the panel names an `active` mark and at each scroll or resize. `open {n}`: a click on
  a mark. Escape only says `end`; the panel decides whether it closes a box or ends the changes.
- **The box is the cockpit's**, drawn over the frame. The page never sees a note.
- **What the page says stays data.** A page can forge a message to the panel. A rectangle must be four finite numbers and
  is clamped to the frame; a number must be one of the marks. The names and selectors a page gives are capped as
  before, and kept on one line, so that none can read as a note of the person's.
  The person no longer reads the selector before it goes. What contains a forged one: it is at most 180 characters, it
  goes to the agent that wrote the page, and what the agent sends or destroys still asks.
- **Sending** uses the composer's own ways: the thread's append, or the steer while a run is live.
- **The chat's bubble** reads the packed text back (`readPageChanges`). A text it cannot read whole is shown as it is,
  so that no word of a person's is left out. "Modifica"
  on such a message is not offered: its text is not for people.

## What this does not do

- **Writing directly in the page** (changing a title by hand, a colour, a size). The page is built from a source in the
  agent's box, so a change made in the panel would be lost at the next build. It is a project of its own.
- **Pointing at an older version**, or at a file that is not a page.
- **A picture of the part.** The page's frame is of another origin, so the cockpit cannot photograph it.
- **The mark does not follow** a part that moves with no scroll or resize, as before.

## Acceptance

On the lab VM, desktop and the operator's phone:

- pointing at a title opens a box beside it, named in words, with the cursor in it; scrolled, the box follows;
- two marks and a note on the page go with one press; the message in the chat is readable; the text in the composer is
  still there; the agent delivers a new version with the three changes and the panel moves to it;
- an empty box leaves no mark; a written one stays, also after another conversation;
- on the phone the box is above the keyboard, and after sending the chat is in sight;
- with a question waiting in the chat, nothing is lost and the reason is said.
