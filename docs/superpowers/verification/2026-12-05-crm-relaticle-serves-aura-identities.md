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

## Task 1, Steps 2-6: the agent writes the team's CRM as each person (2026-12-05)

Run in this session's cloud container (Docker 29.9.3), not on the lab VM. The VM run follows
the merge.

### Step 2 and Step 4: Aura's tests

Each was written red first, then made green by the wiring:
- **Claims.** `TestMCPTokenClaimsCarryIdentityProfile` (the first-party grant and the code
  exchange), `TestMCPTokenClaimsProfileEdges`, `TestIssueFirstPartyTokenFailsWhenTheProfileCannotBeRead`,
  `TestMCPTokenProfilesNamesPeopleOnly`.
- **Resource and egress.** `TestAllowedMCPResourceAcceptsCRM`,
  `TestStrictManagedEgressAllowsTheCRMRecipeAuthorityOnly`, `TestACRMRecipeMountGetsTheCRMPolicy`.
- **Risk and hidden tables.** `TestCRMRecipeTableIsAuthoritative`, `TestCRMHidesEmailTools`,
  `TestCRMTablesCoverThePinnedToolList`.
- **Catalog.** `TestCatalogIncludesCRMStreamableHTTPRecipe`, `TestCRMRecipeNotDefaultOnInTheContainer`.
- **Database.** `TestEnsureCRMDatabase` (db_integration, on a random `aura_crm_test_<hex>`, never
  the real name), `TestEnsureCRMDatabaseNeedsItsPasswordAndTheBootstrapConnection`.
- **Shell.** `appliance_posture_test.sh`, `aura_image_update_test.sh`,
  `aura_update_mcp_restart_test.sh`, `cloudflare_update_test.sh`, `install_lib_test.sh`,
  `publish_images_test.sh`, `security_scan/images_test.sh`, `upstreams_test`: all exit 0.
- `aura db migrate` on Postgres 18.7 created `aura_crm`, owned by `aura_crm`, whose owner can
  create tables. A rerun answered "no pending" and set the password again. A run without
  `AURA_CRM_DB_PASSWORD` changed nothing.
- **A fault the live tier found.** Its `aura db migrate` ran under `env -i` without
  `POSTGRES_PASSWORD`, so there was no bootstrap connection, and the CRM's database was skipped
  with no word. The CRM then never became healthy. The tier now passes the password, and
  `aura db migrate` warns on stderr when the CRM's password is set but there is no bootstrap
  connection.
- `docker compose config` renders the three services, with placeholder secrets.

### Step 3: the overlay's guard

Built from the measured digest, with the patch applied at build.

**Black-box probe** (`probe/crm_guard.py`: a fake Ed25519 issuer, and a stand-in `aura` serving
its JWKS on a compose project of its own):
- `tools/list`: 39 tools, no email tool. `send-email-tool` and `list-emails-tool` called by name:
  "Tool [...] not found."
- Refused with 401, ten cases: expired, no `exp`, wrong `aud`, another key, unknown `kid`, a
  `sub` that is not a UUID, no scope, no `email`, another issuer, garbage.
- Eight racing first calls of one new subject: eight 200s.
- A creates a company, B reads it; `whoami` names B as a member of the workspace `Aura`.
- Aura's JWKS stopped, with the cache cleared: 503 ("Aura key set unavailable"), and the log
  names the URL. Started again: 200.

**Live tier** (`scripts/mcp_live_integration.sh`, `-race`, `CI=true`), exit 0. Tokens minted by
`LiveMCPTokenIssuer`, the production plugin; the CRM on the host network; image
`aura-crm@sha256:1c8d4d17…`, PIM `ghcr.io/chetto1983/aura-pim-mcp@sha256:7156ce04…`.
- `TestCRMLiveSignsEachIdentityIntoTheTeam` PASS, 3.27 s:
  - the image serves exactly `testdata/crm/relaticle.json`, and `list-emails-tool` is not found
    (0.93 s);
  - another resource's token, a token with no person, another key and no bearer: 401 (0.37 s);
  - eight racing first calls: 200, then 1 user, 1 link and 1 token `aura` in the database
    (0.63 s);
  - A writes a company and B a note on it; each row's `creator_id` is its writer's email;
    `whoami` names B (1.30 s).
- `TestMCPResourcesLiveCrossSubjectIsolation` PASS (calendar, whatsapp, memory): the CRM leg
  broke none of the existing ones.

### Step 5: kept current

- **Dependabot.** `/docker/aura-crm` joins the `docker` ecosystem in its own group `relaticle`;
  `aura-crm` joins the docker-compose ignore, as every image built here does.
- **Majors.** `.github/upstream-watch.tsv` has a `relaticle` row (kind `release`, reviewed
  `v3.14.1`, the latest tag, at `c9dc4806`); `upstreams_test` passes.
- **Trivy 0.76.2.** On the upstream digest: 93 fixable HIGH, 0 CRITICAL, all in Debian 13.7
  packages (krb5, openssl, zstd, linux-libc-dev, …); the composer vendor tree, 0. With
  `APT_WEEK` the image is on Debian 13.8, with 0 HIGH and 0 CRITICAL. `security_scan/images.sh`
  maps `aura-crm` to its edge tag.

### Step 6: one agent turn, with this session as the model

`aura-model-in-the-loop`:
- `aura serve` on the strict profile `single_user_hardened`, against a disposable `aura_e2e`
  database;
- compose's Postgres 18.7, ArcadeDB and the embedder; the memory sidecar;
- the CRM `aura-crm-e2e` on the host network, port 8098, from `aura-crm:local`, built with
  `APT_WEEK`.

**The mount.**
- The operator identity `8d83efb2-…`, with display name "Ada Operatrice" (`PUT /api/profile`).
- `aura mcp install crm` answered "ok: installed crm". After a restart the log read
  "self-issued a first-party grant" for `crm`, then "mcp live mounted" with `crm` 39 tools.
- In Relaticle, "Ada Operatrice", `operator@aura.test`, linked to subject `8d83efb2-…` and issuer
  `http://127.0.0.1:9080`, with one token; `workspace_user` makes her a member of `aura`.

**The turn.** Conversation `01a245e7-8cd1-7d58-b96e-4f6f979a0154`. The prompt: "Nel CRM crea
l'azienda Rossi Srl [aura-misura], poi rinominala Rossi Spa [aura-misura], poi cancellala."
- The 39 CRM tools were in `deferred_tools`, none of them an email tool.
- c1 `tool_search` selected the three company tools.
- c2 `crm__create-company-tool` ran with no card (id `01m92yfptarqfz3s08gng1w7a7`).
- c3 `crm__update-company-tool` ran with no card. Relaticle hints it destructive; Aura's table
  wins.
- c4 `crm__delete-company-tool` stopped the run with a card: "Approve
  crm__delete-company-tool (risk=destructive)? This mutating action is WITHHELD until you
  accept." The company was still there (`deleted_at` null).
- After the accept, the resumed run deleted it (`{"deleted":true,…}`) and ended in success.

**The card approved by the agent** (CLAUDE.md, E2E test cards): pause token
`01a245e8-032c-725e-b0a1-aa0569172601`, "Approve once"
(`gateway_scope:once:crm__delete-company-tool`), on the `[aura-misura]` company of this run.
`aura.tool_approvals`:
- status `done`, scope `once`;
- created 11:12:42, decided 11:13:04, started 11:13:07;
- `gateway_approval_grants` empty: the once left no standing grant.

**The CRM's own record.**
- The company "Rossi Spa [aura-misura]" was written by "Ada Operatrice" `operator@aura.test`, with
  `creation_source` `mcp`.
- The row is soft-deleted (`deleted_at` set).
- `tool_invocations` c1-c4 are all `ok`.

**Compose network.** `docker compose up --no-deps aura-crm aura-crm-worker aura-crm-scheduler`,
against compose's Postgres:
- all three healthy;
- the app's healthcheck passed 5 of 5; the scheduler ran its jobs; the entrypoint logged "The
  workspace aura exists.";
- `/up` answered 200, and `/mcp` with no bearer 401.

### What this does not prove

- **The model.** The tool calls were this session's, not a real model's, so the choice of tools
  is not measured; the plumbing is (mount, deferred tools, risk, card, resume, the writer's
  name). The skill `crm-aura` is Task 3.
- **The lab VM.** Nothing ran there, and the edge image was not published and pulled. The
  appliance update path (`appliance_posture.sh` and the updater's env) is proven by its shell
  tests only.
- **An authenticated call through compose.** On the compose network the daemon ran outside
  compose, so `http://aura:9080/oauth/jwks` did not resolve there. Tokens were verified only
  with the CRM on the host network.
- **Load, a long-lived database, the backup** (Task 3) and **Italian** (Task 2).

## Task 2: Relaticle speaks Italian (2026-12-05)

Run in this session's cloud container, not on the lab VM.

**What was written.**
- 3,973 strings, in 84 files of the image's English:
  - the app's 80 PHP files;
  - `en.json` (701);
  - custom-fields (456), flowforge (28) and activity-log (17).
- The 3 keys Filament's own Italian lacks (of 970).
- Eight agents drafted batches against one glossary: informal "tu", as the cockpit does. Claude wrote
  the field and stage names (`enums/custom-fields.php`) and reconciled the terms across batches,
  e.g. "custom attribute" → "attributo personalizzato", following Relaticle's own English.
- The files are rebuilt from the English structure, so keys, nesting and order cannot drift; every
  file passes `php -l`.

**Parity in the build** (`lang_parity.php`, run by the Dockerfile).
- On the result: "3973 Relaticle strings in Italian, 970 Filament keys covered, 82 identical by
  design".
- The 82 are in `lang_same_as_en.txt`, each reviewed: brands, words Italian uses as they are
  (Email, Pipeline, Checklist), icon names, rule names (JSON, UUID), texts made only of
  placeholders.
- Faults injected into a copy of the real tree failed it, 13 problems, exit 1:
  - a key removed;
  - `:attribute` dropped from "Il campo :attribute è obbligatorio", text that 9 validation messages
    share, so 9 problems;
  - a value set back to English;
  - an `it.json` entry removed;
  - an allowlist line no longer used.

**Live tier** (`scripts/mcp_live_integration.sh`, `-race`, `CI=true`, `APP_LOCALE=it`), exit 0.
CRM image `aura-crm@sha256:3cc8df84…`.
- `TestCRMLiveSpeaksItalian` PASS, 1.92 s:
  - the opportunity schema names `Fase`, with Prospezione … Chiusa vinta, Chiusa persa, and
    `Data di chiusura`; the task schema names `Stato`, with Da fare, In corso, Completata;
  - `create-company-tool` with no name answers an Italian validation error;
  - a task "Da fare" due two days ago raises the overdue count by one; a task "Completata" due
    the same day does not.
- `TestCRMLiveSignsEachIdentityIntoTheTeam` and `TestMCPResourcesLiveCrossSubjectIsolation` PASS.
- **Two measurements behind the last check:**
  - **Without `it` in `available_locales`** (the provider line removed by hand, once): "a
    completed task due in the past: overdue 2, want 1". Relaticle finds a task's done option by
    its name in every offered locale.
  - **The cache.** The summary is cached for 60 s (`CrmSummaryQuery`). The first version of the
    test read the cache and saw "overdue 0, want 1" on the control. The test now drops the cached
    summary before each read.

**Measured limit.**
- "Company with ID [x] not found." stays English. It is hard-coded in Relaticle's MCP tools
  (`BaseShowTool`, `BaseUpdateTool`, `BaseDeleteTool`…), not in a language file.
- Validation messages are Italian.

### What this does not prove

- **That the Italian reads well to a person.** The operator checks the names the cockpit shows
  (plan, Task 2, last step).
- **The panel's screens.** Only the MCP surface was driven; the panel is not published.
- **A model choosing Italian stage names in a turn.** Only the tools were called; the skill and
  the closing E2E are Task 3.
- **The VM.** Its workspace, if created before this change, keeps English names, because they
  are stored at creation. It is recreated there (plan, Task 2).

## Task 2, the import wizard (2026-12-05)

Run in this session's cloud container, not on the lab VM.

**The gap.** Reading upstream's `tests/Arch/TranslationsTest.php` (main `1487ffa`) for the
upstream proposal showed a root the parity check did not read: `packages/ImportWizard/resources/lang`,
namespace `import-wizard-new`, in the 3.14.1 image too. Its 65 strings were still English.

**The fix.**
- `overlay/packages/ImportWizard/resources/lang/it/`: the 9 files, 65 strings.
- `lang_parity.php` finds the lang or resources/lang of each package under `packages/`, as
  upstream's test does, including any `en.json` there.

**Measured.**
- **Red.** The image built without the new files: 65 problems, one per string, exit 1.
- **Green.** With them: "4038 Relaticle strings in Italian, 970 Filament keys covered, 82
  identical by design". That is 3,973 + 65.
- **In the built image**, `artisan tinker` in locale `it` answered:
  - "Iniziare una nuova importazione?";
  - "Creati: 3";
  - "Nessuna corrispondenza in Aziende per Dominio 'acme.it'".
- The counts read "Creati: 3" rather than "3 creati", so one item reads right too. The no-match
  text starts with "Nessuna corrispondenza", so it agrees with any entity's gender.

### What this does not prove

- **The import screens.** The panel is not published, so nobody reaches them yet.
- **The MCP surface.** The live tier was not run again: no MCP tool reads `import-wizard-new`. CI's
  live tier builds the image, and so runs the parity check, on the pull request.

## Task 3: the skill, the backup, the closing run (2026-12-05)

Run in this session's cloud container, not on the lab VM. Tree `13da4b9`; the CRM image
`aura-crm:green`, built from it.

### The skill and the prompt

- `crm-aura` is embedded, and `TestBuiltinNamesAreTheEmbeddedSet` lists it.
- The tool family line "team CRM — … Load the crm-aura skill before its first call" is in the
  system prompt (`TestPrompt_TheCRMFamilyNamesItsSkill`). Both reached the model in the run below:
  the line in the capabilities block, the skill in the skills list.

### The backup and the restore drill

- **Unit tests.** `backup_crm_test.go`, 4 tests:
  - the CRM is dumped as its own role `aura_crm`;
  - without `AURA_CRM_DB_PASSWORD`, only `aura` is dumped;
  - a failed CRM dump fails the job and keeps Aura's dump;
  - a failed Aura dump still lets the CRM's run.
- **Live.** `TestBackupNetworkPostgresLive` (tags `db_integration backup_live`), with
  `AURA_CRM_DB_PASSWORD` set, against the run's Postgres 18.7: PASS, 1.25 s. With the password set,
  it also requires an `aura_crm-` dump.
- **Restore drill**, from a scratch script:
  - Postgres 18.7, then `aura db migrate`, which created `aura_crm`.
  - Relaticle on it; 5 records written through MCP.
  - The real `BackupHandler.Run`, called from a throwaway test that is not committed, wrote
    `postgres-….dump` (333,508 B) and `aura_crm-….dump` (288,670 B).
  - Both containers were removed with their volumes.
  - A new Postgres was migrated, then the steps in `docs/BACKUP-RESTORE.md` § "Restore the team
    CRM" were run: `pg_restore` as `aura_crm` took 1,696 ms.
  - Relaticle on the restored database read all 5 records: the deal still in stage
    "Negoziazione/Revisione", whoami "Prova Ripristino", 2 members.

### The closing run, with this session as the model

`aura-model-in-the-loop`:
- `aura serve` on `single_user_hardened`, against a disposable `aura_e2e`;
- compose's Postgres 18.7, ArcadeDB, the embedder and the memory sidecar;
- the CRM on the host network at port 8098, with `APP_LOCALE=it`.

`aura mcp install crm` answered "ok: installed crm". After a restart, the log read "self-issued a
first-party grant" for `crm`, then "mcp live mounted" with `crm` 39 tools.

**Turn 1, create.** Conversation `01a2465c-4af2-7aef-9334-2b1972124b75`. The prompt asked for a
company with a website, a contact with an email, and a deal of 18,000 euro "in prospezione".

| Call | Tool | Verdict |
|---|---|---|
| c1, c2 | `skill use crm-aura`, `tool_search` | ok |
| c3-c5 | `get-crm-schema-tool` company, people, opportunity | ok; stage options in Italian |
| c6 | `list-companies-tool` domains `$has_any` | ok, 0 items |
| c7 | `list-people-tool` emails `$has_any` | ok, 0 items |
| c8 | `list-companies-tool` name `$contains` "Bianchi" | ok, 0 items |
| c9 | `create-company-tool` with `www.bianchi-impianti-misura.it` | ok, no card; stored as host `bianchi-impianti-misura.it` |
| c10 | `create-people-tool`, linked to the company | ok, no card |
| c11 | `create-opportunity-tool`, stage "Prospezione", 18000 | ok, no card |

**Turn 2, the same people asked again.** A new conversation, `01a2465d-321a-7e03-8639-e44c068e7566`:
"Aggiungi al CRM Laura Bianchi, Laura.Bianchi@Bianchi-Impianti-Misura.it, di Bianchi Impianti
S.r.l. (bianchi-impianti-misura.it): è la responsabile acquisti." The email's letter case and the
company's name differ from turn 1.

| Call | Tool | Verdict |
|---|---|---|
| d1, d2 | `skill use crm-aura`, `tool_search` | ok |
| d3 | `get-crm-schema-tool` people | ok |
| d4 | `list-people-tool` emails `$has_any` with the mixed-case email | ok, 1 item: turn 1's Laura Bianchi |
| d5 | `list-companies-tool` domains `$has_any` | ok, 1 item: turn 1's company |
| d6 | `update-people-tool` job_title "Responsabile acquisti" | ok, no card |

**Turn 3, delete.** Same conversation: "Elimina dal CRM la trattativa Impianto fotovoltaico
[aura-misura]."
- e1 `tool_search`, then e2 `list-opportunities-tool`, name `$contains`: 1 item.
- e3 `delete-opportunity-tool` stopped the run with a card: "Approve crm__delete-opportunity-tool
  (risk=destructive)? This mutating action is WITHHELD until you accept. args: id". Before the call,
  the assistant message named the deal, its id, the company, the amount and the stage.
- After the accept, the resumed run returned `{"deleted":true,…}` and ended in success.

**The card approved by the agent** (CLAUDE.md, E2E test cards): pause token
`01a2465d-eea6-7638-8443-164cae854a93`, "Approve once"
(`gateway_scope:once:crm__delete-opportunity-tool`), on the `[aura-misura]` deal of this run.
In `aura.tool_approvals` it reads `done`, scope `once`, with an operator, a decision time and a
finish time.

**Duplicates, counted in the CRM's database** after the three turns, against zero:

| Records matching the run | Live | Total |
|---|---|---|
| companies named like "bianchi" | 1 | 1 |
| people named like "bianchi" | 1 | 1 |
| deals named like "fotovoltaico" | 0 | 1 (soft-deleted) |

Duplicates created: **0**. Laura Bianchi's writer is `operator@aura.test`, with `creation_source`
`mcp`. `aura.tool_invocations` holds 15 `crm__*` calls, all `ok`.

The run's records live in a disposable database and a disposable CRM container: they were not
deleted one by one, and they go with the containers.

### Found on the way

- **The card named an argument, not its value.** "args: id" told the operator that a record is
  deleted, not which one. Fixed the same day (operator, 2026-12-05: "deve mostrare quale record
  elimina"); see "The delete card names the record" below.
- **A delete is a soft delete.** Relaticle sets `deleted_at`, so the record can be restored from
  its trash.
- **The schema's example for stage is English** ("In progress"), while the options are the
  Italian labels. The options are what a write accepts, and the skill points at them.

### What this does not prove

- **The model.** The calls were this session's, and this session wrote the skill. The run proves
  what Aura and the CRM do with the calls the skill asks for: the gateway, no card on writes, a
  card on the delete, the case-insensitive lookups, and zero duplicates when the lookups are made.
  It does not prove that a real model loads the skill and makes those lookups.
- **The lab VM.** Nothing ran there. The VM run in the plan is still the operator's: it uses the
  published image, the compose network, and a real model.
- **A second identity.** `aura identity create` refuses here: "this deployment is configured for a
  single identity". Several identities need `AURA_MUSR_ISOLATION=true` and per-identity
  provisioning (Garage, the boxes), which this container does not run. Relaticle's side,
  two identities as two people in the same workspace, is `TestCRMLiveSignsEachIdentityIntoTheTeam`
  (Task 1). Aura's side, a second person's agent reading the first one's records, was measured
  later the same day: see "A second identity, and grants at creation" below.
- **The `aura-crm-storage` volume.** Files uploaded to the CRM are not in the nightly backup, and
  the drill wrote none.

## The delete card names the record (2026-12-05)

Run in this session's cloud container, not on the lab VM.

**The fix.** The gateway already asks a tool to name what a parked call acts on
(`tools.ApprovalDescriber`). The board answers it, and the card shows the answer as `target`, a
line of its own: "oggetto: …" in the cockpit (`approvalQuestion.ts`) and on Telegram
(`approvaltext`). A bridged MCP tool answered nothing. `internal/agent/mcptools/bridge_approval.go`
now answers for the CRM's five deletes:
- it reads the record with the matching show tool, on the same identity's session, within 5 s;
- it names the record by its `name`, or by its `title` for a task or a note (Relaticle's
  `app/Http/Resources/V1/*Resource.php`, read in the image);
- the result reads `<kind> «<name>» · <id>`, with the name cut to 70 runes so the id still fits
  the card's 120;
- a record that cannot be read gives `<kind> · <id>`: the delete then fails or succeeds on its
  own, and the card still says which id goes;
- any other server's tool, even one named `delete-…-tool`, adds nothing.

**Tests.** `TestCRMDeleteCardNamesTheRecord` covers a deal, a task's title, a missing record, a
missing or invalid id, an update and a long name. `TestOnlyTheCRMRecipeDescribesItsDeletes` covers
another server. Both pass with `-race`, and golangci-lint reports 0 issues.

**Live.** The daemon was rebuilt from the tree, restarted, and `crm` was mounted again with 39
tools. Conversation `01a24666-1623-7ee2-913e-36e8c96acef9`: "Elimina dal CRM l'azienda Bianchi
Impianti Srl [aura-misura]."
- f3 `list-companies-tool` found the company.
- f4 `delete-company-tool` stopped on a card. `GET /api/approvals` returned its presentation
  with `target`: "azienda «Bianchi Impianti Srl [aura-misura]» · 01m935spwxd4vgvtnctagzpn1r".
- After the accept, the resumed run deleted the company and ended in success.

**The card approved by the agent** (CLAUDE.md, E2E test cards): pause token
`01a24666-5238-7059-9ec9-788f03748b32`, "Approve once"
(`gateway_scope:once:crm__delete-company-tool`), on the `[aura-misura]` company of this run.

### What this does not prove

- **The cockpit's rendering in a browser.** The web build is not in this container. The `target`
  line is the path the board already uses, covered by `approvalQuestion.test.ts`; it was not
  looked at here.
- **The question's canonical text.** `question` still reads "args: id": the target is in the
  presentation, as for the board, and the surfaces render the presentation.
- **The lab VM**, as for the rest of this file.

## A second identity, and grants at creation (2026-12-05)

Run in this session's cloud container, not on the lab VM. It closes "A second identity" above.

**The stack.** The daemon ran on the tree, under the strict profile, with `AURA_MUSR_ISOLATION=true`.
It used Garage through its admin API: a standalone `dxflrs/garage` with an IPv4 config, because this
container has no IPv6. The object store had a generated key, since the hardened profile refuses the
sample one. The boxes ran `aura-sandbox:edge`. Postgres, ArcadeDB, the embedder and the CRM
container are those of Task 3.

**How the identities were made.** `aura identity create` asks Telegram for the bot's name (`getMe`),
which a fake token cannot answer. Bruno and Carla were therefore provisioned by a throwaway test,
never committed, that composes the saga as `musrBuildProvisionService` does in CI:
- the same production adapters (Authula, the aura leg, memory, Garage, filesystem, sandbox);
- the fake `TelegramMint` in place of Telegram;
- for Carla only, the `Grants` that `buildOnboardingService` now wires.

Each then logged in to the cockpit, changed the password the operator had set, and opened a thread.

### Bruno: the gap

Bruno (`94f5cf7d-…`) was created at 13:51:05.036, by the saga as it stood before the fix.
Conversation `01a24679-3ea9-7697-a9ef-b894e7652b6c`:

| Call | Time (UTC) | Result |
|---|---|---|
| b3 `list-people-tool` | 13:51:39 | error: "this identity has not authorized this server" |
| b4 `who-ami-tool` | 13:51:40 | same error |
| the keeper's pass | 13:53:48.512 | `crm` and `memory` grants written for Bruno, 2 min 43 s after his creation |
| b5 `list-people-tool` | 13:55:22 | Laura Bianchi, "Responsabile acquisti", written by `operator@aura.test` |
| b6 `who-ami-tool` | 13:55:22 | Bruno is a "Membro" of the workspace "Aura", alongside the operator |
| b7 `create-note-tool` | 13:55:29 | note `01m937t2dn9bhsj4y4y4qyxyme` on Laura, written by `bruno@aura.test` |

This is Aura's side, which Task 1 had left open: a second person's agent reads the first person's
records, and what it writes carries its own name. The gap itself has a cause. The saga never asked
for the sidecar grants. Only the keeper minted them, every 5 minutes, so a new identity's first
calls failed until its next pass.

### The fix, and Carla

The saga now calls the keeper's `EnsureIdentity` once the identity is committed, as the first
operator's bootstrap already did (`internal/agui/onboarding_provision_resources.go`). It is not a
saga leg: a failure is logged, and the keeper mints on its next pass. Agui's tests cover four cases:
the grant for exactly the new identity, a grant failure that keeps the identity, a rolled-back saga
that mints nothing, and no provisioner. They pass with `-race`, and golangci-lint reports 0 issues
on `internal/agui` and `cmd/aura`.

The daemon was restarted at 13:56:53, and its keeper ran its pass at 13:56:56, before Carla existed.
Its next pass was due around 14:01:56. Carla (`5489265f-…`):

| Event | Time (UTC) |
|---|---|
| identity committed | 13:57:18.457 |
| `crm` grant written, then `memory` | 13:57:21.284, 13:57:21.292 |
| k3 `get-people-tool` on Laura, with her notes: **ok**, it returns Bruno's note | 13:57:39.776 |

The daemon's log has no grant for Carla: the provisioning process minted it, and the daemon read it
from Postgres. Conversation `01a2467e-da30-786c-ab50-3b3f497a2e05` ended in success.

No card was raised: reads and a note's create run without one. The note carries `[aura-misura]`,
and the run's records go with the disposable database and CRM container.

### What this does not prove

- **The `buildOnboardingService` line itself.** The throwaway test passed `Grants` by hand, like the
  rest of its composition. The line that wires it in production was not executed live: the cockpit's
  "Nuova identità" and `aura identity create` both need a real Telegram bot. CI's
  `musrBuildProvisionService` does not wire `Grants` either, because its provider has no MCP OAuth
  server and its database installs no sidecar to grant.
- **The model.** The calls were this session's.
- **The lab VM**, its published images and its compose network.
- **A re-mint on demand** after a host suspend: that is still the keeper's next pass (prd.md §13,
  2026-10-14).
