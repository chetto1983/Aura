import { Download } from 'lucide-react';
import { useTranslation } from 'react-i18next';
import type { CRMEntity } from '../crmApi';
import { csvSeparator, csvText, downloadCSV } from '../crmExport';
import { localDay } from '../crmModel';
import { problemText, type ImportRow, type ParsedCSV } from './csvImport';
import type { ImportResult, RowOutcome } from './importRunner';
import { Button } from '@/components/ui/button';

/** Failed rows listed in the dialog; the file holds them all. */
const SHOWN_FAILURES = 10;

interface Props {
  /** What was imported: a reason that tells how to fix a row names the field it takes. */
  readonly entity: CRMEntity;
  readonly result: ImportResult;
  readonly rows: readonly ImportRow[];
  /** The file the rows came from: failures are named by line, and given back as a file. Without
   * one (the address book) each failure is named by its contact. */
  readonly file?: { readonly csv: ParsedCSV; readonly name: string };
}

/** The rows not imported, each with why, as a file to fix and import again. */
function downloadFailedRows(file: {
  readonly header: readonly string[];
  readonly lines: readonly (readonly string[])[];
  readonly fileName: string;
  readonly language: string;
}) {
  downloadCSV(
    `${file.fileName}-${localDay(Date.now())}.csv`,
    csvText([file.header, ...file.lines], csvSeparator(file.language)),
  );
}

/** How the import went, and the rows it did not import as a file to fix and import again. */
export function CRMImportSummary({ entity, result, rows, file }: Props) {
  const { t, i18n } = useTranslation();
  const byLine = new Map(rows.map((row) => [row.line, row]));
  const count = (status: RowOutcome['status']) =>
    result.outcomes.filter((outcome) => outcome.status === status).length;
  const failures = result.outcomes.filter((outcome) => outcome.status === 'failed');
  const reason = (outcome: RowOutcome): string => {
    if (outcome.status !== 'failed') return '';
    if (outcome.code === 'problems')
      return problemText(byLine.get(outcome.line)?.problems ?? [], t);
    // The import's own reasons and Relaticle's duplicates read in the person's language; any other
    // refusal keeps Relaticle's sentence, already in the workspace's.
    return t(`crm.import.reasons.${outcome.code}`, {
      context: entity,
      value: outcome.message,
      defaultValue: outcome.message === '' ? outcome.code : outcome.message,
    });
  };
  const lastLine = result.outcomes.at(-1)?.line ?? 1;
  const who = (line: number): string => {
    if (file !== undefined) return t('crm.import.line', { line });
    const name = byLine.get(line)?.name ?? '';
    return name === '' ? t('crm.addressBook.unnamed') : name;
  };

  return (
    <div className="flex flex-col gap-3 text-sm">
      <ul role="status" className="flex flex-wrap gap-x-6 gap-y-1 font-medium text-text">
        <li>{t('crm.import.created', { count: count('created') })}</li>
        <li>{t('crm.import.updated', { count: count('updated') })}</li>
        <li>{t('crm.import.failed', { count: failures.length })}</li>
        {result.companiesCreated > 0 && (
          <li>{t('crm.import.companiesCreated', { count: result.companiesCreated })}</li>
        )}
      </ul>
      {result.cancelled && (
        <p className="text-text-muted">{t('crm.import.cancelled', { line: lastLine })}</p>
      )}
      {failures.length > 0 && (
        <>
          <ul className="max-h-48 list-disc overflow-auto pl-5 text-text-muted">
            {failures.slice(0, SHOWN_FAILURES).map((outcome) => (
              <li key={outcome.line}>
                {who(outcome.line)}: {reason(outcome)}
              </li>
            ))}
          </ul>
          {file !== undefined && (
            <Button
              type="button"
              size="sm"
              variant="outline"
              className="self-start"
              onClick={() => {
                downloadFailedRows({
                  header: [...file.csv.headers, t('crm.import.error')],
                  lines: failures.map((outcome) => [
                    ...(byLine.get(outcome.line)?.cells ?? []),
                    reason(outcome),
                  ]),
                  fileName: `${file.name.replace(/\.csv$/i, '')}-${t('crm.import.failedFileName')}`,
                  language: i18n.language,
                });
              }}
            >
              <Download aria-hidden="true" />
              {t('crm.import.failedFile')}
            </Button>
          )}
        </>
      )}
    </div>
  );
}
