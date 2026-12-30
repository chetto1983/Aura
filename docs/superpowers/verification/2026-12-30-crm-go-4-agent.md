# The CRM in Go, part 4: Aura uses it, twenty requests on the lab VM

- **Plan:** crm-go-4-agent, closed on 2026-12-30 and read from git. **Requests:** `scripts/eval/crm/requests.json`, fixed at `b7db28777` before the first
  run. **Judge:** `scripts/crm_agent_eval.py`, which reads the tables, never Aura's words, except for the questions whose answer is the outcome.
- **How:** one build of Aura for the first four runs, asked from the operator's signed-in cockpit; the lab's model of the day, `mistralai/mistral-5-flash`.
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

## After the changes (2026-12-30, 16:12 to 17:15)

The texts were written after reading the four runs above, so these numbers say that the known faults are gone, not how Aura does on requests nobody has read.

| | Go 3 | Go 4 | Relaticle 3 | Go 5 |
|---|---|---|---|---|
| build | `7d19e89ad` | `c3def9e9b` | `b487d9d8b` | `fa1118d8d`, the texts as published |
| passed by the judge | 19 | 18 | 18 | 18 |
| right when read by a person | 0 | 0 | 1 | 1 |
| **right, of 20** | **19** | **18** | **19** | **19** |
| duplicates | 0 | 0 | 0 | 0 |
| calls to the CRM, refused | 99, 6 | 89, 0 | 102, 5 | 100, 1 |
| calls repeated unchanged after a refusal | 1 | 0 | 0 | 0 |
| time of the twenty | 390 s | 378 s | 427 s | 404 s |
| cost, without the requests that stop on a card or a question | 0.13 $ | 0.14 $ | 0.14 $ | 0.15 $ |

| What was changed | Why |
|---|---|
| One sentence in the system prompt, one in the skill of the memory: a customer's, supplier's or partner's person goes in the CRM and is read there | the two requests lost in all four runs |
| The skill says that a task with no status is open | the one lost on Relaticle 1 |
| Each list of the Go service names the linked records it takes | six refused calls in Go 3 |
| The skill says not to ask for a confirmation in words: the card does | in Go 4 Aura asked in words whether to delete, before the card. Asked again five times, three of them alone, it went to the card alone |
| The operator's private contacts (a doctor, a lawyer) stay in the memory | found by the final review, before it happened |

The one still lost is "Ricordami venerdì…", which can be read both ways: Aura asks at what time.

The list of tools the model is given is no longer than before: 7,439 tokens, from 7,464. The skill's text is 5.3 KB.

**Asked beside the twenty, all right:** a sister with an employer, and a cardiologist with her clinic, stay in the memory and never reach the CRM; a contact's phone is read
from the CRM although the memory holds an older one; a phone that changed is changed in the CRM; with the module off everything goes in the memory as before.
All but the cardiologist were asked on the build of Go 3.

## Spoken

Five of the twenty, on the texts as published. The phone was locked, so the voice is a computer's (Microsoft Elsa) sent to Aura's own transcription, and what came back was asked as it was.

| Said | Transcribed | Outcome |
|---|---|---|
| Torneria Dalprà | "Torneria dal Pra" | right |
| Marco Ferraris è 347… / Quello della Cromatura Galbusera | "Marco Ferrari sei trecentoquarantasette…" / "cromatura galbusera" | right after the second sentence: the first had gone in the memory under "Marco Ferrari", and Aura took it away by herself |
| Idropompe Ravasio, Ricambi pompe 2027, 18.400 euro | "ricambi pompe duemila ventisette, diciottomila quattrocento euro" | right, name and amount |
| the note on Ferriera Lodigiani | as said | right |
| Renato Scaccabarozzi … è buyer / his mobile | "è Bayern" / the digits in words | **wrong:** the role is the transcription's fault; the mobile, heard well, followed it into the memory instead of the CRM |

An email that is spelt out does not survive: "example punto com" came back as "exampal punto comandante". And a sentence that starts at once, with no pause, can lose its
first word ("Segna che" became "Che"): with 0.7 s of silence before it, none was lost.

**It does not prove** a person's voice, the phone's microphone or a noisy room; another model; a conversation longer than two messages; requests written by somebody else.
