import { useTranslation } from 'react-i18next';
import type { ToolCallMessagePartStatus } from '@assistant-ui/react';
import { sentArgs, type SentEdit } from '../approvals/sentEdits';
import { browserWords } from './browser/liveBrowserSession';
import { DisplayRouter } from './displays/DisplayRouter';
import { McpViewFrame } from './mcpapps/McpViewFrame';
import type { McpViewDescriptor } from './mcpapps/hostProtocol';
import type { DisplayPayload } from './displays/types';
import { useElapsed } from './durationFormat';
import { useToolLabel } from './toolLabel';
import { toolStatus } from './toolStatus';
import { ToolResultPanel } from './ToolResultPanel';
import { resultMeta, summarizeArgs } from './toolSummary';
import { useWorkOpen } from './workOpen';
import { WorkRow } from './WorkRow';

// ToolActivityCard — one tool call as a row of a turn's work (spec 2026-12-22 §A turn's work in
// one line): [mark · the tool in words · args summary · outcome, or meta · duration], COLLAPSED
// BY DEFAULT in every state. Opened, it shows the tool's code name and the typed DisplayRouter
// card (evidence types) or the structured ToolResultPanel (raw). A failure says so in the danger
// tone; a refusal, a call held behind a parked one and an unrecorded outcome are not faults and
// stay neutral.
//
// SECURITY (T-25-11 / HARDEN-08): summaries and raw bodies are untrusted
// tool/swarm output — they render as escaped React text (the panel's highlight
// path is Shiki's tokenize-as-text HTML), NEVER through a markdown renderer.

export interface ToolActivityCardProps {
  readonly toolName: string;
  /** Raw streamed argument text (partial JSON during streaming). */
  readonly argsText?: string;
  /** Raw tool-result preview, when the call has completed. */
  readonly result?: string;
  readonly isError?: boolean;
  readonly refused?: boolean;
  readonly held?: boolean;
  /** A parked call that may have run with no result recorded: shown interrupted. */
  readonly outcomeUnknown?: boolean;
  /** The turn is paused on the person's answer to this call. */
  readonly awaitingInput?: boolean;
  /** The person answered this question, and the history has not brought the answer yet. */
  readonly answered?: boolean;
  /** What the person changed in the message this call sent. */
  readonly edits?: readonly SentEdit[];
  readonly partStatus?: ToolCallMessagePartStatus;
  /** Epoch-ms when the tool call started (AG-UI TOOL_CALL_START). Optional. */
  readonly startedAt?: number;
  /** Epoch-ms when the tool call ended (AG-UI TOOL_CALL_END). Optional. */
  readonly finishedAt?: number;
  /** Typed display payload — the expanded body renders the DisplayRouter card. */
  readonly display?: DisplayPayload;
  readonly mcpView?: McpViewDescriptor;
  /** Where the thread keeps this row open. */
  readonly openKey?: string;
  /** A browser call's site, which its own arguments do not name. */
  readonly site?: string;
}

export function ToolActivityCard({
  toolName,
  argsText: calledWith,
  result,
  isError,
  refused,
  held,
  outcomeUnknown,
  awaitingInput,
  answered,
  edits,
  partStatus,
  startedAt,
  finishedAt,
  display,
  mcpView,
  openKey,
  site,
}: ToolActivityCardProps) {
  const { t } = useTranslation();
  const [open, toggle] = useWorkOpen(openKey);
  const toolLabel = useToolLabel();
  // A browser call says what it did and where, never its server's title or its arguments.
  const browser = browserWords(toolName);
  const label = browser === null ? toolLabel(toolName) : t(`browserLive.step.${browser}`);
  const argsText =
    edits === undefined || calledWith === undefined ? calledWith : sentArgs(calledWith, edits);
  const status = toolStatus({
    result,
    isError,
    refused,
    held,
    outcomeUnknown,
    awaitingInput,
    answered,
    display,
    partStatus,
  });
  const running = status === 'running';
  const elapsed = useElapsed(
    status === 'interrupted' && finishedAt === undefined ? undefined : startedAt,
    finishedAt,
    running,
  );
  // Result meta appears only on a success (§3.1 — absent while running), and gives way to the word
  // that a message was corrected: a phone's row has no room for both and whom it went to.
  const meta = status === 'done' && edits === undefined ? resultMeta(display, result) : null;

  let metaText = edits === undefined ? null : t('approval.edit.edited');
  if (meta !== null) {
    metaText =
      meta.text ??
      `${meta.prefix !== undefined ? `${meta.prefix} · ` : ''}${t(meta.key ?? '', { count: meta.count ?? 0 })}`;
  }

  // An outcome that is not a success is a visible word; the others are said to AT only.
  const quiet = status === 'running' || status === 'done';
  const word =
    running && awaitingInput === true ? t('chat.work.waitingYou') : t(`chat.tool.status.${status}`);
  const tone = status === 'error' ? 'font-medium text-danger' : 'text-text-muted';
  const trailing = (
    <>
      <span className={quiet ? 'sr-only' : tone}>{word}</span>
      {metaText !== null && !quiet ? <span aria-hidden="true">·</span> : null}
      {metaText !== null ? <span data-testid="tool-meta">{metaText}</span> : null}
      {metaText !== null && elapsed !== null ? <span aria-hidden="true">·</span> : null}
      {elapsed !== null ? (
        <span
          aria-hidden={running ? true : undefined}
          data-testid="tool-elapsed"
          className="tabular-nums"
        >
          {elapsed}
        </span>
      ) : null}
    </>
  );

  return (
    <WorkRow
      testId="tool-row"
      status={status}
      label={label}
      detail={browser === null ? summarizeArgs(toolName, argsText ?? '') : (site ?? '')}
      trailing={trailing}
      open={open}
      onToggle={toggle}
      bodyTestId="tool-body"
      bodyLabel={t('chat.tool.regionAria', { tool: label })}
      bodyClassName="aura-part-reveal my-1 ms-6 overflow-hidden rounded-lg border border-border"
    >
      {/* A tool with no name in words already shows its code name on the row. */}
      {label !== toolName ? (
        <p className="px-3 pt-2 font-mono text-[0.75rem] text-text-faint">{toolName}</p>
      ) : null}
      {status === 'interrupted' ? (
        <p className="px-3 pt-2 text-xs text-text-muted">
          {t(outcomeUnknown === true ? 'chat.tool.unknownDetail' : 'chat.tool.interruptedDetail')}
        </p>
      ) : null}
      {edits !== undefined ? <SentEdits edits={edits} /> : null}
      {display !== undefined ? (
        <div className="p-2">
          <DisplayRouter
            payload={display}
            toolName={toolName}
            {...(argsText !== undefined ? { argsText } : {})}
            {...(result !== undefined ? { result } : {})}
            {...(isError !== undefined ? { isError } : {})}
          />
        </div>
      ) : mcpView === undefined ? (
        <ToolResultPanel argsText={argsText} result={result} />
      ) : null}
      {mcpView !== undefined && display?.type !== 'mcp_view' ? (
        <div className="p-2">
          <McpViewFrame descriptor={mcpView} />
        </div>
      ) : null}
    </WorkRow>
  );
}

/** The texts the person changed, as they accepted them. */
function SentEdits({ edits }: { readonly edits: readonly SentEdit[] }) {
  const { t } = useTranslation();
  return (
    <dl className="flex max-h-80 flex-col gap-2 overflow-y-auto px-3 pt-2 text-[0.8125rem] leading-snug">
      {edits.map(({ name, value, omittedChars = 0 }) => (
        <div key={name}>
          <dt className="text-text-muted">
            {name}
            <span className="ms-2 text-xs text-accent-text">{t('approval.edit.edited')}</span>
          </dt>
          <dd className="whitespace-pre-wrap wrap-anywhere">
            {value}
            {omittedChars > 0 ? (
              <p className="text-text-muted">
                {t('approval.question.omitted', { count: omittedChars })}
              </p>
            ) : null}
          </dd>
        </div>
      ))}
    </dl>
  );
}
