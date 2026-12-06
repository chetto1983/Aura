import { describe, expect, it } from 'vitest';
import type { CRMOption } from './settingsApi';
import { draftOf, draftProblem, moveDraft, optionChange } from './optionDraft';

const STAGES: readonly CRMOption[] = [
  { id: 'pro', name: 'Prospezione', color: '#9b69ff', records: 3 },
  { id: 'qua', name: 'Qualificazione', color: null, records: 0 },
  { id: 'neg', name: 'Negoziazione', color: null, records: 2 },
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
    draft.push({ key: 'new-0', name: 'Firmato' });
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
    expect(draftProblem(STAGES, [...draft, { key: 'n', name: '  ' }], {})).toBe('blank');
    expect(draftProblem(STAGES, [...draft, { key: 'n', name: 'prospezione' }], {})).toBe(
      'duplicate',
    );
    expect(draftProblem(STAGES, [], {})).toBe('blank');
    const withoutNeg = draft.filter((stage) => stage.id !== 'neg');
    expect(draftProblem(STAGES, withoutNeg, { neg: 'neg' })).toBe('move');
    expect(draftProblem(STAGES, [...withoutNeg, { key: 'n', name: 'Nuova' }], { neg: 'n' })).toBe(
      'move',
    );
  });

  it('moves a stage only within the list', () => {
    const draft = draftOf(STAGES);
    expect(moveDraft(draft, 0, -1).map((stage) => stage.id)).toEqual(['pro', 'qua', 'neg']);
    expect(moveDraft(draft, 2, 3).map((stage) => stage.id)).toEqual(['pro', 'qua', 'neg']);
    expect(moveDraft(draft, 2, 1).map((stage) => stage.id)).toEqual(['pro', 'neg', 'qua']);
  });
});
