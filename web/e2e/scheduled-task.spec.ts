import { expect, test, type Page } from '@playwright/test';
import { installCalmPrismFixture, openCalmPrism } from './support/calmPrismFixture';
import { boxOf, json, NARROW, PHONE } from './support/phoneFrame';

// A scheduled task's card and its sheet. jsdom has no layout: where the sheet stands, what a
// thumb can hit and which layer a key closes are asked here.

const ID = '01a2b809-0ae9-70f3-a2ca-7c2534206164';
const NAME = 'Water the basil on the balcony before the heat of the afternoon';

const call = {
  id: 'schedule-1',
  type: 'function',
  function: { name: 'task', arguments: '{"action":"schedule"}' },
  display: {
    type: 'scheduled_task',
    tool_call_id: 'schedule-1',
    scheduled_task: { taskId: ID, name: NAME, kind: 'reminder' },
  },
};

const TASK = {
  ID,
  Kind: 'reminder',
  ScheduleKind: 'cron',
  CronExpr: '51 8 * * *',
  EveryMinutes: 0,
  RunAt: '0001-01-01T00:00:00Z',
  TZ: 'Europe/Rome',
  StepBudget: 0,
  Status: 'active',
  NextRunAt: '2026-07-17T06:51:00Z',
  NotifyRoute: 'stdout',
  CreatedAt: '2026-07-16T06:00:00Z',
  UpdatedAt: '2026-07-16T06:00:00Z',
  Payload: { title: NAME, text: 'water the basil' },
  ConsecutiveFailures: 0,
};

async function open(page: Page, title = NAME) {
  let tasks = [{ ...TASK, Payload: { ...TASK.Payload, title } }];
  const sent: string[] = [];
  await installCalmPrismFixture(page, 'dark', false, false);
  await page.route('**/threads/*/messages*', (route) =>
    route.fulfill(
      json({
        type: 'MESSAGES_SNAPSHOT',
        messages: [
          { id: 'msg-1', role: 'user', content: 'Remind me to water the basil every morning.' },
          { id: 'msg-2', role: 'assistant', content: '', toolCalls: [call] },
          { id: 'msg-3', role: 'tool', toolCallId: 'schedule-1', content: 'scheduled' },
          { id: 'msg-4', role: 'assistant', content: 'Done, every morning at 8:51.' },
        ],
      }),
    ),
  );
  await page.route('**/api/activity', (route) =>
    route.fulfill(json({ timeZone: 'Europe/Rome', upcoming: tasks, days: [] })),
  );
  await page.route('**/api/governance/scheduler**', (route) => {
    const { pathname } = new URL(route.request().url());
    const method = route.request().method();
    const verb = pathname.split('/')[5] ?? '';
    if (method === 'GET' && verb === 'runs') {
      const runs = Array.from({ length: 6 }, (_, i) => ({
        ID: `run-${String(i)}`,
        TaskID: ID,
        Status: 'completed',
        StartedAt: `2026-07-${String(15 - i)}T06:51:00Z`,
      }));
      return route.fulfill(json({ runs }));
    }
    if (method === 'GET') return route.fulfill(json({ tasks }));
    sent.push(`${method} ${verb}`.trim());
    if (method === 'DELETE') tasks = [];
    if (verb === 'pause') tasks = tasks.map((task) => ({ ...task, Status: 'paused' }));
    return route.fulfill(json({ status: 'ok' }));
  });
  await openCalmPrism(page, false, false);
  await expect(page.getByText('Done, every morning at 8:51.')).toBeVisible({ timeout: 15_000 });
  return sent;
}

const opener = (page: Page) => page.getByRole('button', { name: 'View scheduled task' });
const sheet = (page: Page) => page.getByRole('dialog', { name: NAME });

// The dialog under a new one lets go of Escape a moment after the new one has the focus: two
// frames, which no hand is faster than.
const twoFrames = (page: Page) =>
  page.evaluate(
    () =>
      new Promise((done) => {
        requestAnimationFrame(() => requestAnimationFrame(done));
      }),
  );

const overflow = (page: Page) =>
  page.evaluate(() => document.documentElement.scrollWidth - window.innerWidth);

test('the card opens the task, which is paused, run and deleted', async ({ page, isMobile }) => {
  const sent = await open(page);
  const card = page.getByRole('article', { name: NAME });
  await expect(card).toContainText('Scheduled task');
  expect((await boxOf(opener(page))).height).toBeGreaterThanOrEqual(44);

  await opener(page).click();
  await expect(sheet(page)).toContainText('Every day at 08:51');
  await expect(sheet(page).getByRole('listitem')).toHaveCount(5);
  const viewport = page.viewportSize();
  if (viewport === null) throw new Error('no viewport');
  await expect
    .poll(async () => {
      const box = await boxOf(sheet(page));
      // From the bottom on a phone, in the middle of the page elsewhere.
      return Math.round(isMobile ? viewport.height - box.y - box.height : box.y + box.height / 2);
    })
    .toBe(isMobile ? 0 : Math.round(viewport.height / 2));

  await sheet(page).getByRole('button', { name: 'Run now' }).click();
  await expect.poll(() => sent).toEqual(['POST run']);
  await sheet(page).getByRole('switch', { name: 'On' }).click();
  await expect(sheet(page).getByRole('switch', { name: 'On' })).not.toBeChecked();

  await sheet(page).getByRole('button', { name: 'Delete' }).click();
  const ask = page.getByRole('dialog', { name: `Delete “${NAME}”?` });
  await expect(ask.getByRole('button', { name: 'Keep' })).toBeFocused();
  await twoFrames(page);
  await page.keyboard.press('Escape');
  await expect(ask).toHaveCount(0);
  await expect(sheet(page)).toBeVisible();
  await sheet(page).getByRole('button', { name: 'Delete' }).click();
  await ask.getByRole('button', { name: 'Delete' }).click();
  // While it fades out it still takes Escape, which is pressed below to close the sheet.
  await expect(ask).toHaveCount(0);
  await expect(sheet(page)).toContainText('Deleted');
  await expect(sheet(page).getByRole('switch')).toHaveCount(0);
  expect(sent).toEqual(['POST run', 'POST pause', 'DELETE']);

  await page.keyboard.press('Escape');
  await expect(sheet(page)).toHaveCount(0);
  await expect(opener(page)).toBeFocused();
});

test('the card is small on a computer, keeps the column on a phone, and its button is filled', async ({
  page,
  isMobile,
}) => {
  await open(page);
  const card = page.getByRole('article', { name: NAME });
  const column = await boxOf(card.locator('xpath=..'));
  const box = await boxOf(card);
  expect(box.x).toBeCloseTo(column.x, 0);
  if (isMobile) expect(box.width).toBeCloseTo(column.width, 0);
  else {
    const rem = await page.evaluate(() =>
      parseFloat(getComputedStyle(document.documentElement).fontSize),
    );
    expect(box.width).toBeLessThanOrEqual(20 * rem);
    expect(box.width).toBeGreaterThan(16 * rem);
    // Its button's words on one line.
    expect((await boxOf(opener(page))).height).toBeLessThan(50);
  }
  const paint = (locator: typeof card) =>
    locator.evaluate((node) => {
      const style = getComputedStyle(node);
      return [style.backgroundColor, style.borderTopColor];
    });
  const [fill, edge] = await paint(opener(page));
  const [ground] = await paint(card);
  expect(fill).not.toBe(ground);
  expect(edge).toBe('rgba(0, 0, 0, 0)');
});

test('by keyboard alone, the sheet keeps the focus and gives it back', async ({ page }) => {
  await open(page);
  await opener(page).focus();
  await page.keyboard.press('Enter');
  await expect(sheet(page).getByRole('switch')).toBeVisible();
  for (let i = 0; i < 6; i += 1) {
    await page.keyboard.press('Tab');
    expect(await sheet(page).evaluate((node) => node.contains(document.activeElement))).toBe(true);
  }
  await page.keyboard.press('Escape');
  await expect(sheet(page)).toHaveCount(0);
  await expect(opener(page)).toBeFocused();
});

test('a panel row opens the task, and closing it leaves the panel', async ({ page, isMobile }) => {
  await open(page);
  if (isMobile) await page.getByRole('button', { name: /^Activity/ }).click();
  const panel = isMobile ? page.getByRole('dialog', { name: 'Activity' }) : page;
  const row = panel.getByRole('button', { name: NAME, exact: true });
  expect((await boxOf(row)).height).toBeGreaterThanOrEqual(isMobile ? 44 : 20);
  await row.click();
  await expect(sheet(page).getByRole('switch')).toBeVisible();

  await sheet(page).getByRole('button', { name: 'Delete' }).click();
  await expect(page.getByRole('button', { name: 'Keep' })).toBeFocused();
  await twoFrames(page);
  await page.keyboard.press('Escape');
  await expect(page.getByRole('button', { name: 'Keep' })).toHaveCount(0);
  await expect(sheet(page)).toBeVisible();
  await page.keyboard.press('Escape');
  await expect(sheet(page)).toHaveCount(0);
  await expect(row).toBeFocused();
});

test('with no network the change fails at once and the switch stays', async ({ page, context }) => {
  await open(page);
  await opener(page).click();
  const toggle = sheet(page).getByRole('switch');
  await expect(toggle).toBeChecked();
  await context.setOffline(true);
  await page.unroute('**/api/governance/scheduler**');
  await toggle.click();
  await expect(sheet(page).getByRole('alert')).toHaveText('It did not work. Try again.');
  await expect(toggle).toBeChecked();
  await context.setOffline(false);
});

test('a name too long for the top stands whole under it, and a short one once', async ({
  page,
}) => {
  const long = Array.from({ length: 8 }, () => NAME).join(', ');
  await open(page, long);
  await opener(page).click();
  const task = page.getByRole('dialog', { name: long });
  const heading = task.getByRole('heading', { name: long });
  await expect(heading).toBeInViewport({ ratio: 1 });
  const lines = await heading.evaluate((el) =>
    Math.round(el.clientHeight / parseFloat(getComputedStyle(el).lineHeight)),
  );
  expect(lines).toBe(2);
  const whole = task.locator('p').filter({ hasText: long });
  await expect(whole).toBeVisible();
  expect(await whole.evaluate((el) => el.scrollHeight - el.clientHeight)).toBeLessThanOrEqual(1);
  // It goes away under the top, which stays.
  await task.getByRole('button', { name: 'Delete' }).scrollIntoViewIfNeeded();
  await expect(heading).toBeInViewport({ ratio: 1 });
});

test('a name that fits is written once', async ({ page }) => {
  await open(page, 'Basil');
  await opener(page).click();
  const task = page.getByRole('dialog', { name: 'Basil' });
  await expect(task.getByText('Basil', { exact: true })).toHaveCount(1);
});

test('nothing is cut on the narrowest phone', async ({ page, isMobile }) => {
  test.skip(!isMobile, 'a phone width');
  await page.setViewportSize(NARROW);
  await open(page);
  expect(await overflow(page)).toBeLessThanOrEqual(0);
  await opener(page).click();
  await expect(sheet(page).getByRole('switch')).toBeVisible();
  expect(await overflow(page)).toBeLessThanOrEqual(0);
  const box = await boxOf(sheet(page));
  expect(box.width).toBeLessThanOrEqual(NARROW.width);
  for (const name of ['Run now', 'Delete']) {
    const button = sheet(page).getByRole('button', { name });
    await button.scrollIntoViewIfNeeded();
    expect((await boxOf(button)).height).toBeGreaterThanOrEqual(44);
  }
  await page.setViewportSize(PHONE);
});
