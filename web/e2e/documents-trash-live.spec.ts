import { execFileSync } from 'node:child_process';
import { randomUUID } from 'node:crypto';
import { expect, test, type Page } from '@playwright/test';
import { api, DocsMCP, openedPaper } from './documentsLive';
import { auraCommand } from './support/auraCli';
import {
  cleanFiles,
  fixturePDF,
  indexed,
  indexingTimeout,
  openPaperless,
  uploadSources,
} from './paperlessFixtures';

// The trash on the live stack (Task 5 of
// docs/superpowers/plans/2026-12-04-documents-paperless-behaviours.md, spec A4):
//   1. a document deleted from its page is offered back, and the undo restores it;
//   2. deleted again, the agent's own document_search no longer finds it;
//   3. restored from the trash, the search finds it again;
//   4. with its purge date put in the past, the retention sweep purges it: the trash entry and the
//      record are gone.
// The purge date is moved through ArcadeDB's root account, and the sweep queued with
// `aura task run_now`, as an operator with the server's credentials would.
//
//   AURA_E2E_LIVE_DOCUMENTS=1 bash scripts/web_e2e_ci.sh --project=chrome --workers=1 \
//     e2e/documents-trash-live.spec.ts

interface Trashed {
  readonly record_id: string;
  readonly file_name: string;
  readonly original_key: string;
  readonly purge_after: string;
}

const arcade = process.env.ARCADEDB_URL ?? 'http://127.0.0.1:2480';

async function arcadeCommand(database: string, command: string, params: object) {
  const user = process.env.ARCADEDB_ADMIN_USER ?? 'root';
  const password = process.env.ARCADEDB_ADMIN_PASSWORD ?? process.env.ARCADEDB_PASSWORD ?? '';
  const res = await fetch(`${arcade}/api/v1/command/${database}`, {
    method: 'POST',
    headers: {
      Authorization: `Basic ${Buffer.from(`${user}:${password}`).toString('base64')}`,
      'Content-Type': 'application/json',
    },
    body: JSON.stringify({ language: 'sql', command, params }),
  });
  expect(res.status, `${command}: ${await res.clone().text()}`).toBe(200);
  return ((await res.json()) as { result: unknown[] }).result;
}

/** runRetentionSweepNow queues the nightly retention sweep for the scheduler's next tick, through
 * the operator's CLI: the sweep is a system task, which the cockpit's scheduler does not list. */
function runRetentionSweepNow(): void {
  const [program, args] = auraCommand(['task', 'list']);
  const list = execFileSync(program, args, { encoding: 'utf8' });
  const id = /^(\S+)\s+retention_sweep\s/m.exec(list)?.[1];
  expect(id, 'the retention sweep is scheduled').toBeDefined();
  const [run, runArgs] = auraCommand(['task', 'run_now', id ?? '']);
  execFileSync(run, runArgs, { encoding: 'utf8' });
}

async function trashList(page: Page): Promise<readonly Trashed[]> {
  return (await api<{ documents: readonly Trashed[] }>(page, 'GET', '/api/documents/trash'))
    .documents;
}

async function searchTitles(mcp: DocsMCP, query: string): Promise<readonly string[]> {
  return (await mcp.search({ query })).documents.map((d) => d.title);
}

test.use({ trace: 'off', video: 'off', screenshot: 'off', actionTimeout: 20_000 });
test.describe('the trash, live', () => {
  test.skip(
    process.env.AURA_E2E_LIVE_DOCUMENTS !== '1',
    'requires an explicitly selected live stack',
  );

  test('delete, undo, delete, restore from the trash, and the timed purge', async ({
    page,
  }, testInfo) => {
    test.setTimeout(12 * 60_000);
    await page.setViewportSize({ width: 1440, height: 900 });
    const run = randomUUID().replaceAll('-', '').slice(0, 12);
    const name = `cestino-${run}.pdf`;
    const token = `Sopralluogo${run}`;
    const shot = async (label: string) => {
      const path = testInfo.outputPath(`${label}.png`);
      await page.screenshot({ path, animations: 'disabled' });
      await testInfo.attach(label, { path, contentType: 'image/png' });
    };
    await openPaperless(page);
    const mcp = await DocsMCP.start();
    let sources: string[] = [];
    try {
      await page.locator('input[type=file]').setInputFiles([
        {
          name,
          mimeType: 'application/pdf',
          buffer: fixturePDF(`Verbale ${token} della pompa P7 in reparto tre`),
        },
      ]);
      const doc = await indexed(page, name);
      sources = await uploadSources(page, [name]);
      await expect
        .poll(() => searchTitles(mcp, token), { timeout: indexingTimeout, intervals: [2_000] })
        .toContain(name);

      // 1. Delete from the page; the undo puts it back.
      await page.goto(`/documents/document/${encodeURIComponent(doc.id)}`);
      await expect(openedPaper(page, name)).toBeVisible();
      await page.getByRole('button', { name: 'Move to trash' }).click();
      const toast = page.getByRole('status').filter({ hasText: 'moved to the trash' });
      await expect(toast).toContainText(`“${name}” moved to the trash.`);
      await expect(page).toHaveURL(/\/documents\/library/);
      await shot('undo-toast');
      await toast.getByRole('button', { name: 'Undo' }).click();
      await expect(page.getByRole('status').filter({ hasText: 'is back' })).toBeVisible();
      expect(await trashList(page)).not.toContainEqual(
        expect.objectContaining({ file_name: name }),
      );
      const back = await indexed(page, name);
      expect(back.id).toBe(doc.id);

      // 2. Delete again: out of the agent's search, into the trash.
      // The ingest may still be taking the first delete in, and the restore after it: for a moment
      // the document is not there, and the page says to load it again.
      await expect(async () => {
        await page.goto(`/documents/document/${encodeURIComponent(doc.id)}`);
        await page.getByRole('button', { name: 'Move to trash' }).click({ timeout: 5_000 });
        await expect(toast).toBeVisible();
      }).toPass({ timeout: indexingTimeout });
      await expect
        .poll(() => searchTitles(mcp, token), { timeout: indexingTimeout, intervals: [2_000] })
        .not.toContain(name);
      const listed = await api<{ total: number }>(
        page,
        'GET',
        `/api/documents?file_type=all&search_mode=name&q=${encodeURIComponent(name)}`,
      );
      expect(listed.total, 'the library lists a trashed document').toBe(0);

      // 3. Restore from the trash view: found again.
      await page.goto('/documents/trash');
      const list = page.getByRole('list', { name: 'Trash' });
      await expect(list.getByText(name, { exact: true })).toBeVisible();
      await shot('trash-1440');
      await page.setViewportSize({ width: 390, height: 844 });
      await shot('trash-390');
      await page.setViewportSize({ width: 1440, height: 900 });
      await list.getByRole('button', { name: `Restore ${name}` }).click();
      await expect(list.getByText(name, { exact: true })).toBeHidden();
      await expect
        .poll(() => searchTitles(mcp, token), { timeout: indexingTimeout, intervals: [2_000] })
        .toContain(name);

      // 4. Trash it once more, move its purge date into the past, run the retention sweep.
      const trashed = (
        await api<{ trashed: Trashed }>(
          page,
          'POST',
          `/api/documents/${encodeURIComponent(doc.id)}/trash`,
        )
      ).trashed;
      const me = await api<{ identity_id: string }>(page, 'GET', '/api/me');
      const database = `mem_${me.identity_id.replaceAll('-', '_')}`;
      await arcadeCommand(
        database,
        'UPDATE DocumentFields SET purge_after = :past WHERE record_id = :r',
        { past: '2026-01-01T00:00:00Z', r: trashed.record_id },
      );
      runRetentionSweepNow();
      await expect
        .poll(async () => (await trashList(page)).map((t) => t.record_id), {
          timeout: 3 * 60_000,
          intervals: [3_000],
        })
        .not.toContain(trashed.record_id);
      const records = await arcadeCommand(
        database,
        'SELECT count(*) AS n FROM DocumentFields WHERE record_id = :r',
        { r: trashed.record_id },
      );
      expect(records).toEqual([{ n: 0 }]);
      sources = [];
    } finally {
      mcp.close();
      await cleanFiles(page, sources);
    }
  });
});
