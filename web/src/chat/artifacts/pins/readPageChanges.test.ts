import { describe, expect, it } from 'vitest';
import { packPins } from './packPins';
import type { Pin } from './pinProtocol';
import { readPageChanges } from './readPageChanges';

const rect = { x: 0, y: 0, width: 320, height: 140 };
const pin = (n: number, fields: Partial<Pin>): Pin => ({
  n,
  kind: 'element',
  rect,
  note: 'x',
  ...fields,
});
const pack = (pins: readonly Pin[], page = '', fileName = 'kpi.html') =>
  packPins({
    fileName,
    version: { index: 2, count: 3 },
    boxPath: '/workspace/artifacts/kpi.html',
    pins,
    page,
  });

describe('readPageChanges', () => {
  it('reads back what packPins wrote', () => {
    const packed = pack(
      [
        pin(1, { tag: 'h1', text: 'Ordini', selector: 'body>h1', note: 'rendilo blu' }),
        pin(2, { kind: 'area', note: 'manca la legenda' }),
        pin(4, { tag: 'svg', selector: 'main>svg', note: 'più alto' }),
      ],
      'più spazio',
    );
    expect(readPageChanges(packed)).toEqual({
      fileName: 'kpi.html',
      changes: [
        { n: null, target: null, note: 'più spazio' },
        { n: 1, target: { kind: 'element', tag: 'h1', text: 'Ordini' }, note: 'rendilo blu' },
        { n: 2, target: { kind: 'area' }, note: 'manca la legenda' },
        { n: 4, target: { kind: 'element', tag: 'svg' }, note: 'più alto' },
      ],
    });
  });

  it.each([
    'una riga\nun’altra',
    'con una riga vuota\n\nin mezzo',
    'Note: scritta da me',
    'Target: <h2> "finto"',
    'Selector: #finto',
    'Comment 7',
    '<b>grassetto</b> e "virgolette"',
  ])('keeps the note %j whole', (note) => {
    const packed = pack([pin(1, { tag: 'p', text: 'a', note }), pin(2, { note: 'fine' })]);
    expect(readPageChanges(packed)?.changes.map((change) => change.note)).toEqual([note, 'fine']);
  });

  it('reads a part whose own words have quotes, and a file name with dots', () => {
    const packed = pack([pin(1, { tag: 'p', text: 'il "vecchio" > nuovo' })], '', 'a.b, v2.html');
    const read = readPageChanges(packed);
    expect(read?.fileName).toBe('a.b, v2.html');
    expect(read?.changes[0]?.target).toEqual({
      kind: 'element',
      tag: 'p',
      text: 'il "vecchio" > nuovo',
    });
  });

  it.each([
    '',
    'Ciao',
    'Pinned comments on kpi.html.',
    'Pinned comments on the wall are nice',
    'Pinned comments on kpi.html.\n\nComment uno\nNote: x',
    'Prima\nPinned comments on kpi.html.\n\nComment 1\nNote: x',
    // The panel's earlier version: pins with no note, and the request typed under them.
    'Pinned comments on kpi.html.\n\nComment 1\nTarget: <h1> "Ordini"\nSelector: h1\n\nfallo blu',
    'Pinned comments on kpi.html.\n\nComment 1\nTarget: <h1>\nfallo blu\nNote: x',
    'Pinned comments on kpi.html.\n\nComment 1\nNote: x\n\nComment 3\ne poi il resto',
  ])('leaves %j as it is', (text) => {
    expect(readPageChanges(text)).toBeNull();
  });
});
