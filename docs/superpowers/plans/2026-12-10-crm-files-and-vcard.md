# The CRM's files and a contact's vCard. Implementation plan (plan 7 of the CRM)

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:executing-plans to implement this
> plan task by task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** a file in a CRM note or task opens from the cockpit, a person attaches one from the
cockpit, and a contact downloads as a vCard.

**Architecture:** the daemon rewrites Relaticle's signed `/media` links in the CRM answers it
serves, and forwards them through `GET /api/crm/media/{uuid}`. It uploads through Relaticle's
`create-upload-url` and `upload-file`, added to the caller's workspace verbs. The vCard is built in
the browser. No table, env var, migration or new MCP tool.

**Tech Stack:** Go 1.27; Relaticle 3.14.1 with its files on Garage; React 19 and the cockpit's
CRM surface; `vcard-creator` 1.1.0.

**Spec:** [docs/superpowers/specs/2026-12-10-crm-files-and-vcard-design.md](../specs/2026-12-10-crm-files-and-vcard-design.md).

**Prerequisite:** plan 6 ([2026-12-06-crm-sort-and-act.md](2026-12-06-crm-sort-and-act.md)) and the
measurement in prd.md §13, 2026-12-10.

## Global Constraints

- Every task ends in something the running Aura does, checked live on the local stack and then on
  the lab VM by the operator.
- Relaticle's address never reaches the browser.
- The browser never names a tool: what the caller's table does not hold is not reachable.
- Test data is `[aura-misura]` and deleted afterwards, its files included.

## Review Focus

- The rewrite touches only links signed for the exact CRM base, and keeps the JSON byte for byte
  elsewhere.
- The media route forwards nothing but `expires` and `signature`, and never follows a redirect
  off the CRM base.
- The upload reads at most 10 MiB, and a refusal from Relaticle reaches the person in their words.

## Decisions taken while writing this plan

1. Task 1 fixes a defect that exists today (prd.md §13, 2026-12-10): it ships even if the operator
   later drops tasks 2 and 3.
2. The rewritten link is relative. The cockpit makes it whole, because the editor takes only
   absolute links and the daemon cannot know the origin the browser used.

## File structure

- Task 1: a new `internal/agui/crm_media_api.go` (the rewrite and the route), `crm_api.go`
  (`answerCRM` rewrites), `cmd/aura/serve_agui.go` (the base); `web/src/crm/crmMedia.ts`,
  `CRMRichText.tsx`, the form's rich text.
- Task 2: `internal/mcp/crm_records.go`, `internal/agent/mcptools/crm_caller.go` (two workspace
  verbs), `internal/agui/crm_media_api.go` (`POST /api/crm/files`); `web/src/crm/` (the button).
- Task 3: `web/package.json`, `web/src/crm/crmVCard.ts`, the person's panel.

## Task 1: A file in a note opens from the cockpit

- [x] Daemon: the rewrite in `answerCRM`, and `GET /api/crm/media/{uuid}` with its checks; tests
  against an httptest CRM (the link rewritten with either separator, another host left alone, the
  key order kept, a forwarded request carrying only the two parameters, the headers copied, 403
  answered as expired, a bad uuid or signature refused before any call).
- [x] Cockpit: absolute links before the editor; an image as a link in the read view; tests.
- [x] Live: a note written over MCP with a PDF and an image; in the cockpit the PDF downloads and
  the image opens through `/api/crm/media`; no request leaves for Relaticle's address; a note with
  only a PDF link edits and saves, and its stored body keeps the stable link. Verification file.

## Task 2: Attach a file from the cockpit

- [x] Measure `create-upload-url`'s answer and the PUT it expects.
- [x] Daemon: the two verbs and `POST /api/crm/files`; tests.
- [x] Cockpit: "Allega un file" in a note's body and a task's description; tests.
- [x] Live: a PDF attached to a new note on Giulia, saved, reopened and downloaded; a refused type
  says why.

## Task 3: A contact's vCard

- [x] Measure `vcard-creator`'s output for a contact with accents, two emails and two phones.
- [x] Cockpit: "Scarica vCard" on a person's panel; tests.
- [x] Live: the file downloaded for Giulia Rossetti, read back field by field.
