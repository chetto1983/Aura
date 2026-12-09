# Add a person from a company's panel, #355: verification (2026-12-09)

Plan: `docs/superpowers/plans/2026-12-09-crm-add-person-to-company.md`, Task 1.

Changes under test:

- `c5d8bc364`: the CRM panel of a company gets a "Contatti" section.
  - It always shows "Aggiungi persona", and "Ancora nessuna persona." when the company has no
    people.
  - The button opens the "Nuovo contatto" form in the same panel, with Azienda already set to that
    company.
  - Salva creates the person and goes back to the company. Annulla goes back without writing.
  - `formWrite` now sends every relation of a new record, the preset company included.
- `67e553b8c`, the minors of #356, checked live here as well:
  - the stages popover scrolls only its list, so Chiudi stays in view on a short screen;
  - the options answer carries `encrypted`, and the options editor hides the description on an
    encrypted field.

## Tree and stack

- Lab VM `192.168.101.158`.
  - At 14:47:55 UTC the operator asked the cockpit to apply the update to `7d943e6b3`. It contains
    both commits.
  - The updater reported "Aura image update completed; the appliance is healthy" at 14:51:08.
  - `aura`, `aura-crm`, `aura-crm-worker` and `aura-crm-scheduler` are on `7d943e6b3`, Relaticle
    3.15.1, and all four are healthy.
- Driven as the operator:
  - the cockpit in Chrome, for the panel, the form and the popover;
  - the cockpit's routes, to prepare, read back and delete the records: `/api/crm/companies`,
    `/api/crm/people`, `/api/crm/schema/people`, and `/api/crm/settings/fields/<entity>/<id>/options`.
- Test data:
  - one company named after a row of the operator's client file (a client in the real data);
  - its first person, created through the route: role "Responsabile acquisti", an `example.com`
    email, a `+39 02` test number.
  - Every name carries `[aura-misura]`, and everything was deleted at the end. The client's name is
    not written here.

## Measured

| Step | Result |
|---|---|
| Company panel | "Contatti" lists the first person, next to "Aggiungi persona". |
| Aggiungi persona | "Nuovo contatto" opens in the panel. Azienda already shows the company. Nome, Email, Telefono, Qualifica and LinkedIn are empty. |
| Annulla, after typing a name | Back on the company's panel. No request to `/api/crm/people` in the tab's network log. |
| Second person through the form | The form takes name, email `laura.bianchi@example.com`, phone `+39 02 0000 0002` and role "Ufficio tecnico". Salva sends one `POST /api/crm/people`, which answers 200. The panel goes back to the company. |
| After Salva | "Contatti" lists both people. The companies list shows Contatti 2. |
| Read back through the route | The second person has the company's id, the email, the phone stored as `+390200000002` (E.164) and the role. The first person keeps their own email, phone and role, unchanged. |
| Stages popover, 386 px viewport (390 px same-origin iframe) | In a new deal, ⓘ opens "Fasi", 30→371 px wide and 70→482 px high (max-height 411.6 px, which is 60dvh of 686). The list scrolls (335 of 767 px). After scrolling to "Chiusa persa", Chiudi is still at 83→127 px, where it was. |
| `encrypted` in the options answer | `GET …/opportunities/<stage id>/options` answers 200 with `encrypted: false`. Stage is the only choice field on this CRM. |
| Cleanup | Both people answer 404 and the company 422 "not found". A search for `aura-misura` finds no company and no person. |

## What this does not prove

- No encrypted choice field exists on this CRM, and none was created for the test. That the editor
  hides the description textarea on an encrypted field is proven only by
  `CRMFieldSettings.test.tsx` and by Relaticle's `OptionDescriptionTest` refusal. Live, the answer
  only shows the `encrypted` flag set to false.
- The popover was measured in a 390 px iframe inside a desktop Chrome window, not on a phone.
- No person was added to a company that already had several people. The list's order and length
  with many people were not measured.
- The agent did not take part: the change is in the cockpit only.
- The "Referente" conversion asked for in #355 is not part of this change. It waits for the
  reporter's answer on the issue.
