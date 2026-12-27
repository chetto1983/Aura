# Memoria, Strumenti and one size of icon — design

Date: 2026-12-24. Status: approved by the operator on 2026-12-24, drawing and text ("sì, il progetto va bene").
Builder check done (sonnet, 2026-12-24): six questions and nine wrong points, all settled below, marked "builder check" where a
choice was made.

## Why

On 2026-12-24 the operator asked for a round of every page, "sistema tutti i difetti", with three directions: the icons
of the settings are the model for the whole cockpit; Governance gets the check the settings got; "io farei la memoria
come muse.ai", then "la mappa toglila". Seen the same morning on their phone (360 px) and on a desktop:

- **Grafo** shows memory as a map nobody can read: names too small inside the nodes, internal types in English
  (`MemoryBatchReceipt`), "doppio clic" on a phone. It corrects nothing and forgets nothing.
- **Governance** has the faults the settings had: a strip that scrolls sideways and hides two of five sections;
  `trusted_recipe`, `recipe:mail`, "2 · nascosto"; seven raw fields before the one switch; a server that is only waking
  up reads "Errore — dial failed"; a failure of 13 December shown with no date, as if it were today's.
- **Icons** are one family already (lucide). In lists and menus they are 14-16 px against 24 in the settings.
- **Small faults** on the other pages, listed below.

## Goals

1. **Memoria**: a page anyone can read. What Aura remembers, as sentences, each with its date and, where known, its
   origin; search; correct; forget.
2. **Strumenti**: Governance's five boards as one list and a page per topic, in the rows of the settings, in plain words.
3. **One size and one drawing** for each icon in menus and lists.
4. **The small faults** gone.
5. **Nothing that works today is lost**, apart from the map.

## Non-goals

- Editing memory as one free text, as Muse does: here each sentence is a record with its own history.
- Importing memory from another assistant (roadmap, "Next" 6). Memoria gives it a place later.
- Opening Strumenti to members, or the scheduled task's card in the panel (roadmap, "Next" 4).
- The desktop rail and the visual pass of the shell's spec. Gofer's own pages.

## The drawing

`.superpowers/sdd/2026-12-24-cockpit-pages/mock/` (not in git), values invented. Where the code cannot support it, this
text wins:

| The drawing | What ships, and why |
|---|---|
| "da una mail", "da un documento" | Only the origins Aura records: from the chat, corrected by you, from another app. Otherwise the date alone |
| "ha unito 2 ricordi doppi" under the tidy | The date of the last run and whether it went well: nothing else is recorded |
| Icons at 22 px, stroke 1.75 | 24 px, stroke 2: what the settings really have, and what the operator said is right |
| "Leggere mail, calendario e contatti" | The tools' own titles, as the server declares them and in its language. A sentence written by hand for each server would be per-server code |
| A skill has a switch and "Archivia" | One control, the switch: off is today's archive |
| "Mail spostata in Fatture" in Registro | The tool's title, the connector, the person and the time: the log holds no more |

## Prior art

- **Muse** (live, 2026-12-24). Memory is a page of plain text: sentences with a date and an origin, edited in place; no
  map. Connectors are rows with an icon, a name and one word to press; inside, what it may read, write and do in the
  background, each allow or ask. Taken: both shapes. Left: the single free text.
- **LibreChat** (`b3701195f68d`). `SidePanel/Memories/`: a filtered list, edit, delete after a question; no origin, no undo.
  `SidePanel/MCPBuilder/`: icon, title, description, a coloured dot whose name is only in a tooltip. Taken: one action
  per state. Changed: the state is written beside the dot.
- **Hermes** (`8b57a8169356`). Memory is a star map on the desktop app, with no text search: the shape removed here. Its
  edits refuse a stale entry (`agent/learning_mutations.py`), and its cron tool offers an inline undo (`cron-undo.tsx`).
  Taken: both ideas.

## Approaches

- **Memory: rows over the existing facts** (chosen); one editable document (loses the history, and two writers would
  overwrite each other); the map with readable labels (still nothing to correct, and the operator removed it).
- **Governance: a second area with the settings' machinery** (chosen); its five topics moved into Impostazioni, as Muse
  does (18 rows in one list, on a phone too many); today's boards with better words (keeps the strip and the empty pane).

## Memoria

**Who:** every signed-in person, their own memory only. It takes the map's place in the menu.

**On the page.** One sentence of introduction; search; groups by who or what the facts are about; in each, sentences
with date and origin; then "Riordino della memoria". A tap on a sentence opens it: the version before it, if any, then
"Correggi" and "Dimentica".

- **Groups.** The person first, as "Tu", when a subject is their identity id, the configured operator name, or the name
  in their profile (compared without case). No stored mark says who the person is, so when none matches there is no "Tu"
  and the name stays as written. The others follow, most facts first.
- **What is a memory.** Every file Aura writes also leaves a fact with a `/workspace/…` path as its subject ("Durable
  artifact …"). It is a log of files, not a memory: the page leaves out facts whose only source is a
  `durable_artifact` capture (builder check).
- **Origin,** the first that fits among a fact's sources: a run id of the cockpit → "corretto da te"; a conversation →
  "dalla chat"; `mcp-client:` or `mcp-subject:` → "da un'altra app"; else nothing. Today only `memory_upsert_fact`
  records the conversation, so `memory_batch`, which the model may use as well, gains the same capture.
- **How many.** All facts valid now, newest first, up to 1,000 in one answer. Above that the page says that it shows the
  latest 1,000 and that search finds the rest. Search is one rule in both places: the words, in any case, inside the
  sentence or the name. Not `SearchFacts`, which ranks, has a score floor and stops at 100.
- **Its history.** Nothing links a closed fact to the one that took its place, and subject and predicate are not a link:
  "likes" has many valid objects, and a correction may change the predicate. So the statement that closes a fact by key
  also stores `replaced_by`, the new fact's key, and repoints the facts the closed one had itself replaced. The version
  before on the page, and "Dimentica", both read it. Facts closed before this have no link: they show no version before,
  and stay in the database closed, as today (builder check).
- **Correct.** The person rewrites the sentence. The old one is closed with today's date, the new one takes its place.
  - A fact is also a triple (subject, predicate, object). A changed sentence over the old triple would leave Aura linking
    the wrong thing. So the server asks the model once, with a fixed structure, for the object of the new sentence;
    subject and predicate stay. The write passes the validation every fact passes.
  - Close and create go in **one transaction** (`internal/arcadedb/transaction.go`). `UpsertFact` closes first and
    creates after, so a failure between the two would leave neither.
  - No answer, or an invalid one: nothing is written, the text stays in the field, the page says so. An unchanged
    sentence writes nothing.
  - The fact was changed meanwhile (its key is no longer valid): refused, and the page shows the present one.
- **Forget.** The sentence leaves the page at once, with "Annulla" for five seconds; then the deletion is sent. Leaving
  the page sends it. An app closed by force may lose it: the sentence is then still there, and visible.
  - It deletes that fact and those it replaced, by their link, in one transaction. Entities left with no fact go, as
    today.
  - **It forgets the memory, not the conversation.** The chat where it was said stays, and Aura can find it there. The
    page says so beside "Dimentica": "La conversazione in cui ne avete parlato resta." Deleting the chat is a separate
    act that exists already.
  - No approval: memory is not destructive (operator, 2026-12-11). The undo costs nothing and prevents a slip.
- **Riordino della memoria** comes from Pianificazione: the switch, the next time, the date of
  the last run and whether it went well (`MemoryTidyStatus` gains the date).
- **States.** Empty: "Aura non ricorda ancora niente" and how it learns. Memory unavailable: said plainly, with "Riprova".
  Embedding service down: writes still work, as today (the vector follows with the backfill).

**On the server** (`internal/agui`, over the identity's own database through `TenantClients`, which carries the
embedder; the graph's client does not):

| Route | Does |
|---|---|
| `GET /api/memory/facts?q=` | The list, or the search. Each: key, statement, subject, date, origin, the previous statement and its end |
| `POST /api/memory/facts/{key}/correct` | `{statement}` → the new fact |
| `DELETE /api/memory/facts/{key}` | Forgets it with its closed versions |

They need sign-in and nothing more, as the graph's routes did. `internal/arcadedb` gains three functions: list the
valid facts, newest first, with words to look for and a cap; correct one by key; forget one by key. An identity with
no database yet gets an empty list, and none is created.

**The map goes whole:** `web/src/graph`, its routes, handlers and contract, `studio_graph.go`, the `cytoscape`
packages, its strings, styles, chunk rules, tests and e2e specs. `stale-chunk.spec.ts` picks another lazy page. Chat's
memory cards stay.

## Strumenti

**Who:** administrators, as today. Its place in the menu and its id (`governance`) stay; the name changes everywhere a
person or Aura reads it, the texts of her tools and the docs included ("Governance → …").

**The shape.** On a phone a list of five rows, then a page, with its name in the bar and an arrow; on a desktop the
list on the left. The settings' page registry, history entry, bar and unsaved question become shared by the two areas
instead of being copied. `SectionRail`, left with no user, goes.

| Page | Holds |
|---|---|
| **Connettori** | Search; "Attivi" and "Da aggiungere"; a row each: icon, name, state in words. A server page: what it is; "Aura può usarlo"; the person's account (today's authorization panel, WhatsApp's code included); "Aura lo fa da sola" and "Aura ti chiede prima"; "Dettagli tecnici", closed: the seven raw fields, keys and headers, the last error, "Togli" |
| **Competenze** | Search; the active ones, then those put aside; a row: name and up to two lines of description. A skill's page: the switch, its text, edit, delete. New and install behind "Aggiungi"; the skills' history in "Dettagli tecnici" |
| **Pacchetti** | The installed ones first, with what they contain; "Aggiungi" opens today's review and install. Commit and digest in "Dettagli tecnici" |
| **Attività programmate** | "In programma" and "In pausa", with the next time in words. A task's page: the switch, what it does and when (today's edit form), "Esegui adesso", the last runs with their reason when they failed, delete |
| **Registro** | What Aura did, newest first, by day; whose: the signed-in person at first, one person, or everyone. "Mostra altro" only when there is more |

**A connector's name, sentence and icon.** Aura's catalogue already has an entry for each bundled connector, with
one technical line. The entry gains a name and a plain sentence in both languages, written anew, and an icon's name. Any
other server is shown with the title it declared when its session opened (kept from then on; some declare none), else
with its registered name, and a plug. The catalogue holds words, never
behaviour, so the rule against per-server code stands.

**A connector's state,** decided by the server and sent as one value:

| State | Italian | When |
|---|---|---|
| `ready` | Pronto | It answered |
| `connected` | Collegato | It answered and the person's account is linked |
| `sign_in` | Da collegare | It needs the person's account |
| `asleep` | Si avvia quando serve | It lives in the person's box, or in the browser's, and that box is not running |
| `starting` | Si sta avviando | The box is starting, or was still starting at the deadline |
| `off` | Spento | Disabled |
| `error` | Non risponde | Anything else; the reason in "Dettagli tecnici" |

**Looking at the page starts no box.** Today the probe does. The sandbox backend gains a read-only question about a
box's state, asked before the probe. A server that is broken in a stopped box therefore reads "Si avvia quando serve"
until it is used.

**What it does alone and what it asks.** A new read route lists one server's tools with the title they declare and
Aura's own answer for the signed-in person: runs, asks, forbidden. The gateway answers, with the classifier and the
rules a call meets, for a person who is present. Some tools ask only for some arguments (a draft runs, a send asks):
they are listed under "Aura ti chiede prima", because the page gives the most careful answer (builder check). What
asks is in view; what runs alone is a number that opens (mail has 70 tools). A server that is asleep shows its last
known list, or says that the list comes when it starts.

**The person chooses, per tool** (operator, 2026-12-27, on the live page; Muse does the same per action). Each row has
"Chiede prima", "Fa da sola" or "Mai", for the signed-in person alone. The first and the last are the rules of "Permessi
di Aura"; "Fa da sola" clears the rule and, where the tool would still ask, records the "always" of an approval card.
What asks is folded too, with its number: 19 open rows hid the rest of the page.

**Faults fixed on the way:** errors of archive, delete, pause, resume and run are shown, today they are silent; the last
error of a run is shown; the log's `share` and `capability` events get a name; everyone's log in one request.

## Icons

- In menus, lists and headings: `size-6` with lucide's own stroke, as in the settings (`components/ui/item.tsx`). Inside
  buttons and text: `size-4`.
- One constant in `components/ui`, used by rows, drawer, sheets and rails; no size written by hand in those places.
- One drawing per idea: `RefreshCw` reloads (not `RotateCw`), the triangle warns (not the circle), `Link` links (not
  `Link2`), `Settings` (not `Settings2`). `RotateCcw` means "restore" and stays.
- Bacheca's icons are SVAR's and stay.

## The small faults

| Page | Fault | Fix |
|---|---|---|
| Studio, phone | The price covers the choice of the model | The choice takes its own row; the price in the reader's format |
| Bacheca | Greys that are not Aura's; filters cut on a phone; "fatto" in lower case | Aura's tokens over SVAR's variables; filters wrap; the default column's name |
| CRM, phone | "Trattative" cut; the licence line always in view | The tabs become the bar's choice; the line at the end of the page |
| Documenti | "Trascina qui" on a phone; two main headings; 2026-12-22 | "Carica" alone where nothing can be dragged; one heading; dates in words |
| Everywhere | The update notice opens by itself over the page at every new version, and says "in attesa da 5 ore" of one built ten minutes before | By itself at most once a day, never over a page in use; the dot in the menu stays. It says how long this version has waited |
| Chat, desktop | Titles cut at 15 letters; "per avviare questa esecuzione"; a WhatsApp send in English with a raw address | The title takes the row, its button on hover and focus; plain words; the panel's words in the reader's language |

The round was finished on 2026-12-24 (lab-6d66c836f, a desktop of 1568 px, light theme and English): no contrast fault,
and no Italian word left in Aura's own English text. It added these, for the same plan:

| Page | Fault | Fix |
|---|---|---|
| Chat, wide screen | The answer keeps the left edge and the person's message the far right, over 400 px away | One centred column for both, and for the message box |
| Chat, desktop | The open conversation has no title above its messages and no mark in the list | Its title in the bar, the row marked |
| Conversations | "Senza titolo" four times in a day: a voice mode where nothing was said, runs that stopped | One with no message is not listed; one with a message takes its first words until it has a title |
| Bacheca and CRM, empty | Grey columns, eleven rows of zeros, "Nessuna attività" and no way on | One sentence and the button that starts: a card, a deal, a contact, an import |
| Documenti | "Organizzazione" in the list is "Liste e regole" on its page, with a second way back; the file manager in SVAR's cyan | One name, one way back; Aura's tokens over SVAR's, as on the Bacheca |

Posta is Gofer's: its own "Esci", its name in the corner, two tabs cut, and Italian while the cockpit is in English go to
the fork, each checked there first. Not taken: the two rows of controls over the documents' table, which ask for a
design of their own. The library's six seconds of "Loading" are measured before anything is changed.

## Constraints

- Migrations: none expected. New dependencies: none; three packages go.
- Rows at least 56 px, targets 44 px, fields 16 px, nothing cut at 320 px; Italian and English; both themes.
- Files stay under 600 lines. `governanceApi.ts` (555) is split when touched.
- The model call of "Correggi" uses the identity's own route and is counted in its spend.

## Plans

One spec, four small plans, each checked live and pushed before the next. Plan 3 comes first, after
settings-redesign-2a and before 2b (operator, 2026-12-24: Governance now); then 2b, 4, 2 and 1:

1. **Small faults and icons.** Web only.
2. **Memoria,** and the map removed.
3. **Strumenti, the shell and Connettori:** the shared area, the state, the tools' route.
4. **Strumenti, the other four pages.**

## To measure first

- Facts of a real identity: how many, how large the answer, how long (plan 2). The cap follows the measurement.
- The object the model gives for 20 corrected sentences, Italian and English. Under 18 right, "Correggi" changes: the
  page hands the sentence to Aura in chat instead (plan 2).
- Which bundled servers declare titles for themselves and their tools (plan 3). A missing title is fixed in the server.
- How long a cold box takes to answer, against today's 15 s deadline (plan 3).

## Acceptance, on the operator's phone and a desktop

- Memoria: a sentence written in chat appears with today's date and "dalla chat"; corrected on the page, Aura answers with
  the new one in a new chat; forgotten, the fact and those it replaced are gone from the database, and with that chat
  deleted she no longer knows it; undone, it is still there with the same key. A member sees only their own.
- Strumenti: every control of the inventory (the fact finder's report, copied into plans 3 and 4) found and working; with
  the box stopped the page shows "Si avvia quando serve" and the box stays stopped; no raw name outside "Dettagli
  tecnici".
- Two taps from the menu's "Altro" to any of the five pages; no sideways scroll.

## Not proven here

The drawing was seen on one phone and one desktop with invented values. That a cold box exceeds the probe's deadline was
read in the code and seen once, not measured. No member has seen any of it.
