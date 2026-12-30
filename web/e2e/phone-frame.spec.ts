import { expect, test } from '@playwright/test';
import { CONV_ID, openCalmPrism } from './support/calmPrismFixture';
import { openPage } from './support/openPage';
import {
  bar,
  boxOf,
  CARD,
  composer,
  drag,
  expectWholeBar,
  fontSizeOf,
  fromEnd,
  heightOf,
  inThread,
  json,
  jump,
  KEYBOARD_OPEN,
  LAST,
  NARROW,
  openThread,
  PAGES,
  PHONE,
  question,
  QUESTION_TOKEN,
  sheet,
  SIDE,
  tapInPlace,
  thread,
  title,
  TURNED,
  WIDE_PHONE_TURNED,
} from './support/phoneFrame';

// The phone's frame: one thin bar, its sheets, and the room it leaves. Measured on the operator's
// phone, 2026-12-23: the page is 360×726, and 360×471 with the keyboard open. No browser can be
// asked to open a keyboard, so the short viewport and a focused field stand in for it
// (interactive-widget=resizes-content). Touch or mouse is pinned per block, so every case runs on
// every project.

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
        await expect(page.getByRole('heading', { level: 1 })).toHaveText([name]);
        await expect(page.getByRole('dialog')).toHaveCount(0);
      }
      // Documents, among them, has addresses of its own: the conversation is still the open one.
      await openPage(page, 'Chat');
      await expectWholeBar(page, 'Calm Prism review');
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

  test('keeps a text that was not sent across the pages and a new load', async ({ page }) => {
    await openThread(page);
    const text = 'Two lines\nand not sent.';
    await composer(page).fill(text);
    for (const name of ['Documents', 'Studio']) await openPage(page, name);
    await openPage(page, 'Chat');
    await expect(composer(page)).toHaveValue(text);
    await openCalmPrism(page, false, false);
    await expect(composer(page)).toHaveValue(text);
    await page.getByRole('button', { name: 'Send message' }).click();
    await expect(composer(page)).toHaveValue('');
    await openCalmPrism(page, false, false);
    await expect(page.getByText(LAST)).toBeAttached();
    await expect(composer(page)).toHaveValue('');
  });

  test('keeps nothing of the header or the controls row', async ({ page }) => {
    await openThread(page);
    await expect(page.locator('.shell-header')).toHaveCount(0);
    await expect(page.locator('[data-chat-workspace-controls]')).toHaveCount(0);
    await expect(page.getByRole('contentinfo')).toHaveCount(0);
    expect(await heightOf(page.locator('.shell-bottom-dock'))).toBe(0);
    expect(await fontSizeOf(composer(page))).toBe(coarse ? '16px' : '15.5px');
    const menuIcon = await boxOf(bar(page).getByRole('button', { name: /^Menu/ }).locator('svg'));
    expect(menuIcon.width, 'the menu icon, as large as the arrow back').toBeGreaterThan(22);
  });

  test('gives the thread the room', async ({ page }, testInfo) => {
    await openThread(page);
    const heights: Record<string, number> = {};
    const measure = async (name: string) => {
      heights[name] = await heightOf(thread(page));
    };
    await measure('360x726');
    expect(heights['360x726']).toBeGreaterThanOrEqual(570);
    heights.bar = await heightOf(bar(page));

    await composer(page).click();
    await page.setViewportSize(KEYBOARD_OPEN);
    await expect(bar(page)).toBeVisible();
    await expect.poll(() => heightOf(thread(page))).toBeGreaterThanOrEqual(300);
    await measure('360x471 typing');
    const card = await boxOf(page.getByTestId('chat-composer'));
    // Only the safe area, which this browser has none of.
    expect(KEYBOARD_OPEN.height - (card.y + card.height), 'under the composer').toBeLessThan(1);
    await expect.poll(() => inThread(page.getByText(LAST))).toBe(true);

    await composer(page).blur();
    await page.setViewportSize(TURNED);
    await expectWholeBar(page, 'Calm Prism review');
    await measure('754x312');

    await page.setViewportSize(SIDE);
    const composerEnd = async () => {
      const box = await boxOf(page.getByTestId('chat-composer'));
      return box.y + box.height;
    };
    await expect.poll(composerEnd).toBeCloseTo(SIDE.height, 0);
    await measure('726x328');
    expect(heights['726x328']).toBeGreaterThanOrEqual(190);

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

  test('opens the conversation’s sheet from the title, and Share in its place', async ({
    page,
  }) => {
    // A chat is offered for sharing once the list says which one is the main one, as the server's does.
    const chats = [
      { ID: 'main-1', Kind: 'main', Title: 'Aura', TitleSet: true },
      { ID: CONV_ID, Kind: 'chat', Title: 'Calm Prism review', TitleSet: true },
    ];
    await openThread(page, [], async () => {
      await page.route('**/api/conversations*', (route) => route.fulfill(json(chats)));
    });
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

test.describe('from 1024 px', () => {
  for (const width of [1024, 1280, 1536]) {
    test(`the header's status covers no page name at ${String(width)} px`, async ({ page }) => {
      await page.setViewportSize({ width, height: 800 });
      await openThread(page);
      const header = page.locator('.shell-header');
      const pages = await boxOf(header.getByRole('navigation', { name: 'Primary' }));
      const status = await boxOf(header.getByRole('status', { name: /^Runtime/ }));
      expect(status.x).toBeGreaterThanOrEqual(pages.x + pages.width);
      const last = header.getByRole('button', { name: 'Settings', exact: true });
      if (width >= 1280) {
        // The longest words are Italian, and there they fit without a scroll.
        await header.getByRole('button', { name: 'Italiano' }).click();
        const hidden = await header
          .getByRole('navigation', { name: 'Principale' })
          .evaluate((nav) => nav.scrollWidth - nav.clientWidth);
        expect(hidden).toBeLessThanOrEqual(0);
        await header.getByRole('button', { name: 'English' }).click();
      }
      await last.scrollIntoViewIfNeeded();
      const at = await boxOf(last);
      expect(at.x + at.width).toBeLessThanOrEqual(pages.x + pages.width + 1);
      await last.click();
      await expect(page.locator('.aura-shell')).toHaveAttribute('data-surface', 'settings');
    });
  }

  for (const width of [1280, 1360, 1600]) {
    test(`a waiting update covers no page name at ${String(width)} px`, async ({ page }) => {
      await page.setViewportSize({ width, height: 800 });
      await openThread(page, [], async () => {
        await page.route('**/api/system/update', (route) =>
          route.fulfill(
            json({
              managed: true,
              state: 'pending',
              running_rev: '1111111',
              available_rev: '2222222',
              // Put off: the header keeps the way back, and no dialog covers it.
              deferred_until: new Date(Date.now() + 86_400_000).toISOString(),
              can_decide: true,
              error: '',
              live_runs: 0,
            }),
          ),
        );
      });
      const header = page.locator('.shell-header');
      await header.getByRole('button', { name: 'Italiano' }).click();
      await expect(header.getByRole('button', { name: 'Aggiornamento disponibile' })).toBeVisible();
      const hidden = await header
        .getByRole('navigation', { name: 'Principale' })
        .evaluate((nav) => nav.scrollWidth - nav.clientWidth);
      expect(hidden).toBeLessThanOrEqual(0);
    });
  }
});
