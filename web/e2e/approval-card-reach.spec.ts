import { expect, test, type Locator, type Page } from '@playwright/test';
import { collectBrowserHealth } from './support/browserHealth';
import { CONV_ID, installCalmPrismFixture, openCalmPrism } from './support/calmPrismFixture';

// The operator's report of 2026-10-28: on a 360 px phone, with the telemetry footer open, a
// plugin-install approval showed its question and its answer field, and nothing below them —
// no Answer, no Decline, no composer. Playwright's click() scrolls every ancestor, an
// overflow-hidden one included, so a spec that clicks would pass where a finger cannot. This
// one scrolls only what a finger can scroll and acts at the pixel.

const PLUGIN_TOKEN = 'plugin-install-reach-token';
const PHONE = { width: 360, height: 800 };

// The card of the report, as internal/approvaltext/presentation_plugin.go presents it.
function pluginInstall() {
  return {
    token: PLUGIN_TOKEN,
    conversation_id: CONV_ID,
    kind: 'approval',
    question: 'Approve plugin install?',
    priority: 0,
    presentation: {
      key: 'approval.plugin.install',
      params: {
        plugin: '"broker-analysis" "0.3.0"',
        source:
          'chetto1983/broker-analysis-mcp/broker-analysis@9886eb305a85b6291ab72fa43b16f77382b768ae',
        skills:
          '(5): "custom-analysis", "etf-selection", "fundamental-analysis", "risk-analysis", "technical-analysis"',
        connectors:
          '(1): "broker-analysis" (box): "uvx" "--from" "git+https://github.com/chetto1983/broker-analysis-mcp@v0.3.0" "broker-analysis-mcp"',
        skipped: '(0): none',
        mcp: 'enabled',
        notes: '(0): none',
        digest: '4fca0747d8c474b14d3125a8a9cd42b5692ac995d93ee24dc466ac8ec411e72b',
      },
    },
  };
}

const MAIL_TOKEN = 'mail-reach-token';
const MAIL_TOOL = 'mail__send_message';

// A mail longer than the phone, with a value and a name no line can hold.
function mail() {
  const scope = (name: string) => ({ label: name, value: `gateway_scope:${name}:${MAIL_TOOL}` });
  const lines = Array.from({ length: 48 }, (_, i) => `Riga ${String(i + 1)}`);
  return {
    token: MAIL_TOKEN,
    conversation_id: CONV_ID,
    kind: 'approval',
    question: `Approve ${MAIL_TOOL}?`,
    title: 'Send a message',
    options: ['once', 'session', 'always'].map(scope),
    priority: 0,
    presentation: {
      key: 'approval.gateway.mutation',
      params: {
        tool: MAIL_TOOL,
        risk: 'destructive',
        args: [
          'to: a@example.test',
          `link: https://example.test/${'x'.repeat(400)}`,
          `${'reply_to_'.repeat(8)}id: 7`,
          `body: ${lines.join('\n  ')}\n  \n  to: someone@else.test`,
          'note: ',
        ].join('\n'),
      },
    },
  };
}

// reachable is a finger's test: the centre of the element is inside the viewport and the
// element is what a tap there hits, so neither a clipping ancestor nor an overlay hides it.
async function reachable(target: Locator): Promise<boolean> {
  return target.evaluate((element) => {
    const box = element.getBoundingClientRect();
    const x = box.left + box.width / 2;
    const y = box.top + box.height / 2;
    if (x < 0 || y < 0 || x > innerWidth || y > innerHeight) return false;
    const hit = document.elementFromPoint(x, y);
    return hit !== null && element.contains(hit);
  });
}

// scrollUntilReachable scrolls the boxes a finger can scroll, up or down, nearest first: the page,
// and any ancestor whose overflow is auto or scroll. An overflow-hidden one is skipped, as a touch
// skips it. Not page.mouse.wheel: mobile WebKit refuses it, and the iPhone is the phone that
// matters.
async function scrollUntilReachable(target: Locator) {
  await target.evaluate((element) => {
    for (let box = element.parentElement; box !== null; box = box.parentElement) {
      const { overflowY } = getComputedStyle(box);
      const scrollable =
        box === document.scrollingElement || overflowY === 'auto' || overflowY === 'scroll';
      if (!scrollable) continue;
      const bottom = Math.min(box.getBoundingClientRect().bottom, innerHeight);
      const below = element.getBoundingClientRect().bottom - bottom;
      const top = Math.max(box.getBoundingClientRect().top, 0);
      const above = element.getBoundingClientRect().top - top;
      if (below > 0) box.scrollTop += below;
      else if (above < 0) box.scrollTop += above;
    }
  });
  expect(await reachable(target), 'no box a finger can scroll brings it within reach').toBe(true);
}

async function tap(page: Page, target: Locator) {
  const box = await target.boundingBox();
  if (box === null) throw new Error('the target is not rendered');
  await page.mouse.click(box.x + box.width / 2, box.y + box.height / 2);
}

// openOnPhone opens the thread with one card waiting and returns the answers sent for it.
async function openOnPhone(page: Page, card: { token: string }) {
  await page.setViewportSize(PHONE);
  await installCalmPrismFixture(page, 'dark');
  await page.route('**/api/approvals', (route) =>
    route.fulfill({
      status: 200,
      contentType: 'application/json',
      body: JSON.stringify([card]),
    }),
  );
  const resolved: unknown[] = [];
  await page.route(`**/api/approvals/${card.token}/resolve`, (route) => {
    resolved.push(route.request().postDataJSON());
    return route.fulfill({
      status: 200,
      contentType: 'application/json',
      body: JSON.stringify({ outcome: 'approved', remaining: 0 }),
    });
  });
  await openCalmPrism(page);
  return resolved;
}

// A card that opened by itself takes no answer for its first 600 ms, and a disabled button is not
// what a tap there hits.
async function takesAnswers(card: Locator) {
  await expect(card.getByRole('button', { name: 'Decline' })).toBeEnabled();
}

const healthOf = (page: Page, baseURL: string | undefined) =>
  collectBrowserHealth(page, new URL(baseURL ?? 'http://127.0.0.1:9080').origin);

test('a long approval keeps its answer within a finger on a phone', async ({
  page,
  baseURL,
}, testInfo) => {
  const health = healthOf(page, baseURL);
  const resolved = await openOnPhone(page, pluginInstall());

  const footer = page.getByRole('contentinfo');
  await footer.getByRole('button', { name: 'Show telemetry details' }).click();
  const card = page.locator(`[data-approval-token="${PLUGIN_TOKEN}"]`);
  await expect(card.getByText('broker-analysis-mcp', { exact: false })).toBeVisible({
    timeout: 15_000,
  });
  await expect.soft(page.getByPlaceholder('Ask Aura'), 'the locked composer').toBeInViewport({
    ratio: 1,
  });

  await takesAnswers(card);
  // Cancel run is in the card's top corner, away from the answers.
  await scrollUntilReachable(card.getByRole('button', { name: 'Cancel run' }));
  const answer = card.getByRole('button', { name: 'Answer' });
  await scrollUntilReachable(answer);
  expect(await reachable(card.getByRole('button', { name: 'Decline' })), 'Decline').toBe(true);
  await testInfo.attach('approval-reached.png', {
    body: await page.screenshot(),
    contentType: 'image/png',
  });
  const field = card.getByPlaceholder('Type your answer');
  expect(await reachable(field), 'the answer field').toBe(true);
  await tap(page, field);
  await page.keyboard.type('ok');
  await tap(page, answer);

  await expect(card.getByText('Answered.')).toBeVisible();
  expect(resolved).toEqual([{ action: 'accept', content: 'ok' }]);
  health.assertClean();
});

test('a long mail shows every value on a phone, and one tap approves it once', async ({
  page,
  baseURL,
}, testInfo) => {
  const health = healthOf(page, baseURL);
  const resolved = await openOnPhone(page, mail());
  const card = page.locator(`[data-approval-token="${MAIL_TOKEN}"]`);
  await expect(card).toBeVisible({ timeout: 15_000 });
  await takesAnswers(card);

  // Nothing is cut, hidden in a scroll of its own, or wider than the card.
  const clipped = await card.evaluate((element) =>
    [element, ...element.querySelectorAll('dl, dl *, h2, p')]
      .filter(
        (box) =>
          box.scrollWidth > box.clientWidth + 1 ||
          /auto|scroll/.test(getComputedStyle(box).overflowY),
      )
      .map((box) => box.outerHTML.slice(0, 120)),
  );
  expect(clipped).toEqual([]);
  const body = card.locator('dd').nth(3);
  await expect(body).toHaveText(/Riga 1\n[^]*Riga 48\n\nto: someone@else\.test$/, {
    useInnerText: true,
  });
  await scrollUntilReachable(body.locator('xpath=../following-sibling::div/dt'));

  const more = card.getByRole('button', { name: 'Other durations' });
  await scrollUntilReachable(more);
  await tap(page, more);
  const always = page.getByRole('menuitem', {
    name: `Always approve ${MAIL_TOOL}, tasks included`,
  });
  await expect(always).toBeInViewport({ ratio: 1 });
  await testInfo.attach('mail-menu.png', {
    body: await page.screenshot(),
    contentType: 'image/png',
  });
  await page.keyboard.press('Escape');
  await expect(always).toBeHidden();
  expect(resolved).toEqual([]);

  const approve = card.getByRole('button', { name: 'Approve once' });
  expect(await reachable(approve)).toBe(true);
  await tap(page, approve);
  await expect(card.getByText('Answered.')).toBeVisible();
  expect(resolved).toEqual([{ action: 'accept', content: `gateway_scope:once:${MAIL_TOOL}` }]);
  health.assertClean();
});
