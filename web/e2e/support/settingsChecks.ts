import { createRequire } from 'node:module';
import { expect, type Locator, type Page } from '@playwright/test';

// What every settings page is held to, at any width.

const AXE_PATH = createRequire(import.meta.url).resolve('axe-core/axe.min.js');

export async function expectNoSidewaysScroll(page: Page, where: string) {
  const overflow = await page.evaluate(() => {
    const wide = [...document.querySelectorAll('.aura-shell, .aura-shell *')].filter(
      (element) =>
        element.scrollWidth > element.clientWidth + 1 &&
        ['auto', 'scroll'].includes(getComputedStyle(element).overflowX),
    );
    const past = [...document.querySelectorAll('.shell-main button, .shell-main label')].filter(
      (element) => element.getBoundingClientRect().right > window.innerWidth + 1,
    );
    // A card clips what it holds: a control past its edge is cut with no scroll to show it.
    const cut = [...document.querySelectorAll('.shell-main section :is(button, input, a)')].filter(
      (element) => {
        const card = element.closest('section .overflow-hidden');
        return (
          card !== null &&
          element.getBoundingClientRect().right > card.getBoundingClientRect().right + 1
        );
      },
    );
    return {
      page: document.documentElement.scrollWidth - window.innerWidth,
      inside: [...wide, ...past, ...cut].map((element) => element.outerHTML.slice(0, 120)),
    };
  });
  expect(overflow.page, where).toBeLessThanOrEqual(0);
  expect(overflow.inside, where).toEqual([]);
}

/** No label or value of our own is broken inside a word: each word is drawn on one line. A name,
 * which wraps anywhere, is left out. */
export async function expectWholeWords(within: Locator) {
  const broken = await within
    .locator('[data-slot=item-title], [data-slot=item-value]')
    .evaluateAll((parts) =>
      parts.flatMap((part) => {
        const texts = document.createTreeWalker(part, NodeFilter.SHOW_TEXT);
        const found: string[] = [];
        for (let text = texts.nextNode(); text !== null; text = texts.nextNode()) {
          if (text.parentElement?.closest('.wrap-anywhere')) continue;
          for (const word of (text.textContent ?? '').matchAll(/\S+/g)) {
            const range = document.createRange();
            range.setStart(text, word.index);
            range.setEnd(text, word.index + word[0].length);
            if (range.getClientRects().length > 1) found.push(word[0]);
          }
        }
        return found;
      }),
    );
  expect(broken).toEqual([]);
}

/** Axe reads computed colours, so a surface caught mid fade-in (dialog, panel) blends
 * every foreground toward its background and reports color-contrast failures that do
 * not exist at rest — on a slow CI runner the 220 ms fade outlives the click that
 * opened it. Settle finite animations first; infinite ones (pulse) never finish and
 * are left alone. */
export async function settleAnimations(page: Page) {
  await page.evaluate(async () => {
    const finite = document
      .getAnimations()
      .filter((animation) => animation.effect?.getTiming().iterations !== Infinity);
    // A paused animation's `finished` never resolves: cap the wait, axe still runs.
    await Promise.race([
      Promise.allSettled(finite.map((animation) => animation.finished)),
      new Promise((resolve) => setTimeout(resolve, 2_000)),
    ]);
  });
}

export async function expectAxeClean(page: Page, where: string) {
  await settleAnimations(page);
  await page.addScriptTag({ path: AXE_PATH });
  const violations = await page.evaluate(async () => {
    const { axe } = window as unknown as {
      axe: {
        run(
          context: string,
          options: unknown,
        ): Promise<{ violations: { id: string; impact: string; nodes: { html: string }[] }[] }>;
      };
    };
    const results = await axe.run('.shell-main', {
      runOnly: { type: 'tag', values: ['wcag2a', 'wcag2aa'] },
    });
    return results.violations
      .filter(({ impact }) => impact === 'serious' || impact === 'critical')
      .map(({ id, nodes }) => `${id}: ${nodes[0]?.html.slice(0, 120) ?? ''}`);
  });
  expect(violations, where).toEqual([]);
}

/** A key's sentence is not squeezed beside "Saved" and "Change": on a phone it has the card's
 * width, less the row's padding. */
export async function expectKeySentenceWide(page: Page, key: string, where: string) {
  const row = page.locator(`.shell-main [data-setting=${key}] [data-slot=item]`);
  const sentence = await row.locator('[data-slot=item-description]').boundingBox();
  const whole = await row.boundingBox();
  expect(sentence?.width, where).toBeGreaterThanOrEqual((whole?.width ?? 0) - 34);
}
