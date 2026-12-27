# docker/aura-sandbox/Dockerfile — the shared FAT full-capability per-identity box
# image (Phase 37, D-12/D-13). SandboxRouter.Resolve boots one container-per-identity
# from this image under the strict runtime profiles. The box runs the MODEL's shell
# (shell_exec / shell_bg / fs_read / fs_write / skill-snippet exec), NOT the aura
# daemon — so, unlike docker/aura/Dockerfile, it deliberately does NOT COPY the aura
# binary. Isolation is the BOUNDARY (per-identity named volume + cgroup caps + egress
# netns + host-exposure flags made unrepresentable in SandboxSpec), never a crippled
# inside.
#
# Posture (D-12, REVERT 82b2f487 — packaging-box.md): FAT, writable rootfs, container
# ROOT (NO `USER` directive), full shell + full runtime. MUST NOT be distroless /
# non-root / read-only-rootfs — each individually breaks shell_exec parity (distroless
# has no shell → exit 127; read-only blocks self-extension; USER 65532 forces non-root).
#
# Digest-pinned (D-13) so the shared box image is reproducible. Both the debian base and
# the astral uv stage are @sha256-pinned. Dependabot (.github/dependabot.yml) refreshes each
# digest when its tag moves: Hub can collect a superseded, untagged manifest, as it did four
# times to aura-stt's whisper-server pin. Its pip entry reads requirements.txt beside this file.
#
# landrun (MIT, github.com/zouuup/landrun) fences the Craft MCP servers' writes to /workspace with
# Landlock (internal/mcp/manager/catalog_craft.go). It is built from its module, which the Go checksum
# database verifies, and statically. The fetch is retried for the reason docker/aura/Dockerfile gives at
# its `go mod download`.
FROM --platform=$BUILDPLATFORM golang:1.27.5-bookworm@sha256:d545147393d9f53226bb60624f0f53a6173493c9d3eb456ec800e15b9152036e AS landrun
ARG TARGETARCH
RUN set -e; \
    for attempt in 1 2 3; do \
      if CGO_ENABLED=0 GOOS=linux GOARCH="$TARGETARCH" GOBIN=/out \
           go install -trimpath -ldflags="-s -w" github.com/zouuup/landrun/cmd/landrun@v0.2.0; then break; fi; \
      if [ "$attempt" = 3 ]; then echo "landrun install failed after 3 attempts" >&2; exit 1; fi; \
      sleep $((attempt * 5)); \
    done; \
    cp "$(go env GOMODCACHE)/github.com/zouuup/landrun@v0.2.0/LICENSE" /out/LICENSE

# A named stage, not a COPY --from image: Dependabot parses FROM lines only. Same uv as
# docker/aura/Dockerfile, so the box's and the daemon's shell work agree.
FROM ghcr.io/astral-sh/uv:0.14.0@sha256:63f073253f2826c7776cfd6072c08003422c4ada0ed87c7edc734ad2358f2c7f AS uv

FROM debian:bookworm-slim@sha256:8fc23199a66929a35c183c2592c022cd5a99f07fd512fc0e1b9cee4b7329fe2c

# A cached RUN keeps the packages it installed: on 2026-10-26 aura-sandbox:edge still had the
# libssl3 of 2026-10-24, deb12u1, while bookworm had deb12u2 (CVE-2026-84782, issue #189). The
# builders pass scripts/apt_week.sh, so every layer below runs again once a week, and apt-get
# upgrade also takes the fixes the base itself lacks.
ARG APT_WEEK=""

# --- heavy runtime layer (cache-stable: ordered FIRST so a later tweak re-runs only the
# small trailing layers, never this ~apt/node/uv layer). D-13 bakes the common runtimes;
# uv installs the long tail on-demand into the identity's warm cache at /root/.cache/uv
# (mounted by the usersandbox translator), which makes skill `deps:` frontmatter load-bearing.
RUN apt-get update \
    && apt-get install -y --no-install-recommends ca-certificates \
    && sed -i 's|http://deb.debian.org|https://deb.debian.org|g' /etc/apt/sources.list.d/debian.sources \
    && apt-get update \
    && apt-get upgrade -y \
    && apt-get install -y --no-install-recommends \
        curl \
        git \
        gnupg \
        jq \
        python3 \
        python3-pip \
        python3-venv \
    && rm -rf /var/lib/apt/lists/*

# GitHub CLI (`gh`) from the official cli.github.com apt repo (D-13 bakes gh so the box's
# shell has first-class GitHub parity). signed-by keyring, mirroring the pgdg repo posture
# in docker/aura/Dockerfile.
RUN install -d -m 0755 /etc/apt/keyrings \
    && curl -fsSL https://cli.github.com/packages/githubcli-archive-keyring.gpg \
        -o /etc/apt/keyrings/githubcli-archive-keyring.gpg \
    && chmod go+r /etc/apt/keyrings/githubcli-archive-keyring.gpg \
    && echo "deb [arch=$(dpkg --print-architecture) signed-by=/etc/apt/keyrings/githubcli-archive-keyring.gpg] https://cli.github.com/packages stable main" \
        > /etc/apt/sources.list.d/github-cli.list \
    && apt-get update \
    && apt-get install -y --no-install-recommends gh \
    && rm -rf /var/lib/apt/lists/*

# Node 24 LTS (Debian bookworm ships Node 18, too old). NodeSource bundles npm/npx — the
# box's JS skill snippets (internal/skills/snippet.go LangJS -> node) and the
# `npx skills find/add` self-extension loop both need it. Mirrors docker/aura/Dockerfile,
# npm 11.21.3 included.
RUN curl -fsSL https://deb.nodesource.com/setup_24.x | bash - \
    && apt-get install -y --no-install-recommends nodejs \
    && npm install -g npm@11.21.3 \
    && npm cache clean --force \
    && rm -rf /var/lib/apt/lists/*

# pnpm 10+ refuses to run a dependency's install/postinstall scripts unless the operator
# approves them, and `pnpm approve-builds` is INTERACTIVE — which no box shell can answer.
# That gate hard-blocks the `web-artifacts-builder` skill: its bundle-artifact.sh runs
# `pnpm add -D parcel @parcel/config-default parcel-resolver-tspaths html-inline`, and all
# four native deps (@parcel/watcher, @swc/core, lmdb, msgpackr-extract) need their build
# scripts. Parcel then re-enters the same wall from its own runDepsStatusCheck → runPnpmCli.
#
# MEASURED 2026-08-29 in this image against pnpm 11.24.0 (what `npm install -g pnpm` resolves
# to today): the documented precise escape hatch — `onlyBuiltDependencies` in
# pnpm-workspace.yaml — did NOT clear ERR_PNPM_IGNORED_BUILDS, neither inside `pnpm add` nor
# on a follow-up `pnpm install`. This env var was the only non-interactive setting that let
# all four compile. Measured on pnpm 11.24.0 only: it does NOT establish behaviour for other
# pnpm majors, and it is NOT a claim that the precise list is wrong in general.
#
# Allowing arbitrary postinstall scripts is acceptable HERE and only here: the box already
# runs the model's own shell (a plain `npm install` executes the same code), so the container
# boundary — per-identity volume + cgroup caps + egress netns — is the control, never pnpm's
# prompt. Do NOT copy this into docker/aura/Dockerfile: the daemon image is not the box.
ENV PNPM_CONFIG_DANGEROUSLY_ALLOW_ALL_BUILDS=true

# uv/uvx as static binaries from the DIGEST-PINNED astral image (sandbox-runtime finding:
# COPY the binaries, never pip-install uv). uv drives the on-demand long-tail dep installs
# into the identity's warm-cache volume (D-13).
COPY --from=uv /uv /uvx /usr/local/bin/

# Documents, photos and video are the Craft MCP servers' work (installed below,
# docs/superpowers/specs/2026-10-18-craft-mcp-design.md), not a shell toolchain's: LibreOffice,
# pandoc, pdftk (and its Java), tesseract, qpdf and poppler left this image with the Python and Node
# Office libraries. file/xxd sniff workspace artifacts; fonts-liberation is the Arial/Times-metric
# family Chromium renders with. libatomic1: playwright 1.65's bundled driver `node` links it, and
# `playwright install --with-deps` runs that node before it installs any dependency (measured
# 2026-12-01 on bookworm-slim: 1.65.2 exits 127 without it, 1.62.0 did not need it).
RUN apt-get update \
    && apt-get install -y --no-install-recommends file xxd fonts-liberation libatomic1 \
    && rm -rf /var/lib/apt/lists/*

# The agent installs into this Python at RUNTIME, and shell_exec's own description tells it
# exactly how: "Pick ONE interpreter per task and install into it: `python3 -m pip install
# ...`". On Debian bookworm that command EXITS 1 with `error: externally-managed-environment`
# (PEP 668) -- so the tool prompt was teaching a command the box could not run, and the model
# had no way to learn otherwise except by burning a call on the failure. Measured 2026-09-07
# on aura-sandbox:latest: rc=1, no network reached.
#
# The ENV gives the build's pip below and the agent's pip the same allowance; the agent is the
# only user that matters at runtime. The usual objection to it -- do not let pip fight the
# system package manager on a real machine -- does not apply here: this container IS the
# isolation boundary, it is disposable, and `python3 -m venv` remains available for anyone who
# wants one.
ENV PIP_BREAK_SYSTEM_PACKAGES=1

# Playwright and the data stack, pinned in requirements.txt (why each is there is in that file).
# The browser revision matches the Python driver; both are preinstalled so validation needs no
# downloads. https://playwright.dev/python/docs/docker#build-your-own-image
ENV PLAYWRIGHT_BROWSERS_PATH=/opt/playwright-browsers
COPY docker/aura-sandbox/requirements.txt /tmp/requirements.txt
RUN python3 -m pip install --no-cache-dir -r /tmp/requirements.txt \
    && python3 -m playwright install --with-deps chromium \
    && rm -rf /var/lib/apt/lists/* /tmp/requirements.txt \
    && find /usr/lib/python3 /usr/local/lib -depth -type d -name __pycache__ -exec rm -rf {} +

# Mount points (documented — the ACTUAL mounts are set by the usersandbox translator, not
# baked here; D-10/D-13):
#   /workspace          -> the per-identity named volume aura-box-<id> (persistent, RETAINED on suspend)
#   /workspace/.scratch -> a tmpfs RW scratch (ephemeral)
#   /root/.cache/uv     -> aura-box-<id>-uv-cache
#   /root/.npm          -> aura-box-<id>-npm-cache
#   /root/.cache/pip    -> aura-box-<id>-pip-cache
# Pre-create the dirs so a first exec before any mount still has a writable tree.
RUN mkdir -p /workspace /root/.cache/uv /root/.npm /root/.cache/pip

COPY internal/skills/embed/web-artifacts-builder/scripts/init-artifact.sh internal/skills/embed/web-artifacts-builder/scripts/shadcn-components.tar.gz /opt/aura-artifact-bootstrap/
# pnpm 12.31.0 bundles undici 7.30.5 and tar 8.1.12, so none of the node-tar advisories npm still
# carries reach pnpm (bundled versions measured from the npm tarball, 2026-12-27; Trivy 0.77.0,
# 2026-12-16, for 12.29.0). html-inline 1.2.0
# pulls minimist 1.1.3 and 0.0.10, both CVE-2021-44906 (CRITICAL). The override in the template's
# pnpm-workspace.yaml resolves both to 1.2.8, and every project init-artifact.sh copies from the
# template keeps it. Measured on 2026-10-24 in node:24-bookworm-slim: html-inline still runs.
# @lezer/lr 1.4.14 (2026-12-14) throws "Undefined dialect json specified" on the JSON dialect
# Parcel's @mischnic/json-sourcemap 0.1.1 asks for, so every Parcel build fails (CI on master
# 0b73b3249, 2026-12-15; reproduced with pnpm 12.15.0 and Parcel 2.16.4); 1.4.13 parses it. The pin
# goes when a later @lezer/lr or json-sourcemap parses `{"a":1}` with dialect JSON again.
# create-vite's react-ts template asks for typescript ~7.0.2, whose native tsc Microsoft built
# with Go 1.26.4 (the 15 accepted Trivy findings, plus 4 new HIGH in the 2026-12-21 weekly scan,
# issue #398); 7.1.2's tsc is built with Go 1.27.5, so the template is moved to ~7.1.2 here. pnpm add
# leaves 7.0.2 in the store unreferenced, where Trivy still finds its tsc (weekly scan of :edge,
# 2026-12-21), so pnpm prune drops it.
RUN npm install -g pnpm@12.31.0 \
    && mkdir -p /opt/aura-artifacts \
    && cd /opt/aura-artifacts \
    && bash /opt/aura-artifact-bootstrap/init-artifact.sh template \
    && cd template \
    && printf '\noverrides:\n  minimist: "^1.2.8"\n  "@lezer/lr": "1.4.13"\n' >> pnpm-workspace.yaml \
    && pnpm add -D parcel@2.16.4 @parcel/config-default@2.16.4 parcel-resolver-tspaths@0.0.9 html-inline@1.2.0 typescript@~7.1.2 \
    && pnpm prune \
    && pnpm run build
RUN ln -s /opt/aura-artifacts/template/node_modules/typescript/bin/tsc /usr/local/bin/tsc \
    && ln -s /opt/aura-artifacts/template/node_modules/vite/bin/vite.js /usr/local/bin/vite
COPY internal/skills/embed/web-artifacts-builder /opt/aura-skills/web-artifacts-builder

# agent-browser — the measured authenticated browser (prd.md §12). The native daemon needs no
# Node; it drives the Playwright Chromium above. Since 0.45 the binary ships in a per-platform
# package (@agent-browser/cli-linux-<arch>-gnu) and the main tarball carries only the JS shim and
# the LICENSE. Both tarballs and the extracted binary are sha256-pinned (0.45.1, resolved
# 2026-12-15 against registry dist.integrity: main sha512-Uqhols+f…, x64 and arm64 checked the same
# way). 0.38.2 and later drain Chrome's stderr for the browser's lifetime: 0.38.1 stopped reading
# it after launch, and Chrome freezes once its log fills the 64 KiB pipe (upstream #2003; prd.md §12).
# /usr/local/bin/agent-browser is Aura's entry point, which supplies the per-identity state key,
# the workspace-volume HOME and the short autosave the box lifecycle needs.
ARG TARGETARCH
RUN set -eu; \
    case "${TARGETARCH:-amd64}" in \
        amd64) pkg=cli-linux-x64-gnu;   pkg_sha=1ef2edd9df1c5522ccc9b2d68ce3469e17815205025ca41929aee6291a74f7a6; bin_sha=02a8212b11c45807eea77cee4dd3cd394f5b7574106d3b7f9d289fc23b934603 ;; \
        arm64) pkg=cli-linux-arm64-gnu; pkg_sha=1d3443581d2c1e6d8e25841235c8c32c22e4a6beb14be83df0400f4148e100a0; bin_sha=dfb777dc8730ed24ddbb9f832265307d3027c302660a04bd6c83f60fc7dc78c3 ;; \
        *) echo "agent-browser: unsupported arch ${TARGETARCH}" >&2; exit 1 ;; \
    esac; \
    mkdir /tmp/agent-browser /tmp/agent-browser-bin; \
    curl -fsSL --retry 5 --retry-all-errors --retry-delay 3 -o /tmp/agent-browser.tgz https://registry.npmjs.org/agent-browser/-/agent-browser-0.45.1.tgz; \
    echo "a53242fcac9709ea795726da14d622a2dcdd11a7aa7c82749ce16511ce430526  /tmp/agent-browser.tgz" | sha256sum -c -; \
    curl -fsSL --retry 5 --retry-all-errors --retry-delay 3 -o /tmp/agent-browser-bin.tgz "https://registry.npmjs.org/@agent-browser/${pkg}/-/${pkg}-0.45.1.tgz"; \
    echo "${pkg_sha}  /tmp/agent-browser-bin.tgz" | sha256sum -c -; \
    tar -xzf /tmp/agent-browser.tgz -C /tmp/agent-browser package/LICENSE; \
    tar -xzf /tmp/agent-browser-bin.tgz -C /tmp/agent-browser-bin package/bin/agent-browser; \
    echo "${bin_sha}  /tmp/agent-browser-bin/package/bin/agent-browser" | sha256sum -c -; \
    install -D -m 0755 /tmp/agent-browser-bin/package/bin/agent-browser /usr/local/lib/agent-browser/agent-browser; \
    install -D -m 0644 /tmp/agent-browser/package/LICENSE /usr/local/share/licenses/agent-browser/LICENSE; \
    rm -rf /tmp/agent-browser.tgz /tmp/agent-browser-bin.tgz /tmp/agent-browser /tmp/agent-browser-bin
# Google refuses to sign anyone in to a browser that announces automation. Measured 2026-09-27 in
# a box: the stock headless Chromium (user agent `HeadlessChrome/151`, navigator.webdriver true)
# was sent to accounts.google.com/v3/signin/rejected at the email step, while with
# AutomationControlled off and a plain Chrome user agent it went on to the account, and the operator
# then signed in through the live view, password and second factor included. The entry point sets
# both. The user agent names the Chromium this image ships, read from the binary (`Google Chrome
# for Testing 151.0.7922.34`), so an upgrade cannot leave a stale version behind.
RUN set -eu; \
    set -- /opt/playwright-browsers/chromium-*/chrome-linux64/chrome; \
    [ "$#" -eq 1 ] && [ -x "$1" ] || { echo "agent-browser: want one Playwright Chromium, found: $*" >&2; exit 1; }; \
    major="$("$1" --version | grep -oE '[0-9]+(\.[0-9]+){3}' | cut -d. -f1)"; \
    [ -n "$major" ] || { echo "agent-browser: cannot read the version of $1" >&2; exit 1; }; \
    mkdir -p /usr/local/share/aura; \
    echo "Mozilla/5.0 (X11; Linux x86_64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/${major}.0.0.0 Safari/537.36" \
        > /usr/local/share/aura/browser-user-agent
# The workspace-volume HOME both the entry point and the live-view relay read (state under /root
# died with a box recreate).
ENV AURA_AGENT_BROWSER_HOME=/workspace/.agent-browser-home
COPY --chmod=0755 docker/aura-sandbox/agent-browser.sh /usr/local/bin/agent-browser

# The Craft apps' MCP servers, run in this box by the gridcraft, pdfcraft, wordcraft, deckcraft,
# photocraft and filmcraft recipes (internal/mcp/manager/catalog_craft.go). Official, unmodified
# release builds (the ArtCraft brand terms allow those as they are), each tarball pinned by the SHA-256
# its GitHub release publishes; only the CLI leaves it, with its licenses and font notices. PdfCraft's
# is its CLI-only package: no OCR models, which the agent does not need (it reads a rendered page).
# The CLI is the executable of that name: PhotoCraft 0.17.0 also ships a bash completion called
# photocraft-cli, which a name-only match picked first.
RUN set -eu; \
    case "${TARGETARCH:-amd64}" in \
        amd64) arch=x86_64 ;; \
        arm64) arch=aarch64 ;; \
        *) echo "craft: unsupported arch ${TARGETARCH}" >&2; exit 1 ;; \
    esac; \
    craft() { \
        app=$1; ver=$2; asset="$3-linux-$arch.tar.gz"; \
        if [ "$arch" = x86_64 ]; then sha=$4; else sha=$5; fi; \
        curl -fsSL --retry 5 --retry-all-errors --retry-delay 3 -o /tmp/craft.tgz "https://github.com/storytold/$app/releases/download/v$ver/$asset"; \
        echo "$sha  /tmp/craft.tgz" | sha256sum -c -; \
        mkdir /tmp/craft && tar -xzf /tmp/craft.tgz -C /tmp/craft --strip-components 1; \
        install -D -m 0755 "$(find /tmp/craft -type f -perm -u+x -name "$app-cli" | head -1)" "/usr/local/bin/$app-cli"; \
        mkdir -p "/usr/local/share/licenses/$app"; \
        find /tmp/craft -type f \( -name 'LICENSE*' -o -name 'NOTICE*' -o -name 'OFL*' -o -name 'ATTRIBUTION*' \) \
            -exec cp {} "/usr/local/share/licenses/$app/" \; ; \
        rm -rf /tmp/craft /tmp/craft.tgz; \
    }; \
    craft gridcraft 0.20.0 gridcraft-0.20.0 \
        c990bb81168d50382ac5194b09cb93db4cd37a21ccd517c190f5557f57233165 \
        34afda8d11522185d13c54e2ca9d6d7d28d54be5c1e1894ab90fd928c36bcf53; \
    craft pdfcraft 0.23.2 pdfcraft-cli-0.23.2 \
        39a39bffa0509b3579639c6588024a7bc3b5e749d7701a41ec41ddcc95b7e4d1 \
        ded1d375cf279804524f76d2f1b5f5efd9303d5829231a01e54e5e57517d6ed6; \
    craft wordcraft 0.22.0 wordcraft-0.22.0 \
        44e619c10939af38dc94b10a5092f3d427899b1dafad6119a5b82aea800d6293 \
        dd4889b9b2feeea6515319d38c1a5137030a5fa758e5cd7c9fed003fed7353da; \
    craft deckcraft 0.21.0 deckcraft-0.21.0 \
        d2a1687892d614aa22e727b9b90d459ce563fc2709c7a3f47462cf70e164a65e \
        3dd23f9e44a1aa2e45976d81ad7e3b2ef3ce1aff6f7a6984ee101d2adf668ab5; \
    craft photocraft 0.24.6 photocraft-0.24.6 \
        b4fe2594df1481a3c24348ecfaab2611e8594f757373b70975f5802635a27859 \
        329099cdee20a8bb7938d80e80cf1d19c0b70be1ba359d653aaeb598bad44e7f; \
    craft filmcraft 0.17.1 filmcraft-0.17.1 \
        397ae9fece559b37863b4b076af46a63b6e4387c35f781709e4efad14fe71ebe \
        225d6d815fad8cdfb720b5ce382196b60edd6ee10a9216660bcdabb28beaaa95
COPY --from=landrun /out/landrun /usr/local/bin/landrun
COPY --from=landrun /out/LICENSE /usr/local/share/licenses/landrun/LICENSE
# Chrome must not sign itself in to the Google account a user logs into on the web. Measured
# 2026-09-27 on the lab VM: after an operator signed in to YouTube through the live view, Chrome's
# account consistency (DICE) opened chrome://signin-error and a new tab, and the session's daemon
# answered no command again until it was SIGKILLed. BrowserSignin 0 turns DICE off
# (chrome://signin-internals: "Account Consistency: None" instead of "DICE") and leaves Google's
# web sign-in working. Chrome for Testing reads this directory, not /etc/opt/chrome/policies
# (components/policy/core/common/policy_paths.cc).
COPY --chmod=0644 docker/aura-sandbox/chrome-policy.json /etc/opt/chrome_for_testing/policies/managed/aura.json
COPY --chmod=0644 docker/aura-sandbox/browser-relay.mjs /usr/local/lib/aura/browser-relay.mjs

WORKDIR /workspace

# NO `USER` directive (root inside — D-12 parity). NO aura binary and NO privilege-dropping
# entrypoint: the box is driven by `docker exec` (usersandbox.DockerBackend), so the default
# command is just a keep-alive PID the daemon execs into. AutoRemove=false is set by the
# translator (Pitfall 5: --rm would destroy a suspendable box), not here.
CMD ["sleep", "infinity"]
