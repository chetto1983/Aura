# What Aura's CRM lacks beside the CRMs of industry

Asked by the operator on 2027-01-02: "studia cosa manca ancora sul CRM rispetto a CRM industriali". **A study, not a design.** The operator approved the order below the same day; it is in the roadmap (Next, 9), and each part needs its own spec. Aura was read in its code at
`0889faf8`. The others were read in their own pages the same day, and none was tried.

## What was read

| Product | Page | What it says of itself |
|---|---|---|
| TeamSystem Enterprise CRM | [overview](https://www.teamsystem.com/enterprise-crm), [functions](https://www.teamsystem.com/aziende/enterprise/funzionalita/crm-ts-enterprise/) | Quote to order to invoice, the calendar of visits, documents from the ERP, selling from a phone, tickets with SLA, service contracts, guided processes |
| Dynamics 365 Sales | [overview](https://learn.microsoft.com/en-us/dynamics365/sales/overview), [forecasts](https://learn.microsoft.com/en-us/dynamics365/sales/project-accurate-revenue-sales-forecasting) | Forecasts summed along the hierarchy, quotas for each person, one timeline with the mail, sequences, service cases |
| Odoo 19 | [CRM](https://www.odoo.com/documentation/19.0/applications/sales/crm.html), [Sales](https://www.odoo.com/documentation/19.0/applications/sales/sales.html) | Quotes, orders, price lists, invoices, forecasts, lost deals, merging duplicates, leads from a web form, commissions |
| Salesforce for manufacturing | [features](https://www.salesforce.com/products/manufacturing-cloud/features/) | Agreements on volumes, demand forecasts, the machines at the customer's, warranty claims, data from the ERP |

Much of the Odoo row is titles of its index, and Salesforce's is a marketing page. SuperOffice refused the read, and Microsoft's page on quotes was not found. A thing a page does not say may still be in the product.

## What Aura has already

Companies, people, deals in a pipeline of one's own stages, tasks, notes with files; fields of one's own; search, filters, export, bulk changes; import of people and companies from CSV and the address
book; the history of every record; duplicates of an email or a domain refused. And what the others sell apart or do not have: everything can be asked and written in words, in the chat, by voice and on Telegram, on the
customer's own machine. Permissions are [designed](2027-01-02-crm-who-sees-what-design.md).

## What is missing

| | Today in Aura | Weight | Work |
|---|---|---|---|
| **Visits** and what was said in them | A note, like any other. No plan, no outcome, no "clients nobody has seen for 60 days" | High: asked for by name | Medium |
| **The customer's turnover** and open invoices | Nothing, and no link to any ERP | High: asked for by name | Small from a file, large live; it depends on the ERP |
| **How a deal ended** | "Chiusa vinta" and "Chiusa persa" are two stages like the others: no reason, and no count of how many are won | High | Small |
| **Forecast and targets** | Amount and closing date, no probability, no target for a person | Medium: after the previous one and the chart | Small to medium |
| **A deleted record brought back, duplicates merged** | A delete only hides the record, and nothing shows it again. To merge, the agent moves the links and deletes by hand | High: work can be lost | Small |
| **A person erased for good** | There is no way: the row stays, only hidden | High: a person may ask for it by law (GDPR, article 17). To be checked with who knows the law | Small |
| **Mail and meetings on the client's page** | The agent reads the mail and writes the CRM, but a client's page shows neither | High: it is what keeps a CRM filled in | Medium; who sees whose mail is to be ruled first |
| **Quotes, products, price lists, orders** | Nothing | High only where the ERP does not do them | Large |
| **Assistance and the machines at the customer's** | Nothing. The [CMMS](2026-12-07-cmms-module-design.md) looks at one's own machines, and has customers among its non-goals | High for who sells machines | Large |
| **Rules that act by themselves** | Aura's scheduled tasks, set by asking. No "when a deal reaches this stage, then" | Medium | Medium |
| **Reports of one's own** | One page of totals, and what one asks Aura | Medium | Medium |
| **Use without a network** | No | Low: none of the pages read promises it | Large |
| **Commissions, leads from a web form, campaigns** | No | Low until asked | Medium each |

## For every kind of business

The order below started from one seller. The operator, the same day: "pensa ad un CRM che si possa adattare a tutti". What that changes:

- **Activities with a type of one's own, not "visits".** The administrator keeps the list: visit, call, inspection, appointment, lesson. Each has a date, an outcome and what was said. Who makes no visits never reads the word.
- **More than one pipeline.** Aura has one set of stages for every deal. Who sells new machines and renews contracts needs two. It goes with "how a deal ended".
- **Clients who are private people,** with no company: today they can be written, but the pages and the totals by company were drawn for firms.
- **A starting set by kind of business,** fields, stages, roles and types of activity, chosen once and then changed at will: sales to firms, sales to private people, a professional's studio, assistance. Only after two or three
  real businesses have been heard: a set guessed at a desk is worth little.
- **Modules stay apart.** Machines and assistance are for who has them, and turned on by who has them, like the CRM itself.

## The order

1. Who sees what (planned). Everything below shows figures or visits, so it comes first.
2. **Nothing lost, nothing kept by force:** bring back, merge, erase for good.
3. **Activities with types of one's own,** visits among them, with the client's page as one timeline: activities, notes, tasks, then meetings and mail.
4. **How it ended, more than one pipeline, and the forecast** along the organisation chart.
5. The machines at the customer's, if who buys Aura looks after them.

**Left to the ERP** (operator, 2027-01-02: "lo lascerei a parte al massimo si fa poi un MCP per collegarci ai gestionali"): turnover, open invoices and quotes, which the first who asked has in SAP. An MCP
server to it, one day, is mounted like any other, and Aura gets no code for SAP. What to mind then: the figures would reach each person by what SAP lets them see, not by the CRM's chart.

**Not proposed:** orders and invoices, which are the ERP's; commissions; campaigns; use without a network.

## To be asked, of two or three different businesses

One that sells to firms, one that sells to private people, one that gives a service:

1. Who are your clients, firms or people, and who in the team may see whose?
2. What do you write after you have met or called one, and who reads it?
3. Through which steps does a sale go, and is there more than one kind of sale?
4. What happens after the sale: assistance, renewals, nothing?
5. Which other program must not be written twice?

The first who was asked uses SAP, and it stays apart.
