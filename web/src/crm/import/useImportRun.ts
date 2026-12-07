import { useRef, useState } from 'react';
import { useQueryClient } from '@tanstack/react-query';
import type { CRMEntity } from '../crmApi';
import type { ImportRow } from './csvImport';
import { runImport, type ImportProgress, type ImportResult } from './importRunner';

export type ImportRun =
  | { readonly state: 'idle' }
  | { readonly state: 'run'; readonly progress: ImportProgress }
  | { readonly state: 'done'; readonly result: ImportResult };

/** An import's run, shared by the file and the address book: start it, stop it, forget it. */
export function useImportRun(entity: CRMEntity) {
  const client = useQueryClient();
  const [run, setRun] = useState<ImportRun>({ state: 'idle' });
  const abort = useRef<AbortController | null>(null);

  async function start(rows: readonly ImportRow[]) {
    const controller = new AbortController();
    abort.current = controller;
    setRun({ state: 'run', progress: { done: 0, total: rows.length, waiting: 0 } });
    const result = await runImport(entity, rows, {
      signal: controller.signal,
      onProgress: (progress) => {
        setRun({ state: 'run', progress });
      },
    });
    // Closed while running: the dialog was reset, and this run's summary has nowhere to go.
    if (abort.current !== controller) return;
    abort.current = null;
    // The rows changed the lists, the records and the counts on the records they link to.
    void client.invalidateQueries({ queryKey: ['crm'] });
    setRun({ state: 'done', result });
  }

  return {
    run,
    start,
    stop: () => {
      abort.current?.abort();
    },
    reset: () => {
      abort.current?.abort();
      abort.current = null;
      setRun({ state: 'idle' });
    },
  };
}
