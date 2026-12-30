import type { TFunction } from 'i18next';
import { describe, expect, it } from 'vitest';
import { documentColumns } from './documentsColumns';

const t = ((key: string) => key) as unknown as TFunction;

describe('the list columns', () => {
  // The grid takes a flexible column's width as the least it may be, and scrolls sideways past it.
  it('lets the name take the room left on a wide view, and never less than a name needs', () => {
    const fields = Array.from({ length: 6 }, (_, i) => ({
      id: `cf-${String(i)}`,
      name: 'Campo',
      data_type: 'text' as const,
    }));
    const shown = fields.map((field) => field.id);
    for (const columns of [
      documentColumns(t, [], [], true, {}, true),
      documentColumns(t, fields, shown, true, {}, false),
    ]) {
      expect(columns.find((c) => c.id === 'file_name')).toMatchObject({ flexgrow: 2, width: 200 });
    }
  });

  it('gives the name a width of its own on a phone, where the other columns overflow it', () => {
    const name = documentColumns(t, [], [], false, {}, true).find((c) => c.id === 'file_name');
    expect(name).toMatchObject({ width: 200 });
    expect(name?.flexgrow).toBeUndefined();
  });

  it('lets the operator resize every column but the selection', () => {
    const columns = documentColumns(t, [], [], true, {}, true);
    expect(columns.filter((c) => c.resize === true).map((c) => c.id)).toEqual([
      'file_name',
      'type',
      'counterparty',
      'document_date',
      'tags',
      'status',
    ]);
  });

  it('keeps the widths the operator chose, the name included', () => {
    const columns = documentColumns(t, [], [], true, { file_name: 420, counterparty: 260 }, true);
    expect(columns.find((c) => c.id === 'file_name')).toMatchObject({ width: 420 });
    expect(columns.find((c) => c.id === 'file_name')?.flexgrow).toBeUndefined();
    expect(columns.find((c) => c.id === 'counterparty')).toMatchObject({ width: 260 });
    expect(columns.find((c) => c.id === 'type')).toMatchObject({ width: 170 });
  });

  it('has no selection column until the list is selecting', () => {
    const ids = documentColumns(t, [], [], true, {}, false).map((c) => c.id);
    expect(ids[0]).toBe('file_name');
    expect(ids).not.toContain('select');
  });

  it('adds the custom fields the operator switched on, before the tags', () => {
    const ids = documentColumns(
      t,
      [
        { id: 'cf-a', name: 'Numero', data_type: 'text' },
        { id: 'cf-b', name: 'Stato', data_type: 'text' },
      ],
      ['cf-b'],
      true,
      {},
      true,
    ).map((c) => c.id);
    expect(ids).toEqual([
      'select',
      'file_name',
      'type',
      'counterparty',
      'document_date',
      'custom:cf-b',
      'tags',
      'status',
    ]);
  });
});
