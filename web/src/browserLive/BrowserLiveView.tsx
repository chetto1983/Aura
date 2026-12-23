import {
  useRef,
  useState,
  type KeyboardEvent,
  type MouseEvent,
  type ReactNode,
  type WheelEvent,
} from 'react';
import { useTranslation } from 'react-i18next';
import { Hand, Keyboard, ShieldAlert } from 'lucide-react';
import { keyEvent, mouseEvent, textEvents, toViewport, wheelEvent } from './liveInput';
import { useBrowserLive } from './useBrowserLive';
import { ComputerUse, type ComputerStep } from '@/components/computer-use';
import { Button } from '@/components/ui/button';
import { cn } from '@/lib/utils';

interface BrowserLiveViewProps {
  readonly session: string;
  /** Header controls after the keyboard button. */
  readonly actions?: ReactNode;
  /** Sizes the view: the stage fits the height it is given. */
  readonly className?: string;
}

/**
 * Live view of one agent-browser session in the signed-in user's box (prd.md §12), on its own
 * page and under the agent's turn in the chat. The user signs in here, so the box keeps a session
 * and never a reusable password. Frames are the page itself, input goes back through the relay:
 * nothing typed here passes through the model. Mount it under key={session}.
 */
export function BrowserLiveView({ session, actions, className }: BrowserLiveViewProps) {
  const { t } = useTranslation();
  const { state, send, release } = useBrowserLive(session);
  const frameRef = useRef<HTMLImageElement>(null);
  const softKeys = useRef<HTMLInputElement>(null);
  const [clicks, setClicks] = useState<readonly ComputerStep[]>([]);
  const [aspect, setAspect] = useState<number | null>(null);
  const clickSeq = useRef(0);
  const live = state.phase === 'live';

  const locate = (e: MouseEvent | WheelEvent): Hit | null => {
    const img = frameRef.current;
    if (!img || !state.meta) return null;
    const box = img.getBoundingClientRect();
    const p = toViewport(e.clientX, e.clientY, box, state.meta);
    return p && { p, box };
  };
  const onMouse = (eventType: 'mousePressed' | 'mouseReleased') => (e: MouseEvent<HTMLElement>) => {
    const hit = locate(e);
    if (!hit || !live) return;
    // preventDefault stops the image drag, and with it the focus a click would give the stage,
    // so the stage takes focus itself: otherwise the keys typed after a click go nowhere.
    e.preventDefault();
    e.currentTarget.focus();
    send(mouseEvent(eventType, hit.p, e.button, e));
    if (eventType === 'mousePressed') {
      clickSeq.current += 1;
      const step = clickStep(e, hit, String(clickSeq.current), t('browserLive.click'));
      setClicks((prev) => [...prev.slice(-2), step]);
    }
  };
  const onWheel = (e: WheelEvent) => {
    const hit = locate(e);
    if (hit && live) send(wheelEvent(hit.p, e.deltaX, e.deltaY));
  };
  const onKey = (eventType: 'keyDown' | 'keyUp') => (e: KeyboardEvent) => {
    if (!live || e.nativeEvent.isComposing) return;
    e.preventDefault();
    send(keyEvent(e, eventType));
  };

  return (
    <section
      aria-label={t('browserLive.title')}
      className={cn('flex flex-col bg-bg text-text', className)}
    >
      <header className="flex flex-wrap items-center gap-3 border-b border-border px-4 py-3">
        <span
          aria-hidden
          className={cn(
            'size-2.5 shrink-0 rounded-full',
            live ? 'bg-success' : state.phase === 'ended' ? 'bg-danger' : 'bg-warning',
          )}
        />
        <h2 className="text-sm font-medium">{t('browserLive.title')}</h2>
        {live ? (
          <span
            aria-live="polite"
            className={cn(
              'rounded-full px-2 py-0.5 text-xs',
              state.driving ? 'bg-warning/15 text-warning' : 'text-text-muted',
            )}
          >
            {state.driving ? t('browserLive.control.driving') : t('browserLive.control.agentMay')}
          </span>
        ) : null}
        <span className="flex-1" />
        {live && state.driving ? (
          <Button variant="outline" size="sm" onClick={release}>
            <Hand aria-hidden className="size-4" />
            {t('browserLive.control.release')}
          </Button>
        ) : null}
        <Button
          variant="outline"
          size="sm"
          disabled={!live}
          onClick={() => {
            softKeys.current?.focus();
          }}
          aria-label={t('browserLive.keyboard')}
        >
          <Keyboard className="size-4" />
        </Button>
        {actions}
      </header>

      <p className="flex items-start gap-2 border-b border-border px-4 py-2 text-xs text-text-muted">
        <ShieldAlert aria-hidden className="mt-0.5 size-3.5 shrink-0 text-warning" />
        {t('browserLive.notice')}
      </p>

      <div className="grid min-h-0 flex-1 place-items-center p-3 [container-type:size]">
        <ComputerUse
          url={state.url || session}
          steps={clicks}
          className={cn('shadow-[0_10px_30px_rgb(0_0_0/0.35)]', !live && 'opacity-60')}
        >
          {/* A remote browser is an application surface: every key and click belongs to the page
              it shows, so the stage takes focus and input the way a canvas-based remote desktop does. */}
          {/* oxlint-disable-next-line jsx-a11y/no-noninteractive-element-interactions */}
          <div
            role="application"
            // A flick on the page picture must not close the panel and give control back.
            data-no-swipe
            // oxlint-disable-next-line jsx-a11y/no-noninteractive-tabindex -- the stage must take keyboard focus
            tabIndex={0}
            aria-label={t('browserLive.stageLabel')}
            onMouseDown={onMouse('mousePressed')}
            onMouseUp={onMouse('mouseReleased')}
            onContextMenu={(e) => {
              e.preventDefault();
            }}
            onWheel={onWheel}
            onKeyDown={onKey('keyDown')}
            onKeyUp={onKey('keyUp')}
            onPaste={(e) => {
              e.preventDefault();
              if (!live) return;
              for (const ev of textEvents(e.clipboardData.getData('text/plain'))) send(ev);
            }}
            className="relative outline-none focus-visible:ring-2 focus-visible:ring-ring focus-visible:ring-inset"
          >
            {state.frame ? (
              // The frame is the whole screen box, with no border or padding: a click maps 1:1 and
              // the element's cursor percentages land where the click did. It grows to the panel,
              // keeping the page's aspect so the mapping holds; the height leaves room for the
              // address bar and the action line.
              <img
                ref={frameRef}
                src={state.frame}
                alt={t('browserLive.frameAlt')}
                draggable={false}
                onLoad={(e) => {
                  const { naturalWidth: w, naturalHeight: h } = e.currentTarget;
                  if (w > 0 && h > 0) setAspect(w / h);
                }}
                style={
                  aspect
                    ? {
                        width: `min(calc(100cqw - 2px), calc((100cqh - 5.5rem) * ${String(aspect)}))`,
                      }
                    : undefined
                }
                className="block max-h-[calc(100cqh-5.5rem)] max-w-[calc(100cqw-2px)] select-none"
              />
            ) : (
              <div className="h-[calc(100cqh-5.5rem)] w-[calc(100cqw-2px)]" />
            )}
            {state.phase !== 'live' ? (
              <p
                role="status"
                className="absolute inset-x-0 bottom-6 mx-auto w-fit rounded-md bg-surface-2 px-3 py-2 text-sm"
              >
                {state.phase === 'connecting'
                  ? t('browserLive.connecting')
                  : t(`browserLive.ended.${endedKey(state.reason)}`)}
              </p>
            ) : null}
            <input
              ref={softKeys}
              aria-label={t('browserLive.keyboard')}
              autoCapitalize="off"
              autoComplete="off"
              autoCorrect="off"
              spellCheck={false}
              className="absolute size-px opacity-0"
              // Printable keys arrive through onInput (a phone's keyboard sends no usable key
              // codes); only editing keys go as key events. Neither may bubble to the stage and be
              // sent twice.
              onKeyDown={(e) => {
                e.stopPropagation();
                if (e.key.length !== 1) onKey('keyDown')(e);
              }}
              onKeyUp={(e) => {
                e.stopPropagation();
                if (e.key.length !== 1) onKey('keyUp')(e);
              }}
              onInput={(e) => {
                const input = e.currentTarget;
                if (live) for (const ev of textEvents(input.value)) send(ev);
                input.value = '';
              }}
            />
          </div>
        </ComputerUse>
      </div>
    </section>
  );
}

interface Hit {
  readonly p: { x: number; y: number };
  readonly box: DOMRect;
}

/** A click as the element draws it: percent of the frame, labelled with its page coordinates. */
function clickStep(e: MouseEvent, { p, box }: Hit, id: string, action: string): ComputerStep {
  return {
    id,
    action,
    target: `${String(p.x)} × ${String(p.y)}`,
    x: ((e.clientX - box.left) / box.width) * 100,
    y: ((e.clientY - box.top) / box.height) * 100,
  };
}

const ENDED_REASONS = new Set([
  'taken_over',
  'no_such_session',
  'stream_closed',
  'stream_unreachable',
]);

function endedKey(reason: string): string {
  return ENDED_REASONS.has(reason) ? reason : 'disconnected';
}
