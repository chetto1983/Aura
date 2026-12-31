import { describe, expect, it } from 'vitest';
import {
  bringInSight,
  fieldAt,
  FILLER,
  keyboardFor,
  readFields,
  typedSince,
  type PageFields,
} from './softKeyboard';

const box = { x: 10, y: 100, width: 200, height: 40 };

describe('typedSince', () => {
  it.each([
    ['a letter added', 'lambret', 'lambrett', 0, 't'],
    ['a deletion at the end', 'lambretta', 'lambrett', 1, ''],
    ['an accent put on by the keyboard', 'perche', 'perché', 1, 'é'],
    ['a suggestion in place of a word', 'cerco lambr', 'cerco Lambretta ', 5, 'Lambretta '],
    ['a correction three words back', 'uno duw tre qua', 'uno due tre qua', 9, 'e tre qua'],
    ['a letter put in the middle', 'lmbretta', 'lambretta', 7, 'ambretta'],
    ['nothing', 'uguale', 'uguale', 0, ''],
    ['everything gone', 'ab', '', 2, ''],
    ['an emoji added', 'ciao', 'ciao👍', 0, '👍'],
    ['an emoji taken away', 'ciao👍', 'ciao', 1, ''],
    ['an emoji with a skin colour', '👍🏽', '', 1, ''],
    ['a family, which is one emoji', 'a👨‍👩‍👧', 'a', 1, ''],
    ['a family that grows', '👨‍👩', '👨‍👩‍👧', 0, '‍👧'],
    ['a face in place of one that begins alike', '😀', '😁', 1, '😁'],
    ['a flag', '🇮🇹🇫🇷', '🇮🇹', 1, ''],
    ['a keycap', '1️⃣', '', 1, ''],
    ['an accent written apart, which Backspace takes alone', 'e\u0301', 'e', 1, ''],
    ['a letter and the accent written apart', 'e\u0301', '', 2, ''],
  ])('%s', (_what, before, after, deleted, inserted) => {
    expect(typedSince(FILLER + before, FILLER + after)).toEqual({ deleted, inserted });
  });

  it('sends a password filled in over the filler whole, and deletes nothing', () => {
    expect(typedSince(FILLER, '_Segreta 1')).toEqual({ deleted: 0, inserted: '_Segreta 1' });
  });

  it('puts one filled in over typed letters in their place', () => {
    expect(typedSince(`${FILLER}abc`, 'Segreta1')).toEqual({ deleted: 3, inserted: 'Segreta1' });
  });

  it('begins with a space, as no password does, and ends with one', () => {
    expect(FILLER.startsWith(' ')).toBe(true);
    // After any other sign Gboard takes the word for begun, and suggests nothing (seen 2026-12-31).
    expect(FILLER.endsWith('_ ')).toBe(true);
    expect(typedSince(FILLER, `${FILLER} `)).toEqual({ deleted: 0, inserted: ' ' });
  });

  it('is deleted a word at a time by a keyboard that deletes so', () => {
    expect(typedSince(FILLER, FILLER.slice(0, -2))).toEqual({ deleted: 2, inserted: '' });
    expect(typedSince(`${FILLER}torino`, FILLER)).toEqual({ deleted: 6, inserted: '' });
  });

  it('has something for Backspace to delete when nothing was typed', () => {
    expect(typedSince(FILLER, FILLER.slice(0, -1))).toEqual({ deleted: 1, inserted: '' });
    expect(typedSince(FILLER, '')).toEqual({ deleted: FILLER.length, inserted: '' });
  });
});

describe('fieldAt', () => {
  const fields: PageFields = { focused: null, editable: [{ ...box, kind: 'email' }] };

  it.each([
    [10, 100, true],
    [210, 140, true],
    [4, 94, true],
    [216, 146, true],
    [3, 120, false],
    [217, 120, false],
    [50, 93, false],
    [50, 147, false],
  ])('a finger at %i, %i', (x, y, hit) => {
    expect(fieldAt(fields, { x, y })?.kind).toBe(hit ? 'email' : undefined);
  });

  it('takes the field with the focus before one that lies over it', () => {
    const focused = { ...box, kind: 'password' as const };
    expect(fieldAt({ ...fields, focused }, { x: 50, y: 120 })).toBe(focused);
  });

  it('never takes a frame, though the focus is in one', () => {
    const focused = { ...box, kind: 'frame' as const };
    expect(fieldAt({ focused, editable: [] }, { x: 50, y: 120 })).toBeNull();
    expect(fieldAt({ ...fields, focused }, { x: 50, y: 120 })?.kind).toBe('email');
  });

  it('takes the field under the finger before one that is only near it', () => {
    const editable = [
      { ...box, y: 60, kind: 'text' as const },
      { ...box, y: 104, kind: 'password' as const },
    ];
    expect(fieldAt({ focused: null, editable }, { x: 50, y: 105 })?.kind).toBe('password');
  });
});

describe('readFields', () => {
  const said = (more: Record<string, unknown>) => ({
    type: 'fields',
    focused: null,
    editable: [],
    ...more,
  });

  it('reads the boxes and their kinds', () => {
    const focused = { ...box, kind: 'password' };
    expect(readFields(said({ focused, editable: [focused] }))).toEqual({
      focused,
      editable: [focused],
    });
    expect(readFields(said({}))).toEqual({ focused: null, editable: [] });
  });

  it.each([
    ['what is not an object', 'fields'],
    ['null', null],
    ['a page that could not be read', { type: 'fields' }],
    ['no word on the focus', { type: 'fields', editable: [] }],
    ['no list', said({ editable: {} })],
    ['a focus with no box', said({ focused: { kind: 'text' } })],
    ['a missing side', said({ editable: [{ x: 1, y: 1, width: 9 }] })],
    ['a box that is null', said({ editable: [null] })],
    ['a negative size', said({ editable: [{ ...box, height: -1 }] })],
    ['no size', said({ editable: [{ ...box, width: 0 }] })],
    ['a value that is not a number', said({ editable: [{ ...box, x: '1' }] })],
    ['a number that is no quantity', said({ editable: [{ ...box, y: NaN }] })],
  ])('refuses %s', (_what, message) => {
    expect(readFields(message)).toBeNull();
  });

  it('takes a kind it does not know for text, and nothing but the box and the kind', () => {
    const field = { ...box, kind: 'colour', value: 'secret' };
    const text = { ...box, kind: 'text' };
    expect(readFields(said({ focused: field, editable: [field, box] }))).toEqual({
      focused: text,
      editable: [text, text],
    });
  });
});

describe('keyboardFor', () => {
  it.each([
    ['text', '', 'go'],
    ['password', '', 'go'],
    ['email', 'email', 'go'],
    ['url', 'url', 'go'],
    ['tel', 'tel', 'go'],
    ['number', 'decimal', 'go'],
    ['search', '', 'search'],
    ['multiline', '', 'enter'],
    ['frame', '', 'enter'],
  ] as const)('%s', (kind, inputMode, enterKeyHint) => {
    expect(keyboardFor(kind)).toEqual({ inputMode, enterKeyHint });
  });
});

describe('bringInSight', () => {
  it.each([
    ['a field above the keyboard stays where it is', 0, 100, 140, 0],
    ['one below it moves up by what it needs', 0, 500, 540, 200],
    ['one still in sight does not move again', 200, 300, 340, 200],
    ['one above the sight comes back down', 200, 150, 190, 150],
    ['never past the end of the page', 0, 660, 700, 336],
    ['never above its beginning', 100, -300, -260, 0],
  ])('%s', (_what, shift, top, bottom, want) => {
    expect(bringInSight(shift, { top, bottom }, 340, 676)).toBe(want);
  });

  it('gives the page back its place when the keyboard goes', () => {
    expect(bringInSight(200, { top: 500, bottom: 540 }, 676, 676)).toBe(0);
  });
});
