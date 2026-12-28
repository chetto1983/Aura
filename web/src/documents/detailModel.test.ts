import { describe, expect, it } from 'vitest';
import type { DocumentRow, FieldValue } from './documentsApi';
import { formDiff, formOf, formWithDiff, guessesOf } from './detailModel';

const value = (field: string, key: string, setBy: string, accepted = false): FieldValue => ({
  field,
  value_key: key,
  set_by: setBy,
  accepted,
  set_at: '2026-10-18T10:00:00Z',
});

const doc: DocumentRow = {
  id: 'd1',
  source_key: 'chat/a.pdf',
  file_name: 'a.pdf',
  size_bytes: 1,
  indexed_at: '2026-10-18 10:00:00.000',
  needs_review: true,
  values: [
    value('type', 't-fattura', 'rule:t-fattura'),
    value('counterparty', 'c-gialli', 'extractor', true),
    value('custom:cf-num', 'A-17', 'operator'),
    value('tag', 'g-ricambi', 'operator'),
    value('tag', 'g-urgente', 'rule:g-urgente'),
  ],
};

describe('detail form', () => {
  it('holds every value, confirmed or not, and an untouched form sends nothing', () => {
    expect(formOf(doc)).toEqual({
      single: { type: 't-fattura', counterparty: 'c-gialli', 'custom:cf-num': 'A-17' },
      tags: ['g-ricambi', 'g-urgente'],
    });
    expect(formDiff(doc, formOf(doc))).toEqual({ set: [], remove: [] });
  });

  it('sends nothing for a value the server filled with space around it', () => {
    const spaced = { ...doc, values: [value('custom:cf-num', 'A-17 ', 'extractor')] };
    expect(formDiff(spaced, formOf(spaced))).toEqual({ set: [], remove: [] });
  });

  it('sets a changed value, removes a cleared one, and adds and takes off tags', () => {
    const form = formOf(doc);
    const changed = {
      single: { ...form.single, counterparty: '', type: 't-contratto' },
      tags: ['g-ricambi', 'g-nuovo'],
    };
    expect(formDiff(doc, changed)).toEqual({
      set: [
        { field: 'type', value_key: 't-contratto' },
        { field: 'tag', value_key: 'g-nuovo' },
      ],
      remove: [
        { field: 'counterparty', value_key: 'c-gialli' },
        { field: 'tag', value_key: 'g-urgente' },
      ],
    });
  });

  it('reads the guesses of one field, and none when the row carries no list', () => {
    expect(guessesOf(doc, 'type')).toEqual([]);
    const guessed = {
      ...doc,
      guesses: [value('type', 'new:Lettera', 'classifier'), value('tag', 'g-x', 'classifier')],
    };
    expect(guessesOf(guessed, 'type').map((v) => v.value_key)).toEqual(['new:Lettera']);
    expect(guessesOf(guessed, 'counterparty')).toEqual([]);
    expect(formOf(guessed)).toEqual(formOf(doc));
  });

  it('still sends what was cleared once the document no longer holds it', () => {
    const form = formOf(doc);
    const cleared = {
      single: { ...form.single, counterparty: '' },
      tags: ['g-urgente'],
    };
    const diff = formDiff(doc, cleared);
    const fresh = {
      ...doc,
      values: doc.values.filter((v) => !diff.remove.some((r) => r.value_key === v.value_key)),
    };
    expect(formDiff(fresh, formWithDiff(fresh, diff), diff)).toEqual(diff);

    // Chosen again, it is no longer a removal.
    const back = {
      single: { ...form.single, counterparty: 'c-gialli' },
      tags: ['g-urgente', 'g-ricambi'],
    };
    expect(formDiff(fresh, back, diff).remove).toEqual([]);
  });

  it("keeps the person's change over refreshed values and takes the rest fresh", () => {
    const filled = value('document_date', '2026-05-01', 'extractor');
    const fresh = { ...doc, values: [...doc.values, filled] };
    const diff = { set: [{ field: 'counterparty', value_key: 'c-rossi' }], remove: [] };
    expect(formWithDiff(fresh, diff).single).toEqual({
      type: 't-fattura',
      counterparty: 'c-rossi',
      'custom:cf-num': 'A-17',
      document_date: '2026-05-01',
    });
  });
});
