import { createRequire } from 'node:module';
import { expect, test, type Page } from '@playwright/test';
import { gotoAuthenticated } from './auth';
import { expectAxeClean, expectNoSidewaysScroll, settleAnimations } from './support/settingsChecks';
import { openTools } from './support/tools';

// governance-write.spec.ts — the Phase-29 cockpit WRITE flow E2E (MCPW-01/02/03 + SKW-01/02/03).
// It drives the full operator flow on the served SPA (auth from `aura serve`) with the
// /api/governance/* WRITE endpoints mocked at the page-network layer (so the spec is
// deterministic + CI-ready against the embedded dist):
//   (1) a connector added from its own page (CLI-equivalent + destination preview), switched off
//       and on, its key edited and saved as the redacted ${KEY} placeholder, then removed;
//   (2) that page at 320 px, axe in both themes, no secret VALUE in the DOM;
//   (3) skill install (source field) → direct container-validated activation with no RISKY
//       approval ceremony;
//   (4) restore/archive across tabs, with a colliding restore showing the safe inline error.
// axe runs on each new surface (0 serious/critical WCAG-AA), on chromium + mobile-chrome.
//
// NOTE: a FULL live e2e against a freshly-built dist + a re-served binary is the HUMAN-UAT item
// (see 29-05-SUMMARY.md) — on the AV-blocked native host the running container serves a stale dist.
// This spec is the deterministic, CI-ready harness; the page-network mocks model the real backend
// contract proven by the Go handler tests.

const require = createRequire(import.meta.url);
const AXE_PATH = require.resolve('axe-core/axe.min.js');

const CONV_ID = '99999999-9999-9999-9999-999999999999';

// A secret value the spec seeds into the (mocked) edit flow — it must NEVER appear in the DOM.
const SECRET_VALUE = 'sk-live-NEVER-IN-DOM-42';

interface AxeResult {
  violations: { id: string; impact?: string; nodes: unknown[] }[];
}
interface AxeRunner {
  run: (
    context: Document,
    options: { runOnly: { type: string; values: string[] } },
  ) => Promise<AxeResult>;
}
declare global {
  interface Window {
    axe: AxeRunner;
  }
}

function json(body: unknown, status = 200) {
  return { status, contentType: 'application/json', body: JSON.stringify(body) };
}

// Mutable server state the mocks evolve so the flow is causal (install adds a row; trust flips
// the trust class; archive moves a skill across tabs; restore moves it back).
interface ServerState {
  mcp: {
    name: string;
    trust: string;
    runtime: string;
    startupState: string;
    authStatus: string;
    envKeys: { key: string; redacted: boolean }[];
    removable: boolean;
  }[];
  // `owned` mirrors the server row (skillsApi.SkillRow): the board offers Archive and
  // Delete only on a skill the caller may write to. These fixtures stand in for the
  // operator's OWN library, so they declare true — a stub that omitted it would exercise
  // the house-skill posture instead, which is a different test.
  active: { name: string; description: string; type: string; owned: boolean }[];
  archived: { name: string; description: string; type: string; owned: boolean }[];
  collideOnRestore: boolean;
  /** What the env editor last sent. */
  sentEnv: string[];
}

function freshState(): ServerState {
  return {
    mcp: [
      {
        name: 'github',
        removable: true,
        trust: 'trusted',
        runtime: 'stdio',
        startupState: 'ready',
        authStatus: 'ok',
        envKeys: [{ key: 'GITHUB_TOKEN', redacted: true }],
      },
    ],
    active: [
      { name: 'golang-testing', description: 'Go test patterns', type: 'instruction', owned: true },
    ],
    archived: [
      { name: 'retired-skill', description: 'an old skill', type: 'instruction', owned: true },
    ],
    collideOnRestore: false,
    sentEnv: [],
  };
}

async function installGovernanceWriteRoutes(page: Page, state: ServerState) {
  // Base conversation / approvals / messages routes (mirrors governance.spec.ts).
  await page.route('**/api/conversations*', (route) => {
    if (route.request().url().includes(`/api/conversations/${CONV_ID}`)) {
      return route.fulfill(
        json({
          id: CONV_ID,
          title: 'Gov write thread',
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
  await page.route('**/threads/*/messages*', (route) =>
    route.fulfill(json({ type: 'MESSAGES_SNAPSHOT', messages: [] })),
  );

  // --- Reads ---
  await page.route('**/api/governance/mcp', (route) => {
    if (route.request().method() === 'POST') {
      // Install: add the row the page asked for.
      const body = JSON.parse(route.request().postData() ?? '{}') as { name?: string };
      const name = body.name ?? 'new-server';
      state.mcp.push({
        name,
        removable: true,
        trust: 'trusted',
        runtime: 'stdio',
        startupState: 'ready',
        authStatus: 'ok',
        envKeys: [],
      });
      return route.fulfill(json({ name, envKeys: [] }));
    }
    return route.fulfill(json({ servers: state.mcp }));
  });
  await page.route('**/api/governance/mcp/*/probe', (route) => {
    const name = mcpNameFromUrl(route.request().url());
    const off = state.mcp.find((s) => s.name === name)?.startupState === 'disabled';
    return route.fulfill(
      json(
        off
          ? { name, state: 'off', ok: false, tool_count: 0, detail: '' }
          : { name, state: 'ready', ok: true, tool_count: 4, detail: 'ok (4 tools)' },
      ),
    );
  });
  await page.route('**/api/governance/mcp/*/authorization', (route) =>
    route.fulfill(json({ supported: false, authorized: false })),
  );
  await page.route('**/api/governance/mcp/*/tools', (route) => route.fulfill(json({ tools: [] })));

  // env-edit: echo ONLY key-only redacted chips (NEVER the value).
  await page.route('**/api/governance/mcp/*/env', (route) => {
    const submitted = JSON.parse(route.request().postData() ?? '{}') as { env?: string[] };
    state.sentEnv = submitted.env ?? [];
    const keys = state.sentEnv.map((entry) => {
      const key = entry.split('=')[0] ?? '';
      return { key, redacted: /key|token|secret|pass/i.test(key) };
    });
    return route.fulfill(json({ name: mcpNameFromUrl(route.request().url()), envKeys: keys }));
  });

  for (const [verb, startupState] of [
    ['enable', 'ready'],
    ['disable', 'disabled'],
  ] as const) {
    await page.route(`**/api/governance/mcp/*/${verb}`, (route) => {
      const name = mcpNameFromUrl(route.request().url());
      const row = state.mcp.find((s) => s.name === name);
      if (row !== undefined) row.startupState = startupState;
      return route.fulfill(json({ name }));
    });
  }
  // remove → 204.
  await page.route('**/api/governance/mcp/*', (route) => {
    if (route.request().method() === 'DELETE') {
      const name = lastPathSeg(route.request().url());
      state.mcp = state.mcp.filter((s) => s.name !== name);
      return route.fulfill({ status: 204, body: '' });
    }
    return route.fallback();
  });

  // --- Skills ---
  await page.route('**/api/governance/skills?*', (route) => {
    const url = new URL(route.request().url());
    const stage = url.searchParams.get('stage') ?? 'active';
    const set = stage === 'archived' ? state.archived : stage === 'active' ? state.active : [];
    return route.fulfill(json({ skills: set }));
  });
  await page.route('**/api/governance/skills/audit*', (route) => route.fulfill(json({ rows: [] })));

  await page.route('**/api/governance/skills/install', (route) => {
    const body = JSON.parse(route.request().postData() ?? '{}') as { source?: string };
    const source = body.source ?? 'owner/repo';
    if (!state.active.some((s) => s.name === 'demo-skill')) {
      state.active.push({
        name: 'demo-skill',
        description: `Installed from ${source}`,
        type: 'instruction',
        owned: true,
      });
    }
    return route.fulfill(
      json({
        name: 'demo-skill',
        source,
        content_hash: 'sha256:deadbeef',
        preview: '# demo',
        destination: '/skills/demo-skill',
        risk_tier: 'RISKY',
        status: 'active',
        approval_token: '',
        checklist: [],
      }),
    );
  });

  await page.route('**/api/governance/skills/*/archive', (route) => {
    const name = secondLastPathSeg(route.request().url());
    const idx = state.active.findIndex((s) => s.name === name);
    if (idx >= 0) {
      const [moved] = state.active.splice(idx, 1);
      if (moved !== undefined) state.archived.push(moved);
    }
    return route.fulfill({ status: 204, body: '' });
  });
  await page.route('**/api/governance/skills/*/restore', (route) => {
    if (state.collideOnRestore) {
      return route.fulfill(json({ error: 'an active skill of this name exists' }, 409));
    }
    const name = secondLastPathSeg(route.request().url());
    const idx = state.archived.findIndex((s) => s.name === name);
    if (idx >= 0) {
      const [moved] = state.archived.splice(idx, 1);
      if (moved !== undefined) state.active.push(moved);
    }
    return route.fulfill({ status: 204, body: '' });
  });
}

function mcpNameFromUrl(url: string): string {
  const m = /\/api\/governance\/mcp\/([^/]+)\//.exec(url);
  return m?.[1] ?? '';
}
function lastPathSeg(url: string): string {
  const path = new URL(url).pathname;
  return decodeURIComponent(path.slice(path.lastIndexOf('/') + 1));
}
function secondLastPathSeg(url: string): string {
  const parts = new URL(url).pathname.split('/').filter(Boolean);
  return decodeURIComponent(parts[parts.length - 2] ?? '');
}

async function openGovernance(page: Page, state: ServerState, name?: string) {
  await installGovernanceWriteRoutes(page, state);
  await gotoAuthenticated(page, `/c/${CONV_ID}`);
  await openTools(page, name);
}

const technicalDetails = (page: Page) => page.locator('summary', { hasText: 'Technical details' });

const connectorRow = (page: Page, name: string) => page.getByRole('button', { name, exact: true });

async function runAxe(page: Page): Promise<AxeResult> {
  await settleAnimations(page);
  await page.addScriptTag({ path: AXE_PATH });
  return page.evaluate(async () =>
    window.axe.run(document, { runOnly: { type: 'tag', values: ['wcag2a', 'wcag2aa'] } }),
  );
}

function assertNoSeriousAxe(result: AxeResult, surface: string) {
  const serious = result.violations.filter(
    (v) => v.impact === 'serious' || v.impact === 'critical',
  );
  expect(serious, `${surface}: ${serious.map((v) => v.id).join(', ')}`).toHaveLength(0);
}

test.describe('Phase 29 — Governance write flow (desktop + mobile)', () => {
  test('a connector is added, switched off and on, given a new key and removed', async ({
    page,
  }) => {
    test.setTimeout(90_000);
    const state = freshState();
    await openGovernance(page, state);

    await page.getByRole('button', { name: 'Add', exact: true }).click();
    await page.getByLabel('Name', { exact: true }).fill('notes');
    await page.getByLabel('Command').fill('notes-server');
    await technicalDetails(page).click();
    await expect(page.getByText('aura mcp add notes -- notes-server')).toBeVisible();
    await expect(page.getByText('Will be written to')).toBeVisible();
    assertNoSeriousAxe(await runAxe(page), 'connector-add');
    await page.getByRole('button', { name: 'Add', exact: true }).click();
    await expect(connectorRow(page, 'notes')).toBeVisible();

    await connectorRow(page, 'github').click();
    // The header's badge is a status that says "Ready" too.
    const stands = page.getByRole('region', { name: 'github' }).getByRole('status');
    const use = page.getByRole('switch', { name: 'Aura can use it' });
    await expect(use).toBeChecked();
    await use.click();
    await expect(stands.filter({ hasText: 'Off' })).toBeVisible();
    await expect(use).not.toBeChecked();
    await use.click();
    await expect(stands.filter({ hasText: 'Ready' })).toBeVisible();
    await expect(use).toBeChecked();

    await technicalDetails(page).click();
    await page.getByRole('button', { name: 'Edit environment' }).click();
    await page.getByLabel('GITHUB_TOKEN', { exact: true }).fill(SECRET_VALUE);
    await page.getByRole('button', { name: 'Save changes' }).click();
    await expect(page.getByRole('button', { name: 'Edit environment' })).toBeVisible();
    expect(state.sentEnv).toEqual([`GITHUB_TOKEN=${SECRET_VALUE}`]);
    expect(await page.content()).not.toContain(SECRET_VALUE);

    await page.getByRole('button', { name: 'Remove', exact: true }).click();
    const dialog = page.getByRole('alertdialog');
    await expect(dialog.getByRole('button', { name: 'Keep' })).toBeFocused();
    assertNoSeriousAxe(await runAxe(page), 'connector-remove');
    await dialog.getByRole('button', { name: 'Remove', exact: true }).click();
    await expect(connectorRow(page, 'notes')).toBeVisible();
    await expect(connectorRow(page, 'github')).toHaveCount(0);
  });

  for (const theme of ['light', 'dark']) {
    test(`a connector’s page is whole at 320 px, ${theme}`, async ({ page }) => {
      await page.setViewportSize({ width: 320, height: 640 });
      await page.addInitScript((chosen) => {
        localStorage.setItem('aura.theme', chosen);
      }, theme);
      await openGovernance(page, freshState());
      await expect(page.locator('html')).toHaveAttribute('data-theme', theme);
      await connectorRow(page, 'github').click();
      await technicalDetails(page).click();
      await page.getByRole('button', { name: 'Edit environment' }).click();
      await expect(page.getByRole('button', { name: 'Save changes' })).toBeVisible();
      await expectNoSidewaysScroll(page, theme);
      await expectAxeClean(page, theme);
    });
  }

  test('skill install activates directly with the container note and no RISKY ceremony', async ({
    page,
  }) => {
    const state = freshState();
    await openGovernance(page, state, 'Skills');
    await expect(page.getByText('golang-testing')).toBeVisible({ timeout: 15000 });

    await page.getByRole('button', { name: 'Install skill' }).click();
    await expect(
      page.getByText(
        'Aura downloads the skill in your own space, checks it and switches it on at once.',
      ),
    ).toBeVisible();
    await expect(page.getByText(/RISKY — supply-chain input/)).toHaveCount(0);
    await expect(page.getByText('Validation checklist')).toHaveCount(0);

    await page.getByLabel('Source').fill('owner/repo');
    await page.getByRole('button', { name: /^Install$/ }).click();
    await expect(page.getByText('Installed and active.')).toBeVisible({ timeout: 15000 });
    // The name it is used by, and no folder of the server.
    await expect(page.getByText('demo-skill', { exact: true }).first()).toBeVisible();
    await expect(page.getByText('/skills/demo-skill')).toHaveCount(0);
    assertNoSeriousAxe(await runAxe(page), 'skill-install-panel');
  });

  test('archiving flips the row in place; the state filter is what hides it', async ({ page }) => {
    const state = freshState();
    await openGovernance(page, state, 'Skills');
    const row = page.getByRole('listitem').filter({ hasText: 'golang-testing' });
    await expect(row).toBeVisible({ timeout: 15000 });

    await row.getByRole('button', { name: 'Archive skill' }).click();
    // Amendment #97 merged the lifecycle tabs into ONE list, so archiving no longer moves
    // the row anywhere: it flips the row's stage in place — the verb becomes Restore and
    // the Archived tag appears. Asserting the row VANISHES would re-pin the old two-tab
    // board, where the operator had to go looking for what they just archived.
    await expect(row.getByRole('button', { name: 'Restore skill' })).toBeVisible({
      timeout: 15000,
    });
    await expect(row.getByText('Archived')).toBeVisible();

    // Hiding it is the state filter's job now. The counts move with the row.
    await page.getByRole('button', { name: /^Active/ }).click();
    await expect(row).toHaveCount(0);
    await page.getByRole('button', { name: /^Archived/ }).click();
    await expect(row).toBeVisible();

    // Restore is symmetric, and equally in place.
    await page.getByRole('button', { name: /^All/ }).click();
    await row.getByRole('button', { name: 'Restore skill' }).click();
    await expect(row.getByRole('button', { name: 'Archive skill' })).toBeVisible({
      timeout: 15000,
    });
  });

  test('a colliding restore shows the safe inline error (no overwrite)', async ({ page }) => {
    const state = freshState();
    state.collideOnRestore = true;
    await openGovernance(page, state, 'Skills');
    // No tab to cross any more — an archived row sits in the same list, tagged.
    const row = page.getByRole('listitem').filter({ hasText: 'retired-skill' });
    await expect(row).toBeVisible({ timeout: 15000 });

    await row.getByRole('button', { name: 'Restore skill' }).click();
    // The inline safe error (role=alert) surfaces on the row itself, and the row keeps its
    // archived verb: a collision must never silently overwrite the active skill.
    await expect(row.getByRole('alert')).toBeVisible({ timeout: 15000 });
    await expect(row.getByRole('button', { name: 'Restore skill' })).toBeVisible();
  });
});
