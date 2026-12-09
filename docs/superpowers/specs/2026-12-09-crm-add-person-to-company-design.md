# Adding a person from a company's panel: design (#355, 2026-12-09)

## Intent

#355 reports that, from a company that already has a contact, the operator cannot see how to add a
second person with their own name, role, email and phone. The data model already allows it: in
Relaticle each person has one company, and a company has any number of people. The cockpit's person
form already has an Azienda picker. What is missing is the path from where the need arises, the
company: its panel lists "Persone" only when there is at least one, and offers no way to add one.

The operator chose to start from that button (2026-12-09). The imported records whose name is a
company name and whose person sits in a custom "Referente" field are a separate step. Which CRM holds
them, and which file they came from, is still open.

**Goals.**
- In a company's panel, the Persone section is always there, with an "Aggiungi persona" button.
- The button opens a new person's form inside the company's panel, with the company already chosen.
- Saving brings the company's panel back, with the new person in Persone and the earlier people
  unchanged. Cancelling changes nothing.
- The button reads as adding a person, not as adding a value to a field: its own label and the
  UserPlus icon. A field's "+ Aggiungi" adds an email or a phone to the same record.

**Non-goals.** Converting the "Referente" records. Linking an existing person from another company:
the person's own form already does that through its Azienda picker.

**Anti-goals.** Leaving the company to add a person, so that a second and third person need the
company found again. Any change to an existing person when a new one is added.

## Ecosystem

- **Atomic CRM** (`marmelab/atomic-crm`, `src/components/atomic-crm/companies/CompanyShow.tsx`, read
  2026-12-09; the cockpit's look follows it). The contacts tab is shown even when empty, with a
  `CreateRelatedContactButton` (UserPlus icon) that opens the contact creation with `company_id`
  preset. It navigates away from the company.
- **Relaticle's own UI** (`app/Filament/Resources/CompanyResource/RelationManagers/PeopleRelationManager.php`).
  The company page's People relation manager has a `CreateAction` that creates the person in place,
  without leaving the company.
- **LibreChat / Hermes.** Neither has a CRM. Nothing to take.

Taken: Atomic CRM's always-shown section and button, and Relaticle's in-place creation. The cockpit
already creates a record's notes and tasks in place, in the panel's own form
(`CRMRecordPanel`, `linked`).

## Approaches

1. **In the company's panel** (chosen). The panel's `linked` form, which today opens a new note or
   task, also opens a new person, its `company` preset to the record shown. On save the panel returns
   to the company. It is the existing in-context path, and it keeps the company in view for the next
   person.
2. **Navigate to Contatti with the company preset**, as Atomic CRM does. It needs a preset passed
   through the workspace, and after the save the panel shows the new person: a second person needs
   the company found again.
3. **A "Referente" sub-form on the company**: a second model of what a person is. Ruled out.

## Design

- `CRMRecordView`: for a company, the Persone section is always rendered, with an `action` button:
  "Aggiungi persona" / "Add a person", with the UserPlus icon. With no people it reads "Ancora
  nessuna persona." / "No people yet."
- `CRMRecordPanel`: `linked` takes `people` as well as notes and tasks. Its start is
  `startForm('people', undefined, peopleSchema)` with `company` set to the company shown (id and
  name). Notes and tasks keep their `links`; a person is linked through its own `company`.
- Saved, the panel invalidates the CRM queries, as it does for a note, and shows the company again,
  with the new person among its people.

## What it does not prove

The E2E runs on the lab VM's CRM, with `[aura-misura]` records deleted afterwards. The "Referente"
records are not on that CRM; their conversion is a later step.
