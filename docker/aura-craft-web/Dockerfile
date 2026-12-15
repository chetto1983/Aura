# The two Craft apps Aura builds from source, published as their own image so the aura image
# copies them by digest instead of compiling them (docker/aura/Dockerfile). Unlike GridCraft,
# PdfCraft, WordCraft and DeckCraft, whose releases the aura Dockerfile takes as they are, these
# need a change: PhotoCraft has no bridge upstream (at v0.24.6 it follows the browser's language by
# itself, which the patch used to add). FilmCraft has its own bridge from v0.18.0, but from v0.19.0
# its web build refuses every H.264 export (the encoder now fails on wasm32, where it cannot build a
# thread pool, instead of encoding on one thread), so it stays at v0.17.1 with Aura's bridge, beside a CLI of
# the same release, until a release fixes that
# (docs/superpowers/verification/2026-11-20-craft-apps-upgrade.md).
# docker/craft-web builds each from its release tag, checked against the tag's commit, with the
# patch beside the script (that change, and the ArtCraft marks a modified build may not carry).
# WebAssembly is the same on every platform, so it builds once, on the builder's. The tools are
# release binaries pinned by SHA-256; trunk runs offline, so it fetches none of its own. The
# wasm-bindgen CLI must equal the version an app's Cargo.lock names (PhotoCraft v0.24.6 locks 0.2.130,
# FilmCraft v0.17.1 0.2.129), so both are installed under /opt/wasm-bindgen/<version> and build.sh
# puts the right one first on PATH.
#
# The inputs are this file and docker/craft-web/; scripts/craft_web_inputs.sh hashes them into
# the tag publish-craft-web.yml pushes, the aura Dockerfile names that tag beside its digest, and
# TestCraftWebImagePinMatchesItsInputs fails when the two drift. This file lives outside
# docker/craft-web/ on purpose: the stage below copies that directory whole, and one more file in
# it would change the cache key of every layer after the copy.
FROM --platform=$BUILDPLATFORM rust:1.97.0-bookworm@sha256:8fa55b2f3ddf97471ab6a767bfa3f37e6bad0986ba823e75fea57e2a2a5c3073 AS craft-web
ARG BUILDARCH
RUN set -eu; \
    case "$BUILDARCH" in \
        amd64) arch=x86_64; trunk=f2b4680cd239693a646a2795e4633c625328d7b2a044fbe749fa3a2fe9e7036b; \
               bindgen129=82d12bb940e2d4e72e0d5605387fc1b8ca179044e012b620f0ce4e7440e8320e; \
               bindgen130=9687f3bb551b9f66f37ed32a40d7913a00f7962db653054e56857bc306c3227f; \
               binaryen=e959f2170af4c20c552e9de3a0253704d6a9d2766e8fdb88e4d6ac4bae9388fe ;; \
        arm64) arch=aarch64; trunk=b1d8e60e454f7fc182d9a4d95d1506ffbae947d8ba90f8f6f02da93b60f980f9; \
               bindgen129=2ed4351c35dd9440308bbb02767d47ea278efe851a52465300f3c94f5b6c2a87; \
               bindgen130=99ffc93ce80081b91632e2b539b782821a8f3439ab0fddc645287462b2f55d3d; \
               binaryen=4b6bd61ba6cd3b18c993b4657d93426c782f9b91b74be0d38018cd8be1319376 ;; \
        *) echo "craft-web: unsupported build arch ${BUILDARCH}" >&2; exit 1 ;; \
    esac; \
    tool() { \
        curl -fsSL -o /tmp/tool.tgz "$1"; echo "$2  /tmp/tool.tgz" | sha256sum -c -; \
        mkdir /tmp/tool && tar -xzf /tmp/tool.tgz -C /tmp/tool; \
        install -D -m 0755 "/tmp/tool/$3" "${4:-/usr/local/bin}/$(basename "$3")"; rm -rf /tmp/tool /tmp/tool.tgz; \
    }; \
    tool "https://github.com/trunk-rs/trunk/releases/download/v0.21.14/trunk-$arch-unknown-linux-gnu.tar.gz" "$trunk" trunk; \
    tool "https://github.com/wasm-bindgen/wasm-bindgen/releases/download/0.2.129/wasm-bindgen-0.2.129-$arch-unknown-linux-musl.tar.gz" "$bindgen129" "wasm-bindgen-0.2.129-$arch-unknown-linux-musl/wasm-bindgen" /opt/wasm-bindgen/0.2.129; \
    tool "https://github.com/wasm-bindgen/wasm-bindgen/releases/download/0.2.130/wasm-bindgen-0.2.130-$arch-unknown-linux-musl.tar.gz" "$bindgen130" "wasm-bindgen-0.2.130-$arch-unknown-linux-musl/wasm-bindgen" /opt/wasm-bindgen/0.2.130; \
    tool "https://github.com/WebAssembly/binaryen/releases/download/version_123/binaryen-version_123-$arch-linux.tar.gz" "$binaryen" binaryen-version_123/bin/wasm-opt; \
    rustup target add wasm32-unknown-unknown
COPY docker/craft-web/ /craft-web/
RUN /craft-web/build.sh photocraft v0.24.6 3d66f4ef4448acd3ff969884df052d4b8cacf2f7 /apps
RUN /craft-web/build.sh filmcraft v0.17.1 2fe0d0460da86621fd8b193dcc0a61f790106200 /apps

FROM scratch
COPY --from=craft-web /apps /apps
