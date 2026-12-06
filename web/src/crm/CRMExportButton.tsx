import { useEffect, useRef, useState } from 'react';
import { Download } from 'lucide-react';
import { useTranslation } from 'react-i18next';
import {
  fetchAllRecords,
  type CRMEntity,
  type CRMFilter,
  type CRMSchema,
  type ReadProgress,
} from './crmApi';
import { crmCSV, downloadCSV } from './crmExport';
import { crmErrorText, localDay } from './crmModel';
import { ToolLabel } from './ToolLabel';
import { Button } from '@/components/ui/button';

interface Props {
  readonly entity: CRMEntity;
  readonly q: string;
  readonly sort: string;
  readonly filter: CRMFilter | null;
  readonly schema: CRMSchema | undefined;
}

/** The file a tab's export is saved as: the tab's name and the day. */
function fileName(tab: string): string {
  return `${tab.toLowerCase()}-${localDay(Date.now())}.csv`;
}

type Run =
  | { readonly state: 'idle'; readonly note: string }
  | { readonly state: 'run'; readonly progress: ReadProgress | null };

/** Exports the list as it is searched, filtered and sorted, every page of it, saying how far it
 * has come. A stop, or a page that fails, hands over no file: a partial export would pass for the
 * whole list. */
export function CRMExportButton({ entity, q, sort, filter, schema }: Props) {
  const { t, i18n } = useTranslation();
  const [run, setRun] = useState<Run>({ state: 'idle', note: '' });
  const abort = useRef<AbortController | null>(null);

  // Leaving the CRM stops the read: nothing would show its progress, and it would still spend the
  // calls the agent shares.
  useEffect(
    () => () => {
      abort.current?.abort();
    },
    [],
  );

  async function start() {
    const controller = new AbortController();
    abort.current = controller;
    let progress: ReadProgress | null = null;
    setRun({ state: 'run', progress });
    try {
      const items = await fetchAllRecords(
        entity,
        { q, sort, filter },
        {
          signal: controller.signal,
          onPage: (next) => {
            progress = next;
            setRun({ state: 'run', progress });
          },
        },
      );
      const csv = crmCSV(
        entity,
        items,
        schema,
        {
          name: t('crm.columns.name'),
          company: t('crm.columns.company'),
          created: t('crm.export.created'),
          updated: t('crm.export.updated'),
        },
        i18n.language,
      );
      downloadCSV(fileName(t(`crm.tabs.${entity}`)), csv);
      setRun({ state: 'idle', note: '' });
    } catch (error) {
      setRun({ state: 'idle', note: failureNote(error, controller.signal, progress) });
    } finally {
      abort.current = null;
    }
  }

  function failureNote(error: unknown, signal: AbortSignal, at: ReadProgress | null): string {
    if (signal.aborted) return t('crm.export.stopped');
    const reason = crmErrorText(error, t);
    return at === null ? reason : t('crm.export.failedAt', { ...at, reason });
  }

  const note =
    run.state === 'idle'
      ? run.note
      : run.progress === null
        ? t('crm.export.starting')
        : t('crm.export.running', { ...run.progress });
  return (
    <>
      {note !== '' && (
        <span role="status" className="text-xs text-text-muted">
          {note}
        </span>
      )}
      {run.state === 'run' ? (
        <Button
          type="button"
          size="sm"
          variant="outline"
          onClick={() => {
            abort.current?.abort();
          }}
        >
          {t('crm.export.stop')}
        </Button>
      ) : (
        <Button
          type="button"
          size="sm"
          variant="outline"
          onClick={() => {
            void start();
          }}
        >
          <Download aria-hidden="true" />
          <ToolLabel>{t('crm.export.label')}</ToolLabel>
        </Button>
      )}
    </>
  );
}
