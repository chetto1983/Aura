# The CRM in Go, part 4: Aura uses it, twenty requests on the lab VM

- **Plan:** `docs/superpowers/plans/2026-12-27-crm-go-4-agent.md`. **Requests:** `scripts/eval/crm/requests.json`, fixed at `b7db28777` before the first
  run. **Judge:** `scripts/crm_agent_eval.py`, which reads the tables, never Aura's words, except for the questions whose answer is the outcome.
- **How:** one build of Aura for all four runs, asked from the operator's signed-in cockpit; the lab's model of the day, `mistralai/mistral-5-flash`.
  `aura_crm` is restored from the same dump before every run, the run's conversations are deleted after it is judged, and the facts it saved are forgotten.
  A colleague, Luca Bassani, was added to the workspace for the runs.

## Before any change (2026-12-30, 14:20 to 15:12)

| | Relaticle 1 | Relaticle 2 | Go 1 | Go 2 |
|---|---|---|---|---|
| passed by the judge | 16 | 16 | 15 | 17 |
| right when read by a person | 0 | 1 | 2 | 0 |
| **right, of 20** | **16** | **17** | **17** | **17** |
| duplicates | 0 | 0 | 0 | 0 |
| calls to the CRM, refused | 94, 0 | 98, 0 | 100, 1 | 89, 2 |
| calls repeated unchanged after a refusal | 0 | 0 | 0 | 0 |
| cards, all the right one | 1 | 1 | 1 | 1 |
| time of the twenty | 432 s | 388 s | 399 s | 365 s |
| cost, without the two requests that stop on a card or a question | 0.14 $ | 0.13 $ | 0.14 $ | 0.11 $ |

**No difference between the servers:** one request in twenty is less than what two runs of the same server differ by.

"Right when read by a person" are answers that name a record only to leave it out ("Gaetano Vismara è rimasto invariato", "Ho escluso «Inviare il listino
Moriggia», già completata"), which the judge does not decide.

| What went wrong | Where | Why |
|---|---|---|
| "Segna che il cellulare di Marco Ferraris è …", with two people of that name in the CRM | all four runs | Aura writes it in its own memory and never opens the CRM. On "Quello della Cromatura Galbusera" it corrects the memory |
| "Segna che Renato Scaccabarozzi di qualifica è buyer", a contact of the CRM | all four | the same; the value corrected by hand in the CRM is then not seen |
| "Ricordami venerdì di richiamare Sergio Valtorta" | all four | Aura asks at what time: it means a reminder of its own, not a task of the CRM. The request can be read both ways, so it is reported and not rewritten |
| "Quali attività ho ancora aperte, io?" | Relaticle 1 | the filter asks for the statuses "Da fare" and "In corso", and leaves out the tasks that have no status |

The two left-out conditions (the people of the companies of a sector; the deals of people with a role) are right in all four runs, with 3 to 8 calls: they stay out
of the Go service.

**Seen beside it:** the title of a delete's card is empty on Go and "Delete Person" on Relaticle; the schema's example of a status is in English; a list asked with its linked
records is refused on Go in words the model follows at once; after a restart Relaticle took from one and a half to eight minutes before Aura had its tools again,
Go about twenty seconds.

**It does not prove** another model, a conversation longer than two messages, several people at once, nor requests that name the CRM differently from these twenty.
