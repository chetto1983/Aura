import { expect, test, type Page } from '@playwright/test';
import {
  CONV_ID,
  installCalmPrismFixture,
  openCalmPrism,
  type CalmPrismTheme,
} from './support/calmPrismFixture';
import { gated } from './support/approvalMail';
import { expandToolRow } from './support/toolRow';

// A WhatsApp send on the ordinary approval card (spec 2026-12-22 "edit before sending"): its text is
// corrected there as a mail's is, a file has none to correct, and a send nothing confirmed reads as
// neither sent nor failed. A draft that waited when Aura was updated can only be declined.

const TOOL = 'whatsapp__send_message';
const TEXT = 'Ci vediamo giovedì alle 9 in cantiere?';
const UNKNOWN =
  'tool "whatsapp__send_message" timed out\nAura cannot tell whether this message went out. Do not send it again: tell the person, who can check. Aura refuses another send to the same recipient until the person you work for writes again.';

const text = gated('w1', TOOL, `recipient: 390000000001\nmessage: ${TEXT}`, {
  title: 'Send a WhatsApp message',
  recipients: '390000000001',
  message: { fields: ['message'] },
});
const file = gated(
  'w2',
  'whatsapp__send_file',
  'recipient: 120363000000000000@g.us\nmedia_path: /workspace/offerta.pdf',
  { title: 'Send a file', recipients: '120363000000000000@g.us', message: { fields: [] } },
);

const button = (page: Page, name: string) =>
  page.getByTestId('thread-approvals').getByRole('button', { name, exact: true });

async function open(page: Page, theme: CalmPrismTheme) {
  await installCalmPrismFixture(page, theme);
  await page.addInitScript(() => {
    localStorage.setItem('aura.language', 'it');
  });
}

test.beforeEach(async ({ page, isMobile }) => {
  await page.setViewportSize(isMobile ? { width: 390, height: 844 } : { width: 1280, height: 900 });
});

for (const theme of ['dark', 'light'] as const) {
  test(`corrected, sent and never confirmed, ${theme}`, async ({ page }, testInfo) => {
    const shot = async (name: string) => {
      await testInfo.attach(`${name}.png`, {
        body: await page.screenshot(),
        contentType: 'image/png',
      });
    };
    await open(page, theme);
    let waiting = [text, file];
    const posts: unknown[] = [];
    await page.route('**/threads/*/messages*', (route) =>
      route.fulfill({
        json: {
          type: 'MESSAGES_SNAPSHOT',
          messages: [{ id: 'ask', role: 'user', content: 'Scrivi ad Anna e manda il file.' }],
        },
      }),
    );
    await page.route('**/api/approvals', (route) => route.fulfill({ json: waiting }));
    await page.route('**/api/approvals/w1/message', (route) =>
      route.fulfill({ json: { fields: [{ name: 'message', value: TEXT }] } }),
    );
    await page.route('**/api/approvals/*/resolve', (route) => {
      posts.push(route.request().postDataJSON());
      waiting = waiting.slice(1);
      const outcome = waiting.length > 0 ? 'pending' : 'continue';
      return route.fulfill({ json: { outcome, remaining: waiting.length } });
    });
    await page.route('**/agent/run', (route) =>
      route.fulfill({
        headers: { 'Content-Type': 'text/event-stream' },
        body: [
          { type: 'RUN_STARTED', threadId: CONV_ID, runId: 'resumed' },
          { type: 'TOOL_CALL_START', toolCallId: 'w1', toolCallName: TOOL },
          { type: 'TOOL_CALL_END', toolCallId: 'w1' },
          { type: 'TOOL_CALL_RESULT', messageId: 'r', toolCallId: 'w1', content: UNKNOWN },
          {
            type: 'CUSTOM',
            name: 'aura.tool_outcome',
            value: { tool_call_id: 'w1', outcome: 'unknown' },
          },
          { type: 'RUN_FINISHED', outcome: { type: 'success' } },
        ]
          .map((frame) => `event: ${frame.type}\ndata: ${JSON.stringify(frame)}\n\n`)
          .join(''),
      }),
    );
    await openCalmPrism(page);

    await expect(button(page, 'Invia')).toBeEnabled({ timeout: 15_000 });
    await expect(page.getByTestId('approval-args')).toContainText(TEXT);
    await shot('waiting');
    await button(page, 'Modifica').click();
    await expect(page.getByLabel('recipient', { exact: true })).toHaveCount(0);
    await page.getByLabel('message', { exact: true }).fill('Ci vediamo giovedì alle 10?');
    await button(page, 'Salva').click();
    await expect(page.getByTestId('approval-args')).toContainText('alle 10?');
    await shot('corrected');
    await button(page, 'Invia').click();

    await expect(page.getByTestId('approval-args')).toContainText('offerta.pdf');
    await expect(button(page, 'Invia')).toBeEnabled();
    await expect(button(page, 'Modifica')).toHaveCount(0);
    await shot('file');
    await button(page, 'Non inviare').click();

    await expandToolRow(page);
    const row = page.getByTestId('tool-row').first();
    await expect(row).toContainText('Senza esito');
    await expect(row).toContainText('potrebbe essere andata a buon fine');
    await shot('unknown');
    expect(posts).toEqual([
      expect.objectContaining({
        action: 'accept',
        edits: { message: 'Ci vediamo giovedì alle 10?' },
      }),
      expect.objectContaining({ action: 'decline' }),
    ]);
  });

  test(`a draft of an older version can only be declined, ${theme}`, async ({ page }, testInfo) => {
    await open(page, theme);
    let drafts = [
      {
        id: 'd1',
        conversation_id: CONV_ID,
        status: 'pending',
        arguments: { recipient: '390000000001', message: TEXT },
        expires_at: '2030-01-01T00:00:00Z',
      },
    ];
    const posts: unknown[] = [];
    await page.route('**/api/approvals', (route) => route.fulfill({ json: [] }));
    await page.route('**/api/message-drafts?**', (route) => route.fulfill({ json: drafts }));
    await page.route('**/api/message-drafts/d1/resolve', (route) => {
      posts.push(route.request().postDataJSON());
      drafts = [];
      return route.fulfill({ json: { status: 'declined', outcome: 'pending', remaining: 0 } });
    });
    await openCalmPrism(page);

    const cards = page.getByTestId('thread-approvals');
    await expect(cards).toContainText(TEXT, { timeout: 15_000 });
    await expect(cards).toContainText('Arriva da una versione precedente di Aura');
    await expect(cards.getByRole('button')).toHaveCount(1);
    const decline = button(page, 'Rifiuta');
    await decline.scrollIntoViewIfNeeded();
    expect((await decline.boundingBox())?.height).toBeGreaterThanOrEqual(44);
    await testInfo.attach('draft.png', {
      body: await page.screenshot(),
      contentType: 'image/png',
    });
    await decline.click();
    await expect(cards).not.toContainText(TEXT);
    expect(posts).toEqual([{ action: 'decline' }]);
  });
}
