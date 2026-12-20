import { expect, test, type Page, type Route } from '@playwright/test';
import { gotoAuthenticated } from './auth';
import { expandToolRow } from './support/toolRow';

// displays.spec.ts — the Phase 26 typed-display protocol E2E matrix. It proves the
// cockpit renders every DisplayPayload kind through the REAL in-browser DisplayRouter
// (the same reducer→snapshot→part.display→ToolFallback→DisplayRouter path the live
// aura.display CUSTOM event drives), plus the citation click-through, the answer-level
// "Sources (N)" button, the read-only Source Explorer, in-card pagination, and the
// security postures (no SSRF internals in system_event, escaped code, sanitized
// document, no-mailbox swarm). Runs on desktop chromium + mobile chrome/safari.
//
// Determinism: each test opens a thread whose MESSAGES_SNAPSHOT carries an assistant
// turn with a tool-call part whose `display` is the payload under test. The cockpit
// rehydrates it on open (the D-06 replay path proven in replay.spec) — no streaming
// timing, no live LLM, one render through the real router. Every heavy route is mocked
// at the page-network layer so only the served SPA + auth come from `aura serve`.

const CONV_ID = '77777777-7777-7777-7777-777777777777';

function conversationRecord(): Record<string, unknown> {
  return {
    id: CONV_ID,
    title: 'Displays thread',
    status: 'active',
    total_input_tokens: 0,
    total_output_tokens: 0,
    total_cached_tokens: 0,
    total_cost_usd: 0,
  };
}

interface ToolCallSnapshot {
  readonly id: string;
  readonly function: { readonly name: string; readonly arguments: string };
  readonly display: Record<string, unknown>;
}

function snapshotBody(answer: string, toolCalls: readonly ToolCallSnapshot[]): string {
  return JSON.stringify({
    type: 'MESSAGES_SNAPSHOT',
    messages: [
      { id: 'u-1', role: 'user', content: 'q' },
      { id: 'a-1', role: 'assistant', content: answer, toolCalls },
    ],
  });
}

async function installBaseRoutes(page: Page, snapshot: string) {
  await page.route('**/api/conversations*', (route) => {
    if (route.request().url().includes(`/api/conversations/${CONV_ID}`)) {
      return route.fulfill({
        status: 200,
        contentType: 'application/json',
        body: JSON.stringify(conversationRecord()),
      });
    }
    return route.fulfill({
      status: 200,
      contentType: 'application/json',
      body: JSON.stringify([conversationRecord()]),
    });
  });
  await page.route('**/api/conversations/*/rot-events', (route) =>
    route.fulfill({ status: 200, contentType: 'application/json', body: '[]' }),
  );
  await page.route('**/api/approvals', (route) =>
    route.fulfill({ status: 200, contentType: 'application/json', body: '[]' }),
  );
  await page.route('**/threads/*/messages', (route) =>
    route.fulfill({ status: 200, contentType: 'application/json', body: snapshot }),
  );
  // The image-proxy: a tiny PNG so the web_result thumbnail loads through the proxy
  // path (we assert the src is the proxy, not a raw external host).
  await page.route('**/api/image-proxy*', (route: Route) =>
    route.fulfill({
      status: 200,
      contentType: 'image/png',
      body: Buffer.from(
        'iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAQAAAC1HAwCAAAAC0lEQVR42mP8z8BQDwAEhQGAhKmMIQAAAABJRU5ErkJggg==',
        'base64',
      ),
    }),
  );
}

async function openWith(
  page: Page,
  answer: string,
  display: Record<string, unknown>,
  toolName = 'web_search',
) {
  const snapshot = snapshotBody(answer, [
    { id: 'call-1', function: { name: toolName, arguments: '{"query":"q"}' }, display },
  ]);
  await installBaseRoutes(page, snapshot);
  await gotoAuthenticated(page, `/c/${CONV_ID}`);
}

/** The disc's box against every visible control button of the chat header, and the page width. */
async function expectDiscClearOfControls(page: Page) {
  const { disc, controls, scrollWidth, viewport } = await page.evaluate(() => {
    const box = (el: Element) => {
      const r = el.getBoundingClientRect();
      return { x: r.x, y: r.y, right: r.right, bottom: r.bottom };
    };
    const header = document.querySelector('[data-chat-workspace-controls]');
    const discEl = header?.querySelector('.aura-presence__disc');
    if (header === null || header === undefined || discEl === null || discEl === undefined)
      throw new Error('header not laid out');
    const buttons = [...header.querySelectorAll('button')].filter(
      (b) => !b.closest('.aura-presence') && b.getBoundingClientRect().width > 0,
    );
    return {
      disc: box(discEl),
      controls: buttons.map(box),
      scrollWidth: document.documentElement.scrollWidth,
      viewport: window.innerWidth,
    };
  });
  expect(controls.length).toBeGreaterThan(0);
  for (const control of controls) {
    const apart =
      control.right <= disc.x + 0.5 ||
      control.x >= disc.right - 0.5 ||
      control.bottom <= disc.y + 0.5 ||
      control.y >= disc.bottom - 0.5;
    expect(
      apart,
      `control ${JSON.stringify(control)} overlaps the disc ${JSON.stringify(disc)}`,
    ).toBe(true);
  }
  expect(scrollWidth).toBe(viewport);
}

// ---- Fixtures: one DisplayPayload per kind (snake_case wire shape, 26-01) ----

function webResultPayload(): Record<string, unknown> {
  const results = Array.from({ length: 5 }, (_, i) => ({
    title: `Result ${String(i + 1)}`,
    url: `https://site${String(i + 1)}.example.com/p`,
    snippet: `snippet body number ${String(i + 1)}`,
    domain: `site${String(i + 1)}.example.com`,
    score: 0.9 - i * 0.1,
    ...(i < 2 ? { thumbnail: `https://img.example.com/${String(i)}.png` } : {}),
    ref_id: `src-${String(i + 1)}`,
  }));
  const sources = results.map((r, i) => ({
    ref_id: r.ref_id,
    index: i + 1,
    type: 'web_result',
    title: r.title,
    url: r.url,
    snippet: r.snippet,
    cited: i === 0,
  }));
  return { type: 'web_result', tool_call_id: 'call-1', title: 'q', web_results: results, sources };
}

test.describe('Phase 26 — typed displays (desktop + mobile)', () => {
  test('web_result renders a rich card with image-proxy thumbnails + in-card pagination', async ({
    page,
  }, testInfo) => {
    await openWith(page, 'Here are results.', webResultPayload());
    await expandToolRow(page);

    await expect(page.getByText('Web results').first()).toBeVisible({ timeout: 15000 });
    await expect(page.getByText('Result 1').first()).toBeVisible();
    await expect(page.getByText('snippet body number 1').first()).toBeVisible();
    await expect(page.getByText('site1.example.com').first()).toBeVisible();

    // Thumbnails enter the DOM ONLY through the backend image-proxy (T-26-15). No raw
    // external <img src="http…"> to an arbitrary host.
    const proxied = page.locator('img[src^="/api/image-proxy?url="]');
    await expect(proxied.first()).toBeVisible();
    const rawExternal = await page.locator('img[src^="http"]').count();
    expect(rawExternal).toBe(0);

    // In-card pagination: 5 results, default 3/page → "1–3 of 5".
    await expect(page.getByText('1–3 of 5').first()).toBeVisible();
    await page.getByRole('button', { name: 'Next page' }).first().click();
    await expect(page.getByText('4–5 of 5').first()).toBeVisible();

    await page.screenshot({ path: testInfo.outputPath('web-result-card.png'), fullPage: true });
  });

  test('citation chip opens the read-only Source Explorer focused on the source', async ({
    page,
  }) => {
    await openWith(page, 'Cited answer.', webResultPayload());
    await expandToolRow(page);
    await expect(page.getByText('Web results').first()).toBeVisible({ timeout: 15000 });

    // The first source is cited → its citation chip carries citation.aria "Source 1: …".
    const chip = page.getByRole('button', { name: /Source 1:/ }).first();
    await expect(chip).toBeVisible();
    await chip.click();

    // The shared Source Explorer dialog opens, focused to Metadata for that source.
    const dialog = page.getByRole('dialog', { name: 'Sources' });
    await expect(dialog).toBeVisible({ timeout: 10000 });
    await expect(dialog.getByText('These views are read-only.')).toBeVisible();
    // No governance-write control this milestone (T-26-19).
    for (const label of ['Re-Analyze', 'Clear', 'Save', 'Edit', 'Apply']) {
      await expect(dialog.getByRole('button', { name: new RegExp(label, 'i') })).toHaveCount(0);
    }
    await page.keyboard.press('Escape');
    await expect(dialog).toBeHidden();
  });

  test('"Sources (N)" button opens the Source Explorer with read-only Table/Metadata/Configuration', async ({
    page,
  }, testInfo) => {
    await openWith(page, 'Answer with sources.', webResultPayload());
    await expandToolRow(page);
    await expect(page.getByText('Web results').first()).toBeVisible({ timeout: 15000 });

    const sourcesBtn = page.getByRole('button', { name: 'View 5 sources' });
    await expect(sourcesBtn).toBeVisible();
    await sourcesBtn.click();

    const dialog = page.getByRole('dialog', { name: 'Sources' });
    await expect(dialog).toBeVisible({ timeout: 10000 });
    // Read-only tab strip.
    await expect(dialog.getByRole('tab', { name: 'Table' })).toBeVisible();
    await expect(dialog.getByRole('tab', { name: 'Metadata' })).toBeVisible();
    await expect(dialog.getByRole('tab', { name: 'Configuration' })).toBeVisible();
    // Table view: the read-only source search + at least one source row.
    await expect(dialog.getByPlaceholder('Search sources')).toBeVisible();
    await expect(dialog.getByText('Result 1').first()).toBeVisible();

    await testInfo.attach('source-explorer.png', {
      body: await page.screenshot({ fullPage: true }),
      contentType: 'image/png',
    });

    await dialog.getByRole('tab', { name: 'Configuration' }).click();
    await expect(dialog.getByText('Configuration is read-only this release.')).toBeVisible();
    // The whole sheet exposes NO write/destructive verbs.
    for (const label of ['Re-Analyze', 'Clear', 'Save', 'Edit', 'Apply', 'Delete']) {
      await expect(dialog.getByRole('button', { name: new RegExp(label, 'i') })).toHaveCount(0);
    }
    await page.keyboard.press('Escape');
    await expect(dialog).toBeHidden();
  });

  test('document card renders sanitized markdown and never executes injected script', async ({
    page,
  }) => {
    const display = {
      type: 'document',
      tool_call_id: 'call-1',
      document: {
        title: 'Fetched Page',
        url: 'https://docs.example.com/x',
        content_md:
          '# Heading One\n\nA paragraph with **bold**.\n\n- bullet alpha\n- bullet beta\n\n<script>window.__xss_doc = true;</script>',
      },
    };
    await openWith(page, 'Document follows.', display, 'web_fetch');
    await expandToolRow(page);

    const chatRegion = page.getByRole('region', { name: 'Chat' });
    await expect(chatRegion.getByText('Document', { exact: true }).first()).toBeVisible({
      timeout: 15000,
    });
    await expect(page.getByRole('heading', { name: 'Heading One' })).toBeVisible();
    await expect(page.getByText('bullet alpha')).toBeVisible();
    // The injected <script> was sanitized — it did not execute.
    const xss = await page.evaluate(() => (window as unknown as Record<string, unknown>).__xss_doc);
    expect(xss).toBeUndefined();
  });

  test('system_event card shows only a safe classified label (no SSRF internals)', async ({
    page,
  }) => {
    const display = {
      type: 'system_event',
      tool_call_id: 'call-1',
      system: {
        class: 'blocked_url',
        reason: 'blocked_url',
        // A would-be leaky message — the card must NEVER render free text or the IP.
        message: 'dial tcp 169.254.169.254:80: connect to metadata host blocked',
        severity: 'error',
      },
    };
    await openWith(page, 'Blocked.', display, 'web_fetch');

    await expect(page.getByText('System').first()).toBeVisible({ timeout: 15000 });
    await expect(page.getByText('This URL was blocked by the safety policy.')).toBeVisible();
    await expect(page.locator('[role="status"]').first()).toBeVisible();
    // T-26-12: no SSRF internals / raw message anywhere in the DOM.
    await expect(page.getByText('169.254.169.254')).toHaveCount(0);
    await expect(page.getByText(/metadata host blocked/)).toHaveCount(0);
  });

  test('swarm_report keeps agent cards visible with details and no mailbox theater', async ({
    page,
  }) => {
    const display = {
      type: 'swarm_report',
      tool_call_id: 'call-1',
      swarm: [
        { goal_index: 0, child_id: 'child-aaa', status: 'ok', summary: 'gathered the facts' },
        {
          goal_index: 1,
          child_id: 'child-bbb',
          status: 'failed',
          summary: 'partial',
          error: 'rate limited',
        },
      ],
    };
    await openWith(page, 'Workers done.', display, 'swarm_spawn');

    const swarmCard = page.getByRole('list', { name: 'Agents', exact: true });
    await expect(swarmCard).toBeVisible({ timeout: 15000 });
    await expect(swarmCard.getByRole('listitem')).toHaveCount(2);
    await expect(swarmCard.getByRole('button', { name: 'Open activity' })).toHaveCount(2);
    await expect(page.getByText('Completed').first()).toBeVisible();
    await expect(page.getByText('Failed').first()).toBeVisible();

    // Row-expand reveals summary + error in place.
    await page.getByRole('button', { name: 'Toggle agent details' }).nth(1).click();
    await expect(page.getByRole('definition').filter({ hasText: 'rate limited' })).toBeVisible();

    // D-08: no inter-agent chat / mailbox affordance INSIDE the swarm card. Scope the
    // assertion to the assistant answer message (the page-level "Ask Aura" composer is
    // a legitimate textbox and must NOT count against the swarm display).
    expect(await swarmCard.getByRole('textbox').count()).toBe(0);
    await expect(swarmCard.getByPlaceholder(/message|reply/i)).toHaveCount(0);
  });

  test('a long agent activity scrolls inside its list, never the whole pane', async ({ page }) => {
    // Measured 2026-12-19 on the lab VM: a worker's 20 tool rows made the pane 1,176 px tall in a
    // 737 px panel, so a wheel at the list's end scrolled the header away and left the bottom empty.
    const sse = (frames: readonly Record<string, unknown>[]) =>
      `retry: 600000\n${frames.map((f) => `data: ${JSON.stringify(f)}\n\n`).join('')}`;
    // A line of text between calls keeps them apart: three or more calls in a row fold into one
    // collapsed group, which would leave the list short and the test proving nothing.
    const activity = Array.from({ length: 20 }, (_, i) => {
      const id = `w-call-${String(i)}`;
      const note = `w-note-${String(i)}`;
      return [
        { type: 'TEXT_MESSAGE_START', messageId: note, role: 'assistant' },
        { type: 'TEXT_MESSAGE_CONTENT', messageId: note, delta: `Looking at step ${String(i)}.` },
        { type: 'TEXT_MESSAGE_END', messageId: note },
        { type: 'TOOL_CALL_START', toolCallId: id, toolCallName: 'document_search' },
        { type: 'TOOL_CALL_ARGS', toolCallId: id, delta: `{"query":"query ${String(i)}"}` },
        { type: 'TOOL_CALL_END', toolCallId: id },
        { type: 'TOOL_CALL_RESULT', toolCallId: id, content: `result ${String(i)}` },
      ];
    }).flat();
    const status = {
      type: 'CUSTOM',
      name: 'aura.swarm.worker',
      value: {
        child_id: 'child-aaa',
        status: 'running',
        last_event_at: '2026-12-19T14:02:00Z',
        events: activity.length,
        duration_sec: 40,
        goal: 'find the registry',
        can_steer: true,
        can_cancel: true,
      },
    };
    await page.route('**/swarm/events*', (route) =>
      route.fulfill({
        status: 200,
        contentType: 'text/event-stream',
        body: route.request().url().includes('child=') ? sse(activity) : sse([status]),
      }),
    );
    const display = {
      type: 'swarm_report',
      tool_call_id: 'call-1',
      swarm: [{ goal_index: 0, child_id: 'child-aaa', status: 'running', summary: 'working' }],
    };
    await openWith(page, 'Worker busy.', display, 'swarm_spawn');

    await page.getByRole('button', { name: 'Open activity' }).click();
    const pane = page.locator('section', {
      has: page.getByRole('heading', { name: 'Agent activity' }),
    });
    await expect(pane.getByText('Looking at step 19.', { exact: true })).toBeAttached({
      timeout: 15000,
    });
    // The panel's scroller is the nearest ancestor that scrolls: the side panel on a desktop, the
    // drawer on a phone. One pixel of slack absorbs fractional device pixel ratios.
    const [listOverflows, paneHeight, scrollerHeight, scrollerContent] = await pane.evaluate(
      (section) => {
        const list = section.querySelector('.overflow-y-auto');
        let scroller = section.parentElement;
        while (scroller !== null && !/auto|scroll/.test(getComputedStyle(scroller).overflowY)) {
          scroller = scroller.parentElement;
        }
        if (list === null || scroller === null) throw new Error('pane not laid out');
        return [
          list.scrollHeight > list.clientHeight,
          section.getBoundingClientRect().height,
          scroller.clientHeight,
          scroller.scrollHeight,
        ] as const;
      },
    );
    expect(listOverflows).toBe(true);
    expect(paneHeight).toBeLessThanOrEqual(scrollerHeight + 1);
    expect(scrollerContent).toBeLessThanOrEqual(scrollerHeight + 1);
  });

  test("a phone header keeps Aura's face and state whole beside a busy team", async ({ page }) => {
    // Rewritten for the three-zone header (team left, Aura's disc centred with its state line
    // under it, controls right). The old assertions put the face, the state and the team button
    // on one row, in that order, which the header no longer is. Still guards the measured
    // 2026-12-18 bug: the team button squeezed the face to 18 px and the state line to 0 px.
    await page.setViewportSize({ width: 320, height: 800 });
    const running = (child: string, goal: number) => ({
      goal_index: goal,
      child_id: child,
      status: 'running',
      summary: 'working',
    });
    const display = {
      type: 'swarm_report',
      tool_call_id: 'call-1',
      swarm: [running('child-aaa', 0), running('child-bbb', 1)],
    };
    await openWith(page, 'Workers busy.', display, 'swarm_spawn');

    const presence = page.getByTestId('agent-presence');
    const team = page.getByRole('button', { name: 'Open agent activity' });
    await expect(team).toBeVisible({ timeout: 15000 });
    await expect(presence).toHaveAttribute('data-state', 'working');
    const [face, status] = await Promise.all([
      presence.locator('.aura-presence__disc').boundingBox(),
      presence.getByRole('status').boundingBox(),
    ]);
    if (face === null || status === null) throw new Error('header not laid out');
    expect(face.width).toBeGreaterThan(30);
    expect(status.width).toBeGreaterThan(30);
    expect(status.y).toBeGreaterThanOrEqual(face.y + face.height - 1);
    await expectDiscClearOfControls(page);
  });

  for (const width of [320, 360]) {
    test(`the ${String(width)} px header keeps Aura clear of every control, with no sideways scroll`, async ({
      page,
    }) => {
      await page.setViewportSize({ width, height: 800 });
      await openWith(page, 'Header.', webResultPayload());
      await expect(page.getByTestId('agent-presence')).toBeVisible({ timeout: 15000 });
      await expectDiscClearOfControls(page);
    });
  }

  test('table card supports sort / filter / copy / CSV and paginates rows', async ({ page }) => {
    const display = {
      type: 'table',
      tool_call_id: 'call-1',
      table: {
        columns: ['City', 'Pop'],
        rows: [
          ['Rome', '2800000'],
          ['Milan', '1400000'],
          ['Naples', '960000'],
          ['Turin', '870000'],
        ],
      },
    };
    await openWith(page, 'Table follows.', display, 'shell_exec');
    await expandToolRow(page);

    await expect(page.getByText('Table').first()).toBeVisible({ timeout: 15000 });
    await expect(page.getByRole('button', { name: 'Sort by City' })).toBeVisible();
    await expect(page.getByPlaceholder('Filter rows')).toBeVisible();
    await expect(page.getByRole('button', { name: 'Copy table' })).toBeVisible();
    await expect(page.getByRole('button', { name: 'Export table as CSV' })).toBeVisible();

    // Filter narrows the rows.
    await page.getByPlaceholder('Filter rows').fill('Rome');
    await expect(
      page.getByText('Rome', { exact: true }).and(page.locator(':visible')),
    ).toBeVisible();
    await expect(page.getByText('Milan')).toHaveCount(0);
  });

  test('code card renders escaped body (no execution) with a copy control', async ({ page }) => {
    const display = {
      type: 'code',
      tool_call_id: 'call-1',
      code: {
        body: '<script>window.__xss_code = true;</script>\nconst x = 1;',
        lang: 'javascript',
      },
    };
    await openWith(page, 'Code follows.', display, 'shell_exec');
    await expandToolRow(page);

    await expect(page.getByText('Code').first()).toBeVisible({ timeout: 15000 });
    await expect(page.getByRole('button', { name: 'Copy code' })).toBeVisible();
    // T-26-16: the <script> body is inert text, never executed.
    const xss = await page.evaluate(
      () => (window as unknown as Record<string, unknown>).__xss_code,
    );
    expect(xss).toBeUndefined();
    // The code body is present as escaped text.
    await expect(page.getByText('const x = 1;')).toBeVisible();
  });
});
