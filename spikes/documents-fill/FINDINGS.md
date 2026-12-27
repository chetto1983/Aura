# Which arm fills a document's type, sender, date and tags — 2026-12-27

| Field | Verdict | Decides first | Then | Left empty |
|---|---|---|---|---|
| Type | **PARTIAL**, the strongest of the four: no wrong type in 62, against 7 for the dumb baseline; held out, but on invented papers only | d1-3B over a starter list, **names only** | nothing needed | below 0.8 |
| Sender | **PARTIAL**: with the owner's name told, the model and a hand-written rule both name 61 of 62; the model alone also stays silent on the unreadable one | a known sender's name written at the top of the document | the rule: the first firm at the top that is not the archive's owner. The model is not needed on these papers; it is the check to try on real ones | when the text has nothing to read |
| Date | **PARTIAL**: the model adds 7 documents of 62 to a rule, none wrong | the date after its cue word ("Data fattura", "Emessa il", place and date of a letter) | d1-3B among the dates found | below 0.5; the other dates are offered |
| Tags | **PARTIAL**: the model beats the dumb rules by two or three documents of 33 | d1-3B, one yes/no per tag in use | nothing proven | below 0.9 |
| Learning from confirmed papers, as Paperless does | **PARTIAL**: not needed to start from empty; not tested where it could matter, on a person's own types | — | if it is wanted, logistic regression does what the MLP does | below 0.7 for the type |

**A pass of these arms got type, sender and date all right on 66% of the arrivals, with something wrong on 2%.
Paperless's way got 37% and 48%.** The first papers came out no worse than the last ones, because nothing in
the pass needs examples. The Paperless figures come from a re-implementation, retrained after every paper, with this spike's date finder. The passes were put
together after the tables were seen, so read this as a summary and not as a held-out result.

## Protocol

- **Documents.** 62 of the 69 invented papers of the Paperless study (batches A 29, B 27, C 6), with the text
  Paperless extracted. Batch X stays out: three files are copies of a filed invoice, which would give the answer
  away, and four have no usable text or no truth. One of the 62 is an upside-down scan read as gibberish.
- **Prequential.** Documents arrive one at a time in ten seeded orders, starting from nothing. Each is filled
  before its truth is confirmed, then joins the known ones. An eleventh order follows the papers' dates.
- **Scoring.** Right, wrong, or left empty. A label nobody had used yet and left empty counts as empty, not as right
  (the Paperless study counted it right).
- **Thresholds.** The value that maximises `right − 5 × wrong` on batch A in seeds 6–10, reported on batches B and C
  in seeds 1–5. In "all 62" each half gets the threshold chosen on the other half. The rule was written before any
  prediction (`frozen.json`).
- **What a percentage weighs.** Five orders of the same 33 documents are not 165 documents. An arm that does not
  learn gives the same answer in every order. One document is 3 points on B+C and 1.6 points on all 62.
- **Decision model.** `d1-3B-Q4_K_M` on llama.cpp `server-cuda-v1.1.1`, `/v1/systemone`, one question per request, `<` broken
  as `internal/decide` does. Repeating a request gave the same answer, and so did eight questions in one request.
- **Wordings.** After a smoke on ten batch-A papers "none of these" took most of the probability while the best named
  option was right. Six wordings per question, and two ways of showing a date, were compared **on batch A only** and one was kept before B and C were asked.
- **Learners.** The same bag of words for all three: Italian stems, words and pairs, `min_df` 1%, balanced classes.
  The MLP is scikit-learn 1.9.1's, set as in Paperless. Naive Bayes and one-vs-rest logistic regression are written out in
  numpy (`learners.py`), with nothing that needs a library in Go. Check against the study (train on A, guess B): type 26 of 27
  in both, sender 20 against 21 truly right.

All tables, with every threshold, the wordings and the date order, are in `results/tables.md`; the times are in `results/timing.jsonl`.

## Type

Right / wrong / left empty, in %.

| Arm | Threshold (from A) | B+C | All 62 | 0–5 confirmed | 6–10 | 11–20 | 21–40 | 41+ |
|---|---:|---:|---:|---:|---:|---:|---:|---:|
| (a) type's name in the text | — | 79 / 9 / 12 | 81 / 11 / 8 | 83/10/7 | 80/8/12 | 78/18/4 | 81/10/9 | 81/10/9 |
| (b) MLP, Paperless's own 0.3 | 0.3 fixed | 82 / 8 / 10 | 79 / 12 / 9 | | | | | |
| (b) MLP | 0.8 | 64 / 3 / 33 | 63 / 3 / 34 | 23/23/53 | 36/0/64 | 58/4/38 | 63/0/37 | 83/0/17 |
| (b) logistic regression | 0.7 | 72 / 4 / 24 | 72 / 3 / 25 | 30/27/43 | 44/0/56 | 64/4/32 | 76/0/24 | 90/0/10 |
| (b) naive Bayes | 0.95 | 56 / 5 / 39 | 61 / 5 / 34 | 20/30/50 | 36/0/64 | 56/12/32 | 63/1/36 | 79/0/21 |
| (c) d1, described list | 0.4 | 82 / 6 / 12 | 84 / 3 / 13 | 97/0/3 | 88/0/12 | 86/8/6 | 79/1/20 | 83/5/12 |
| **(c) d1, names only** | 0 | **97 / 3 / 0** | **97 / 2 / 2** | 97/0/3 | 100/0/0 | 98/0/2 | 95/3/2 | 97/2/1 |
| (d) three nearest, vote | 0.95 | 32 / 0 / 68 | 35 / 0 / 65 | 7/0/93 | 16/0/84 | 22/0/78 | 37/0/63 | 51/0/49 |
| (e) logistic regression, else d1 names | 0.95, 0 | 95 / 5 / 0 | 95 / 3 / 2 | | | | | |

- **Use 0.8, not the threshold in the table.** No paper here has a type outside the list, so the rule sees no reason
  to abstain. With the true type taken off the list, d1 with names still gave a wrong type to 20 papers of 62 at 0.3,
  9 at 0.4, 3 at 0.5 and none from 0.7 up. Counting that probe, batch A alone picks names only over descriptions (score 27 against 25)
  and 0.8. **On B+C that gives 28 right, 0 wrong, 5 empty of 33**, and no wrong type with the true one missing. The probe was added
  after the first tables; the choice used batch A only.
- **It beats the dumb baseline**: over the 62, 55 / 0 / 7 against 50 / 7 / 5. It was right on five papers where the name in the text was
  not, and never the reverse. The baseline's errors are payslips ("Firma per ricevuta" gives Ricevuta) and letters about a
  contract or a policy.
- **The descriptions hurt.** At the threshold batch A picks for it (0.6) the described list gives 24 / 0 / 9 on B+C. This is the opposite of what the mail spec
  measured for labels, where names alone were poor. Ordinary type names explain themselves; a person's own mail labels
  do not.
- **At 0.8 it leaves every letter empty**: all six, with "Lettera" as its first choice each time, and the upside-down scan. Logistic regression at 0.7 behind it takes the type
  from 89% to 93% right, with 1% wrong: two or three papers, within noise.
- Thirteen options put the type in the model's "11 or more" bucket. A shorter or longer list may need another threshold.

By how many confirmed papers carried that very type (0, 1, 2, 3–4, 5+): the MLP at its threshold is right on 0, 52, 57, 69 and 85%,
logistic regression on 0, 52, 77, 89 and 92%, d1 with names on 98, 95, 97, 98 and 96%.

## Sender

| Arm | Threshold (from A) | B+C | All 62 | 0–5 confirmed | 6–10 | 11–20 | 21–40 | 41+ |
|---|---:|---:|---:|---:|---:|---:|---:|---:|
| **(a) a known name in the text** | — | 69 / 1 / 30 | 73 / 1 / 27 | 23/0/77 | 48/4/48 | 64/2/34 | 73/0/27 | 96/0/4 |
| (b) MLP, Paperless's own 0.3 | 0.3 fixed | 59 / 22 / 19 | 60 / 21 / 19 | | | | | |
| (b) MLP | 0.9 | 40 / 2 / 58 | 46 / 2 / 53 | 10/13/77 | 20/4/76 | 34/0/66 | 44/0/56 | 70/0/30 |
| (b) logistic regression | 0.8 | 34 / 3 / 63 | 45 / 3 / 53 | 17/27/57 | 20/4/76 | 34/0/66 | 42/0/58 | 66/0/34 |
| (b) naive Bayes | 0.95 | 32 / 5 / 63 | 38 / 4 / 58 | 13/27/60 | 20/8/72 | 34/0/66 | 33/2/65 | 57/0/43 |
| (c) d1 over all known senders | 0.3 | 67 / 1 / 32 | 70 / 3 / 27 | 20/17/63 | 48/8/44 | 62/2/36 | 70/1/29 | 93/0/7 |
| (c) d1 over the senders of the 5 nearest | 0.5 | 39 / 0 / 61 | 47 / 1 / 52 | 17/3/80 | 32/4/64 | 40/2/58 | 47/1/52 | 63/0/37 |
| (d) three nearest, vote | 0.9 | 40 / 0 / 60 | 45 / 0 / 55 | 10/0/90 | 24/0/76 | 34/0/66 | 46/0/54 | 65/0/35 |
| rule: the first piece of text | — | 85 / 15 / 0 | 87 / 13 / 0 | 97/3/0 | 92/8/0 | 94/6/0 | 79/21/0 | 88/12/0 |
| rule: the first firm, owner unknown | — | 55 / 45 / 0 | 58 / 42 / 0 | 63/37/0 | 60/40/0 | 54/46/0 | 54/46/0 | 62/38/0 |
| **rule: the first firm, owner told** | — | 97 / 3 / 0 | **98 / 2 / 0** | 100/0/0 | 100/0/0 | 100/0/0 | 97/3/0 | 98/2/0 |
| (d) d1 picks the piece, owner unknown | 0.4 | 76 / 18 / 6 | 55 / 13 / 32 | 47/13/40 | 76/4/20 | 62/14/24 | 45/18/37 | 58/10/32 |
| **(d) d1 picks the piece, owner told** | 0.4 | 97 / 0 / 3 | **97 / 0 / 3** | 97/0/3 | 100/0/0 | 100/0/0 | 94/0/6 | 97/0/3 |

- **From an empty list the sender can be named from the first paper**, by either of the last two "owner told" arms: 61 of 62.
  They differ on one document, the upside-down scan, where the rule proposes gibberish and d1 stays silent.
  One paper is within noise: neither beats the other. By "baseline or drop" the model has not earned its call here, and
  has not lost either. Where the two name the same piece, 57 of 62, neither was ever wrong.
- **The archive's owner must be known.** Told, d1 is right 97% of the time. Not told, it is wrong 13 to 18% of the time and loses even
  to "take the first piece of text". The trap was real: the joinery's name is on every paper, and it issues four of them.
- **The rule is flattered by the corpus**, and was written after seeing its layouts. Every paper here has the sender's full name as text at the top. It has no answer for
  a logo-only letterhead, and there d1 has no line to choose either.
- **Picking among known senders is where d1 is weakest**: 29% wrong with no threshold, because it prefers a known name to
  "none of these". Narrowing the list with similar documents, as Paperless's AI path does, loses the right sender more
  often than it helps.
- **The known name's only errors** (2 of 310) are bank statements whose movements name a customer. Looked for in the first eight
  pieces only, it made none. That fix was found after seeing the errors.
- **The proposed name needs a tidy-up.** 56 of the 61 right pieces are the name and nothing else; five carry words around it
  ("Elaborato da Studio Paghe Orsenigo"). The 15 senders came in 17 spellings, so a new name must be compared with the
  known ones without case and legal form.

## Date

The date does not depend on what was confirmed, so these are counts over the 62 papers. The true date is among the dates found in
61 of them.

| Arm | Right | Wrong | Empty |
|---|---:|---:|---:|
| (a) the first date | 45 | 16 | 1 |
| Paperless itself, as the study measured it live | 41 | 21 | 0 |
| rule: the date after its cue word | 40 | 0 | 22 |
| (b) d1 among the dates, at 0.5 | 34 | 0 | 28 |
| **(e) cue word, else d1 at 0.5** | **47** | **0** | **15** |

- With no threshold d1 is right on 88% of B+C and wrong on 9%, against 76 and 21 for the first date.
- **The way a date is shown matters more than the wording.** With 45 characters around each date d1 picked the end of the billing period;
  with the date's own line and the date in square brackets, batch A went from 22 to 25 right of 29.
- **Left empty:** five payslips, four bank statements, three delivery notes, two policies and the unreadable scan. In eight of them d1's first
  choice was wrong or there was none; in the other seven it was right but unsure. Offer the dates found as buttons.
- **The 0.5 is pooled over few and many dates.** With two options d1 is right on 17 of 20 and with three to five on 17 of 37, the rest empty,
  none wrong. With eleven or more (the bank statements) it never reaches 0.5, though its first choice is right on all four.
- The cue words were written after reading part of the corpus, so the rule's 40 is an upper bound.

## Tags

A tag can only be given once a confirmed paper carries it. Counts on B+C over five orders: 65 tags due, 11 of them on a tag nobody
had used yet.

| Arm | Threshold (from A) | Found | Missed | False | Documents exactly right |
|---|---:|---:|---:|---:|---:|
| never a tag | — | 0 | 54 | 0 | 61% |
| (a) tag's name in the text | — | 18 | 36 | 0 | 72% |
| (b) MLP | 0.95 | 21 | 33 | 5 | 72% |
| (b) logistic regression | 0.95 | 13 | 41 | 3 | 67% |
| (b) naive Bayes | never sure enough | 0 | 54 | 0 | 61% |
| **(c) d1, described tags** | 0.9 | 31 | 23 | 0 | **79%** |
| (c) d1, names only | 0.8 | 31 | 23 | 0 | 79% |
| (d) three nearest, vote | 0.7 | 29 | 25 | 4 | 76% |
| (e) nearest or d1 | 0.9 | 41 | 13 | 3 | 84% |

- d1 over the name in the text is 79 against 72%: two or three papers of 33. The combination with the neighbours is one or two
  papers more and brings three false tags. Both are within noise.
- Descriptions made no difference at the chosen thresholds.

## Is a light learner as good as Paperless's network?

**Yes for logistic regression, within noise.** All 62, right / wrong / empty:

| | MLP | Logistic regression | Naive Bayes |
|---|---:|---:|---:|
| Type | 63 / 3 / 34 | 72 / 3 / 25 | 61 / 5 / 34 |
| Sender | 46 / 2 / 53 | 45 / 3 / 53 | 38 / 4 / 58 |
| Tags found / false | 21 / 5 | 36 / 6 | 0 / 0 |
| Training on 29 papers | 0.46 s | 0.19 s | 0.002 s |
| Size on disk | 4.8 MB | 0.5 MB | 0.5 MB |

Logistic regression is not behind the network on type or tags and is level on sender. Naive Bayes is weaker. **It needs no stemmer and no
stop words either**: on plain lowercased words it gives 73 / 3 / 24, 45 / 3 / 53 and 39 / 6. So if learning is wanted, it can run
in Go with no Python service and no dependency.

**On this evidence it is not needed to start.** On type it makes fewer errors than the name in the text (72 / 3 / 25 against
81 / 11 / 8) but loses to d1; on sender it loses to the known name, on tags to d1. It was not tested where it could matter: a type
of the person's own whose name says nothing, which this corpus does not contain.

## Time and calls

- **GPU of this PC (4 GB), median per question:** type 110 ms, sender piece 176 ms, choice among all known senders 228 ms, date 199 ms,
  one tag 147 ms. Embedding a document for the neighbours: about 80 ms.
- **Four CPU threads of the same PC**, four papers, the machine shared: type 4.8 s, sender piece 9.0 s, date 5.4 s, one tag 6.7 s.
- **Calls per document** in the recommended pass: one for the type, one for the date when no cue word is found (21 papers of 62), one
  per tag in use. With five tags that is 6 or 7 calls: about 1 s on this GPU and about 40 s on the CPU. **Most of it is the tags.**

## What this does not show

- **Real papers.** These are 62 invented, clean, short ones from one author, in one language, with one layout per sender and
  the sender's name always written out. The numbers compare arms; they do not predict the operator's results.
- **Independent evidence.** The two halves share senders and layouts, so a threshold chosen on one half is not tested on new ones. A
  difference of one or two papers means nothing here.
- **A neutral starter list.** It was written before reading the texts but after reading the manifest with its nine types. Its Fattura description
  names bills and fees, as the truth does. All nine types are on the list. The tag descriptions were written the same way.
- **Long documents.** The longest text is 1,800 characters. The state was never cut.
- **A person's own types and many tags**, an owner with several names, or a private person instead of a firm.
- **An appliance.** The CPU figures are four threads of a laptop processor, not a mini PC.
- **Aura's own extraction.** Every arm read Paperless's text, whose lines join two columns. Aura's text will cut differently, and the
  sender rule and the date's cue words depend on lines.
- **Hourly training.** The learners were retrained after every confirmation, which favours them.

## Repeat it

In WSL: `extract_texts.py` through the study container's Django shell into `D:/tmp/documents-fill/texts.json` · `embed.py` ·
`learn.sh <mlp|nb|lr> <seed>` · `serve.sh gpu` · `decide_arm.py <kind>` (saves after every answer, resumes) · `serve.sh stop` · `report.py`.
