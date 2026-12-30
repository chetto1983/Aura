# The CRM in Go, part 3: the runs on the lab VM

- **Plan:** `docs/superpowers/plans/2026-12-27-crm-go-3-settings-files.md`. **Spec:** `docs/superpowers/specs/2026-12-27-crm-go-design.md`.
- **How:** as in part 2: only `aura-crm` is swapped, with the CRM module off, and Aura is not restarted; Relaticle goes back at the end. The cockpit in
  the operator's Chrome, records marked `[aura-misura]`.

## Task 1: fields and stages from the settings (2026-12-30, 10:32 to 10:40, `afc017262`)

On the workstation, 282 steps of settings changes were recorded from Relaticle 3.17.0, with the rows each one left, and are replayed on Go.

| What was done | What happened |
|---|---|
| "Campi" of the companies: a field `[aura-misura] Regione`, type Scelta, with Lombardia, Piemonte, Valle d'Aosta | in the list, in the companies' form and among the filters at once |
| filled with Valle d'Aosta on a company, then used as a filter | one company, the right one |
| "Fasi": a stage `[aura-misura] Sopralluogo` added and moved up to the second place | a new second column, the others as they were |
| a deal dragged on it | counts and totals of both columns right |
| the stage removed | the page asks where its deal goes; sent to Prospezione, the deal is there, and its history tells both moves |
| the same removal sent without a destination, an old list, two equal names, a field whose name is taken | four refusals (422), in Italian, naming the stage or the field, no internal id; nothing changed |
| another stage with a colour and a description, the field renamed; then Relaticle back in its place | Relaticle gives the same stages, fields and choices as Go, and its schema has the renamed field |
| stage and field removed on Relaticle | removed; it refuses the field first because a company holds a value of it, the one written on Go |
| the settings of before the run against those after | equal |

**It does not prove** two administrators at the same moment on the VM (database tests cover it), a stage removed with many deals on it (1,000 in a
test: 12 statements), nor a person who is no administrator: the live tests on the workstation cover that one.
