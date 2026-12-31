# Atlas CMMS: behaviours for the CMMS module (clean-room brief), 2026-12-31

Source: `Grashjs/cmms` `main` at `7c2e44b` (2026-12-28), read only, and the published images
`intelloop/atlas-cmms-{backend,frontend}:latest` (2026-12-27) run in Docker on the development PC, without
a licence key and with invented data. Atlas is AGPL-3.0 and Aura is MIT, so this file describes
behaviour only and reproduces no Atlas code.

It serves the [CMMS module's spec](superpowers/specs/2026-12-07-cmms-module-design.md), which left
Atlas on its licence and caps without running it ("No candidate was run in a container").

Each claim is marked **[run]** (seen on the running stack), **[read]** (from the code) or
**[issue]** (reported upstream, not reproduced here).

## Verdict

- **The choice to build our own stands, now measured.** Without a key Atlas is a trial: no photos, no
  history, no time, no costs, no parent and child machines. Its backend alone holds 1.1-1.3 GiB.
- **The domain model is worth reading, and our spec already has most of it.** Seven behaviours are worth
  adding or deciding on (section 6).
- **The interface is not a model for the technician.** It is a desktop table; on a phone it overflows,
  and its Italian misleads.
- **The image its own compose file installs has a serious fault in preventive maintenance**
  (section 3). Its tag `v1.9.0` does not contain the line that causes it.

## 1. The stack

| | Measured |
|---|---|
| Services | Spring Boot API, React front end, Postgres 16, a MinIO fork, nginx **[run]** |
| Memory at rest | backend 1.1-1.3 GiB, Postgres 130-160 MiB, object store 74 MiB, nginx 16 MiB, front end 13 MiB **[run]** |
| API start | 28 s **[run]** |
| Image sizes on disk | backend 807 MB, front end 216 MB **[run]** |
| Database | 144 tables, migrated with Liquibase; Quartz keeps its jobs in the same database **[run]** |
| Code | 817 Java files, about 61,000 lines of `.tsx` in the web front end, a separate React Native app **[read]** |
| Outside calls | from the browser, Google Fonts only, on the pages opened **[run]**. In the back end, Intercom and Sentry stay off without their keys **[read]**; its traffic was not measured |
| Upstream | about 2,430 of the commits are one person's; 57 open issues **[read]** |

**Request limit.** 100 requests a minute and 1,000 an hour per user, by default **[read]**. A full page load
costs about 8-13 API calls, and a scripted tour of 15 pages just after seeding ended in 429 answers and at
the sign-in page **[run]**. An agent working on a person's account would share that person's limit. The
rest of this study ran with the limit off.

## 2. What the free version refuses **[run]** unless marked

| Refused | Note |
|---|---|
| Attaching a file or a photo | the create form still shows the upload boxes |
| Timer and extra costs | the buttons are shown; the click answers "You need a license to create a labor", in English |
| A machine inside a machine | |
| Recording a stop by hand | a stop is recorded when someone edits the machine's state (6 s down, 6 s recorded); section 4 has the paths that miss it |
| Triggers on a meter | |
| API keys, request portals | "Access denied", with no word about a licence; the code checks one |
| The history of an order | **the answer is an empty list, with no hint that something is withheld** |
| A second workflow | the first is free and ran; the second answers "Please upgrade" |
| Custom roles, vendors and customers, webhooks, workload view | **[read]** |

Caps: 5 paid users, 50 machines, 10 locations, 10 plans, 30 open orders, 100 parts, 10 meters, 10
checklists **[read]**. The 31st open order is refused with a clear message **[run]**.

**A cap can swallow maintenance.** With 30 orders open, a plan that came due opened nothing. The
administrator got no notice, the plan showed the next day as its date, and the error was in the server's
log **[run]**.

## 3. Preventive maintenance

**The model [read].**
- Daily, weekly (on chosen weekdays), monthly or yearly, every N.
- Counted from the calendar, or from the last completion.
- The due date is N days after the order opens. People are told by mail some days before.
- **A plan pauses itself** when its last five orders were never touched. Editing it starts it again.
- "Run now" opens an order at once.

**What ran [run].** Calendar plans opened their orders on time, with the checklist copied.

**The fault in the current image [run].** An order opened by a plan loses its link to the plan. The
code clears a link that a client might forge, and the scheduler's own path goes through the same code.
It entered with `b94158d` (2026-12-16), and `v1.9.0` does not have it **[read]**. Consequences:
- a plan counted from completion opens **one** order. After it was closed, no job for the next one
  existed **[run]**;
- the plan's list of recent orders is empty **[run]**;
- the self-pause can no longer trigger, and planned work counts as reactive in the figures **[read]**.

Two searches of the upstream issues found no report of it.

**Meters.** Each reading above the threshold opens another order, even when one is open; the fields
meant to prevent it are unused **[read]**, **[issue]** #320. A second reading inside the update interval is
refused, so a wrong reading must be edited **[run]**.

## 4. Orders, machines, people

**Orders.**
- Four states: open, in progress, on hold, complete. **There is no "cancelled"**: an order opened by
  mistake is deleted, archived, or closed as if it had been done **[read]**.
- Closing asks for a note (a setting, on by default) **[run]**. A setting can also demand files, tasks, time,
  parts or costs before closing **[read]**.
- An order closes with a checklist item unanswered, by default **[run]**.
- **Reopening erases the closing note and the completion date**, and asks for no reason **[run]**.
- Checklist items are of six kinds: tick, pass / flag / fail, number, text, choice, meter reading **[read]**.
  Each takes a note and photos.
- Orders can be linked (blocks, duplicates, split, related), under licence **[read]**.

**Requests.** An operator with the "requester" role sees one page, their own requests. An approved request
becomes an order, the requester is told, and cannot close it **[run]**.

**Machine state.**
- Seven states, each counting as running or stopped **[read]**.
- Approving a request can mark the machine down, and closing its last open order brings it back **[run]**.
- **The stop is not recorded on that path**, nor for a machine created as down **[run]**. Only editing the
  machine's state records one. The reliability page showed 100% availability with a press down **[run]**.
- Closing the last order sets the machine to operational whatever it was before **[issue]** #390.

**Figures [read].**
- Time between failures is the mean gap between recorded stops, in whole days, and zero with fewer than two.
- Time to repair is the logged labour divided by all orders, so without time tracking it is always zero.
- Figures may be 20 minutes old **[issue]** #318.

**Roles [read].** Five verbs (create, view, view others', edit others', delete others') over 15 areas.
The limited technician saw only the order assigned to them, and was refused on another **[run]**.

**The API.**
- **A partial update of a machine erases what is not sent.** Sending name and state emptied
  manufacturer, model, serial number and location **[run]**.
- An unknown state answers 500, not 400 **[run]**.

**Import and labels.**
- Machines, places, parts, meters, orders and plans import from a table, with no licence **[read]**. Two
  machines were imported through the API **[run]**.
- **Importing a machine whose name exists creates a second one.** "Pressa 2" ended up twice **[run]**.
- The web importer reads numbers and dates as American: `12,5` becomes 125, and 3 February becomes 2 March
  **[issue]** #398. An Italian spreadsheet has both.
- A machine's page draws a QR code of its barcode, one at a time, 120 px **[read]**. We found no sheet of labels.

**Workflows.** "If, and, then" rules on orders, requests, purchases, parts and tasks. Several of the
actions are not written: add a checklist, send a reminder, create a purchase order or a work order. The
web page's code still lists them **[read]**. Disabled rules still run **[issue]** #392.

## 5. The interface

**Worth taking.**
- A record opens in a side panel **with its own address**, so a link or a notice lands on it.
- "New order" from the machine's page, with the machine already filled in.
- The same orders as a list, a calendar, a workload view and a board (the last two under licence).
- Saved views, a column chooser, and an empty page that says what the page is for.
- What a role cannot use is absent from its menu.
- Installation-wide choice of which fields are shown, optional or required **[run]**.

**Worth avoiding [run].**
- **The first table has 17 columns.** The order's number is cut to "WO0…" in all of its rows, and at 1440 px
  the machine's "Delete" button falls off the page.
- **The create form asks 18 things in one long window**, with a photo box that then refuses.
- **On a phone (390 px) the pages are 660-710 px wide.** The list shows number, state and the first letters of
  the title. The project's answer is its own app.
- About 28 of the 49 buttons on the orders page have no text, label or title (a rough count).
- An open panel blurs the list behind it, so the person loses the context.

**The Italian [run].** It is there (about 85 of 1,800 texts are missing) and it is wrong where it matters:

| Meant | Shown |
|---|---|
| Machines (assets) | "Attività" in the menu, "Risorsa" in the order |
| Open (state) | "Aprire" |
| Down | "Giù" |
| Labour | "Fatiche" |
| Meters | "metri" |
| Close (the button that closes an order) | "Vicino" |
| Compliant | "Compiacente" |

Dates are American by default ("12/29/26"). **Notices are broken in Italian:** "LOrdine di Lavoro {0} ti �
stato assegnato". Two faults: an apostrophe the French file escapes and the Italian one does not
leaves `{0}` unfilled, and the accented letter is already lost in the source file.

**The mobile app [read].** Barcode and NFC scan, push, and work without network: up to 25 prepared orders,
with status, comments, time and files sent later, and conflicts shown to the person.

## 6. What this means for our spec

**Confirmed.** `cancelled` as a state; reopening only with a comment; a history nobody has to pay for;
downtime computed from the machine's state history, so no path can skip it; one order per due date by a
unique key; the plan's date advanced in the same transaction as the order.

**To add or decide.** The operator accepted 1-3 on 2026-12-31 and they are in the spec; 4-7 are still open.

1. **Weekdays on a plan.** "Every Monday and Thursday" cannot be written with interval and unit alone.
   *Add.* Yearly is 12 months and is already covered.
2. **Unattended plans.** A daily plan nobody follows opens 30 orders a month. *Add:* do not open the next
   order while the plan's previous one is open, and show the plan as behind. It is simpler than Atlas's
   pause and never stops a plan silently.
3. **Checklist answers.** Ours are ticks. A pressure or "pass / flag / fail" is what an inspection
   produces. *Add* the number and the three-way answer.
4. **Flag to order.** Atlas offers it and never built it. *Add to the skill:* after a flag, the agent
   offers a corrective order.
5. **Machine state and orders.** Our spec does not tie them. *Decide.* Recommended: no automatic change;
   the agent asks "è ripartita?" when the order of a stopped machine closes.
6. **No network at the machine.** Our spec does not mention it. *Decide* with a real customer; until then
   write it as a known limit.
7. **Estimated duration.** One field, and it makes the calendar useful. *Decide* in plan 2.

**Tests this study asks for.**
- `update_*` changes only the fields it is given, for every entity.
- An order opened by the ticker carries its plan, and a completion-based plan opens a **second** order.
- A plan that cannot open its order says so to a person, not only to a log.
- Every notice is checked in Italian with a real title.
- The import reads `12,5` and `03/02/2027` the Italian way, keeps leading zeros, and run twice makes no duplicate.

**For the cockpit (plan 2).**
- On a phone, a list of cards, not a table: title, machine, state, due date.
- A new order needs one sentence; the rest is optional and folded.
- The words are "Macchine", "Aperto", "Ferma", "Contatori", "Chiudi l'ordine".

## 7. What this does not prove

- Licensed features were read, not run. The mobile app was read, not run.
- `v1.9.0` was read for one line only, never run.
- One company, four people, about 30 orders, one evening: nothing about load or long use.
- Memory is a few readings after light use, on a PC with 16 GiB for Docker.
- Mail, sign-on with other accounts, the web import page and the calendar's editing were not tried.
- The partial-update fault was run on machines only.
