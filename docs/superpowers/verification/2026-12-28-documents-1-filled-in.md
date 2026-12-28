# Documents 1, filled in: runs on the lab VM

Plan: [documents-1-filled-in](../plans/2026-12-27-documents-1-filled-in.md). The runs use the operator's own account, with their word, whose library held one
file. The papers are the invented ones of the study, loaded from the cockpit in the operator's Chrome. No approval card was raised.

**Status: Tasks 1 and 2 of six passed.**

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
