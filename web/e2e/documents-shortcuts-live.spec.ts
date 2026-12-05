import { randomUUID } from 'node:crypto';
import { expect, test } from '@playwright/test';
import { api, type LiveRow } from './documentsLive';
import { cleanFiles, fixturePDF, indexed, openPaperless, uploadSources } from './paperlessFixtures';

// The keyboard shortcuts on the live stack (Task 6 of
// docs/superpowers/plans/2026-12-04-documents-paperless-behaviours.md, spec A6): the help sheet
// in the list and in a document, and each key once. Two uploaded files make the list and the
// document neighbours; they are deleted at the end.
//
//   AURA_E2E_LIVE_DOCUMENTS=1 bash scripts/web_e2e_ci.sh --project=chrome --workers=1 \
//     e2e/documents-shortcuts-live.spec.ts

test.use({ trace: 'off', video: 'off', screenshot: 'off', actionTimeout: 20_000 });
test.describe('keyboard shortcuts, live', () => {
  test.skip(
    process.env.AURA_E2E_LIVE_DOCUMENTS !== '1',
    'requires an explicitly selected live stack',
  );

  test('the sheet and every key of the list and the document', async ({ page }, testInfo) => {
    test.setTimeout(6 * 60_000);
    await page.setViewportSize({ width: 1440, height: 900 });
    const run = randomUUID().replaceAll('-', '').slice(0, 12);
    const [nameA, nameB] = [`kbd-${run}-a.pdf`, `kbd-${run}-b.pdf`];
    const names = [nameA, nameB];
    const shot = async (label: string) => {
      const path = testInfo.outputPath(`${label}.png`);
      await page.screenshot({ path, animations: 'disabled' });
      await testInfo.attach(label, { path, contentType: 'image/png' });
    };
    await openPaperless(page);
    try {
      await page.locator('input[type=file]').setInputFiles(
        names.map((name) => ({
          name,
          mimeType: 'application/pdf',
          buffer: fixturePDF(`Shortcut ${run} ${name}`),
        })),
      );
      const docA = await indexed(page, nameA);
      await indexed(page, nameB);

      // The list: "/" searches, "?" shows the sheet, j and k move, Enter opens, u uploads.
      await page.goto('/documents/library?file_type=all&search_mode=name&sort=file_name');
      const search = page.getByRole('searchbox', { name: 'Search documents' });
      await expect(search).toHaveAttribute('aria-keyshortcuts', '/');
      await page.locator('body').press('/');
      await expect(search).toBeFocused();
      await page.keyboard.type(`kbd-${run}`);
      await page.keyboard.press('j');
      await expect(search).toHaveValue(`kbd-${run}j`);
      await page.keyboard.press('Backspace');
      const first = page.getByRole('button', { name: nameA, exact: true });
      const second = page.getByRole('button', { name: nameB, exact: true });
      await expect(second).toBeVisible();
      await search.blur();

      await page.keyboard.press('Shift+?');
      const sheet = page.getByRole('dialog', { name: 'Keyboard shortcuts' });
      await expect(sheet).toContainText('Search the documents');
      await expect(sheet).toContainText('Show the shortcuts');
      await expect(sheet).not.toContainText('Back to the list');
      await shot('sheet-list');
      await page.keyboard.press('Escape');
      await expect(sheet).toBeHidden();
      await expect(page).toHaveURL(/\/documents\/library/);

      await page.keyboard.press('j');
      await expect(first).toBeFocused();
      await page.keyboard.press('j');
      await expect(second).toBeFocused();
      await page.keyboard.press('k');
      await expect(first).toBeFocused();

      const chooser = page.waitForEvent('filechooser');
      await page.keyboard.press('u');
      await chooser;

      await page.keyboard.press('Enter');
      await expect(page.getByRole('heading', { name: nameA, exact: true })).toBeVisible();

      // The document: "?" shows its keys, the arrows step, Ctrl+S saves from a field, Esc goes back.
      await page.keyboard.press('Shift+?');
      await expect(sheet).toContainText('Back to the list');
      await expect(sheet).not.toContainText('Search the documents');
      await shot('sheet-detail');
      await page.keyboard.press('Escape');
      await expect(sheet).toBeHidden();
      await expect(page.getByRole('heading', { name: nameA, exact: true })).toBeVisible();

      const nextButton = page.getByRole('button', { name: 'Next document' });
      await expect(nextButton).toHaveAttribute('aria-keyshortcuts', 'ArrowRight');
      await expect(nextButton).toBeEnabled();
      await page.keyboard.press('ArrowRight');
      await expect(page.getByRole('heading', { name: nameB, exact: true })).toBeVisible();
      await expect(page.getByRole('button', { name: 'Previous document' })).toBeEnabled();
      await page.keyboard.press('ArrowLeft');
      await expect(page.getByRole('heading', { name: nameA, exact: true })).toBeVisible();

      const date = page.getByRole('textbox', { name: 'Document date' });
      await date.fill('2026-12-05');
      await date.press('Control+s');
      await expect
        .poll(async () => {
          const detail = await api<LiveRow>(
            page,
            'GET',
            `/api/documents/${encodeURIComponent(docA.id)}`,
          );
          return detail.values.find((v) => v.field === 'document_date')?.value_key;
        })
        .toBe('2026-12-05');

      // The save ends with a refetch, and every way out waits for it: the buttons are disabled.
      await expect(nextButton).toBeEnabled();
      await date.blur();
      await page.keyboard.press('Escape');
      await expect(page).toHaveURL(/\/documents\/library/);
    } finally {
      await cleanFiles(page, await uploadSources(page, names));
    }
  });
});
