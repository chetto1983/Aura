import { expect, test, type Page } from '@playwright/test';
import { gotoAuthenticated } from './auth';

// artifact-render-live.spec.ts drives the REAL cockpit against a REAL agent-delivered
// HTML artifact on a live stack — no mocked route, no fixture asset. It is the live
// half of the sealed-render lane whose server side is unit-tested in
// internal/agui/asset_render_test.go: the panel opens the artifact, the preview frames
// GET /api/assets/{id}/render with src= (never srcdoc), and the document that comes
// back carries the sealed policy AND still executes.
//
// Gated because it needs a stack with that specific artifact in it:
//   AURA_E2E_LIVE_ARTIFACT=1
//   AURA_E2E_ARTIFACT_THREAD=<conversation uuid>
//   AURA_E2E_ARTIFACT_FILE=<file name of an accepted text/html asset on that thread>
//
// No-skip-as-green: every leg increments `proofs` and the test fails below the count,
// so a run that silently framed nothing cannot report green.

const live = process.env.AURA_E2E_LIVE_ARTIFACT === '1';
const threadID = process.env.AURA_E2E_ARTIFACT_THREAD ?? '';
const fileName = process.env.AURA_E2E_ARTIFACT_FILE ?? '';

interface SealedProbe {
  readonly status: number;
  readonly contentType: string | null;
  readonly csp: string | null;
  readonly nosniff: string | null;
  readonly cacheControl: string | null;
  readonly body: string;
}

// The expanded viewer lives in the side panel: an aside beside the chat from `lg` up, the wide
// drawer below it. The inline card keeps its own section with the same label, so the expanded
// one is always addressed through the panel.
function artifactPanel(page: Page) {
  const wide = (page.viewportSize()?.width ?? 1280) >= 1024;
  return wide
    ? page.getByRole('complementary', { name: fileName, exact: true })
    : page.getByRole('dialog', { name: fileName, exact: true });
}

test.describe('live artifact render lane', () => {
  test.skip(!live, 'set AURA_E2E_LIVE_ARTIFACT=1 with THREAD + FILE against a live stack');

  test('composer stays anchored while messages scroll and the workspace resizes', async ({
    page,
  }) => {
    await gotoAuthenticated(page, `/c/${threadID}`);
    const input = page.getByRole('textbox', { name: 'Ask Aura', exact: true });
    const chat = page.getByRole('region', { name: 'Chat', exact: true });
    await expect(
      page.getByRole('button', { name: 'Expand artifact', exact: true }).first(),
    ).toBeVisible({ timeout: 20_000 });
    const gap = () =>
      input.evaluate((element) => {
        const form = element.closest('form');
        const region = element.closest('section[aria-label="Chat"]');
        if (!form || !region) throw new Error('Composer is outside chat');
        return region.getBoundingClientRect().bottom - form.getBoundingClientRect().bottom;
      });
    const assertAnchored = async () => {
      await expect.poll(gap).toBeGreaterThanOrEqual(0);
      await expect.poll(gap).toBeLessThanOrEqual(14);
    };
    await assertAnchored();
    const messages = chat.locator('.overflow-y-auto').first();
    await messages.evaluate((element) => {
      element.scrollTop = 0;
    });
    await assertAnchored();
    await messages.evaluate((element) => {
      element.scrollTop = element.scrollHeight;
    });
    await assertAnchored();
    await input.fill('A multiline draft\nthat grows the composer\nwithout moving its bottom edge.');
    await assertAnchored();
    const width = page.viewportSize()?.width ?? 1280;
    await page.setViewportSize({ width, height: 620 });
    await assertAnchored();
    await page.setViewportSize({ width, height: 950 });
    await assertAnchored();
    await page.mouse.move(10, 500);
    await page.mouse.wheel(0, 1200);
    await assertAnchored();
    expect(await page.evaluate(() => document.documentElement.scrollHeight <= innerHeight)).toBe(
      true,
    );
  });

  test('inline artifact expands, splits code and preview, downloads and closes back to chat', async ({
    page,
  }, testInfo) => {
    test.setTimeout(90_000);
    await gotoAuthenticated(page, `/c/${threadID}`);
    const viewer = page.getByRole('region', { name: `Artifact preview: ${fileName}` }).first();
    await expect(viewer).toBeVisible({ timeout: 20_000 });
    await expect(viewer.locator('iframe')).toHaveAttribute('sandbox', 'allow-scripts');
    await viewer.scrollIntoViewIfNeeded();
    await page.screenshot({ path: testInfo.outputPath('inline.png') });
    await viewer.getByRole('button', { name: 'Expand artifact', exact: true }).click();
    const panel = artifactPanel(page);
    const expanded = panel.getByRole('region', { name: `Artifact preview: ${fileName}` });
    await expect(expanded.getByRole('button', { name: 'Close', exact: true })).toBeVisible();
    if ((page.viewportSize()?.width ?? 1280) >= 1024) {
      await expect(page.getByRole('textbox', { name: 'Ask Aura', exact: true })).toBeVisible();
    }
    await page.screenshot({ path: testInfo.outputPath('expanded.png') });
    await expanded.getByRole('button', { name: 'Show code', exact: true }).click();
    await expect(expanded.locator('pre')).toContainText('<', { timeout: 15_000 });
    await expect(expanded.locator('pre.shiki')).toBeVisible({ timeout: 10_000 });
    await expect(expanded.locator('iframe')).toBeVisible();
    await expect(expanded.getByRole('separator')).toBeVisible();
    const sourceBox = await expanded.locator('pre').boundingBox();
    const frameBox = await expanded.locator('iframe').boundingBox();
    expect(sourceBox).not.toBeNull();
    expect(frameBox).not.toBeNull();
    if (!sourceBox || !frameBox) throw new Error('Split preview did not lay out');
    if ((page.viewportSize()?.width ?? 1280) < 640) {
      expect(frameBox.y).toBeGreaterThan(sourceBox.y);
    } else {
      expect(frameBox.x).toBeGreaterThan(sourceBox.x);
      await expect(
        page.getByRole('complementary', { name: 'Navigation', exact: true }),
      ).toBeVisible();
    }
    expect(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth)).toBe(
      true,
    );
    await page.screenshot({ path: testInfo.outputPath('split.png') });
    await page.context().grantPermissions(['clipboard-read', 'clipboard-write']);
    await expanded.getByRole('button', { name: 'Copy code', exact: true }).click();
    await expect(expanded.getByRole('button', { name: 'Copied', exact: true })).toBeVisible();
    const downloadPromise = page.waitForEvent('download');
    await expanded.getByRole('link', { name: `Download ${fileName}`, exact: true }).click();
    const download = await downloadPromise;
    expect(download.suggestedFilename()).toBe(fileName);
    await expanded.getByRole('button', { name: 'Hide code', exact: true }).click();
    await expect(expanded.locator('pre')).toHaveCount(0);
    await expanded.getByRole('button', { name: 'Close', exact: true }).click();
    await expect(panel).toHaveCount(0);
    await expect(
      page.getByRole('button', { name: 'Expand artifact', exact: true }).first(),
    ).toBeVisible();
    await page.reload();
    await expect(viewer).toBeVisible({ timeout: 15_000 });
  });

  test('the cockpit frames the sealed render route and the document runs', async ({
    page,
  }, testInfo) => {
    test.setTimeout(90_000);
    let proofs = 0;

    await gotoAuthenticated(page, `/c/${threadID}`);

    // The panel toggle and the panel's own close button BOTH answer to /artifact/i, so the
    // opener is addressed by its exact label and taken from outside the panel — .last() once
    // picked the close button and shut the panel it had just opened.
    const panel = page.getByRole('region', { name: 'Artifacts' });
    if (!(await panel.isVisible().catch(() => false))) {
      await page.getByRole('button', { name: 'Toggle the artifacts panel' }).first().click();
      await expect(panel).toBeVisible({ timeout: 15_000 });
    }
    await expect(panel.getByText(fileName, { exact: true }).first()).toBeVisible({
      timeout: 20_000,
    });
    proofs += 1;

    // Open the artifact. The row's own label opens it in the side panel; the trailing control
    // downloads.
    await panel.getByText(fileName, { exact: true }).first().click();
    const dialog = artifactPanel(page);
    await dialog.waitFor({ state: 'visible', timeout: 15_000 });
    proofs += 1;

    // 1) The default tab is the rendered one, and it frames the SEALED ROUTE via src=.
    //    srcdoc is the thing being replaced: a srcdoc document inherits the embedder's CSP
    //    and can carry none of its own, so asserting the absence of srcdoc is asserting the
    //    property, not the implementation. The panel's newest version asks for the pin picker.
    const frame = dialog.locator('iframe');
    await expect(frame).toHaveAttribute('src', /\/api\/assets\/[0-9a-f-]+\/render\?annotate=1$/, {
      timeout: 15_000,
    });
    await expect(frame).toHaveAttribute('sandbox', 'allow-scripts');
    expect(await frame.getAttribute('srcdoc')).toBeNull();
    proofs += 1;

    const src = await frame.getAttribute('src');
    expect(src).not.toBeNull();
    if (src === null) {
      throw new Error('sealed artifact iframe has no src');
    }

    // 2) The response is a real document with real headers — which is the whole point of
    //    moving off srcdoc. Fetched from INSIDE the page so the __Host- session cookie rides
    //    along (page.request does not carry it).
    const sealed: SealedProbe = await page.evaluate(async (url: string) => {
      const res = await fetch(url, { credentials: 'same-origin' });
      return {
        status: res.status,
        contentType: res.headers.get('content-type'),
        csp: res.headers.get('content-security-policy'),
        nosniff: res.headers.get('x-content-type-options'),
        cacheControl: res.headers.get('cache-control'),
        body: await res.text(),
      };
    }, src);

    expect(sealed.status).toBe(200);
    expect(sealed.contentType).toContain('text/html');
    expect(sealed.nosniff).toBe('nosniff');
    expect(sealed.cacheControl).toContain('no-store');
    expect(sealed.csp).toContain("default-src 'none'");
    // connect-src is open by design since 2026-09-09: the sandbox makes the origin opaque, so
    // a call to Aura carries no cookie (artifact_render_html.go, artifactViewPolicy).
    expect(sealed.csp).toContain('connect-src *');
    expect(sealed.csp).toContain('sandbox allow-scripts');
    expect(sealed.csp).toContain("base-uri 'none'");
    expect(sealed.csp).toContain("form-action 'none'");
    expect(sealed.csp).toContain("frame-ancestors 'self'");
    proofs += 1;

    // 3) The scrub ran: no <base>, no meta refresh, no fetch-on-parse <link>.
    expect(sealed.body).not.toMatch(/<base\b/i);
    expect(sealed.body).not.toMatch(/http-equiv\s*=\s*["']?refresh/i);
    expect(sealed.body).not.toMatch(
      /rel\s*=\s*["']?(preload|prefetch|dns-prefetch|preconnect|modulepreload)/i,
    );
    // …and the policy precedes the shim, so the shim itself runs under it.
    const metaAt = sealed.body.search(/http-equiv\s*=\s*["']?Content-Security-Policy/i);
    const shimAt = sealed.body.indexOf('__aura_artifact_probe__');
    expect(metaAt).toBeGreaterThanOrEqual(0);
    expect(shimAt).toBeGreaterThan(metaAt);
    proofs += 1;

    // 4) THE POINT: the document actually renders. Count real element nodes in the frame's
    //    body — a blank artifact (the React #299 failure this lane was built around) yields 0.
    const rendered = frame.contentFrame();
    const painted = await rendered.locator('body').evaluate((body: HTMLElement) => ({
      elements: body.querySelectorAll('*').length,
      text: (body.innerText ?? '').trim().length,
    }));
    testInfo.annotations.push({ type: 'painted', description: JSON.stringify(painted) });
    expect(painted.elements).toBeGreaterThan(0);
    expect(painted.text).toBeGreaterThan(0);
    proofs += 1;

    // 5) The code view shows the markup as TEXT — parsed by nothing — beside the live frame.
    await dialog.getByRole('button', { name: 'Show code', exact: true }).click();
    const source = dialog.locator('pre');
    await expect(source).toBeVisible({ timeout: 15_000 });
    await expect(source).toContainText('<', { timeout: 10_000 });
    await expect(dialog.locator('iframe')).toBeVisible();
    proofs += 1;

    // 6) …and with the code hidden again the frame still points at the same sealed route.
    await dialog.getByRole('button', { name: 'Hide code', exact: true }).click();
    await expect(dialog.locator('iframe')).toHaveAttribute('src', src, {
      timeout: 15_000,
    });
    proofs += 1;

    expect(proofs).toBeGreaterThanOrEqual(8);
  });
});
