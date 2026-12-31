import { randomUUID } from 'node:crypto';
import { expect, type Page } from '@playwright/test';
import { gotoAuthenticated } from './auth';
import { api, type LiveRow } from './documentsLive';
import { sameOriginFetch } from './live';

export const indexingTimeout = 180_000;

export function fixturePDF(text: string): Buffer {
  const stream = `BT /F1 12 Tf 20 100 Td (${text}) Tj ET\n`;
  const objects = [
    '<</Type/Catalog/Pages 2 0 R>>',
    '<</Type/Pages/Kids[3 0 R]/Count 1>>',
    '<</Type/Page/Parent 2 0 R/MediaBox[0 0 600 200]/Resources<</Font<</F1 4 0 R>>>>/Contents 5 0 R>>',
    '<</Type/Font/Subtype/Type1/BaseFont/Helvetica>>',
    `<</Length ${String(stream.length)}>>\nstream\n${stream}endstream`,
  ];
  let pdf = '%PDF-1.4\n';
  const offsets = [0];
  objects.forEach((object, i) => {
    offsets.push(Buffer.byteLength(pdf));
    pdf += `${String(i + 1)} 0 obj\n${object}\nendobj\n`;
  });
  const xref = Buffer.byteLength(pdf);
  pdf += 'xref\n0 6\n0000000000 65535 f \n';
  pdf += offsets
    .slice(1)
    .map((offset) => `${String(offset).padStart(10, '0')} 00000 n \n`)
    .join('');
  pdf += `trailer\n<</Root 1 0 R/Size 6>>\nstartxref\n${String(xref)}\n%%EOF\n`;
  return Buffer.from(pdf);
}

export function fixtureWAV(): Buffer {
  const rate = 16_000;
  const wav = Buffer.alloc(44 + rate * 2);
  wav.write('RIFF', 0);
  wav.writeUInt32LE(wav.length - 8, 4);
  wav.write('WAVEfmt ', 8);
  wav.writeUInt32LE(16, 16);
  wav.writeUInt16LE(1, 20);
  wav.writeUInt16LE(1, 22);
  wav.writeUInt32LE(rate, 24);
  wav.writeUInt32LE(rate * 2, 28);
  wav.writeUInt16LE(2, 32);
  wav.writeUInt16LE(16, 34);
  wav.write('data', 36);
  wav.writeUInt32LE(rate * 2, 40);
  // Each run gets distinct bytes even when the index deduplicates identical files.
  const frequency = 300 + parseInt(randomUUID().slice(0, 4), 16) / 100;
  for (let i = 0; i < rate; i++) {
    wav.writeInt16LE(Math.round(Math.sin((i * frequency * 2 * Math.PI) / rate) * 3000), 44 + i * 2);
  }
  return wav;
}

export async function openPaperless(page: Page): Promise<void> {
  await page.addInitScript(() => {
    localStorage.setItem('aura.language', 'en');
  });
  await gotoAuthenticated(page, '/documents');
  await expect(page.getByRole('button', { name: 'Upload', exact: true })).toBeVisible();
}

/** The row of a file being taken in, by the cross that takes that file off the list. */
export function incomingRow(page: Page, name: string) {
  return page
    .getByRole('region', { name: 'Just uploaded', exact: true })
    .getByRole('listitem')
    .filter({ has: page.getByRole('button', { name: `Dismiss: ${name}`, exact: true }) });
}

export interface Uploaded extends LiveRow {
  readonly file_type: string;
}

export async function indexed(page: Page, fileName: string): Promise<Uploaded> {
  let found: Uploaded | undefined;
  await expect
    .poll(
      async () => {
        const result = await api<{ rows: Uploaded[] }>(
          page,
          'GET',
          `/api/documents?file_type=all&search_mode=name&q=${encodeURIComponent(fileName)}`,
        );
        found = result.rows.find((row) => row.file_name === fileName);
        return found !== undefined;
      },
      { timeout: indexingTimeout, intervals: [2000] },
    )
    .toBe(true);
  if (!found) throw new Error(`Not indexed: ${fileName}`);
  return found;
}

export async function cleanFiles(page: Page, sources: readonly string[]): Promise<void> {
  // A run that failed half way may have left a file in the trash rather than under its key.
  const purged = await purgeTrashed(page, sources);
  const present = sources.filter((source) => !purged.includes(bareKey(source)));
  if (present.length > 0) {
    const result = await sameOriginFetch(page, '/api/filemanager/files', {
      method: 'DELETE',
      body: JSON.stringify({ ids: present.map((source) => `/${source}`) }),
    });
    expect(result.status, 'delete only the exact synthetic source keys').toBe(200);
    await purgeTrashed(page, present);
  }
  // The list lets them go a moment later: the next spec would see its total change under it.
  for (const source of sources) {
    const key = bareKey(source);
    const name = key.slice(key.lastIndexOf('/') + 1);
    await expect
      .poll(async () => (await listedKeys(page, name)).includes(key), {
        timeout: indexingTimeout,
        message: `${name} leaves the list`,
      })
      .toBe(false);
  }
}

/** listedKeys are the keys of the indexed files of any kind with exactly that name. */
async function listedKeys(page: Page, fileName: string): Promise<string[]> {
  const { rows } = await api<{ rows: readonly LiveRow[] }>(
    page,
    'GET',
    `/api/documents?file_type=all&search_mode=name&limit=50&q=${encodeURIComponent(fileName)}`,
  );
  return rows.filter((row) => row.file_name === fileName).map((row) => bareKey(row.source_key));
}

const bareKey = (source: string) => source.replace(/^\/+|\/+$/g, '');

/** purgeTrashed empties the trash of what a run deleted, and returns the original keys it
 * purged: the file manager's delete moves a document there, and a run leaves nothing behind. A
 * source names a file or a whole folder. */
export async function purgeTrashed(page: Page, sources: readonly string[]): Promise<string[]> {
  if (sources.length === 0) return [];
  const listed = await sameOriginFetch(page, '/api/documents/trash');
  expect(listed.status, 'list the trash').toBe(200);
  const { documents } = JSON.parse(listed.text) as {
    documents: readonly { record_id: string; original_key: string }[];
  };
  const keys = sources.map(bareKey);
  const ours = documents.filter((doc) =>
    keys.some((key) => doc.original_key === key || doc.original_key.startsWith(`${key}/`)),
  );
  for (const doc of ours) {
    const purged = await sameOriginFetch(
      page,
      `/api/documents/trash/${encodeURIComponent(doc.record_id)}`,
      { method: 'DELETE' },
    );
    expect(purged.status, `purge ${doc.original_key}`).toBe(200);
  }
  return ours.map((doc) => doc.original_key);
}

/** uploadSources are the keys the named uploads were given: from the page's own queue, which holds a
 * file before it is indexed, and from the index, because the queue lets a file go once it is
 * opened. */
export async function uploadSources(page: Page, names: readonly string[]): Promise<string[]> {
  const queued = await page.evaluate(
    (wanted) => {
      const sources: string[] = [];
      for (const key of Object.keys(sessionStorage)) {
        if (!key.startsWith('aura.documents.uploads.v1.')) continue;
        const items = JSON.parse(sessionStorage.getItem(key) ?? '[]') as {
          name: string;
          sourceKey?: string;
        }[];
        sources.push(
          ...items.flatMap((item) =>
            wanted.includes(item.name) && item.sourceKey ? [item.sourceKey] : [],
          ),
        );
      }
      return sources;
    },
    [...names],
  );
  const listed = await Promise.all(names.map((name) => listedKeys(page, name)));
  const uploaded = listed.flat().filter((key) => key.startsWith('uploads/'));
  return [...new Set([...queued.map(bareKey), ...uploaded])];
}
