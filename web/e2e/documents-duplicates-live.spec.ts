import { randomUUID } from 'node:crypto';
import { expect, test, type Page, type TestInfo } from '@playwright/test';
import { api, type LiveRow } from './documentsLive';
import {
  cleanFiles,
  fixturePDF,
  indexed,
  indexingTimeout,
  openPaperless,
  uploadSources,
} from './paperlessFixtures';

// The duplicates of a document on the live stack (Task 1 of
// docs/superpowers/plans/2026-12-04-documents-paperless-behaviours.md): the same bytes uploaded
// under a second name warn in the upload queue once indexed, each detail links the other, and the
// Duplicates toggle keeps exactly the two. Every file the run uploads is deleted at its end.
//
//   AURA_E2E_LIVE_DOCUMENTS=1 bash scripts/web_e2e_ci.sh --project=chrome --workers=1 \
//     e2e/documents-duplicates-live.spec.ts

/** The list's row with the hash ingest recorded (docfields.DocumentRow). */
type Hashed = LiveRow & { readonly raw_sha256?: string };

async function shot(page: Page, testInfo: TestInfo, name: string): Promise<void> {
  const path = testInfo.outputPath(`${name}.png`);
  await page.screenshot({ path, animations: 'disabled' });
  await testInfo.attach(name, { path, contentType: 'image/png' });
}

/** One upload in the queue, by its own name paragraph: a text match would also find the other
 * copy's item, whose warning links this name. */
function queueItem(page: Page, name: string) {
  return page.getByRole('listitem').filter({
    has: page.locator('p').filter({ hasText: new RegExp(`^${name.replaceAll('.', '\\.')}$`) }),
  });
}

test.use({ trace: 'off', video: 'off', screenshot: 'off', actionTimeout: 20_000 });
test.describe('the duplicates of a document, live', () => {
  test.skip(
    process.env.AURA_E2E_LIVE_DOCUMENTS !== '1',
    'requires an explicitly selected live stack',
  );
  test.describe.configure({ mode: 'serial' });

  for (const width of [1440, 390]) {
    test(`a second upload of the same bytes is named as a duplicate at ${String(width)}px`, async ({
      page,
    }, testInfo) => {
      test.setTimeout(6 * 60_000);
      await page.setViewportSize({ width, height: 900 });
      const run = randomUUID().replaceAll('-', '');
      const token = `DuplicateAcceptance${run}`;
      const original = `dup-${run}.pdf`;
      const copy = `dup-${run}-copia.pdf`;
      const bytes = fixturePDF(`Invoice ${token} total 120 EUR`);
      await openPaperless(page);
      try {
        await page
          .locator('input[type=file]')
          .setInputFiles([{ name: original, mimeType: 'application/pdf', buffer: bytes }]);
        const first = await indexed(page, original);
        await page
          .locator('input[type=file]')
          .setInputFiles([{ name: copy, mimeType: 'application/pdf', buffer: bytes }]);
        const queued = queueItem(page, copy);
        await expect(queued.getByRole('status')).toHaveText('Indexed', {
          timeout: indexingTimeout,
        });
        const warning = queued.getByRole('alert');
        await expect(warning).toContainText('The same bytes are already in the archive as:');
        await expect(warning.getByRole('link', { name: original, exact: true })).toBeVisible();
        // Only the most recent copy warns, also once the first one's detail is read afresh.
        await page.reload();
        await expect(warning.getByRole('link', { name: original, exact: true })).toBeVisible();
        await expect(queueItem(page, original).getByRole('status')).toHaveText('Indexed');
        await expect(queueItem(page, original).getByRole('alert')).toHaveCount(0);
        await shot(page, testInfo, `queue-${String(width)}`);
        const second = await indexed(page, copy);
        const hashes = [first, second].map((row) => (row as Hashed).raw_sha256);
        expect(hashes[0]).toMatch(/^[0-9a-f]{64}$/);
        expect(hashes[1]).toBe(hashes[0]);

        await queued.getByRole('link', { name: 'Open document' }).click();
        await expect(page.getByRole('heading', { name: copy, exact: true })).toBeVisible();
        const section = page.getByRole('region', { name: 'Duplicates' });
        await expect(section.getByRole('link')).toHaveText([original]);
        await shot(page, testInfo, `detail-${String(width)}`);
        await section.getByRole('link', { name: original, exact: true }).click();
        await expect(page.getByRole('heading', { name: original, exact: true })).toBeVisible();
        await expect(page.getByRole('region', { name: 'Duplicates' }).getByRole('link')).toHaveText(
          [copy],
        );

        const only = await api<{ rows: LiveRow[]; total: number }>(
          page,
          'GET',
          `/api/documents?file_type=all&search_mode=name&duplicates=true&q=${run}`,
        );
        expect(only.rows.map((row) => row.id).sort()).toEqual([first.id, second.id].sort());
        await page.goto(`/documents/library?file_type=all&search_mode=name&q=${run}`);
        // At phone width the list's controls live in the Filters panel (DocumentsWorkspace).
        if (width === 390) await page.getByRole('button', { name: 'Filters', exact: true }).click();
        const toggle = page.getByRole('button', { name: 'Duplicates', exact: true });
        await expect(toggle).toHaveAttribute('aria-pressed', 'false');
        await toggle.click();
        await expect(toggle).toHaveAttribute('aria-pressed', 'true');
        expect(new URL(page.url()).searchParams.get('duplicates')).toBe('true');
        for (const name of [original, copy]) {
          await expect(page.getByRole('button', { name, exact: true })).toBeVisible();
        }
        await shot(page, testInfo, `library-${String(width)}`);
      } finally {
        await cleanFiles(page, await uploadSources(page, [original, copy]));
      }
    });
  }
});
