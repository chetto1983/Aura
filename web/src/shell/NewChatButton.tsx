import { SquarePen } from 'lucide-react';
import { useTranslation } from 'react-i18next';
import { Button } from '@/components/ui/button';
import { cn } from '@/lib/utils';

interface NewChatButtonProps {
  readonly onNew: () => void;
  readonly className: string;
}

export function NewChatButton({ onNew, className }: NewChatButtonProps) {
  const { t } = useTranslation();
  return (
    <Button
      type="button"
      variant="ghost"
      onClick={onNew}
      className={cn(
        'h-11 min-h-11 rounded-lg bg-surface-2 px-3 text-[14px] font-semibold text-text hover:bg-surface-3',
        className,
      )}
    >
      <SquarePen data-icon="inline-start" aria-hidden="true" focusable="false" />
      {t('conversations.new')}
    </Button>
  );
}
