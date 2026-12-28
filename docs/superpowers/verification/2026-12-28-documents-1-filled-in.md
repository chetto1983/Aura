# Documents 1, filled in: runs on the lab VM

Plan: [documents-1-filled-in](../plans/2026-12-27-documents-1-filled-in.md). The runs use the operator's own account, with their word, whose library held one
file. The papers are the invented ones of the study, loaded from the cockpit in the operator's Chrome. No approval card was raised.

**Status: Tasks 1, 2 and 3 of six passed.**

## Task 1: type and date (2026-12-27 23:43 to 2026-12-28 00:21)

Builds `7c9a4c771` and, after the review's fixes, `8fe94c010`. Decision model: `typesafe/jev-1.16` through OpenRouter, the one set on that installation.

| What | Result |
|---|---|
| The file that was there before | It left "Da esaminare" (1 → 0), was not read, and stays in the library |
| Ten papers loaded at once, one of them a scan | All ten filled, the last 20 seconds after the first (23:44:36 to 23:44:56), as the ingest delivered them; 220 to 400 ms each |
| Type | 10 right of 10 |
| Date | 8 right of 8 written; on the payslip and the policy the field is empty with two "Forse: …" |
| A guess taken, then "Va bene, avanti" | The next paper opens, "Da esaminare" goes down by one |
| A type corrected by hand | Kept. "Storico" says "riconosciuto da Aura" and "impostato da te" |
| The agent, in a new chat: "Tra i miei documenti, quali fatture ho di aprile 2026?" | The one right paper, the scan, and that the fields are not confirmed yet |
| The model turned off in Servizi, two papers loaded | Dates filled from the text, no type |
| The model turned on again | Both completed by themselves within a minute; the municipal letter's type stands as "Forse: Lettera" |

**What it does not prove.** Real papers. A decision model on the installation itself. A service that answers short requests and fails long ones: it was found in the
review and is repaired in Task 3.

## Task 2: who it is from (2026-12-28 01:31 to 01:36, and 02:55 to 03:03)

Builds `a0c858d3f` and, after the review's fixes, `a78e57756`. "Azienda" in the profile held four names, separated by commas: the operator's own and three invented ones.

| What | Result |
|---|---|
| The line under Azienda | Shown. The field keeps the commas |
| Sixteen papers, eight of them with two own firms (payslips, letters and invoices of the employer, letters from one firm to the other) | Correspondent 16 right of 16, type 16 of 16, date 14 right and 2 empty (payslips). 258 to 1,412 ms each |
| Three more loaded with "Da esaminare" open | Rows, types and new names appear by themselves within 20 seconds |
| A correspondent taken off its only paper | The name leaves the lists. "Storico" still says who it was |
| A correspondent deleted from the lists | It leaves its paper too |
| The agent: "Che documenti ho di Impianti Sorgente?" | The four papers it sent and, apart, the two invoices made out to it |

**Not seen here:** a spreadsheet's header, the same name in two spellings, a refused name on a file loaded again. They are covered by tests on a real ArcadeDB.
**Found, repaired in Task 4:** typing a name in the picker and pressing Enter takes "non assegnato" instead of the match.

## Task 3: the chat model for what stays empty (2026-12-28 03:51 to 04:00)

Build `3a34e40ef`. The chat model is the one that installation uses, `claude-sonnet-5-6` at low effort; the decision model is the same as above. The fields were compared with the
corpus's own list of right answers.

| What | Result |
|---|---|
| 36 papers loaded at once, decision model on, before the chat model | 103 of 108 fields filled, 1 of them wrong |
| The chat model, asked on the 5 papers with an empty field | 1 field filled, right (a scan's correspondent); 4 dates left empty |
| Those 4 dates | Three payslips and a policy, whose only date is a payment day or a start of cover: the measurement leaves them empty too |
| The decision model turned off in Servizi, ten papers loaded again as copies | Type 10 right of 10, date 8 right and 2 empty as above, correspondent 9 right of 10. 0.9 to 2.9 s for each call |
| The decision model turned on again | The setting reads `typesafe/jev-1.16`, as before the test |

**Kept, by the gate of the plan:** it brings back more than it gets wrong, and gets at most one wrong in a field. With a decision model it has little to do (one field in 36 papers);
without one it does the whole work.

**The wrong value,** in both runs: a scanned payslip whose correspondent became the employee, from the line "Dipendente: …". The words before the name are left out in Task 4.

**What it does not prove.** A small local chat model. Many papers with an empty field: these had five. The papers of Tasks 1 and 2 were read before the chat model existed and
were not asked again; Task 4's looking again reaches them.
