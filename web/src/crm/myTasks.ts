import type { CRMFilter, CRMRecord, CRMSchema } from './crmApi';

/** The names of a task's done status in the languages an installation may have been made in
 * (doneNames, internal/crm/pipeline.go): its summary leaves that option out of the tasks due,
 * and so does the cockpit. */
const DONE_NAMES: ReadonlySet<string> = new Set([
  'Done',
  'Erledigt',
  'Hecha',
  'Terminé',
  'Completata',
]);

/** The status option that marks a task done, null when the workspace has none. */
export function doneOption(schema: CRMSchema | undefined): string | null {
  const options = schema?.custom_fields.status?.options ?? [];
  return options.find((option) => DONE_NAMES.has(option.label))?.id ?? null;
}

/** The tasks assigned to the person who reads, as the CRM knows them (`assigned_to_me`), less
 * the done ones. */
export function mineFilter(done: string | null): CRMFilter {
  const mine = { assigned_to_me: { $eq: true } };
  return done === null ? mine : { ...mine, custom_fields: { status: { $not_in: [done] } } };
}

export const DUE_GROUPS = ['overdue', 'today', 'week', 'later', 'none'] as const;
export type DueGroup = (typeof DUE_GROUPS)[number];

/** The day it is now in a time zone, as YYYY-MM-DD (the format en-CA writes). */
export function dayIn(timeZone: string, now: Date): string {
  return new Intl.DateTimeFormat('en-CA', {
    timeZone,
    year: 'numeric',
    month: '2-digit',
    day: '2-digit',
  }).format(now);
}

function addDays(day: string, days: number): string {
  const date = new Date(`${day}T00:00:00Z`);
  date.setUTCDate(date.getUTCDate() + days);
  return date.toISOString().slice(0, 10);
}

/** Where a task falls by its due day. The week is the CRM's own: the seven days from today
 * (internal/crm/pipeline.go). The cockpit writes a due date as a day at midnight UTC, so the day is the
 * date's first ten characters. */
export function dueGroup(due: unknown, today: string): DueGroup {
  if (typeof due !== 'string' || due === '') return 'none';
  const day = due.slice(0, 10);
  if (day < today) return 'overdue';
  if (day === today) return 'today';
  return day < addDays(today, 7) ? 'week' : 'later';
}

/** The tasks by due group, each group in the order the tasks came (the CRM's, by due date). */
export function groupByDue(tasks: readonly CRMRecord[], today: string): Map<DueGroup, CRMRecord[]> {
  const groups = new Map<DueGroup, CRMRecord[]>();
  for (const task of tasks) {
    const group = dueGroup(task.attributes.custom_fields.due_date, today);
    groups.set(group, [...(groups.get(group) ?? []), task]);
  }
  return groups;
}
