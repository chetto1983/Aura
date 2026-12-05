import type { CRMEntity, CRMFilter, CRMSchema } from './crmApi';

/**
 * The list's sort and filters, Atomic CRM's (contacts/ContactListFilter.tsx at 3db4d5b) mapped
 * onto what Relaticle 3.14.1 filters and sorts on, measured 2026-12-05 through /api/crm:
 * `updated_at` stands for Atomic's `last_seen`, and each toggle field of the schema (a company's
 * ICP) is a filter of its own. Atomic's status, tags and account manager have no counterpart.
 */

/** The sorts a list offers, the first being its default: contacts by last activity, as Atomic
 * opens them, companies by name. */
export const SORTS: Readonly<Record<CRMEntity, readonly string[]>> = {
  people: ['-updated_at', 'name', '-name', '-created_at'],
  companies: ['name', '-name', '-updated_at', '-created_at'],
  opportunities: ['-updated_at', 'name', '-created_at'],
};

export const ACTIVITY_RANGES = [
  'today',
  'thisWeek',
  'beforeThisWeek',
  'beforeThisMonth',
  'beforeLastMonth',
] as const;

export type ActivityRange = (typeof ACTIVITY_RANGES)[number];

/** The list's chosen filters: one last-activity range and the toggle fields switched on. */
export interface CRMListFilters {
  readonly activity: ActivityRange | null;
  readonly toggles: readonly string[];
}

export const NO_FILTERS: CRMListFilters = { activity: null, toggles: [] };

function startOfDay(now: Date): Date {
  return new Date(now.getFullYear(), now.getMonth(), now.getDate());
}

/** Monday, as an Italian calendar starts the week. */
function startOfWeek(now: Date): Date {
  const day = startOfDay(now);
  day.setDate(day.getDate() - ((day.getDay() + 6) % 7));
  return day;
}

function startOfMonth(now: Date, monthsBack = 0): Date {
  return new Date(now.getFullYear(), now.getMonth() - monthsBack, 1);
}

/** The condition on `updated_at` a range names, its bound being local midnight. */
export function activityCondition(range: ActivityRange, now: Date): CRMFilter {
  const bound = {
    today: ['$gte', startOfDay(now)],
    thisWeek: ['$gte', startOfWeek(now)],
    beforeThisWeek: ['$lt', startOfWeek(now)],
    beforeThisMonth: ['$lt', startOfMonth(now)],
    beforeLastMonth: ['$lt', startOfMonth(now, 1)],
  } as const satisfies Record<ActivityRange, readonly [string, Date]>;
  const [operator, date] = bound[range];
  return { updated_at: { [operator]: date.toISOString() } };
}

/** The schema's toggle fields, each a filter the sidebar offers. */
export function toggleFields(
  schema: CRMSchema | undefined,
): readonly (readonly [string, string])[] {
  return Object.entries(schema?.custom_fields ?? {})
    .filter(([, field]) => field.type === 'toggle')
    .map(([code, field]) => [code, field.name] as const);
}

/** The filter the list sends: null when nothing is chosen, one condition alone, or all of them
 * under `$and`. */
export function listFilter(filters: CRMListFilters, now: Date): CRMFilter | null {
  const conditions: CRMFilter[] = filters.toggles.map((code) => ({
    custom_fields: { [code]: { $eq: true } },
  }));
  if (filters.activity !== null) conditions.push(activityCondition(filters.activity, now));
  if (conditions.length === 0) return null;
  return conditions.length === 1 ? (conditions[0] ?? null) : { $and: conditions };
}

export function hasFilters(filters: CRMListFilters): boolean {
  return filters.activity !== null || filters.toggles.length > 0;
}
