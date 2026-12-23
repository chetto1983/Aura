import { expect, type Page } from '@playwright/test';

// A turn's work is one closed line (spec 2026-12-22), and typed evidence displays render BEHIND
// the collapsed tool row inside it (compact-chat spec AC-8). E2E tests asserting on display
// content open the line, then the row. system_event / local_artifact payloads render inline with
// NO row (AC-9): never call this for those.
export async function expandToolRow(page: Page, nth = 0): Promise<void> {
  const row = page.getByTestId('tool-row').nth(nth);
  await expect(row).toBeAttached({ timeout: 15000 });
  if (!(await row.isVisible())) {
    const run = page.getByTestId('work-run').filter({ has: row });
    await run.getByTestId('work-line').getByRole('button').click();
  }
  const trigger = row.locator('button[aria-expanded]').first();
  await expect(trigger).toBeVisible();
  if ((await trigger.getAttribute('aria-expanded')) === 'true') return;
  await trigger.click();
  await expect(trigger).toHaveAttribute('aria-expanded', 'true');
}
