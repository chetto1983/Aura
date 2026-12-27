# What Relaticle answered

A synthetic CRM and what Relaticle 3.17.0, with `docker/aura-crm` laid over it, answered to a fixed list
of questions about it. The tests of the Go service load the rows, ask the same questions and compare
([spec](../../../../docs/superpowers/specs/2026-12-27-crm-go-design.md), section 9). Everyone in it is
invented, and every address ends in `.example`, `.test` or `.invalid`.

## Record again

From WSL or Linux, with Docker, in about three minutes that do not cross midnight in UTC, in Rome
or in Kiritimati (10:00 UTC):

    bash scripts/crm_oracle.sh record

`bash scripts/crm_oracle.sh new` records only what an installation just born holds (`new.sql` and
`answers/new`), and leaves the rest as it is. `record` records them too.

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

An answer file holds the person's email, their role, the call, its arguments, whether it was an error,
and the answer whole: `structuredContent` and `content` of a tool, `status` and `body` of a REST route. The
text inside `content` is as Relaticle wrote it, the order of the names included. The names around it are
sorted.

## What no call can make, done in SQL on the disposable database

- `created_at`, `updated_at` and `deleted_at` of the records and of their history, spread over four months.
- `users.timezone` of three people. Nothing in Aura sets one, so in use everybody is read as UTC.
- One stage deleted while a deal is on it ("Trattativa 26"). Relaticle refuses that over its API.
- One choice left as an empty text (the payment of "Rossi Srl"), which no call of Aura's leaves.
- `users.password`, emptied.

## Where the Go service is to differ on purpose

The one list is `accepted` in `internal/crm/crmserver/differences_test.go`, each entry with its reason:
a ruling of the plan (R) or a row of the spec's section 8.

| Answers | What differs |
|---|---|
| Every refusal | Its words are ours, in Italian; that both refuse is compared, and of a route the status (R13) |
| `new/*` | Ids are made at each installation: that one stands where one stood is compared |
| `records/schema-*`, `new/schema-*` | Its explanatory sentences are ours (R13, R16), and it offers no condition on a related record's fields (R14) |
| `filters/left-out-*` | Such a condition is refused (R14) |
| `*/*argument-nobody-declared` | An argument the tool does not declare is refused, not ignored (spec, Anti-goals) |
| `records/sort-choice-that-was-moved` | A choice sorts in the order of its options (R10) |
| `filters/search-apostrophe`, `filters/search-apostrophe-of-a-text` | A note says "Parlato con D'Amico" and a task "Chiedere di D'Amico". Relaticle stores the apostrophe as `&#039;` and finds neither; Go finds both (R11) |
| `overview/pipeline-*` | Sums are exact to the cent (R7). Rows of one count go by label (R8) |
| `overview/pipeline-*`, `overview/summary-*`, `records/*`, `filters/*` | No internal id for a person (R23): deals of stages that are gone are one row, "Fase eliminata", and a choice whose option is gone is called "Opzione eliminata" |
| `overview/pipeline-of-a-day-in-rome`, `overview/pipeline-of-the-next-day-in-rome` | The days are the person's (R9); `TestPipelineDaysAreThePersons` says what Go answers |
| `overview/history-of-thirty-one-days` | The history goes further back than 30 days (spec 8) |

## What a replay must not compare too closely

The options of one rank come in no order of their own in a schema: two recordings gave the same two tags one way and
the other. Tags typed together have one rank.

The rows of `aggregate-opportunities-tool` come by falling count, and those of the same count in no order
of their own. Its sums are of floating-point numbers in that same order, so the last digits
(`4273.299999999999`) change from one recording to the next. The stages of `get-crm-summary-tool`, inside
the text, are in the same case.

The names of a record's `custom_fields`, inside the text, come in no fixed order either. Those of a
schema do: it is the order the cockpit shows the fields in.

Two recordings made one after the other on 2026-12-27 were compared, ids and times aside. Of 710 answers
692 were equal. The other 18 differed only in what this section names: 4 pipelines, the stages of 4
summaries, the `custom_fields` of 10 lists. The rows and the structure were equal.
