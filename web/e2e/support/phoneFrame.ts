import { expect, type Locator, type Page } from '@playwright/test';
import { CONV_ID, installCalmPrismFixture, openCalmPrism } from './calmPrismFixture';

// The page the phone-frame specs open, and how they measure it.

export const PHONE = { width: 360, height: 726 };
export const NARROW = { width: 320, height: 640 };
export const KEYBOARD_OPEN = { width: 360, height: 471 };
export const TURNED = { width: 754, height: 312 };
export const SIDE = { width: 726, height: 328 };
// Wider than the phone breakpoint, and short: the desktop's frame on a touch screen on its side.
export const WIDE_PHONE_TURNED = { width: 844, height: 390 };
export const LAST = 'Message number 30.';
export const PAGES = [
  'Chat',
  'Mail',
  'Board',
  'CRM',
  'Studio',
  'Graph',
  'Documents',
  'Tools',
  'Settings',
];

export const QUESTION_TOKEN = 'phone-frame-question';

// A question long enough that the card does not fit above the keyboard.
export const question = {
  token: QUESTION_TOKEN,
  conversation_id: CONV_ID,
  kind: 'input',
  question: Array.from({ length: 12 }, (_, i) => `Point ${String(i + 1)} to weigh.`).join('\n\n'),
  priority: 0,
};

export const BOARD = {
  name: 'Board',
  columns: [
    { id: 'todo', label: 'To do' },
    { id: 'doing', label: 'Doing' },
  ],
};
export const CARD = {
  id: 'card-1',
  label: 'Quote the switchboards',
  description: '',
  column: 'todo',
  priority: 2,
  progress: 0,
  tags: [],
  source: 'cockpit',
  updated_by: 'operator',
  updated_at: '2026-12-23T08:00:00Z',
};

export function snapshot() {
  const messages = Array.from({ length: 30 }, (_, i) => ({
    id: `m-${String(i + 1)}`,
    role: i % 2 === 0 ? 'user' : 'assistant',
    content: `Message number ${String(i + 1)}.`,
  }));
  return JSON.stringify({ type: 'MESSAGES_SNAPSHOT', messages });
}

export const json = (body: unknown) => ({
  status: 200,
  contentType: 'application/json',
  body: JSON.stringify(body),
});

// openThread opens the 30-message conversation and returns what was sent from it.
export async function openThread(
  page: Page,
  approvals: readonly unknown[] = [],
  routes?: () => Promise<void>,
) {
  // Registered first, so it answers only what nothing below names.
  await page.route('**/api/**', (route) => route.fulfill({ status: 404 }));
  await installCalmPrismFixture(page, 'dark', false, false);
  await page.route('**/api/me', (route) =>
    route.fulfill(json({ identity_id: 'operator', capabilities: ['identity.create'] })),
  );
  await page.route('**/threads/*/messages*', (route) =>
    route.fulfill({ status: 200, contentType: 'application/json', body: snapshot() }),
  );
  await page.route('**/api/approvals', (route) => route.fulfill(json(approvals)));
  await page.route('**/MailClient/**', (route) =>
    route.fulfill({ status: 200, contentType: 'text/html', body: '<p>Mail</p>' }),
  );
  await page.route('**/api/board', (route) => route.fulfill(json(BOARD)));
  await page.route('**/api/board/cards', (route) => route.fulfill(json([CARD])));
  await page.route('**/api/board/views', (route) => route.fulfill(json([])));
  const sent: { runs: number; answers: unknown[] } = { runs: 0, answers: [] };
  await page.route(`**/api/approvals/${QUESTION_TOKEN}/resolve`, (route) => {
    sent.answers.push(route.request().postDataJSON());
    return route.fulfill(json({ outcome: 'approved', remaining: 0 }));
  });
  page.on('request', (request) => {
    if (request.url().endsWith('/agent/run')) sent.runs += 1;
  });
  // Last, so they win over the fixture's own.
  await routes?.();
  await openCalmPrism(page, false, false);
  await expect(page.getByText(LAST)).toBeAttached();
  return sent;
}

export const bar = (page: Page) => page.locator('.aura-shell > div > header');
export const thread = (page: Page) => page.locator('[data-thread-viewport]');
export const composer = (page: Page) => page.getByPlaceholder('Ask Aura');
export const jump = (page: Page) => page.getByRole('button', { name: 'Go to the last message' });
export const title = (page: Page) =>
  bar(page).getByRole('button', { name: /Conversation actions/ });
export const sheet = (page: Page, name: string) => page.getByRole('dialog', { name });

export async function boxOf(target: Locator) {
  const box = await target.boundingBox();
  if (box === null) throw new Error('the target is not rendered');
  return box;
}

export const heightOf = async (target: Locator) => (await boxOf(target)).height;

export const fontSizeOf = (target: Locator) =>
  target.evaluate((element) => getComputedStyle(element).fontSize);

export const fromEnd = (page: Page) =>
  thread(page).evaluate((el) => el.scrollHeight - el.clientHeight - el.scrollTop);

// inThread is true when the whole element is inside the part of the thread on screen.
export const inThread = (target: Locator) =>
  target.evaluate((element) => {
    const view = element.closest('[data-thread-viewport]')?.getBoundingClientRect();
    const box = element.getBoundingClientRect();
    return view !== undefined && box.top >= view.top - 1 && box.bottom <= view.bottom + 1;
  });

// tapInPlace presses at the target's centre and lets go there, as a finger does, and checks the
// target did not move under it in between: a control that moves takes no click.
export async function tapInPlace(page: Page, target: Locator) {
  const before = await boxOf(target);
  await page.mouse.move(before.x + before.width / 2, before.y + before.height / 2);
  await page.mouse.down();
  const pressed = await boxOf(target);
  await page.mouse.up();
  expect(pressed.y, 'the control moved under the finger').toBeCloseTo(before.y, 0);
}

// What of the bar is cut: it is one row, no higher than 56px, with every button a thumb wide and
// inside the page, and its title between the two ends.
export async function expectWholeBar(page: Page, heading: string | RegExp) {
  await expect(bar(page)).toHaveCount(1);
  await expect(bar(page).getByRole('heading', { level: 1 })).toContainText(heading);
  const width = page.viewportSize()?.width ?? 0;
  expect(await heightOf(bar(page))).toBeLessThanOrEqual(56);
  const buttons = await bar(page).getByRole('button').all();
  const boxes = await Promise.all(buttons.map(boxOf));
  for (const box of boxes) {
    expect(box.width).toBeGreaterThanOrEqual(44);
    expect(box.height).toBeGreaterThanOrEqual(44);
    expect(box.x).toBeGreaterThanOrEqual(0);
    expect(box.x + box.width).toBeLessThanOrEqual(width);
  }
  for (let i = 1; i < boxes.length; i += 1) {
    const before = boxes[i - 1];
    const after = boxes[i];
    if (before === undefined || after === undefined) continue;
    expect(before.x + before.width, 'two buttons overlap').toBeLessThanOrEqual(after.x + 0.5);
  }
}

export async function drag(page: Page, from: { x: number; y: number }, toY: number) {
  const cdp = await page.context().newCDPSession(page);
  const touch = (type: string, y?: number) =>
    cdp.send('Input.dispatchTouchEvent', {
      type: type as 'touchStart',
      touchPoints: y === undefined ? [] : [{ x: from.x, y }],
    });
  await touch('touchStart', from.y);
  for (let step = 1; step <= 6; step += 1) {
    await touch('touchMove', from.y + ((toY - from.y) * step) / 6);
  }
  await touch('touchEnd');
  await cdp.detach();
}
