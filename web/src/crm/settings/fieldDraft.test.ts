import { describe, expect, it } from 'vitest';
import { choicesOf, newField, newFieldProblem, renameProblem } from './fieldDraft';
import type { CRMField } from './settingsApi';

const JOB: CRMField = {
  id: 'a',
  code: 'job_title',
  name: 'Qualifica',
  type: 'text',
  active: true,
  system: false,
  currency: null,
};
const FIELDS: readonly CRMField[] = [
  JOB,
  {
    id: 'b',
    code: 'emails',
    name: 'Email',
    type: 'email',
    active: true,
    system: true,
    currency: null,
  },
  {
    id: 'c',
    code: 'fonte',
    name: 'Fonte',
    type: 'text',
    active: false,
    system: false,
    currency: null,
  },
];

describe('fieldDraft', () => {
  it('reads one choice per line, blanks dropped', () => {
    expect(choicesOf(' Fiera \n\nWeb\n  ')).toEqual(['Fiera', 'Web']);
  });

  it('says what keeps a new field from being sent', () => {
    expect(newFieldProblem(FIELDS, '  ', 'text', '')).toBe('blank');
    expect(newFieldProblem(FIELDS, ' qualifica ', 'text', '')).toBe('duplicate');
    // A hidden field still holds its name.
    expect(newFieldProblem(FIELDS, 'FONTE', 'number', '')).toBe('duplicate');
    expect(newFieldProblem(FIELDS, 'Canale', 'select', ' \n ')).toBe('choices');
    expect(newFieldProblem(FIELDS, 'Canale', 'select', 'Web\nweb')).toBe('duplicateChoice');
    expect(newFieldProblem(FIELDS, 'Canale', 'select', 'Fiera\nWeb')).toBeNull();
    expect(newFieldProblem(FIELDS, 'Compleanno', 'date', 'ignored')).toBeNull();
  });

  it('says what keeps a rename from being sent', () => {
    expect(renameProblem(FIELDS, JOB, ' ')).toBe('blank');
    expect(renameProblem(FIELDS, JOB, ' Qualifica ')).toBe('unchanged');
    expect(renameProblem(FIELDS, JOB, 'email')).toBe('duplicate');
    expect(renameProblem(FIELDS, JOB, 'qualifica')).toBeNull();
    expect(renameProblem(FIELDS, JOB, 'Ruolo')).toBeNull();
  });

  it('sends choices only with a choice field', () => {
    expect(newField(' Canale ', 'select', 'Fiera\n Web ')).toEqual({
      name: 'Canale',
      type: 'select',
      options: ['Fiera', 'Web'],
    });
    expect(newField('Etichette', 'multi-select', 'Fiera\nWeb')).toEqual({
      name: 'Etichette',
      type: 'multi-select',
      options: ['Fiera', 'Web'],
    });
    expect(newFieldProblem(FIELDS, 'Etichette', 'multi-select', ' ')).toBe('choices');
    expect(newField('Compleanno', 'date', 'Fiera')).toEqual({ name: 'Compleanno', type: 'date' });
  });
});
