import { useId, useRef, useState } from 'react';
import { turnAfter } from './approvalGroup';
import type { AnswerOutcome } from './approvalState';
import type { Texts } from './messageEdits';
import type { ApprovalResolution, ApprovalResolutionAttempt } from './useThreadApprovals';
import { useResolveApproval, type Approval, type ResolveAction } from './useApprovals';

export interface ApprovalAnswerProps {
  readonly approval: Approval;
  /** What an accept sends in place of the message as it was written. */
  readonly correction?: { readonly approval: Approval; readonly edits: Texts } | undefined;
  /** Notify the shared thread gate after a successful local resolution. */
  readonly onResolved?: ((resolution: ApprovalResolution) => void | Promise<void>) | undefined;
  /** Notify the gate before the resolve request starts so Cancel owns the generation. False when
   *  nobody here makes the conversation go on from this answer: the server is then asked to. */
  readonly onResolutionStarted?:
    ((attempt: ApprovalResolutionAttempt) => boolean | undefined) | undefined;
  /** Release a matching lifecycle attempt if its resolve request fails. */
  readonly onResolutionFailed?:
    ((attempt: ApprovalResolutionAttempt) => void | Promise<void>) | undefined;
  /** Whether Stop was pressed on a conversation. Asked when the reply arrives: the answer keeps the
   *  callbacks of the render it was given in, which comes before the Stop. */
  readonly isStopping?: ((conversationId: string) => boolean) | undefined;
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
  /** The approval with the texts it was accepted with, from the press on: the correction itself is
   *  dropped as soon as a poll finds the approval gone, which can be before the reply. */
  readonly sent: Approval | undefined;
}

/**
 * outcomeOf maps the server's verdict to the receipt. The server is authoritative — a
 * worker-owned approval reports approved/rejected regardless of which button produced it: the
 * worker continues on its own — and the action is only the fallback for the in-session verdicts
 * ('continue'/'pending'), where the receipt reflects what the operator just did: an accept whose
 * turn waits for another card is held, and one that the person stopped meanwhile is not sent yet.
 */
export function outcomeOf(
  resolution: Pick<ApprovalResolution, 'approval' | 'outcome' | 'action' | 'stopping'>,
): AnswerOutcome {
  const { action, stopping = false } = resolution;
  if (action === 'accept' && turnAfter(resolution) === 'waits') return 'held';
  switch (resolution.outcome) {
    case 'approved':
      return 'answered';
    case 'rejected':
      return 'declined';
    case 'terminated':
      return 'cancelled';
    default:
      if (action === 'accept' && stopping) return 'stopping';
      return action === 'accept' ? 'answered' : action === 'decline' ? 'declined' : 'cancelled';
  }
}

/** One approval's answer: the request, the attempt the thread gate follows, and how it ended. */
export function useApprovalAnswer({
  approval,
  correction,
  onResolved,
  onResolutionStarted,
  onResolutionFailed,
  isStopping,
}: ApprovalAnswerProps): ApprovalAnswer {
  const resolve = useResolveApproval();
  const [outcome, setOutcome] = useState<AnswerOutcome>();
  const [given, setGiven] = useState('');
  const [sent, setSent] = useState<Approval>();
  const attemptSequence = useRef(0);
  // isPending reaches the buttons a tick after the click, so it alone lets a second click out.
  const answered = useRef(false);
  const baseId = useId();

  function submit(action: ResolveAction, content = '', shown = '') {
    if (answered.current) return;
    answered.current = true;
    attemptSequence.current += 1;
    const corrected = action === 'accept' ? correction : undefined;
    const attempt: ApprovalResolution = {
      approval: corrected?.approval ?? approval,
      action,
      attemptId: `${baseId}:${String(attemptSequence.current)}`,
    };
    const continues = onResolutionStarted?.(attempt) === false;
    setSent(corrected?.approval);
    const answer =
      action === 'accept'
        ? { token: approval.token, action, content, edits: corrected?.edits, continues }
        : { token: approval.token, action, continues };
    // The promise, not mutate's callbacks: those are dropped once the card is off the screen, and
    // a poll can take it away before the answer comes back. The run would then never resume.
    resolve.mutateAsync(answer).then(
      (directive) => {
        const stopping = isStopping?.(attempt.approval.conversation_id) === true && {
          stopping: true,
        };
        const resolution = { ...attempt, outcome: directive.outcome, ...stopping };
        setGiven(shown);
        setOutcome(outcomeOf(resolution));
        // The verdict rides along so the thread gate re-drives the turn only when the model
        // actually has more work ('continue'); a scheduled gate is already complete.
        void onResolved?.(resolution);
      },
      () => {
        answered.current = false;
        setSent(undefined);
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
    sent,
  };
}
