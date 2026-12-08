import { useRef, useState } from 'react';
import { Upload } from 'lucide-react';
import { useTranslation } from 'react-i18next';
import type { CRMEntity, CRMSchema } from '../crmApi';
import { ToolButton } from '../ToolLabel';
import {
  autoMap,
  IMPORT_MAX_BYTES,
  IMPORT_MAX_ROWS,
  importRows,
  NAME_TARGET,
  parseCSV,
  type Mapping,
  type ParsedCSV,
} from './csvImport';
import { CRMImportMapping } from './CRMImportMapping';
import { CRMImportSummary } from './CRMImportSummary';
import { CRMImportProgress } from './CRMImportProgress';
import { useImportRun } from './useImportRun';
import { Button } from '@/components/ui/button';
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from '@/components/ui/dialog';

type Step = { readonly step: 'file'; readonly error: string } | { readonly step: 'map' };

interface FileState {
  readonly name: string;
  readonly csv: ParsedCSV;
  readonly mapping: Mapping;
}

interface Props {
  readonly entity: CRMEntity;
  readonly schema: CRMSchema | undefined;
}

/** Imports a CSV file: choose it, map its columns, watch the rows go, read what happened. */
export function CRMImportDialog({ entity, schema }: Props) {
  const { t } = useTranslation();
  const [open, setOpen] = useState(false);
  const [step, setStep] = useState<Step>({ step: 'file', error: '' });
  const [file, setFile] = useState<FileState | null>(null);
  const picker = useRef<HTMLInputElement>(null);
  const { run, start, stop, reset: resetRun } = useImportRun(entity);
  const rows = file === null ? [] : importRows(file.csv, file.mapping, entity, schema);
  const ready = rows.filter((row) => row.problems.length === 0).length;

  function reset(next: boolean) {
    resetRun();
    setOpen(next);
    setStep({ step: 'file', error: '' });
    setFile(null);
  }

  async function choose(chosen: File | undefined) {
    if (chosen === undefined) return;
    if (chosen.size > IMPORT_MAX_BYTES) {
      setStep({ step: 'file', error: t('crm.import.tooBig') });
      return;
    }
    let csv: ParsedCSV;
    try {
      csv = await parseCSV(await chosen.text());
    } catch {
      setStep({ step: 'file', error: t('crm.import.unreadable') });
      return;
    }
    if (csv.headers.length === 0 || csv.rows.length === 0) {
      setStep({ step: 'file', error: t('crm.import.empty') });
      return;
    }
    setFile({ name: chosen.name, csv, mapping: autoMap(csv.headers, entity, schema) });
    setStep({ step: 'map' });
  }

  const entityName = t(`crm.tabs.${entity}`).toLowerCase();
  return (
    <>
      <ToolButton
        icon={<Upload aria-hidden="true" />}
        label={t('crm.import.label')}
        onClick={() => {
          setOpen(true);
        }}
      />
      <Dialog open={open} onOpenChange={reset}>
        <DialogContent className="max-w-3xl">
          <DialogHeader>
            <DialogTitle>{t('crm.import.title', { entity: entityName })}</DialogTitle>
            <DialogDescription>{t(`crm.import.fileHint.${entity}`)}</DialogDescription>
          </DialogHeader>
          {run.state === 'idle' && step.step === 'file' && (
            <div className="flex flex-col gap-2">
              <Button
                variant="outline"
                className="gap-2 self-start"
                onClick={() => picker.current?.click()}
              >
                <Upload aria-hidden="true" className="size-4" />
                {t('crm.import.choose')}
              </Button>
              <input
                ref={picker}
                type="file"
                accept=".csv,text/csv"
                hidden
                aria-hidden="true"
                tabIndex={-1}
                aria-label={t('crm.import.file')}
                onChange={(event) => {
                  const chosen = event.target.files?.[0];
                  event.target.value = '';
                  void choose(chosen);
                }}
              />
              {step.error !== '' && (
                <p role="alert" className="text-sm text-danger">
                  {step.error}
                </p>
              )}
            </div>
          )}
          {run.state === 'idle' && step.step === 'map' && file !== null && (
            <>
              {file.csv.dropped > 0 && (
                <p className="text-sm text-text-muted">
                  {t('crm.import.dropped', { max: IMPORT_MAX_ROWS, count: file.csv.dropped })}
                </p>
              )}
              <CRMImportMapping
                entity={entity}
                csv={file.csv}
                mapping={file.mapping}
                schema={schema}
                rows={rows}
                onMap={(column, target) => {
                  setFile({
                    ...file,
                    mapping: file.mapping.map((m, i) =>
                      i === column ? target : m === target ? '' : m,
                    ),
                  });
                }}
              />
              {!file.mapping.includes(NAME_TARGET) && (
                <p role="alert" className="text-sm text-danger">
                  {t('crm.import.noName')}
                </p>
              )}
              <DialogFooter>
                <Button
                  type="button"
                  variant="ghost"
                  onClick={() => {
                    setStep({ step: 'file', error: '' });
                    setFile(null);
                  }}
                >
                  {t('crm.import.back')}
                </Button>
                <Button
                  type="button"
                  disabled={ready === 0}
                  onClick={() => {
                    void start(rows);
                  }}
                >
                  {t('crm.import.start', { count: ready })}
                </Button>
              </DialogFooter>
            </>
          )}
          {run.state === 'run' && <CRMImportProgress progress={run.progress} onStop={stop} />}
          {run.state === 'done' && file !== null && (
            <>
              <CRMImportSummary
                entity={entity}
                result={run.result}
                rows={rows}
                file={{ csv: file.csv, name: file.name }}
              />
              <DialogFooter>
                <Button
                  type="button"
                  onClick={() => {
                    reset(false);
                  }}
                >
                  {t('crm.import.done')}
                </Button>
              </DialogFooter>
            </>
          )}
        </DialogContent>
      </Dialog>
    </>
  );
}
