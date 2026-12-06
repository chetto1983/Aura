import {
  CHOICE_FIELD_TYPES,
  type CRMField,
  type CRMNewField,
  type CRMNewFieldType,
} from './settingsApi';

/** What keeps a new field or a rename from being sent: Relaticle would refuse the same, in its
 * English, so the dialog says it first. */
export type FieldProblem = 'blank' | 'duplicate' | 'choices' | 'duplicateChoice' | 'unchanged';

/** The choices of a choice field, one per line, blanks dropped. */
export function choicesOf(text: string): string[] {
  return text
    .split('\n')
    .map((line) => line.trim())
    .filter((line) => line !== '');
}

function hasDuplicate(names: readonly string[]): boolean {
  return new Set(names.map((name) => name.toLowerCase())).size !== names.length;
}

function nameTaken(fields: readonly CRMField[], name: string, except?: string): boolean {
  const wanted = name.trim().toLowerCase();
  return fields.some((field) => field.id !== except && field.name.toLowerCase() === wanted);
}

export function newFieldProblem(
  fields: readonly CRMField[],
  name: string,
  type: CRMNewFieldType,
  choices: string,
): FieldProblem | null {
  if (name.trim() === '') return 'blank';
  if (nameTaken(fields, name)) return 'duplicate';
  if (!CHOICE_FIELD_TYPES.includes(type)) return null;
  const listed = choicesOf(choices);
  if (listed.length === 0) return 'choices';
  return hasDuplicate(listed) ? 'duplicateChoice' : null;
}

export function renameProblem(
  fields: readonly CRMField[],
  field: CRMField,
  name: string,
): FieldProblem | null {
  if (name.trim() === '') return 'blank';
  if (name.trim() === field.name) return 'unchanged';
  return nameTaken(fields, name, field.id) ? 'duplicate' : null;
}

export function newField(name: string, type: CRMNewFieldType, choices: string): CRMNewField {
  return CHOICE_FIELD_TYPES.includes(type)
    ? { name: name.trim(), type, options: choicesOf(choices) }
    : { name: name.trim(), type };
}
