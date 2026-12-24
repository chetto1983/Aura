import type { Page } from '@playwright/test';
import { openPage } from './openPage';

// Strumenti is a list and a page per topic: a phone shows one or the other, a desktop both.

export const toolsList = (page: Page) =>
  page.getByRole('navigation', { name: 'Tools', exact: true });

export const toolsRow = (page: Page, name: string) =>
  toolsList(page).getByRole('button', { name, exact: true });

/** Opens one of Strumenti's pages from wherever the cockpit is. */
export async function openTools(page: Page, name = 'Connectors') {
  await openPage(page, 'Tools');
  await toolsRow(page, name).click();
}
