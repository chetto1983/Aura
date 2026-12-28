# The CRM in Go, part 2: the runs on the lab VM

- **Plan:** `docs/superpowers/plans/2026-12-27-crm-go-2-writes.md`. **Spec:** `docs/superpowers/specs/2026-12-27-crm-go-design.md`.
- **How:** only `aura-crm` is swapped, with the CRM module off, and Aura is not restarted; Relaticle goes back at the end. The cockpit in the
  operator's Chrome, a real model, records marked `[aura-misura]`.

## Task 1: a record created (2026-12-28, 00:32, `7be55509a`)

On the workstation, 834 steps of writes were recorded from Relaticle 3.17.0, twice and identical, with the rows each one left; the 541 of the creates
are replayed on Go with no difference but the listed ones.

| What was done | What happened |
|---|---|
| a company from the cockpit's form, blanks around its name, `https://www.CittaNuova.example/contatti` as its domain | saved as "Città Nuova & Figli" and `cittanuova.example`; its history says who and what |
| a person, a deal, a task and a note through the cockpit's own route | saved in 34 to 76 ms; `+39 (0)335 …` taken as a mobile number |
| the same email in other letters on a second person | refused: "Email: … è già di Chiara Però" |
| a deal with `31/12/2026` and `12,50` | refused, both fields named, each with an example of what is accepted |
| a note with a script, an `onclick` and a `javascript:` link | the text and the bold stay, the rest is gone |
| "Aggiungi nel CRM Mario Bassi di Prova Srl, mario@prova.example, tel 335 7654321, responsabile acquisti. Poi mettimi un promemoria di richiamarlo venerdì e una nota" with a real model | in 16 s and with no card: it looked for the person and the company, created both, the task for the operator and the note, and said that Friday is New Year's Day |
| Relaticle back in its place, asked for the seven records, their histories and two searches | equal to Go's answers, the clock's time zone aside |

Memory after the run: 15.3 MiB.

**Seen beside it, in the cockpit and not in the service:** for an hour after midnight "Aggiunto" shows the day before, because the page cuts the day
from a time in UTC; and a record saved a moment ago says "tra 1 minuto".

**It does not prove** two people creating the same person at the same moment on the VM, which the database tests cover, nor a text pasted from a real
mail: a `div` for each line came out glued in this build and is changed since.

## Task 2: changed, linked, deleted (2026-12-28, 02:32 to 02:52, `4c6108a25`)

| What was done | What happened |
|---|---|
| on the operator's phone, a deal's stage changed from its form | saved; the computer shows 5 and 8 deals where there were 6 and 7, and the history says "Fase: Prospezione → Qualificazione" |
| on the computer, a deal dragged to another stage | saved, count and total of both columns right |
| "la trattativa … vale 1.250,50 euro e si chiude il 15 gennaio 2027: aggiornala. Poi collega alla sua attività … anche il contatto Chiara Però" with a real model | in 16 s, no card: amount and date in one change, the person linked beside the company and the deal already there. The history marks this change "via Aura" and the one from the phone not |
| "Elimina dal CRM la trattativa …" | the card names the deal; approved by Claude (a test record); the deal is gone, its task stays |
| a real mail (a GitHub notice, 28 tables) pasted in a note's editor | saved, readable |
| the same mail as 60,000 characters of HTML sent by the cockpit's route | saved in 90 ms: every visible character is there, no script or style is, 10 KB stored |
| Relaticle back, asked for the deals, the task, the notes, the deleted deal, seven histories, the totals and a search: 17 answers | equal, but for the time zone, the words of a refusal, the order of equals, and the history of the pasted mail, where Relaticle glues the cells of a table ("StatusJobAnnotations") and Go does not |

Memory after the run: 16.2 MiB; Relaticle's container, just started: 136 MiB.

**Cards approved by Claude:** one, the delete above.

**Found:**

- the delete's card shows the record's internal id twice. Changed since (a name and the day it was added, never an id), not seen live yet.
- a note over 64 KB from the cockpit is refused by Aura's route as "invalid_json", though the service takes 1 MB. Goes with Task 3.
- on the phone a deal is not dragged, by design: a swipe scrolls. The plan's words were wrong, the stage is changed from the form.

**It does not prove** two people changing one record at the same moment on the VM (database tests cover it), nor the later commits: the
turn that large notes wait for, and the conversion before the transaction.
