import { expect, test, type Page } from '@playwright/test';
import { installCalmPrismFixture, openCalmPrism } from './support/calmPrismFixture';

// The sheet of a running job, in a browser that lays it out: the dialog on a desktop, the drawer
// on a phone.

const TITLE = 'Three mini PCs compared';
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
  return page.getByRole('dialog', { name: TITLE }).evaluate((dialog) => {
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

test('a job’s sheet follows its steps, and leaves a reader who scrolled up', async ({ page }) => {
  await holdStreams(page);
  await installCalmPrismFixture(page, 'dark', false, false);
  await page.route('**/api/activity', (route) =>
    route.fulfill({
      contentType: 'application/json',
      body: JSON.stringify({
        timeZone: 'UTC',
        upcoming: [],
        days: [{ date: '2026-07-16', rows: [job], omitted: 0, approvals: [], approvalsOmitted: 0 }],
      }),
    }),
  );
  await openCalmPrism(page, false, false);

  const row = page.getByRole('button', { name: TITLE });
  const activity = page.getByRole('button', { name: 'Activity', exact: true });
  await expect(row.or(activity).first()).toBeVisible({ timeout: 15_000 });
  if (!(await row.isVisible())) await activity.click();
  await row.click();

  const sheet = page.getByRole('dialog', { name: TITLE });
  const lines = sheet.getByRole('listitem');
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
  for (let n = 1; n <= 30; n += 1) await push(page, STEPS, step(n));
  await expect(lines).toHaveCount(30);
  await expect(lines.last()).toBeInViewport();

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
