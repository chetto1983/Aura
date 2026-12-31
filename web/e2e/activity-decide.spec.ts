import { expect, test, type Page, type TestInfo } from '@playwright/test';
import { mail } from './support/approvalMail';
import {
  CONV_ID,
  installCalmPrismFixture,
  openCalmPrism,
  type CalmPrismTheme,
} from './support/calmPrismFixture';

// A mail raised in one conversation, corrected and sent from the side panel with another one open
// (spec 2026-12-22 "Decide from the panel"). What needs a browser: the card in the panel's width,
// on a phone too, and that the open conversation does not move.

const RAISED_IN = '99999999-9999-4999-8999-999999999999';
const TOOL = 'mail__send_message';
const SUBJECT = 'Offerta quadri della linea 3, con i tempi di consegna aggiornati';
const BODY = 'Buongiorno Anna,\nin allegato quanto richiesto.\n\nUn saluto';

const waitingMail = (token: string, subject: string) => ({
  ...mail(token, subject, BODY),
  conversation_id: RAISED_IN,
});

async function openPanel(page: Page, theme: CalmPrismTheme, isMobile: boolean) {
  await installCalmPrismFixture(page, theme, false, false);
  await page.addInitScript(() => {
    localStorage.setItem('aura.language', 'it');
  });
  let waiting = [waitingMail('m1', SUBJECT), waitingMail('m2', 'Sopralluogo di giovedì')];
  const posts: unknown[] = [];
  const runs: string[] = [];
  const conversation = (id: string, title: string) => ({
    ID: id,
    Title: title,
    TitleSet: true,
    IdentityID: 'operator',
    Status: 'active',
    Model: 'fixture',
    TotalInputTokens: 0,
    TotalOutputTokens: 0,
    TotalCachedTokens: 0,
    TotalCostUSD: 0,
    CreatedAt: '2026-07-15T09:00:00Z',
  });
  const both = [conversation(CONV_ID, 'Aperta'), conversation(RAISED_IN, 'Preventivi di Anna')];
  await page.route('**/api/conversations*', (route) => route.fulfill({ json: both }));
  await page.route('**/api/approvals', (route) => route.fulfill({ json: waiting }));
  await page.route('**/api/approvals/*/message', (route) =>
    route.fulfill({
      json: {
        fields: [
          { name: 'subject', value: SUBJECT },
          { name: 'body', value: BODY },
        ],
      },
    }),
  );
  await page.route('**/api/approvals/*/resolve', async (route) => {
    const token = new URL(route.request().url()).pathname.split('/').at(-2) ?? '';
    posts.push({ token, ...(route.request().postDataJSON() as object) });
    waiting = waiting.filter((row) => row.token !== token);
    await route.fulfill({
      json: { outcome: waiting.length > 0 ? 'pending' : 'continued', remaining: waiting.length },
    });
  });
  page.on('request', (request) => {
    if (request.url().endsWith('/agent/run')) runs.push(request.url());
  });
  await openCalmPrism(page);
  await expect(page.getByText('release_evidence_check')).toBeAttached({ timeout: 15_000 });
  if (isMobile) await page.getByRole('button', { name: /^Attività/ }).click();
  else await page.getByRole('tab', { name: /^Approvazioni/ }).click();
  return { posts, runs };
}

// A phone's panel is a sheet without tabs.
const panel = (page: Page) =>
  page
    .getByRole('tabpanel', { name: /^Approvazioni/ })
    .or(page.getByRole('dialog', { name: 'Attività' }));
const row = (page: Page, name: string) => panel(page).getByRole('button', { name });
const answer = (page: Page, name: string) => panel(page).getByRole('button', { name, exact: true });

async function attach(page: Page, testInfo: TestInfo, name: string) {
  await testInfo.attach(`${name}.png`, {
    body: await page.screenshot(),
    contentType: 'image/png',
  });
}

/** Every control of the panel is inside it, and a finger can hit the ones that answer. */
async function expectFits(page: Page) {
  const report = await panel(page).evaluate((element) => {
    const edge = element.getBoundingClientRect();
    const controls = [...element.querySelectorAll('button, a, input, textarea, dl')];
    return {
      overflow: element.scrollWidth - element.clientWidth,
      outside: controls.filter((control) => {
        const box = control.getBoundingClientRect();
        return box.left < edge.left || box.right > edge.right + 0.5;
      }).length,
      small: controls.filter(
        (control) =>
          control.tagName === 'BUTTON' && Math.round(control.getBoundingClientRect().height) < 44,
      ).length,
    };
  });
  expect(report).toEqual({ overflow: 0, outside: 0, small: 0 });
}

test.beforeEach(async ({ page, isMobile }) => {
  await page.setViewportSize(isMobile ? { width: 360, height: 780 } : { width: 1280, height: 900 });
});

for (const theme of ['dark', 'light'] as const) {
  test(`a mail is corrected and sent from the panel, ${theme}`, async ({
    page,
    isMobile,
  }, testInfo) => {
    const { posts, runs } = await openPanel(page, theme, isMobile);
    await expect(row(page, SUBJECT)).toHaveAttribute('aria-expanded', 'false');
    await expect(panel(page).getByRole('link', { name: 'Preventivi di Anna' })).toHaveCount(2);
    await expectFits(page);
    await attach(page, testInfo, 'closed');

    await row(page, SUBJECT).click();
    await expect(answer(page, 'Invia')).toBeEnabled();
    await expect(panel(page).getByTestId('approval-args')).toContainText('Un saluto');
    await expectFits(page);
    // The row wraps here: the two answers stay together.
    const decline = await answer(page, 'Non inviare').boundingBox();
    expect(decline?.y).toBe((await answer(page, 'Invia').boundingBox())?.y);
    await attach(page, testInfo, 'open');

    await answer(page, 'Modifica').click();
    await expect(panel(page).getByLabel('Oggetto', { exact: true })).toBeFocused();
    await panel(page).getByLabel('Oggetto', { exact: true }).fill('Offerta aggiornata');
    await expect(answer(page, 'Salva')).toBeInViewport({ ratio: 1 });
    await expectFits(page);
    await attach(page, testInfo, 'fields');
    await answer(page, 'Salva').click();
    await expect(panel(page).getByTestId('approval-args')).toContainText('Offerta aggiornata');
    await attach(page, testInfo, 'saved');

    await answer(page, 'Invia').dblclick();
    const next = row(page, 'Sopralluogo di giovedì');
    await expect(panel(page).getByRole('button', { name: 'Messaggio da inviare' })).toHaveCount(1);
    await expect(next).toBeFocused();
    await expect(next).toHaveAttribute('aria-expanded', 'false');
    await next.click();
    await answer(page, 'Non inviare').click();
    await expect(panel(page).getByRole('heading', { name: 'Da decidere' })).toHaveCount(0);
    // A sheet's content takes the focus, not the dialog around it.
    const rest = isMobile ? panel(page).locator('[data-approvals-panel]') : panel(page);
    await expect(rest).toBeFocused();

    expect(posts).toEqual([
      {
        token: 'm1',
        action: 'accept',
        content: `gateway_scope:once:${TOOL}`,
        edits: { subject: 'Offerta aggiornata' },
        continue: true,
      },
      { token: 'm2', action: 'decline', continue: true },
    ]);
    // The conversation on screen stayed where it was, and nothing ran in it.
    expect(new URL(page.url()).pathname).toBe(`/c/${CONV_ID}`);
    await expect(page.getByText('release_evidence_check')).toBeAttached();
    expect(runs).toEqual([]);
  });
}

test('the longer permissions open inside the page', async ({ page, isMobile }) => {
  const { posts } = await openPanel(page, 'dark', isMobile);
  await row(page, SUBJECT).click();
  const more = panel(page).locator('button[aria-haspopup="menu"]');
  await expect(more).toBeEnabled();
  await more.click();
  const items = page.getByRole('menuitem');
  await expect(items).toHaveCount(2);
  const width = page.viewportSize()?.width ?? 0;
  for (const item of await items.all()) {
    const box = await item.boundingBox();
    if (box === null) throw new Error('the menu is not drawn');
    expect(box.x).toBeGreaterThanOrEqual(0);
    expect(box.x + box.width).toBeLessThanOrEqual(width);
  }
  await items.first().click();
  await expect(panel(page).getByRole('button', { name: 'Messaggio da inviare' })).toHaveCount(1);
  expect(posts).toMatchObject([{ content: `gateway_scope:session:${TOOL}` }]);
});
