import { expect, test, type Page } from '@playwright/test';
import { gotoAuthenticated } from './auth';
import { installGraphShellRoutes } from './support/graphRoutes';

// stale-chunk.spec.ts — a deploy removes the hashed chunks a cockpit opened before it still
// names. The next page it opens must recover: one reload by itself, then Aura's own page with a
// button, never React Router's "Unexpected Application Error!". Chunks exist only in a build, so
// this runs against the served (or previewed) build. Runs on chromium + mobile-chrome.

const CONV_ID = '99999999-9999-4999-8999-999999999999';
const GRAPH_CHUNK = /\/assets\/GraphExplorer-[\w-]+\.js$/;
const UPDATED = 'Aura è stata aggiornata. Ricarica per continuare.';
// Every wait below follows a boot of the app, and each test boots it three times.
const BOOT = { timeout: 15_000 };

async function openCockpit(page: Page) {
  await page.addInitScript(() => {
    window.localStorage.setItem('aura.language', 'it');
  });
  // Registered first, so every route after it wins: what this spec does not read finds nothing.
  await page.route(
    (url) => url.pathname.startsWith('/api/'),
    (route) => route.fulfill({ status: 404, json: {} }),
  );
  await installGraphShellRoutes(page, CONV_ID);
  await page.route('**/api/me', (route) =>
    route.fulfill({ json: { identity_id: CONV_ID, name: 'e2e', capabilities: ['agent.run'] } }),
  );
  await page.route('**/api/graph/schema', (route) =>
    route.fulfill({ json: { labels: ['Entity'], rel_types: [], entity_types: [] } }),
  );
  await page.route('**/api/graph/query', (route) =>
    route.fulfill({
      json: {
        nodes: [],
        edges: [],
        schema: { labels: ['Entity'], rel_types: [], entity_types: [] },
        query: '',
      },
    }),
  );
  await gotoAuthenticated(page, `/c/${CONV_ID}`);
}

const goneChunk = [
  { name: 'a 404', answer: { status: 404, contentType: 'text/plain', body: 'gone' } },
  // What `aura serve` really answers for a path it has no file for.
  {
    name: 'the index page',
    answer: { status: 200, contentType: 'text/html', body: '<!doctype html><title>Aura</title>' },
  },
];

for (const { name, answer } of goneChunk) {
  test(`a page whose chunk answers ${name} recovers after a deploy`, async ({ page }) => {
    test.setTimeout(90_000);
    await openCockpit(page);
    const graphButton = page.getByRole('button', { name: 'Grafo', exact: true }).first();
    await expect(graphButton).toBeVisible(BOOT);

    let reloads = 0;
    page.on('load', () => {
      reloads += 1;
    });
    let refused = 0;
    await page.route(GRAPH_CHUNK, (route) => {
      refused += 1;
      return route.fulfill(answer);
    });
    await graphButton.click();

    await expect.poll(() => reloads, BOOT).toBe(1);
    await expect(page.getByText(UPDATED)).toBeVisible(BOOT);
    // Long enough for a second reload to show, had the guard let one through.
    await page.waitForTimeout(1500);
    expect(reloads).toBe(1);
    expect(refused).toBe(2);
    await expect(page.getByText('Unexpected Application Error')).toHaveCount(0);

    await page.unroute(GRAPH_CHUNK);
    await page.getByRole('button', { name: 'Ricarica' }).click();
    await expect(page.getByTestId('graph-workspace')).toBeVisible(BOOT);
    await expect.poll(() => reloads).toBe(2);
  });
}
