"""Every case must trip one of Aura's default destructive patterns, or it never reaches a card."""

import pathlib
import re
import sys

from corpus import cases

source = pathlib.Path(__file__).parents[2] / "internal/agent/tools/shell_exec_env.go"
text = source.read_text(encoding="utf-8")
block = text.split("var defaultDestructivePatterns", 1)[1].split("\n}\n", 1)[0]
# A pattern is Go string literals and the raw-string constants of the file, joined by +.
consts = dict(re.findall(r"^\s*(\w+)\s*=\s*`([^`]*)`\s*$", text, re.MULTILINE))


def resolve(expr):
    return "".join(lit if lit else consts[name] for lit, name in re.findall(r"`([^`]*)`|(\w+)", expr))


patterns = [re.compile(resolve(e)) for e in re.findall(r"MustCompile\((.*)\),$", block, re.MULTILINE)]
missed = [c for c, _ in cases() if not any(p.search(c) for p in patterns)]
print(f"{len(patterns)} patterns, {len(cases())} cases, tripping none: {len(missed)}")
for command in missed:
    print("   ", command)
sys.exit(1 if missed else 0)
