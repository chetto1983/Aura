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

/** What the person typed, verbatim, in the fields that differ from what the server said: a list
 * is one line here, so that a comma stays while the next entry is not typed yet. */
export type Edits = Partial<Record<FieldName, string>>;

const FIELDS: readonly FieldName[] = Object.values(PROFILE_CARDS).flat();

export function textOf(doc: ProfileDoc, field: FieldName): string {
  const value = doc[field];
  return typeof value === 'string' ? value : formatList(value);
}

/** The sixteen fields to save: one nobody typed in goes as the server holds it, so that an entry
 * with a comma of its own is not split. */
export function formFields(stored: ProfileDoc, edits: Edits): FormFields {
  return Object.fromEntries(
    FIELDS.map((field) => {
      const typed = edits[field];
      if (typed === undefined) return [field, stored[field]];
      return [field, typeof stored[field] === 'string' ? typed : parseList(typed)];
    }),
  ) as FormFields;
}

/** Whether saving would change something: blanks and empty entries are not a change. */
export function hasUnsaved(stored: ProfileDoc, edits: Edits): boolean {
  return FIELDS.some((field) => {
    const typed = edits[field];
    if (typed === undefined) return false;
    const kept = typeof stored[field] === 'string' ? typed.trim() : formatList(parseList(typed));
    return kept !== textOf(stored, field);
  });
}

// The bounds of validateProfileDoc (internal/agui/profile_api.go), in bytes as Go counts them. Its
// refusal names no field, so the form finds it here.
const FIELD_MAX = 512;
const INSTRUCTIONS_MAX = 2000;
const LIST_MAX = 32;
const ENTRY_MAX = 256;

const bytes = (text: string) => new TextEncoder().encode(text).length;

export function refusedField(fields: FormFields): FieldName | undefined {
  return FIELDS.find((field) => {
    const value = fields[field];
    if (typeof value === 'string') {
      return bytes(value) > (field === 'customInstructions' ? INSTRUCTIONS_MAX : FIELD_MAX);
    }
    return value.length > LIST_MAX || value.some((entry) => bytes(entry) > ENTRY_MAX);
  });
}
