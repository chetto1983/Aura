import { randomUUID } from 'node:crypto';
import { expect, test } from '@playwright/test';
import { api, type LiveRow } from './documentsLive';
import { cleanFiles, fixturePDF, indexed, openPaperless, uploadSources } from './paperlessFixtures';

// Notes on a document on the live stack (Task 3 of
// docs/superpowers/plans/2026-12-04-documents-paperless-behaviours.md): a note added in the
// detail is found by the note= filter and by no plain search, shows in the history, and its
// deletion is recorded too. The uploaded file is deleted at the end.
//
//   AURA_E2E_LIVE_DOCUMENTS=1 bash scripts/web_e2e_ci.sh --project=chrome --workers=1 \
//     e2e/documents-notes-live.spec.ts

interface ListPage {
  readonly rows: readonly LiveRow[];
  readonly total: number;
}

test.use({ trace: 'off', video: 'off', screenshot: 'off', actionTimeout: 20_000 });
test.describe('notes on a document, live', () => {
  test.skip(
    process.env.AURA_E2E_LIVE_DOCUMENTS !== '1',
    'requires an explicitly selected live stack',
  );
  test.describe.configure({ mode: 'serial' });

  for (const width of [1440, 390]) {
    test(`a note is searchable through note= only, and its life is in the history at ${String(width)}px`, async ({
      page,
    }, testInfo) => {
      test.setTimeout(6 * 60_000);
      await page.setViewportSize({ width, height: 900 });
      const run = randomUUID().replaceAll('-', '').slice(0, 12);
      const name = `note-${run}.pdf`;
      const token = `Richiamo${run}`;
      const text = `${token}: richiamare Zanetti per lo sconto del 5% sull'ordine di marzo.`;
      await openPaperless(page);
      try {
        await page.locator('input[type=file]').setInputFiles([
          {
            name,
            mimeType: 'application/pdf',
            buffer: fixturePDF(`Invoice ${run} total 80 EUR`),
          },
        ]);
        const doc = await indexed(page, name);
        await page.goto(`/documents/document/${encodeURIComponent(doc.id)}`);
        await expect(page.getByRole('heading', { name, exact: true })).toBeVisible();
        await page.getByRole('tab', { name: 'Notes', exact: true }).click();
        const panel = page.getByRole('tabpanel', { name: 'Notes' });
        await panel.getByLabel('New note').fill(text);
        await panel.getByRole('button', { name: 'Add note' }).click();
        await expect(panel.getByRole('listitem').first()).toContainText(text);
        const path = testInfo.outputPath(`notes-${String(width)}.png`);
        await page.screenshot({ path, animations: 'disabled' });
        await testInfo.attach(`notes-${String(width)}`, { path, contentType: 'image/png' });

        const byNote = await api<ListPage>(
          page,
          'GET',
          `/api/documents?file_type=all&note=${token}`,
        );
        expect(byNote.rows.map((row) => row.id)).toEqual([doc.id]);
        for (const mode of ['name', 'content']) {
          const plain = await api<ListPage>(
            page,
            'GET',
            `/api/documents?file_type=all&search_mode=${mode}&q=${token}`,
          );
          expect(plain.total, `a ${mode} search matched the note`).toBe(0);
        }

        await page.getByRole('tab', { name: 'History', exact: true }).click();
        const history = page.getByRole('tabpanel', { name: 'History' }).getByRole('listitem');
        await expect(history.last()).toContainText(`Note: ${text} — set by you`);

        await page.getByRole('tab', { name: 'Notes', exact: true }).click();
        await panel.getByRole('button', { name: 'Delete the note' }).click();
        const dialog = page.getByRole('dialog', { name: 'Delete this note?' });
        await dialog.getByRole('button', { name: 'Delete the note' }).click();
        await expect(panel.getByText('No notes yet.')).toBeVisible();
        await page.getByRole('tab', { name: 'History', exact: true }).click();
        await expect(history.last()).toContainText(`Note: ${text} — removed by you`);
        const after = await api<ListPage>(
          page,
          'GET',
          `/api/documents?file_type=all&note=${token}`,
        );
        expect(after.total).toBe(0);
      } finally {
        await cleanFiles(page, await uploadSources(page, [name]));
      }
    });
  }
});
