import { useCallback, useEffect, useRef, useState, type MouseEvent } from 'react';
import { useTranslation } from 'react-i18next';
import { ArrowLeft, Keyboard, X } from 'lucide-react';
import { useIsDesktop } from '../shell/breakpoints';
import { TOUCH_QUERY } from '../shell/mediaQueries';
import { useSidePanelSlot } from '../shell/sidePanelContext';
import { BrowserStage } from './BrowserStage';
import { controlNoticeSeen } from './controlNotice';
import { FirstControlNotice } from './FirstControlNotice';
import { KeyboardFields } from './KeyboardFields';
import { siteName } from './liveInput';
import { useBrowserLive } from './useBrowserLive';
import { useSoftKeyboard } from './useSoftKeyboard';
import { useViewSize } from './useViewSize';
import { Dot } from '@/components/Dot';
import { Button } from '@/components/ui/button';
import { cn } from '@/lib/utils';

interface BrowserLiveViewProps {
  readonly session: string;
  /** Takes the view off the screen; the page is on its way back. */
  readonly onClose: () => void;
}

/** The ChatGPT sign-in's own sessions: Aura never drives there (internal/agui/browser_live.go). */
const PRIVATE_SIGN_IN = 'chatgpt-';

/**
 * Live view of one agent-browser session in the signed-in user's box (prd.md §12), beside the
 * chat, over it on a phone, and on a page of its own. A person watches Aura work on a site and
 * takes the page over with a press, for what only they can do; the user signs in here, so the box
 * keeps a session and never a reusable password. Nothing typed here passes through the model.
 * "Riconsegna" tells the chat beside it, which lets Aura go on (HandBack.tsx); closing the view
 * gives the page back and tells her nothing.
 * Mount it under key={session}.
 */
export function BrowserLiveView({ session, onClose }: BrowserLiveViewProps) {
  const { t } = useTranslation();
  const { state, send, take, release, back, resize, reopen, leave } = useBrowserLive(session);
  const slot = useSidePanelSlot();
  const desktop = useIsDesktop();
  const [touch] = useState(() => window.matchMedia(TOUCH_QUERY).matches);
  const live = state.phase === 'live';
  // A page on its way back is no longer this person's, whatever the network makes of it.
  const driving = live && state.driving && state.pending !== 'handBack';
  const alone = session.startsWith(PRIVATE_SIGN_IN);
  const { space, seen, height } = useViewSize({
    live,
    wanted: driving || alone || !desktop,
    touch,
    resize,
  });
  const view = useRef<HTMLElement>(null);
  const stage = useRef<HTMLDivElement>(null);
  const keyboard = useSoftKeyboard({
    active: driving && touch,
    fields: state.fields,
    space:
      seen && height !== undefined && state.meta
        ? {
            width: seen.width,
            visible: seen.height,
            height,
            pageWidth: state.meta.deviceWidth,
          }
        : null,
    stage,
    send,
  });

  // Nobody else drives the private sign-in: its person has the page whenever the stream is there,
  // without asking, unless the server said no.
  const theirs = alone && state.missed !== 'press';
  const toTake = theirs && live && !state.driving && state.pending === null;
  useEffect(() => {
    if (toTake) take();
  }, [take, toTake]);
  const [notice, setNotice] = useState(false);

  const browserDriven = slot?.browserDriven;
  useEffect(() => {
    browserDriven?.(session, state.driving);
  }, [browserDriven, session, state.driving]);
  // However the view goes, the page goes back, once. The card looks at it when it has.
  const browserLeft = slot?.browserLeft;
  const goAway = useCallback(() => {
    void leave()?.then(() => {
      browserLeft?.(session);
    });
  }, [browserLeft, leave, session]);
  useEffect(() => goAway, [goAway]);
  const close = () => {
    goAway();
    onClose();
  };
  const giveBack = () => {
    // The button goes away with the press, and would leave the focus nowhere.
    view.current?.focus({ preventScroll: true });
    void release().then((given) => {
      if (given) slot?.handBack(session);
    });
  };

  const site = siteName(state.url);
  const who = driving || theirs ? t('browserLive.control.yours') : t('browserLive.control.aura');
  const handBack =
    driving && !alone ? (
      <Button
        type="button"
        className="rounded-full max-lg:px-3"
        onClick={(e) => {
          if (once(e)) giveBack();
        }}
      >
        {t(desktop ? 'browserLive.control.releaseToAura' : 'browserLive.control.release')}
      </Button>
    ) : null;
  const takeOver =
    live && !driving && !theirs ? (
      <Button
        type="button"
        className="rounded-full"
        disabled={state.pending !== null}
        onClick={(e) => {
          if (!once(e)) return;
          if (controlNoticeSeen()) take();
          else setNotice(true);
        }}
      >
        {t('browserLive.control.take')}
      </Button>
    ) : null;
  const closeButton = (
    <Button
      type="button"
      variant="ghost"
      size="icon"
      aria-label={t('browserLive.panel.close')}
      onClick={close}
      className="text-text-muted hover:bg-surface-2 hover:text-text"
    >
      <X data-icon="icon" aria-hidden="true" focusable="false" />
    </Button>
  );
  const end = state.phase === 'ended' ? endedKey(state.reason) : null;
  const says =
    end !== null
      ? `browserLive.ended.${end}`
      : !live
        ? 'browserLive.connecting'
        : state.missed === null
          ? null
          : `browserLive.missed.${state.missed}`;
  const again = end === null || end === 'closed' ? null : `browserLive.again.${end}`;
  // Beside X, the way back and the button, a phone's bar has room for the site alone.
  const siteAlone = driving && !desktop && site !== '';
  const title = siteAlone ? site : desktop && live ? who : t('browserLive.title');

  return (
    <section
      ref={view}
      aria-label={t('browserLive.title')}
      tabIndex={-1}
      className="flex h-full flex-col overflow-hidden bg-bg pb-[env(safe-area-inset-bottom)] text-text outline-none"
    >
      <header className="flex min-h-[calc(3.375rem+env(safe-area-inset-top))] shrink-0 items-center gap-1 border-b border-border bg-surface px-1 pt-[env(safe-area-inset-top)] lg:gap-2 lg:px-2">
        {desktop ? null : closeButton}
        {driving ? (
          <Button
            type="button"
            variant="ghost"
            size="icon"
            aria-label={t('browserLive.back')}
            disabled={state.pending === 'back'}
            onClick={back}
            className="text-text-muted hover:bg-surface-2 hover:text-text"
          >
            <ArrowLeft data-icon="icon" aria-hidden="true" focusable="false" />
          </Button>
        ) : null}
        <div className={cn('flex min-w-0 flex-1 flex-col leading-tight', !siteAlone && 'px-1')}>
          <h2
            className={cn(
              'truncate',
              siteAlone ? 'text-[0.875rem] font-medium' : 'text-[0.9375rem] font-semibold',
            )}
          >
            {title}
          </h2>
          {site !== '' && !siteAlone ? (
            <span className="truncate text-[0.8125rem] text-text-muted">{site}</span>
          ) : null}
        </div>
        {handBack}
        {desktop ? takeOver : null}
        {desktop ? closeButton : null}
      </header>

      {/* Cut and not hidden: a phone scrolls what is hidden to show the field its keyboard is for. */}
      <div ref={space} className="relative min-h-0 flex-1 overflow-clip">
        <BrowserStage
          frame={state.frame}
          meta={state.meta}
          driving={driving}
          dimmed={!live}
          height={height}
          shift={keyboard.shift}
          send={send}
          onTap={keyboard.tap}
          stage={stage}
        >
          <KeyboardFields {...keyboard.fields} />
        </BrowserStage>
        {/* There from the start: words that come together with their element are often not read out. */}
        <div
          className={
            says === null
              ? 'sr-only'
              : cn(
                  'absolute inset-x-3 mx-auto flex w-fit max-w-full items-center gap-3 rounded-full border border-border bg-surface px-4 text-[0.9375rem] shadow-[var(--shadow-drawer)]',
                  // Over a phone's strip, which has the button to press again.
                  live && !desktop ? 'bottom-20' : 'bottom-6',
                  again === null ? 'py-2' : 'py-1.5 pr-1.5',
                )
          }
        >
          <p role="status">{says === null ? '' : t(says)}</p>
          {again === null ? null : (
            <Button type="button" className="rounded-full" onClick={reopen}>
              {t(again)}
            </Button>
          )}
        </div>
        {!desktop && takeOver ? (
          <div className="absolute inset-x-3 bottom-3 mx-auto flex max-w-md items-center gap-3 rounded-full border border-border bg-surface py-1.5 pr-1.5 pl-5 shadow-[var(--shadow-drawer)]">
            <Dot />
            <span className="min-w-0 flex-1 text-[0.9375rem]">{who}</span>
            {takeOver}
          </div>
        ) : null}
        {keyboard.button ? (
          <Button
            type="button"
            variant="secondary"
            size="icon"
            aria-label={t('browserLive.keyboard')}
            aria-pressed={keyboard.up}
            // The focus stays where it is, or pressing it would close the keyboard to open it again.
            onPointerDown={(e) => {
              e.preventDefault();
            }}
            onMouseDown={(e) => {
              e.preventDefault();
            }}
            onClick={keyboard.toggle}
            className="absolute right-3 bottom-3 rounded-full shadow-[var(--shadow-drawer)]"
          >
            <Keyboard aria-hidden="true" className="size-5" />
          </Button>
        ) : null}
        <p aria-live="polite" className="sr-only">
          {live ? who : ''}
        </p>
      </div>
      <FirstControlNotice open={notice} onOpenChange={setNotice} onUnderstood={take} />
    </section>
  );
}

const CLOSED_BY_AURA = new Set(['no_such_session', 'stream_closed', 'stream_unreachable']);

function endedKey(reason: string): 'closed' | 'takenOver' | 'disconnected' {
  if (CLOSED_BY_AURA.has(reason)) return 'closed';
  return reason === 'taken_over' ? 'takenOver' : 'disconnected';
}

/** One press for a double click: hand back and take stand in the same place, one after the other. */
const once = (press: MouseEvent) => press.detail < 2;
