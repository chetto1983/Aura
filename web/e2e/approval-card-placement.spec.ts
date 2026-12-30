import { expect, test, type Page } from '@playwright/test';
import {
  CONV_ID,
  enterShell,
  installCalmPrismFixture,
  openCalmPrism,
} from './support/calmPrismFixture';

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
  const body = Array.from({ length: 40 }, (_, i) => `line ${String(i + 1)}`).join('\n  ');
  return {
    token: TOKEN,
    conversation_id: CONV_ID,
    kind: 'approval',
    question: 'Approve mail__send_message?',
    title: 'Send a message',
    options: [{ label: 'Approve once', value: 'gateway_scope:once:mail__send_message' }],
    priority: 0,
    presentation: {
      key: 'approval.gateway.mutation',
      params: {
        tool: 'mail__send_message',
        risk: 'destructive',
        args: `to: a@example.test\nbody: ${body}`,
      },
    },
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
  await page.route('**/threads/*/messages*', async (route) => {
    await new Promise((resolve) => setTimeout(resolve, 600));
    await route.fulfill({
      status: 200,
      contentType: 'application/json',
      body: JSON.stringify(history()),
    });
  });
  await openCalmPrism(page);
  await expect(page.locator('[data-message-id="msg-24"]')).toBeAttached({ timeout: 15_000 });
  await expectCardAtTop(page);
});

// The operator's first message in a new chat: the thread takes its id from that run, so no
// history is ever loaded, and assistant-ui still owes the run's jump to the bottom.
test('a card raised by the first run of a new chat opens at its top', async ({ page }) => {
  await installCalmPrismFixture(page, 'dark');
  let cards: unknown[] = [];
  await page.route('**/api/approvals', (route) =>
    route.fulfill({
      status: 200,
      contentType: 'application/json',
      body: JSON.stringify(cards),
    }),
  );
  await page.route('**/api/conversations', (route) =>
    route.request().method() === 'POST'
      ? route.fulfill({
          status: 201,
          contentType: 'application/json',
          body: JSON.stringify({ ID: CONV_ID, Title: '', TitleSet: false, Status: 'active' }),
        })
      : route.fallback(),
  );
  await page.route('**/agent/run', async (route) => {
    await new Promise((resolve) => setTimeout(resolve, 1000));
    cards = [tallCard()];
    await route.fulfill({
      status: 200,
      contentType: 'text/event-stream',
      body: [
        { type: 'RUN_STARTED', threadId: CONV_ID, runId: 'first-run' },
        { type: 'TEXT_MESSAGE_START', messageId: 'reply', role: 'assistant' },
        { type: 'TEXT_MESSAGE_CONTENT', messageId: 'reply', delta: 'A paragraph.\n\n'.repeat(60) },
        { type: 'TEXT_MESSAGE_END', messageId: 'reply' },
        { type: 'RUN_FINISHED', threadId: CONV_ID, runId: 'first-run' },
      ]
        .map((frame) => `event: ${frame.type}\ndata: ${JSON.stringify(frame)}\n\n`)
        .join(''),
    });
  });
  await enterShell(page, '/new');
  const composer = page.getByPlaceholder('Ask Aura');
  await composer.fill('Send the mail');
  await composer.press('Enter');
  await expectCardAtTop(page);
});

async function expectCardAtTop(page: Page) {
  const card = page.locator(`[data-approval-token="${TOKEN}"]`);
  // The approvals are polled, so the card can take a while to come.
  await expect(card).toBeAttached({ timeout: 15_000 });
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
}
