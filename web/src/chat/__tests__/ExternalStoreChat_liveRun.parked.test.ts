import { describe, expect, it } from 'vitest';
import type { ThreadMessageLike } from '@assistant-ui/react';
import { withoutRowsReplayedByRun } from '../ExternalStoreChat_liveRun';

interface CallPart {
  type: 'tool-call';
  toolCallId: string;
  toolName: string;
  result?: string;
  awaitingInput?: boolean;
  parked?: boolean;
}

function call(toolCallId: string, result?: string): CallPart {
  return {
    type: 'tool-call',
    toolCallId,
    toolName: 'skill_manage',
    ...(result !== undefined ? { result } : {}),
  };
}

function callIds(message: ThreadMessageLike | undefined): string[] {
  if (message === undefined || typeof message.content === 'string') return [];
  return (message.content as readonly CallPart[]).map((part) => part.toolCallId);
}

describe('withoutRowsReplayedByRun', () => {
  // A message sent while the page follows a run stands after the run's turn.
  it('finds the run’s turn when a message joined after it, and keeps that message', () => {
    const persisted: ThreadMessageLike = { role: 'assistant', content: [call('T', 'found')] };
    const replay: ThreadMessageLike = { role: 'assistant', content: [call('T', 'found')] };
    const joined: ThreadMessageLike = { role: 'user', content: 'and the basil' };
    expect(withoutRowsReplayedByRun([persisted, replay, joined])).toEqual([replay, joined]);
  });

  // The parked turn made S (a sibling that ran), G (accepted) and D (declined). The continuation
  // runs G as its first step and replays it under its own id: only G leaves the snapshot's turn.
  it('continuation replays the accepted call under its id without dropping a declined sibling or a sibling result', () => {
    const user: ThreadMessageLike = { role: 'user', content: 'tidy up the skills' };
    const parkedTurn: ThreadMessageLike = {
      role: 'assistant',
      content: [
        call('S', 'notes read'),
        call('G'),
        call('D', 'The operator declined skill_manage.'),
      ],
    };
    const continuation: ThreadMessageLike = {
      role: 'assistant',
      content: [call('G', 'deleted'), { type: 'text', text: 'Done.' }],
    };

    const out = withoutRowsReplayedByRun([user, parkedTurn, continuation]);

    expect(out).toHaveLength(3);
    expect(out[0]).toBe(user);
    expect(callIds(out[1])).toEqual(['S', 'D']);
    const kept = out[1]?.content as readonly CallPart[];
    expect(kept.map((part) => part.result)).toEqual([
      'notes read',
      'The operator declined skill_manage.',
    ]);
    expect(out[2]).toBe(continuation);
  });

  it('drops a row the run persisted when the replay carries all of its calls', () => {
    const persisted: ThreadMessageLike = { role: 'assistant', content: [call('T', 'found')] };
    const replay: ThreadMessageLike = { role: 'assistant', content: [call('T', 'found')] };
    expect(withoutRowsReplayedByRun([persisted, replay])).toEqual([replay]);
  });

  // 2026-09-17: the run persisted this round as it went, preamble text included, and its replay
  // draws the same round again. The whole persisted row goes, or the preamble shows twice.
  it('drops a row the run persisted with its preamble text', () => {
    const persisted: ThreadMessageLike = {
      role: 'assistant',
      content: [{ type: 'text', text: 'Looking for the tool.' }, call('T', 'found')],
    };
    const replay: ThreadMessageLike = {
      role: 'assistant',
      content: [{ type: 'text', text: 'Looking for the tool.' }, call('T', 'found')],
    };
    expect(withoutRowsReplayedByRun([persisted, replay])).toEqual([replay]);
  });

  // The parked turn is not the run's row: its accepted call waits for this continuation, which
  // replays it. Only that call leaves; the turn keeps its text.
  it('keeps the text of a parked turn whose single call is replayed', () => {
    // The snapshot's own part shape (sseAdapter_snapshot ToolPart) carries the D20 mark.
    const waiting: CallPart = { ...call('G'), awaitingInput: true };
    const parkedTurn: ThreadMessageLike = {
      role: 'assistant',
      content: [{ type: 'text', text: 'I will delete the obsolete skill.' }, waiting],
    };
    const continuation: ThreadMessageLike = {
      role: 'assistant',
      content: [call('G', 'deleted'), { type: 'text', text: 'Done.' }],
    };

    const out = withoutRowsReplayedByRun([parkedTurn, continuation]);

    expect(out).toHaveLength(2);
    expect(out[0]?.content).toEqual([{ type: 'text', text: 'I will delete the obsolete skill.' }]);
    expect(out[1]).toBe(continuation);
  });

  // FW1b P219: a reload after the accepted call ran reads it as done, no longer waiting. The
  // snapshot's parked mark still tells the turn from the run's own rows, so its text stays.
  it('keeps the text of a parked turn whose single call already ran', () => {
    const ran: CallPart = { ...call('G', 'deleted'), parked: true };
    const parkedTurn: ThreadMessageLike = {
      role: 'assistant',
      content: [{ type: 'text', text: 'I will delete the obsolete skill.' }, ran],
    };
    const continuation: ThreadMessageLike = {
      role: 'assistant',
      content: [call('G', 'deleted'), { type: 'text', text: 'Done.' }],
    };

    const out = withoutRowsReplayedByRun([parkedTurn, continuation]);

    expect(out).toHaveLength(2);
    expect(out[0]?.content).toEqual([{ type: 'text', text: 'I will delete the obsolete skill.' }]);
    expect(out[1]).toBe(continuation);
  });

  it('returns the same list when the replay carries no earlier call', () => {
    const messages: ThreadMessageLike[] = [
      { role: 'assistant', content: [call('A', 'a')] },
      { role: 'assistant', content: [call('B')] },
    ];
    expect(withoutRowsReplayedByRun(messages)).toBe(messages);
  });
});
