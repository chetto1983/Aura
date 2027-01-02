#!/usr/bin/env python3
"""Say whether a release tag may move the `release` images, which every installation follows.

Exit 0: it may. Exit 3: it may not, because it is a pre-release or a higher version exists, and the
release is fine without it. Exit 1: a fault, and nothing may move.
"""
from __future__ import annotations

import argparse
import pathlib
import re
import sys

VERSION_TAG = re.compile(r"v(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)(-[0-9A-Za-z.]+)?")
MAY_NOT_MOVE = 3


def parse(tag: str) -> tuple[tuple[int, int, int], bool]:
    """The version's numbers, and whether it is a pre-release."""
    match = VERSION_TAG.fullmatch(tag)
    if match is None:
        raise ValueError(f"{tag!r} is not a version tag (vX.Y.Z or vX.Y.Z-rc1)")
    return (int(match[1]), int(match[2]), int(match[3])), match[4] is not None


def highest(tags: list[str]) -> str | None:
    """The highest version that is not a pre-release."""
    stable = [tag for tag in tags if VERSION_TAG.fullmatch(tag) and not parse(tag)[1]]
    return max(stable, key=parse, default=None)


def may_move(tag: str, tags: list[str]) -> bool:
    parse(tag)
    if tag not in tags:
        raise ValueError(f"{tag} is not among the {len(tags)} tags read")
    return tag == highest(tags)


def main() -> int:
    parser = argparse.ArgumentParser(description=__doc__.splitlines()[0])
    parser.add_argument("--tag", required=True)
    parser.add_argument("--tags-from", type=pathlib.Path, required=True, help="a file with one tag per line")
    args = parser.parse_args()
    try:
        tags = args.tags_from.read_text(encoding="utf-8").splitlines()
        allowed = may_move(args.tag, tags)
    except (OSError, ValueError) as exc:
        print(f"release-channel: FAIL: {exc}", file=sys.stderr)
        return 1
    if allowed:
        print(f"release-channel: {args.tag} is the highest version")
        return 0
    if parse(args.tag)[1]:
        print(f"release-channel: {args.tag} is a pre-release: `release` stays")
    else:
        # Shown on the run's page: the higher tag may have failed its own release.
        print(f"::warning::{args.tag} is below {highest(tags)}: `release` and GitHub's Latest stay without it")
    return MAY_NOT_MOVE


if __name__ == "__main__":
    raise SystemExit(main())
