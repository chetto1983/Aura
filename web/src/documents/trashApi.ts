import { documentsBase } from './documentsApi';
import { getJSON, sendJSON } from '@/api/json';

/** The trash's client (internal/agui/documents_trash_api.go, spec A4). A deleted document waits
 * there, out of every search, until it is restored or its purge date comes. */
export interface TrashedDocument {
  readonly record_id: string;
  readonly file_name: string;
  readonly original_key: string;
  readonly trashed_at: string;
  readonly purge_after: string;
}

const trashURL = `${documentsBase}/trash`;
const entryURL = (recordId: string) => `${trashURL}/${encodeURIComponent(recordId)}`;

export async function fetchTrash(signal?: AbortSignal): Promise<readonly TrashedDocument[]> {
  return (await getJSON<{ documents: readonly TrashedDocument[] }>(trashURL, signal)).documents;
}

export async function trashDocument(id: string): Promise<TrashedDocument> {
  const url = `${documentsBase}/${encodeURIComponent(id)}/trash`;
  return (await sendJSON<{ trashed: TrashedDocument }>('POST', url)).trashed;
}

/** restoreDocument puts a trashed document back under its old key; the library shows it again
 * once the ingest has indexed it. */
export async function restoreDocument(recordId: string): Promise<void> {
  await sendJSON('POST', `${entryURL(recordId)}/restore`);
}

export async function purgeDocument(recordId: string): Promise<void> {
  await sendJSON('DELETE', entryURL(recordId));
}
