# The connection to the model: stalls and the fix, lab VM, 2026-12-24

Route: Claude through its API, from the `aura` container on the lab VM. Times are UTC.

## Before the fix

- About 70 model calls between 10:10 and 10:53. Five stalled: three went silent for 60 s after the
  first bytes (10:20, 10:24, 10:52; retried by Aura), two had no headers for 120 s (10:30, 10:48;
  the turn failed). A sixth, at 10:51, is the small call that picks the reasoning effort: it ran
  into its own short deadline, so it is not counted as a stall.
- Every call opened a new connection, HTTP/1.1 (`DisableKeepAlives`).
- Packet headers were recorded on the VM from 10:51 to 10:57. In the one stall of Aura's in the
  record, the upload was acknowledged, 2,027 bytes came back 0.9 s later, then nothing for 60 s,
  while TCP keep-alives went on being answered by the virtual machine's NAT.
- The same address was tried from the VM with a Python probe, no key, 60 KB per request:

| Connection | Requests | Stalled |
|---|---|---|
| new each time, opened at once | 124, 19 of them Aura's | 0 |
| new each time, opened after about 1 s or more | 13 | 3 (one Aura's, two the probe's) |
| one kept open | 68 | 0 |

## After the fix (`cc2bdfa63` in `aura:lab-06eba9bda`)

From 12:12 to 12:40, driven through the agent in the cockpit: a turn of 15 memory searches, mail
sent, answered, forwarded and deleted, a scheduled run.

- 54 model calls, none failed, no stall. Answers took 1 to 5 s.
- Three working connections, one for each burst of activity, instead of 54. One turn made 18
  calls on one connection.
- HTTP/2 was negotiated, and a ping went out and was answered after every 15 s of silence.

## What this does not prove

- **That the stalls are gone.** At the rate of the morning, 54 calls without one would be luck in
  about two cases in a hundred; the morning's rate may not have been the afternoon's.
- **Why some connections open late.** It happens without Aura too. A relay test with a server on
  the PC passed 208 of 208 through VMware's NAT, so the NAT alone does not reproduce it.
- **The table's rates.** Most of the late openings came at the end of the probe's own burst, which
  may have caused them.
- **The health check on a connection that really died.** That is covered by tests with a relay
  that goes silent; no connection died during the run on the VM.
- **`81251526b`**, which keeps one lost connection from opening the breaker for every chat, was
  not in this run.
