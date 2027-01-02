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


def may_move(tag: str, tags: list[str]) -> bool:
    version, prerelease = parse(tag)
    if tag not in tags:
        raise ValueError(f"{tag} is not among the {len(tags)} tags read")
    if prerelease:
        return False
    others = [parse(other) for other in tags if VERSION_TAG.fullmatch(other)]
    return version == max(numbers for numbers, pre in others if not pre)


def main() -> int:
    parser = argparse.ArgumentParser(description=__doc__.splitlines()[0])
    parser.add_argument("--tag", required=True)
    parser.add_argument("--tags-from", type=pathlib.Path, required=True, help="a file with one tag per line")
    args = parser.parse_args()
    try:
        allowed = may_move(args.tag, args.tags_from.read_text(encoding="utf-8").splitlines())
    except (OSError, ValueError) as exc:
        print(f"release-channel: FAIL: {exc}", file=sys.stderr)
        return 1
    if not allowed:
        print(f"release-channel: {args.tag} is a pre-release or not the highest version: `release` stays")
        return MAY_NOT_MOVE
    print(f"release-channel: {args.tag} is the highest version: `release` may move")
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
