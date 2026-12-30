import { useEffect, useRef, useState } from 'react';
import type { ThreadMessageLike } from '@assistant-ui/react';
import { useTranslation } from 'react-i18next';
import { stepWords } from '../chat/stepWords';
import { useToolLabel } from '../chat/toolLabel';
import { openWorkerStream, type WorkerStatus } from '../chat/workers/workerStream';

// The steps of a job's workers, in the words the chat's own steps use, the newest in view.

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
function useWorkerRead(conversationId: string, childId: string, status?: WorkerStatus): Read {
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
        setRead({ parts: partsOf(messages), failed: false });
      },
      onError: () => {
        setRead((current) => ({ ...current, failed: true }));
      },
    });
    return () => {
      stream.close();
    };
  }, [attempt, childId, conversationId, known]);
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
  const { parts, failed } = useWorkerRead(conversationId, childId, status);
  const newest = useRef<HTMLLIElement>(null);
  useEffect(() => {
    newest.current?.scrollIntoView({ block: 'nearest' });
  }, [parts.length]);
  return (
    <section className="min-w-0">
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
          <li
            key={i}
            ref={i === parts.length - 1 ? newest : undefined}
            className="text-[0.875rem] text-text-muted [overflow-wrap:anywhere]"
          >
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
