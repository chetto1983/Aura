import { expect, test, type Locator, type Page } from '@playwright/test';
import { CONV_ID, installCalmPrismFixture, openCalmPrism } from './support/calmPrismFixture';
import { expectNoHorizontalOverflow } from './support/calmPrismGeometry';

// The talk as a talk: jsdom has no layout and no hover, so where the bubbles stand and when a
// message's actions show is asked here.

const LONG = `https://example.test/${'un-indirizzo-senza-spazi'.repeat(12)}`;

const MESSAGES = [
  { id: 'msg-1', role: 'user', content: 'Ciao' },
  { id: 'msg-2', role: 'assistant', content: 'Ciao, eccomi.' },
  { id: 'msg-3', role: 'assistant', content: 'Primo risultato.' },
  { id: 'msg-4', role: 'assistant', content: 'Secondo risultato.' },
  { id: 'msg-5', role: 'user', content: LONG },
  {
    id: 'msg-6',
    role: 'assistant',
    content: '| Fornitore | Prezzo |\n| --- | ---: |\n| Uno | 1 |',
  },
  { id: 'msg-7', role: 'user', content: 'Grazie' },
  { id: 'msg-8', role: 'assistant', content: `Di nulla. ${'Parole in fila. '.repeat(20)}` },
];

async function openTalk(
  page: Page,
  messages: readonly Record<string, unknown>[] = MESSAGES,
  last = 'Di nulla.',
  kind: 'chat' | 'main' = 'chat',
) {
  await installCalmPrismFixture(page, 'light', false, false);
  // Which chat is the main one is read from the list.
  const record = { ID: CONV_ID, Kind: kind, Title: 'Talk', TitleSet: true };
  await page.route('**/api/conversations*', (route) => route.fulfill({ json: [record] }));
  await page.route(`**/api/conversations/${CONV_ID}`, (route) =>
    route.fulfill({ json: { ...record, last_seq: messages.length } }),
  );
  await page.route('**/threads/*/messages*', (route) =>
    route.fulfill({ json: { type: 'MESSAGES_SNAPSHOT', messages } }),
  );
  await openCalmPrism(page, false, false);
  await expect(page.getByText(last)).toBeVisible({ timeout: 15_000 });
}

const message = (page: Page, seq: number) => page.locator(`[data-message-id="msg-${String(seq)}"]`);
const bubble = (page: Page, seq: number) => message(page, seq).locator('.aura-bubble');
const actions = (page: Page, seq: number) => message(page, seq).locator('[data-message-actions]');

async function box(locator: Locator) {
  const found = await locator.boundingBox();
  if (found === null) throw new Error('not drawn');
  return found;
}

const opacity = (locator: Locator) =>
  locator.evaluate((element) => getComputedStyle(element).opacity);

test('the messages of one answer stand close, the two speakers apart', async ({ page }) => {
  await openTalk(page);
  const gap = async (above: number, below: number) => {
    const first = await box(bubble(page, above));
    return (await box(bubble(page, below))).y - (first.y + first.height);
  };
  expect(Math.abs((await gap(3, 4)) - 4)).toBeLessThanOrEqual(1);
  expect(await gap(1, 2)).toBeGreaterThanOrEqual(15);
  expect(await gap(4, 5)).toBeGreaterThanOrEqual(15);
});

test('a bubble keeps to 80% of the column, and a table takes it all', async ({ page }) => {
  await openTalk(page);
  const column = (await box(message(page, 8))).width;
  expect((await box(bubble(page, 8))).width).toBeLessThanOrEqual(column * 0.8 + 1);
  expect((await box(bubble(page, 5))).width).toBeLessThanOrEqual(column * 0.8 + 1);
  await expect(bubble(page, 6)).toHaveCount(0);
  expect((await box(message(page, 6).locator('table'))).width).toBeGreaterThan(column * 0.9);
  const mine = await box(bubble(page, 7));
  const hers = await box(bubble(page, 2));
  expect(hers.x).toBeLessThan(mine.x);
});

test('nothing is cut at 320 px', async ({ page }) => {
  await page.setViewportSize({ width: 320, height: 640 });
  await openTalk(page);
  await expectNoHorizontalOverflow(page);
  for (const seq of [5, 8]) {
    const drawn = await box(bubble(page, seq));
    expect(drawn.x).toBeGreaterThanOrEqual(0);
    expect(drawn.x + drawn.width).toBeLessThanOrEqual(320);
  }
});

test('actions show on hover and on focus, and take no room', async ({ page, isMobile }) => {
  test.skip(isMobile, 'a finger has no hover');
  await openTalk(page);
  const apart = async () => (await box(bubble(page, 3))).y - (await box(bubble(page, 2))).y;
  const before = await apart();
  expect(await opacity(actions(page, 2))).toBe('0');
  await bubble(page, 2).hover();
  await expect.poll(() => opacity(actions(page, 2))).toBe('1');
  expect(await apart()).toBe(before);
  // Beside the words, not over them, also where the bubble is at its widest.
  const words = await box(bubble(page, 8));
  await bubble(page, 8).hover();
  expect((await box(actions(page, 8))).x).toBeGreaterThanOrEqual(words.x + words.width);
  await page.mouse.move(0, 0);
  await actions(page, 4).getByRole('button', { name: 'Copy' }).focus();
  await expect.poll(() => opacity(actions(page, 4))).toBe('1');
  await expect.poll(() => opacity(actions(page, 2))).toBe('0');
});

test('on a phone the last message has its actions, another one when touched', async ({
  page,
  isMobile,
}) => {
  test.skip(!isMobile, 'a pointer hovers');
  await openTalk(page);
  await expect.poll(() => opacity(actions(page, 8))).toBe('1');
  expect(await opacity(actions(page, 2))).toBe('0');
  await bubble(page, 2).tap();
  await expect.poll(() => opacity(actions(page, 2))).toBe('1');
  const copy = await box(actions(page, 2).getByRole('button', { name: 'Copy' }));
  expect(copy.height).toBeGreaterThanOrEqual(44);
  expect(copy.y).toBeGreaterThanOrEqual((await box(bubble(page, 2))).y);
  await expectNoHorizontalOverflow(page);
});

for (const kind of ['chat', 'main'] as const) {
  test(`a stopped answer does not stand glued to what follows it (${kind})`, async ({ page }) => {
    const messages = [
      { id: 'msg-1', role: 'user', content: 'Riassumi' },
      { id: 'msg-2', role: 'assistant', content: '', interrupted: 'stopped' },
      { id: 'msg-3', role: 'assistant', content: 'Annaffia il basilico.', record: true },
    ];
    await openTalk(page, messages, 'Annaffia il basilico.', kind);
    const stopped = await box(page.locator('[data-interrupted-reason="stopped"]'));
    const next = await box(bubble(page, 3));
    // The main chat asks nothing again, so the space is all there is between the two.
    await expect(actions(page, 2)).toHaveCount(kind === 'main' ? 0 : 1);
    expect(next.y - (stopped.y + stopped.height)).toBeGreaterThanOrEqual(15);
  });
}

test('an answer of code only and a file sent with no words get no bubble', async ({ page }) => {
  const messages = [
    { id: 'msg-1', role: 'user', content: '', attachmentIds: ['artifact-1'] },
    { id: 'msg-2', role: 'assistant', content: '```js\nconst uno = 1;\n```' },
    { id: 'msg-3', role: 'user', content: 'Grazie' },
  ];
  await openTalk(page, messages, 'Grazie');
  await expect(bubble(page, 1)).toHaveCount(0);
  await expect(bubble(page, 2)).toHaveCount(0);
  const column = (await box(message(page, 3))).width;
  expect((await box(message(page, 2).locator('pre'))).width).toBeGreaterThan(column * 0.9);
  await expectNoHorizontalOverflow(page);
});
