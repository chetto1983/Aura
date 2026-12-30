import { ChevronDown, ChevronLeft, Menu } from 'lucide-react';
import { useTranslation } from 'react-i18next';
import { AgentPresence } from '../chat/presence/AgentPresence';
import { Dot } from '@/components/Dot';
import { Button } from '@/components/ui/button';

interface PhoneBarProps {
  readonly title: string;
  readonly onMenu: () => void;
  /** Present on a page opened from another: an arrow takes the menu button's place. */
  readonly onBack?: (() => void) | undefined;
  /** What the updater has to say, when it has. */
  readonly updateLabel: string | undefined;
  /** A chat the menu lists has a dot. */
  readonly unread?: boolean;
  readonly pendingCount: number;
  readonly onAura: () => void;
  /** Present where the title opens something: it becomes a button with a small arrow. */
  readonly onTitle?: (() => void) | undefined;
  readonly titleBusy?: boolean;
  /** Aura's panel is open and says her state itself. */
  readonly panelOpen?: boolean;
}

const EDGE_BUTTON = 'relative size-12 shrink-0 text-text-muted hover:bg-surface-2 hover:text-text';

export function PhoneBar({
  title,
  onMenu,
  onBack,
  updateLabel,
  unread = false,
  pendingCount,
  onAura,
  onTitle,
  titleBusy = false,
  panelOpen = false,
}: PhoneBarProps) {
  const { t } = useTranslation();
  // One dot whatever waits behind the menu; the name says what.
  const menuName = [t('phone.menu'), updateLabel, unread ? t('conversations.unread') : '']
    .filter(Boolean)
    .join(', ');
  const auraName = [
    t('activity.toggleAria'),
    pendingCount > 0 ? t('phone.waiting', { count: pendingCount }) : '',
  ]
    .filter(Boolean)
    .join(', ');

  return (
    <header className="flex h-[calc(3.375rem+env(safe-area-inset-top))] min-w-0 items-center gap-1 border-b border-border bg-surface px-1 pt-[env(safe-area-inset-top)]">
      {onBack === undefined ? (
        <Button
          type="button"
          variant="ghost"
          size="icon"
          aria-label={menuName}
          onClick={onMenu}
          className={EDGE_BUTTON}
        >
          <Menu aria-hidden="true" className="size-6" />
          {updateLabel !== undefined || unread ? (
            <Dot testId="menu-dot" className="absolute top-2.5 right-2.5" />
          ) : null}
        </Button>
      ) : (
        <Button
          type="button"
          variant="ghost"
          size="icon"
          aria-label={t('settings.back')}
          onClick={onBack}
          className={EDGE_BUTTON}
        >
          <ChevronLeft aria-hidden="true" className="size-6" />
        </Button>
      )}
      <h1 className="min-w-0 flex-1 text-center text-[0.95rem] font-semibold text-text">
        {onTitle === undefined ? (
          <span className="block truncate">{title}</span>
        ) : (
          <button
            type="button"
            aria-haspopup="dialog"
            onClick={onTitle}
            className="mx-auto flex min-h-12 max-w-full items-center gap-1 rounded-md px-2 outline-none focus-visible:ring-2 focus-visible:ring-ring"
          >
            <span className="truncate">{title}</span>
            <span className="relative shrink-0">
              <ChevronDown aria-hidden="true" className="size-4 text-text-muted" />
              {titleBusy ? (
                <Dot testId="title-busy-dot" className="absolute -top-0.5 -right-1" />
              ) : null}
            </span>
            <span className="sr-only">
              , {t('phone.conversation.actions')}
              {titleBusy ? `, ${t('phone.conversation.busy')}` : ''}
            </span>
          </button>
        )}
      </h1>
      <div className="relative shrink-0">
        <AgentPresence variant="bar" label={auraName} onOpen={onAura} quiet={panelOpen} />
        {pendingCount > 0 ? (
          <span
            aria-hidden="true"
            data-testid="pending-count"
            className="pointer-events-none absolute top-0 right-0 min-w-5 rounded-full bg-warning px-1 text-center text-[0.75rem] leading-5 font-semibold text-bg tabular-nums"
          >
            {pendingCount}
          </span>
        ) : null}
      </div>
    </header>
  );
}
