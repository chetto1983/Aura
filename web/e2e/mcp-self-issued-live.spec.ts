import { expect, test, type Page } from '@playwright/test';
import { gotoAuthenticated } from './auth';
import { openTools } from './support/tools';

// ci.yml's web-e2e job starts both sidecars (aura-memory-web-ci, aura-whatsapp-web-ci) before
// the default pass runs this spec against the live cockpit. No phone is paired there, so
// WhatsApp says it needs the account, unless the stack has no bridge to ask.
const servers = [
  { name: 'memory', title: 'Memory', state: /^Ready$/ },
  { name: 'whatsapp', title: 'WhatsApp', state: /^(Needs your account|Ready)$/ },
] as const;

async function openGovernance(page: Page) {
  await openTools(page);
  await expect(page.getByRole('region', { name: 'Active' })).toBeVisible();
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

  for (const { name, title, state } of servers) {
    const row = page.getByRole('button', { name: title, exact: true });
    await expect(row).toHaveAccessibleDescription(state, { timeout: 30_000 });
    await row.click();
    await expect(page.getByRole('heading', { name, exact: true })).toBeVisible();

    const authorization = page
      .getByRole('heading', { name: 'Your authorization', exact: true })
      .locator('..');
    await expect(authorization.getByText(selfIssuedReason)).toBeVisible({ timeout: 30_000 });
    await expect(authorization.getByRole('button')).toHaveCount(0);
    await page.getByRole('button', { name: 'Close', exact: true }).click();
  }

  // A reload keeps the list, and each connector still stands as it did.
  await page.reload({ waitUntil: 'domcontentloaded' });
  for (const { title, state } of servers) {
    await expect(
      page.getByRole('button', { name: title, exact: true }),
    ).toHaveAccessibleDescription(state, { timeout: 30_000 });
  }
});
