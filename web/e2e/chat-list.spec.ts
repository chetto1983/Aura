import { expect, test, type Page } from '@playwright/test';
import { boxOf, openThread } from './support/phoneFrame';

// The rail's rows: a title has the row's whole width at rest, and the secondary chats scroll
// under their heading.
const LONG = 'A conversation whose title goes on well past what the rail can show';

const rows = [
  { ID: 'main-1', Title: 'Aura', Kind: 'main' },
  ...Array.from({ length: 30 }, (_, i) => ({
    ID: `c-${String(i)}`,
    Title: i === 0 ? LONG : `Chat number ${String(i)}`,
    Kind: 'chat',
  })),
].map((row) => ({
  ...row,
  TitleSet: true,
  Status: 'active',
  CreatedAt: '2026-07-10T09:00:00Z',
  LastActiveAt: '2026-07-16T11:00:00Z',
}));

const openRail = (page: Page) =>
  openThread(page, [], async () => {
    await page.route(/\/api\/conversations(\?.*)?$/, (route) =>
      route.fulfill({ status: 200, contentType: 'application/json', body: JSON.stringify(rows) }),
    );
  });

test.use({ viewport: { width: 1440, height: 700 }, hasTouch: false, isMobile: false });

test('gives a title the whole row at rest, and the “…” room only when pointed at', async ({
  page,
}) => {
  await openRail(page);
  const title = page.getByRole('button', { name: LONG });
  const row = title.locator('..');
  const more = row.getByRole('button', { name: 'Conversation actions' });
  await page.mouse.move(700, 300);
  const rest = await boxOf(title);
  expect(rest.width).toBeCloseTo((await boxOf(row)).width, 0);

  await title.hover();
  const pointed = await boxOf(title);
  expect((await boxOf(more)).width).toBeCloseTo(44, 0);
  expect(pointed.width).toBeCloseTo(rest.width - 44, 0);
  expect(pointed.x).toBeCloseTo(rest.x, 0);
  expect(pointed.height).toBeCloseTo(rest.height, 0);

  await more.click();
  await page.mouse.move(700, 300);
  expect((await boxOf(more)).width).toBeCloseTo(44, 0);
});

test.describe('by touch', () => {
  test.use({ hasTouch: true, isMobile: true });

  test('keeps the “…” where there is no hover', async ({ page }) => {
    await openRail(page);
    const row = page.getByRole('button', { name: LONG }).locator('..');
    const more = row.getByRole('button', { name: 'Conversation actions' });
    expect((await boxOf(more)).width).toBeCloseTo(44, 0);
    await expect(more).toHaveCSS('opacity', '1');
  });
});

test('keeps the heading and its + in view while the chats scroll', async ({ page }) => {
  await openRail(page);
  const heading = page.getByRole('heading', { name: 'Secondary chats' });
  const plus = page.getByRole('button', { name: 'New chat' });
  const before = await boxOf(heading);
  await page.getByRole('button', { name: 'Chat number 29' }).scrollIntoViewIfNeeded();
  await expect(plus).toBeInViewport();
  expect((await boxOf(heading)).y).toBeCloseTo(before.y, 0);
});

test('keeps the heading in view in the phone’s drawer too', async ({ page }) => {
  await page.setViewportSize({ width: 360, height: 726 });
  await openRail(page);
  await page.getByRole('button', { name: 'Menu' }).click();
  const heading = page.getByRole('heading', { name: 'Secondary chats' });
  const last = page.getByRole('button', { name: 'Chat number 29' });
  await expect(heading).toBeInViewport();
  const before = await boxOf(heading);
  await last.scrollIntoViewIfNeeded();
  await expect(last).toBeInViewport();
  expect((await boxOf(heading)).y).toBeCloseTo(before.y, 0);
});
