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
