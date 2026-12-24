import { MessagesSquare, PanelLeft } from 'lucide-react';
import { useTranslation } from 'react-i18next';
import { LanguageSwitcher } from '../i18n/LanguageSwitcher';
import { ThemeSwitcher } from '../theme/ThemeSwitcher';
import { UpdateIndicator } from '../update/UpdateIndicator';
import { LogoutButton } from './LogoutButton';
import { ModeSwitcher } from './ModeSwitcher';
import { RuntimeStatusChip } from './RuntimeStatusChip';
import { COMMUNITY_URL, type SurfaceIntent } from './modes';
import { BrandMark } from '@/components/BrandMark';
import { Button } from '@/components/ui/button';

export function ShellHeader({
  activeMode,
  onModeSelect,
  onNavigationOpen,
  navigationAvailable = true,
  logoutPending,
  onLogout,
  modes,
}: {
  readonly activeMode: SurfaceIntent;
  readonly onModeSelect: (mode: SurfaceIntent) => void;
  readonly onNavigationOpen: () => void;
  readonly navigationAvailable?: boolean;
  readonly logoutPending: boolean;
  readonly onLogout: () => void;
  // Visible mode list (MUSR-01 capability-gated by AppShell); undefined keeps the full set.
  readonly modes?: readonly SurfaceIntent[];
}) {
  const { t } = useTranslation();
  const communityLabel = t('shell.community');

  return (
    <header className="shell-header grid min-h-16 grid-cols-[auto_auto_minmax(0,1fr)_auto] items-center lg:grid-cols-[auto_minmax(0,1fr)_auto] gap-2 border-b border-border bg-surface px-3 py-2 lg:pr-5">
      {navigationAvailable ? (
        <Button
          type="button"
          variant="ghost"
          size="icon"
          onClick={onNavigationOpen}
          aria-label={t('shell.openNavigation')}
          className="text-text-muted hover:bg-surface-2 hover:text-text lg:hidden"
        >
          <PanelLeft data-icon="icon" aria-hidden="true" focusable="false" />
        </Button>
      ) : null}
      <div className="flex min-w-0 items-center gap-2">
        <BrandMark size={44} label="Aura" className="h-11 w-11 text-text" />
        <div className="min-w-0">
          <p className="font-display text-lg leading-none text-text">Aura</p>
          <p className="truncate text-[0.75rem] uppercase tracking-[0.18em] text-text-faint max-[85rem]:hidden">
            {t('shell.workspace')}
          </p>
        </div>
      </div>
      <ModeSwitcher active={activeMode} onSelect={onModeSelect} modes={modes} />
      <div className="flex min-w-0 items-center justify-end gap-2">
        <UpdateIndicator />
        <RuntimeStatusChip />
        <ThemeSwitcher />
        <LanguageSwitcher />
        <Button
          asChild
          variant="outline"
          size="icon"
          className="text-text-muted hover:border-border-strong hover:text-text"
        >
          <a
            href={COMMUNITY_URL}
            target="_blank"
            rel="noopener noreferrer"
            aria-label={communityLabel}
            title={communityLabel}
          >
            <MessagesSquare data-icon="icon" aria-hidden="true" focusable="false" />
          </a>
        </Button>
        <LogoutButton pending={logoutPending} onLogout={onLogout} />
      </div>
    </header>
  );
}
