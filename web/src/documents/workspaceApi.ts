import { documentsBase } from './documentsApi';
import { getJSON, sendJSON } from '@/api/json';

export type DocumentDisplay = 'cards' | 'table';
export interface SavedView {
  readonly id: string;
  readonly name: string;
  readonly version: 1;
  readonly query: string;
  /** A view saved before there were two views may say 'compact', which is the list. */
  readonly display: DocumentDisplay | 'compact';
  readonly pinned: boolean;
  readonly dashboard: boolean;
}

export async function fetchViews(signal?: AbortSignal): Promise<readonly SavedView[]> {
  return (await getJSON<{ views: SavedView[] }>(`${documentsBase}/views`, signal)).views;
}

export async function saveView(view: Omit<SavedView, 'id'>, id?: string): Promise<SavedView> {
  return (
    await sendJSON<{ view: SavedView }>(
      id ? 'PUT' : 'POST',
      `${documentsBase}/views${id ? `/${encodeURIComponent(id)}` : ''}`,
      view,
    )
  ).view;
}

export async function deleteView(id: string): Promise<void> {
  await sendJSON('DELETE', `${documentsBase}/views/${encodeURIComponent(id)}`);
}

export interface IngestionState {
  readonly status: string;
  readonly observed_at?: string;
  readonly in_progress: number;
  readonly finished: number;
  readonly errors: number;
}

export interface IngestionAnswer {
  readonly indexing: IngestionState | null;
  /** When the fields of a document last changed. */
  readonly fields_at?: string;
}

export function fetchIngestion(signal?: AbortSignal): Promise<IngestionAnswer> {
  return getJSON<IngestionAnswer>(`${documentsBase}/ingestion`, signal);
}

/** What the lines over the documents say. */
export interface FillState {
  /** The papers from before that are still empty. */
  readonly before: number;
  /** Papers wait and the profile names no company. */
  readonly needs_company: boolean;
}

export function fetchFill(signal?: AbortSignal): Promise<FillState> {
  return getJSON<FillState>(`${documentsBase}/fill`, signal);
}

export async function fillBefore(): Promise<void> {
  await sendJSON('POST', `${documentsBase}/fill/before`);
}

export async function dismissCompanyLine(): Promise<void> {
  await sendJSON('POST', `${documentsBase}/fill/company-line`);
}
