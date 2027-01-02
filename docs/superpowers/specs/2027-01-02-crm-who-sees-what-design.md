# Who sees what in the CRM

Asked by the operator on 2027-01-02, with the needs of a person who sells for a living: "nn vedo i cavoli del mio collega che gestisce altri
clienti". The same day, on the first draft: an organisation chart, every field editable by the administrator, and a page of administration inside the CRM.
**Status: approved by the operator on 2027-01-02.** The first plan is
[the page of administration](../plans/2027-01-02-crm-administration-page.md). Nothing here is built.

## What was asked

1. Of a colleague's client one sees the company's common data (address, VAT number, contact details) and its people with their contacts. One does not
   see administrative data, figures and turnover, the pipeline, or the visits and what was said in them.
2. The owner, the manager above, and the administration see everything.
3. Several people may follow one client, each in a role: reference salesperson, technician, manager, specialist of a sector.
4. When somebody leaves, the manager or the owner has a page to hand their clients to others.
5. An organisation chart says who is above whom.
6. The administrator edits every field, in a page of the CRM made for its administration.

## What a person gets

A client of mine opens as today. A colleague's client opens like this:

```
Rossi Impianti S.r.l.
Via Roma 1, Torino · P. IVA 01234567890 · 011 0000000
Lo segue  Laura (commerciale) · Paolo (tecnico)

Persone
  Mario Rossi     Acquisti      mario@example.com    ›

Trattative, note e attività sono di chi segue il cliente.
```

- **Pipeline, Panoramica, search, export and Aura's answers** hold only what that person may see. "Quanto vale la pipeline?" gives each person their own sum.
- **The name of who follows a client is visible to all**, so that one knows whom to ask, and nobody starts selling to a colleague's client unaware.
- **A manager** sees what the people below them see, at any depth. Nobody is marked "manager": it is whoever has people below.

## For every kind of business

The operator, the same day: "pensa ad un CRM che si possa adattare a tutti". One seller's needs started this design; they are one way of working among others.

- **It works with nothing set.** One person, or a small team with no secrets, sees no chart, no roles and no question: the rule is off.
- **What differs from one business to another is data, not code:** fields, stages, the roles one follows a client in, who is above whom, how much is hidden. No trade is named in the code.
- **A client may be a person.** Who sells to private people has no companies. Wherever this design says "client", it is a company, or a person with no company.
- **Few choices, not a panel of switches.** How much is hidden is one choice of three, below. A fourth has to be asked for by a second business.

## Terms

| Kind | What it holds | Who sees it |
|---|---|---|
| Common | Companies and people, with their common fields; who follows a client | Everybody in the CRM |
| Reserved | Opportunities, notes, tasks, their files; the history of any record; the reserved fields of companies and people | Whoever follows the client, those above them, and those who see everything |

## What exists today (read at `4de63bff`)

- **Two roles,** and a member reads and writes every record. `X-Aura-Identity-Role` comes with each call; `admin` is Aura's administrator.
- **One condition guards nearly every read of a record:** `statement.live(alias, table, workspaceID)` (`internal/crm/select.go`). Nineteen calls: lists, one record, its
  relations and their counts, filters through a relation, search, totals, the summary, imports, updates, deletes. It knows the workspace, not the person.
- **What does not pass through it:** the values of custom fields, read by record id (`RecordValues`, and the joins of sort, filter and search); the links of a task or a
  note (`linksOf`); the history's own query over `activity_log`. Files are opened by a signed link of 30 minutes, made when a text holding them is read.
- **A company has one responsible,** `account_owner_id`. Opportunities, notes and tasks have a creator; tasks have assignees.
- **A company has no address, VAT number or phone.** A new installation starts with ICP, domains and LinkedIn. They can be added by hand as fields.
- **There are no visits and no invoices.** A visit is written as a note, and the only figure is an opportunity's amount.
- **A person who leaves Aura** is not mentioned to the CRM: nothing in the removal (`internal/agui/deprovision*.go`) names it, and their clients keep their name.

## Approaches

| | How | For | Against |
|---|---|---|---|
| **A. One CRM, the rule in `live`** (recommended) | `live` takes the caller instead of the workspace, and adds the rule for the reserved tables | One place. A call that forgets the caller does not compile | The reads listed above that do not pass through it need their own change, and a test that looks for what leaks |
| B. One CRM, row-level security in Postgres | Policies on the tables, the person set in each transaction | Holds even for a query written badly | Each read needs a transaction with the person set, and the service must stop connecting as the tables' owner. It hides rows: the reserved fields of a visible company would be a second mechanism all the same |
| C. One CRM for each person | A workspace each; the tables already have the column | The least work | Fails point 1: a colleague's company would not be seen at all. A client followed by two people exists twice, and handing one over means moving its history |

B can be added under A later; A does not stand in its way.

## Design

### The page "Amministrazione"

A tab of the CRM, at the end of the row, for Aura's administrator. A manager finds there "Passaggio clienti" alone. Each topic is a page of its own, as in Impostazioni and Strumenti:

| Page | What is done there |
|---|---|
| Organigramma | Who is above whom, and what each person sees |
| Campi | Every field of companies, people and opportunities: name, order, hidden or shown, `comune` or `riservato`, a new one |
| Fasi | The stages of the pipeline |
| Ruoli sul cliente | The roles one may follow a client in |
| Passaggio clienti | The clients of who leaves, and those of nobody |
| Riservatezza | The switch, with what is still to be settled before it |

The fields and the stages are settled today in two dialogs over the lists (`web/src/crm/settings/`). They move here and their buttons go: one place for each thing. The CRM's own
fields (email, domains, amount, stage, closing date and the like) today can be neither renamed, hidden nor deleted. Since they are found by their code, renaming them becomes possible
if the first plan's check confirms that nothing reads the name. Hiding or deleting them stays refused, and the page says why.

### The organisation chart

```
Organigramma
  Elena       Titolare           Vede tutto              ›
    Giulia    Amministrazione    Vede tutto              ›
    Marco     Responsabile       I suoi e di chi ha sotto  ›
      Laura   Commerciale        I propri clienti        ›
      Paolo   Tecnico            I propri clienti        ›
  Da collocare
    Sara                         Solo i dati comuni      ›
```

- **A person's page** has the job title, which is only words, who is above them, and what they see: `tutto`, `i propri clienti` (with those of the people below, if any), or
  `niente`. "Da collocare" holds who has nobody above and does not see everything.
- **On a desktop it is drawn as a chart,** and a person is moved by dragging them under another. **On a phone it is the tree of rows above,** and there, as with a keyboard, somebody is
  moved from their page, by choosing who is above them. Dragging only proposes: nothing is saved before the sentence below is confirmed.
- **Moving somebody moves who sees their clients,** and the page says so before saving: "Marco vedrà i 42 clienti di Laura. Anna non li vedrà più."
- A loop is refused, and it names the two people.
- Only people with an account in Aura are in it, those who left included until their clients are handed over.

It is kept in the CRM's database, on the person's place in the workspace. Who administers Aura is not therefore `tutto`, and the owner need not be an administrator. An
administrator can give it to themselves, though, so this keeps the figures from being read by chance, not from an administrator who wants them; each change leaves a line with its
author. Since what a person sees is read from the CRM's own database, a failed lookup of Aura's role costs administrator powers and never shows more.

### Who follows a client

`account_owner_id` stays the reference salesperson of a company, and everybody else is a row of a new table: client, person, role. A client that is a person has its reference salesperson there too, having no such column. One person has one role for each client. The roles are a list the
administrator edits, and each says whether it **sees deals and amounts**. It starts with Tecnico (no), Specialista (yes, with the sector in words) and Manager (yes). A role in use is
renamed, not deleted. Whoever creates a company becomes its salesperson unless another is named: the cockpit does so today, and the service will, so that an import or the agent does too.

### The rule

A reserved record is visible to a person who sees everything, or when one of these is true of them or of somebody below them:

1. they follow its client: the opportunity's own, its contact when there is no company, or one linked to the note or task directly, through a person or through an opportunity;
2. it is a task assigned to them;
3. it has no client at all, and they created it.

Who follows a client in a role that does not see deals gets its notes and tasks, but not its opportunities, nor the notes and tasks linked to one.

Having written a note is not enough once the client is somebody else's: otherwise who hands a client over goes on reading it. A note linked to two clients is read by
those who follow either one, and the form says so.

The people below are read from the chart once for each call, as the person is signed in. So a change holds from the next call, for the agent too.

### Reserved fields

A field of a company or a person is `comune` or `riservato`, a switch in Campi. **A new field is born reserved.** For whoever may not read it, a reserved field is
absent from the record, the schema, filters, sorting, search, the export and the history, and naming it gets the same answer as a field that does not exist. Otherwise a filter
"fatturato over 100.000" would tell what the page hides.

Common from the start: name, address, VAT number, phone, domains, LinkedIn; a person's email, phone, job title, LinkedIn.
The administrator may turn any of them, but for the name.

### Writing

Who sees a reserved record may change it. Common data is changed by who follows the client or sees everything; anybody may create a company or a person. A write refused says who follows
the client. An import that meets a colleague's client changes nothing on it and names it in the result.

### Turning it on

"Riservatezza" is one choice of three:

| | Who it is for | A colleague's client |
|---|---|---|
| **Tutti vedono tutto** (the start) | One person, a small team | Seen whole, as today |
| **Dati comuni a tutti** | Who shares an address book and not the business | Its common data, its people, who follows it |
| **Ognuno i suoi clienti** | Agents who compete, separate branches | Not seen at all: not in lists, search or counts |

In the third, companies and people follow the rule too. A new client whose email, domain or VAT number a hidden one has is refused without its name: "È già nel CRM. Chiedi a chi lo amministra." That says it exists, and no more: two
records of one client would be worse.

The first holds after the update, and the CRM works as it does today. If another were on, everybody would lose what has no salesperson. "Riservatezza"
shows, before it is turned on: who is still to be placed in the chart; how many clients have nobody; which fields will be common. Whoever turns it on becomes
`tutto`, so that somebody always is, and the last such person cannot be lowered.

### Handing clients over

"Passaggio clienti" is for who sees everything, and for a manager over the people below:

```
Da   Laura (non è più in Aura)          42 clienti · 7 attività aperte
A    [ Paolo ▾ ]                        [x] Commerciale  [x] Attività aperte

[x] Rossi Impianti S.r.l.     Torino    Commerciale
[x] Bianchi S.p.A.            Cuneo     Commerciale
[ ] Verdi S.n.c.              Asti      Specialista
                                         Assegna 2 clienti a Paolo
```

- Clients with nobody are in the same list. Different clients can go to different people, one batch at a time.
- It changes who follows and the open tasks, never who wrote a note. Each change is a line in the client's history. All of a batch is saved, or none.
- Aura says who has left when the page asks. Nothing blocks a removal: until the clients are handed over, those above still see them.

## Threat before defence

- **What:** a client's figures, deals and visits. **From whom:** a colleague with their own account in the same CRM, through the cockpit or by asking Aura. **What contains it today:** nothing.
- **Not defended:** who has the host or the database; what a person already read, exported or had Aura remember before the client passed to another.
- **Within 30 minutes** a file's link already given still opens, for who holds it. Accepted.
- **The test that matters** puts a word found nowhere else in every reserved place, then calls every tool and route as a colleague and looks for it, in counts and refusals too. It
  lists the tools from the server itself, so a new one is tested without anybody remembering.

## Relaticle, LibreChat, Hermes, others

- **Relaticle** (`041c8447`): a fixed list of capabilities for each role, checked in the policies and again in each tool. It decides what one may do, never which records: every role reads all. Its
  Viewer is not taken: nobody asked for it. It is AGPL: behaviour only, no code.
- **LibreChat** (`1587bdc`, `packages/data-schemas/src/schema/aclEntry.ts`): one entry for each person or group and resource, with the permission as bits and who granted it. Right for
  things shared one at a time. Here access follows from who follows the client, and an entry for each note would be thousands to keep right.
- **Hermes** (`ee81ba3a`, `gateway/`): lists of administrators and of allowed commands for a chat. Nothing on records.
- **EspoCRM** ([roles](https://docs.espocrm.com/administration/roles-management/)): all / team / own / no for each kind of record, and read or edit for each field. Taken: the field's own switch.
- **Salesforce** ([account team member](https://developer.salesforce.com/docs/atlas.en-us.api.meta/api/sforce_api_objects_accountteammember.htm)): a team on each client, each
  member with a level on its opportunities, and a hierarchy of people. This is the shape asked for. Taken: both, without the levels.
- **Twenty** ([permissions](https://docs.twenty.com/user-guide/permissions-access/capabilities/permissions)): rules on rows only in its paid plan.
- No program replaces this: the CRM is ours and holds customers' data. Read from web search summaries and documentation, none of the three was tried.
- **Muse** was not looked at: it needs the operator's Chrome. Owed before the pages are drawn.

## Delivery

Four plans, each seen on the lab VM and pushed before the next:

1. **The page of administration.** The tab, Campi and Fasi moved into it; address, VAT number and phone on the company, added where no such field exists, one VAT number on one company.
2. **Who is who.** The organisation chart, the roles, who follows each client. Nothing is hidden yet.
3. **Who sees what.** The rule with its three choices, the reserved fields, the test of the unique word, Riservatezza.
4. **Handing clients over.**

## Acceptance

On the lab VM, with four accounts (owner, manager, two salespeople) and a client of each salesperson:

- One salesperson asks Aura, in words, for the other's deals, last visit and figures, and gets the common data and the name of who follows the client. The same in the cockpit, in search and in the export.
- The manager reads both; the sums of the two salespeople make the manager's.
- The technician added to a client reads it at the next message, and no longer does once removed.
- A salesperson is removed from Aura; the manager hands over their clients; the new one reads the old notes.
- With "Tutti vedono tutto", every answer is the same as before the update.
- With "Ognuno i suoi clienti", the unique word of a colleague's client is found nowhere, its name included.
- A business that sells to private people, with no company at all, goes through the same steps.

## Not here

Visits as a kind of record of their own, invoices and turnover, teams that cross the hierarchy, a client shared for a few days, the CMMS.

## The chart's library

Searched on 2027-01-02, on the npm registry and the web, and read in the packages themselves.

| | Last version | For | Against |
|---|---|---|---|
| **`@dabeng/react-orgchart`** (taken) | 9.0.0, 2026-12-15, MIT, React 19 | Draws the chart, drags with mouse and finger, cards of our own, names for a screen reader, PNG and PDF | Wider than a phone; what is under it is not said to a screen reader as a tree |
| `d3-org-chart` | 3.1.1, 2023-09-18, MIT | The best known | Three years still; nothing for a screen reader; D3 draws outside React |
| `react-organizational-chart` | 2.2.1, 2023-04-13, MIT | Small | Draws only, nothing moves |
| `@xyflow/react` with `@dagrejs/dagre` | 13.1.0 and 3.1.5, 2026-12, MIT | Very alive | A canvas for any graph: layout, moving under another and loops would be ours |
| `react-arborist`, `@headless-tree/react` | 5.3.4, 2026-12-28; 1.8.1, 2026-11-24, MIT | Trees of rows, complete with a keyboard | Not a chart. The phone's rows need no library: nothing is dragged there |
| `@jack-pairce/react-org-chart-editor` | 0.9.6, 2025-11-22, MIT | Made for this | Five versions, nothing for a screen reader |

**Tried:** `@dabeng/react-orgchart` in Chromium with eight people. Dragging one under another manager works with the mouse at 1200 px and by touch at 844 px. At 390 px the chart is about 820 px wide and half of it is out of sight: hence the rows. The Tab key
reaches the cards and their arrows. It weighs 27 KB compressed; the 250 KB that make PNG and PDF are separate files. **To mind in the second plan:** by touch a drag starts at once, without a press, so a finger that means to scroll may pick a person up; its look has to take Aura's colours. Not tried: a screen reader,
a hundred people, a real phone.

## Decided by the operator on 2027-01-02

1. A manager sees the people below in the chart, and only them. Everybody sees who follows a client.
2. A common datum of a client is corrected by who follows it or sees everything, and by nobody else.
3. The technician reads every note of the client but those linked to a deal, and the form of a note says so. The CRM cannot tell what a text talks about.
