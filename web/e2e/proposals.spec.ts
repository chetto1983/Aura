import { expect, test, type Page } from '@playwright/test';
import { enterShell, installCalmPrismFixture } from './support/calmPrismFixture';
import { boxOf, json, thread } from './support/phoneFrame';

// The main chat against a mocked backend: what Aura would start from today stands under its last
// message, folds once the person has written, and an empty one with nothing to offer shows the
// starters (spec 2026-12-27-main-chat-and-call-design.md, 1.4). Real layout, which vitest has not.

const MAIN = 'main-1';
const chat = {
  ID: MAIN,
  Title: 'Aura',
  TitleSet: true,
  Status: 'active',
  Kind: 'main',
  CreatedAt: '2026-01-01T00:00:00Z',
};

// As long as the ones a look on the lab VM wrote.
const CI = {
  id: '15c58a31168494b5',
  icon: 'task',
  title: 'Posso capire perché la CI di Aura fallisce su master, job per job, e proporti',
  reason:
    "L'ultimo avviso (ieri 23:41) segnala falliti i test web. Ti porto cause e correzioni proposte, senza fare push. Leggo i log dei job, li confronto con l'ultimo run verde e mi fermo alle proposte.",
  button: 'Analizza la CI',
};
const MAIL = {
  id: 'a1',
  icon: 'mail',
  title: 'Posso rispondere a Mario Rossi',
  reason: 'Giovedì ti ha chiesto il prezzo dei ricambi. Ti preparo la bozza, la invii tu.',
  button: 'Prepara la risposta',
};

// The fixture's clock stands at 12:00 of 16 July: the look ran after the stored messages.
const STORED = '2026-07-16T09:00:00Z';
const LOOKED = '2026-07-16T10:00:00Z';

const talk = (turns: number) =>
  Array.from({ length: turns }, (_, i) => ({
    id: `msg-${String(i + 1)}`,
    parentId: i === 0 ? null : `msg-${String(i)}`,
    role: i % 2 === 0 ? 'user' : 'assistant',
    content: `Turn ${String(i + 1)}. ${'A few words more. '.repeat(6)}`,
    createdAt: STORED,
  }));

interface Opening {
  readonly items: readonly object[];
  readonly turns?: number;
  /** What the server answers to each leave, 204 once they are used up. */
  readonly leaves?: number[];
  /** Keeps the offers from answering until then. */
  readonly hold?: Promise<void>;
}

async function openMain(page: Page, { items, turns = 2, leaves = [], hold }: Opening) {
  const calls = { left: [] as string[], runs: [] as string[] };
  // Whatever the fixture does not mock: the real daemon answers it 401, which leads to /login.
  await page.route('**/api/**', (route) => route.fulfill({ status: 404 }));
  await installCalmPrismFixture(page, 'light', true);
  await page.route('**/api/conversations*', (route) => route.fulfill(json([chat])));
  await page.route(`**/api/conversations/${MAIN}`, (route) => route.fulfill(json(chat)));
  await page.route('**/threads/*/messages*', (route) =>
    route.fulfill(
      json({
        type: 'MESSAGES_SNAPSHOT',
        messages: talk(turns),
        firstSeq: turns === 0 ? 0 : 1,
        earlier: false,
      }),
    ),
  );
  await page.route('**/api/proposals', async (route) => {
    await hold;
    await route.fulfill(json({ items, lookedAt: LOOKED }));
  });
  await page.route('**/api/proposals/*/leave', (route) => {
    calls.left.push(new URL(route.request().url()).pathname);
    return route.fulfill({ status: leaves.shift() ?? 204 });
  });
  page.on('request', (request) => {
    if (request.url().endsWith('/agent/run')) calls.runs.push(request.postData() ?? '');
  });
  await enterShell(page, '/');
  return calls;
}

const row = (page: Page, title: string) => page.getByRole('listitem').filter({ hasText: title });
const offers = (page: Page) => page.getByRole('list', { name: 'Suggestions' });
const notNow = (page: Page) => page.getByRole('button', { name: 'Not now' });
const box = (page: Page) => page.getByRole('textbox', { name: 'Ask Aura' });
/** Aura's figure: each is a box of videos. */
const figures = (page: Page) => page.locator(':has(> video)').filter({ visible: true });

/** The parts of the list that are wider than their room. */
const cutIn = (page: Page) =>
  offers(page).evaluate((element) =>
    [element, ...element.querySelectorAll('*')]
      .filter((node) => node.scrollWidth > node.clientWidth + 1 && node.clientWidth > 0)
      .map((node) => node.tagName),
  );

function sentWords(run: string | undefined): unknown {
  const { messages } = JSON.parse(run ?? '{"messages":[]}') as { messages: { content: unknown }[] };
  return messages.at(-1)?.content;
}

test('a tap leaves the offer, says its words here, and folds what is left', async ({ page }) => {
  const calls = await openMain(page, { items: [{ ...MAIL, message: 'Manda i contatti' }, CI] });
  await expect(page.getByText('Today I would start here.')).toBeVisible();
  await expect(figures(page)).toHaveCount(1);
  await row(page, MAIL.title).getByRole('button', { name: MAIL.button }).click();
  await expect.poll(() => calls.runs.length).toBe(1);
  expect(sentWords(calls.runs[0])).toBe(`«${MAIL.title}»\n${MAIL.reason}\n\n${MAIL.button}`);
  expect((JSON.parse(calls.runs[0] ?? '{}') as { threadId?: string }).threadId).toBe(MAIN);
  expect(calls.left).toEqual(['/api/proposals/a1/leave']);

  const folded = page.getByRole('button', { name: '1 suggestion for today' });
  await expect(folded).toBeVisible();
  await expect(offers(page)).toHaveCount(0);
  expect((await boxOf(folded)).height).toBeGreaterThanOrEqual(44);
  await folded.press('Enter');
  await expect(row(page, CI.title)).toBeVisible();
  await expect(folded).toHaveAttribute('aria-expanded', 'true');
  await expect(figures(page)).toHaveCount(1);
  await folded.press('Enter');
  await expect(offers(page)).toHaveCount(0);
});

test('a leave that fails says so in its row, and the focus stays where it was', async ({
  page,
}) => {
  await page.setViewportSize({ width: 320, height: 700 });
  const calls = await openMain(page, { items: [CI, MAIL], leaves: [500] });
  const go = row(page, CI.title).getByRole('button', { name: CI.button });
  await go.focus();
  await page.keyboard.press('Enter');
  await expect(row(page, CI.title).getByRole('alert')).toBeVisible();
  await expect(go).toBeFocused();
  expect(await cutIn(page)).toEqual([]);
  expect(calls.runs).toEqual([]);
  await page.keyboard.press('Enter');
  await expect.poll(() => calls.runs.length).toBe(1);
});

test('Not now by keyboard hands the focus on, and by finger opens no keyboard', async ({
  page,
}) => {
  await openMain(page, { items: [MAIL, CI] });
  await notNow(page).first().focus();
  await page.keyboard.press('Enter');
  await expect(notNow(page)).toHaveCount(1);
  await expect(notNow(page)).toBeFocused();
  await page.keyboard.press('Enter');
  await expect(notNow(page)).toHaveCount(0);
  await expect(box(page)).toBeFocused();

  await enterShell(page, '/new');
  await enterShell(page, '/');
  await notNow(page).first().click();
  await expect(notNow(page)).toHaveCount(1);
  // The second click of a quick double tap is ignored.
  await page.waitForTimeout(600);
  await notNow(page).click();
  await expect(notNow(page)).toHaveCount(0);
  await expect(box(page)).not.toBeFocused();
});

test('the last one set aside leaves no line, and an empty chat the starters', async ({ page }) => {
  const calls = await openMain(page, { items: [MAIL], turns: 0 });
  const starter = page.getByRole('button', { name: 'Create a document' });
  await expect(offers(page)).toBeVisible();
  await expect(starter).toHaveCount(0);
  await expect(figures(page)).toHaveCount(1);
  await notNow(page).click();
  await expect(starter).toBeVisible();
  await expect(page.getByText('Today I would start here.')).toHaveCount(0);
  await expect(figures(page)).toHaveCount(1);
  expect(calls.runs).toEqual([]);
});

test('a new chat has no offers and no starters', async ({ page }) => {
  await openMain(page, { items: [MAIL], turns: 0 });
  await expect(offers(page)).toBeVisible();
  await enterShell(page, '/new');
  await expect(box(page)).toBeVisible();
  await expect(offers(page)).toHaveCount(0);
  await expect(page.getByRole('group', { name: 'Suggestions' })).toHaveCount(0);
});

test('offers that arrive late move nothing for who has gone up', async ({ page }) => {
  let answer: () => void = () => undefined;
  const hold = new Promise<void>((resolve) => {
    answer = resolve;
  });
  await openMain(page, { items: [MAIL, CI], turns: 30, hold });
  await expect(page.getByText('Turn 30.')).toBeVisible();
  await thread(page).hover();
  await page.mouse.wheel(0, -900);
  await box(page).fill('half a sentence');
  await page.waitForTimeout(1200);
  const before = await thread(page).evaluate((element) => element.scrollTop);
  answer();
  await expect(offers(page)).toBeAttached();
  await page.waitForTimeout(300);
  expect(await thread(page).evaluate((element) => element.scrollTop)).toBe(before);
  await expect(box(page)).toHaveValue('half a sentence');
  await expect(box(page)).toBeFocused();
});

test('nothing is cut at 320px and every control can be hit', async ({ page }) => {
  await page.setViewportSize({ width: 320, height: 700 });
  await openMain(page, { items: [CI, MAIL] });
  await expect(offers(page)).toBeVisible();
  for (const button of await offers(page).getByRole('button').all()) {
    const size = await boxOf(button);
    expect(size.height).toBeGreaterThanOrEqual(44);
    expect(size.width).toBeGreaterThanOrEqual(44);
  }
  expect(await cutIn(page)).toEqual([]);
  const list = await boxOf(offers(page));
  expect(list.x + list.width).toBeLessThanOrEqual(320);
});

// 360x471 is the operator's phone with its keyboard open. The thread follows its end; an empty one
// has none to follow.
test('in an empty chat a list longer than the screen opens at its top', async ({ page }) => {
  await page.setViewportSize({ width: 360, height: 471 });
  await openMain(page, { items: [MAIL, CI], turns: 0 });
  const line = page.getByText('Today I would start here.');
  await expect(line).toBeInViewport();
  // The follow runs on a later frame.
  await page.waitForTimeout(500);
  await expect(line).toBeInViewport();
  await thread(page).evaluate((element) => {
    element.scrollTop = element.scrollHeight;
  });
  const [rows, composer] = [await boxOf(offers(page)), await boxOf(page.locator('form'))];
  expect(rows.y + rows.height).toBeLessThan(composer.y);
});
