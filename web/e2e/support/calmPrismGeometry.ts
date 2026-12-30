import { expect, type Locator, type Page } from '@playwright/test';

export interface BoundingBox {
  readonly x: number;
  readonly y: number;
  readonly width: number;
  readonly height: number;
}

export async function boxFor(locator: Locator): Promise<BoundingBox> {
  await locator.scrollIntoViewIfNeeded();
  const box = await locator.boundingBox();
  if (box === null) throw new Error('required rectangle is not rendered');
  return box;
}

export async function expectInsideViewport(locator: Locator, page: Page, label = 'rectangle') {
  const box = await boxFor(locator);
  const viewport = page.viewportSize();
  if (viewport === null) throw new Error('viewport is unavailable');
  const evidence = `${label}: ${JSON.stringify({ box, viewport })}`;
  expect(box.x, evidence).toBeGreaterThanOrEqual(0);
  expect(box.y, evidence).toBeGreaterThanOrEqual(0);
  expect(box.x + box.width, evidence).toBeLessThanOrEqual(viewport.width);
  expect(box.y + box.height, evidence).toBeLessThanOrEqual(viewport.height);
}

/** What sits over the thread: the chat's controls row, or a phone's bar. */
export const CHAT_TOP =
  '[data-chat-workspace-controls], .aura-shell > div > header:not(.shell-header)';

/** Whether two rectangles share more than the sub-pixel a scroller's own rounding leaves. */
export function intersects(a: BoundingBox, b: BoundingBox) {
  const over = (from: number, to: number) => to - from >= 1;
  return (
    over(Math.max(a.x, b.x), Math.min(a.x + a.width, b.x + b.width)) &&
    over(Math.max(a.y, b.y), Math.min(a.y + a.height, b.y + b.height))
  );
}

export async function expectPairSeparate(first: Locator, second: Locator) {
  await second.scrollIntoViewIfNeeded();
  const [firstBox, secondBox] = await Promise.all([first.boundingBox(), second.boundingBox()]);
  if (firstBox === null || secondBox === null) {
    throw new Error('required rectangle pair is not rendered');
  }
  expect(
    intersects(firstBox, secondBox),
    `rectangles intersect: ${JSON.stringify({ firstBox, secondBox })}`,
  ).toBe(false);
}

function userBubble(page: Page) {
  return page
    .locator('[data-message-role="user"] .aura-bubble')
    .filter({ hasText: 'Compare the release evidence, the attached runbook' })
    .first();
}

function attachment(page: Page) {
  return page
    .getByText('international-customer-reconciliation-operational-readiness-runbook-final.docx')
    .locator('xpath=ancestor::*[@data-slot="card"][1]');
}

export async function expectNoHorizontalOverflow(page: Page) {
  expect(
    await page.evaluate(
      () => document.documentElement.scrollWidth <= document.documentElement.clientWidth,
    ),
  ).toBe(true);
}

export async function expectCalmPrismGeometry(page: Page) {
  const controls = page.locator(CHAT_TOP);
  const firstContent = page.locator('[data-message-content]').first();
  const firstAction = page.locator('[data-message-actions]').first();
  const firstProse = page.locator('[data-message-prose]').first();
  await expectPairSeparate(controls, userBubble(page));
  await expectPairSeparate(controls, attachment(page));
  await expectPairSeparate(controls, firstAction);
  await expectPairSeparate(controls, firstProse);
  await expectPairSeparate(controls, firstContent);

  // A row lies over no bubble of its own message once it shows.
  const actionRows = page.locator('[data-message-actions]');
  for (const [index, row] of (await actionRows.all()).entries()) {
    await row.locator('xpath=..').scrollIntoViewIfNeeded();
    await row.locator('xpath=..').focus();
    const rowBox = await boxFor(row);
    for (const bubble of await row.locator('xpath=..').locator('.aura-bubble').all()) {
      const bubbleBox = await boxFor(bubble);
      expect(
        intersects(rowBox, bubbleBox),
        `message action ${String(index)} intersects words: ${JSON.stringify({ rowBox, bubbleBox })}`,
      ).toBe(false);
    }
    await expectInsideViewport(row, page, `message action ${String(index)}`);
  }
  for (const block of await page.locator('[data-message-prose]').all()) {
    await expectInsideViewport(block, page);
  }
  await expectInsideViewport(controls, page);
  await expectNoHorizontalOverflow(page);
}

export async function expectCoarseTargets(page: Page) {
  const targets = page.locator('[data-required-touch-target]:visible');
  expect(await targets.count()).toBeGreaterThan(0);
  for (const [index, target] of (await targets.all()).entries()) {
    const box = await boxFor(target);
    const context = await target.evaluate((element) => ({
      tag: element.tagName,
      label: element.getAttribute('aria-label'),
      text: element.textContent?.trim() ?? '',
      className: element.getAttribute('class') ?? '',
    }));
    const evidence = `touch target ${String(index)}: ${JSON.stringify({ box, context })}`;
    expect(box.width, evidence).toBeGreaterThanOrEqual(44);
    expect(box.height, evidence).toBeGreaterThanOrEqual(44);
  }
}

export async function expectActionVisibility(page: Page, coarse: boolean) {
  const message = page
    .locator('[data-message-role="assistant"]:has([data-message-actions])')
    .first();
  const row = message.locator('[data-message-actions]');
  const shown = () => row.evaluate((element) => getComputedStyle(element).opacity);
  await row.scrollIntoViewIfNeeded();
  expect(await shown()).toBe('0');
  if (coarse) {
    await message.locator('.aura-bubble').first().tap();
    await expect.poll(shown).toBe('1');
    return;
  }
  await message.hover();
  await expect.poll(shown).toBe('1');
  await page.mouse.move(0, 0);
  await row.getByRole('button').first().focus();
  await expect.poll(shown).toBe('1');
}
