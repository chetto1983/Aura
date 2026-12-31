import { useEffect } from 'react';
import { useAuiState } from '@assistant-ui/react';
import { Globe } from 'lucide-react';
import { useTranslation } from 'react-i18next';
import { useSidePanelSlot } from '../../shell/sidePanelContext';
import { stepWords, type TurnBrowser } from './liveBrowserSession';
import { useBrowserPicture } from './useBrowserPicture';
import { Button } from '@/components/ui/button';

// What the latest turn shows of its browser. The live view itself belongs to the panel beside the
// chat: the card never mounts it, so only one viewer ever holds the session.
export function BrowserTurnCard({
  browser,
  conversationId,
}: {
  readonly browser: TurnBrowser;
  readonly conversationId: string;
}) {
  const { t } = useTranslation();
  const slot = useSidePanelSlot();
  const { session, view, turnStart, site, step, callId } = browser;
  const autoOpenBrowser = slot?.autoOpenBrowser;
  // Only a turn in progress opens the panel: a conversation loaded from history shows the card
  // and leaves the choice to the button.
  const running = useAuiState((s) => s.thread.isRunning);
  // Once per turn and session: the panel's own once-key set holds a close for the rest of the turn.
  useEffect(() => {
    if (running && session !== null)
      autoOpenBrowser?.(session, `${conversationId}:${String(turnStart)}:${session}`);
  }, [autoOpenBrowser, conversationId, running, session, turnStart]);
  const shown = view !== null && slot?.shownSession === view;
  // The page also changes when a view lets it go: it has its own size back, and the picture is Aura's.
  const freed = String(slot?.browserFreed ?? 0);
  const moment = `${callId}/${String(step.running)}/${String(running)}/${freed}`;
  const held = view !== null && slot?.drivenSession === view;
  const picture = useBrowserPicture(view, conversationId, moment, held);
  // With nothing to look at, only a turn's first call still running is not over.
  const closed = view === null ? !(running && step.running) : !running && picture.state === 'gone';
  // Only a call that was to open a page leaves no view after failing.
  const failed = view === null && step.failed && (step.verb === 'open' || step.verb === 'tab_new');
  const words = stepWords(step, site);

  const line = () => {
    if (failed) return t('browserLive.card.failed');
    if (picture.state === 'held') return t('browserLive.card.paused');
    if (closed) return t('browserLive.card.closed');
    if (running) return t(words.key, { site: words.site });
    return words.site === ''
      ? t('browserLive.card.openOnNowhere')
      : t('browserLive.card.openOn', { site: words.site });
  };

  return (
    <section
      aria-label={t('browserLive.title')}
      className="w-full max-w-sm overflow-hidden rounded-lg border border-border bg-surface"
    >
      {picture.url === undefined ? null : (
        <img
          src={picture.url}
          alt={t('browserLive.frameAlt')}
          onError={picture.drop}
          className="aspect-video w-full border-b border-border object-cover object-top"
        />
      )}
      <div className="flex items-center gap-3 px-3 py-2">
        <Globe aria-hidden="true" className="size-4 shrink-0 text-text-muted" />
        <span className="flex min-w-0 flex-1 flex-col">
          <span className="text-sm font-medium text-text">{t('browserLive.title')}</span>
          <span className="text-sm [overflow-wrap:anywhere] text-text-muted">{line()}</span>
        </span>
        {view === null || shown || closed ? null : slot === null ? (
          <Button asChild variant="outline" size="sm" className="min-h-11">
            <a href={`/browser/${encodeURIComponent(view)}`} target="_blank" rel="noopener">
              {t('browserLive.card.open')}
            </a>
          </Button>
        ) : (
          <Button
            type="button"
            variant="outline"
            size="sm"
            className="min-h-11"
            onClick={() => {
              slot.openBrowser(view);
            }}
          >
            {t('browserLive.card.open')}
          </Button>
        )}
      </div>
    </section>
  );
}
