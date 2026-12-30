import { fetchDocumentPlace, type DocumentsPageRequest } from './documentsApi';
import type { DocumentQuery } from './documentRoute';

export interface DocumentNeighbor {
  readonly id: string;
  readonly offset: number;
}
export interface DocumentNeighbors {
  /** From zero, over the whole list; absent when the list does not hold the document. */
  readonly position?: number | undefined;
  readonly previous?: DocumentNeighbor | undefined;
  readonly next?: DocumentNeighbor | undefined;
}

/** fetchNeighbors asks the server where the document stands in the list its address names, and
 * gives each neighbour the page that holds it, stepping by the limit from the address's page. An
 * answer it cannot place throws: it is never read as the end of the list. */
export async function fetchNeighbors(
  id: string,
  query: DocumentQuery,
  signal: AbortSignal,
): Promise<DocumentNeighbors> {
  const { filter, page } = query;
  const { position, previous, next } = await fetchDocumentPlace(id, filter, page, signal);
  if (position === undefined && previous === undefined && next === undefined) return {};
  if (position === undefined || !Number.isSafeInteger(position) || position < 0) {
    throw new Error('the library answered a place it cannot have');
  }
  const neighbor = (neighborId: string | undefined, at: number) =>
    neighborId === undefined ? undefined : { id: neighborId, offset: pageOf(at, page) };
  return {
    position,
    previous: neighbor(previous, position - 1),
    next: neighbor(next, position + 1),
  };
}

function pageOf(position: number, { offset, limit }: DocumentsPageRequest): number {
  return Math.max(0, offset + Math.floor((position - offset) / limit) * limit);
}
