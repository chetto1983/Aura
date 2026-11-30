import { describe, expect, it } from 'vitest';
import { snapshotToThreadMessages } from '../sseAdapter_snapshot';
import { toolStatus } from '../toolStatus';

describe('persisted tool outcomes', () => {
  it.each([true, false])('keeps the native error flag with a preceding call: %s', (paired) => {
    const result =
      'error: previous result unknown after crash recovery for tool "shell_exec"; verify before re-running this tool call.';
    const messages = snapshotToThreadMessages({
      type: 'MESSAGES_SNAPSHOT',
      messages: [
        ...(paired
          ? [
              {
                role: 'assistant',
                toolCalls: [
                  {
                    id: 'call-1',
                    type: 'function',
                    function: { name: 'shell_exec', arguments: '{}' },
                  },
                ],
              },
            ]
          : []),
        { role: 'tool', toolCallId: 'call-1', content: result, isError: true },
      ],
    });
    const content = messages[0]?.content;
    const part = typeof content === 'string' ? undefined : content?.[0];
    expect(part?.type).toBe('tool-call');
    if (part?.type !== 'tool-call') throw new Error('tool part missing');
    expect(part.result).toBe(result);
    expect(part.isError).toBe(true);
    expect(toolStatus({ result, isError: part.isError })).toBe('error');
  });

  // The server reads a refusal from the call's end row (spec 2026-10-12): a reload shows
  // the same neutral Refused the live stream showed, whether or not the call is paired.
  it.each([true, false])(
    'replays a refused call as refused with a preceding call: %s',
    (paired) => {
      const result = 'error: tool dispatch denied by policy: "web_search" is denied';
      const messages = snapshotToThreadMessages({
        type: 'MESSAGES_SNAPSHOT',
        messages: [
          ...(paired
            ? [
                {
                  role: 'assistant',
                  toolCalls: [
                    {
                      id: 'call-1',
                      type: 'function',
                      function: { name: 'web_search', arguments: '{}' },
                    },
                  ],
                },
              ]
            : []),
          { role: 'tool', toolCallId: 'call-1', content: result, isError: true, refused: true },
        ],
      });
      const content = messages[0]?.content;
      const part = typeof content === 'string' ? undefined : content?.[0];
      if (part?.type !== 'tool-call') throw new Error('tool part missing');
      const refused = (part as { refused?: unknown }).refused === true;
      expect(part.isError).toBe(true);
      expect(refused).toBe(true);
      expect(toolStatus({ result, isError: part.isError, refused })).toBe('refused');
    },
  );

  // The server reads a held call from its tool turn's flag (migration 0163), never from the
  // text: a reload shows "Not run" where the live stream showed it, not "Completed".
  it('replays a held call as not run, neither failed nor refused', () => {
    const result = 'Not run: this call comes after board in a batch that runs in order.';
    const messages = snapshotToThreadMessages({
      type: 'MESSAGES_SNAPSHOT',
      messages: [
        {
          role: 'assistant',
          toolCalls: [
            { id: 'call-1', type: 'function', function: { name: 'board', arguments: '{}' } },
          ],
        },
        { role: 'tool', toolCallId: 'call-1', content: result, held: true },
      ],
    });
    const content = messages[0]?.content;
    const part = typeof content === 'string' ? undefined : content?.[0];
    if (part?.type !== 'tool-call') throw new Error('tool part missing');
    const held = (part as { held?: unknown }).held === true;
    expect(held).toBe(true);
    expect(part.isError).toBeUndefined();
    expect(toolStatus({ result, held })).toBe('notRun');
  });

  // A parked call that may have run but whose result never landed ends unknown (FW1b P338d):
  // the server keeps isError and adds outcomeUnknown, and the card reads Interrupted, not Error.
  it('replays a call whose outcome is unknown as interrupted, not as an error', () => {
    const result = 'unknown: skill_manage may have run; its result was not recorded.';
    const messages = snapshotToThreadMessages({
      type: 'MESSAGES_SNAPSHOT',
      messages: [
        {
          role: 'assistant',
          toolCalls: [
            { id: 'call-1', type: 'function', function: { name: 'skill_manage', arguments: '{}' } },
          ],
        },
        {
          role: 'tool',
          toolCallId: 'call-1',
          content: result,
          isError: true,
          outcomeUnknown: true,
        },
      ],
    });
    const content = messages[0]?.content;
    const part = typeof content === 'string' ? undefined : content?.[0];
    if (part?.type !== 'tool-call') throw new Error('tool part missing');
    const outcomeUnknown = (part as { outcomeUnknown?: unknown }).outcomeUnknown === true;
    expect(outcomeUnknown).toBe(true);
    expect(part.isError).toBe(true);
    expect(toolStatus({ result, isError: part.isError, outcomeUnknown })).toBe('interrupted');
  });

  // FW1b P219: the server marks every call parked for approval, whatever its state since; the
  // part keeps the mark so a reattached tab can tell the parked turn from the run's own rows.
  it('keeps the parked mark of a call parked for approval', () => {
    const messages = snapshotToThreadMessages({
      type: 'MESSAGES_SNAPSHOT',
      messages: [
        {
          role: 'assistant',
          toolCalls: [
            {
              id: 'call-1',
              type: 'function',
              function: { name: 'skill_manage', arguments: '{}' },
              parked: true,
            },
            { id: 'call-2', type: 'function', function: { name: 'read_notes', arguments: '{}' } },
          ],
        },
      ],
    });
    const content = messages[0]?.content;
    if (typeof content === 'string' || content === undefined) throw new Error('parts missing');
    expect(content.map((part) => (part as { parked?: unknown }).parked)).toEqual([true, undefined]);
  });

  // A turn paused on ask_user has no result for that call yet. The server marks it
  // awaitingInput instead of pairing it with the crash-recovery error, and the card
  // shows it still open rather than failed or interrupted.
  it('shows a call awaiting the person as running, not failed', () => {
    const messages = snapshotToThreadMessages({
      type: 'MESSAGES_SNAPSHOT',
      messages: [
        {
          role: 'assistant',
          toolCalls: [
            {
              id: 'call-ask',
              type: 'function',
              function: { name: 'ask_user', arguments: '{"kind":"choice"}' },
              awaitingInput: true,
            },
          ],
        },
      ],
    });
    const content = messages[0]?.content;
    const part = typeof content === 'string' ? undefined : content?.[0];
    if (part?.type !== 'tool-call') throw new Error('tool part missing');
    const awaitingInput = (part as { awaitingInput?: unknown }).awaitingInput === true;
    expect(awaitingInput).toBe(true);
    const complete = { type: 'complete' as const };
    expect(toolStatus({ awaitingInput, partStatus: complete })).toBe('running');
    expect(toolStatus({ awaitingInput, result: 'Here in this chat', partStatus: complete })).toBe(
      'done',
    );
    expect(toolStatus({ partStatus: complete })).toBe('interrupted');
  });
});
