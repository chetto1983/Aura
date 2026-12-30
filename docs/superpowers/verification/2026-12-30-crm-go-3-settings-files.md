# The CRM in Go, part 3: the runs on the lab VM

- **Plan:** crm-go-3-settings-files, closed on 2026-12-30 and read from git. **Spec:** `docs/superpowers/specs/2026-12-27-crm-go-design.md`.
- **How:** as in part 2: only `aura-crm` is swapped, with the CRM module off, and Aura is not restarted; Relaticle goes back at the end. The cockpit in
  the operator's Chrome, records marked `[aura-misura]`.

## Task 1: fields and stages from the settings (2026-12-30, 10:32 to 10:40, `afc017262`)

On the workstation, 291 steps of settings changes were recorded from Relaticle 3.17.0, with the rows each one left, and are replayed on Go.

| What was done | What happened |
|---|---|
| "Campi" of the companies: a field `[aura-misura] Regione`, type Scelta, with Lombardia, Piemonte, Valle d'Aosta | in the list, in the companies' form and among the filters at once |
| filled with Valle d'Aosta on a company, then used as a filter | one company, the right one |
| "Fasi": a stage `[aura-misura] Sopralluogo` added and moved up to the second place | a new second column, the others as they were |
| a deal dragged on it | counts and totals of both columns right |
| the stage removed | the page asks where its deal goes; sent to Prospezione, the deal is there, and its history tells both moves |
| the same removal sent without a destination, an old list, two equal names, a field whose name is taken | four refusals (422), in Italian, naming the stage or the field, no internal id; nothing changed |
| another stage with a colour and a description, the field renamed; then Relaticle back in its place | Relaticle gives the same stages, fields and choices as Go, and its schema has the renamed field |
| stage and field removed on Relaticle | removed; it refuses the field first because a company holds a value of it, the one written on Go |
| the settings of before the run against those after | equal |

**It does not prove** two administrators at the same moment on the VM (database tests cover it), a stage removed with many deals on it (1,000 in a
test: 12 statements), nor a person who is no administrator: the live tests on the workstation cover that one.

## Tasks 1b and 1c: a phone with its country (2026-12-30, 11:40 to 12:00, `44b817f04`)

With a lab build of Aura of the same commit, in the operator's Chrome (Italian).

| What was done | What happened |
|---|---|
| a new contact, `3248682055` typed in the phone | the box starts from Italy and spaces the number while it is typed: +39 324 868 2055 |
| "svizz" in the list of countries | Svizzera +41, the number typed before stays |
| `02 7654321 (12)` in a second box | red box, "Scrivi un numero per casella, e un interno come int. 12.", Salva off; written with "int. 12" it is taken |
| `+41446681800` in a third box | the flag turns Swiss, the code leaves the number |
| saved with three phones | **refused**: a phone takes one value, a setting of Relaticle's; the message was below what is seen. Both changed after (W70) |
| "cambia il telefono di …: adesso è 3248682055, senza interno. Poi dimmi chi ha il numero 324 868 2055" with a real model | 12 s, no refusal: the number changed, the contact found |
| Relaticle back: the same contact opened, its phone changed in the new box to a Swiss number | it reads what Go and Aura wrote, and saves; the history tells the four changes |
| on the operator's Android phone, a new contact with Relaticle in place | the numeric keypad opens; 3248682055 on its keys is spaced as it is typed, four deletions and four digits leave it right; the list of countries fits the screen, "svizz" finds Svizzera; saved |

**Seen beside it:** after a country is chosen the focus stays on the flag, and "ext. 12" is English: both changed after. After a swap Relaticle's tools
came back in about 90 s, for the known reason (`lateMountSchedule`, part 5).

**It does not prove** Safari.

## Task 2: a file attached and opened (2026-12-30, 12:28 to 12:45, `dc677b611` and `85eaad7e4`)

On the workstation, 326 steps with files were recorded from Relaticle 3.17.0 with a Garage of its own, and are replayed on Go.

| What was done | What happened |
|---|---|
| a new note with a PDF (accents and brackets in its name) and a 2.3 MB photograph, from the cockpit | saved with both; the PDF comes back as an attachment with its name, the photograph inline, byte for byte, both with the sandbox, `nosniff` and `no-store` |
| a page named `.png`, a `.txt` | refused in Italian, with the types and the limit; the text of the note stays |
| the link with one letter of its signature changed, and without signature | 403 and 400 from the daemon, no byte |
| the note edited and saved | both files still there |
| the photograph taken out of the text | the note keeps the PDF; the photograph is pending, its 24 hours counted from then |
| Relaticle back in its place | it opens the PDF that Go stored; a PNG is attached through it to the same note |
| Go again, the later build | opens the PNG that Relaticle stored; a contact takes three phones, a sixth is refused, and so is a French number without its code |
| on the operator's phone, in the installed app, a tap on a file | **it does not open**: the editor's link opens a new window, which the app makes a navigation from outside, so the session's cookie is not sent. The same with Relaticle. Changed after (Task 1e) |

**It does not prove** a file attached from the phone's own gallery, a file near 10 MB on the VM (a test covers it), nor the agent attaching one.

## Tasks 1e and 3: a file opened on the phone, and the cleaning (2026-12-30, 12:54 to 13:08, `cf2e388fc`)

With a lab build of Aura of the same commit and the operator's Android phone, in the installed app.

| What was done | What happened |
|---|---|
| a tap on the picture of a note | it opens under the text, in the app, with a button to download it |
| a tap on the PDF | saved in the phone's Download with its name, accents and brackets included, 617 bytes as the original; Android offers "Apri" |
| the same contact in the form, the Swiss number's country changed to Italy | the box is ready for typing and the numeric keypad is up; "int. 12" in the form, in the record and in the history. Left without saving |
| two pending files made 25 hours old, one of them refused at its upload; the service restarted | after one minute "removed the files that no text linked", 2; the two rows and the photograph's object are gone, the two files of the note stay |

**Seen beside it:** an app left open keeps the page it had before the update, and there the tap still ended on the sign-in page. Closed and opened
again, it takes the new one.

**It does not prove** a long press on a file (it can still open it outside the app, on the sign-in page), an iPhone, nor the hourly turn after the first.

## The way back to Relaticle, on the workstation (2026-12-30, `3b3ff35a0`)

`bash scripts/crm_oracle.sh back` with `AURA_CRM_ORACLE_SETTINGS=1`, 26 min 52 s: Go writes, Relaticle 3.17.0 takes its place on the same tables and bucket, and is asked.

| | |
|---|---|
| Records | 343 written by 833 calls; Relaticle opens, lists and finds the 337 that are left, and not the 6 deleted; 1,854 questions, no difference beyond the accepted ones |
| Files and settings | 86 scenarios; 965 questions, no difference but the empty fields made after a record (W81), which Relaticle leaves out |
| Files | Relaticle opens a PDF and a PNG that Go attached, Go a Word file of Relaticle's, byte for byte; each one's cleaning takes what the other left unlinked |
| Phones | without a country code (W61) and several in one contact (W70), both played |
| The Go service at the end | 13.6 MiB of memory; its image is 66 MB (46 MB in part 2) |

**It does not prove** a file Relaticle had left half sent before the change (it has no row, so Go never cleans it).
