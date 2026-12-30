import { randomUUID } from 'node:crypto';
import { readFileSync } from 'node:fs';
import { dirname, join } from 'node:path';
import { fileURLToPath } from 'node:url';
import { expect, test } from '@playwright/test';
import { openedPaper } from './documentsLive';
import { cleanFiles, indexed, openPaperless, uploadSources } from './paperlessFixtures';

// The similar documents of a document on the live stack (Task 2 of
// docs/superpowers/plans/2026-12-04-documents-paperless-behaviours.md): four documents of the
// fixture corpus are uploaded under the run's names, and the similar documents of the FX300 packaging
// machine's manual ranks the sibling FX200 manual first, by the dense leg. Every file the run
// uploads is deleted at its end.
//
//   AURA_E2E_LIVE_DOCUMENTS=1 bash scripts/web_e2e_ci.sh --project=chrome --workers=1 \
//     e2e/documents-similar-live.spec.ts

const CORPUS = join(
  dirname(fileURLToPath(import.meta.url)),
  '../../scripts/fixtures/document_retrieval_eval/complex_corpus',
);
const FX300 = 'manuale_confezionatrice_FX300.pdf';
const FX200 = 'manuale_confezionatrice_FX200.pdf';
const FILES = [FX300, FX200, 'report_qualita_Q3_2026.pdf', 'scheda_sicurezza_detergente_DX45.pdf'];

test.use({ trace: 'off', video: 'off', screenshot: 'off', actionTimeout: 20_000 });
test.describe('the similar documents of a document, live', () => {
  test.skip(
    process.env.AURA_E2E_LIVE_DOCUMENTS !== '1',
    'requires an explicitly selected live stack',
  );

  test('the FX300 manual names the FX200 manual first', async ({ page }, testInfo) => {
    test.setTimeout(8 * 60_000);
    await page.setViewportSize({ width: 1440, height: 900 });
    const run = randomUUID().replaceAll('-', '').slice(0, 12);
    const named = FILES.map((file) => `sim-${run}-${file}`);
    const fx300 = `sim-${run}-${FX300}`;
    const fx200 = `sim-${run}-${FX200}`;
    await openPaperless(page);
    try {
      await page.locator('input[type=file]').setInputFiles(
        FILES.map((file) => ({
          name: `sim-${run}-${file}`,
          mimeType: 'application/pdf',
          buffer: readFileSync(join(CORPUS, file)),
        })),
      );
      const source = await indexed(page, fx300);
      for (const name of named.slice(1)) await indexed(page, name);
      await page.goto(`/documents/document/${encodeURIComponent(source.id)}`);
      await expect(openedPaper(page, fx300)).toBeVisible();
      await page.getByRole('button', { name: 'More', exact: true }).click();
      await page.getByRole('menuitem', { name: 'Similar documents', exact: true }).click();
      const panel = page.getByRole('dialog', { name: 'Similar documents' });
      const links = panel.getByRole('link');
      await expect(links.first()).toHaveText(fx200);
      await expect(
        panel.getByText('In order of the words they share', { exact: false }),
      ).toHaveCount(0);
      const order = await links.allTextContents();
      expect(order).not.toContain(fx300);
      await testInfo.attach('similar-order', { body: order.join('\n'), contentType: 'text/plain' });
      const path = testInfo.outputPath('similar-1440.png');
      await page.screenshot({ path, animations: 'disabled' });
      await testInfo.attach('similar-1440', { path, contentType: 'image/png' });
      await links.first().click();
      await expect(openedPaper(page, fx200)).toBeVisible();
    } finally {
      await cleanFiles(page, await uploadSources(page, named));
    }
  });
});
