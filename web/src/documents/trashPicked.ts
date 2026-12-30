import { fetchDocuments, type DocumentsFilter } from './documentsApi';
import { trashDocument, type TrashedDocument } from './trashApi';

/** What moving documents to the trash came to: those that went, which an undo brings back, and how
 * many stayed. */
export interface TrashOutcome {
  readonly moved: readonly TrashedDocument[];
  readonly failed: number;
  /** The filter no longer held what the person was counting: nothing was moved. */
  readonly changed?: boolean;
}

/** idsInFilter reads every document of a filter's result, a page at a time: the server caps a page
 * below a large result. */
export async function idsInFilter(filter: DocumentsFilter): Promise<readonly string[]> {
  const ids = new Set<string>();
  for (let offset = 0; ;) {
    const page = await fetchDocuments(filter, { sort: '', offset, limit: 100 }, 'total');
    for (const row of page.rows) ids.add(row.id);
    offset += page.rows.length;
    if (page.rows.length === 0 || offset >= (page.total ?? 0)) return [...ids];
  }
}

/** trashEach moves them one after another, so one that cannot go does not stop the rest. */
export async function trashEach(ids: readonly string[]): Promise<TrashOutcome> {
  const moved: TrashedDocument[] = [];
  for (const id of ids) {
    try {
      moved.push(await trashDocument(id));
    } catch {
      // Counted below: the person is told how many stayed.
    }
  }
  return { moved, failed: ids.length - moved.length };
}
