# CLAUDE.md

Project guidance for Claude Code (claude.ai/code) on this codebase.

- **Spike findings for Aura** (implementation patterns, constraints, gotchas — skills self-extension, sandbox runtime, MCP live servers, AG-UI gateway, Telegram channel) → `Skill("spike-findings-Aura")`
- **Consolidation 2026-10-09 — Aura hosts the year's work.** PMSync, StickyFlow, wpt-iot,
  sacchi_agent, Market_MCP, and the readings of OpenDots, SVAR and Rag_Full_Version hand Aura
  **behaviours, never code**: an ordered inventory, with the measurement that gates each
  landing, in `docs/superpowers/specs/2026-10-09-consolidation-best-of-design.md` (prd.md §1).
- **What is open → `docs/superpowers/ROADMAP.md`** (operator, 2026-12-23): the plans in progress, what
  is next, what each open plan still misses, what closed plans still owe, and the state of the
  consolidation items. Read it before proposing or starting work.

## PRD-first principle — measure, then amend, then implement

**A PRD amendment makes sense ONLY after a real test.** Measure on the running stack, then
write the amendment to **record** the measurement, then implement. Never the reverse: an
amendment written on an assumption becomes a constraint nobody verified, which the code then
inherits as if it were a fact.

The PRD ([prd.md](prd.md)) remains the place where every architectural decision, target file,
env var and open question is documented — but it is a **record of what was measured**, not an
oracle. When a measurement contradicts the PRD, **the measurement wins** and the PRD is
corrected, citing date and evidence.

Every amendment also states **what the measurement does NOT prove**: a number without its
perimeter is another assumption in disguise.

The PRD has been consolidated since 2026-09-07 into 19 numbered sections. An amendment is a
dated bold paragraph in the right section, cited as `prd.md §N, YYYY-MM-DD`; never a new
`amendment #NNN` (the historic numbers live in git and in code comments, and stay there).

Measured price of not doing it (2026-08-07, a single session): the PRD pinned a model
artifact (`Qwen3-8B-Q4_K_M`, size + SHA-256) that was never downloaded and was replaced
mid-task; the env catalog still carried `AURA_DOCUMENT_CHUNK_MAX_TOKENS=512` from the Docling
era while the real ceiling is **2048 tokens**, declared by the EmbeddingGemma GGUF; and the
provenance paragraph was about to freeze an ArcadeDB schema instead of measuring what the
pipeline actually writes.

Operational corollary: **a green unit suite closes nothing.** The proof is the real E2E test
on the running stack, driven by the real agent (see §DEFINITION OF DONE).

## Q&A discipline (3 sequential gates, mandatory)

Every piece of work passes 3 gates (the contract is prd.md §18, Engineering and acceptance).
Mapping to the superpowers skills (since 2026-10-09; before that the workflow was GSD):

| Gate | What | Superpowers skill |
|---|---|---|
| **Gate 1 — Definition of Ready** (PRE) | Prerequisites done, open questions closed, machine-checkable acceptance, runnable smoke, target files ≤600 LOC, test plan, risk tier, migration, env catalog, commit template | `brainstorming` → spec in `docs/superpowers/specs/` → `writing-plans` → plan in `docs/superpowers/plans/` |
| **Gate 2 — Implementation Q&A** (DURING) | Per task: only the task's own tests, `time go test -race -count=1 -run '<names>' ./<touched package>/`, green before moving on; then commit and read the pre-commit hook (gofmt, vet, lint, file-size, dup on the staged files). Never `go build ./...` or a repo-wide sweep per task (about 1 h on WSL `/mnt/d`): the pre-push hook and CI run those. Refactor-on-touch, no deep nesting, no orphan TODO, no hard-coded env, 3-strike rule | `executing-plans` or `subagent-driven-development`, task by task with `test-driven-development`; `systematic-debugging` when something is red |
| **Gate 3 — Definition of Done** (POST, pre-merge) | Acceptance ticked, smoke green, integration + regression passing, coverage ≥85% on the full matrix (see §COVERAGE FLOOR 85%), mutation ≥70% killed (in CI), no goroutine leak, no data race, PRD updated | `verification-before-completion`, `requesting-code-review`, then the live run on the lab VM with its file in `docs/superpowers/verification/` |

**No shortcuts.** No "I'll fix it later". No "the PRD can be read from the code".

## Superpowers (official workflow since 2026-10-09)

The workflow is the superpowers plugin's (`obra/superpowers`): one spec per decision in
`docs/superpowers/specs/YYYY-MM-DD-<topic>-design.md`, one plan per implementation in
`docs/superpowers/plans/YYYY-MM-DD-<topic>.md` with checkbox tasks, TDD steps and verification
commands, task-by-task execution with one atomic commit per task, and a dated file in
`docs/superpowers/verification/` for every acceptance run. The format of the existing plans
(`Goal`, `Architecture`, `Tech Stack`, `Spec`, `Global Constraints`, `Review Focus`,
`Decisions taken while writing this plan`, `File structure`, the tasks) is the model: copy it,
do not invent another.

**The roadmap is `docs/superpowers/ROADMAP.md`, and `plans/` holds open work only (operator, 2026-12-23).**
- **A plan is added to the roadmap** in the commit that adds the plan.
- **A plan that closes** loses its roadmap row, and its file is deleted in the same commit. What it still owes moves to "Owed by closed plans" first. A plan replaced by another decision goes the same way, with the reason in the commit body.
- **Closed means** its verification file says so and nothing is owed that only the plan describes. Checkboxes are not the evidence.
- **The one exception** is a closed plan whose numbered decisions the code cites: it stays, and the roadmap says why.
- **A deleted plan is read from git**, with the command in the roadmap's last section.

**Review cadence (operator's rule, 2026-11-30).**
- **Right the first time.** Risky tasks (gateway, approvals, runner, concurrency, security) get `opus` for the implementer and the review, and so does the final whole-branch review. Every other subagent runs on `sonnet`: implementers and reviewers of the other tasks, re-reviews of a fix diff, builder checks and plan reviews. Every dispatch names its model, because an omitted one inherits the session's. Every implementer brief carries an adversarial self-test to run before committing: fail closed on any error, boundary inputs, Go JSON → jsonb → Go round trips, two answers or resumes racing, a restart in the middle.
- **One review per task.** A fix round opens only for a Critical or Important finding, or for spec ❌.
- **Minors never get their own round.** They go in the ledger and are fixed in the next commit that touches their files, or in one sweep at phase close. Every minor is still fixed.
- **One final whole-branch review** before the push.
- **Severity needs a concrete victim.** A reviewer rates a finding Critical or Important only with a concrete scenario in which a user or an identity suffers the harm on the real stack, checked against what already contains it (the box, RLS, the gateway). A finding with no such scenario is a Minor and reopens nothing.

**Efficiency rules (operator's rule, 2026-11-30).** Measured cost: between 2026-11-26 and 2026-11-30 the approval subsystem was rebuilt several times (Task 14 deleted machinery from earlier tasks, 64 minors piled up, the rm gate took three review rounds for damage the box already contained).
- **Threat before defence.** Before designing a check, gate or guard, write in three lines what it protects, from whom, and what already contains that harm. If something already contains it, the check is not built.
- **Not a prison (operator, 2026-12-03).** Aura gates only destructive or irreversible actions: sends (anything that emails someone, event invitations and RSVPs included), deletes that cannot be undone, unsubscribe. A move, to Trash included, can be undone and is not gated (operator, 2026-12-14). Memory is not destructive (operator, 2026-12-11 and 2026-12-12): merges, supersedes, batches and `memory_forget` run without asking. Reads, writes to the operator's own data, `web_fetch`, the browser and the shell run without asking, in chat and in scheduled runs, as in Cowork and Claude Code. Measured cost of the opposite: the trial-consent design bound every tool, then domains, then MCP digests, and on the VM refused a plain calendar read.
- **A card shows what it approves (operator, 2026-12-16).** An approval card shows every argument's value (recipient, subject, body), in the cockpit and on Telegram: nobody can accept what they cannot see. A value whose input-schema property is `writeOnly: true` shows as `••••`; the server marks its secrets, Aura keeps no list of field names.
- **No technical ids for a person (operator, 2026-12-27).** What a person reads, on a page, in a notice, on Telegram or in Aura's own answers, never shows a UUID or another internal id. The model may read ids; the numbers people use (an invoice, an order, a followed mail) stay.
- **No per-MCP code in Aura (operator, 2026-12-14).** Claude Code adds no code for each MCP server, and neither does Aura. A tool's risk tier comes from the annotations its server declares, read by Aura's one classifier. A wrong annotation is fixed in the server (fork or upstream PR), never by a per-server table, mapping or fixture in Aura. The existing per-recipe tables in `internal/agent/mcptools/bridge_risk.go` break this rule and are removed as their servers' annotations are fixed.
- **Live before polish.** As soon as the first task of a plan works end to end, run a rough E2E on the lab VM, before the next tasks. Only what survives that run gets refined.
- **E2E on the VM at every step (operator, 2026-12-01).** Every task of a plan is a vertical slice that ends in something the running agent can do. Each task closes only after its own E2E on the lab VM: the task's commit put on the VM with `bash scripts/lab_vm_deploy.sh aura|ingest|all` (no push), the behaviour driven through the real agent. The push happens once, when all the plan's tasks are done (operator, 2026-12-16). Its verification file is then updated. A task that cannot be checked live on its own is merged into the task whose behaviour shows it. The next task does not start on an unverified one. After each task's E2E, stop and evaluate it with the operator before the next task, even under subagent-driven-development (operator, 2026-12-01: "conviene sempre fermarsi"; on Task 1 of the trial-consent core the stop caught a consent card and a mail draft that rendered as raw text, which every test had passed). This replaces building a subsystem layer by layer and finding on the VM, days later, that the layers do not fit: the 2026-11-26/30 loop.
- **Small plans.** A plan has at most 5-6 tasks, and each plan is checked live and pushed before the next one starts. A larger design is split into several plans.

**GSD has been retired since 2026-10-09** by the user's decision; its history is in git.
`.planning/` stays tracked as an archive (`git ls-files .planning` is the inventory) but no new
plan lands there, and its content is a dated assertion, not current state: compare
`last_updated` with `git log` (on a shallow clone, run `git rev-parse --is-shallow-repository`
before concluding that a path was never tracked). A test never writes evidence into
`.planning/`: it attaches it to the result (`testInfo.attach`). One live exception:
`.planning/spikes/` holds the spike sources the spike-findings skill runs. "Slice" and "Phase" are that
era's vocabulary: they appear in `.planning/`, in the spike-findings skill and in old commits,
not in the consolidated PRD.

## Installed skills

The inventory lives in `.claude/skills/` and `~/.claude/skills/`: `ls` is the source, not this
file. The model picks a skill by the `description` in its frontmatter — no list here makes it
more reachable. To find new ones: `/find-skills`, or
`npx skills add <owner>/<repo> --skill <name> --agent claude-code -y --copy` (`--copy`
materializes the skill in `.claude/skills/<name>/`; without it, it is a symlink into an
`.agents/skills/` store we do not keep). `.claude/*` is in `.gitignore`: a skill meant to be
versioned is added with `git add -f`.

A project skill never takes the name of a built-in command: `steward` was hidden by Claude
Code's `/steward` and became `aura-pr`.

## Behavioral rules (apply to every change)

- **NEVER SUPPOSE.** Read code before editing. If uncertain about an API contract, stop and ask.
- **READ THE DOCUMENTATION FIRST — ALWAYS.** Before writing a line against any external system (ArcadeDB, Postgres, LibreOffice, an MCP server, a library), read its documentation. Not after a failure, not "if the probe is unclear": first. Probing a live system to discover an API is guessing with extra steps, and it produces code that works by accident. Measured cost on 2026-08-01 alone: ArcadeDB's `vector.fuse` needs an options object, backticked names, and a `@rid, $score` full-text leg — all documented, all discovered by trial; `INT8` quantization was copied from the manual's production recommendation without reading the sentence that exempts corpora under 10K vectors; `LIST OF FLOAT` vs `ARRAY_OF_FLOATS` cost a failed write; and half an hour went into probing user management before the page said plainly that a user's databases CANNOT be widened after creation. Each was one page away. Cite the page in the code comment when the behaviour is surprising. Docs first for the shape of the API, the running binary second for what is actually shipped: ArcadeDB documents MCP tools its build does not ship, so a documented feature still needs confirming.
- **SEARCH THE ECOSYSTEM FOR THE WHOLE NEED FIRST (operator, 2026-12-01).** Before forking, building or briefing a component (backend, sidecar or UI), search the open-source ecosystem for a project that covers the WHOLE need, phrased as the need ("web client for mail + calendar + contacts over the Gmail and Graph APIs", "email editor"), not as the library already in the tree. Do it with `WebSearch`, `gh search repos` and the shadcn/npm registries.
  - **Record it:** the search goes in the spec or brief: queries, candidates, licence, activity, and why each one is taken or left.
  - **Evaluate by measuring:** run the candidate in a container on this host and probe it.
  - **Measured cost:** the aura-pim-mcp fork and the MailCraft spec (2026-11-21) were built for a need that Gofer (`cristianadrielbraun/gofer`, MIT, Go, alive since 2026-05) already covered: mail, calendar and contacts over the Gmail/People/Calendar APIs and Graph, multi-user, with RSVP. It was found only on 2026-12-01. The same day, a bespoke Tiptap mail editor had been briefed before `@react-email/editor` was looked at.
- **INVENTORY BEFORE INVENTION. ALWAYS.** Before writing a component, enumerate what the
  engine, the library or the package you already depend on ALREADY DOES. Read its function
  list, not its landing page. `gh api "search/code?q=repo:<owner>/<repo>+<Symbol>"` and a
  scan of the source tree take two minutes; the component you were about to write takes a
  week and then rots because nobody calls it. Measured on 2026-08-03: ArcadeDB's engine
  exposes **78 vector functions**, among them `SQLFunctionVectorRerank` — a declarative
  prefetch+rerank that re-scores a coarse candidate set against full-precision vectors in
  ONE query. `internal/rerank` had been written, had never acquired a caller, and was
  deleted the same morning. Likewise `vector.multiscore` / `hybridscore` / `rrfscore` /
  `normalizescores` were sitting in the engine while a Go fusion layer was being planned,
  and `vector.neighbors` takes a `{filter: <RIDs>}` so a graph traversal can pick the
  candidate set before ANN runs. The rule cuts BOTH ways and the second half is the one
  that costs money: the same search proved ArcadeDB has NO text-to-vector function at all
  (`SQLFunctionVectorEmbed`/`VectorEncode`/`VectorEmbedding` = zero hits), so "bring your
  own embedding model" is literal and the embedding sweep genuinely must be ours. Answer
  BUILD vs REUSE with a grep over the dependency, never with an assumption in either
  direction.
- **STOP BEFORE BESPOKE. ASK, DO NOT ASSUME.** The moment you are about to write a custom
  component, adapter, wrapper or protocol implementation against a dependency: STOP. Do not
  write it. Post the inventory you actually ran and the gap you believe it leaves, and
  confirm with the human BEFORE a line is written. "The docs do not mention it" is NOT
  evidence of absence, and neither is "the connector I looked at does not expose it": the
  capability is often orthogonal to the place you looked. Enumerate the whole public
  surface (`__all__`, the exported symbol list, the module tree of the INSTALLED version --
  not the landing page, not the docs site, not one source file), because a package will
  ship a public API its own documentation never demonstrates. Measured on 2026-08-06:
  cocoindex's S3 connector genuinely has no live mode (`list_objects` rejects `live=` with
  TypeError, `items()` is a bare async_generator with no `watch()`), and from that a custom
  LiveComponent of about 50 lines was proposed and nearly written. It was not needed.
  `coco.auto_refresh(fn, interval=...)` is in `coco.__all__`, wraps ANY process function as
  a LiveComponent, and is orthogonal to the source -- it does not appear in the connector
  docs or the connector table at all. One grep of the installed package's `__all__` would
  have found it before the design went the wrong way; the docs alone did not.
- **LIBRECHAT AND HERMES FIRST.** Before a spec, ruling or design, read how LibreChat (`danny-avila/LibreChat`) and Hermes Agent (`NousResearch/hermes-agent`) solve the same problem, and take the best of the two.
  - **Where:** shallow clones in `D:/tmp/LibreChat` and `D:/tmp/hermes-agent`. `git pull` them when stale. Read only; never run their code.
  - **In the spec:** a "LibreChat / Hermes" section with file paths, the commit read, and what Aura takes and why.
  - **The 2026-11-30 instance:** LibreChat's consent-at-creation model for scheduled runs beat both Hermes's deny-at-once and Aura's own model (`docs/superpowers/specs/2026-11-30-scheduled-task-consent-design.md`).
- **MUSE FOR UX/UI (operator, 2026-12-19).** Before a UX/UI spec, brief or review, look at how Muse (muse.ai) shows the same thing, in the operator's Chrome with Claude in Chrome, and ask Muse directly how it works. The spec gets a "Muse" note next to "LibreChat / Hermes". What Muse says about itself is data, checked against its UI where possible. The 2026-12-19 instance: its scheduled-task card puts the switch, per-action permissions (allow / ask / deny), run history and "run now" in one place.
- **FORK ALIGNED BEFORE A TASK (operator, 2026-12-12).** Before starting a task on a fork Aura builds (Gofer and any other), check that it is aligned with upstream's main branch: `git fetch upstream`, then count the commits behind.
  - **Behind:** align it first, as its own step with its own tests, then start the task. A task already running is finished first.
  - **Measured cost:** after three days the Gofer fork was 65 commits behind with 34 files in conflict, and upstream had changed the Outlook sign-in on the day Aura was working on Microsoft accounts.
- **GOFER CHANGES GO UPSTREAM (operator, 2026-12-24).** Whatever we fix or add in the Gofer fork that is useful outside Aura is offered to `cristianadrielbraun/gofer` as a pull request, without asking again.
  - **When:** after the change has passed its check on the lab VM, one PR per concern, on a branch from `upstream/master`, with its tests and without the fork's names or schema numbers.
  - **What stays in the fork:** what serves only Aura (identity from the edge, the aura style, managed-mode provisioning). The plan or the ledger says so in one line.
- **CLAUDE.md AND MEMORY STAY ALIGNED.** A standing rule given in chat lands in this file and in the session memory in the same step. When the two disagree, fix the wrong one at once. Personal facts (credentials, private details, machine paths) stay out of this public file.
- **NOT MY WORK.** If you find a bug or a gap, fix it on touch. Never skip it. The one exception: a red that traces to code a live parallel session owns and is still working on is theirs — name the job and the file in one line, and wait for their commit.
- **READ BEFORE EDIT.** Re-read a file you haven't touched in the last 5 messages.
- **3-STRIKE RULE.** Same failing approach max 3 times. On strike 3, stop and ask (or, if the cause is a contract gap, measure and record it in the PRD: §PRD-first principle).
- **NEVER MODIFY TESTS TO MAKE THEM PASS** unless the test itself is broken. Fix the code or rewrite the test with explicit justification in the commit message.
- **SCOPE CONTROL.** Do exactly what was asked. No unrequested features, refactors, or improvements.
- **FOLLOW EXISTING PATTERNS.** Never invent new approaches when codebase patterns exist.
- **THE BOX IS THE CONTAINMENT.** A model shell command runs in the identity's box, which has no host bind mount and no docker socket. Its mounts are only the identity's `/workspace` volume, a tmpfs and the caches (`internal/sandbox/usersandbox/translate.go`). Do not build regex or parse gates on command text to stop damage the box already contains. On 2026-11-30 the rm rule was removed after three review rounds each found a new fail-open hole. Keep the box invariants instead: `Binds: nil`, no host-side shell path for model calls, no docker socket. Breaking one needs the operator's word.
- **NO GOD CLASS.** Never create a file >600 LOC. Refactor on touch (split into `<name>_<concern>.go`). Legacy is forbidden too: remove old code and unused params. DARK CODE IS FORBIDDEN TOO.
- **CODE BASE RULES.** The code base must be clean and readable. Remove unnecessarily complex parts: the code must work the same way in a simpler implementation. In case of doubt read:
"""
Beautiful is better than ugly.
Explicit is better than implicit.
Simple is better than complex.
Complex is better than complicated.
Flat is better than nested.
Sparse is better than dense.
Readability counts.
Special cases aren't special enough to break the rules.
Although practicality beats purity.
Errors should never pass silently.
Unless explicitly silenced.
In the face of ambiguity, refuse the temptation to guess.
There should be one-- and preferably only one --obvious way to do it.
Although that way may not be obvious at first.
Now is better than never.
Although never is often better than *right* now.
If the implementation is hard to explain, it's a bad idea.
If the implementation is easy to explain, it may be a good idea.
"""
- **REUSABLE CODE.** Never duplicate; extract a helper.
- **DEEP REFACTOR ON TOUCH.** Every file you edit gets dead-code removal + dupl-folding + LOC ≤600 + comments-updated in the SAME commit.
- **GIT PUSH DISCIPLINE.** At the end of a completed job, `git push` on your own (no need to ask; never per commit mid-plan) and check that all CI is green on the pushed SHA. Push from WSL: `LEFTHOOK_BIN=$HOME/go/bin/lefthook git -c core.hooksPath=.git/hooks push origin master`. From Git Bash the web gates run since 2026-12-12 (`web/scripts/windows-tooling.mjs`), but the Go gates would run `*.test.exe`, and any push that rebuilds `internal/webui/dist` triggers them; from WSL without the recipe no gate runs at all. Every pre-push job has a glob, so a documentation-only push skips the hook (measured 2026-10-09). `origin` fetches from the main GitHub repository, `https://github.com/chetto1983/Aura.git` (the chetto1983 account is back since 2026-10-21), and "CI green" means its GitHub Actions runs on the pushed SHA. `origin` pushes to GitHub only. The GitLab copy (remote `gitlab`, `git@gitlab.com:Chetto1983/aura.git`, whose SSH key exists only in WSL) is updated by the pre-push hook's last job, `mirror-gitlab` (`scripts/mirror_gitlab.sh`): once the gates pass on a push to `origin`, it force-pushes the same `master` to `gitlab` with `--no-verify`, so the gates never run twice (operator, 2026-12-18). By hand, from WSL: `git push --force gitlab master:master`. On a fresh clone: `git remote add gitlab git@gitlab.com:Chetto1983/aura.git`, and `origin` keeps its GitHub URL alone.
- **DEPENDABOT PRS: CLAUDE MERGES, MEASURED (operator, 2026-11-30).** Claude merges Aura's Dependabot PRs itself, each after the evidence its kind needs:
  - **Library and Actions groups.** CI green on the PR's head is enough.
  - **Sidecar images.** CI green and the upstream release notes before the merge, then the container healthy and doing its job once on the lab VM.
  - **Security-sensitive or major changes** (the docker socket proxy, a Postgres or Garage major). The changelog and the PRs behind it are read first, and the image is pinned by digest.
  - **A pin that must move in several files.** Dependabot's PR is closed, and the files move in one commit of Claude's own: a `dependabot/*` branch is never pushed to.
  - **Red PRs.** A red PR is fixed or closed with a reason, never merged.
  - **No ignore that hides a vulnerability (operator, 2026-12-02).** Nothing Aura ships is added to Dependabot's `ignore` list if that would hide a vulnerability in it. A fork Aura builds stays tracked. When Dependabot cannot read a version, as with a commit-sha pin, the upstream gets a row in `.github/upstream-watch.tsv` and Trivy's weekly image scan covers the image.
- **MASTER-DIRECT; MERGE ON EVERY TASK CLOSE.** Work is committed directly on `master`, by pathspec when the tree holds a peer's changes; no feature branch, worktree or PR unless the user asks. If a branch or worktree was used: after implementation, required reviews, plan tracking, and the task's atomic commits are complete, merge it into `master` and run fresh post-merge verification before starting the next task. A task is not closed while it exists only in a feature branch or linked worktree. Preserve unrelated dirty files during the merge; do not push unless the phase/job push rule or the user explicitly requires it.
- **QUALITY SNAPSHOT IS MEASUREMENT-DRIVEN, NOT A DIFF GATE.** `docs/aura-quality-snapshot.md` remains the historical measurement ledger. Update a row only when its metric is actually measured, invalidated, superseded, or retired; never bump its date or prepend a metric-neutral re-attestation merely because a path glob matched. CI and pre-push do not gate on prose-ledger freshness; the executable coverage, race, mutation, integration, and E2E gates remain authoritative.
- **NO COMMENTS UNLESS WHY IS NON-OBVIOUS.** Identifier names already explain what. Comments only for hidden constraints, workarounds, or surprising behavior.
- **NO TEST BABYSITTING.** Tests follow prd.md §18: realistic fixtures, goleak, race detector, property-based where indicated, integration build tags, coverage threshold, mutation in CI. A test exercises the affected real boundary; a unit test does not replace integration or mounted-MCP acceptance.
- **NO SKIP-AS-GREEN IN CI.** Integration/smoke tests must actually run in the pipeline — a `t.Skip` that fires under `$CI` is a falsely-green job exercising nothing. (1) CI jobs export the exact env the tests read (composed DSNs `AURA_DB_URL`/`AURA_DB_MIGRATE_URL`, not just the `POSTGRES_*` primitives `config.Load` composes for the CLI). (2) A test learns that its environment is missing through `internal/testenv`: `Require` for a variable, `Executable`, `Symlink`, `Dockerd`, `EnforcingBridge`, and `Unavailable` for anything else. They skip locally and `t.Fatal` under `$CI`; a test does not read `$CI` itself. An opt-in flag (`AURA_SANDBOX_SOAK_REALHOST=1`, `AURA_OLLAMA_LIVE=1`) stays a plain skip. A sub-second "integration" runtime is a skip tell — verify execution, not just PASS.
- **COVERAGE FLOOR 85%.** No job closes below 85% measured coverage across the full tag matrix (unit + integration + smoke), the floor prd.md §18 sets for each coverage authority. A bare unit-only number under 85% is not an acceptable closing metric — report each authority's figure over its full tag matrix (never an average across authorities, see below).
- **COVERAGE EVIDENCE IS TIERED AND PACKAGE-LOCAL.** `scripts/coverage_gate.sh` defaults to `db_integration`, runs in both `ci.yml` and `skills.yml`, and collects native covdata with `-coverpkg=./internal/...` from tests in `internal` plus `cmd/aura`. The aggregate owned-source floor remains exactly 85%. `scripts/coverage_package_policy.json` additionally classifies every filtered package: packages already compliant keep an exact 85% floor; named low packages keep an exact covered/total non-regression baseline and visible 85% target; inventory or denominator drift fails closed. Three packages delegate, each to a separately release-blocking report measuring the same 85% floor on a denominator this tier can execute: `internal/sandbox/usersandbox` to the native `docker_integration` coverage report, and `internal/arcadedb` and `internal/docfields` to the live `arcadedb_integration` profile, whose `arcadedb_package_coverage` and `docfields_package_coverage` scenarios are Agent Memory hard gates re-checked by release readiness (prd.md §18, 2026-12-05). Never concatenate or average these denominators. **When you add daemon/container-gated runtime code you MUST also write daemon-free unit tests for its pure logic** — spec/tar builders, path-traversal + symlink guards, nil/disabled early-return paths, structural-capability "not supported" errors. **Verify locally BEFORE pushing with `bash scripts/coverage_docker.sh`** — it provisions and drops only the disposable `aura_cov` database and refuses a local `db_integration` run against the live `aura` database unless the explicit danger override is set.
- **DEFINITION OF DONE.** A job is complete when it is fully validated E2E, scoring >9.8 on a real scenario.
- **LIVE UI CHECKS GO THROUGH CLAUDE IN CHROME (operator, 2026-12-12).** A live check of the cockpit on the lab VM drives the operator's own signed-in Chrome with the Claude in Chrome tools, not a headless Playwright script. Playwright stays for the mocked cockpit and for the `web/e2e` suite.
- **E2E TEST CARDS.** In an E2E run it drives, the agent may approve, decline or edit the approval cards that run raises, using the card's explicit buttons (operator, 2026-11-30). Its writes are `[aura-misura]` and deleted afterwards. An empty "Rispondi" records an accept, so it is never clicked by accident. A card that belongs to the operator's real work is still theirs. The verification file names every card the agent approved.
- **BASELINE OR DROP.** A component that learns (seed bank, recall, triage, briefing, style) must beat its dumb baseline on out-of-sample data, or it is dropped. No exceptions. The rule was measured on Market_MCP (guiding principle 3) and already practised by the turn-recall gate: here it becomes mandatory for every learned piece.
- **SPIKE VERDICTS GATE SPECS.** A spec uses a `VALIDATED` finding freely, a `PARTIAL` one only with its declared constraints, and never an `INVALIDATED` one until a later spike overturns it. The vocabulary is `Skill("spike-findings-Aura")`'s; before 2026-10-09 the gate was not written down.
- **VALIDATIONS ARE A DATED LEDGER.** Every acceptance run on the lab VM leaves a file in `docs/superpowers/verification/`, named by date and scenario, saying what it measured and what it does not prove. A spec closed without its file is not closed (sacchi_agent's `docs/superpowers/validazioni/` pattern).
- **AUDIT.** Refer to `docs/audit/` for audit findings and improvements on the codebase, tests and observability.

## Tool design — deferred-tool pattern (mandatory)

Big tools (long descriptions, complex JSON schema, examples) live in **dedicated files** with a `Deferred = true` flag on the `ToolSpec`. They do NOT appear in the LLM-visible default manifest — only their name + 1-line summary. The model uses the built-in `tool_search` (a hook tool) to fetch the full spec on demand. This protects the cache (no manifest bloat per turn) and scales to N tools without context cost.

Convention:
- Tool implementation: `internal/agent/tools/<name>.go`
- Tool spec metadata constant in the file
- Big tools: `Deferred: true`
- Small tools (e.g. `text_response`, `ask_user`): `Deferred: false`

## Quality tooling & gates (industrial)

**WSL is the full primary dev environment** — it runs everything: `gcc` 15 + GNU `make` (build-essential), `CGO_ENABLED=1` so native `go test -race` works, and the Go quality toolchain in `~/go/bin` (`make tools` or `go install`): `golangci-lint` (v2.15.0, CI-pinned), `staticcheck`, `govulncheck`, `dupl`, `gotestsum`, `deadcode`, `goimports` (plus `go-mutesting`, which only CI runs). The login shell does **not** put `~/go/bin` or `~/.local/bin` on PATH — prepend both (`export PATH="$HOME/.local/bin:$HOME/go/bin:$PATH"`) or invoke by full path. The whole `make quality-full` gate (incl. db integration coverage) passes natively in WSL.

**Where to run what:**

| Task | Where | Notes |
|------|-------|-----|
| everything else (`make quality-full`, race, integration, coverage, lint, vuln) | **WSL** (primary) or **CI Linux** | WSL reaches the Windows Docker stack via `127.0.0.1`; prepend `~/.local/bin:~/go/bin` to PATH and export the composed DSNs (see integration env below) |
| everything under `web/` (vitest, lint, typecheck, format, knip, `npm run build`) | **Windows host**, from `D:\Aura\web` (capital `D`) | WSL reads `/mnt/d` slowly: the pre-push `web` gate takes 33 s on Windows and 103 s in WSL, knip 3 s and 35 s (2026-12-12). After an `npm ci` in WSL, `npm run windows:tooling` adds the Windows binaries and commands. Run vitest on the touched spec files only |
| a plan's code: edit, test, commit, build and `scripts/lab_vm_deploy.sh` | **a clone on WSL's own disk** (`~/aura-<name>`, `git clone /mnt/d/Aura`), one per task at work | `git status` takes 0.08 s there and 40 s over `/mnt/d` (2026-12-31); the clone's own hooks run with a plain `git commit`, and its web checks are as fast as on Windows (10 s and 11 s for the chat's tests). A finished commit lands on `D:/Aura` master by `git fetch` of the clone and `git cherry-pick <sha>`, never `FETCH_HEAD`, which the editor's own fetch can overwrite. The push still goes from `/mnt/d/Aura`. The lab VM is no build machine: it shares this PC's cores |
| Go, or anything freshly compiled, on the **Windows host** | never | do not run `aura.exe`, `*.test.exe` or any binary built there: the antivirus locks it. Use WSL or the container |
| mutation (`go-mutesting`, Stryker, `make critical-mutation`) | **CI only** | automated mutation never runs locally: it writes mutants in place in a tree peer sessions build from. The RED run of TDD shows a test can fail; one revert by hand to watch a new test fail is allowed. Never write "prove it fails without the fix" into an agent brief. `PASS`=killed, `FAIL`=survived, score=killed/total |
| integration env | any, **stack up** | derive `AURA_DB_URL`/`AURA_DB_MIGRATE_URL` from `POSTGRES_PASSWORD`; `.env` carries the ArcadeDB/embed vars |

> WSL apt installs (build-essential, pipx) were done as root via `wsl -u root` (passwordless from the Windows host — interactive `sudo` is not available).

**Gates (enforced in CI, runnable locally):**
- `make quality` — no containers: the prerequisites of the `quality:` target in the `Makefile` (deadcode, vet, file-size, the capability/model contract checks, lint(+dupl), test-race, vuln), then `go build $(GO_PACKAGES)` as the recipe body. There is no standalone `build:` target — `build` is a recipe line there and a separate lefthook pre-push command. The `Makefile` is the source of truth, not this list.
- `make quality-full` — `quality` + coverage gate (needs the stack up via `make db-migrate memory-up`).
- `make coverage` → `scripts/coverage_gate.sh`: the contract is §COVERAGE EVIDENCE above; the denominator's exclusions live in the script, the current measurement in `docs/aura-quality-snapshot.md` and the gate's JSON artifact, never in this file.
- Mutation ≥70% killed per critical boundary (`make critical-mutation`, no averaging), measured by CI; the CI run is the evidence and the verification file in `docs/superpowers/verification/` cites it.

**No-skip-as-green** still governs: the coverage gate runs the tagged tiers, which `t.Fatal` under `$CI` when their env is unset — a skipped tier fails the gate, never passes it. Deep validation executes every tier live, never compile-checks — bring the stack up and run the real integration + smoke tiers (mutation is CI's), do not trust a compile-check.

## Commit discipline

- **One atomic commit per plan task** (see §Superpowers). Commit message: imperative subject + body explaining *why*.
- **No AI attribution (operator, 2026-12-07).** No `Co-Authored-By:` naming an AI assistant (Claude, Codex, Copilot or any other), no "Generated with/by …" footer, no `Claude-Session:` trailer, in commits or PR bodies. `.claude/settings.json` sets `attribution` to empty strings. The whole history was rewritten the same day to drop them: commit hashes before `22ee90525` differ from those cited in older chats, sessions and CI runs, and the hashes cited in tracked files were remapped to the new ones.
- **From WSL, commit with `LEFTHOOK_BIN=$HOME/go/bin/lefthook git -c core.hooksPath=.git/hooks commit …`.** `.git/config` sets `core.hooksPath` to the Windows path `D:\Aura\.git\hooks`, which WSL cannot open, so a plain commit there runs no pre-commit hook and nothing warns. Without `LEFTHOOK_BIN`, the hook script picks `lefthook.exe` through WSL interop: on a markdown commit every job skipped, and on a Go/Python commit the Windows ruff refused the pinned version (both measured 2026-11-30). The push recipe carries both overrides.
- **A commit with no Go and no Python goes from Git Bash on Windows (operator, 2026-12-30).** Documents and web files: hooks on, 1.6 s. The same commit from WSL ran for minutes, because WSL reads the whole tree over `/mnt/d`, and it has no gate to add. After a commit run in the background, read `git log -1`: exit 0 is not the commit.
- The PRD commit precedes the code commit when the work revealed an architectural gap (§PRD-first principle).

## Persistence

- **Postgres** primary, schema `aura.*`. The migration count/floor is read from the directory, never from a figure hard-coded in this document.
  - **Migration numbering — imperative rule.** The number is assigned **at landing**: **before creating a migration run `ls internal/db/migrations/ | tail -1` and use the next one. The number is never deduced and never copied from a plan, a spec or this file** — documents age, the directory does not (prd.md §18).
- **ArcadeDB** (`compose.yaml`): long-term memory, **one database per identity**, created at provisioning with a per-tenant derived credential (HMAC over `AURA_ARCADEDB_TENANT_SECRET`) — the server enforces isolation, not a WHERE clause someone can forget. Bitemporal facts (`valid_from`/`valid_to` + supersede), native vector index and full-text in the same engine. The LLM interface is `cmd/arcadedb-mcp`. Requires ≥ 26.12.1: below 26.4.2 a database created at runtime stays without authorization (CVE-2026-44221), below 26.10.1 a `vector.neighbors` filter that matches nothing counts as no filter (#8959), and before 26.12.1 a database user can take the server's root (prd.md §10, 2026-12-11). `TenantClients.For` checks it once per resolver with `VerifySecureVersion`, before handing out the first tenant client.
- **Filesystem** for artifacts: `$AURA_RUN_DIR/` (sidecar tool results + spillover content) + `$AURA_SKILLS_DIR/` (shared skills) + `$AURA_SKILLS_IDENTITY_DIR/<id>/` (each identity's skills). `~/.aura/agents/<id>/` (Agent.md), `~/.aura/mcp/<id>/` and `~/.aura/pyscripts/<id>/` are retired (`cmd/aura/serve_provisioning.go`): the MCP registry is a Postgres table and the pyscripts had no readers.
- **Backup**: Postgres `pg_dump` (prd.md §17, Deployment, backup and recovery).

## Env vars

All env vars use the `AURA_<DOMAIN>_<UNIT>` convention (e.g. `AURA_SWARM_MAX_DEPTH`). Exceptions: env for third-party libraries/sidecars (`TELEGRAM_BOT_TOKEN`, `OPENROUTER_API_KEY`, `MULTIMODAL_*`, `LLAMA_*`, `LMCACHE_*`) keep their canonical upstream naming.

Operator catalog: `.env.example` (the commented entries are documentation; the final section lists the knobs `compose.yaml` does not forward). The PRD no longer has an env index: measured 2026-10-26 (`git grep -ohw`), it names 35 `AURA_*` names against 297 in non-test Go.
