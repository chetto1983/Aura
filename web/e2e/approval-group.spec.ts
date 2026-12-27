import { expect, test, type Page } from '@playwright/test';
import { CONV_ID, installCalmPrismFixture, openCalmPrism } from './support/calmPrismFixture';

// Several approvals of one turn share a card and are decided one at a time (spec 2026-12-22). What
// needs a browser: where the thread stands when the next line opens, and a click or a held key
// that comes after the line changed under it.

const TOOL = 'mail__send_message';
const NAMES = ['anna', 'bruno', 'carla'] as const;

function mail(name: string, lines: number) {
  const body = Array.from({ length: lines }, (_, i) => `${name} line ${String(i + 1)}`);
  return {
    token: `${name}-token`,
    conversation_id: CONV_ID,
    kind: 'approval',
    question: `Approve ${TOOL}?`,
    title: 'Send a message',
    recipients: `${name}@example.test`,
    tool_call_id: `${name}-call`,
    options: ['once', 'session', 'always'].map((scope) => ({
      label: scope,
      value: `gateway_scope:${scope}:${TOOL}`,
    })),
    priority: 80,
    presentation: {
      key: 'approval.gateway.mutation',
      params: {
        tool: TOOL,
        risk: 'destructive',
        args: `to: ${name}@example.test\nbody: ${body.join('\n  ')}`,
      },
    },
  };
}

interface Server {
  readonly posts: string[];
  /** Closes an approval as Telegram would: the list drops it, and says nothing else. */
  readonly close: (name: string) => void;
}

// The list comes in the server's own order, not the calls'; a decided row leaves it.
async function openThread(page: Page, lines: number, delay = 5): Promise<Server> {
  await installCalmPrismFixture(page, 'dark');
  let waiting = ['carla', 'anna', 'bruno'].map((name) => mail(name, lines));
  const posts: string[] = [];
  await page.route('**/threads/*/messages*', (route) =>
    route.fulfill({
      json: {
        type: 'MESSAGES_SNAPSHOT',
        messages: [
          { id: 'ask', role: 'user', content: 'Write to the three of them. '.repeat(60) },
          {
            id: 'calls',
            role: 'assistant',
            content: '',
            toolCalls: NAMES.map((name) => ({
              id: `${name}-call`,
              function: { name: TOOL, arguments: '{}' },
              awaitingInput: true,
            })),
          },
        ],
      },
    }),
  );
  await page.route('**/api/approvals', (route) => route.fulfill({ json: waiting }));
  await page.route('**/api/approvals/*/resolve', async (route) => {
    const token = new URL(route.request().url()).pathname.split('/').at(-2) ?? '';
    const { action } = route.request().postDataJSON() as { action: string };
    posts.push(`${action} ${token}`);
    await new Promise((resolve) => setTimeout(resolve, delay));
    waiting = waiting.filter((row) => row.token !== token);
    const outcome = waiting.length > 0 ? 'pending' : 'continue';
    await route.fulfill({ json: { outcome, remaining: waiting.length } });
  });
  await openCalmPrism(page);
  await expect(line(page, 'anna')).toHaveAttribute('aria-expanded', 'true', { timeout: 15_000 });
  return {
    posts,
    close: (name) => {
      waiting = waiting.filter((row) => row.token !== `${name}-token`);
    },
  };
}

const line = (page: Page, name: string) =>
  page.getByRole('button', { name: new RegExp(`^Send a message ?${name}@example\\.test`) });
const approve = (page: Page) => page.getByRole('button', { name: 'Approve once' });
const threadTop = (page: Page) =>
  page.getByTestId('thread-approvals').evaluate((cards) => cards.parentElement?.scrollTop ?? -1);

/** How far the open line's top is from the top of the thread. */
const fromThreadTop = (page: Page, name: string) =>
  page.locator(`[data-approval-token="${name}-token"]`).evaluate((element) => {
    const view = element.closest('[data-testid="thread-approvals"]')?.parentElement;
    if (view == null) throw new Error('the line is outside the thread');
    return Math.abs(element.getBoundingClientRect().top - view.getBoundingClientRect().top);
  });

test('long mails are decided one by one, each brought to the top of the thread', async ({
  page,
}, testInfo) => {
  const { posts } = await openThread(page, 40);
  await expect.poll(() => fromThreadTop(page, 'anna')).toBeLessThanOrEqual(1);
  await testInfo.attach('first.png', { body: await page.screenshot(), contentType: 'image/png' });

  await page.getByRole('button', { name: 'Decline' }).click();
  await expect(line(page, 'bruno')).toHaveAttribute('aria-expanded', 'true');
  await expect(line(page, 'bruno')).toBeFocused();
  await expect.poll(() => fromThreadTop(page, 'bruno')).toBeLessThanOrEqual(1);
  await expect(line(page, 'anna')).toHaveAttribute('aria-expanded', 'false');
  await expect(line(page, 'anna')).toContainText('Declined');
  await expect(page.getByText('1 of 3')).toBeAttached();
  await testInfo.attach('second.png', { body: await page.screenshot(), contentType: 'image/png' });

  await approve(page).dblclick();
  await expect(line(page, 'carla')).toHaveAttribute('aria-expanded', 'true');
  expect(posts).toEqual(['decline anna-token', 'accept bruno-token']);
  await approve(page).click();
  await expect(page.getByRole('list').filter({ has: line(page, 'carla') })).toHaveCount(0);
  expect(posts).toEqual(['decline anna-token', 'accept bruno-token', 'accept carla-token']);
});

// The measured double click: short cards, a server that answers in 5 ms, and the pointer still.
for (const gap of [80, 200]) {
  test(`two clicks on one spot ${String(gap)} ms apart approve one call`, async ({
    page,
  }, testInfo) => {
    const { posts } = await openThread(page, 3);
    await expect(approve(page)).toBeEnabled();
    await approve(page).scrollIntoViewIfNeeded();
    const box = await approve(page).boundingBox();
    if (box === null) throw new Error('Approve is not drawn');
    const spot = [box.x + box.width / 2, box.y + box.height / 2] as const;
    await page.mouse.click(...spot);
    await page.waitForTimeout(gap);
    await page.mouse.click(...spot);
    await expect(line(page, 'bruno')).toHaveAttribute('aria-expanded', 'true');
    await testInfo.attach('after.png', { body: await page.screenshot(), contentType: 'image/png' });
    await expect(approve(page)).toBeEnabled();
    expect(posts).toEqual(['accept anna-token']);
  });
}

// Opening a line by hand closes the one above, so with calls as tall as each other its answers land
// where the closed line was clicked.
for (const gap of [120, 200]) {
  test(`two clicks on one spot of a closed line ${String(gap)} ms apart answer nothing`, async ({
    page,
  }) => {
    const { posts } = await openThread(page, 3);
    const landed: string[] = [];
    for (const fromEnd of [110, 70, 160, 230, 30]) {
      await expect(approve(page)).toBeEnabled();
      await line(page, 'bruno').scrollIntoViewIfNeeded();
      const box = await line(page, 'bruno').boundingBox();
      if (box === null) throw new Error('the closed line is not drawn');
      const spot = { x: box.x + box.width - fromEnd, y: box.y + box.height / 2 };
      await page.mouse.click(spot.x, spot.y);
      await page.waitForTimeout(gap);
      await page.mouse.click(spot.x, spot.y);
      await page.waitForTimeout(100);
      expect(posts, `${String(fromEnd)} px from the end`).toEqual([]);
      await expect(line(page, 'bruno')).toHaveAttribute('aria-expanded', 'true');
      for (const name of ['Decline', 'Approve once', 'Other durations']) {
        const answer = await page.getByRole('button', { name }).boundingBox();
        if (
          answer !== null &&
          Math.abs(spot.x - answer.x - answer.width / 2) <= answer.width / 2 &&
          Math.abs(spot.y - answer.y - answer.height / 2) <= answer.height / 2
        ) {
          landed.push(name);
        }
      }
      await expect(approve(page)).toBeEnabled();
      await line(page, 'anna').click();
      await expect(line(page, 'anna')).toHaveAttribute('aria-expanded', 'true');
    }
    // The second click did reach where the answers are.
    expect(new Set(landed)).toEqual(new Set(['Decline', 'Approve once', 'Other durations']));
  });
}

test('a line opened by hand under a tall one shows its top, and the focus stays', async ({
  page,
}) => {
  await openThread(page, 40);
  await expect(approve(page)).toBeEnabled();
  await line(page, 'bruno').click();
  await expect(line(page, 'bruno')).toHaveAttribute('aria-expanded', 'true');
  await expect.poll(() => fromThreadTop(page, 'bruno')).toBeLessThanOrEqual(1);
  await expect(line(page, 'bruno')).toBeFocused();

  // Its top in sight already, the line above opens where it stands.
  await line(page, 'anna').scrollIntoViewIfNeeded();
  const before = await threadTop(page);
  await line(page, 'anna').click();
  await expect(line(page, 'anna')).toHaveAttribute('aria-expanded', 'true');
  await expect(approve(page)).toBeEnabled();
  expect(await threadTop(page)).toBe(before);
});

test('Enter held down from the first Approve works nothing in the next line', async ({ page }) => {
  const { posts } = await openThread(page, 3);
  await expect(approve(page)).toBeEnabled();
  await approve(page).focus();
  for (let repeat = 0; repeat < 12; repeat += 1) {
    await page.keyboard.down('Enter');
    await page.waitForTimeout(100);
  }
  await page.keyboard.up('Enter');
  expect(posts).toEqual(['accept anna-token']);
  await expect(line(page, 'bruno')).toBeFocused();
  await expect(line(page, 'bruno')).toHaveAttribute('aria-expanded', 'true');
});

test('a poll that drops the open call leaves the thread where it was', async ({ page }) => {
  const { posts, close } = await openThread(page, 40);
  await expect.poll(() => fromThreadTop(page, 'anna')).toBeLessThanOrEqual(1);
  await page.getByText('anna line 20', { exact: false }).last().scrollIntoViewIfNeeded();
  const before = await threadTop(page);
  close('anna');
  await expect(line(page, 'anna')).toContainText('No longer waiting', { timeout: 15_000 });
  await expect(line(page, 'anna')).toHaveAttribute('aria-expanded', 'true');
  await expect(line(page, 'bruno')).toHaveAttribute('aria-expanded', 'false');
  await expect(approve(page)).toHaveCount(0);
  expect(await threadTop(page)).toBe(before);
  expect(posts).toEqual([]);
});

test('after a reload the card holds what still waits', async ({ page }) => {
  await openThread(page, 3);
  await page.getByRole('button', { name: 'Decline' }).click();
  await expect(line(page, 'anna')).toContainText('Declined');
  await openCalmPrism(page);
  await expect(line(page, 'bruno')).toHaveAttribute('aria-expanded', 'true', { timeout: 15_000 });
  await expect(page.getByText('2 requests to approve')).toBeVisible();
  await expect(line(page, 'anna')).toHaveCount(0);
});
