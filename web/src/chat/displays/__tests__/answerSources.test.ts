import { describe, expect, it } from 'vitest';
import { snapshotToThreadMessages } from '../../sseAdapter_snapshot';
import { turnSources } from '../answerSources';
import type { DisplaySource } from '../types';

const source = (index: number, over: Partial<DisplaySource> = {}): DisplaySource => ({
  ref_id: `src-${String(index)}`,
  index,
  ...over,
});

const USER = { role: 'user', content: 'q' };
const TEXT = { role: 'assistant', content: [{ type: 'text', text: 'So [1].' }] };
const web = (sources: readonly DisplaySource[], type = 'web_result') => ({
  role: 'assistant',
  content: [{ type: 'tool-call', display: { type, tool_call_id: 'c', sources } }],
});

describe('turnSources', () => {
  it('takes the latest list the turn had sent, across its messages', () => {
    const first = [source(1)];
    const latest = [source(1, { unread: 'http_error status 403' }), source(2)];
    const messages = [USER, web(first), web(latest, 'sources'), TEXT];
    expect(turnSources(messages, 3)).toBe(latest);
    // A message only cites what was listed before it was written.
    expect(turnSources(messages, 1)).toBe(first);
  });

  it('keeps the list when the person writes while Aura works', () => {
    const list = [source(1)];
    const messages = [USER, web(list), USER, USER, TEXT, USER, TEXT];
    expect(turnSources(messages, 4)).toBe(list);
    // The next question follows an answer, so it starts from nothing.
    expect(turnSources(messages, 6)).toHaveLength(0);
  });

  it('reads the same boundary from a reloaded conversation', () => {
    const call = (id: string, sources: readonly DisplaySource[]) => [
      {
        role: 'assistant',
        content: '',
        toolCalls: [
          {
            id,
            type: 'function',
            function: { name: 'web_search', arguments: '{}' },
            display: { type: 'web_result', tool_call_id: id, web_results: [], sources },
          },
        ],
      },
      { role: 'tool', toolCallId: id, content: '{"results":[]}' },
    ];
    const rows = [
      { role: 'user', content: 'q' },
      ...call('c1', [source(1)]),
      { role: 'user', content: 'only this year' },
      { role: 'assistant', content: 'So [1].' },
      { role: 'user', content: 'thanks' },
      { role: 'assistant', content: 'You are welcome.' },
    ];
    const messages = snapshotToThreadMessages({
      type: 'MESSAGES_SNAPSHOT',
      messages: rows.map((row, i) => ({
        ...row,
        id: `msg-${String(i + 1)}`,
        parentId: i === 0 ? null : `msg-${String(i)}`,
      })),
    });
    expect(messages.map((m) => m.role)).toEqual([
      'user',
      'assistant',
      'user',
      'assistant',
      'user',
      'assistant',
    ]);
    expect(turnSources(messages, 3)).toEqual([source(1)]);
    expect(turnSources(messages, 5)).toHaveLength(0);
  });

  it('never takes the list of another turn', () => {
    const first = [source(1)];
    const messages = [USER, web(first), TEXT, USER, TEXT, USER, web([source(1), source(2)]), TEXT];
    expect(turnSources(messages, 4)).toHaveLength(0);
    expect(turnSources(messages, 2)).toBe(first);
  });

  it('gives the same empty list each time, so a reader of it does not render again', () => {
    expect(turnSources([USER, TEXT], 1)).toBe(turnSources([USER, TEXT], 1));
  });
});
