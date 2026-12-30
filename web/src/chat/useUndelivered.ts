import { useAuiState } from '@assistant-ui/react';
import { useTranslation } from 'react-i18next';

/** What Aura says under a message of hers that a channel should have told the person too, and could
 * not; undefined under any other. */
export function useUndelivered(): string | undefined {
  const { t } = useTranslation();
  const channel = useAuiState((s) => s.message.metadata.custom.undelivered as string | undefined);
  return channel === undefined ? undefined : t('chat.undelivered', { channel });
}
