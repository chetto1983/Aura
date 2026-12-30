# What Relaticle answered

A synthetic CRM and what Relaticle 3.17.0, with `docker/aura-crm` laid over it, answered to a fixed list
of questions about it. The tests of the Go service load the rows, ask the same questions and compare
([spec](../../../../docs/superpowers/specs/2026-12-27-crm-go-design.md), section 9). Everyone in it is
invented, and every address ends in `.example`, `.test` or `.invalid`.

## Record again

From WSL or Linux, with Docker, in about thirteen minutes, the first three of which do not cross midnight in
UTC, in Rome or in Kiritimati (10:00 UTC). In winter it also does not start between 23:00 and 05:42 UTC: the deals are
dated back from the moment of the recording, and before that hour none falls on the Rome day that
`created-on-a-day-in-rome` asks for (seen 2026-12-28):

    bash scripts/crm_oracle.sh record

`bash scripts/crm_oracle.sh new` records only what an installation just born holds (`new.sql` and
`answers/new`), and leaves the rest as it is. `record` records them too.

`bash scripts/crm_oracle.sh scenarios` records only the writes (`scenarios/`), on the `rows.sql` that is
already here, in about ten minutes and at any hour. It first asks four of the recorded questions and stops if one is
answered otherwise. `record` records the scenarios too, on its own new rows. With a prefix, as `scenarios settings-`, it records only the
scenarios whose name begins so and leaves every other file as it is.

The questions and the records are in `internal/crm/oracle/`. Everything here but this file is replaced
together, and only when every question got the kind of answer it expects: records, an empty list or a
refusal, when each operator that Relaticle declares for each field is asked alone, and when the summary
counts differ in the three time zones. Ids and times are new each time; the rest of the diff is what changed.

## What is here

| | |
|---|---|
| `rows.sql` | The rows of the 18 tables Aura uses, as `INSERT` statements in the order of the foreign keys, then the sequences. Inside a table the last id comes first, because Relaticle puts equal records in the order of their ids: a list that forgets to shows it. `activity_log` is the exception, in no order at all (`md5` of the id). Of the saves of one moment Relaticle gives the last id first, and a query that forgets to can get that by luck from either order: from the last id first when it sorts, from the first id first when it reads the index on the moment backwards. No psql command and no session setting: `pool.Exec(ctx, string(file))` loads it into empty tables. Written by the recorder, which loads it back and compares, and not by `pg_dump`, whose version 18 puts `\restrict` and `set_config` in the file. `users.password` is empty |
| `new.sql` | The same tables on an installation just born, before anybody signs in: the workspace's owner, the workspace, 15 fields and 16 options. It has no sections. The seed of a new installation is compared with it |
| `answers/new` | What that installation answers an administrator: the schema of the five kinds, the stages and the fields. Asked of a database the Go service seeded |
| `structure.json` | Columns, primary keys, unique rules, indexes and foreign keys of those tables |
| `recorded.json` | `at`, when the questions started: the clock of a replay. The image, the address the record links start with, the issuer, and the five people with what their tokens say |
| `answers/account` | Who the person is, for administrators and members, with and without a time zone |
| `answers/records` | Lists, order, relations, one record, the schema |
| `answers/filters` | Filters and searches. `each-*` are generated from the schema: one field, one operator, a value that some records have and some do not. `left-out-*` are the filters the Go service refuses on purpose |
| `answers/overview` | Pipeline, summary, history, stages, fields and their options |
| `scenarios` | The writes: `create-*`, `update-*`, `link-*`, `delete-*`, `upsert-*`, `settings-*` and `files-*`, and one question about the settings. The next section |

An answer file holds the person's email, their role, the call, its arguments, whether it was an error,
and the answer whole: `structuredContent` and `content` of a tool, `status` and `body` of a REST route. The
text inside `content` is as Relaticle wrote it, the order of the names included. The names around it are
sorted.

## The scenarios

A scenario is a file of a few calls, played one after the other. Each starts from `rows.sql`, so none depends on
another. A `create-*` one only creates, and reads. A file is

    {"name", "prepare": [SQL], "steps": [{"person", "role", "headers", "call", "arguments", "is_error", "answer", "rows", "bucket"}]}

- `headers` are those sent beside the token and the role: the run and the actor for the agent's calls, none
  for a click in the cockpit or an import. A run's id is written as Aura sends it, `turn-` and a uuid, in
  `X-Aura-Actor-Run-Id`; the history keeps it whole. The recorder's is made up and always the same, so it
  stays as it is and gets no mark. `call` is a tool, or `POST /api/v1/people/upsert`.
- `answer` is as in `answers/`, with one difference: the JSON that a tool writes as text in `content` is here as
  JSON, because the order of its names is not fixed.
- `rows` is what the call changed in the 18 tables, in their order: `{"table", "change": "created" | "changed" |
  "deleted", "id", "before", "after"}`. A row made or taken away has its columns without the null ones, a changed
  one only the columns that changed. Rows with a number for an id come in the order they were written, the others in that of
  their content, since ids made in one millisecond are in no order.
- `bucket` is what the call changed in the bucket of the files, which each scenario finds empty: `{"change", "key", "size",
  "type"}`. Relaticle keeps the files there, as compose.yaml has it do, in a Garage of the recorder's own.
- A `files-*` scenario also uses the signed links, which go without a token: `PUT /mcp/uploads/…` and `GET /media/…`. The
  call has the marks of the last link that was answered for that address. Of a file read, the headers that reach the
  browser are kept.
- `prepare` is SQL to run after `rows.sql`: two scenarios need what no call of Aura's can make, encrypted
  fields and a user outside the workspace.

What is new at every run has a mark in its place (`internal/crm/crmtest/names.go`, which a replay is to use too):

| Mark | |
|---|---|
| `<id 1>`, `<uuid 1>` | An id made in the scenario, numbered as it first appears: in the answer, then in the rows, the names of an object in alphabetical order. In a later step's arguments the replay puts its own id |
| `<noteables 1>` | The same for a table that counts its rows |
| `<now 0000-00-00T00:00:00Z>` | The time of the step, in the form it was written in. `<step 1 …>` is that of an earlier step |
| `<upload 1>`, `<object 1>` | What `create-upload-url` calls a file still to come, and the name of one in the bucket |
| `<now+1800 …>`, `<now+300 …>`, `<signature>` | Until when a link opens a file or takes one, and what signs it. In a call, `<expires>` and `<signature>` are those of the link that was answered, and `<another signature>` has its last character changed |
| `<file pdf>`, `<base64 of pdf>` | A file of `internal/crm/crmtest/samples.go`, made there and never kept here |
| `<encrypted>` | A value kept encrypted, with a key that was thrown away |

Two recordings are the same byte for byte. Relaticle runs without the worker that an installation has: the queue is
looked at after each call, and holds only a job of the chat and the notice to the person a task is assigned to. Both
were done by hand once, and changed none of the 18 tables.

## What no call can make, done in SQL on the disposable database

- `created_at`, `updated_at` and `deleted_at` of the records and of their history, spread over four months.
- `users.timezone` of three people. Nothing in Aura sets one, so in use everybody is read as UTC.
- One stage deleted while a deal is on it ("Trattativa 26"). Relaticle refuses that over its API.
- One choice left as an empty text (the payment of "Rossi Srl"), which no call of Aura's leaves.
- `users.password`, emptied.

## Where the Go service is to differ on purpose

The one list is `accepted` in `internal/crm/crmserver/differences_test.go`, each entry with its reason:
a decision (R and W, `docs/superpowers/specs/2026-12-27-crm-go-rulings.md`) or a row of the spec's section 8.

| Answers | What differs |
|---|---|
| Every refusal | Its words are ours, in Italian; that both refuse is compared, and of a route the status (R13) |
| `new/*` | Ids are made at each installation: that one stands where one stood is compared |
| `records/schema-*`, `new/schema-*` | Its explanatory sentences are ours (R13, R16), its example of a phone number is one that exists (W9), and it offers no condition on a related record's fields (R14) |
| `filters/left-out-*` | Such a condition is refused (R14) |
| `*/*argument-nobody-declared` | An argument the tool does not declare is refused, not ignored (spec, Anti-goals) |
| `records/sort-choice-that-was-moved` | A choice sorts in the order of its options (R10) |
| `filters/search-apostrophe`, `filters/search-apostrophe-of-a-text` | A note says "Parlato con D'Amico" and a task "Chiedere di D'Amico". Relaticle stores the apostrophe as `&#039;` and finds neither; Go finds both (R11) |
| `filters/phone-34-with-zero` | A filter reads a phone as a write does, a zero in brackets included (W26) |
| `overview/pipeline-*` | Sums are exact to the cent (R7). Rows of one count go by label (R8) |
| `overview/pipeline-*`, `overview/summary-*`, `records/*`, `filters/*` | No internal id for a person (R23): deals of stages that are gone are one row, "Fase eliminata", and a choice whose option is gone is called "Opzione eliminata" |
| `overview/pipeline-of-a-day-in-rome`, `overview/pipeline-of-the-next-day-in-rome` | The days are the person's (R9); `TestPipelineDaysAreThePersons` says what Go answers |
| `overview/history-of-thirty-one-days` | The history goes further back than 30 days (spec 8) |

Of a scenario the entry names the step (`scenarios/create-tags#07`).

| Steps | What differs |
|---|---|
| Every refusal | Its words are ours, and say every wrong field at once (R13, W23) |
| `create-task-due-in-three-time-zones` | A day without an hour is midnight UTC, whoever writes it (W6) |
| `create-date`, `create-date-time#08` | A day is written year first, `2026-12-31`, and no other way (W7) |
| `create-name-kept`, `create-title-kept#02`, `create-name-with-blanks-then-found` | A name has no blanks at its edges, so it is found, and one of blanks alone is refused (W8) |
| `create-phones-refused#01`, `#13` | Two numbers written with a zero in brackets are read (W9) |
| `create-phones-refused#02`, `#03`, `#04`, `filters/phone-has-any-without-prefix` | A number written without its country code is Italian, when it is written and when it is looked for (W61) |
| `create-note-from-*`, `create-task-from-text` | Rich text is Go's own: the attributes in another order, loose text in a paragraph, a `div` and what else a browser puts on a line of its own as a paragraph (W28, W38), `noopener` on a link that opens another window, no style on an image, an address with its scheme in small letters (W10); a number or a yes becomes its text (W25) |
| `create-company-owner#04`, `create-person-company#03` | An empty reference is none (W14) |
| `create-tags` | Tags are trimmed, are texts, and one written in other letters is the same tag (W15) |
| `create-with-fields-that-are-not-there`, `create-task-assignees#10` | An argument or a field that is not there is refused, not ignored (W17) |
| `create-encrypted` | An encrypted field is not written from here (W18) |
| `create-number#06`, `create-number-refused#07` | A whole number is exact (W19) |
| `create-emails-of-somebody-else#02` | An email in other letters is the same email (W20) |
| `create-emails-twice-in-one-list#02` | An email twice in one list, in other letters, is kept once, the first as written (W32) |
| `create-toggle`, `create-checkbox`, `create-company-every-field` | A yes in the history is written "Sì" (W22) |
| `create-currency` | An amount in the history is written in full, not as `1.0E+15` |
| `update-arguments-nobody-declared`, `delete-with-arguments-nobody-declared` | An argument the tool does not declare is refused, not ignored (W17) |
| `update-a-name-to-empty` | A name or a title is never emptied (W8) |
| `update-with-the-same-values#02` and after | A name is trimmed, so it is the one there is and nothing is saved; the steps after it show that name and, until something else changes, the old moment (W8). A tag keeps the option's own name (W15) |
| `update-a-task-to-done#02` | A day without an hour is midnight UTC (W6) |
| `update-company-of-a-person#07`, `update-company-owner#04` | An empty reference is none (W14) |
| `update-emails#05` | An email in other letters is the same email (W20) |
| `update-a-deal-through-the-stages#04`, `#06` | A stage that is gone is not called by its id (R23) |
| `update-every-field-of-a-company`, `update-every-field-to-null` | A yes in the history is written "Sì" (W22) |
| `update-links-of-a-note#01`, `#02`, `update-links-of-a-task#01` | Links removed at once are written by the name of what was linked (W24) |
| `link-removed-from-a-deleted-record#01` | A link to a deleted record can be detached (W16) |
| `upsert-an-owner`, `upsert-keeps-what-the-file-lacks#02` | A row that names an owner is refused, not saved without it (W17) |
| `upsert-a-value-of-two-records` | A second record cannot take an email in other letters, so the row finds one and nothing is asked (W20); `TestOldDuplicatesAsk` has the question |
| `upsert-clashes-with-another-record#03` | An email in other letters is the same email (W20) |
| `upsert-merges-past-the-limit#02` | A list that a merge made longer than its limit may be saved again (W11) |
| `upsert-merges-past-the-limit#05`, `create-phones-refused#14`, `create-links-refused#14` | A phone and a link field hold up to five values (W70) |
| `upsert-without-the-matched-field-in-the-body#05`, `#06` | The value a row is matched on is always kept, so the same row finds its record again (W12) |
| `files-*` with `create-upload-url` | A file has its row from when it is announced, and its place in the bucket from when its bytes come: nothing is ever in the bucket without a row, and there is no `tmp/`. The row it ends with is Relaticle's |
| `files-exchanged-in-a-note`, `files-in-a-task#04`, `files-taken-out-of-a-note` | A file its text no longer links is pending again for a day, and opens; a save never touches the bucket (W59, W60) |
| `files-uploaded-twice` | A link to upload takes one file, once. `upload-file` asked again answers the same file |
| `files-finished-by-another-person#03`, `files-of-another-person#02` | A file that no text links yet is of who uploaded it |
| `files-finished-under-another-name#03`, `files-names-of-another-type` | A name ends as those of the files that can be attached, in one call too |
| `files-names#25`, `#29`, `files-names-in-three-steps` | A name is kept whole, and `suggested_markdown` shows it as it is |
| `files-read-links#12`, `#14`, `files-content-refused#13` | A link has its two parameters once each; without a good signature the answer is 403, whether the file is there or not; an empty file is 422 |
| `files-asked-at-another-address#04`, `#05` | What is kept has the CRM's own address, whichever it was asked at. The signed links of an answer have the caller's |
| `files-pictures-in-html#07`, `#08` | A picture keeps its attributes in their order, without a style (W10) |
| `files-in-a-note#12` | The history of one record is all of it (spec 8) |
| `files-with-an-argument-nobody-declared` | An argument the tool does not declare is refused (W17) |

`crm_oracle.sh back` asks both servers about records that Go wrote, where more shows than the recorded
rows hold. Those differences are `onTheWayBack` in `internal/crm/crmserver/way_back_differences_test.go`:

| Answers on the way back | What differs |
|---|---|
| Searches | Go reads a formatted text as words: it does not find what only its markup or its escapes hold (`039` of an apostrophe), and finds what they hide. A kind cut at twenty then shows others at its end (R11) |
| `get-crm-summary-tool` | Sums are exact to the cent (R7) |
| History of a note or a task | A formatted text keeps its words apart: `forte link`, not `fortelink` (W56) |
| History of a company | A plain text is shown as it was written, tags and all (W57) |
| Schema of companies | Tags of one rank come in no order |

## How a replay compares a scenario

The replay (`TestReplayCreates`, `-Updates`, `-Links`, `-Deletes`, `-Upserts`, `-Settings`, `-Files`) starts each scenario from its own copy of `rows.sql`, sets the clock one second later
at each step, and puts its own marks. Marks are compared by pairs: what matters is that the id in one place is the id in the
other place, not the number it got. A scenario of a task still to be written stands in `scenariosNotYet`, by name and task.

## What a replay must not compare too closely

`rows.sql` is loaded from the last id to the first, and two orders in the scenarios are only that of the load: the
history lines of several links that one update takes away (`update-links-of-a-note` #1 and #2, `update-links-of-a-task`
#1), and the `matches` of a 409. Compare them without order. The Go service writes the links by the name of the linked record and
then its id, and the matches from the oldest record (W24).

The options of one rank come in no order of their own in a schema: two recordings gave the same two tags one way and
the other. Tags typed together have one rank.

The rows of `aggregate-opportunities-tool` come by falling count, and those of the same count in no order
of their own. Its sums are of floating-point numbers in that same order, so the last digits
(`4273.299999999999`) change from one recording to the next. The stages of `get-crm-summary-tool`, inside
the text, are in the same case.

The `workspace_members` of `who-ami-tool` come in no order of their own: the same rows gave them one way and,
an hour later, the other.

The names of a record's `custom_fields`, inside the text, come in no fixed order either. Those of a
schema do: it is the order the cockpit shows the fields in.

Two recordings made one after the other on 2026-12-27 were compared, ids and times aside. Of 710 answers
692 were equal. The other 18 differed only in what this section names: 4 pipelines, the stages of 4
summaries, the `custom_fields` of 10 lists. The rows and the structure were equal.
