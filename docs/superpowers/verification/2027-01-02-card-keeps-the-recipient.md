# A file's name hides nothing on the approval card

Date: 2027-01-02. Lab VM, `aura:lab-082c6d238` (the card's commits, before they were put on top of `master`; same code), cockpit in the operator's Chrome.
Decision: prd.md, 2027-01-02, "a file's name no longer hides another value of the card". Found by a first reading of the work of 2027-01-01 with the CodeRabbit CLI,
which three reviews and the live runs had not seen.

| What | Seen |
|---|---|
| Asked for a file named exactly as the recipient's address, sent by mail to that address | Da, A, Oggetto and Testo all on the card; the file's name and type said twice, as decided for a name with an @ |
| The same with `prova.txt` | The card of 2027-01-01: the four lines, then "prova.txt Testo · 5 B", nothing twice |
| Both declined with "Non inviare" | Aura said that nothing was sent; the two files deleted from the box |

Tests: `TestAFilesNameHidesNoValue` (red on 15 of 18 cases before the change, then on the shapes of GOWA's tool), and `TestAFileIsShownOnItsCardAndOnlyItLeaves` on a throwaway Postgres,
which now fails when the history holds no record.

## What it does not prove

- **That the hole was open to a person here.** Of the tools mounted today only Gofer takes a file by path, and there the file stands in a list, so the recipient could not leave the card. The hole was
  in the code, for any tool with the file beside the recipient, as GOWA's.
- GOWA's own card, which comes with its plan, and Telegram's text on a real phone: checked by the tests only.
- An argument inside a list item, without an @, that its server does not declare can still go when a file has its name. Gofer has none.
