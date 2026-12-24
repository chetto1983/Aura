import { readFileSync } from 'node:fs';
import { expect, test, type Page } from '@playwright/test';
import {
  boxOf,
  composer,
  json,
  KEYBOARD_OPEN,
  openThread,
  PHONE,
  sheet,
  title,
} from './support/phoneFrame';

// Changing a page Aura made by pointing at it: the picker the server puts in the page, run by a real
// browser in the panel's own frame, with the box the cockpit draws over it. At one device pixel per
// CSS pixel: with more, Playwright's Chromium lays a sandboxed frame out smaller than it is.

const PICKER = readFileSync(
  new URL('../../internal/agui/artifact_picker.js', import.meta.url),
  'utf8',
);
const PAGE = `<!doctype html><html><head><script>${PICKER}</script><style>
  body{margin:0;font-family:sans-serif} h1{margin:24px} .tall{height:1500px}
  button{margin:330px 24px 24px;height:44px}</style></head><body>
  <h1>Indicatori di vendita</h1><button id="go">Aggiorna</button><div class="tall"></div>
  <p id="end">Fine</p></body></html>`;

const ASSET = {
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
  metadata: { box_path: '/workspace/artifacts/kpi.html' },
};

async function openArtifact(page: Page) {
  const bodies: string[] = [];
  await openThread(page, [], async () => {
    await page.route(/\/api\/assets\?thread_id=/, (route) => route.fulfill(json([ASSET])));
    await page.route(/\/api\/assets\/html-1\/render/, (route) =>
      route.fulfill({ status: 200, contentType: 'text/html', body: PAGE }),
    );
  });
  page.on('request', (request) => {
    if (!request.url().endsWith('/agent/run')) return;
    const body = request.postDataJSON() as { messages: { content: string }[] };
    bodies.push(body.messages[0]?.content ?? '');
  });
  return bodies;
}

const inPage = (page: Page) => page.frameLocator('iframe[title="kpi.html"]');
const box = (page: Page, name: string) => page.getByRole('group', { name });
const pageBox = (page: Page) => page.getByRole('textbox', { name: 'Change to the whole page' });

test.describe('on a desktop', () => {
  test.use({
    viewport: { width: 1440, height: 900 },
    deviceScaleFactor: 1,
    hasTouch: false,
    isMobile: false,
  });

  test('asks for changes beside the parts and sends them as one message', async ({ page }) => {
    const bodies = await openArtifact(page);
    await composer(page).fill('Not for now.');
    await page.getByRole('button', { name: 'Toggle the artifacts panel' }).click();
    await page
      .getByRole('button', { name: /kpi\.html/ })
      .first()
      .click();
    await page.getByRole('button', { name: 'Change', exact: true }).click();

    await inPage(page).getByRole('heading').click();
    const asked = box(page, 'Title “Indicatori di vendita”');
    await expect(asked.getByRole('textbox')).toBeFocused();
    // Beside the part, inside the frame.
    const frame = await boxOf(page.locator('iframe[title="kpi.html"]'));
    const heading = await boxOf(inPage(page).getByRole('heading'));
    const card = await boxOf(asked);
    expect(card.y).toBeGreaterThanOrEqual(heading.y + heading.height);
    expect(card.y).toBeLessThan(heading.y + heading.height + 24);
    expect(card.x).toBeGreaterThanOrEqual(frame.x);
    expect(card.x + card.width).toBeLessThanOrEqual(frame.x + frame.width);

    // It goes with the page.
    await page.mouse.move(frame.x + frame.width / 2, frame.y + frame.height - 60);
    await page.mouse.wheel(0, 40);
    await expect.poll(async () => (await boxOf(asked)).y).toBeLessThan(card.y - 20);
    await asked.getByRole('textbox').fill('rendilo blu');

    // Another part: the first stays as a row, and an empty box leaves nothing.
    await inPage(page).getByRole('button', { name: 'Aggiorna' }).click();
    await expect(box(page, 'Button “Aggiorna”')).toBeVisible();
    await expect(asked).toHaveCount(0);
    await page.keyboard.press('Escape');
    await expect(box(page, 'Button “Aggiorna”')).toHaveCount(0);
    await expect(page.getByRole('list', { name: 'Changes not sent yet' })).toContainText(
      'rendilo blu',
    );

    await pageBox(page).fill('più spazio tra le righe');
    await page.getByRole('button', { name: 'Send 2 changes' }).click();
    await expect.poll(() => bodies.length).toBe(1);
    expect(bodies[0]).toContain('Comment on the whole page\nNote: più spazio tra le righe');
    expect(bodies[0]).toContain('Target: <h1> "Indicatori di vendita"');

    // The chat shows what was asked, in words; the text being written is still there.
    const message = page.locator('[data-thread-viewport]').getByText('Changes to kpi.html');
    await expect(message).toBeVisible();
    await expect(page.locator('[data-thread-viewport]')).toContainText('rendilo blu');
    await expect(page.locator('[data-thread-viewport]')).not.toContainText('Selector:');
    await expect(composer(page)).toHaveValue('Not for now.');
    await expect(pageBox(page)).toHaveCount(0);
  });

  test('presses the page’s own buttons once changing is over', async ({ page }) => {
    await openArtifact(page);
    await page.getByRole('button', { name: 'Toggle the artifacts panel' }).click();
    await page
      .getByRole('button', { name: /kpi\.html/ })
      .first()
      .click();
    const change = page.getByRole('button', { name: 'Change', exact: true });
    await change.click();
    await inPage(page).getByRole('heading').click();
    const asked = box(page, 'Title “Indicatori di vendita”');
    await expect(asked.getByRole('textbox')).toBeFocused();
    await page.keyboard.type('blu');
    // A press on the mark closes the box, and opens it again.
    const heading = await boxOf(inPage(page).getByRole('heading'));
    await page.mouse.click(heading.x, heading.y);
    await expect(asked).toHaveCount(0);
    await page.mouse.click(heading.x, heading.y);
    await expect(asked.getByRole('textbox')).toHaveValue('blu');
    await page.keyboard.press('Escape');
    await page.keyboard.press('Escape');
    await expect(change).toHaveAttribute('aria-pressed', 'false');
    await inPage(page).getByRole('button', { name: 'Aggiorna' }).click();
    await expect(box(page, 'Button “Aggiorna”')).toHaveCount(0);
  });
});

test.describe('on a phone', () => {
  test.use({ viewport: PHONE, deviceScaleFactor: 1, hasTouch: true, isMobile: true });

  test('writes above the keyboard, and shows the message once sent', async ({ page }) => {
    const bodies = await openArtifact(page);
    await title(page).click();
    await sheet(page, 'Conversation actions').getByRole('button', { name: 'Artifacts' }).click();
    await sheet(page, 'Artifacts')
      .getByRole('button', { name: /kpi\.html/ })
      .first()
      .click();
    await page.getByRole('button', { name: 'Change', exact: true }).tap();
    await inPage(page).getByRole('heading').tap();
    const asked = box(page, 'Title “Indicatori di vendita”');
    await expect(asked.getByRole('textbox')).toBeFocused();
    await expect(pageBox(page)).toHaveCount(0);

    await page.setViewportSize(KEYBOARD_OPEN);
    await expect(async () => {
      const card = await boxOf(asked);
      expect(card.y + card.height).toBeLessThanOrEqual(KEYBOARD_OPEN.height);
      // The part is still in sight over it.
      const heading = await boxOf(inPage(page).getByRole('heading'));
      expect(heading.y + heading.height).toBeLessThanOrEqual(card.y);
    }).toPass({ timeout: 5_000 });
    // A part the keyboard would cover comes up over the box.
    await page.setViewportSize(PHONE);
    await asked.getByRole('button', { name: 'Remove change 1' }).tap();
    await inPage(page).getByRole('button').tap();
    const low = box(page, 'Button “Aggiorna”');
    await expect(low.getByRole('textbox')).toBeFocused();
    await page.setViewportSize(KEYBOARD_OPEN);
    await expect(async () => {
      const button = await boxOf(inPage(page).getByRole('button'));
      expect(button.y + button.height).toBeLessThanOrEqual((await boxOf(low)).y);
    }).toPass({ timeout: 5_000 });
    await low.getByRole('button', { name: 'Remove change 1' }).tap();
    await inPage(page).getByRole('heading').tap();

    for (const button of await asked.getByRole('button').all()) {
      const { width, height } = await boxOf(button);
      expect(Math.min(width, height)).toBeGreaterThanOrEqual(44);
    }

    await asked.getByRole('textbox').fill('rendilo blu');
    await asked.getByRole('button', { name: 'Send the change' }).tap();
    await expect.poll(() => bodies.length).toBe(1);
    await expect(page.locator('iframe[title="kpi.html"]')).toHaveCount(0);
    await expect(page.getByText('Changes to kpi.html')).toBeInViewport();
  });
});
