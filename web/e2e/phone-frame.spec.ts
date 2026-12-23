import { expect, test, type Locator, type Page } from '@playwright/test';
import { CONV_ID, installCalmPrismFixture, openCalmPrism } from './support/calmPrismFixture';
import { openPage } from './support/openPage';

// The phone's frame: one thin bar, its sheets, and the room it leaves. Measured on the operator's
// phone, 2026-12-23: the page is 360×726, and 360×471 with the keyboard open. No browser can be
// asked to open a keyboard, so the short viewport and a focused field stand in for it
// (interactive-widget=resizes-content). Touch or mouse is pinned per block, so every case runs on
// every project.

const PHONE = { width: 360, height: 726 };
const NARROW = { width: 320, height: 640 };
const KEYBOARD_OPEN = { width: 360, height: 471 };
const TURNED = { width: 754, height: 312 };
// Wider than the phone breakpoint, and short: the desktop's frame on a touch screen on its side.
const WIDE_PHONE_TURNED = { width: 844, height: 390 };
const HALF_THE_PAGE = 235;
const LAST = 'Message number 30.';
const PAGES = [
  'Chat',
  'Mail',
  'Board',
  'CRM',
  'Studio',
  'Graph',
  'Documents',
  'Governance',
  'Settings',
];

const QUESTION_TOKEN = 'phone-frame-question';

// A question long enough that the card does not fit above the keyboard.
const question = {
  token: QUESTION_TOKEN,
  conversation_id: CONV_ID,
  kind: 'input',
  question: Array.from({ length: 12 }, (_, i) => `Point ${String(i + 1)} to weigh.`).join('\n\n'),
  priority: 0,
};

const BOARD = {
  name: 'Board',
  columns: [
    { id: 'todo', label: 'To do' },
    { id: 'doing', label: 'Doing' },
  ],
};
const CARD = {
  id: 'card-1',
  label: 'Quote the switchboards',
  description: '',
  column: 'todo',
  priority: 2,
  progress: 0,
  tags: [],
  source: 'cockpit',
  updated_by: 'operator',
  updated_at: '2026-12-23T08:00:00Z',
};

function snapshot() {
  const messages = Array.from({ length: 30 }, (_, i) => ({
    id: `m-${String(i + 1)}`,
    role: i % 2 === 0 ? 'user' : 'assistant',
    content: `Message number ${String(i + 1)}.`,
  }));
  return JSON.stringify({ type: 'MESSAGES_SNAPSHOT', messages });
}

const json = (body: unknown) => ({
  status: 200,
  contentType: 'application/json',
  body: JSON.stringify(body),
});

// openThread opens the 30-message conversation and returns what was sent from it.
async function openThread(page: Page, approvals: readonly unknown[] = []) {
  // Registered first, so it answers only what nothing below names.
  await page.route('**/api/**', (route) => route.fulfill({ status: 404 }));
  await installCalmPrismFixture(page, 'dark', false, false);
  await page.route('**/api/me', (route) =>
    route.fulfill(json({ identity_id: 'operator', capabilities: ['identity.create'] })),
  );
  await page.route('**/threads/*/messages', (route) =>
    route.fulfill({ status: 200, contentType: 'application/json', body: snapshot() }),
  );
  await page.route('**/api/approvals', (route) => route.fulfill(json(approvals)));
  await page.route('**/MailClient/**', (route) =>
    route.fulfill({ status: 200, contentType: 'text/html', body: '<p>Mail</p>' }),
  );
  await page.route('**/api/board', (route) => route.fulfill(json(BOARD)));
  await page.route('**/api/board/cards', (route) => route.fulfill(json([CARD])));
  await page.route('**/api/board/views', (route) => route.fulfill(json([])));
  const sent: { runs: number; answers: unknown[] } = { runs: 0, answers: [] };
  await page.route(`**/api/approvals/${QUESTION_TOKEN}/resolve`, (route) => {
    sent.answers.push(route.request().postDataJSON());
    return route.fulfill(json({ outcome: 'approved', remaining: 0 }));
  });
  page.on('request', (request) => {
    if (request.url().endsWith('/agent/run')) sent.runs += 1;
  });
  await openCalmPrism(page, false, false);
  await expect(page.getByText(LAST)).toBeAttached();
  return sent;
}

const bar = (page: Page) => page.locator('.aura-shell > header');
const thread = (page: Page) => page.locator('[data-thread-viewport]');
const composer = (page: Page) => page.getByPlaceholder('Ask Aura');
const jump = (page: Page) => page.getByRole('button', { name: 'Go to the last message' });
const title = (page: Page) => bar(page).getByRole('button', { name: /Conversation actions/ });
const sheet = (page: Page, name: string) => page.getByRole('dialog', { name });

async function boxOf(target: Locator) {
  const box = await target.boundingBox();
  if (box === null) throw new Error('the target is not rendered');
  return box;
}

const heightOf = async (target: Locator) => (await boxOf(target)).height;

const fontSizeOf = (target: Locator) =>
  target.evaluate((element) => getComputedStyle(element).fontSize);

const fromEnd = (page: Page) =>
  thread(page).evaluate((el) => el.scrollHeight - el.clientHeight - el.scrollTop);

// inThread is true when the whole element is inside the part of the thread on screen.
const inThread = (target: Locator) =>
  target.evaluate((element) => {
    const view = element.closest('[data-thread-viewport]')?.getBoundingClientRect();
    const box = element.getBoundingClientRect();
    return view !== undefined && box.top >= view.top - 1 && box.bottom <= view.bottom + 1;
  });

// tapInPlace presses at the target's centre and lets go there, as a finger does, and checks the
// target did not move under it in between: a control that moves takes no click.
async function tapInPlace(page: Page, target: Locator) {
  const before = await boxOf(target);
  await page.mouse.move(before.x + before.width / 2, before.y + before.height / 2);
  await page.mouse.down();
  const pressed = await boxOf(target);
  await page.mouse.up();
  expect(pressed.y, 'the control moved under the finger').toBeCloseTo(before.y, 0);
}

// What of the bar is cut: it is one row, no higher than 56px, with every button a thumb wide and
// inside the page, and its title between the two ends.
async function expectWholeBar(page: Page, heading: string | RegExp) {
  await expect(bar(page)).toHaveCount(1);
  await expect(bar(page).getByRole('heading', { level: 1 })).toContainText(heading);
  const width = page.viewportSize()?.width ?? 0;
  expect(await heightOf(bar(page))).toBeLessThanOrEqual(56);
  const buttons = await bar(page).getByRole('button').all();
  const boxes = await Promise.all(buttons.map(boxOf));
  for (const box of boxes) {
    expect(box.width).toBeGreaterThanOrEqual(44);
    expect(box.height).toBeGreaterThanOrEqual(44);
    expect(box.x).toBeGreaterThanOrEqual(0);
    expect(box.x + box.width).toBeLessThanOrEqual(width);
  }
  for (let i = 1; i < boxes.length; i += 1) {
    const before = boxes[i - 1];
    const after = boxes[i];
    if (before === undefined || after === undefined) continue;
    expect(before.x + before.width, 'two buttons overlap').toBeLessThanOrEqual(after.x + 0.5);
  }
}

async function drag(page: Page, from: { x: number; y: number }, toY: number) {
  const cdp = await page.context().newCDPSession(page);
  const touch = (type: string, y?: number) =>
    cdp.send('Input.dispatchTouchEvent', {
      type: type as 'touchStart',
      touchPoints: y === undefined ? [] : [{ x: from.x, y }],
    });
  await touch('touchStart', from.y);
  for (let step = 1; step <= 6; step += 1) {
    await touch('touchMove', from.y + ((toY - from.y) * step) / 6);
  }
  await touch('touchEnd');
  await cdp.detach();
}

// A tap lands where it was aimed: nothing over the thread may move between press and release.
// Where the header collapses, on a wide phone on its side, it comes back only after a moment.
function firstTaps(size: { width: number; height: number }) {
  test('sends on the first tap while the composer is focused', async ({ page }) => {
    const sent = await openThread(page);
    await page.setViewportSize(size);
    await composer(page).click();
    await composer(page).fill('Send this.');
    await tapInPlace(page, page.getByRole('button', { name: 'Send message' }));
    await expect.poll(() => sent.runs).toBe(1);
  });

  test('answers a waiting card on the first tap', async ({ page }) => {
    const sent = await openThread(page, [question]);
    await page.emulateMedia({ reducedMotion: 'no-preference' });
    await page.setViewportSize(size);
    const card = page.locator(`[data-approval-token="${QUESTION_TOKEN}"]`);
    const answer = card.getByRole('button', { name: 'Answer' });
    await expect(card.getByRole('button', { name: 'Decline' })).toBeEnabled();
    const field = card.getByPlaceholder('Type your answer');
    await field.click();
    await field.fill('Go ahead.');

    await answer.evaluate((button) => {
      const view = button.closest('[data-thread-viewport]');
      if (view === null) return;
      const over = button.getBoundingClientRect().bottom - view.getBoundingClientRect().bottom;
      if (over > 0) view.scrollTop += over;
    });
    expect(await inThread(answer)).toBe(true);
    await tapInPlace(page, answer);
    await expect.poll(() => sent.answers.length).toBe(1);
  });
}

test.describe('on a phone', () => {
  test.use({ viewport: PHONE, hasTouch: true, isMobile: true });

  let coarse = false;
  test.beforeEach(async ({ page, browserName }) => {
    coarse = await page.evaluate(() => matchMedia('(pointer: coarse)').matches);
    // So the phone's rules cannot stop being tested unnoticed.
    if (browserName === 'chromium') expect(coarse).toBe(true);
  });

  for (const [posture, size] of [
    ['at 360', PHONE],
    ['at 320', NARROW],
  ] as const) {
    test(`has one whole bar on every page (${posture})`, async ({ page }) => {
      await openThread(page);
      await page.setViewportSize(size);
      await expectWholeBar(page, 'Calm Prism review');
      for (const name of PAGES.slice(1)) {
        await openPage(page, name);
        await expectWholeBar(page, name);
        // The bar is the page's only title of that name.
        await expect(page.getByRole('heading', { name, exact: true, level: 1 })).toHaveCount(1);
        await expect(page.getByRole('dialog')).toHaveCount(0);
      }
      // Documents has addresses of its own: leaving it lands on a new chat.
      await openPage(page, 'Chat');
      await expectWholeBar(page, 'New chat');
    });
  }

  test('cuts a long title and keeps Aura on a 320px page', async ({ page }) => {
    const long =
      'Offerta per la sostituzione dei quadri elettrici del capannone nord, seconda versione';
    await openThread(page, [question]);
    await page.route(`**/api/conversations/${CONV_ID}`, (route) =>
      route.fulfill(json({ ID: CONV_ID, Title: long, TitleSet: true, Status: 'active' })),
    );
    await page.setViewportSize(NARROW);
    await openPage(page, 'Mail');
    await openPage(page, 'Chat');
    await expectWholeBar(page, long);
    const text = bar(page).getByText(long);
    expect(await text.evaluate((node) => node.scrollWidth > node.clientWidth)).toBe(true);
  });

  test('keeps nothing of the header, the controls row or the cost line', async ({ page }) => {
    await openThread(page);
    await expect(page.locator('.shell-header')).toHaveCount(0);
    await expect(page.locator('[data-chat-workspace-controls]')).toHaveCount(0);
    await expect(page.getByRole('contentinfo')).toHaveCount(0);
    expect(await heightOf(page.locator('.shell-bottom-dock'))).toBe(0);
    expect(await fontSizeOf(composer(page))).toBe(coarse ? '16px' : '15.5px');
  });

  test('gives the thread the room', async ({ page }, testInfo) => {
    await openThread(page);
    const heights: Record<string, number> = {};
    const measure = async (name: string) => {
      heights[name] = await heightOf(thread(page));
    };
    await measure('360x726');
    expect(heights['360x726']).toBeGreaterThanOrEqual(520);
    heights.bar = await heightOf(bar(page));

    await composer(page).click();
    await page.setViewportSize(KEYBOARD_OPEN);
    await expect(bar(page)).toBeVisible();
    await expect.poll(() => heightOf(thread(page))).toBeGreaterThanOrEqual(HALF_THE_PAGE);
    await measure('360x471 typing');
    const card = await boxOf(page.getByTestId('chat-composer'));
    expect(KEYBOARD_OPEN.height - (card.y + card.height), 'under the composer').toBeLessThan(16);
    await expect.poll(() => inThread(page.getByText(LAST))).toBe(true);

    await composer(page).blur();
    await page.setViewportSize(TURNED);
    await expectWholeBar(page, 'Calm Prism review');
    await measure('754x312');

    await testInfo.attach('heights.json', {
      body: JSON.stringify(heights),
      contentType: 'application/json',
    });
    console.log(testInfo.project.name, JSON.stringify(heights));
  });

  test('keeps a field at 16px whatever class asks for less', async ({ page }) => {
    await openThread(page);
    await page.addStyleTag({ content: '.small.field { font-size: 12px; }' });
    await page.locator('.shell-main').evaluate((main) => {
      main.insertAdjacentHTML('afterbegin', '<input class="small field" aria-label="probe">');
    });
    const probe = page.getByRole('textbox', { name: 'probe' });
    expect(await fontSizeOf(probe)).toBe(coarse ? '16px' : '12px');
  });

  test('counts what waits on the chat, on Mail and on CRM', async ({ page }) => {
    await openThread(page, [question]);
    const avatar = page.getByRole('button', { name: 'Activity, 1 decision is waiting' });
    for (const name of ['Chat', 'Mail', 'CRM']) {
      await openPage(page, name);
      await expect(avatar).toBeVisible();
      await expect(bar(page).getByTestId('pending-count')).toHaveText('1');
    }
    await avatar.click();
    await expect(page.getByRole('tab', { selected: true })).toContainText('Approvals');
  });

  test('takes a panel row from CRM to its conversation, and Back returns', async ({ page }) => {
    await openThread(page, [question]);
    await openPage(page, 'CRM');
    const shell = page.locator('.aura-shell');
    await page.getByRole('button', { name: 'Activity, 1 decision is waiting' }).click();
    const panel = sheet(page, 'Activity');
    await panel.getByRole('link').first().click();

    await expect(shell).toHaveAttribute('data-surface', 'chat');
    await expect(page).toHaveURL(new RegExp(`/c/${CONV_ID}$`));
    await expect(page.getByRole('dialog')).toHaveCount(0);
    await expect(page.locator(`[data-approval-token="${QUESTION_TOKEN}"]`)).toBeAttached();

    await page.goBack();
    await expect(shell).toHaveAttribute('data-surface', 'crm');
  });

  test('opens the conversation’s sheet from the title, and Share in its place', async ({
    page,
  }) => {
    await openThread(page);
    await title(page).click();
    const actions = sheet(page, 'Conversation actions');
    await expect(actions).toBeVisible();
    for (const row of await actions.getByRole('button').all()) {
      expect((await boxOf(row)).height).toBeGreaterThanOrEqual(44);
    }
    expect((await boxOf(actions)).y + (await boxOf(actions)).height).toBeCloseTo(PHONE.height, 0);

    await actions.getByRole('button', { name: 'Share conversation' }).click();
    await expect(actions).toHaveCount(0);
    await expect(page.getByRole('dialog')).toHaveCount(1);
    await page.keyboard.press('Escape');
    await expect(page.getByRole('dialog')).toHaveCount(0);

    await title(page).click();
    await actions.getByRole('button', { name: 'Artifacts' }).click();
    await expect(actions).toHaveCount(0);
    await expect(sheet(page, 'Artifacts')).toBeVisible();
  });

  test('closes a sheet that is dragged down, and keeps one dragged a little', async ({ page }) => {
    await openThread(page);
    await title(page).click();
    const actions = sheet(page, 'Conversation actions');
    const handle = actions.getByTestId('sheet-handle');
    const at = await boxOf(handle);
    const from = { x: at.x + at.width / 2, y: at.y + at.height / 2 };
    // Slow and short: under 35% of the sheet and under 0.3px/ms.
    const cdp = await page.context().newCDPSession(page);
    await cdp.send('Input.dispatchTouchEvent', { type: 'touchStart', touchPoints: [from] });
    await cdp.send('Input.dispatchTouchEvent', {
      type: 'touchMove',
      touchPoints: [{ x: from.x, y: from.y + 30 }],
    });
    await page.waitForTimeout(300);
    await cdp.send('Input.dispatchTouchEvent', {
      type: 'touchMove',
      touchPoints: [{ x: from.x, y: from.y + 34 }],
    });
    await cdp.send('Input.dispatchTouchEvent', { type: 'touchEnd', touchPoints: [] });
    await cdp.detach();
    await expect(actions).toBeVisible();

    await drag(page, from, from.y + 250);
    await expect(actions).toHaveCount(0);
    await expect(title(page)).toBeFocused();
  });

  test('opens Altro once the drawer has closed, and goes where it says', async ({ page }) => {
    await openThread(page);
    await page.getByRole('button', { name: 'Menu' }).click();
    await sheet(page, 'Aura').getByRole('button', { name: 'More' }).click();
    const more = sheet(page, 'More');
    await expect(more).toBeVisible();
    await expect(page.getByRole('dialog')).toHaveCount(1);
    expect(await heightOf(more)).toBeLessThanOrEqual(PHONE.height * 0.85 + 1);
    const controls = [
      ...(await more.getByRole('button').all()),
      ...(await more.getByRole('link').all()),
    ];
    for (const control of controls) {
      expect((await boxOf(control)).height).toBeGreaterThanOrEqual(44);
    }

    await more.getByRole('button', { name: 'Sign out' }).click();
    const asked = sheet(page, 'Sign out of Aura?');
    await expect(asked).toBeVisible();
    await asked.getByRole('button', { name: 'Stay' }).click();
    await expect(more).toBeVisible();

    await more.getByRole('button', { name: 'Settings' }).click();
    await expect(page.getByRole('dialog')).toHaveCount(0);
    await expectWholeBar(page, 'Settings');
    await page.goBack();
    await expectWholeBar(page, 'Calm Prism review');

    await page.getByRole('button', { name: 'Menu' }).click();
    await sheet(page, 'Aura').getByRole('button', { name: 'More' }).click();
    await page.keyboard.press('Escape');
    await expect(page.getByRole('dialog')).toHaveCount(0);
    await expect(page.getByRole('button', { name: 'Menu' })).toBeFocused();
  });

  test('fits the card editor in the page', async ({ page }) => {
    await openThread(page);
    await openPage(page, 'Board');
    for (const size of [PHONE, NARROW]) {
      await page.setViewportSize(size);
      await page.getByText(CARD.label).click();
      const editor = page.locator('.aura-board-editor');
      await expect(editor).toBeVisible();
      const whole = [
        editor,
        editor.getByRole('button', { name: 'Save' }),
        editor.getByRole('button', { name: 'Delete' }),
        editor.getByRole('button', { name: 'Discuss in chat' }),
        editor.getByRole('textbox', { name: /^Title/ }),
      ];
      for (const part of whole) {
        await expect(part).toBeVisible();
        const box = await boxOf(part);
        expect(box.x).toBeGreaterThanOrEqual(0);
        expect(box.x + box.width).toBeLessThanOrEqual(size.width);
      }
      const spill = await editor.evaluate((root) =>
        [root, ...root.querySelectorAll('*')].reduce(
          (most, node) => Math.max(most, node.getBoundingClientRect().right),
          0,
        ),
      );
      expect(spill, 'something of the editor is cut').toBeLessThanOrEqual(size.width + 0.5);
      await editor.locator('.wxi-close').click();
      await expect(editor).toHaveCount(0);
    }
  });

  firstTaps(KEYBOARD_OPEN);

  test('jumps to the last message from further up', async ({ page }) => {
    await openThread(page);
    await expect(jump(page)).toBeHidden();
    await thread(page).hover();
    await thread(page).evaluate((el) => {
      el.scrollTop = 0;
    });
    await expect(jump(page)).toBeVisible();
    const button = await boxOf(jump(page));
    expect(button.width).toBeGreaterThanOrEqual(44);
    expect(button.height).toBeGreaterThanOrEqual(44);
    const card = await boxOf(page.getByTestId('chat-composer'));
    expect(button.y + button.height).toBeLessThanOrEqual(card.y);

    await jump(page).click();
    await expect.poll(() => inThread(page.getByText(LAST))).toBe(true);
    await expect(jump(page)).toBeHidden();
  });

  test('offers no jump over a waiting card', async ({ page }) => {
    await openThread(page, [question]);
    await expect(page.locator(`[data-approval-token="${QUESTION_TOKEN}"]`)).toBeAttached();
    await thread(page).evaluate((el) => {
      el.scrollTop = el.scrollHeight - el.clientHeight - 30;
    });
    await expect.poll(() => fromEnd(page)).toBeGreaterThan(10);
    await expect(jump(page)).toHaveCount(0);
  });
});

test.describe('on a wide phone on its side', () => {
  test.use({ viewport: WIDE_PHONE_TURNED, hasTouch: true, isMobile: true });

  test('keeps the header until a field is typed in', async ({ page }) => {
    await openThread(page);
    const coarse = await page.evaluate(() => matchMedia('(pointer: coarse)').matches);
    const header = page.locator('.shell-header');
    await expect(header).toBeVisible();
    await expect(page.getByRole('contentinfo')).toBeVisible({ visible: !coarse });
    await composer(page).click();
    await expect(header).toBeVisible({ visible: !coarse });
    await composer(page).blur();
    await expect(header).toBeVisible();
  });

  firstTaps(WIDE_PHONE_TURNED);

  test('keeps the header while a checkbox or a button is focused', async ({ page }) => {
    await openThread(page);
    for (const markup of [
      '<input type="checkbox">',
      '<input type="range">',
      '<input type="button">',
      '<button type="button">x</button>',
    ]) {
      await page.locator('.shell-main').evaluate((main, html) => {
        main.insertAdjacentHTML('afterbegin', html);
        (main.firstElementChild as HTMLElement).focus();
      }, markup);
      await expect(page.locator('.shell-header'), markup).toBeVisible();
      await page.locator('.shell-main').evaluate((main) => main.firstElementChild?.remove());
    }
  });
});

test.describe('on a desktop', () => {
  test.use({ viewport: { width: 1280, height: 471 }, hasTouch: false, isMobile: false });

  test('has none of the phone’s frame and keeps its own', async ({ page }) => {
    await openThread(page);
    await expect(page.locator('.shell-header')).toHaveCount(1);
    await expect(bar(page)).toHaveCount(1);
    await expect(page.locator('[data-chat-workspace-controls]')).toBeVisible();
    await expect(page.getByRole('contentinfo')).toBeVisible();
    await expect(page.getByRole('button', { name: 'Menu', exact: true })).toHaveCount(0);
    await expect(title(page)).toHaveCount(0);
    await expect(page.getByTestId('pending-count')).toHaveCount(0);
    await composer(page).click();
    await expect(page.locator('.shell-header')).toBeVisible();
    // The root's 15.5 px: atmosphere.css has every field inherit it.
    expect(await fontSizeOf(composer(page))).toBe('15.5px');

    await thread(page).evaluate((el) => {
      el.scrollTop = 0;
    });
    await expect(jump(page)).toBeVisible();
  });
});
