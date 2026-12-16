#!/usr/bin/env bash
# The per-identity box image's runtime contract: `pip` below, agent-browser at the end.
#
# shell_exec's description tells the agent, in the schema it reads at the moment it decides,
# to "Pick ONE interpreter per task and install into it: `python3 -m pip install ...`". On
# Debian bookworm that command exits 1 with `error: externally-managed-environment` (PEP 668)
# before a single byte leaves the box, so the prompt was teaching a command the image could
# not run. docker/aura-sandbox/Dockerfile now sets PIP_BREAK_SYSTEM_PACKAGES=1; this proves
# it, on the shipped image, at runtime.
#
# Every assertion here is OFFLINE. A network install would test the runner's egress rather
# than the image, and would go red on any host behind a TLS-intercepting proxy -- which is
# how this defect was found in the first place (pypi reachable, certificate untrusted).
set -euo pipefail

img="${AURA_SANDBOX_IMAGE:-aura-sandbox:latest}"

# 1. The variable is in the image CONFIG, not merely honoured by a build-time flag. A future
#    rewrite that moves the pip layer without carrying the ENV would still pass assertion 2
#    if the caller happened to export it, so this pins the image itself.
env_line="$(docker image inspect "$img" --format '{{range .Config.Env}}{{println .}}{{end}}' \
  | grep '^PIP_BREAK_SYSTEM_PACKAGES=' || true)"
[ "$env_line" = "PIP_BREAK_SYSTEM_PACKAGES=1" ] || {
  echo "FAIL: image config has ${env_line:-no PIP_BREAK_SYSTEM_PACKAGES}, want PIP_BREAK_SYSTEM_PACKAGES=1" >&2
  exit 1
}

# 2. A REAL install, start to finish, with no index and no network: pip builds a throwaway
#    package with the setuptools already in the image and writes it into site-packages, and
#    python then imports it. Asserting only "no externally-managed-environment in the output"
#    would pass on an image whose pip is broken for some other reason; this cannot.
#    Verified to FAIL on the pre-fix image (rc=1, externally-managed-environment).
docker run --rm --entrypoint bash "$img" -c '
set -e
mkdir -p /tmp/probe/aura_pip_probe
printf "[build-system]\nrequires = [\"setuptools\"]\nbuild-backend = \"setuptools.build_meta\"\n[project]\nname = \"aura-pip-probe\"\nversion = \"0.0.1\"\n" > /tmp/probe/pyproject.toml
echo "VALUE = 42" > /tmp/probe/aura_pip_probe/__init__.py

if ! python3 -m pip install --no-input --no-index --no-build-isolation /tmp/probe > /tmp/pip.log 2>&1; then
  echo "FAIL: python3 -m pip install exited $?, which is the command shell_exec teaches" >&2
  tail -20 /tmp/pip.log >&2
  exit 1
fi
if grep -q externally-managed-environment /tmp/pip.log; then
  echo "FAIL: PEP 668 still blocks the agent installing into the box Python" >&2
  exit 1
fi
python3 -c "import aura_pip_probe; assert aura_pip_probe.VALUE == 42"
echo "pip ok: python3 -m pip install landed in site-packages and imported"
'

# 3. The documented alternative keeps working. It is what a caller should reach for when a
#    task genuinely wants an isolated interpreter, and it must not become the only option
#    again without this test noticing.
docker run --rm --entrypoint bash "$img" -c '
python3 -m venv /tmp/v >/dev/null 2>&1 || { echo "FAIL: python3 -m venv is unavailable" >&2; exit 1; }
[ -x /tmp/v/bin/python ] || { echo "FAIL: the venv has no interpreter" >&2; exit 1; }
echo "venv ok: python3 -m venv still builds a usable interpreter"
'

echo "ok: sandbox image pip contract"

# Validate the browser itself offline, not just the import or executable path.
docker run --rm --network none -i --entrypoint python3 "$img" - <<'PY'
from playwright.sync_api import sync_playwright

with sync_playwright() as p:
    browser = p.chromium.launch(headless=True)
    page = browser.new_page(viewport={"width": 390, "height": 844})
    errors = []
    page.on("pageerror", lambda error: errors.append(str(error)))
    page.set_content('<button onclick="this.textContent=42">Run</button>')
    page.get_by_role("button", name="Run", exact=True).click()
    assert page.get_by_role("button", name="42", exact=True).count() == 1
    assert not errors, errors
    assert page.screenshot().startswith(b"\x89PNG")
    browser.close()
print("ok: sandbox Playwright launches Chromium, executes JavaScript and captures screenshots offline")
PY

# agent-browser behind Aura's entry point (prd.md §12), offline. Without the key Aura writes on
# Resolve it must refuse with 78 instead of letting the vault mint a key beside its ciphertext;
# with one it must drive Chromium, keep its state on the workspace volume and write no key file.
# The page must not see an automated browser, since Google refuses sign-in to one, and Chrome
# must not sign itself in to the account logged into on the web (both in the Dockerfile). A
# session's cookies must outlast its browser, in the state agent-browser restores for that session
# alone, on /workspace.
docker run --rm --network none --entrypoint bash "$img" -c '
set -eE
trap "echo \"FAIL: agent-browser step exited \$?: \$BASH_COMMAND\" >&2" ERR
# agent-browser 0.38.1 answers `close` while the session daemon is still up, so the next command
# on that session can reach it dying and fail with "Failed to connect" (upstream issue 1837; 3 of
# 30 close-then-open pairs in this image). session info reports it inactive once its socket is gone.
closed() {
  agent-browser --session "$1" close >/dev/null
  for _ in $(seq 1 100); do
    agent-browser --session "$1" session info --json | grep -q "\"active\":false" && return 0
    sleep 0.1
  done
  echo "FAIL: session $1 still has a daemon 10 s after close" >&2
  return 1
}
rc=0; agent-browser --version >/dev/null 2>&1 || rc=$?
[ "$rc" = 78 ] || { echo "FAIL: agent-browser without a key exited $rc, want 78" >&2; exit 1; }
mkdir -p /run/aura && head -c 32 /dev/urandom | xxd -p -c 64 > /run/aura/agent-browser.key
agent-browser open "data:text/html,<button>Run</button>" >/dev/null
agent-browser snapshot | grep -q "button \"Run\"" || { echo "FAIL: agent-browser snapshot misses the page" >&2; exit 1; }
[ "$(agent-browser eval navigator.webdriver)" = false ] || { echo "FAIL: the page sees navigator.webdriver" >&2; exit 1; }
ua="$(agent-browser eval navigator.userAgent)"
case "$ua" in *HeadlessChrome*) echo "FAIL: the page sees a headless user agent: $ua" >&2; exit 1 ;; esac
printf "%s" "$ua" | grep -qF "$(cat /usr/local/share/aura/browser-user-agent)" || { echo "FAIL: user agent $ua is not the image one" >&2; exit 1; }
agent-browser open chrome://signin-internals >/dev/null
agent-browser snapshot | grep -A1 "cell \"Account Consistency\"" | grep -q "cell \"None\"" || { echo "FAIL: Chrome would sign itself in to a Google account logged into on the web" >&2; exit 1; }
[ -d /workspace/.agent-browser-home/.agent-browser ] || { echo "FAIL: agent-browser state is not on /workspace" >&2; exit 1; }
! find / -name .encryption-key -path "*agent-browser*" 2>/dev/null | grep -q . || { echo "FAIL: the vault minted its own key" >&2; exit 1; }
agent-browser close >/dev/null
python3 -m http.server 8765 --bind 127.0.0.1 --directory /tmp >/dev/null 2>&1 &
for _ in 1 2 3 4 5 6 7 8 9 10; do curl -so /dev/null http://127.0.0.1:8765/ && break; sleep 0.5; done
curl -so /dev/null http://127.0.0.1:8765/ || { echo "FAIL: the local page server never answered on 127.0.0.1:8765" >&2; exit 1; }
for s in kept other; do
  agent-browser --session $s --restore open http://127.0.0.1:8765/ >/dev/null
  agent-browser --session $s --restore eval "document.cookie=\"probe=$s; max-age=86400; path=/\"" >/dev/null
  sleep 3
done
closed kept; closed other
agent-browser --session kept --restore open http://127.0.0.1:8765/ >/dev/null
agent-browser --session kept --restore eval document.cookie | grep -qx "\"probe=kept\"" || { echo "FAIL: a session lost its own cookie when its browser restarted" >&2; exit 1; }
[ -f /workspace/.agent-browser-home/.agent-browser/sessions/v2@.kept.kept.json.enc ] || { echo "FAIL: the session state is not on /workspace" >&2; exit 1; }
agent-browser --session kept close >/dev/null
'
echo "ok: agent-browser refuses without the Aura key, and with it runs Chromium offline without announcing automation or signing Chrome in, and keeps a session's cookies across restarts"

# The Craft MCP servers the gridcraft, pdfcraft, wordcraft, deckcraft, photocraft and filmcraft recipes
# launch (internal/mcp/manager/catalog_craft.go): each CLI, started with its recipe's arguments
# (craftArgs), answers an MCP initialize, offline. From WordCraft 0.20.0 a server refuses to start without
# its roots. The office toolchain they replaced must be gone, so nothing quietly keeps depending on it;
# pandas and openpyxl stay to compute over a table.
docker run --rm --network none --entrypoint bash "$img" -c '
set -e
init="{\"jsonrpc\":\"2.0\",\"id\":1,\"method\":\"initialize\",\"params\":{\"protocolVersion\":\"2025-06-18\",\"capabilities\":{},\"clientInfo\":{\"name\":\"contract\",\"version\":\"0\"}}}"
roots="--automation-read-root /workspace --automation-write-root /workspace"
for app in gridcraft pdfcraft wordcraft deckcraft photocraft filmcraft; do
  case "$app" in
    gridcraft|filmcraft) args="mcp" ;;
    pdfcraft) args="mcp --compact $roots" ;;
    *) args="mcp $roots" ;;
  esac
  reply="$(printf "%s\n" "$init" | timeout 20 "$app-cli" $args | head -1)"
  case "$reply" in *protocolVersion*) ;; *) echo "FAIL: $app-cli mcp did not initialize: $reply" >&2; exit 1 ;; esac
done
for gone in soffice pandoc pdftk tesseract qpdf pdftotext java; do
  if command -v "$gone" >/dev/null; then echo "FAIL: $gone is still in the box" >&2; exit 1; fi
done
python3 -c "import pandas, openpyxl, defusedxml" || { echo "FAIL: pandas, openpyxl or defusedxml is missing" >&2; exit 1; }
for gone in docx PIL lxml; do
  if python3 -c "import $gone" 2>/dev/null; then echo "FAIL: python module $gone is still in the box" >&2; exit 1; fi
done
'
echo "ok: the six Craft MCP servers initialize offline, and the office toolchain is gone"

# The fence the recipes put around every Craft server (catalog_craft.go craftFence, the same flags):
# GridCraft, which has no root flags of its own, saves in /workspace and is refused anywhere else.
docker run --rm --network none --entrypoint bash "$img" -c '
set -e
mkdir -p /workspace && cd /workspace
call() { printf "{\"jsonrpc\":\"2.0\",\"id\":%s,\"method\":\"tools/call\",\"params\":{\"name\":\"%s\",\"arguments\":%s}}\n" "$1" "$2" "$3"; }
save() {
  { printf "%s\n" "{\"jsonrpc\":\"2.0\",\"id\":1,\"method\":\"initialize\",\"params\":{\"protocolVersion\":\"2025-06-18\",\"capabilities\":{},\"clientInfo\":{\"name\":\"contract\",\"version\":\"0\"}}}" \
      "{\"jsonrpc\":\"2.0\",\"method\":\"notifications/initialized\"}"
    call 2 new_workbook "{}"
    call 3 save_workbook "{\"path\":\"$1\"}"
  } | timeout 20 landrun --best-effort --rox / --rw /workspace --rw /dev --unrestricted-network \
      --unrestricted-scoped --env HOME --env PATH -- gridcraft-cli mcp >/dev/null
}
save /workspace/fenced.xlsx; save /tmp/escape.xlsx; save /root/escape.xlsx
[ -s /workspace/fenced.xlsx ] || { echo "FAIL: the fenced server could not save in /workspace" >&2; exit 1; }
for escape in /tmp/escape.xlsx /root/escape.xlsx; do
  if [ -e "$escape" ]; then echo "FAIL: the fenced server wrote $escape" >&2; exit 1; fi
done
'
echo "ok: landrun fences a Craft server to /workspace"

bash "$(dirname "$0")/artifact_toolchain_smoke.sh"
