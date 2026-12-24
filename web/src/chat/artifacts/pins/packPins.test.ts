import { describe, expect, it } from 'vitest';
import { packPins } from './packPins';
import type { Pin } from './pinProtocol';

const rect = { x: 0, y: 0, width: 320, height: 140 };
const element: Pin = {
  n: 1,
  kind: 'element',
  tag: 'h2',
  text: 'Ordini in uscita',
  selector: 'main > section:nth-of-type(2) > h2',
  rect,
  note: 'più piccolo',
};
const area: Pin = { n: 3, kind: 'area', rect, note: 'manca la legenda' };

describe('packPins', () => {
  it('packs a file, its version, its delivered path and each pin', () => {
    expect(
      packPins({
        page: '',
        fileName: 'dashboard-magazzino.html',
        version: { index: 2, count: 3 },
        boxPath: '/workspace/artifacts/dashboard-magazzino.html',
        pins: [element, area],
      }),
    ).toBe(
      [
        'Pinned comments on dashboard-magazzino.html, version 2 of 3.',
        'Delivered file: /workspace/artifacts/dashboard-magazzino.html. Change its source, rebuild, and send_file the same path.',
        '',
        'Comment 1',
        'Target: <h2> "Ordini in uscita"',
        'Selector: main > section:nth-of-type(2) > h2',
        'Note: più piccolo',
        '',
        'Comment 3',
        'Target: area on the page (320×140px)',
        'Note: manca la legenda',
      ].join('\n'),
    );
  });

  it('omits the version for a single version and the path when there is none', () => {
    expect(
      packPins({ page: '', fileName: 'a.html', version: null, boxPath: null, pins: [area] }),
    ).toBe(
      [
        'Pinned comments on a.html.',
        '',
        'Comment 3',
        'Target: area on the page (320×140px)',
        'Note: manca la legenda',
      ].join('\n'),
    );
  });

  it('puts the change to the whole page before the pins', () => {
    const packed = packPins({
      fileName: 'a.html',
      version: null,
      boxPath: null,
      pins: [area],
      page: 'più spazio\ntra le righe',
    });
    expect(packed).toBe(
      [
        'Pinned comments on a.html.',
        '',
        'Comment on the whole page',
        'Note: più spazio',
        'tra le righe',
        '',
        'Comment 3',
        'Target: area on the page (320×140px)',
        'Note: manca la legenda',
      ].join('\n'),
    );
  });

  it('omits the Note line for an empty note', () => {
    const text = packPins({
      page: '',
      fileName: 'a.html',
      version: null,
      boxPath: null,
      pins: [
        { ...element, note: '' },
        { ...area, note: '  \n' },
      ],
    });
    expect(text).not.toContain('Note:');
  });

  it('keeps a note of 2000 characters as typed', () => {
    const note = `${'ü'.repeat(1999)}\n`;
    const text = packPins({
      page: '',
      fileName: 'a.html',
      version: null,
      boxPath: null,
      pins: [{ ...area, note }],
    });
    expect(text.endsWith(`Note: ${note}`)).toBe(true);
  });

  it('packs the page position of an element pin that has no selector', () => {
    const text = packPins({
      page: '',
      fileName: 'a.html',
      version: null,
      boxPath: null,
      pins: [
        {
          n: 2,
          kind: 'element',
          tag: 'rect',
          rect: { x: 412.6, y: 1180.2, width: 23.5, height: 96.4 },
          note: 'coloralo in verde',
        },
      ],
    });
    expect(text).toBe(
      [
        'Pinned comments on a.html.',
        '',
        'Comment 2',
        'Target: <rect>',
        "Position: x=413, y=1180, 24×96 px from the page's top-left",
        'Note: coloralo in verde',
      ].join('\n'),
    );
  });

  it('names a pick that has no tag or text by its selector alone', () => {
    const text = packPins({
      page: '',
      fileName: 'a.html',
      version: null,
      boxPath: null,
      pins: [{ n: 2, kind: 'element', selector: 'main>svg', rect, note: 'x' }],
    });
    expect(text).toBe(
      ['Pinned comments on a.html.', '', 'Comment 2', 'Selector: main>svg', 'Note: x'].join('\n'),
    );
  });
});
