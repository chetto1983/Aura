import type { Page } from '@playwright/test';

// Opens the file picker from the composer: its own button on a wide page, a row of "+" on a phone.
export async function clickAddFiles(page: Page) {
  if ((page.viewportSize()?.width ?? 1280) < 768) {
    await page.getByRole('button', { name: 'Add or adjust' }).click();
  }
  await page.getByRole('button', { name: 'Add files' }).click();
}
