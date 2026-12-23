import { expect, type Page } from '@playwright/test';

const SWITCHER = /^(Primary|Principale)$/;

function drawerButton(page: Page) {
  return page
    .getByRole('button', { name: /^(Open navigation|Apri navigazione)$/ })
    .filter({ visible: true });
}

/** What a page is reached from, once the shell is up: the header's switcher or the drawer. */
export function pageControls(page: Page) {
  return page.getByRole('navigation', { name: SWITCHER }).or(drawerButton(page)).first();
}

/** Opens a page of the cockpit: from the header where its switcher shows, else from the drawer. */
export async function openPage(page: Page, name: string | RegExp) {
  await expect(pageControls(page)).toBeVisible({ timeout: 15_000 });
  const switcher = page.getByRole('navigation', { name: SWITCHER });
  if (await switcher.isVisible()) {
    await switcher.getByRole('button', { name, exact: true }).click();
    return;
  }
  await drawerButton(page).first().click();
  await page
    .getByRole('navigation', { name: /^(Modes|Modalità)$/ })
    .getByRole('button', { name, exact: true })
    .click();
}
