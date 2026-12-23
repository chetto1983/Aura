import type { ReactNode } from 'react';
import { Ellipsis } from 'lucide-react';
import { useTranslation } from 'react-i18next';
import { useUpdateCenter } from '../update/updateCenterContext';
import { MODE_ICONS } from './modeIcons';
import { isMoreMode, MODES, type SurfaceIntent } from './modes';
import { Button } from '@/components/ui/button';

interface MobileAppSidebarProps {
  readonly activeMode: SurfaceIntent;
  readonly onModeSelect: (mode: SurfaceIntent) => void;
  readonly children: ReactNode;
  // Visible live modes (MUSR-01 capability-gated by AppShell); defaults to the full live set.
  readonly modes?: readonly SurfaceIntent[];
  /** A phone: Governance and Settings move behind the Altro button this opens. */
  readonly onMore?: (() => void) | undefined;
}

const PAGE =
  'h-11 min-h-11 min-w-0 justify-start rounded-md px-2 text-[14px] font-medium text-text-muted hover:bg-surface-2 hover:text-text aria-[current=page]:bg-surface-2 aria-[current=page]:text-text';

export function MobileAppSidebar({
  activeMode,
  onModeSelect,
  children,
  modes = MODES,
  onMore,
}: MobileAppSidebarProps) {
  const { t } = useTranslation();
  const updateWaiting = useUpdateCenter()?.indicatorVisible === true;
  const pages = onMore === undefined ? modes : modes.filter((mode) => !isMoreMode(mode));
  return (
    <div className="flex h-full min-h-0 flex-col gap-3 bg-bg px-3 py-3 text-text">
      <nav aria-label={t('shell.mobileModes')} className="grid grid-cols-2 gap-1">
        {pages.map((mode) => {
          const Icon = MODE_ICONS[mode];
          return (
            <Button
              key={mode}
              type="button"
              variant="ghost"
              aria-current={mode === activeMode ? 'page' : undefined}
              onClick={() => {
                onModeSelect(mode);
              }}
              className={PAGE}
            >
              <Icon aria-hidden="true" />
              {t(`shell.modes.${mode}`)}
            </Button>
          );
        })}
        {onMore === undefined ? null : (
          <Button type="button" variant="ghost" onClick={onMore} className={`${PAGE} min-h-12`}>
            <Ellipsis aria-hidden="true" />
            {t('phone.more')}
            {updateWaiting ? (
              <>
                <span aria-hidden="true" className="size-2 rounded-full bg-info" />
                <span className="sr-only">, {t('update.indicator.pending')}</span>
              </>
            ) : null}
          </Button>
        )}
      </nav>

      <div className="h-px bg-border" />

      <div className="min-h-0 flex-1 overflow-hidden">{children}</div>
    </div>
  );
}
