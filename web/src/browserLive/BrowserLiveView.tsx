import { useCallback, useEffect, useRef, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { Keyboard, X } from 'lucide-react';
import { useIsDesktop } from '../shell/breakpoints';
import { TOUCH_QUERY } from '../shell/mediaQueries';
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
  /** Takes the view off the screen; the page has already been given back. */
  readonly onClose: () => void;
}

/** The ChatGPT sign-in's own sessions: Aura never drives there (internal/agui/browser_live.go). */
const PRIVATE_SIGN_IN = 'chatgpt-';

/**
 * Live view of one agent-browser session in the signed-in user's box (prd.md §12), beside the
 * chat, over it on a phone, and on a page of its own. A person watches Aura work on a site and
 * takes the page over with a press, for what only they can do; the user signs in here, so the box
 * keeps a session and never a reusable password. Nothing typed here passes through the model.
 * Mount it under key={session}.
 */
export function BrowserLiveView({ session, onClose }: BrowserLiveViewProps) {
  const { t } = useTranslation();
  const { state, send, take, release, resize } = useBrowserLive(session);
  const desktop = useIsDesktop();
  const [touch] = useState(() => window.matchMedia(TOUCH_QUERY).matches);
  const live = state.phase === 'live';
  const driving = live && state.driving;
  const { space, seen, height } = useViewSize({
    live,
    wanted: driving || !desktop,
    touch,
    resize,
  });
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
            pageWidth: state.meta.deviceWidth * state.share,
          }
        : null,
    stage,
    send,
  });

  const alone = session.startsWith(PRIVATE_SIGN_IN);
  const [taking, setTaking] = useState(alone);
  const [notice, setNotice] = useState(false);
  const takeControl = useCallback(() => {
    void take().then(() => {
      setTaking(false);
    });
  }, [take]);
  const press = () => {
    setTaking(true);
    takeControl();
  };
  const opened = useRef(false);
  useEffect(() => {
    if (!alone || !live || opened.current) return;
    opened.current = true;
    takeControl();
  }, [alone, live, takeControl]);

  const close = () => {
    if (live) {
      resize(null);
      release();
    }
    onClose();
  };

  const site = siteName(state.url);
  const who =
    driving || (alone && taking) ? t('browserLive.control.yours') : t('browserLive.control.aura');
  const handBack =
    driving && !alone ? (
      <Button type="button" className="rounded-full max-lg:px-3" onClick={release}>
        {t(desktop ? 'browserLive.control.releaseToAura' : 'browserLive.control.release')}
      </Button>
    ) : null;
  const takeOver =
    live && !driving && !(alone && taking) ? (
      <Button
        type="button"
        className="rounded-full"
        disabled={taking}
        onClick={() => {
          if (controlNoticeSeen()) press();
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
  // Beside X, the way back and the button, a phone's bar has room for the site alone.
  const siteAlone = driving && !desktop && site !== '';
  const title = siteAlone ? site : desktop && live ? who : t('browserLive.title');

  return (
    <section
      aria-label={t('browserLive.title')}
      className="flex h-full flex-col overflow-hidden bg-bg pb-[env(safe-area-inset-bottom)] text-text"
    >
      <header className="flex min-h-[calc(3.375rem+env(safe-area-inset-top))] shrink-0 items-center gap-1 border-b border-border bg-surface px-1 pt-[env(safe-area-inset-top)] lg:gap-2 lg:px-2">
        {desktop ? null : closeButton}
        {/* The page's way back stands here in control. */}
        {driving ? (
          <span data-slot="browser-back" aria-hidden="true" className="size-[44px] shrink-0" />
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
          share={state.share}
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
        {live ? null : (
          <p
            role="status"
            className="absolute inset-x-3 bottom-6 mx-auto w-fit rounded-full border border-border bg-surface px-4 py-2 text-[0.9375rem] shadow-[var(--shadow-drawer)]"
          >
            {t(
              state.phase === 'connecting'
                ? 'browserLive.connecting'
                : `browserLive.ended.${endedKey(state.reason)}`,
            )}
          </p>
        )}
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
          {driving && !desktop ? who : ''}
        </p>
      </div>
      <FirstControlNotice open={notice} onOpenChange={setNotice} onUnderstood={press} />
    </section>
  );
}

const CLOSED_BY_AURA = new Set(['no_such_session', 'stream_closed', 'stream_unreachable']);

function endedKey(reason: string): 'closed' | 'takenOver' | 'disconnected' {
  if (CLOSED_BY_AURA.has(reason)) return 'closed';
  return reason === 'taken_over' ? 'takenOver' : 'disconnected';
}
