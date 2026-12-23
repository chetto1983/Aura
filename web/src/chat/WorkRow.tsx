import { useId, useRef, type ReactNode } from 'react';
import { Check, Minus, X } from 'lucide-react';
import type { ToolStatus } from './toolStatus';
import { collapseKeepingFocus } from './workOpen';

// WorkRow — one step of a turn's work: how it ended, what it was, on what, and what it opens.
// The shared chrome of a tool call's row and a reasoning's row.

const MARK: Record<ToolStatus, ReactNode> = {
  running: <span className="aura-dot-pulse size-2 rounded-full bg-warning" />,
  done: <Check className="size-3.5 text-success" />,
  error: <X className="size-3.5 text-danger" />,
  refused: <Minus className="size-3.5 text-text-faint" />,
  notRun: <Minus className="size-3.5 text-text-faint" />,
  canceled: <Minus className="size-3.5 text-text-faint" />,
  interrupted: <Minus className="size-3.5 text-warning" />,
};

export interface WorkRowProps {
  readonly status: ToolStatus;
  readonly label: ReactNode;
  readonly detail?: string;
  readonly trailing?: ReactNode;
  readonly open: boolean;
  readonly onToggle: () => void;
  readonly testId: string;
  readonly ariaLabel?: string;
  /** Under the closed row: what arrives while it runs. */
  readonly note?: ReactNode;
  readonly bodyTestId: string;
  readonly bodyLabel: string;
  readonly bodyClassName: string;
  readonly bodyRef?: React.Ref<HTMLDivElement>;
  readonly onBodyScroll?: () => void;
  readonly children: ReactNode;
}

export function WorkRow({
  status,
  label,
  detail,
  trailing,
  open,
  onToggle,
  testId,
  ariaLabel,
  note,
  bodyTestId,
  bodyLabel,
  bodyClassName,
  bodyRef,
  onBodyScroll,
  children,
}: WorkRowProps) {
  const bodyId = useId();
  const trigger = useRef<HTMLButtonElement | null>(null);
  return (
    <div data-testid={testId}>
      <button
        ref={trigger}
        type="button"
        onClick={() => {
          collapseKeepingFocus(open, bodyId, trigger.current, onToggle);
        }}
        aria-expanded={open}
        aria-controls={bodyId}
        aria-label={ariaLabel}
        data-required-touch-target
        className="flex min-h-[32px] w-full items-center rounded-md text-start text-text-muted outline-none hover:text-text focus-visible:ring-2 focus-visible:ring-ring pointer-coarse:min-h-[44px]"
      >
        <span className="flex w-full min-w-0 items-center gap-2 text-[0.8125rem]">
          <span aria-hidden="true" className="flex w-4 shrink-0 justify-center">
            {MARK[status]}
          </span>
          <span className="max-w-[60%] shrink-0 truncate">{label}</span>
          <span className="min-w-0 truncate text-text-faint">{detail}</span>
          <span className="ms-auto flex shrink-0 items-center gap-1.5 text-[0.75rem] tabular-nums text-text-faint">
            {trailing}
          </span>
        </span>
      </button>
      {note}
      <div
        id={bodyId}
        ref={bodyRef}
        hidden={!open}
        onScroll={onBodyScroll}
        role="region"
        aria-label={bodyLabel}
        data-testid={bodyTestId}
        className={bodyClassName}
      >
        {children}
      </div>
    </div>
  );
}
