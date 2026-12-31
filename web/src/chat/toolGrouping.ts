import type { SentEdit } from '../approvals/sentEdits';
import { messageBudgetLimit } from './budgetLimit';
import { generationState } from './generation/generationState';
import { messageInterruptedReason } from './interruptedRound';

// toolGrouping — which parts of a thread are one stretch of work: consecutive reasoning and tool
// calls, running ones included (spec 2026-12-22 §A turn's work in one line). History draws one
// assistant message per model call where the live stream draws one per run, so a stretch crosses
// assistant messages and ends only at what is drawn in the thread.
//
// Where the thread stands is read from one message, its last reply: running, stopped for the
// person, or over. An answer resumes the run in a message after the one that stopped, so none has
// to clear a flag; only a cancel adds no message, and settleApproval ends the one it cancels.

export const INLINE_DISPLAY_TYPES = new Set<unknown>(['system_event', 'local_artifact']);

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
  /** Parked for an approval; a question waits without it. */
  readonly parked?: boolean;
  /** What the person changed in the message the call sent. */
  readonly edits?: readonly SentEdit[];
  /** A question the person answered, whose answer has not come back from the server. */
  readonly answered?: boolean;
  readonly display?: { readonly type?: string; readonly code?: { readonly cancelled?: boolean } };
  readonly mcpView?: unknown;
  readonly startedAt?: number;
  readonly finishedAt?: number;
  readonly durationMs?: number;
  /** When the run it was in began and ended, null when that is not to be said (liveTimes). */
  readonly worked?: { readonly startedAt: number; readonly finishedAt: number } | null;
  readonly status?: { readonly type: string; readonly reason?: string };
}

export interface WorkMessage {
  readonly id?: string | undefined;
  readonly role: string;
  readonly parts: readonly WorkPart[];
  readonly status?: { readonly type: string; readonly reason?: string } | undefined;
  readonly metadata?: { readonly custom?: unknown } | undefined;
}

export interface WorkRun {
  readonly parts: readonly WorkPart[];
  /** One per part, the same when history redraws the stream it came from. */
  readonly keys: readonly string[];
  readonly progress: 'running' | 'waiting' | 'done';
  /** How long it took is not to be said: the thread stopped for the person during it, or was cut
   *  short after its last step, at a time nobody recorded. */
  readonly untimed: boolean;
  /** It called something before it stopped. Until history brings the call the person is asked
   *  about, that one step is all there is to see of two. */
  readonly stoppedAfterWork: boolean;
}

/** A part as its run shows it. */
export interface WorkStep {
  readonly run: WorkRun;
  readonly part: WorkPart;
  readonly key: string;
}

/** What a message draws: a run that begins in it, or a part on its own. */
export interface WorkSlot {
  readonly key: string;
  readonly index: number;
  readonly run: boolean;
}

interface Layout {
  /** By message and part. */
  readonly steps: ReadonlyMap<string, WorkStep>;
  readonly slots: readonly (readonly WorkSlot[])[];
  /** Messages that draw nothing: every part of theirs belongs to a run drawn earlier. */
  readonly silent: ReadonlySet<number>;
}

interface OpenRun {
  readonly turn: number;
  readonly members: { readonly at: string; readonly key: string; readonly part: WorkPart }[];
  /** Something is drawn after it: the next step begins another run. */
  ended: boolean;
  untimed: boolean;
  stoppedAfterWork: boolean;
}

const BLANK: WorkPart = { type: 'text', text: '' };

/** Drawn inside a run; `blank` draws nothing and `drawn` is on its own and ends the run. */
function placeOf(part: WorkPart, messageRunning: boolean): 'work' | 'blank' | 'drawn' {
  if (part.type === 'reasoning') return 'work';
  if (part.type === 'text') return (part.text ?? '').trim() === '' ? 'blank' : 'drawn';
  if (part.type !== 'tool-call') return 'drawn';
  // A background job is told under Aura's figure and in Attività, never in the chat.
  if (part.toolName === 'swarm_spawn' || part.toolName === 'swarm_control') return 'blank';
  if (part.display !== undefined && INLINE_DISPLAY_TYPES.has(part.display.type)) return 'drawn';
  const running = messageRunning && part.result === undefined && part.isError !== true;
  const state = generationState(part.toolName ?? '', running ? 'running' : 'complete', part.result);
  return state === 'fallback' ? 'work' : 'drawn';
}

/** A call history says the person is asked about. The stream sends no part for it. */
function awaits(part: WorkPart): boolean {
  return part.type === 'tool-call' && part.awaitingInput === true && part.result === undefined;
}

/** A message Aura wrote by herself, as the server marks it. */
export function isRecord({ metadata }: Pick<WorkMessage, 'metadata'>): boolean {
  return (metadata?.custom as { record?: unknown } | undefined)?.record === true;
}

function isPaused(message: WorkMessage): boolean {
  return message.status?.type === 'requires-action' || message.parts.some(awaits);
}

/** Paused, or ended by a cancel at its pause (settleApproval). */
function stoppedForPerson(message: WorkMessage): boolean {
  return isPaused(message) || message.status?.reason === 'tool-calls';
}

/**
 * The resumed run replays an approved call in a message of its own, while history's part still
 * waits. They are one step, drawn where the call was made, as the next history draws it. Only a
 * waiting call pairs with a later one, since call ids repeat across rounds.
 */
function replaysInPlace(messages: readonly WorkMessage[]): ReadonlyMap<WorkPart, WorkPart> {
  const drawnAs = new Map<WorkPart, WorkPart>();
  const waiting = new Map<string, WorkPart>();
  for (const message of messages) {
    if (message.role === 'user') waiting.clear();
    for (const part of message.parts) {
      const id = part.toolCallId ?? '';
      if (awaits(part)) {
        waiting.set(id, part);
        continue;
      }
      const asked = part.type === 'tool-call' ? waiting.get(id) : undefined;
      if (asked === undefined) continue;
      waiting.delete(id);
      if (placeOf(part, message.status?.type === 'running') !== 'work') {
        drawnAs.set(asked, BLANK);
        continue;
      }
      // Named as it was asked: what the dedup guard answers has no name, and the accepted
      // arguments come back in another key order.
      const { toolName = '', argsText = '', edits = part.edits } = asked;
      drawnAs.set(asked, { ...part, toolName, argsText, ...(edits && { edits }) });
      drawnAs.set(part, BLANK);
    }
  }
  return drawnAs;
}

/** A part whose pause is over, though nothing has said yet how its call ended. */
function pastPause(part: WorkPart, resumed: boolean): WorkPart {
  if (!awaits(part)) return part;
  if (part.toolName === 'ask_user') return { ...part, awaitingInput: false, answered: true };
  // An approved call runs next. A withheld message has no record of its answer in the thread.
  const runs = resumed && part.parked === true;
  return { ...part, awaitingInput: false, status: { type: runs ? 'running' : 'complete' } };
}

/** Whether it failed or was stopped with a step as the last thing it did. The error it failed with
 *  is its last text, and the server gives that the time of the step before it. */
function cutAfterStep({ status, parts }: WorkMessage, drawn: readonly WorkSlot[]): boolean {
  if (status?.type !== 'incomplete') return false;
  if (status.reason === 'cancelled') return drawn.at(-1)?.run ?? true;
  if (status.reason !== 'error') return false;
  return drawn.filter(({ index }) => index !== parts.length - 1).at(-1)?.run ?? true;
}

/** What a message draws under its parts, which also ends a run. */
function hasNotice(message: WorkMessage): boolean {
  return (
    messageInterruptedReason(message as never) !== undefined ||
    messageBudgetLimit(message as never) !== undefined ||
    (message.status?.type === 'incomplete' && message.status.reason === 'error')
  );
}

/** Tells the nth thing of a name from the others. */
function counter(): (name: string) => string {
  const seen = new Map<string, number>();
  return (name) => {
    const nth = seen.get(name) ?? 0;
    seen.set(name, nth + 1);
    return `${name}#${String(nth)}`;
  };
}

/** Names a turn's steps by what its history keeps: a call by its id, and reasoning by the calls
 *  before it, since of a turn's reasoning only the answer's comes back. The turn is named by a
 *  message's id and not by its place, which moves when turns come above it. */
function stepKeys(turn: string): (part: WorkPart) => string {
  const nth = counter();
  let calls = 0;
  return (part) => {
    const isCall = part.type === 'tool-call';
    const name = isCall ? (part.toolCallId ?? '') : `${part.type}@${String(calls)}`;
    if (isCall) calls += 1;
    return `${turn}:${nth(name)}`;
  };
}

function layOut(messages: readonly WorkMessage[]): Layout {
  const found: OpenRun[] = [];
  const silent = new Set<number>();
  const drawnAs = replaysInPlace(messages);
  // Not always the last message: one sent while a run streams comes after the reply that still
  // streams, and the runtime then adds an empty running one of its own.
  const streaming = messages.findIndex(({ status }) => status?.type === 'running');
  // A result Aura wrote by herself ends no turn: under a waiting card the call still waits.
  const lastReply = messages.findLastIndex((m) => m.role !== 'user' && !isRecord(m));
  const endAt = streaming < 0 ? lastReply : streaming;
  const end = messages[endAt];
  const running = end?.status?.type === 'running';
  const paused = end !== undefined && !running && isPaused(end);
  const lastTurn = messages.slice(0, endAt + 1).filter(({ role }) => role === 'user').length;
  let open: OpenRun | null = null;
  let turn = 0;
  // What stands before the first question goes by its own first message.
  let keyOf = stepKeys(messages[0]?.id ?? '');

  const close = () => {
    if (open !== null) open.ended = true;
    open = null;
  };

  const slots = messages.map((message, m) => {
    const drawn: WorkSlot[] = [];
    if (message.role === 'user') {
      if (m < endAt) close();
      turn += 1;
      keyOf = stepKeys(message.id ?? String(turn));
      return drawn;
    }
    const slotKey = counter();
    message.parts.forEach((original, p) => {
      const shown = drawnAs.get(original) ?? original;
      const place = placeOf(shown, message.status?.type === 'running');
      if (place === 'blank') return;
      const key = keyOf(shown);
      if (place === 'drawn') {
        close();
        drawn.push({ key: slotKey(shown.toolCallId ?? shown.type), index: p, run: false });
        return;
      }
      if (open === null) {
        open = { turn, members: [], ended: false, untimed: false, stoppedAfterWork: false };
        found.push(open);
        // Not named by its first part: history takes a run's first reasoning away.
        drawn.push({ key: slotKey('run'), index: p, run: true });
      }
      const waits = paused && message === end;
      const part = waits ? shown : pastPause(shown, running && turn === lastTurn);
      open.members.push({ at: `${String(m)}:${String(p)}`, key, part });
    });
    const stopped = found.at(-1);
    if (stopped?.turn === turn && cutAfterStep(message, drawn)) stopped.untimed = true;
    if (stopped?.turn === turn && stoppedForPerson(message)) {
      stopped.untimed = true;
      // Every call made beside the one asked about has its result by the time the run stops.
      stopped.stoppedAfterWork ||= stopped.members.some(({ part }) => part.result !== undefined);
    }
    const notice = hasNotice(message);
    if (notice) close();
    if (drawn.length === 0 && message.parts.length > 0 && !notice) silent.add(m);
    return drawn;
  });

  const steps = new Map<string, WorkStep>();
  for (const { turn: at, members, ended, untimed, stoppedAfterWork } of found) {
    const latest = at === lastTurn && members === found.at(-1)?.members;
    const run: WorkRun = {
      parts: members.map(({ part }) => part),
      keys: members.map(({ key }) => key),
      progress: paused && latest ? 'waiting' : running && latest && !ended ? 'running' : 'done',
      untimed,
      stoppedAfterWork,
    };
    for (const { at: place, part, key } of members) steps.set(place, { run, part, key });
  }
  return { steps, slots, silent };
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

/** A part as a step of its run, or null for a part drawn in the thread. */
export function workStep(
  messages: readonly WorkMessage[],
  messageIndex: number,
  partIndex: number,
): WorkStep | null {
  return layoutOf(messages).steps.get(`${String(messageIndex)}:${String(partIndex)}`) ?? null;
}

export function workSlots(
  messages: readonly WorkMessage[],
  messageIndex: number,
): readonly WorkSlot[] {
  return layoutOf(messages).slots[messageIndex] ?? [];
}

export function isSilentMessage(messages: readonly WorkMessage[], messageIndex: number): boolean {
  return layoutOf(messages).silent.has(messageIndex);
}

/** Not by `args`: the runtime parses them out of argsText anew for every layout. */
function samePart(a: WorkPart, b: WorkPart): boolean {
  if (a === b) return true;
  const fields = (Object.keys(a) as (keyof WorkPart | 'args')[]).filter((f) => f !== 'args');
  return (
    Object.keys(a).length === Object.keys(b).length &&
    fields.every((field) => Object.is(a[field], b[field]))
  );
}

/** Whether two layouts drew a run alike: every frame lays the whole thread out again. */
export function sameRun(a: WorkRun, b: WorkRun): boolean {
  return (
    a.progress === b.progress &&
    a.untimed === b.untimed &&
    a.stoppedAfterWork === b.stoppedAfterWork &&
    a.parts.length === b.parts.length &&
    a.keys.every((key, i) => key === b.keys[i]) &&
    a.parts.every((part, i) => samePart(part, b.parts[i] ?? BLANK))
  );
}
