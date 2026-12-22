import { expect, test } from '@playwright/test';
import { CONV_ID, installCalmPrismFixture, openCalmPrism } from './support/calmPrismFixture';

// A card known before the thread is opened (the panel polls every conversation's) is there
// before the history is drawn above it. The thread must end up at the card's top on its own:
// scroll anchoring, which some browsers lack, is off here, and jsdom has no layout to show it.

const TOKEN = 'placement-token';

function history() {
  const filler = 'A line of text that makes the thread taller than the window. '.repeat(6);
  return {
    type: 'MESSAGES_SNAPSHOT',
    messages: Array.from({ length: 24 }, (_, i) => ({
      id: `msg-${String(i + 1)}`,
      role: i % 2 === 0 ? 'user' : 'assistant',
      content: `Turn ${String(i + 1)}. ${filler}`,
    })),
  };
}

function tallCard() {
  const body = Array.from({ length: 40 }, (_, i) => `  line ${String(i + 1)}`).join('\n');
  return {
    token: TOKEN,
    conversation_id: CONV_ID,
    kind: 'approval',
    question: `Approve mail__send_message?\nto: a@example.test\nbody: |\n${body}`,
    options: ['Approve', 'Deny'],
    priority: 0,
  };
}

test('a thread opens at the top of its waiting card, history drawn after it', async ({ page }) => {
  await installCalmPrismFixture(page, 'dark');
  await page.addInitScript(() => {
    addEventListener('DOMContentLoaded', () => {
      const style = document.createElement('style');
      style.textContent = '* { overflow-anchor: none !important; }';
      document.head.append(style);
    });
  });
  await page.route('**/api/approvals', (route) =>
    route.fulfill({
      status: 200,
      contentType: 'application/json',
      body: JSON.stringify([tallCard()]),
    }),
  );
  await page.route('**/threads/*/messages', async (route) => {
    await new Promise((resolve) => setTimeout(resolve, 600));
    await route.fulfill({
      status: 200,
      contentType: 'application/json',
      body: JSON.stringify(history()),
    });
  });
  await openCalmPrism(page);
  await expect(page.locator('[data-message-id="msg-24"]')).toBeAttached({ timeout: 15_000 });
  const card = page.locator(`[data-approval-token="${TOKEN}"]`);
  await expect
    .poll(() =>
      card.evaluate((element) => {
        let view = element.parentElement;
        while (view !== null && getComputedStyle(view).overflowY !== 'auto') {
          view = view.parentElement;
        }
        if (view === null) throw new Error('the card is outside the thread');
        const above = element.getBoundingClientRect().top - view.getBoundingClientRect().top;
        return Math.abs(Math.round(above));
      }),
    )
    .toBeLessThanOrEqual(1);
});
