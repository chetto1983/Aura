import { afterEach, describe, expect, it, vi } from 'vitest';
import { act, renderHook } from '@testing-library/react';
import {
  blankFields,
  cancelEdit,
  keepEdits,
  openEdit,
  saveEdit,
  useMessageEdit,
  withTexts,
  writeField,
} from '../messageEdits';
import type { Approval } from '../useApprovals';
import { approval } from './approvalCardHarness';

type Fields = readonly { readonly name: string; readonly value: string }[];

const answers: ((response: Response) => void)[] = [];
const fetchMock = vi.fn(
  (_url: string, _init?: RequestInit) =>
    new Promise<Response>((resolve) => {
      answers.push(resolve);
    }),
);
const texts = (fields: Fields) => new Response(JSON.stringify({ fields }), { status: 200 });

const mail: Fields = [
  { name: 'subject', value: 'Offerta' },
  { name: 'body', value: 'Buongiorno Anna,\r\n\u200bsaluti 🙂\r\n' },
];

function edit(token = 't') {
  vi.stubGlobal('fetch', fetchMock);
  return renderHook(() => useMessageEdit(token)).result;
}

/** Opens the fields of t, with the server's answer. */
async function opened(fields: Fields = mail) {
  const result = edit();
  await act(async () => {
    const open = openEdit('t');
    answers.at(-1)?.(texts(fields));
    await open;
  });
  return result;
}

afterEach(() => {
  keepEdits(new Set());
  answers.length = 0;
  fetchMock.mockClear();
  vi.unstubAllGlobals();
});

describe('a message corrected on the page', () => {
  it('reads the whole texts once, with the line breaks a text field gives back', async () => {
    const result = await opened();
    expect(fetchMock.mock.calls.map(([url]) => url)).toEqual(['/api/approvals/t/message']);
    expect(result.current.draft).toEqual({
      subject: 'Offerta',
      body: 'Buongiorno Anna,\n\u200bsaluti 🙂\n',
    });
    act(() => {
      cancelEdit('t');
    });
    await act(() => openEdit('t'));
    expect(result.current.draft).toBeDefined();
    expect(fetchMock).toHaveBeenCalledTimes(1);
  });

  it('keeps the changed texts alone', async () => {
    const result = await opened();
    act(() => {
      writeField('t', 'subject', 'Offerta 2');
      writeField('t', 'body', `${result.current.whole?.body ?? ''}x`);
      writeField('t', 'body', result.current.whole?.body ?? '');
      saveEdit('t');
    });
    expect(result.current.saved).toEqual({ subject: 'Offerta 2' });
    expect(result.current.draft).toBeUndefined();
  });

  it('goes back to what was saved before, not to the first text', async () => {
    const result = await opened();
    act(() => {
      writeField('t', 'subject', 'Offerta 2');
      saveEdit('t');
    });
    await act(() => openEdit('t'));
    expect(result.current.draft?.subject).toBe('Offerta 2');
    act(() => {
      writeField('t', 'subject', 'Offerta 3');
      cancelEdit('t');
    });
    expect(result.current.saved).toEqual({ subject: 'Offerta 2' });
  });

  it('says a failed read, and reads again on the next press', async () => {
    const result = edit();
    await act(async () => {
      const open = openEdit('t');
      expect(fetchMock.mock.calls[0]?.[1]?.signal).toBeInstanceOf(AbortSignal);
      answers[0]?.(new Response('approval not found or already resolved', { status: 404 }));
      await open;
    });
    expect(result.current).toMatchObject({ reading: false, failed: true, saved: {} });
    expect(result.current.draft).toBeUndefined();
    await opened();
    expect(result.current).toMatchObject({ failed: false, draft: { subject: 'Offerta' } });
  });

  it('asks once while the read is on its way', async () => {
    const result = edit();
    act(() => {
      void openEdit('t');
      void openEdit('t');
    });
    expect(result.current.reading).toBe(true);
    expect(fetchMock).toHaveBeenCalledTimes(1);
    await act(async () => {
      answers[0]?.(texts(mail));
      await Promise.resolve();
    });
  });

  it('goes with its approval, also while it is read', async () => {
    const result = await opened();
    const other = edit('u');
    let late: Promise<void> | undefined;
    act(() => {
      late = openEdit('u');
    });
    act(() => {
      keepEdits(new Set(['t']));
    });
    expect(result.current.draft).toBeDefined();
    await act(async () => {
      answers.at(-1)?.(texts(mail));
      await late;
    });
    expect(other.current).toMatchObject({ reading: false, saved: {} });
    expect(other.current.draft).toBeUndefined();
    act(() => {
      keepEdits(new Set());
    });
    expect(result.current.draft).toBeUndefined();
  });

  it('finds a changed text that would show as nothing, and leaves alone one that came so', async () => {
    const result = await opened([...mail, { name: 'note', value: ' ' }]);
    expect(blankFields(result.current)).toEqual([]);
    for (const blank of ['', ' \n\t', '\u200b\u202e']) {
      act(() => {
        writeField('t', 'body', blank);
      });
      expect(blankFields(result.current)).toEqual(['body']);
    }
    act(() => {
      writeField('t', 'body', '\u200b.');
    });
    expect(blankFields(result.current)).toEqual([]);
  });
});

describe('the card with the corrected texts', () => {
  const card = (args: string, omitted?: string): Approval =>
    approval({
      token: 't',
      conversation_id: 'c',
      kind: 'approval',
      message: { fields: ['subject', 'body'], subject: 'Offerta' },
      presentation: {
        key: 'approval.gateway.mutation',
        params: { tool: 'mail__send', args, ...(omitted === undefined ? {} : { omitted }) },
      },
    });

  it('is the same approval when nothing changed', () => {
    const waiting = card('subject: Offerta');
    expect(withTexts(waiting, { subject: 'Offerta' }, {})).toBe(waiting);
    expect(withTexts(waiting, { subject: 'Offerta' }, { subject: 'Offerta' })).toBe(waiting);
  });

  it('is rewritten as the server rewrites it: its own text, a masked value, a repeated line', () => {
    const waiting = card('to: anna@x.test\nsubject: Offerta\nbody: uno\n  subject: due\npin: ••••');
    const whole = { subject: 'Offerta', body: 'uno\nsubject: due' };
    const corrected = withTexts(waiting, whole, { subject: '  Ordine\u200b\t42 ' });
    expect(corrected.presentation?.params.args).toBe(
      'to: anna@x.test\nsubject:   Ordine\t42 \nbody: uno\n  subject: due\npin: ••••',
    );
    expect(corrected.message).toEqual({
      fields: ['subject', 'body'],
      subject: 'Ordine 42',
      edited: ['subject'],
    });
  });

  it('ends a subject over 120 characters as the server does, with the mark of a cut', () => {
    const waiting = card('subject: Offerta');
    const subjectOf = (subject: string) =>
      withTexts(waiting, { subject: 'Offerta' }, { subject }).message?.subject;
    expect(subjectOf('🙂'.repeat(120))).toBe('🙂'.repeat(120));
    expect(subjectOf('🙂'.repeat(121))).toBe(`${'🙂'.repeat(119)}…`);
  });

  it('counts what it cut from the others, and no more from a text shown whole', () => {
    const body = `${'è'.repeat(100)}🙂`;
    const waiting = card(`subject: Offerta\nbody: ${'è'.repeat(40)}…`, '61');
    const whole = { subject: 'Offerta', body };
    const subject = withTexts(waiting, whole, { subject: 'Ordine' });
    expect(subject.presentation?.params.omitted).toBe('61');
    expect(subject.presentation?.params.args).toContain('…');
    const both = withTexts(waiting, whole, { body: `${body}!` });
    expect(both.presentation?.params.omitted).toBe('');
    expect(both.presentation?.params.args).toBe(`subject: Offerta\nbody: ${body}!`);
  });
});
