import { expect, test, type Page } from '@playwright/test';
import { openThread } from './support/phoneFrame';

// The talk stands in one centred column of at most 42.5rem, the message box with it.
const COLUMN = 42.5 * 16;

const lastBubble = (page: Page) =>
  page.locator('.aura-bubble').filter({ hasText: 'Message number 30.' });

test('keeps the messages and the box in one centred column on a wide screen', async ({ page }) => {
  await page.setViewportSize({ width: 1440, height: 800 });
  await openThread(page);

  const view = await page.locator('[data-thread-viewport]').boundingBox();
  const mine = await page.getByText('Message number 29.').locator('..').boundingBox();
  const answer = await lastBubble(page).boundingBox();
  const box = await page.getByPlaceholder('Ask Aura').boundingBox();
  if (!view || !mine || !answer || !box) throw new Error('the talk is not drawn');

  const middle = view.x + view.width / 2;
  const left = middle - COLUMN / 2;
  const right = middle + COLUMN / 2;
  // A scrollbar takes a few pixels of one side.
  const slack = 12;
  expect(answer.x).toBeGreaterThanOrEqual(left - slack);
  expect(mine.x + mine.width).toBeLessThanOrEqual(right + slack);
  expect(mine.x + mine.width).toBeGreaterThan(right - 40);
  expect(box.x).toBeGreaterThanOrEqual(left - slack);
  expect(box.x + box.width).toBeLessThanOrEqual(right + slack);
});

test('leaves a narrow screen as it was', async ({ page }) => {
  await page.setViewportSize({ width: 360, height: 726 });
  await openThread(page);
  const answer = await lastBubble(page).boundingBox();
  expect(answer?.x).toBeLessThanOrEqual(16);
});
