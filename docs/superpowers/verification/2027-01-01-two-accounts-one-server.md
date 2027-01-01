# One remote server, two people, two accounts

Measured on 2027-01-01 on the tree of this file's commit. Asked by the operator: fix the four faults of
[the run before](2027-01-01-remote-connectors-today.md), then see whether an administrator can add one server and each person sign in with a different account.

**Method.** `aura serve` in a cloud container on a disposable database, `dev` profile so that the test server on loopback is reachable, the model's replies scripted.
The server is a local one with its own OAuth sign-in (discovery, registration, code, token), two accounts, `anna` and `bruno`, and a tool only each of them has.
The administrator linked `anna`, a member linked `bruno`, both through the cockpit's routes.

## Is it possible? Yes

| | Administrator | Member |
|---|---|---|
| `whoami` | account of anna | account of bruno |
| `only_anna` | answers | "unknown tool", from the server |
| the same after a restart | the same | the same |

What a test with two people showed before the fix, each now covered in `cmd/aura/mcp_two_accounts_test.go`:

1. **After a restart nobody had the server.** With two sign-ins on record, Aura refused to choose whose to mount with. It now mounts with the first that works, only to read the tool list.
2. **Linking an account ended the others' calls.** The server was mounted again. Now only that person's session is replaced.
3. **Accounts with different tools shut one person out**: "tool set changed; restart required" on every call. A difference between accounts is no longer a fault.

## The four faults

| | Before | Now |
|---|---|---|
| A server that does not answer, or refuses its key | stored, retried for ever | refused with the reason, nothing stored |
| Removing a server | sign-ins, "always" and per-tool choices stayed | all deleted, for everybody: 2, 2 and 2 rows to 0 |
| A sign-in, under the same name at another address | would be sent there | not used; the cockpit asks to link again |
| Two servers off at boot | the third ready after 21 s | the same one after 10 s |

The 10 s left are Aura's own two sidecars, switched off here: they go first, so that memory finds its always-loaded place.

Stored all the same, on purpose: a server that asks for a sign-in, one whose key is still to be typed, and Aura's own sidecars, which may still be starting.

## Checks

Go: `internal/mcp/...`, `mcptools`, `mcpregistry`, `mcpoauth`, `approvalgrants`, `plugins`, `agui` and `cmd/aura` pass; the last run of the new and the mount tests with the race detector;
the database tests of the three stores against Postgres with row-level security.

## Limits, and what is not proven

- **A server with a key typed by the administrator has one account for everybody.** Separate accounts need a server with a sign-in.
- **The tool list is that of the account the server was mounted with.** A tool only another account has is not offered to its owner.
- A remote connector that comes in a package is not checked before it is stored.
- Not proven: a real provider with two accounts, the pages themselves, the lab VM, a real model, the coverage gate.
