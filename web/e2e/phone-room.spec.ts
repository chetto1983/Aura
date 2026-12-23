import { expect, test, type Locator, type Page } from '@playwright/test';
import { CONV_ID, installCalmPrismFixture, openCalmPrism } from './support/calmPrismFixture';

// Measured on the operator's phone, 2026-12-23: the page is 360×726, and 360×471 with the keyboard
// open, where the conversation had 90 px left. No browser can be asked to open a keyboard, so the
// short viewport and a focused field stand in for it (interactive-widget=resizes-content). Touch or
// mouse is pinned per block, so every case runs on every project. What hangs on a touch pointer is
// asserted from the pointer the engine reports for that emulation, which Chromium must call coarse.

const PHONE = { width: 360, height: 726 };
const KEYBOARD_OPEN = { width: 360, height: 471 };
const LANDSCAPE = { width: 726, height: 360 };
const HALF_THE_PAGE = 235;
const LAST = 'Message number 30.';

function snapshot() {
  const messages = Array.from({ length: 30 }, (_, i) => ({
    id: `m-${String(i + 1)}`,
    role: i % 2 === 0 ? 'user' : 'assistant',
    content: `Message number ${String(i + 1)}.`,
  }));
  return JSON.stringify({ type: 'MESSAGES_SNAPSHOT', messages });
}

const QUESTION_TOKEN = 'phone-room-question';

// A question long enough that the card does not fit above the keyboard.
const question = {
  token: QUESTION_TOKEN,
  conversation_id: CONV_ID,
  kind: 'input',
  question: Array.from({ length: 12 }, (_, i) => `Point ${String(i + 1)} to weigh.`).join('\n\n'),
  priority: 0,
};

// openThread opens the 30-message conversation and returns what was sent from it.
async function openThread(page: Page, approvals: readonly unknown[] = []) {
  await installCalmPrismFixture(page, 'dark', false, false);
  await page.route('**/threads/*/messages', (route) =>
    route.fulfill({ status: 200, contentType: 'application/json', body: snapshot() }),
  );
  await page.route('**/api/approvals', (route) =>
    route.fulfill({
      status: 200,
      contentType: 'application/json',
      body: JSON.stringify(approvals),
    }),
  );
  const sent: { runs: number; answers: unknown[] } = { runs: 0, answers: [] };
  await page.route(`**/api/approvals/${QUESTION_TOKEN}/resolve`, (route) => {
    sent.answers.push(route.request().postDataJSON());
    return route.fulfill({
      status: 200,
      contentType: 'application/json',
      body: JSON.stringify({ outcome: 'approved', remaining: 0 }),
    });
  });
  page.on('request', (request) => {
    if (request.url().endsWith('/agent/run')) sent.runs += 1;
  });
  await openCalmPrism(page);
  await expect(page.getByText(LAST)).toBeAttached();
  return sent;
}

const header = (page: Page) => page.locator('.shell-header');
const thread = (page: Page) => page.locator('[data-thread-viewport]');
const composer = (page: Page) => page.getByPlaceholder('Ask Aura');
const jump = (page: Page) => page.getByRole('button', { name: 'Go to the last message' });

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

test.describe('on a phone', () => {
  test.use({ viewport: PHONE, hasTouch: true, isMobile: true });

  let coarse = false;
  test.beforeEach(async ({ page, browserName }) => {
    coarse = await page.evaluate(() => matchMedia('(pointer: coarse)').matches);
    // So the phone's rules cannot stop being tested unnoticed.
    if (browserName === 'chromium') expect(coarse).toBe(true);
  });

  test('has no cost line, and leaves nothing where it was', async ({ page }) => {
    await openThread(page);
    await expect(page.getByRole('contentinfo')).toBeHidden();
    expect(await heightOf(page.locator('.shell-bottom-dock'))).toBe(0);
    await expect(header(page)).toBeVisible();
    expect(await fontSizeOf(composer(page))).toBe(coarse ? '16px' : '15.5px');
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

  test('gives the thread half of the page while a message is typed', async ({ page }, testInfo) => {
    await openThread(page);
    await composer(page).click();
    await page.setViewportSize(KEYBOARD_OPEN);

    await expect(header(page)).toBeVisible({ visible: !coarse });
    if (coarse) {
      await expect.poll(() => heightOf(thread(page))).toBeGreaterThanOrEqual(HALF_THE_PAGE);
    }
    const card = await boxOf(page.getByTestId('chat-composer'));
    expect(KEYBOARD_OPEN.height - (card.y + card.height), 'under the composer').toBeLessThan(16);
    await expect.poll(() => inThread(page.getByText(LAST))).toBe(true);

    await composer(page).fill('one\ntwo\nthree');
    await testInfo.attach('keyboard-open.png', {
      body: await page.screenshot(),
      contentType: 'image/png',
    });

    await composer(page).blur();
    await expect(header(page)).toBeVisible();
  });

  test('keeps the header in landscape until a field is typed in', async ({ page }) => {
    await openThread(page);
    await page.setViewportSize(LANDSCAPE);
    await expect(header(page)).toBeVisible();
    await expect(page.getByRole('contentinfo')).toBeVisible({ visible: !coarse });
    await composer(page).click();
    await expect(header(page)).toBeVisible({ visible: !coarse });
  });

  test('keeps the header while a checkbox or a button is focused', async ({ page }) => {
    await openThread(page);
    await page.setViewportSize(KEYBOARD_OPEN);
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
      await expect(header(page), markup).toBeVisible();
      await page.locator('.shell-main').evaluate((main) => main.firstElementChild?.remove());
    }
  });

  for (const [posture, size] of [
    ['upright', KEYBOARD_OPEN],
    ['on its side', LANDSCAPE],
  ] as const) {
    test(`sends on the first tap while the composer is focused (${posture})`, async ({ page }) => {
      const sent = await openThread(page);
      await page.setViewportSize(size);
      await composer(page).click();
      await composer(page).fill('Send this.');
      await expect(header(page)).toBeVisible({ visible: !coarse });
      await tapInPlace(page, page.getByRole('button', { name: 'Send message' }));
      await expect.poll(() => sent.runs).toBe(1);
    });
  }

  // The thread hangs from the header's lower edge, so a header that came back at once would push a
  // card's buttons out from under the finger. Without reduced motion, which rewrites every
  // transition's duration (motion.css) and so defers even a header with no delay of its own.
  test('answers a waiting card on the first tap', async ({ page }) => {
    const sent = await openThread(page, [question]);
    await page.emulateMedia({ reducedMotion: 'no-preference' });
    await page.setViewportSize(KEYBOARD_OPEN);
    const card = page.locator(`[data-approval-token="${QUESTION_TOKEN}"]`);
    const answer = card.getByRole('button', { name: 'Answer' });
    await expect(card.getByRole('button', { name: 'Decline' })).toBeEnabled();
    const field = card.getByPlaceholder('Type your answer');
    await field.click();
    await field.fill('Go ahead.');
    await expect(header(page)).toBeVisible({ visible: !coarse });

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

test.describe('on a short desktop window with a mouse', () => {
  test.use({ viewport: { width: 1280, height: 471 }, hasTouch: false, isMobile: false });

  let coarse = false;
  test.beforeEach(async ({ page, browserName }) => {
    coarse = await page.evaluate(() => matchMedia('(pointer: coarse)').matches);
    // So the mouse's case cannot turn into a touch one unnoticed.
    if (browserName === 'chromium') expect(coarse).toBe(false);
  });

  test('hides nothing and keeps its own field size', async ({ page }) => {
    await openThread(page);
    await composer(page).click();
    await expect(header(page)).toBeVisible({ visible: !coarse });
    await expect(page.getByRole('contentinfo')).toBeVisible({ visible: !coarse });
    await expect(page.locator('[data-chat-workspace-controls]')).toBeVisible();
    // The root's 15.5 px: atmosphere.css has every field inherit it.
    expect(await fontSizeOf(composer(page))).toBe(coarse ? '16px' : '15.5px');

    await thread(page).evaluate((el) => {
      el.scrollTop = 0;
    });
    await expect(jump(page)).toBeVisible();
  });
});
