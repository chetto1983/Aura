import { useId, useRef, useState } from 'react';
import type { ApprovalResolution, ApprovalResolutionAttempt } from './useThreadApprovals';
import {
  useResolveApproval,
  type Approval,
  type ResolveAction,
  type ResolveOutcome,
} from './useApprovals';

type AnswerOutcome = 'answered' | 'declined' | 'cancelled';

export interface ApprovalAnswerProps {
  readonly approval: Approval;
  /** Notify the shared thread gate after a successful local resolution. */
  readonly onResolved?: ((resolution: ApprovalResolution) => void | Promise<void>) | undefined;
  /** Notify the gate before the resolve request starts so Cancel owns the generation. */
  readonly onResolutionStarted?: ((attempt: ApprovalResolutionAttempt) => void) | undefined;
  /** Release a matching lifecycle attempt if its resolve request fails. */
  readonly onResolutionFailed?:
    ((attempt: ApprovalResolutionAttempt) => void | Promise<void>) | undefined;
}

export interface ApprovalAnswer {
  /** Sends one answer; shown is what the receipt says was given. Ignored while another is on its
   *  way and once one went through. */
  readonly submit: (action: ResolveAction, content?: string, shown?: string) => void;
  readonly busy: boolean;
  readonly error: Error | null;
  readonly dismissError: () => void;
  readonly outcome: AnswerOutcome | undefined;
  readonly given: string;
}

/**
 * outcomeOf maps the server's verdict to the receipt. The server is authoritative — a
 * worker-owned approval reports approved/rejected regardless of which button produced it: the
 * worker continues on its own — and the action is only the fallback for the in-session verdicts
 * ('continue'/'pending'), where the receipt reflects what the operator just did while the turn
 * goes on.
 */
export function outcomeOf(
  verdict: ResolveOutcome | undefined,
  action: ResolveAction,
): AnswerOutcome {
  switch (verdict) {
    case 'approved':
      return 'answered';
    case 'rejected':
      return 'declined';
    case 'terminated':
      return 'cancelled';
    default:
      return action === 'accept' ? 'answered' : action === 'decline' ? 'declined' : 'cancelled';
  }
}

/** One approval's answer: the request, the attempt the thread gate follows, and how it ended. */
export function useApprovalAnswer({
  approval,
  onResolved,
  onResolutionStarted,
  onResolutionFailed,
}: ApprovalAnswerProps): ApprovalAnswer {
  const resolve = useResolveApproval();
  const [outcome, setOutcome] = useState<AnswerOutcome>();
  const [given, setGiven] = useState('');
  const attemptSequence = useRef(0);
  // isPending reaches the buttons a tick after the click, so it alone lets a second click out.
  const sent = useRef(false);
  const baseId = useId();

  function submit(action: ResolveAction, content = '', shown = '') {
    if (sent.current) return;
    sent.current = true;
    attemptSequence.current += 1;
    const attempt: ApprovalResolution = {
      approval,
      action,
      attemptId: `${baseId}:${String(attemptSequence.current)}`,
    };
    onResolutionStarted?.(attempt);
    const answer =
      action === 'accept'
        ? { token: approval.token, action, content }
        : { token: approval.token, action };
    // The promise, not mutate's callbacks: those are dropped once the card is off the screen, and
    // a poll can take it away before the answer comes back. The run would then never resume.
    resolve.mutateAsync(answer).then(
      (directive) => {
        setGiven(shown);
        setOutcome(outcomeOf(directive.outcome, action));
        // The verdict rides along so the thread gate re-drives the turn only when the model
        // actually has more work ('continue'); a scheduled gate is already complete.
        void onResolved?.({ ...attempt, outcome: directive.outcome });
      },
      () => {
        sent.current = false;
        void onResolutionFailed?.(attempt);
      },
    );
  }

  return {
    submit,
    busy: resolve.isPending,
    error: resolve.error,
    dismissError: resolve.reset,
    outcome,
    given,
  };
}
