import { isEdited, shownText, type Draft } from './draft';
import { formatList, parseList, type ProfileDoc } from './profileApi';

// The sixteen answers of the profile's form, card by card. The rest of the document, the channel
// of the reminders first, is chosen on other pages and never sent from here.
export const PROFILE_CARDS = {
  who: ['name', 'role', 'company', 'location', 'timezone', 'lang'],
  how: ['tonePreference', 'responseLength', 'customInstructions', 'vetoes'],
  more: ['expertise', 'stack', 'projects', 'goals', 'interests', 'people'],
} as const;

export type FieldName = (typeof PROFILE_CARDS)[keyof typeof PROFILE_CARDS][number];
type FormFields = Pick<ProfileDoc, FieldName>;

/** The drafts of the fields the person typed in: a list is one line here, so that a comma stays
 * while the next entry is not typed yet. */
export type Edits = Partial<Record<FieldName, Draft | undefined>>;

const FIELDS: readonly FieldName[] = Object.values(PROFILE_CARDS).flat();

const isList = (doc: ProfileDoc, field: FieldName) => typeof doc[field] !== 'string';

export function textOf(doc: ProfileDoc, field: FieldName): string {
  const value = doc[field];
  return typeof value === 'string' ? value : formatList(value);
}

/** A field's text as the save would write it. */
export function cleanOf(doc: ProfileDoc, field: FieldName): (text: string) => string {
  return isList(doc, field) ? (text) => formatList(parseList(text)) : (text) => text.trim();
}

export function fieldText(stored: ProfileDoc, edits: Edits, field: FieldName): string {
  return shownText(edits[field], textOf(stored, field), cleanOf(stored, field));
}

/** The fields a save changes, and no other: what was not edited may have changed elsewhere since
 * the page was read. */
export function editedFields(stored: ProfileDoc, edits: Edits): Partial<FormFields> {
  return Object.fromEntries(
    FIELDS.flatMap((field) => {
      const draft = edits[field];
      if (!isEdited(draft, textOf(stored, field), cleanOf(stored, field))) return [];
      const typed = draft?.typed ?? '';
      return [[field, isList(stored, field) ? parseList(typed) : typed]];
    }),
  ) as Partial<FormFields>;
}

// The bounds of validateProfileDoc (internal/agui/profile_api.go), in bytes as Go counts them. Its
// refusal names no field, so the form finds it here.
const FIELD_MAX = 512;
const INSTRUCTIONS_MAX = 2000;
const LIST_MAX = 32;
const ENTRY_MAX = 256;

const bytes = (text: string) => new TextEncoder().encode(text).length;

/** The field the server refuses, and which of its bounds it breaks. */
export interface Refusal {
  readonly field: FieldName;
  readonly bound: 'tooLong' | 'tooMany' | 'entryTooLong';
  readonly max: number;
}

export function refusal(fields: Partial<FormFields>): Refusal | undefined {
  for (const field of FIELDS) {
    const value = fields[field];
    if (value === undefined) continue;
    if (typeof value === 'string') {
      const max = field === 'customInstructions' ? INSTRUCTIONS_MAX : FIELD_MAX;
      if (bytes(value) > max) return { field, bound: 'tooLong', max };
    } else if (value.length > LIST_MAX) {
      return { field, bound: 'tooMany', max: LIST_MAX };
    } else if (value.some((entry) => bytes(entry) > ENTRY_MAX)) {
      return { field, bound: 'entryTooLong', max: ENTRY_MAX };
    }
  }
  return undefined;
}
