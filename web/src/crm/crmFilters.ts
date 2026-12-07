import type { CRMEntity, CRMFilter, CRMOption, CRMSchema } from './crmApi';

/**
 * The list's sort and filters, Atomic CRM's (contacts/ContactListFilter.tsx at 3db4d5b) mapped
 * onto what Relaticle 3.14.1 filters and sorts on, measured 2026-12-05 through /api/crm:
 * `updated_at` stands for Atomic's `last_seen`, each toggle field of the schema (a company's
 * ICP) is a filter of its own, each choice field (a deal's stage, tags) a group of its options,
 * and "Le mie" is Atomic's account manager: a company's `accountOwner`, the one owner Relaticle
 * keeps.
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

/** The list's chosen filters: one last-activity range, the toggle fields switched on, the
 * options picked in each choice field, by the field's code, and the reader's own companies. */
export interface CRMListFilters {
  readonly activity: ActivityRange | null;
  readonly toggles: readonly string[];
  readonly choices: Readonly<Record<string, readonly string[]>>;
  readonly mine: boolean;
}

export const NO_FILTERS: CRMListFilters = { activity: null, toggles: [], choices: {}, mine: false };

/** A choice field the sidebar offers: `many` when a record holds several of its options. */
export interface ChoiceField {
  readonly code: string;
  readonly name: string;
  readonly many: boolean;
  readonly options: readonly CRMOption[];
}

/** The operator each choice type filters with, measured on Relaticle 3.14.1
 * (`CustomFieldFilterSchema::operatorsForType`): a field of one option takes `$in`, a field of
 * several `$has_any`, and both match by option id. */
const CHOICE_TYPES: Readonly<Record<string, boolean>> = {
  select: false,
  radio: false,
  'toggle-buttons': false,
  'multi-select': true,
  'checkbox-list': true,
};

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

/** The schema's choice fields that have options, each a group of the sidebar. */
export function choiceFields(schema: CRMSchema | undefined): readonly ChoiceField[] {
  return Object.entries(schema?.custom_fields ?? {}).flatMap(([code, field]) => {
    const many = CHOICE_TYPES[field.type];
    const options = field.options ?? [];
    return many === undefined || options.length === 0
      ? []
      : [{ code, name: field.name, many, options }];
  });
}

/** The filter the list sends: null when nothing is chosen, one condition alone, or all of them
 * under `$and`. The options of one field are any of them; the fields, all; "Le mie" the companies
 * `me` owns. */
export function listFilter(
  filters: CRMListFilters,
  now: Date,
  choices: readonly ChoiceField[] = [],
  me: string | null = null,
): CRMFilter | null {
  const conditions: CRMFilter[] = filters.toggles.map((code) => ({
    custom_fields: { [code]: { $eq: true } },
  }));
  if (filters.mine && me !== null) conditions.push({ accountOwner: { $in: [me] } });
  for (const field of choices) {
    const picked = filters.choices[field.code] ?? [];
    if (picked.length > 0) {
      conditions.push({
        custom_fields: { [field.code]: { [field.many ? '$has_any' : '$in']: picked } },
      });
    }
  }
  if (filters.activity !== null) conditions.push(activityCondition(filters.activity, now));
  if (conditions.length === 0) return null;
  return conditions.length === 1 ? (conditions[0] ?? null) : { $and: conditions };
}

export function hasFilters(filters: CRMListFilters): boolean {
  return (
    filters.activity !== null ||
    filters.mine ||
    filters.toggles.length > 0 ||
    Object.values(filters.choices).some((picked) => picked.length > 0)
  );
}

/** The filters with an option of a choice field picked, or taken off when it was. */
export function pickChoice(filters: CRMListFilters, code: string, option: string): CRMListFilters {
  const picked = filters.choices[code] ?? [];
  const next = picked.includes(option)
    ? picked.filter((item) => item !== option)
    : [...picked, option];
  return { ...filters, choices: { ...filters.choices, [code]: next } };
}
