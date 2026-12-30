import { createContext } from 'react';
import type { DocumentRow, FilterField } from './documentsApi';
import type { LabelNames } from './documentsModel';

/** What the cells read beside their row: the names behind label ids. */
export const DocumentsCellContext = createContext<LabelNames | null>(null);

/** The grid action a value's click sends; the grid hands it to onFilterValue. */
export const FILTER_VALUE_ACTION = 'filter-value';

export interface FilterValueEvent {
  readonly field: FilterField;
  readonly id: string;
}

/** The grid action a document's name sends; the grid hands it to onOpenDocument. */
export const OPEN_DOCUMENT_ACTION = 'open-document';

export interface OpenDocumentEvent {
  readonly id: string;
}

/** The selection, as the checkbox cells read and change it. */
export interface SelectionApi {
  readonly isSelected: (id: string) => boolean;
  readonly toggle: (row: DocumentRow) => void;
  /** How much of the current page is selected, for the header's checkbox. */
  readonly pageState: 'all' | 'some' | 'none';
  /** The filter holds more than this page: its own button says "this page". */
  readonly morePages: boolean;
  readonly togglePage: () => void;
}

export const SelectionContext = createContext<SelectionApi | null>(null);

/** While selecting, a row's values are plain text: the row is picked, and nothing in it filters. */
export const SelectingContext = createContext(false);
