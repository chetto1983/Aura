#!/usr/bin/env python3
"""Refuse a release tag whose news are not written for the person who presses "Aggiorna".

docs/releases/<tag>.it.md and <tag>.en.md, at most 12 lines and 4096 bytes each
(docs/releases/README.md). The aura image carries them, and the cockpit shows them as plain text
when it offers the version.
"""
from __future__ import annotations

import argparse
import pathlib
import re
import sys

import release_channel

MAX_LINES = 12
# The updater cuts longer news on the host, when the release is already public.
MAX_BYTES = 4096
HTML = re.compile(r"<[/!A-Za-z]")


def check(directory: pathlib.Path, tag: str) -> None:
    release_channel.parse(tag)
    for lang in ("it", "en"):
        path = directory / f"{tag}.{lang}.md"
        if not path.is_file():
            raise ValueError(f"{path} is missing")
        raw = path.read_bytes()
        if len(raw) > MAX_BYTES:
            raise ValueError(f"{path} has {len(raw)} bytes, at most {MAX_BYTES}")
        text = raw.decode("utf-8")
        if not text.strip():
            raise ValueError(f"{path} is empty")
        lines = len(text.splitlines())
        if lines > MAX_LINES:
            raise ValueError(f"{path} has {lines} lines, at most {MAX_LINES}")
        if HTML.search(text):
            raise ValueError(f"{path} holds HTML, which the cockpit would show as it is written")


def main() -> int:
    parser = argparse.ArgumentParser(description=__doc__.splitlines()[0])
    parser.add_argument("tag")
    parser.add_argument("--directory", type=pathlib.Path, default=pathlib.Path("docs/releases"))
    args = parser.parse_args()
    try:
        check(args.directory, args.tag)
    except (OSError, ValueError) as exc:
        print(f"release-news: FAIL: {exc}", file=sys.stderr)
        return 1
    print(f"release-news: PASS: {args.tag} has its news in Italian and in English")
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
