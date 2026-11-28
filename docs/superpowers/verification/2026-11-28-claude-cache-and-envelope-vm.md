# Claude route on the lab VM: cross-turn cache and persisted AG-052 envelope, 2026-11-28

VM 192.168.101.158 runs `aura:edge` f27d29d59, applied at 21:07:47 UTC through the cockpit's update consent ("Aggiorna subito"). The route is anthropic / `claude-sonnet-5-5` on the house key. The conversation is `01a223ff-c4e4-7ea0-a5a4-e306113bff4f`, three turns driven from the cockpit. Each row below is one request's `anthropic request` log line.

| Time (UTC) | Turn / round | replayed | dropped | cache read | cache write | cost |
|---|---|---|---|---|---|---|
| 21:11:36 | title helper | 0 | 0 | 0 | 0 | $0.0004 |
| 21:11:37 | T1 r1 (calls `tool_search`) | 0 | 0 | 0 | 23,860 | $0.0655 |
| 21:11:39 | T1 r2 (calls `web_fetch`) | 1 | 0 | 0 | 27,660 | $0.0750 |
| 21:11:41 | T1 r3 (answer) | 2 | 0 | 27,660 | 2,852 | $0.0160 |
| 21:11:58 | T2 (no tools) | 0 | 0 | 20,770 | 4,448 | $0.0186 |
| 21:12:10 | T3 (no tools) | 0 | 0 | **24,719** | **531** | $0.0092 |

## Measured

- **Cross-turn cache (24e01f28a).** T3 reads the stored history up to the answer before T2's question: 24,719 tokens, against 20,770 of tools + system. It writes 531 tokens. Before the fix every turn read exactly tools + system and rewrote the history (VM, 01a2223e: 14–15k written per turn). T2 is the first turn after the deploy, so it had no entry of the new shape to read.
- **Persisted envelope (50d3506b7).** The stored tool turn (seq 5) begins `<tool_output source="web_fetch" trust="untrusted" nonce="c96843390a131767">`. The model's reload from T2 on reads the frame it read live, with the same nonce.
- **Signed thinking replay.** Inside T1, rounds 2 and 3 replay 1 and 2 state messages and drop 0 blocks.
- **`tool_search` still rewrites the prefix.** T1 r2 reads 0 and writes 27,660, because the loaded tool grows the `tools` array. The deferred-tools plan (`docs/superpowers/plans/2026-11-28-anthropic-deferred-tools.md`) removes this. Its Task 5 re-runs this table and must show r2 reading the prefix.

Logs come from `docker logs aura` (`anthropic request`) and `aura.conversation_turns` on the VM, read over ssh.
