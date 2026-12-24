import { createRequire } from 'node:module';
import { expect, test, type Locator, type Page } from '@playwright/test';
import { gotoAuthenticated } from './auth';
import { drawerButton, openPage } from './support/openPage';

// The settings over the real shell, router and history: one list, one page per topic. The person's
// own settings are fixtures, so nothing here is written to the stack.

// Blocked, a service worker's registration resolves to nothing and Notifications cannot read the
// device; over CI's self-signed TLS its script is fetched only with the certificate flag
// (pwa-stream-lifetime.spec.ts).
test.use({
  serviceWorkers: 'allow',
  launchOptions: { args: ['--ignore-certificate-errors'] },
});

const PHONE = { width: 360, height: 726 };
const AXE_PATH = createRequire(import.meta.url).resolve('axe-core/axe.min.js');
// A name with no space to break at.
const TOOL = 'calendar__create_an_event_with_attendees_and_send_every_invitation';

async function installSettings(page: Page) {
  const answers: [string, unknown][] = [
    ['push/key', { publicKey: 'BKey' }],
    ['mail-alert', { enabled: true, sentence: 'clienti', memory: false, documents: true }],
    ['quiet-hours', { start: '22:00', end: '07:00' }],
    ['profile', { name: 'Ada', interests: ['vela'] }],
    [
      'approvals/grants',
      [{ tool: TOOL, action: '', subject: TOOL, granted_at: '2026-10-09T18:00:00Z' }],
    ],
    [
      'approvals/policies',
      [{ tool: TOOL, action: '', subject: TOOL, policy: 'ask', set_at: '2026-10-09T18:00:00Z' }],
    ],
    ['approvals/policies/tools', [{ name: TOOL, summary: 'Create an event.' }]],
    [
      'shares',
      [
        {
          id: 'share-1',
          tier: 'internal',
          created_at: '2026-10-01T00:00:00Z',
          updated_at: '2026-10-01T00:00:00Z',
        },
      ],
    ],
    ['mail/provider-apps', { providers: [] }],
    ['settings/chatgpt/status', { connected: false, status: 'disconnected' }],
  ];
  for (const [path, json] of answers) {
    await page.route(`**/api/${path}`, (route) => route.fulfill({ json }));
  }
  // Allowed but not subscribed: the switch is there, and off.
  await page.context().grantPermissions(['notifications']);
}

const list = (page: Page) => page.getByRole('navigation', { name: 'Settings', exact: true });
const row = (page: Page, name: string) => list(page).getByRole('button', { name, exact: true });
/** The page's only h1: in the page on a desktop, in the shell's bar on a phone. */
const title = (page: Page, name: string) => page.getByRole('heading', { level: 1, name });
const arrow = (page: Page) => page.getByRole('button', { name: 'Back', exact: true });
const deviceSwitch = (page: Page) =>
  page.getByRole('switch', { name: 'Notifications on this device' });
const historyLength = (page: Page) => page.evaluate(() => window.history.length);

async function expectNoSidewaysScroll(page: Page, where: string) {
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
async function expectWholeWords(within: Locator) {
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

async function expectAxeClean(page: Page, where: string) {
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

/** Every page of "Per te", with something on it that says it has read what it shows. */
const PERSONAL: readonly [string, string, (page: Page) => Locator][] = [
  ['notifications', 'Notifications', deviceSwitch],
  ['appearance', 'Appearance and language', (page) => page.getByRole('radio', { name: 'Dark' })],
  ['profile', 'Your profile', (page) => page.getByLabel('Name', { exact: true })],
  ['mail', 'Mail and calendar', (page) => page.getByText('Manage accounts in Mail')],
  ['permissions', "Aura's permissions", (page) => page.getByText(TOOL).first()],
  ['sharing', 'Shared links', (page) => page.getByRole('button', { name: 'Revoke all' })],
  ['security', 'Security', (page) => page.getByLabel('Current password', { exact: true })],
  [
    'mail-alerts',
    'Which mail matters',
    (page) => page.getByRole('textbox', { name: 'Alert me for…' }),
  ],
  ['reminders', 'Reminders and results', (page) => page.getByRole('radio', { name: 'Telegram' })],
];

test.describe('on a phone', () => {
  test.beforeEach(async ({ page }, testInfo) => {
    test.skip(testInfo.project.name !== 'mobile-chrome', 'the phone’s layout');
    await page.setViewportSize(PHONE);
    await installSettings(page);
  });

  test('reaches the notifications’ switch in four taps, without a scroll', async ({ page }) => {
    await gotoAuthenticated(page, '/');
    let taps = 0;
    const tap = async (target: Locator) => {
      await target.tap();
      taps += 1;
    };

    await tap(drawerButton(page).first());
    const drawer = page.getByRole('dialog', { name: 'Aura' });
    await expect(drawer).toBeVisible();
    await tap(drawer.getByRole('button', { name: 'More', exact: true }));
    const more = page.getByRole('dialog', { name: 'More' });
    await tap(more.getByRole('button', { name: 'Settings', exact: true }));
    await tap(row(page, 'Notifications'));

    await expect(deviceSwitch(page)).toBeInViewport({ ratio: 1 });
    expect(taps).toBeLessThanOrEqual(4);
  });

  test('the arrow and Back return to the row, then Back to the chat', async ({ page }) => {
    await gotoAuthenticated(page, '/');
    const shell = page.locator('.aura-shell');
    await expect(shell).toHaveAttribute('data-surface', 'chat', { timeout: 15_000 });
    await openPage(page, 'Settings');
    await row(page, 'Shared links').tap();
    await expect(title(page, 'Shared links')).toHaveCount(1);
    await expect(page.getByRole('region', { name: 'Shared links', exact: true })).toBeFocused();
    await expect(list(page)).toHaveCount(0);

    // The arrow goes back in the history: it adds nothing, and the next Back leaves the settings.
    const before = await historyLength(page);
    await arrow(page).tap();
    await expect(row(page, 'Shared links')).toBeFocused();
    await expect(arrow(page)).toHaveCount(0);
    expect(await historyLength(page)).toBe(before);
    await row(page, 'Shared links').tap();
    await expect(title(page, 'Shared links')).toBeVisible();
    await page.goBack();
    await expect(row(page, 'Shared links')).toBeFocused();
    await page.goBack();
    await expect(shell).toHaveAttribute('data-surface', 'chat');
  });

  test('a link opens its page over the list, and a reload keeps the place', async ({ page }) => {
    await gotoAuthenticated(page, '/?settings=reminders');
    await expect(title(page, 'Reminders and results')).toBeVisible({ timeout: 15_000 });
    await expect(page).toHaveURL(/\/$/);
    await page.reload();
    await expect(title(page, 'Reminders and results')).toBeVisible({ timeout: 15_000 });
    await arrow(page).tap();
    await expect(title(page, 'Notifications')).toBeVisible();
    await arrow(page).tap();
    await expect(list(page)).toBeVisible();
  });

  test('asks before Back loses the profile, also on two Backs in a row', async ({ page }) => {
    await page.setViewportSize({ width: 320, height: 640 });
    await gotoAuthenticated(page, '/');
    await openPage(page, 'Settings');
    await row(page, 'Your profile').tap();
    await page.getByText('More about you', { exact: true }).tap();
    const interests = page.getByLabel('Interests');
    await interests.fill('vela, ');
    await interests.fill('vela, orto');
    await expectNoSidewaysScroll(page, 'Your profile');
    await expect(interests).toHaveCSS('font-size', '16px');
    const question = page.getByRole('dialog', { name: 'You have unsaved changes' });
    const stay = async () => {
      await expect(question).toBeVisible();
      await question.getByRole('button', { name: 'Stay' }).tap();
      await expect(question).toHaveCount(0);
      await expect(title(page, 'Your profile')).toBeVisible();
      await expect(interests).toHaveValue('vela, orto');
    };

    await page.goBack();
    await stay();
    // Two presses one behind the other, the second before the question has come. In the same
    // task (0 ms, which no hand can do) the router loses its place: measured 2026-12-24.
    await page.evaluate(() => {
      window.history.back();
      window.setTimeout(() => {
        window.history.back();
      }, 50);
    });
    await stay();
    await arrow(page).tap();
    await stay();

    await page.goBack();
    await question.getByRole('button', { name: 'Leave without saving' }).tap();
    await expect(row(page, 'Your profile')).toBeVisible();
    await expect(question).toHaveCount(0);
  });

  test('nothing is cut at 320 px', async ({ page }) => {
    await page.setViewportSize({ width: 320, height: 640 });
    await gotoAuthenticated(page, '/');
    await openPage(page, 'Settings');
    await expect(row(page, 'Notifications')).toBeVisible({ timeout: 15_000 });
    await expectNoSidewaysScroll(page, 'the list');

    await row(page, 'Notifications').tap();
    await expect(deviceSwitch(page)).toBeVisible();
    await expect(page.getByLabel('From')).toBeVisible();
    await expectNoSidewaysScroll(page, 'Notifications');

    for (const [name, control] of [
      ['Which mail matters', page.getByRole('textbox', { name: 'Alert me for…' })],
      ['Reminders and results', page.getByRole('radio', { name: 'Telegram' })],
    ] as const) {
      await page.getByRole('button', { name }).tap();
      await expect(control).toBeAttached();
      await expectNoSidewaysScroll(page, name);
      await page.goBack();
      await expect(deviceSwitch(page)).toBeVisible();
    }
  });
});

// The phone's two widths and a desktop's, in one browser.
for (const width of [320, 360, 1280]) {
  test(`every page of Per te is whole, in both themes, at ${String(width)} px`, async ({
    page,
  }, testInfo) => {
    test.skip(testInfo.project.name !== 'chrome', 'it sets its own width');
    test.setTimeout(120_000);
    await page.setViewportSize({ width, height: width < 768 ? 726 : 800 });
    await installSettings(page);
    await gotoAuthenticated(page, '/');
    for (const theme of ['light', 'dark']) {
      await page.evaluate((chosen) => {
        localStorage.setItem('aura.theme', chosen);
      }, theme);
      for (const [id, name, settled] of PERSONAL) {
        const where = `${name}, ${theme}`;
        await page.goto(`/?settings=${id}`);
        await expect(settled(page), where).toBeVisible({ timeout: 15_000 });
        await expect(title(page, name)).toHaveCount(1);
        await expectNoSidewaysScroll(page, where);
        await expectWholeWords(page.locator('.shell-main'));
        await expectAxeClean(page, where);
      }
    }
  });

  test(`Appearance and language applies at once and nothing is cut at ${String(width)} px`, async ({
    page,
  }, testInfo) => {
    test.skip(testInfo.project.name !== 'chrome', 'it sets its own width');
    await page.setViewportSize({ width, height: width < 768 ? 726 : 800 });
    await page.emulateMedia({ colorScheme: 'light' });
    await installSettings(page);
    await gotoAuthenticated(page, '/?settings=appearance');
    const html = page.locator('html');
    const device = page.getByRole('radio', { name: 'Same as the device' });
    // Nothing stored: dark, on a light device too.
    await expect(device).toBeVisible({ timeout: 15_000 });
    await expect(html).toHaveAttribute('data-theme', 'dark');
    await expectNoSidewaysScroll(page, 'Appearance and language');

    await page.getByText('Same as the device', { exact: true }).click();
    await expect(html).toHaveAttribute('data-theme', 'light');
    await page.emulateMedia({ colorScheme: 'dark' });
    await expect(html).toHaveAttribute('data-theme', 'dark');
    await page.reload();
    await expect(device).toBeChecked({ timeout: 15_000 });
    await expect(html).toHaveAttribute('data-theme', 'dark');

    await page.getByText('Italiano', { exact: true }).click();
    await expect(html).toHaveAttribute('lang', 'it');
    await expect(page.getByRole('switch', { name: 'Aura si muove' })).toBeVisible();
    await expectNoSidewaysScroll(page, 'Aspetto e lingua');
    // The list beside its longest state: a phone goes back to it, a desktop has it there.
    if (width < 768) await page.getByRole('button', { name: 'Indietro', exact: true }).click();
    const listed = page.getByRole('navigation', { name: 'Impostazioni', exact: true });
    await expect(listed.getByText('Automatico', { exact: true })).toBeVisible();
    await expectWholeWords(listed);
    await expectNoSidewaysScroll(page, 'the list');
    if (width < 768) await listed.getByRole('button', { name: 'Aspetto e lingua' }).click();
    await page.getByText('English', { exact: true }).click();
    await expect(html).toHaveAttribute('lang', 'en');
    if (width < 768) await page.getByRole('button', { name: 'Back', exact: true }).click();
    await expectWholeWords(list(page));
  });
}

// Italian has the longest words, of the rows' values and of the choices in the form of the rules.
test('every page of Per te is whole in Italian', async ({ page }, testInfo) => {
  test.skip(testInfo.project.name !== 'chrome', 'it sets its own width');
  test.setTimeout(90_000);
  await installSettings(page);
  await gotoAuthenticated(page, '/');
  await page.evaluate(() => {
    localStorage.setItem('aura.language', 'it');
  });
  for (const width of [320, 1280]) {
    await page.setViewportSize({ width, height: 800 });
    for (const [id] of PERSONAL) {
      const where = `${id} in Italian at ${String(width)} px`;
      await page.goto(`/?settings=${id}`);
      await expect(page.locator('section[tabindex="-1"]'), where).toBeVisible({ timeout: 15_000 });
      await page.waitForLoadState('networkidle');
      await expectNoSidewaysScroll(page, where);
      await expectWholeWords(page.locator('.shell-main'));
    }
  }
});

test('a desktop keeps the list beside the page, one entry per topic', async ({
  page,
}, testInfo) => {
  test.skip(testInfo.project.name !== 'chrome', 'the desktop’s layout');
  await page.setViewportSize({ width: 1280, height: 800 });
  await installSettings(page);
  await gotoAuthenticated(page, '/');
  await openPage(page, 'Settings');
  await expect(title(page, 'Notifications')).toBeVisible({ timeout: 15_000 });
  await expect(row(page, 'Notifications')).toHaveAttribute('aria-current', 'page');

  const before = await historyLength(page);
  await row(page, 'Your profile').click();
  await expect(row(page, 'Your profile')).toHaveAttribute('aria-current', 'page');
  await row(page, "Aura's permissions").click();
  await expect(title(page, "Aura's permissions")).toBeVisible();
  // Chosen again in the header, the settings stay where they are.
  await openPage(page, 'Settings');
  await expect(title(page, "Aura's permissions")).toBeVisible();
  expect(await historyLength(page)).toBe(before + 2);

  const [column, shown] = [
    await list(page).boundingBox(),
    await title(page, "Aura's permissions").boundingBox(),
  ];
  expect((column?.x ?? 0) + (column?.width ?? 0)).toBeLessThanOrEqual(shown?.x ?? 0);
  await page.goBack();
  await expect(row(page, 'Your profile')).toHaveAttribute('aria-current', 'page');
  await page.goBack();
  await expect(title(page, 'Notifications')).toBeVisible();
});

// Spending and limits is the administration's: its reads are fixtures, and a write is answered
// without reaching the stack.
async function installSpending(page: Page) {
  const row = (key: string, value: string, secret = false) => ({
    key,
    label: key,
    kind: 'int',
    secret,
    value,
    has_value: true,
    overridden: true,
    applied: 'live',
  });
  const written: (string | null)[] = [];
  const answers: [string, unknown][] = [
    [
      'settings',
      {
        restart_required: false,
        settings: [
          row('AURA_OPENROUTER_SERVICES_CAP_USD', '10'),
          row('AURA_OPENROUTER_MANAGEMENT_KEY', '', true),
          row('AURA_LOOP_MAX_STEPS', '25'),
          row('AURA_LOOP_MAX_WALLCLOCK_SEC', '300'),
        ],
      },
    ],
    ['settings/llm-routes', { routes: [] }],
    ['admin/identities', { identities: [] }],
    [
      'admin/spend/overview',
      {
        kpis: [
          'total_usage',
          'request_count',
          'tokens_total',
          'cache_hit_rate',
          'blended_cost_per_million_tokens',
        ].map((metric) => ({ metric, value: 1234.5, delta_percent: 12, series: [1, 3, 2, 5] })),
        top_identities: [
          {
            identity_id: 'a',
            name: 'amministratore.della.rete@una-azienda-dal-nome-lungo.example',
            masked_label: 'sk-or-v1-caa0c1d2e3f4...61c',
            lifetime_spend: 12345.67,
          },
        ],
        over_allocation: { triggered: true, sum_caps: 25, available: 20, uncapped_keys: 1 },
      },
    ],
  ];
  for (const [path, json] of answers) {
    await page.route(`**/api/${path}`, (route) => route.fulfill({ json }));
  }
  await page.route('**/api/settings/llm-profile', async (route) => {
    written.push(route.request().postData());
    await route.fulfill({ json: { updated: 1, restart_required: false } });
  });
  return written;
}

const SPENDING_WORDS = [
  ['en', 'Spending and limits', 'Steps at most', 'Change', 'Technical details'],
  ['it', 'Spesa e limiti', 'Passaggi al massimo', 'Cambia', 'Dettagli tecnici'],
] as const;

for (const width of [320, 360, 1280]) {
  test(`Spending and limits is whole in both languages and themes at ${String(width)} px`, async ({
    page,
  }, testInfo) => {
    test.skip(testInfo.project.name !== 'chrome', 'it sets its own width');
    test.setTimeout(90_000);
    await page.setViewportSize({ width, height: width < 768 ? 726 : 800 });
    await installSpending(page);
    await gotoAuthenticated(page, '/');
    for (const [language, name, steps, change, technical] of SPENDING_WORDS) {
      for (const theme of ['light', 'dark']) {
        const where = `${name}, ${theme}`;
        await page.evaluate(
          ([chosenLanguage, chosenTheme]) => {
            localStorage.setItem('aura.language', chosenLanguage ?? '');
            localStorage.setItem('aura.theme', chosenTheme ?? '');
          },
          [language, theme],
        );
        await page.goto('/?settings=budget');
        await expect(page.getByLabel(steps, { exact: true }), where).toBeVisible({
          timeout: 15_000,
        });
        await expect(title(page, name)).toHaveCount(1);
        await page.getByRole('button', { name: new RegExp(`^${change}:`) }).click();
        await page.getByText(technical, { exact: true }).click();
        await expectNoSidewaysScroll(page, where);
        await expectWholeWords(page.locator('.shell-main'));
        await expectAxeClean(page, where);
      }
    }
  });
}

test('on a phone the steps are changed and saved with targets a thumb high', async ({
  page,
}, testInfo) => {
  test.skip(testInfo.project.name !== 'mobile-chrome', 'the phone’s layout');
  await page.setViewportSize(PHONE);
  const written = await installSpending(page);
  await gotoAuthenticated(page, '/?settings=budget');
  const steps = page.getByLabel('Steps at most', { exact: true });
  await expect(steps).toBeVisible({ timeout: 15_000 });
  await expect(steps).toHaveCSS('font-size', '16px');
  const save = page.getByRole('button', { name: 'Save', exact: true });
  for (const target of [steps, page.getByRole('button', { name: /^Change:/ }), save]) {
    expect((await target.boundingBox())?.height).toBeGreaterThanOrEqual(44);
  }
  await steps.fill('26');
  await save.tap();
  await expect(page.getByRole('status').filter({ hasText: 'Saved.' })).toBeVisible();
  expect(written).toEqual([JSON.stringify({ settings: { AURA_LOOP_MAX_STEPS: '26' } })]);
});

// Models is the administration's too: its reads are fixtures.
async function installModels(page: Page) {
  const row = (key: string, value: string, secret = false) => ({
    key,
    label: key,
    kind: 'string',
    secret,
    value,
    has_value: true,
    overridden: true,
    applied: 'live',
  });
  const long = 'un-fornitore-dal-nome-lungo/un-modello-dal-nome-altrettanto-lungo-e-senza-spazi';
  const answers: [string, unknown][] = [
    [
      'settings',
      {
        restart_required: true,
        restart_keys: ['AURA_TTS_MODEL'],
        restart_supported: true,
        settings: [
          row('AURA_LLM_PROVIDER', 'anthropic'),
          row('AURA_LLM_BASE_URL', 'https://api.anthropic.com'),
          row('AURA_LLM_MODEL', long),
          row('ANTHROPIC_API_KEY', '', true),
          row('AURA_IMAGE_MODEL', long),
          row('AURA_VIDEO_MODEL', long),
          row('AURA_STT_CLOUD_MODEL', ''),
          row('AURA_TTS_MODEL', long),
          row('AURA_TTS_CLOUD_VOICE', 'alba'),
        ],
      },
    ],
    ['settings/llm-routes', { routes: [] }],
    ['settings/llm-models?*', { models: [{ id: long, has_price: false }] }],
    ['settings/image-models', { models: [] }],
    ['settings/video-models', { models: [] }],
    ['settings/transcription-models', { models: [] }],
    ['settings/speech-models', { models: [] }],
  ];
  for (const [path, json] of answers) {
    await page.route(`**/api/${path}`, (route) => route.fulfill({ json }));
  }
}

const MODELS_WORDS = [
  ['en', 'Models', 'Model', 'Listening', 'Change', 'Refresh', 'Technical details'],
  ['it', 'Modelli', 'Modello', 'Ascolto', 'Cambia', 'Aggiorna', 'Dettagli tecnici'],
] as const;

for (const width of [320, 360, 1280]) {
  test(`Models is whole in both languages and themes at ${String(width)} px`, async ({
    page,
  }, testInfo) => {
    test.skip(testInfo.project.name !== 'chrome', 'it sets its own width');
    test.setTimeout(90_000);
    await page.setViewportSize({ width, height: width < 768 ? 726 : 800 });
    await installModels(page);
    await gotoAuthenticated(page, '/');
    for (const [language, name, model, listening, change, refresh, technical] of MODELS_WORDS) {
      for (const theme of ['light', 'dark']) {
        const where = `${name}, ${theme}`;
        await page.evaluate(
          ([chosenLanguage, chosenTheme]) => {
            localStorage.setItem('aura.language', chosenLanguage ?? '');
            localStorage.setItem('aura.theme', chosenTheme ?? '');
          },
          [language, theme],
        );
        await page.goto('/?settings=model');
        const picker = page.getByRole('combobox', { name: model, exact: true });
        await expect(picker, where).toBeVisible({ timeout: 15_000 });
        await expect(title(page, name)).toHaveCount(1);
        const targets = [
          picker,
          page.getByRole('combobox', { name: listening, exact: true }),
          page.getByRole('button', { name: new RegExp(`^${change}:`) }),
          page.getByRole('button', { name: refresh, exact: true }).first(),
        ];
        for (const target of targets) {
          expect((await target.boundingBox())?.height, where).toBeGreaterThanOrEqual(44);
        }
        await page.getByRole('button', { name: new RegExp(`^${change}:`) }).click();
        await page.getByText(technical, { exact: true }).click();
        await expectNoSidewaysScroll(page, where);
        await expectWholeWords(page.locator('.shell-main'));
        await expectAxeClean(page, where);
      }
    }
  });
}

test('on a phone the model rows are a thumb high', async ({ page }, testInfo) => {
  test.skip(testInfo.project.name !== 'mobile-chrome', 'the phone’s layout');
  await page.setViewportSize(PHONE);
  await installModels(page);
  await gotoAuthenticated(page, '/?settings=model');
  const model = page.getByRole('combobox', { name: 'Model', exact: true });
  await expect(model).toBeVisible({ timeout: 15_000 });
  for (const target of [model, page.getByRole('button', { name: /^Change:/ })]) {
    expect((await target.boundingBox())?.height).toBeGreaterThanOrEqual(44);
  }
});
