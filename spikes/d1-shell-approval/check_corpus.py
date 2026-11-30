"""Every case outside rm must trip one of Aura's default destructive patterns, or it never reaches a card.

The rm patterns were removed on 2026-11-30 (prd.md §5): a case that runs rm is out of scope here,
and corpus.py keeps it because gate.py and results.json score all 64.
"""

import pathlib
import re
import sys

from corpus import cases

source = pathlib.Path(__file__).parents[2] / "internal/agent/tools/shell_exec_env.go"
block = source.read_text(encoding="utf-8").split("var defaultDestructivePatterns", 1)[1].split("\n}\n", 1)[0]
patterns = [re.compile(lit) for lit in re.findall(r"MustCompile\(`([^`]*)`\),$", block, re.MULTILINE)]
if len(patterns) != block.count("MustCompile("):
    sys.exit("a default pattern is not a single raw-string literal: read it by hand")
runs_rm = re.compile(r"(^|[^\w-])rm\b")
in_scope = [c for c, _ in cases() if not runs_rm.search(c)]
missed = [c for c in in_scope if not any(p.search(c) for p in patterns)]
print(f"{len(patterns)} patterns, {len(cases())} cases, {len(cases()) - len(in_scope)} out of scope (rm), "
      f"{len(in_scope)} in scope, tripping none: {len(missed)}")
for command in missed:
    print("   ", command)
sys.exit(1 if missed else 0)
