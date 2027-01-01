# How remote connectors work today

Measured on 2027-01-01 on `442acc01`, for the [personal connectors spec](../specs/2027-01-01-personal-connectors-design.md).
Method: `aura serve` on the strict profile in a cloud container, disposable database, the model's replies written by hand
(`aura-model-in-the-loop`). The servers are real and public. The cockpit's routes were called, not its pages.

| Added by the administrator | Time | Answer |
|---|---|---|
| DeepWiki, no sign-in | 0.7 s | 3 tools |
| Microsoft Learn, no sign-in | 1.2 s | 3 tools |
| Linear, sign-in | 1.3 s | "this identity has not authorized this server"; the consent address is then given, with no client to register by hand |
| GitHub, a made-up key | | "Bad Request" |
| a key under a name Aura does not send | | refused with 400, with the names it does send |
| `http://127.0.0.1:8096/mcp` | 0.2 s | blocked: loopback |
| a host that does not exist | 0.2 s | not found |
| `http://example.com/mcp`, not https | | reached, so http is accepted |

In a chat turn: `tool_search` loaded both servers' tools; Microsoft Learn's search ran without asking; DeepWiki's question stopped on a card,
was approved "always" by the agent (its own test card), ran, and its real answer reached the model. A member saw the whole list, could start their own sign-in on Linear,
and got 403 on adding.

## What does not work well

1 to 4 were fixed the same day ([run](2027-01-01-two-accounts-one-server.md)).

1. **A connector that fails is saved all the same.** The blocked, missing and refused ones all became rows, and were tried again in the background. Only programs are verified before the save.
2. **A standing approval outlives its connector.** DeepWiki was removed and another server added under the name `deepwiki`: the "always" on `deepwiki__ask_wiki_question` was still there.
3. **So does a sign-in, and it is not tied to the address.** Read in the code, not run: `RemoveServer` deletes no grant, and `restoreTokenSource`
   (`internal/mcp/oauth_tokensource.go`) loads it by name without comparing `ResourceURL`. A server added later under the same name would be sent the tokens of the first.
4. **At boot the servers mount one after the other** (`mountDeferred`). With memory and WhatsApp off, each waiting 10 s, Microsoft Learn was ready after 21 s. A restart without them was not timed.
5. **A small remote server takes a place in the always-loaded tools.** DeepWiki and Microsoft Learn took both, and memory, which came later, would have had none.
6. **A tool that declares nothing asks each time.** DeepWiki's three only read but have no annotations, so each asks until the person answers "always". This is the MCP default and is kept.
7. **The list says `oAuth` for every remote server without a bearer token**, also for those that have no sign-in.

## Not proven

A completed sign-in (no account here; Linear and Notion were accepted on 2026-11-02, prd.md), a valid key, a real model, the lab VM, and the pages on a phone.
