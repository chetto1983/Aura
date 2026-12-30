import { expect, test, type Locator, type Page } from '@playwright/test';
import { installCalmPrismFixture, openCalmPrism } from './support/calmPrismFixture';

// The sheet of a running job, in a browser that lays it out: the dialog on a desktop, the drawer
// on a phone.

const TITLE = 'Three mini PCs compared';
// The longest a job's title gets.
const LONG_TITLE = 'Compare three quiet mini PCs under 400 euro with two LAN ports';
const STATUSES = '/api/conversations/conv-job/swarm/events';
const STEPS = `${STATUSES}?child=w1-feedbeef`;

const job = {
  at: '2026-07-16T11:00:00Z',
  kind: 'job',
  id: 'f-0123456789abcdef',
  title: TITLE,
  status: 'running',
  conversationId: 'conv-job',
  children: ['w1-feedbeef'],
};

interface Frame {
  readonly type: string;
  readonly [key: string]: unknown;
}

type Streams = typeof globalThis & { jobStreams: Map<string, EventTarget> };

/** The job's two streams are held open in the page, so that a step can arrive on demand. */
async function holdStreams(page: Page) {
  await page.addInitScript((statuses) => {
    const streams = new Map<string, EventTarget>();
    const Native = window.EventSource;
    class Held extends EventTarget {
      private readonly at: string;
      constructor(url: string) {
        super();
        this.at = url;
        streams.set(url, this);
      }
      close() {
        streams.delete(this.at);
      }
    }
    (globalThis as Streams).jobStreams = streams;
    window.EventSource = new Proxy(Native, {
      construct: (target, [url, init]: [string | URL, EventSourceInit?]) =>
        String(url).startsWith(statuses) ? new Held(String(url)) : new target(url, init),
    });
  }, STATUSES);
}

async function push(page: Page, url: string, frames: readonly Frame[]) {
  await page.waitForFunction((at) => (globalThis as Streams).jobStreams.has(at), url);
  await page.evaluate(
    ([at, sent]) => {
      const stream = (globalThis as Streams).jobStreams.get(at);
      for (const frame of sent) {
        stream?.dispatchEvent(new MessageEvent(frame.type, { data: JSON.stringify(frame) }));
      }
    },
    [url, frames] as const,
  );
}

const step = (n: number): Frame[] => [
  { type: 'TOOL_CALL_START', toolCallId: `c${String(n)}`, toolCallName: 'web_search' },
  {
    type: 'TOOL_CALL_ARGS',
    toolCallId: `c${String(n)}`,
    delta: JSON.stringify({ query: `quiet mini PC under 400 euro with two ports, ${String(n)}` }),
  },
];

/** How far the body that scrolls the steps is from its top and from its end. */
function position(page: Page) {
  return page
    .getByRole('dialog')
    .last()
    .evaluate((dialog) => {
      let body = dialog.querySelector('ol')?.parentElement ?? null;
      while (body !== null && !['auto', 'scroll'].includes(getComputedStyle(body).overflowY)) {
        body = body.parentElement;
      }
      if (body === null) throw new Error('the steps are in no scrolling body');
      return {
        top: body.scrollTop,
        left: body.scrollHeight - body.scrollTop - body.clientHeight,
      };
    });
}

/** The job's sheet, open on a running worker. */
async function openJob(page: Page, title: string) {
  await holdStreams(page);
  await installCalmPrismFixture(page, 'dark', false, false);
  await page.route('**/api/activity', (route) =>
    route.fulfill({
      contentType: 'application/json',
      body: JSON.stringify({
        timeZone: 'UTC',
        upcoming: [],
        days: [
          {
            date: '2026-07-16',
            rows: [{ ...job, title }],
            omitted: 0,
            approvals: [],
            approvalsOmitted: 0,
          },
        ],
      }),
    }),
  );
  await openCalmPrism(page, false, false);

  const row = page.getByRole('button', { name: title });
  const activity = page.getByRole('button', { name: 'Activity', exact: true });
  await expect(row.or(activity).first()).toBeVisible({ timeout: 15_000 });
  if (!(await row.isVisible())) await activity.click();
  await row.click();

  const sheet = page.getByRole('dialog', { name: title });
  await push(page, STATUSES, [
    {
      type: 'CUSTOM',
      name: 'aura.swarm.worker',
      value: {
        child_id: 'w1-feedbeef',
        status: 'running',
        last_event_at: '2026-07-16T11:00:00Z',
        events: 1,
        duration_sec: 1,
      },
    },
  ]);
  return sheet;
}

/** Thirty steps, more than any sheet holds. */
async function fill(page: Page, lines: Locator) {
  for (let n = 1; n <= 30; n += 1) await push(page, STEPS, step(n));
  await expect(lines).toHaveCount(30);
  await expect(lines.last()).toBeInViewport();
  await expect.poll(async () => (await position(page)).left).toBeLessThan(1);
}

test('a job’s sheet follows its steps, and leaves a reader who scrolled up', async ({ page }) => {
  const sheet = await openJob(page, TITLE);
  const lines = sheet.getByRole('listitem');
  const name = sheet.getByRole('heading', { name: TITLE });
  const close = sheet.getByRole('button', { name: 'Close', exact: true });
  await fill(page, lines);
  await expect(name).toBeInViewport({ ratio: 1 });
  await expect(close).toBeInViewport({ ratio: 1 });
  await expect(sheet.getByText(/^Running · /)).toBeInViewport({ ratio: 1 });
  // Nothing of the steps shows above them.
  const top = await sheet.evaluate((dialog) => {
    let body = dialog.querySelector('ol')?.parentElement ?? null;
    while (body !== null && !['auto', 'scroll'].includes(getComputedStyle(body).overflowY)) {
      body = body.parentElement;
    }
    const at = body?.getBoundingClientRect();
    if (at === undefined) return 'no scrolling body';
    const hit = document.elementFromPoint(at.left + at.width / 2, at.top + 2);
    return hit?.closest('header') === null ? 'steps' : 'header';
  });
  expect(top).toBe('header');

  // A line that grows with nothing new read keeps the end in view.
  await lines.last().evaluate((line) => {
    line.style.paddingBottom = '3rem';
  });
  await expect.poll(async () => (await position(page)).left).toBeLessThan(1);

  await push(page, STEPS, step(31));
  await expect(lines).toHaveCount(31);
  await expect(lines.last()).toBeInViewport();

  await lines.first().scrollIntoViewIfNeeded();
  const read = await position(page);
  expect(read.left).toBeGreaterThan(100);
  await push(page, STEPS, step(32));
  await expect(lines).toHaveCount(32);
  expect((await position(page)).top).toBe(read.top);
});

test('at 320 px the longest title still leaves room for the steps', async ({ page }) => {
  await page.setViewportSize({ width: 320, height: 568 });
  const sheet = await openJob(page, LONG_TITLE);
  const lines = sheet.getByRole('listitem');
  await fill(page, lines);
  const name = sheet.getByRole('heading', { name: LONG_TITLE });
  await expect(name).toBeInViewport({ ratio: 1 });
  await expect(sheet.getByRole('button', { name: 'Close', exact: true })).toBeInViewport({
    ratio: 1,
  });
  const taken = await name.evaluate((el) =>
    Math.round(el.clientHeight / parseFloat(getComputedStyle(el).lineHeight)),
  );
  expect(taken).toBe(2);
  // Most of the sheet is left to the steps.
  const header = await sheet.locator('header').boundingBox();
  expect(header?.height ?? 568).toBeLessThan(568 / 4);
});
