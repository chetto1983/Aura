import { useEffect, useRef, useState } from 'react';
import type { ThreadMessageLike } from '@assistant-ui/react';
import { useTranslation } from 'react-i18next';
import { browserWords, callSite } from '../chat/browser/liveBrowserSession';
import { stepWords } from '../chat/stepWords';
import { useServerLabel, useToolLabel } from '../chat/toolLabel';
import { openWorkerStream, type WorkerStatus } from '../chat/workers/workerStream';

// The steps of a job's workers, in the words the chat's own steps use. A reader at the end of
// the sheet stays there as they arrive; one reading higher up is left where they are.

interface StepPart {
  readonly toolCallId?: string;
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

/** The sheet's body, on a phone or in a dialog. By its style: before the first steps are drawn it
 *  has nothing to scroll yet. */
function scrollerOf(element: Element | null): Element | null {
  let at = element?.parentElement ?? null;
  while (at !== null && !['auto', 'scroll'].includes(getComputedStyle(at).overflowY)) {
    at = at.parentElement;
  }
  return at;
}

interface Reader {
  pinned: boolean;
  top: number;
}

/** Scrolling up lets go of the end, reaching it takes hold again. What is drawn moves the end and
 *  not the reader, so it changes neither. */
function note(reader: Reader, scroller: Element) {
  const left = scroller.scrollHeight - scroller.scrollTop - scroller.clientHeight;
  if (left <= END_SLACK_PX) reader.pinned = true;
  else if (scroller.scrollTop < reader.top) reader.pinned = false;
  reader.top = scroller.scrollTop;
}

/** Keeps at the sheet's end a reader who has not left it; a sheet just opened starts there. */
function useFollowedEnd() {
  const root = useRef<HTMLDivElement>(null);
  const reader = useRef<Reader>({ pinned: true, top: 0 });
  useEffect(() => {
    const onScroll = (event: Event) => {
      const scroller = scrollerOf(root.current);
      if (scroller !== null && event.target === scroller) note(reader.current, scroller);
    };
    // A scroll does not bubble: it is heard on its way down.
    document.addEventListener('scroll', onScroll, true);
    // By their size, not by what is read: a line also grows after its read, when a tool's title
    // or a font arrives late.
    const sizes = new ResizeObserver(() => {
      const scroller = scrollerOf(root.current);
      if (scroller === null) return;
      // Asked here too: the reader may have scrolled and its event not arrived yet.
      note(reader.current, scroller);
      if (!reader.current.pinned) return;
      // To the end, not to the step: what stands under the steps, Stop among it, keeps its place.
      scroller.scrollTop = scroller.scrollHeight;
      reader.current.top = scroller.scrollTop;
    });
    if (root.current !== null) sizes.observe(root.current);
    return () => {
      document.removeEventListener('scroll', onScroll, true);
      sizes.disconnect();
    };
  }, []);
  return root;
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
  const serverLabel = useServerLabel();
  const { parts, failed } = useWorkerRead(conversationId, childId, status);
  // The thinking is shown only while it is the last thing done, and lines that repeat are one: a
  // server's calls are told by its name alone, but a browser's say what they did and where.
  const lines = parts
    .filter((part, i) => part.type === 'tool-call' || (unfinished && i === parts.length - 1))
    .map((part) => {
      const call = part.type === 'tool-call' ? part : undefined;
      const name = call?.toolName ?? '';
      const server = browserWords(name) === null ? serverLabel(name) : undefined;
      const site = callSite([{ role: 'assistant', content: parts }], call?.toolCallId ?? '');
      return server ?? stepWords(call, t('chat.reasoning.label'), toolLabel, true, site);
    })
    .filter((line, i, all) => line !== all[i - 1]);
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
        {lines.map((line, i) => (
          <li key={i} className="text-[0.875rem] text-text-muted [overflow-wrap:anywhere]">
            {line}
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
  const root = useFollowedEnd();
  return (
    <div ref={root} className="flex min-w-0 flex-col gap-3">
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
