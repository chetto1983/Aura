import { describe, expect, it } from 'vitest';
import type { CRMOption } from './settingsApi';
import { draftOf, draftProblem, moveDraft, optionChange } from './optionDraft';

const STAGES: readonly CRMOption[] = [
  { id: 'pro', name: 'Prospezione', color: '#9b69ff', description: null, records: 3 },
  {
    id: 'qua',
    name: 'Qualificazione',
    color: null,
    description: 'Verifica del budget.',
    records: 0,
  },
  { id: 'neg', name: 'Negoziazione', color: null, description: null, records: 2 },
];

describe('option settings draft', () => {
  it('sends every stage in its new order, renamed, added and removed', () => {
    const draft = moveDraft(
      draftOf(STAGES)
        .filter((stage) => stage.id !== 'neg')
        .map((stage) => (stage.id === 'pro' ? { ...stage, name: ' Primo contatto ' } : stage)),
      1,
      0,
    );
    draft.push({ key: 'new-0', name: 'Firmato', color: null, description: '' });
    expect(draftProblem(STAGES, draft, {})).toBe('move');
    const moves = { neg: 'pro' };
    expect(draftProblem(STAGES, draft, moves)).toBeNull();
    expect(optionChange(STAGES, draft, moves)).toEqual({
      options: [
        { id: 'qua', name: 'Qualificazione', was: 'Qualificazione' },
        { id: 'pro', name: 'Primo contatto', was: 'Prospezione' },
        { name: 'Firmato' },
      ],
      removed: ['neg'],
      replacements: { neg: 'pro' },
    });
  });

  it('needs no move for a removed option without records', () => {
    const draft = draftOf(STAGES).filter((stage) => stage.id !== 'qua');
    expect(draftProblem(STAGES, draft, {})).toBeNull();
    expect(optionChange(STAGES, draft, {}).replacements).toEqual({});
  });

  it('refuses a blank name, a twin name, a move to a removed or new stage, and no change', () => {
    const draft = draftOf(STAGES);
    expect(draftProblem(STAGES, draft, {})).toBe('unchanged');
    expect(
      draftProblem(STAGES, [...draft, { key: 'n', name: '  ', color: null, description: '' }], {}),
    ).toBe('blank');
    expect(
      draftProblem(
        STAGES,
        [...draft, { key: 'n', name: 'prospezione', color: null, description: '' }],
        {},
      ),
    ).toBe('duplicate');
    expect(draftProblem(STAGES, [], {})).toBe('blank');
    const withoutNeg = draft.filter((stage) => stage.id !== 'neg');
    expect(draftProblem(STAGES, withoutNeg, { neg: 'neg' })).toBe('move');
    expect(
      draftProblem(
        STAGES,
        [...withoutNeg, { key: 'n', name: 'Nuova', color: null, description: '' }],
        { neg: 'n' },
      ),
    ).toBe('move');
  });

  it('moves a stage only within the list', () => {
    const draft = draftOf(STAGES);
    expect(moveDraft(draft, 0, -1).map((stage) => stage.id)).toEqual(['pro', 'qua', 'neg']);
    expect(moveDraft(draft, 2, 3).map((stage) => stage.id)).toEqual(['pro', 'qua', 'neg']);
    expect(moveDraft(draft, 2, 1).map((stage) => stage.id)).toEqual(['pro', 'neg', 'qua']);
  });

  it('sends a colour only where it changes, and counts a recolour as a change', () => {
    const draft = draftOf(STAGES).map((stage) =>
      stage.id === 'qua' ? { ...stage, color: '#05d17e' } : stage,
    );
    expect(draftProblem(STAGES, draftOf(STAGES), {})).toBe('unchanged');
    expect(draftProblem(STAGES, draft, {})).toBeNull();
    draft.push({ key: 'n', name: 'Firmato', color: '#266df0', description: '' });
    expect(optionChange(STAGES, draft, {}).options).toEqual([
      { id: 'pro', name: 'Prospezione', was: 'Prospezione' },
      { id: 'qua', name: 'Qualificazione', was: 'Qualificazione', color: '#05d17e' },
      { id: 'neg', name: 'Negoziazione', was: 'Negoziazione' },
      { name: 'Firmato', color: '#266df0' },
    ]);
  });

  it('sends a changed description and leaves an unchanged one out', () => {
    const draft = draftOf(STAGES).map((stage) =>
      stage.id === 'pro' ? { ...stage, description: 'Ricerca di un nuovo cliente.' } : stage,
    );
    draft.push({ key: 'n', name: 'Firmato', color: null, description: 'Contratto firmato.' });
    expect(optionChange(STAGES, draft, {}).options).toEqual([
      {
        id: 'pro',
        name: 'Prospezione',
        was: 'Prospezione',
        description: 'Ricerca di un nuovo cliente.',
      },
      { id: 'qua', name: 'Qualificazione', was: 'Qualificazione' },
      { id: 'neg', name: 'Negoziazione', was: 'Negoziazione' },
      { name: 'Firmato', description: 'Contratto firmato.' },
    ]);
  });

  it('sends an empty description to clear it', () => {
    const draft = draftOf(STAGES).map((stage) =>
      stage.id === 'qua' ? { ...stage, description: '  ' } : stage,
    );
    expect(optionChange(STAGES, draft, {}).options[1]).toEqual({
      id: 'qua',
      name: 'Qualificazione',
      was: 'Qualificazione',
      description: '',
    });
  });

  it('counts a description edit as a change', () => {
    const draft = draftOf(STAGES).map((stage) =>
      stage.id === 'neg' ? { ...stage, description: 'Trattativa sul prezzo.' } : stage,
    );
    expect(draftProblem(STAGES, draft, {})).toBeNull();
    expect(draftOf(STAGES)[1]?.description).toBe('Verifica del budget.');
  });
});
