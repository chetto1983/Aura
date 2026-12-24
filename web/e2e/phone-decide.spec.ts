import { expect, test, type Locator, type Page } from '@playwright/test';
import { CONV_ID } from './support/calmPrismFixture';
import { mail } from './support/approvalMail';
import { openPage } from './support/openPage';
import {
  boxOf,
  drag,
  json,
  KEYBOARD_OPEN,
  NARROW,
  openThread,
  PHONE,
  sheet,
} from './support/phoneFrame';

// A tool approval decided from the phone's sheet: its line opens on the thread's own card.

const SUBJECT = 'Offerta per i quadri elettrici del capannone nord';
const BODY = Array.from({ length: 30 }, (_, i) => `Riga ${String(i + 1)} della lettera.`).join(
  '\n',
);
const RECIPIENT = 'anna.bianchi@example.test';

/** The server's half: one waiting mail, its whole texts, and its resolve. */
async function waitingMail(page: Page) {
  const server = { waiting: [mail('m1', SUBJECT, BODY)], answers: [] as unknown[] };
  await page.route('**/api/approvals', (route) => route.fulfill(json(server.waiting)));
  await page.route('**/api/approvals/m1/message', (route) =>
    route.fulfill(
      json({
        fields: [
          { name: 'subject', value: SUBJECT },
          { name: 'body', value: BODY },
        ],
      }),
    ),
  );
  await page.route('**/api/approvals/m1/resolve', (route) => {
    server.answers.push(route.request().postDataJSON());
    server.waiting = [];
    return route.fulfill(json({ outcome: 'continue', remaining: 0 }));
  });
  return server;
}

// onTop is true when a tap at the target's centre reaches the target, not something laid over it.
const onTop = (target: Locator) =>
  target.evaluate((node) => {
    node.scrollIntoView({ block: 'center' });
    const box = node.getBoundingClientRect();
    const hit = document.elementFromPoint(box.x + box.width / 2, box.y + box.height / 2);
    return hit !== null && (node === hit || node.contains(hit));
  });

async function openPanelOn(page: Page, size = PHONE, from = 'CRM') {
  // No reload to pick these up: a served /c/<id> without a session is redirected to /login.
  await page.setViewportSize(size);
  let server!: Awaited<ReturnType<typeof waitingMail>>;
  await openThread(page, [], async () => {
    server = await waitingMail(page);
  });
  if (from !== 'Chat') await openPage(page, from);
  await page.getByRole('button', { name: /^Activity, 1 decision/ }).click();
  const panel = sheet(page, 'Activity');
  const row = panel.getByRole('listitem').filter({ has: page.locator('[aria-expanded]') });
  return { server, panel, row, opener: row.locator('[aria-expanded]').first() };
}

test.describe('deciding from the phone’s sheet', () => {
  test.use({ viewport: PHONE, hasTouch: true, isMobile: true });

  for (const [posture, size] of [
    ['at 360', PHONE],
    ['at 320', NARROW],
  ] as const) {
    test(`opens the whole card, with nothing over it (${posture})`, async ({ page }, testInfo) => {
      const { panel, row, opener } = await openPanelOn(page, size);
      expect((await boxOf(opener)).height).toBeGreaterThanOrEqual(44);
      expect(await onTop(opener), 'something lies over the row').toBe(true);
      await opener.click();
      await expect(row.getByText(RECIPIENT).first()).toBeVisible();
      await expect(row.getByText('Riga 30 della lettera.')).toBeAttached();

      for (const value of await row.locator('dd').all()) {
        expect(await onTop(value), 'something lies over a value').toBe(true);
      }
      const controls = await row.getByRole('button').all();
      for (const control of controls) {
        await expect(control).toBeEnabled();
        expect(await onTop(control), 'something lies over a button').toBe(true);
        expect((await boxOf(control)).height).toBeGreaterThanOrEqual(44);
      }
      const spill = await panel.evaluate((root) =>
        [...root.querySelectorAll('*:not(.sr-only)')].reduce(
          (most, node) => Math.max(most, node.getBoundingClientRect().right),
          0,
        ),
      );
      expect(spill, 'something of the card is cut').toBeLessThanOrEqual(size.width + 0.5);
      await testInfo.attach('card.png', {
        body: await page.screenshot(),
        contentType: 'image/png',
      });
    });
  }

  test('corrects a field with the keyboard open and sends, and the sheet stays', async ({
    page,
  }, testInfo) => {
    // On the chat, where the cost line takes its share of the sheet.
    const { server, panel, row, opener } = await openPanelOn(page, PHONE, 'Chat');
    const line = panel.getByRole('contentinfo', { name: 'Runtime telemetry' });
    await expect(line).toBeVisible();
    await opener.click();
    await row.getByRole('button', { name: 'Edit', exact: true }).click();
    const subject = row.getByLabel('subject', { exact: true });
    await expect(subject).toBeVisible();
    await expect(line).toBeHidden();
    await page.setViewportSize(KEYBOARD_OPEN);
    await subject.click();
    await subject.fill('Offerta corretta');
    await testInfo.attach('editing.png', {
      body: await page.screenshot(),
      contentType: 'image/png',
    });
    // The field being written, and what closes the edit, are in the page and under no bar.
    for (const target of [
      subject,
      row.getByRole('button', { name: 'Save', exact: true }),
      row.getByRole('button', { name: 'Cancel', exact: true }),
    ]) {
      await expect(target).toBeInViewport({ ratio: 1 });
      const box = await boxOf(target);
      const hit = await target.evaluate((node) => {
        const at = node.getBoundingClientRect();
        const found = document.elementFromPoint(at.x + at.width / 2, at.y + at.height / 2);
        return found !== null && node.contains(found);
      });
      expect(hit, `covered at ${JSON.stringify(box)}`).toBe(true);
    }
    await row.getByRole('button', { name: 'Save', exact: true }).click();
    const send = row.getByRole('button', { name: 'Send', exact: true });
    await expect(line).toBeVisible();
    await expect(send).toBeEnabled();
    expect(await onTop(send)).toBe(true);
    await send.click();

    await expect(panel.getByText('decision is waiting')).toHaveCount(0, { timeout: 8000 });
    await expect(panel.locator('[aria-expanded]')).toHaveCount(0);
    await expect(panel).toBeVisible();
    // The thread is under the sheet, so it goes on by itself: the server is not asked to.
    expect(server.answers).toMatchObject([
      { action: 'accept', edits: { subject: 'Offerta corretta' } },
    ]);
    expect(server.answers[0]).not.toHaveProperty('continue');
    expect(await panel.evaluate((root) => root.contains(document.activeElement))).toBe(true);
    await panel.getByRole('button', { name: 'Close the activity panel' }).click();
    await expect(page.getByRole('button', { name: 'Activity', exact: true })).toBeVisible();
  });

  test('keeps what was typed through a drag in the card, and through closing', async ({ page }) => {
    const { panel, row, opener } = await openPanelOn(page);
    await opener.click();
    await row.getByRole('button', { name: 'Edit', exact: true }).click();
    const body = row.getByLabel('body', { exact: true });
    await body.fill('Testo cambiato.');
    await panel.getByTestId('sheet-content').evaluate((el) => {
      el.scrollTop = 200;
    });
    await drag(page, { x: 180, y: 400 }, 700);
    await expect(panel).toBeVisible();

    await drag(page, { x: 180, y: (await boxOf(panel)).y + 10 }, 700);
    await expect(panel).toHaveCount(0);
    await page.getByRole('button', { name: /^Activity, 1 decision/ }).click();
    await opener.click();
    await expect(body).toHaveValue('Testo cambiato.');
  });

  test('answers from another page, and the server is asked to go on', async ({ page }) => {
    const { server, panel, row, opener } = await openPanelOn(page);
    await opener.click();
    const send = row.getByRole('button', { name: 'Send', exact: true });
    await expect(send).toBeEnabled();
    await send.click();
    await expect(panel.locator('[aria-expanded]')).toHaveCount(0, { timeout: 8000 });
    await expect(panel.getByText('decision is waiting')).toHaveCount(0);
    await expect(panel).toBeVisible();
    await expect(page.locator('.aura-shell')).toHaveAttribute('data-surface', 'crm');
    expect(server.answers).toMatchObject([{ action: 'accept', continue: true }]);
  });

  test('takes the conversation’s title to the chat in one entry', async ({ page }) => {
    const { row } = await openPanelOn(page);
    const link = row.getByRole('link');
    expect(await onTop(link)).toBe(true);
    expect((await boxOf(link)).height).toBeGreaterThanOrEqual(44);
    await link.click();
    await expect(page.locator('.aura-shell')).toHaveAttribute('data-surface', 'chat');
    await expect(page).toHaveURL(new RegExp(`/c/${CONV_ID}$`));
    await expect(page.getByRole('dialog')).toHaveCount(0);
    await page.goBack();
    await expect(page.locator('.aura-shell')).toHaveAttribute('data-surface', 'crm');
  });
});
