import { expect, test, type Page } from '@playwright/test';
import { gotoAuthenticated } from './auth';
import {
  expectAxeClean,
  expectKeySentenceWide,
  expectNoSidewaysScroll,
  expectWholeWords,
} from './support/settingsChecks';

// The administration's settings pages over the real shell. Their reads are fixtures, and a write
// is answered without reaching the stack.

// Blocked, a service worker's registration resolves to nothing; over CI's self-signed TLS its
// script is fetched only with the certificate flag.
test.use({
  serviceWorkers: 'allow',
  launchOptions: { args: ['--ignore-certificate-errors'] },
});

const PHONE = { width: 360, height: 726 };
/** The page's only h1: in the page on a desktop, in the shell's bar on a phone. */
const title = (page: Page, name: string) => page.getByRole('heading', { level: 1, name });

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
        if (width < 768) {
          await expectKeySentenceWide(page, 'AURA_OPENROUTER_MANAGEMENT_KEY', where);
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
    ['settings/chatgpt/status', { connected: false, status: 'disconnected' }],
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
        if (width < 768) await expectKeySentenceWide(page, 'ANTHROPIC_API_KEY', where);
        await page.getByRole('button', { name: new RegExp(`^${change}:`) }).click();
        await page.getByText(technical, { exact: true }).click();
        const whole = async (state: string) => {
          await expectNoSidewaysScroll(page, state);
          await expectWholeWords(page.locator('.shell-main'));
          await expectAxeClean(page, state);
        };
        await whole(where);
        // The open list of services, then the account's block and the address row.
        await page.locator('.shell-main summary').first().click();
        for (const service of ['ChatGPT', 'Ollama']) {
          await page.getByRole('radiogroup').getByText(service, { exact: true }).click();
          await whole(`${where}, ${service}`);
        }
      }
    }
  });
}

test('on a phone the model rows are a thumb high and do not zoom', async ({ page }, testInfo) => {
  test.skip(testInfo.project.name !== 'mobile-chrome', 'the phone’s layout');
  await page.setViewportSize(PHONE);
  await installModels(page);
  await gotoAuthenticated(page, '/?settings=model');
  const model = page.getByRole('combobox', { name: 'Model', exact: true });
  await expect(model).toBeVisible({ timeout: 15_000 });
  await expect(model).toHaveCSS('font-size', '16px');
  await page.getByText('Technical details', { exact: true }).tap();
  const order = page.getByRole('combobox', { name: 'OpenRouter: sort providers by' });
  await expect(order).toHaveCSS('font-size', '16px');
  for (const target of [model, page.getByRole('button', { name: /^Change:/ })]) {
    expect((await target.boundingBox())?.height).toBeGreaterThanOrEqual(44);
  }
});

// Services is the administration's too: its reads are fixtures.
async function installServices(page: Page) {
  const row = (key: string, value: string, secret = false) => ({
    key,
    label: key,
    kind: 'string',
    secret,
    value,
    has_value: value !== '',
    overridden: true,
    applied: 'live',
  });
  const long = 'un-fornitore-dal-nome-lungo/un-modello-dal-nome-altrettanto-lungo-e-senza-spazi';
  const sidecar = (backend: string, state: string, wanted: boolean) => ({
    name: `aura-${backend}`,
    backend,
    wanted,
    state,
    health: 'none',
  });
  const tally = (type: string) => ({
    type,
    in_space: 12_345,
    other_space: 6789,
    no_vector: 1234,
    rejected: 12,
  });
  const restarts: string[] = [];
  const answers: [string, unknown][] = [
    [
      'settings',
      {
        restart_required: true,
        restart_keys: ['AURA_STT_CLOUD_MODEL'],
        restart_supported: true,
        settings: [
          row('AURA_EMBED_BASE_URL', 'http://aura-llama-embed:8081'),
          row('AURA_EMBED_MODEL', long),
          row('AURA_EMBED_CLOUD_BASE_URL', `https://${long}.example`),
          row('AURA_EMBED_CLOUD_API_KEY', '', true),
          row('AURA_DECIDE_MODEL', long),
          row('AURA_STT_CLOUD_MODEL', long),
        ],
      },
    ],
    [
      'admin/sidecars',
      { sidecars: [sidecar('stt', 'stopped', false), sidecar('tts', 'start_failed', true)] },
    ],
    [
      'settings/embedding-space',
      {
        space: `es1-${long}`,
        space_label: long,
        documents_space: 'es1-a',
        documents_space_label: 'local',
        floors_calibrated: false,
        tenants: [
          {
            identity_id: '00000000-0000-4000-8000-000000000001',
            families: [
              { family: 'memory', space: 'es1-a', open: false, types: [tally('FACT')] },
              {
                family: 'documents',
                space: 'es1-a',
                open: true,
                types: [tally('IndexedDocument'), tally('Passage')],
              },
            ],
            stuck_documents: [{ file_name: `${'a'.repeat(80)}.pdf`, source_key: 'a' }],
            ingest_status: 'ready',
            ingest_errors: 2,
          },
        ],
      },
    ],
    ['settings/embeddings-models', { models: [] }],
    ['settings/decisions-models', { models: [], local_sidecar: true }],
    ['settings/llm-routes', { routes: [] }],
  ];
  for (const [path, json] of answers) {
    await page.route(`**/api/${path}`, (route) => route.fulfill({ json }));
  }
  await page.route('**/api/admin/restart', async (route) => {
    restarts.push(route.request().method());
    await route.fulfill({ status: 409, json: { error: 'restart_unsupported' } });
  });
  return restarts;
}

const SERVICES_WORDS = [
  ['en', 'Services', 'Listening', 'Restart Aura', 'Technical details'],
  ['it', 'Servizi', 'Ascolto', 'Riavvia Aura', 'Dettagli tecnici'],
] as const;

for (const width of [320, 360, 1280]) {
  test(`Services is whole in both languages and themes at ${String(width)} px`, async ({
    page,
  }, testInfo) => {
    test.skip(testInfo.project.name !== 'chrome', 'it sets its own width');
    test.setTimeout(90_000);
    await page.setViewportSize({ width, height: width < 768 ? 726 : 800 });
    await installServices(page);
    await gotoAuthenticated(page, '/');
    for (const [language, name, listening, restart, technical] of SERVICES_WORDS) {
      for (const theme of ['light', 'dark']) {
        const where = `${name}, ${theme}`;
        await page.evaluate(
          ([chosenLanguage, chosenTheme]) => {
            localStorage.setItem('aura.language', chosenLanguage ?? '');
            localStorage.setItem('aura.theme', chosenTheme ?? '');
          },
          [language, theme],
        );
        await page.goto('/?settings=backends');
        await expect(page.getByText(listening, { exact: true }), where).toBeVisible({
          timeout: 15_000,
        });
        await expect(title(page, name)).toHaveCount(1);
        const button = page.getByRole('button', { name: restart, exact: true });
        expect((await button.boundingBox())?.height, where).toBeGreaterThanOrEqual(44);
        await page.getByText(technical, { exact: true }).click();
        // The space's report opens by itself: a family of it is keyword only.
        await expect(page.getByRole('list', { name: /Memor/ }), where).toBeVisible();
        if (width < 768) await expectKeySentenceWide(page, 'AURA_EMBED_CLOUD_API_KEY', where);
        await expectNoSidewaysScroll(page, where);
        await expectWholeWords(page.locator('.shell-main'));
        await expectAxeClean(page, where);
      }
    }
  });
}

test('on a phone Aura restarts only after the question', async ({ page }, testInfo) => {
  test.skip(testInfo.project.name !== 'mobile-chrome', 'the phone’s layout');
  await page.setViewportSize(PHONE);
  const restarts = await installServices(page);
  await gotoAuthenticated(page, '/?settings=backends');
  const restart = page.getByRole('button', { name: 'Restart Aura', exact: true });
  await expect(restart).toBeVisible({ timeout: 15_000 });
  await restart.tap();
  const question = page.getByRole('dialog', { name: 'Restart Aura' });
  await expect(question).toContainText('Aura stops for about a minute. Restart it now?');
  await question.getByRole('button', { name: 'Cancel' }).tap();
  await expect(question).toBeHidden();
  expect(restarts).toEqual([]);
  await restart.tap();
  await question.getByRole('button', { name: 'Restart', exact: true }).tap();
  await expect(page.getByText('Restart is not available on this installation.')).toBeVisible();
  expect(restarts).toEqual(['POST']);
  await page.getByText('Technical details', { exact: true }).tap();
  const address = page.getByLabel('Embedding cloud base URL', { exact: true });
  await expect(address).toHaveCSS('font-size', '16px');
  for (const target of [address, page.getByRole('button', { name: 'Change: Endpoint API key' })]) {
    expect((await target.boundingBox())?.height).toBeGreaterThanOrEqual(44);
  }
});
