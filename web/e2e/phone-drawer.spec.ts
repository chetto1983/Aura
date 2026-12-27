import { expect, test, type Page } from '@playwright/test';
import { CONV_ID } from './support/calmPrismFixture';
import {
  boxOf,
  expectWholeBar,
  fontSizeOf,
  heightOf,
  json,
  KEYBOARD_OPEN,
  NARROW,
  openThread,
  PHONE,
  sheet,
  TURNED,
} from './support/phoneFrame';

// The phone's one drawer: seven pages, the conversations with all the room left, and a last row
// near the thumb.

const LONG = 'A conversation whose title goes on well past what a narrow drawer can show';

function record(ID: string, Title: string, Status = 'active') {
  return {
    ID,
    Title,
    TitleSet: true,
    IdentityID: 'operator',
    Status,
    Model: 'm',
    TotalInputTokens: 0,
    TotalOutputTokens: 0,
    TotalCachedTokens: 0,
    TotalCostUSD: 0,
    CreatedAt: '2026-07-16T09:00:00Z',
  };
}

const ROWS = [
  record(CONV_ID, 'Calm Prism review'),
  record('c-long', `${LONG} at all`),
  record('c-old', 'Put away', 'archived'),
  ...Array.from({ length: 200 }, (_, i) =>
    record(`c-${String(i)}`, `Switchboard quote ${String(i)}`),
  ),
];

async function serve(page: Page, rows: typeof ROWS, searchStatus: number) {
  await page.route(
    (url) => url.pathname === '/api/conversations',
    (route) => {
      const archived = new URL(route.request().url()).searchParams.get('archived') === 'true';
      return route.fulfill(json(rows.filter((row) => archived || row.Status !== 'archived')));
    },
  );
  await page.route(
    (url) => url.pathname === '/api/conversations/search',
    (route) => {
      const query = new URL(route.request().url()).searchParams.get('q') ?? '';
      const hits = rows
        .filter((row) => row.Title.toLowerCase().includes(query.toLowerCase()))
        .map((row) => ({
          ConversationID: row.ID,
          Seq: 3,
          Content: `What was said about the ${query} and the delivery of it`,
        }));
      return route.fulfill({ ...json(hits), status: searchStatus });
    },
  );
}

async function openDrawer(page: Page, rows = ROWS, searchStatus = 200) {
  await openThread(page, [], () => serve(page, rows, searchStatus));
  await page.getByRole('button', { name: 'Menu' }).click();
  const drawer = sheet(page, 'Aura');
  await expect(drawer.getByRole('button', { name: 'New chat' })).toBeVisible();
  return drawer;
}

const list = (page: Page) => sheet(page, 'Aura').locator('[data-chat-list]');
const pages = (page: Page) => sheet(page, 'Aura').getByRole('navigation', { name: 'Modes' });
const lastRow = (page: Page) =>
  sheet(page, 'Aura')
    .getByRole('button', { name: 'New chat' })
    .locator('xpath=..')
    .getByRole('button');

// What holds the pages, the list and the last row: it scrolls only on a short page.
const overflowOfDrawer = (page: Page) =>
  pages(page)
    .locator('xpath=../..')
    .evaluate((element) => element.scrollHeight - element.clientHeight);

// The last row, in view as the page stands: nothing is scrolled to reach it.
async function expectLastRowInView(page: Page) {
  const drawer = sheet(page, 'Aura');
  for (const name of ['More', 'Search conversations', 'New chat']) {
    await expect(drawer.getByRole('button', { name })).toBeInViewport({ ratio: 1 });
  }
}

async function expectThumbTargets(page: Page) {
  const buttons = await sheet(page, 'Aura').getByRole('button').filter({ visible: true }).all();
  // The pages, the options, the first rows and the last row; 200 rows are alike.
  for (const button of [...buttons.slice(0, 16), ...buttons.slice(-3)]) {
    const box = await boxOf(button);
    const name = (await button.getAttribute('aria-label')) ?? (await button.innerText());
    expect(box.height, name).toBeGreaterThanOrEqual(44);
    expect(box.width, name).toBeGreaterThanOrEqual(44);
  }
}

test.describe('the drawer on a phone', () => {
  test.use({ viewport: PHONE, hasTouch: true, isMobile: true });

  test('gives the conversations the room, and only they scroll', async ({ page }) => {
    const drawer = await openDrawer(page);

    const names = await pages(page).getByRole('button').allInnerTexts();
    expect(names).toEqual(['Chat', 'Mail', 'Board', 'Documents', 'CRM', 'Studio', 'Graph']);
    const places = await Promise.all((await pages(page).getByRole('button').all()).map(boxOf));
    expect(new Set(places.map((box) => Math.round(box.x))).size).toBe(2);
    await expect(pages(page).getByRole('button', { name: 'Chat' })).toHaveAttribute(
      'aria-current',
      'page',
    );

    const height = await heightOf(list(page));
    console.log(`list ${String(height)} of ${String(PHONE.height)}`);
    expect(height).toBeGreaterThanOrEqual(350);
    expect(await list(page).evaluate((el) => el.scrollHeight > el.clientHeight)).toBe(true);
    expect(await overflowOfDrawer(page)).toBeLessThanOrEqual(1);

    expect((await lastRow(page).allInnerTexts()).map((text) => text.trim())).toEqual([
      'More',
      '',
      'New chat',
    ]);
    const row = await Promise.all((await lastRow(page).all()).map(boxOf));
    expect(row.map((box) => box.x)).toEqual(row.map((box) => box.x).sort((a, b) => a - b));
    for (const box of row) expect(box.y + box.height).toBeLessThanOrEqual(PHONE.height);
    await expectThumbTargets(page);

    await drawer.getByRole('button', { name: 'Switchboard quote 3', exact: true }).click();
    await expect(page.getByRole('dialog')).toHaveCount(0);
    await expect(page).toHaveURL(/\/c\/c-3$/);
  });

  test('searches above the keyboard with three hits to read', async ({ page }) => {
    const drawer = await openDrawer(page);
    await page.setViewportSize(KEYBOARD_OPEN);
    await drawer.getByRole('button', { name: 'Search conversations' }).click();
    const field = drawer.getByRole('searchbox', { name: 'Search conversations' });
    await expect(field).toBeFocused();
    expect(await fontSizeOf(field)).toBe('16px');
    const empty = await boxOf(field);

    await field.fill('switchboard');
    await expect(pages(page)).toHaveCount(0);
    await expect(list(page).locator('li').nth(2)).toBeVisible();
    const box = await boxOf(field);
    expect(box.y).toBeCloseTo(empty.y, 0);
    expect(box.y + box.height).toBeLessThanOrEqual(KEYBOARD_OPEN.height);

    const view = await boxOf(list(page));
    const hits = await Promise.all((await list(page).locator('li').all()).slice(0, 8).map(boxOf));
    const whole = hits.filter((hit) => hit.y >= view.y - 1 && hit.y + hit.height <= box.y);
    console.log(
      `keyboard: list ${String(view.height)}, field at ${String(box.y)}, hits ${String(whole.length)}`,
    );
    expect(whole.length).toBeGreaterThanOrEqual(3);
    // Upright, the list still scrolls by itself with the keyboard open.
    expect(view.height).toBeLessThan(KEYBOARD_OPEN.height);

    await field.fill('');
    await expect(pages(page)).toBeVisible();
    await field.fill('switchboard');
    await page.setViewportSize(PHONE);
    await list(page).getByRole('button', { name: 'Switchboard quote 1', exact: true }).click();
    await expect(page.getByRole('dialog')).toHaveCount(0);
    await expect(page).toHaveURL(/\/c\/c-1$/);
  });

  test('closes its own layers one at a time before the drawer', async ({ page }) => {
    const drawer = await openDrawer(page);
    const stays = async () => {
      await page.keyboard.press('Escape');
      await expect(drawer).toBeVisible();
    };
    const options = drawer.getByRole('button', { name: 'List options' });
    const menu = page.getByRole('menu');

    await list(page).getByRole('button', { name: 'Conversation actions' }).first().click();
    await expect(menu).toBeVisible();
    await stays();
    await expect(menu).toHaveCount(0);

    await options.click();
    await expect(menu).toBeVisible();
    const items = menu.getByRole('menuitem').or(menu.getByRole('menuitemcheckbox'));
    await expect(items).toHaveCount(2);
    for (const item of await items.all()) expect(await heightOf(item)).toBeGreaterThanOrEqual(44);
    await stays();
    await expect(menu).toHaveCount(0);

    await drawer.getByRole('button', { name: 'Search conversations' }).click();
    await drawer.getByRole('searchbox').fill('switchboard');
    await expect(pages(page)).toHaveCount(0);
    await expect(list(page).getByRole('button', { name: 'Calm Prism review' })).toHaveCount(0);
    await options.click();
    await page.getByRole('menuitem', { name: 'Select conversations' }).click();
    const leave = drawer.getByRole('button', { name: 'Cancel selection' });
    await expect(leave).toBeVisible();
    await expect(drawer.getByRole('button', { name: 'New chat' })).toHaveCount(0);
    await expect(options).toBeFocused();
    await stays();
    await expect(leave).toHaveCount(0);
    await stays();
    await expect(drawer.getByRole('searchbox')).toHaveCount(0);
    await expect(drawer.getByRole('button', { name: 'Search conversations' })).toBeFocused();
    await expect(pages(page)).toBeVisible();

    await page.keyboard.press('Escape');
    await expect(drawer).toHaveCount(0);
    await expect(page.getByRole('button', { name: 'Menu' })).toBeFocused();
  });

  test('shows the archived ones, and puts a selection’s actions in the last row', async ({
    page,
  }) => {
    const drawer = await openDrawer(page);
    const options = drawer.getByRole('button', { name: 'List options' });
    await options.click();
    await page.getByRole('menuitemcheckbox', { name: 'Show archived' }).click();
    await expect(drawer.getByRole('button', { name: 'Put away' })).toBeVisible();

    await options.click();
    await page.getByRole('menuitem', { name: 'Select conversations' }).click();
    await drawer.getByRole('checkbox', { name: 'Select Put away' }).click();
    await drawer.getByRole('checkbox', { name: 'Select Calm Prism review' }).click();
    for (const name of ['Cancel selection', 'Archive', 'Unarchive', 'Delete']) {
      const box = await boxOf(drawer.getByRole('button', { name, exact: true }));
      expect(box.height, name).toBeGreaterThanOrEqual(44);
      expect(box.y + box.height, name).toBeLessThanOrEqual(PHONE.height);
    }
    expect(
      await heightOf(drawer.getByRole('checkbox', { name: 'Select all listed conversations' })),
    ).toBeGreaterThanOrEqual(44);

    await drawer.getByRole('button', { name: 'Delete', exact: true }).click();
    const asked = page.getByRole('dialog', { name: 'Delete 2 conversations?' });
    await expect(asked).toBeVisible();
    await asked.getByRole('button', { name: 'Keep conversations' }).click();
    await drawer.getByRole('button', { name: 'Cancel selection' }).click();
    await expect(drawer.getByRole('button', { name: 'New chat' })).toBeVisible();
    await expect(options).toBeFocused();
  });

  test('cuts nothing at 320px', async ({ page }) => {
    const drawer = await openDrawer(page);
    await page.setViewportSize(NARROW);
    const panel = await boxOf(drawer);
    const long = list(page).locator('li').filter({ hasText: LONG });
    const inside = [
      long.getByRole('button', { name: 'Conversation actions' }),
      drawer.getByRole('button', { name: 'List options' }),
      drawer.getByRole('button', { name: 'New chat' }),
      pages(page).getByRole('button', { name: 'Documents' }),
    ];
    for (const part of inside) {
      const box = await boxOf(part);
      expect(box.x + box.width).toBeLessThanOrEqual(panel.x + panel.width);
    }
  });

  test('pins the last row on a phone turned on its side', async ({ page }) => {
    const drawer = await openDrawer(page);
    await page.setViewportSize(TURNED);
    await expectLastRowInView(page);
    const newChat = drawer.getByRole('button', { name: 'New chat' });
    const rowTop = (await boxOf(newChat)).y;

    // The pages and the conversations go up together; the row stays where it is.
    await list(page).locator('li').nth(3).scrollIntoViewIfNeeded();
    await expect(pages(page).getByRole('button', { name: 'Chat' })).not.toBeInViewport();
    await expectLastRowInView(page);
    expect((await boxOf(newChat)).y).toBeCloseTo(rowTop, 0);

    await list(page).evaluate((element) => {
      element.scrollIntoView({ block: 'start' });
    });
    const room = (await boxOf(newChat)).y - (await boxOf(list(page))).y;
    console.log(`turned: ${String(room)} of the list above the last row`);
    expect(room).toBeGreaterThanOrEqual(130);

    await drawer.getByRole('button', { name: 'Search conversations' }).click();
    const field = drawer.getByRole('searchbox', { name: 'Search conversations' });
    await field.fill('switchboard');
    await expect(pages(page)).toHaveCount(0);
    await expect(field).toBeInViewport({ ratio: 1 });
    const top = (await boxOf(field)).y;
    const hit = await boxOf(list(page).locator('li').first());
    console.log(`turned search: field at ${String(top)}, first hit ${String(hit.y)}`);
    expect(hit.y).toBeGreaterThanOrEqual(0);
    expect(hit.y + hit.height).toBeLessThanOrEqual(top);
  });

  test('keeps the last row with no conversation and with a search that fails', async ({ page }) => {
    const drawer = await openDrawer(page, [], 500);
    await expect(drawer.getByRole('heading', { name: 'Secondary chats' })).toBeVisible();
    await drawer.getByRole('button', { name: 'Search conversations' }).click();
    await drawer.getByRole('searchbox').fill('anything');
    await expect(drawer.getByRole('alert')).toBeVisible();
    await expect(drawer.getByRole('button', { name: 'New chat' })).toBeInViewport();
    await drawer.getByRole('button', { name: 'Search conversations' }).click();
    await drawer.getByRole('button', { name: 'More' }).click();
    await expect(sheet(page, 'More')).toBeVisible();
    await expect(page.getByRole('dialog')).toHaveCount(1);
    await page.keyboard.press('Escape');
    await expectWholeBar(page, 'Calm Prism review');
  });
});
