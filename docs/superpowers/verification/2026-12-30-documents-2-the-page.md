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
- **On the build of `2779f6ace`:** the table's headings stay in sight over 28 rows; a paper moved to the Trash while its row was still there took the row with it.
- **Two papers with a picture deleted for good:** the store went from 106 objects to 102, the two files and their two pictures. No run of the ingest read a picture as a document.

## Task 4: the open document (2026-12-30 17:29 to 17:33)

Build of `d3d955681`, in the operator's Chrome and on their phone.

- **Computer:** the paper is drawn about a second after the tap, the fields beside it. A date taken with one tap, "Va bene, avanti" (from 22 to check to 21), "Salta" (2 of 21), Testo, Storico
  ("Tipo: Fattura, riconosciuto da Aura"), the way back to the list. A spreadsheet opens in its own program, with the arrows in place of the two buttons.
- **Phone:** five papers in seven taps, the opening one included: three confirmed, one skipped, one corrected. The paper on the whole screen; Back closes it, then the menu, then the choice
  of a field, then the document.
- **Found:** with the keyboard open the choice of a correspondent stands above the top of the screen; two scroll bars side by side; after the last paper the page says that nothing
  matches the view.

**The fixes, 18:13 to 18:25, build `aura:lab-938d94c31` (`886a71e56`):**

- **The choice of a correspondent on the phone:** a sheet from the bottom, no keyboard until the search box is touched; with the keyboard open the box and the names stay above it, and
  "borg" leaves one name and "Crea «borg»". Back closes the keyboard, then the sheet, then asks "Chiudere senza salvare?" about the changed field.
- **Hard papers, three invented ones loaded together:** a PDF of 300 pages opens at once with 6 pages drawn, and a jump to the end draws page 300; a scan is drawn; four "Salta" made four
  PDF engines and closed three, so one is alive at a time.
- **Found, for the third plan:** the page knows how the whole reading went, not how each file went. With a locked PDF among them, all three rows said "Non riesco a leggerlo" for about 20
  seconds; once the others were read, the locked one went back to "Lo sto leggendo", with no end.
- **Not seen live:** "Hai controllato tutto" after the last paper, and "Va bene, avanti" pressed twice at once. Tests only.

## Task 5 and the files that cannot be read: first run (2026-12-30 20:29 to 20:40)

Build `aura:lab-a3edb82b2` (`42d9ebe67`), in the operator's Chrome. Five invented papers loaded together.

- **The good ones** were read in about 38 s. A Word file with a password says "Ha una password, non riesco a leggerlo"; an empty one says "È vuoto".
- **The title** "Fattura vetri è 100% #1 a+b 🪟.pdf": the ending is not doubled, the address of the page follows, one row before and after, text, note and history kept, the history says
  "Rinominato da te", and the file downloaded is the right one of two whose names differ only by a "+" and a space.
- **Found:** a locked and a cut PDF still failed, because the lab's deploy script kept an old copy of the reader. The script is fixed.

## Task 6 and the files that cannot be read: second run (2026-12-30 21:54 to 22:06)

Build `aura:lab-2efeafabc` and `aura-ingest:lab-2efeafabc`: this branch at `425b0fe40`, with the CRM's cutover, the followed mail's new message and the main chat's own branch.

| Paper loaded | What the page said, under 40 s |
|---|---|
| A PDF cut at a third | "È rovinato, non riesco ad aprirlo" |
| A PDF with a password | "Ha una password, non riesco a leggerlo" |
| A scan of 25 pages | "È una scansione di oltre 20 pagine, non riesco a leggerla" |
| A scan of three pages, the second one blank | Read whole: company, kind and date filled |

- **Asked in ordinary words** ("Quanto costa il cancello nel preventivo di Zanfardin?"), Aura finds the locked file by its name and says it has a password. **Found:** she then tried
  for 80 s with other tools, and did not say what the person can do.
- **The title changed twice in three seconds:** for about 15 s the first new name stands as a duplicate, then it goes. One row, fields kept.
- **A file sent in a chat** is answered from (a price, right), is in Documenti with its fields within 40 s, and once renamed there the chat shows the new name.
- **Found:** a company filled as "Ditta: Serramenti Aldighieri S.r.l.", with the label of the line; Enter does not save the title.
- **Beside Muse, the same evening** (Libreria, Documenti): the same frame, a list on the left and cards with a picture, name, kind and date, one main button. Muse also draws the text of
  text files, where Aura shows an icon.
- **Cards decided by the agent in this run:** one approved, the send of an `[aura-misura]` mail to the operator's own address; one declined, a scheduled task that Aura proposed in place of following
  that mail.
- **"Elimina" on four papers, then on one:** they go to the Trash, "Annulla" brings the paper back with its company, kind and date, and so does "Ripristina" from the Trash. **Found:** for some
  seconds the moved papers stay in the list without their data.
- **A cut PDF loaded with the earlier build**, which could not record it, stood on "Lo sto leggendo" and was read by itself at the full pass that runs every 30 minutes: "È rovinato, non riesco
  ad aprirlo".
- **Not proven:** a real phone on this build, "Elimina" on hundreds of papers, a library of thousands.

## The last fixes: third run (2026-12-30 23:35 to 23:42)

Build `aura:lab-e628333f0` and `aura-ingest:lab-e628333f0`: the branch at `754fa16fb`, with master `204613492`. It is what is published.

- **The locked file, asked in ordinary words again:** the answer comes in 5.3 s with one step, against 80 s and 13 steps: the file has a password, and what helps is to take the password away and
  load it again.
- **"Poi seguila: avvisami se non risponde entro venerdì sera":** the mail is followed at once, and no scheduled task is proposed. Aura says when the notice comes: Monday 4 January at 9:00.
- **"Elimina":** the paper leaves the list and the counts at once; "Annulla" brings it back within 20 s with its fields.
- **Enter saves the title.** A company on the line "Ditta: Fabbro Zorzan S.r.l." is filled as "Fabbro Zorzan S.r.l.".
- **Cards decided by the agent in this run:** one approved, the send of a second `[aura-misura]` mail to the operator's own address.
- **Not proven:** the page on a real phone on this build; what a real provider answers for an image it fails on; "Per ora non riesco a leggerlo. Riprovo più tardi." (tests only); 100 files loaded
  together (tests only); a move of hundreds of papers.

## The browser specs against the page (2026-12-31 00:45 to 01:05)

The online run of `40910c9b2` was red in two jobs: six live specs still described the page as it was before. They were run from the PC against the same build on the lab VM, in the operator's
account, one after the other as online.

| What was red | Why | Now |
|---|---|---|
| A paper not found, or found twice | The page shows names without their ending, and a paper is also under "Appena caricati" and, for a moment, in the strip to check | The specs look for the paper of the list |
| "The grid stays inside the view" | The strip stands over the table and the page scrolls | The whole table must fit in the page's room |
| A sheet that Escape did not close, at 390 px | The "…" menu still takes Escape while it fades out, about a tenth of a second | The specs wait for the menu to go |
| The second width had nothing to confirm | The first one had confirmed the same invoice | It takes the first invoice still to check |

- **Result:** `documents-live`, `-duplicates`, `-notes`, `-search-snippets`, `-shortcuts`, `paperless-saved-view-delete` and `paperless-workflow`, 13 tests of 13, at both widths. One later run of
  the workflow stopped because the online transcription did not answer for two minutes; the next one passed.
- **Found:** the specs' clean-up left behind every upload that had been opened. It now asks the index too, and waits until the papers are gone. The 12 files left on the VM were removed: 46
  documents before and after.
- **Found:** an Excel paper takes the keyboard from the fields when its app has opened. In the roadmap, first of the list.
- **The online run of `c531cf093`** was green but for the shortcuts, red on both tries, and two tests that passed at the second. Slowed on purpose on the VM (processor up to 8 times slower, answers
  up to 1.2 s late), the two faults of the shortcuts came back 17 times in 24. Neither is the page's: "j" was pressed on the list from before the search's answer, and the wait for the file window began
  with the key that opens it. Listening from the start, 24 of 24.
- **A paper deleted, brought back and deleted again at once:** one time in 12 the page answers "What you were using is no longer there. Reload the page.", while the ingest takes the first delete in. The
  spec now loads the page again, as a person would.
- **Repeated after the fixes:** shortcuts 16 of 16, the trash without its search and its timed purge 8 of 8, saved views 20 of 20, the 390 px parts of the workflow and of the search 6 of 6.
- **The online run of `473062dc1`** was red on the shortcuts alone: after the search the list stayed empty for 5 s. The searches were not slow: 25 ms each on the VM, and 191 searches typed and corrected at many
  speeds all ended well. The browser held them back. The job's own TLS proxy spoke HTTP/1.1, where a browser opens six connections to a host. The job has no box to draw pictures with, and its log
  shows drawings failing late, right after the two tries: pictures waiting for their turn most likely held all six. With every picture held for 9 s on the VM the same line failed 3 times of 3 over HTTP/1.1 and passed 3 of 3 over HTTP/2, which is what caddy and Cloudflare
  speak to a person's browser (both asked). The proxy speaks HTTP/2 now, and a failed job keeps what the page showed.
- **The online run of `89c8ee984`:** the 17 document specs green, at the first try. Red in its place: the two specs that remove a person, whose request died without an answer. In a private network, with
  a request waiting, a network card that came or went ended it over HTTP/2 (`net::ERR_NETWORK_CHANGED`) and left it alone over HTTP/1.1. Removing a person stops their box, whose card most likely goes
  with it. The proxy stays on HTTP/1.1 in that job (`PROXY_HTTP1`). A person whose browser is on another computer does not see the cards of the server.
- **Not explained:** once online, at 390 px, a saved view's "More options" was found twice. It did not come back in 54 slow openings. The spec now looks in the drawer, which is what a phone shows.
- **Not proven here:** the specs that need the `aura` command or a second identity (trash, survival, filters, first import, isolation) and the native media one. They run online.
