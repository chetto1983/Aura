import { expect, test, type Page } from '@playwright/test';
import { gotoAuthenticated } from './auth';
import { installCalmPrismFixture } from './support/calmPrismFixture';
import { boxOf, json, NARROW, PHONE, thread } from './support/phoneFrame';

// The main chat never ends: it opens on its last turns, and the rest comes on the way up without
// moving what is being read. Real layout, which the vitest suites do not have.

test.use({ timezoneId: 'Europe/Rome' });

const MAIN = 'main-1';
const TURNS = 300;
const chat = {
  ID: MAIN,
  Title: 'Aura',
  TitleSet: true,
  Status: 'active',
  Kind: 'main',
  CreatedAt: '2026-01-01T00:00:00Z',
  last_seq: TURNS,
};
// The fixture's clock stands at 14:00 of 16 July in Rome. Forty turns a day, two minutes apart,
// from 9:00; the last twenty from 13:00.
const storedAt = (seq: number) => {
  const back = TURNS - seq;
  const day = 16 - Math.floor(back / 40);
  const minutes = (39 - (back % 40)) * 2 + (back < 20 ? 200 : 0);
  return new Date(Date.UTC(2026, 6, day, 7, minutes)).toISOString();
};
const turn = (seq: number) => ({
  id: `msg-${String(seq)}`,
  parentId: seq === 1 ? null : `msg-${String(seq - 1)}`,
  role: seq % 2 === 1 ? 'user' : 'assistant',
  content: `Turn ${String(seq)}. ${'A few words more. '.repeat((seq * 7) % 23)}`,
  createdAt: storedAt(seq),
});

/** The answer 242 worked for its words: two calls, each with its result. */
const rows = (seq: number) => {
  const message = turn(seq);
  if (seq !== 242) return [message];
  const calls = ['a', 'b'].map((id) => ({
    id,
    type: 'function',
    function: { name: 'web_search', arguments: '{"query":"q"}' },
  }));
  const results = calls.map(({ id }) => ({
    id: `${message.id}-${id}`,
    parentId: message.id,
    role: 'tool',
    toolCallId: id,
    content: 'ok',
    createdAt: message.createdAt,
  }));
  return [{ ...message, toolCalls: calls }, ...results];
};

/** Opens Aura on a long main chat. `hold` keeps the parts after the first waiting. */
async function openMain(page: Page, hold: { wait?: Promise<void>; fail?: boolean } = {}) {
  await page.route('**/api/**', (route) => route.fulfill({ status: 404 }));
  await installCalmPrismFixture(page, 'light', false, false);
  await page.route('**/api/me', (route) =>
    route.fulfill(json({ identity_id: 'operator', capabilities: ['identity.create'] })),
  );
  await page.route('**/api/conversations*', (route) => route.fulfill(json([chat])));
  await page.route(`**/api/conversations/${MAIN}`, (route) => route.fulfill(json(chat)));
  await page.route('**/api/approvals', (route) => route.fulfill(json([])));
  const asked: string[] = [];
  await page.route('**/threads/*/messages*', async (route) => {
    const { search, searchParams } = new URL(route.request().url());
    asked.push(search);
    if (asked.length > 1) await hold.wait;
    if (asked.length > 1 && hold.fail === true) {
      await route.fulfill({ status: 500 });
      return;
    }
    const end = Number(searchParams.get('before') ?? TURNS + 1);
    const cut = Number(searchParams.get('from') ?? Math.max(1, end - 60));
    const first = cut % 2 === 1 ? cut : cut - 1;
    const messages = Array.from({ length: end - first }, (_, i) => rows(first + i)).flat();
    const body = { type: 'MESSAGES_SNAPSHOT', messages, firstSeq: first, earlier: first > 1 };
    await route.fulfill(json(body));
  });
  await gotoAuthenticated(page, '/');
  await expect(page.getByText(`Turn ${String(TURNS)}.`)).toBeInViewport();
  return asked;
}

const scrollTo = (page: Page, top: number) =>
  thread(page).evaluate((element, to) => {
    element.scrollTop = to;
  }, top);
const said = (page: Page, seq: number) => page.getByText(`Turn ${String(seq)}.`);

for (const size of [PHONE, NARROW, { width: 1440, height: 800 }]) {
  test(`brings the part before without moving what is read, ${String(size.width)} px`, async ({
    page,
  }) => {
    await page.setViewportSize(size);
    let go: () => void = () => undefined;
    const wait = new Promise<void>((resolve) => {
      go = resolve;
    });
    const asked = await openMain(page, { wait });
    expect(asked).toEqual(['?turns=60']);

    await scrollTo(page, 30);
    await expect(page.getByText('Loading earlier messages…')).toBeVisible();
    const before = await boxOf(said(page, 241));
    go();
    await expect(said(page, 181)).toBeAttached();
    // A scroller stops at whole pixels.
    expect(Math.abs((await boxOf(said(page, 241))).y - before.y)).toBeLessThan(1);
    expect(asked).toEqual(['?turns=60', '?before=241&turns=60']);
    const wide = await thread(page).evaluate((el) => el.scrollWidth - el.clientWidth);
    expect(wide).toBe(0);
  });
}

test('keeps open the work the reader opened, and in its place', async ({ page }) => {
  await page.setViewportSize({ width: 1440, height: 800 });
  let go: () => void = () => undefined;
  const wait = new Promise<void>((resolve) => {
    go = resolve;
  });
  await openMain(page, { wait });
  await scrollTo(page, 30);
  await expect(page.getByText('Loading earlier messages…')).toBeVisible();
  const work = page.getByTestId('work-line').getByRole('button');
  await work.click();
  await expect(work).toHaveAttribute('aria-expanded', 'true');
  const before = await boxOf(said(page, 243));
  go();
  await expect(said(page, 181)).toBeAttached();
  await expect(work).toHaveAttribute('aria-expanded', 'true');
  expect(Math.abs((await boxOf(said(page, 243))).y - before.y)).toBeLessThan(1);
});

test('offers to try again, in a button a finger can hit', async ({ page }) => {
  await page.setViewportSize(NARROW);
  const hold = { fail: true };
  await openMain(page, hold);
  await scrollTo(page, 0);
  const again = page.getByRole('button', { name: 'Try loading earlier messages again' });
  const box = await boxOf(again);
  expect(box.height).toBeGreaterThanOrEqual(44);
  expect(box.x).toBeGreaterThanOrEqual(0);
  expect(box.x + box.width).toBeLessThanOrEqual(NARROW.width);
  hold.fail = false;
  await again.click();
  await expect(said(page, 181)).toBeAttached();
});

test('reaches the first message on the way up, each part once', async ({ page }) => {
  await page.setViewportSize(PHONE);
  const asked = await openMain(page);
  for (const first of [181, 121, 61, 1]) {
    await scrollTo(page, 0);
    await expect(said(page, first)).toBeAttached();
  }
  await scrollTo(page, 0);
  await expect(said(page, 1)).toBeInViewport();
  expect(asked).toHaveLength(5);
  await expect(page.locator('[data-message-id]')).toHaveCount(TURNS);
});

test('writes the time where a moment begins, and nowhere else', async ({ page }) => {
  await page.setViewportSize(PHONE);
  await openMain(page);
  const lines = thread(page).locator('time');
  await expect(lines).toHaveCount(2);
  await expect(lines.nth(0).locator('[aria-hidden]')).toHaveText('9:00 AM');
  await expect(lines.nth(1).locator('[aria-hidden]')).toHaveText('1:00 PM');
});
