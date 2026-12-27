import { expect, test, type Page } from '@playwright/test';
import { gotoAuthenticated } from './auth';
import { drawerButton, openMoreOnPhone, openPage, pageControls } from './support/openPage';

// RED until 23-03 wires `aura serve` to mount internal/webui at "/" over the real
// Vite build. Today the served bytes are the placeholder (or serve has no web mount
// yet), so the brand-visible + copy-contract assertions fail. That redness is the
// Wave-0 contract this spec turns green in 23-03.

// The marketing-hero copy the operator console must NOT ship (ux-spec §350 / SC4).
const MARKETING_HERO_BLOCKLIST = [
  'get started for free',
  'sign up today',
  'trusted by',
  'supercharge',
  'unlock your',
  'the future of',
];

const MAIN_CHAT = {
  ID: 'e2e-main-chat',
  Title: 'Aura',
  TitleSet: true,
  Status: 'active',
  Kind: 'main',
  CreatedAt: '2026-07-01T10:00:00Z',
};

async function installShellUiRoutes(page: import('@playwright/test').Page) {
  await page.route('**/api/conversations*', (route) => {
    if (route.request().url().includes('/rot-events')) {
      return route.fulfill({ status: 200, contentType: 'application/json', body: '[]' });
    }
    if (/\/api\/conversations\/[^/?]+$/.test(route.request().url())) {
      return route.fulfill({
        status: 200,
        contentType: 'application/json',
        body: JSON.stringify({
          ID: 'e2e-shell-chat',
          Title: 'E2E Shell Chat',
          TitleSet: true,
          IdentityID: 'operator',
          Status: 'active',
          Model: 'e2e',
          TotalInputTokens: 0,
          TotalOutputTokens: 0,
          TotalCachedTokens: 0,
          TotalCostUSD: 0,
          CreatedAt: '2026-07-01T10:00:00Z',
        }),
      });
    }
    return route.fulfill({
      status: 200,
      contentType: 'application/json',
      body: JSON.stringify([
        MAIN_CHAT,
        {
          ID: 'e2e-shell-chat',
          Title: 'E2E Shell Chat',
          TitleSet: true,
          IdentityID: 'operator',
          Status: 'active',
          Model: 'e2e',
          TotalInputTokens: 0,
          TotalOutputTokens: 0,
          TotalCachedTokens: 0,
          TotalCostUSD: 0,
          CreatedAt: '2026-07-01T10:00:00Z',
        },
      ]),
    });
  });
  // The main chat is what `/` opens, and its page reads it.
  await page.route('**/api/conversations/e2e-main-chat', (route) =>
    route.fulfill({
      status: 200,
      contentType: 'application/json',
      body: JSON.stringify(MAIN_CHAT),
    }),
  );
  await page.route('**/api/conversations/e2e-main-chat/**', (route) =>
    route.fulfill({ status: 200, contentType: 'application/json', body: '[]' }),
  );
  await page.route('**/api/approvals', (route) =>
    route.fulfill({ status: 200, contentType: 'application/json', body: '[]' }),
  );
  await page.route('**/threads/*/messages*', (route) =>
    route.fulfill({
      status: 200,
      contentType: 'application/json',
      body: JSON.stringify({ type: 'MESSAGES_SNAPSHOT', messages: [] }),
    }),
  );
  await page.route('**/api/graph/schema', (route) =>
    route.fulfill({
      status: 200,
      contentType: 'application/json',
      body: JSON.stringify({ labels: ['Entity'], rel_types: [] }),
    }),
  );
  await page.route('**/api/graph/query', (route) =>
    route.fulfill({
      status: 200,
      contentType: 'application/json',
      body: JSON.stringify({
        nodes: [],
        edges: [],
        schema: { labels: ['Entity'], rel_types: [] },
        query: '',
      }),
    }),
  );
}

// Real touch input: the gesture layer listens natively, and only the browser can say whether a
// swipe that starts on a button also presses it.
async function swipeLeftFrom(
  page: import('@playwright/test').Page,
  target: import('@playwright/test').Locator,
) {
  const box = await target.boundingBox();
  expect(box).not.toBeNull();
  if (box === null) return;
  const y = box.y + box.height / 2;
  const startX = box.x + box.width - 8;
  const session = await page.context().newCDPSession(page);
  const touch = (type: 'touchStart' | 'touchMove' | 'touchEnd', x?: number) =>
    session.send('Input.dispatchTouchEvent', {
      type,
      touchPoints: x === undefined ? [] : [{ x, y }],
    });
  await touch('touchStart', startX);
  for (let step = 1; step <= 6; step += 1) await touch('touchMove', startX - step * 40);
  await touch('touchEnd');
  await session.detach();
}

// Escape is a key and, to CloseWatcher, a close request: a layer that answered both would close
// twice. Counting what reaches the watchers is the only way to see it on a lone layer.
async function countCloseRequests(page: import('@playwright/test').Page) {
  await page.addInitScript(() => {
    const Native = window.CloseWatcher;
    window.CloseWatcher = class extends Native {
      constructor(options?: CloseWatcherOptions) {
        super(options);
        this.addEventListener('close', () => {
          document.documentElement.dataset.closeRequests = 'seen';
        });
      }
    };
  });
}

async function validateConversationRailResize(
  page: import('@playwright/test').Page,
  testInfo: import('@playwright/test').TestInfo,
) {
  const resizeHandle = page.getByRole('separator', { name: 'Resize conversation sidebar' });
  const viewportWidth = page.viewportSize()?.width ?? 0;
  if (viewportWidth < 1024) {
    await expect(resizeHandle).toHaveCount(0);
    await testInfo.attach('mobile-chat-shell-no-resizer.png', {
      body: await page.screenshot(),
      contentType: 'image/png',
    });
    return;
  }

  await expect(resizeHandle).toBeVisible();
  const navigationRail = page.locator('#chat-navigation');
  await expect(navigationRail).toBeVisible();

  const before = await navigationRail.boundingBox();
  const handleBox = await resizeHandle.boundingBox();
  expect(before).not.toBeNull();
  expect(handleBox).not.toBeNull();
  if (before === null || handleBox === null) return;

  await resizeHandle.focus();
  await page.keyboard.press('ArrowRight');
  await expect
    .poll(async () => (await navigationRail.boundingBox())?.width ?? 0)
    .toBeGreaterThan(before.width + 20);
  const keyboardWidth = (await navigationRail.boundingBox())?.width ?? before.width;

  const dragBox = await resizeHandle.boundingBox();
  expect(dragBox).not.toBeNull();
  if (dragBox === null) return;
  await page.mouse.move(dragBox.x + dragBox.width / 2, dragBox.y + dragBox.height / 2);
  await page.mouse.down();
  await page.mouse.move(dragBox.x + dragBox.width / 2 + 96, dragBox.y + dragBox.height / 2, {
    steps: 6,
  });
  await page.mouse.up();

  await expect
    .poll(async () => (await navigationRail.boundingBox())?.width ?? 0)
    .toBeGreaterThan(before.width + 70);
  const resizedWidth = (await navigationRail.boundingBox())?.width ?? keyboardWidth;

  await testInfo.attach('desktop-chat-shell-resized.png', {
    body: await page.screenshot(),
    contentType: 'image/png',
  });

  await page.reload();
  await expect(page.getByRole('img', { name: /aura/i })).toBeVisible({ timeout: 15000 });
  await openPage(page, 'Chat');
  await expect(resizeHandle).toBeVisible();
  await expect
    .poll(async () => (await navigationRail.boundingBox())?.width ?? 0)
    .toBeGreaterThan(resizedWidth - 12);

  await testInfo.attach('desktop-chat-shell-resized-after-reload.png', {
    body: await page.screenshot(),
    contentType: 'image/png',
  });
}

async function expectChatComposerDocked(page: import('@playwright/test').Page) {
  const chatRegion = page.getByRole('region', { name: 'Chat' });
  const composerInput = page.getByRole('textbox', { name: 'Ask Aura' });
  await expect(chatRegion).toBeVisible();
  await expect(composerInput).toBeVisible();

  await expect
    .poll(async () => {
      const chatBox = await chatRegion.boundingBox();
      const mainBox = await page.locator('main').boundingBox();
      const inputBox = await composerInput.boundingBox();
      if (chatBox === null || mainBox === null || inputBox === null) {
        return Number.POSITIVE_INFINITY;
      }
      const chatMainGap = Math.abs(mainBox.y + mainBox.height - (chatBox.y + chatBox.height));
      const composerChatGap = chatBox.y + chatBox.height - (inputBox.y + inputBox.height);
      return Math.max(chatMainGap, composerChatGap);
    })
    .toBeLessThan(96);
}

async function expectDialogCentered(
  page: import('@playwright/test').Page,
  dialog: import('@playwright/test').Locator,
) {
  await expect
    .poll(async () =>
      dialog.evaluate((node) => {
        const portal = node.parentElement === document.body;
        const outsideSideNav = node.closest('.shell-side-nav') === null;
        return portal && outsideSideNav;
      }),
    )
    .toBe(true);

  const box = await dialog.boundingBox();
  const viewport = page.viewportSize();
  expect(box).not.toBeNull();
  expect(viewport).not.toBeNull();
  if (box === null || viewport === null) return;

  const centerX = box.x + box.width / 2;
  const centerY = box.y + box.height / 2;
  expect(Math.abs(centerX - viewport.width / 2)).toBeLessThan(24);
  expect(Math.abs(centerY - viewport.height / 2)).toBeLessThan(48);
  await expect
    .poll(async () =>
      dialog.evaluate((node) => {
        const rect = node.getBoundingClientRect();
        const topElement = document.elementFromPoint(
          rect.left + rect.width / 2,
          rect.top + rect.height / 2,
        );
        return topElement !== null && node.contains(topElement);
      }),
    )
    .toBe(true);
  await expect
    .poll(async () => dialog.evaluate((node) => getComputedStyle(node).opacity))
    .toBe('1');
}

/** What says the shell is up: its brand, or on a phone the bar's title. */
function shellTitle(page: Page, isMobile: boolean) {
  const banner = page.getByRole('banner');
  return isMobile
    ? banner.getByRole('heading', { level: 1 })
    : banner.getByText('Aura', { exact: true }).first();
}

test.describe('embedded operator shell', () => {
  test('applies dark theme + operator density before paint', async ({ page }) => {
    await gotoAuthenticated(page, '/');
    const html = page.locator('html');
    // theme-before-paint contract (SC2): the attributes are present on the first
    // response HTML, set synchronously, so there is no flash of unstyled theme.
    await expect(html).toHaveAttribute('data-theme', 'dark');
    await expect(html).toHaveAttribute('data-density', /compact|operator|review/);
  });

  test('shows the Aura brand and no marketing-hero copy', async ({ page, isMobile }) => {
    await installShellUiRoutes(page);
    await gotoAuthenticated(page, '/');
    await expect(shellTitle(page, isMobile)).toBeVisible({ timeout: 15000 });
    const body = (await page.locator('body').innerText()).toLowerCase();
    for (const phrase of MARKETING_HERO_BLOCKLIST) {
      expect(body).not.toContain(phrase);
    }
  });

  test('shows logout in the layout and returns to login', async ({ page }) => {
    await installShellUiRoutes(page);
    await gotoAuthenticated(page, '/', { isolatedSession: true });
    await openMoreOnPhone(page);

    const signOut = page.getByRole('button', { name: 'Sign out' });
    await expect(signOut).toBeVisible({ timeout: 15000 });
    await signOut.click();
    await page
      .getByRole('dialog', { name: 'Sign out of Aura?' })
      .getByRole('button', { name: 'Sign out' })
      .click();

    await expect(page).toHaveURL(/\/login(?:[?#]|$)/);
  });

  test('Escape closes one layer at a time, and a swipe closes the drawer', async ({
    page,
    isMobile,
  }) => {
    await installShellUiRoutes(page);
    await countCloseRequests(page);
    await gotoAuthenticated(page, '/');
    await openMoreOnPhone(page);

    const signOut = page.getByRole('button', { name: 'Sign out' });
    const signOutQuestion = page.getByRole('dialog', { name: 'Sign out of Aura?' });
    await signOut.click({ timeout: 15000 });
    await expect(signOutQuestion).toBeVisible();
    await page.keyboard.press('Escape');
    await expect(signOutQuestion).toHaveCount(0);
    await expect(signOut).toBeFocused();
    await expect(page).not.toHaveURL(/\/login/);
    // A phone's sign-out is inside Altro: it closes too before going on.
    if (isMobile) await page.keyboard.press('Escape');

    await openPage(page, 'Chat');
    const openNavigation = drawerButton(page).first();
    const drawer = page.getByRole('dialog', { name: 'Aura' });
    if (isMobile) {
      await openNavigation.click();
      await expect(drawer).toBeVisible();
    }
    const chat = page.getByRole('button', { name: 'E2E Shell Chat' });
    // Under a pointer the row's "…" has its room only while the row is pointed at.
    await chat.hover();
    await chat
      .locator('xpath=ancestor::li[1]')
      .getByRole('button', { name: 'Conversation actions' })
      .click();
    await page.getByRole('menuitem', { name: 'Delete permanently' }).click();
    const deleteQuestion = page.getByRole('dialog', { name: 'Delete conversation?' });
    await expect(deleteQuestion).toBeVisible();
    await page.keyboard.press('Escape');
    await expect(deleteQuestion).toHaveCount(0);
    await expect(page.locator('html')).not.toHaveAttribute('data-close-requests');
    if (!isMobile) return;

    await expect(drawer).toBeVisible();
    await page.keyboard.press('Escape');
    await expect(drawer).toHaveCount(0);
    await expect(page.locator('html')).not.toHaveAttribute('data-close-requests');

    const created: string[] = [];
    page.on('request', (request) => {
      if (request.method() === 'POST' && request.url().includes('/api/conversations')) {
        created.push(request.url());
      }
    });
    await openNavigation.click();
    await swipeLeftFrom(page, drawer.getByRole('button', { name: 'New chat' }));
    await expect(drawer).toHaveCount(0);
    expect(created).toEqual([]);
  });

  test('Back and Forward move between pages, and a reload keeps the place', async ({ page }) => {
    await installShellUiRoutes(page);
    await gotoAuthenticated(page, '/');
    const shell = page.locator('.aura-shell');
    const open = (name: string) => openPage(page, name);
    const shows = (surface: string) => expect(shell).toHaveAttribute('data-surface', surface);

    await open('Chat');
    await shows('chat');
    for (const [name, surface] of [
      ['Mail', 'posta'],
      ['Graph', 'graph'],
      ['Settings', 'settings'],
    ] as const) {
      await open(name);
      await shows(surface);
    }

    await page.goBack();
    await shows('graph');
    await page.goBack();
    await shows('posta');
    await page.reload();
    await shows('posta');
    await page.goBack();
    await shows('chat');
    await expect(page).toHaveURL(/\/$/);
    await page.goForward();
    await shows('posta');
  });

  // Chrome gives Back to a focused frame's document, which has no close watcher. The frame here is
  // put into the open layer by the test; the address bar and history are the browser's own.
  test('Back from inside a frame closes the layer and keeps the page', async ({
    page,
    isMobile,
  }) => {
    await installShellUiRoutes(page);
    await gotoAuthenticated(page, '/');
    const shell = page.locator('.aura-shell');
    const openNavigation = drawerButton(page).first();
    const drawer = page.getByRole('dialog', { name: 'Aura' });

    // A previous entry to go back to: the chat, then the graph.
    await expect(shell).toHaveAttribute('data-surface', 'chat', { timeout: 15000 });
    await openPage(page, 'Graph');
    await expect(shell).toHaveAttribute('data-surface', 'graph');
    const address = page.url();

    if (isMobile) await openNavigation.click();
    else await page.getByRole('button', { name: 'Sign out' }).click();
    const layer = isMobile ? drawer : page.getByRole('dialog', { name: 'Sign out of Aura?' });
    await expect(layer).toBeVisible();
    await layer.evaluate((node) => {
      const frame = document.createElement('iframe');
      frame.title = 'inside';
      frame.srcdoc = '<button style="width:100%;height:100%">inside</button>';
      node.prepend(frame);
    });
    await page.frameLocator('iframe[title="inside"]').getByRole('button').click();
    expect(await page.evaluate(() => document.activeElement?.tagName)).toBe('IFRAME');

    await page.evaluate(() => {
      history.back();
    });
    await expect(layer).toHaveCount(0);
    await expect(shell).toHaveAttribute('data-surface', 'graph');
    expect(page.url()).toBe(address);

    // The router saw nothing of the refused traverse: the next Back is the page before.
    await page.evaluate(() => {
      history.back();
    });
    await expect(shell).toHaveAttribute('data-surface', 'chat');
  });

  // The header's switcher leaves below 44rem and its drawer button below 64rem: between them no
  // width may be left without a way to another page.
  test('keeps a way to every page at every width', async ({ page }) => {
    await installShellUiRoutes(page);
    await gotoAuthenticated(page, '/');
    for (const width of [390, 700, 720, 767, 768, 900, 1023, 1024, 1280]) {
      await page.setViewportSize({ width, height: 800 });
      await expect(pageControls(page), `at ${String(width)}px`).toBeVisible();
      await openPage(page, 'Graph');
      await expect(page.locator('.aura-shell')).toHaveAttribute('data-surface', 'graph');
      await openPage(page, 'Chat');
      await expect(page.locator('.aura-shell')).toHaveAttribute('data-surface', 'chat');
    }
  });

  // With no page bar under it, a page ends at the bottom of the screen: the cost line's row is the
  // chat's alone, and Documenti's own button is the way out of it.
  test('a page without a cost line reaches the bottom of the screen', async ({ page }) => {
    await installShellUiRoutes(page);
    await page.route('**/MailClient/', (route) =>
      route.fulfill({ status: 200, contentType: 'text/html', body: '<title>mail</title>' }),
    );
    await gotoAuthenticated(page, '/');
    await page.setViewportSize({ width: 390, height: 800 });
    const bottom = async (locator: import('@playwright/test').Locator) => {
      const box = await locator.boundingBox();
      return box === null ? 0 : box.y + box.height;
    };

    await openPage(page, 'Mail');
    await expect.poll(() => bottom(page.locator('iframe[title="Mail"]'))).toBe(800);
    await openPage(page, 'Graph');
    await expect.poll(() => bottom(page.locator('main'))).toBe(800);

    await openPage(page, 'Documents');
    await expect(page.locator('.aura-shell')).toHaveAttribute('data-surface', 'documents');
    await openPage(page, 'Chat');
    await expect(page.locator('.aura-shell')).toHaveAttribute('data-surface', 'chat');
  });

  test('conversation menu floats above panes and navigation is chat-only', async ({
    page,
  }, testInfo) => {
    await installShellUiRoutes(page);
    await gotoAuthenticated(page, '/');
    await expect(shellTitle(page, testInfo.project.use.isMobile === true)).toBeVisible({
      timeout: 15000,
    });
    await openPage(page, 'Chat');
    await expectChatComposerDocked(page);
    await validateConversationRailResize(page, testInfo);

    const openNavigation = drawerButton(page);
    if (await openNavigation.isVisible()) {
      await openNavigation.click();
      await expect(page.getByRole('dialog', { name: 'Aura' })).toBeVisible();
    }

    const row = page.getByRole('button', { name: 'E2E Shell Chat' });
    await expect(row).toBeVisible({ timeout: 15000 });

    await row.hover();
    await row
      .locator('xpath=ancestor::li[1]')
      .getByRole('button', { name: 'Conversation actions' })
      .click();
    const menu = page.getByRole('menu', { name: 'Conversation actions' });
    await expect(menu).toBeVisible();
    await expect(menu.getByRole('menuitem', { name: 'Rename' })).toBeVisible();
    await expect(menu).toHaveCSS('position', 'fixed');
    await expect(menu).toHaveCSS('z-index', '70');
    await expect
      .poll(async () =>
        menu.evaluate(
          (node) => node.parentElement === document.body && !node.closest('.shell-side-nav'),
        ),
      )
      .toBe(true);

    await menu.getByRole('menuitem', { name: 'Delete permanently' }).click();
    const deleteDialog = page.getByRole('dialog', { name: 'Delete conversation?' });
    await expect(deleteDialog).toBeVisible();
    await expect(deleteDialog.getByRole('button', { name: 'Keep conversation' })).toBeFocused();
    await expectDialogCentered(page, deleteDialog);
    await testInfo.attach('conversation-delete-dialog-centered.png', {
      body: await page.screenshot(),
      contentType: 'image/png',
    });
    await deleteDialog.getByRole('button', { name: 'Keep conversation' }).click();
    await expect(deleteDialog).toHaveCount(0);

    const navigationDialog = page.getByRole('dialog', { name: 'Aura' });
    if (await navigationDialog.isVisible()) {
      // A phone's drawer has no header, and so no close button.
      await page.keyboard.press('Escape');
      await expect(navigationDialog).toHaveCount(0);
    }

    await openPage(page, 'Graph');
    await expect(page.getByTestId('graph-workspace')).toBeVisible();
    await expect(page.getByRole('heading', { name: 'Secondary chats', exact: true })).toHaveCount(
      0,
    );
    await expect(page.getByRole('searchbox', { name: 'Search conversations' })).toHaveCount(0);
    await expect(page.locator('.shell-side-nav')).toHaveCount(0);
  });
});
