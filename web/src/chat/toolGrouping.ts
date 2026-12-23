import { messageBudgetLimit } from './budgetLimit';
import { generationState } from './generation/generationState';
import { messageInterruptedReason } from './interruptedRound';

// toolGrouping — which parts of a thread are one stretch of work: consecutive reasoning and tool
// calls, running ones included (spec 2026-12-22 §A turn's work in one line). History draws one
// assistant message per model call where the live stream draws one per run, so a stretch crosses
// assistant messages and ends only at what is drawn in the thread.

export const INLINE_DISPLAY_TYPES = new Set<unknown>([
  'system_event',
  'local_artifact',
  'swarm_report',
]);

/** The fields read from a message part; the runtime's part state is a superset. */
export interface WorkPart {
  readonly type: string;
  readonly text?: string;
  readonly toolCallId?: string;
  readonly toolName?: string;
  readonly argsText?: string;
  readonly result?: unknown;
  readonly isError?: boolean;
  readonly refused?: boolean;
  readonly held?: boolean;
  readonly outcomeUnknown?: boolean;
  readonly awaitingInput?: boolean;
  readonly display?: { readonly type?: string; readonly code?: { readonly cancelled?: boolean } };
  readonly mcpView?: unknown;
  readonly startedAt?: number;
  readonly finishedAt?: number;
  readonly durationMs?: number;
  readonly status?: { readonly type: string; readonly reason?: string };
}

export interface WorkMessage {
  readonly role: string;
  readonly parts: readonly WorkPart[];
  readonly status?: { readonly type: string; readonly reason?: string } | undefined;
  readonly metadata?: { readonly custom?: unknown } | undefined;
}

export interface WorkRun {
  /** Its turn and its place in it: the same when history redraws the stream it came from. */
  readonly key: string;
  /** The first member, which draws the whole run. */
  readonly lead: { readonly message: number; readonly part: number };
  readonly parts: readonly WorkPart[];
  /** The message holding the last member is still streaming. */
  readonly messageRunning: boolean;
  /** Nothing is drawn after the run: the next step would join it. */
  readonly isLast: boolean;
}

interface Layout {
  readonly runs: ReadonlyMap<string, WorkRun>;
  /** Messages that draw nothing: every part of theirs belongs to a run drawn earlier. */
  readonly silent: ReadonlySet<number>;
}

interface OpenRun {
  readonly key: string;
  readonly lead: { readonly message: number; readonly part: number };
  readonly members: { readonly at: string; readonly part: WorkPart }[];
  status: WorkMessage['status'];
}

/** Drawn inside a run; `blank` draws nothing and `drawn` is on its own and ends the run. */
function placeOf(part: WorkPart, messageRunning: boolean): 'work' | 'blank' | 'drawn' {
  if (part.type === 'reasoning') return 'work';
  if (part.type === 'text') return (part.text ?? '').trim() === '' ? 'blank' : 'drawn';
  if (part.type !== 'tool-call') return 'drawn';
  if (part.display !== undefined && INLINE_DISPLAY_TYPES.has(part.display.type)) return 'drawn';
  const running = messageRunning && part.result === undefined && part.isError !== true;
  const state = generationState(part.toolName ?? '', running ? 'running' : 'complete', part.result);
  return state === 'fallback' ? 'work' : 'drawn';
}

/** A call left without a result in a turn the thread has moved past waits for nothing. */
function settled(part: WorkPart): WorkPart {
  return part.status?.type === 'requires-action' ? { ...part, status: { type: 'complete' } } : part;
}

/** The reducer leaves an empty string for what a frame never brought. */
const ownOr = (own: string | undefined, lent: string | undefined) =>
  own === undefined || own === '' ? lent : own;

/** A call the thread stopped on: no result yet, and the person is asked about it. */
function awaitsAnswer(part: WorkPart): boolean {
  return (
    part.type === 'tool-call' &&
    part.result === undefined &&
    (part.awaitingInput === true || part.status?.type === 'requires-action')
  );
}

/**
 * A resumed run replays its parked call in a message of its own, and the tab keeps the parked
 * one (a reload-attach drops it instead, withoutRowsReplayedByRun). They are one step: the parked
 * part is left out and lends the replay the name and arguments a result that comes alone does not
 * carry. A later turn may reuse the id, so the pairing stops at the next user message.
 *
 * Done here and not where the resumed stream is folded: the reducer rebuilds the replay at every
 * frame, so what a fold lent it would be lost, and the parked message keeps its other parts.
 */
function withoutReplayedCalls(messages: readonly WorkMessage[]): readonly WorkMessage[] {
  const parked = new Map<string, { message: number; original: WorkPart; shown: WorkPart }>();
  const leftOut = new Set<WorkPart>();
  const lent = new Map<WorkPart, WorkPart>();
  messages.forEach((message, m) => {
    if (message.role === 'user') parked.clear();
    for (const part of message.parts) {
      const id = part.toolCallId;
      if (part.type !== 'tool-call' || id === undefined) continue;
      const earlier = parked.get(id);
      let shown = part;
      if (earlier !== undefined && earlier.message !== m) {
        const toolName = ownOr(part.toolName, earlier.shown.toolName);
        const argsText = ownOr(part.argsText, earlier.shown.argsText);
        shown = {
          ...part,
          ...(toolName !== undefined ? { toolName } : {}),
          ...(argsText !== undefined ? { argsText } : {}),
        };
        leftOut.add(earlier.original);
        lent.set(part, shown);
        parked.delete(id);
      }
      if (awaitsAnswer(part)) parked.set(id, { message: m, original: part, shown });
    }
  });
  if (leftOut.size === 0) return messages;
  return messages.map((message) => ({
    ...message,
    // A part left out stays as blank text, so the parts after it keep their index.
    parts: message.parts.map((part) =>
      leftOut.has(part) ? { type: 'text', text: '' } : (lent.get(part) ?? part),
    ),
  }));
}

/** What a message draws under its parts, which also ends a run. */
function hasNotice(message: WorkMessage): boolean {
  return (
    messageInterruptedReason(message as never) !== undefined ||
    messageBudgetLimit(message as never) !== undefined ||
    (message.status?.type === 'incomplete' && message.status.reason === 'error')
  );
}

function layOut(messages: readonly WorkMessage[]): Layout {
  const runs = new Map<string, WorkRun>();
  const silent = new Set<number>();
  let open: OpenRun | null = null;
  let turn = 0;
  let ordinal = 0;

  const close = (isLast: boolean) => {
    if (open === null) return;
    const { key, lead, members, status } = open;
    const run: WorkRun = {
      key,
      lead,
      parts: members.map(({ part }) => (isLast ? part : settled(part))),
      messageRunning: status?.type === 'running',
      isLast,
    };
    for (const { at } of members) runs.set(at, run);
    open = null;
  };

  withoutReplayedCalls(messages).forEach((message, m) => {
    if (message.role === 'user') {
      close(false);
      turn += 1;
      ordinal = 0;
      return;
    }
    let quiet = message.parts.length > 0;
    message.parts.forEach((part, p) => {
      const place = placeOf(part, message.status?.type === 'running');
      if (place === 'blank') return;
      if (place === 'drawn') {
        close(false);
        quiet = false;
        return;
      }
      if (open === null) {
        open = {
          key: `${String(turn)}.${String(ordinal)}`,
          lead: { message: m, part: p },
          members: [],
          status: message.status,
        };
        ordinal += 1;
        quiet = false;
      }
      open.members.push({ at: `${String(m)}:${String(p)}`, part });
      open.status = message.status;
    });
    if (hasNotice(message)) {
      close(false);
      quiet = false;
    }
    if (quiet) silent.add(m);
  });
  close(true);
  return { runs, silent };
}

const layouts = new WeakMap<readonly WorkMessage[], Layout>();

function layoutOf(messages: readonly WorkMessage[]): Layout {
  let layout = layouts.get(messages);
  if (layout === undefined) {
    layout = layOut(messages);
    layouts.set(messages, layout);
  }
  return layout;
}

/** The run a part belongs to, or null for a part drawn in the thread. */
export function workRun(
  messages: readonly WorkMessage[],
  messageIndex: number,
  partIndex: number,
): WorkRun | null {
  return layoutOf(messages).runs.get(`${String(messageIndex)}:${String(partIndex)}`) ?? null;
}

export function isSilentMessage(messages: readonly WorkMessage[], messageIndex: number): boolean {
  return layoutOf(messages).silent.has(messageIndex);
}
