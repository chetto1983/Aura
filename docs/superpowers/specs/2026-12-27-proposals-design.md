# Proposals on "Chiedi ad Aura": design (2026-12-27)

Status: drawing approved by the operator on 2026-12-27. A first text, with six kinds of facts read by code, a
switch and a tool of its own, was thrown away the same day ("muse non ha tutte queste cazzate"). This one was
approved the same day ("sì, va bene così"). Consolidation item 13, first part.

## What it is

A new chat opens on four fixed starters that know nothing about the person. In their place Aura says what she
would start from today: at most three proposals, each with what to do, why, and one tap to begin. As Muse.

## How it works

1. **Aura looks three times a day**, about 7:30, 12:30 and 17:30 in the person's zone. It is an ordinary scheduled run with
   the tools she already has: mail, calendar, board, chats, memory. She only reads. She leaves at most three
   proposals, or none. She sees her last ones and what was put aside, so she does not repeat herself.
2. **The page shows them,** each with a title, a reason and a button. A tap opens a new chat and sends those same words,
   and she starts. "Non ora" puts it aside.
3. **With no proposal** the page says so and shows today's four starters as rows.

The page opens on its heading, with no figure of Aura: she is already in the chat's bar, or in the side panel
(operator, 2026-12-27, on the live page: "doppio avatar non si può vedere"). The drawing still had one.

That is all. No notification, no settings page, no switch, no tool the person or the chat can see.

## The few rules

- **A look that nobody would see is not made.** Aura looks if the person opened the page in the last seven days, and
  either opened it since the last look or that look was not made today: the morning is always fresh, midday and
  evening are for who has looked. (Corrected 2026-12-27: "skipped if not opened since the last look" showed
  yesterday's offers for ever to whoever opens once a day.)
- **An offer is shown for a day.** When the last look is more than 24 hours old the page shows the starters.
- **A proposal can carry an hour after which it makes no sense** ("Prepararti per le 15:00"): the page drops it then.
- **A tapped or set-aside proposal leaves the page.** The next look replaces the ones that are left.
- **She proposes in her own voice, as Muse does:** "Posso rispondere a Mario Rossi", then one or two lines with why,
  what the person gets and where she stops ("Ti preparo la bozza, la invii tu").
- **Aura makes up nothing:** each reason comes from something she read in that run. The run's record shows it.
- **A look that fails is silent:** the last proposals stay, or the starters show.

## What protects the person

A stranger's mail could try to write a proposal, and a tap speaks it as the person. So the tap sends only what the
row shows, all of it, and the look leaves nothing else to send:

```
«Posso rispondere a Mario Rossi»
Giovedì ti ha chiesto il prezzo dei ricambi. Ti preparo la bozza, la invii tu.

Prepara la risposta
```

Line breaks, control characters and characters no screen draws are taken out before the row is saved. From there on
what contains it is what contains it in any chat that reads mail: sends, deletes and unsubscribes ask first.
(Corrected 2026-12-27 by the final review: a proposal also carried a sentence to send, which the page never showed.)

## Non-goals

The main chat, the voice inside the chat, the Feed page: each its own design, in that order. "In a new chat" may
change with the first of them.

## Approaches

- **A. Rules in code, no model.** Counted on the lab VM on 2026-12-27 (the operator's account): no open follow-up, no
  board card, no active job, 2 real mail alerts in five days. The page would be empty nearly every day.
- **B. Rules gather facts, a model words them.** Written first: six gatherers, a fingerprint for each, a new
  column, and it still could not say what was left open at the last meeting, which the drawing promises.
- **C. Aura looks herself, with her own tools** (this text). The least code, and the drawing's sentences as drawn.
  It costs a model run per look, so the rule above skips the looks nobody would see.

## Does it earn its place

BASELINE OR DROP, without ceremony. The baseline is what is there today, four fixed starters. For five days of use
the taps and the "Non ora" are counted, and the operator says at the end whether they would keep it. No tap on five
days, or one invented reason, and it goes back to the starters. The cost of a look is written down from the first.

## Acceptance (lab VM, one dated file)

1. A look on the operator's real account leaves proposals whose reasons are all in the run's record.
2. A tap starts the work; a mail ends on the approval card, declined in the test.
3. "Non ora" and a tap survive a reload and hold on another device; the next look does not offer the same again.
4. No second look runs on the same day for a person who has not opened Aura since the last one.
5. Phone and desktop, nothing cut at 320 px. Another person signed in sees none of it.

## Read first

- **Muse** (the operator's phone and browser, 2026-12-24; what it says of itself is data): three looks a day, a look can
  produce nothing, an ignored offer is not repeated unchanged, nothing is done before the tap. Its Idee page, tried in the
  browser on 2026-12-27: titles in the first person, each says what comes out and where it stops; "Facciamolo" starts the
  work in the main chat with a reply that quotes the idea, and the result arrives there. Taken: the voice. Left for the main
  chat's design: where the work goes. Left out: thirty ideas by theme, and the card between the tap and the start.
- **LibreChat** (`7e4744a7`, `ConversationStarters.tsx`): fixed starters; a tap sends at once. Taken: the tap.
- **Hermes** (`2b95d3b9ea`, `cron/suggestions.py`): a short list, and what is dismissed is not offered again. Taken: both.
- **OpenBot** (`7fce7ae`, `docs/proactivity.md`): it only reads, and stops itself when nobody answers. Taken: the skipped look.
- **Ecosystem**, searched 2026-12-27: `theexperiencecompany/gaia` (PolyForm Noncommercial), `RedPlanetHQ/core` and
  `Salesflare/TheMachine` (AGPL-3.0), `CraftOS-dev/CraftBot` and `raspy135/pond` (MIT). Each is a whole assistant; none has
  this as a part that can be taken.

## Left to the builder

How the run hands over its proposals, the one table they sit in, how the run is kept to reading, the instructions'
text. The memory tidy (`internal/cron/handlers/memory_tidy.go`) is the model for a silent run with a fixed goal.
