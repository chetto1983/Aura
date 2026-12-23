import { expect, type Page } from '@playwright/test';

const SWITCHER = /^(Primary|Principale)$/;

/** The button that opens the navigation drawer: the header's, or the phone bar's menu. */
export function drawerButton(page: Page) {
  return page
    .getByRole('button', { name: /^(Open navigation|Apri navigazione|Menu(, .*)?)$/ })
    .filter({ visible: true });
}

/** What a page is reached from, once the shell is up: the header's switcher or the drawer. */
export function pageControls(page: Page) {
  return page.getByRole('navigation', { name: SWITCHER }).or(drawerButton(page)).first();
}

const MORE = /^(More|Altro)/;

/** On a phone, opens Altro through the drawer: sign-out, status and two of the pages are there.
 *  From the phone breakpoint up those sit in the header, and this does nothing. */
export async function openMoreOnPhone(page: Page) {
  await expect(pageControls(page)).toBeVisible({ timeout: 15_000 });
  if (await page.getByRole('navigation', { name: SWITCHER }).isVisible()) return;
  await drawerButton(page).first().click();
  await page.getByRole('button', { name: MORE }).click();
}

/** Opens a page of the cockpit: from the header where its switcher shows, else from the drawer,
 *  where a phone keeps Governance and Settings behind the More button of its last row. */
export async function openPage(page: Page, name: string | RegExp) {
  await expect(pageControls(page)).toBeVisible({ timeout: 15_000 });
  const switcher = page.getByRole('navigation', { name: SWITCHER });
  if (await switcher.isVisible()) {
    await switcher.getByRole('button', { name, exact: true }).click();
    return;
  }
  await drawerButton(page).first().click();
  const pages = page.getByRole('navigation', { name: /^(Modes|Modalità)$/ });
  await expect(pages).toBeVisible();
  const direct = pages.getByRole('button', { name, exact: true });
  if ((await direct.count()) > 0) {
    await direct.click();
    return;
  }
  await page.getByRole('dialog', { name: 'Aura' }).getByRole('button', { name: MORE }).click();
  await page
    .getByRole('dialog', { name: /^(More|Altro)$/ })
    .getByRole('button', { name, exact: true })
    .click();
}
