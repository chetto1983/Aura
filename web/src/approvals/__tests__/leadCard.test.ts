import { describe, expect, it } from 'vitest';
import type { ElicitationItem } from '../../questions/useThreadElicitations';
import { approvalGroup, NO_GROUP } from '../approvalGroup';
import { groupLeadId, leadCardId } from '../leadCard';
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

const listed = (...approvals: readonly Approval[]) =>
  approvalGroup(NO_GROUP, { type: 'listed', approvals, callIds: [] });

describe('leadCardId', () => {
  it('takes the first waiting card in the order the thread draws them', () => {
    const rows = [approval('a'), approval('b')];
    expect(leadCardId([draft('d')], rows, listed(...rows), [form('f')])).toBe('d');
    expect(leadCardId([], rows, listed(...rows), [form('f')])).toBe('group:1');
    expect(leadCardId([], [], NO_GROUP, [form('f'), form('g')])).toBe('f');
  });

  it('skips the ones already closed', () => {
    const rows = [approval('a', true), approval('b')];
    expect(leadCardId([draft('d', 'sent')], rows, listed(...rows), [form('f', 'accepted')])).toBe(
      'group:1',
    );
  });

  it('is new for each line that opens by itself, and only for those', () => {
    const rows = [approval('a'), approval('b')];
    const group = listed(...rows);
    const elsewhere = approvalGroup(group, {
      type: 'listed',
      approvals: rows.slice(1),
      callIds: [],
    });
    expect(leadCardId([], rows.slice(1), elsewhere, [])).toBe(groupLeadId(group));
    const next = approvalGroup(group, {
      type: 'decided',
      resolution: { approval: approval('a'), action: 'accept', outcome: 'continue' },
    });
    expect(leadCardId([], rows, next, [])).toBe('group:2');
  });

  it('leaves an approval decided here, though the server still lists it', () => {
    const group = approvalGroup(listed(approval('a')), {
      type: 'decided',
      resolution: { approval: approval('a'), action: 'accept', outcome: 'continue' },
    });
    expect(leadCardId([], [approval('a')], group, [form('f')])).toBe('f');
  });

  // The thread must not run to its bottom while the history that orders the calls is loading.
  it('counts an approval the group does not hold yet, and a question', () => {
    expect(leadCardId([], [approval('a')], NO_GROUP, [])).toBe('a');
    const question = { ...approval('q'), kind: 'clarification' };
    expect(leadCardId([], [question, approval('a')], listed(approval('a')), [])).toBe('q');
  });

  // Its receipt stays in the thread, and nobody has anything to decide about it.
  it('does not count an expired draft as a card waiting', () => {
    expect(leadCardId([draft('d', 'expired')], [], NO_GROUP, [])).toBeUndefined();
  });
});
