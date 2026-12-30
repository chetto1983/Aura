import { describe, expect, it } from 'vitest';
import { messageInterruptedReason } from '../interruptedRound';
import { snapshotToThreadMessages } from '../sseAdapter_snapshot';

// Migration 0164: a round that ended with no answer is read from the turn's reason code, never
// from its English content, which stays the model's.
const NOTICE =
  '[run interrupted before it produced an answer: the run was stopped; the question above is unanswered — send it again to retry]';

function project(message: Record<string, unknown>) {
  const [projected] = snapshotToThreadMessages({
    type: 'MESSAGES_SNAPSHOT',
    messages: [{ id: 'msg-2', role: 'assistant', content: NOTICE, ...message }],
  });
  if (projected === undefined) throw new Error('no message projected');
  return projected;
}

function texts(message: ReturnType<typeof project>): string[] {
  if (typeof message.content === 'string') return [message.content];
  return message.content.flatMap((part) =>
    part.type === 'text' && typeof part.text === 'string' ? [part.text] : [],
  );
}

describe('persisted interrupted rounds', () => {
  it.each(['stopped', 'timeout', 'unavailable', 'permission', 'credit', 'invalid', 'internal'])(
    'carries the %s code and drops the English text',
    (code) => {
      const message = project({ interrupted: code });
      expect(messageInterruptedReason(message)).toBe(code);
      expect(texts(message).join('')).not.toContain('run interrupted');
    },
  );

  it('leaves an unmarked turn alone, even when its text is the same sentence', () => {
    const message = project({});
    expect(messageInterruptedReason(message)).toBeUndefined();
    expect(texts(message)).toEqual([NOTICE]);
  });

  it('shows the text as today for a code it does not know', () => {
    const message = project({ interrupted: 'meteor' });
    expect(messageInterruptedReason(message)).toBeUndefined();
    expect(texts(message)).toEqual([NOTICE]);
  });
});
