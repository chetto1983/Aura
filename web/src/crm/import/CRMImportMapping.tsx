import { useTranslation } from 'react-i18next';
import type { CRMEntity, CRMSchema } from '../crmApi';
import {
  COMPANY_TARGET,
  importTargets,
  NAME_TARGET,
  problemText,
  type ImportRow,
  type Mapping,
  type ParsedCSV,
} from './csvImport';
import { Select } from '@/components/ui/select';

/** Problems shown under the mapping before the import starts; the summary lists them all. */
const SHOWN_PROBLEMS = 8;

interface Props {
  readonly entity: CRMEntity;
  readonly csv: ParsedCSV;
  readonly mapping: Mapping;
  readonly schema: CRMSchema | undefined;
  readonly rows: readonly ImportRow[];
  readonly onMap: (column: number, target: string) => void;
}

/** Each column of the file beside its first value and the CRM field it is imported as, then what
 * the import will do with the rows. */
export function CRMImportMapping({ entity, csv, mapping, schema, rows, onMap }: Props) {
  const { t } = useTranslation();
  const options = [
    { value: '', label: t('crm.import.skip') },
    { value: NAME_TARGET, label: t('crm.import.name') },
    ...(entity === 'people' ? [{ value: COMPANY_TARGET, label: t('crm.import.company') }] : []),
    ...importTargets(schema).map(([code, field]) => ({ value: code, label: field.name })),
  ];
  const withProblems = rows.filter((row) => row.problems.length > 0);
  const ready = rows.length - withProblems.length;
  return (
    <div className="flex min-h-0 flex-col gap-3">
      <div className="max-h-72 overflow-auto rounded-md border border-border">
        <table className="w-full text-sm">
          <thead className="sticky top-0 bg-surface-2 text-left text-xs text-text-muted">
            <tr>
              <th className="px-3 py-2 font-medium">{t('crm.import.column')}</th>
              <th className="px-3 py-2 font-medium">{t('crm.import.sample')}</th>
              <th className="px-3 py-2 font-medium">{t('crm.import.target')}</th>
            </tr>
          </thead>
          <tbody>
            {csv.headers.map((header, column) => (
              <tr key={`${String(column)}:${header}`} className="border-t border-border">
                <td className="px-3 py-1.5 font-medium text-text">{header}</td>
                <td className="max-w-48 truncate px-3 py-1.5 text-text-muted">
                  {csv.rows[0]?.[column] ?? ''}
                </td>
                <td className="px-3 py-1.5">
                  <Select
                    size="sm"
                    aria-label={`${t('crm.import.target')}: ${header}`}
                    className="w-52"
                    value={mapping[column] ?? ''}
                    options={options}
                    onValueChange={(target) => {
                      onMap(column, target);
                    }}
                  />
                </td>
              </tr>
            ))}
          </tbody>
        </table>
      </div>
      <p role="status" className="text-sm text-text">
        {t('crm.import.ready', { count: ready })}
      </p>
      {withProblems.length > 0 && (
        <div className="text-sm text-text-muted">
          <p>{t('crm.import.withProblems', { count: withProblems.length })}</p>
          <ul className="mt-1 list-disc pl-5">
            {withProblems.slice(0, SHOWN_PROBLEMS).map((row) => (
              <li key={row.line}>
                {t('crm.import.line', { line: row.line })}: {problemText(row.problems, t)}
              </li>
            ))}
          </ul>
        </div>
      )}
    </div>
  );
}
