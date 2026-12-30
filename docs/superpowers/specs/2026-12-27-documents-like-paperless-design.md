# Documents that arrive filled in, as in Paperless-ngx: design (2026-12-27)

Status: approved by the operator on 2026-12-27, the drawing first ("perfetto"), then the whole: "va bene fallo pure tutto con le prove E2E".
Drawing: six frames, phone and desktop, kept outside the repository. It covers ROADMAP Next 2.

## What it is, and why

The operator: "la parte dei documenti fa cagare", then "come fa paperless ngx, niente di più niente di meno", then, between mounting
Paperless itself and doing in Aura what it does: "B usando anche i decision model per etichette, così l'agente quando cerca i
documenti fa prima".

In October 2026 Aura took Paperless's pages (specs of [2026-10-18](2026-10-18-document-fields-design.md) and
[2026-10-21](2026-10-21-paperless-document-workspace-design.md)) and left out what fills them: "no new learned classifier or AI
provider is proposed". So the list is a table of dashes, and the agent's filters by type, counterparty, tag and date, which exist,
find nothing to filter on.

**A document arrives already filled in. The person looks at it once and says "Va bene".**

## Measured first

- **Paperless-ngx 3.6.3, used for a day on 69 invented documents** (the study is kept outside the repository). With 29 filed by hand,
  of 27 new ones it got the type of 26, the tags of 25, the correspondent of 23 and the date of 17.
- **It is nothing without examples:** on a label it had never seen it named a wrong correspondent 123 times out of 175.
- **How it learns** (read in its code): it counts words and pairs of words and trains one small network for each field, every hour, on
  the documents that are out of the inbox.
- **Aura's side** (read in the code): on a PDF or a photo it proposes nothing unless a rule was written by hand.
- **What fills each field best, starting from an empty library** (`spikes/documents-fill/FINDINGS.md`, verdict PARTIAL: 62 invented
  papers, one author). Right / wrong / left empty:

| Field | What this design takes | Paperless's way | The simplest rule |
|---|---|---|---|
| Type | decision model over a list of names, sure at 0.8: **55 / 0 / 7** papers | 63 / 3 / 34 % | the type's name in the text: 50 / 7 / 5 papers |
| Correspondent | a known name at the top of the paper, else the model picks the line that says who it is from: **97 / 1 / 2 %** | 46 / 2 / 53 % | the first line: 87 / 13 / 0 % |
| Date | the date after its cue word, else the model among the dates found, sure at 0.5: **47 / 0 / 15** papers | the first date: 45 / 16 / 1 papers | the cue word alone: 40 / 0 / 22 papers |
| Tags | the model, yes or no for each tag by its name, sure at 0.8: **79 %** of papers exactly right | 72 % | the tag's name in the text: 72 % |

- **Type, correspondent and date all right on 66% of arrivals, something wrong on 2%,** against 37% and 48% for Paperless's way. The first
  five papers came out as well as the last. The passes were put together after the tables were seen: a summary, not a held-out result.
- **What the numbers do not carry.** On tags the gain is two or three papers of 33, within noise. For a new correspondent a hand-written
  rule (the first firm at the top) did as well as the model. The model is taken because the rule knows only Italian company forms and
  these layouts, and because the model stays silent on an unreadable scan.

## 1. What the person sees

1. **One page, "Documenti".** At the top "Da controllare", the papers that just arrived, already filled in; under it "Tutti". Overview
   and Processing are no longer pages.
2. **A document is its picture,** then in bold who it is from, its title, its type and its date, with its tags on the picture. Pictures
   are the first way to see the list, the table is the second; the compact list goes. On a phone it is a list with small pictures.
   **The correspondent is the other party:** who sent the paper, or who it was sent to when the person's own firm issued it.
3. **Four filters: Corrispondente, Tipo, Etichette, Data.** What else stands in the toolbar today (order, custom fields, file type, page
   size) goes behind one button. "Includi suggerimenti nei filtri", "Suggerimenti" and the indexing words go.
4. **The search box looks in titles and in the text at once.** When nothing is found the page says so and offers "Chiedi ad Aura".
5. **The side column:** Tutti, Da controllare with its number, the saved views with theirs, and at the bottom "Etichette e tipi", "File"
   and "Cestino".
6. **An open document has the paper beside the fields, full:** Titolo, Corrispondente, Tipo, Data, Etichette, and the person's own fields
   if they made any. Under the date, the other dates found in the paper, one tap each. On a phone the paper comes first, the fields
   under it. The title is the file's name without its ending, and changing it renames the file.
7. **"Va bene, avanti"** confirms what is on the page, takes the document out of "Da controllare" and opens the next. "Salta" opens the
   next and leaves it there. A correction is a change made before pressing it.
8. **A document stays under "Da controllare" until someone confirmed it.** Where each value came from is in "Storico", in words ("Tipo:
   Fattura, riconosciuto da Aura").
9. **While a file is taken in, its row says where it is,** then what was understood: "Fattura · Legnami Valdorsa · 24 marzo". What is
   missing is asked in words ("Di chi è? Non l'ho riconosciuto"). A file that cannot be read says why: it has a password, it is empty,
   it is broken, there is no text in it.
10. **Selecting is a mode, as in Muse:** "Seleziona" turns the title into "3 selezionati" with what can be done to them; the boxes are not
    there otherwise.
11. **A link for one document,** which opens without signing in and has an end date, as in Paperless.

**The words.** "Corrispondente" and "Etichette" take the place of "Controparte" and "Tag", as in Paperless in Italian; in English
Correspondent and Tags. The names in the data and in the agent's tool stay.

## 2. How a document gets filled

1. **When it is indexed,** the pass that applies the rules today also fills type, correspondent, date and tags: the person's own rules first, then
   a spreadsheet's header values (today they come before the rules), then the second column of the table above.
2. **A value found is a value on the page,** not a chip beside an empty field, and it counts at once for the list, the filters and the
   agent. It carries who set it and is not confirmed until the person says so; the agent goes on reading that difference (`reviewed`).
3. **When Aura is not sure the field stays empty, and what she would have said stands under it as a button:** "Forse: Lettera", at most
   three for a field, as Paperless does with its suggestions. In the spike the six letters stayed empty at 0.8, and the first choice was
   right every time.
4. **An empty library is not a blank page.** Types start from twelve ordinary ones (fattura, ricevuta, preventivo, documento di trasporto,
   contratto, busta paga, estratto conto, polizza, lettera, manuale, referto medico, modulo fiscale), in the person's language and by name
   alone: a line explaining each made the model worse. A type joins the person's list when a document first takes it; they can rename it,
   remove it and add their own. Correspondents start empty and are read on the paper. **Tags are only the person's:** Aura puts the tags
   they made, and makes none.
5. **Aura must know the person's own names, and she does:** "Nome" and "Azienda" in Il tuo profilo (operator, 2026-12-27: "è qui"). Their firm is
   written on every paper they get, and without knowing it the model named a wrong sender on 13 to 18% of papers. No new setting.
   - **"Azienda" takes more than one name** (operator, the same day): a person's papers can be made out to their own firm and to the one they work
     for. The names stand in the same field, separated by a comma, and a line under it says so.
   - **An own name is the correspondent only when the paper names no other party.** The payslip from the firm they work for has that firm as its
     correspondent; an invoice to that firm has its supplier. The spike had one own name: papers with two are added and measured first.
   - While "Azienda" is empty and papers are waiting, "Da controllare" says it in one line that opens the profile and can be dismissed for good:
     a private person has no firm.
6. **A new correspondent is compared with the known ones** without case and company form, so "LEGNAMI VALDORSA SRL" is not a second one.
   The words around a name ("Elaborato da …") are not part of it.
7. **A name Aura added and nobody confirmed goes away with the last document that held it.**
8. **What the person touched is never touched again.** A value they set or confirmed stays; one they took off does not come back on that
   document.
9. **What is still under "Da controllare" is looked at again** when a type, a tag, or the name or firm in the profile changes, and only there.
   What Aura put and nobody confirmed can then change or go; what a person touched cannot.
10. **Which files.** PDF, Word, spreadsheets, presentations, and photographs of papers, wherever they come from, chat included. Notes, logs, code
    and what Aura herself wrote are not papers: they are in "Tutti", are not filled, and do not wait under "Da controllare".
11. **What was in the library before is not filled by itself.** Paperless sent its whole archive to the model when a switch was turned on. Here one
    line says "120 documenti di prima sono ancora vuoti" with a button, "Compilali", and they do not stand under "Da controllare" until then.

## 3. What Aura learns from

**From what the person confirms:** the correspondents they accept are recognised by name from then on (that alone names 23% of the first five
papers and 96% after forty), the types and tags they make are choices for the model at once, and what they refuse does not come back. Each
person's library teaches only itself.

**Paperless's trained classifier is not built.** On the same papers it loses to the decision model on type and on tags and to the known name
on the correspondent; behind the model it adds two or three papers, within noise (BASELINE OR DROP). It is measured again after the week of
real use, on the operator's own confirmed papers and types, the case the invented ones do not have. If it wins there, a logistic regression
did as well as Paperless's network and needs no Python service.

## 4. The decision model

It is the one in Impostazioni → Servizi, "Smistamento dei documenti": the box's own sidecar, or a hosted model the administrator picks. **With a
hosted one the text of each document's beginning leaves the installation**, and the row says so.

- **When neither can be reached,** documents are filled by the rest (rules, known names, cue words), and a field may stay empty. Nothing waits for it, and no document is held back from the search. A document it could not read
  for a fault of the service is tried again; one it was not sure of is not.
- **What it leaves empty is asked once to the chat model** (operator, 2026-12-27: "e se facessimo fallback sull'LLM?"): one call for a paper, only for the fields
  still empty; the type from the list, the date among those in the paper, the name as the paper writes it, or nothing. In Paperless the language model is off by default and
  answers a button or a workflow. Measured with a stand-in for the person's chat model: type, correspondent and date all right on 50 papers of 56 instead of 37, none wrong. It stays
  only if it does better than the pass without it on the lab VM, with the model in use there.
- **The decision model is not in every installation.** The sidecar comes only where it was asked for, and its licence has a limit on revenue, so the installer does not change. There
  the chat model fills the three fields by itself: on the same papers it did as well. The tags it would put stand as guesses, because that was not measured.
- **One set of thresholds for every model** (operator, 2026-12-27: "sono tutti uguali"). They were measured on the local d1-3B; the acceptance run is on the
  hosted model the lab VM uses, and says whether one has to move.
- **What it costs.** One question for the type, one for a new correspondent, one for a date without a cue word, one for each tag in use, the
  thirty most used at most. About a second for a document with five tags on the operator's PC, about 40 seconds on four threads of a laptop's
  processor, most of it the tags, and always after the document can already be found. The questions of one document go in one request, which
  gave the same answers in the spike.
- **How much it reads.** The first 4,000 characters, as Paperless. The spike's longest paper had 1,800, so a long document is not measured.

## 5. The agent

- `document_search` keeps its arguments. Its filters now find the documents, because the fields are full from the first minute.
- The person can say it in chat: "questa è una polizza, mettila con il furgone". It sets the fields as their own hand would.
- Documents that arrive by chat are filled in the same way. A file Aura delivers is not (section 2, point 10): its record does not say whether she
  wrote it or took it from a mail.

## 6. Photographs

In October the operator took pictures out of the list. That stays: a holiday photo is not a document. **A photograph of a paper is one:** when
what Aura reads in a picture is a paper, it stands with the others. The file type filter still finds every picture.

Today a picture, and a scanned page, are turned into a description of at most 160 words with the text in it, not into the page's lines, and sender and
date are read from lines. Scans are measured in the first plan, photographs in the third; where they fall short, a picture of a paper is transcribed
instead. Files already read are not read, and paid for, a second time.

## What goes away

Overview and Processing as pages, the "Suggerimenti" and "Duplicati" buttons in the toolbar (a duplicate is said on the document and when it
arrives), the compact list, the word "indicizzazione" and the pipeline's figures from every page, the raw `new:` and `any "Fattura"`. Their
code goes with them.

## Not in it

- **Of Paperless:** barcodes, archive numbers, zones to read on a form, storage paths, the workflow builder, mail rules for documents,
  permissions on each object, groups, choosing a matching method when a label is made. An office with a scanner needs them, and they are half
  of its menu. The operator was told and did not ask for them.
- File versions (dropped by the operator on 2026-10-17). Nested tags.
- Deleting look-alikes: at 85% Paperless's finder listed 53 pairs, mostly different invoices of one supplier.
- A summary, a chat inside the document, translation: the main chat does them.

## Anti-goals

It has failed, even if it works, if:
- a wrong value is told as sure, or a value the person set is changed;
- a document waits to be searchable because a model is slow;
- the page asks the person to understand matching, models or indexing;
- a person's documents teach, or are seen by, someone else.

## LibreChat, Hermes, Muse

- **LibreChat** (`7e4744a7`) and **Hermes** (`95e707d1a2`): neither has a library of papers with fields. Hermes reads PDFs through a skill, on
  request. Nothing to take.
- **Muse** (seen live on 2026-12-27, Libreria → Documenti): big pictures with the name and one grey line, no filter bar, "Seleziona" as a mode,
  one "…" for each file, the raw files at the bottom of the column. Taken: the pictures, the mode, "File" at the bottom. Muse gives its
  documents no type, sender or tags.

## Approaches

- **A. Paperless-ngx itself, mounted like Gofer.** Exactly it, updated by its authors. 4 GB of disk and 0.7 to 1.3 GB of memory, its own pages
  (32 of 33 controls on a phone are smaller than a finger), and its library would have to be joined to Aura's search. Left by the operator.
- **B. Its behaviour in Aura.** Fields, rules, views, trash, history and the review exist; filling them is missing, and the page. **Chosen by
  the operator.**

## In what order

Three plans, each tried on the lab VM before the next.

1. **Filled in.** First Aura's own text of the invented papers is put through the spike's questions, before any code. Then the pass fills the fields;
   today's pages show them as values, with the guesses as buttons; the other look at "Da controllare"; the agent finds by them. The same day on the lab
   VM settles what `workbook-row-passages` still owes there; its code-set gate and `embedding-burst` stay as they are.
2. **The page.** One page, the open document, the phone, the words, what goes away. **One search over the file's name and its content together:** in the first
   plan's run the search of "Da esaminare" looked in the content alone, and a paper was not found by its own name.
3. **The rest.** Why a file could not be read (the ingest reports only counts today, so this starts there), then its row, and a second try soon after a
   momentary failure: in the first plan's run four papers of 59 waited for the next full pass, up to half an hour, because the hosted embedding had timed out.
   **Electronic invoices are papers** (`.xml`, `.xml.p7m`; operator, 2026-12-30), read with a library: Truelite's `python-a38` first (Apache-2.0,
   Python, where the ingest is), `invopop/gobl.it.sdi` second (Go); whether each opens a signed `.p7m` is checked before choosing. The photographs of papers; the
   link with an end date, under the same switch and longest duration as the public links of a conversation; setting the fields from the chat. If it is
   more than six tasks it is two plans.

## How we know it works

1. **The numbers of the spike hold on the lab VM,** within three papers for each field and with no more than two wrong values for each, on the 59
   invented papers that are not photographs (the three photographs with the third plan), loaded through the cockpit into the operator's own library on the lab VM, as good as empty. Aura reads the text of a paper in her own way, and the
   spike read Paperless's: this is where that shows. If a field misses, it is measured again before the second plan.
2. **The agent, asked twenty questions of the "which documents" kind** ("le fatture di Valdorsa di aprile"), names the right set, with fewer
   calls than on the same library with the fields empty.
3. **A new person,** with the decision model on, loads five of their own papers and finds them filled in, having written only their firm in the profile.
4. On the phone every control is at least 44 px and the paper is on the first screen.
5. A second identity sees nothing of the first: by the tests on a real database, and live with a synthetic one deleted after.

What it will not prove: real papers, until the operator puts theirs in. The invented ones are short and clean, and always carry the sender's
name in letters.
