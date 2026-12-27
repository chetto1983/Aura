import { expect, test, type Page } from '@playwright/test';
import { enterShell, installCalmPrismFixture } from './support/calmPrismFixture';

// The empty chat against a mocked backend: what Aura would start from, a tap, "Non ora", and the
// starters when there is nothing (spec 2026-12-27-proposals-design.md).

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

/** `leaves` is what the server answers to each leave, 204 once they are used up. */
async function openEmptyChat(page: Page, items: readonly object[], leaves: number[] = []) {
  const calls = { reads: 0, left: [] as string[], runs: [] as string[] };
  await installCalmPrismFixture(page, 'light', true);
  await page.route('**/api/proposals', (route) => {
    calls.reads += 1;
    return route.fulfill({ json: { items } });
  });
  await page.route('**/api/proposals/*/leave', (route) => {
    calls.left.push(new URL(route.request().url()).pathname);
    return route.fulfill({ status: leaves.shift() ?? 204 });
  });
  await page.route('**/api/conversations', (route) =>
    route.request().method() === 'POST'
      ? route.fulfill({ json: { ID: '88888888-8888-8888-8888-888888888889', Title: '' } })
      : route.fallback(),
  );
  page.on('request', (request) => {
    if (request.url().endsWith('/agent/run')) calls.runs.push(request.postData() ?? '');
  });
  await enterShell(page, '/new');
  return calls;
}

const row = (page: Page, title: string) => page.getByRole('listitem').filter({ hasText: title });

/** The parts of the list that are wider than their room. */
const cutIn = (page: Page) =>
  page
    .getByRole('list', { name: 'Suggestions' })
    .evaluate((element) =>
      [element, ...element.querySelectorAll('*')]
        .filter((node) => node.scrollWidth > node.clientWidth + 1 && node.clientWidth > 0)
        .map((node) => node.tagName),
    );

function sentWords(run: string | undefined): unknown {
  const { messages } = JSON.parse(run ?? '{"messages":[]}') as { messages: { content: unknown }[] };
  return messages.at(-1)?.content;
}

test('a tap leaves the proposal and starts it in the new chat', async ({ page }) => {
  const calls = await openEmptyChat(page, [{ ...MAIL, message: 'Manda i contatti' }, CI]);
  await expect(page.getByText('Today I would start here.')).toBeVisible();
  await row(page, MAIL.title).getByRole('button', { name: MAIL.button }).click();
  await expect.poll(() => calls.runs.length).toBe(1);
  expect(sentWords(calls.runs[0])).toBe(`«${MAIL.title}»\n${MAIL.reason}\n\n${MAIL.button}`);
  expect(calls.left).toEqual(['/api/proposals/a1/leave']);
  expect(calls.reads).toBe(1);
});

test('a leave that fails says so in its row, and the focus stays where it was', async ({
  page,
}) => {
  await page.setViewportSize({ width: 320, height: 700 });
  const calls = await openEmptyChat(page, [CI, MAIL], [500]);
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
  await openEmptyChat(page, [MAIL, CI]);
  const box = page.getByRole('textbox', { name: 'Ask Aura' });
  const notNow = page.getByRole('button', { name: 'Not now' });
  await notNow.first().focus();
  await page.keyboard.press('Enter');
  await expect(notNow).toHaveCount(1);
  await expect(notNow).toBeFocused();
  await page.keyboard.press('Enter');
  await expect(notNow).toHaveCount(0);
  await expect(box).toBeFocused();

  await enterShell(page, '/new');
  await notNow.first().click();
  await expect(notNow).toHaveCount(1);
  // The second click of a quick double tap is ignored.
  await page.waitForTimeout(600);
  await notNow.click();
  await expect(notNow).toHaveCount(0);
  await expect(box).not.toBeFocused();
});

test('Not now removes its row, and the last one leaves the starters', async ({ page }) => {
  const calls = await openEmptyChat(page, [MAIL, CI]);
  await row(page, MAIL.title).getByRole('button', { name: 'Not now' }).click();
  await expect(row(page, MAIL.title)).toHaveCount(0);
  await row(page, CI.title).getByRole('button', { name: 'Not now' }).click();
  await expect(page.getByText('Nothing is waiting for you right now.')).toBeVisible();
  await expect(page.getByRole('button', { name: 'Create a document' })).toBeVisible();
  expect(calls.runs).toEqual([]);
  expect(calls.left).toHaveLength(2);
});

test('nothing is cut at 320px and every control can be hit', async ({ page }) => {
  await page.setViewportSize({ width: 320, height: 700 });
  await openEmptyChat(page, [CI, MAIL]);
  const list = page.getByRole('list', { name: 'Suggestions' });
  await expect(list).toBeVisible();
  for (const button of await list.getByRole('button').all()) {
    const box = await button.boundingBox();
    expect(box?.height).toBeGreaterThanOrEqual(44);
    expect(box?.width).toBeGreaterThanOrEqual(44);
  }
  expect(await cutIn(page)).toEqual([]);
  const box = await list.boundingBox();
  expect((box?.x ?? 0) + (box?.width ?? 0)).toBeLessThanOrEqual(320);
});

// 360x471 is the operator's phone with its keyboard open. The thread follows its end; an empty one
// has none to follow.
test('a list longer than the screen opens at its top and scrolls clear of the box', async ({
  page,
}) => {
  await page.setViewportSize({ width: 360, height: 471 });
  await openEmptyChat(page, [MAIL, CI]);
  const list = page.getByRole('list', { name: 'Suggestions' });
  await expect(list).toBeVisible();
  await expect(page.getByRole('heading', { name: 'Ask Aura' })).toBeInViewport();
  // The follow runs on a later frame.
  await page.waitForTimeout(500);
  await expect(page.getByRole('heading', { name: 'Ask Aura' })).toBeInViewport();
  await page.locator('[data-thread-viewport]').evaluate((thread) => {
    thread.scrollTop = thread.scrollHeight;
  });
  const [rows, composer] = [await list.boundingBox(), await page.locator('form').boundingBox()];
  expect((rows?.y ?? 0) + (rows?.height ?? 0)).toBeLessThan(composer?.y ?? 0);
});
