import { expect, test, type Locator, type Page } from '@playwright/test';
import { gotoAuthenticated } from './auth';
import { drawerButton, openPage } from './support/openPage';
import { expectAxeClean, expectNoSidewaysScroll } from './support/settingsChecks';
import { openTools, toolsList, toolsRow } from './support/tools';

// governance.spec.ts — Strumenti (the `governance` surface) end to end: the list and one page per
// topic, the arrow and Back, the connectors' list and the page of one, the skills' and tasks' master
// lists, and the 44px floor. The
// /api/governance/* routes are mocked at the page-network layer so only the served SPA + auth come
// from `aura serve`. Runs on desktop chromium + mobile chrome (Pixel 5).

const CONV_ID = '99999999-9999-9999-9999-999999999999';
const TASK_ID = '11111111-1111-1111-1111-111111111111';

const MCP_SERVERS = {
  servers: [
    {
      name: 'github',
      trust: 'trusted',
      runtime: 'stdio',
      startupState: 'configured',
      authStatus: 'ok',
      envKeys: [{ key: 'GITHUB_TOKEN', redacted: true }],
      removable: true,
    },
    {
      name: 'filesystem',
      trust: 'trusted',
      runtime: 'stdio',
      startupState: 'configured',
      authStatus: 'ok',
      envKeys: [],
      removable: false,
    },
    // A catalogue connector with its words, and a server with a name that cannot be broken.
    {
      name: 'mail',
      trust: 'trusted_recipe',
      runtime: 'local',
      startupState: 'ready',
      authStatus: 'ok',
      envKeys: [],
      removable: false,
      title: { it: 'Posta, calendario e contatti', en: 'Mail, calendar and contacts' },
      about: { it: 'La posta.', en: 'Aura reads and writes your mail.' },
      icon: 'mail',
    },
    {
      name: 'wordcraft',
      trust: 'trusted_recipe',
      runtime: 'box',
      startupState: 'ready',
      authStatus: 'ok',
      envKeys: [],
      removable: false,
      title: { it: 'Documenti Word', en: 'Word documents' },
      about: { it: 'Aura scrive documenti.', en: 'Aura writes documents.' },
      icon: 'file-pen',
    },
    {
      name: 'averyveryverylongregisteredservernamewithnobreakatall_and_more_of_it_still',
      trust: 'blocked',
      runtime: 'stdio',
      startupState: 'disabled',
      authStatus: 'ok',
      envKeys: [],
      removable: true,
    },
  ],
};

/** Each connector's look: its state, and what the probe said when it was dialled. */
const LOOKS: Record<string, object> = {
  github: { state: 'ready', ok: true, tool_count: 4, detail: 'ok (4 tools)' },
  filesystem: {
    state: 'error',
    ok: false,
    tool_count: 0,
    detail: 'dial failed',
    err: 'connection refused',
  },
  mail: { state: 'asleep', ok: false, tool_count: 0, detail: '' },
  wordcraft: { state: 'asleep', ok: false, tool_count: 0, detail: '' },
};

const SKILLS_ACTIVE = {
  skills: [{ name: 'golang-testing', description: 'Go test patterns', type: 'instruction' }],
};

const CONNECTOR_TOOLS = {
  tools: [
    {
      tool: 'github__delete_repository_and_everything_in_it',
      name: 'delete_repository_and_everything_in_it',
      title: '',
      answer: 'asks',
    },
    { tool: 'github__list_issues', name: 'list_issues', title: 'List issues', answer: 'runs' },
    { tool: 'github__read_file', name: 'read_file', title: 'Read a file', answer: 'runs' },
    {
      tool: 'github__merge_pull_request',
      name: 'merge_pull_request',
      title: 'Merge a pull request',
      answer: 'forbidden',
    },
  ],
};

/** The three answers, each with a tool that has it. */
const ANSWERS = [
  ['Aura asks you first', 'Delete repository and everything in it'],
  ['Aura does it alone', 'Read a file'],
  ['Forbidden by you', 'Merge a pull request'],
] as const;

const SCHED_TASKS = {
  tasks: [
    {
      ID: TASK_ID,
      Kind: 'reminder',
      ScheduleKind: 'cron',
      CronExpr: '0 9 * * *',
      EveryMinutes: 0,
      RunAt: '0001-01-01T00:00:00Z',
      TZ: 'UTC',
      StepBudget: 10,
      Status: 'active',
      NextRunAt: '2026-06-21T09:00:00Z',
      NotifyRoute: 'telegram',
      IdentityID: 'local',
      OriginConversationID: '',
      CreatedAt: '2026-06-01T09:00:00Z',
      UpdatedAt: '2026-06-01T09:00:00Z',
    },
  ],
};

const SCHED_RUNS = {
  runs: [
    {
      ID: 'run-1',
      TaskID: TASK_ID,
      Status: 'completed',
      StepBudget: 10,
      StartedAt: '2026-06-19T09:00:00Z',
      LastHeartbeatAt: '2026-06-19T09:01:00Z',
      CompletedWithHash: 'h',
      Summary: 'first run',
      LastError: '',
      MissedSince: '0001-01-01T00:00:00Z',
      PausedStateToken: '',
      CompletedAt: '2026-06-19T09:02:00Z',
    },
  ],
};

function json(body: unknown) {
  return { status: 200, contentType: 'application/json', body: JSON.stringify(body) };
}

async function installGovernanceRoutes(page: Page) {
  await page.route('**/api/conversations*', (route) => {
    if (route.request().url().includes(`/api/conversations/${CONV_ID}`)) {
      return route.fulfill(
        json({
          id: CONV_ID,
          title: 'Gov thread',
          status: 'active',
          total_input_tokens: 0,
          total_output_tokens: 0,
          total_cached_tokens: 0,
          total_cost_usd: 0,
        }),
      );
    }
    return route.fulfill({ status: 200, contentType: 'application/json', body: '[]' });
  });
  await page.route('**/api/conversations/*/rot-events', (route) =>
    route.fulfill({ status: 200, contentType: 'application/json', body: '[]' }),
  );
  await page.route('**/api/approvals', (route) =>
    route.fulfill({ status: 200, contentType: 'application/json', body: '[]' }),
  );
  await page.route('**/threads/*/messages', (route) =>
    route.fulfill(json({ type: 'MESSAGES_SNAPSHOT', messages: [] })),
  );

  await page.route('**/api/governance/mcp', (route) => route.fulfill(json(MCP_SERVERS)));
  await page.route('**/api/governance/mcp/*/probe', (route) => {
    const name = route.request().url().split('/').at(-2) ?? '';
    const look = LOOKS[name] ?? { state: 'off', ok: false, tool_count: 0, detail: '' };
    return route.fulfill(json({ name, ...look }));
  });
  // No connector here has an account of its own to link.
  await page.route('**/api/governance/mcp/*/authorization', (route) =>
    route.fulfill(json({ supported: false, authorized: false })),
  );
  await page.route('**/api/governance/mcp/*/tools', (route) =>
    route.fulfill(json(CONNECTOR_TOOLS)),
  );
  await page.route('**/api/governance/skills?*', (route) => route.fulfill(json(SKILLS_ACTIVE)));
  await page.route('**/api/governance/skills/audit*', (route) => route.fulfill(json({ rows: [] })));
  await page.route('**/api/governance/scheduler', (route) => route.fulfill(json(SCHED_TASKS)));
  await page.route('**/api/governance/scheduler/*/runs*', (route) =>
    route.fulfill(json(SCHED_RUNS)),
  );
}

/** The list's rows, by their names, each with what its page says once it has read what it shows. */
const SETTLED: readonly [string, string][] = [
  ['Connectors', 'github'],
  ['Skills', 'golang-testing'],
  ['Packages', 'No plugins installed'],
  ['Scheduled tasks', 'Every day at 09:00'],
  ['Activity log', 'No recorded activity for this identity yet.'],
];
const PAGES = SETTLED.map(([name]) => name);

const arrow = (page: Page) => page.getByRole('button', { name: 'Back', exact: true });
const region = (page: Page, name: string) => page.getByRole('region', { name, exact: true });

async function installPageRoutes(page: Page) {
  await installGovernanceRoutes(page);
  await page.route('**/api/governance/plugins', (route) => route.fulfill(json({ plugins: [] })));
  await page.route('**/api/admin/identities', (route) =>
    route.fulfill(json({ identities: [{ id: TASK_ID, name: 'Ada' }] })),
  );
  await page.route('**/api/admin/audit?*', (route) => route.fulfill(json({ events: [] })));
}

async function openGovernance(page: Page, name?: string) {
  await installPageRoutes(page);
  await gotoAuthenticated(page, `/c/${CONV_ID}`);
  await openTools(page, name);
}

async function dragHandleBy(page: Page, handle: Locator, deltaX: number) {
  const box = await handle.boundingBox();
  if (box === null) throw new Error('resize handle has no bounding box');
  const y = box.y + box.height / 2;
  await page.mouse.move(box.x + box.width / 2, y);
  await page.mouse.down();
  await page.mouse.move(box.x + box.width / 2 + deltaX, y, { steps: 10 });
  await page.mouse.up();
}

const connector = (page: Page, name: string | RegExp) =>
  region(page, 'Connectors').getByRole('button', { name });

const answerRow = (page: Page, name: string) => page.locator('summary', { hasText: name });
const technicalDetails = (page: Page) => page.locator('summary', { hasText: 'Technical details' });

test.describe('Phase 28 — Governance boards (desktop + mobile)', () => {
  test('opens Strumenti on the connectors’ list, each with its state in words', async ({
    page,
  }, testInfo) => {
    await openGovernance(page);

    await expect(connector(page, 'github')).toHaveAccessibleDescription('Ready', {
      timeout: 15000,
    });
    await expect(connector(page, 'filesystem')).toHaveAccessibleDescription('Not responding');
    await expect(connector(page, 'Mail, calendar and contacts')).toHaveAccessibleDescription(
      'Starts when needed',
    );
    await expect(page.getByRole('region', { name: 'To add' }).getByRole('button')).toHaveCount(1);
    expect((await connector(page, 'github').boundingBox())?.height).toBeGreaterThanOrEqual(56);

    await testInfo.attach('governance-mcp.png', {
      body: await page.screenshot({ fullPage: true }),
      contentType: 'image/png',
    });
  });

  test('on a phone a sleeping connector’s row is as tall as a ready one’s', async ({ page }) => {
    await page.setViewportSize({ width: 360, height: 726 });
    await openGovernance(page);
    const ready = connector(page, 'github');
    const asleep = connector(page, 'Word documents');
    await expect(ready).toHaveAccessibleDescription('Ready', { timeout: 15000 });
    await expect(asleep).toHaveAccessibleDescription('Starts when needed');
    // Without the line a card draws between its rows, which the last one has none of.
    const height = (row: Locator) => row.evaluate((element) => element.clientHeight);
    expect(await height(asleep)).toBe(await height(ready));
  });

  test('a connector’s row opens its page, named after it, and Back returns', async ({ page }) => {
    await openGovernance(page);
    await connector(page, 'Mail, calendar and contacts').click();
    await expect(region(page, 'Mail, calendar and contacts')).toBeVisible();
    await page.goBack();
    await connector(page, 'filesystem').click();
    await expect(region(page, 'filesystem')).toBeVisible();
    await technicalDetails(page).click();
    await expect(page.getByText('No keys.')).toBeVisible();
    await page.goBack();
    await expect(connector(page, 'filesystem')).toBeFocused();
  });

  test('Back finds the list of connectors where it was left', async ({ page }) => {
    await page.setViewportSize({ width: 360, height: 420 });
    await openGovernance(page);
    const list = region(page, 'Connectors');
    await expect(connector(page, 'github')).toHaveAccessibleDescription('Ready', {
      timeout: 15000,
    });
    // Far enough down that the first rows are out of sight, not at the very end.
    const top = await list.evaluate((element) => {
      element.scrollTop = element.scrollHeight - element.clientHeight - 40;
      return element.scrollTop;
    });
    expect(top).toBeGreaterThan(0);
    await connector(page, /^averyvery/).click();
    await expect(page.getByRole('switch', { name: 'Aura can use it' })).toBeVisible();
    await page.goBack();
    await expect(connector(page, /^averyvery/)).toBeFocused();
    await expect.poll(() => list.evaluate((element) => element.scrollTop)).toBe(top);
  });

  test('the page that adds a connector starts on a program and offers no recipe', async ({
    page,
  }) => {
    await openGovernance(page);
    await page.getByRole('button', { name: 'Add', exact: true }).click();

    await expect(page.getByRole('radio', { name: 'Recipe', exact: true })).toHaveCount(0);
    await expect(page.getByRole('radio', { name: 'A program', exact: true })).toBeChecked();
    await expect(page.getByRole('radio', { name: 'A web address' })).not.toBeChecked();
    await expect(page.getByLabel('Command')).toBeVisible();
  });

  test('a connector that cannot be removed can be switched off, and offers no Remove', async ({
    page,
  }) => {
    await openGovernance(page);
    await connector(page, 'filesystem').click();

    await expect(page.getByRole('switch', { name: 'Aura can use it' })).toBeChecked();
    await technicalDetails(page).click();
    await expect(page.getByRole('button', { name: 'Edit environment' })).toBeVisible();
    await expect(page.getByRole('button', { name: 'Remove', exact: true })).toHaveCount(0);
  });

  test('selecting a scheduled task shows its paginated run history', async ({ page }) => {
    await openGovernance(page, 'Scheduled tasks');

    await expect(page.getByText('Reminder')).toBeVisible({ timeout: 15000 });
    await expect(page.getByText('Every day at 09:00')).toBeVisible();

    await page
      .getByRole('button', { name: /Reminder/ })
      .first()
      .click();
    await expect(page.getByText('Run history')).toBeVisible();
    await expect(page.getByText('first run')).toBeVisible();
    await expect(page.getByText('Showing 1 of 1')).toBeVisible();
  });

  test('the list’s rows meet the touch floor', async ({ page }) => {
    await installPageRoutes(page);
    await gotoAuthenticated(page, `/c/${CONV_ID}`);
    await openPage(page, 'Tools');
    await expect(toolsList(page)).toBeVisible({ timeout: 15000 });

    for (const name of PAGES) {
      const box = await toolsRow(page, name).boundingBox();
      expect(box?.height, `row ${name} ≥ 44px tall`).toBeGreaterThanOrEqual(44);
    }
  });

  test('the board list resizes beside the list of pages', async ({ page }, testInfo) => {
    test.skip(testInfo.project.name !== 'chrome', 'the column is lg-only');
    await openGovernance(page, 'Skills');
    await expect(page.getByText('golang-testing').first()).toBeVisible({ timeout: 15000 });

    const pages = toolsList(page);
    const listHandle = page.getByRole('separator', { name: 'Resize the list column' });
    const pagesBefore = (await pages.boundingBox())?.width;
    const listBefore = Number(await listHandle.getAttribute('aria-valuenow'));

    // Dragging moves the board's list by the drag delta and nothing else. The regression this
    // pins: a width measured from the VIEWPORT instead of from the grid's own left edge, which
    // made the column jump by the width of what stands left of it on the first pointer move.
    await dragHandleBy(page, listHandle, 60);
    const listAfter = Number(await listHandle.getAttribute('aria-valuenow'));
    expect(listAfter).toBeGreaterThan(listBefore + 40);
    expect(listAfter).toBeLessThan(listBefore + 80);
    expect((await pages.boundingBox())?.width).toBe(pagesBefore);
  });

  test('skills lifecycle is a state-filter group with no run/activate row control', async ({
    page,
  }) => {
    await openGovernance(page, 'Skills');

    // Amendment #97 merged the four lifecycle tabs into ONE list filtered by state: the
    // stages are a role=group of filter chips ('Pending' went away with the approval
    // stage), not a nested tablist. Each chip carries its row count, hence the ^ anchors.
    const filters = page.getByRole('group', { name: 'Filter by state' });
    await expect(filters.getByRole('button', { name: /^All/ })).toBeVisible({ timeout: 15000 });
    await expect(filters.getByRole('button', { name: /^Active/ })).toBeVisible();
    await expect(filters.getByRole('button', { name: /^Archived/ })).toBeVisible();

    // The audit ledger is a toggle in the same toolbar.
    const toolbar = filters.locator('..');
    await expect(toolbar.getByRole('button', { name: 'Audit' })).toBeVisible();

    // No run/activate control exists on rows; the one allowed write CTA is "Install skill".
    await expect(page.getByRole('button', { name: /^(run|activate)\b/i })).toHaveCount(0);
    await expect(page.getByRole('button', { name: 'Install skill' })).toBeVisible();
  });
});

test.describe('a connector’s page on a narrow screen', () => {
  test.use({ viewport: { width: 414, height: 896 } });

  test('its rows and controls meet the touch floor, and Back returns', async ({ page }) => {
    await openGovernance(page);
    await connector(page, 'github').click();
    for (const [answer, tool] of ANSWERS) {
      await expect(page.getByText(tool)).toBeHidden();
      expect((await answerRow(page, answer).boundingBox())?.height).toBeGreaterThanOrEqual(56);
      await answerRow(page, answer).click();
      await expect(page.getByText(tool)).toBeVisible();
    }
    await technicalDetails(page).click();
    await expect(page.getByText('GITHUB_TOKEN')).toBeVisible();
    for (const control of [
      ...(await page.getByRole('combobox', { name: /what Aura does$/ }).all()),
      technicalDetails(page),
      page.getByRole('button', { name: 'Edit environment' }),
      page.getByRole('button', { name: 'Remove', exact: true }),
    ]) {
      expect((await control.boundingBox())?.height).toBeGreaterThanOrEqual(44);
    }

    await page.goBack();
    await expect(connector(page, 'github')).toBeVisible();
    await expect(page.getByText('GITHUB_TOKEN')).toBeHidden();
  });

  // "Chiede prima" is the longest of the three words, in either language.
  test('the choices on its tools are whole in Italian too', async ({ page }) => {
    await page.setViewportSize({ width: 320, height: 726 });
    await openGovernance(page);
    await connector(page, 'github').click();
    await page.evaluate(() => {
      localStorage.setItem('aura.language', 'it');
    });
    await page.reload();
    const words = { 'Aura ti chiede prima': 'Chiede prima', 'Aura lo fa da sola': 'Fa da sola' };
    for (const [answer, word] of Object.entries(words)) {
      await answerRow(page, answer).click();
      const shown = page.getByRole('combobox').getByText(word).first();
      await expect(shown).toBeVisible();
      expect(
        await shown.locator('..').evaluate((box) => box.scrollWidth <= box.clientWidth),
        `"${word}" is cut short`,
      ).toBe(true);
    }
  });
});

test.describe('Strumenti on a phone', () => {
  test.beforeEach(async ({ page }, testInfo) => {
    test.skip(testInfo.project.name !== 'mobile-chrome', 'the phone’s layout');
    await installPageRoutes(page);
  });

  test('reaches each of the five pages in two taps from More', async ({ page }) => {
    await gotoAuthenticated(page, '/');
    for (const name of PAGES) {
      await drawerButton(page).first().tap();
      await page.getByRole('dialog', { name: 'Aura' }).getByRole('button', { name: 'More' }).tap();
      const more = page.getByRole('dialog', { name: 'More' });
      await more.getByRole('button', { name: 'Tools', exact: true }).tap();
      await toolsRow(page, name).tap();
      await expect(region(page, name)).toBeVisible();
      await expect(toolsList(page)).toHaveCount(0);
      // Back to the list, where the next page's drawer starts from.
      await arrow(page).tap();
      await expect(toolsList(page)).toBeVisible();
    }
  });

  test('the arrow and Back return to the row, then Back leaves Strumenti', async ({ page }) => {
    await gotoAuthenticated(page, '/');
    const shell = page.locator('.aura-shell');
    await expect(shell).toHaveAttribute('data-surface', 'chat', { timeout: 15_000 });
    await openPage(page, 'Tools');
    await toolsRow(page, 'Skills').tap();
    await expect(page.getByRole('heading', { level: 1, name: 'Skills' })).toHaveCount(1);
    await expect(region(page, 'Skills')).toBeFocused();

    // The arrow goes back in the history: it adds nothing, and the next Back leaves Strumenti.
    const before = await page.evaluate(() => window.history.length);
    await arrow(page).tap();
    await expect(toolsRow(page, 'Skills')).toBeFocused();
    await expect(arrow(page)).toHaveCount(0);
    expect(await page.evaluate(() => window.history.length)).toBe(before);
    await toolsRow(page, 'Skills').tap();
    await page.goBack();
    await expect(toolsRow(page, 'Skills')).toBeFocused();
    await page.goBack();
    await expect(shell).toHaveAttribute('data-surface', 'chat');
  });
});

// The phone's two widths and a desktop's, in one browser.
for (const width of [320, 360, 1280]) {
  test(`every page of Strumenti is whole, in both themes, at ${String(width)} px`, async ({
    page,
  }, testInfo) => {
    test.skip(testInfo.project.name !== 'chrome', 'it sets its own width');
    test.setTimeout(120_000);
    await page.setViewportSize({ width, height: width < 768 ? 726 : 800 });
    await installPageRoutes(page);
    await gotoAuthenticated(page, '/');
    for (const theme of ['light', 'dark']) {
      await page.evaluate((chosen) => {
        localStorage.setItem('aura.theme', chosen);
      }, theme);
      await page.reload();
      await expect(page.locator('html')).toHaveAttribute('data-theme', theme);
      await openPage(page, 'Tools');
      for (const [name, settled] of SETTLED) {
        const where = `${name}, ${theme}`;
        await toolsRow(page, name).click();
        await expect(region(page, name).getByText(settled).first(), where).toBeVisible({
          timeout: 15_000,
        });
        await expect(page.getByRole('heading', { level: 1, name })).toHaveCount(1);
        await expectNoSidewaysScroll(page, where);
        await expectAxeClean(page, where);
        if (width < 768) await arrow(page).click();
      }

      // A connector's page with everything open, the one with a name that cannot break too.
      for (const name of ['github', /^averyvery/]) {
        await toolsRow(page, 'Connectors').click();
        await connector(page, name).click();
        for (const [answer, tool] of ANSWERS) {
          await answerRow(page, answer).click();
          await expect(page.getByText(tool)).toBeVisible();
        }
        await technicalDetails(page).click();
        await page.getByRole('button', { name: 'Edit environment' }).click();
        await expect(page.getByRole('button', { name: 'Save changes' })).toBeVisible();
        const where = `the page of ${String(name)}, ${theme}`;
        await expectNoSidewaysScroll(page, where);
        await expectAxeClean(page, where);
        await page.goBack();
        if (width < 768) await arrow(page).click();
      }
      await toolsRow(page, 'Connectors').click();
      await page.getByRole('button', { name: 'Add', exact: true }).click();
      await technicalDetails(page).click();
      await expect(page.getByText('Equivalent command')).toBeVisible();
      await expectNoSidewaysScroll(page, `Add, ${theme}`);
      await expectAxeClean(page, `Add, ${theme}`);
      await page.goBack();
      if (width < 768) await arrow(page).click();
    }
  });
}
