import { expect, test, type Page } from '@playwright/test';
import { gotoAuthenticated } from './auth';

// ci.yml's web-e2e job starts both sidecars (aura-memory-web-ci, aura-whatsapp-web-ci) before
// the default pass runs this spec against the live cockpit.
const servers = ['memory', 'whatsapp'] as const;

async function openGovernance(page: Page) {
  // Desktop and mobile expose the same mode button under different nav landmarks.
  await page.getByRole('button', { name: 'Governance', exact: true }).first().click();
  await expect(page.getByRole('list', { name: 'MCP servers' })).toBeVisible();
}

async function closeServerDetailIfOverlay(page: Page) {
  const close = page
    .getByRole('complementary', { name: 'Select a row to see details' })
    .getByRole('button', { name: 'Close', exact: true });
  if (await close.isVisible()) await close.click();
}

// The shipped sidecars take no consent: Aura mints their tokens itself (8d2a011f6,
// cmd/aura/mcp_oauth_provider.go selfIssuedReason), so the panel says why and offers no
// Connect, and each server is healthy with no one having authorized anything.
const selfIssuedReason =
  "Aura issues this sidecar's credential itself and renews it before it expires";

test('runs the built-in MCP servers on credentials Aura issues itself', async ({ page }) => {
  test.setTimeout(120_000);

  await gotoAuthenticated(page, '/');
  // gotoAuthenticated only fixtures the orthogonal first-run and shell-health
  // requests. MCP inventory, authorization and probes stay live.

  await expect(page.locator('.aura-shell')).toBeVisible();
  await openGovernance(page);

  const serverList = page.getByRole('list', { name: 'MCP servers' });

  for (const server of servers) {
    await serverList.getByRole('button').filter({ hasText: server }).first().click();
    await expect(page.getByRole('heading', { name: server, exact: true })).toBeVisible();

    const authorization = page
      .getByRole('heading', { name: 'Your authorization', exact: true })
      .locator('..');
    await expect(authorization.getByText(selfIssuedReason)).toBeVisible({ timeout: 30_000 });
    await expect(authorization.getByRole('button')).toHaveCount(0);
    await closeServerDetailIfOverlay(page);
  }

  await page.reload({ waitUntil: 'domcontentloaded' });
  await openGovernance(page);
  const refreshedList = page.getByRole('list', { name: 'MCP servers' });
  for (const server of servers) {
    const row = refreshedList.getByRole('button').filter({ hasText: server }).first();
    await row.click();
    const status = row.getByRole('status');
    try {
      await expect(status).toHaveText(/Healthy · \d+ tools/, { timeout: 15_000 });
    } catch (error) {
      const detail = await page
        .getByRole('heading', { name: server, exact: true })
        .locator('../..')
        .innerText();
      throw new Error(`${server} cockpit detail:\n${detail}`, { cause: error });
    }
    await closeServerDetailIfOverlay(page);
  }
});
