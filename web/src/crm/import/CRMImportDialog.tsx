import { useRef, useState, type ChangeEvent } from 'react';
import { useQueryClient } from '@tanstack/react-query';
import { Upload } from 'lucide-react';
import { useTranslation } from 'react-i18next';
import type { CRMEntity, CRMSchema } from '../crmApi';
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
import { runImport, type ImportProgress, type ImportResult } from './importRunner';
import { CRMImportMapping } from './CRMImportMapping';
import { CRMImportSummary } from './CRMImportSummary';
import { Button } from '@/components/ui/button';
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from '@/components/ui/dialog';
import { Input } from '@/components/ui/input';
import { Label } from '@/components/ui/label';

type Step =
  | { readonly step: 'file'; readonly error: string }
  | { readonly step: 'map' }
  | { readonly step: 'run'; readonly progress: ImportProgress }
  | { readonly step: 'done'; readonly result: ImportResult };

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
  const client = useQueryClient();
  const [open, setOpen] = useState(false);
  const [step, setStep] = useState<Step>({ step: 'file', error: '' });
  const [file, setFile] = useState<FileState | null>(null);
  const abort = useRef<AbortController | null>(null);
  const rows = file === null ? [] : importRows(file.csv, file.mapping, entity, schema);
  const ready = rows.filter((row) => row.problems.length === 0).length;

  function reset(next: boolean) {
    abort.current?.abort();
    abort.current = null;
    setOpen(next);
    setStep({ step: 'file', error: '' });
    setFile(null);
  }

  async function choose(event: ChangeEvent<HTMLInputElement>) {
    const chosen = event.target.files?.[0];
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

  async function start() {
    const controller = new AbortController();
    abort.current = controller;
    setStep({ step: 'run', progress: { done: 0, total: rows.length, waiting: 0 } });
    const result = await runImport(entity, rows, {
      signal: controller.signal,
      onProgress: (progress) => {
        setStep({ step: 'run', progress });
      },
    });
    // Closed while running: the dialog was reset, and this run's summary has nowhere to go.
    if (abort.current !== controller) return;
    abort.current = null;
    // The rows changed the lists, the records and the counts on the records they link to.
    void client.invalidateQueries({ queryKey: ['crm'] });
    setStep({ step: 'done', result });
  }

  const entityName = t(`crm.tabs.${entity}`).toLowerCase();
  return (
    <>
      <Button
        type="button"
        size="sm"
        variant="outline"
        onClick={() => {
          setOpen(true);
        }}
      >
        <Upload aria-hidden="true" />
        {t('crm.import.label')}
      </Button>
      <Dialog open={open} onOpenChange={reset}>
        <DialogContent className="max-w-3xl">
          <DialogHeader>
            <DialogTitle>{t('crm.import.title', { entity: entityName })}</DialogTitle>
            <DialogDescription>{t(`crm.import.fileHint.${entity}`)}</DialogDescription>
          </DialogHeader>
          {step.step === 'file' && (
            <div className="flex flex-col gap-2">
              <Label htmlFor="crm-import-file">{t('crm.import.file')}</Label>
              <Input
                id="crm-import-file"
                type="file"
                accept=".csv,text/csv"
                onChange={(event) => {
                  void choose(event);
                }}
              />
              {step.error !== '' && (
                <p role="alert" className="text-sm text-danger">
                  {step.error}
                </p>
              )}
            </div>
          )}
          {step.step === 'map' && file !== null && (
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
                    void start();
                  }}
                >
                  {t('crm.import.start', { count: ready })}
                </Button>
              </DialogFooter>
            </>
          )}
          {step.step === 'run' && (
            <div className="flex flex-col gap-3">
              <progress
                className="h-2 w-full"
                max={step.progress.total}
                value={step.progress.done}
                aria-label={t('crm.import.running', {
                  done: step.progress.done,
                  total: step.progress.total,
                })}
              />
              <p role="status" className="text-sm text-text">
                {t('crm.import.running', { done: step.progress.done, total: step.progress.total })}
                {step.progress.waiting > 0 &&
                  ` · ${t('crm.import.waiting', { seconds: step.progress.waiting })}`}
              </p>
              <DialogFooter>
                <Button
                  type="button"
                  variant="outline"
                  onClick={() => {
                    abort.current?.abort();
                  }}
                >
                  {t('crm.import.cancel')}
                </Button>
              </DialogFooter>
            </div>
          )}
          {step.step === 'done' && file !== null && (
            <>
              <CRMImportSummary
                result={step.result}
                rows={rows}
                csv={file.csv}
                fileName={file.name}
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
