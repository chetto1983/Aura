"""Makes the calls of round3.py with headless Claude Code and the Haiku model, a STAND-IN for the person's main chat model:
no tools, no MCP, no settings, from an empty folder. Four at a time; each answer is saved at once, finished ones are skipped.

usage, on the Windows host: python ask_llm.py [--limit N] [--seconds S]"""
import argparse
import concurrent.futures
import json
import os
import pathlib
import shutil
import subprocess
import threading
import time

WORK = pathlib.Path("D:/tmp/documents-fill")
EMPTY = WORK / "empty"
OUT = pathlib.Path(__file__).resolve().parent / "results/round3.jsonl"
LOCK = threading.Lock()


def call(row: dict) -> str:
    command = [shutil.which("claude"), "-p", "--model", "haiku", "--tools", "", "--strict-mcp-config", "--setting-sources", "", "--disable-slash-commands",
               "--no-session-persistence", "--output-format", "json", "--system-prompt", row["system"]]
    environment = {k: v for k, v in os.environ.items() if not k.startswith(("CLAUDE", "ANTHROPIC"))}
    started = time.monotonic()
    done = subprocess.run(command, input=row["prompt"].encode(), capture_output=True, cwd=EMPTY, env=environment, timeout=150)
    if done.returncode:
        return f"{row['key']}: exit {done.returncode}: {(done.stderr or done.stdout)[:300]!r}"
    got = json.loads(done.stdout)
    if got.get("is_error"):
        return f"{row['key']}: {got.get('result')!r}"
    usage = got["usage"]
    saved = {"key": row["key"], "answer": got["result"], "model": ", ".join(got.get("modelUsage", {})), "ms": round((time.monotonic() - started) * 1000),
             "api_ms": got.get("duration_api_ms"), "output_tokens": usage["output_tokens"],
             "input_tokens": usage["input_tokens"] + usage.get("cache_creation_input_tokens", 0) + usage.get("cache_read_input_tokens", 0)}
    with LOCK, OUT.open("a", encoding="utf-8", newline="\n") as sink:
        sink.write(json.dumps(saved, ensure_ascii=False) + "\n")
    return ""


def main():
    args = argparse.ArgumentParser()
    args.add_argument("--limit", type=int, default=1000)
    args.add_argument("--seconds", type=float, default=110)
    args = args.parse_args()
    EMPTY.mkdir(exist_ok=True)
    done = {json.loads(x)["key"] for x in OUT.open(encoding="utf-8")} if OUT.exists() else set()
    todo = [r for r in map(json.loads, (WORK / "llm-requests.jsonl").open(encoding="utf-8")) if r["key"] not in done][:args.limit]
    started, failed, asked = time.monotonic(), [], 0
    with concurrent.futures.ThreadPoolExecutor(4) as pool:
        for k in range(0, len(todo), 4):
            if time.monotonic() - started > args.seconds or len(failed) > 3:
                break
            results = list(pool.map(call, todo[k:k + 4]))
            asked, failed = asked + len(results), failed + [r for r in results if r]
    print("asked", asked, "failed", len(failed), "left", len(todo) - asked + len(failed), *failed[:4], sep="\n  ")


if __name__ == "__main__":
    main()
