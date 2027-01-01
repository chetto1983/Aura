import { useCallback, useLayoutEffect, useRef } from 'react';
import type { Approval } from '../approvals/useApprovals';
import { TOUCH_QUERY } from '../shell/mediaQueries';

/** Marks what takes the focus in a card, when it is not the card itself. */
export const CARD_FOCUS_ATTRIBUTE = 'data-card-focus';

/** Marks the panel beside the chat where an approval can be answered too: a person who is there
 *  keeps their place. */
export const APPROVALS_PANEL_ATTRIBUTE = 'data-approvals-panel';

const inApprovalsPanel = () =>
  document.activeElement?.closest(`[${APPROVALS_PANEL_ATTRIBUTE}]`) != null;

interface FocusIntent {
  readonly session: number;
  readonly request: number;
}

export function useApprovalFocus(
  threadId: string,
  approvalLocked: boolean,
  isRunning: boolean,
  input: HTMLTextAreaElement | null,
  /** The open line of the shared approval card, while anything in it waits: the focus goes there
   *  whatever the server lists first. */
  openLine: string | undefined,
): (next: Approval | undefined) => void {
  const sessionEpoch = useRef(0);
  const requestEpoch = useRef(0);
  const frameId = useRef<number | undefined>(undefined);
  const pendingComposer = useRef<FocusIntent | undefined>(undefined);
  const locked = useRef(approvalLocked);
  const running = useRef(isRunning);
  const currentInput = useRef(input);
  const currentLine = useRef(openLine);
  const previouslyLocked = useRef(approvalLocked);

  const cancelFrame = useCallback(() => {
    if (frameId.current === undefined) return;
    cancelAnimationFrame(frameId.current);
    frameId.current = undefined;
  }, []);

  const invalidateRequest = useCallback(() => {
    requestEpoch.current += 1;
    pendingComposer.current = undefined;
    cancelFrame();
  }, [cancelFrame]);

  const schedulePendingComposer = useCallback(() => {
    const intent = pendingComposer.current;
    const inputTarget = currentInput.current;
    if (
      intent === undefined ||
      locked.current ||
      inputTarget === null ||
      inputTarget.disabled ||
      frameId.current !== undefined
    ) {
      return;
    }
    frameId.current = requestAnimationFrame(() => {
      frameId.current = undefined;
      if (
        pendingComposer.current !== intent ||
        sessionEpoch.current !== intent.session ||
        requestEpoch.current !== intent.request ||
        locked.current
      ) {
        return;
      }
      const target = currentInput.current;
      if (target === null || target.disabled) return;
      pendingComposer.current = undefined;
      // A screen used with a finger opens its keyboard over the answer that is coming.
      if (!inApprovalsPanel() && !window.matchMedia(TOUCH_QUERY).matches) target.focus();
    });
  }, []);

  useLayoutEffect(() => {
    sessionEpoch.current += 1;
    invalidateRequest();
    return () => {
      sessionEpoch.current += 1;
      invalidateRequest();
    };
  }, [invalidateRequest, threadId]);

  useLayoutEffect(() => {
    const becameLocked = !previouslyLocked.current && approvalLocked;
    locked.current = approvalLocked;
    running.current = isRunning;
    currentInput.current = input;
    currentLine.current = openLine;
    previouslyLocked.current = approvalLocked;
    if (becameLocked) {
      invalidateRequest();
      return;
    }
    if (!approvalLocked) schedulePendingComposer();
  }, [approvalLocked, input, invalidateRequest, isRunning, openLine, schedulePendingComposer]);

  return useCallback(
    (next: Approval | undefined) => {
      const intent = {
        session: sessionEpoch.current,
        request: requestEpoch.current + 1,
      };
      requestEpoch.current = intent.request;
      pendingComposer.current = undefined;
      cancelFrame();

      if (next === undefined) {
        pendingComposer.current = intent;
        schedulePendingComposer();
        return;
      }

      frameId.current = requestAnimationFrame(() => {
        frameId.current = undefined;
        if (sessionEpoch.current !== intent.session || requestEpoch.current !== intent.request) {
          return;
        }
        const token = currentLine.current ?? next.token;
        const target =
          typeof CSS !== 'undefined' && typeof CSS.escape === 'function'
            ? document.querySelector<HTMLElement>(`[data-approval-token="${CSS.escape(token)}"]`)
            : Array.from(document.querySelectorAll<HTMLElement>('[data-approval-token]')).find(
                (element) => element.dataset.approvalToken === token,
              );
        // Someone already working in the card keeps their place.
        if (target == null || target.contains(document.activeElement) || inApprovalsPanel()) return;
        (target.querySelector<HTMLElement>(`[${CARD_FOCUS_ATTRIBUTE}]`) ?? target).focus();
      });
    },
    [cancelFrame, schedulePendingComposer],
  );
}
