import { expect, test, type Page } from '@playwright/test';
import { approvalEn } from '../src/i18n/resources.approval';
import {
  installCalmPrismFixture,
  openCalmPrism,
  type CalmPrismTheme,
} from './support/calmPrismFixture';
import { gated, mail } from './support/approvalMail';

// Messages waiting in one card (spec 2026-12-22 "edit before sending"): their answers say Send, and
// two to the same person are told apart while closed. What needs a browser: that it is so at the
// width of a phone, beside a deletion that keeps its own words.

const LONG = 'Offerta aggiornata per il quadro elettrico della linea 3, con i tempi di consegna';

const lineAt = (page: Page, index: number) =>
  page.getByTestId('thread-approvals').getByRole('listitem').nth(index);

const deletion = gated('event', 'mail__delete_event', 'event_id: 1807', {
  title: 'Delete an event',
});
const MAILS = [mail('first', 'Ordine 42'), mail('second', LONG)];
const MIXED = [...MAILS, deletion, mail('third', 'Sopralluogo di giovedì')];

async function openThread(page: Page, theme: CalmPrismTheme, rows: typeof MIXED, language = 'en') {
  await installCalmPrismFixture(page, theme);
  await page.addInitScript((chosen) => {
    localStorage.setItem('aura.language', chosen);
  }, language);
  let waiting = rows;
  const posts: string[] = [];
  await page.route('**/threads/*/messages*', (route) =>
    route.fulfill({
      json: {
        type: 'MESSAGES_SNAPSHOT',
        messages: [{ id: 'ask', role: 'user', content: 'Write to Anna and clear the event.' }],
      },
    }),
  );
  await page.route('**/api/approvals', (route) => route.fulfill({ json: waiting }));
  await page.route('**/api/approvals/*/resolve', async (route) => {
    const token = new URL(route.request().url()).pathname.split('/').at(-2) ?? '';
    const { action } = route.request().postDataJSON() as { action: string };
    posts.push(`${action} ${token}`);
    waiting = waiting.filter((row) => row.token !== token);
    const outcome = waiting.length > 0 ? 'pending' : 'continue';
    await route.fulfill({ json: { outcome, remaining: waiting.length } });
  });
  await openCalmPrism(page);
  await expect(page.getByTestId('approval-args')).toBeVisible({ timeout: 15_000 });
  return posts;
}

const variant = (page: Page) =>
  page.getByTestId('thread-approvals').getByRole('form').getAttribute('data-variant');

// Every case runs on both projects: a desktop's width on the one, a phone's on the one that
// emulates its pointer and its scale.
test.beforeEach(async ({ page, isMobile }) => {
  await page.setViewportSize(isMobile ? { width: 390, height: 844 } : { width: 1280, height: 900 });
});

for (const theme of ['dark', 'light'] as const) {
  test(`messages and a deletion in one card, ${theme}`, async ({ page }, testInfo) => {
    const posts = await openThread(page, theme, MIXED);
    const line = (index: number) => lineAt(page, index);
    const shot = async (label: string) => {
      await testInfo.attach(`${label}.png`, {
        body: await page.screenshot(),
        contentType: 'image/png',
      });
    };

    // Whole on their line, or cut at its end: never out of the card.
    for (const [index, subject] of [
      [1, LONG],
      [3, 'Sopralluogo di giovedì'],
    ] as const) {
      const text = line(index).getByText(subject);
      await expect(text).toBeVisible();
      const [box, card] = [await text.boundingBox(), await line(index).boundingBox()];
      if (box === null || card === null) throw new Error('the line is not drawn');
      expect(box.width).toBeGreaterThan(120);
      expect(box.x + box.width).toBeLessThanOrEqual(card.x + card.width);
    }
    await expect(page.getByRole('button', { name: 'Send', exact: true })).toBeEnabled();
    expect(await variant(page)).toBe('destructive');
    await shot('waiting');

    await page.getByRole('button', { name: 'Send', exact: true }).click();
    // It leaves with the last answer of the card.
    await expect(line(0)).toContainText(approvalEn.approval.message.held);
    await expect(line(0)).toContainText('Ordine 42');
    await expect(line(1)).toContainText('Buongiorno');
    await page.getByRole('button', { name: "Don't send" }).click();
    await expect(line(1)).toContainText('Not sent');

    await expect(line(2)).toContainText('event_id');
    await expect(page.getByRole('button', { name: 'Send', exact: true })).toHaveCount(0);
    await expect(page.getByRole('button', { name: 'Approve once' })).toBeEnabled();
    await shot('deletion');
    await page.getByRole('button', { name: 'Decline' }).click();
    await expect(line(2)).toContainText('Declined');
    await expect(page.getByRole('button', { name: 'Send', exact: true })).toBeEnabled();
    // The deletion is answered: what is left is a message.
    expect(await variant(page)).toBe('default');
    await shot('last');
    expect(posts).toEqual(['accept first', 'decline second', 'decline event']);
    const overflow = await page.evaluate(
      () => document.documentElement.scrollWidth - document.documentElement.clientWidth,
    );
    expect(overflow).toBeLessThanOrEqual(0);
  });

  for (const { label, rows, send, decline, drawn } of [
    { label: 'messaggi', rows: MAILS, send: 'Invia', decline: 'Non inviare', drawn: 'default' },
    { label: 'misti', rows: MIXED, send: 'Invia', decline: 'Non inviare', drawn: 'destructive' },
    {
      label: 'eliminazione',
      rows: [deletion],
      send: 'Approva una volta',
      decline: 'Rifiuta',
      drawn: 'destructive',
    },
  ]) {
    test(`in Italian, ${label}, ${theme}`, async ({ page }, testInfo) => {
      await openThread(page, theme, rows, 'it');
      await expect(page.getByRole('button', { name: send, exact: true })).toBeEnabled();
      await expect(page.getByRole('button', { name: decline, exact: true })).toBeVisible();
      expect(await variant(page)).toBe(drawn);
      await testInfo.attach('card.png', {
        body: await page.screenshot(),
        contentType: 'image/png',
      });
    });
  }
}
