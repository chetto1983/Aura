import { expect, test, type Page } from '@playwright/test';
import { CONV_ID, installCalmPrismFixture, openCalmPrism } from './support/calmPrismFixture';

// A scheduled run writes in the conversation on screen. jsdom has no layout, so where the thread
// stands before and after is asked here; the rest is in useWrittenElsewhere.test.tsx.

const RESULT = 'Reminder: call the dentist';
const LAST = 24;

/** A thread taller than the window, and a server that then writes one more turn in it. */
async function openThread(page: Page) {
  const filler = 'A line of text that makes the thread taller than the window. '.repeat(6);
  const messages = Array.from({ length: LAST }, (_, i) => ({
    id: `msg-${String(i + 1)}`,
    role: i % 2 === 0 ? 'user' : 'assistant',
    content: `Turn ${String(i + 1)}. ${filler}`,
  }));
  await installCalmPrismFixture(page, 'dark');
  await page.route(`**/api/conversations/${CONV_ID}`, (route) =>
    route.fulfill({
      json: { ID: CONV_ID, Title: 'Reminders', TitleSet: true, last_seq: messages.length },
    }),
  );
  await page.route('**/threads/*/messages*', (route) =>
    route.fulfill({ json: { type: 'MESSAGES_SNAPSHOT', messages } }),
  );
  await openCalmPrism(page);
  await expect(message(page, LAST)).toBeInViewport({ timeout: 15_000 });
  return () => {
    messages.push({ id: `msg-${String(LAST + 1)}`, role: 'assistant', content: RESULT });
  };
}

const message = (page: Page, seq: number) => page.locator(`[data-message-id="msg-${String(seq)}"]`);

/** What a browser tells the page when the person comes back to it. */
const comeBack = (page: Page) =>
  page.evaluate(() => document.dispatchEvent(new Event('visibilitychange', { bubbles: true })));

test('a scheduled result does not move a person who has scrolled up', async ({ page }) => {
  const write = await openThread(page);
  await message(page, 5).evaluate((element) => {
    element.scrollIntoView({ block: 'start' });
  });
  await expect(message(page, 5)).toBeInViewport();
  const top = () => message(page, 5).evaluate((element) => element.getBoundingClientRect().top);
  const before = await top();

  write();
  await comeBack(page);
  await expect(page.getByText(RESULT)).toBeAttached();
  await page.waitForTimeout(500);
  expect(Math.abs((await top()) - before)).toBeLessThanOrEqual(1);
  await expect(page.getByText(RESULT)).not.toBeInViewport();
});

test('a scheduled result comes into view for a person at the end of the thread', async ({
  page,
}) => {
  const write = await openThread(page);
  write();
  await comeBack(page);
  await expect(page.getByText(RESULT)).toBeInViewport();
});
