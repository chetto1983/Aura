import { ListChecks } from 'lucide-react';
import { useTranslation } from 'react-i18next';
import { Button } from '@/components/ui/button';

// Opens and closes the Activity panel from the chat's header row.
export function ActivityToggle({
  active,
  onToggle,
}: {
  readonly active: boolean;
  readonly onToggle: () => void;
}) {
  const { t } = useTranslation();
  return (
    <Button
      type="button"
      variant="ghost"
      size="icon"
      aria-label={t('activity.toggleAria')}
      aria-pressed={active}
      data-active={active}
      data-required-touch-target
      onClick={onToggle}
      className="min-h-[44px] min-w-[44px] rounded-full bg-surface/70 text-text-muted backdrop-blur hover:bg-surface-2 hover:text-text data-[active=true]:bg-surface-2 data-[active=true]:text-accent-text"
    >
      <ListChecks aria-hidden="true" focusable="false" />
    </Button>
  );
}
