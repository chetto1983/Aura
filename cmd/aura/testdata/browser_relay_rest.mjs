// Runs in the browser box: the image's own relay with its two long times made short, beside a second
// viewer of the same stream that sees every command the daemon runs. Prints what it counted.
import { spawn } from "node:child_process";
import { readFileSync, writeFileSync } from "node:fs";
import readline from "node:readline";
import { setTimeout as sleep } from "node:timers/promises";

const session = process.argv[2];
let source = readFileSync("/usr/local/lib/aura/browser-relay.mjs", "utf8");
for (const [long, short] of [
  ["const STALLED_MS = 10_000;", "const STALLED_MS = 1000;"],
  ["const FORGOTTEN_MS = 10 * 60_000;", "const FORGOTTEN_MS = 6000;"],
]) {
  if (!source.includes(long)) throw new Error(`the relay has no "${long}"`);
  source = source.replace(long, short);
}
writeFileSync("/tmp/relay.mjs", source);

const port = readFileSync(`${process.env.AURA_AGENT_BROWSER_HOME}/.agent-browser/${session}.stream`, "utf8").trim();
let reads = 0;
let tabsTold = 0;
const other = new WebSocket(`ws://127.0.0.1:${port}/?maxFps=1`);
other.onmessage = (ev) => {
  const msg = JSON.parse(ev.data);
  if (msg.type === "command" && msg.id === "aura-fields") reads += 1;
  if (msg.type === "tabs") tabsTold += 1;
};
await new Promise((resolve) => (other.onopen = resolve));

const relay = spawn("node", ["/tmp/relay.mjs", session], { stdio: ["pipe", "pipe", "inherit"] });
const tabs = [];
readline.createInterface({ input: relay.stdout }).on("line", (line) => {
  const msg = JSON.parse(line);
  if (msg.type === "tabs") tabs.push(JSON.stringify(msg.tabs));
});
const say = (msg) => relay.stdin.write(JSON.stringify(msg) + "\n");
const key = () => say({ type: "input_keyboard", eventType: "keyUp", key: "Shift" });
const agent = (...args) =>
  new Promise((resolve) => spawn("agent-browser", ["--session", session, ...args]).on("close", resolve));
const readsIn = async (ms) => {
  const before = reads;
  await sleep(ms);
  return reads - before;
};
// The daemon runs one command at a time: a reading behind this one takes as long.
const stall = async () => {
  await agent("wait", "1800");
  await sleep(300);
};

const seen = {};
await sleep(300);
say({ type: "hold", on: true, touch: true });
seen.held = await readsIn(1200);
await stall();
seen.stalled = await readsIn(1200);
key();
seen.stalledThenKey = await readsIn(1200);
await stall();
await agent("open", "data:text/html,<input>next");
seen.stalledThenPage = await readsIn(1200);
// Handed back and taken again, twice, behind a page that is stuck.
key();
const stuck = agent("wait", "1800");
await sleep(700);
for (const on of [false, true, false, true]) {
  say({ type: "hold", on, touch: true });
  await sleep(50);
}
const before = reads;
await stuck;
await sleep(300);
seen.retaken = reads - before;
key();
await sleep(10_000);
seen.forgotten = await readsIn(3000);
await agent("open", "data:text/html,<input>again");
seen.forgottenThenPage = await readsIn(3000);
key();
seen.forgottenThenKey = await readsIn(1200);
seen.tabsTwice = tabs.filter((said, i) => said === tabs[i - 1]).length;
seen.tabs = tabs.length;
seen.tabsTold = tabsTold;
relay.stdin.end();
process.stdout.write(JSON.stringify(seen) + "\n");
process.exit(0);
