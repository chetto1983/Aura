import { expect, test, type Page } from '@playwright/test';
import { collectBrowserHealth } from './support/browserHealth';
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
  message: 'Analizza il run CI fallito su master e proponi le correzioni.',
};
const MAIL = {
  id: 'a1',
  icon: 'mail',
  title: 'Posso rispondere a Mario Rossi',
  reason: 'Giovedì ti ha chiesto il prezzo dei ricambi. Ti preparo la bozza, la invii tu.',
  button: 'Prepara la risposta',
  message: 'Prepara la risposta a Mario Rossi sul prezzo dei ricambi.',
};

async function openEmptyChat(page: Page, items: readonly object[]) {
  const calls = { reads: 0, left: [] as string[], runs: [] as string[] };
  await installCalmPrismFixture(page, 'light', true);
  await page.route('**/api/proposals', (route) => {
    calls.reads += 1;
    return route.fulfill({ json: { items } });
  });
  await page.route('**/api/proposals/*/leave', (route) => {
    calls.left.push(new URL(route.request().url()).pathname);
    return route.fulfill({ status: 204 });
  });
  await page.route('**/api/conversations', (route) =>
    route.request().method() === 'POST'
      ? route.fulfill({ json: { ID: '88888888-8888-8888-8888-888888888889', Title: '' } })
      : route.fallback(),
  );
  page.on('request', (request) => {
    if (request.url().endsWith('/agent/run')) calls.runs.push(request.postData() ?? '');
  });
  await enterShell(page, '/');
  return calls;
}

const row = (page: Page, title: string) => page.getByRole('listitem').filter({ hasText: title });

test('a tap leaves the proposal and starts it in the new chat', async ({ page, baseURL }) => {
  const health = collectBrowserHealth(page, new URL(baseURL ?? '').origin);
  const calls = await openEmptyChat(page, [MAIL, CI]);
  await expect(page.getByText('Today I would start here.')).toBeVisible();
  await row(page, MAIL.title).getByRole('button', { name: MAIL.button }).click();
  await expect.poll(() => calls.runs.length).toBe(1);
  expect(calls.runs[0]).toContain(MAIL.message);
  expect(calls.left).toEqual(['/api/proposals/a1/leave']);
  expect(calls.reads).toBe(1);
  health.assertClean();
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
  const cut = await list.evaluate((element) =>
    [element, ...element.querySelectorAll('*')]
      .filter((node) => node.scrollWidth > node.clientWidth + 1 && node.clientWidth > 0)
      .map((node) => node.tagName),
  );
  expect(cut).toEqual([]);
  const box = await list.boundingBox();
  expect((box?.x ?? 0) + (box?.width ?? 0)).toBeLessThanOrEqual(320);
});

// 360x471 is the operator's phone with its keyboard open. The thread follows its end; an empty one
// has none to follow.
test('a list longer than the screen opens at its top', async ({ page }) => {
  await page.setViewportSize({ width: 360, height: 471 });
  await openEmptyChat(page, [MAIL, CI]);
  await expect(page.getByRole('list', { name: 'Suggestions' })).toBeVisible();
  await expect(page.getByRole('heading', { name: 'Ask Aura' })).toBeInViewport();
  // The follow runs on a later frame.
  await page.waitForTimeout(500);
  await expect(page.getByRole('heading', { name: 'Ask Aura' })).toBeInViewport();
});
