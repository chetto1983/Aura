import { expect, test, type Locator } from '@playwright/test';
import { CONV_ID } from './support/calmPrismFixture';
import { openPage } from './support/openPage';
import {
  bar,
  boxOf,
  drag,
  json,
  KEYBOARD_OPEN,
  NARROW,
  openThread,
  PHONE,
  question,
  QUESTION_TOKEN,
  sheet,
  title,
  TURNED,
} from './support/phoneFrame';

// Aura's panel on a phone: what waits first, then her day, then what the conversation is spending.

const HTML_ASSET = {
  id: 'html-1',
  status: 'accepted',
  modality: 'document',
  file_name: 'kpi.html',
  mime_type: 'text/html',
  declared_size_bytes: 1,
  size_bytes: 1,
  source_kind: 'agent',
  content_hash: 'h',
  created_at: '2026-12-23T08:00:00Z',
};

// An expired mail follow-up asked outside any conversation.
const follow = (over: { id: number; subject: string; counterpart: string }) => ({
  state: 'expired',
  deadline: '2026-12-22T08:00:00Z',
  changed_at: '2026-12-22T08:00:00Z',
  conversation_id: null,
  ...over,
});

const TWO_ROWS = 52;

test.describe('Aura’s panel on a phone', () => {
  test.use({ viewport: PHONE, hasTouch: true, isMobile: true });

  test.beforeEach(async ({ page }) => {
    await page.route('**/api/approvals/grants', (route) => route.fulfill(json([])));
  });

  test('counts what waits on the chat, on Mail and on CRM', async ({ page }) => {
    await openThread(page, [question]);
    const avatar = page.getByRole('button', { name: 'Activity, 1 decision is waiting' });
    for (const name of ['Chat', 'Mail', 'CRM']) {
      await openPage(page, name);
      await expect(avatar).toBeVisible();
      await expect(bar(page).getByTestId('pending-count')).toHaveText('1');
    }
  });

  test('takes a panel row from CRM to its conversation, and Back returns', async ({ page }) => {
    await openThread(page, [question]);
    await openPage(page, 'CRM');
    const shell = page.locator('.aura-shell');
    await page.getByRole('button', { name: 'Activity, 1 decision is waiting' }).click();
    const panel = sheet(page, 'Activity');
    await expect(panel.getByTestId('sheet-handle')).toBeVisible();
    expect((await boxOf(panel)).y, 'of the page above the panel').toBeGreaterThanOrEqual(
      PHONE.height * 0.15 - 1,
    );
    // Only the chat knows what the open conversation is spending.
    await expect(panel.getByRole('contentinfo', { name: 'Runtime telemetry' })).toHaveCount(0);
    // The whole row is the link: a tap on its second line follows it too.
    const row = panel.getByRole('listitem').first();
    const at = await boxOf(row);
    expect(at.height).toBeGreaterThanOrEqual(44);
    await page.mouse.click(at.x + at.width / 2, at.y + at.height - 8);

    await expect(shell).toHaveAttribute('data-surface', 'chat');
    await expect(page).toHaveURL(new RegExp(`/c/${CONV_ID}$`));
    await expect(page.getByRole('dialog')).toHaveCount(0);
    await expect(page.locator(`[data-approval-token="${QUESTION_TOKEN}"]`)).toBeAttached();

    await page.goBack();
    await expect(shell).toHaveAttribute('data-surface', 'crm');
  });

  for (const [posture, size] of [
    ['at 360', PHONE],
    ['at 320', NARROW],
  ] as const) {
    test(`puts what waits first and the cost line last (${posture})`, async ({
      page,
    }, testInfo) => {
      const subject =
        'Offerta per la sostituzione dei quadri elettrici del capannone nord, seconda versione';
      await page.setViewportSize(size);
      await openThread(page, [question], async () => {
        // A long session's figures, the widest the line has to fit.
        await page.route(`**/api/conversations/${CONV_ID}`, (route) =>
          route.fulfill(
            json({
              ID: CONV_ID,
              Title: 'Calm Prism review',
              TitleSet: true,
              Status: 'active',
              TotalInputTokens: 123_400_000,
              TotalOutputTokens: 1_100_000,
              TotalCachedTokens: 9_000_000,
              TotalCostUSD: 0.0184,
              LastInputTokens: 888_800,
            }),
          ),
        );
        await page.route('**/api/mail-follows', (route) =>
          route.fulfill(json([follow({ id: 7, subject, counterpart: 'ada@example.com' })])),
        );
      });
      await page.getByRole('button', { name: /^Activity, 2 decisions/ }).click();
      const panel = sheet(page, 'Activity');

      await expect(panel.getByRole('tab')).toHaveCount(0);
      await expect(panel.getByRole('heading', { level: 2 })).toHaveText('Aura');
      await expect(panel.getByText('2 decisions are waiting')).toBeVisible();
      await expect(panel.getByRole('heading', { level: 3 }).first()).toHaveText('To decide');
      await expect(panel.getByRole('button', { name: /^Send/ })).toHaveCount(0);
      for (const name of [/^Prepare/, /^No longer needed/, /^Remind me in 3 days/]) {
        await expect(panel.getByRole('button', { name })).toBeVisible();
      }
      for (const control of await panel.getByRole('button').all()) {
        expect((await boxOf(control)).height).toBeGreaterThanOrEqual(44);
      }
      await testInfo.attach('panel-top.png', {
        body: await page.screenshot(),
        contentType: 'image/png',
      });

      // Her name once, and the state in words under it.
      await expect(panel.getByText('Aura', { exact: true })).toHaveCount(1);
      await expect(panel.getByRole('status').filter({ hasText: 'Waiting' })).toBeVisible();

      // The cost line is there before anything is scrolled, and stays at the sheet's end.
      const line = panel.getByRole('contentinfo', { name: 'Runtime telemetry' });
      await expect(line).toBeInViewport({ ratio: 1 });
      const scroller = panel.getByTestId('sheet-content');
      expect(await scroller.evaluate((el) => el.scrollHeight - el.clientHeight)).toBeGreaterThan(0);
      expect((await boxOf(line)).height, 'two short rows').toBeLessThanOrEqual(TWO_ROWS);
      await testInfo.attach('panel-unscrolled.png', {
        body: await page.screenshot(),
        contentType: 'image/png',
      });
      await scroller.evaluate((el) => {
        el.scrollTop = el.scrollHeight;
      });
      await expect(line).toBeInViewport({ ratio: 1 });
      // The head stays while the sheet scrolls.
      await expect(
        panel.getByRole('button', { name: 'Close the activity panel' }),
      ).toBeInViewport();
      const box = await boxOf(line);
      expect(box.x).toBeGreaterThanOrEqual(0);
      expect(box.x + box.width).toBeLessThanOrEqual(size.width);
      expect(box.y + box.height).toBeLessThanOrEqual(size.height + 0.5);
      const spill = await panel.evaluate((root) =>
        [...root.querySelectorAll('*')].reduce(
          (most, node) => Math.max(most, node.getBoundingClientRect().right),
          0,
        ),
      );
      expect(spill, 'something of the panel is cut').toBeLessThanOrEqual(size.width + 0.5);
      await testInfo.attach('panel-end.png', {
        body: await page.screenshot(),
        contentType: 'image/png',
      });
    });
  }

  test('keeps its cost line with the keyboard’s height and on its side', async ({
    page,
  }, testInfo) => {
    await openThread(page);
    const sizes: Record<string, unknown> = {};
    for (const size of [PHONE, KEYBOARD_OPEN, TURNED]) {
      await page.setViewportSize(size);
      await page.getByRole('button', { name: 'Activity', exact: true }).click();
      const panel = sheet(page, 'Activity');
      const top = (await boxOf(panel)).y;
      const head = await boxOf(panel.locator('header'));
      const line = panel.getByRole('contentinfo', { name: 'Runtime telemetry' });
      await expect(line).toBeInViewport({ ratio: 1 });
      const foot = await boxOf(line);
      sizes[`${String(size.width)}x${String(size.height)}`] = {
        panelTop: top,
        head: head.height,
        list: foot.y - (head.y + head.height),
        line: foot.height,
      };
      await page.keyboard.press('Escape');
    }
    await testInfo.attach('panel-sizes.json', {
      body: JSON.stringify(sizes),
      contentType: 'application/json',
    });
    console.log(testInfo.project.name, 'panel', JSON.stringify(sizes));
  });

  test('gives a row of one line a thumb’s height', async ({ page }) => {
    await openThread(page, [], async () => {
      const run = {
        at: '2026-12-23T08:00:00Z',
        kind: 'run',
        id: 'run-1',
        taskKind: 'agent_job',
        taskPayload: { title: 'Digest' },
        status: 'completed',
        summary: '',
        conversationId: CONV_ID,
      };
      await page.route('**/api/activity', (route) =>
        route.fulfill(
          json({
            timeZone: 'UTC',
            upcoming: [],
            days: [
              { date: '2026-12-23', rows: [run], omitted: 0, approvals: [], approvalsOmitted: 0 },
            ],
          }),
        ),
      );
    });
    await page.getByRole('button', { name: 'Activity', exact: true }).click();
    const row = sheet(page, 'Activity').getByRole('listitem').filter({ hasText: 'Digest' });
    await expect(row.getByRole('link')).toBeVisible();
    expect((await boxOf(row)).height).toBeGreaterThanOrEqual(44);
  });

  test('holds still while twelve decisions are scrolled, dragged and answered', async ({
    page,
  }) => {
    await openThread(page);
    let waiting = Array.from({ length: 12 }, (_, i) => ({
      ...question,
      token: `q-${String(i)}`,
      question: `Which address for order ${String(i)}?`,
    }));
    await page.route('**/api/approvals', (route) => route.fulfill(json(waiting)));
    const avatar = page.getByRole('button', { name: /^Activity, 12 decisions/ });
    await avatar.click();
    const panel = sheet(page, 'Activity');
    const scroller = panel.getByTestId('sheet-content');
    const top = (await boxOf(panel)).y;

    await scroller.evaluate((el) => {
      el.scrollTop = 300;
    });
    await drag(page, { x: 180, y: 400 }, 700);
    await expect(panel).toBeVisible();
    await scroller.evaluate((el) => {
      el.scrollTop = 0;
    });
    await drag(page, { x: 180, y: 300 }, 650);
    await expect(panel).toHaveCount(0);

    await avatar.click();
    waiting = [question];
    await expect(panel.getByText('1 decision is waiting')).toBeVisible({ timeout: 8000 });
    expect((await boxOf(panel)).y).toBeCloseTo(top, 0);
    waiting = [];
    await expect(panel.getByRole('heading', { name: 'To decide' })).toHaveCount(0, {
      timeout: 8000,
    });
    await expect(panel.getByText('decision is waiting')).toHaveCount(0);
    expect((await boxOf(panel)).y).toBeCloseTo(top, 0);
  });

  test('goes from the artifact list to one artifact and back, never two sheets', async ({
    page,
  }) => {
    await openThread(page);
    await page.route(/\/api\/assets\?thread_id=/, (route) => route.fulfill(json([HTML_ASSET])));
    await page.route(/\/api\/assets\/[^/]+\/download/, (route) =>
      route.fulfill({ status: 200, contentType: 'text/html', body: '<p>kpi</p>' }),
    );
    await title(page).click();
    await sheet(page, 'Conversation actions').getByRole('button', { name: 'Artifacts' }).click();
    const list = sheet(page, 'Artifacts');
    const row = list.getByRole('button', { name: /kpi\.html/ }).first();
    await expect(row).toBeVisible();
    await expect(list.getByRole('heading', { name: 'Artifacts' })).toHaveCount(1);
    const targets = [
      ...(await list.getByRole('button').all()),
      list.getByRole('link', { name: /kpi\.html/ }),
    ];
    for (const target of targets) {
      // The sheet's backdrop is a button too, and the page's whole size.
      expect((await boxOf(target)).height).toBeGreaterThanOrEqual(44);
    }
    await row.click();
    const one = sheet(page, 'kpi.html');
    await expect(one).toBeVisible();
    await expect(page.getByRole('dialog')).toHaveCount(1);
    await expect.poll(async () => (await boxOf(one)).width).toBe(PHONE.width);
    expect((await boxOf(one)).height).toBe(PHONE.height);
    // Its buttons are icons with names, and the file's name has the room.
    const name = one.getByText('kpi.html', { exact: true });
    expect((await boxOf(name)).width, 'of the name').toBeGreaterThan(100);
    for (const label of ['Comment', 'Show code']) {
      expect((await boxOf(one.getByRole('button', { name: label }))).height).toBeGreaterThanOrEqual(
        44,
      );
      await expect(one.getByText(label, { exact: true })).toBeHidden();
    }

    await page.keyboard.press('Escape');
    await expect(list.getByTestId('sheet-handle')).toBeVisible();
    await expect(page.getByRole('dialog')).toHaveCount(1);
    await page.keyboard.press('Escape');
    await expect(page.getByRole('dialog')).toHaveCount(0);
  });

  test('closes a revoke question and keeps the sheet under it', async ({ page }) => {
    await openThread(page);
    await page.route('**/api/shares**', (route) =>
      route.fulfill(
        json([
          {
            id: 's-1',
            tier: 'internal',
            url: '/share/s-1',
            created_at: '2026-12-23T08:00:00Z',
            updated_at: '2026-12-23T08:00:00Z',
          },
        ]),
      ),
    );
    await title(page).click();
    await sheet(page, 'Conversation actions').getByRole('button', { name: 'Artifacts' }).click();
    const list = sheet(page, 'Artifacts');
    await list.getByRole('button', { name: 'Revoke', exact: true }).click();
    const asked = page.getByRole('dialog').filter({ hasText: 'Cancel' });
    await expect(asked).toBeVisible();
    await page.keyboard.press('Escape');
    await expect(asked).toHaveCount(0);
    await expect(list).toBeVisible();
  });

  test('keeps Aura’s panel across 48rem, as a drawer there and a sheet here', async ({ page }) => {
    await openThread(page, [question]);
    await page.getByRole('button', { name: /^Activity, 1 decision/ }).click();
    const panel = sheet(page, 'Activity');
    await expect(panel.getByTestId('sheet-handle')).toBeVisible();
    await page.setViewportSize({ width: 900, height: 700 });
    await expect(panel.getByTestId('sheet-handle')).toHaveCount(0);
    await expect(panel.getByRole('tab')).toHaveCount(2);
    await expect(page.getByRole('contentinfo', { name: 'Runtime telemetry' })).toBeVisible();
    await page.setViewportSize(PHONE);
    await expect(panel.getByTestId('sheet-handle')).toBeVisible();
    await expect(panel.getByRole('tab')).toHaveCount(0);
    await expect(page.getByRole('contentinfo', { name: 'Runtime telemetry' })).toHaveCount(1);
  });

  for (const [posture, size] of [
    ['at 360', PHONE],
    ['at 320', NARROW],
  ] as const) {
    for (const language of ['it', 'en'] as const) {
      test(`keeps two rows with a compaction and an unpriced turn (${posture}, ${language})`, async ({
        page,
      }) => {
        await page.setViewportSize(size);
        await openThread(page, [], async () => {
          await page.route(`**/api/conversations/${CONV_ID}`, (route) =>
            route.fulfill(
              json({
                ID: CONV_ID,
                Title: 'Calm Prism review',
                TitleSet: true,
                Status: 'active',
                TotalInputTokens: 123_400_000,
                TotalOutputTokens: 1_100_000,
                TotalCachedTokens: 9_000_000,
                TotalCostUSD: 0.0184,
                UnpricedTurns: 1,
                LastInputTokens: 888_800,
              }),
            ),
          );
          await page.route('**/api/conversations/*/rot-events', (route) =>
            route.fulfill(
              json([
                {
                  TS: '2026-12-23T08:00:00Z',
                  Action: 'hard_drop_pairs',
                  PairsDropped: 128,
                  TokensBefore: 100,
                  TokensAfter: 60,
                },
              ]),
            ),
          );
          await page.addInitScript((chosen) => {
            localStorage.setItem('aura.language', chosen);
          }, language);
        });
        await page.getByRole('button', { name: /^(Activity|Attività)$/ }).click();
        const line = page
          .getByRole('dialog')
          .getByRole('contentinfo', { name: /Runtime telemetry|Telemetria runtime/ });
        await expect(line).toContainText('↺128');
        await expect(line).toContainText('≥ $0.0184');
        await expect(line).toBeInViewport({ ratio: 1 });
        expect((await boxOf(line)).height).toBeLessThanOrEqual(TWO_ROWS);
        const spill = await line.evaluate((root) =>
          [...root.querySelectorAll('*:not(.sr-only)')].reduce(
            (most, node) => Math.max(most, node.getBoundingClientRect().right),
            0,
          ),
        );
        expect(spill, 'something of the line is cut').toBeLessThanOrEqual(size.width - 4);
      });
    }
  }

  test('leaves a row’s opened text and its waiting buttons their own taps', async ({ page }) => {
    await openThread(page, [], async () => {
      const decided = {
        at: '2026-12-23T08:00:00Z',
        kind: 'approval',
        id: 'ap-1',
        status: 'done',
        scope: 'once',
        brief: 'to: ada@example.com',
        title: 'Send a message',
        conversationId: CONV_ID,
      };
      await page.route('**/api/activity', (route) =>
        route.fulfill(
          json({
            timeZone: 'UTC',
            upcoming: [],
            days: [
              {
                date: '2026-12-23',
                rows: [],
                omitted: 0,
                approvals: [decided],
                approvalsOmitted: 0,
              },
            ],
          }),
        ),
      );
      await page.route('**/api/mail-follows', (route) =>
        route.fulfill(
          json([
            { ...follow({ id: 7, subject: 'Offerta', counterpart: '' }), conversation_id: CONV_ID },
          ]),
        ),
      );
      // The answer never comes: the buttons stay disabled.
      await page.route('**/api/mail-follows/7/answer', () => undefined);
    });
    await openPage(page, 'CRM');
    await page.getByRole('button', { name: /^Activity, 1 decision/ }).click();
    const panel = sheet(page, 'Activity');

    const covered = async (target: Locator) =>
      target.evaluate((node) => {
        const box = node.getBoundingClientRect();
        const hit = document.elementFromPoint(box.x + box.width / 2, box.y + box.height / 2);
        return hit?.closest('a') !== null;
      });
    await panel.getByRole('button', { name: 'Details' }).click();
    const details = panel.getByText('to: ada@example.com');
    await details.scrollIntoViewIfNeeded();
    expect(await covered(details), 'the link lies over the opened text').toBe(false);

    const drop = panel.getByRole('button', { name: /^No longer needed/ });
    await drop.click();
    await expect(drop).toBeDisabled();
    const at = await boxOf(drop);
    await page.mouse.click(at.x + at.width / 2, at.y + at.height / 2);
    await expect(panel).toBeVisible();
    await expect(page.locator('.aura-shell')).toHaveAttribute('data-surface', 'crm');
  });

  test('closes from its head with the list scrolled too', async ({ page }) => {
    await openThread(page);
    await page.setViewportSize(KEYBOARD_OPEN);
    await page.getByRole('button', { name: 'Activity', exact: true }).click();
    const panel = sheet(page, 'Activity');
    await panel.getByTestId('sheet-content').evaluate((el) => {
      el.scrollTop = 200;
    });
    const head = await boxOf(panel.locator('header'));
    await drag(page, { x: 180, y: head.y + 20 }, head.y + 280);
    await expect(panel).toHaveCount(0);
  });
});
