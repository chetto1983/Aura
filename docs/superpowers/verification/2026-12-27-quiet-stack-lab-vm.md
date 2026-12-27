# Ingest pool, idle cost, host-sized limits, quiet graph: the lab VM

The four plans closed on 2026-12-26 and 27 in a cloud session that could not reach the lab VM. This is the run they owed.
2026-12-27, the edge images of `435cb03bc` as the VM's own updater installed them, 8 cores and 15 GB, cgroup v2, one
person, their real data and the real model, through the cockpit in the operator's Chrome. The test chats and notes carry
`[aura-misura]`. No card was raised.

## Idle, 31 minutes

09:39 to 10:10 UTC, every minute from each container's cgroup counter, and the statements ArcadeDB received counted from
its port.

| Share of one core | Mean | Highest minute |
|---|---|---|
| Aura | 0.9 % | 2.8 % |
| ArcadeDB | 2.2 % | 9.7 % |
| Postgres | 2.5 % | 5.0 % |
| The three together | **5.6 %**, against a gate of 15 % | 11.9 % |

- **The graph is not written at rest.** 0 turn upserts and 0 edges, in a window that held a full replay (a burst of
  388 reads at 09:55). The rest is about 14 requests a minute, 48 schema statements and 10 status updates of one ingest pass.
- **Not a clean room.** A cockpit page was opened twice (09:42 and 09:46), and another session ran five counts in Postgres
  between 09:43 and 09:45. All are left in the numbers.
- **The CRM's scheduler** averaged 5.4 %, with one minute at 43 %. The CRM is to be rewritten, so it was not traced.

## Driven through the running agent

| Plan | Check | Result |
|---|---|---|
| Ingest pool | A note written and delivered, then asked for from another chat | Indexed 2.8 s after its change row, and found |
| Ingest pool | `aura-ingest` restarted 2 s after the first of three notes arrived | Back in 0.6 s, it ran the three changes and no full pass; all indexed 6.8 s after the first arrived |
| Ingest pool | The full pass at boot | 3 objects, 3 indexed, 0 missing, 0 errors; 8 workers for 8 cores |
| Idle cost | The last message of four chats, to the graph | 0.3, 0.3, 0.5 and 1.6 s |
| Idle cost | A page opened in the browser, then closed | The box and its proxy stopped 3 min 32 s after the close |
| Idle cost | Boxes left up by the last process | One found at boot, stopped 3 min 33 s later |
| Host-sized limits | The limits at boot, read from cgroup v2 | 768 MiB seen as the container's: 725 MB for Go, one password at a time, 32 live runs |
| Host-sized limits | Two helpers in parallel | Both jobs written at 10:12:04.7, reports after 2.5 and 3.4 s, one answer with both 3.5 s after the last |
| Host-sized limits | Aura's memory after these runs | 73 MiB of 768 |

## Found

- **Aura said that the note was not in the documents, and it was.** The `send_file` description and the prompt still said that
  a delivered file never enters the library. The operator asked to correct the text (`60aa99dd1`).
  Asked again on `aura:lab-60aa99dd1`, she wrote the note, delivered it, looked for it, and answered that it is in the
  documents.
- **Opening the cockpit wakes the browser box** when the page prepares the MCP sessions, with no browser used. It stops
  again after 3.5 minutes. Left as it is.
- **A helper's report entered the library too,** as `w1-<id>.md`, beside the person's own files. The operator asked to take
  them out (`f6863b941`): on `aura:lab-d8fb571af` two new reports open from their chat, and are neither in Documenti nor
  indexed. Those stored before stay.

- **One message went to another chat than the one meant.** Written on the home page at 10:11, it landed in the memory tidy's
  chat, which the person was reading at about that time. A tapped notification moves an open tab to its chat, and is the
  likely cause, not seen. The same gesture repeated at 10:30 opened a new chat.

## What this does not prove

- More than one person: the VM has one. The loads of 25 and 40 people stay the cloud session's.
- The number of browsers the VM admits, a helper's question answered from the cockpit, and a burst of sign-ins.
- A note every few seconds beside a full pass, whose slowness the acceptance run left untraced.
