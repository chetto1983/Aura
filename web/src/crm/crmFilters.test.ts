import { describe, expect, it } from 'vitest';
import type { CRMSchema } from './crmApi';
import { choiceFields, hasFilters, listFilter, NO_FILTERS, pickChoice } from './crmFilters';

const SCHEMA: CRMSchema = {
  custom_fields: {
    stage: { name: 'Fase', type: 'select', options: [{ id: 's1', label: 'Prospezione' }] },
    tags: {
      name: 'Etichette',
      type: 'multi-select',
      options: [
        { id: 't1', label: 'Fiera' },
        { id: 't2', label: 'Web' },
      ],
    },
    empty: { name: 'Vuota', type: 'select', options: [] },
    icp: { name: 'ICP', type: 'toggle' },
    job_title: { name: 'Qualifica', type: 'text' },
  },
};

const now = new Date(2026, 11, 6, 9);

describe('the choice filters', () => {
  it('offers each choice field that has options, and whether a record holds several', () => {
    expect(choiceFields(SCHEMA)).toEqual([
      { code: 'stage', name: 'Fase', many: false, options: [{ id: 's1', label: 'Prospezione' }] },
      {
        code: 'tags',
        name: 'Etichette',
        many: true,
        options: [
          { id: 't1', label: 'Fiera' },
          { id: 't2', label: 'Web' },
        ],
      },
    ]);
    expect(choiceFields(undefined)).toEqual([]);
  });

  it('filters one field by any option picked, with the operator its type takes', () => {
    const fields = choiceFields(SCHEMA);
    const stage = pickChoice(NO_FILTERS, 'stage', 's1');
    expect(listFilter(stage, now, fields)).toEqual({ custom_fields: { stage: { $in: ['s1'] } } });
    const tags = pickChoice(pickChoice(NO_FILTERS, 'tags', 't1'), 'tags', 't2');
    expect(listFilter(tags, now, fields)).toEqual({
      custom_fields: { tags: { $has_any: ['t1', 't2'] } },
    });
  });

  it('asks for every field, and a second click takes an option off', () => {
    const fields = choiceFields(SCHEMA);
    const both = pickChoice(pickChoice(NO_FILTERS, 'stage', 's1'), 'tags', 't2');
    expect(listFilter({ ...both, toggles: ['icp'] }, now, fields)).toEqual({
      $and: [
        { custom_fields: { icp: { $eq: true } } },
        { custom_fields: { stage: { $in: ['s1'] } } },
        { custom_fields: { tags: { $has_any: ['t2'] } } },
      ],
    });
    const off = pickChoice(pickChoice(both, 'stage', 's1'), 'tags', 't2');
    expect(hasFilters(off)).toBe(false);
    expect(listFilter(off, now, fields)).toBeNull();
  });

  it('asks for the companies the reader owns, and for nothing without their id', () => {
    const mine = { ...NO_FILTERS, mine: true };
    expect(hasFilters(mine)).toBe(true);
    expect(listFilter(mine, now, [], 'u-me')).toEqual({ accountOwner: { $in: ['u-me'] } });
    expect(listFilter(mine, now, [], null)).toBeNull();
  });
});
