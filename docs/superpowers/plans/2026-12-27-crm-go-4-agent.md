# The CRM in Go, Part 4: The Agent. Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Aura uses the Go service at least as well as Relaticle: the same requests asked to both, with the wrong answers, the duplicates and the calls counted.

**Architecture:** twenty requests in Italian, written before anything is tuned, run through the cockpit's own chat route on the lab VM with the real model, first on Relaticle and then on Go. After each one a check reads the CRM's tables, not Aura's words. The descriptions, the skill and the refusals change only where a run went wrong.

**Tech Stack:** as in part 3; the runner is Python, beside `scripts/capability_eval.py`.

**Spec:** `docs/superpowers/specs/2026-12-27-crm-go-design.md`, sections 4, 6 and 8. **Requirements:** `docs/superpowers/specs/2026-11-23-assistente-lavoro-requisiti.md`, sections 14 and 18.

## Global Constraints

- The spec's "Rules for every part" hold.
- **The requests are fixed before the first run.** Relaticle runs first. Neither set is changed after seeing a result; a request that turns out to be ambiguous is reported, not rewritten.
- **The skill must stay true on both servers** until the cutover: installations still run Relaticle. What is true of the Go service alone waits for part 5, in the list this plan leaves there.
- **Records are marked `[aura-misura]`** and the CRM goes back to its state between one run and the next: a dump of `aura_crm` taken before, restored after, on the lab VM only, with nobody else on it.
- **No per-CRM rule in Aura.** What a tool needs to say, its description or its refusal says.
- **Spending:** one run of the twenty is about 2 dollars, measured on the three questions of 2026-12-27 (0.27). Two runs for each server, and at most two more after changes.
- **Models:** `sonnet` for the runner and the reviews, `opus` for the changes to descriptions and skill and for the final review.

## Review Focus

1. **A run that measures the runner:** the check passes when Aura said "fatto" and wrote nothing. Every check reads the tables. Task 1.
2. **A person with a namesake:** Aura asks which one, on both servers. Task 1.
3. **A refusal the model cannot use:** it repeats the same call. Counted as calls refused, and as calls repeated unchanged. Task 1.
4. **A gain on one request that costs another:** after a change all twenty run again. Task 2.
5. **A tool called without a card that should have one, or the reverse.** Task 2.

## Decisions taken while writing this plan

- **Twenty requests, not a hundred.** They say whether the service is fit for use, not which of two close variants is better. A difference of one or two requests between the servers is reported as no difference.
- **Two of the twenty ask what the spec left out**, a condition on a related record ("le persone delle aziende del settore Meccanica"). If Aura gets there with two calls, it stays out; if it fails or gives a wrong list, the condition is built in Task 2.
- **The model is the lab's own**, the one a customer's installation uses.

## File structure

- **New:** `scripts/crm_agent_eval.py`, `scripts/crm_agent_eval_test.py`, `scripts/eval/crm/requests.json`.
- **Changed:** `internal/crm/crmserver/tools_*.go` (descriptions, refusals), `internal/skills/embed/crm-aura/SKILL.md`, `internal/agent/mcptools` tests.

---

### Task 1: Twenty requests, and Relaticle's number

**Produces:** `requests.json`: `[{"id","text","follow_up","setup","check":{"sql","expect"},"cards"}]`; the runner's report: for each request passed or not, calls, calls refused, calls repeated unchanged, cards, duplicates, seconds, cost.

- [ ] **Step 1: write the requests.** Reads: the deals still for a month; the people of a company named with an accent; my open tasks; the value of the pipeline by stage; what changed today on a company; who to ask about a topic, from the notes; the two left-out conditions. Writes: a new person of an existing company; the same person again with the email in capitals; a new company by its web address, then the same with `www`; a person who has a namesake; a deal opened and moved two stages on; "chiusa vinta"; a follow-up for me on Friday; a task for a colleague; a note linked to a company and its deal; a field corrected by hand between two messages; a customer code with zeros in front; a person deleted, with its card; an import of three contacts written in the chat, twice.
- [ ] **Step 2: failing tests of the runner**, with recorded answers: a request that says it was done with no row written fails; duplicates are counted by email, domain and name; a card not answered is reported.
- [ ] **Step 3: implement** the runner over the cockpit's chat route, with its session read from the environment and never written. Commit.
- [ ] **Step 4: run** all twenty, twice, on Relaticle in the lab, then twice on Go. The table goes in `docs/superpowers/verification/2026-12-27-crm-go-4-agent.md` with every request that failed and why.

### Task 2: What went wrong, put right

- [ ] **Step 1: failing test** `TestCrmNeedsNoTable`: Aura's classifier on the whole list of tools of the Go service, uploads included, without the CRM's table, gives read, write or delete as the table does. Part 2 has the writes; this has them all.
- [ ] **Step 2: one change for each cause found**, in the description, the refusal or the skill, in that order of preference. The manifest of the CRM's tools must not grow: its size in tokens before and after goes in the verification file.
- [ ] **Step 3: run** the twenty again on Go. Nothing that passed fails.
- [ ] **Step 4: the skill on both.** It loses what neither server needs (the case of an email is explained once), and is run once on Relaticle.
- [ ] **Step 5: the list for part 5:** what the skill and the prompt may say only after the cutover, written in that plan.

### Task 3: By voice, and the close

- [ ] **Step 1:** on the operator's phone, five of the twenty spoken in Italian: names of people and companies as the transcription writes them. What the transcription gets wrong is reported apart from what the CRM gets wrong.
- [ ] **Step 2: close** as the spec's "Rules for every part" say: coverage, PRD §13, the final review by `opus`, push, CI, the roadmap.
