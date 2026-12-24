import { expect, test, type Page } from '@playwright/test';
import { clickAddFiles } from './support/attach';
import { CONV_ID } from './support/calmPrismFixture';
import {
  boxOf,
  composer,
  heightOf,
  inThread,
  json,
  KEYBOARD_OPEN,
  LAST,
  NARROW,
  openThread,
  PHONE,
  sheet,
  SIDE,
  thread,
} from './support/phoneFrame';

// The composer's one row on a phone, and its "+" sheet.

const LONG_NAME = 'offerta-per-la-sostituzione-dei-quadri-elettrici-del-capannone-nord';
const SKILLS = [
  { name: 'pdf', description: 'Read and write PDF files', type: 'instruction' },
  { name: LONG_NAME, description: 'A skill with a long name, and a long line under it too.' },
  ...Array.from({ length: 12 }, (_, i) => ({
    name: `skill-${String(i + 1)}`,
    description: 'One of many.',
  })),
];

const card = (page: Page) => page.getByTestId('chat-composer');
const button = (page: Page, name: string) => card(page).getByRole('button', { name, exact: true });
const more = (page: Page) => button(page, 'Add or adjust');
const adjust = (page: Page) => sheet(page, 'Add or adjust');

function open(page: Page, routes?: () => Promise<void>) {
  return openThread(page, [], async () => {
    await page.route('**/api/composer/skills', (route) => route.fulfill(json({ skills: SKILLS })));
    await page.route('**/api/composer/reasoning-capabilities', (route) =>
      route.fulfill(
        json({ levels: ['auto', 'off', 'low', 'high'], default: 'auto', detected: true }),
      ),
    );
    await routes?.();
  });
}

const runBody = (page: Page) =>
  page
    .waitForRequest((request) => request.url().endsWith('/agent/run'))
    .then(
      (request) =>
        request.postDataJSON() as {
          aura?: { effort?: string; skill?: string };
          messages: { content: string }[];
        },
    );

// Every button of the row is a thumb wide, inside the page, and at the row's bottom.
async function expectRow(page: Page, names: readonly string[]) {
  const width = page.viewportSize()?.width ?? 0;
  const field = await boxOf(composer(page));
  for (const name of names) {
    const box = await boxOf(button(page, name));
    expect(box.width, name).toBeGreaterThanOrEqual(44);
    expect(box.height, name).toBeGreaterThanOrEqual(44);
    expect(box.x, name).toBeGreaterThanOrEqual(0);
    expect(box.x + box.width, name).toBeLessThanOrEqual(width);
    expect(Math.abs(box.y + box.height - (field.y + field.height)), name).toBeLessThan(2);
  }
  await expect(card(page).locator('button:visible')).toHaveCount(names.length);
}

test.use({ viewport: PHONE, hasTouch: true, isMobile: true });

for (const size of [PHONE, NARROW]) {
  test(`writes in one row of 48px (at ${String(size.width)})`, async ({ page }) => {
    await open(page);
    await page.setViewportSize(size);
    // The card at the new page's bottom: until then its parts are measured in two layouts.
    await expect
      .poll(async () => {
        const box = await boxOf(card(page));
        return Math.abs(size.height - (box.y + box.height));
      })
      .toBeLessThan(1);
    expect(await heightOf(card(page))).toBeCloseTo(48, 0);
    await expectRow(page, ['Add or adjust', 'Dictate']);

    await composer(page).fill('Hello');
    await expectRow(page, ['Add or adjust', 'Dictate', 'Send message']);
    expect((await boxOf(composer(page))).width).toBeGreaterThan(130);
    expect(await heightOf(card(page))).toBeCloseTo(48, 0);
  });
}

test('keeps the end of the last answer in sight as the text grows', async ({ page }, testInfo) => {
  await open(page);
  const heights: Record<string, number> = {};

  await composer(page).click();
  await page.setViewportSize(KEYBOARD_OPEN);
  await composer(page).fill('One line.\nAnother line.\nA third.');
  await expect.poll(() => inThread(page.getByText(LAST))).toBe(true);
  heights['360x471 three lines, thread'] = await heightOf(thread(page));
  heights['360x471 three lines, row'] = await heightOf(card(page));

  await composer(page).fill(Array.from({ length: 10 }, (_, i) => `Line ${String(i)}`).join('\n'));
  await expect
    .poll(() => heightOf(composer(page)))
    .toBeLessThanOrEqual(KEYBOARD_OPEN.height * 0.4 + 1);
  await expect.poll(() => inThread(page.getByText(LAST))).toBe(true);
  await expectRow(page, ['Add or adjust', 'Dictate', 'Send message']);
  heights['360x471 ten lines, field'] = await heightOf(composer(page));
  heights['360x471 ten lines, thread'] = await heightOf(thread(page));

  await composer(page).blur();
  await page.setViewportSize(PHONE);
  await composer(page).fill('One line.\nAnother line.\nA third.');
  await expect.poll(() => inThread(page.getByText(LAST))).toBe(true);
  heights['360x726 three lines, thread'] = await heightOf(thread(page));

  await page.setViewportSize(SIDE);
  await expect.poll(() => inThread(page.getByText(LAST))).toBe(true);
  heights['726x328 three lines, thread'] = await heightOf(thread(page));

  await testInfo.attach('heights.json', {
    body: JSON.stringify(heights),
    contentType: 'application/json',
  });
  console.log(testInfo.project.name, JSON.stringify(heights));
});

test('attaches from "+": the sheet closes and the picker’s file is taken', async ({ page }) => {
  await open(page);
  const chooser = page.waitForEvent('filechooser');
  await clickAddFiles(page);
  await (
    await chooser
  ).setFiles({ name: 'photo.txt', mimeType: 'text/plain', buffer: Buffer.from('x') });

  await expect(page.getByRole('dialog')).toHaveCount(0);
  await expect(card(page).getByText('photo.txt')).toBeVisible();
  // No presign route here, so the upload fails: the chip says so and the row is still whole.
  await expect(card(page).getByText('Failed', { exact: true })).toBeVisible();
  for (const name of ['Add or adjust', 'Send message', 'Remove photo.txt']) {
    const box = await boxOf(card(page).getByRole('button', { name }));
    expect(box.x + box.width).toBeLessThanOrEqual(PHONE.width);
  }
});

// The wide layout's paperclip unmounts as the page narrows: the picker it opened still answers.
test('takes the file of a picker opened wide and answered upright', async ({ page }) => {
  await open(page);
  await page.setViewportSize({ width: 900, height: 700 });
  const chooser = page.waitForEvent('filechooser');
  await button(page, 'Add files').click();
  const picker = await chooser;

  await page.setViewportSize(PHONE);
  await expect(more(page)).toBeVisible();
  await picker.setFiles({ name: 'turned.txt', mimeType: 'text/plain', buffer: Buffer.from('x') });

  await expect(card(page).getByText('turned.txt')).toBeVisible();
});

test('sets the effort in the sheet, with no list over it', async ({ page }) => {
  await open(page);
  await more(page).click();
  const actions = adjust(page);
  const effort = actions.getByRole('group', { name: /Reasoning effort/ });
  for (const level of await effort.getByRole('button').all()) {
    expect((await boxOf(level)).height).toBeGreaterThanOrEqual(44);
  }
  await effort.getByRole('button', { name: 'High' }).click();
  await expect(effort.getByRole('button', { name: 'High' })).toHaveAttribute(
    'aria-pressed',
    'true',
  );
  await expect(effort).toHaveAccessibleName('Reasoning effort High');
  await expect(page.getByRole('listbox')).toHaveCount(0);
  await expect(page.getByRole('dialog')).toHaveCount(1);
  await page.keyboard.press('Escape');
  await expect(more(page)).toBeFocused();

  await composer(page).fill('Think.');
  const sent = runBody(page);
  await button(page, 'Send message').click();
  expect((await sent).aura?.effort).toBe('high');
});

test('writes a chosen skill into the message and returns to the field', async ({ page }) => {
  await open(page);
  await composer(page).fill('the tables');
  await composer(page).click();
  await page.setViewportSize(KEYBOARD_OPEN);
  await more(page).click();
  const actions = adjust(page);
  await expect(actions).toBeVisible();
  // The keyboard leaves and the page grows: the sheet stays, at the bottom.
  await page.setViewportSize(PHONE);
  await page.waitForTimeout(800);
  await expect(actions).toBeVisible();
  const box = await boxOf(actions);
  expect(box.y + box.height).toBeCloseTo(PHONE.height, 0);

  await actions.getByRole('button', { name: /^pdf/ }).click();
  await expect(page.getByRole('dialog')).toHaveCount(0);
  await expect(composer(page)).toHaveValue('/pdf the tables');
  await expect(composer(page)).toBeFocused();
  await expect(page.getByRole('listbox')).toHaveCount(0);

  const sent = runBody(page);
  await button(page, 'Send message').click();
  const body = await sent;
  expect(body.aura?.skill).toBe('pdf');
  expect(body.messages.at(-1)?.content).toBe('/pdf the tables');
});

test('fits a long skill name at 320px, and an empty draft takes the skill', async ({ page }) => {
  await open(page);
  await page.setViewportSize(NARROW);
  await more(page).click();
  const row = adjust(page).getByRole('button', { name: new RegExp(LONG_NAME) });
  const box = await boxOf(row);
  expect(box.x + box.width).toBeLessThanOrEqual(NARROW.width);
  expect(box.height).toBeGreaterThanOrEqual(44);
  await row.click();
  await expect(composer(page)).toHaveValue(`/${LONG_NAME} `);
  await expect(composer(page)).toBeFocused();
  await expect(page.getByRole('listbox')).toHaveCount(0);
});

test('shows Stop while she works, the correction with text, and loses none of it', async ({
  page,
}) => {
  // A run that does not answer until the test ends it.
  let end: () => void = () => undefined;
  const ended = new Promise<void>((resolve) => {
    end = resolve;
  });
  await open(page, async () => {
    await page.route('**/agent/run', async (route) => {
      await ended;
      await route.abort();
    });
  });
  await composer(page).fill('Go.');
  await button(page, 'Send message').click();
  await expect(button(page, 'Stop the current response')).toBeVisible();
  await expectRow(page, ['Add or adjust', 'Stop the current response']);

  await composer(page).fill('Also the totals');
  await expectRow(page, [
    'Add or adjust',
    'Redirect the current turn',
    'Stop the current response',
  ]);

  await button(page, 'Stop the current response').click();
  await expectRow(page, ['Add or adjust', 'Dictate', 'Send message']);
  await expect(composer(page)).toHaveValue('Also the totals');
  end();
});

// The buttons the hint names are in sight: it is read out, and takes no row.
test('keeps the hint of a run it found going out of sight', async ({ page }) => {
  await open(page, async () => {
    await page.route(`**/api/conversations/${CONV_ID}`, (route) =>
      route.fulfill(
        json({
          ID: CONV_ID,
          Title: 'Calm Prism review',
          TitleSet: true,
          Status: 'active',
          CreatedAt: '2026-12-23T08:00:00Z',
          TotalInputTokens: 0,
          TotalOutputTokens: 0,
          TotalCachedTokens: 0,
          TotalCostUSD: 0,
          live_run_id: 'r1',
        }),
      ),
    );
    // Never answered: the run goes on for as long as the test looks.
    await page.route('**/agent/**', () => undefined);
  });
  const hint = page.getByText('A run is still in progress.');
  await expect(hint).toBeAttached();
  expect((await boxOf(hint)).height).toBeLessThanOrEqual(1);
});

test('sends what a predictive keyboard is still composing', async ({ page, browserName }) => {
  test.skip(browserName !== 'chromium', 'composition is driven over CDP');
  await open(page);
  await composer(page).click();
  const cdp = await page.context().newCDPSession(page);
  await cdp.send('Input.imeSetComposition', { text: 'Ciao', selectionStart: 4, selectionEnd: 4 });
  await expect(button(page, 'Send message')).toBeVisible();
  const sent = runBody(page);
  await button(page, 'Send message').click();
  expect((await sent).messages.at(-1)?.content).toBe('Ciao');
  await cdp.detach();
});

test('keeps the draft, the files and the focus across 48rem', async ({ page }) => {
  await open(page);
  for (const name of ['one.txt', 'two.txt']) {
    const chooser = page.waitForEvent('filechooser');
    await clickAddFiles(page);
    await (await chooser).setFiles({ name, mimeType: 'text/plain', buffer: Buffer.from('x') });
    await expect(card(page).getByText(name)).toBeVisible();
  }
  await composer(page).fill('Keep this.');
  await composer(page).evaluate((element) => {
    element.setAttribute('data-same', '');
  });
  await composer(page).focus();

  for (const width of [800, 360]) {
    await page.setViewportSize({ width, height: PHONE.height });
    await expect(composer(page)).toHaveAttribute('data-same', '');
    await expect(composer(page)).toHaveValue('Keep this.');
    await expect(composer(page)).toBeFocused();
    await expect(card(page).getByText('one.txt')).toBeVisible();
    await expect(card(page).getByText('two.txt')).toBeVisible();
  }
  await expect(more(page)).toBeVisible();
});
