"""Every case must trip one of Aura's default destructive patterns, or it never reaches a card."""

import pathlib
import re
import sys

from corpus import cases

source = pathlib.Path(__file__).parents[2] / "internal/agent/tools/shell_exec_env.go"
block = source.read_text(encoding="utf-8").split("var defaultDestructivePatterns", 1)[1].split("\n}\n", 1)[0]
patterns = [re.compile(p) for p in re.findall(r"MustCompile\(`([^`]*)`\)", block)]
missed = [c for c, _ in cases() if not any(p.search(c) for p in patterns)]
print(f"{len(patterns)} patterns, {len(cases())} cases, tripping none: {len(missed)}")
for command in missed:
    print("   ", command)
sys.exit(1 if missed else 0)
