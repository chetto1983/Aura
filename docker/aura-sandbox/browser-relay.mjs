// Aura's live-view relay for one agent-browser session (prd.md §12). The viewport stream binds
// loopback inside the box netns and exec is Aura's only channel in, so the cockpit reaches it
// through this process: stream messages go out on stdout as NDJSON, input events come in on
// stdin as NDJSON. Measured 2026-09-26 over `docker exec -i`: 14 fps, first frame 56 ms after a
// click. Usage: node browser-relay.mjs <session> [--once]
import { readFileSync } from "node:fs";
import readline from "node:readline";
import { setTimeout as sleep } from "node:timers/promises";

// What the cockpit's page may send, which Aura's server checks first, goes to the stream as it
// is. `config`, `view` and `view_reset` are the server's own. Anything else is dropped.
const INPUT_TYPES = new Set(["input_mouse", "input_keyboard", "input_touch"]);
// The page's size when no view asks for another: agent-browser's own at launch, whose frames
// measured 1280x577 (2026-09-26).
const OWN_SIZE = { width: 1280, height: 577 };
const fail = (reason) => {
  process.stdout.write(JSON.stringify({ type: "relay_error", reason }) + "\n");
  process.exit(2);
};

const session = process.argv[2] ?? "";
if (!/^[A-Za-z0-9_-]{1,48}$/.test(session)) fail("invalid_session");
let port;
try {
  port = readFileSync(`${process.env.AURA_AGENT_BROWSER_HOME}/.agent-browser/${session}.stream`, "utf8").trim();
} catch {
  fail("no_such_session");
}
if (!/^\d{1,5}$/.test(port)) fail("no_stream_port");

// --once prints one frame and ends, for the chat card's picture: a second client of the stream,
// which leaves an open view and its rate alone. With no view open, the stream first hands a new
// client the last frame it ever had, of a page long gone, and only then starts casting the screen
// (measured 2026-12-31: its status says screencasting false, the old frame, true, the page's). So
// the frame taken is one that comes while the stream says it is casting.
if (process.argv[3] === "--once") {
  const one = new WebSocket(`ws://127.0.0.1:${port}`);
  one.onerror = () => fail("stream_unreachable");
  one.onclose = () => fail("stream_closed");
  let casting = false;
  one.onmessage = ({ data }) => {
    const msg = JSON.parse(data);
    if (msg.type === "status") casting = msg.screencasting === true;
    if (msg.type !== "frame" || !casting) return;
    // One line only: a page that repaints sends its next frame before this one is written.
    one.onmessage = one.onerror = one.onclose = null;
    process.stdout.write(data + "\n", () => process.exit(0));
  };
  await sleep(2500);
  // The browser is there and gave no frame: not the exit that says it is closed.
  process.exit(1);
}

// The rate of a viewer that asks for no size, from its first frame; `config` changes it.
const ws = new WebSocket(`ws://127.0.0.1:${port}/?maxFps=30`);
// Closing the socket on stdin EOF also fires onerror; only an unrequested failure is an error.
// A stream that goes away once open (the agent closed its browser) fires error before close,
// measured on Node 24.16 on 2026-12-18: that error is the browser closing, not one never reached.
let closing = false;
let opened = false;
ws.onerror = () => closing || fail(opened ? "stream_closed" : "stream_unreachable");
ws.onclose = () => (closing ? process.exit(0) : fail("stream_closed"));
ws.onmessage = (ev) => process.stdout.write(ev.data + "\n");
await new Promise((resolve) => {
  ws.onopen = () => {
    opened = true;
    resolve();
  };
});

// The daemon takes commands only from its own origin (its docs, streaming.mdx, "HTTP endpoints") and
// runs them one at a time, in the order they arrive. Its reply comes once the command has run, which
// is after whatever Aura is waiting for on the page: a size only leaves room for the one before it to
// arrive, so that a view that closes meanwhile still leaves the page its own size. A failure is
// dropped: the page keeps the size it has.
const ARRIVAL_MS = 100;
const origin = `http://127.0.0.1:${port}`;
const setViewport = ({ width, height }) =>
  fetch(`${origin}/api/command`, {
    method: "POST",
    headers: { "content-type": "application/json", origin },
    body: JSON.stringify({ action: "viewport", width, height, deviceScaleFactor: 1 }),
  })
    .then((res) => res.arrayBuffer())
    .catch(() => undefined);
let wanted = null;
let sizing = null;
const sendSizes = async () => {
  while (wanted !== null) {
    const size = wanted;
    wanted = null;
    await Promise.race([setViewport(size), sleep(ARRIVAL_MS)]);
  }
  sizing = null;
};
const resize = (size) => {
  wanted = size;
  sizing ??= sendSizes();
};

// A finger's moves arrive one per round trip of its phone, each with the time the finger took for it
// (`took`). Sent on as they come, Chrome sees a finger that jumps and stands still, and the page
// stops dead when it lifts: with a round trip of 60 ms no scroll kept its momentum (measured
// 2026-12-31). So a move is played over the time it took, and an end comes as long after the last
// move as it did on the phone. A move that finds the one before it still playing makes up for half of
// the delay, so that a drag comes back under its finger.
const STEP_MS = 16;
const LONGEST_MS = 200;
let finger = { points: [], due: 0 };
const until = (time) => sleep(Math.max(0, time - performance.now()));
const isPoint = (point) => Number.isFinite(point?.x) && Number.isFinite(point?.y);
const touch = async ({ took, ...msg }, came) => {
  const points = msg.touchPoints;
  if (!Array.isArray(points) || !points.every(isPoint)) return;
  if (points.length === 0 && finger.points.length === 0) return;
  const pace = Math.min(Math.max(0, Number(took) || 0), LONGEST_MS);
  const from = Math.max(finger.due, came);
  let due = from;
  if (msg.eventType === "touchMove" && points.length === finger.points.length) {
    due = Math.max(from, came + pace + (from - came) / 2);
    const steps = Math.ceil((due - from) / STEP_MS);
    for (let step = 1; step < steps; step += 1) {
      const part = (start, end) => start + ((end - start) * step) / steps;
      await until(part(from, due));
      const touchPoints = points.map((to, i) => ({
        ...to,
        x: part(finger.points[i].x, to.x),
        y: part(finger.points[i].y, to.y),
      }));
      ws.send(JSON.stringify({ ...msg, touchPoints }));
    }
  } else if (points.length === 0) due = Math.max(finger.due + pace, came);
  await until(due);
  ws.send(JSON.stringify(msg));
  finger = { points, due };
};

// Everything a person does reaches the page in the order it was done.
let played = Promise.resolve();
const play = (msg) => {
  const came = performance.now();
  played = played.then(() => (msg.type === "input_touch" ? touch(msg, came) : ws.send(JSON.stringify(msg))));
};

for await (const line of readline.createInterface({ input: process.stdin })) {
  let msg;
  try {
    msg = JSON.parse(line);
  } catch {
    continue;
  }
  if (msg?.type === "view") resize(msg);
  else if (msg?.type === "view_reset") resize(OWN_SIZE);
  else if (msg?.type === "config") ws.send(JSON.stringify(msg));
  else if (INPUT_TYPES.has(msg?.type)) play(msg);
}
await played;
// A viewer cut off with a finger down would leave it pressed on the page.
await touch({ type: "input_touch", eventType: "touchCancel", touchPoints: [] }, performance.now());
await sizing;
closing = true;
ws.close();
