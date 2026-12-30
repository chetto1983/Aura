# Documents 2, the page: runs on the lab VM

Plan: [documents-2-the-page](../plans/2026-12-30-documents-2-the-page.md). The runs use the operator's own account, with invented papers that are deleted after each task.

## Task 1: one search (2026-12-30 12:21 to 12:29)

Build of `faf7f2ca9`, ten papers loaded from the page. `search_mode` is asked through the API only to compare.

| Searched | Found | By name alone | In the text alone |
|---|---|---|---|
| tre chiavi | `3chiavi_0045.pdf`, `aaa.pdf` | none | both |
| valdorsa | `DDT 77 legnami.pdf`, `fattura_valdorsa_118.pdf` | the invoice | both |
| ZEFIRO | `zefiro 552.pdf` | | |
| `_0` | `3chiavi_0045.pdf`: a character, not a wildcard | | |
| `%`, "xyzzy" | none | | |

- **The page.** The choice between name and content is gone, and an old address that carries it opens. "fattura di Gualtiero" answers "Nessun documento con «fattura di Gualtiero»".
- **"Chiedi ad Aura"** opens the main chat with "Nei miei documenti non trovo «fattura di Gualtiero». Mi aiuti a cercarlo?" written and not sent.
- **Speed,** measured on 20,000 invented documents and not here: 33 to 58 ms more than the search in the text alone, and 0.15 s where a very common word took 13 s. Going to the next
  document from one outside the page, by document date, took 4 to 11 s and takes 0.3 to 0.6 s.

**Found, for the third plan:** a scan whose reading timed out held the eight papers behind it for 2 min 17 s, and then was not indexed.

**What it does not prove:** the phone, and a library of thousands on this machine.

## Task 2: a paper is its picture (2026-12-30 13:10 to 13:45)

Builds of `183b1952e` and of its fix `b09440589`, twenty invented papers.

- **Seen:** the pictures, the table, the button with the order and "Seleziona", in both themes; three papers selected and given the tag "Cliente" through the question that names them;
  Escape closes the menu first and the selection after. On the phone, the list with small pictures, "Seleziona tutti" and Back.
- **A selected paper that went to the Trash in the meantime:** "Il documento scelto non c'è più: non è stato cambiato nulla". For about 7 s after the move its record is still there
  and a tag written on it is accepted, on a paper that is already in the Trash.
- **Found and fixed the same day:** the toolbar stayed under the selection bar, the tag was hard to read on a real scan, a scroll bar stood under the phone's filters.

## Task 2b: the pictures are kept (2026-12-30 15:48 to 15:55)

Build of `d15b34db5`. Before it, fourteen pictures took 18.8 s, at every visit.

| | Measured |
|---|---|
| 22 pictures of papers already in the library, first visit | 40.6 s |
| The same page again | 0.7 s |
| The picture of a paper that arrives | 0.69 to 0.83 s after its fields |
| A copy of a paper already there | 0.03 s |

The answer is `private, no-cache` with an ETag, and the same request with that ETag gets 304.

## Task 3: one page (2026-12-30 15:48 to 16:00)

- **Five papers loaded from the page.** Each row said "Lo sto leggendo", then what was understood; fields and pictures were there about 35 s after the upload. The strip and the
  numbers of the column followed without a reload.
- **Old addresses:** `/documents/overview` opens the page.
- **The phone:** the strip, the list and the column as a drawer, as drawn.
