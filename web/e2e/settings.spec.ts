import { expect, test, type Locator, type Page } from '@playwright/test';
import { gotoAuthenticated } from './auth';
import { drawerButton, openPage } from './support/openPage';

// The settings over the real shell, router and history: one list, one page per topic. The person's
// own settings are fixtures, so nothing here is written to the stack.

const PHONE = { width: 360, height: 726 };

async function installSettings(page: Page) {
  const answers: [string, unknown][] = [
    ['push/key', { publicKey: 'BKey' }],
    ['mail-alert', { enabled: true, sentence: 'clienti', memory: false, documents: true }],
    ['quiet-hours', { start: '22:00', end: '07:00' }],
    ['profile', { name: 'Ada', interests: ['vela'] }],
  ];
  for (const [path, json] of answers) {
    await page.route(`**/api/${path}`, (route) => route.fulfill({ json }));
  }
  // Allowed but not subscribed: the switch is there, and off.
  await page.context().grantPermissions(['notifications']);
}

const list = (page: Page) => page.getByRole('navigation', { name: 'Settings', exact: true });
const row = (page: Page, name: string) => list(page).getByRole('button', { name, exact: true });
/** The page's only h1: in the page on a desktop, in the shell's bar on a phone. */
const title = (page: Page, name: string) => page.getByRole('heading', { level: 1, name });
const arrow = (page: Page) => page.getByRole('button', { name: 'Back', exact: true });
const deviceSwitch = (page: Page) =>
  page.getByRole('switch', { name: 'Notifications on this device' });
const historyLength = (page: Page) => page.evaluate(() => window.history.length);

async function expectNoSidewaysScroll(page: Page, where: string) {
  const overflow = await page.evaluate(() => {
    const wide = [...document.querySelectorAll('.aura-shell, .aura-shell *')].filter(
      (element) =>
        element.scrollWidth > element.clientWidth + 1 &&
        ['auto', 'scroll'].includes(getComputedStyle(element).overflowX),
    );
    const past = [...document.querySelectorAll('.shell-main button, .shell-main label')].filter(
      (element) => element.getBoundingClientRect().right > window.innerWidth + 1,
    );
    return {
      page: document.documentElement.scrollWidth - window.innerWidth,
      inside: [...wide, ...past].map((element) => element.outerHTML.slice(0, 120)),
    };
  });
  expect(overflow.page, where).toBeLessThanOrEqual(0);
  expect(overflow.inside, where).toEqual([]);
}

/** No label of the list is broken inside a word: each word is drawn on one line. */
async function expectWholeWords(listed: Locator) {
  const broken = await listed.locator('[data-slot=item-title]').evaluateAll((titles) =>
    titles.flatMap((title) => {
      const text = title.firstChild;
      if (text === null) return [];
      return [...(text.textContent ?? '').matchAll(/\S+/g)].flatMap((word) => {
        const range = document.createRange();
        range.setStart(text, word.index);
        range.setEnd(text, word.index + word[0].length);
        return range.getClientRects().length > 1 ? [word[0]] : [];
      });
    }),
  );
  expect(broken).toEqual([]);
}

test.describe('on a phone', () => {
  test.beforeEach(async ({ page }, testInfo) => {
    test.skip(testInfo.project.name !== 'mobile-chrome', 'the phone’s layout');
    await page.setViewportSize(PHONE);
    await installSettings(page);
  });

  test('reaches the notifications’ switch in four taps, without a scroll', async ({ page }) => {
    await gotoAuthenticated(page, '/');
    let taps = 0;
    const tap = async (target: Locator) => {
      await target.tap();
      taps += 1;
    };

    await tap(drawerButton(page).first());
    const drawer = page.getByRole('dialog', { name: 'Aura' });
    await expect(drawer).toBeVisible();
    await tap(drawer.getByRole('button', { name: 'More', exact: true }));
    const more = page.getByRole('dialog', { name: 'More' });
    await tap(more.getByRole('button', { name: 'Settings', exact: true }));
    await tap(row(page, 'Notifications'));

    await expect(deviceSwitch(page)).toBeInViewport({ ratio: 1 });
    expect(taps).toBeLessThanOrEqual(4);
  });

  test('the arrow and Back return to the row, then Back to the chat', async ({ page }) => {
    await gotoAuthenticated(page, '/');
    const shell = page.locator('.aura-shell');
    await expect(shell).toHaveAttribute('data-surface', 'chat', { timeout: 15_000 });
    await openPage(page, 'Settings');
    await row(page, 'Shared links').tap();
    await expect(title(page, 'Shared links')).toHaveCount(1);
    // The panel inside the page is a region of the same name.
    await expect(
      page.getByRole('region', { name: 'Shared links', exact: true }).first(),
    ).toBeFocused();
    await expect(list(page)).toHaveCount(0);

    // The arrow goes back in the history: it adds nothing, and the next Back leaves the settings.
    const before = await historyLength(page);
    await arrow(page).tap();
    await expect(row(page, 'Shared links')).toBeFocused();
    await expect(arrow(page)).toHaveCount(0);
    expect(await historyLength(page)).toBe(before);
    await row(page, 'Shared links').tap();
    await expect(title(page, 'Shared links')).toBeVisible();
    await page.goBack();
    await expect(row(page, 'Shared links')).toBeFocused();
    await page.goBack();
    await expect(shell).toHaveAttribute('data-surface', 'chat');
  });

  test('a link opens its page over the list, and a reload keeps the place', async ({ page }) => {
    await gotoAuthenticated(page, '/?settings=reminders');
    await expect(title(page, 'Reminders and results')).toBeVisible({ timeout: 15_000 });
    await expect(page).toHaveURL(/\/$/);
    await page.reload();
    await expect(title(page, 'Reminders and results')).toBeVisible({ timeout: 15_000 });
    await arrow(page).tap();
    await expect(title(page, 'Notifications')).toBeVisible();
    await arrow(page).tap();
    await expect(list(page)).toBeVisible();
  });

  test('asks before Back loses the profile, also on two Backs in a row', async ({ page }) => {
    await page.setViewportSize({ width: 320, height: 640 });
    await gotoAuthenticated(page, '/');
    await openPage(page, 'Settings');
    await row(page, 'Your profile').tap();
    await page.getByText('More about you', { exact: true }).tap();
    const interests = page.getByLabel('Interests');
    await interests.fill('vela, ');
    await interests.fill('vela, orto');
    await expectNoSidewaysScroll(page, 'Your profile');
    await expect(interests).toHaveCSS('font-size', '16px');
    const question = page.getByRole('dialog', { name: 'You have unsaved changes' });
    const stay = async () => {
      await expect(question).toBeVisible();
      await question.getByRole('button', { name: 'Stay' }).tap();
      await expect(question).toHaveCount(0);
      await expect(title(page, 'Your profile')).toBeVisible();
      await expect(interests).toHaveValue('vela, orto');
    };

    await page.goBack();
    await stay();
    // Two presses one behind the other, the second before the question has come. In the same
    // task (0 ms, which no hand can do) the router loses its place: measured 2026-12-24.
    await page.evaluate(() => {
      window.history.back();
      window.setTimeout(() => {
        window.history.back();
      }, 50);
    });
    await stay();
    await arrow(page).tap();
    await stay();

    await page.goBack();
    await question.getByRole('button', { name: 'Leave without saving' }).tap();
    await expect(row(page, 'Your profile')).toBeVisible();
    await expect(question).toHaveCount(0);
  });

  test('nothing is cut at 320 px', async ({ page }) => {
    await page.setViewportSize({ width: 320, height: 640 });
    await gotoAuthenticated(page, '/');
    await openPage(page, 'Settings');
    await expect(row(page, 'Notifications')).toBeVisible({ timeout: 15_000 });
    await expectNoSidewaysScroll(page, 'the list');

    await row(page, 'Notifications').tap();
    await expect(deviceSwitch(page)).toBeVisible();
    await expect(page.getByLabel('From')).toBeVisible();
    await expectNoSidewaysScroll(page, 'Notifications');

    for (const [name, control] of [
      ['Which mail matters', page.getByRole('textbox', { name: 'Alert me for…' })],
      ['Reminders and results', page.getByRole('radio', { name: 'Telegram' })],
    ] as const) {
      await page.getByRole('button', { name }).tap();
      await expect(control).toBeAttached();
      await expectNoSidewaysScroll(page, name);
      await page.goBack();
      await expect(deviceSwitch(page)).toBeVisible();
    }
  });
});

// The phone's two widths and a desktop's, in one browser.
for (const width of [320, 360, 1280]) {
  test(`Appearance and language applies at once and nothing is cut at ${String(width)} px`, async ({
    page,
  }, testInfo) => {
    test.skip(testInfo.project.name !== 'chrome', 'it sets its own width');
    await page.setViewportSize({ width, height: width < 768 ? 726 : 800 });
    await page.emulateMedia({ colorScheme: 'light' });
    await installSettings(page);
    await gotoAuthenticated(page, '/?settings=appearance');
    const html = page.locator('html');
    const device = page.getByRole('radio', { name: 'Same as the device' });
    // Nothing stored: dark, on a light device too.
    await expect(device).toBeVisible({ timeout: 15_000 });
    await expect(html).toHaveAttribute('data-theme', 'dark');
    await expectNoSidewaysScroll(page, 'Appearance and language');

    await page.getByText('Same as the device', { exact: true }).click();
    await expect(html).toHaveAttribute('data-theme', 'light');
    await page.emulateMedia({ colorScheme: 'dark' });
    await expect(html).toHaveAttribute('data-theme', 'dark');
    await page.reload();
    await expect(device).toBeChecked({ timeout: 15_000 });
    await expect(html).toHaveAttribute('data-theme', 'dark');

    await page.getByText('Italiano', { exact: true }).click();
    await expect(html).toHaveAttribute('lang', 'it');
    await expect(page.getByRole('switch', { name: 'Aura si muove' })).toBeVisible();
    await expectNoSidewaysScroll(page, 'Aspetto e lingua');
    // The list beside its longest state: a phone goes back to it, a desktop has it there.
    if (width < 768) await page.getByRole('button', { name: 'Indietro', exact: true }).click();
    const listed = page.getByRole('navigation', { name: 'Impostazioni', exact: true });
    await expect(listed.getByText('Automatico', { exact: true })).toBeVisible();
    await expectWholeWords(listed);
    await expectNoSidewaysScroll(page, 'the list');
    if (width < 768) await listed.getByRole('button', { name: 'Aspetto e lingua' }).click();
    await page.getByText('English', { exact: true }).click();
    await expect(html).toHaveAttribute('lang', 'en');
  });
}

test('a desktop keeps the list beside the page, one entry per topic', async ({
  page,
}, testInfo) => {
  test.skip(testInfo.project.name !== 'chrome', 'the desktop’s layout');
  await page.setViewportSize({ width: 1280, height: 800 });
  await installSettings(page);
  await gotoAuthenticated(page, '/');
  await openPage(page, 'Settings');
  await expect(title(page, 'Notifications')).toBeVisible({ timeout: 15_000 });
  await expect(row(page, 'Notifications')).toHaveAttribute('aria-current', 'page');

  const before = await historyLength(page);
  await row(page, 'Your profile').click();
  await expect(row(page, 'Your profile')).toHaveAttribute('aria-current', 'page');
  await row(page, "Aura's permissions").click();
  await expect(title(page, "Aura's permissions")).toBeVisible();
  // Chosen again in the header, the settings stay where they are.
  await openPage(page, 'Settings');
  await expect(title(page, "Aura's permissions")).toBeVisible();
  expect(await historyLength(page)).toBe(before + 2);

  const [column, shown] = [
    await list(page).boundingBox(),
    await title(page, "Aura's permissions").boundingBox(),
  ];
  expect((column?.x ?? 0) + (column?.width ?? 0)).toBeLessThanOrEqual(shown?.x ?? 0);
  await page.goBack();
  await expect(row(page, 'Your profile')).toHaveAttribute('aria-current', 'page');
  await page.goBack();
  await expect(title(page, 'Notifications')).toBeVisible();
});
