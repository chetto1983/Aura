import { HttpError } from '../api/json';
import type { Approval } from './useApprovals';

// approvalState holds the pure (non-component) helpers shared by the approval
// surfaces, kept out of the .tsx files so those export ONLY components
// (react-refresh/only-export-components, a blocking lint gate).

/**
 * True when a pending row is a D-06 terminal state — expired / auto-terminated.
 * The server marks it via the `terminal` flag; such a row is rendered with its
 * explicit terminal copy + warning tone and its verbs disabled, NEVER silently
 * dropped (APRV-03 / T-25-18).
 */
export function isTerminal(approval: Pick<Approval, 'terminal'>): boolean {
  return approval.terminal === true;
}

/** True for a tool's call that waits to be approved: the one request that names its call. A question
 *  names none, and neither does a scheduled review. */
export function isWaitingCall(approval: Approval): boolean {
  return (
    approval.kind === 'approval' && approval.tool_call_id !== undefined && !isTerminal(approval)
  );
}

/**
 * True when the gateway graded the approval's action Destructive (scoring.Destructive, carried
 * as the presentation's `risk` param): the card then draws its destructive variant. A message is
 * graded so because it cannot be taken back, but sending it destroys nothing: it is not drawn red.
 */
export function isDestructiveApproval(
  approval: Pick<Approval, 'presentation' | 'message'>,
): boolean {
  return approval.message === undefined && approval.presentation?.params.risk === 'destructive';
}

/** How an answer left its request. 'held' is approved while the turn still waits for another card:
 *  nothing runs before the last one is answered. 'stopping' is approved with Stop pressed on it:
 *  whether it runs is for the server to say. */
export type AnswerOutcome = 'answered' | 'held' | 'stopping' | 'declined' | 'cancelled';

/** The person's Stop on a conversation, as its cards follow it. */
export type StopRequest = 'none' | 'asking' | 'stopped' | 'failed';

const WORDS: Readonly<Record<AnswerOutcome, string>> = {
  answered: 'approval.card.answered',
  held: 'approval.card.answered',
  stopping: 'approval.card.answered',
  declined: 'approval.card.declined',
  cancelled: 'approval.card.cancelled',
};

const MESSAGE_WORDS: Readonly<Record<AnswerOutcome, string>> = {
  answered: 'approval.group.approved',
  held: 'approval.message.held',
  stopping: 'approval.group.approved',
  declined: 'approval.message.notSent',
  cancelled: 'approval.card.cancelled',
};

/** The words for how a request was answered. A message that was approved is not called sent: it leaves
 *  after this, or is refused, and the answer that follows says which. */
export function outcomeWords(approval: Pick<Approval, 'message'>, outcome: AnswerOutcome): string {
  return (approval.message === undefined ? WORDS : MESSAGE_WORDS)[outcome];
}

/** The server's refusals of a corrected text that have words of their own, by its code. */
const REFUSALS: ReadonlyMap<string, string> = new Map([
  ['empty', 'approval.edit.empty'],
  ['too_long', 'approval.edit.tooLong'],
]);

/** What the card says of an answer that did not go through. It stays open in every case. */
export interface Failure {
  readonly words: string;
  /** The corrected field it is about, by the name the card shows; empty when it is about none. */
  readonly field: string;
}

export function failureOf(error: Error): Failure {
  const failed = (words: string, field = ''): Failure => ({ words, field });
  if (!(error instanceof HttpError)) return failed('approval.card.error');
  const { status, body } = error;
  if (status === 409) return failed('approval.card.busy');
  // A body this long is one with a text no message carries: the route never read it.
  if (status === 413) return failed('approval.edit.tooLong');
  if (status !== 400 || body === null || typeof body !== 'object') {
    return failed('approval.card.error');
  }
  const { reason, field } = body as { readonly reason?: unknown; readonly field?: unknown };
  if (typeof reason !== 'string') return failed('approval.card.error');
  return failed(
    REFUSALS.get(reason) ?? 'approval.edit.refused',
    typeof field === 'string' ? field : '',
  );
}

/** One rendered choice: the label the operator reads, the value the server records. */
export interface ApprovalOption {
  readonly label: string;
  readonly value: string;
}

/**
 * Parse the raw JSON option set into the choices the inline card renders as rows.
 *
 * The server persists `paused_states.options` from agent.PauseOption, which marshals as
 * `[{label, value}]` — NOT as a string array. This function used to accept only strings, so
 * every options pause silently fell through to the free-text box and no option button had
 * ever rendered. Both shapes are accepted now: a bare string is its own label and value (the
 * shape ask_user's schema also accepts), an object needs a non-empty label and falls back to
 * the label when the value is missing. Anything else is dropped rather than thrown, so an
 * unexpected payload still degrades to free text instead of blanking the card.
 */
export function parseOptions(options: unknown): ApprovalOption[] {
  if (!Array.isArray(options)) return [];
  return options.flatMap((o): ApprovalOption[] => {
    if (typeof o === 'string') return o === '' ? [] : [{ label: o, value: o }];
    if (o === null || typeof o !== 'object') return [];
    const { label, value } = o as { label?: unknown; value?: unknown };
    if (typeof label !== 'string' || label === '') return [];
    return [{ label, value: typeof value === 'string' && value !== '' ? value : label }];
  });
}

/**
 * The gateway's approval SCOPES (PRD amendment #127), carried on an option's value as
 * `gateway_scope:<scope>:<subject>`. The value is a semantic code, never display text —
 * the same split ResolveOutcome uses, because the gateway is not locale-aware and each
 * surface renders its own copy.
 */
export type ApprovalScope = 'once' | 'session' | 'always';

export interface ScopeChoice {
  readonly scope: ApprovalScope;
  /** The tool (plus the verb of a multiplexed tool) the scope would cover. */
  readonly subject: string;
}

const SCOPE_PREFIX = 'gateway_scope:';
const SCOPES: readonly ApprovalScope[] = ['once', 'session', 'always'];

/**
 * Decode a gateway scope option value, or null when the option is an ordinary choice.
 * The subject is the whole remainder after the second colon, so a colon inside it (a shell
 * command) needs no unescaping.
 */
export function parseScopeChoice(value: string): ScopeChoice | null {
  if (!value.startsWith(SCOPE_PREFIX)) return null;
  const rest = value.slice(SCOPE_PREFIX.length);
  const separator = rest.indexOf(':');
  if (separator < 0) return null;
  const scope = rest.slice(0, separator);
  const subject = rest.slice(separator + 1);
  if (!SCOPES.includes(scope as ApprovalScope) || subject === '') return null;
  return { scope: scope as ApprovalScope, subject };
}

/**
 * True when every option is a gateway scope: the card then says Approve. A model's own
 * approval options, such as Yes and No, are answers, and Approve on "No" would say the
 * opposite of what is sent.
 */
export function offersOnlyScopes(options: readonly ApprovalOption[]): boolean {
  return options.length > 0 && options.every((option) => parseScopeChoice(option.value) !== null);
}
