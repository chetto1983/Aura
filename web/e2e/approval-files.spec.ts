import { expect, test, type Page } from '@playwright/test';
import { installCalmPrismFixture, openCalmPrism } from './support/calmPrismFixture';
import { gated } from './support/approvalMail';

// The card of a call that sends files shows them (spec 2027-01-01): a picture however tall, a document
// by its name, and the answers still under the thumb on a narrow phone.

const file = (name: string, mime: string, size: number) => ({
  arg: 'attachments',
  name,
  mime,
  size,
});
const LONG = `Relazione di fine lavori ${'molto '.repeat(14)}lunga….pdf`;

function mail(files: readonly unknown[]) {
  const row = gated(
    'f1',
    'mail__send_message',
    'from: davide@example.com\nto: anna@example.com\nsubject: Le foto del cantiere\nbody: Ciao Anna,\n  ti mando le foto di oggi.',
    {
      title: 'Send a message',
      recipients: 'anna@example.com',
      message: { fields: ['subject', 'body'], subject: 'Le foto del cantiere' },
    },
  );
  const params = { ...row.presentation?.params, kind: 'new', files: JSON.stringify(files) };
  return { ...row, presentation: { key: 'approval.gateway.mutation', params } };
}

// A picture ten times as tall as it is wide.
const TALL = `<svg xmlns="http://www.w3.org/2000/svg" width="400" height="4000"><rect width="400" height="4000" fill="#4a90d9"/><circle cx="200" cy="2000" r="200" fill="#f5c451"/></svg>`;

async function open(page: Page, files: readonly unknown[], theme: 'dark' | 'light') {
  await installCalmPrismFixture(page, theme);
  await page.addInitScript(() => {
    localStorage.setItem('aura.language', 'it');
  });
  await page.route('**/api/approvals', (route) => route.fulfill({ json: [mail(files)] }));
  await page.route('**/api/approvals/f1/files/*', (route) =>
    files.length < 3 || route.request().url().endsWith('/0')
      ? route.fulfill({ contentType: 'image/svg+xml', body: TALL })
      : route.fulfill({ status: 404, body: 'file not found' }),
  );
  await openCalmPrism(page);
}

for (const theme of ['dark', 'light'] as const) {
  for (const [name, files] of [
    ['one', [file('cantiere.png', 'image/png', 3_250_000)]],
    [
      'two',
      [file('cantiere.png', 'image/png', 3_250_000), file('tetto.png', 'image/png', 3_250_000)],
    ],
    [
      'several',
      [
        file('cantiere.png', 'image/png', 3_250_000),
        file('persa.jpg', 'image/jpeg', 840_000),
        file(LONG, 'application/pdf', 120_000),
      ],
    ],
  ] as const) {
    test(`${name} on a card, ${theme}`, async ({ page, isMobile }, testInfo) => {
      await page.setViewportSize(
        isMobile ? { width: 360, height: 740 } : { width: 1280, height: 900 },
      );
      await open(page, files, theme);
      const card = page.getByTestId('thread-approvals');
      const send = card.getByRole('button', { name: 'Invia', exact: true });
      await expect(send).toBeEnabled({ timeout: 15_000 });

      const picture = card.getByRole('img', { name: 'Anteprima di cantiere.png' });
      await expect
        .poll(() => picture.evaluate((img) => (img as HTMLImageElement).naturalHeight))
        .toBe(4000);
      const box = await picture.boundingBox();
      expect(box?.height).toBeGreaterThan(60);
      expect(box?.height).toBeLessThanOrEqual(160);
      await expect(card.getByRole('listitem')).toHaveCount(files.length);
      await expect(card.getByText('cantiere.png 3,1 MB')).toBeVisible();
      if (name === 'several') {
        await expect(card.getByRole('img', { name: 'Anteprima di persa.jpg' })).toHaveCount(0);
        await expect(card.getByText('persa.jpg 820,3 KB')).toBeVisible();
      }
      if (name !== 'several') {
        await expect(send).toBeInViewport({ ratio: 1 });
      }
      const wider = await page.evaluate(
        () => document.documentElement.scrollWidth - document.documentElement.clientWidth,
      );
      expect(wider).toBeLessThanOrEqual(0);
      await testInfo.attach(`${name}-${theme}.png`, {
        body: await page.screenshot(),
        contentType: 'image/png',
      });
      await send.scrollIntoViewIfNeeded();
      await expect(send).toBeInViewport({ ratio: 1 });
      await testInfo.attach(`${name}-${theme}-answers.png`, {
        body: await page.screenshot(),
        contentType: 'image/png',
      });
    });
  }
}
