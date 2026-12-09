# Adding a person from a company's panel Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:executing-plans to implement this plan
> task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** A company's panel offers "Aggiungi persona", which opens a new person's form in the panel with
the company already chosen (#355).

**Architecture:** The panel's in-place `linked` form, which today creates notes and tasks, also
creates a person, with `company` preset. The company's Persone section is always shown, with the
button.

**Tech Stack:** React 19, TanStack Query, react-i18next, Vitest + Testing Library.

**Spec:** `docs/superpowers/specs/2026-12-09-crm-add-person-to-company-design.md`

## Global Constraints

- Files ≤600 LOC (`web/src/i18n/resources.crm.ts` is at 591).
- i18n in en and it. No new dependency.
- E2E on the lab VM with `[aura-misura]` records, deleted afterwards; no client name in the
  verification file.

## Review Focus

- Cancelling the new person's form leaves the company and its people untouched, with no POST.
- Saving sends one POST for the person with `company_id` the company shown, and no PATCH to the
  company or to an existing person.
- After the save the panel shows the company again, not the new person, with both people listed.
- A person's panel (not a company's) offers no "Aggiungi persona".

---

### Task 1: "Aggiungi persona" in the company's panel

**Files:**
- Modify: `web/src/crm/CRMRecordView.tsx`, `web/src/crm/CRMRecordPanel.tsx`,
  `web/src/i18n/resources.crm.ts`
- Test: `web/src/crm/CRMRecordPanel.test.tsx`

- [x] **Step 1: Write the failing tests** in `CRMRecordPanel.test.tsx`:
  - `offers "Aggiungi persona" on a company, even with no people` (the button and "Ancora nessuna
    persona."; none on a person's panel).
  - `adds a person to the company shown and comes back to it`: click, the form's Azienda shows the
    company, type a name, Salva. One POST to `/api/crm/people` whose body carries the company's id,
    then the company's panel again.
  - `cancelling the new person sends nothing`.
- [x] **Step 2: Run them** (WSL: `node node_modules/vitest/vitest.mjs run src/crm/CRMRecordPanel.test.tsx`).
  Expected: FAIL, no such button.
- [x] **Step 3: Implement** as the spec's Design says.
- [x] **Step 4: Run the CRM tests**, then prettier, oxlint and typecheck on the touched files.
  Expected: all green.
- [x] **Step 5: Commit**, then push once the VM is free, update the VM, and run the E2E. In Chrome,
  open an `[aura-misura]` company with one person, add a second person with their own role, email
  and phone, check that both are listed and the first is unchanged, and cancel once. Record it in
  `docs/superpowers/verification/2026-12-09-crm-add-person-to-company.md`, and stop with the operator.
