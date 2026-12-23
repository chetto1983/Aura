import type { ReactNode } from 'react';
import { ChevronDown, Menu } from 'lucide-react';
import { useTranslation } from 'react-i18next';
import { AgentPresence } from '../chat/presence/AgentPresence';
import { Button } from '@/components/ui/button';

interface PhoneBarProps {
  readonly title: string;
  readonly onMenu: () => void;
  readonly updateWaiting: boolean;
  readonly pendingCount: number;
  readonly onAura: () => void;
  /** Present where the title opens something: it becomes a button with a small arrow. */
  readonly onTitle?: (() => void) | undefined;
  readonly titleBusy?: boolean;
  /** The page's own actions, before Aura. */
  readonly children?: ReactNode;
}

export function PhoneBar({
  title,
  onMenu,
  updateWaiting,
  pendingCount,
  onAura,
  onTitle,
  titleBusy = false,
  children,
}: PhoneBarProps) {
  const { t } = useTranslation();
  const auraName = [
    t('activity.toggleAria'),
    pendingCount > 0 ? t('phone.waiting', { count: pendingCount }) : '',
  ]
    .filter(Boolean)
    .join(', ');

  return (
    <header className="flex h-[calc(3.375rem+env(safe-area-inset-top))] min-w-0 items-center gap-1 border-b border-border bg-surface px-1 pt-[env(safe-area-inset-top)]">
      <Button
        type="button"
        variant="ghost"
        size="icon"
        aria-label={t(updateWaiting ? 'phone.menuUpdate' : 'phone.menu')}
        onClick={onMenu}
        className="relative size-12 shrink-0 text-text-muted hover:bg-surface-2 hover:text-text"
      >
        <Menu aria-hidden="true" />
        {updateWaiting ? (
          <span
            aria-hidden="true"
            data-testid="update-dot"
            className="absolute top-2.5 right-2.5 size-2 rounded-full bg-info"
          />
        ) : null}
      </Button>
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
                <span
                  aria-hidden="true"
                  data-testid="title-busy-dot"
                  className="absolute -top-0.5 -right-1 size-2 rounded-full bg-accent-text"
                />
              ) : null}
            </span>
            <span className="sr-only">
              , {t('phone.conversation.actions')}
              {titleBusy ? `, ${t('phone.conversation.busy')}` : ''}
            </span>
          </button>
        )}
      </h1>
      {children}
      <div className="relative shrink-0">
        <AgentPresence variant="bar" label={auraName} onOpen={onAura} />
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
