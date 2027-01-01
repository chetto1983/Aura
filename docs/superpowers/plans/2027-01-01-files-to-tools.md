# Files to Tools. Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Aura attaches a real file to a mail, and to any tool that takes one, by naming it; the card shows the file, and what was approved is what leaves.

**Architecture:** The MCP bridge (`internal/agent/mcptools`) shows the model a path wherever a server's schema says `contentEncoding: "base64"`, and puts the bytes in when the call runs. A parked call keeps the files' digest in the binding its record already has, and the card carries their name, size and kind. Nothing is stored that holds bytes, and there is no migration.

**Tech Stack:** Go 1.27, go-sdk, React 19, the Gofer fork (Go, go-sdk 1.8).

**Spec:** `docs/superpowers/specs/2027-01-01-files-to-tools-design.md`, approved by the operator on 2027-01-01.

## Global Constraints

- **The marker decides, for every server.** No server's name, tool or argument name appears in Aura's code.
- **Bytes never reach** the model, the transcript, the approval's record, the idempotency ledger or a log. They keep the path, the size and the SHA-256.
- **Limits:** `mcp.MaxFileBytes` (25 MB) for one file, `mcp.MaxCallFileBytes` (50 MB) for a call.
- **Only the caller's own box,** read through `SandboxRouter`, as `read_file` does.
- **A server with no marker behaves exactly as today.**
- **Words:** what a person reads is Italian and English, with no path, id or argument name.
- **Models:** `opus` for Tasks 1 and 2 and the final review, `sonnet` for Task 3 and the task reviews.
- **Tests:** only the task's own by name, Go in a clone on the WSL disk, web on the touched files. Each task closes with its E2E on the lab VM in the operator's Chrome. Mails are `[aura-misura]`, between the operator's own addresses, deleted after.

## Review Focus

1. **The file changes between the card and the run,** or disappears: nothing is sent, and the model is told why. Task 2.
2. **Two sends of one path in one turn, the file changed in between:** the second is not answered with the first's stored result. Task 1 measures what the ledger does today before changing anything.
3. **A file that came with a mail** (`/workspace/mcp-files/…`), sent on in a call that waits for the person: it is still there when they accept an hour later. Task 2.
4. **The model writes bytes anyway,** from habit or from a data URL: refused before any card, with what to do. Task 1.
5. **A link in the box that points outside `/workspace`,** a directory, an empty file, a name with quotes, spaces or a line break. Task 1.

## Read in the code before writing it (2027-01-01)

- Gofer takes `attachments[].content_base64` in `send_message`, `save_draft`, `reply_to_message` and `forward_message`, with no marker. So mail has the fault seen on WhatsApp: the marker must work inside the items of a list, not only at the top.
- `tools.CallReview.Binding` is "state the tool re-checks at execution"; the record stores it (4,096 characters) and `ApprovedCallFor(ctx)` gives it back. `shell_exec` uses it for its folder.
- `approvaltext.Presentation.Params` is a map of bounded strings in the pause's context, refused when a name is unknown (`Valid`).
- The cockpit has no route that serves a file of the box; `read_file` reads up to 25 MB with one `head -c`.

## Decisions taken while writing this plan

1. **A hook of its own, `tools.FileBinder`,** and not `GatewayCardReviewer`: that one replaces the card, and a mail keeps the gateway's card, its "Modifica" and its answers.
2. **The binding is one SHA-256** over each file's place, path and SHA-256. An accepted call that names files and has no binding is refused: it can only come from a fault.
3. **A standing "always" has no card,** so the file is read once, when the call runs.
4. **The card does not show the path** of a file it draws. Any other value stays as it is.
5. **The picture has a route of its own,** owner only, that reads the box again and serves it only if the SHA-256 is the card's. No copy of the file is kept for the card.
6. **Gofer's marker goes into the fork and upstream** the same day, as the operator's rule wants.

## File structure

| File | Responsibility |
|---|---|
| `internal/agent/mcptools/bridge_file_args.go` (new) | Find the marked places in a schema, show them as paths, fill them in |
| `internal/agent/mcptools/bridge.go`, `bridge_call.go`, `bridge_files.go` | Call the above; `FileSink` gains its reading half |
| `internal/agent/tools/mcp_files_read.go` (new) | Read one file of the caller's box as an `mcp.FilePart` |
| `internal/agent/tools/call_review.go`, `internal/agent/llm_agent_approval.go` | `FileBinder`, asked when a call is parked |
| `internal/approvaltext/files.go` (new) | The card's `files` param: written, read, in words for Telegram |
| `internal/agui/approval_files_api.go` (new) | The picture's route |
| `web/src/approvals/ApprovalFiles.tsx` (new), `ApprovalValues.tsx` | The files on the card |
| Gofer: `internal/handler/mcp_tools_mail_write.go` and its schema | The marker |

---

### Task 1: A path in place of the bytes

**Interfaces, produces:**

```go
// mcptools
func fileSchema(raw json.RawMessage) (json.RawMessage, bool) // marked text properties shown as paths; false: none
type callFile struct { Place, Path string; Part mcp.FilePart }
func (b *bridgedTool) callFiles(ctx context.Context, args map[string]any) ([]callFile, error)
func fillFiles(args map[string]any, files []callFile) // base64 in place of each path
// FileSink gains
ReadFile(ctx context.Context, path string) (mcp.FilePart, error)
```

`fileSchema` walks `properties` and `items`, 16 levels deep as `capDescriptions` does. A marked property keeps its name and `type`; its description becomes "Path of a file in /workspace; Aura sends its content."; `contentEncoding`, `minLength`, `maxLength` and `pattern` go. The server's original schema is what `callFiles` walks beside the arguments.

- [ ] **Step 1: Failing tests, Go.** `TestFileSchemaShowsAPath`: at the top, inside list items, inside an optional list (`type: ["null","array"]`); an unmarked schema comes back byte for byte. `TestCallSendsTheFilesBytes`: a real in-process MCP server receives the base64 of a 3 MB file and its SHA-256 is right; two attachments keep their order. `TestCallRefusesWhatIsNoFile`, one line each: a base64 text, a `data:` URL, a relative path, a path outside `/workspace`, a link that leaves it, a directory, a missing file, 25 MB and one byte, three files over 50 MB together. Each refusal says what to do, and the server is not called. `TestNoBytesInTheLedger`: the operation's stored arguments and the logged line hold the path.
- [ ] **Step 2: Run.** `bash ~/aura-go-test.sh 'TestFileSchema|TestCallSendsTheFiles|TestCallRefusesWhatIsNoFile|TestNoBytes' ./internal/agent/mcptools/`. Expected: FAIL.
- [ ] **Step 3: Measure Review Focus 2** in the report: two identical calls in one turn with the file changed in between, what the second answers today for a send. Only if it is the first's result, the operation's key takes the files' digest.
- [ ] **Step 4: Implement, run, commit** "Give a tool a file by its path".
- [ ] **Step 5: Gofer.** Check the fork against upstream first. Mark `content_base64` in the four tools, with a test that reads `tools/list`; a new fork release; pin it in `compose.yaml`; regenerate Aura's `deferred_manifest.json`.
- [ ] **Step 6: Live, lab VM.** "Mandami per mail questa foto" with a photo of 3 MB loaded in the chat, then a PDF she made: both arrive whole, their SHA-256 compared. The card still shows a path: that is Task 2.

### Task 2: The card shows the file, and only that file leaves

**Interfaces, consumes:** `callFiles`. **Produces:**

```go
// tools
type FileBinder interface { BindFiles(ctx context.Context, raw json.RawMessage) (CallFiles, error) }
type CallFiles struct { Files []approvaltext.CardFile; Binding string } // zero: the call names no file
// approvaltext
type CardFile struct { Arg, Name, MIME, SHA256 string; Size int64 }
```

The `files` param is the JSON list, at most 8 KB and 20 files; a call with more is refused. Route: `GET /api/approvals/{token}/files/{n}`, for `image/png`, `image/jpeg`, `image/webp` and `image/gif`, `no-store` and `nosniff`; anything else is 404, a changed file 409.

- [ ] **Step 1: Failing tests, Go.** Parking a call with two files stores the binding and the `files` param, and its `args` hold neither path nor bytes. Accepted and unchanged: runs. One byte changed, the file removed, the binding empty: refused with "the file changed after it was approved; nothing was sent", and the record ends `not_run`. Correcting the mail's text on the card leaves the files as they were. An "always" grant sends with no card. A file under `/workspace/mcp-files` is there when the accept comes after the turn ended. The route: owner 200, another person 404, decided 404, changed 409, a PDF 404. Telegram's card says "prova.png, 3,1 MB".
- [ ] **Step 2: Failing tests, web.** The card draws the picture with its name and size, a PDF as its name, kind and size, two files one under the other; a picture that does not load leaves name and size; the answer buttons stay on a phone's screen with a tall picture.
- [ ] **Step 3: Run.** Expected: FAIL. **Step 4: Implement, run, commit** "Show the file on its card and send only that one". Run the whole `internal/agui` package once: a new route is there.
- [ ] **Step 5: Live, lab VM,** in the operator's Chrome and on their phone: the photo on the card, sent and received; the same with the file changed from the box while the card waits; an attachment of a received mail sent on; the card on Telegram.

### Task 3: Upstream, documents, closing

- [ ] **Step 1: GOWA.** On a branch from `upstream/main`: `"contentEncoding": "base64"` on `content_base64` in `src/ui/mcp/schemas.go` and a test in `schemas_test.go` that the keyword is there and that a data URL is still accepted. Run `go test ./ui/mcp/...`, `go vet ./...` and the build. The operator reads the diff, runs the tests with one command and says yes before the PR is opened: their rules ask for it.
- [ ] **Step 2: Gofer.** The same change as a PR, from `upstream/master`, without the fork's names.
- [ ] **Step 3: Documents.** The run in `docs/superpowers/verification/`, with every card approved; the PRD's paragraph on tool calls and on the card, with what is not proven; the roadmap.
- [ ] **Step 4: Final review** of the whole change, fixes in one round, push, all CI green on the pushed SHA.
