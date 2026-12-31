#!/bin/sh
# Aura's entry point for agent-browser inside the per-identity box (prd.md §12, authenticated
# browsing). Measured 2026-09-26 in this box (spikes/agent-browser-auth/FINDINGS.md):
#   - the daemon reads its state key at spawn, and Aura's Exec scrubs secret-named env, so the key
#     arrives as a file Aura writes on every Resolve. Without it the vault would mint
#     ~/.agent-browser/.encryption-key beside its ciphertext, so this entry point refuses instead;
#   - Suspend SIGKILLs the browser after a 2 s grace: a 2 s autosave keeps a fresh login;
#   - state under /root dies with a box recreate, state on the /workspace volume survives it;
#   - Google refuses sign-in to a browser that announces automation (2026-09-27, Dockerfile), so
#     the browser starts with AutomationControlled off and the image's plain Chrome user agent;
#   - a browser idle for an hour, agent-browser's default, holds about 200 of the box's pids and
#     its CPU: two real sites left open kept a box at 398 pids (2026-09-27). Ten minutes still
#     let five browsers pile up and exhaust the box (2026-10-10, prd.md §12), so it closes after
#     three; the session's saved state keeps its login for the next open, and the MCP bridge
#     keeps at most three open (internal/agent/mcptools/bridge_browser_sessions.go);
#   - the login is kept by agent-browser's restore, which the MCP bridge asks for on every call
#     (`restore: true`, internal/agent/mcptools/bridge_browser_session.go): each session saves its
#     cookies and storage, encrypted with the key above, to its own file under
#     $HOME/.agent-browser/sessions/ and loads it at the next launch (2026-12-16, prd.md §12). No
#     restore key is set here: one key for every session loads whichever session saved last;
#   - the live view on a phone needs frames sharper than its CSS pixels, and a viewport scale gives
#     none: with the scale factor forced on Chrome and these frame limits a 360-wide page streams
#     720-wide JPEGs (2026-12-31). Quality 60 pays for them: 14 Mbit/s at 15 frames per second on a
#     page full of pictures being scrolled.
key_file=/run/aura/agent-browser.key
if [ ! -r "$key_file" ]; then
    echo "agent-browser: $key_file is missing. In the agent's shell box this is expected: the browser runs in a box of its own, so use the browser__agent_browser_* tools instead of this command. In the browser box, Aura derives the key from AURA_AUTHULA_SECRET and writes it when the box starts. Refusing to run, because the credential vault would otherwise create its own key next to the data it protects." >&2
    exit 78
fi
AGENT_BROWSER_ENCRYPTION_KEY="$(cat "$key_file")"
HOME="${AURA_AGENT_BROWSER_HOME:?set by the image}"
AGENT_BROWSER_AUTOSAVE_INTERVAL_MS="${AGENT_BROWSER_AUTOSAVE_INTERVAL_MS:-2000}"
AGENT_BROWSER_ARGS="${AGENT_BROWSER_ARGS:---disable-blink-features=AutomationControlled,--force-device-scale-factor=2}"
AGENT_BROWSER_USER_AGENT="${AGENT_BROWSER_USER_AGENT:-$(cat /usr/local/share/aura/browser-user-agent)}"
AGENT_BROWSER_IDLE_TIMEOUT_MS="${AGENT_BROWSER_IDLE_TIMEOUT_MS:-180000}"
AGENT_BROWSER_STREAM_QUALITY=60
AGENT_BROWSER_STREAM_MAX_WIDTH=1600
AGENT_BROWSER_STREAM_MAX_HEIGHT=3200
AGENT_BROWSER_DOWNLOAD_PATH=/workspace/downloads
export AGENT_BROWSER_ENCRYPTION_KEY HOME AGENT_BROWSER_AUTOSAVE_INTERVAL_MS AGENT_BROWSER_ARGS \
    AGENT_BROWSER_USER_AGENT AGENT_BROWSER_IDLE_TIMEOUT_MS AGENT_BROWSER_DOWNLOAD_PATH \
    AGENT_BROWSER_STREAM_QUALITY AGENT_BROWSER_STREAM_MAX_WIDTH AGENT_BROWSER_STREAM_MAX_HEIGHT
mkdir -p "$HOME" "$AGENT_BROWSER_DOWNLOAD_PATH"
exec /usr/local/lib/agent-browser/agent-browser "$@"
