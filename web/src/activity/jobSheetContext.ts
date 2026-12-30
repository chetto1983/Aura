import { createContext, useContext } from 'react';
import type { ActivityRow } from './activityApi';

export const JobSheetContext = createContext<(row: ActivityRow) => void>(() => undefined);

/** The opener of a job's sheet, for a job of any chat of the person. */
export function useOpenJob(): (row: ActivityRow) => void {
  return useContext(JobSheetContext);
}
