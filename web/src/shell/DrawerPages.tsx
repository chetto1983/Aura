import { useTranslation } from 'react-i18next';
import { MODE_ICONS } from './modeIcons';
import type { SurfaceIntent } from './modes';
import { Button } from '@/components/ui/button';

interface DrawerPagesProps {
  readonly pages: readonly SurfaceIntent[];
  readonly active: SurfaceIntent;
  readonly onSelect: (mode: SurfaceIntent) => void;
}

/** The pages in a drawer, two to a row. */
export function DrawerPages({ pages, active, onSelect }: DrawerPagesProps) {
  const { t } = useTranslation();
  return (
    <nav aria-label={t('shell.mobileModes')} className="grid grid-cols-2 gap-1">
      {pages.map((mode) => {
        const Icon = MODE_ICONS[mode];
        return (
          <Button
            key={mode}
            type="button"
            variant="ghost"
            aria-current={mode === active ? 'page' : undefined}
            onClick={() => {
              onSelect(mode);
            }}
            className="h-[44px] min-h-[44px] min-w-0 justify-start rounded-md px-2 text-[14px] font-medium text-text-muted hover:bg-surface-2 hover:text-text aria-[current=page]:bg-surface-2 aria-[current=page]:text-text"
          >
            <Icon aria-hidden="true" />
            {t(`shell.modes.${mode}`)}
          </Button>
        );
      })}
    </nav>
  );
}
