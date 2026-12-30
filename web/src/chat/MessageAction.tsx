import { ActionBarPrimitive, useAuiState } from '@assistant-ui/react';
import { Check, Copy } from 'lucide-react';
import { useTranslation } from 'react-i18next';
import { ACTION_ICON, actionProps } from './messageActionProps';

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
