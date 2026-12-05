# Relaticle serves Aura's identities: verification ledger (plan 1 of the CRM)

Plan: `docs/superpowers/plans/2026-12-05-crm-relaticle-serves-aura-identities.md`.
Spec: `docs/superpowers/specs/2026-12-05-crm-cockpit-view-design.md`.

## Task 1, Step 1: Relaticle 3.14.1 on Postgres 18.7 (2026-12-05)

Run in this session's cloud container (Docker 29.9.3), not on the lab VM.

**Setup.**
- Image `ghcr.io/relaticle/relaticle@sha256:bb99ea6159247b56d937ead7414687e995cb2e0c9d6c54a39992e2c821d41ea9`.
  Its labels name version 3.14.1 and revision `c9dc4806`, and it runs PHP 8.5.13.
- Postgres `mirror.gcr.io/library/postgres:18.7-alpine`, the version `compose.yaml` pins.
- Laravel's `database` drivers, and the worker on `--queue=default,imports`.

**Result.**
- **Migrations.** All 203 ran at start, and `select version()` read `PostgreSQL 18.7`.
- **The MCP cycle**, `probe/crud.py` from the candidates probe, all succeeded:
  - create company 443 ms, person 273 ms, deal 702 ms; the first calls were cold;
  - the two updates about 150 ms each;
  - get, search and a stage-filtered list, 104–260 ms;
  - the token without `delete` was refused ("Invalid ability provided.");
  - the full token's three deletes, 104 ms each.
- **Deletes are soft.** The deal row stayed, with `deleted_at` set.

**Decision.** The spec's option A holds: Relaticle's database goes in Aura's Postgres, with its
own database and role.

**What this does not prove.**
- Load, or a long-lived database.
- The upgrade from an existing Postgres 18.7 volume, which holds Aura's data. The run used a
  fresh, empty cluster.
- Anything with Aura's token, which is Step 3.
