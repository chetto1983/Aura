# Web sources the way OpenBot shows them: live check (2026-12-22)

Plan: [2026-12-22-sources-like-openbot.md](../plans/2026-12-22-sources-like-openbot.md).

## Task 1: a citation in the answer opens its page

Lab VM, the operator's own Chrome, `aura:lab-c631a536e`: `21dd16db7` plus `eb0138bee` alone, built from a
clone so that the unfinished mail sweep (`265ba80ee`, migration 0191) stayed off the VM. The database stayed
on migration 0190.

| Check | Result |
|---|---|
| A chat from before the change (9 distinct sources cited), opened from its history | every `[n]` is a button; `[1]` and `[10]`, `[8]`, `[7]`, `[13]`, `[12]` name the article their line describes |
| Mouse over a number | the card opens, focus stays where it was, leaving closes it |
| Click on a number | the card stays when the mouse leaves; a click outside closes it |
| Enter on a focused number | focus is on the title link, which has the page's address and opens a new tab |
| Escape | the card closes and focus is back on the number |
| New chat, first question (train strikes) | four citations, all to source 2, the page Aura had read |
| Second question in the same chat (Reuters, a site that refuses Aura; the failed read is the last web call) | `[1]` is the Reuters article, with "Aura non è riuscita ad aprire questa pagina" |
| The same chat reloaded | the first answer still cites its own source 2, the second its own source 1, with the same sentence |
| A 390 px frame of that chat | the card is inside the screen (99 to 378 px); the page does not scroll sideways |

Automated, before the deploy: 1889 vitest tests in `src/chat`, `src/i18n` and `src/__tests__`; the display,
replay and resume tests of `internal/agent`, `internal/agent/display` and `internal/agui` with `-race`; lint,
typecheck, dead code, format, and the pre-commit hook.

No approval card was raised. Cost of the two questions: $0.28.

## What this does not prove

- That a run resumed after an approval keeps its numbers on the real stack: only the Go test
  `TestAResumedRunContinuesTheTurnsSources` shows it.
- That the model cites the right source, or cites at all: both questions asked for the numbers. On the VM, 4
  of 7 answers that used the web in the last 60 days carried any.
- Touch on a real phone, and Safari or Firefox. `web/e2e/displays.spec.ts` has the keyboard case and has not
  run yet: CI runs it after the push.
- The behaviour together with the mail sweep, which was not in this build.

The committed bundle changed in most chunks: `node_modules` was older than the lockfile when the last ones
were built, and `npm ci` came first this time.

## Task 2: results in the step, and no window

Same VM and Chrome, `aura:lab-1b7422a0c`: `21dd16db7` plus `eb0138bee` and `0ec39be7b`, still without the mail
sweep, database on 0190.

| Check | Result |
|---|---|
| The search step of the train-strike question | five of eight results: whole title, site, day ("18 dic 2026"), excerpt, number, thumbnail |
| "Mostra altri 3" | all eight, and the button reads "Mostra meno"; pressing it again leaves five |
| Links | every title opens an `http(s)` address in a new tab |
| The chat with seven searches that showed "Fonti (73)" | no "Fonti" button; its 12 numbers in the answer are buttons |
| Keyboard | Enter opens the step, Tab goes through the five titles to "Mostra altri", Enter shows the rest and keeps focus on the button |
| A 390 px frame | titles wrap, nothing leaves the list, the page does not scroll sideways |
| A node in the graph | the inspector works and offers no "Apri fonte" |

Automated: 2175 vitest tests (one timed out with every suite running at once and passed alone), the display
and replay tests of the three Go packages with `-race`, the mutation configuration's own tests, lint,
typecheck, dead code, format, and the pre-commit hook.

### What this does not prove

- "Apri fonte" on a real node. The graph on the VM has no node of the types it looks for (`Document`,
  `Source`, `Chunk`): documents there are `IndexedDocument` and `Passage`. The window never opened from that
  graph either. Only the unit tests show the link.
- The Playwright cases for the list and the missing button: CI runs them after the push.

## After the review: the same numbers in every run

Commit `723276fed`, same VM and Chrome, `aura:lab-30ef048fb`, database on 0191. The account has memories: all
nine runs whose memory block was logged carried 635 bytes of them. Each number was opened by clicking it and
reading the link of its card.

| Case | Result |
|---|---|
| Search, a question card, the answer, another search | the answer cites 2, 13 and 18: the second search went on from 11. The three pages are the cited ones, live and after a reload |
| A message sent while Aura searched, then a background worker whose report resumed the turn | the last answer cites 9, 11, 24 and 39, one for each of the four searches made before; same pages live and after a reload |
| "Rigenera" on an answer with two searches | 1, 11 and 13 open the same pages in the new answer |
| Three answers to one question, each with its own search (Massiola, Torresina, Cissone) | after a reload the lists read start each at 1 with their own ten pages; the answer about Cissone opens the page about Cissone |

- The three answers were made with the call the button makes, at the turn before the search. The button itself
  forks after the searches, so its answers rarely search again.
- The card answered was the test's own question ("MariaDB"). No approval card was raised. Cost: about $0.45.
- During a regeneration the page reloaded once by itself and showed the conversation as it was. It did not happen
  again. The cockpit reloads when the updater reports a new build, and the build had just changed: likely the
  cause, not proven.

### What this does not prove

- A resume after an approved action: the runner's test covers it, the live check used a question card.
- A long page read after a failed read, and a very long address in the list: only the unit tests and the style
  rule.
- A turn so long that it is summarized, with a message sent during it and then a resume: the list is read back
  from the conversation the model gets, so the numbers can start again from 1 there.
- Results over 8,000 bytes are still shown raw and not numbered.
