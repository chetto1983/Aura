import { describe, expect, it } from 'vitest';
import { turnSources } from '../answerSources';
import type { DisplaySource } from '../types';

const source = (index: number, over: Partial<DisplaySource> = {}): DisplaySource => ({
  ref_id: `src-${String(index)}`,
  index,
  cited: false,
  ...over,
});

const USER = { role: 'user', content: 'q' };
const TEXT = { role: 'assistant', content: [{ type: 'text', text: 'So [1].' }] };
const web = (sources: readonly DisplaySource[], type = 'web_result') => ({
  role: 'assistant',
  content: [{ type: 'tool-call', display: { type, tool_call_id: 'c', sources } }],
});

describe('turnSources', () => {
  it('takes the latest list of the turn, across its messages', () => {
    const latest = [source(1, { unread: 'http_error status 403' }), source(2)];
    const messages = [USER, web([source(1)]), web(latest, 'sources'), TEXT];
    expect(turnSources(messages, 3)).toBe(latest);
    // A message before the last list resolves against it too: the numbers never change.
    expect(turnSources(messages, 1)).toBe(latest);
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
