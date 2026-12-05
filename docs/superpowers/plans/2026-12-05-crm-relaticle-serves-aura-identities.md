# Relaticle serves Aura's identities. Implementation plan (plan 1 of the CRM)

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:executing-plans to implement this
> plan task by task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** one Relaticle on the appliance serves the team. Aura's per-identity token signs each
person in, the Relaticle user and its membership of the team workspace are created the first
time a token names it, and the agent reads and writes contacts, companies and deals as that
person: creates and updates without asking, deletes behind a card.

**Architecture:**
- **Relaticle (`docker/aura-crm/`).** An image built `FROM` the published Relaticle 3.14.1,
  pinned by digest, with Aura's files laid over it:
  - an `aura` guard that verifies Aura's JWT, first on the MCP route;
  - a table linking `(issuer, subject)` to a Relaticle user;
  - a stored personal access token per Aura user, pinned to the team workspace;
  - a command that creates that workspace once;
  - the Italian locale (Task 2).

  Edits to upstream files are one patch, applied at build, which fails loudly when upstream
  moves.
- **Aura.**
  - Three compose services: `aura-crm`, `aura-crm-worker`, `aura-crm-scheduler`.
  - An `aura_crm` database and role in Aura's Postgres, ensured by `aura db migrate`.
  - The `crm` recipe, wired through the first-party gates like `mail`, with an authoritative
    risk table.
  - `email` and `name` claims on every Aura MCP token.

**Tech Stack:** Go 1.27 (Aura); PHP 8.5 / Laravel 13 in the Relaticle image, with
`firebase/php-jwt` 7.2.2 already in its `composer.lock`; Docker Compose; GHCR through
`publish-aura-edge.yml`.

**Spec:** [docs/superpowers/specs/2026-12-05-crm-cockpit-view-design.md](../specs/2026-12-05-crm-cockpit-view-design.md),
sections 1-5 and "Plans" item 1. The operator approved it on 2026-12-05 ("Va bene procedi"),
the name and email claims and Aura's Postgres included.

## Global Constraints

**Aura's token, as minted today** (`internal/webauth/mcp_oauth_server.go:64-76`,
`mcp_oauth_first_party.go:68-100`)
- `iss` = `http://127.0.0.1:9080`; JWKS at `http://aura:9080/oauth/jwks` inside compose; EdDSA.
- `sub` = the identity UUID; `scope` = `mcp:tools`; `aud` = the mounted server's URL byte for byte.
- One claim shape for every Aura MCP token (`mcpTokenClaims`): the first-party grant, the browser
  exchange and the live-tier issuer all call it. A claim added for one path is added for all.

**Relaticle 3.14.1** (`ghcr.io/relaticle/relaticle:3.14.1@sha256:bb99ea6159247b56d937ead7414687e995cb2e0c9d6c54a39992e2c821d41ea9`,
revision `c9dc4806`)
- The overlay reads and patches the files of that image, not of upstream `main`.
- The image runs as `www-data`; serversideup's automations rebuild the config, route and event
  caches and run migrations at start (`AUTORUN_*`, `/etc/entrypoint.d/50-laravel-automations.sh`).
- Composer's autoloader is optimised, not authoritative: a new `App\` class loads through PSR-4.
  The Dockerfile still runs `composer dump-autoload --optimize` after the overlay.

**Aura's rules, as they apply in this session**
- Commits go on `ccr-0dbcc008-iqvb8h`, the branch this session may push. The operator merges to
  `master`. One atomic commit per task, staged by pathspec.
- A byte change to `compose.yaml` needs `make payload-manifest` in the same task, committed
  separately after the payload commit.
- Per task, only that task's tests: `go test -race -count=1 -run '<names>' ./<pkg>/`.

**Live, every task** (CLAUDE.md, operator 2026-12-01)
- **Here:** the closest live run this container allows. A real `aura serve` mints the tokens; the
  overlay image is built here; two identities.
- **On the lab VM:** the agent's turn, driven through the real cockpit. That is the operator's
  step after the merge, and this session cannot reach the VM. Each task's verification section
  says which of the two ran.
- Each task appends to `docs/superpowers/verification/2026-12-05-crm-relaticle-serves-aura-identities.md`:
  what was measured and what it does not prove.
- Then stop and evaluate with the operator.

**Adversarial self-test before each commit**
- Fail closed on any verifier error: 401, never a fallback to an anonymous or default user.
- Boundary inputs: an expired token, a wrong `aud`, a token from another key, a `sub` that is not
  a UUID, a token without `mcp:tools`, a token without `email`.
- Two first calls for the same new `sub` racing: one user, one link, one stored token.
- A restart between the user's creation and its first call.
- An Aura token must never list an email tool.

## Review Focus

1. **The email grant trap** (spec §2). An Aura token lists exactly the 39 record tools, and a
   call to an email tool by name is refused. → Task 1, `crm` live test.
2. **Two first calls for the same new identity at once.** One user, one link row, one token row,
   both calls answered. → Task 1, `TestCRMLiveSignsEachIdentityIntoTheTeam`, "racing first calls
   make one person".
3. **The team.** A record written by one identity is read by another, and Relaticle names the
   writer. → Task 1, `TestCRMLiveSignsEachIdentityIntoTheTeam`, "two people write the same
   records".
4. **The table must win over Relaticle's hints.** `update-*` is mutating, not destructive, for
   `recipe:crm` only; a tool absent from the table is destructive; calendar and memory keep their
   rules. → Task 1, `TestCRMRecipeTableIsAuthoritative`.
5. **The claims.** Every path that mints an Aura MCP token carries the same `email` and `name`.
   → Task 1, `TestMCPTokenClaimsCarryIdentityProfile`.

## Decisions taken while writing this plan

1. **An overlay image in Aura, not a GitHub fork.** The spec named a fork, `chetto1983/relaticle`.
   - Measured 2026-12-05: no such repository exists. This session cannot fork outside
     `chetto1983/aura`, and could only create a private repository.
   - The changes are a guard, a migration, a command, a patch of three upstream files, and the
     Italian files. Laid over the published image, they need no Composer or npm build.
   - AGPLv3 §13's corresponding source is Aura's public repository: the upstream revision and
     the overlay.
   - Cost: upstream changes reach Aura only by moving the `FROM` digest. The patch fails the
     build when the files it touches move, which is the signal to look.
2. **The image is published like `aura-ingest`.** It is a step in `publish-aura-edge.yml`,
   producing `ghcr.io/chetto1983/aura-crm:master-<sha>`, and the updater refreshes it like the
   other repo-built images. The compose default is `aura-crm:local` with
   `pull_policy: never`, the convention for repo-built images (arcadedb-mcp, aura-ingest).
3. **The link table is `aura_identities (issuer, subject, user_id)`**, unique on
   `(issuer, subject)`, as Gofer's `auth_identities`. The user's password is random and never
   stored anywhere else, so it cannot sign in to the panel.
4. **The token object is a stored personal access token**, the first of the spec's two options.
   - It is named `aura`, with abilities `read, create, update, delete`, and `workspace_id` set to
     the team workspace. It is created with the user and found again by the guard.
   - It is a real Sanctum row, so `ChecksTokenAbility` and `SetApiWorkspaceContext` treat it
     exactly as a user's own pinned token, with no branch of ours in their code.
   - The guard never shows its plaintext to anyone, and the token's hash is never matched against
     a request: only the guard selects it.
5. **The claims come from the identity store.** `OAuthServer` takes a profile lookup, so the
   three call sites of `mcpTokenClaims` pass the identity, not a string.
   - `email` is the identity's name for `kind='user'`. `name` is `identity_profiles.display_name`,
     falling back to `email`.
   - An identity with no email gets no token for `recipe:crm`. Every human identity is
     `kind='user'` with an email name, so the guard requires `email`.
6. **Relaticle's database is `aura_crm`, its role `aura_crm`.**
   - `aura db migrate` ensures both over the bootstrap connection, the way `EnsureRoles` ensures
     Aura's roles.
   - The password is `AURA_CRM_DB_PASSWORD`, and Laravel's key is `AURA_CRM_APP_KEY`. Both are
     generated by `scripts/install_env.sh` beside `AURA_GOFER_SECRET_KEY`.
7. **Not default-on.** The operator installs `crm` from the cockpit's catalog for the live run,
   as with `mail`.

## Decisions taken while implementing Task 1 (2026-12-05)

Each is measured; the verification file has the numbers.

1. **The route is `auth:aura,sanctum`, not `auth:aura,sanctum,api`.** Passport's `api` guard
   answered 500 ("Invalid key supplied") to every refused token: no Passport keys exist in this
   deployment, and Relaticle's own OAuth is unreachable behind an internal `APP_URL`. Sanctum
   stays, so a user's own pinned token still works.
2. **Two upstream files are patched, not three.** The guard's config is set in
   `AuraServiceProvider::register()`, so `config/auth.php` is left alone; `routes/ai.php` and
   `bootstrap/providers.php` are the patch.
3. **The guard is three classes**, not one `AuraTokenGuard.php`: `AuraTokenVerifier` (the JWT),
   `AuraUserResolver` (the first-sight transaction) and `AuraClaims`. The command is
   `AuraEnsureWorkspaceCommand.php`.
4. **A Relaticle user that holds the email but no link is refused**, never linked: a person
   created in the panel cannot be taken over by a token that names the same email.
5. **The pinned tool list is `testdata/crm/relaticle.json`.** Its tables are authoritative like
   Craft's, so they are pinned by `TestCRMTablesCoverThePinnedToolList` and
   `TestCRMRecipeTableIsAuthoritative`, not in `TestMCPToolRiskRecipeTablesUnchanged`, which pins
   the hint-based recipe tables.
6. **Storage.** Upstream mounts `storage/app` on the app, the worker and the scheduler; compose does
   the same with the volume `aura-crm-storage`. Task 3's backup covers the database only: the
   volume is not in the nightly backup yet (proposed plan 3, `2026-12-05-crm-in-the-cockpit.md`).
7. **The image is built from the repository root**, as every image of Aura's own, so
   `publish-aura-edge.yml`, `scripts/publish_images.sh` and compose build it the same way
   (`.dockerignore` allows `docker/aura-crm/`).
8. **The image refreshes its Debian packages weekly** (`APT_WEEK`, as ingest). Trivy, the weekly
   scan's version, found 93 fixable HIGH in the upstream digest's Debian packages and none in its
   PHP vendor tree; after the refresh, none. The image is an own image, so the scan holds it to
   HIGH.
9. **An appliance installed before the CRM** gets it on its next update:
   `scripts/appliance_posture.sh` generates `AURA_CRM_DB_PASSWORD` and `AURA_CRM_APP_KEY`, and the
   updater's `ensure_edge_sidecar_env` (generalised from cloudflared's) points `AURA_CRM_IMAGE`
   at the edge tag. `aura-crm`, its worker and its scheduler join the updater's `SIDECARS`, and
   `aura-crm` its `MCP_SIDECARS`.
10. **The live leg is `TestCRMLiveSignsEachIdentityIntoTheTeam`** in
    `internal/webauth/mcp_crm_live_integration_test.go`, run by `scripts/mcp_live_integration.sh`
    with the CRM on the host network.
11. **Updates run without a card (operator, 2026-12-05, on PR #340).** Relaticle hints its update
    tools destructive. Aura's table grades them as writes, like creates, and only deletes raise a
    card.

## Decisions taken while implementing Task 2 (2026-12-05)

1. **No existing Italian to reuse.** Searched, and none was found:
   - Relaticle's `main` (`1487ffa5`, 2026-12-05) still offers `en`, `de`, `es` and `fr`;
   - a web search found no Italian Relaticle;
   - Laravel Lang has restructured its repositories, and two clones did not find its `it` files.
   The 3,973 strings are drafted by Claude against one glossary (informal "tu", as the cockpit
   does).
2. **Filament ships its Italian.** Against its English, 3 of 970 keys are missing; the overlay adds
   them as namespace overrides, which Laravel merges key by key.
3. **The parity test runs in the image build** (`docker/aura-crm/lang_parity.php`), not in Go: only
   PHP reads the language files as Laravel does. The build stops on any of these:
   - a missing or stale key;
   - a placeholder or plural mismatch;
   - Italian equal to English that `lang_same_as_en.txt` does not list, or a line of that file
     that is no longer used.
   The parity script tests itself first. Filament is checked for presence only.
4. **`it` joins `available_locales` from `AuraServiceProvider`**, as the guard's config does. This is
   load-bearing: `TaskField::doneNames()` finds a task's done option by its name in every offered
   locale, so without `it` a task set to "Completata" counts as overdue. The live tier measures it.
5. **Not every tool error can be Italian.** Validation messages are. "<Entity> with ID [x] not
   found." is hard-coded English in Relaticle's MCP tools (`BaseShowTool`, `BaseUpdateTool`,
   `BaseDeleteTool`…). Patching them would be several more upstream files to carry, for text the
   model relays in Italian anyway, so they are left as they are.
6. **The translation is offered upstream (operator, 2026-12-05: "Sì").** Relaticle's
   `CONTRIBUTING.md` asks for an issue before a change bigger than a fix, and its CLA is accepted
   by the contributor on the pull request. This session cannot write outside `chetto1983/aura`,
   so the operator posts the issue, forks and signs. The branch is prepared here.
7. **The import wizard was missed, then translated.** Relaticle's own packages keep their strings
   beside their code. `packages/ImportWizard/resources/lang` (namespace `import-wizard-new`)
   holds 65 strings. The first parity check read only `lang/` and the Composer packages, so it
   did not see them. It now finds the package roots as upstream's `tests/Arch/TranslationsTest.php`
   does. The image ships no `packages/Cloud`.

## File structure

**Relaticle overlay (`docker/aura-crm/`)**
- `Dockerfile`.
- `overlay/app/Auth/AuraTokenVerifier.php`, `AuraUserResolver.php`, `AuraClaims.php`: the JWT,
  and the first-sight transaction (decision 3 of the implementation).
- `overlay/app/Providers/AuraServiceProvider.php`: the guard's registration and its config.
- `overlay/app/Models/AuraIdentity.php`.
- `overlay/app/Console/Commands/AuraEnsureWorkspaceCommand.php`.
- `overlay/database/migrations/2026_12_05_000000_create_aura_identities_table.php`.
- `overlay/config/aura.php`.
- `aura.patch`, applied to two upstream files:
  - `routes/ai.php`: `auth:aura,sanctum`;
  - `bootstrap/providers.php`: the provider.
- `entrypoint.d/60-aura-crm-workspace.sh`.
- Task 2:
  - `overlay/lang/it/`, `overlay/lang/it.json`;
  - `overlay/lang/vendor/{custom-fields,activity-log,flowforge}/it/`;
  - the three Filament keys in `overlay/lang/vendor/{filament,filament-panels}/it/`;
  - `overlay/packages/ImportWizard/resources/lang/it/`;
  - `lang_parity.php` and `lang_same_as_en.txt`, run by the Dockerfile.

**Aura**
- `internal/webauth/`: the claim lookup, `mcpTokenClaims`, the `allowedMCPResource` cases, and
  their tests.
- `cmd/aura/`: the lookup's wiring.
- `internal/sidecarurl/sidecarurl.go`: `CRM()`.
- `internal/mcp/manager/catalog.go`: the entry.
- `internal/mcp/egress_policy.go`: the source constant and the trusted case.
- `internal/agent/mcptools/`:
  - `bridge_risk_crm.go`: the table;
  - `bridge_risk.go`: authority for `recipe:crm`;
  - `bridge_craft.go`: the hidden table, renamed and extended for `recipe:crm`.
- `internal/db/migrate.go` (or a sibling): `EnsureCRMDatabase`.
- Compose and installer:
  - `compose.yaml`;
  - `.env.example`;
  - `scripts/install_env.sh`;
  - `deploy/aura-image-update.sh` (`SIDECARS`, `MCP_SIDECARS`);
  - `.github/workflows/publish-aura-edge.yml`;
  - `scripts/payload_manifest.txt`.
- Kept current: `.github/dependabot.yml`, `.github/upstream-watch.tsv`,
  `internal/agent/mcptools/testdata/crm/relaticle.json`.
- The pinned tests the inventory names for the recipe list. Tagged tests are grepped before any
  counted list changes.
- `scripts/mcp_live_integration.sh` and `internal/webauth/mcp_resources_live_integration_test.go`:
  the `crm` leg.

---

### Task 1: The agent writes the team's CRM as each person

- [x] **Step 1: Measure Relaticle 3.14.1 on Postgres 18.7** (spec, "Where Relaticle's database
  lives"): its migrations, then the MCP cycle of the probe. If they fail, take the spec's
  fallback, a dedicated `postgres:17`, and record why.
- [x] **Step 2: Failing tests, Aura side.**
  - `TestMCPTokenClaimsCarryIdentityProfile`;
  - `TestAllowedMCPResourceAcceptsCRM`: `http://aura-crm:8080/mcp` and
    `http://127.0.0.1:8098/mcp`, each with and without `/`, are allowed; `http://aura-crm:8080/`
    is refused;
  - `TestCRMRecipeTableIsAuthoritative` and the table pin in `TestMCPToolRiskRecipeTablesUnchanged`;
  - `TestCRMHidesEmailTools`;
  - the egress case;
  - the catalog and first-party pins;
  - `TestEnsureCRMDatabase` (db_integration).
- [x] **Step 3: The overlay.** Build it, then run the live leg against it. That leg mints with
  `LiveMCPTokenIssuer`, under a real `aura serve`, and checks:
  - 39 tools;
  - an email tool refused by name;
  - a wrong `aud`, another key, a missing `email`: each 401;
  - eight racing first calls: one user;
  - two subjects: the same record, each named as its writer.
- [x] **Step 4: Aura wiring** until the Step 2 tests pass: compose, installer, updater, publish
  step, payload manifest.
- [x] **Step 5: Kept current without anyone remembering it** (operator, 2026-12-05: "come lo
  manteniamo in automatico?").
  - **Detection, minor and patch versions.** Add `/docker/aura-crm` to Dependabot's `docker`
    ecosystem, in its own group `relaticle`. Then a red Relaticle bump does not hold back the
    other base images. The tag is real: `ghcr.io/relaticle/relaticle:3.14.1` resolves to
    `bb99ea61…`, the measured image.
  - **Detection, majors.** The `docker` ecosystem ignores every major. So
    `.github/upstream-watch.tsv` gets a `relaticle` row (kind `release`, reviewed `3.14.1`), which
    turns the Monday security scan red on a new release until someone reviews it (CLAUDE.md, "No
    ignore that hides a vulnerability").
  - **Trivy.** `scripts/security_scan/images.sh` lists every compose image, so the new service is
    scanned by adding it. Check that `aura-crm:local` maps to the edge tag the way `aura-ingest`'s
    does.
  - **Drift caught by CI on the bump's PR.**
    - The patch fails the build if upstream moved the three files.
    - `testdata/crm/relaticle.json`, the 39-tool `tools/list` captured from the pinned image, is
      checked against the risk and hidden tables in both directions
      (`TestCRMTablesCoverThePinnedToolList`).
    - A live check compares the running image's `tools/list` with that file, so an upstream tool
      that the file lacks turns the PR red. Until then, at runtime, that tool is destructive:
      fail closed.
    - The Italian parity test of Task 2 turns red on new English keys.
  - **Merging.** It follows the CLAUDE.md rule for sidecar images. A green PR: read the release
    notes, merge, then check the container on the VM. A red one: close Dependabot's PR, and move
    the digest, patch, tables and translations in one commit of Claude's own.
- [x] **Step 6: Live.**
  - Here: the stack from `compose.yaml` with the overlay, `aura-crm` installed for an identity,
    and one agent turn in which the model creates, updates and deletes. The delete raises a card.
    This runs through `aura-model-in-the-loop` when no model key is available.
  - Then the verification section; push; stop for the operator, whose VM run follows the merge.

### Task 2: Relaticle speaks Italian

- [x] `lang/it` and `lang/it.json` from the image's `en`, plus the vendor `it` directories of
  custom-fields, flowforge and activity-log, the import wizard's `it`, and `it` in
  `available_locales`.
- [x] A test that every `en` key has an `it` key, and that no `it` value is left in English
  except where the two languages agree.
- [x] `APP_LOCALE=it`.
- [x] Live: a new workspace's stage options and field names come back in Italian from
  `get-crm-schema-tool`, and a tool error answers in Italian.
- [ ] The operator checks the names the cockpit shows. Recreate the workspace on the VM.

### Task 3: The agent's skill, the backup, the closing run

- [x] Skill `crm-aura`: schema first, search before create, stage names from the schema.
- [x] Make the nightly `pg_dump` cover `aura_crm`, with a restore drill.
- [x] prd.md §13: the amendment, recording the measured run.
- [ ] Closing E2E on the VM: the requirements §14 scenarios. Count the duplicates the agent
  creates, against zero. Run in the cloud container with this session as the model on
  2026-12-05: 0 duplicates over three turns. A second identity read the first one's records and
  wrote as itself, the same day; its run found that a new identity waited up to five minutes for
  its sidecar grants, now minted at creation (the verification file). Still open: the lab VM and a
  real model.
