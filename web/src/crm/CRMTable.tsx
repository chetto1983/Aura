import { useCallback, useEffect, useMemo, useRef } from 'react';
import { Grid, Willow, WillowDark, type IApi } from '@svar-ui/react-grid';
import { Locale } from '@svar-ui/react-core';
import { useTranslation } from 'react-i18next';
import '@/styles/svarWidgets';
import { stageOf, type CRMEntity, type CRMPage } from './crmApi';
import { CRMNameCell, CRMStageCell } from './CRMCells';
import { PickCell, PickPageCell } from './CRMPick';
import { PickContext, type Picked } from './pickContext';
import { crmColumns, crmRow } from './crmModel';
import { useCRMCurrency } from './useCRMCurrency';
import { useStageColors } from './useStageColors';
import { documentsWords } from '@/documents/documentsLocale';
import { useThemeMode } from '@/theme/useThemeMode';
import { Button } from '@/components/ui/button';
import { useWideView } from '@/documents/useWideView';
import { useNow } from '@/lib/useNow';

interface Props {
  readonly entity: CRMEntity;
  readonly page: CRMPage;
  /** The schema's toggle fields, shown as a badge beside the name of a record that has one on. */
  readonly toggles: readonly (readonly [string, string])[];
  /** The codes of the schema's tag fields, whose options a record holds shown beside its name. */
  readonly tags: readonly string[];
  readonly selectedId: string | null;
  /** The records picked for a bulk action, by id, with their names. */
  readonly picked: ReadonlyMap<string, string>;
  readonly onPick: (records: readonly Picked[], on: boolean) => void;
  readonly onOpen: (id: string) => void;
  readonly onPage: (page: number) => void;
}

/** One entity's list: SVAR Grid over a page of Relaticle's records, and the pager under it. */
export function CRMTable({
  entity,
  page,
  toggles,
  tags,
  selectedId,
  picked,
  onPick,
  onOpen,
  onPage,
}: Props) {
  const { t, i18n } = useTranslation();
  const Theme = useThemeMode() === 'light' ? Willow : WillowDark;
  const now = useNow(60_000);
  const currency = useCRMCurrency(entity, 'amount');
  const stageColors = useStageColors();
  const wide = useWideView();
  const columns = useMemo(
    () => [
      { id: 'pick', header: [{ cell: PickPageCell }], cell: PickCell, width: 44, resize: false },
      ...crmColumns(entity, t, {
        nameCell: CRMNameCell,
        stageCell: CRMStageCell,
        narrow: !wide,
      }),
    ],
    [entity, t, wide],
  );
  const rows = useMemo(
    () =>
      page.items.map((record) => ({
        ...crmRow(entity, record, { language: i18n.language, currency, now, t }, toggles, tags),
        ...(entity === 'opportunities'
          ? { stage_color: stageColors.get(stageOf(record)) ?? '' }
          : {}),
      })),
    [entity, page.items, i18n.language, currency, now, t, toggles, tags, stageColors],
  );
  const openRef = useRef(onOpen);
  useEffect(() => {
    openRef.current = onOpen;
  }, [onOpen]);
  const init = useCallback((api: IApi) => {
    api.on('select-row', (event) => {
      openRef.current(String(event.id));
    });
  }, []);
  const pick = useMemo(
    () => ({
      picked,
      page: page.items.map((record) => ({ id: record.id, name: record.attributes.name })),
      onPick,
    }),
    [picked, page.items, onPick],
  );
  const pages = Math.max(1, Math.ceil(page.total / page.per_page));
  return (
    <div className="flex min-h-0 min-w-0 flex-1 flex-col">
      <div className="aura-crm-grid min-h-0 min-w-0 flex-1 [&>*]:h-full">
        <PickContext.Provider value={pick}>
          <Theme fonts={false}>
            <Locale words={documentsWords(i18n.language)}>
              <Grid
                key={entity}
                data={rows}
                columns={columns}
                init={init}
                select={true}
                sizes={{ rowHeight: entity === 'opportunities' ? 36 : 52 }}
                selectedRows={selectedId === null ? [] : [selectedId]}
              />
            </Locale>
          </Theme>
        </PickContext.Provider>
      </div>
      <footer className="flex items-center justify-between gap-3 border-t border-border px-3 py-2 text-sm text-text-muted">
        <span>{t('crm.total', { count: page.total })}</span>
        <div className="flex items-center gap-2">
          <Button
            type="button"
            size="sm"
            variant="ghost"
            disabled={page.page <= 1}
            onClick={() => {
              onPage(page.page - 1);
            }}
          >
            {t('crm.previous')}
          </Button>
          <span>
            {t('crm.page', { page: page.page })} / {pages}
          </span>
          <Button
            type="button"
            size="sm"
            variant="ghost"
            disabled={!page.has_more}
            onClick={() => {
              onPage(page.page + 1);
            }}
          >
            {t('crm.next')}
          </Button>
        </div>
      </footer>
    </div>
  );
}
