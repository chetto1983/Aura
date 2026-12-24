import { useState } from 'react';
import type { AnswerOutcome } from './approvalState';
import type { Approval } from './useApprovals';
import type { ApprovalResolution } from './useThreadApprovals';

// The approvals of a turn share one card and are decided one at a time (spec 2026-12-22). This is
// what that card remembers and the server's list does not: the order, the open line, and the
// lines already closed, until nothing waits any more.

// 'gone' is closed elsewhere, as far as the last list says; the others are closed here. 'approved'
// has not begun, 'begun' was let go: a run started, or a worker has it. 'unsettled' was approved, and
// a Stop leaves it unknown whether it was carried out.
type LineState = 'waiting' | 'gone' | 'approved' | 'begun' | 'unsettled' | 'declined' | 'cancelled';
type Decision = 'approved' | 'begun' | 'declined';

export interface ApprovalLine {
  readonly approval: Approval;
  readonly state: LineState;
}

export interface ApprovalGroup {
  readonly lines: readonly ApprovalLine[];
  /** The open line's token. */
  readonly open: string | undefined;
  /** Counts the lines that opened by themselves, across groups: a new one comes into view and
   *  takes the focus. */
  readonly opened: number;
  /** Counts every opening, by hand too: a new one pauses the answers. */
  readonly shown: number;
  /** Counts the groups: a new one shares nothing with the last. */
  readonly id: number;
  /** The turn waits for another card, in this group or not: what was approved has not run yet. */
  readonly held: boolean;
  /** The conversation that the person is stopping, from the press to the server's word. */
  readonly stopping: string | undefined;
}

export type GroupEvent =
  | {
      readonly type: 'listed';
      readonly approvals: readonly Approval[];
      readonly callIds: readonly string[];
    }
  | {
      readonly type: 'decided';
      readonly approval: Approval;
      readonly state: Decision;
      /** The turn still waits for another card (ApprovalGroup.held). */
      readonly held: boolean;
      /** Decided outside the card: no other line opens and takes the focus from there. */
      readonly outside?: boolean;
    }
  | { readonly type: 'cancelled'; readonly token: string }
  /** A run went on from the answers: what was approved is in its hands. */
  | { readonly type: 'begun' }
  /** Stop was pressed; running says whether a run was on. */
  | { readonly type: 'stopping'; readonly conversationId: string; readonly running: boolean }
  /** The Stop of a conversation is over; taken says whether it went through. */
  | { readonly type: 'stopped'; readonly conversationId: string; readonly taken: boolean }
  | { readonly type: 'toggled'; readonly token: string };

export const NO_GROUP: ApprovalGroup = {
  lines: [],
  open: undefined,
  opened: 0,
  shown: 0,
  id: 0,
  held: false,
  stopping: undefined,
};

export function waits(line: ApprovalLine): boolean {
  return line.state === 'waiting';
}

export function approvalGroup(group: ApprovalGroup, event: GroupEvent): ApprovalGroup {
  switch (event.type) {
    case 'listed':
      return listed(group, event.approvals, event.callIds);
    case 'decided':
      return decided(group, event);
    case 'cancelled':
      return cancelled(group, event.token);
    case 'begun':
      return group.held ? group : moved(group, (line) => line.state === 'approved', 'begun');
    case 'stopping':
      return stopping(group, event);
    case 'stopped':
      return stopped(group, event);
    case 'toggled':
      return group.open === event.token
        ? { ...group, open: undefined }
        : { ...group, open: event.token, shown: group.shown + 1 };
  }
}

function listed(
  group: ApprovalGroup,
  approvals: readonly Approval[],
  callIds: readonly string[],
): ApprovalGroup {
  const pending = new Map(
    approvals
      .filter((row) => row.kind === 'approval' && row.terminal !== true)
      .map((row) => [row.token, row]),
  );
  const isListed = ({ approval }: ApprovalLine) => pending.has(approval.token);
  const wasOver = !group.lines.some(waits);
  const conversation = approvals[0]?.conversation_id;
  const kept = group.lines.filter(
    (line) => line.approval.conversation_id === conversation && (!wasOver || isListed(line)),
  );
  const known = new Set(kept.map((line) => line.approval.token));
  const lines = inCallOrder(
    [
      ...kept.map((line) => relisted(line, pending.get(line.approval.token))),
      ...[...pending.values()]
        .filter((row) => !known.has(row.token))
        .map((approval): ApprovalLine => ({ approval, state: 'waiting' })),
    ],
    callIds,
  );
  const waiting = lines.some(waits);
  // A line closed here that the list has not let go of yet keeps the group: without it that row
  // would read as waiting again.
  if (!waiting && !lines.some(isListed)) {
    return group.lines.length === 0 ? group : { ...group, lines: [], open: undefined };
  }
  if (kept.length === 0) return openNext({ ...group, lines, id: group.id + 1, held: false });
  if (wasOver && waiting) return openNext({ ...group, lines });
  const same =
    lines.length === group.lines.length && lines.every((line, at) => line === group.lines[at]);
  return same ? group : { ...group, lines };
}

/** A line after a new list: one that waited and is not in it was closed elsewhere, and one closed
 *  here keeps what it was closed on. */
function relisted(line: ApprovalLine, row: Approval | undefined): ApprovalLine {
  if (!waits(line) && line.state !== 'gone') return line;
  if (row === undefined) return waits(line) ? { ...line, state: 'gone' } : line;
  return row === line.approval && waits(line) ? line : { approval: row, state: 'waiting' };
}

// The server's order is arbitrary for calls made together; the thread knows the order Aura made
// them in. A call the thread does not know goes last, and keeps its place there.
function inCallOrder(lines: ApprovalLine[], callIds: readonly string[]): ApprovalLine[] {
  const place = ({ approval }: ApprovalLine) => {
    // The last one: call ids repeat across rounds.
    const at = callIds.lastIndexOf(approval.tool_call_id ?? '');
    return at < 0 ? callIds.length : at;
  };
  return lines.sort((left, right) => place(left) - place(right));
}

/** The line keeps the approval as it was answered, with the texts corrected in it. */
function decided(
  group: ApprovalGroup,
  { approval, state, held, outside = false }: Extract<GroupEvent, { type: 'decided' }>,
): ApprovalGroup {
  const line = group.lines.find((other) => other.approval.token === approval.token);
  if (line === undefined || (!waits(line) && line.state !== 'gone')) return group;
  // Who has it by now does not hear the Stop.
  const closed: LineState = state === 'begun' && isStopping(group, line) ? 'unsettled' : state;
  const next = {
    ...group,
    held,
    lines: group.lines.map((other) => (other === line ? { approval, state: closed } : other)),
  };
  // A line the person opened by hand meanwhile is under their pointer: it stays.
  const reading = next.lines.some((other) => waits(other) && other.approval.token === group.open);
  return reading || outside ? next : openNext(next);
}

// Every line that waited, whichever carried the cancel, and what was approved and had not run: the
// run they waited for is over.
function cancelled(group: ApprovalGroup, token: string): ApprovalGroup {
  if (!group.lines.some(({ approval }) => approval.token === token)) return group;
  const over = (line: ApprovalLine) => waits(line) || (group.held && line.state === 'approved');
  return {
    ...group,
    lines: group.lines.map((line) => (over(line) ? { ...line, state: 'cancelled' } : line)),
  };
}

/** The group with the lines that match moved on to a state, or itself when none does. */
function moved(
  group: ApprovalGroup,
  matches: (line: ApprovalLine) => boolean,
  state: LineState,
): ApprovalGroup {
  if (!group.lines.some(matches)) return group;
  const lines = group.lines.map((line) => (matches(line) ? { ...line, state } : line));
  return { ...group, lines };
}

const isStopping = (group: ApprovalGroup, { approval }: ApprovalLine) =>
  group.stopping === approval.conversation_id;

/** A run that is on may have carried out what it was given. */
function stopping(
  group: ApprovalGroup,
  { conversationId, running }: Extract<GroupEvent, { type: 'stopping' }>,
): ApprovalGroup {
  const next = { ...group, stopping: conversationId };
  if (!running) return next;
  const given = (line: ApprovalLine) =>
    isStopping(next, line) &&
    (line.state === 'begun' || (line.state === 'approved' && !group.held));
  return moved(next, given, 'unsettled');
}

function stopped(
  group: ApprovalGroup,
  { conversationId, taken }: Extract<GroupEvent, { type: 'stopped' }>,
): ApprovalGroup {
  const over = { ...group, stopping: undefined };
  const waited = ({ approval, state }: ApprovalLine) =>
    state === 'approved' && approval.conversation_id === conversationId;
  if (taken) return moved({ ...over, held: false }, waited, 'cancelled');
  // One held for another card goes on waiting for it.
  return group.held ? over : moved(over, waited, 'unsettled');
}

function openNext(group: ApprovalGroup): ApprovalGroup {
  const next = group.lines.find(waits)?.approval.token;
  if (next === undefined) return group;
  return {
    ...group,
    open: next,
    opened: group.opened + 1,
    shown: group.shown + 1,
  };
}

/** What an answer makes of its line. A worker goes on by itself, and so does the server. */
export function decisionOf({ action, outcome }: ApprovalResolution): Decision {
  if (action !== 'accept' || outcome === 'rejected') return 'declined';
  return outcome === 'approved' || outcome === 'continued' ? 'begun' : 'approved';
}

/** How a line closed, for the words it shows; none while it waits or when it was closed elsewhere. */
export function lineOutcome(group: ApprovalGroup, line: ApprovalLine): AnswerOutcome | undefined {
  switch (line.state) {
    case 'approved':
      if (group.held) return 'held';
      return isStopping(group, line) ? 'stopping' : 'answered';
    case 'begun':
      return 'answered';
    case 'unsettled':
      return 'stopping';
    case 'declined':
    case 'cancelled':
      return line.state;
    default:
      return undefined;
  }
}

export interface ThreadApprovalGroup {
  readonly group: ApprovalGroup;
  readonly decided: (approval: Approval, state: Decision, held: boolean) => void;
  readonly decidedOutside: (approval: Approval, state: Decision, held: boolean) => void;
  /** The run was cancelled through this line. */
  readonly cancelled: (token: string) => void;
  readonly stopping: (conversationId: string, running: boolean) => void;
  /** The lines that wait stay open. */
  readonly stopped: (conversationId: string, taken: boolean) => void;
  readonly toggle: (token: string) => void;
}

interface Held {
  readonly group: ApprovalGroup;
  readonly approvals?: readonly Approval[];
  readonly calls?: string;
  readonly runs?: number;
}

/** The group of the thread's approvals. callIds are the thread's tool calls, in order, and runs
 *  counts the runs that went on from its answers. */
export function useApprovalGroup(
  approvals: readonly Approval[],
  callIds: readonly string[],
  runs = 0,
): ThreadApprovalGroup {
  const [held, setHeld] = useState<Held>({ group: NO_GROUP });
  const calls = callIds.join('\n');
  let group = held.group;
  // While rendering, not in an effect: no commit then draws one thread's lines in another, or a
  // new row outside the card.
  if (held.approvals !== approvals || held.calls !== calls || held.runs !== runs) {
    if (runs !== (held.runs ?? runs)) group = approvalGroup(group, { type: 'begun' });
    group = approvalGroup(group, { type: 'listed', approvals, callIds });
    setHeld({ group, approvals, calls, runs });
  }
  const send = (event: GroupEvent) => {
    setHeld((current) => ({ ...current, group: approvalGroup(current.group, event) }));
  };
  return {
    group,
    decided: (approval, state, held) => {
      send({ type: 'decided', approval, state, held });
    },
    decidedOutside: (approval, state, held) => {
      send({ type: 'decided', approval, state, held, outside: true });
    },
    cancelled: (token) => {
      send({ type: 'cancelled', token });
    },
    stopping: (conversationId, running) => {
      send({ type: 'stopping', conversationId, running });
    },
    stopped: (conversationId, taken) => {
      send({ type: 'stopped', conversationId, taken });
    },
    toggle: (token) => {
      send({ type: 'toggled', token });
    },
  };
}
