# Aura image vendored sources

> The standalone `mail-mcp` recipe was retired, and so was the calendar PIM sidecar that
> followed it (`chetto1983/aura-pim-mcp`, removed from the stack on 2026-12-20). Gofer, a
> separate compose service, provides mail, calendar and contacts over MCP, so no mail bin is
> vendored into this image.

## Recipe sources (not vendored)

- `recipe:calculator` → `chetto1983/calculator-mcp-server` @ `46a1e66709bc387e8c223f15ec25fb5ae3a1af08` (own fork, pinned; uvx warm-cached at build).
- `recipe:mail` → forked `chetto1983/gofer` (branch `aura`), the `aura-gofer` compose service, pinned to a fork release by tag and digest in `compose.yaml`. Not vendored into this image.
- `recipe:whatsapp` → forked `chetto1983/whatsapp-mcp` @ `main` (whatsmeow bridge + MCP-2.0.0 HTTP front + cockpit management REST), a separate compose service pinned to a fork release by tag and index digest (`ghcr.io/chetto1983/whatsapp-mcp:0.3.5@sha256:1771622037c5b34bb0dab27fe3595b4a9393df0541f0152294252b1ca77bcf57`, since `544e4c397`). The `aura/cockpit-connect` branch is retired — fused into `main` on 2026-07-01. No longer vendored into this image; the old `docker/whatsapp/` local build was retired with the GHCR fork.
