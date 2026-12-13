# The memory tidy's four deferred minors, live on the lab VM (2026-12-13)

The four minors of the final review of `docs/superpowers/plans/2026-12-12-memory-tidy-switch.md`,
fixed in `fff8e8d06`, on the operator's real Aura and real memory. Aura ran `fff8e8d06`, installed by
the updater. The switch was driven in the operator's own Chrome, signed in as the operator. The test
facts went in and out through `aura memory`, with the run id `misura-tidy-20261213-5`. One database
write was made by hand and undone: the tidy row's `step_budget`, set to 3, 2 and 1 and back to null,
because no command sets a task's step budget after it is created.

## What was measured

| Check | Result |
|---|---|
| The memory before, by export | 13 entities and 13 live facts, the export complete; the last backup from 2026-12-12 20:56 holds the same memory |
| Six facts with known defects, planted | the duplicate person, a misspelled predicate, a relative day, two homes for one person |
| M6: the switch's read fails, in this tab only (`fetch` patched to answer 500, then put back) | the row stays and says "Impossibile leggere il riordino della memoria. Riprova più tardi." |
| Run 1, step budget 3 | `completed` in 11.3 s, 3 model calls, $0.116: one duplicate folded, a report of 1029 characters told in "⏰ Riordino della memoria" |
| Run 1's report | "Ho esaurito i passaggi a disposizione prima di poter rifare due correzioni", written on its last step |
| Run 2, step budget 2, nothing dated since run 1 started | `completed` in 67 ms, no model call, "memory unchanged since the last run" |
| Run 3, step budget 1, one clean fact planted first | `failed` in 5.8 s, 2 model calls, $0.098: its one step loaded the skill and searched the tools, the budget refused the next, and it never read the memory; quiet, as it should be |
| The switch's row after run 3 | "L'ultima esecuzione non è riuscita. Aura riprova alla prossima." |
| Calls the gateway refused, approval cards, `memory_forget` calls | none |
| Report text in the process log | not found |
| Total model spend | $0.214 |
| After the cleanup | the switch off, the row `paused` with `step_budget` null; the memory's 13 facts and 13 entities identical to the first export |

## What it showed that the tests did not

**A run that uses its last step stops where it is and counted as completed.** The model is told how
many steps it has left. Run 1 used all three, wrote in its own words that two corrections were left
for later, and the budget never refused a step, so `fff8e8d06` counted it as a completed run: the next
week would have skipped those two corrections. Since the following commit a run that used its last
step counts as out of budget, like one whose step was refused
(`TestATidyThatAnswersOnItsLastStepIsNoCompletedRun`). That rule is pinned by the test, not run live.

## What this does not prove

- **The start-time rule (M4).** Run 2 found nothing dated after run 1 started, although run 1 had
  written: a fold moves facts without dating them, as the PRD already says. The rule is pinned by
  `TestTheLastTidyIsTheLastThatCompletedAndTheLastThatSpoke` alone.
- **A report told after a refused call (M5).** No live run had a call refused; pinned by
  `TestATidyWithARefusedCallStillTellsItsReport`.
- **A summary forced out of the model never told (M3).** Run 3 tripped the budget before it read
  anything, so it was quiet for that reason first.
- The conversation "⏰ Riordino della memoria" keeps run 1's report. It was not deleted: it holds an
  exchange of the operator's.
- The row's failure count is 1 from run 3, so the row says the last run failed until the next run
  completes.
