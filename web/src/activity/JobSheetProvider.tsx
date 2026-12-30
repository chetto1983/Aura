import type { ReactNode } from 'react';
import type { ActivityRow } from './activityApi';
import { JobSheet } from './JobSheet';
import { JobSheetContext } from './jobSheetContext';
import { useOpenedSheet } from './useOpenedSheet';

const jobId = (row: ActivityRow) => row.id;

export function JobSheetProvider({ children }: { readonly children: ReactNode }) {
  const [job, open, close] = useOpenedSheet(jobId);
  return (
    <JobSheetContext value={open}>
      {children}
      {job === null ? null : <JobSheet key={job.id} opened={job} onClose={close} />}
    </JobSheetContext>
  );
}
