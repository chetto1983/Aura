import { useEffect, useRef, useState, type RefObject } from 'react';
import type { ThreadMessageLike } from '@assistant-ui/react';
import { useTranslation } from 'react-i18next';
import { stepWords } from '../chat/stepWords';
import { useToolLabel } from '../chat/toolLabel';
import { openWorkerStream, type WorkerStatus } from '../chat/workers/workerStream';

// The steps of a job's workers, in the words the chat's own steps use. A reader at the end of
// the sheet stays there as they arrive; one reading higher up is left where they are.

interface StepPart {
  readonly type: string;
  readonly toolName?: string;
  readonly argsText?: string;
}

interface Read {
  readonly parts: readonly StepPart[];
  readonly failed: boolean;
}

const UNREAD: Read = { parts: [], failed: false };

const END_SLACK_PX = 8;

/** The nearest ancestor with something to scroll: the sheet's body, on a phone or in a dialog. */
function scrollerOf(element: Element | null): Element | null {
  let at = element?.parentElement ?? null;
  while (at !== null && at.scrollHeight <= at.clientHeight) at = at.parentElement;
  return at;
}

function atEnd(scroller: Element | null): boolean {
  if (scroller === null) return true;
  return scroller.scrollHeight - scroller.scrollTop - scroller.clientHeight <= END_SLACK_PX;
}

function partsOf(messages: readonly ThreadMessageLike[]): readonly StepPart[] {
  const content = messages[0]?.content;
  if (!Array.isArray(content)) return [];
  return (content as readonly StepPart[]).filter(
    (part) => part.type === 'tool-call' || part.type === 'reasoning',
  );
}

/**
 * One worker's transcript. Its stream ends with each run, so it is read again when the worker goes
 * back to running or starts another run; nothing is read before the worker is known.
 */
function useWorkerRead(
  conversationId: string,
  childId: string,
  status: WorkerStatus | undefined,
  beforeRead: RefObject<() => void>,
): Read {
  const [read, setRead] = useState<Read>(UNREAD);
  const [attempt, setAttempt] = useState(0);
  const lifecycle = status?.status;
  const runId = status?.run_id;
  const [last, setLast] = useState({ lifecycle, runId });
  // A status drops the run's id once the run ends: the last one seen is kept.
  if (last.lifecycle !== lifecycle || (runId !== undefined && last.runId !== runId)) {
    setLast({ lifecycle, runId: runId ?? last.runId });
    const resumed =
      lifecycle === 'running' && last.lifecycle !== undefined && last.lifecycle !== 'running';
    const restarted = runId !== undefined && last.runId !== undefined && runId !== last.runId;
    if (resumed || restarted) setAttempt((current) => current + 1);
  }
  const known = status !== undefined;
  useEffect(() => {
    if (!known) return undefined;
    const stream = openWorkerStream(conversationId, childId, {
      onMessages: (messages) => {
        beforeRead.current();
        setRead({ parts: partsOf(messages), failed: false });
      },
      onError: () => {
        beforeRead.current();
        setRead((current) => ({ ...current, failed: true }));
      },
    });
    return () => {
      stream.close();
    };
  }, [attempt, beforeRead, childId, conversationId, known]);
  return read;
}

function WorkerSteps({
  conversationId,
  childId,
  status,
  heading,
  unfinished,
}: {
  readonly conversationId: string;
  readonly childId: string;
  readonly status: WorkerStatus | undefined;
  /** Set when the job has more than one worker. */
  readonly heading: string | undefined;
  readonly unfinished: boolean;
}) {
  const { t } = useTranslation();
  const toolLabel = useToolLabel();
  const section = useRef<HTMLElement>(null);
  const follow = useRef(false);
  // Asked before what was read is drawn: once they are, the end has moved.
  const beforeRead = useRef(() => {
    follow.current = atEnd(scrollerOf(section.current));
  });
  const { parts, failed } = useWorkerRead(conversationId, childId, status, beforeRead);
  useEffect(() => {
    const scroller = scrollerOf(section.current);
    // To the end, not to the step: what stands under the steps, Stop among it, keeps its place.
    if (follow.current && scroller !== null) scroller.scrollTop = scroller.scrollHeight;
    // On every read, not on a new step only: a step's words arrive after it, and may wrap.
  }, [failed, parts]);
  return (
    <section ref={section} className="min-w-0">
      {heading === undefined ? null : (
        <h3 className="text-[0.8125rem] font-medium text-text">{heading}</h3>
      )}
      {failed ? (
        <p role="alert" className="text-[0.875rem] text-danger">
          {t('activity.error')}
        </p>
      ) : null}
      {parts.length === 0 && unfinished && !failed ? (
        <p className="text-[0.875rem] text-text-muted">{t('activity.job.notStarted')}</p>
      ) : null}
      <ol className="space-y-1">
        {parts.map((part, i) => (
          <li key={i} className="text-[0.875rem] text-text-muted [overflow-wrap:anywhere]">
            {stepWords(
              part.type === 'tool-call' ? part : undefined,
              t('chat.reasoning.label'),
              toolLabel,
            )}
          </li>
        ))}
      </ol>
    </section>
  );
}

export function JobSteps({
  conversationId,
  childIds,
  statuses,
  unfinished,
}: {
  readonly conversationId: string;
  readonly childIds: readonly string[];
  readonly statuses: ReadonlyMap<string, WorkerStatus>;
  readonly unfinished: boolean;
}) {
  const { t } = useTranslation();
  return (
    <div className="flex min-w-0 flex-col gap-3">
      {childIds.map((childId, i) => (
        <WorkerSteps
          key={childId}
          conversationId={conversationId}
          childId={childId}
          status={statuses.get(childId)}
          heading={childIds.length > 1 ? t('activity.job.part', { n: i + 1 }) : undefined}
          unfinished={unfinished}
        />
      ))}
    </div>
  );
}
