import { randomUUID } from 'node:crypto';
import { readFileSync } from 'node:fs';
import { dirname, join } from 'node:path';
import { fileURLToPath } from 'node:url';
import { expect, test } from '@playwright/test';
import { cleanFiles, indexed, openPaperless, uploadSources } from './paperlessFixtures';

// A content search's hits show where they matched, on the live stack (Task 4 of
// docs/superpowers/plans/2026-12-04-documents-paperless-behaviours.md): the supply specification
// of the fixture corpus, searched for "penale giornaliera", shows its penalties clause under its
// name with both words marked. The uploaded file is deleted at the end.
//
//   AURA_E2E_LIVE_DOCUMENTS=1 bash scripts/web_e2e_ci.sh --project=chrome --workers=1 \
//     e2e/documents-search-snippets-live.spec.ts

const FIXTURE = join(
  dirname(fileURLToPath(import.meta.url)),
  '../../scripts/fixtures/document_retrieval_eval/complex_corpus/capitolato_fornitura_linea3.pdf',
);

test.use({ trace: 'off', video: 'off', screenshot: 'off', actionTimeout: 20_000 });
test.describe('search snippets, live', () => {
  test.skip(
    process.env.AURA_E2E_LIVE_DOCUMENTS !== '1',
    'requires an explicitly selected live stack',
  );
  test.describe.configure({ mode: 'serial' });

  for (const width of [1440, 390]) {
    test(`a content hit shows its clause with the words marked at ${String(width)}px`, async ({
      page,
    }, testInfo) => {
      test.setTimeout(6 * 60_000);
      await page.setViewportSize({ width, height: 900 });
      const name = `snip-${randomUUID().replaceAll('-', '').slice(0, 12)}-capitolato.pdf`;
      await openPaperless(page);
      try {
        await page
          .locator('input[type=file]')
          .setInputFiles([{ name, mimeType: 'application/pdf', buffer: readFileSync(FIXTURE) }]);
        await indexed(page, name);
        await page.goto(
          '/documents/library?file_type=all&search_mode=content&q=penale%20giornaliera',
        );
        const open = page.getByRole('button', { name, exact: true });
        await expect(open).toBeVisible();
        const snippet = open.locator('xpath=following-sibling::p[1]');
        await expect(snippet).toContainText(/penale giornaliera/i);
        const marks = await snippet.locator('mark').allTextContents();
        expect(marks.map((mark) => mark.toLowerCase())).toEqual(
          expect.arrayContaining(['penale', 'giornaliera']),
        );
        await testInfo.attach('snippet', {
          body: (await snippet.textContent()) ?? '',
          contentType: 'text/plain',
        });
        const path = testInfo.outputPath(`snippet-${String(width)}.png`);
        await page.screenshot({ path, animations: 'disabled' });
        await testInfo.attach(`snippet-${String(width)}`, { path, contentType: 'image/png' });
      } finally {
        await cleanFiles(page, await uploadSources(page, [name]));
      }
    });
  }
});
