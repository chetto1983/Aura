import { fetchDocuments, type DocumentsFilter } from './documentsApi';
import { trashDocument, type TrashedDocument } from './trashApi';

/** What moving documents to the trash came to: those that went, which an undo brings back, and how
 * many stayed. */
export interface TrashOutcome {
  readonly moved: readonly TrashedDocument[];
  readonly failed: number;
  /** The filter no longer held what the person was counting: nothing was moved. */
  readonly changed?: boolean;
  /** The person stopped the move before it reached the last one. */
  readonly stopped?: boolean;
}

/** idsInFilter reads every document of a filter's result, a page at a time: the server caps a page
 * below a large result. */
export async function idsInFilter(
  filter: DocumentsFilter,
  moved: ReadonlySet<string>,
): Promise<readonly string[]> {
  const ids = new Set<string>();
  for (let offset = 0; ;) {
    const page = await fetchDocuments(filter, { sort: '', offset, limit: 100 }, 'total');
    for (const row of page.rows) if (!moved.has(row.source_key)) ids.add(row.id);
    offset += page.rows.length;
    if (page.rows.length === 0 || offset >= (page.total ?? 0)) return [...ids];
  }
}

/** trashEach moves them one after another, so one that cannot go does not stop the rest, for as long
 * as it is still wanted. */
export async function trashEach(
  ids: readonly string[],
  wanted: () => boolean,
  onMoved: (doc: TrashedDocument) => void,
): Promise<TrashOutcome> {
  const moved: TrashedDocument[] = [];
  let failed = 0;
  for (const id of ids) {
    if (!wanted()) return { moved, failed, stopped: true };
    try {
      const doc = await trashDocument(id);
      moved.push(doc);
      onMoved(doc);
    } catch {
      // The person is told how many stayed.
      failed += 1;
    }
  }
  return { moved, failed };
}
