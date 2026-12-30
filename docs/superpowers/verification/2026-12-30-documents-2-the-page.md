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
