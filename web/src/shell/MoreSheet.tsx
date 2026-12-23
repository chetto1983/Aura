import { MessagesSquare } from 'lucide-react';
import { useTranslation } from 'react-i18next';
import { LanguageSwitcher } from '../i18n/LanguageSwitcher';
import { ThemeSwitcher } from '../theme/ThemeSwitcher';
import { UpdateIndicator } from '../update/UpdateIndicator';
import { Drawer } from './Drawer';
import { LogoutButton } from './LogoutButton';
import { MODE_ICONS } from './modeIcons';
import { COMMUNITY_URL, isMoreMode, type SurfaceIntent } from './modes';
import { RuntimeStatusChip } from './RuntimeStatusChip';
import { Button } from '@/components/ui/button';

interface MoreSheetProps {
  readonly open: boolean;
  readonly onClose: () => void;
  readonly active: SurfaceIntent;
  readonly modes: readonly SurfaceIntent[];
  readonly onSelect: (mode: SurfaceIntent) => void;
  readonly logoutPending: boolean;
  readonly onLogout: () => void;
}

const ROW = 'min-h-12 w-full justify-start gap-3 px-3 text-[0.95rem] font-medium';

/** Altro: the pages the drawer leaves out, then what the header holds from 48rem up. */
export function MoreSheet({
  open,
  onClose,
  active,
  modes,
  onSelect,
  logoutPending,
  onLogout,
}: MoreSheetProps) {
  const { t } = useTranslation();
  return (
    <Drawer open={open} side="bottom" title={t('phone.more')} onClose={onClose}>
      <div className="flex flex-col gap-1 p-2">
        {modes.filter(isMoreMode).map((mode) => {
          const Icon = MODE_ICONS[mode];
          return (
            <Button
              key={mode}
              type="button"
              variant="ghost"
              aria-current={mode === active ? 'page' : undefined}
              onClick={() => {
                onClose();
                onSelect(mode);
              }}
              className={`${ROW} aria-[current=page]:bg-surface-2`}
            >
              <Icon aria-hidden="true" />
              {t(`shell.modes.${mode}`)}
            </Button>
          );
        })}
        {/* The header's controls are 32 to 36px high, and its update button a bare icon below `xl`:
            here they are thumb targets, and the update says what it is. */}
        <div className="mt-1 flex flex-wrap items-center gap-2 border-t border-border px-1 pt-3 [&_.update-indicator>span]:inline [&_button]:min-h-12 [&_button]:min-w-12">
          <ThemeSwitcher />
          <LanguageSwitcher />
          <RuntimeStatusChip />
          <UpdateIndicator onOpen={onClose} />
        </div>
        <Button asChild variant="ghost" className={ROW}>
          <a href={COMMUNITY_URL} target="_blank" rel="noopener noreferrer">
            <MessagesSquare aria-hidden="true" />
            {t('shell.community')}
          </a>
        </Button>
        <LogoutButton labelled pending={logoutPending} onLogout={onLogout} />
      </div>
    </Drawer>
  );
}
