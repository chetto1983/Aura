import { expect, type Page } from '@playwright/test';
import { openPage } from './openPage';

// The Documents mode opens on the archive overview (ab65d0c); the file manager is the
// "Files / folders" destination of the documents navigation, which a desktop shows in the side
// rail and a phone behind the toolbar's navigation button.

/** Opens Documents from the shell, then its Files / folders destination. */
export async function openFilesFolders(page: Page): Promise<void> {
  await openPage(page, /^(Documents|Documenti)$/);
  // .first(): the shell's region; Files / folders nests its own region of the same name.
  await expect(page.getByRole('region', { name: /Documents|Documenti/ }).first()).toBeVisible();
  const navName = /Document navigation|Navigazione documenti/;
  // Tailwind's lg breakpoint, where DocumentsSurface swaps the drawer for the side rail.
  if ((page.viewportSize()?.width ?? 0) < 1024) {
    await page.getByRole('button', { name: navName }).click();
  }
  await page
    .getByRole('navigation', { name: navName })
    .getByRole('link', { name: /Files \/ folders|File \/ cartelle/ })
    .click();
  await expect(page).toHaveURL(/\/documents\/files$/);
}
