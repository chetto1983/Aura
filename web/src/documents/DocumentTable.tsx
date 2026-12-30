import { useCallback, useEffect, useMemo, useRef, useState, type MouseEvent } from 'react';
import { Grid, Willow, WillowDark, type IApi } from '@svar-ui/react-grid';
import { Locale } from '@svar-ui/react-core';
import { useTranslation } from 'react-i18next';
import '@/styles/svarWidgets';
import { documentsWords } from './documentsLocale';
import { documentColumns } from './documentsColumns';
import { readWidths, saveWidth } from './documentsPrefs';
import {
  DocumentsCellContext,
  SelectingContext,
  SelectionContext,
  type SelectionApi,
  type FilterValueEvent,
  type OpenDocumentEvent,
} from './documentsCellContext';
import type { CustomField, DocumentRow, FilterField } from './documentsApi';
import type { LabelNames } from './documentsModel';
import { useThemeMode } from '@/theme/useThemeMode';

interface Props {
  readonly rows: readonly DocumentRow[];
  readonly names: LabelNames;
  readonly customFields: readonly CustomField[];
  readonly shownFields: readonly string[];
  readonly selection: SelectionApi;
  readonly selecting: boolean;
  readonly sort: string;
  readonly onSort: (sort: string) => void;
  readonly onOpen: (id: string) => void;
  readonly onFilter: (field: FilterField, id: string) => void;
}
export function DocumentTable({
  rows,
  names,
  customFields,
  shownFields,
  selection,
  selecting,
  sort,
  onSort,
  onOpen,
  onFilter,
}: Props) {
  const { t, i18n } = useTranslation();
  const [widths, setWidths] = useState(readWidths);
  const Theme = useThemeMode() === 'light' ? Willow : WillowDark;
  const columns = useMemo(
    () => documentColumns(t, customFields, shownFields, true, widths, selecting),
    [t, customFields, shownFields, widths, selecting],
  );
  // The grid keeps the handlers it mounted with: the current ones are read at the click.
  const handlers = useRef({ sort, onSort, onOpen });
  useEffect(() => {
    handlers.current = { sort, onSort, onOpen };
  }, [sort, onSort, onOpen]);
  const init = useCallback((api: IApi) => {
    api.intercept('sort-rows', (event) => {
      const key = String(event.key);
      if (key === 'file_name' || key === 'document_date')
        handlers.current.onSort(handlers.current.sort === key ? `-${key}` : key);
      return false;
    });
    api.on('resize-column', (event) => {
      const width = event.width;
      if (event.inProgress === true || width === undefined) return;
      setWidths((current) => saveWidth(current, String(event.id), width));
    });
  }, []);
  const sortMarks = {
    [sort.replace(/^-/, '')]: {
      order: sort.startsWith('-') ? ('desc' as const) : ('asc' as const),
    },
  };
  // While selecting, a click anywhere on a row picks it. The name and the box do it themselves.
  const pickRow = (event: MouseEvent) => {
    if (!selecting || !(event.target instanceof Element)) return;
    if (event.target.closest('button, [role="checkbox"]')) return;
    // SVAR writes a string id with a leading ":" (measured on @svar-ui/react-grid's cells).
    const id = event.target
      .closest('[data-row-id]')
      ?.getAttribute('data-row-id')
      ?.replace(/^:/, '');
    if (id) onOpen(id);
  };
  return (
    // The keyboard picks a row by its name or its box; this only widens what a pointer can hit.
    // oxlint-disable-next-line jsx-a11y/click-events-have-key-events, jsx-a11y/no-static-element-interactions
    <div
      // SVAR sizes its table to the whole width and then adds a border: 2 px to scroll sideways.
      className="relative min-h-[min(24rem,50dvh)] flex-1 [&_.wx-table-box]:!box-border"
      onClick={pickRow}
    >
      <div className="absolute inset-0 [&>*]:h-full">
        <Theme fonts={false}>
          <Locale words={documentsWords(i18n.language)}>
            <DocumentsCellContext.Provider value={names}>
              <SelectingContext.Provider value={selecting}>
                <SelectionContext.Provider value={selection}>
                  <Grid
                    data={rows.map((row) => ({ ...row }))}
                    columns={columns}
                    sortMarks={sortMarks}
                    init={init}
                    select={false}
                    autoRowHeight={rows.some(
                      (row) => row.match !== undefined || row.unreadable !== undefined,
                    )}
                    onFilterValue={(event: FilterValueEvent) => {
                      onFilter(event.field, event.id);
                    }}
                    onOpenDocument={(event: OpenDocumentEvent) => {
                      handlers.current.onOpen(event.id);
                    }}
                  />
                </SelectionContext.Provider>
              </SelectingContext.Provider>
            </DocumentsCellContext.Provider>
          </Locale>
        </Theme>
      </div>
    </div>
  );
}
