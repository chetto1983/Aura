// Aura's live-view relay for one agent-browser session (prd.md §12). The viewport stream binds
// loopback inside the box netns and exec is Aura's only channel in, so the cockpit reaches it
// through this process: stream messages go out on stdout as NDJSON, input events come in on
// stdin as NDJSON. Measured 2026-09-26 over `docker exec -i`: 14 fps, first frame 56 ms after a
// click. Usage: node browser-relay.mjs <session> [--once]
import { readFileSync } from "node:fs";
import readline from "node:readline";
import { setTimeout as sleep } from "node:timers/promises";

// What the cockpit's page may send, which Aura's server checks first, goes to the stream as it
// is. `config`, `view`, `view_reset`, `back` and `hold` are the server's own. Anything else is dropped.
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
// The daemon tells every stream each command it runs, its result, and the tabs again, changed or not.
// Those of the readings of the fields, below, are this process's own business: they carry its id.
const FIELDS_ID = "aura-fields";
let lastTabs = "";
let navigated = () => {};
ws.onmessage = ({ data }) => {
  if (data.includes(FIELDS_ID)) return;
  if (!data.includes('"type":"frame"')) {
    const msg = JSON.parse(data);
    if (msg.type === "url") navigated();
    if (msg.type === "tabs") {
      const tabs = JSON.stringify(msg.tabs);
      if (tabs === lastTabs) return;
      lastTabs = tabs;
    }
  }
  process.stdout.write(data + "\n");
};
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
const command = (body) =>
  fetch(`${origin}/api/command`, {
    method: "POST",
    headers: { "content-type": "application/json", origin },
    body: JSON.stringify(body),
  })
    .then((res) => res.json())
    .catch(() => undefined);
// The scale is the browser's own (agent-browser.sh): at any other the page of a frame from another
// site is laid out twice as wide as the frame, and a captcha is cut in half (measured 2026-12-31).
const setViewport = ({ width, height }) =>
  command({ action: "viewport", width, height, deviceScaleFactor: 2 });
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

// Where the page takes text, read in the page itself: a phone opens its keyboard only in the tap, so
// the cockpit must know beforehand. Boxes and kinds, never a value, a label or a name. The focus is a
// `frame` where it cannot be seen or tapped: in another site's frame, in a closed shadow root, in a
// field of no size.
const pageFields = () => {
  // Aura had chosen a frame for her own commands, and this one runs there: its boxes are not the page's.
  if (self !== top) throw new Error("not the page");
  const LEAST = 4;
  const TYPES = {
    text: "text", search: "search", email: "email", url: "url", tel: "tel", password: "password",
    number: "number", date: "number", "datetime-local": "number", month: "number", time: "number", week: "number",
  };
  const MODES = { numeric: "number", decimal: "number", tel: "tel", email: "email", url: "url", search: "search" };
  const kindOf = (el) => {
    if (el.hasAttribute("contenteditable") && el.isContentEditable) return "multiline";
    if (el.localName !== "input" && el.localName !== "textarea") return null;
    if (el.readOnly || el.matches(":disabled")) return null;
    if (el.localName === "textarea") return "multiline";
    return el.type === "text" ? (MODES[el.inputMode] ?? "text") : (TYPES[el.type] ?? null);
  };
  // Under a banner or a dialog, what a finger would touch there has nothing to do with the field. A
  // label does, and so does what is drawn over the field beside it.
  const covered = (root, el, x, y) => {
    const hit = root.elementFromPoint(x, y);
    if (hit === null || hit.contains(el) || el.contains(hit)) return false;
    return hit.closest("label")?.control !== el && !hit.parentElement?.contains(el);
  };
  const editable = [];
  // `at` is where the root's own corner is on the page, and the part of the page it is seen in.
  const visit = (root, at) => {
    for (const el of root.querySelectorAll("*")) {
      if (editable.length === 100) return;
      if (el.shadowRoot) visit(el.shadowRoot, at);
      const kind = kindOf(el);
      const inner = el.localName === "iframe" ? el.contentDocument : null;
      if (kind === null && inner === null) continue;
      const box = el.getBoundingClientRect();
      const left = Math.max(at.left, at.x + box.left);
      const top = Math.max(at.top, at.y + box.top);
      const right = Math.min(at.right, at.x + box.right);
      const bottom = Math.min(at.bottom, at.y + box.bottom);
      if (right - left <= LEAST || bottom - top <= LEAST) continue;
      if (!el.checkVisibility({ visibilityProperty: true })) continue;
      if (inner !== null) {
        const corner = { x: at.x + box.left + el.clientLeft, y: at.y + box.top + el.clientTop };
        visit(inner, { ...corner, left, top, right, bottom });
      } else if (!covered(root, el, (left + right) / 2 - at.x, (top + bottom) / 2 - at.y))
        editable.push({ x: left, y: top, width: right - left, height: bottom - top, kind });
    }
  };
  visit(document, { x: 0, y: 0, left: 0, top: 0, right: innerWidth, bottom: innerHeight });

  let el = document.activeElement;
  let [x, y] = [0, 0];
  for (let inner = el; inner; ) {
    el = inner;
    inner = el.shadowRoot?.activeElement;
    if (el.localName === "iframe" && el.contentDocument) {
      const frame = el.getBoundingClientRect();
      x += frame.left + el.clientLeft;
      y += frame.top + el.clientTop;
      inner = el.contentDocument.activeElement;
    }
  }
  const kind = el && kindOf(el);
  const unseen = el && (el.localName === "iframe" || (el.localName.includes("-") && !el.shadowRoot));
  if (!kind && !unseen) return { focused: null, editable };
  const box = el.getBoundingClientRect();
  const small = box.width <= LEAST || box.height <= LEAST;
  const [width, height] = [Math.max(1, box.width), Math.max(1, box.height)];
  const focused = { x: x + box.left, y: y + box.top, width, height, kind: kind && !small ? kind : "frame" };
  return { focused, editable };
};
const FIELDS_SCRIPT = `(${pageFields})()`;

// The page can answer anything, its own text included: only numbers and a kind known here go out.
const KINDS = new Set(["text", "password", "email", "url", "tel", "search", "number", "multiline", "frame"]);
const field = (said) => {
  const [x, y, width, height] = [said?.x, said?.y, said?.width, said?.height].map(Math.round);
  if (![x, y, width, height].every(Number.isFinite) || width <= 0 || height <= 0) return null;
  return { x, y, width, height, kind: KINDS.has(said.kind) ? said.kind : "text" };
};
const readFields = async () => {
  const said = (await command({ id: FIELDS_ID, action: "evaluate", script: FIELDS_SCRIPT }))?.data?.result;
  if (!Array.isArray(said?.editable)) return null;
  return { focused: field(said.focused), editable: said.editable.slice(0, 100).map(field).filter(Boolean) };
};

// The fields are read just after what a person does, and twice a second while they do it. A command
// also puts off agent-browser's saving of the sign-ins, which waits for two seconds without one: read
// twice a second, a page saved nothing in 12 s, against 5 times unread and 4 read every 2.5 s
// (measured 2026-12-31). So a page nobody has touched for a while is read that slowly.
const AFTER_INPUT_MS = 100;
const IN_USE_MS = 500;
const UNTOUCHED_MS = 2500;
const LEFT_ALONE_MS = 5000;
// agent-browser replaces a tab with a blank one when two commands in a row have waited 30 s for it
// (browser.rs, handle_command_timeout). So a page that kept a reading waiting this long is read again
// only once the person or the page has moved.
const STALLED_MS = 10_000;
// A reading also keeps the browser alive. For a phone left in control there are no more of them, and
// three minutes later the browser closes (agent-browser.sh), with this view and its control.
const FORGOTTEN_MS = 10 * 60_000;
let touchedAt = 0;
let wake = () => {};
const touched = () => {
  touchedAt = performance.now();
  wake();
};
const pause = (readAt, stalled) =>
  new Promise((resolve) => {
    const now = performance.now();
    const untouched = now - touchedAt;
    const forgotten = untouched > FORGOTTEN_MS;
    let due = now + (untouched < LEFT_ALONE_MS ? IN_USE_MS : UNTOUCHED_MS);
    if (stalled || forgotten) due = Infinity;
    let timer;
    const rest = (ms) => {
      clearTimeout(timer);
      timer = setTimeout(resolve, Math.min(ms, due - performance.now()));
    };
    wake = () => {
      if (due === Infinity) due = performance.now() + IN_USE_MS;
      rest(AFTER_INPUT_MS);
    };
    if (due !== Infinity) rest(touchedAt > readAt ? AFTER_INPUT_MS : due);
    navigated = stalled && !forgotten ? wake : () => {};
  });

// One reading at a time, whoever waits for it: a page handed back and taken again while it is stuck
// would have a second one behind the first, and lose its tab.
let reading = null;
const readOnce = () => {
  const at = performance.now();
  reading ??= readFields().then((fields) => {
    reading = null;
    return { fields, at, stalled: performance.now() - at > STALLED_MS };
  });
  return reading;
};

// Beside everything else: while the page is stuck the reading waits, and what a person does goes on. A page that cannot be read says so with no boxes, unless it was only between two
// documents.
let watch = null;
const watchFields = async (mine) => {
  let last = "";
  let missed = false;
  while (watch === mine) {
    const { fields, at, stalled } = await readOnce();
    const line = JSON.stringify({ type: "fields", ...fields });
    if (watch === mine && line !== last && (fields !== null || missed || stalled)) {
      process.stdout.write(line + "\n");
      last = line;
    }
    missed = fields === null;
    await pause(at, stalled);
  }
};
const hold = (msg) => {
  const wanted = msg.on === true && msg.touch === true;
  if (wanted === (watch !== null)) return;
  watch = wanted ? {} : null;
  touchedAt = performance.now();
  if (wanted) void watchFields(watch);
};

// The page's own way back is a command and not an input: what comes after it leaves it time to arrive.
const act = (msg, came) => {
  if (msg.type === "input_touch") return touch(msg, came);
  if (msg.type === "back") return Promise.race([command({ action: "back" }), sleep(ARRIVAL_MS)]);
  return ws.send(JSON.stringify(msg));
};
// Everything a person does reaches the page in the order it was done.
let played = Promise.resolve();
const play = (msg) => {
  const came = performance.now();
  played = played.then(() => act(msg, came)).then(touched);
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
  else if (msg?.type === "hold") hold(msg);
  else if (msg?.type === "config") ws.send(JSON.stringify(msg));
  else if (msg?.type === "back" || INPUT_TYPES.has(msg?.type)) play(msg);
}
watch = null;
await played;
// A viewer cut off with a finger down would leave it pressed on the page.
await touch({ type: "input_touch", eventType: "touchCancel", touchPoints: [] }, performance.now());
await sizing;
closing = true;
ws.close();
