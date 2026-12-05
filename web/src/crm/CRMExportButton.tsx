import { useState } from 'react';
import { Download } from 'lucide-react';
import { useTranslation } from 'react-i18next';
import { fetchAllRecords, type CRMEntity, type CRMFilter, type CRMSchema } from './crmApi';
import { crmCSV, downloadCSV } from './crmExport';
import { crmErrorText, localDay } from './crmModel';
import { Button } from '@/components/ui/button';

interface Props {
  readonly entity: CRMEntity;
  readonly q: string;
  readonly sort: string;
  readonly filter: CRMFilter | null;
  readonly schema: CRMSchema | undefined;
}

/** Exports the list as it is searched, filtered and sorted, every page of it up to the read
 * bound, and says when the bound cut it short. */
export function CRMExportButton({ entity, q, sort, filter, schema }: Props) {
  const { t, i18n } = useTranslation();
  const [state, setState] = useState<{ busy: boolean; note: string }>({ busy: false, note: '' });
  async function run() {
    setState({ busy: true, note: '' });
    try {
      const { items, truncated } = await fetchAllRecords(entity, { q, sort, filter });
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
      downloadCSV(`${t(`crm.tabs.${entity}`).toLowerCase()}-${localDay(Date.now())}.csv`, csv);
      setState({
        busy: false,
        note: truncated ? t('crm.export.truncated', { count: items.length }) : '',
      });
    } catch (error) {
      setState({ busy: false, note: crmErrorText(error, t) });
    }
  }
  return (
    <>
      {state.note !== '' && (
        <span role="status" className="text-xs text-text-muted">
          {state.note}
        </span>
      )}
      <Button
        type="button"
        size="sm"
        variant="outline"
        disabled={state.busy}
        onClick={() => {
          void run();
        }}
      >
        <Download aria-hidden="true" />
        {t('crm.export.label')}
      </Button>
    </>
  );
}
