import { ActionBarPrimitive, useAuiState } from '@assistant-ui/react';
import { Check, Copy } from 'lucide-react';
import { useTranslation } from 'react-i18next';

// A message's actions are pictures: their words name them for a screen reader and on hover.

export const ACTION_ICON = {
  'aria-hidden': true,
  focusable: false,
  className: 'size-4',
} as const;

const ACTION_CLASS =
  'inline-flex min-h-[44px] min-w-[44px] items-center justify-center rounded-[var(--radius-sm)] text-text-muted outline-none hover:text-text focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-accent';

export const actionProps = (label: string) => ({
  'aria-label': label,
  title: label,
  'data-required-touch-target': true,
  className: ACTION_CLASS,
});

/** Copy, which says it has copied in the place where it stands. */
export function CopyAction() {
  const { t } = useTranslation();
  const copied = useAuiState((s) => s.message.isCopied);
  const Icon = copied ? Check : Copy;
  return (
    <ActionBarPrimitive.Copy
      {...actionProps(t(copied ? 'display.code.copied' : 'chat.action.copy'))}
    >
      <Icon {...ACTION_ICON} />
    </ActionBarPrimitive.Copy>
  );
}
