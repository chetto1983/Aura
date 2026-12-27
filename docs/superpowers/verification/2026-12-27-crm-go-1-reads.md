# The CRM in Go, part 1: the runs on the lab VM

- **Plan:** `2026-12-27-crm-go-1-reads.md`, closed and read from git. **Spec:** `docs/superpowers/specs/2026-12-27-crm-go-design.md`.
- **How:** Aura `lab-547c2f7a1` left as it was; only the sidecar named in each part is swapped, with
  `scripts/lab_vm_deploy.sh`, and the published one put back afterwards. The cockpit in the operator's Chrome, a real model.

## Task 1: the memory on the shared foundation (2026-12-27, `4a4c163a4`)

| What was done | What happened |
|---|---|
| `lab_vm_deploy.sh memory` | healthy after 58 s in all; `aura` and `aura-ingest` not restarted, the lab's two compose files of the other session byte for byte the same |
| "Ricorda questo fatto…" with the new sidecar | remembered |
| a token with a false signature, Aura running | 401 with the metadata address |
| the same token with Aura stopped | 503 with `Retry-After: 5` and no challenge; one line in the log |
| the same token with Aura back | 401 again |
| the fact asked in a new chat after Aura's restart | recalled, then forgotten on request, and a second look found nothing |
| `memory-back` | the published image, healthy; Aura not restarted |

Memory in use: 11 MiB just started, 16 MiB after these calls, against 13.5 MiB of the published image.

**It does not prove** that a call which meets the 503 is repeated: Aura's client does not resend it, that call fails and the
next one works. Nor a token from a second issuer, which only the tests cover.

## Task 2: a person signed in by the Go service (2026-12-27, `757eebb13`)

Relaticle's answers were recorded on the workstation: 710 questions, `internal/crm/testdata/relaticle/`. On the VM the Go
service took the name, port and database of `aura-crm`; Aura `lab-c895c2b12`, restarted once each way.

| What was done | What happened |
|---|---|
| `lab_vm_deploy.sh crm` | healthy, Aura healthy after its restart, 74 s in all; the other session's compose files the same |
| "Chi sono nel CRM?" with a real model | name, email, "Amministratore" and the one colleague, right, in two steps |
| the tables afterwards | 46 companies, 84 people, the 208 migrations of Laravel, their last change before the swap; one row in the service's own `aura_crm_migrations` |
| `crm-back` | Relaticle healthy; the cockpit's account, summary and lists answer |

| | Relaticle | Go service, `who-ami-tool` only |
|---|---|---|
| Memory | 137 MiB, one of three containers | 5.4 MiB |
| Image | 1.97 GB | 38.4 MB |

On the workstation, `crm_oracle.sh back`: a person whom the Go service met first signs in to Relaticle with the same id and name.

**It does not prove** the sign-in of a person new to the CRM on the VM (both identities were known), nor memory under load.

## Tasks 3 and 4: lists, records, filters and search (2026-12-27, `0893791ff`)

One run for both, on Aura `lab-2a6a6aa1e`, with the 220 synthetic records marked `[aura-misura]`. On the workstation the
replay of Relaticle's recorded answers gives 123 records of 123 and 525 filters of 525, less the differences listed in
`internal/crm/crmserver/differences_test.go`.

| What was done | What happened |
|---|---|
| every page of the five lists read through the cockpit on Go, then on Relaticle | 40 companies, 80 people, 60 deals, 20 tasks, 20 notes: the five digests equal, order included |
| the CRM's page in the operator's Chrome: contacts, companies, a company with its deals, tasks and notes, the board of deals, "Le mie attività", the search "lecco" | as on Relaticle; the home of the CRM waits for Task 5 |
| a filter with a field that does not exist | refused in Italian, with the names it accepts |
| three questions to Aura with a real model, in one message | answered in 15 s; seven CRM calls, none refused |

The filters the model wrote: `stale_days ≥ 30` with the stage not in the two closed ones; `name contains Lecco`, then
`company in [eight ids]`; `assigned_to_me = true` with the status not completed, and the same without the person when the
first gave nothing.

| Through the cockpit, median | Relaticle | Go |
|---|---|---|
| Lists | 200 to 320 ms | 31 to 39 ms |
| Account | | 33 ms |
| Search | | 38 ms |

Memory in use after the run: 9.2 MiB.

**It does not prove** the speed with a real team's records (Task 6), nor the fixes that the review of Task 4 asked for,
which run on the VM with Task 5.

## Task 5: pipeline, summary, history and settings (2026-12-27, `b96b8d257`)

On the published Aura (`43814a0ef`), which was not restarted: the Go image was put in place with the module off, and the module
switched on from Aura. This image also holds the seed of a new installation, which on this database writes nothing.

Relaticle's answers to 51 questions were kept an hour before: summary, pipeline, account, three searches, five schemas, 20 records
and 20 histories. The same 51 on Go:

| Answers | Compared |
|---|---|
| 20 records, 3 searches | equal |
| 20 histories | equal but for the clock: the same moment, written in Italian time and not in UTC |
| summary, account | equal but for the time zone they name |
| pipeline | the same rows and sums; stages with the same number of deals come in another order |
| 5 schemas | the explanations are ours, and the conditions on a related record's fields are not there |

All are in the list of accepted differences.

| What was done | What happened |
|---|---|
| the overview, the board, a company with its history, in the operator's Chrome | stages in order with their colours, counts and amounts; the history says who, when and what |
| "Com'è la pipeline nel CRM? E chi ha cambiato qualcosa oggi sull'azienda Automazioni Bergamo 37?" with a real model | right on both, in three CRM calls, none refused; it says 15:55, the Italian hour, where Relaticle would have given 14:55 |
| the module off, then Relaticle back in place | the Go service ends by itself with 0; Relaticle's container ended with 137 |

| Through the cockpit, five calls, median (lowest and highest) | Go | Relaticle, lowest and highest |
|---|---|---|
| Companies, one page | 28 ms (26-32) | 192-1169 |
| Opportunities, one page | 27 ms (24-31) | 301-335 |
| Pipeline | 24 ms (24-29) | 216-334 |
| Search | 38 ms (35-45) | 197-570 |
| Stages | 32 ms (29-41) | 329-544 |
| Summary | 27 ms (24-29) | 411-1128 |
| Schema of opportunities | 25 ms (22-26) | 449-1341 |
| History of a deal | 27 ms (26-34) | not measured |

Memory after the run: 11.4 MiB. From the switch to the first answer: 30 s, of which about one is the service's own start; the
rest is Aura's, and the target of 15 s is missed. It is looked at before the cutover.

**It does not prove** a history written by Go, nor one with more than a creation in it: the synthetic records were never edited.

## Task 6: an empty installation, the live tests, a larger size (2026-12-27)

**An empty database** seeded by Go answers the nine questions recorded from a Relaticle just born, and its rows are the same, ids and
the owner's password aside: the workspace, 15 fields, 16 choices, all in Italian. Eight seeds at once make one workspace. A database
of an older Relaticle is refused and left as it was.

**The live tests of `internal/webauth`** that only read run on both servers: refusals, two first calls racing, roles, Italian. CI runs them
as a second step of the same job.

**20,000 companies, 50,000 people, 10,000 deals, 5,000 tasks, 20,000 notes of 2 KB, 200,000 rows of history,** on the workstation,
through the service's own HTTP handler, median of five calls; the range is over four runs, on a machine others were using.

| Call | Best run, ms | Range, ms |
|---|---|---|
| Companies, one page | 21 | 21-76 |
| People, one page | 48 | 48-178 |
| Deals, one page; sorted by amount | 17; 25 | 15-78 |
| One company with its relations | 3 | 3-11 |
| Pipeline; stages; summary | 23; 30; 38 | 23-133 |
| History of a company; everybody's | 3; 26 | 3-60 |
| **Search** | **1230 to 2250** | 1207-3913 |

A page of a list reads its whole table to say how many records there are, which at this size still takes under 70 ms. Search reads five
tables whole. Trigram indexes, tried by hand, bring a rare word to 295-776 ms and leave a common one where it was, with notes written ten times slower:
not added.

Eight people searching at once hold a pool of four connections, which is what a machine with four cores gets, and a ninth person's list of
companies goes from 20 ms to between 1 and 2.4 s; with sixteen it stays at 19-59 ms. So the pool has at least ten connections on any machine.

## After the final review (2026-12-27, 23:54, `75be9cf19`)

The review found conditions that a tool ignored without a word: asked for one company's pipeline, the service gave everybody's. Now any argument
a tool does not declare is refused, with the accepted ones. On the VM, one minute of the module on:

| What was done | What happened |
|---|---|
| 48 calls of the cockpit's: lists, schemas, records, histories, settings, search, summary | all answered |
| "Quanto vale la pipeline dell'azienda Forni Cantù 40, divisa per fase? E cerca il numero di telefono di Elena Conti 37" with a real model | right on both: it lists that company's deals, one of 30,250, and says there is no phone; five CRM calls, none refused |

## Against the spec's targets

| | Target | Reached |
|---|---|---|
| Memory | under 40 MiB | 5 to 11 MiB |
| Image | under 100 MB | 39 MB |
| A page of companies or opportunities | under 80 ms | 28 and 27 ms |
| Summary and schema | under 120 ms | 27 and 25 ms |
| Switching the module on | under 15 s | **missed: 30 s**, 29 of them Aura's first wait before it calls the module; changed in the fifth plan |

**None of this proves** the service with several people working in it for days, nor its memory at the larger size.
