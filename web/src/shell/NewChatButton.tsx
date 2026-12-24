import { SquarePen } from 'lucide-react';
import { useTranslation } from 'react-i18next';
import { Button } from '@/components/ui/button';
import { cn } from '@/lib/utils';

interface NewChatButtonProps {
  readonly creating: boolean;
  readonly onNew: () => void;
  readonly className: string;
}

export function NewChatButton({ creating, onNew, className }: NewChatButtonProps) {
  const { t } = useTranslation();
  return (
    <Button
      type="button"
      variant="ghost"
      disabled={creating}
      aria-busy={creating}
      onClick={onNew}
      className={cn(
        'h-[44px] min-h-[44px] rounded-lg bg-surface-2 px-3 text-[14px] font-semibold text-text hover:bg-surface-3',
        className,
      )}
    >
      <SquarePen data-icon="inline-start" aria-hidden="true" focusable="false" />
      {creating ? t('conversations.newPending') : t('conversations.new')}
    </Button>
  );
}
