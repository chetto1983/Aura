import { act, fireEvent, screen } from '@testing-library/react';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import i18n from '../../i18n/i18n';
import { ExternalStoreChat } from '../ExternalStoreChat';
import { momentAbove, momentText } from '../moments';
import {
  jsonResponse,
  messagesSnapshotResponse,
  renderChat,
  sseResponse,
  withTurnSeqs,
} from './chatTestHarness';

// The person's own zone, whatever it is where the tests run.
const at = (day: number, hour: number, minute = 0) =>
  new Date(2026, 11, day, hour, minute).getTime();
const iso = (...when: Parameters<typeof at>) => new Date(at(...when)).toISOString();
const dated = (custom: Record<string, unknown>) => ({ metadata: { custom } });

describe('momentAbove', () => {
  const above = (before: Record<string, unknown>, now: number) =>
    momentAbove([dated(before), dated({ at: now })], 1);

  it('writes the time after half an hour, and not a minute before', () => {
    expect(above({ at: at(27, 9) }, at(27, 9, 29))).toBeUndefined();
    expect(above({ at: at(27, 9) }, at(27, 9, 30))).toBe(at(27, 9, 30));
  });

  it('counts the pause from the last thing the message before did', () => {
    expect(above({ at: at(27, 9), until: at(27, 9, 50) }, at(27, 10))).toBeUndefined();
  });

  it('writes it on another day, however short the pause', () => {
    expect(above({ at: at(26, 23, 59) }, at(27, 0, 1))).toBe(at(27, 0, 1));
  });

  it('writes it above the first message of the chat, not above the first of a part of it', () => {
    expect(momentAbove([dated({ at: at(27, 9) })], 0, true)).toBe(at(27, 9));
    expect(momentAbove([dated({ at: at(27, 9) })], 0)).toBeUndefined();
  });

  it('writes none beside a message whose time is not known', () => {
    expect(momentAbove([dated({})], 0, true)).toBeUndefined();
    expect(momentAbove([dated({}), dated({ at: at(27, 9) })], 1)).toBeUndefined();
    expect(momentAbove([dated({ at: at(26, 9) }), dated({})], 1)).toBeUndefined();
  });
});

describe('momentText', () => {
  it.each([
    ['it', at(27, 9, 30), '9:30', 'domenica 27 dicembre 2026 alle ore 09:30'],
    ['it', at(26, 8, 56), '26 dic, 8:56', 'sabato 26 dicembre 2026 alle ore 08:56'],
    ['en', at(27, 9, 30), '9:30 AM', 'Sunday, December 27, 2026 at 9:30 AM'],
    ['en', at(26, 8, 56), 'Dec 26, 8:56 AM', 'Saturday, December 26, 2026 at 8:56 AM'],
  ])('%s: %#', (language, when, short, full) => {
    const text = momentText(when, language, at(27, 18));
    // Some versions of the date data put a narrow space before AM.
    expect(text.short.replaceAll('\u202f', ' ')).toBe(short);
    expect(text.full.replaceAll('\u202f', ' ')).toBe(full);
  });
});

describe('the time between moments, in a chat', () => {
  let language: string;
  const lines = () =>
    [...document.querySelectorAll('time')].map((line) => ({
      short: line.querySelector('[aria-hidden]')?.textContent,
      above: line.closest('p')?.nextElementSibling?.textContent,
    }));

  beforeEach(async () => {
    language = i18n.language;
    await act(() => i18n.changeLanguage('it'));
    vi.useFakeTimers({ shouldAdvanceTime: true, now: at(27, 18) });
  });
  afterEach(async () => {
    vi.useRealTimers();
    vi.unstubAllGlobals();
    await act(() => i18n.changeLanguage(language));
  });

  it('stands above the first message of each moment, and not under one just sent', async () => {
    const message = (seq: number, role: string, content: string, createdAt: string) => ({
      id: `msg-${String(seq)}`,
      parentId: seq === 1 ? null : `msg-${String(seq - 1)}`,
      role,
      content,
      createdAt,
    });
    vi.stubGlobal(
      'fetch',
      vi.fn((input: RequestInfo | URL) => {
        const url = input instanceof Request ? input.url : String(input);
        if (url.startsWith('/threads/')) {
          return Promise.resolve(
            messagesSnapshotResponse([
              message(1, 'user', 'uno', iso(25, 21)),
              message(2, 'assistant', 'due', iso(25, 21, 1)),
              message(3, 'user', 'tre', iso(26, 8, 56)),
              message(4, 'assistant', 'quattro', iso(26, 8, 57)),
              message(5, 'user', 'cinque', iso(27, 9, 30)),
              message(6, 'assistant', 'sei', iso(27, 9, 31)),
            ]),
          );
        }
        if (url === '/agent/run') {
          return Promise.resolve(
            sseResponse(
              withTurnSeqs(
                [
                  { type: 'RUN_STARTED', threadId: 'c-1', runId: 'r' },
                  { type: 'TEXT_MESSAGE_START', messageId: 'a' },
                  { type: 'TEXT_MESSAGE_CONTENT', messageId: 'a', delta: 'otto' },
                  { type: 'RUN_FINISHED', threadId: 'c-1', runId: 'r' },
                ],
                7,
                8,
              ),
            ),
          );
        }
        return Promise.resolve(jsonResponse(url.startsWith('/api/conversations/') ? {} : []));
      }),
    );
    renderChat(<ExternalStoreChat threadId="c-1" />);
    await screen.findByText('sei');
    expect(lines()).toMatchObject([
      { short: '25 dic, 21:00' },
      { short: '26 dic, 8:56' },
      { short: '9:30' },
    ]);
    expect(lines().map(({ above }) => above)).toEqual([
      expect.stringContaining('uno'),
      expect.stringContaining('tre'),
      expect.stringContaining('cinque'),
    ]);

    const field = screen.getByRole('textbox');
    fireEvent.change(field, { target: { value: 'sette' } });
    fireEvent.keyDown(field, { key: 'Enter', code: 'Enter' });
    await screen.findByText('otto');
    expect(lines().map(({ short }) => short)).toEqual([
      '25 dic, 21:00',
      '26 dic, 8:56',
      '9:30',
      '18:00',
    ]);
    expect(lines().at(-1)?.above).toContain('sette');
  });
});
