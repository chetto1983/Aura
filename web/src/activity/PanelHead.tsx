import { X } from 'lucide-react';
import { useTranslation } from 'react-i18next';
import { AgentPresence } from '../chat/presence/AgentPresence';
import { usePendingDecisions } from './usePendingDecisions';
import { Button } from '@/components/ui/button';

// The Activity panel's head: Aura's presence while the panel shows (the chat's controls give the
// disc up meanwhile), the title, a line when decisions wait for the person, then Aura's state, one
// grid: the disc on the left, the words in the middle column, the close button on the right.

export function PanelHead({
  onClose,
  phone = false,
}: {
  readonly onClose: () => void;
  /** The phone's sheet is Aura's, and its head stays while the sheet scrolls. */
  readonly phone?: boolean;
}) {
  const { t } = useTranslation();
  const { count } = usePendingDecisions();
  return (
    <header
      // A drag from the phone's head closes the sheet, wherever its list is scrolled to.
      data-sheet-handle={phone ? true : undefined}
      className={`grid shrink-0 grid-cols-[auto_minmax(0,1fr)_auto] items-center gap-x-3 border-b border-border px-4 py-3${phone ? ' sticky -top-px z-20 touch-none bg-surface' : ''}`}
    >
      <AgentPresence variant="panel" titled={phone} />
      <h2 className="col-start-2 row-start-1 font-display text-[1.125rem] font-semibold text-text">
        {t(phone ? 'chat.presence.name' : 'activity.title')}
      </h2>
      {/* Always mounted: a screen reader misses a live region inserted already filled. */}
      <p aria-live="polite" className="col-start-2 row-start-2 text-[0.8125rem] text-text-muted">
        {count > 0 ? t(phone ? 'phone.waiting' : 'activity.pendingCount', { count }) : null}
      </p>
      <Button
        type="button"
        variant="ghost"
        size="icon"
        aria-label={t('activity.close')}
        onClick={onClose}
        className="col-start-3 row-start-1 shrink-0 text-text-muted hover:bg-surface-2 hover:text-text"
      >
        <X data-icon="icon" aria-hidden="true" focusable="false" />
      </Button>
    </header>
  );
}
