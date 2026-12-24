# The card says which mail, and from which address — Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** a person who approves something about their mail reads what it touches and where it leaves from, is not asked for what can be undone, and can stop what they just approved.

**Architecture:** the model names the object in the call and Gofer refuses the call when the name is not the real one, as it does today for a reply's recipients. Aura's card prints a list one item to a line, for every server. Stop learns the id of the run that goes on from an approval, and a new route stops a conversation whose run has no id yet.

**Tech Stack:** Go 1.27 (Aura and the Gofer fork, go-sdk MCP), React 19 with the React Compiler, vitest 5, Playwright, Postgres, Docker Compose.

**Spec:** `docs/superpowers/specs/2026-12-24-card-names-what-it-touches-design.md`

## Global Constraints

- **Needs the Gofer fork aligned with upstream** and that alignment checked on the lab VM. Line numbers in the spec are those of `8ba0bb75`: find the code by name.
- **No code in Aura that knows the mail server** (operator, 2026-12-14). `tools/mail_follow.go` is a prompt, and only its words change.
- **A card shows every argument's value** (operator, 2026-12-16): the ids stay on it.
- **How a value is compared.** Subjects and names: trimmed, runs of white space joined, letter case kept. Addresses: letter case ignored. No subject: `(no subject)`, whatever the store holds.
- **A refusal is whole:** nothing changes, and the answer holds the real values, in the order of the ids.
- **At most 20 messages** in one `delete_messages_for_good`.
- **Fork work** is in `D:/tmp/gofer-mcp`, branch `aura`. Tests run on a copy on WSL's own disk, storage tests without `-race`. Every tool stays in `mcpPinnedAnnotations`, in the scopes table and in `docs/mcp.md`; every new interface string has its Italian.
- **Images:** the fork's own CI builds a tag; the pin moves in `compose.yaml` in one commit and the payload manifest in the next. The aura.10 → next pin waits until the settings redesign's part 1 is green on master.
- **Tests, commits, E2E:** CLAUDE.md. Only the touched tests by name; Go in WSL, web on Windows; each task closes with its own run on the lab VM, driven through the agent in the operator's Chrome.
- **Live runs:** mail goes only to the operator's own addresses, marked `[aura-misura]`, and only marked mail is deleted. The verification file names every card the agent decided.
- **Models:** `opus` for the implementer and the review of Tasks 1, 2 and 4 and for the final review; `sonnet` for Task 3.

## Review Focus

1. **Mail that reached Trash between the tool's check and the delete:** it stays there. Task 1.
2. **A local account with no address, and a mailbox with no Trash:** its folders can still be named, and its mail is refused as a whole, not half moved. Tasks 1 and 3.
3. **A subject with a comma, a line break or right-to-left characters:** each stays one item on the card, and none can read as another argument. Task 1.
4. **A reply to mail sent to a catch-all address:** naming the address Gofer would use sends exactly as before, with the same display name and identity. Task 2.
5. **Stop between two answers of one group:** the cards nobody answered stay open and can still be decided. Task 4.

## Decisions taken while writing this plan

- **The mode that only moves is in the bulk delete, not in the tool.** The tool's check and the delete look the messages up separately, so only the second one can promise anything.
- **20 messages a call, not 50:** 20 subjects and ids fit one Telegram message, whose card would cut them otherwise. More mail takes more cards; a whole folder has `empty_folder`.
- **One item to a line is decided by the values,** not by the argument's name: more than one item, and any with a comma or a space. Two plain addresses still read on one line.
- **Stop leaves unanswered cards open.** It is pressed to stop what runs. "Annulla esecuzione" ends the rest.
- **A call dropped by a run that Stop cancelled reads "not run",** not "cancelled": the run's own end writes it, and both say that nothing left.
- **A consent for a scheduled run does not bind the sender,** as today. Binding it is a decision of its own.
- **The three Gofer tasks make three images.** Each is checked alone on the VM, by the operator's rule.

## File structure

- Gofer, new: `internal/handler/mcp_named.go` (the comparisons and their refusals), `mcp_tools_mail_delete.go` (the two delete tools, moved out of `mcp_tools_mail_write.go`), tests next to them.
- Gofer, changed: `handler.go` (`messageBulkRequest`, `handleDeleteMessages`), `mcp_tools_mail_write.go`, `mcp_tools_manage.go`, `mcp_tools_accounts.go`, `mcp_tool_scopes.go`, `mcp_tool_annotations_test.go`, `docs/mcp.md`.
- Aura, new: `internal/runner/stop_approved.go`, `internal/agui/conversation_stop_api.go`, tests next to them.
- Aura, changed: `internal/gateway/approve_args.go`, `internal/agent/tools/mail_follow.go`, `testdata/deferred_manifest.json`, `internal/agui/approval_continue.go`, `idempotency_http.go`, `server_routes.go`, `web/src/chat/ExternalStoreChat.tsx` (599 lines: what Stop does moves to `ExternalStoreChat_stop.ts`), `ExternalStoreChat_streams.ts`, `sseResume.ts`, `compose.yaml`.

---

### Task 1: Trash asks nothing, a permanent deletion shows its subjects

**Interfaces — Produces:**
- `mcpSameName(given, real string) bool`, `mcpSameAddress(given, real string) bool`, `mcpShownSubject(stored string) string`.
- `messageBulkRequest.TrashOnly bool` (`json:"trash_only,omitempty"`).
- Tools: `delete_messages {message_ids, thread}` annotated as `move_messages`; `delete_messages_for_good {message_ids, subjects}`, destructive, both required.

- [ ] **Step 1: Gofer, failing tests.** `TrashOnly`: every target is resolved and judged before the first one moves; one already in Trash or without a Trash refuses all, and nothing moved; no branch of it deletes, also when the message reaches Trash after the tool's check. `delete_messages`: annotations, `permanent` and `confirm` refused as unknown arguments, the refusal names `delete_messages_for_good`. `delete_messages_for_good`: right subjects delete; spacing ignored; a changed letter case, two swapped, one missing, one too many, a blank id, a repeated id and 21 messages each refuse with nothing deleted; `(no subject)` for an empty stored subject; the real subjects in the refusal; a managed user cannot name another person's message.
- [ ] **Step 2: Run** them. Expected: FAIL.
- [ ] **Step 3: Implement** in Gofer; run them and the `MCP` handler tests with `-race`. Expected: PASS. Commit "Keep moving mail to Trash apart from deleting it for good".
- [ ] **Step 4: Aura, failing tests** in `approve_args_test.go`: `["a","b"]` stays `a, b`; `["Offerta, rivista","Ciao"]` is two lines; one item stays as it is; an item with a line break cannot open an argument; `argPairs` and Telegram's reader give the same value back; a secret array stays masked.
- [ ] **Step 5: Implement** in `joinedStrings`; run the gateway, approvaltext and approvals tests. Expected: PASS. Commit "Print a list on a card one item to a line".
- [ ] **Step 6: Image and pin,** with the tool's manifest fixture. Commits: the pin, then the payload manifest.
- [ ] **Step 7: Live.** Three marked mails, one with a comma in its subject. "Cestina…": no card, the mail is in Trash. "Cancella per sempre queste due": one card, two subjects on two lines, on the desktop and on Telegram; declined once, then approved; both gone, the third still there. Count the second cards.

### Task 2: Every mail shows the address it leaves from

**Interfaces — Consumes:** `mcpSameName`, `mcpSameAddress`, `mcpShownSubject`.
**Produces:** `send_message {from, through?, …}`, `reply_to_message {from, …}`, `forward_message {from, original_subject, …}`; `from` and `original_subject` required; no `account_id` on the three. `save_draft` keeps its input, so `mcpComposeIn` is split.

- [ ] **Step 1: Failing tests.** A send with no `from`, or with an address of nobody, refuses and lists the addresses that can send; an account's address and an identity's both send, in any letter case; `through` sends as an address of nobody, and refuses an unknown or a doubled account; a turned-off identity refuses. Reply: the default address named gives the same message as before, From name and identity included, also for a catch-all and a shared mailbox; a wrong one refuses and says the default. Forward: a wrong `original_subject` refuses. A limited token keeps its limits. `save_draft` unchanged. `message_fields` and `recipient_fields` unchanged.
- [ ] **Step 2: Run** them. Expected: FAIL.
- [ ] **Step 3: Implement;** the descriptions say that `list_accounts` holds the addresses. Run the `MCP`, `Draft` and `Recipient` tests with `-race`. Expected: PASS. Commit "Have a sent message name the address it leaves from".
- [ ] **Step 4: Aura.** `mail_follow.go` asks for `from` beside the recipients; its test's list of required words grows with it. Commit with the pin; then the payload manifest.
- [ ] **Step 5: Live.** From two accounts, one marked mail each: the card shows the address, and the mail that arrives comes from it. A reply and a forward: the address, and the forwarded subject. A scheduled mail task created before the new image still sends, and its result names the address.

### Task 3: The other deletions say what they delete

**Interfaces — Consumes:** the comparisons of Task 1. **Produces:** required `folder` and `account` on `delete_folder`, `empty_folder`, `mark_folder_read`; `subject` on `discard_draft`; `name` on `delete_tag` and `delete_signature`; `email` on `delete_identity`; `account` on `remove_account`.

- [ ] **Step 1: Failing tests,** one table over the eight tools: the right name works; a wrong or missing one refuses, changes nothing and gives the real one; an account without an address is named by its name; a draft without a subject is `(no subject)`; a draft of another person is not found and its subject is not told.
- [ ] **Step 2: Run** it. Expected: FAIL.
- [ ] **Step 3: Implement;** `discard_draft` reads the draft it names. Run the `MCP` tests with `-race`. Expected: PASS. Commit "Have a deletion name what it deletes".
- [ ] **Step 4: Image, pin, payload manifest.**
- [ ] **Step 5: Live.** A marked folder, tag and draft made for the run: each card shows its name, and each goes. Emptying a folder and removing an account: the card read, then declined.

### Task 4: Stop holds what was just approved

**Interfaces — Produces:**
- `func (r *Runner) StopApproved(ctx context.Context, convID string) error`: with the thread lock held, closes as cancelled the approved calls that have not begun.
- `POST /api/conversations/{id}/stop` → 202, in the mutation inventory as `conversation_stop`.
- `stopConversation(threadId: string): Promise<void>` in `sseResume.ts`.

- [ ] **Step 1: Runner, failing tests** (`db_integration`): an accepted record becomes cancelled with its answer; a running, a pending and a settled one stay as they are; twice is harmless; another identity's conversation is untouched.
- [ ] **Step 2: Server, failing tests.** While the server waits its 12 seconds: Stop ends the wait and nothing runs. With a run going: it is cancelled, the lock is waited for, for at most 5 seconds, and what it left approved is closed. The lock not freed in time: 409 and the page may ask again. A bare `/agent/run` that arrives after Stop gets 204, also when the server knew of no answer. A new message after Stop runs as usual. A stranger's conversation is 404. With no detached runs it still closes the calls.
- [ ] **Step 3: Run** both. Expected: FAIL.
- [ ] **Step 4: Implement,** then the same with `-race`. Expected: PASS. Commit "Stop a conversation that goes on from an approval".
- [ ] **Step 5: Cockpit, failing tests.** The run that goes on from an answer gives its id, and Stop cancels it by that; before the id, Stop calls the conversation's route once; a refused stop is logged and the thread is read again; Stop on another thread touches this one's run not at all.
- [ ] **Step 6: Implement;** run the chat session and approvals suites, typecheck, lint, knip. Expected: PASS. Rebuild the dist. Commit "Let Stop reach a run that starts from an approval".
- [ ] **Step 7: Live.** "Invia" and Stop at once: a minute later nothing has arrived, and the card says so. "Invia", then Stop while Aura writes: the writing stops, and the mail's line says that it left. Two cards, one approved, Stop: the other can still be decided. The same with the page closed after "Invia": the mail leaves, as today.

### Closing

- [ ] Final whole-branch review (`opus`) over Aura and the fork, its findings fixed in one wave.
- [ ] `prd.md` §5 and the cockpit's section: dated paragraphs with what the runs measured, the number of second cards included, and what they do not prove.
- [ ] Pull requests to Gofer upstream, one per concern, each after its task's live check (operator, 2026-12-24): the split of `delete_messages` with the bulk delete that only moves; the sender named in a send; the names in the other deletions; and the data race in the test helper of `TestMCPTokenLimitedToTheOwnMailbox`. Without the fork's names.
- [ ] Push, CI green; the verification file; the plan's row and file go from the roadmap and `plans/`.
