import { describe, expect, it } from 'vitest';
import type { ElicitationItem } from '../../questions/useThreadElicitations';
import { leadCardId } from '../leadCard';
import type { Approval } from '../useApprovals';
import type { MessageDraft, MessageDraftStatus } from '../useThreadMessageDrafts';

const draft = (id: string, status: MessageDraftStatus = 'pending'): MessageDraft => ({
  id,
  conversation_id: 'c-1',
  status,
  arguments: {},
  expires_at: '2027-01-01T00:00:00Z',
});

const approval = (token: string, terminal?: true): Approval => ({
  token,
  conversation_id: 'c-1',
  kind: 'approval',
  question: 'q',
  priority: 0,
  ...(terminal ? { terminal } : {}),
});

const form = (id: string, outcome?: 'accepted'): ElicitationItem => ({
  question: { run_id: 'r', id, server: 's', message: 'm', fields: [], deadline: '' },
  ...(outcome ? { outcome } : {}),
});

describe('leadCardId', () => {
  it('takes the first waiting card in the order the thread draws them', () => {
    expect(leadCardId([draft('d')], [approval('a')], [form('f')])).toBe('d');
    expect(leadCardId([], [approval('a'), approval('b')], [form('f')])).toBe('a');
    expect(leadCardId([], [], [form('f'), form('g')])).toBe('f');
  });

  it('skips the ones already closed', () => {
    expect(
      leadCardId(
        [draft('d', 'sent')],
        [approval('a', true), approval('b')],
        [form('f', 'accepted')],
      ),
    ).toBe('b');
  });

  // Its receipt stays in the thread, and nobody has anything to decide about it.
  it('does not count an expired draft as a card waiting', () => {
    expect(leadCardId([draft('d', 'expired')], [], [])).toBeUndefined();
  });
});
