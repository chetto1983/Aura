import { CircleArrowUp } from 'lucide-react';
import { useTranslation } from 'react-i18next';
import { useUpdateCenter } from './updateCenterContext';
import { Dot } from '@/components/Dot';
import { Button } from '@/components/ui/button';
import { cn } from '@/lib/utils';

// The way back to a dismissed or postponed update decision, and to what the last update left to
// say: quiet by design, it only opens the dialog and never decides anything itself.
export function UpdateIndicator({ onOpen }: { readonly onOpen?: () => void }) {
  const { t } = useTranslation();
  const center = useUpdateCenter();
  if (center?.status === undefined || !center.indicatorVisible) return null;
  const { state } = center.status;
  const label =
    state === 'failed'
      ? t('update.indicator.failed')
      : state === 'current'
        ? t('update.notice.title')
        : t('update.indicator.pending');
  return (
    <Button
      type="button"
      variant="outline"
      size="sm"
      data-state={state}
      aria-label={label}
      title={label}
      onClick={() => {
        center.openDialog();
        onOpen?.();
      }}
      className="update-indicator relative rounded-full text-text-muted hover:text-text"
    >
      <CircleArrowUp aria-hidden="true" />
      {/* Narrower, the words take the room of the last pages' names in the header. */}
      <span className="hidden min-[100rem]:inline">{label}</span>
      <Dot
        className={cn(
          'absolute top-[0.45rem] right-[0.45rem] ring-2 ring-surface',
          state !== 'pending' && 'bg-danger',
        )}
      />
    </Button>
  );
}
