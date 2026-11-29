import { describe, expect, it } from 'vitest';
import type { ThreadMessageLike } from '@assistant-ui/react';
import type { Approval, ResolveAction } from '../../approvals/useApprovals';
import type { ApprovalResolution } from '../../approvals/useThreadApprovals';
import { refuseDeclinedCall } from '../ExternalStoreChat_folds';

function turn(...ids: readonly string[]): ThreadMessageLike {
  return {
    role: 'assistant',
    content: ids.map((toolCallId) => ({
      type: 'tool-call' as const,
      toolCallId,
      toolName: 'skill_manage',
      argsText: '{"action":"delete"}',
      awaitingInput: true,
    })),
  };
}

function resolution(action: ResolveAction, parked: string): ApprovalResolution {
  const approval: Approval = {
    token: 'park-1',
    conversation_id: 'c-1',
    kind: 'approval',
    question: 'Approve skill_manage (risk=destructive)?',
    priority: 80,
    tool_call_id: parked,
  };
  return { approval, action, attemptId: 'attempt-1' };
}

interface PaintedPart {
  type: string;
  toolCallId?: string;
  refused?: boolean;
  awaitingInput?: boolean;
}

function parts(messages: readonly ThreadMessageLike[]): PaintedPart[] {
  return messages.flatMap((message) =>
    typeof message.content === 'string' ? [] : (message.content as readonly PaintedPart[]),
  );
}

function refusedIds(messages: readonly ThreadMessageLike[]): string[] {
  return parts(messages)
    .filter((part) => part.type === 'tool-call' && part.refused === true)
    .map((part) => part.toolCallId ?? '');
}

describe('refuseDeclinedCall', () => {
  it('marks the call a declined tool approval parked, and nothing on an accept', () => {
    const messages = [turn('call-a', 'call-b')];
    const declined = refuseDeclinedCall(messages, resolution('decline', 'call-b'));
    expect(refusedIds(declined)).toEqual(['call-b']);
    // The refused call stops waiting: a parked call carries awaitingInput from the snapshot.
    expect(parts(declined).map((part) => part.awaitingInput)).toEqual([true, false]);
    expect(refuseDeclinedCall(messages, resolution('accept', 'call-b'))).toBe(messages);
  });

  // XS-G3: call ids repeat across rounds, and the fold has no turn seq to tell two carriers apart.
  // A reload paints the right one from the server's keyed set; painting the wrong call live is
  // worse than painting none.
  it('paints nothing when two calls of the thread carry the declined id', () => {
    const messages = [turn('call_x'), turn('call-b', 'call_x')];
    expect(refuseDeclinedCall(messages, resolution('decline', 'call_x'))).toBe(messages);
  });
});
